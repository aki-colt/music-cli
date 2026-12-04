package ytmusic

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const (
	defaultBaseURL       = "https://music.youtube.com"
	defaultOrigin        = "https://music.youtube.com"
	defaultClientName    = "WEB_REMIX"
	defaultClientVersion = "1.20250101.01.00"
	defaultUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
)

type innerTubeErrorEnvelope struct {
	Error *innerTubeError `json:"error"`
}

type innerTubeError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

func (p *Provider) sapisid() string {
	if sid := extractCookieValue(p.cookie, "SAPISID"); sid != "" {
		return sid
	}
	return extractCookieValue(p.cookie, "__Secure-3PAPISID")
}

func (p *Provider) requireSession() error {
	if !p.hasSession() {
		return &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "youtube music login required",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return nil
}

// sapisidHash computes the YouTube InnerTube SAPISIDHASH Authorization header
// value using SHA-1 over "<timestamp> <sapisid> <origin>".
func sapisidHash(sapisid, origin string, ts int64) string {
	input := fmt.Sprintf("%d %s %s", ts, sapisid, origin)
	sum := sha1.Sum([]byte(input))
	return fmt.Sprintf("SAPISIDHASH %d_%x", ts, sum)
}

func (p *Provider) postInnerTube(ctx context.Context, path string, payload map[string]any, out any) error {
	bodyMap := map[string]any{
		"context": map[string]any{
			"client": map[string]any{
				"clientName":    defaultClientName,
				"clientVersion": defaultClientVersion,
				"hl":            "en",
				"gl":            "US",
			},
		},
	}
	for k, v := range payload {
		bodyMap[k] = v
	}

	reqBody, err := json.Marshal(bodyMap)
	if err != nil {
		return &v1.Error{
			Code:    v1.InternalCode,
			Message: "failed to encode ytmusic request",
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}

	endpoint := strings.TrimRight(p.baseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return &v1.Error{
			Code:    v1.InternalCode,
			Message: err.Error(),
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Origin", defaultOrigin)
	req.Header.Set("X-Origin", defaultOrigin)
	req.Header.Set("Referer", defaultOrigin+"/")
	req.Header.Set("X-YouTube-Client-Name", "67")
	req.Header.Set("X-YouTube-Client-Version", defaultClientVersion)
	if p.cookie != "" {
		req.Header.Set("Cookie", p.cookie)
	}
	if sid := p.sapisid(); sid != "" {
		nowFn := p.now
		if nowFn == nil {
			nowFn = time.Now
		}
		req.Header.Set("Authorization", sapisidHash(sid, defaultOrigin, nowFn().Unix()))
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: fmt.Sprintf("ytmusic request failed: %v", err),
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "failed to read ytmusic response",
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}

	var env innerTubeErrorEnvelope
	if len(body) > 0 {
		_ = json.Unmarshal(body, &env)
	}

	if resp.StatusCode >= 400 {
		if env.Error != nil {
			return mapInnerTubeError(env.Error, resp.StatusCode, path)
		}
		return mapHTTPStatusError(resp.StatusCode, path)
	}

	if env.Error != nil {
		return mapInnerTubeError(env.Error, resp.StatusCode, path)
	}

	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return &v1.Error{
				Code:    v1.UpstreamCode,
				Message: "could not decode ytmusic payload",
				Details: map[string]any{"provider": ProviderID, "path": path},
			}
		}
	}
	return nil
}

func mapHTTPStatusError(status int, path string) error {
	details := map[string]any{"provider": ProviderID, "path": path, "http_status": status}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: "youtube music login required", Details: details}
	case http.StatusNotFound:
		return &v1.Error{Code: v1.NotFoundCode, Message: "youtube music resource not found", Details: details}
	case http.StatusTooManyRequests:
		return &v1.Error{Code: v1.RateLimitedCode, Message: "youtube music rate limited the request", Details: details}
	default:
		return &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("ytmusic returned HTTP %d", status), Details: details}
	}
}

func mapInnerTubeError(apiErr *innerTubeError, httpStatus int, path string) error {
	msg := apiErr.Message
	if msg == "" {
		msg = fmt.Sprintf("ytmusic API error %d", apiErr.Code)
	}
	details := map[string]any{
		"provider":      ProviderID,
		"path":          path,
		"http_status":   httpStatus,
		"upstream_code": apiErr.Code,
	}
	if apiErr.Status != "" {
		details["upstream_status"] = apiErr.Status
	}

	switch {
	case apiErr.Code == 401 || apiErr.Code == 403 || apiErr.Status == "UNAUTHENTICATED" || apiErr.Status == "PERMISSION_DENIED":
		return &v1.Error{Code: v1.AuthRequiredCode, Message: msg, Details: details}
	case apiErr.Code == 404 || apiErr.Status == "NOT_FOUND":
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	case apiErr.Code == 429 || apiErr.Status == "RESOURCE_EXHAUSTED":
		return &v1.Error{Code: v1.RateLimitedCode, Message: msg, Details: details}
	case apiErr.Code == 400 || apiErr.Status == "INVALID_ARGUMENT":
		return &v1.Error{Code: v1.InvalidArgumentCode, Message: msg, Details: details}
	default:
		return &v1.Error{Code: v1.UpstreamCode, Message: msg, Details: details}
	}
}

func extractCookieValue(cookie, name string) string {
	for _, part := range strings.Split(cookie, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(k) == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func parseOffsetCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, &v1.Error{
			Code:    v1.InvalidCursorCode,
			Message: "invalid pagination cursor",
			Details: map[string]any{"cursor": cursor},
		}
	}
	return n, nil
}

func slicePage[T any](items []T, offset, limit int) v1.Page[T] {
	if limit <= 0 {
		limit = 20
	}
	if offset >= len(items) {
		return v1.NewPage[T](nil, nil)
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	var next *string
	if end < len(items) {
		token := strconv.Itoa(end)
		next = &token
	}
	return v1.NewPage(items[offset:end], next)
}

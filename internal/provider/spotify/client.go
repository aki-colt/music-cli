package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type spErrorEnvelope struct {
	Error *struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
	} `json:"error"`
}

func (p *Provider) requireToken() error {
	if !p.hasToken() {
		return &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify access token required",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return nil
}

func (p *Provider) doJSON(ctx context.Context, method, path string, query url.Values, payload any, out any) error {
	if err := p.requireToken(); err != nil {
		return err
	}

	endpoint := strings.TrimRight(p.baseURL, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return &v1.Error{
				Code:    v1.InternalCode,
				Message: fmt.Sprintf("failed to encode spotify request: %v", err),
				Details: map[string]any{"provider": ProviderID, "path": path},
			}
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return &v1.Error{
			Code:    v1.InternalCode,
			Message: err.Error(),
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: fmt.Sprintf("spotify request failed: %v", err),
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "failed to read spotify response",
			Details: map[string]any{"provider": ProviderID, "path": path},
		}
	}

	if resp.StatusCode >= 400 {
		return mapHTTPError(resp, body, path)
	}

	if out != nil && resp.StatusCode != http.StatusNoContent && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return &v1.Error{
				Code:    v1.UpstreamCode,
				Message: "could not decode spotify payload",
				Details: map[string]any{"provider": ProviderID, "path": path},
			}
		}
	}
	return nil
}

func mapHTTPError(resp *http.Response, body []byte, path string) error {
	var env spErrorEnvelope
	_ = json.Unmarshal(body, &env)

	msg := ""
	if env.Error != nil {
		msg = strings.TrimSpace(env.Error.Message)
	}
	if msg == "" {
		msg = fmt.Sprintf("spotify returned HTTP %d", resp.StatusCode)
	}

	details := map[string]any{
		"provider":    ProviderID,
		"path":        path,
		"http_status": resp.StatusCode,
	}

	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
			details["retry_after"] = retryAfter
		}
		return &v1.Error{Code: v1.RateLimitedCode, Message: msg, Details: details}
	case http.StatusUnauthorized, http.StatusForbidden:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: msg, Details: details}
	case http.StatusNotFound:
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	default:
		return &v1.Error{Code: v1.UpstreamCode, Message: msg, Details: details}
	}
}

func parseSpotifyID(id v1.ID, want v1.Kind) (string, error) {
	prov, native, err := v1.ParseID(string(id), want)
	if err != nil {
		return "", &v1.Error{Code: v1.InvalidIDCode, Message: err.Error(), Details: map[string]any{"id": id}}
	}
	if prov != ProviderID {
		return "", &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: fmt.Sprintf("expected provider %q in ID %q", ProviderID, id),
			Details: map[string]any{"id": id, "provider": prov},
		}
	}
	return native, nil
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

func clampLimit(limit, defaultLimit, maxLimit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

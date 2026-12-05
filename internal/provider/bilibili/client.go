package bilibili

import (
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

const (
	defaultAPIBaseURL      = "https://api.bilibili.com"
	defaultPassportBaseURL = "https://passport.bilibili.com"
	defaultReferer         = "https://www.bilibili.com/"
	defaultOrigin          = "https://www.bilibili.com"
	defaultUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
	defaultBuvid3          = "00000000-0000-0000-0000-000000000000infoc"
)

type biliEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Msg     string          `json:"msg"`
	Data    json.RawMessage `json:"data"`
}

func (e biliEnvelope) errMessage() string {
	if strings.TrimSpace(e.Message) != "" {
		return strings.TrimSpace(e.Message)
	}
	return strings.TrimSpace(e.Msg)
}

// getAPIJSON performs a GET request to api.bilibili.com and decodes data into out.
func (p *Provider) getAPIJSON(ctx context.Context, path string, query url.Values, out any) error {
	endpoint := strings.TrimRight(p.apiBaseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return p.getJSONAtURL(ctx, endpoint, path, out)
}

// getWBISignedJSON signs query parameters with WBI (wts + w_rid) and performs a GET request.
func (p *Provider) getWBISignedJSON(ctx context.Context, path string, params url.Values, out any) error {
	mixinKey, err := p.ensureWBIMixinKey(ctx)
	if err != nil {
		return err
	}
	signedQuery := signWBIParams(params, mixinKey, p.now())
	endpoint := strings.TrimRight(p.apiBaseURL, "/") + path + "?" + signedQuery
	return p.getJSONAtURL(ctx, endpoint, path, out)
}

func (p *Provider) getJSONAtURL(ctx context.Context, endpoint, op string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	p.applyHeaders(req)

	body, _, err := p.doHTTP(req, op)
	if err != nil {
		return err
	}
	return decodeBiliEnvelope(body, op, out)
}

// postAPIForm sends an application/x-www-form-urlencoded POST request to api.bilibili.com.
func (p *Provider) postAPIForm(ctx context.Context, path string, form url.Values, out any) error {
	endpoint := strings.TrimRight(p.apiBaseURL, "/") + path
	encoded := form.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(encoded))
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	p.applyHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	body, _, err := p.doHTTP(req, path)
	if err != nil {
		return err
	}
	return decodeBiliEnvelope(body, path, out)
}

func (p *Provider) applyHeaders(req *http.Request) {
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Referer", defaultReferer)
	req.Header.Set("Origin", defaultOrigin)
	if cookie := p.requestCookie(); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
}

func (p *Provider) requestCookie() string {
	raw := p.getCookie()
	if raw == "" {
		return "buvid3=" + defaultBuvid3
	}
	if extractCookieValue(raw, "buvid3") == "" {
		return raw + "; buvid3=" + defaultBuvid3
	}
	return raw
}

func (p *Provider) doHTTP(req *http.Request, op string) ([]byte, http.Header, error) {
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, nil, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: fmt.Sprintf("bilibili request failed: %v", err),
			Details: map[string]any{"provider": ProviderID, "op": op},
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "failed to read bilibili response",
			Details: map[string]any{"provider": ProviderID, "op": op},
		}
	}

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, resp.Header, &v1.Error{
			Code:    v1.RateLimitedCode,
			Message: "bilibili rate limited the request",
			Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op},
		}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, resp.Header, &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "bilibili login required",
			Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op},
		}
	case resp.StatusCode == http.StatusNotFound:
		return nil, resp.Header, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "bilibili resource not found",
			Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op},
		}
	case resp.StatusCode >= 400:
		return nil, resp.Header, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: fmt.Sprintf("bilibili returned HTTP %d", resp.StatusCode),
			Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op},
		}
	}
	return body, resp.Header, nil
}

func decodeBiliEnvelope(body []byte, op string, out any) error {
	var env biliEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "invalid JSON from bilibili",
			Details: map[string]any{"provider": ProviderID, "op": op},
		}
	}
	if env.Code != 0 {
		return mapBiliError(env.Code, env.errMessage(), op)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return &v1.Error{
				Code:    v1.UpstreamCode,
				Message: "could not decode bilibili payload",
				Details: map[string]any{"provider": ProviderID, "op": op},
			}
		}
	}
	return nil
}

func mapBiliError(code int, msg, op string) error {
	if msg == "" {
		msg = fmt.Sprintf("bilibili API error code %d", code)
	}
	details := map[string]any{"provider": ProviderID, "op": op, "upstream_code": code}
	switch code {
	case -101, -111:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: "bilibili login required", Details: details}
	case -404, 62002, 62004, 11010, 11201, 11202:
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	case -412, -509, -799:
		return &v1.Error{Code: v1.RateLimitedCode, Message: msg, Details: details}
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

func (p *Provider) now() time.Time {
	if p.nowFunc != nil {
		return p.nowFunc()
	}
	return time.Now()
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

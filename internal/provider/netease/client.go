package netease

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const (
	defaultBaseURL     = "https://music.163.com"
	defaultEAPIBaseURL = "https://interface3.music.163.com"
	defaultQRBaseURL   = "https://interface.music.163.com"
	defaultReferer     = "https://music.163.com/"
	defaultUserAgent   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
	desktopUserAgent   = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Safari/537.36 Chrome/91.0.4472.164 NeteaseMusicDesktop/3.0.18.203152"
)

type apiEnvelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Msg     string `json:"msg"`
}

func (p *Provider) postEAPI(ctx context.Context, eapiPath string, payload map[string]any, out any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	signPath := strings.Replace(eapiPath, "/eapi/", "/api/", 1)
	form, err := encryptEAPI(signPath, payload)
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: "failed to encrypt netease eapi request", Details: map[string]any{"provider": ProviderID}}
	}
	base := p.eapiBaseURL
	if base == "" {
		base = p.baseURL
	}
	return p.doFormPost(ctx, strings.TrimRight(base, "/")+eapiPath, eapiPath, form.Encode(), out)
}

func (p *Provider) postWeAPI(ctx context.Context, path string, payload map[string]any, out any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	if csrf := extractCookieValue(p.cookie, "__csrf"); csrf != "" {
		payload["csrf_token"] = csrf
	}
	form, err := encryptWeAPI(payload)
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: "failed to encrypt netease request", Details: map[string]any{"provider": ProviderID}}
	}
	return p.doFormPost(ctx, strings.TrimRight(p.baseURL, "/")+path, path, form.Encode(), out)
}

func (p *Provider) doFormPost(ctx context.Context, endpoint, path, encodedForm string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(encodedForm))
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", defaultReferer)
	req.Header.Set("User-Agent", defaultUserAgent)
	if p.cookie != "" {
		req.Header.Set("Cookie", p.cookie)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("netease request failed: %v", err), Details: map[string]any{"provider": ProviderID, "path": path}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return &v1.Error{Code: v1.UpstreamCode, Message: "failed to read netease response", Details: map[string]any{"provider": ProviderID, "path": path}}
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		return &v1.Error{Code: v1.RateLimitedCode, Message: "netease rate limited the request", Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode}}
	}
	if resp.StatusCode >= 400 {
		return &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("netease returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode}}
	}

	var status apiEnvelope
	if err := json.Unmarshal(body, &status); err != nil {
		return &v1.Error{Code: v1.UpstreamCode, Message: "invalid JSON from netease", Details: map[string]any{"provider": ProviderID, "path": path}}
	}
	if status.Code != 0 && status.Code != 200 {
		return mapAPIError(status, path)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: "could not decode netease payload", Details: map[string]any{"provider": ProviderID, "path": path}}
		}
	}
	return nil
}

func mapAPIError(status apiEnvelope, path string) error {
	msg := status.Message
	if msg == "" {
		msg = status.Msg
	}
	if msg == "" {
		msg = fmt.Sprintf("netease API error code %d", status.Code)
	}
	details := map[string]any{"provider": ProviderID, "path": path, "upstream_code": status.Code}
	switch status.Code {
	case 301:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: "netease login required", Details: details}
	case 404:
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	case 405, 503:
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

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

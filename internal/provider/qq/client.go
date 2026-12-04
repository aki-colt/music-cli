package qq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const (
	defaultMusicuBaseURL = "https://u.y.qq.com"
	defaultCBaseURL      = "https://c.y.qq.com"
	defaultQRBaseURL     = "https://open.weixin.qq.com"
	defaultWXPollBaseURL = "https://lp.open.weixin.qq.com"
	defaultReferer       = "https://y.qq.com/"
	defaultOrigin        = "https://y.qq.com"
	defaultUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
)

type cAPIEnvelope struct {
	Code    int    `json:"code"`
	Subcode int    `json:"subcode"`
	Message string `json:"message"`
	Msg     string `json:"msg"`
}

type musicuBlock struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

// callMusicu invokes the unified QQ Music RPC gateway (/cgi-bin/musicu.fcg)
// and unmarshals the requested block's "data" payload into out.
func (p *Provider) callMusicu(ctx context.Context, reqKey, module, method string, param map[string]any, out any) error {
	if param == nil {
		param = map[string]any{}
	}
	uin := cookieUIN(p.cookie)
	if uin == "" {
		uin = "0"
	}
	comm := map[string]any{
		"ct":   24,
		"cv":   4747474,
		"uin":  uin,
		"g_tk": computeGTK(p.cookie),
	}
	if authst := sessionAuthKey(p.cookie); authst != "" {
		comm["authst"] = authst
	}
	bodyObj := map[string]any{
		"comm": comm,
		reqKey: map[string]any{
			"module": module,
			"method": method,
			"param":  param,
		},
	}
	rawReq, err := json.Marshal(bodyObj)
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: "failed to encode qq musicu request", Details: map[string]any{"provider": ProviderID}}
	}

	endpoint := strings.TrimRight(p.musicuBaseURL, "/") + "/cgi-bin/musicu.fcg"
	op := module + "." + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", defaultReferer)
	req.Header.Set("Origin", defaultOrigin)
	req.Header.Set("User-Agent", defaultUserAgent)
	if p.cookie != "" {
		req.Header.Set("Cookie", p.cookie)
	}

	body, err := p.doHTTP(req, op)
	if err != nil {
		return err
	}

	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return &v1.Error{Code: v1.UpstreamCode, Message: "invalid JSON from qq musicu", Details: map[string]any{"provider": ProviderID, "op": op}}
	}

	if rawCode, ok := envelope["code"]; ok {
		var topCode int
		if err := json.Unmarshal(rawCode, &topCode); err == nil && topCode != 0 {
			var topMsg string
			if rawMsg, ok := envelope["msg"]; ok {
				_ = json.Unmarshal(rawMsg, &topMsg)
			}
			return mapQQError(topCode, topMsg, op)
		}
	}

	rawBlock, ok := envelope[reqKey]
	if !ok {
		return &v1.Error{Code: v1.UpstreamCode, Message: "missing qq musicu response block", Details: map[string]any{"provider": ProviderID, "op": op, "block": reqKey}}
	}
	var block musicuBlock
	if err := json.Unmarshal(rawBlock, &block); err != nil {
		return &v1.Error{Code: v1.UpstreamCode, Message: "invalid qq musicu block payload", Details: map[string]any{"provider": ProviderID, "op": op}}
	}
	if block.Code != 0 {
		return mapQQError(block.Code, block.Msg, op)
	}
	if out != nil && len(block.Data) > 0 && string(block.Data) != "null" {
		if err := json.Unmarshal(block.Data, out); err != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: "could not decode qq musicu payload", Details: map[string]any{"provider": ProviderID, "op": op}}
		}
	}
	return nil
}

// getCJSON performs a GET request against c.y.qq.com JSON endpoints.
func (p *Provider) getCJSON(ctx context.Context, path string, query url.Values, out any) error {
	params := url.Values{}
	for k, vals := range query {
		for _, v := range vals {
			params.Add(k, v)
		}
	}
	params.Set("format", "json")
	params.Set("inCharset", "utf8")
	params.Set("outCharset", "utf-8")
	if gtk := computeGTK(p.cookie); gtk > 0 {
		params.Set("g_tk", fmt.Sprintf("%d", gtk))
	}

	endpoint := strings.TrimRight(p.cBaseURL, "/") + path
	if encoded := params.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Referer", defaultReferer)
	req.Header.Set("User-Agent", defaultUserAgent)
	if p.cookie != "" {
		req.Header.Set("Cookie", p.cookie)
	}

	body, err := p.doHTTP(req, path)
	if err != nil {
		return err
	}

	var status cAPIEnvelope
	if err := json.Unmarshal(body, &status); err != nil {
		return &v1.Error{Code: v1.UpstreamCode, Message: "invalid JSON from qq", Details: map[string]any{"provider": ProviderID, "path": path}}
	}
	if status.Code != 0 {
		msg := status.Message
		if msg == "" {
			msg = status.Msg
		}
		return mapQQError(status.Code, msg, path)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: "could not decode qq payload", Details: map[string]any{"provider": ProviderID, "path": path}}
		}
	}
	return nil
}

func (p *Provider) doHTTP(req *http.Request, op string) ([]byte, error) {
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq request failed: %v", err), Details: map[string]any{"provider": ProviderID, "op": op}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read qq response", Details: map[string]any{"provider": ProviderID, "op": op}}
	}

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, &v1.Error{Code: v1.RateLimitedCode, Message: "qq rate limited the request", Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op}}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, &v1.Error{Code: v1.AuthRequiredCode, Message: "qq login required", Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op}}
	case resp.StatusCode == http.StatusNotFound:
		return nil, &v1.Error{Code: v1.NotFoundCode, Message: "qq resource not found", Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op}}
	case resp.StatusCode >= 400:
		return nil, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID, "http_status": resp.StatusCode, "op": op}}
	}
	return body, nil
}

func mapQQError(code int, msg, op string) error {
	if msg == "" {
		msg = fmt.Sprintf("qq API error code %d", code)
	}
	details := map[string]any{"provider": ProviderID, "op": op, "upstream_code": code}
	switch code {
	case 1000, 1001, 2005, -100, 401, 104003:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: "qq login required", Details: details}
	case 404, 1004, 100004, 104004:
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	case 429, 100006, 104006, 500001:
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

func cookieUIN(cookie string) string {
	for _, key := range []string{"uin", "musicid", "p_uin", "o_cookie", "wxuin", "qqmusic_uin"} {
		val := extractCookieValue(cookie, key)
		if val == "" {
			continue
		}
		val = strings.TrimLeft(val, "oO")
		val = strings.TrimLeft(val, "0")
		if val != "" {
			return val
		}
	}
	return ""
}

func sessionAuthKey(cookie string) string {
	for _, k := range []string{"qqmusic_key", "qm_keyst", "p_skey", "skey"} {
		if v := extractCookieValue(cookie, k); v != "" {
			return v
		}
	}
	return ""
}

// computeGTK computes QQ Music's standard g_tk token from session key cookies.
func computeGTK(cookie string) int64 {
	key := sessionAuthKey(cookie)
	var hash int64 = 5381
	for i := 0; i < len(key); i++ {
		hash += (hash << 5) + int64(key[i])
	}
	return hash & 0x7fffffff
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

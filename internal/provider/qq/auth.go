package qq

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

const (
	qqQRAppID   = "716027609"
	qqQRDaid    = "383"
	qqQR3rdAid  = "100497308"
	qqQRJumpURL = "https://graph.qq.com/oauth2.0/login_jump"
	qqQRReferer = "https://xui.ptlogin2.qq.com/"
)

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "set MUSIC_CLI_QQ_COOKIE or run platform auth begin for QR handoff",
		}, nil
	}

	var resp struct {
		UIN      string `json:"uin"`
		Nickname string `json:"nickname"`
	}
	if err := p.callMusicu(ctx, "req_user", "music.UserInfo.UserInfoServer", "GetUserInfo", map[string]any{}, &resp); err != nil {
		return v1.AuthState{}, err
	}
	uin := strings.TrimSpace(resp.UIN)
	if uin == "" {
		uin = cookieUIN(p.cookie)
	}
	if uin == "" || (resp.UIN == "" && resp.Nickname == "") {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "qq session expired or anonymous",
		}, nil
	}
	p.cacheUIN(uin)
	desc := fmt.Sprintf("signed in (uin:%s)", uin)
	if resp.Nickname != "" {
		desc = fmt.Sprintf("signed in as %s (uin:%s)", resp.Nickname, uin)
	}
	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "cookie",
		Description: desc,
	}, nil
}

func (p *Provider) Begin(ctx context.Context) (v1.AuthorizationStart, error) {
	params := url.Values{}
	params.Set("appid", qqQRAppID)
	params.Set("e", "2")
	params.Set("l", "M")
	params.Set("s", "3")
	params.Set("d", "72")
	params.Set("v", "4")
	params.Set("t", fmt.Sprintf("0.%d", time.Now().UnixNano()))
	params.Set("daid", qqQRDaid)
	params.Set("pt_3rd_aid", qqQR3rdAid)

	endpoint := strings.TrimRight(p.qrBaseURL, "/") + "/ptqrshow?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Referer", qqQRReferer)
	req.Header.Set("User-Agent", defaultUserAgent)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq qr request failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))

	if resp.StatusCode >= 400 {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq qr returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID}}
	}

	var qrsig string
	for _, c := range resp.Cookies() {
		if c.Name == "qrsig" && c.Value != "" {
			qrsig = c.Value
			break
		}
	}
	if qrsig == "" {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: "missing qrsig cookie from qq ptqrshow", Details: map[string]any{"provider": ProviderID}}
	}

	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "qr",
		Key:        qrsig,
		HandoffURL: endpoint,
	}, nil
}

func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	qrsig := strings.TrimSpace(key)
	if qrsig == "" {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.InvalidArgumentCode, Message: "qr poll key is required", Details: map[string]any{"provider": ProviderID}}
	}

	params := url.Values{}
	params.Set("u1", qqQRJumpURL)
	params.Set("ptqrtoken", strconv.FormatInt(hashQRSig(qrsig), 10))
	params.Set("ptredirect", "0")
	params.Set("h", "1")
	params.Set("t", "1")
	params.Set("g", "1")
	params.Set("from_ui", "1")
	params.Set("ptlang", "2052")
	params.Set("action", fmt.Sprintf("0-0-%d", time.Now().UnixMilli()))
	params.Set("js_ver", "20102616")
	params.Set("js_type", "1")
	params.Set("pt_uistyle", "40")
	params.Set("aid", qqQRAppID)
	params.Set("daid", qqQRDaid)

	endpoint := strings.TrimRight(p.qrBaseURL, "/") + "/ptqrlogin?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Referer", qqQRReferer)
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Cookie", "qrsig="+qrsig)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq qr poll failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read qq qr poll response", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode >= 400 {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq qr poll returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID}}
	}

	args, ok := parsePTUICB(string(body))
	if !ok || len(args) < 5 {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: "unexpected qq ptqrlogin response", Details: map[string]any{"provider": ProviderID}}
	}

	code := args[0]
	msg := args[4]
	switch code {
	case "66":
		return v1.AuthPollResult{Provider: ProviderID, State: "pending", Authorized: false, Description: msg}, nil
	case "67":
		return v1.AuthPollResult{Provider: ProviderID, State: "scanned", Authorized: false, Description: msg}, nil
	case "65":
		return v1.AuthPollResult{Provider: ProviderID, State: "expired", Authorized: false, Description: msg}, nil
	case "0":
		cookieStr := mergeSetCookies(resp.Cookies(), p.cookie)
		if cookieStr != "" {
			p.cookie = cookieStr
			if err := session.Save(ProviderID, cookieStr); err != nil {
				return v1.AuthPollResult{}, &v1.Error{Code: v1.InternalCode, Message: fmt.Sprintf("authorized but failed to save session: %v", err), Details: map[string]any{"provider": ProviderID}}
			}
		}
		return v1.AuthPollResult{Provider: ProviderID, State: "authorized", Authorized: true, Description: "session saved locally"}, nil
	default:
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: msg, Details: map[string]any{"provider": ProviderID, "ptlogin_code": code}}
	}
}

// hashQRSig computes QQ ptlogin2's ptqrtoken hash from qrsig.
func hashQRSig(qrsig string) int64 {
	var e int64
	for i := 0; i < len(qrsig); i++ {
		e += (e << 5) + int64(qrsig[i])
	}
	return e & 0x7fffffff
}

// parsePTUICB extracts single-quoted string arguments from ptuiCB('a','b',...).
func parsePTUICB(body string) ([]string, bool) {
	start := strings.Index(body, "ptuiCB(")
	if start < 0 {
		return nil, false
	}
	rest := body[start+len("ptuiCB("):]
	end := strings.LastIndex(rest, ")")
	if end < 0 {
		return nil, false
	}
	inner := rest[:end]

	var args []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if ch == '\'' {
			if inQuote {
				args = append(args, cur.String())
				cur.Reset()
				inQuote = false
			} else {
				inQuote = true
			}
			continue
		}
		if inQuote {
			cur.WriteByte(ch)
		}
	}
	return args, len(args) > 0
}

func mergeSetCookies(cookies []*http.Cookie, existing string) string {
	vals := map[string]string{}
	for _, part := range strings.Split(existing, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	for _, c := range cookies {
		if c.Name != "" && c.Value != "" {
			vals[c.Name] = c.Value
		}
	}
	if len(vals) == 0 {
		return ""
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+vals[k])
	}
	return strings.Join(parts, "; ")
}

func (p *Provider) requireUIN(ctx context.Context) (string, error) {
	p.uidMu.Lock()
	if p.uidSet {
		uid := p.uidVal
		p.uidMu.Unlock()
		return uid, nil
	}
	p.uidMu.Unlock()

	if !p.hasSession() {
		return "", &v1.Error{Code: v1.AuthRequiredCode, Message: "qq login required", Details: map[string]any{"provider": ProviderID}}
	}
	if uin := cookieUIN(p.cookie); uin != "" {
		p.cacheUIN(uin)
		return uin, nil
	}

	var resp struct {
		UIN string `json:"uin"`
	}
	if err := p.callMusicu(ctx, "req_user", "music.UserInfo.UserInfoServer", "GetUserInfo", map[string]any{}, &resp); err != nil {
		return "", err
	}
	uin := strings.TrimSpace(resp.UIN)
	if uin == "" {
		return "", &v1.Error{Code: v1.AuthRequiredCode, Message: "qq session expired", Details: map[string]any{"provider": ProviderID}}
	}
	p.cacheUIN(uin)
	return uin, nil
}

func (p *Provider) cacheUIN(uin string) {
	p.uidMu.Lock()
	p.uidVal = uin
	p.uidSet = true
	p.uidMu.Unlock()
}

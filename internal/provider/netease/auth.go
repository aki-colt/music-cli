package netease

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "set MUSIC_CLI_NETEASE_COOKIE or run platform auth begin for QR handoff",
		}, nil
	}
	var resp struct {
		Account *struct {
			ID int64 `json:"id"`
		} `json:"account"`
		Profile *struct {
			UserID   int64  `json:"userId"`
			Nickname string `json:"nickname"`
		} `json:"profile"`
	}
	if err := p.postWeAPI(ctx, "/weapi/nuser/account/get", map[string]any{}, &resp); err != nil {
		return v1.AuthState{}, err
	}
	if resp.Profile == nil || resp.Profile.UserID == 0 {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "netease session expired or anonymous",
		}, nil
	}
	p.cacheUID(resp.Profile.UserID)
	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "cookie",
		Description: fmt.Sprintf("signed in as %s (uid:%d)", resp.Profile.Nickname, resp.Profile.UserID),
	}, nil
}

func (p *Provider) Begin(ctx context.Context) (v1.AuthorizationStart, error) {
	form := url.Values{}
	form.Set("type", "3")
	body, _, err := p.postQRForm(ctx, "/api/login/qrcode/unikey", form)
	if err != nil {
		return v1.AuthorizationStart{}, err
	}
	var resp struct {
		Code   int    `json:"code"`
		Unikey string `json:"unikey"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: "invalid json from qr unikey"}
	}
	if resp.Code != 200 || resp.Unikey == "" {
		return v1.AuthorizationStart{}, mapAPIError(apiEnvelope{Code: resp.Code}, "/api/login/qrcode/unikey")
	}
	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "qr",
		Key:        resp.Unikey,
		HandoffURL: "https://music.163.com/login?codekey=" + url.QueryEscape(resp.Unikey),
	}, nil
}

func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	form := url.Values{}
	form.Set("key", strings.TrimSpace(key))
	form.Set("type", "3")
	body, cookies, err := p.postQRForm(ctx, "/api/login/qrcode/client/login", form)
	if err != nil {
		return v1.AuthPollResult{}, err
	}
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Cookie  string `json:"cookie"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: "invalid json from qr poll"}
	}

	switch payload.Code {
	case 800:
		return v1.AuthPollResult{Provider: ProviderID, State: "expired", Authorized: false, Description: payload.Message}, nil
	case 801:
		return v1.AuthPollResult{Provider: ProviderID, State: "pending", Authorized: false, Description: payload.Message}, nil
	case 802:
		return v1.AuthPollResult{Provider: ProviderID, State: "scanned", Authorized: false, Description: payload.Message}, nil
	case 803:
		cookieStr := mergeSetCookies(cookies, payload.Cookie)
		if cookieStr != "" {
			p.cookie = cookieStr
			if err := session.Save(ProviderID, cookieStr); err != nil {
				return v1.AuthPollResult{}, &v1.Error{Code: v1.InternalCode, Message: fmt.Sprintf("authorized but failed to save session: %v", err)}
			}
		}
		return v1.AuthPollResult{Provider: ProviderID, State: "authorized", Authorized: true, Description: "session saved locally"}, nil
	default:
		return v1.AuthPollResult{}, mapAPIError(apiEnvelope{Code: payload.Code, Message: payload.Message}, "/api/login/qrcode/client/login")
	}
}

func (p *Provider) postQRForm(ctx context.Context, path string, form url.Values) ([]byte, []*http.Cookie, error) {
	base := p.qrBaseURL
	if base == "" {
		base = p.baseURL
	}
	endpoint := strings.TrimRight(base, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, nil, &v1.Error{Code: v1.InternalCode, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", defaultReferer)
	req.Header.Set("User-Agent", desktopUserAgent)
	req.Header.Set("X-Real-IP", "211.161.244.70")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, nil, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("netease qr request failed: %v", err)}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read qr response"}
	}
	if resp.StatusCode >= 400 {
		return nil, nil, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("netease qr returned HTTP %d", resp.StatusCode)}
	}
	return body, resp.Cookies(), nil
}

func mergeSetCookies(cookies []*http.Cookie, fallback string) string {
	vals := map[string]string{}
	for _, part := range strings.Split(fallback, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && k != "" && v != "" {
			vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	for _, c := range cookies {
		if c.Name != "" && c.Value != "" {
			vals[c.Name] = c.Value
		}
	}
	parts := make([]string, 0, len(vals))
	for k, v := range vals {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

func (p *Provider) currentUserID(ctx context.Context) (int64, error) {
	p.uidMu.Lock()
	if p.uidSet {
		uid := p.uidVal
		p.uidMu.Unlock()
		return uid, nil
	}
	p.uidMu.Unlock()

	if !p.hasSession() {
		return 0, &v1.Error{Code: v1.AuthRequiredCode, Message: "netease login required", Details: map[string]any{"provider": ProviderID}}
	}
	var resp struct {
		Account *struct {
			ID int64 `json:"id"`
		} `json:"account"`
		Profile *struct {
			UserID int64 `json:"userId"`
		} `json:"profile"`
	}
	if err := p.postWeAPI(ctx, "/weapi/nuser/account/get", map[string]any{}, &resp); err != nil {
		return 0, err
	}
	var uid int64
	if resp.Profile != nil && resp.Profile.UserID > 0 {
		uid = resp.Profile.UserID
	} else if resp.Account != nil && resp.Account.ID > 0 {
		uid = resp.Account.ID
	}
	if uid == 0 {
		return 0, &v1.Error{Code: v1.AuthRequiredCode, Message: "netease session expired", Details: map[string]any{"provider": ProviderID}}
	}
	p.cacheUID(uid)
	return uid, nil
}

func (p *Provider) cacheUID(uid int64) {
	p.uidMu.Lock()
	p.uidVal = uid
	p.uidSet = true
	p.uidMu.Unlock()
}

package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

const (
	// Public WeChat OAuth AppID embedded in QQ Music's official web login page (y.qq.com);
	// not a private credential or user secret.
	qqWXAppID       = "wx48db31d50e334801"
	qqWXRedirectURI = "https://y.qq.com/portal/wx_redirect.html?login_type=2&surl=https://y.qq.com/"
)

var (
	wxUUIDPatterns = []*regexp.Regexp{
		regexp.MustCompile(`connect/l/qrconnect\?uuid=([A-Za-z0-9_-]+)`),
		regexp.MustCompile(`window\.QRLogin\.uuid\s*=\s*"([^"]+)"`),
		regexp.MustCompile(`/connect/qrcode/([A-Za-z0-9_-]+)`),
	}
	wxErrCodeRe = regexp.MustCompile(`wx_errcode\s*=\s*'?([0-9]+)'?`)
	wxCodeRe    = regexp.MustCompile(`wx_code\s*=\s*["']([^"']*)["']`)
)

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "set MUSIC_CLI_QQ_COOKIE or run platform auth begin for WeChat QR handoff",
		}, nil
	}

	var resp struct {
		UIN      string `json:"uin"`
		Nickname string `json:"nickname"`
	}
	if err := p.callMusicu(ctx, "req_user", "music.UserInfo.UserInfoServer", "GetUserInfo", map[string]any{}, &resp); err != nil {
		// Fall back to cookie-based UIN verification if GetUserInfo is unavailable for WeChat logins.
		if uin := cookieUIN(p.cookie); uin != "" {
			p.cacheUIN(uin)
			return v1.AuthState{
				Provider:    ProviderID,
				Status:      v1.Available,
				Method:      "cookie",
				Description: fmt.Sprintf("signed in (uin:%s)", uin),
			}, nil
		}
		return v1.AuthState{}, err
	}
	uin := strings.TrimSpace(resp.UIN)
	if uin == "" {
		uin = cookieUIN(p.cookie)
	}
	if uin == "" {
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

// Begin starts a QQ Music WeChat QR login session and returns the scannable QR image URL.
func (p *Provider) Begin(ctx context.Context) (v1.AuthorizationStart, error) {
	state := fmt.Sprintf("music-cli-%d", time.Now().UnixNano())
	params := url.Values{}
	params.Set("appid", qqWXAppID)
	params.Set("redirect_uri", qqWXRedirectURI)
	params.Set("response_type", "code")
	params.Set("scope", "snsapi_login")
	params.Set("state", state)
	params.Set("href", "https://y.qq.com/mediastyle/music_v17/src/css/popup_wechat.css#wechat_redirect")

	endpoint := strings.TrimRight(p.qrBaseURL, "/") + "/connect/qrconnect?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Referer", defaultReferer)
	req.Header.Set("User-Agent", defaultUserAgent)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq wx qr connect failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read qq wx qr response", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode >= 400 {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq wx qr returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID}}
	}

	uuid := parseWXQRUUID(string(body))
	if uuid == "" {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: "missing uuid in qq wechat qrconnect response", Details: map[string]any{"provider": ProviderID}}
	}

	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "wechat_qr",
		Key:        uuid,
		HandoffURL: strings.TrimRight(p.qrBaseURL, "/") + "/connect/qrcode/" + url.PathEscape(uuid),
	}, nil
}

// Poll checks the WeChat QR login status and exchanges the auth code for QQ Music cookies.
func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	uuid := strings.TrimSpace(key)
	if uuid == "" {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.InvalidArgumentCode, Message: "qr poll key is required", Details: map[string]any{"provider": ProviderID}}
	}

	params := url.Values{}
	params.Set("uuid", uuid)
	params.Set("_", strconv.FormatInt(time.Now().UnixMilli(), 10))
	endpoint := strings.TrimRight(p.wxPollBaseURL, "/") + "/connect/l/qrconnect?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Referer", strings.TrimRight(p.qrBaseURL, "/")+"/connect/qrconnect")
	req.Header.Set("User-Agent", defaultUserAgent)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq wx qr poll failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read qq wx qr poll response", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode >= 400 {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq wx qr poll returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID}}
	}

	errCode, wxCode := parseWXQRCheck(string(body))
	switch errCode {
	case "408":
		return v1.AuthPollResult{Provider: ProviderID, State: "pending", Authorized: false, Description: "waiting for WeChat scan"}, nil
	case "404":
		return v1.AuthPollResult{Provider: ProviderID, State: "scanned", Authorized: false, Description: "scanned; waiting for confirmation in WeChat"}, nil
	case "402", "403", "500":
		return v1.AuthPollResult{Provider: ProviderID, State: "expired", Authorized: false, Description: "qr code expired or canceled"}, nil
	case "405":
		if wxCode == "" {
			return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: "wechat auth code missing", Details: map[string]any{"provider": ProviderID}}
		}
		cookieStr, err := p.exchangeWXCode(ctx, wxCode)
		if err != nil {
			return v1.AuthPollResult{}, err
		}
		p.cookie = cookieStr
		if err := session.Save(ProviderID, cookieStr); err != nil {
			return v1.AuthPollResult{}, &v1.Error{Code: v1.InternalCode, Message: fmt.Sprintf("authorized but failed to save session: %v", err), Details: map[string]any{"provider": ProviderID}}
		}
		return v1.AuthPollResult{Provider: ProviderID, State: "authorized", Authorized: true, Description: "session saved locally"}, nil
	default:
		return v1.AuthPollResult{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("unexpected wechat qr status %q", errCode), Details: map[string]any{"provider": ProviderID, "wx_errcode": errCode}}
	}
}

func (p *Provider) exchangeWXCode(ctx context.Context, wxCode string) (string, error) {
	payload, err := json.Marshal(map[string]any{
		"comm": map[string]any{
			"tmeAppID":     "qqmusic",
			"tmeLoginType": "1",
			"g_tk":         5381,
			"platform":     "yqq",
			"ct":           24,
			"cv":           0,
		},
		"req": map[string]any{
			"module": "music.login.LoginServer",
			"method": "Login",
			"param": map[string]string{
				"strAppid": qqWXAppID,
				"code":     wxCode,
			},
		},
	})
	if err != nil {
		return "", &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}

	endpoint := strings.TrimRight(p.musicuBaseURL, "/") + "/cgi-bin/musicu.fcg"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return "", &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Referer", qqWXRedirectURI)
	req.Header.Set("Origin", "https://y.qq.com")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", "login_type=2")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq login exchange failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: "failed to read qq login exchange response", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode >= 400 {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq login exchange returned HTTP %d", resp.StatusCode), Details: map[string]any{"provider": ProviderID}}
	}

	var parsed struct {
		Code int `json:"code"`
		Req  struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		} `json:"req"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: "invalid json from qq login exchange", Details: map[string]any{"provider": ProviderID}}
	}
	if parsed.Code != 0 || parsed.Req.Code != 0 {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("qq login exchange error: code=%d req_code=%d", parsed.Code, parsed.Req.Code), Details: map[string]any{"provider": ProviderID}}
	}

	vals := map[string]string{"login_type": "2"}
	for _, c := range resp.Cookies() {
		if c.Name != "" && c.Value != "" {
			vals[c.Name] = c.Value
		}
	}
	pick := func(keys ...string) string {
		for _, k := range keys {
			switch v := parsed.Req.Data[k].(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case float64:
				if v > 0 {
					return strconv.FormatInt(int64(v), 10)
				}
			}
		}
		return ""
	}
	if id := pick("musicid", "musicId", "userid", "user_id", "uin"); id != "" {
		vals["uin"] = id
		vals["wxuin"] = id
		vals["musicid"] = id
		vals["qqmusic_uin"] = id
	}
	if key := pick("musickey", "music_key", "qqmusic_key", "qm_keyst", "strMusicKey"); key != "" {
		vals["musickey"] = key
		vals["qqmusic_key"] = key
		vals["qm_keyst"] = key
	}
	if openid := pick("openid", "openId", "wxopenid", "strOpenid"); openid != "" {
		vals["wxopenid"] = openid
	}
	if vals["qm_keyst"] == "" && vals["qqmusic_key"] == "" {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: "qq login exchange did not return musickey", Details: map[string]any{"provider": ProviderID}}
	}
	return joinCookieMap(vals), nil
}

func parseWXQRUUID(raw string) string {
	for _, re := range wxUUIDPatterns {
		if m := re.FindStringSubmatch(raw); len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

func parseWXQRCheck(raw string) (code, wxCode string) {
	if m := wxErrCodeRe.FindStringSubmatch(raw); len(m) > 1 {
		code = strings.TrimSpace(m[1])
	}
	if m := wxCodeRe.FindStringSubmatch(raw); len(m) > 1 {
		wxCode = strings.TrimSpace(m[1])
	}
	return code, wxCode
}

func joinCookieMap(vals map[string]string) string {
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
	if p.uidSet && p.uidVal != "" {
		uin := p.uidVal
		p.uidMu.Unlock()
		return uin, nil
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

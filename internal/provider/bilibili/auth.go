package bilibili

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

// Status verifies the current Bilibili session via /x/web-interface/nav.
func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "set MUSIC_CLI_BILIBILI_COOKIE or run platform auth begin for Bilibili QR login",
		}, nil
	}

	nav, err := p.fetchNavRaw(ctx)
	if err != nil {
		return v1.AuthState{}, err
	}
	if nav.WBIImg.ImgURL != "" && nav.WBIImg.SubURL != "" {
		p.cacheWBIFromURLs(nav.WBIImg.ImgURL, nav.WBIImg.SubURL)
	}
	if !nav.IsLogin || nav.Mid <= 0 {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "bilibili session expired or not logged in",
		}, nil
	}

	p.cacheMID(nav.Mid)
	desc := fmt.Sprintf("signed in (mid:%d)", nav.Mid)
	if strings.TrimSpace(nav.Uname) != "" {
		desc = fmt.Sprintf("signed in as %s (mid:%d)", strings.TrimSpace(nav.Uname), nav.Mid)
	}
	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "cookie",
		Description: desc,
	}, nil
}

// Begin starts an official Bilibili Passport Web QR login session.
func (p *Provider) Begin(ctx context.Context) (v1.AuthorizationStart, error) {
	const op = "/x/passport-login/web/qrcode/generate"
	endpoint := strings.TrimRight(p.passportBaseURL, "/") + op
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	p.applyHeaders(req)

	body, _, err := p.doHTTP(req, op)
	if err != nil {
		return v1.AuthorizationStart{}, err
	}

	var data struct {
		URL       string `json:"url"`
		QRCodeKey string `json:"qrcode_key"`
	}
	if err := decodeBiliEnvelope(body, op, &data); err != nil {
		return v1.AuthorizationStart{}, err
	}
	if strings.TrimSpace(data.URL) == "" || strings.TrimSpace(data.QRCodeKey) == "" {
		return v1.AuthorizationStart{}, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "bilibili qr generate response missing url or qrcode_key",
			Details: map[string]any{"provider": ProviderID, "op": op},
		}
	}

	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "bilibili_qr",
		Key:        data.QRCodeKey,
		HandoffURL: data.URL,
	}, nil
}

// Poll checks the status of a Bilibili Passport Web QR login session and
// persists session cookies locally once authorized.
func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	qrcodeKey := strings.TrimSpace(key)
	if qrcodeKey == "" {
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "qr poll key is required",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	const op = "/x/passport-login/web/qrcode/poll"
	params := url.Values{}
	params.Set("qrcode_key", qrcodeKey)
	endpoint := strings.TrimRight(p.passportBaseURL, "/") + op + "?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	p.applyHeaders(req)

	body, headers, err := p.doHTTP(req, op)
	if err != nil {
		return v1.AuthPollResult{}, err
	}

	var data struct {
		URL          string `json:"url"`
		RefreshToken string `json:"refresh_token"`
		Timestamp    int64  `json:"timestamp"`
		Code         int    `json:"code"`
		Message      string `json:"message"`
	}
	if err := decodeBiliEnvelope(body, op, &data); err != nil {
		return v1.AuthPollResult{}, err
	}

	switch data.Code {
	case 86101:
		return v1.AuthPollResult{
			Provider:    ProviderID,
			State:       "pending",
			Authorized:  false,
			Description: "waiting for Bilibili app scan",
		}, nil
	case 86090:
		return v1.AuthPollResult{
			Provider:    ProviderID,
			State:       "scanned",
			Authorized:  false,
			Description: "scanned; waiting for confirmation",
		}, nil
	case 86038:
		return v1.AuthPollResult{
			Provider:    ProviderID,
			State:       "expired",
			Authorized:  false,
			Description: "qr code expired",
		}, nil
	case 0:
		cookieStr := collectSessionCookies(headers, data.URL)
		if cookieStr == "" {
			return v1.AuthPollResult{}, &v1.Error{
				Code:    v1.UpstreamCode,
				Message: "bilibili qr login succeeded but returned no session cookies",
				Details: map[string]any{"provider": ProviderID, "op": op},
			}
		}
		p.setCookie(cookieStr)
		if err := session.Save(ProviderID, cookieStr); err != nil {
			return v1.AuthPollResult{}, &v1.Error{
				Code:    v1.InternalCode,
				Message: fmt.Sprintf("failed to save bilibili session: %v", err),
				Details: map[string]any{"provider": ProviderID},
			}
		}
		return v1.AuthPollResult{
			Provider:    ProviderID,
			State:       "authorized",
			Authorized:  true,
			Description: "authorized; session saved",
		}, nil
	default:
		msg := strings.TrimSpace(data.Message)
		if msg == "" {
			msg = fmt.Sprintf("bilibili qr poll returned code %d", data.Code)
		}
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: msg,
			Details: map[string]any{"provider": ProviderID, "op": op, "upstream_code": data.Code},
		}
	}
}

func collectSessionCookies(headers http.Header, callbackURL string) string {
	wanted := map[string]bool{
		"SESSDATA":          true,
		"bili_jct":          true,
		"DedeUserID":        true,
		"DedeUserID__ckMd5": true,
		"buvid3":            true,
	}
	jar := make(map[string]string)

	// Parse Set-Cookie headers first.
	dummyResp := &http.Response{Header: headers}
	for _, c := range dummyResp.Cookies() {
		if wanted[c.Name] && strings.TrimSpace(c.Value) != "" {
			jar[c.Name] = strings.TrimSpace(c.Value)
		}
	}

	// Fall back to query parameters embedded in data.url if any cookie is missing.
	if callbackURL != "" {
		if u, err := url.Parse(callbackURL); err == nil {
			q := u.Query()
			for name := range wanted {
				if _, exists := jar[name]; !exists {
					if v := strings.TrimSpace(q.Get(name)); v != "" {
						jar[name] = v
					}
				}
			}
		}
	}

	if len(jar) == 0 {
		return ""
	}
	keys := make([]string, 0, len(jar))
	for k := range jar {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+jar[k])
	}
	return strings.Join(parts, "; ")
}

func (p *Provider) cacheMID(mid int64) {
	if mid <= 0 {
		return
	}
	p.midMu.Lock()
	p.midVal = mid
	p.midSet = true
	p.midMu.Unlock()
}

func (p *Provider) requireMID(ctx context.Context) (int64, error) {
	if !p.hasSession() {
		return 0, &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "bilibili login required",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	p.midMu.Lock()
	if p.midSet && p.midVal > 0 {
		mid := p.midVal
		p.midMu.Unlock()
		return mid, nil
	}
	p.midMu.Unlock()

	if rawID := extractCookieValue(p.getCookie(), "DedeUserID"); rawID != "" {
		if parsed, err := strconv.ParseInt(rawID, 10, 64); err == nil && parsed > 0 {
			p.cacheMID(parsed)
			return parsed, nil
		}
	}

	nav, err := p.fetchNavRaw(ctx)
	if err != nil {
		return 0, err
	}
	if !nav.IsLogin || nav.Mid <= 0 {
		return 0, &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "bilibili login required",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	p.cacheMID(nav.Mid)
	return nav.Mid, nil
}

func (p *Provider) requireCSRF() (string, error) {
	csrf := extractCookieValue(p.getCookie(), "bili_jct")
	if csrf == "" {
		return "", &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "bilibili bili_jct cookie required for write operations",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return csrf, nil
}

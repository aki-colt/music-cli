package spotify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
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
	webPlayerUserAgent   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36"
	webSearchOperation   = "searchDesktop"
	webSearchPersistedID = "fcad5a3e0d5af727fb76966f06971c19cfa2275e6ff7671196753e008611873c"
	webPlayerTokenTTL    = 45 * time.Minute
)

type totpSecret struct {
	version int
	values  []byte
}

// Known Spotify Web Player TOTP secrets ordered newest-first.
var webPlayerTOTPSecrets = []totpSecret{
	{
		version: 61,
		values: []byte{
			44, 55, 47, 42, 70, 40, 34, 114, 76, 74, 50, 111, 120, 97,
			75, 76, 94, 102, 43, 69, 49, 120, 118, 80, 64, 78,
		},
	},
	{
		version: 60,
		values: []byte{
			79, 109, 69, 123, 90, 65, 46, 74, 94, 34, 58, 48, 70, 71,
			92, 85, 122, 63, 91, 64, 87, 87,
		},
	},
	{
		version: 59,
		values: []byte{
			123, 105, 79, 70, 110, 59, 52, 125, 60, 49, 80, 70, 89, 75,
			80, 86, 63, 53, 123, 37, 117, 49, 52, 93, 77, 62, 47, 86,
			48, 104, 68, 72,
		},
	},
}

type webPlayerAuth struct {
	accessToken   string
	clientToken   string
	clientVersion string
	deviceID      string
	cookie        string
	isUser        bool
	expiresAt     time.Time
}

func (p *Provider) ensureWebPlayerAuth(ctx context.Context, requireUser bool) (*webPlayerAuth, error) {
	if requireUser && !p.hasSession() {
		return nil, &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify sp_dc cookie required; set MUSIC_CLI_SPOTIFY_COOKIE or run platform auth begin",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	p.authMu.Lock()
	defer p.authMu.Unlock()

	if p.webAuth != nil && time.Now().Add(2*time.Minute).Before(p.webAuth.expiresAt) {
		if !requireUser || p.webAuth.isUser {
			return p.webAuth, nil
		}
	}

	auth, err := p.fetchWebPlayerAuthLocked(ctx, requireUser)
	if err != nil {
		return nil, err
	}
	p.webAuth = auth
	return auth, nil
}

func (p *Provider) invalidateWebPlayerAuth() {
	p.authMu.Lock()
	p.webAuth = nil
	p.authMu.Unlock()
}

func (p *Provider) fetchWebPlayerAuthLocked(ctx context.Context, requireUser bool) (*webPlayerAuth, error) {
	deviceID, clientVersion, err := p.fetchWebPlayerBootstrap(ctx)
	if err != nil {
		return nil, err
	}

	cookieHeader := "sp_t=" + deviceID
	if spDC := extractSPDC(p.cookie); spDC != "" {
		cookieHeader = "sp_dc=" + spDC + "; " + cookieHeader
	}

	var lastErr error
	for _, secret := range webPlayerTOTPSecrets {
		code := generateSpotifyTOTP(secret.values, time.Now())
		tok, err := p.fetchWebPlayerToken(ctx, cookieHeader, secret.version, code)
		if err != nil {
			lastErr = err
			continue
		}
		if requireUser && tok.IsAnonymous {
			return nil, &v1.Error{
				Code:    v1.AuthRequiredCode,
				Message: "spotify sp_dc cookie expired or invalid",
				Details: map[string]any{"provider": ProviderID},
			}
		}
		clientToken, err := p.fetchWebPlayerClientToken(ctx, cookieHeader, clientVersion, tok.ClientID, deviceID)
		if err != nil {
			return nil, err
		}
		expiresAt := time.Now().Add(webPlayerTokenTTL)
		if tok.AccessTokenExpirationTimestampMs > 0 {
			if exp := time.UnixMilli(tok.AccessTokenExpirationTimestampMs); exp.After(time.Now().Add(time.Minute)) {
				expiresAt = exp
			}
		}
		return &webPlayerAuth{
			accessToken:   tok.AccessToken,
			clientToken:   clientToken,
			clientVersion: clientVersion,
			deviceID:      deviceID,
			cookie:        cookieHeader,
			isUser:        !tok.IsAnonymous,
			expiresAt:     expiresAt,
		}, nil
	}

	if lastErr == nil {
		lastErr = errors.New("no TOTP secret succeeded")
	}
	return nil, &v1.Error{
		Code:    v1.UpstreamCode,
		Message: fmt.Sprintf("spotify web player auth failed: %v", lastErr),
		Details: map[string]any{"provider": ProviderID},
	}
}

func (p *Provider) fetchWebPlayerBootstrap(ctx context.Context) (deviceID, clientVersion string, err error) {
	endpoint := strings.TrimRight(p.openBaseURL, "/") + "/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("User-Agent", webPlayerUserAgent)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", "", &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("spotify bootstrap failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", "", &v1.Error{Code: v1.UpstreamCode, Message: "failed to read spotify bootstrap page", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode >= 400 {
		return "", "", mapHTTPError(resp, body, "/")
	}

	for _, c := range resp.Cookies() {
		if c.Name == "sp_t" && strings.TrimSpace(c.Value) != "" {
			deviceID = strings.TrimSpace(c.Value)
			break
		}
	}
	if deviceID == "" {
		deviceID = randomUUID()
	}
	clientVersion = parseAppServerClientVersion(string(body))
	if clientVersion == "" {
		return "", "", &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "spotify web player bootstrap missing clientVersion",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return deviceID, clientVersion, nil
}

type webPlayerTokenResponse struct {
	AccessToken                      string `json:"accessToken"`
	ClientID                         string `json:"clientId"`
	IsAnonymous                      bool   `json:"isAnonymous"`
	AccessTokenExpirationTimestampMs int64  `json:"accessTokenExpirationTimestampMs"`
}

func (p *Provider) fetchWebPlayerToken(ctx context.Context, cookieHeader string, totpVer int, totp string) (*webPlayerTokenResponse, error) {
	q := url.Values{}
	q.Set("reason", "init")
	q.Set("productType", "web-player")
	q.Set("totp", totp)
	q.Set("totpVer", strconv.Itoa(totpVer))
	q.Set("totpServer", totp)

	endpoint := strings.TrimRight(p.openBaseURL, "/") + "/api/token?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	p.setWebPlayerCommonHeaders(req)
	req.Header.Set("Cookie", cookieHeader)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, mapHTTPError(resp, body, "/api/token")
	}
	var out webPlayerTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode web player token: %w", err)
	}
	if strings.TrimSpace(out.AccessToken) == "" || strings.TrimSpace(out.ClientID) == "" {
		return nil, errors.New("incomplete web player token response")
	}
	return &out, nil
}

func (p *Provider) fetchWebPlayerClientToken(ctx context.Context, cookieHeader, clientVersion, clientID, deviceID string) (string, error) {
	payload, err := json.Marshal(map[string]any{
		"client_data": map[string]any{
			"client_version": clientVersion,
			"client_id":      clientID,
			"js_sdk_data": map[string]any{
				"device_brand": "unknown",
				"device_model": "unknown",
				"os":           "windows",
				"os_version":   "NT 10.0",
				"device_id":    deviceID,
				"device_type":  "computer",
			},
		},
	})
	if err != nil {
		return "", &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}

	endpoint := strings.TrimRight(p.clientTokenBaseURL, "/") + "/v1/clienttoken"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	p.setWebPlayerCommonHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookieHeader)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("spotify clienttoken failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: "failed to read spotify clienttoken response", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode >= 400 {
		return "", mapHTTPError(resp, body, "/v1/clienttoken")
	}

	var parsed struct {
		GrantedToken struct {
			Token string `json:"token"`
		} `json:"granted_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: "invalid spotify clienttoken payload", Details: map[string]any{"provider": ProviderID}}
	}
	token := strings.TrimSpace(parsed.GrantedToken.Token)
	if token == "" {
		return "", &v1.Error{Code: v1.UpstreamCode, Message: "empty spotify clienttoken", Details: map[string]any{"provider": ProviderID}}
	}
	return token, nil
}

func (p *Provider) setWebPlayerCommonHeaders(req *http.Request) {
	openOrigin := strings.TrimRight(p.openBaseURL, "/")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Origin", openOrigin)
	req.Header.Set("Referer", openOrigin+"/")
	req.Header.Set("User-Agent", webPlayerUserAgent)
}

func (p *Provider) setWebPlayerAuthHeaders(req *http.Request, auth *webPlayerAuth) {
	p.setWebPlayerCommonHeaders(req)
	req.Header.Set("Authorization", "Bearer "+auth.accessToken)
	req.Header.Set("Client-Token", auth.clientToken)
	req.Header.Set("Spotify-App-Version", auth.clientVersion)
	if auth.cookie != "" {
		req.Header.Set("Cookie", auth.cookie)
	}
}

func generateSpotifyTOTP(secret []byte, at time.Time) string {
	var keyBuilder strings.Builder
	for i, v := range secret {
		keyBuilder.WriteString(strconv.Itoa(int(v ^ byte(i%33+9))))
	}
	counter := uint64(at.Unix() / 30)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, []byte(keyBuilder.String()))
	_, _ = mac.Write(msg[:])
	digest := mac.Sum(nil)
	off := digest[len(digest)-1] & 0x0f
	val := binary.BigEndian.Uint32(digest[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", val%1_000_000)
}

func parseAppServerClientVersion(doc string) string {
	const marker = `<script id="appServerConfig" type="text/plain">`
	start := strings.Index(doc, marker)
	if start < 0 {
		return ""
	}
	start += len(marker)
	end := strings.Index(doc[start:], "</script>")
	if end < 0 {
		return ""
	}
	encoded := strings.TrimSpace(doc[start : start+end])
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	var cfg struct {
		ClientVersion string `json:"clientVersion"`
	}
	if err := json.Unmarshal(decoded, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.ClientVersion)
}

func extractSPDC(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "=") {
		return trimmed
	}
	for _, part := range strings.Split(trimmed, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(k) == "sp_dc" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

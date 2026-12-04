package spotify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const oauthScopes = "user-read-private user-library-read user-library-modify playlist-read-private playlist-read-collaborative playlist-modify-public playlist-modify-private user-read-recently-played user-top-read"

type spUserProfile struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasToken() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "oauth2_bearer",
			Description: "set MUSIC_CLI_SPOTIFY_TOKEN or run platform auth begin for OAuth 2.0 handoff",
		}, nil
	}

	var profile spUserProfile
	if err := p.doJSON(ctx, http.MethodGet, "/me", nil, nil, &profile); err != nil {
		var apiErr *v1.Error
		if errors.As(err, &apiErr) && apiErr.Code == v1.AuthRequiredCode {
			return v1.AuthState{
				Provider:    ProviderID,
				Status:      v1.RequiresAuth,
				Method:      "oauth2_bearer",
				Description: "spotify access token expired or invalid",
			}, nil
		}
		return v1.AuthState{}, err
	}
	if profile.ID == "" {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "oauth2_bearer",
			Description: "spotify user profile unavailable",
		}, nil
	}

	p.cacheUserID(profile.ID)
	label := profile.DisplayName
	if label == "" {
		label = profile.ID
	}
	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "oauth2_bearer",
		Description: fmt.Sprintf("signed in as %s (%s)", label, profile.ID),
	}, nil
}

// Begin generates an OAuth 2.0 Authorization Code with PKCE (S256) URL for user handoff.
func (p *Provider) Begin(context.Context) (v1.AuthorizationStart, error) {
	if strings.TrimSpace(p.clientID) == "" {
		return v1.AuthorizationStart{}, &v1.Error{
			Code:    v1.NotConfiguredCode,
			Message: "MUSIC_CLI_SPOTIFY_CLIENT_ID is required to begin Spotify OAuth authorization",
			Details: map[string]any{"provider": ProviderID, "env": EnvClientID},
		}
	}

	verifier, err := randomBase64URL(32)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.InternalCode, Message: "failed to generate PKCE verifier"}
	}
	state, err := randomBase64URL(16)
	if err != nil {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.InternalCode, Message: "failed to generate OAuth state"}
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	params := url.Values{}
	params.Set("client_id", p.clientID)
	params.Set("response_type", "code")
	params.Set("redirect_uri", p.redirectURI)
	params.Set("scope", oauthScopes)
	params.Set("state", state)
	params.Set("code_challenge_method", "S256")
	params.Set("code_challenge", challenge)

	handoffURL := strings.TrimRight(p.authBaseURL, "/") + "/authorize?" + params.Encode()
	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "oauth2_pkce",
		Key:        state,
		HandoffURL: handoffURL,
	}, nil
}

func (p *Provider) currentUserID(ctx context.Context) (string, error) {
	p.userMu.Lock()
	if p.userSet {
		uid := p.userID
		p.userMu.Unlock()
		return uid, nil
	}
	p.userMu.Unlock()

	var profile spUserProfile
	if err := p.doJSON(ctx, http.MethodGet, "/me", nil, nil, &profile); err != nil {
		return "", err
	}
	if profile.ID == "" {
		return "", &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify user profile unavailable",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	p.cacheUserID(profile.ID)
	return profile.ID, nil
}

func (p *Provider) cacheUserID(uid string) {
	p.userMu.Lock()
	p.userID = uid
	p.userSet = true
	p.userMu.Unlock()
}

func randomBase64URL(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

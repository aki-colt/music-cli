package spotify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

type spUserProfile struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "web_cookie",
			Description: "sign in at https://open.spotify.com/ and pass your sp_dc cookie to platform auth poll <sp_dc> or set MUSIC_CLI_SPOTIFY_COOKIE",
		}, nil
	}

	var profile spUserProfile
	if err := p.doJSON(ctx, http.MethodGet, "/me", nil, nil, &profile); err != nil {
		var apiErr *v1.Error
		if errors.As(err, &apiErr) && apiErr.Code == v1.AuthRequiredCode {
			return v1.AuthState{
				Provider:    ProviderID,
				Status:      v1.RequiresAuth,
				Method:      "web_cookie",
				Description: "spotify sp_dc cookie expired or invalid",
			}, nil
		}
		return v1.AuthState{}, err
	}
	if profile.ID == "" {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "web_cookie",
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
		Method:      "web_cookie",
		Description: fmt.Sprintf("signed in as %s (%s)", label, profile.ID),
	}, nil
}

// Begin returns the Spotify Web Player login URL for browser handoff.
// No Spotify Developer App or Client ID is required.
func (p *Provider) Begin(context.Context) (v1.AuthorizationStart, error) {
	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "web_cookie",
		HandoffURL: strings.TrimRight(p.openBaseURL, "/") + "/",
	}, nil
}

// Poll validates a user-provided sp_dc cookie value (or "sp_dc=..." string)
// against Spotify's Web Player token exchange and persists it locally.
func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	spDC := extractSPDC(key)
	if spDC == "" {
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "sp_dc cookie value is required",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	prevCookie := p.cookie
	p.cookie = "sp_dc=" + spDC
	p.invalidateWebPlayerAuth()

	var profile spUserProfile
	if err := p.doJSON(ctx, http.MethodGet, "/me", nil, nil, &profile); err != nil {
		p.cookie = prevCookie
		p.invalidateWebPlayerAuth()
		return v1.AuthPollResult{}, err
	}
	if profile.ID == "" {
		p.cookie = prevCookie
		p.invalidateWebPlayerAuth()
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify sp_dc cookie did not resolve a user profile",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	p.cacheUserID(profile.ID)
	if err := session.Save(ProviderID, p.cookie); err != nil {
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InternalCode,
			Message: fmt.Sprintf("authorized but failed to save session: %v", err),
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return v1.AuthPollResult{
		Provider:    ProviderID,
		State:       "authorized",
		Authorized:  true,
		Description: fmt.Sprintf("session saved locally for %s", profile.ID),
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

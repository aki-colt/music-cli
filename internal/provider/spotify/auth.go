package spotify

import (
	"context"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

type pfProfileResp struct {
	Me struct {
		Profile struct {
			Username string `json:"username"`
			Name     string `json:"name"`
			URI      string `json:"uri"`
		} `json:"profile"`
	} `json:"me"`
}

func (p *Provider) fetchProfile(ctx context.Context) (username, displayName string, err error) {
	var resp pfProfileResp
	if err := p.doPathfinder(ctx, true, opProfileAttributes, hashProfileAttributes, nil, &resp); err != nil {
		return "", "", err
	}
	username = strings.TrimSpace(resp.Me.Profile.Username)
	if username == "" {
		username = uriLastSegment(resp.Me.Profile.URI)
	}
	displayName = strings.TrimSpace(resp.Me.Profile.Name)
	return username, displayName, nil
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

	username, name, err := p.fetchProfile(ctx)
	if err != nil {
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
	if username == "" {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "web_cookie",
			Description: "spotify user profile unavailable",
		}, nil
	}

	p.cacheUserID(username)
	label := name
	if label == "" {
		label = username
	}
	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "web_cookie",
		Description: fmt.Sprintf("signed in as %s (%s)", label, username),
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
// against Spotify's Web Player Pathfinder profileAttributes and persists it locally.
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

	username, _, err := p.fetchProfile(ctx)
	if err != nil {
		p.cookie = prevCookie
		p.invalidateWebPlayerAuth()
		return v1.AuthPollResult{}, err
	}
	if username == "" {
		p.cookie = prevCookie
		p.invalidateWebPlayerAuth()
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify sp_dc cookie did not resolve a user profile",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	p.cacheUserID(username)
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
		Description: fmt.Sprintf("session saved locally for %s", username),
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

	username, _, err := p.fetchProfile(ctx)
	if err != nil {
		return "", err
	}
	if username == "" {
		return "", &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify user profile unavailable",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	p.cacheUserID(username)
	return username, nil
}

func (p *Provider) cacheUserID(uid string) {
	p.userMu.Lock()
	p.userID = uid
	p.userSet = true
	p.userMu.Unlock()
}

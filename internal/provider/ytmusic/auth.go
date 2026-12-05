package ytmusic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

const handoffURL = "https://music.youtube.com"

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "cookie",
			Description: "set MUSIC_CLI_YTMUSIC_COOKIE or run platform auth poll <cookie> with browser cookies containing SAPISID (or __Secure-3PAPISID)",
		}, nil
	}

	var resp ytBrowseResponse
	err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": "FEmusic_liked_playlists",
	}, &resp)
	if err != nil {
		var apiErr *v1.Error
		if errors.As(err, &apiErr) && apiErr.Code == v1.AuthRequiredCode {
			return v1.AuthState{
				Provider:    ProviderID,
				Status:      v1.RequiresAuth,
				Method:      "cookie",
				Description: "youtube music session expired or invalid",
			}, nil
		}
		return v1.AuthState{}, err
	}

	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "cookie",
		Description: "authenticated with YouTube Music SAPISIDHASH cookie",
	}, nil
}

func (p *Provider) Begin(_ context.Context) (v1.AuthorizationStart, error) {
	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "cookie_handoff",
		HandoffURL: handoffURL,
	}, nil
}

// Poll validates a browser Cookie header containing SAPISID (or __Secure-3PAPISID)
// against YouTube Music InnerTube and persists it locally with 0600 permissions.
func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	raw := strings.TrimSpace(key)
	if raw == "" {
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "youtube music cookie string is required",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	prev := p.cookie
	p.cookie = raw
	if !p.hasSession() {
		p.cookie = prev
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "cookie must contain SAPISID or __Secure-3PAPISID",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": "FEmusic_liked_playlists",
	}, &resp); err != nil {
		p.cookie = prev
		return v1.AuthPollResult{}, err
	}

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
		Description: "session saved locally",
	}, nil
}

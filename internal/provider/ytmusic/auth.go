package ytmusic

import (
	"context"
	"errors"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const handoffURL = "https://music.youtube.com"

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "cookie",
			Description: "set MUSIC_CLI_YTMUSIC_COOKIE with browser cookies containing SAPISID (or __Secure-3PAPISID)",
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

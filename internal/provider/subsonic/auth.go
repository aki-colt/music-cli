package subsonic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

func formatServerLabel(resp subsonicBaseResponse) string {
	kind := strings.TrimSpace(resp.Type)
	switch strings.ToLower(kind) {
	case "":
		kind = "Subsonic"
	case "navidrome":
		kind = "Navidrome"
	case "subsonic":
		kind = "Subsonic"
	}
	if resp.ServerVersion != "" {
		return fmt.Sprintf("%s %s", kind, resp.ServerVersion)
	}
	return kind
}

// Status verifies server configuration and connectivity using /rest/ping.view.
func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	baseURL, user, password := p.getConfig()
	if baseURL == "" || user == "" || password == "" {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.NotConfigured,
			Method:      "server_credentials",
			Description: "set MUSIC_CLI_SUBSONIC_URL, MUSIC_CLI_SUBSONIC_USER, and MUSIC_CLI_SUBSONIC_PASSWORD or run platform auth poll 'url|user|password'",
		}, nil
	}

	var resp subsonicBaseResponse
	if err := p.callWithConfig(ctx, baseURL, user, password, "ping", nil, &resp); err != nil {
		var apiErr *v1.Error
		if errors.As(err, &apiErr) && apiErr.Code == v1.AuthRequiredCode {
			return v1.AuthState{
				Provider:    ProviderID,
				Status:      v1.RequiresAuth,
				Method:      "server_credentials",
				Description: apiErr.Message,
			}, nil
		}
		return v1.AuthState{}, err
	}

	label := formatServerLabel(resp)
	desc := fmt.Sprintf("connected to %s", label)
	if resp.Version != "" {
		desc = fmt.Sprintf("%s (API %s)", desc, resp.Version)
	}
	desc = fmt.Sprintf("%s as %s", desc, user)

	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "server_credentials",
		Description: desc,
	}, nil
}

// Begin returns the server URL (or Navidrome homepage if unconfigured) for credential handoff.
func (p *Provider) Begin(context.Context) (v1.AuthorizationStart, error) {
	baseURL, _, _ := p.getConfig()
	handoff := baseURL
	if handoff == "" {
		handoff = defaultHandoffURL
	}
	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "server_credentials",
		HandoffURL: handoff,
	}, nil
}

func parsePollCredentials(raw string) (savedConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return savedConfig{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "credentials are required in 'url|user|password' or JSON format",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	var cfg savedConfig
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
			return savedConfig{}, &v1.Error{
				Code:    v1.InvalidArgumentCode,
				Message: fmt.Sprintf("invalid JSON credentials: %v", err),
				Details: map[string]any{"provider": ProviderID},
			}
		}
	} else {
		parts := strings.SplitN(trimmed, "|", 3)
		if len(parts) != 3 {
			return savedConfig{}, &v1.Error{
				Code:    v1.InvalidArgumentCode,
				Message: "expected credentials in 'url|user|password' or JSON format",
				Details: map[string]any{"provider": ProviderID},
			}
		}
		cfg.URL = parts[0]
		cfg.User = parts[1]
		cfg.Password = parts[2]
	}

	cfg.URL = strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	cfg.User = strings.TrimSpace(cfg.User)
	if cfg.URL == "" || cfg.User == "" || cfg.Password == "" {
		return savedConfig{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "url, user, and password must all be non-empty",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return cfg, nil
}

// Poll validates user-supplied server credentials ("url|user|password" or JSON
// {"url":"...","user":"...","password":"..."}) against /rest/ping.view and
// persists them locally via internal/session.
func (p *Provider) Poll(ctx context.Context, key string) (v1.AuthPollResult, error) {
	cfg, err := parsePollCredentials(key)
	if err != nil {
		return v1.AuthPollResult{}, err
	}

	var resp subsonicBaseResponse
	if err := p.callWithConfig(ctx, cfg.URL, cfg.User, cfg.Password, "ping", nil, &resp); err != nil {
		return v1.AuthPollResult{}, err
	}

	encoded, err := json.Marshal(cfg)
	if err != nil {
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InternalCode,
			Message: fmt.Sprintf("failed to encode credentials: %v", err),
			Details: map[string]any{"provider": ProviderID},
		}
	}

	if err := session.Save(ProviderID, string(encoded)); err != nil {
		return v1.AuthPollResult{}, &v1.Error{
			Code:    v1.InternalCode,
			Message: fmt.Sprintf("authorized but failed to save session: %v", err),
			Details: map[string]any{"provider": ProviderID},
		}
	}

	p.setConfig(cfg.URL, cfg.User, cfg.Password)

	label := formatServerLabel(resp)
	return v1.AuthPollResult{
		Provider:    ProviderID,
		State:       "authorized",
		Authorized:  true,
		Description: fmt.Sprintf("session saved locally for %s on %s", cfg.User, label),
	}, nil
}

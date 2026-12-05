// Package subsonic implements the Music CLI provider adapter for Subsonic and
// Navidrome servers using the Subsonic REST API (v1.16.1).
package subsonic

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

const (
	ProviderID      = "subsonic"
	DisplayNameText = "Subsonic / Navidrome"

	EnvURL      = "MUSIC_CLI_SUBSONIC_URL"
	EnvUser     = "MUSIC_CLI_SUBSONIC_USER"
	EnvPassword = "MUSIC_CLI_SUBSONIC_PASSWORD"

	apiVersion = "1.16.1"
	clientName = "music-cli"

	defaultHandoffURL = "https://www.navidrome.org/"
)

// Compile-time assertions for supported Subsonic / Navidrome capabilities.
// Recommender and Taste are intentionally omitted so Registry.Inspect reports
// them as unsupported.
var (
	_ provider.Provider           = (*Provider)(nil)
	_ provider.CapabilityReporter = (*Provider)(nil)
	_ provider.Catalog            = (*Provider)(nil)
	_ provider.SearchCapable      = (*Provider)(nil)
	_ provider.Discovery          = (*Provider)(nil)
	_ provider.Categories         = (*Provider)(nil)
	_ provider.Library            = (*Provider)(nil)
	_ provider.LibraryWriter      = (*Provider)(nil)
	_ provider.BatchLibraryWriter = (*Provider)(nil)
	_ provider.PlaylistDeleter    = (*Provider)(nil)
	_ provider.History            = (*Provider)(nil)
	_ provider.Auth               = (*Provider)(nil)
	_ provider.AuthPoller         = (*Provider)(nil)
)

// savedConfig is the JSON payload persisted in the local session store.
type savedConfig struct {
	URL      string `json:"url"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// Option configures a Subsonic Provider instance.
type Option func(*Provider)

// WithBaseURL configures the Subsonic / Navidrome server base URL
// (e.g. "https://music.example.com").
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if clean := strings.TrimRight(strings.TrimSpace(baseURL), "/"); clean != "" {
			p.baseURL = clean
		}
	}
}

// WithCredentials configures the Subsonic username and password used for
// salted MD5 token authentication.
func WithCredentials(user, password string) Option {
	return func(p *Provider) {
		p.user = strings.TrimSpace(user)
		p.password = password
	}
}

// WithHTTPClient injects a custom *http.Client.
func WithHTTPClient(c *http.Client) Option {
	return func(p *Provider) {
		if c != nil {
			p.httpClient = c
		}
	}
}

// Provider implements music-cli/provider interfaces for Subsonic and Navidrome
// servers via the Subsonic REST API v1.16.1.
type Provider struct {
	cfgMu    sync.RWMutex
	baseURL  string
	user     string
	password string

	httpClient *http.Client
}

// New creates a Subsonic Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		httpClient: defaultHTTPClient(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a Subsonic Provider configured from environment variables
// (MUSIC_CLI_SUBSONIC_URL, MUSIC_CLI_SUBSONIC_USER, MUSIC_CLI_SUBSONIC_PASSWORD)
// with fallback to the local persisted session store.
func NewFromEnv() *Provider {
	baseURL := strings.TrimSpace(os.Getenv(EnvURL))
	user := strings.TrimSpace(os.Getenv(EnvUser))
	password := os.Getenv(EnvPassword)

	if baseURL == "" || user == "" || password == "" {
		if raw, err := session.Load(ProviderID); err == nil && raw != "" {
			var saved savedConfig
			if json.Unmarshal([]byte(raw), &saved) == nil {
				if baseURL == "" {
					baseURL = strings.TrimSpace(saved.URL)
				}
				if user == "" {
					user = strings.TrimSpace(saved.User)
				}
				if password == "" {
					password = saved.Password
				}
			}
		}
	}

	return New(
		WithBaseURL(baseURL),
		WithCredentials(user, password),
	)
}

func (p *Provider) ID() string          { return ProviderID }
func (p *Provider) DisplayName() string { return DisplayNameText }

func (p *Provider) getConfig() (baseURL, user, password string) {
	p.cfgMu.RLock()
	defer p.cfgMu.RUnlock()
	return p.baseURL, p.user, p.password
}

func (p *Provider) setConfig(baseURL, user, password string) {
	p.cfgMu.Lock()
	defer p.cfgMu.Unlock()
	p.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	p.user = strings.TrimSpace(user)
	p.password = password
}

func (p *Provider) isConfigured() bool {
	baseURL, user, password := p.getConfig()
	return baseURL != "" && user != "" && password != ""
}

// CapabilityStatus reports dynamic configuration requirements and marks
// top-tracks history as unsupported.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	if p.isConfigured() {
		return map[v1.Capability]v1.Status{
			v1.HistoryTop: v1.Unsupported,
		}, nil
	}
	return map[v1.Capability]v1.Status{
		v1.CatalogSearch:      v1.NotConfigured,
		v1.TrackGet:           v1.NotConfigured,
		v1.DiscoverBySeed:     v1.NotConfigured,
		v1.PlatformCategories: v1.NotConfigured,
		v1.CategorySearch:     v1.NotConfigured,
		v1.PlaylistRead:       v1.NotConfigured,
		v1.PlaylistCreate:     v1.NotConfigured,
		v1.PlaylistWrite:      v1.NotConfigured,
		v1.PlaylistDelete:     v1.NotConfigured,
		v1.LikesRead:          v1.NotConfigured,
		v1.LikesWrite:         v1.NotConfigured,
		v1.HistoryRecent:      v1.NotConfigured,
		v1.HistoryTop:         v1.Unsupported,
	}, nil
}

// SearchCapabilities declares the exact search filters and sorts Subsonic supports.
func (p *Provider) SearchCapabilities() v1.SearchCapabilities {
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum},
		Sorts:   []v1.TrackSort{v1.SortRelevance},
	}
}

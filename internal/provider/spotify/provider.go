package spotify

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

const (
	ProviderID      = "spotify"
	DisplayNameText = "Spotify"

	EnvToken       = "MUSIC_CLI_SPOTIFY_TOKEN"
	EnvClientID    = "MUSIC_CLI_SPOTIFY_CLIENT_ID"
	EnvRedirectURI = "MUSIC_CLI_SPOTIFY_REDIRECT_URI"

	defaultBaseURL     = "https://api.spotify.com/v1"
	defaultAuthBaseURL = "https://accounts.spotify.com"
	defaultRedirectURI = "http://127.0.0.1:8888/callback"
)

// Compile-time checks verifying the honest Spotify capability matrix.
// Discovery (track.related), Recommender (track.recommend), Categories,
// and Taste are intentionally omitted so Registry.Inspect reports them as unsupported.
var (
	_ provider.Provider           = (*Provider)(nil)
	_ provider.CapabilityReporter = (*Provider)(nil)
	_ provider.Catalog            = (*Provider)(nil)
	_ provider.SearchCapable      = (*Provider)(nil)
	_ provider.Library            = (*Provider)(nil)
	_ provider.LibraryWriter      = (*Provider)(nil)
	_ provider.BatchLibraryWriter = (*Provider)(nil)
	_ provider.PlaylistDeleter    = (*Provider)(nil)
	_ provider.History            = (*Provider)(nil)
	_ provider.Auth               = (*Provider)(nil)
)

// Option configures a Spotify Provider instance.
type Option func(*Provider)

// WithBaseURL overrides the Spotify Web API base URL (useful in tests).
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if clean := strings.TrimRight(strings.TrimSpace(baseURL), "/"); clean != "" {
			p.baseURL = clean
		}
	}
}

// WithAuthBaseURL overrides the Spotify Accounts base URL (useful in tests).
func WithAuthBaseURL(authBaseURL string) Option {
	return func(p *Provider) {
		if clean := strings.TrimRight(strings.TrimSpace(authBaseURL), "/"); clean != "" {
			p.authBaseURL = clean
		}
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

// WithToken configures the OAuth 2.0 Bearer access token.
func WithToken(token string) Option {
	return func(p *Provider) {
		p.token = strings.TrimSpace(token)
	}
}

// WithClientID configures the Spotify application Client ID for OAuth 2.0 handoff.
func WithClientID(clientID string) Option {
	return func(p *Provider) {
		p.clientID = strings.TrimSpace(clientID)
	}
}

// WithRedirectURI configures the OAuth 2.0 redirect URI.
func WithRedirectURI(redirectURI string) Option {
	return func(p *Provider) {
		if clean := strings.TrimSpace(redirectURI); clean != "" {
			p.redirectURI = clean
		}
	}
}

// Provider implements music-cli/provider interfaces for the Spotify Web API.
type Provider struct {
	baseURL     string
	authBaseURL string
	httpClient  *http.Client
	token       string
	clientID    string
	redirectURI string

	userMu  sync.Mutex
	userID  string
	userSet bool
}

// New creates a Spotify Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:     defaultBaseURL,
		authBaseURL: defaultAuthBaseURL,
		httpClient:  defaultHTTPClient(),
		redirectURI: defaultRedirectURI,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a Spotify Provider configured from environment variables
// with fallback to the local persisted session store.
func NewFromEnv() *Provider {
	token := strings.TrimSpace(os.Getenv(EnvToken))
	if token == "" {
		if saved, err := session.Load(ProviderID); err == nil && saved != "" {
			token = saved
		}
	}
	opts := []Option{
		WithToken(token),
		WithClientID(os.Getenv(EnvClientID)),
	}
	if redirectURI := strings.TrimSpace(os.Getenv(EnvRedirectURI)); redirectURI != "" {
		opts = append(opts, WithRedirectURI(redirectURI))
	}
	return New(opts...)
}

func (p *Provider) ID() string          { return ProviderID }
func (p *Provider) DisplayName() string { return DisplayNameText }

func (p *Provider) hasToken() bool {
	return strings.TrimSpace(p.token) != ""
}

// CapabilityStatus reports dynamic auth requirements. All Spotify Web API
// endpoints require an OAuth 2.0 Bearer token, so they report requires_auth
// whenever no token is configured.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	if p.hasToken() {
		return nil, nil
	}
	return map[v1.Capability]v1.Status{
		v1.CatalogSearch:  v1.RequiresAuth,
		v1.TrackGet:       v1.RequiresAuth,
		v1.PlaylistRead:   v1.RequiresAuth,
		v1.PlaylistCreate: v1.RequiresAuth,
		v1.PlaylistWrite:  v1.RequiresAuth,
		v1.PlaylistDelete: v1.RequiresAuth,
		v1.LikesRead:      v1.RequiresAuth,
		v1.LikesWrite:     v1.RequiresAuth,
		v1.HistoryRecent:  v1.RequiresAuth,
		v1.HistoryTop:     v1.RequiresAuth,
	}, nil
}

// SearchCapabilities declares the exact search filters and sorts Spotify supports.
func (p *Provider) SearchCapabilities() v1.SearchCapabilities {
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum, v1.FilterTime},
		Sorts:   []v1.TrackSort{v1.SortRelevance},
	}
}

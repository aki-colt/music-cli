package ytmusic

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

const (
	ProviderID      = "ytmusic"
	DisplayNameText = "YouTube Music"
	EnvCookie       = "MUSIC_CLI_YTMUSIC_COOKIE"
)

var (
	_ provider.Provider           = (*Provider)(nil)
	_ provider.CapabilityReporter = (*Provider)(nil)
	_ provider.Catalog            = (*Provider)(nil)
	_ provider.SearchCapable      = (*Provider)(nil)
	_ provider.Discovery          = (*Provider)(nil)
	_ provider.Recommender        = (*Provider)(nil)
	_ provider.Categories         = (*Provider)(nil)
	_ provider.Library            = (*Provider)(nil)
	_ provider.LibraryWriter      = (*Provider)(nil)
	_ provider.BatchLibraryWriter = (*Provider)(nil)
	_ provider.PlaylistDeleter    = (*Provider)(nil)
	_ provider.History            = (*Provider)(nil)
	_ provider.Auth               = (*Provider)(nil)
)

// Option configures a YouTube Music Provider instance.
type Option func(*Provider)

// WithBaseURL overrides the upstream YouTube Music base URL (useful in tests).
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if strings.TrimSpace(baseURL) != "" {
			p.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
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

// WithCookie configures the YouTube Music browser cookie string
// (must include SAPISID or __Secure-3PAPISID for authenticated requests).
func WithCookie(cookie string) Option {
	return func(p *Provider) {
		p.cookie = strings.TrimSpace(cookie)
	}
}

// Provider implements music-cli/provider interfaces for YouTube Music
// using the InnerTube JSON API.
type Provider struct {
	baseURL    string
	httpClient *http.Client
	cookie     string
	now        func() time.Time
}

// New creates a YouTube Music Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:    defaultBaseURL,
		httpClient: defaultHTTPClient(),
		now:        time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a YouTube Music Provider configured from environment
// variables or the local persisted session store.
func NewFromEnv() *Provider {
	cookie := strings.TrimSpace(os.Getenv(EnvCookie))
	if cookie == "" {
		if saved, err := session.Load(ProviderID); err == nil && saved != "" {
			cookie = saved
		}
	}
	return New(WithCookie(cookie))
}

func (p *Provider) ID() string          { return ProviderID }
func (p *Provider) DisplayName() string { return DisplayNameText }

func (p *Provider) hasSession() bool {
	return p.sapisid() != ""
}

// CapabilityStatus reports dynamic auth requirements for account-scoped features
// and marks top-tracks history as unsupported.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	caps := map[v1.Capability]v1.Status{
		v1.HistoryTop: v1.Unsupported,
	}
	if !p.hasSession() {
		caps[v1.TrackRecommend] = v1.RequiresAuth
		caps[v1.PlaylistRead] = v1.RequiresAuth
		caps[v1.PlaylistCreate] = v1.RequiresAuth
		caps[v1.PlaylistWrite] = v1.RequiresAuth
		caps[v1.PlaylistDelete] = v1.RequiresAuth
		caps[v1.LikesRead] = v1.RequiresAuth
		caps[v1.LikesWrite] = v1.RequiresAuth
		caps[v1.HistoryRecent] = v1.RequiresAuth
	}
	return caps, nil
}

// SearchCapabilities declares the exact search filters and sorts YouTube Music supports.
func (p *Provider) SearchCapabilities() v1.SearchCapabilities {
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum},
		Sorts:   []v1.TrackSort{v1.SortRelevance},
	}
}

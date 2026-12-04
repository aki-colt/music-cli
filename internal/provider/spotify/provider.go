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

	EnvCookie = "MUSIC_CLI_SPOTIFY_COOKIE"

	defaultAPIBaseURL         = "https://api.spotify.com/v1"
	defaultOpenBaseURL        = "https://open.spotify.com"
	defaultClientTokenBaseURL = "https://clienttoken.spotify.com"
	defaultPartnerBaseURL     = "https://api-partner.spotify.com"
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
	_ provider.AuthPoller         = (*Provider)(nil)
)

// Option configures a Spotify Provider instance.
type Option func(*Provider)

// WithBaseURL overrides all upstream Spotify base URLs (useful in tests).
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if clean := strings.TrimRight(strings.TrimSpace(baseURL), "/"); clean != "" {
			p.baseURL = clean
			p.openBaseURL = clean
			p.clientTokenBaseURL = clean
			p.partnerBaseURL = clean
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

// WithCookie configures the Spotify Web Player cookie (sp_dc=... or bare sp_dc value).
func WithCookie(cookie string) Option {
	return func(p *Provider) {
		p.cookie = strings.TrimSpace(cookie)
	}
}

// Provider implements music-cli/provider interfaces via Spotify's Web Player channel.
// No Spotify Developer App or OAuth client registration is required.
type Provider struct {
	baseURL            string
	openBaseURL        string
	clientTokenBaseURL string
	partnerBaseURL     string
	httpClient         *http.Client
	cookie             string

	authMu  sync.Mutex
	webAuth *webPlayerAuth

	userMu  sync.Mutex
	userID  string
	userSet bool
}

// New creates a Spotify Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:            defaultAPIBaseURL,
		openBaseURL:        defaultOpenBaseURL,
		clientTokenBaseURL: defaultClientTokenBaseURL,
		partnerBaseURL:     defaultPartnerBaseURL,
		httpClient:         defaultHTTPClient(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a Spotify Provider configured from environment variables
// or the local persisted session store.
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
	return extractSPDC(p.cookie) != ""
}

// CapabilityStatus reports dynamic auth requirements.
// Catalog search and track details work anonymously via the Web Player channel;
// account-scoped library and history operations require an sp_dc cookie.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	if p.hasSession() {
		return nil, nil
	}
	return map[v1.Capability]v1.Status{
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

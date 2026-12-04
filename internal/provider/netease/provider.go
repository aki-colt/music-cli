package netease

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
)

const (
	ProviderID      = "netease"
	DisplayNameText = "Netease Cloud Music"
	EnvCookie       = "MUSIC_CLI_NETEASE_COOKIE"
)

// Option configures a Netease Provider instance.
type Option func(*Provider)

// WithBaseURL overrides the upstream Netease base URL (useful in tests).
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if strings.TrimSpace(baseURL) != "" {
			clean := strings.TrimRight(baseURL, "/")
			p.baseURL = clean
			p.eapiBaseURL = clean
			p.qrBaseURL = clean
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

// WithCookie configures the Netease session cookie (e.g. MUSIC_U=...; __csrf=...).
func WithCookie(cookie string) Option {
	return func(p *Provider) {
		p.cookie = strings.TrimSpace(cookie)
	}
}

// Provider implements musiccli/provider interfaces for Netease Cloud Music.
type Provider struct {
	baseURL     string
	eapiBaseURL string
	qrBaseURL   string
	httpClient  *http.Client
	cookie      string

	uidMu  sync.Mutex
	uidVal int64
	uidSet bool
}

// New creates a Netease Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:     defaultBaseURL,
		eapiBaseURL: defaultEAPIBaseURL,
		qrBaseURL:   defaultQRBaseURL,
		httpClient:  defaultHTTPClient(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a Netease Provider configured from environment variables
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
	return extractCookieValue(p.cookie, "MUSIC_U") != ""
}

// CapabilityStatus reports dynamic auth requirements for account-scoped features.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	if p.hasSession() {
		return nil, nil
	}
	return map[v1.Capability]v1.Status{
		v1.TrackRecommend: v1.RequiresAuth,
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

// SearchCapabilities declares the exact search filters and sorts Netease supports.
func (p *Provider) SearchCapabilities() v1.SearchCapabilities {
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum},
		Sorts:   []v1.TrackSort{v1.SortRelevance},
	}
}

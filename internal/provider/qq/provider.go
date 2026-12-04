// Package qq implements the Music CLI provider adapter for QQ Music.
package qq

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
	ProviderID      = "qq"
	DisplayNameText = "QQ Music"
	EnvCookie       = "MUSIC_CLI_QQ_COOKIE"
)

// Compile-time interface assertions for supported QQ Music capabilities.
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
	_ provider.AuthPoller         = (*Provider)(nil)
)

// Option configures a QQ Music Provider instance.
type Option func(*Provider)

// WithBaseURL overrides all upstream QQ Music base URLs (useful in tests).
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if strings.TrimSpace(baseURL) != "" {
			clean := strings.TrimRight(baseURL, "/")
			p.musicuBaseURL = clean
			p.cBaseURL = clean
			p.qrBaseURL = clean
			p.wxPollBaseURL = clean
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

// WithCookie configures the QQ Music session cookie (e.g. uin=123456; qm_keyst=...).
func WithCookie(cookie string) Option {
	return func(p *Provider) {
		p.cookie = strings.TrimSpace(cookie)
	}
}

// Provider implements music-cli provider interfaces for QQ Music.
type Provider struct {
	musicuBaseURL string
	cBaseURL      string
	qrBaseURL     string
	wxPollBaseURL string
	httpClient    *http.Client
	cookie        string

	uidMu  sync.Mutex
	uidVal string
	uidSet bool
}

// New creates a QQ Music Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		musicuBaseURL: defaultMusicuBaseURL,
		cBaseURL:      defaultCBaseURL,
		qrBaseURL:     defaultQRBaseURL,
		wxPollBaseURL: defaultWXPollBaseURL,
		httpClient:    defaultHTTPClient(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a QQ Music Provider configured from environment variables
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
	return extractCookieValue(p.cookie, "qm_keyst") != "" ||
		extractCookieValue(p.cookie, "qqmusic_key") != ""
}

// CapabilityStatus reports dynamic auth requirements for account-scoped features.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	if p.hasSession() {
		return map[v1.Capability]v1.Status{
			v1.HistoryTop: v1.Unsupported,
		}, nil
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
		v1.HistoryTop:     v1.Unsupported,
	}, nil
}

// SearchCapabilities declares the exact search filters and sorts QQ Music supports.
func (p *Provider) SearchCapabilities() v1.SearchCapabilities {
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum},
		Sorts:   []v1.TrackSort{v1.SortRelevance},
	}
}

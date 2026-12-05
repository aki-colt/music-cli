// Package bilibili implements the Music CLI provider adapter for Bilibili.
package bilibili

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

const (
	ProviderID      = "bilibili"
	DisplayNameText = "Bilibili"
	EnvCookie       = "MUSIC_CLI_BILIBILI_COOKIE"
)

// Compile-time interface assertions for supported Bilibili capabilities.
var (
	_ provider.Provider           = (*Provider)(nil)
	_ provider.CapabilityReporter = (*Provider)(nil)
	_ provider.Catalog            = (*Provider)(nil)
	_ provider.SearchCapable      = (*Provider)(nil)
	_ provider.Discovery          = (*Provider)(nil)
	_ provider.Library            = (*Provider)(nil)
	_ provider.LibraryWriter      = (*Provider)(nil)
	_ provider.BatchLibraryWriter = (*Provider)(nil)
	_ provider.PlaylistDeleter    = (*Provider)(nil)
	_ provider.History            = (*Provider)(nil)
	_ provider.Auth               = (*Provider)(nil)
	_ provider.AuthPoller         = (*Provider)(nil)
)

// Option configures a Bilibili Provider instance.
type Option func(*Provider)

// WithBaseURL overrides both apiBaseURL and passportBaseURL (useful in tests).
func WithBaseURL(baseURL string) Option {
	return func(p *Provider) {
		if strings.TrimSpace(baseURL) != "" {
			clean := strings.TrimRight(baseURL, "/")
			p.apiBaseURL = clean
			p.passportBaseURL = clean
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

// WithCookie configures the Bilibili session cookie (e.g. SESSDATA=...; bili_jct=...; DedeUserID=...).
func WithCookie(cookie string) Option {
	return func(p *Provider) {
		p.setCookie(cookie)
	}
}

// Provider implements music-cli provider interfaces for Bilibili.
type Provider struct {
	apiBaseURL      string
	passportBaseURL string
	httpClient      *http.Client

	cookieMu sync.RWMutex
	cookie   string

	midMu  sync.Mutex
	midVal int64
	midSet bool

	wbiMu       sync.Mutex
	wbiMixinKey string
	wbiFetched  time.Time
	nowFunc     func() time.Time
}

// New creates a Bilibili Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		apiBaseURL:      defaultAPIBaseURL,
		passportBaseURL: defaultPassportBaseURL,
		httpClient:      defaultHTTPClient(),
		nowFunc:         time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewFromEnv creates a Bilibili Provider configured from environment variables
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

func (p *Provider) getCookie() string {
	p.cookieMu.RLock()
	defer p.cookieMu.RUnlock()
	return p.cookie
}

func (p *Provider) setCookie(cookie string) {
	p.cookieMu.Lock()
	p.cookie = strings.TrimSpace(cookie)
	p.cookieMu.Unlock()

	p.midMu.Lock()
	p.midVal = 0
	p.midSet = false
	p.midMu.Unlock()
}

func (p *Provider) hasSession() bool {
	return extractCookieValue(p.getCookie(), "SESSDATA") != ""
}

// CapabilityStatus reports dynamic auth requirements for account-scoped features
// and marks unsupported History.Top honestly.
func (p *Provider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	if p.hasSession() {
		return map[v1.Capability]v1.Status{
			v1.HistoryTop: v1.Unsupported,
		}, nil
	}
	return map[v1.Capability]v1.Status{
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

// SearchCapabilities declares the exact search filters and sorts Bilibili supports.
func (p *Provider) SearchCapabilities() v1.SearchCapabilities {
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist},
		Sorts:   []v1.TrackSort{v1.SortRelevance, v1.SortPopularity, v1.SortNewest},
	}
}

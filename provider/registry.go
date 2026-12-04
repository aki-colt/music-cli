package provider

import (
	"context"
	"fmt"
	"sort"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// Registry holds registered music platform providers keyed by their ID.
type Registry struct {
	providers map[string]Provider
}

func NewRegistry(providers ...Provider) (*Registry, error) {
	r := &Registry{providers: make(map[string]Provider, len(providers))}
	for _, p := range providers {
		if err := r.Register(p); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *Registry) Register(p Provider) error {
	if p == nil {
		return fmt.Errorf("provider must not be nil")
	}
	id := p.ID()
	if !v1.ValidProvider(id) {
		return fmt.Errorf("invalid provider ID %q", id)
	}
	if r.providers == nil {
		r.providers = make(map[string]Provider)
	}
	if _, exists := r.providers[id]; exists {
		return fmt.Errorf("provider %q already registered", id)
	}
	r.providers[id] = p
	return nil
}

func (r *Registry) Get(id string) (Provider, bool) {
	if r == nil || r.providers == nil {
		return nil, false
	}
	p, ok := r.providers[id]
	return p, ok
}

func (r *Registry) Len() int {
	if r == nil {
		return 0
	}
	return len(r.providers)
}

// Sole returns the single registered provider ID when exactly one is configured.
func (r *Registry) Sole() (string, bool) {
	if r == nil || len(r.providers) != 1 {
		return "", false
	}
	for id := range r.providers {
		return id, true
	}
	return "", false
}

func (r *Registry) IDs() []string {
	if r == nil || len(r.providers) == 0 {
		return nil
	}
	ids := make([]string, 0, len(r.providers))
	for id := range r.providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (r *Registry) ListInfo(ctx context.Context) ([]v1.ProviderInfo, error) {
	ids := r.IDs()
	infos := make([]v1.ProviderInfo, 0, len(ids))
	for _, id := range ids {
		info, err := Inspect(ctx, r.providers[id])
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}

// Inspect builds ProviderInfo by discovering implemented capability interfaces
// and overlaying any dynamic statuses reported by CapabilityReporter.
func Inspect(ctx context.Context, p Provider) (v1.ProviderInfo, error) {
	caps := map[v1.Capability]v1.Status{
		v1.CatalogSearch:      statusIf(implements[Catalog](p)),
		v1.TrackGet:           statusIf(implements[Catalog](p)),
		v1.DiscoverBySeed:     statusIf(implements[Discovery](p)),
		v1.TrackRecommend:     statusIf(implements[Recommender](p)),
		v1.PlatformCategories: statusIf(implements[Categories](p)),
		v1.CategorySearch:     statusIf(implements[Categories](p)),
		v1.PlaylistRead:       statusIf(implements[Library](p)),
		v1.LikesRead:          statusIf(implements[Library](p)),
		v1.PlaylistCreate:     statusIf(implements[LibraryWriter](p)),
		v1.PlaylistWrite:      statusIf(implements[LibraryWriter](p)),
		v1.PlaylistDelete:     statusIf(implements[PlaylistDeleter](p)),
		v1.LikesWrite:         statusIf(implements[LibraryWriter](p)),
		v1.HistoryRecent:      statusIf(implements[History](p)),
		v1.HistoryTop:         statusIf(implements[History](p)),
		v1.TasteSnapshot:      statusIf(implements[Taste](p)),
		v1.AccountAuth:        statusIf(implements[Auth](p)),
	}
	if reporter, ok := p.(CapabilityReporter); ok {
		overrides, err := reporter.CapabilityStatus(ctx)
		if err != nil {
			return v1.ProviderInfo{}, err
		}
		for cap, st := range overrides {
			caps[cap] = st
		}
	}
	info := v1.ProviderInfo{
		ID:           p.ID(),
		DisplayName:  p.DisplayName(),
		Capabilities: caps,
	}
	if implements[Catalog](p) {
		sc := SearchCapabilitiesOf(p)
		info.Search = &sc
	}
	return info, nil
}

// SearchCapabilitiesOf returns the declared search filters and sorts for p.
// Providers that do not implement SearchCapable default to keyword-only relevance search.
func SearchCapabilitiesOf(p Provider) v1.SearchCapabilities {
	if sc, ok := p.(SearchCapable); ok {
		caps := sc.SearchCapabilities()
		if caps.Filters == nil {
			caps.Filters = []v1.SearchFilter{}
		}
		if len(caps.Sorts) == 0 {
			caps.Sorts = []v1.TrackSort{v1.SortRelevance}
		}
		return caps
	}
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{},
		Sorts:   []v1.TrackSort{v1.SortRelevance},
	}
}

func implements[T any](p Provider) bool {
	_, ok := p.(T)
	return ok
}

func statusIf(ok bool) v1.Status {
	if ok {
		return v1.Available
	}
	return v1.Unsupported
}

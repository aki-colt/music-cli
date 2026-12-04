package provider

import (
	"context"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type minimalProvider struct {
	id   string
	name string
}

func (p minimalProvider) ID() string          { return p.id }
func (p minimalProvider) DisplayName() string { return p.name }

type catalogOnlyProvider struct {
	minimalProvider
}

func (catalogOnlyProvider) Search(context.Context, v1.TrackSearchQuery, v1.PageRequest) (v1.Page[v1.Track], error) {
	return v1.NewPage[v1.Track](nil, nil), nil
}

func (catalogOnlyProvider) Track(context.Context, v1.ID) (v1.TrackDetails, error) {
	return v1.TrackDetails{}, nil
}

type authGatedProvider struct {
	catalogOnlyProvider
}

func (authGatedProvider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	return map[v1.Capability]v1.Status{
		v1.PlaylistRead: v1.RequiresAuth,
	}, nil
}

func TestRegistryAndCapabilityDiscovery(t *testing.T) {
	reg, err := NewRegistry(
		catalogOnlyProvider{minimalProvider{id: "netease", name: "Netease Cloud Music"}},
		authGatedProvider{catalogOnlyProvider{minimalProvider{id: "spotify", name: "Spotify"}}},
	)
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	if reg.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", reg.Len())
	}
	if err := reg.Register(minimalProvider{id: "netease", name: "Dup"}); err == nil {
		t.Fatal("expected duplicate registration to fail")
	}
	if err := reg.Register(minimalProvider{id: "BAD_ID", name: "Bad"}); err == nil {
		t.Fatal("expected invalid provider ID to fail")
	}

	infos, err := reg.ListInfo(context.Background())
	if err != nil {
		t.Fatalf("ListInfo failed: %v", err)
	}
	if len(infos) != 2 || infos[0].ID != "netease" || infos[1].ID != "spotify" {
		t.Fatalf("unexpected sorted infos: %+v", infos)
	}
	if infos[0].Capabilities[v1.CatalogSearch] != v1.Available {
		t.Errorf("netease CatalogSearch = %q, want available", infos[0].Capabilities[v1.CatalogSearch])
	}
	if infos[0].Capabilities[v1.PlaylistWrite] != v1.Unsupported {
		t.Errorf("netease PlaylistWrite = %q, want unsupported", infos[0].Capabilities[v1.PlaylistWrite])
	}
	if infos[1].Capabilities[v1.PlaylistRead] != v1.RequiresAuth {
		t.Errorf("spotify PlaylistRead = %q, want requires_auth", infos[1].Capabilities[v1.PlaylistRead])
	}
}

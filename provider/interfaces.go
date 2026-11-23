// Package provider defines independently implemented music platform capabilities.
package provider

import (
	"context"

	v1 "musiccli/api/v1"
)

type Capabilities interface {
	Info(ctx context.Context) (v1.ProviderInfo, error)
}

type Catalog interface {
	Search(ctx context.Context, text string, page v1.PageRequest) (v1.Page[v1.Track], error)
	Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error)
}

// Tags is intentionally read-only. A provider cannot synthesize platform tags from other metadata.
type Tags interface {
	ListTags(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Tag], error)
	GetTag(ctx context.Context, id v1.ID) (v1.Tag, error)
	FindByTags(ctx context.Context, query v1.TagQuery, page v1.PageRequest) (v1.Page[v1.TagHit], error)
}

type Discovery interface {
	Related(ctx context.Context, seed v1.ID, includeKnown bool, page v1.PageRequest) (v1.Page[v1.Candidate], error)
}

type Library interface {
	Collections(ctx context.Context, scope v1.CollectionScope, page v1.PageRequest) (v1.Page[v1.Collection], error)
	Entries(ctx context.Context, collectionID v1.ID, page v1.PageRequest) (v1.Page[v1.CollectionEntry], error)
	FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error)
	Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error)
	IsLiked(ctx context.Context, trackID v1.ID) (bool, error)
}

type LibraryWriter interface {
	CreateCollection(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error)
	SetCollectionEntry(ctx context.Context, collectionID, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error)
	SetLiked(ctx context.Context, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error)
}

type History interface {
	Recent(ctx context.Context, window v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error)
	Top(ctx context.Context, window v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.TopTrack], error)
}

type Taste interface {
	Snapshot(ctx context.Context, window v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.TasteSignal], error)
}

type Auth interface {
	Status(ctx context.Context) (v1.AuthState, error)
	Begin(ctx context.Context) (v1.AuthorizationStart, error)
}

// Set wires optional capabilities without forcing every provider to implement every feature.
type Set struct {
	Capabilities Capabilities
	Catalog      Catalog
	Tags         Tags
	Discovery    Discovery
	Library      Library
	Writer       LibraryWriter
	History      History
	Taste        Taste
	Auth         Auth
}

type Registry map[string]Set

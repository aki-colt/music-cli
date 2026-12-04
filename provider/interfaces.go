// Package provider defines composable music platform interfaces and the local
// memory store abstraction. Adding a new platform requires only implementing
// Provider plus whichever capability interfaces the platform actually supports,
// then calling Registry.Register.
package provider

import (
	"context"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// Provider is the minimal contract every music platform adapter must satisfy.
// Optional capabilities are discovered via interface assertions on the same value.
type Provider interface {
	ID() string
	DisplayName() string
}

// CapabilityReporter may be implemented by a Provider to report dynamic
// capability statuses (for example RequiresAuth when no session is present).
type CapabilityReporter interface {
	CapabilityStatus(ctx context.Context) (map[v1.Capability]v1.Status, error)
}

type Catalog interface {
	Search(ctx context.Context, query v1.TrackSearchQuery, page v1.PageRequest) (v1.Page[v1.Track], error)
	Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error)
}

// SearchCapable is an optional interface for Catalog providers that support
// structured search filters (--artist, --album, --time, --duration, --version)
// or non-default sorting (--sort). Unlisted parameters are rejected with UNSUPPORTED.
type SearchCapable interface {
	SearchCapabilities() v1.SearchCapabilities
}

// Categories is intentionally read-only. A provider must not synthesize
// platform categories from other metadata.
type Categories interface {
	ListCategories(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Category], error)
	FindByCategories(ctx context.Context, query v1.CategoryQuery, page v1.PageRequest) (v1.Page[v1.CategoryHit], error)
}

type Discovery interface {
	Related(ctx context.Context, seed v1.ID, includeKnown bool, page v1.PageRequest) (v1.Page[v1.Candidate], error)
}

// Recommender is an optional interface for account-scoped personalized track recommendations
// (e.g. Netease daily recommended songs, QQ radar/guess-you-like).
type Recommender interface {
	Recommend(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Candidate], error)
}

type Library interface {
	Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error)
	Tracks(ctx context.Context, playlistID v1.ID, page v1.PageRequest) (v1.Page[v1.PlaylistEntry], error)
	FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error)
	Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error)
}

type LibraryWriter interface {
	CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error)
	SetPlaylistEntry(ctx context.Context, playlistID, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error)
	SetLiked(ctx context.Context, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error)
}

// BatchLibraryWriter is an optional optimization interface for platforms whose
// upstream API natively supports batch playlist/like mutations (e.g. Netease).
// Callers fall back to per-track LibraryWriter calls when not implemented.
type BatchLibraryWriter interface {
	SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error)
	SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error)
}

// PlaylistDeleter is an optional interface for platforms supporting playlist deletion.
// Callers must require explicit user confirmation (--yes) before invoking without DryRun.
type PlaylistDeleter interface {
	DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error)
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

// AuthPoller is an optional interface for providers supporting QR/device-code polling.
type AuthPoller interface {
	Poll(ctx context.Context, key string) (v1.AuthPollResult, error)
}

// MemoryStore persists lightweight track metadata snapshots, multi-dimensional
// tags, and recommendation feedback locally (e.g. SQLite). It never stores audio.
type MemoryStore interface {
	SyncPlaylist(ctx context.Context, providerID string, playlistID v1.ID, tracks []v1.Track) (v1.MemorySyncResult, error)
	ApplyTags(ctx context.Context, ops []v1.MemoryTagOp) ([]v1.MemoryTagResult, error)
	ListTags(ctx context.Context, namespace string, page v1.PageRequest) (v1.Page[v1.MemoryTagCount], error)
	QueryTracks(ctx context.Context, query v1.MemoryQuery, page v1.PageRequest) (v1.Page[v1.MemoryTrack], error)
	RecordFeedback(ctx context.Context, trackID v1.ID, action v1.FeedbackAction, reason string) (v1.MemoryFeedback, error)
	ListFeedbacks(ctx context.Context, action v1.FeedbackAction, page v1.PageRequest) (v1.Page[v1.MemoryFeedback], error)
}

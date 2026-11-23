// Package v1 defines the vendor-neutral Music CLI JSON and ID contracts.
package v1

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const Version = 1

type ID string

type Kind string

const (
	TrackKind      Kind = "track"
	WorkKind       Kind = "work"
	ArtistKind     Kind = "artist"
	AlbumKind      Kind = "album"
	TagKind        Kind = "tag"
	CollectionKind Kind = "collection"
	EntryKind      Kind = "entry"
	PlayKind       Kind = "play"
)

var providerPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var nativePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._~-]*$`)

func ValidProvider(value string) bool {
	return providerPattern.MatchString(value)
}

// ParseID preserves the vendor's original identifier and rejects kind mismatches.
func ParseID(input string, want Kind) (provider, native string, err error) {
	parts := strings.Split(input, ":")
	if len(parts) != 3 || !ValidProvider(parts[0]) || parts[1] != string(want) || !nativePattern.MatchString(parts[2]) {
		return "", "", fmt.Errorf("expected exact provider:%s:id", want)
	}
	return parts[0], parts[2], nil
}

type Status string

const (
	Available     Status = "available"
	Unsupported   Status = "unsupported"
	RequiresAuth  Status = "requires_auth"
	NotConfigured Status = "not_configured"
)

type Lookup[T any] struct {
	Status Status `json:"status"`
	Items  []T    `json:"items"`
}

// NewLookup makes an available-but-empty lookup [] and any unavailable lookup null.
func NewLookup[T any](status Status, items ...T) Lookup[T] {
	if status != Available {
		return Lookup[T]{Status: status}
	}
	if items == nil {
		items = make([]T, 0)
	}
	return Lookup[T]{Status: status, Items: items}
}

type PageRequest struct {
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor,omitempty"`
}

type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func NewPage[T any](items []T, next *string) Page[T] {
	if items == nil {
		items = make([]T, 0)
	}
	return Page[T]{Items: items, NextCursor: next}
}

type Capability string

const (
	CatalogSearch    Capability = "catalog.search"
	TrackGet         Capability = "track.get"
	TrackVariants    Capability = "track.variants"
	PlatformTags     Capability = "track.platform_tags"
	TagSearch        Capability = "catalog.tag_search"
	CollectionRead   Capability = "collections.read"
	CollectionCreate Capability = "collections.create"
	CollectionWrite  Capability = "collections.entries.write"
	LikesRead        Capability = "likes.read"
	LikesWrite       Capability = "likes.write"
	HistoryRecent    Capability = "history.recent"
	HistoryTop       Capability = "history.top"
	DiscoverBySeed   Capability = "discover.related"
	TasteSnapshot    Capability = "taste.snapshot"
	AccountAuth      Capability = "account.auth"
)

type ProviderInfo struct {
	ID           string                `json:"id"`
	DisplayName  string                `json:"display_name"`
	Capabilities map[Capability]Status `json:"capabilities"`
}

type NameRef struct {
	ID   *ID    `json:"id"`
	Name string `json:"name"`
}

type Track struct {
	ID          ID        `json:"id"`
	Title       string    `json:"title"`
	Artists     []NameRef `json:"artists"`
	Album       *NameRef  `json:"album"`
	DurationMS  *int64    `json:"duration_ms"`
	ReleaseDate *string   `json:"release_date"` // YYYY, YYYY-MM or YYYY-MM-DD; never invented.
	Version     *string   `json:"version"`      // E.g. live/acoustic/remaster if verified.
	WorkID      *ID       `json:"work_id"`      // Omit identification via null when not authoritative.
}

type TrackDetails struct {
	Track
	PlatformTags Lookup[Tag]   `json:"platform_tags"`
	Variants     Lookup[Track] `json:"variants"`
}

type Tag struct {
	ID       ID     `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Source   string `json:"source"`
	Writable bool   `json:"writable"`
}

type MatchMode string

const (
	MatchAll MatchMode = "all"
	MatchAny MatchMode = "any"
)

type TagQuery struct {
	TagIDs []ID      `json:"tag_ids"`
	Mode   MatchMode `json:"mode"`
}

type TagHit struct {
	Track       Track `json:"track"`
	MatchedTags []Tag `json:"matched_tags"`
}

type Candidate struct {
	Track       Track  `json:"track"`
	MatchedTags []Tag  `json:"matched_tags"`
	Reason      string `json:"reason"`
	Known       *bool  `json:"known"`
}

type CollectionScope string

const (
	ScopeAll   CollectionScope = "all"
	ScopeMine  CollectionScope = "mine"
	ScopeSaved CollectionScope = "saved"
	ScopeLikes CollectionScope = "likes"
)

type Collection struct {
	ID         ID              `json:"id"`
	Name       string          `json:"name"`
	Scope      CollectionScope `json:"scope"`
	Writable   bool            `json:"writable"`
	EntryCount *int            `json:"entry_count"`
}

type CollectionEntry struct {
	ID      *ID     `json:"id"`
	Track   Track   `json:"track"`
	AddedAt *string `json:"added_at"`
}

type Membership struct {
	Collection Collection `json:"collection"`
	EntryID    *ID        `json:"entry_id"`
	TrackID    ID         `json:"track_id"`
}

type FindTrack struct {
	TrackID      ID  `json:"track_id"`
	CollectionID *ID `json:"collection_id"`
}

type Like struct {
	Track   Track   `json:"track"`
	LikedAt *string `json:"liked_at"`
}

// DryRun never writes. The same exact intended final state is a no-op on repeat.
type WriteOptions struct {
	DryRun bool `json:"dry_run"`
}

type WriteResult struct {
	Changed      bool  `json:"changed"`
	WouldChange  *bool `json:"would_change"`
	DryRun       bool  `json:"dry_run"`
	CollectionID *ID   `json:"collection_id,omitempty"`
	EntryID      *ID   `json:"entry_id,omitempty"`
	TrackID      *ID   `json:"track_id,omitempty"`
}

type PlayEvent struct {
	ID       *ID    `json:"id"`
	Track    Track  `json:"track"`
	PlayedAt string `json:"played_at"`
}

type TopTrack struct {
	Track        Track   `json:"track"`
	PlayCount    *int    `json:"play_count"`
	Rank         int     `json:"rank"`
	Timeframe    string  `json:"timeframe"`
	LastPlayedAt *string `json:"last_played_at"`
}

type HistoryWindow struct {
	Since *string `json:"since,omitempty"`
}

type TasteSignal struct {
	Tag        Tag     `json:"tag"`
	Score      float64 `json:"score"`
	PlayEvents int     `json:"play_events"`
	Likes      int     `json:"likes"`
}

type AuthState struct {
	Status      Status `json:"status"`
	Provider    string `json:"provider"`
	Method      string `json:"method,omitempty"`
	Description string `json:"description,omitempty"`
}

type AuthorizationStart struct {
	Provider   string `json:"provider"`
	Method     string `json:"method"`
	HandoffURL string `json:"handoff_url"` // Hand off to the user; never collect secrets in CLI.
}

type Code string

const (
	UsageCode           Code = "USAGE"
	InvalidIDCode       Code = "INVALID_ID"
	InvalidArgumentCode Code = "INVALID_ARGUMENT"
	InvalidCursorCode   Code = "INVALID_CURSOR"
	NotFoundCode        Code = "NOT_FOUND"
	UnsupportedCode     Code = "UNSUPPORTED"
	NotConfiguredCode   Code = "NOT_CONFIGURED"
	AuthRequiredCode    Code = "AUTH_REQUIRED"
	ReadOnlyCode        Code = "READ_ONLY"
	UpstreamCode        Code = "UPSTREAM_ERROR"
	RateLimitedCode     Code = "RATE_LIMITED"
	InternalCode        Code = "INTERNAL_ERROR"
)

type Error struct {
	Code    Code           `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

func (e *Error) Error() string { return e.Message }

type Envelope struct {
	SchemaVersion int             `json:"schema_version"`
	OK            bool            `json:"ok"`
	Command       string          `json:"command,omitempty"`
	Provider      string          `json:"provider,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	Error         *Error          `json:"error,omitempty"`
}

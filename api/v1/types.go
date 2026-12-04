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
	TrackKind    Kind = "track"
	WorkKind     Kind = "work"
	ArtistKind   Kind = "artist"
	AlbumKind    Kind = "album"
	CategoryKind Kind = "category"
	PlaylistKind Kind = "playlist"
	EntryKind    Kind = "entry"
	PlayKind     Kind = "play"
)

var providerPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var nativePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._~-]*$`)
var memoryNamespacePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
var memoryValuePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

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
	CatalogSearch      Capability = "platform.track.search"
	TrackGet           Capability = "platform.track.get"
	TrackVariants      Capability = "platform.track.variants"
	DiscoverBySeed     Capability = "platform.track.related"
	TrackRecommend     Capability = "platform.track.recommend"
	PlatformCategories Capability = "platform.category.list"
	CategorySearch     Capability = "platform.category.search"
	PlaylistRead       Capability = "platform.playlist.read"
	PlaylistCreate     Capability = "platform.playlist.create"
	PlaylistWrite      Capability = "platform.playlist.write"
	PlaylistDelete     Capability = "platform.playlist.delete"
	LikesRead          Capability = "platform.playlist.likes.read"
	LikesWrite         Capability = "platform.playlist.likes.write"
	HistoryRecent      Capability = "platform.profile.recent"
	HistoryTop         Capability = "platform.profile.top"
	TasteSnapshot      Capability = "platform.profile.taste"
	AccountAuth        Capability = "platform.auth"
)

type ProviderInfo struct {
	ID           string                `json:"id"`
	DisplayName  string                `json:"display_name"`
	Capabilities map[Capability]Status `json:"capabilities"`
	Search       *SearchCapabilities   `json:"search,omitempty"`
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
	Categories Lookup[Category] `json:"categories"`
	Variants   Lookup[Track]    `json:"variants"`
}

type Category struct {
	ID       ID     `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group,omitempty"`
	Source   string `json:"source"`
	Writable bool   `json:"writable"`
}

type MatchMode string

const (
	MatchAll MatchMode = "all"
	MatchAny MatchMode = "any"
)

type CategoryQuery struct {
	CategoryIDs []ID      `json:"category_ids"`
	Mode        MatchMode `json:"mode"`
}

type CategoryHit struct {
	Track             Track      `json:"track"`
	MatchedCategories []Category `json:"matched_categories"`
}

type Candidate struct {
	Track             Track      `json:"track"`
	MatchedCategories []Category `json:"matched_categories"`
	Reason            string     `json:"reason"`
	Known             *bool      `json:"known"`
}

type PlaylistScope string

const (
	ScopeAll   PlaylistScope = "all"
	ScopeMine  PlaylistScope = "mine"
	ScopeSaved PlaylistScope = "saved"
	ScopeLikes PlaylistScope = "likes"
)

type Playlist struct {
	ID         ID            `json:"id"`
	Name       string        `json:"name"`
	Scope      PlaylistScope `json:"scope"`
	Writable   bool          `json:"writable"`
	EntryCount *int          `json:"entry_count"`
}

type PlaylistEntry struct {
	ID      *ID     `json:"id"`
	Track   Track   `json:"track"`
	AddedAt *string `json:"added_at"`
}

type Membership struct {
	Playlist Playlist `json:"playlist"`
	EntryID  *ID      `json:"entry_id"`
	TrackID  ID       `json:"track_id"`
}

type FindTrack struct {
	TrackID    ID  `json:"track_id"`
	PlaylistID *ID `json:"playlist_id"`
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
	Changed     bool   `json:"changed"`
	WouldChange *bool  `json:"would_change"`
	DryRun      bool   `json:"dry_run"`
	PlaylistID  *ID    `json:"playlist_id,omitempty"`
	EntryID     *ID    `json:"entry_id,omitempty"`
	TrackID     *ID    `json:"track_id,omitempty"`
	Error       *Error `json:"error,omitempty"`
}

type BatchSummary struct {
	Total     int `json:"total"`
	Changed   int `json:"changed"`
	Unchanged int `json:"unchanged"`
	Failed    int `json:"failed"`
}

type BatchWriteResult struct {
	Items   []WriteResult `json:"items"`
	Summary BatchSummary  `json:"summary"`
}

func NewBatchWriteResult(items []WriteResult) BatchWriteResult {
	if items == nil {
		items = make([]WriteResult, 0)
	}
	summary := BatchSummary{Total: len(items)}
	for _, item := range items {
		switch {
		case item.Error != nil:
			summary.Failed++
		case item.Changed || (item.DryRun && item.WouldChange != nil && *item.WouldChange):
			summary.Changed++
		default:
			summary.Unchanged++
		}
	}
	return BatchWriteResult{Items: items, Summary: summary}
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
	Range string  `json:"range,omitempty"` // week | all
}

type TasteSignal struct {
	Category   Category `json:"category"`
	Score      float64  `json:"score"`
	PlayEvents int      `json:"play_events"`
	Likes      int      `json:"likes"`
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
	Key        string `json:"key,omitempty"`
	HandoffURL string `json:"handoff_url"` // Hand off to the user; never collect secrets in CLI.
}

type AuthPollResult struct {
	Provider    string `json:"provider"`
	State       string `json:"state"` // pending | scanned | authorized | expired
	Authorized  bool   `json:"authorized"`
	Description string `json:"description,omitempty"`
}

// MemoryTag represents a normalized local multi-dimensional tag (namespace:value).
type MemoryTag struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
}

func (t MemoryTag) String() string {
	return t.Namespace + ":" + t.Value
}

func ParseMemoryTag(raw string) (MemoryTag, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 || !memoryNamespacePattern.MatchString(parts[0]) || !memoryValuePattern.MatchString(parts[1]) {
		return MemoryTag{}, fmt.Errorf("expected tag in namespace:value format")
	}
	return MemoryTag{Namespace: parts[0], Value: parts[1]}, nil
}

type MemoryTagOp struct {
	TrackID ID       `json:"track_id"`
	Add     []string `json:"add,omitempty"`
	Remove  []string `json:"remove,omitempty"`
}

type MemoryTagResult struct {
	TrackID ID       `json:"track_id"`
	Tags    []string `json:"tags"`
}

type MemoryTagCount struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
	Tag       string `json:"tag"`
	Count     int    `json:"count"`
}

type MemoryTrack struct {
	Track Track    `json:"track"`
	Tags  []string `json:"tags"`
}

type MemoryQuery struct {
	Tags       []MemoryTag `json:"tags,omitempty"`
	Mode       MatchMode   `json:"mode"`
	PlaylistID *ID         `json:"playlist_id,omitempty"`
	Untagged   bool        `json:"untagged"`
}

type MemorySyncResult struct {
	Provider   string `json:"provider"`
	PlaylistID ID     `json:"playlist_id"`
	Synced     int    `json:"synced"`
}

type FeedbackAction string

const (
	FeedbackAccept FeedbackAction = "accept"
	FeedbackSkip   FeedbackAction = "skip"
	FeedbackReject FeedbackAction = "reject"
)

func ValidFeedbackAction(action string) bool {
	switch FeedbackAction(action) {
	case FeedbackAccept, FeedbackSkip, FeedbackReject:
		return true
	default:
		return false
	}
}

type MemoryFeedback struct {
	TrackID   ID             `json:"track_id"`
	Action    FeedbackAction `json:"action"`
	Reason    string         `json:"reason,omitempty"`
	CreatedAt string         `json:"created_at"`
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

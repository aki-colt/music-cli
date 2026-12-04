package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

func newMockSpotifyServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			writeJSON(t, w, map[string]any{"error": map[string]any{"status": 401, "message": "Invalid access token"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Fatalf("encode mock json: %v", err)
	}
}

func sampleTrackJSON(id, name string) map[string]any {
	return map[string]any{
		"id":          id,
		"name":        name,
		"duration_ms": 215000,
		"artists":     []map[string]any{{"id": "art1", "name": "Taylor Swift"}},
		"album": map[string]any{
			"id":           "alb1",
			"name":         "Midnights",
			"release_date": "2022-10-21",
		},
	}
}

func TestSpotifyCapabilitiesWithoutAndWithToken(t *testing.T) {
	ctx := context.Background()

	unauth := New()
	info, err := provider.Inspect(ctx, unauth)
	if err != nil {
		t.Fatalf("Inspect(unauth) failed: %v", err)
	}
	if info.ID != ProviderID || info.DisplayName != DisplayNameText {
		t.Fatalf("unexpected provider identity: %+v", info)
	}

	wantRequiresAuth := []v1.Capability{
		v1.CatalogSearch, v1.TrackGet,
		v1.PlaylistRead, v1.PlaylistCreate, v1.PlaylistWrite, v1.PlaylistDelete,
		v1.LikesRead, v1.LikesWrite,
		v1.HistoryRecent, v1.HistoryTop,
	}
	for _, cap := range wantRequiresAuth {
		if info.Capabilities[cap] != v1.RequiresAuth {
			t.Errorf("unauth capability %s = %q, want %q", cap, info.Capabilities[cap], v1.RequiresAuth)
		}
	}
	if info.Capabilities[v1.AccountAuth] != v1.Available {
		t.Errorf("unauth AccountAuth = %q, want available", info.Capabilities[v1.AccountAuth])
	}

	wantUnsupported := []v1.Capability{
		v1.DiscoverBySeed, v1.TrackRecommend,
		v1.PlatformCategories, v1.CategorySearch, v1.TasteSnapshot,
	}
	for _, cap := range wantUnsupported {
		if info.Capabilities[cap] != v1.Unsupported {
			t.Errorf("capability %s = %q, want unsupported", cap, info.Capabilities[cap])
		}
	}
	if info.Search == nil || len(info.Search.Filters) != 3 || len(info.Search.Sorts) != 1 || info.Search.Sorts[0] != v1.SortRelevance {
		t.Fatalf("unexpected Search capabilities: %+v", info.Search)
	}

	authed := New(WithToken("tok"))
	infoAuthed, err := provider.Inspect(ctx, authed)
	if err != nil {
		t.Fatalf("Inspect(authed) failed: %v", err)
	}
	for _, cap := range wantRequiresAuth {
		if infoAuthed.Capabilities[cap] != v1.Available {
			t.Errorf("authed capability %s = %q, want available", cap, infoAuthed.Capabilities[cap])
		}
	}
	for _, cap := range wantUnsupported {
		if infoAuthed.Capabilities[cap] != v1.Unsupported {
			t.Errorf("authed capability %s = %q, want unsupported", cap, infoAuthed.Capabilities[cap])
		}
	}
}

func TestNewFromEnvSessionFallback(t *testing.T) {
	sessPath := filepath.Join(t.TempDir(), "sessions.json")
	t.Setenv(session.EnvPath, sessPath)
	t.Setenv(EnvToken, "")
	t.Setenv(EnvClientID, "env-client-id")
	t.Setenv(EnvRedirectURI, "http://127.0.0.1:9999/cb")

	if err := session.Save(ProviderID, "saved-session-token"); err != nil {
		t.Fatalf("session.Save failed: %v", err)
	}
	p := NewFromEnv()
	if p.token != "saved-session-token" {
		t.Fatalf("expected fallback token from session store, got %q", p.token)
	}
	if p.clientID != "env-client-id" || p.redirectURI != "http://127.0.0.1:9999/cb" {
		t.Fatalf("unexpected env config: clientID=%q redirectURI=%q", p.clientID, p.redirectURI)
	}
}

func TestSpotifySearchTranslationAndSubYearUnsupported(t *testing.T) {
	var capturedQ string
	var capturedOffset string
	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("type") != "track" {
			t.Errorf("expected type=track, got %q", r.URL.Query().Get("type"))
		}
		capturedQ = r.URL.Query().Get("q")
		capturedOffset = r.URL.Query().Get("offset")
		writeJSON(t, w, map[string]any{
			"tracks": map[string]any{
				"items":  []any{sampleTrackJSON("trk1", "Anti-Hero")},
				"total":  25,
				"limit":  1,
				"offset": 0,
				"next":   "https://api.spotify.com/v1/search?offset=1",
			},
		})
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("test-token"))
	ctx := context.Background()

	tr, err := v1.ParseTimeRange("2020..2022")
	if err != nil {
		t.Fatalf("ParseTimeRange failed: %v", err)
	}
	page, err := p.Search(ctx, v1.TrackSearchQuery{
		Query:  "Anti-Hero",
		Artist: "Taylor Swift",
		Album:  "Midnights",
		Time:   &tr,
	}, v1.PageRequest{Limit: 1})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	wantQ := `Anti-Hero artist:"Taylor Swift" album:Midnights year:2020-2022`
	if capturedQ != wantQ {
		t.Errorf("search q = %q, want %q", capturedQ, wantQ)
	}
	if capturedOffset != "0" {
		t.Errorf("offset = %q, want 0", capturedOffset)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "spotify:track:trk1" {
		t.Fatalf("unexpected search items: %+v", page.Items)
	}
	if page.NextCursor == nil || *page.NextCursor != "1" {
		t.Fatalf("expected next_cursor=1, got %v", page.NextCursor)
	}

	// Exact year and open-ended year ranges.
	exactYear, _ := v1.ParseTimeRange("2022")
	if _, err := p.Search(ctx, v1.TrackSearchQuery{Query: "test", Time: &exactYear}, v1.PageRequest{Limit: 5}); err != nil {
		t.Fatalf("exact year search failed: %v", err)
	}
	if capturedQ != "test year:2022" {
		t.Errorf("exact year q = %q, want %q", capturedQ, "test year:2022")
	}

	openAfter, _ := v1.ParseTimeRange("2020..")
	if _, err := p.Search(ctx, v1.TrackSearchQuery{Query: "test", Time: &openAfter}, v1.PageRequest{Limit: 5}); err != nil {
		t.Fatalf("open-ended after year search failed: %v", err)
	}
	if capturedQ != "test year:2020-9999" {
		t.Errorf("open-ended after q = %q, want %q", capturedQ, "test year:2020-9999")
	}

	openBefore, _ := v1.ParseTimeRange("..2019")
	if _, err := p.Search(ctx, v1.TrackSearchQuery{Query: "test", Time: &openBefore}, v1.PageRequest{Limit: 5}); err != nil {
		t.Fatalf("open-ended before year search failed: %v", err)
	}
	if capturedQ != "test year:0000-2019" {
		t.Errorf("open-ended before q = %q, want %q", capturedQ, "test year:0000-2019")
	}

	// Sub-year precision must fail fast with UNSUPPORTED.
	for _, raw := range []string{"2022-10", "2022-10-21", "2020..2022-10"} {
		sub, err := v1.ParseTimeRange(raw)
		if err != nil {
			t.Fatalf("ParseTimeRange(%q) failed: %v", raw, err)
		}
		_, err = p.Search(ctx, v1.TrackSearchQuery{Query: "test", Time: &sub}, v1.PageRequest{Limit: 5})
		var apiErr *v1.Error
		if !errors.As(err, &apiErr) || apiErr.Code != v1.UnsupportedCode {
			t.Errorf("Search(--time %s) error = %v, want UNSUPPORTED", raw, err)
		}
	}
}

func TestSpotifyTrackGet(t *testing.T) {
	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tracks/trk1" {
			writeJSON(t, w, sampleTrackJSON("trk1", "Anti-Hero"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		writeJSON(t, w, map[string]any{"error": map[string]any{"status": 404, "message": "Track not found"}})
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("test-token"))
	ctx := context.Background()

	details, err := p.Track(ctx, "spotify:track:trk1")
	if err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if details.ID != "spotify:track:trk1" || details.Title != "Anti-Hero" || details.ReleaseDate == nil || *details.ReleaseDate != "2022-10-21" {
		t.Fatalf("unexpected TrackDetails: %+v", details)
	}
	if details.Categories.Status != v1.Unsupported || details.Variants.Status != v1.Unsupported {
		t.Fatalf("expected unsupported lookups, got categories=%s variants=%s", details.Categories.Status, details.Variants.Status)
	}

	_, err = p.Track(ctx, "netease:track:12345")
	var apiErr *v1.Error
	if !errors.As(err, &apiErr) || apiErr.Code != v1.InvalidIDCode {
		t.Fatalf("expected INVALID_ID for wrong provider, got %v", err)
	}
}

func TestSpotifyLibraryBatchWriteAndDelete(t *testing.T) {
	var addChunks []int
	var removeChunks []int
	var likeChunks []int
	var unlikeChunks []int
	var deleteCalls int

	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			writeJSON(t, w, map[string]any{"id": "user42", "display_name": "Aki"})
		case r.Method == http.MethodGet && r.URL.Path == "/me/playlists":
			writeJSON(t, w, map[string]any{
				"total": 2,
				"items": []map[string]any{
					{"id": "pl1", "name": "Deep Focus", "collaborative": false, "owner": map[string]any{"id": "user42"}, "tracks": map[string]any{"total": 10}},
					{"id": "pl2", "name": "Curated Mix", "collaborative": false, "owner": map[string]any{"id": "other"}, "tracks": map[string]any{"total": 20}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/playlists/pl1/tracks":
			writeJSON(t, w, map[string]any{
				"total": 2,
				"items": []map[string]any{
					{"added_at": "2026-01-01T00:00:00Z", "track": sampleTrackJSON("trk1", "Anti-Hero")},
					{"added_at": "2026-01-02T00:00:00Z", "track": map[string]any{"id": "local1", "name": "Local", "is_local": true}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/me/tracks":
			writeJSON(t, w, map[string]any{
				"total": 1,
				"items": []map[string]any{
					{"added_at": "2026-01-05T10:00:00Z", "track": sampleTrackJSON("trk1", "Anti-Hero")},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/users/user42/playlists":
			writeJSON(t, w, map[string]any{"id": "pl_new", "name": "Created"})
		case r.Method == http.MethodPost && r.URL.Path == "/playlists/pl1/tracks":
			var body struct {
				URIs []string `json:"uris"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode add tracks body: %v", err)
			}
			addChunks = append(addChunks, len(body.URIs))
			writeJSON(t, w, map[string]any{"snapshot_id": "snap1"})
		case r.Method == http.MethodDelete && r.URL.Path == "/playlists/pl1/tracks":
			var body struct {
				Tracks []struct {
					URI string `json:"uri"`
				} `json:"tracks"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode remove tracks body: %v", err)
			}
			removeChunks = append(removeChunks, len(body.Tracks))
			writeJSON(t, w, map[string]any{"snapshot_id": "snap2"})
		case r.Method == http.MethodPut && r.URL.Path == "/me/tracks":
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode like body: %v", err)
			}
			likeChunks = append(likeChunks, len(body.IDs))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/me/tracks":
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode unlike body: %v", err)
			}
			unlikeChunks = append(unlikeChunks, len(body.IDs))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/playlists/pl1/followers":
			deleteCalls++
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("test-token"))
	ctx := context.Background()

	mine, err := p.Playlists(ctx, v1.ScopeMine, v1.PageRequest{Limit: 20})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != "spotify:playlist:pl1" || !mine.Items[0].Writable {
		t.Fatalf("Playlists(mine) failed: %+v %v", mine, err)
	}
	saved, err := p.Playlists(ctx, v1.ScopeSaved, v1.PageRequest{Limit: 20})
	if err != nil || len(saved.Items) != 1 || saved.Items[0].ID != "spotify:playlist:pl2" || saved.Items[0].Writable {
		t.Fatalf("Playlists(saved) failed: %+v %v", saved, err)
	}
	likesScope, err := p.Playlists(ctx, v1.ScopeLikes, v1.PageRequest{Limit: 20})
	if err != nil || len(likesScope.Items) != 0 {
		t.Fatalf("Playlists(likes) expected empty, got %+v %v", likesScope, err)
	}

	entries, err := p.Tracks(ctx, "spotify:playlist:pl1", v1.PageRequest{Limit: 20})
	if err != nil || len(entries.Items) != 1 || entries.Items[0].Track.ID != "spotify:track:trk1" {
		t.Fatalf("Tracks failed: %+v %v", entries, err)
	}

	plID := v1.ID("spotify:playlist:pl1")
	found, err := p.FindTrack(ctx, v1.FindTrack{TrackID: "spotify:track:trk1", PlaylistID: &plID}, v1.PageRequest{Limit: 10})
	if err != nil || len(found.Items) != 1 {
		t.Fatalf("FindTrack(playlist) failed: %+v %v", found, err)
	}
	foundAll, err := p.FindTrack(ctx, v1.FindTrack{TrackID: "spotify:track:trk1"}, v1.PageRequest{Limit: 10})
	if err != nil || len(foundAll.Items) != 1 || foundAll.Items[0].Playlist.ID != "spotify:playlist:pl1" {
		t.Fatalf("FindTrack(all) failed: %+v %v", foundAll, err)
	}

	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 20})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].LikedAt == nil {
		t.Fatalf("Likes failed: %+v %v", likes, err)
	}

	// CreatePlaylist dry-run and real write.
	dryCreate, err := p.CreatePlaylist(ctx, "Test", v1.WriteOptions{DryRun: true})
	if err != nil || !dryCreate.DryRun || dryCreate.Changed {
		t.Fatalf("CreatePlaylist(dry-run) failed: %+v %v", dryCreate, err)
	}
	created, err := p.CreatePlaylist(ctx, "Test", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "spotify:playlist:pl_new" {
		t.Fatalf("CreatePlaylist failed: %+v %v", created, err)
	}

	// Batch playlist add/remove chunking at 100 tracks.
	trackIDs := make([]v1.ID, 125)
	for i := range trackIDs {
		trackIDs[i] = v1.ID(fmt.Sprintf("spotify:track:t%d", i))
	}
	dryBatch, err := p.SetPlaylistEntries(ctx, "spotify:playlist:pl1", trackIDs[:3], true, v1.WriteOptions{DryRun: true})
	if err != nil || len(dryBatch.Items) != 3 || len(addChunks) != 0 {
		t.Fatalf("SetPlaylistEntries(dry-run) failed: %+v %v chunks=%v", dryBatch, err, addChunks)
	}
	addRes, err := p.SetPlaylistEntries(ctx, "spotify:playlist:pl1", trackIDs, true, v1.WriteOptions{})
	if err != nil || addRes.Summary.Changed != 125 || len(addChunks) != 2 || addChunks[0] != 100 || addChunks[1] != 25 {
		t.Fatalf("SetPlaylistEntries(add) failed: summary=%+v chunks=%v err=%v", addRes.Summary, addChunks, err)
	}
	remRes, err := p.SetPlaylistEntries(ctx, "spotify:playlist:pl1", trackIDs, false, v1.WriteOptions{})
	if err != nil || remRes.Summary.Changed != 125 || len(removeChunks) != 2 || removeChunks[0] != 100 || removeChunks[1] != 25 {
		t.Fatalf("SetPlaylistEntries(remove) failed: summary=%+v chunks=%v err=%v", remRes.Summary, removeChunks, err)
	}

	// Batch likes chunking at 50 tracks.
	likeIDs := trackIDs[:65]
	dryLike, err := p.SetLikedBatch(ctx, likeIDs[:2], true, v1.WriteOptions{DryRun: true})
	if err != nil || len(dryLike.Items) != 2 || len(likeChunks) != 0 {
		t.Fatalf("SetLikedBatch(dry-run) failed: %+v %v", dryLike, err)
	}
	likeRes, err := p.SetLikedBatch(ctx, likeIDs, true, v1.WriteOptions{})
	if err != nil || likeRes.Summary.Changed != 65 || len(likeChunks) != 2 || likeChunks[0] != 50 || likeChunks[1] != 15 {
		t.Fatalf("SetLikedBatch(like) failed: summary=%+v chunks=%v err=%v", likeRes.Summary, likeChunks, err)
	}
	unlikeRes, err := p.SetLikedBatch(ctx, likeIDs, false, v1.WriteOptions{})
	if err != nil || unlikeRes.Summary.Changed != 65 || len(unlikeChunks) != 2 || unlikeChunks[0] != 50 || unlikeChunks[1] != 15 {
		t.Fatalf("SetLikedBatch(unlike) failed: summary=%+v chunks=%v err=%v", unlikeRes.Summary, unlikeChunks, err)
	}

	// DeletePlaylist dry-run and real delete.
	dryDel, err := p.DeletePlaylist(ctx, "spotify:playlist:pl1", v1.WriteOptions{DryRun: true})
	if err != nil || !dryDel.DryRun || deleteCalls != 0 {
		t.Fatalf("DeletePlaylist(dry-run) failed: %+v %v", dryDel, err)
	}
	delRes, err := p.DeletePlaylist(ctx, "spotify:playlist:pl1", v1.WriteOptions{})
	if err != nil || !delRes.Changed || deleteCalls != 1 {
		t.Fatalf("DeletePlaylist failed: %+v %v calls=%d", delRes, err, deleteCalls)
	}
}

func TestSpotifyHistoryRecentAndTop(t *testing.T) {
	var topRanges []string
	var recentBefore string

	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/me/player/recently-played":
			recentBefore = r.URL.Query().Get("before")
			writeJSON(t, w, map[string]any{
				"items": []map[string]any{
					{"played_at": "2026-01-10T12:00:00Z", "track": sampleTrackJSON("trk1", "Anti-Hero")},
				},
				"cursors": map[string]any{"before": "1736510400000"},
				"next":    "https://api.spotify.com/v1/me/player/recently-played?before=1736510400000",
			})
		case "/me/top/tracks":
			topRanges = append(topRanges, r.URL.Query().Get("time_range"))
			writeJSON(t, w, map[string]any{
				"items": []any{sampleTrackJSON("trk1", "Anti-Hero")},
				"total": 1,
			})
		default:
			http.NotFound(w, r)
		}
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("test-token"))
	ctx := context.Background()

	recent, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10, Cursor: "1736590000000"})
	if err != nil || len(recent.Items) != 1 || recent.NextCursor == nil || *recent.NextCursor != "1736510400000" {
		t.Fatalf("Recent failed: %+v %v", recent, err)
	}
	if recentBefore != "1736590000000" {
		t.Errorf("expected before cursor 1736590000000, got %q", recentBefore)
	}

	topWeek, err := p.Top(ctx, v1.HistoryWindow{Range: "week"}, v1.PageRequest{Limit: 10})
	if err != nil || len(topWeek.Items) != 1 || topWeek.Items[0].Timeframe != "week" || topWeek.Items[0].Rank != 1 {
		t.Fatalf("Top(week) failed: %+v %v", topWeek, err)
	}
	topAll, err := p.Top(ctx, v1.HistoryWindow{Range: "all"}, v1.PageRequest{Limit: 10})
	if err != nil || len(topAll.Items) != 1 || topAll.Items[0].Timeframe != "all_time" {
		t.Fatalf("Top(all) failed: %+v %v", topAll, err)
	}
	if len(topRanges) != 2 || topRanges[0] != "short_term" || topRanges[1] != "long_term" {
		t.Fatalf("unexpected time_range params: %v", topRanges)
	}
}

func TestSpotifyAuthStatusAndBegin(t *testing.T) {
	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/me" {
			writeJSON(t, w, map[string]any{"id": "user42", "display_name": "Aki"})
			return
		}
		http.NotFound(w, r)
	})
	defer srv.Close()
	ctx := context.Background()

	// Unauthenticated status.
	unauth := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	st, err := unauth.Status(ctx)
	if err != nil || st.Status != v1.RequiresAuth {
		t.Fatalf("unauth Status = %+v, %v", st, err)
	}

	// Expired token -> Status returns RequiresAuth (not error).
	expired := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("bad-token"))
	st, err = expired.Status(ctx)
	if err != nil || st.Status != v1.RequiresAuth {
		t.Fatalf("expired Status = %+v, %v", st, err)
	}

	// Valid token -> Available.
	authed := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("test-token"))
	st, err = authed.Status(ctx)
	if err != nil || st.Status != v1.Available || !strings.Contains(st.Description, "Aki") {
		t.Fatalf("authed Status = %+v, %v", st, err)
	}

	// Begin without client ID -> NOT_CONFIGURED.
	_, err = unauth.Begin(ctx)
	var apiErr *v1.Error
	if !errors.As(err, &apiErr) || apiErr.Code != v1.NotConfiguredCode {
		t.Fatalf("Begin without clientID = %v, want NOT_CONFIGURED", err)
	}

	// Begin with client ID -> valid PKCE S256 URL.
	configured := New(
		WithAuthBaseURL("https://accounts.example.test"),
		WithClientID("my-client-id"),
		WithRedirectURI("http://127.0.0.1:8888/callback"),
	)
	start, err := configured.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	parsed, err := url.Parse(start.HandoffURL)
	if err != nil {
		t.Fatalf("parse handoff URL: %v", err)
	}
	if parsed.Host != "accounts.example.test" || parsed.Path != "/authorize" {
		t.Fatalf("unexpected authorize URL: %s", start.HandoffURL)
	}
	q := parsed.Query()
	if q.Get("client_id") != "my-client-id" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("missing PKCE query params in %s", start.HandoffURL)
	}
	if !strings.Contains(q.Get("scope"), "playlist-modify-private") || !strings.Contains(q.Get("scope"), "user-top-read") {
		t.Fatalf("missing expected scopes: %q", q.Get("scope"))
	}
}

func TestSpotifyHTTPErrorMapping(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		headers  map[string]string
		wantCode v1.Code
	}{
		{name: "rate_limited", status: http.StatusTooManyRequests, headers: map[string]string{"Retry-After": "12"}, wantCode: v1.RateLimitedCode},
		{name: "unauthorized", status: http.StatusUnauthorized, wantCode: v1.AuthRequiredCode},
		{name: "forbidden", status: http.StatusForbidden, wantCode: v1.AuthRequiredCode},
		{name: "not_found", status: http.StatusNotFound, wantCode: v1.NotFoundCode},
		{name: "server_error", status: http.StatusBadGateway, wantCode: v1.UpstreamCode},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				writeJSON(t, w, map[string]any{"error": map[string]any{"status": tc.status, "message": tc.name}})
			}))
			defer srv.Close()

			p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithToken("test-token"))
			_, err := p.Track(context.Background(), "spotify:track:trk1")
			var apiErr *v1.Error
			if !errors.As(err, &apiErr) || apiErr.Code != tc.wantCode {
				t.Fatalf("HTTP %d -> err=%v, want code %s", tc.status, err, tc.wantCode)
			}
			if tc.status == http.StatusTooManyRequests && apiErr.Details["retry_after"] != "12" {
				t.Errorf("expected retry_after=12 in details, got %+v", apiErr.Details)
			}
		})
	}
}

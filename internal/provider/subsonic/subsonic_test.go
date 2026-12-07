package subsonic

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

func verifySubsonicAuth(t *testing.T, r *http.Request, wantUser, wantPass string) {
	t.Helper()
	q := r.URL.Query()
	if got := q.Get("u"); got != wantUser {
		t.Errorf("query u = %q, want %q", got, wantUser)
	}
	if got := q.Get("v"); got != apiVersion {
		t.Errorf("query v = %q, want %q", got, apiVersion)
	}
	if got := q.Get("c"); got != clientName {
		t.Errorf("query c = %q, want %q", got, clientName)
	}
	if got := q.Get("f"); got != "json" {
		t.Errorf("query f = %q, want json", got)
	}
	salt := q.Get("s")
	token := q.Get("t")
	if salt == "" || token == "" {
		t.Errorf("missing salt (%q) or token (%q)", salt, token)
		return
	}
	sum := md5.Sum([]byte(wantPass + salt))
	wantToken := hex.EncodeToString(sum[:])
	if token != wantToken {
		t.Errorf("token = %q, want md5(password+salt) = %q", token, wantToken)
	}
}

func writeSubsonicJSON(w http.ResponseWriter, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"subsonic-response": body,
	})
}

func TestCapabilitiesUnconfiguredAndConfigured(t *testing.T) {
	ctx := context.Background()

	unconf := New()
	info, err := provider.Inspect(ctx, unconf)
	if err != nil {
		t.Fatalf("Inspect unconfigured: %v", err)
	}
	if info.ID != ProviderID || info.DisplayName != DisplayNameText {
		t.Fatalf("unexpected info header: %+v", info)
	}
	if info.Capabilities[v1.AccountAuth] != v1.Available {
		t.Errorf("AccountAuth = %q, want available", info.Capabilities[v1.AccountAuth])
	}
	for _, capKey := range []v1.Capability{
		v1.CatalogSearch,
		v1.TrackGet,
		v1.DiscoverBySeed,
		v1.PlatformCategories,
		v1.CategorySearch,
		v1.PlaylistRead,
		v1.PlaylistCreate,
		v1.PlaylistWrite,
		v1.PlaylistDelete,
		v1.LikesRead,
		v1.LikesWrite,
		v1.HistoryRecent,
	} {
		if got := info.Capabilities[capKey]; got != v1.NotConfigured {
			t.Errorf("unconfigured cap %s = %q, want %q", capKey, got, v1.NotConfigured)
		}
	}
	for _, unsupported := range []v1.Capability{v1.HistoryTop, v1.TrackRecommend, v1.TasteSnapshot} {
		if got := info.Capabilities[unsupported]; got != v1.Unsupported {
			t.Errorf("unconfigured cap %s = %q, want %q", unsupported, got, v1.Unsupported)
		}
	}

	conf := New(WithBaseURL("https://music.example.com"), WithCredentials("alice", "s3cr3t"))
	confInfo, err := provider.Inspect(ctx, conf)
	if err != nil {
		t.Fatalf("Inspect configured: %v", err)
	}
	for _, capKey := range []v1.Capability{
		v1.CatalogSearch,
		v1.TrackGet,
		v1.DiscoverBySeed,
		v1.PlatformCategories,
		v1.CategorySearch,
		v1.PlaylistRead,
		v1.PlaylistCreate,
		v1.PlaylistWrite,
		v1.PlaylistDelete,
		v1.LikesRead,
		v1.LikesWrite,
		v1.HistoryRecent,
		v1.AccountAuth,
	} {
		if got := confInfo.Capabilities[capKey]; got != v1.Available {
			t.Errorf("configured cap %s = %q, want %q", capKey, got, v1.Available)
		}
	}
	for _, unsupported := range []v1.Capability{v1.HistoryTop, v1.TrackRecommend, v1.TasteSnapshot} {
		if got := confInfo.Capabilities[unsupported]; got != v1.Unsupported {
			t.Errorf("configured cap %s = %q, want %q", unsupported, got, v1.Unsupported)
		}
	}

	if confInfo.Search == nil {
		t.Fatal("expected SearchCapabilities to be populated")
	}
	wantFilters := []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum}
	if !reflect.DeepEqual(confInfo.Search.Filters, wantFilters) {
		t.Errorf("search filters = %v, want %v", confInfo.Search.Filters, wantFilters)
	}
	wantSorts := []v1.TrackSort{v1.SortRelevance}
	if !reflect.DeepEqual(confInfo.Search.Sorts, wantSorts) {
		t.Errorf("search sorts = %v, want %v", confInfo.Search.Sorts, wantSorts)
	}
}

func TestAuthTokenStatusBeginAndPoll(t *testing.T) {
	ctx := context.Background()
	salts := map[string]bool{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/ping.view" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		q := r.URL.Query()
		salts[q.Get("s")] = true
		if q.Get("u") == "baduser" {
			writeSubsonicJSON(w, map[string]any{
				"status":  "failed",
				"version": "1.16.1",
				"error":   map[string]any{"code": 40, "message": "Wrong username or password"},
			})
			return
		}
		verifySubsonicAuth(t, r, "alice", "pass123")
		writeSubsonicJSON(w, map[string]any{
			"status":        "ok",
			"version":       "1.16.1",
			"type":          "navidrome",
			"serverVersion": "0.53.3",
			"openSubsonic":  true,
		})
	}))
	defer srv.Close()

	// Unconfigured status & begin
	unconf := New(WithHTTPClient(srv.Client()))
	st, err := unconf.Status(ctx)
	if err != nil {
		t.Fatalf("Status unconfigured: %v", err)
	}
	if st.Status != v1.NotConfigured {
		t.Errorf("unconfigured status = %q, want %q", st.Status, v1.NotConfigured)
	}
	beginUnconf, err := unconf.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin unconfigured: %v", err)
	}
	if beginUnconf.Method != "server_credentials" || beginUnconf.HandoffURL != defaultHandoffURL {
		t.Errorf("unexpected Begin unconfigured: %+v", beginUnconf)
	}

	// Configured status & begin
	p := New(WithBaseURL(srv.URL), WithCredentials("alice", "pass123"), WithHTTPClient(srv.Client()))
	st, err = p.Status(ctx)
	if err != nil {
		t.Fatalf("Status configured: %v", err)
	}
	if st.Status != v1.Available || !strings.Contains(st.Description, "Navidrome 0.53.3") || !strings.Contains(st.Description, "1.16.1") {
		t.Errorf("unexpected configured Status: %+v", st)
	}
	beginConf, err := p.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin configured: %v", err)
	}
	if beginConf.HandoffURL != srv.URL {
		t.Errorf("Begin HandoffURL = %q, want %q", beginConf.HandoffURL, srv.URL)
	}

	// Wrong credentials -> RequiresAuth
	bad := New(WithBaseURL(srv.URL), WithCredentials("baduser", "wrong"), WithHTTPClient(srv.Client()))
	badSt, err := bad.Status(ctx)
	if err != nil {
		t.Fatalf("Status bad creds: %v", err)
	}
	if badSt.Status != v1.RequiresAuth {
		t.Errorf("bad creds status = %q, want %q", badSt.Status, v1.RequiresAuth)
	}

	// Poll with pipe format and persist to temp session file
	sessFile := filepath.Join(t.TempDir(), "sessions.json")
	t.Setenv(session.EnvPath, sessFile)
	t.Setenv(EnvURL, "")
	t.Setenv(EnvUser, "")
	t.Setenv(EnvPassword, "")

	pollRes, err := unconf.Poll(ctx, srv.URL+"|alice|pass123")
	if err != nil {
		t.Fatalf("Poll pipe format: %v", err)
	}
	if !pollRes.Authorized || pollRes.State != "authorized" {
		t.Errorf("unexpected Poll result: %+v", pollRes)
	}

	// Verify NewFromEnv reloads persisted JSON session
	reloaded := NewFromEnv()
	reloaded.httpClient = srv.Client()
	reloadedSt, err := reloaded.Status(ctx)
	if err != nil || reloadedSt.Status != v1.Available {
		t.Fatalf("NewFromEnv reloaded status = %+v, err = %v", reloadedSt, err)
	}

	// Poll with JSON format
	jsonKey, _ := json.Marshal(map[string]string{
		"url":      srv.URL,
		"user":     "alice",
		"password": "pass123",
	})
	pollJSONRes, err := unconf.Poll(ctx, string(jsonKey))
	if err != nil || !pollJSONRes.Authorized {
		t.Fatalf("Poll JSON format = %+v, err = %v", pollJSONRes, err)
	}

	// Ensure salts were randomized across multiple calls
	if len(salts) < 2 {
		t.Errorf("expected multiple distinct random salts, got %d", len(salts))
	}
}

func TestSearchTrackAndRelated(t *testing.T) {
	ctx := context.Background()
	var similar2Fail bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifySubsonicAuth(t, r, "alice", "secret")
		q := r.URL.Query()
		switch r.URL.Path {
		case "/rest/search3.view":
			if q.Get("query") != "midnight daft discovery" {
				t.Errorf("search query = %q, want %q", q.Get("query"), "midnight daft discovery")
			}
			if q.Get("artistCount") != "0" || q.Get("albumCount") != "0" {
				t.Errorf("expected artistCount=0 and albumCount=0, got %s/%s", q.Get("artistCount"), q.Get("albumCount"))
			}
			if q.Get("songCount") != "3" || q.Get("songOffset") != "0" {
				t.Errorf("expected songCount=3 songOffset=0, got %s/%s", q.Get("songCount"), q.Get("songOffset"))
			}
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"searchResult3": map[string]any{
					"song": []map[string]any{
						{"id": "s1", "title": "Track One", "artist": "Daft Punk", "artistId": "ar1", "album": "Discovery", "albumId": "al1", "duration": 200, "year": 2001},
						{"id": "s2", "title": "Track Two", "artist": "Daft Punk", "artistId": "ar1", "album": "Discovery", "albumId": "al1", "duration": 180, "year": 2001},
						{"id": "s3", "title": "Track Three", "artist": "Daft Punk", "artistId": "ar1", "album": "Discovery", "albumId": "al1", "duration": 210, "year": 2001},
					},
				},
			})
		case "/rest/getSong.view":
			if q.Get("id") != "s1" {
				writeSubsonicJSON(w, map[string]any{
					"status":  "failed",
					"version": "1.16.1",
					"error":   map[string]any{"code": 70, "message": "Song not found"},
				})
				return
			}
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"song": map[string]any{
					"id":       "s1",
					"title":    "Track One",
					"artist":   "Daft Punk",
					"artistId": "ar1",
					"album":    "Discovery",
					"albumId":  "al1",
					"genre":    "French House",
					"duration": 200,
					"year":     2001,
				},
			})
		case "/rest/getSimilarSongs2.view":
			if similar2Fail {
				writeSubsonicJSON(w, map[string]any{
					"status":  "failed",
					"version": "1.16.1",
					"error":   map[string]any{"code": 0, "message": "not supported"},
				})
				return
			}
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"similarSongs2": map[string]any{
					"song": []map[string]any{
						{"id": "s9", "title": "Similar Two", "artist": "Justice", "artistId": "ar9", "genre": "Electronic", "duration": 240},
					},
				},
			})
		case "/rest/getSimilarSongs.view":
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"similarSongs": map[string]any{
					"song": []map[string]any{
						{"id": "s8", "title": "Fallback Similar", "artist": "Kavinsky", "duration": 220},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithCredentials("alice", "secret"), WithHTTPClient(srv.Client()))

	// Search with pagination
	page, err := p.Search(ctx, v1.TrackSearchQuery{Query: "midnight", Artist: "daft", Album: "discovery"}, v1.PageRequest{Limit: 2})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("Search len = %d, want 2", len(page.Items))
	}
	if page.NextCursor == nil || *page.NextCursor != "2" {
		t.Errorf("Search NextCursor = %v, want \"2\"", page.NextCursor)
	}
	if page.Items[0].ID != "subsonic:track:s1" || page.Items[0].DurationMS == nil || *page.Items[0].DurationMS != 200000 {
		t.Errorf("unexpected track[0]: %+v", page.Items[0])
	}
	if page.Items[0].ReleaseDate == nil || *page.Items[0].ReleaseDate != "2001" {
		t.Errorf("unexpected ReleaseDate: %v", page.Items[0].ReleaseDate)
	}

	// Track details with genre populated in Categories
	details, err := p.Track(ctx, "subsonic:track:s1")
	if err != nil {
		t.Fatalf("Track: %v", err)
	}
	if details.Categories.Status != v1.Available || len(details.Categories.Items) != 1 || details.Categories.Items[0].Name != "French House" {
		t.Errorf("unexpected Track categories: %+v", details.Categories)
	}
	if _, _, err := v1.ParseID(string(details.Categories.Items[0].ID), v1.CategoryKind); err != nil {
		t.Errorf("genre category ID failed v1.ParseID: %v", err)
	}
	if details.Variants.Status != v1.Unsupported {
		t.Errorf("Track variants status = %q, want unsupported", details.Variants.Status)
	}

	// Related primary (getSimilarSongs2)
	rel, err := p.Related(ctx, "subsonic:track:s1", false, v1.PageRequest{Limit: 5})
	if err != nil {
		t.Fatalf("Related primary: %v", err)
	}
	if len(rel.Items) != 1 || rel.Items[0].Track.ID != "subsonic:track:s9" {
		t.Errorf("unexpected Related primary: %+v", rel.Items)
	}

	// Related fallback (getSimilarSongs)
	similar2Fail = true
	relFB, err := p.Related(ctx, "subsonic:track:s1", false, v1.PageRequest{Limit: 5})
	if err != nil {
		t.Fatalf("Related fallback: %v", err)
	}
	if len(relFB.Items) != 1 || relFB.Items[0].Track.ID != "subsonic:track:s8" {
		t.Errorf("unexpected Related fallback: %+v", relFB.Items)
	}
}

func TestCategoriesWithSpacesAndSpecialChars(t *testing.T) {
	ctx := context.Background()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifySubsonicAuth(t, r, "alice", "secret")
		switch r.URL.Path {
		case "/rest/getGenres.view":
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"genres": map[string]any{
					"genre": []map[string]any{
						{"value": "Hip Hop", "songCount": 42, "albumCount": 5},
						{"value": "R&B", "songCount": 18, "albumCount": 3},
					},
				},
			})
		case "/rest/getSongsByGenre.view":
			genre := r.URL.Query().Get("genre")
			switch genre {
			case "Hip Hop":
				writeSubsonicJSON(w, map[string]any{
					"status":  "ok",
					"version": "1.16.1",
					"songsByGenre": map[string]any{
						"song": []map[string]any{
							{"id": "hh1", "title": "Boom Bap", "artist": "MC", "genre": "Hip Hop", "duration": 195},
						},
					},
				})
			case "R&B":
				writeSubsonicJSON(w, map[string]any{
					"status":  "ok",
					"version": "1.16.1",
					"songsByGenre": map[string]any{
						"song": []map[string]any{
							{"id": "rb1", "title": "Velvet", "artist": "Singer", "genre": "R&B", "duration": 215},
						},
					},
				})
			default:
				t.Errorf("unexpected genre query %q", genre)
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithCredentials("alice", "secret"), WithHTTPClient(srv.Client()))

	cats, err := p.ListCategories(ctx, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	if len(cats.Items) != 2 {
		t.Fatalf("ListCategories len = %d, want 2", len(cats.Items))
	}
	for _, c := range cats.Items {
		prov, native, parseErr := v1.ParseID(string(c.ID), v1.CategoryKind)
		if parseErr != nil || prov != ProviderID || !strings.HasPrefix(native, "g_") {
			t.Errorf("category %q produced invalid ID %q (err=%v)", c.Name, c.ID, parseErr)
		}
	}

	// Query "Hip Hop"
	hitsHH, err := p.FindByCategories(ctx, v1.CategoryQuery{CategoryIDs: []v1.ID{cats.Items[0].ID}, Mode: v1.MatchAny}, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("FindByCategories Hip Hop: %v", err)
	}
	if len(hitsHH.Items) != 1 || hitsHH.Items[0].Track.ID != "subsonic:track:hh1" {
		t.Errorf("unexpected Hip Hop hits: %+v", hitsHH.Items)
	}

	// Query "R&B"
	hitsRB, err := p.FindByCategories(ctx, v1.CategoryQuery{CategoryIDs: []v1.ID{cats.Items[1].ID}, Mode: v1.MatchAny}, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("FindByCategories R&B: %v", err)
	}
	if len(hitsRB.Items) != 1 || hitsRB.Items[0].Track.ID != "subsonic:track:rb1" {
		t.Errorf("unexpected R&B hits: %+v", hitsRB.Items)
	}
}

func TestLibraryPlaylistsBatchWritesAndLikes(t *testing.T) {
	ctx := context.Background()

	var addedIDs []string
	var removedIndices []string
	var starredIDs []string
	var unstarredIDs []string
	var deletedID string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifySubsonicAuth(t, r, "alice", "secret")
		q := r.URL.Query()
		switch r.URL.Path {
		case "/rest/getPlaylists.view":
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"playlists": map[string]any{
					"playlist": []map[string]any{
						{"id": "pl1", "name": "My Mix", "owner": "alice", "songCount": 3, "public": false},
						{"id": "pl2", "name": "Bob Shared", "owner": "bob", "songCount": 1, "public": true},
					},
				},
			})
		case "/rest/getPlaylist.view":
			if q.Get("id") == "pl1" {
				writeSubsonicJSON(w, map[string]any{
					"status":  "ok",
					"version": "1.16.1",
					"playlist": map[string]any{
						"id":        "pl1",
						"name":      "My Mix",
						"owner":     "alice",
						"songCount": 3,
						"entry": []map[string]any{
							{"id": "t1", "title": "One", "artist": "A", "duration": 100},
							{"id": "t2", "title": "Two", "artist": "B", "duration": 120},
							{"id": "t3", "title": "Three", "artist": "C", "duration": 140},
						},
					},
				})
				return
			}
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"playlist": map[string]any{
					"id":        "pl2",
					"name":      "Bob Shared",
					"owner":     "bob",
					"songCount": 1,
					"entry": []map[string]any{
						{"id": "t9", "title": "Nine", "artist": "Z", "duration": 90},
					},
				},
			})
		case "/rest/createPlaylist.view":
			if q.Get("name") != "Road Trip" {
				t.Errorf("createPlaylist name = %q, want Road Trip", q.Get("name"))
			}
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"playlist": map[string]any{
					"id":    "pl99",
					"name":  "Road Trip",
					"owner": "alice",
				},
			})
		case "/rest/deletePlaylist.view":
			deletedID = q.Get("id")
			writeSubsonicJSON(w, map[string]any{"status": "ok", "version": "1.16.1"})
		case "/rest/updatePlaylist.view":
			if q.Get("playlistId") != "pl1" {
				t.Errorf("updatePlaylist playlistId = %q, want pl1", q.Get("playlistId"))
			}
			if ids := q["songIdToAdd"]; len(ids) > 0 {
				addedIDs = append([]string(nil), ids...)
			}
			if idxs := q["songIndexToRemove"]; len(idxs) > 0 {
				removedIndices = append([]string(nil), idxs...)
			}
			writeSubsonicJSON(w, map[string]any{"status": "ok", "version": "1.16.1"})
		case "/rest/getStarred2.view":
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"starred2": map[string]any{
					"song": []map[string]any{
						{"id": "t1", "title": "One", "artist": "A", "starred": "2025-02-01T12:00:00Z"},
					},
				},
			})
		case "/rest/star.view":
			starredIDs = append([]string(nil), q["id"]...)
			writeSubsonicJSON(w, map[string]any{"status": "ok", "version": "1.16.1"})
		case "/rest/unstar.view":
			unstarredIDs = append([]string(nil), q["id"]...)
			writeSubsonicJSON(w, map[string]any{"status": "ok", "version": "1.16.1"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithCredentials("alice", "secret"), WithHTTPClient(srv.Client()))

	// Playlists ownership & scope filtering
	allPL, err := p.Playlists(ctx, v1.ScopeAll, v1.PageRequest{Limit: 10})
	if err != nil || len(allPL.Items) != 2 {
		t.Fatalf("Playlists(all) = %+v, err = %v", allPL, err)
	}
	if allPL.Items[0].Scope != v1.ScopeMine || !allPL.Items[0].Writable {
		t.Errorf("expected pl1 ScopeMine & writable, got %+v", allPL.Items[0])
	}
	if allPL.Items[1].Scope != v1.ScopeSaved || allPL.Items[1].Writable {
		t.Errorf("expected pl2 ScopeSaved & !writable, got %+v", allPL.Items[1])
	}
	minePL, err := p.Playlists(ctx, v1.ScopeMine, v1.PageRequest{Limit: 10})
	if err != nil || len(minePL.Items) != 1 {
		t.Fatalf("Playlists(mine) = %+v, err = %v", minePL, err)
	}

	// Tracks with index-based entry IDs
	entries, err := p.Tracks(ctx, "subsonic:playlist:pl1", v1.PageRequest{Limit: 10})
	if err != nil || len(entries.Items) != 3 {
		t.Fatalf("Tracks = %+v, err = %v", entries, err)
	}
	if entries.Items[1].ID == nil || *entries.Items[1].ID != "subsonic:entry:1" {
		t.Errorf("entry[1].ID = %v, want subsonic:entry:1", entries.Items[1].ID)
	}

	// FindTrack across all playlists
	found, err := p.FindTrack(ctx, v1.FindTrack{TrackID: "subsonic:track:t2"}, v1.PageRequest{Limit: 10})
	if err != nil || len(found.Items) != 1 || found.Items[0].Playlist.ID != "subsonic:playlist:pl1" {
		t.Fatalf("FindTrack = %+v, err = %v", found, err)
	}

	// CreatePlaylist DryRun & real
	dryCreate, err := p.CreatePlaylist(ctx, "Road Trip", v1.WriteOptions{DryRun: true})
	if err != nil || !dryCreate.DryRun || dryCreate.Changed {
		t.Fatalf("CreatePlaylist dry-run = %+v, err = %v", dryCreate, err)
	}
	created, err := p.CreatePlaylist(ctx, "Road Trip", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "subsonic:playlist:pl99" {
		t.Fatalf("CreatePlaylist = %+v, err = %v", created, err)
	}

	// Batch add
	addRes, err := p.SetPlaylistEntries(ctx, "subsonic:playlist:pl1", []v1.ID{"subsonic:track:t10", "subsonic:track:t11"}, true, v1.WriteOptions{})
	if err != nil || addRes.Summary.Changed != 2 {
		t.Fatalf("SetPlaylistEntries(add) = %+v, err = %v", addRes, err)
	}
	if !reflect.DeepEqual(addedIDs, []string{"t10", "t11"}) {
		t.Errorf("addedIDs = %v, want [t10 t11]", addedIDs)
	}

	// Batch remove (t1 at index 0, t3 at index 2, t404 absent -> descending [2, 0])
	remRes, err := p.SetPlaylistEntries(ctx, "subsonic:playlist:pl1", []v1.ID{"subsonic:track:t1", "subsonic:track:t3", "subsonic:track:t404"}, false, v1.WriteOptions{})
	if err != nil || remRes.Summary.Changed != 2 || remRes.Summary.Unchanged != 1 {
		t.Fatalf("SetPlaylistEntries(remove) = %+v, err = %v", remRes, err)
	}
	if !reflect.DeepEqual(removedIndices, []string{"2", "0"}) {
		t.Errorf("removedIndices = %v, want [2 0]", removedIndices)
	}

	// DeletePlaylist DryRun & real
	dryDel, err := p.DeletePlaylist(ctx, "subsonic:playlist:pl99", v1.WriteOptions{DryRun: true})
	if err != nil || !dryDel.DryRun || deletedID != "" {
		t.Fatalf("DeletePlaylist dry-run = %+v, deletedID=%q, err = %v", dryDel, deletedID, err)
	}
	delRes, err := p.DeletePlaylist(ctx, "subsonic:playlist:pl99", v1.WriteOptions{})
	if err != nil || !delRes.Changed || deletedID != "pl99" {
		t.Fatalf("DeletePlaylist = %+v, deletedID=%q, err = %v", delRes, deletedID, err)
	}

	// Likes, star, unstar
	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 10})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].LikedAt == nil || *likes.Items[0].LikedAt != "2025-02-01T12:00:00Z" {
		t.Fatalf("Likes = %+v, err = %v", likes, err)
	}
	starRes, err := p.SetLikedBatch(ctx, []v1.ID{"subsonic:track:t1", "subsonic:track:t2"}, true, v1.WriteOptions{})
	if err != nil || starRes.Summary.Changed != 2 || !reflect.DeepEqual(starredIDs, []string{"t1", "t2"}) {
		t.Fatalf("SetLikedBatch(true) = %+v, starred=%v, err=%v", starRes, starredIDs, err)
	}
	unstarRes, err := p.SetLikedBatch(ctx, []v1.ID{"subsonic:track:t2"}, false, v1.WriteOptions{})
	if err != nil || unstarRes.Summary.Changed != 1 || !reflect.DeepEqual(unstarredIDs, []string{"t2"}) {
		t.Fatalf("SetLikedBatch(false) = %+v, unstarred=%v, err=%v", unstarRes, unstarredIDs, err)
	}
}

func TestHistoryRecentAndTopUnsupported(t *testing.T) {
	ctx := context.Background()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifySubsonicAuth(t, r, "alice", "secret")
		q := r.URL.Query()
		switch r.URL.Path {
		case "/rest/getAlbumList2.view":
			if q.Get("type") != "recent" || q.Get("size") != "10" {
				t.Errorf("unexpected getAlbumList2 params: %v", q)
			}
			writeSubsonicJSON(w, map[string]any{
				"status":  "ok",
				"version": "1.16.1",
				"albumList2": map[string]any{
					"album": []map[string]any{
						{"id": "al1", "name": "Album 1", "played": "2025-03-01T10:00:00Z"},
						{"id": "al2", "name": "Album 2", "created": "2025-02-28T08:00:00Z"},
					},
				},
			})
		case "/rest/getAlbum.view":
			switch q.Get("id") {
			case "al1":
				writeSubsonicJSON(w, map[string]any{
					"status":  "ok",
					"version": "1.16.1",
					"album": map[string]any{
						"id":     "al1",
						"played": "2025-03-01T10:00:00Z",
						"song": []map[string]any{
							{"id": "s1", "title": "Song 1", "artist": "Art", "played": "2025-03-01T10:05:00Z"},
							{"id": "s2", "title": "Song 2", "artist": "Art"},
						},
					},
				})
			case "al2":
				writeSubsonicJSON(w, map[string]any{
					"status":  "ok",
					"version": "1.16.1",
					"album": map[string]any{
						"id":      "al2",
						"created": "2025-02-28T08:00:00Z",
						"song": []map[string]any{
							// Duplicate s2 should be deduplicated
							{"id": "s2", "title": "Song 2", "artist": "Art"},
							{"id": "s3", "title": "Song 3", "artist": "Art"},
						},
					},
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithCredentials("alice", "secret"), WithHTTPClient(srv.Client()))

	page1, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 2})
	if err != nil {
		t.Fatalf("Recent page 1: %v", err)
	}
	if len(page1.Items) != 2 || page1.NextCursor == nil || *page1.NextCursor != "2" {
		t.Fatalf("unexpected Recent page 1: %+v", page1)
	}
	if page1.Items[0].PlayedAt != "2025-03-01T10:05:00Z" || page1.Items[1].PlayedAt != "2025-03-01T10:00:00Z" {
		t.Errorf("unexpected PlayedAt timestamps: %+v", page1.Items)
	}

	page2, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 2, Cursor: *page1.NextCursor})
	if err != nil {
		t.Fatalf("Recent page 2: %v", err)
	}
	if len(page2.Items) != 1 || page2.Items[0].Track.ID != "subsonic:track:s3" || page2.NextCursor != nil {
		t.Errorf("unexpected Recent page 2: %+v", page2)
	}

	_, err = p.Top(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10})
	var apiErr *v1.Error
	if !errors.As(err, &apiErr) || apiErr.Code != v1.UnsupportedCode {
		t.Errorf("Top err = %v, want UnsupportedCode", err)
	}
}

func TestSubsonicErrorCodeMapping(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name     string
		errCode  int
		errMsg   string
		wantCode v1.Code
	}{
		{name: "auth_40", errCode: 40, errMsg: "Wrong username or password", wantCode: v1.AuthRequiredCode},
		{name: "not_found_70", errCode: 70, errMsg: "Data not found", wantCode: v1.NotFoundCode},
		{name: "generic_0", errCode: 0, errMsg: "Generic server error", wantCode: v1.UpstreamCode},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeSubsonicJSON(w, map[string]any{
					"status":  "failed",
					"version": "1.16.1",
					"error":   map[string]any{"code": tc.errCode, "message": tc.errMsg},
				})
			}))
			defer srv.Close()

			p := New(WithBaseURL(srv.URL), WithCredentials("alice", "secret"), WithHTTPClient(srv.Client()))
			_, err := p.Track(ctx, "subsonic:track:missing")
			var apiErr *v1.Error
			if !errors.As(err, &apiErr) || apiErr.Code != tc.wantCode {
				t.Errorf("got err = %v, want code %q", err, tc.wantCode)
			}
		})
	}

	// Unconfigured provider returns NotConfiguredCode on data endpoints
	unconf := New()
	_, err := unconf.Search(ctx, v1.TrackSearchQuery{Query: "test"}, v1.PageRequest{Limit: 5})
	var apiErr *v1.Error
	if !errors.As(err, &apiErr) || apiErr.Code != v1.NotConfiguredCode {
		t.Errorf("unconfigured Search err = %v, want NotConfiguredCode", err)
	}
}

package spotify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

type pfReq struct {
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

func newMockSpotifyServer(t *testing.T, pfHandler func(http.ResponseWriter, *http.Request, pfReq), restHandler http.HandlerFunc) *httptest.Server {
	t.Helper()
	appCfg := base64.StdEncoding.EncodeToString([]byte(`{"clientVersion":"1.2.99.test"}`))
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "sp_t", Value: "test-device-id"})
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, `<html><script id="appServerConfig" type="text/plain">%s</script></html>`, appCfg)
			return
		case "/api/token":
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.Header.Get("Cookie"), "sp_dc=valid-sp-dc") {
				writeJSON(t, w, map[string]any{
					"accessToken": "test-user-token",
					"clientId":    "web-client-id",
					"isAnonymous": false,
				})
				return
			}
			writeJSON(t, w, map[string]any{
				"accessToken": "test-anon-token",
				"clientId":    "web-client-id",
				"isAnonymous": true,
			})
			return
		case "/v1/clienttoken":
			w.Header().Set("Content-Type", "application/json")
			writeJSON(t, w, map[string]any{
				"granted_token": map[string]any{"token": "test-client-token"},
			})
			return
		case "/pathfinder/v2/query":
			if got := r.Header.Get("Client-Token"); got != "test-client-token" {
				w.WriteHeader(http.StatusUnauthorized)
				writeJSON(t, w, map[string]any{"error": map[string]any{"status": 401, "message": "Missing client token"}})
				return
			}
			var req pfReq
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode pathfinder req: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			if pfHandler != nil {
				pfHandler(w, r, req)
				return
			}
		}
		if restHandler != nil {
			restHandler(w, r)
			return
		}
		http.NotFound(w, r)
	}))
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Fatalf("encode mock json: %v", err)
	}
}

func samplePFTrack(id, name string) map[string]any {
	return map[string]any{
		"id":   id,
		"uri":  "spotify:track:" + id,
		"name": name,
		"duration": map[string]any{
			"totalMilliseconds": 215000,
		},
		"artists": map[string]any{
			"items": []map[string]any{
				{"uri": "spotify:artist:art1", "profile": map[string]any{"name": "Taylor Swift"}},
			},
		},
		"albumOfTrack": map[string]any{
			"uri":  "spotify:album:alb1",
			"name": "Midnights",
			"date": map[string]any{"isoString": "2022-10-21T00:00:00Z"},
		},
	}
}

func TestSpotifyCapabilitiesWithoutAndWithCookie(t *testing.T) {
	ctx := context.Background()

	unauth := New()
	info, err := provider.Inspect(ctx, unauth)
	if err != nil {
		t.Fatalf("Inspect(unauth) failed: %v", err)
	}
	if info.ID != ProviderID || info.DisplayName != DisplayNameText {
		t.Fatalf("unexpected provider identity: %+v", info)
	}

	for _, cap := range []v1.Capability{v1.CatalogSearch, v1.TrackGet, v1.AccountAuth} {
		if info.Capabilities[cap] != v1.Available {
			t.Errorf("unauth capability %s = %q, want available", cap, info.Capabilities[cap])
		}
	}

	wantRequiresAuth := []v1.Capability{
		v1.PlaylistRead, v1.PlaylistCreate, v1.PlaylistWrite, v1.PlaylistDelete,
		v1.LikesRead, v1.LikesWrite,
	}
	for _, cap := range wantRequiresAuth {
		if info.Capabilities[cap] != v1.RequiresAuth {
			t.Errorf("unauth capability %s = %q, want %q", cap, info.Capabilities[cap], v1.RequiresAuth)
		}
	}

	wantUnsupported := []v1.Capability{
		v1.DiscoverBySeed, v1.TrackRecommend,
		v1.PlatformCategories, v1.CategorySearch,
		v1.HistoryRecent, v1.HistoryTop, v1.TasteSnapshot,
	}
	for _, cap := range wantUnsupported {
		if info.Capabilities[cap] != v1.Unsupported {
			t.Errorf("capability %s = %q, want unsupported", cap, info.Capabilities[cap])
		}
	}
	if info.Search == nil || len(info.Search.Filters) != 3 || len(info.Search.Sorts) != 1 || info.Search.Sorts[0] != v1.SortRelevance {
		t.Fatalf("unexpected Search capabilities: %+v", info.Search)
	}

	authed := New(WithCookie("sp_dc=valid-sp-dc"))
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
	t.Setenv(EnvCookie, "")

	if err := session.Save(ProviderID, "sp_dc=saved-sp-dc"); err != nil {
		t.Fatalf("session.Save failed: %v", err)
	}
	p := NewFromEnv()
	if extractSPDC(p.cookie) != "saved-sp-dc" {
		t.Fatalf("expected fallback sp_dc from session store, got %q", p.cookie)
	}
}

func TestSpotifySearchTranslationAndSubYearUnsupported(t *testing.T) {
	var capturedQ string
	var capturedOffset float64
	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, _ *http.Request, req pfReq) {
		if req.OperationName != opSearchDesktop {
			http.NotFound(w, nil)
			return
		}
		capturedQ, _ = req.Variables["searchTerm"].(string)
		capturedOffset, _ = req.Variables["offset"].(float64)
		writeJSON(t, w, map[string]any{
			"data": map[string]any{
				"searchV2": map[string]any{
					"tracksV2": map[string]any{
						"totalCount": 25,
						"items": []map[string]any{
							{"item": map[string]any{"data": samplePFTrack("trk1", "Anti-Hero")}},
						},
					},
				},
			},
		})
	}, nil)
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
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
	if capturedOffset != 0 {
		t.Errorf("offset = %v, want 0", capturedOffset)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "spotify:track:trk1" {
		t.Fatalf("unexpected search items: %+v", page.Items)
	}
	if page.NextCursor == nil || *page.NextCursor != "1" {
		t.Fatalf("expected next_cursor=1, got %v", page.NextCursor)
	}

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

func TestSpotifyTrackGetAndEmbedFallback(t *testing.T) {
	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, _ *http.Request, req pfReq) {
		if req.OperationName == opGetTrack && req.Variables["uri"] == "spotify:track:trk1" {
			writeJSON(t, w, map[string]any{
				"data": map[string]any{"trackUnion": samplePFTrack("trk1", "Anti-Hero")},
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/embed/track/trk2" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"state":{"data":{"entity":{"id":"trk2","name":"Embed Song","duration":180000,"artists":[{"name":"Queen","uri":"spotify:artist:q1"}],"releaseDate":{"isoString":"1975-11-21T00:00:00Z"}}}}}}}</script>`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	defer srv.Close()

	ctx := context.Background()
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	details, err := p.Track(ctx, "spotify:track:trk1")
	if err != nil || details.ID != "spotify:track:trk1" || details.Title != "Anti-Hero" || details.ReleaseDate == nil || *details.ReleaseDate != "2022-10-21" {
		t.Fatalf("Track(pathfinder) failed: %+v err=%v", details, err)
	}

	embedDetails, err := p.Track(ctx, "spotify:track:trk2")
	if err != nil || embedDetails.ID != "spotify:track:trk2" || embedDetails.Title != "Embed Song" || embedDetails.ReleaseDate == nil || *embedDetails.ReleaseDate != "1975-11-21" {
		t.Fatalf("Track(embed fallback) failed: %+v err=%v", embedDetails, err)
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
	var rootlistOps []string

	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, _ *http.Request, req pfReq) {
		switch req.OperationName {
		case opProfileAttributes:
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"me": map[string]any{
						"profile": map[string]any{"username": "user42", "name": "Aki", "uri": "spotify:user:user42"},
					},
				},
			})
		case opLibraryV3:
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"me": map[string]any{
						"libraryV3": map[string]any{
							"totalCount": 2,
							"items": []map[string]any{
								{
									"item": map[string]any{
										"data": map[string]any{
											"__typename": "Playlist",
											"uri":        "spotify:playlist:pl1",
											"name":       "Deep Focus",
											"ownerV2":    map[string]any{"data": map[string]any{"username": "user42"}},
											"content":    map[string]any{"totalCount": 10},
										},
									},
								},
								{
									"item": map[string]any{
										"data": map[string]any{
											"__typename": "Playlist",
											"uri":        "spotify:playlist:pl2",
											"name":       "Curated Mix",
											"ownerV2":    map[string]any{"data": map[string]any{"username": "other"}},
											"content":    map[string]any{"totalCount": 20},
										},
									},
								},
							},
						},
					},
				},
			})
		case opFetchPlaylistContents:
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"playlistV2": map[string]any{
						"content": map[string]any{
							"totalCount": 2,
							"items": []map[string]any{
								{
									"uid":     "uid_1",
									"addedAt": map[string]any{"isoString": "2026-01-01T00:00:00Z"},
									"itemV2":  map[string]any{"data": samplePFTrack("trk1", "Anti-Hero")},
								},
								{
									"uid":     "uid_2",
									"addedAt": map[string]any{"isoString": "2026-01-02T00:00:00Z"},
									"itemV2":  map[string]any{"data": samplePFTrack("trk2", "Lavender Haze")},
								},
							},
						},
					},
				},
			})
		case opFetchLibraryTracks:
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"me": map[string]any{
						"library": map[string]any{
							"tracks": map[string]any{
								"totalCount": 1,
								"items": []map[string]any{
									{
										"addedAt": map[string]any{"isoString": "2026-01-05T10:00:00Z"},
										"track":   map[string]any{"data": samplePFTrack("trk1", "Anti-Hero")},
									},
								},
							},
						},
					},
				},
			})
		case opAddToPlaylist:
			uris, _ := req.Variables["playlistItemUris"].([]any)
			addChunks = append(addChunks, len(uris))
			writeJSON(t, w, map[string]any{"data": map[string]any{"addItemsToPlaylist": map[string]any{"__typename": "AddItemsToPlaylistPayload"}}})
		case opRemoveFromPlaylist:
			uids, _ := req.Variables["uids"].([]any)
			removeChunks = append(removeChunks, len(uids))
			writeJSON(t, w, map[string]any{"data": map[string]any{"removeItemsFromPlaylist": map[string]any{"__typename": "RemoveItemsFromPlaylistPayload"}}})
		case opAddToLibrary:
			uris, _ := req.Variables["libraryItemUris"].([]any)
			likeChunks = append(likeChunks, len(uris))
			writeJSON(t, w, map[string]any{"data": map[string]any{"addToLibrary": map[string]any{}}})
		case opRemoveFromLibrary:
			uris, _ := req.Variables["libraryItemUris"].([]any)
			unlikeChunks = append(unlikeChunks, len(uris))
			writeJSON(t, w, map[string]any{"data": map[string]any{"removeFromLibrary": map[string]any{}}})
		default:
			http.NotFound(w, nil)
		}
	}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/playlist/v2/playlist":
			writeJSON(t, w, map[string]any{"uri": "spotify:playlist:pl_new"})
		case "/playlist/v2/user/user42/rootlist/changes":
			var body struct {
				Deltas []struct {
					Ops []struct {
						Kind string `json:"kind"`
					} `json:"ops"`
				} `json:"deltas"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Deltas) > 0 && len(body.Deltas[0].Ops) > 0 {
				rootlistOps = append(rootlistOps, body.Deltas[0].Ops[0].Kind)
			}
			writeJSON(t, w, map[string]any{"revision": "rev2"})
		default:
			http.NotFound(w, r)
		}
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("sp_dc=valid-sp-dc"))
	ctx := context.Background()

	mine, err := p.Playlists(ctx, v1.ScopeMine, v1.PageRequest{Limit: 20})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != "spotify:playlist:pl1" || !mine.Items[0].Writable {
		t.Fatalf("Playlists(mine) = %+v err=%v", mine, err)
	}

	tracks, err := p.Tracks(ctx, "spotify:playlist:pl1", v1.PageRequest{Limit: 20})
	if err != nil || len(tracks.Items) != 2 || tracks.Items[0].ID == nil || *tracks.Items[0].ID != "spotify:entry:uid_1" {
		t.Fatalf("Tracks = %+v err=%v", tracks, err)
	}

	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 20})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].Track.ID != "spotify:track:trk1" {
		t.Fatalf("Likes = %+v err=%v", likes, err)
	}

	created, err := p.CreatePlaylist(ctx, "Roadtrip", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "spotify:playlist:pl_new" {
		t.Fatalf("CreatePlaylist = %+v err=%v", created, err)
	}

	// Batch add 105 tracks -> chunked 100 + 5.
	many := make([]v1.ID, 105)
	for i := range many {
		many[i] = v1.ID(fmt.Sprintf("spotify:track:t%d", i))
	}
	addRes, err := p.SetPlaylistEntries(ctx, "spotify:playlist:pl1", many, true, v1.WriteOptions{})
	if err != nil || addRes.Summary.Changed != 105 || len(addChunks) != 2 || addChunks[0] != 100 || addChunks[1] != 5 {
		t.Fatalf("SetPlaylistEntries(add) = %+v chunks=%v err=%v", addRes.Summary, addChunks, err)
	}

	// Remove trk1 -> resolves uid_1 and calls removeFromPlaylist.
	remRes, err := p.SetPlaylistEntries(ctx, "spotify:playlist:pl1", []v1.ID{"spotify:track:trk1"}, false, v1.WriteOptions{})
	if err != nil || remRes.Summary.Changed != 1 || len(removeChunks) != 1 || removeChunks[0] != 1 {
		t.Fatalf("SetPlaylistEntries(remove) = %+v chunks=%v err=%v", remRes.Summary, removeChunks, err)
	}

	// Batch like 55 tracks -> chunked 50 + 5.
	likeIDs := make([]v1.ID, 55)
	for i := range likeIDs {
		likeIDs[i] = v1.ID(fmt.Sprintf("spotify:track:l%d", i))
	}
	likeRes, err := p.SetLikedBatch(ctx, likeIDs, true, v1.WriteOptions{})
	if err != nil || likeRes.Summary.Changed != 55 || len(likeChunks) != 2 || likeChunks[0] != 50 || likeChunks[1] != 5 {
		t.Fatalf("SetLikedBatch(like) = %+v chunks=%v err=%v", likeRes.Summary, likeChunks, err)
	}
	if _, err := p.SetLikedBatch(ctx, likeIDs[:2], false, v1.WriteOptions{}); err != nil || len(unlikeChunks) != 1 || unlikeChunks[0] != 2 {
		t.Fatalf("SetLikedBatch(unlike) chunks=%v err=%v", unlikeChunks, err)
	}

	// Delete playlist -> sends REM to rootlist/changes.
	delRes, err := p.DeletePlaylist(ctx, "spotify:playlist:pl_new", v1.WriteOptions{})
	if err != nil || !delRes.Changed || len(rootlistOps) != 2 || rootlistOps[0] != "ADD" || rootlistOps[1] != "REM" {
		t.Fatalf("DeletePlaylist = %+v ops=%v err=%v", delRes, rootlistOps, err)
	}
}

func TestSpotifyAuthStatusBeginAndPoll(t *testing.T) {
	sessPath := filepath.Join(t.TempDir(), "sessions.json")
	t.Setenv(session.EnvPath, sessPath)

	srv := newMockSpotifyServer(t, func(w http.ResponseWriter, _ *http.Request, req pfReq) {
		if req.OperationName == opProfileAttributes {
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"me": map[string]any{
						"profile": map[string]any{"username": "user42", "name": "Aki", "uri": "spotify:user:user42"},
					},
				},
			})
			return
		}
		http.NotFound(w, nil)
	}, nil)
	defer srv.Close()
	ctx := context.Background()

	unauth := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	st, err := unauth.Status(ctx)
	if err != nil || st.Status != v1.RequiresAuth || st.Method != "web_cookie" {
		t.Fatalf("unauth Status = %+v, %v", st, err)
	}

	expired := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("sp_dc=bad-cookie"))
	st, err = expired.Status(ctx)
	if err != nil || st.Status != v1.RequiresAuth {
		t.Fatalf("expired Status = %+v, %v", st, err)
	}

	start, err := unauth.Begin(ctx)
	if err != nil || start.Method != "web_cookie" || !strings.HasSuffix(start.HandoffURL, "/") {
		t.Fatalf("Begin failed: %+v err=%v", start, err)
	}

	pollRes, err := unauth.Poll(ctx, "valid-sp-dc")
	if err != nil || !pollRes.Authorized || pollRes.State != "authorized" {
		t.Fatalf("Poll failed: %+v err=%v", pollRes, err)
	}
	saved, err := session.Load(ProviderID)
	if err != nil || saved != "sp_dc=valid-sp-dc" {
		t.Fatalf("expected saved sp_dc session, got %q err=%v", saved, err)
	}

	st, err = unauth.Status(ctx)
	if err != nil || st.Status != v1.Available || !strings.Contains(st.Description, "Aki") {
		t.Fatalf("authed Status = %+v, %v", st, err)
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
			srv := newMockSpotifyServer(t, func(w http.ResponseWriter, _ *http.Request, _ pfReq) {
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				writeJSON(t, w, map[string]any{"error": map[string]any{"status": tc.status, "message": tc.name}})
			}, nil)
			defer srv.Close()

			p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("sp_dc=valid-sp-dc"))
			_, err := p.Likes(context.Background(), v1.PageRequest{Limit: 10})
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

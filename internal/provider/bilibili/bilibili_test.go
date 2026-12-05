package bilibili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

func TestWBISigning(t *testing.T) {
	imgURL := "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png"
	subURL := "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png"

	imgKey := extractWBIKey(imgURL)
	subKey := extractWBIKey(subURL)
	if imgKey != "7cd084941338484aae1ad9425b84077c" || subKey != "4932caff0ff746eab6f01bf08b70ac45" {
		t.Fatalf("unexpected extracted keys: img=%q sub=%q", imgKey, subKey)
	}

	mixin := computeMixinKey(imgKey, subKey)
	wantMixin := "ea1db124af3c7062474693fa704f4ff8"
	if mixin != wantMixin {
		t.Fatalf("mixin_key = %q, want %q", mixin, wantMixin)
	}

	params := url.Values{}
	params.Set("keyword", "hello! '(world)*")
	params.Set("a", "1")
	now := time.Unix(1700000000, 0)
	signed := signWBIParams(params, mixin, now)

	// Reserved chars !'()* must be stripped and space encoded as %20.
	wantBase := "a=1&keyword=hello%20world&wts=1700000000"
	sum := md5.Sum([]byte(wantBase + mixin))
	wantWRid := hex.EncodeToString(sum[:])
	wantSigned := wantBase + "&w_rid=" + wantWRid
	if signed != wantSigned {
		t.Fatalf("signed query = %q, want %q", signed, wantSigned)
	}
}

func TestCapabilitiesAndSearchCapabilities(t *testing.T) {
	ctx := context.Background()

	unauth := New()
	info, err := provider.Inspect(ctx, unauth)
	if err != nil {
		t.Fatalf("Inspect(unauth) failed: %v", err)
	}
	if info.ID != "bilibili" || info.DisplayName != "Bilibili" {
		t.Fatalf("unexpected provider info: %+v", info)
	}

	for _, capName := range []v1.Capability{v1.CatalogSearch, v1.TrackGet, v1.DiscoverBySeed, v1.AccountAuth} {
		if got := info.Capabilities[capName]; got != v1.Available {
			t.Errorf("unauth capability %s = %s, want available", capName, got)
		}
	}
	for _, capName := range []v1.Capability{
		v1.PlaylistRead, v1.PlaylistCreate, v1.PlaylistWrite, v1.PlaylistDelete,
		v1.LikesRead, v1.LikesWrite, v1.HistoryRecent,
	} {
		if got := info.Capabilities[capName]; got != v1.RequiresAuth {
			t.Errorf("unauth capability %s = %s, want requires_auth", capName, got)
		}
	}
	for _, capName := range []v1.Capability{
		v1.TrackRecommend, v1.PlatformCategories, v1.CategorySearch, v1.HistoryTop, v1.TasteSnapshot,
	} {
		if got := info.Capabilities[capName]; got != v1.Unsupported {
			t.Errorf("unauth capability %s = %s, want unsupported", capName, got)
		}
	}

	if info.Search == nil || len(info.Search.Filters) != 1 || info.Search.Filters[0] != v1.FilterArtist {
		t.Fatalf("unexpected search filters: %+v", info.Search)
	}
	if len(info.Search.Sorts) != 3 ||
		info.Search.Sorts[0] != v1.SortRelevance ||
		info.Search.Sorts[1] != v1.SortPopularity ||
		info.Search.Sorts[2] != v1.SortNewest {
		t.Fatalf("unexpected search sorts: %+v", info.Search.Sorts)
	}

	authed := New(WithCookie("SESSDATA=secret; bili_jct=csrf123"))
	authInfo, err := provider.Inspect(ctx, authed)
	if err != nil {
		t.Fatalf("Inspect(authed) failed: %v", err)
	}
	for _, capName := range []v1.Capability{
		v1.PlaylistRead, v1.PlaylistCreate, v1.PlaylistWrite, v1.PlaylistDelete,
		v1.LikesRead, v1.LikesWrite, v1.HistoryRecent,
	} {
		if got := authInfo.Capabilities[capName]; got != v1.Available {
			t.Errorf("authed capability %s = %s, want available", capName, got)
		}
	}
	if got := authInfo.Capabilities[v1.HistoryTop]; got != v1.Unsupported {
		t.Errorf("authed HistoryTop = %s, want unsupported", got)
	}
}

func TestAuthQRFlowAndNavStatus(t *testing.T) {
	sessFile := filepath.Join(t.TempDir(), "sessions.json")
	t.Setenv(session.EnvPath, sessFile)

	var pollStage atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/passport-login/web/qrcode/generate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"url":        "https://passport.bilibili.com/h5-app/passport/login/scan?navhide=1&qrcode_key=qrkey-123",
					"qrcode_key": "qrkey-123",
				},
			})
		case "/x/passport-login/web/qrcode/poll":
			if r.URL.Query().Get("qrcode_key") != "qrkey-123" {
				t.Errorf("unexpected qrcode_key: %q", r.URL.Query().Get("qrcode_key"))
			}
			switch pollStage.Add(1) {
			case 1:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"code": 86101, "message": "未扫码"},
				})
			case 2:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"code": 86090, "message": "二维码已扫码未确认"},
				})
			case 3:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"code": 86038, "message": "二维码已失效"},
				})
			default:
				http.SetCookie(w, &http.Cookie{Name: "SESSDATA", Value: "sess-xyz"})
				http.SetCookie(w, &http.Cookie{Name: "bili_jct", Value: "csrf-xyz"})
				http.SetCookie(w, &http.Cookie{Name: "DedeUserID", Value: "424242"})
				http.SetCookie(w, &http.Cookie{Name: "DedeUserID__ckMd5", Value: "md5-xyz"})
				http.SetCookie(w, &http.Cookie{Name: "buvid3", Value: "buvid-xyz"})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"code": 0,
						"url":  "https://passport.biligame.com/x/passport-login/web/crossDomain?SESSDATA=sess-xyz",
					},
				})
			}
		case "/x/web-interface/nav":
			if strings.Contains(r.Header.Get("Cookie"), "SESSDATA=sess-xyz") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"isLogin": true,
						"mid":     424242,
						"uname":   "MusicLover",
						"wbi_img": map[string]any{
							"img_url": "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
							"sub_url": "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    -101,
				"message": "账号未登录",
				"data":    map[string]any{"isLogin": false},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	// Unauthenticated Status
	st, err := p.Status(ctx)
	if err != nil {
		t.Fatalf("Status(unauth) failed: %v", err)
	}
	if st.Status != v1.RequiresAuth || st.Method != "qr_or_cookie" {
		t.Fatalf("unexpected unauth status: %+v", st)
	}

	// Begin QR
	start, err := p.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if start.Key != "qrkey-123" || !strings.Contains(start.HandoffURL, "qrcode_key=qrkey-123") {
		t.Fatalf("unexpected Begin result: %+v", start)
	}

	// Poll 86101 -> pending
	r1, err := p.Poll(ctx, start.Key)
	if err != nil || r1.State != "pending" || r1.Authorized {
		t.Fatalf("poll 1 = %+v, err=%v", r1, err)
	}
	// Poll 86090 -> scanned
	r2, err := p.Poll(ctx, start.Key)
	if err != nil || r2.State != "scanned" || r2.Authorized {
		t.Fatalf("poll 2 = %+v, err=%v", r2, err)
	}
	// Poll 86038 -> expired
	r3, err := p.Poll(ctx, start.Key)
	if err != nil || r3.State != "expired" || r3.Authorized {
		t.Fatalf("poll 3 = %+v, err=%v", r3, err)
	}
	// Poll 0 -> authorized + session saved
	r4, err := p.Poll(ctx, start.Key)
	if err != nil || r4.State != "authorized" || !r4.Authorized {
		t.Fatalf("poll 4 = %+v, err=%v", r4, err)
	}

	saved, err := session.Load(ProviderID)
	if err != nil {
		t.Fatalf("session.Load failed: %v", err)
	}
	for _, want := range []string{"SESSDATA=sess-xyz", "bili_jct=csrf-xyz", "DedeUserID=424242", "DedeUserID__ckMd5=md5-xyz", "buvid3=buvid-xyz"} {
		if !strings.Contains(saved, want) {
			t.Errorf("saved cookie %q missing %q", saved, want)
		}
	}

	// Authenticated Status
	st2, err := p.Status(ctx)
	if err != nil {
		t.Fatalf("Status(authed) failed: %v", err)
	}
	if st2.Status != v1.Available || st2.Description != "signed in as MusicLover (mid:424242)" {
		t.Fatalf("unexpected authed status: %+v", st2)
	}
}

func TestSearchTrackAndRelated(t *testing.T) {
	var navCalls atomic.Int32
	var seenOrders []string
	var seenTids []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != defaultReferer || r.Header.Get("Origin") != defaultOrigin {
			t.Errorf("missing expected headers: referer=%q origin=%q", r.Header.Get("Referer"), r.Header.Get("Origin"))
		}
		if !strings.Contains(r.Header.Get("Cookie"), "buvid3=") {
			t.Errorf("expected buvid3 fallback cookie, got %q", r.Header.Get("Cookie"))
		}

		switch r.URL.Path {
		case "/x/web-interface/nav":
			navCalls.Add(1)
			// Return -101 (unauthenticated) with wbi_img populated, matching real Bilibili behavior.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": -101,
				"data": map[string]any{
					"isLogin": false,
					"wbi_img": map[string]any{
						"img_url": "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
						"sub_url": "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
					},
				},
			})
		case "/x/web-interface/wbi/search/type":
			q := r.URL.Query()
			if q.Get("w_rid") == "" || q.Get("wts") == "" {
				t.Errorf("missing WBI signature params: %s", r.URL.RawQuery)
			}
			seenOrders = append(seenOrders, q.Get("order"))
			seenTids = append(seenTids, q.Get("tids"))

			// Simulate zero results in Music zone (tids=3) for keyword "fallback-test"
			if q.Get("keyword") == "fallback-test" && q.Get("tids") == "3" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"numResults": 0, "result": []any{}},
				})
				return
			}

			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"numResults": 25,
					"result": []map[string]any{
						{
							"bvid":     "BV1xx411c7mD",
							"aid":      170001,
							"title":    `<em class="keyword">Night</em> &amp; Day`,
							"author":   "DJ Test",
							"mid":      9988,
							"duration": "03:45",
							"pubdate":  1704067200, // 2024-01-01
						},
						{
							"bvid":     "BV1yy411c7mE",
							"aid":      170002,
							"title":    "Long Live Set",
							"author":   "Live Band",
							"mid":      9989,
							"duration": "1:02:03",
							"pubdate":  1704153600,
						},
					},
				},
			})
		case "/x/web-interface/view":
			if r.URL.Query().Get("bvid") != "BV1xx411c7mD" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": -404, "message": "啥都木有"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"bvid":     "BV1xx411c7mD",
					"aid":      170001,
					"title":    "Night &amp; Day",
					"owner":    map[string]any{"mid": 9988, "name": "DJ Test"},
					"duration": 225,
					"pubdate":  1704067200,
				},
			})
		case "/x/web-interface/archive/related":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": []map[string]any{
					{
						"bvid":     "BV1zz411c7mF",
						"aid":      170003,
						"title":    "Related Track",
						"owner":    map[string]any{"mid": 777, "name": "Rel Artist"},
						"duration": 180,
						"pubdate":  1704240000,
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	// Search with popularity sort
	page, err := p.Search(ctx, v1.TrackSearchQuery{Query: "Night", Artist: "DJ", Sort: v1.SortPopularity}, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(page.Items))
	}
	if page.Items[0].ID != "bilibili:track:BV1xx411c7mD" || page.Items[0].Title != "Night & Day" {
		t.Fatalf("unexpected item[0]: %+v", page.Items[0])
	}
	if page.Items[0].DurationMS == nil || *page.Items[0].DurationMS != 225000 {
		t.Fatalf("unexpected duration[0]: %v", page.Items[0].DurationMS)
	}
	if page.Items[1].DurationMS == nil || *page.Items[1].DurationMS != 3723000 {
		t.Fatalf("unexpected duration[1]: %v", page.Items[1].DurationMS)
	}
	if page.Items[0].Artists[0].ID == nil || *page.Items[0].Artists[0].ID != "bilibili:artist:9988" {
		t.Fatalf("unexpected artist[0]: %+v", page.Items[0].Artists)
	}
	if page.NextCursor == nil || *page.NextCursor != "2" {
		t.Fatalf("unexpected next_cursor: %v", page.NextCursor)
	}

	// Search with newest sort + fallback when tids=3 returns 0 results
	fbPage, err := p.Search(ctx, v1.TrackSearchQuery{Query: "fallback-test", Sort: v1.SortNewest}, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("fallback Search failed: %v", err)
	}
	if len(fbPage.Items) != 2 {
		t.Fatalf("fallback got %d items, want 2", len(fbPage.Items))
	}

	// WBI key should be cached after first nav fetch.
	if navCalls.Load() != 1 {
		t.Errorf("expected 1 nav call for cached WBI key, got %d", navCalls.Load())
	}
	if len(seenOrders) != 3 || seenOrders[0] != "click" || seenOrders[1] != "pubdate" || seenOrders[2] != "pubdate" {
		t.Errorf("unexpected orders: %v", seenOrders)
	}
	if len(seenTids) != 3 || seenTids[0] != "3" || seenTids[1] != "3" || seenTids[2] != "" {
		t.Errorf("unexpected tids sequence: %v", seenTids)
	}

	// Track lookup
	td, err := p.Track(ctx, "bilibili:track:BV1xx411c7mD")
	if err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if td.Title != "Night & Day" || td.ReleaseDate == nil || *td.ReleaseDate != "2024-01-01" {
		t.Fatalf("unexpected TrackDetails: %+v", td)
	}
	if td.Categories.Status != v1.Unsupported || td.Variants.Status != v1.Unsupported {
		t.Fatalf("expected unsupported categories/variants: %+v", td)
	}

	// Related lookup
	rel, err := p.Related(ctx, "bilibili:track:BV1xx411c7mD", false, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("Related failed: %v", err)
	}
	if len(rel.Items) != 1 || rel.Items[0].Track.ID != "bilibili:track:BV1zz411c7mF" {
		t.Fatalf("unexpected Related items: %+v", rel.Items)
	}
}

func TestFavoritesCRUDAndLikes(t *testing.T) {
	var dealt []string
	var deletedMediaID string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/v3/fav/folder/created/list-all":
			if r.URL.Query().Get("up_mid") != "424242" {
				t.Errorf("unexpected up_mid: %q", r.URL.Query().Get("up_mid"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"count": 2,
					"list": []map[string]any{
						{"id": 1001, "fid": 10, "mid": 424242, "attr": 0, "title": "Default Favorites", "media_count": 1},
						{"id": 2002, "fid": 20, "mid": 424242, "attr": 1, "title": "Synthwave", "media_count": 2},
					},
				},
			})
		case "/x/v3/fav/resource/list":
			mediaID := r.URL.Query().Get("media_id")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"info":     map[string]any{"media_count": 1},
					"has_more": false,
					"medias": []map[string]any{
						{
							"id":       170001,
							"bvid":     "BV1xx411c7mD",
							"title":    "Track in " + mediaID,
							"duration": 210,
							"upper":    map[string]any{"mid": 9988, "name": "DJ Test"},
							"fav_time": 1704067200,
						},
					},
				},
			})
		case "/x/v3/fav/folder/add":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("title") != "New Folder" || r.Form.Get("csrf") != "csrf-xyz" || r.Form.Get("privacy") != "1" {
				t.Errorf("unexpected folder/add form: %v", r.Form)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"id": 3003},
			})
		case "/x/v3/fav/folder/del":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			deletedMediaID = r.Form.Get("media_ids")
			if r.Form.Get("csrf") != "csrf-xyz" {
				t.Errorf("missing csrf on folder/del")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": nil})
		case "/x/web-interface/view":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"bvid":  r.URL.Query().Get("bvid"),
					"aid":   170001,
					"title": "Resolved Track",
				},
			})
		case "/x/v3/fav/resource/deal":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("rid") != "170001" || r.Form.Get("type") != "2" || r.Form.Get("csrf") != "csrf-xyz" {
				t.Errorf("unexpected resource/deal form: %v", r.Form)
			}
			if add := r.Form.Get("add_media_ids"); add != "" {
				dealt = append(dealt, "add:"+add)
			}
			if del := r.Form.Get("del_media_ids"); del != "" {
				dealt = append(dealt, "del:"+del)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"prompt": false}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	p := New(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithCookie("SESSDATA=sess-xyz; bili_jct=csrf-xyz; DedeUserID=424242"),
	)

	// Playlists
	pls, err := p.Playlists(ctx, v1.ScopeAll, v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("Playlists failed: %v", err)
	}
	if len(pls.Items) != 2 || pls.Items[0].Scope != v1.ScopeLikes || pls.Items[1].Scope != v1.ScopeMine {
		t.Fatalf("unexpected playlists: %+v", pls.Items)
	}

	// Tracks
	entries, err := p.Tracks(ctx, "bilibili:playlist:2002", v1.PageRequest{Limit: 10})
	if err != nil {
		t.Fatalf("Tracks failed: %v", err)
	}
	if len(entries.Items) != 1 || entries.Items[0].Track.ID != "bilibili:track:BV1xx411c7mD" || entries.Items[0].AddedAt == nil {
		t.Fatalf("unexpected tracks: %+v", entries.Items)
	}

	// FindTrack
	found, err := p.FindTrack(ctx, v1.FindTrack{TrackID: "bilibili:track:BV1xx411c7mD"}, v1.PageRequest{Limit: 10})
	if err != nil || len(found.Items) != 2 {
		t.Fatalf("FindTrack = %+v, err=%v", found, err)
	}

	// Likes (reads default folder 1001)
	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 10})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].Track.Title != "Track in 1001" {
		t.Fatalf("Likes = %+v, err=%v", likes, err)
	}

	// CreatePlaylist (dry-run + real)
	dryCreate, err := p.CreatePlaylist(ctx, "New Folder", v1.WriteOptions{DryRun: true})
	if err != nil || !dryCreate.DryRun || dryCreate.Changed {
		t.Fatalf("dry CreatePlaylist = %+v, err=%v", dryCreate, err)
	}
	created, err := p.CreatePlaylist(ctx, "New Folder", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "bilibili:playlist:3003" {
		t.Fatalf("CreatePlaylist = %+v, err=%v", created, err)
	}

	// SetPlaylistEntry add & remove + dry-run
	dryAdd, err := p.SetPlaylistEntry(ctx, "bilibili:playlist:2002", "bilibili:track:BV1xx411c7mD", true, v1.WriteOptions{DryRun: true})
	if err != nil || !dryAdd.DryRun || dryAdd.Changed {
		t.Fatalf("dry SetPlaylistEntry = %+v, err=%v", dryAdd, err)
	}
	added, err := p.SetPlaylistEntry(ctx, "bilibili:playlist:2002", "bilibili:track:BV1xx411c7mD", true, v1.WriteOptions{})
	if err != nil || !added.Changed {
		t.Fatalf("SetPlaylistEntry(add) = %+v, err=%v", added, err)
	}
	removed, err := p.SetPlaylistEntry(ctx, "bilibili:playlist:2002", "bilibili:track:BV1xx411c7mD", false, v1.WriteOptions{})
	if err != nil || !removed.Changed {
		t.Fatalf("SetPlaylistEntry(del) = %+v, err=%v", removed, err)
	}

	// SetLiked add & remove (targets default folder 1001)
	liked, err := p.SetLiked(ctx, "bilibili:track:BV1xx411c7mD", true, v1.WriteOptions{})
	if err != nil || !liked.Changed {
		t.Fatalf("SetLiked(add) = %+v, err=%v", liked, err)
	}
	unliked, err := p.SetLiked(ctx, "bilibili:track:BV1xx411c7mD", false, v1.WriteOptions{})
	if err != nil || !unliked.Changed {
		t.Fatalf("SetLiked(del) = %+v, err=%v", unliked, err)
	}

	wantDealt := []string{"add:2002", "del:2002", "add:1001", "del:1001"}
	if strings.Join(dealt, ",") != strings.Join(wantDealt, ",") {
		t.Fatalf("dealt = %v, want %v", dealt, wantDealt)
	}

	// DeletePlaylist (dry-run + real)
	dryDel, err := p.DeletePlaylist(ctx, "bilibili:playlist:3003", v1.WriteOptions{DryRun: true})
	if err != nil || !dryDel.DryRun || dryDel.Changed {
		t.Fatalf("dry DeletePlaylist = %+v, err=%v", dryDel, err)
	}
	delRes, err := p.DeletePlaylist(ctx, "bilibili:playlist:3003", v1.WriteOptions{})
	if err != nil || !delRes.Changed || deletedMediaID != "3003" {
		t.Fatalf("DeletePlaylist = %+v, deletedMediaID=%q, err=%v", delRes, deletedMediaID, err)
	}
}

func TestHistoryRecentAndTop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/x/web-interface/history/cursor" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("type") != "archive" {
			t.Errorf("unexpected type: %q", q.Get("type"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"cursor": map[string]any{"max": 555, "view_at": 1704067000, "ps": 1},
				"list": []map[string]any{
					{
						"title":       "History Track",
						"author_name": "Hist Artist",
						"author_mid":  321,
						"duration":    195,
						"view_at":     1704067200,
						"history":     map[string]any{"oid": 555, "bvid": "BV1aa411c7mG"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	ctx := context.Background()
	p := New(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithCookie("SESSDATA=sess-xyz; DedeUserID=424242"),
	)

	page, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 1})
	if err != nil {
		t.Fatalf("Recent failed: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Track.ID != "bilibili:track:BV1aa411c7mG" {
		t.Fatalf("unexpected recent items: %+v", page.Items)
	}
	if page.Items[0].PlayedAt != "2024-01-01T00:00:00Z" {
		t.Fatalf("unexpected played_at: %q", page.Items[0].PlayedAt)
	}
	if page.NextCursor == nil || *page.NextCursor != "555:1704067000" {
		t.Fatalf("unexpected next_cursor: %v", page.NextCursor)
	}

	// Invalid cursor
	_, err = p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 1, Cursor: "bad-cursor"})
	assertV1Code(t, err, v1.InvalidCursorCode)

	// Top returns UNSUPPORTED
	_, err = p.Top(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10})
	assertV1Code(t, err, v1.UnsupportedCode)
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name     string
		bvid     string
		respCode int
		wantCode v1.Code
	}{
		{name: "auth required -101", bvid: "BV1err101", respCode: -101, wantCode: v1.AuthRequiredCode},
		{name: "not found -404", bvid: "BV1err404", respCode: -404, wantCode: v1.NotFoundCode},
		{name: "not found 62002", bvid: "BV1err62002", respCode: 62002, wantCode: v1.NotFoundCode},
		{name: "rate limited -412", bvid: "BV1err412", respCode: -412, wantCode: v1.RateLimitedCode},
		{name: "upstream generic", bvid: "BV1err500", respCode: -500, wantCode: v1.UpstreamCode},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bvid := r.URL.Query().Get("bvid")
		for _, tc := range tests {
			if tc.bvid == bvid {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    tc.respCode,
					"message": tc.name,
				})
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	ctx := context.Background()

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.Track(ctx, v1.ID("bilibili:track:"+tc.bvid))
			assertV1Code(t, err, tc.wantCode)
		})
	}
}

func assertV1Code(t *testing.T, err error, want v1.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with code %s, got nil", want)
	}
	var v1Err *v1.Error
	if !errors.As(err, &v1Err) {
		t.Fatalf("expected *v1.Error, got %T (%v)", err, err)
	}
	if v1Err.Code != want {
		t.Fatalf("error code = %s, want %s (msg=%q)", v1Err.Code, want, v1Err.Message)
	}
}

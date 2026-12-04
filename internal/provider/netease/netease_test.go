package netease

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/provider"
)

func newMockNeteaseServer(t *testing.T, handlers map[string]func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST for %s, got %s", r.URL.Path, r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form failed: %v", err)
		}
		if len(r.URL.Path) >= 6 && (r.URL.Path[:6] == "/weapi" || r.URL.Path[:5] == "/eapi") {
			if r.Form.Get("params") == "" {
				t.Errorf("missing encrypted params on %s", r.URL.Path)
			}
			if r.URL.Path[:6] == "/weapi" && r.Form.Get("encSecKey") == "" {
				t.Errorf("missing weapi encSecKey on %s", r.URL.Path)
			}
		}
		h, ok := handlers[r.URL.Path]
		if !ok {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		h(w, r)
	}))
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Fatalf("encode mock json: %v", err)
	}
}

func TestNeteaseCapabilitiesWithoutSession(t *testing.T) {
	p := New()
	info, err := provider.Inspect(context.Background(), p)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	if info.Capabilities[v1.CatalogSearch] != v1.Available {
		t.Errorf("CatalogSearch = %q, want available", info.Capabilities[v1.CatalogSearch])
	}
	if info.Capabilities[v1.PlaylistRead] != v1.RequiresAuth {
		t.Errorf("PlaylistRead = %q, want requires_auth", info.Capabilities[v1.PlaylistRead])
	}
	if info.Capabilities[v1.PlaylistWrite] != v1.RequiresAuth {
		t.Errorf("PlaylistWrite = %q, want requires_auth", info.Capabilities[v1.PlaylistWrite])
	}
	if info.Search == nil || len(info.Search.Filters) != 2 {
		t.Fatalf("unexpected Search capabilities: %+v", info.Search)
	}
}

func TestNeteaseCatalogDiscoveryCategoriesAndAuth(t *testing.T) {
	srv := newMockNeteaseServer(t, map[string]func(http.ResponseWriter, *http.Request){
		"/eapi/cloudsearch/pc": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"result": map[string]any{
					"songCount": 1,
					"songs": []map[string]any{
						{
							"id": 186016, "name": "晴天", "dt": 269000,
							"ar": []map[string]any{{"id": 6452, "name": "周杰伦"}},
							"al": map[string]any{"id": 18905, "name": "叶惠美"},
						},
					},
				},
			})
		},
		"/weapi/v3/song/detail": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"songs": []map[string]any{
					{
						"id": 186016, "name": "晴天", "dt": 269000, "publishTime": int64(1059580800000),
						"ar": []map[string]any{{"id": 6452, "name": "周杰伦"}},
						"al": map[string]any{"id": 18905, "name": "叶惠美"},
					},
				},
			})
		},
		"/weapi/v1/discovery/simiSong": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"songs": []map[string]any{
					{
						"id": 186001, "name": "七里香", "duration": 299000,
						"artists": []map[string]any{{"id": 6452, "name": "周杰伦"}},
						"album":   map[string]any{"id": 18907, "name": "七里香"},
					},
				},
			})
		},
		"/weapi/playlist/catalogue": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code":       200,
				"categories": map[string]string{"0": "语种", "1": "风格"},
				"sub": []map[string]any{
					{"name": "华语", "category": 0},
					{"name": "民谣", "category": 1},
				},
			})
		},
		"/weapi/nuser/account/get": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code":    200,
				"account": map[string]any{"id": 10086},
				"profile": map[string]any{"userId": 10086, "nickname": "Aki"},
			})
		},
		"/api/login/qrcode/unikey": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{"code": 200, "unikey": "qr-key-abc"})
		},
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("MUSIC_U=token123; __csrf=xyz"))
	ctx := context.Background()

	page, err := p.Search(ctx, v1.TrackSearchQuery{Query: "晴天", Artist: "周杰伦"}, v1.PageRequest{Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "netease:track:186016" {
		t.Fatalf("Search failed: %+v %v", page, err)
	}

	details, err := p.Track(ctx, "netease:track:186016")
	if err != nil || details.Title != "晴天" || details.ReleaseDate == nil {
		t.Fatalf("Track failed: %+v %v", details, err)
	}

	related, err := p.Related(ctx, "netease:track:186016", false, v1.PageRequest{Limit: 5})
	if err != nil || len(related.Items) != 1 || related.Items[0].Track.ID != "netease:track:186001" {
		t.Fatalf("Related failed: %+v %v", related, err)
	}

	cats, err := p.ListCategories(ctx, v1.PageRequest{Limit: 10})
	if err != nil || len(cats.Items) != 2 {
		t.Fatalf("ListCategories failed: %+v %v", cats, err)
	}

	authState, err := p.Status(ctx)
	if err != nil || authState.Status != v1.Available {
		t.Fatalf("Auth Status failed: %+v %v", authState, err)
	}

	authStart, err := p.Begin(ctx)
	if err != nil || authStart.HandoffURL != "https://music.163.com/login?codekey=qr-key-abc" {
		t.Fatalf("Auth Begin failed: %+v %v", authStart, err)
	}
}

func TestNeteaseLibraryBatchWriteAndHistory(t *testing.T) {
	var mutateCalls int
	srv := newMockNeteaseServer(t, map[string]func(http.ResponseWriter, *http.Request){
		"/weapi/nuser/account/get": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code":    200,
				"account": map[string]any{"id": 42},
				"profile": map[string]any{"userId": 42, "nickname": "Aki"},
			})
		},
		"/weapi/user/playlist": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"more": false,
				"playlist": []map[string]any{
					{"id": 1001, "name": "我喜欢的音乐", "userId": 42, "specialType": 5, "trackCount": 120},
					{"id": 1002, "name": "深夜写代码", "userId": 42, "specialType": 0, "trackCount": 30},
					{"id": 1003, "name": "收藏歌单", "userId": 99, "specialType": 0, "trackCount": 50},
				},
			})
		},
		"/weapi/v6/playlist/detail": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"playlist": map[string]any{
					"id": 1002, "name": "深夜写代码",
					"tracks": []map[string]any{
						{"id": 186016, "name": "晴天", "dt": 269000, "ar": []map[string]any{{"id": 6452, "name": "周杰伦"}}},
					},
				},
			})
		},
		"/weapi/playlist/create": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{"code": 200, "id": 2001, "playlist": map[string]any{"id": 2001, "name": "新歌单"}})
		},
		"/weapi/playlist/manipulate/tracks": func(w http.ResponseWriter, _ *http.Request) {
			mutateCalls++
			writeJSON(t, w, map[string]any{"code": 200, "count": 2})
		},
		"/weapi/song/like/get": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{"code": 200, "ids": []int64{186016}})
		},
		"/weapi/v3/song/detail": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"songs": []map[string]any{
					{"id": 186016, "name": "晴天", "dt": 269000, "ar": []map[string]any{{"id": 6452, "name": "周杰伦"}}},
				},
			})
		},
		"/weapi/radio/like": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{"code": 200})
		},
		"/weapi/play-record/song/list": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"data": map[string]any{
					"list": []map[string]any{
						{
							"playTime": int64(1733200000000),
							"data":     map[string]any{"id": 186016, "name": "晴天", "dt": 269000},
						},
					},
				},
			})
		},
		"/weapi/v1/play/record": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 200,
				"weekData": []map[string]any{
					{"playCount": 18, "score": 100, "song": map[string]any{"id": 186016, "name": "晴天", "dt": 269000}},
				},
			})
		},
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("MUSIC_U=token123; __csrf=xyz"))
	ctx := context.Background()

	mine, err := p.Playlists(ctx, v1.ScopeMine, v1.PageRequest{Limit: 20})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != "netease:playlist:1002" {
		t.Fatalf("Playlists(mine) failed: %+v %v", mine, err)
	}

	entries, err := p.Tracks(ctx, "netease:playlist:1002", v1.PageRequest{Limit: 20})
	if err != nil || len(entries.Items) != 1 || entries.Items[0].Track.ID != "netease:track:186016" {
		t.Fatalf("Tracks failed: %+v %v", entries, err)
	}

	dryCreate, err := p.CreatePlaylist(ctx, "新歌单", v1.WriteOptions{DryRun: true})
	if err != nil || dryCreate.Changed || !dryCreate.DryRun {
		t.Fatalf("CreatePlaylist(dry-run) failed: %+v %v", dryCreate, err)
	}

	created, err := p.CreatePlaylist(ctx, "新歌单", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "netease:playlist:2001" {
		t.Fatalf("CreatePlaylist failed: %+v %v", created, err)
	}

	// Dry-run batch add must not call upstream mutate endpoint.
	dryBatch, err := p.SetPlaylistEntries(ctx, "netease:playlist:1002", []v1.ID{"netease:track:1", "netease:track:2"}, true, v1.WriteOptions{DryRun: true})
	if err != nil || mutateCalls != 0 || dryBatch.Summary.Total != 2 {
		t.Fatalf("dry-run batch failed: calls=%d res=%+v err=%v", mutateCalls, dryBatch, err)
	}

	batchRes, err := p.SetPlaylistEntries(ctx, "netease:playlist:1002", []v1.ID{"netease:track:1", "netease:track:2"}, true, v1.WriteOptions{})
	if err != nil || mutateCalls != 1 || batchRes.Summary.Changed != 2 {
		t.Fatalf("batch add failed: calls=%d res=%+v err=%v", mutateCalls, batchRes, err)
	}

	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 20})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].Track.ID != "netease:track:186016" {
		t.Fatalf("Likes failed: %+v %v", likes, err)
	}

	recent, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10})
	if err != nil || len(recent.Items) != 1 || recent.Items[0].Track.ID != "netease:track:186016" {
		t.Fatalf("Recent failed: %+v %v", recent, err)
	}

	top, err := p.Top(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10})
	if err != nil || len(top.Items) != 1 || top.Items[0].Rank != 1 {
		t.Fatalf("Top failed: %+v %v", top, err)
	}
}

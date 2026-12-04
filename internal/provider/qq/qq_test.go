package qq

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/session"
	"github.com/aki-colt/music-cli/provider"
)

type musicuDispatch map[string]func(w http.ResponseWriter, r *http.Request, reqKey string, param map[string]any)

func newMockQQServer(t *testing.T, musicuHandlers musicuDispatch, pathHandlers map[string]func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cgi-bin/musicu.fcg" {
			if r.Method != http.MethodPost {
				t.Errorf("expected POST for musicu.fcg, got %s", r.Method)
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode musicu body: %v", err)
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			for key, raw := range body {
				if key == "comm" {
					continue
				}
				var call struct {
					Module string         `json:"module"`
					Method string         `json:"method"`
					Param  map[string]any `json:"param"`
				}
				if err := json.Unmarshal(raw, &call); err != nil {
					t.Errorf("decode musicu call %s: %v", key, err)
					continue
				}
				op := call.Module + "." + call.Method
				h, ok := musicuHandlers[op]
				if !ok {
					http.Error(w, "unexpected musicu op "+op, http.StatusNotFound)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				h(w, r, key, call.Param)
				return
			}
			http.Error(w, "empty musicu request", http.StatusBadRequest)
			return
		}

		h, ok := pathHandlers[r.URL.Path]
		if !ok {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		h(w, r)
	}))
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Fatalf("encode mock json: %v", err)
	}
}

func writeMusicuData(t *testing.T, w http.ResponseWriter, reqKey string, data any) {
	t.Helper()
	writeJSON(t, w, map[string]any{
		"code": 0,
		reqKey: map[string]any{
			"code": 0,
			"data": data,
		},
	})
}

func TestQQCapabilitiesWithoutAndWithSession(t *testing.T) {
	ctx := context.Background()

	pNoAuth := New()
	info, err := provider.Inspect(ctx, pNoAuth)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	if info.ID != "qq" || info.DisplayName != "QQ Music" {
		t.Fatalf("unexpected info identity: %+v", info)
	}
	if info.Capabilities[v1.CatalogSearch] != v1.Available {
		t.Errorf("CatalogSearch = %q, want available", info.Capabilities[v1.CatalogSearch])
	}
	if info.Capabilities[v1.TrackGet] != v1.Available {
		t.Errorf("TrackGet = %q, want available", info.Capabilities[v1.TrackGet])
	}
	if info.Capabilities[v1.PlatformCategories] != v1.Available {
		t.Errorf("PlatformCategories = %q, want available", info.Capabilities[v1.PlatformCategories])
	}
	if info.Capabilities[v1.AccountAuth] != v1.Available {
		t.Errorf("AccountAuth = %q, want available", info.Capabilities[v1.AccountAuth])
	}
	for _, cap := range []v1.Capability{
		v1.TrackRecommend,
		v1.PlaylistRead,
		v1.PlaylistCreate,
		v1.PlaylistWrite,
		v1.PlaylistDelete,
		v1.LikesRead,
		v1.LikesWrite,
		v1.HistoryRecent,
	} {
		if info.Capabilities[cap] != v1.RequiresAuth {
			t.Errorf("%s without session = %q, want requires_auth", cap, info.Capabilities[cap])
		}
	}
	if info.Capabilities[v1.DiscoverBySeed] != v1.Available {
		t.Errorf("DiscoverBySeed = %q, want available", info.Capabilities[v1.DiscoverBySeed])
	}
	for _, cap := range []v1.Capability{v1.HistoryTop, v1.TasteSnapshot} {
		if info.Capabilities[cap] != v1.Unsupported {
			t.Errorf("%s = %q, want unsupported", cap, info.Capabilities[cap])
		}
	}
	if info.Search == nil || len(info.Search.Filters) != 2 || len(info.Search.Sorts) != 1 || info.Search.Sorts[0] != v1.SortRelevance {
		t.Fatalf("unexpected Search capabilities: %+v", info.Search)
	}

	// Both qm_keyst and qqmusic_key unlock account capabilities while HistoryTop remains unsupported.
	for _, cookie := range []string{"uin=12345; qm_keyst=abc", "uin=12345; qqmusic_key=xyz"} {
		pAuth := New(WithCookie(cookie))
		authInfo, err := provider.Inspect(ctx, pAuth)
		if err != nil {
			t.Fatalf("Inspect(%q) failed: %v", cookie, err)
		}
		if authInfo.Capabilities[v1.PlaylistRead] != v1.Available || authInfo.Capabilities[v1.TrackRecommend] != v1.Available || authInfo.Capabilities[v1.HistoryRecent] != v1.Available {
			t.Errorf("expected account capabilities available with %q, got %+v", cookie, authInfo.Capabilities)
		}
		if authInfo.Capabilities[v1.HistoryTop] != v1.Unsupported {
			t.Errorf("HistoryTop with session = %q, want unsupported", authInfo.Capabilities[v1.HistoryTop])
		}
	}
}

func TestQQNewFromEnvFallback(t *testing.T) {
	sessionsFile := filepath.Join(t.TempDir(), "sessions.json")
	t.Setenv(session.EnvPath, sessionsFile)
	t.Setenv(EnvCookie, "")

	if err := session.Save(ProviderID, "uin=10001; qm_keyst=savedkey"); err != nil {
		t.Fatalf("session.Save failed: %v", err)
	}

	p := NewFromEnv()
	if !p.hasSession() {
		t.Fatalf("expected NewFromEnv to load saved session cookie")
	}

	t.Setenv(EnvCookie, "uin=20002; qqmusic_key=envkey")
	pEnv := NewFromEnv()
	if extractCookieValue(pEnv.cookie, "qqmusic_key") != "envkey" {
		t.Fatalf("expected env cookie to take precedence, got %q", pEnv.cookie)
	}
}

func TestQQCatalogRecommendAndCategories(t *testing.T) {
	srv := newMockQQServer(t, musicuDispatch{
		"music.search.SearchCgiService.DoSearchForQQMusicDesktop": func(w http.ResponseWriter, _ *http.Request, reqKey string, param map[string]any) {
			if param["query"] != "晴天 周杰伦" {
				t.Errorf("unexpected search query: %v", param["query"])
			}
			writeMusicuData(t, w, reqKey, map[string]any{
				"meta": map[string]any{"sum": 2},
				"body": map[string]any{
					"song": map[string]any{
						"list": []map[string]any{
							{
								"id":          97773,
								"mid":         "0039MnYb0qxYhV",
								"name":        "晴天",
								"interval":    269,
								"time_public": "2003-07-31",
								"singer":      []map[string]any{{"id": 4558, "mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
								"album":       map[string]any{"id": 8220, "mid": "000MkMni19ClKG", "name": "叶惠美"},
							},
						},
					},
				},
			})
		},
		"music.pf_song_detail_svr.get_song_detail_yqq": func(w http.ResponseWriter, _ *http.Request, reqKey string, param map[string]any) {
			if param["song_mid"] == "missing" {
				writeMusicuData(t, w, reqKey, map[string]any{"track_info": map[string]any{}})
				return
			}
			writeMusicuData(t, w, reqKey, map[string]any{
				"track_info": map[string]any{
					"id":          97773,
					"mid":         "0039MnYb0qxYhV",
					"name":        "晴天",
					"interval":    269,
					"time_public": "2003-07-31",
					"singer":      []map[string]any{{"id": 4558, "mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
					"album":       map[string]any{"id": 8220, "mid": "000MkMni19ClKG", "name": "叶惠美"},
				},
			})
		},
		"music.recommend.RecommendFeed.get_recommend_feed": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			writeMusicuData(t, w, reqKey, map[string]any{
				"v_shelf": []map[string]any{
					{
						"v_niche": []map[string]any{
							{
								"v_card": []map[string]any{
									{"id": 9817750395, "subtype": 510, "title": "每日30首"},
								},
							},
						},
					},
				},
			})
		},
		"music.recommend.TrackRelationServer.GetSimilarSongs": func(w http.ResponseWriter, _ *http.Request, reqKey string, param map[string]any) {
			if param["songid"] != float64(97773) {
				t.Errorf("unexpected songid in GetSimilarSongs: %#v", param["songid"])
			}
			writeMusicuData(t, w, reqKey, map[string]any{
				"vecSong": []map[string]any{
					{
						"track": map[string]any{
							"mid":      "004Z8Ihr0JIu5s",
							"name":     "七里香",
							"interval": 299,
							"singer":   []map[string]any{{"mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
						},
					},
				},
			})
		},
		"music.musicasset.PlayRecentlyRead.GetPlayRecentlyInfo": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			writeMusicuData(t, w, reqKey, map[string]any{
				"data": map[string]any{
					"songList": []map[string]any{
						{
							"lastTime": 1700000000,
							"track": map[string]any{
								"mid":      "0039MnYb0qxYhV",
								"name":     "晴天",
								"interval": 269,
								"singer":   []map[string]any{{"mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
							},
						},
					},
				},
			})
		},
		"music.srfDissInfo.aiDissInfo.uniform_get_Dissinfo": func(w http.ResponseWriter, _ *http.Request, reqKey string, param map[string]any) {
			if param["disstid"] == float64(9817750395) {
				writeMusicuData(t, w, reqKey, map[string]any{
					"total_song_num": 1,
					"songlist": []map[string]any{
						{
							"mid":      "004Z8Ihr0JIu5s",
							"name":     "七里香",
							"interval": 299,
							"singer":   []map[string]any{{"mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
						},
					},
				})
				return
			}
			writeMusicuData(t, w, reqKey, map[string]any{
				"total_song_num": 1,
				"songlist": []map[string]any{
					{
						"mid":      "0039MnYb0qxYhV",
						"name":     "晴天",
						"interval": 269,
						"singer":   []map[string]any{{"mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
					},
				},
			})
		},
	}, map[string]func(http.ResponseWriter, *http.Request){
		"/splcloud/fcgi-bin/fcg_get_diss_tag_conf.fcg": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{
				"code": 0,
				"data": map[string]any{
					"categories": []map[string]any{
						{
							"categoryGroupName": "语种",
							"items": []map[string]any{
								{"categoryId": 165, "categoryName": "国语"},
								{"categoryId": 167, "categoryName": "R&#38;B"},
							},
						},
					},
				},
			})
		},
		"/splcloud/fcgi-bin/fcg_get_diss_by_tag.fcg": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("categoryId") != "165" {
				t.Errorf("unexpected categoryId: %s", r.URL.Query().Get("categoryId"))
			}
			writeJSON(t, w, map[string]any{
				"code": 0,
				"data": map[string]any{
					"list": []map[string]any{
						{"dissid": "7001", "dissname": "华语精选"},
					},
				},
			})
		},
	})
	defer srv.Close()

	ctx := context.Background()
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("uin=o123456; qm_keyst=tok"))

	page, err := p.Search(ctx, v1.TrackSearchQuery{Query: "晴天", Artist: "周杰伦"}, v1.PageRequest{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "qq:track:0039MnYb0qxYhV" || page.NextCursor == nil || *page.NextCursor != "1" {
		t.Fatalf("Search failed: %+v err=%v", page, err)
	}
	if page.Items[0].DurationMS == nil || *page.Items[0].DurationMS != 269000 {
		t.Errorf("unexpected duration: %+v", page.Items[0].DurationMS)
	}

	details, err := p.Track(ctx, "qq:track:0039MnYb0qxYhV")
	if err != nil || details.Title != "晴天" || details.ReleaseDate == nil || *details.ReleaseDate != "2003-07-31" {
		t.Fatalf("Track failed: %+v err=%v", details, err)
	}

	if _, err := p.Track(ctx, "qq:track:missing"); err == nil {
		t.Fatalf("expected not found error for missing track")
	} else {
		var vErr *v1.Error
		if !errors.As(err, &vErr) || vErr.Code != v1.NotFoundCode {
			t.Fatalf("expected NOT_FOUND, got %v", err)
		}
	}

	related, err := p.Related(ctx, "qq:track:0039MnYb0qxYhV", false, v1.PageRequest{Limit: 5})
	if err != nil || len(related.Items) != 1 || related.Items[0].Track.ID != "qq:track:004Z8Ihr0JIu5s" {
		t.Fatalf("Related failed: %+v err=%v", related, err)
	}

	recs, err := p.Recommend(ctx, v1.PageRequest{Limit: 10})
	if err != nil || len(recs.Items) != 1 || recs.Items[0].Track.ID != "qq:track:004Z8Ihr0JIu5s" || recs.Items[0].Reason != "qq.daily_recommend" {
		t.Fatalf("Recommend failed: %+v err=%v", recs, err)
	}

	recent, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 5})
	if err != nil || len(recent.Items) != 1 || recent.Items[0].Track.ID != "qq:track:0039MnYb0qxYhV" || recent.Items[0].PlayedAt == "" {
		t.Fatalf("Recent failed: %+v err=%v", recent, err)
	}
	if _, err := p.Top(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 5}); err == nil {
		t.Fatalf("expected UNSUPPORTED for Top")
	} else {
		var vErr *v1.Error
		if !errors.As(err, &vErr) || vErr.Code != v1.UnsupportedCode {
			t.Fatalf("expected UNSUPPORTED for Top, got %v", err)
		}
	}

	cats, err := p.ListCategories(ctx, v1.PageRequest{Limit: 2})
	if err != nil || len(cats.Items) != 2 || cats.Items[0].ID != "qq:category:165" || cats.Items[1].Name != "R&B" {
		t.Fatalf("ListCategories failed: %+v err=%v", cats, err)
	}

	hits, err := p.FindByCategories(ctx, v1.CategoryQuery{CategoryIDs: []v1.ID{"qq:category:165"}, Mode: v1.MatchAny}, v1.PageRequest{Limit: 10})
	if err != nil || len(hits.Items) != 1 || hits.Items[0].Track.ID != "qq:track:0039MnYb0qxYhV" {
		t.Fatalf("FindByCategories failed: %+v err=%v", hits, err)
	}

	// Unauthenticated Recommend must return AUTH_REQUIRED.
	pAnon := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	if _, err := pAnon.Recommend(ctx, v1.PageRequest{Limit: 5}); err == nil {
		t.Fatalf("expected auth error for anonymous Recommend")
	} else {
		var vErr *v1.Error
		if !errors.As(err, &vErr) || vErr.Code != v1.AuthRequiredCode {
			t.Fatalf("expected AUTH_REQUIRED, got %v", err)
		}
	}
}

func TestQQAuthStatusBeginAndPoll(t *testing.T) {
	sessionsFile := filepath.Join(t.TempDir(), "sessions.json")
	t.Setenv(session.EnvPath, sessionsFile)

	pollStep := 0
	srv := newMockQQServer(t, musicuDispatch{
		"music.login.LoginServer.Login": func(w http.ResponseWriter, r *http.Request, reqKey string, param map[string]any) {
			if param["code"] != "wx-auth-code-123" {
				t.Errorf("unexpected wx code in Login exchange: %#v", param)
			}
			if !strings.Contains(r.Header.Get("Cookie"), "login_type=2") {
				t.Errorf("missing login_type=2 cookie: %q", r.Header.Get("Cookie"))
			}
			writeMusicuData(t, w, reqKey, map[string]any{
				"musicid":  123456,
				"musickey": "fresh-keyst-token",
				"openid":   "wx-open-id",
			})
		},
		"music.UserInfo.UserInfoServer.GetUserInfo": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			writeMusicuData(t, w, reqKey, map[string]any{
				"uin":      "123456",
				"nickname": "AkiQQ",
			})
		},
	}, map[string]func(http.ResponseWriter, *http.Request){
		"/connect/qrconnect": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<img src="/connect/qrcode/test-wx-uuid-01" />`))
		},
		"/connect/l/qrconnect": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("uuid") != "test-wx-uuid-01" {
				t.Errorf("unexpected uuid in poll: %q", r.URL.Query().Get("uuid"))
			}
			pollStep++
			switch pollStep {
			case 1:
				_, _ = w.Write([]byte("window.wx_errcode=408;window.wx_code='';"))
			case 2:
				_, _ = w.Write([]byte("window.wx_errcode=404;window.wx_code='';"))
			case 3:
				_, _ = w.Write([]byte("window.wx_errcode=402;window.wx_code='';"))
			default:
				_, _ = w.Write([]byte("window.wx_errcode=405;window.wx_code='wx-auth-code-123';"))
			}
		},
	})
	defer srv.Close()

	ctx := context.Background()
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	st, err := p.Status(ctx)
	if err != nil || st.Status != v1.RequiresAuth {
		t.Fatalf("Status(unauth) = %+v err=%v", st, err)
	}

	start, err := p.Begin(ctx)
	if err != nil || start.Method != "wechat_qr" || start.Key != "test-wx-uuid-01" || !strings.HasSuffix(start.HandoffURL, "/connect/qrcode/test-wx-uuid-01") {
		t.Fatalf("Begin failed: %+v err=%v", start, err)
	}

	for _, want := range []string{"pending", "scanned", "expired"} {
		res, err := p.Poll(ctx, start.Key)
		if err != nil || res.State != want || res.Authorized {
			t.Fatalf("Poll want %q, got %+v err=%v", want, res, err)
		}
	}

	authRes, err := p.Poll(ctx, start.Key)
	if err != nil || authRes.State != "authorized" || !authRes.Authorized {
		t.Fatalf("Poll(authorized) failed: %+v err=%v", authRes, err)
	}
	saved, err := session.Load(ProviderID)
	if err != nil || !strings.Contains(saved, "qm_keyst=fresh-keyst-token") || !strings.Contains(saved, "uin=123456") {
		t.Fatalf("expected saved session cookie, got %q err=%v", saved, err)
	}

	stAuth, err := p.Status(ctx)
	if err != nil || stAuth.Status != v1.Available || !strings.Contains(stAuth.Description, "AkiQQ") {
		t.Fatalf("Status(auth) = %+v err=%v", stAuth, err)
	}
}

func TestQQLibraryBatchWriteAndDelete(t *testing.T) {
	var createCalls, deleteCalls, mutateCalls, likeCalls int

	srv := newMockQQServer(t, musicuDispatch{
		"music.musicasset.PlaylistBaseRead.GetPlaylistByUin": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			writeMusicuData(t, w, reqKey, map[string]any{
				"v_playlist": []map[string]any{
					{"dirId": 201, "tid": 9001, "dirName": "我喜欢", "songNum": 50, "uin": "123456"},
					{"dirId": 10, "tid": 9002, "dirName": "深夜写代码", "songNum": 12, "uin": "123456"},
					{"dirId": 11, "tid": 9003, "dirName": "收藏歌单", "songNum": 30, "uin": "999999"},
				},
			})
		},
		"music.srfDissInfo.aiDissInfo.uniform_get_Dissinfo": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			writeMusicuData(t, w, reqKey, map[string]any{
				"total_song_num": 1,
				"songlist": []map[string]any{
					{
						"mid":      "0039MnYb0qxYhV",
						"name":     "晴天",
						"interval": 269,
						"singer":   []map[string]any{{"mid": "0025NhlN2yWrP4", "name": "周杰伦"}},
					},
				},
			})
		},
		"music.musicasset.PlaylistDetailRead.GetFavoriteSongs": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			writeMusicuData(t, w, reqKey, map[string]any{
				"total": 1,
				"songlist": []map[string]any{
					{"mid": "0039MnYb0qxYhV", "name": "晴天", "interval": 269},
				},
			})
		},
		"music.musicasset.PlaylistBaseWrite.AddPlaylist": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			createCalls++
			writeMusicuData(t, w, reqKey, map[string]any{"tid": 9100, "dirId": 15})
		},
		"music.musicasset.PlaylistBaseWrite.DelPlaylist": func(w http.ResponseWriter, _ *http.Request, reqKey string, _ map[string]any) {
			deleteCalls++
			writeMusicuData(t, w, reqKey, map[string]any{})
		},
		"music.musicasset.PlaylistDetailWrite.AddSonglist": func(w http.ResponseWriter, _ *http.Request, reqKey string, param map[string]any) {
			if dirID, ok := param["dirId"].(float64); ok && int(dirID) == qqLikesDirID {
				likeCalls++
			} else {
				mutateCalls++
			}
			writeMusicuData(t, w, reqKey, map[string]any{})
		},
		"music.musicasset.PlaylistDetailWrite.DelSonglist": func(w http.ResponseWriter, _ *http.Request, reqKey string, param map[string]any) {
			if dirID, ok := param["dirId"].(float64); ok && int(dirID) == qqLikesDirID {
				likeCalls++
			} else {
				mutateCalls++
			}
			writeMusicuData(t, w, reqKey, map[string]any{})
		},
	}, nil)
	defer srv.Close()

	ctx := context.Background()
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("uin=o123456; qm_keyst=tok"))

	mine, err := p.Playlists(ctx, v1.ScopeMine, v1.PageRequest{Limit: 20})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != "qq:playlist:9002" || !mine.Items[0].Writable {
		t.Fatalf("Playlists(mine) failed: %+v err=%v", mine, err)
	}
	saved, err := p.Playlists(ctx, v1.ScopeSaved, v1.PageRequest{Limit: 20})
	if err != nil || len(saved.Items) != 1 || saved.Items[0].Writable {
		t.Fatalf("Playlists(saved) failed: %+v err=%v", saved, err)
	}
	likesPl, err := p.Playlists(ctx, v1.ScopeLikes, v1.PageRequest{Limit: 20})
	if err != nil || len(likesPl.Items) != 1 || likesPl.Items[0].ID != "qq:playlist:9001" {
		t.Fatalf("Playlists(likes) failed: %+v err=%v", likesPl, err)
	}

	entries, err := p.Tracks(ctx, "qq:playlist:9002", v1.PageRequest{Limit: 20})
	if err != nil || len(entries.Items) != 1 || entries.Items[0].Track.ID != "qq:track:0039MnYb0qxYhV" {
		t.Fatalf("Tracks failed: %+v err=%v", entries, err)
	}

	plID := v1.ID("qq:playlist:9002")
	found, err := p.FindTrack(ctx, v1.FindTrack{TrackID: "qq:track:0039MnYb0qxYhV", PlaylistID: &plID}, v1.PageRequest{Limit: 10})
	if err != nil || len(found.Items) != 1 {
		t.Fatalf("FindTrack failed: %+v err=%v", found, err)
	}

	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 20})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].Track.ID != "qq:track:0039MnYb0qxYhV" {
		t.Fatalf("Likes failed: %+v err=%v", likes, err)
	}

	// Dry-run writes must not hit upstream.
	dryCreate, err := p.CreatePlaylist(ctx, "New Playlist", v1.WriteOptions{DryRun: true})
	if err != nil || dryCreate.Changed || !dryCreate.DryRun || createCalls != 0 {
		t.Fatalf("CreatePlaylist(dry-run) failed: %+v calls=%d err=%v", dryCreate, createCalls, err)
	}
	created, err := p.CreatePlaylist(ctx, "New Playlist", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "qq:playlist:9100" || createCalls != 1 {
		t.Fatalf("CreatePlaylist failed: %+v calls=%d err=%v", created, createCalls, err)
	}

	dryBatch, err := p.SetPlaylistEntries(ctx, "qq:playlist:9002", []v1.ID{"qq:track:001", "qq:track:002"}, true, v1.WriteOptions{DryRun: true})
	if err != nil || mutateCalls != 0 || dryBatch.Summary.Total != 2 {
		t.Fatalf("SetPlaylistEntries(dry-run) failed: calls=%d res=%+v err=%v", mutateCalls, dryBatch, err)
	}
	batchRes, err := p.SetPlaylistEntries(ctx, "qq:playlist:9002", []v1.ID{"qq:track:001", "qq:track:002"}, true, v1.WriteOptions{})
	if err != nil || mutateCalls != 1 || batchRes.Summary.Changed != 2 {
		t.Fatalf("SetPlaylistEntries failed: calls=%d res=%+v err=%v", mutateCalls, batchRes, err)
	}
	singleRes, err := p.SetPlaylistEntry(ctx, "qq:playlist:9002", "qq:track:001", false, v1.WriteOptions{})
	if err != nil || mutateCalls != 2 || !singleRes.Changed {
		t.Fatalf("SetPlaylistEntry(remove) failed: calls=%d res=%+v err=%v", mutateCalls, singleRes, err)
	}

	dryLike, err := p.SetLikedBatch(ctx, []v1.ID{"qq:track:001", "qq:track:002"}, true, v1.WriteOptions{DryRun: true})
	if err != nil || likeCalls != 0 || dryLike.Summary.Total != 2 {
		t.Fatalf("SetLikedBatch(dry-run) failed: calls=%d res=%+v err=%v", likeCalls, dryLike, err)
	}
	likeBatch, err := p.SetLikedBatch(ctx, []v1.ID{"qq:track:001", "qq:track:002"}, true, v1.WriteOptions{})
	if err != nil || likeCalls != 1 || likeBatch.Summary.Changed != 2 {
		t.Fatalf("SetLikedBatch failed: calls=%d res=%+v err=%v", likeCalls, likeBatch, err)
	}
	singleLike, err := p.SetLiked(ctx, "qq:track:001", false, v1.WriteOptions{})
	if err != nil || likeCalls != 2 || !singleLike.Changed {
		t.Fatalf("SetLiked(unlike) failed: calls=%d res=%+v err=%v", likeCalls, singleLike, err)
	}

	dryDel, err := p.DeletePlaylist(ctx, "qq:playlist:9100", v1.WriteOptions{DryRun: true})
	if err != nil || dryDel.Changed || !dryDel.DryRun || deleteCalls != 0 {
		t.Fatalf("DeletePlaylist(dry-run) failed: calls=%d res=%+v err=%v", deleteCalls, dryDel, err)
	}
	delRes, err := p.DeletePlaylist(ctx, "qq:playlist:9100", v1.WriteOptions{})
	if err != nil || !delRes.Changed || deleteCalls != 1 {
		t.Fatalf("DeletePlaylist failed: calls=%d res=%+v err=%v", deleteCalls, delRes, err)
	}
}

func TestQQErrorMapping(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		wantCode v1.Code
	}{
		{
			name:     "http_429_rate_limited",
			status:   http.StatusTooManyRequests,
			body:     `{}`,
			wantCode: v1.RateLimitedCode,
		},
		{
			name:     "http_401_auth_required",
			status:   http.StatusUnauthorized,
			body:     `{}`,
			wantCode: v1.AuthRequiredCode,
		},
		{
			name:     "http_404_not_found",
			status:   http.StatusNotFound,
			body:     `{}`,
			wantCode: v1.NotFoundCode,
		},
		{
			name:     "http_500_upstream",
			status:   http.StatusInternalServerError,
			body:     `internal error`,
			wantCode: v1.UpstreamCode,
		},
		{
			name:     "musicu_block_auth_required",
			status:   http.StatusOK,
			body:     `{"code":0,"req_search":{"code":1000,"msg":"login required"}}`,
			wantCode: v1.AuthRequiredCode,
		},
		{
			name:     "musicu_block_not_found",
			status:   http.StatusOK,
			body:     `{"code":0,"req_search":{"code":1004,"msg":"not found"}}`,
			wantCode: v1.NotFoundCode,
		},
		{
			name:     "musicu_block_rate_limited",
			status:   http.StatusOK,
			body:     `{"code":0,"req_search":{"code":500001,"msg":"too many requests"}}`,
			wantCode: v1.RateLimitedCode,
		},
		{
			name:     "musicu_top_upstream_error",
			status:   http.StatusOK,
			body:     `{"code":9999,"msg":"unknown failure"}`,
			wantCode: v1.UpstreamCode,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
			_, err := p.Search(context.Background(), v1.TrackSearchQuery{Query: "test"}, v1.PageRequest{Limit: 10})
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			var vErr *v1.Error
			if !errors.As(err, &vErr) {
				t.Fatalf("expected *v1.Error, got %T: %v", err, err)
			}
			if vErr.Code != tc.wantCode {
				t.Errorf("error code = %q, want %q (msg=%q)", vErr.Code, tc.wantCode, vErr.Message)
			}
		})
	}
}

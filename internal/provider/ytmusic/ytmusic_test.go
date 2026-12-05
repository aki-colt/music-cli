package ytmusic

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/provider"
)

func newMockInnerTubeServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body map[string]any)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST for %s, got %s", r.URL.Path, r.Method)
		}
		if r.Header.Get("X-Origin") != defaultOrigin {
			t.Errorf("expected X-Origin %q, got %q", defaultOrigin, r.Header.Get("X-Origin"))
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode json body on %s: %v", r.URL.Path, err)
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		ctxMap, _ := body["context"].(map[string]any)
		clientMap, _ := ctxMap["client"].(map[string]any)
		if clientMap["clientName"] != defaultClientName {
			t.Errorf("expected context.client.clientName=%q, got %v", defaultClientName, clientMap["clientName"])
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r, body)
	}))
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Fatalf("encode mock json: %v", err)
	}
}

func mockTrackItem(videoID, title, artist, artistID, album, albumID, dur, setVideoID string) map[string]any {
	item := map[string]any{
		"playlistItemData": map[string]any{
			"videoId":            videoID,
			"playlistSetVideoId": setVideoID,
		},
		"flexColumns": []map[string]any{
			{
				"musicResponsiveListItemFlexColumnRenderer": map[string]any{
					"text": map[string]any{
						"runs": []map[string]any{
							{
								"text": title,
								"navigationEndpoint": map[string]any{
									"watchEndpoint": map[string]any{"videoId": videoID},
								},
							},
						},
					},
				},
			},
			{
				"musicResponsiveListItemFlexColumnRenderer": map[string]any{
					"text": map[string]any{
						"runs": []map[string]any{
							{
								"text": artist,
								"navigationEndpoint": map[string]any{
									"browseEndpoint": map[string]any{
										"browseId": artistID,
										"browseEndpointContextSupportedConfigs": map[string]any{
											"browseEndpointContextMusicConfig": map[string]any{
												"pageType": "MUSIC_PAGE_TYPE_ARTIST",
											},
										},
									},
								},
							},
							{"text": " • "},
							{
								"text": album,
								"navigationEndpoint": map[string]any{
									"browseEndpoint": map[string]any{
										"browseId": albumID,
										"browseEndpointContextSupportedConfigs": map[string]any{
											"browseEndpointContextMusicConfig": map[string]any{
												"pageType": "MUSIC_PAGE_TYPE_ALBUM",
											},
										},
									},
								},
							},
							{"text": " • "},
							{"text": dur},
						},
					},
				},
			},
		},
	}
	return map[string]any{"musicResponsiveListItemRenderer": item}
}

func TestSAPISIDHashGeneration(t *testing.T) {
	const (
		ts      int64 = 1700000000
		sapisid       = "abc123/xyz"
	)
	expectedSum := sha1.Sum([]byte(fmt.Sprintf("%d %s %s", ts, sapisid, defaultOrigin)))
	want := fmt.Sprintf("SAPISIDHASH %d_%x", ts, expectedSum)

	if got := sapisidHash(sapisid, defaultOrigin, ts); got != want {
		t.Fatalf("sapisidHash() = %q, want %q", got, want)
	}

	var gotAuth string
	srv := newMockInnerTubeServer(t, func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		gotAuth = r.Header.Get("Authorization")
		writeJSON(t, w, map[string]any{"contents": map[string]any{}})
	})
	defer srv.Close()

	// Verify fallback to __Secure-3PAPISID when SAPISID is absent.
	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("__Secure-3PAPISID="+sapisid))
	p.now = func() time.Time { return time.Unix(ts, 0) }

	if _, err := p.Status(context.Background()); err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if gotAuth != want {
		t.Fatalf("Authorization header = %q, want %q", gotAuth, want)
	}
}

func TestCapabilitiesWithoutAndWithSession(t *testing.T) {
	unauth := New()
	info, err := provider.Inspect(context.Background(), unauth)
	if err != nil {
		t.Fatalf("Inspect(unauth) failed: %v", err)
	}
	if info.ID != ProviderID || info.DisplayName != DisplayNameText {
		t.Fatalf("unexpected provider identity: %+v", info)
	}
	for _, cap := range []v1.Capability{
		v1.CatalogSearch, v1.TrackGet, v1.DiscoverBySeed,
		v1.PlatformCategories, v1.CategorySearch, v1.AccountAuth,
	} {
		if info.Capabilities[cap] != v1.Available {
			t.Errorf("unauth capability %s = %q, want available", cap, info.Capabilities[cap])
		}
	}
	for _, cap := range []v1.Capability{
		v1.TrackRecommend, v1.PlaylistRead, v1.PlaylistCreate,
		v1.PlaylistWrite, v1.PlaylistDelete, v1.LikesRead,
		v1.LikesWrite, v1.HistoryRecent,
	} {
		if info.Capabilities[cap] != v1.RequiresAuth {
			t.Errorf("unauth capability %s = %q, want requires_auth", cap, info.Capabilities[cap])
		}
	}
	if info.Capabilities[v1.HistoryTop] != v1.Unsupported {
		t.Errorf("unauth HistoryTop = %q, want unsupported", info.Capabilities[v1.HistoryTop])
	}
	if info.Search == nil || len(info.Search.Filters) != 2 || len(info.Search.Sorts) != 1 || info.Search.Sorts[0] != v1.SortRelevance {
		t.Fatalf("unexpected SearchCapabilities: %+v", info.Search)
	}

	authed := New(WithCookie("SAPISID=secret123"))
	authInfo, err := provider.Inspect(context.Background(), authed)
	if err != nil {
		t.Fatalf("Inspect(authed) failed: %v", err)
	}
	for _, cap := range []v1.Capability{
		v1.TrackRecommend, v1.PlaylistRead, v1.PlaylistCreate,
		v1.PlaylistWrite, v1.PlaylistDelete, v1.LikesRead,
		v1.LikesWrite, v1.HistoryRecent,
	} {
		if authInfo.Capabilities[cap] != v1.Available {
			t.Errorf("authed capability %s = %q, want available", cap, authInfo.Capabilities[cap])
		}
	}
	if authInfo.Capabilities[v1.HistoryTop] != v1.Unsupported {
		t.Errorf("authed HistoryTop = %q, want unsupported", authInfo.Capabilities[v1.HistoryTop])
	}
}

func TestCatalogDiscoveryRecommendAndCategories(t *testing.T) {
	srv := newMockInnerTubeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		switch r.URL.Path {
		case "/youtubei/v1/search":
			if body["query"] != "Bohemian Rhapsody Queen" {
				t.Errorf("unexpected search query: %v", body["query"])
			}
			writeJSON(t, w, map[string]any{
				"contents": map[string]any{
					"tabbedSearchResultsRenderer": map[string]any{
						"tabs": []map[string]any{
							{
								"tabRenderer": map[string]any{
									"content": map[string]any{
										"sectionListRenderer": map[string]any{
											"contents": []map[string]any{
												{
													"musicShelfRenderer": map[string]any{
														"contents": []map[string]any{
															mockTrackItem("fJ9rUzIMcZQ", "Bohemian Rhapsody", "Queen", "UCiMhD4jzUqG-IgPzUmmytRQ", "A Night at the Opera", "MPREb_12345", "5:55", ""),
														},
														"continuations": []map[string]any{
															{"nextContinuationData": map[string]any{"continuation": "tok-page-2"}},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			})

		case "/youtubei/v1/player":
			if body["videoId"] != "fJ9rUzIMcZQ" {
				writeJSON(t, w, map[string]any{"playabilityStatus": map[string]any{"status": "ERROR", "reason": "Video unavailable"}})
				return
			}
			writeJSON(t, w, map[string]any{
				"playabilityStatus": map[string]any{"status": "OK"},
				"videoDetails": map[string]any{
					"videoId":       "fJ9rUzIMcZQ",
					"title":         "Bohemian Rhapsody",
					"author":        "Queen",
					"channelId":     "UCiMhD4jzUqG-IgPzUmmytRQ",
					"lengthSeconds": "355",
				},
				"microformat": map[string]any{
					"microformatDataRenderer": map[string]any{
						"publishDate": "1975-10-31",
					},
				},
			})

		case "/youtubei/v1/next":
			if body["playlistId"] != "RDAMVMfJ9rUzIMcZQ" {
				t.Errorf("unexpected next playlistId: %v", body["playlistId"])
			}
			writeJSON(t, w, map[string]any{
				"contents": map[string]any{
					"singleColumnMusicWatchNextResultsRenderer": map[string]any{
						"tabbedRenderer": map[string]any{
							"watchNextTabbedResultsRenderer": map[string]any{
								"tabs": []map[string]any{
									{
										"tabRenderer": map[string]any{
											"content": map[string]any{
												"musicQueueRenderer": map[string]any{
													"content": map[string]any{
														"playlistPanelRenderer": map[string]any{
															"contents": []map[string]any{
																{
																	"playlistPanelVideoRenderer": map[string]any{
																		"videoId": "fJ9rUzIMcZQ",
																		"title":   map[string]any{"runs": []map[string]any{{"text": "Bohemian Rhapsody"}}},
																	},
																},
																{
																	"playlistPanelVideoRenderer": map[string]any{
																		"videoId":         "HgzGwKwLmgM",
																		"title":           map[string]any{"runs": []map[string]any{{"text": "Don't Stop Me Now"}}},
																		"shortBylineText": map[string]any{"runs": []map[string]any{{"text": "Queen"}}},
																		"lengthText":      map[string]any{"runs": []map[string]any{{"text": "3:29"}}},
																	},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			})

		case "/youtubei/v1/browse":
			switch body["browseId"] {
			case "FEmusic_home":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"singleColumnBrowseResultsRenderer": map[string]any{
							"tabs": []map[string]any{
								{
									"tabRenderer": map[string]any{
										"content": map[string]any{
											"sectionListRenderer": map[string]any{
												"contents": []map[string]any{
													{
														"musicCarouselShelfRenderer": map[string]any{
															"header": map[string]any{
																"musicCarouselShelfBasicHeaderRenderer": map[string]any{
																	"title": map[string]any{"runs": []map[string]any{{"text": "Quick picks"}}},
																},
															},
															"contents": []map[string]any{
																mockTrackItem("kJQP7kiw5Fk", "Despacito", "Luis Fonsi", "UCLp8RBhQHu9wSsq62j_Md6A", "Vida", "MPREb_999", "4:41", ""),
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				})
			case "FEmusic_moods_and_genres":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"singleColumnBrowseResultsRenderer": map[string]any{
							"tabs": []map[string]any{
								{
									"tabRenderer": map[string]any{
										"content": map[string]any{
											"sectionListRenderer": map[string]any{
												"contents": []map[string]any{
													{
														"gridRenderer": map[string]any{
															"header": map[string]any{
																"gridHeaderRenderer": map[string]any{
																	"title": map[string]any{"runs": []map[string]any{{"text": "Moods & moments"}}},
																},
															},
															"items": []map[string]any{
																{
																	"musicNavigationButtonRenderer": map[string]any{
																		"buttonText": map[string]any{"runs": []map[string]any{{"text": "Chill"}}},
																		"clickCommand": map[string]any{
																			"browseEndpoint": map[string]any{
																				"browseId": "FEmusic_moods_and_genres_category",
																				"params":   "ggMPOg1uX1JOQWZFeDByc2Jm",
																			},
																		},
																	},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				})
			case "FEmusic_moods_and_genres_category":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"singleColumnBrowseResultsRenderer": map[string]any{
							"tabs": []map[string]any{
								{
									"tabRenderer": map[string]any{
										"content": map[string]any{
											"sectionListRenderer": map[string]any{
												"contents": []map[string]any{
													{
														"musicCarouselShelfRenderer": map[string]any{
															"contents": []map[string]any{
																{
																	"musicTwoRowItemRenderer": map[string]any{
																		"title": map[string]any{"runs": []map[string]any{{"text": "Chill Vibes"}}},
																		"navigationEndpoint": map[string]any{
																			"browseEndpoint": map[string]any{"browseId": "VLRDCLAK5uy_chill"},
																		},
																	},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				})
			case "VLRDCLAK5uy_chill":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"twoColumnBrowseResultsRenderer": map[string]any{
							"secondaryContents": map[string]any{
								"sectionListRenderer": map[string]any{
									"contents": []map[string]any{
										{
											"musicPlaylistShelfRenderer": map[string]any{
												"contents": []map[string]any{
													mockTrackItem("5qap5aO4i9A", "Lofi Beats", "Lofi Girl", "UCSJ4gkVC6NrvII8umztf0Ow", "Chillhop", "MPREb_chill", "2:30", "set1"),
												},
											},
										},
									},
								},
							},
						},
					},
				})
			default:
				http.Error(w, "unexpected browseId", http.StatusNotFound)
			}
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("SAPISID=test-sid"))
	ctx := context.Background()

	// Search
	searchPage, err := p.Search(ctx, v1.TrackSearchQuery{Query: "Bohemian Rhapsody", Artist: "Queen"}, v1.PageRequest{Limit: 10})
	if err != nil || len(searchPage.Items) != 1 || searchPage.Items[0].ID != "ytmusic:track:fJ9rUzIMcZQ" {
		t.Fatalf("Search failed: %+v %v", searchPage, err)
	}
	if searchPage.NextCursor == nil || *searchPage.NextCursor != "tok-page-2" {
		t.Fatalf("expected NextCursor=tok-page-2, got %v", searchPage.NextCursor)
	}
	if searchPage.Items[0].DurationMS == nil || *searchPage.Items[0].DurationMS != 355000 {
		t.Fatalf("unexpected duration: %v", searchPage.Items[0].DurationMS)
	}

	// Track get
	details, err := p.Track(ctx, "ytmusic:track:fJ9rUzIMcZQ")
	if err != nil || details.Title != "Bohemian Rhapsody" || details.ReleaseDate == nil || *details.ReleaseDate != "1975-10-31" {
		t.Fatalf("Track failed: %+v %v", details, err)
	}

	// Track not found
	_, err = p.Track(ctx, "ytmusic:track:missing1234")
	var apiErr *v1.Error
	if !errors.As(err, &apiErr) || apiErr.Code != v1.NotFoundCode {
		t.Fatalf("expected NOT_FOUND error, got %v", err)
	}

	// Related
	related, err := p.Related(ctx, "ytmusic:track:fJ9rUzIMcZQ", false, v1.PageRequest{Limit: 5})
	if err != nil || len(related.Items) != 1 || related.Items[0].Track.ID != "ytmusic:track:HgzGwKwLmgM" {
		t.Fatalf("Related failed: %+v %v", related, err)
	}

	// Recommend
	rec, err := p.Recommend(ctx, v1.PageRequest{Limit: 10})
	if err != nil || len(rec.Items) != 1 || rec.Items[0].Track.ID != "ytmusic:track:kJQP7kiw5Fk" || rec.Items[0].Reason != "Quick picks" {
		t.Fatalf("Recommend failed: %+v %v", rec, err)
	}

	// Categories list + find
	cats, err := p.ListCategories(ctx, v1.PageRequest{Limit: 10})
	if err != nil || len(cats.Items) != 1 || cats.Items[0].Name != "Chill" || cats.Items[0].Group != "Moods & moments" {
		t.Fatalf("ListCategories failed: %+v %v", cats, err)
	}
	hits, err := p.FindByCategories(ctx, v1.CategoryQuery{CategoryIDs: []v1.ID{cats.Items[0].ID}, Mode: v1.MatchAny}, v1.PageRequest{Limit: 10})
	if err != nil || len(hits.Items) != 1 || hits.Items[0].Track.ID != "ytmusic:track:5qap5aO4i9A" {
		t.Fatalf("FindByCategories failed: %+v %v", hits, err)
	}
}

func TestLibraryMutationsHistoryAndAuth(t *testing.T) {
	var (
		editCalls   int
		lastActions []any
		deleteCalls int
		likeCalls   int
		unlikeCalls int
	)

	srv := newMockInnerTubeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			switch body["browseId"] {
			case "FEmusic_liked_playlists":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"singleColumnBrowseResultsRenderer": map[string]any{
							"tabs": []map[string]any{
								{
									"tabRenderer": map[string]any{
										"content": map[string]any{
											"sectionListRenderer": map[string]any{
												"contents": []map[string]any{
													{
														"gridRenderer": map[string]any{
															"items": []map[string]any{
																{
																	"musicTwoRowItemRenderer": map[string]any{
																		"title":    map[string]any{"runs": []map[string]any{{"text": "Liked Music"}}},
																		"subtitle": map[string]any{"runs": []map[string]any{{"text": "Auto playlist • 42 songs"}}},
																		"navigationEndpoint": map[string]any{
																			"browseEndpoint": map[string]any{"browseId": "VLLM"},
																		},
																	},
																},
																{
																	"musicTwoRowItemRenderer": map[string]any{
																		"title":    map[string]any{"runs": []map[string]any{{"text": "Coding Flow"}}},
																		"subtitle": map[string]any{"runs": []map[string]any{{"text": "Playlist • 12 songs"}}},
																		"navigationEndpoint": map[string]any{
																			"browseEndpoint": map[string]any{"browseId": "VLPLcoding123"},
																		},
																	},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				})
			case "VLPLcoding123":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"twoColumnBrowseResultsRenderer": map[string]any{
							"secondaryContents": map[string]any{
								"sectionListRenderer": map[string]any{
									"contents": []map[string]any{
										{
											"musicPlaylistShelfRenderer": map[string]any{
												"contents": []map[string]any{
													mockTrackItem("vidTrack1", "Track One", "Artist A", "UCartist1", "Album A", "MPREb_1", "3:10", "setVid1"),
													mockTrackItem("vidTrack2", "Track Two", "Artist B", "UCartist2", "Album B", "MPREb_2", "4:05", "setVid2"),
												},
											},
										},
									},
								},
							},
						},
					},
				})
			case "FEmusic_liked_videos":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"singleColumnBrowseResultsRenderer": map[string]any{
							"tabs": []map[string]any{
								{
									"tabRenderer": map[string]any{
										"content": map[string]any{
											"sectionListRenderer": map[string]any{
												"contents": []map[string]any{
													{
														"musicPlaylistShelfRenderer": map[string]any{
															"contents": []map[string]any{
																mockTrackItem("vidTrack1", "Track One", "Artist A", "UCartist1", "Album A", "MPREb_1", "3:10", "setLike1"),
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				})
			case "FEmusic_history":
				writeJSON(t, w, map[string]any{
					"contents": map[string]any{
						"singleColumnBrowseResultsRenderer": map[string]any{
							"tabs": []map[string]any{
								{
									"tabRenderer": map[string]any{
										"content": map[string]any{
											"sectionListRenderer": map[string]any{
												"contents": []map[string]any{
													{
														"musicShelfRenderer": map[string]any{
															"title": map[string]any{"runs": []map[string]any{{"text": "Today"}}},
															"contents": []map[string]any{
																mockTrackItem("vidTrack1", "Track One", "Artist A", "UCartist1", "Album A", "MPREb_1", "3:10", ""),
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				})
			default:
				http.Error(w, "unexpected browseId", http.StatusNotFound)
			}

		case "/youtubei/v1/playlist/create":
			if body["title"] != "Focus Mix" {
				t.Errorf("unexpected create title: %v", body["title"])
			}
			writeJSON(t, w, map[string]any{"playlistId": "PLnew999"})

		case "/youtubei/v1/browse/edit_playlist":
			editCalls++
			lastActions, _ = body["actions"].([]any)
			writeJSON(t, w, map[string]any{"status": "STATUS_SUCCEEDED"})

		case "/youtubei/v1/playlist/delete":
			deleteCalls++
			if body["playlistId"] != "PLnew999" {
				t.Errorf("unexpected delete playlistId: %v", body["playlistId"])
			}
			writeJSON(t, w, map[string]any{"status": "STATUS_SUCCEEDED"})

		case "/youtubei/v1/like/like":
			likeCalls++
			writeJSON(t, w, map[string]any{"status": "STATUS_SUCCEEDED"})

		case "/youtubei/v1/like/removelike":
			unlikeCalls++
			writeJSON(t, w, map[string]any{"status": "STATUS_SUCCEEDED"})

		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	})
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("SAPISID=my-sapisid"))
	ctx := context.Background()

	// Auth status & begin
	st, err := p.Status(ctx)
	if err != nil || st.Status != v1.Available {
		t.Fatalf("Status failed: %+v %v", st, err)
	}
	begin, err := p.Begin(ctx)
	if err != nil || begin.HandoffURL != "https://music.youtube.com" {
		t.Fatalf("Begin failed: %+v %v", begin, err)
	}

	// Playlists
	mine, err := p.Playlists(ctx, v1.ScopeMine, v1.PageRequest{Limit: 20})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != "ytmusic:playlist:PLcoding123" {
		t.Fatalf("Playlists(mine) failed: %+v %v", mine, err)
	}
	if mine.Items[0].EntryCount == nil || *mine.Items[0].EntryCount != 12 {
		t.Fatalf("unexpected EntryCount: %v", mine.Items[0].EntryCount)
	}

	// Playlist tracks + FindTrack
	entries, err := p.Tracks(ctx, "ytmusic:playlist:PLcoding123", v1.PageRequest{Limit: 20})
	if err != nil || len(entries.Items) != 2 || entries.Items[0].ID == nil || *entries.Items[0].ID != "ytmusic:entry:setVid1" {
		t.Fatalf("Tracks failed: %+v %v", entries, err)
	}
	pid := v1.ID("ytmusic:playlist:PLcoding123")
	found, err := p.FindTrack(ctx, v1.FindTrack{TrackID: "ytmusic:track:vidTrack2", PlaylistID: &pid}, v1.PageRequest{Limit: 10})
	if err != nil || len(found.Items) != 1 || found.Items[0].TrackID != "ytmusic:track:vidTrack2" {
		t.Fatalf("FindTrack failed: %+v %v", found, err)
	}

	// Create playlist dry-run and real
	dryCreate, err := p.CreatePlaylist(ctx, "Focus Mix", v1.WriteOptions{DryRun: true})
	if err != nil || dryCreate.Changed || !dryCreate.DryRun {
		t.Fatalf("CreatePlaylist(dry-run) failed: %+v %v", dryCreate, err)
	}
	created, err := p.CreatePlaylist(ctx, "Focus Mix", v1.WriteOptions{})
	if err != nil || !created.Changed || created.PlaylistID == nil || *created.PlaylistID != "ytmusic:playlist:PLnew999" {
		t.Fatalf("CreatePlaylist failed: %+v %v", created, err)
	}

	// Batch add dry-run and real
	dryBatch, err := p.SetPlaylistEntries(ctx, "ytmusic:playlist:PLcoding123", []v1.ID{"ytmusic:track:vidTrack1", "ytmusic:track:vidTrack2"}, true, v1.WriteOptions{DryRun: true})
	if err != nil || editCalls != 0 || dryBatch.Summary.Total != 2 {
		t.Fatalf("SetPlaylistEntries(dry-run) failed: calls=%d res=%+v err=%v", editCalls, dryBatch, err)
	}
	addRes, err := p.SetPlaylistEntries(ctx, "ytmusic:playlist:PLcoding123", []v1.ID{"ytmusic:track:vidTrack1", "ytmusic:track:vidTrack2"}, true, v1.WriteOptions{})
	if err != nil || editCalls != 1 || addRes.Summary.Changed != 2 || len(lastActions) != 2 {
		t.Fatalf("SetPlaylistEntries(add) failed: calls=%d res=%+v err=%v", editCalls, addRes, err)
	}

	// Batch remove resolves setVideoId
	remRes, err := p.SetPlaylistEntries(ctx, "ytmusic:playlist:PLcoding123", []v1.ID{"ytmusic:track:vidTrack1"}, false, v1.WriteOptions{})
	if err != nil || editCalls != 2 || remRes.Summary.Changed != 1 {
		t.Fatalf("SetPlaylistEntries(remove) failed: calls=%d res=%+v err=%v", editCalls, remRes, err)
	}
	act0, _ := lastActions[0].(map[string]any)
	if act0["action"] != "ACTION_REMOVE_VIDEO" || act0["setVideoId"] != "setVid1" {
		t.Fatalf("expected ACTION_REMOVE_VIDEO with setVid1, got %+v", act0)
	}

	// Delete playlist dry-run and real
	dryDel, err := p.DeletePlaylist(ctx, "ytmusic:playlist:PLnew999", v1.WriteOptions{DryRun: true})
	if err != nil || deleteCalls != 0 || !dryDel.DryRun {
		t.Fatalf("DeletePlaylist(dry-run) failed: calls=%d res=%+v err=%v", deleteCalls, dryDel, err)
	}
	delRes, err := p.DeletePlaylist(ctx, "ytmusic:playlist:PLnew999", v1.WriteOptions{})
	if err != nil || deleteCalls != 1 || !delRes.Changed {
		t.Fatalf("DeletePlaylist failed: calls=%d res=%+v err=%v", deleteCalls, delRes, err)
	}

	// Likes read & write
	likes, err := p.Likes(ctx, v1.PageRequest{Limit: 20})
	if err != nil || len(likes.Items) != 1 || likes.Items[0].Track.ID != "ytmusic:track:vidTrack1" {
		t.Fatalf("Likes failed: %+v %v", likes, err)
	}
	if _, err := p.SetLiked(ctx, "ytmusic:track:vidTrack1", true, v1.WriteOptions{DryRun: true}); err != nil || likeCalls != 0 {
		t.Fatalf("SetLiked(dry-run) failed: calls=%d err=%v", likeCalls, err)
	}
	if _, err := p.SetLiked(ctx, "ytmusic:track:vidTrack1", true, v1.WriteOptions{}); err != nil || likeCalls != 1 {
		t.Fatalf("SetLiked(true) failed: calls=%d err=%v", likeCalls, err)
	}
	if _, err := p.SetLiked(ctx, "ytmusic:track:vidTrack1", false, v1.WriteOptions{}); err != nil || unlikeCalls != 1 {
		t.Fatalf("SetLiked(false) failed: calls=%d err=%v", unlikeCalls, err)
	}

	// History Recent & Top
	recent, err := p.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10})
	if err != nil || len(recent.Items) != 1 || recent.Items[0].PlayedAt != "Today" {
		t.Fatalf("Recent failed: %+v %v", recent, err)
	}
	_, err = p.Top(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10})
	var topErr *v1.Error
	if !errors.As(err, &topErr) || topErr.Code != v1.UnsupportedCode {
		t.Fatalf("expected UNSUPPORTED from Top, got %v", err)
	}
}

func TestErrorMappingAndUnauthenticatedGuards(t *testing.T) {
	tests := []struct {
		name       string
		httpStatus int
		body       map[string]any
		wantCode   v1.Code
	}{
		{
			name:       "http 401 unauthenticated",
			httpStatus: http.StatusUnauthorized,
			body:       map[string]any{"error": map[string]any{"code": 401, "status": "UNAUTHENTICATED", "message": "Request is missing required authentication credential."}},
			wantCode:   v1.AuthRequiredCode,
		},
		{
			name:       "http 429 rate limited",
			httpStatus: http.StatusTooManyRequests,
			body:       map[string]any{"error": map[string]any{"code": 429, "status": "RESOURCE_EXHAUSTED", "message": "Quota exceeded"}},
			wantCode:   v1.RateLimitedCode,
		},
		{
			name:       "http 404 not found",
			httpStatus: http.StatusNotFound,
			body:       map[string]any{"error": map[string]any{"code": 404, "status": "NOT_FOUND", "message": "Requested entity was not found."}},
			wantCode:   v1.NotFoundCode,
		},
		{
			name:       "http 500 upstream error",
			httpStatus: http.StatusInternalServerError,
			body:       map[string]any{},
			wantCode:   v1.UpstreamCode,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockInnerTubeServer(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				w.WriteHeader(tc.httpStatus)
				writeJSON(t, w, tc.body)
			})
			defer srv.Close()

			p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithCookie("SAPISID=sid"))
			_, err := p.Search(context.Background(), v1.TrackSearchQuery{Query: "test"}, v1.PageRequest{Limit: 5})
			var apiErr *v1.Error
			if !errors.As(err, &apiErr) || apiErr.Code != tc.wantCode {
				t.Fatalf("got err=%v, want code %s", err, tc.wantCode)
			}
		})
	}

	// Unauthenticated calls to account-scoped methods must fail fast with AUTH_REQUIRED.
	unauth := New()
	ctx := context.Background()
	st, err := unauth.Status(ctx)
	if err != nil || st.Status != v1.RequiresAuth {
		t.Fatalf("unauth Status = %+v %v, want requires_auth", st, err)
	}
	if _, err := unauth.Playlists(ctx, v1.ScopeAll, v1.PageRequest{Limit: 10}); !isCode(err, v1.AuthRequiredCode) {
		t.Errorf("unauth Playlists err = %v, want AUTH_REQUIRED", err)
	}
	if _, err := unauth.Recommend(ctx, v1.PageRequest{Limit: 10}); !isCode(err, v1.AuthRequiredCode) {
		t.Errorf("unauth Recommend err = %v, want AUTH_REQUIRED", err)
	}
	if _, err := unauth.Likes(ctx, v1.PageRequest{Limit: 10}); !isCode(err, v1.AuthRequiredCode) {
		t.Errorf("unauth Likes err = %v, want AUTH_REQUIRED", err)
	}
	if _, err := unauth.Recent(ctx, v1.HistoryWindow{}, v1.PageRequest{Limit: 10}); !isCode(err, v1.AuthRequiredCode) {
		t.Errorf("unauth Recent err = %v, want AUTH_REQUIRED", err)
	}

	// Expired session in Status returns RequiresAuth without error.
	expiredSrv := newMockInnerTubeServer(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(t, w, map[string]any{"error": map[string]any{"code": 401, "status": "UNAUTHENTICATED", "message": "expired"}})
	})
	defer expiredSrv.Close()
	expired := New(WithBaseURL(expiredSrv.URL), WithHTTPClient(expiredSrv.Client()), WithCookie("SAPISID=old"))
	est, err := expired.Status(ctx)
	if err != nil || est.Status != v1.RequiresAuth || !strings.Contains(est.Description, "expired") {
		t.Fatalf("expired Status = %+v %v, want requires_auth", est, err)
	}
}

func isCode(err error, want v1.Code) bool {
	var apiErr *v1.Error
	return errors.As(err, &apiErr) && apiErr.Code == want
}

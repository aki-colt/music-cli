package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/provider"
)

type stubProvider struct {
	id           string
	name         string
	capOverrides map[v1.Capability]v1.Status
	searchCaps   *v1.SearchCapabilities
	searchCalled bool
	lastSearch   v1.TrackSearchQuery
	tracks       []v1.Track
	likes        []v1.Like
	writtenIDs   []v1.ID
	lastDryRun   bool
	usedBatchAPI bool
	enableBatch  bool
}

func (s *stubProvider) ID() string          { return s.id }
func (s *stubProvider) DisplayName() string { return s.name }

func (s *stubProvider) CapabilityStatus(context.Context) (map[v1.Capability]v1.Status, error) {
	return s.capOverrides, nil
}

func (s *stubProvider) SearchCapabilities() v1.SearchCapabilities {
	if s.searchCaps != nil {
		return *s.searchCaps
	}
	return v1.SearchCapabilities{
		Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum, v1.FilterTime, v1.FilterDuration, v1.FilterVersion},
		Sorts:   []v1.TrackSort{v1.SortRelevance, v1.SortNewest, v1.SortOldest, v1.SortPopularity},
	}
}

func (s *stubProvider) Search(_ context.Context, q v1.TrackSearchQuery, _ v1.PageRequest) (v1.Page[v1.Track], error) {
	s.searchCalled = true
	s.lastSearch = q
	return v1.NewPage(s.tracks, nil), nil
}

func (s *stubProvider) Track(_ context.Context, id v1.ID) (v1.TrackDetails, error) {
	return v1.TrackDetails{
		Track:      v1.Track{ID: id, Title: "Stub Track"},
		Categories: v1.NewLookup[v1.Category](v1.Available),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

func (s *stubProvider) ListCategories(context.Context, v1.PageRequest) (v1.Page[v1.Category], error) {
	return v1.NewPage([]v1.Category{{ID: v1.ID(s.id + ":category:folk"), Name: "Folk", Source: s.id}}, nil), nil
}

func (s *stubProvider) FindByCategories(_ context.Context, q v1.CategoryQuery, _ v1.PageRequest) (v1.Page[v1.CategoryHit], error) {
	return v1.NewPage[v1.CategoryHit](nil, nil), nil
}

func (s *stubProvider) Related(context.Context, v1.ID, bool, v1.PageRequest) (v1.Page[v1.Candidate], error) {
	return v1.NewPage[v1.Candidate](nil, nil), nil
}

func (s *stubProvider) Playlists(context.Context, v1.PlaylistScope, v1.PageRequest) (v1.Page[v1.Playlist], error) {
	return v1.NewPage([]v1.Playlist{{ID: v1.ID(s.id + ":playlist:1"), Name: "Mix", Scope: v1.ScopeMine, Writable: true}}, nil), nil
}

func (s *stubProvider) Tracks(_ context.Context, _ v1.ID, _ v1.PageRequest) (v1.Page[v1.PlaylistEntry], error) {
	entries := make([]v1.PlaylistEntry, 0, len(s.tracks))
	for _, tr := range s.tracks {
		entries = append(entries, v1.PlaylistEntry{Track: tr})
	}
	return v1.NewPage(entries, nil), nil
}

func (s *stubProvider) FindTrack(context.Context, v1.FindTrack, v1.PageRequest) (v1.Page[v1.Membership], error) {
	return v1.NewPage[v1.Membership](nil, nil), nil
}

func (s *stubProvider) Likes(context.Context, v1.PageRequest) (v1.Page[v1.Like], error) {
	return v1.NewPage(s.likes, nil), nil
}

func (s *stubProvider) CreatePlaylist(_ context.Context, _ string, opts v1.WriteOptions) (v1.WriteResult, error) {
	s.lastDryRun = opts.DryRun
	id := v1.ID(s.id + ":playlist:new")
	would := true
	return v1.WriteResult{Changed: !opts.DryRun, WouldChange: &would, DryRun: opts.DryRun, PlaylistID: &id}, nil
}

func (s *stubProvider) DeletePlaylist(_ context.Context, pid v1.ID, opts v1.WriteOptions) (v1.WriteResult, error) {
	s.lastDryRun = opts.DryRun
	if !opts.DryRun {
		s.writtenIDs = append(s.writtenIDs, pid)
	}
	would := true
	return v1.WriteResult{Changed: !opts.DryRun, WouldChange: &would, DryRun: opts.DryRun, PlaylistID: &pid}, nil
}

func (s *stubProvider) SetPlaylistEntry(_ context.Context, pid, tid v1.ID, _ bool, opts v1.WriteOptions) (v1.WriteResult, error) {
	s.lastDryRun = opts.DryRun
	if !opts.DryRun {
		s.writtenIDs = append(s.writtenIDs, tid)
	}
	would := true
	return v1.WriteResult{Changed: !opts.DryRun, WouldChange: &would, DryRun: opts.DryRun, PlaylistID: &pid, TrackID: &tid}, nil
}

func (s *stubProvider) SetLiked(_ context.Context, tid v1.ID, _ bool, opts v1.WriteOptions) (v1.WriteResult, error) {
	s.lastDryRun = opts.DryRun
	if !opts.DryRun {
		s.writtenIDs = append(s.writtenIDs, tid)
	}
	would := true
	return v1.WriteResult{Changed: !opts.DryRun, WouldChange: &would, DryRun: opts.DryRun, TrackID: &tid}, nil
}

func (s *stubProvider) Recent(context.Context, v1.HistoryWindow, v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	return v1.NewPage[v1.PlayEvent](nil, nil), nil
}

func (s *stubProvider) Top(context.Context, v1.HistoryWindow, v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	return v1.NewPage[v1.TopTrack](nil, nil), nil
}

func (s *stubProvider) Snapshot(context.Context, v1.HistoryWindow, v1.PageRequest) (v1.Page[v1.TasteSignal], error) {
	return v1.NewPage[v1.TasteSignal](nil, nil), nil
}

func (s *stubProvider) Status(context.Context) (v1.AuthState, error) {
	return v1.AuthState{Provider: s.id, Status: v1.Available, Method: "qr"}, nil
}

func (s *stubProvider) Begin(context.Context) (v1.AuthorizationStart, error) {
	return v1.AuthorizationStart{Provider: s.id, Method: "qr", HandoffURL: "https://example.invalid/qr"}, nil
}

type batchStubProvider struct {
	*stubProvider
}

func (b *batchStubProvider) SetPlaylistEntries(_ context.Context, pid v1.ID, tids []v1.ID, _ bool, opts v1.WriteOptions) (v1.BatchWriteResult, error) {
	b.usedBatchAPI = true
	b.lastDryRun = opts.DryRun
	items := make([]v1.WriteResult, 0, len(tids))
	for _, tid := range tids {
		t := tid
		if !opts.DryRun {
			b.writtenIDs = append(b.writtenIDs, t)
		}
		would := true
		items = append(items, v1.WriteResult{Changed: !opts.DryRun, WouldChange: &would, DryRun: opts.DryRun, PlaylistID: &pid, TrackID: &t})
	}
	return v1.NewBatchWriteResult(items), nil
}

func (b *batchStubProvider) SetLikedBatch(_ context.Context, tids []v1.ID, _ bool, opts v1.WriteOptions) (v1.BatchWriteResult, error) {
	b.usedBatchAPI = true
	b.lastDryRun = opts.DryRun
	items := make([]v1.WriteResult, 0, len(tids))
	for _, tid := range tids {
		t := tid
		if !opts.DryRun {
			b.writtenIDs = append(b.writtenIDs, t)
		}
		would := true
		items = append(items, v1.WriteResult{Changed: !opts.DryRun, WouldChange: &would, DryRun: opts.DryRun, TrackID: &t})
	}
	return v1.NewBatchWriteResult(items), nil
}

type stubMemory struct {
	syncedPlaylist v1.ID
	syncedCount    int
	lastTagOps     []v1.MemoryTagOp
	lastQuery      v1.MemoryQuery
	lastFeedback   v1.MemoryFeedback
}

func (m *stubMemory) SyncPlaylist(_ context.Context, providerID string, playlistID v1.ID, tracks []v1.Track) (v1.MemorySyncResult, error) {
	m.syncedPlaylist = playlistID
	m.syncedCount = len(tracks)
	return v1.MemorySyncResult{Provider: providerID, PlaylistID: playlistID, Synced: len(tracks)}, nil
}

func (m *stubMemory) ApplyTags(_ context.Context, ops []v1.MemoryTagOp) ([]v1.MemoryTagResult, error) {
	m.lastTagOps = ops
	res := make([]v1.MemoryTagResult, 0, len(ops))
	for _, op := range ops {
		res = append(res, v1.MemoryTagResult{TrackID: op.TrackID, Tags: op.Add})
	}
	return res, nil
}

func (m *stubMemory) ListTags(_ context.Context, namespace string, _ v1.PageRequest) (v1.Page[v1.MemoryTagCount], error) {
	return v1.NewPage([]v1.MemoryTagCount{{Namespace: "scene", Value: "coding", Tag: "scene:coding", Count: 5}}, nil), nil
}

func (m *stubMemory) QueryTracks(_ context.Context, query v1.MemoryQuery, _ v1.PageRequest) (v1.Page[v1.MemoryTrack], error) {
	m.lastQuery = query
	return v1.NewPage[v1.MemoryTrack](nil, nil), nil
}

func (m *stubMemory) RecordFeedback(_ context.Context, trackID v1.ID, action v1.FeedbackAction, reason string) (v1.MemoryFeedback, error) {
	fb := v1.MemoryFeedback{TrackID: trackID, Action: action, Reason: reason, CreatedAt: "2026-12-03T00:00:00Z"}
	m.lastFeedback = fb
	return fb, nil
}

func (m *stubMemory) ListFeedbacks(_ context.Context, _ v1.FeedbackAction, _ v1.PageRequest) (v1.Page[v1.MemoryFeedback], error) {
	return v1.NewPage[v1.MemoryFeedback](nil, nil), nil
}

func runApp(t *testing.T, reg *provider.Registry, mem provider.MemoryStore, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := &App{
		Registry: reg,
		Memory:   mem,
		Stdin:    strings.NewReader(stdin),
		Stdout:   &stdout,
		Stderr:   &stderr,
	}
	code := app.Run(context.Background(), args)
	return code, stdout.String(), stderr.String()
}

func decodeEnvelope(t *testing.T, raw string) v1.Envelope {
	t.Helper()
	var env v1.Envelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("invalid json envelope %q: %v", raw, err)
	}
	return env
}

func TestHelpAndEmptyRegistry(t *testing.T) {
	code, out, errOut := runApp(t, nil, nil, "", "--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "platform") || !strings.Contains(out, "memory") {
		t.Fatalf("help failed: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runApp(t, nil, nil, "", "--json", "platform", "list")
	if code != 0 || errOut != "" {
		t.Fatalf("platform list failed: code=%d err=%q", code, errOut)
	}
	env := decodeEnvelope(t, out)
	if !env.OK || env.Command != "platform.list" {
		t.Fatalf("unexpected envelope: %+v", env)
	}
}

func TestPlatformRoutingAndErrors(t *testing.T) {
	netease := &stubProvider{
		id:   "netease",
		name: "Netease",
		tracks: []v1.Track{
			{ID: "netease:track:1", Title: "Song A"},
		},
	}
	reg, err := provider.NewRegistry(netease)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantCmd  string
		errCode  v1.Code
	}{
		{"auth status", []string{"--json", "platform", "auth", "status"}, 0, "platform.auth.status", ""},
		{"auth begin", []string{"--json", "platform", "auth", "begin"}, 0, "platform.auth.begin", ""},
		{"track search", []string{"--json", "platform", "track", "search", "jay"}, 0, "platform.track.search", ""},
		{"track get", []string{"--json", "platform", "track", "get", "netease:track:1"}, 0, "platform.track.get", ""},
		{"track related", []string{"--json", "platform", "track", "related", "netease:track:1", "--include-known"}, 0, "platform.track.related", ""},
		{"category list", []string{"--json", "platform", "category", "list"}, 0, "platform.category.list", ""},
		{"category search", []string{"--json", "platform", "category", "search", "netease:category:folk", "--mode", "any"}, 0, "platform.category.search", ""},
		{"playlist list", []string{"--json", "platform", "playlist", "list", "--scope", "mine"}, 0, "platform.playlist.list", ""},
		{"playlist tracks", []string{"--json", "platform", "playlist", "tracks", "netease:playlist:1"}, 0, "platform.playlist.tracks", ""},
		{"playlist find", []string{"--json", "platform", "playlist", "find", "netease:track:1", "--playlist-id", "netease:playlist:1"}, 0, "platform.playlist.find", ""},
		{"playlist create dry-run", []string{"--json", "platform", "playlist", "create", "Coding", "--dry-run"}, 0, "platform.playlist.create", ""},
		{"playlist likes", []string{"--json", "platform", "playlist", "likes"}, 0, "platform.playlist.likes", ""},
		{"profile recent", []string{"--json", "platform", "profile", "recent", "--since", "2026-12-01"}, 0, "platform.profile.recent", ""},
		{"profile top", []string{"--json", "platform", "profile", "top"}, 0, "platform.profile.top", ""},
		{"profile taste", []string{"--json", "platform", "profile", "taste"}, 0, "platform.profile.taste", ""},
		{"missing subcommand", []string{"--json", "platform"}, 2, "", v1.UsageCode},
		{"missing action", []string{"--json", "platform", "track"}, 2, "", v1.UsageCode},
		{"unknown domain", []string{"--json", "platform", "unknown", "list"}, 2, "", v1.UsageCode},
		{"legacy command rejected", []string{"--json", "catalog", "search", "jay"}, 2, "", v1.UsageCode},
		{"invalid playlist kind", []string{"--json", "platform", "playlist", "tracks", "netease:collection:1"}, 2, "", v1.InvalidIDCode},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := runApp(t, reg, nil, "", tc.args...)
			if code != tc.wantCode {
				t.Fatalf("code=%d, want %d (out=%q err=%q)", code, tc.wantCode, out, errOut)
			}
			if tc.wantCode == 0 {
				env := decodeEnvelope(t, out)
				if !env.OK || env.Command != tc.wantCmd {
					t.Fatalf("unexpected envelope: %+v", env)
				}
			} else {
				env := decodeEnvelope(t, errOut)
				if env.OK || env.Error == nil || env.Error.Code != tc.errCode {
					t.Fatalf("unexpected error envelope: %+v", env)
				}
			}
		})
	}
}

func TestPlaylistBatchOperationsAndStdin(t *testing.T) {
	t.Run("fallback per-track writer with multiple args and dry-run", func(t *testing.T) {
		p := &stubProvider{id: "qq", name: "QQ Music"}
		reg, _ := provider.NewRegistry(p)
		code, out, errOut := runApp(t, reg, nil, "",
			"--json", "platform", "playlist", "add", "qq:playlist:9", "qq:track:1", "qq:track:2", "qq:track:1", "--dry-run")
		if code != 0 || errOut != "" {
			t.Fatalf("failed: code=%d err=%q", code, errOut)
		}
		if len(p.writtenIDs) != 0 || !p.lastDryRun {
			t.Fatalf("dry-run should not write: written=%v dryRun=%v", p.writtenIDs, p.lastDryRun)
		}
		env := decodeEnvelope(t, out)
		var res v1.BatchWriteResult
		if err := json.Unmarshal(env.Data, &res); err != nil {
			t.Fatalf("decode batch result: %v", err)
		}
		if res.Summary.Total != 2 || res.Summary.Changed != 2 {
			t.Fatalf("expected deduped total=2 changed=2, got %+v", res.Summary)
		}
	})

	t.Run("native BatchLibraryWriter used with stdin", func(t *testing.T) {
		base := &stubProvider{id: "netease", name: "Netease"}
		p := &batchStubProvider{stubProvider: base}
		reg, _ := provider.NewRegistry(p)
		stdin := "\n netease:track:10 \n\nnetease:track:20\n"
		code, out, errOut := runApp(t, reg, nil, stdin,
			"--json", "platform", "playlist", "like", "--stdin")
		if code != 0 || errOut != "" {
			t.Fatalf("failed: code=%d err=%q", code, errOut)
		}
		if !base.usedBatchAPI || len(base.writtenIDs) != 2 {
			t.Fatalf("expected BatchLibraryWriter to be used: used=%v written=%v", base.usedBatchAPI, base.writtenIDs)
		}
		env := decodeEnvelope(t, out)
		if !env.OK || env.Command != "platform.playlist.like" {
			t.Fatalf("unexpected envelope: %+v", env)
		}
	})

	t.Run("rejects cross-provider track ID in batch stdin without writing", func(t *testing.T) {
		p := &stubProvider{id: "netease", name: "Netease"}
		reg, _ := provider.NewRegistry(p)
		stdin := "netease:track:1\nqq:track:2\n"
		code, _, errOut := runApp(t, reg, nil, stdin,
			"--json", "platform", "playlist", "add", "netease:playlist:5", "--stdin")
		if code != 2 {
			t.Fatalf("code=%d, want 2 (err=%q)", code, errOut)
		}
		if len(p.writtenIDs) != 0 {
			t.Fatalf("cross-provider batch must not write anything, wrote %v", p.writtenIDs)
		}
		env := decodeEnvelope(t, errOut)
		if env.Error == nil || env.Error.Code != v1.InvalidArgumentCode {
			t.Fatalf("expected INVALID_ARGUMENT, got %+v", env.Error)
		}
	})

	t.Run("rejects empty stdin batch", func(t *testing.T) {
		p := &stubProvider{id: "netease", name: "Netease"}
		reg, _ := provider.NewRegistry(p)
		code, _, errOut := runApp(t, reg, nil, "  \n\n",
			"--json", "platform", "playlist", "like", "--stdin")
		if code != 2 {
			t.Fatalf("code=%d, want 2 (err=%q)", code, errOut)
		}
		env := decodeEnvelope(t, errOut)
		if env.Error == nil || env.Error.Code != v1.InvalidArgumentCode {
			t.Fatalf("expected INVALID_ARGUMENT, got %+v", env.Error)
		}
	})
}

func TestMemoryCommandsAndValidation(t *testing.T) {
	netease := &stubProvider{
		id:   "netease",
		name: "Netease",
		tracks: []v1.Track{
			{ID: "netease:track:1", Title: "Song 1"},
			{ID: "netease:track:2", Title: "Song 2"},
		},
		likes: []v1.Like{
			{Track: v1.Track{ID: "netease:track:9", Title: "Liked Song"}},
		},
	}
	reg, _ := provider.NewRegistry(netease)
	mem := &stubMemory{}

	t.Run("memory sync playlist", func(t *testing.T) {
		code, out, errOut := runApp(t, reg, mem, "", "--json", "memory", "sync", "netease:playlist:42")
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if mem.syncedPlaylist != "netease:playlist:42" || mem.syncedCount != 2 {
			t.Fatalf("unexpected sync state: %q %d", mem.syncedPlaylist, mem.syncedCount)
		}
		env := decodeEnvelope(t, out)
		if !env.OK || env.Command != "memory.sync" {
			t.Fatalf("unexpected envelope: %+v", env)
		}
	})

	t.Run("memory sync likes", func(t *testing.T) {
		code, _, errOut := runApp(t, reg, mem, "", "--json", "memory", "sync", "--likes")
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if mem.syncedPlaylist != "netease:playlist:likes" || mem.syncedCount != 1 {
			t.Fatalf("unexpected likes sync: %q %d", mem.syncedPlaylist, mem.syncedCount)
		}
	})

	t.Run("memory sync rejects both playlist and --likes", func(t *testing.T) {
		code, _, errOut := runApp(t, reg, mem, "", "--json", "memory", "sync", "netease:playlist:1", "--likes")
		if code != 2 {
			t.Fatalf("code=%d, want 2 (err=%q)", code, errOut)
		}
	})

	t.Run("memory tag with repeatable flags", func(t *testing.T) {
		code, _, errOut := runApp(t, reg, mem, "",
			"--json", "memory", "tag", "netease:track:1", "--add", "Scene:Coding", "--add", "mood:chill", "--remove", "mood:sad")
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if len(mem.lastTagOps) != 1 || len(mem.lastTagOps[0].Add) != 2 || mem.lastTagOps[0].Add[0] != "scene:coding" {
			t.Fatalf("unexpected tag ops: %+v", mem.lastTagOps)
		}
	})

	t.Run("memory tag with stdin JSONL", func(t *testing.T) {
		jsonl := "{\"track_id\":\"netease:track:1\",\"add\":[\"scene:coding\"]}\n{\"track_id\":\"netease:track:2\",\"add\":[\"mood:chill\"]}\n"
		code, _, errOut := runApp(t, reg, mem, jsonl, "--json", "memory", "tag", "--stdin")
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if len(mem.lastTagOps) != 2 {
			t.Fatalf("expected 2 tag ops, got %+v", mem.lastTagOps)
		}
	})

	t.Run("memory tag rejects mixing --stdin and positional args", func(t *testing.T) {
		code, _, _ := runApp(t, reg, mem, "", "--json", "memory", "tag", "netease:track:1", "--stdin")
		if code != 2 {
			t.Fatalf("code=%d, want 2", code)
		}
	})

	t.Run("memory tags and query with repeatable --tag and --untagged", func(t *testing.T) {
		code, _, errOut := runApp(t, reg, mem, "", "--json", "memory", "tags", "--namespace", "scene")
		if code != 0 || errOut != "" {
			t.Fatalf("memory tags failed: code=%d err=%q", code, errOut)
		}
		code, _, errOut = runApp(t, reg, mem, "", "--json", "memory", "query", "--tag", "scene:coding", "--tag", "mood:chill", "--mode", "any", "--playlist-id", "netease:playlist:1")
		if code != 0 || errOut != "" {
			t.Fatalf("memory query failed: code=%d err=%q", code, errOut)
		}
		if len(mem.lastQuery.Tags) != 2 || mem.lastQuery.Mode != v1.MatchAny || mem.lastQuery.PlaylistID == nil {
			t.Fatalf("unexpected query: %+v", mem.lastQuery)
		}
	})

	t.Run("memory feedback and feedbacks", func(t *testing.T) {
		code, _, errOut := runApp(t, reg, mem, "", "--json", "memory", "feedback", "netease:track:1", "--action", "reject", "--reason", "too loud")
		if code != 0 || errOut != "" {
			t.Fatalf("feedback failed: code=%d err=%q", code, errOut)
		}
		if mem.lastFeedback.Action != v1.FeedbackReject || mem.lastFeedback.Reason != "too loud" {
			t.Fatalf("unexpected feedback: %+v", mem.lastFeedback)
		}
		code, _, errOut = runApp(t, reg, mem, "", "--json", "memory", "feedbacks", "--action", "reject")
		if code != 0 || errOut != "" {
			t.Fatalf("feedbacks failed: code=%d err=%q", code, errOut)
		}
	})

	t.Run("memory command returns NOT_CONFIGURED when MemoryStore is nil", func(t *testing.T) {
		code, _, errOut := runApp(t, reg, nil, "", "--json", "memory", "tags")
		if code != 4 {
			t.Fatalf("code=%d, want 4 (err=%q)", code, errOut)
		}
		env := decodeEnvelope(t, errOut)
		if env.Error == nil || env.Error.Code != v1.NotConfiguredCode {
			t.Fatalf("expected NOT_CONFIGURED, got %+v", env.Error)
		}
	})
}

func TestTrackSearchFiltersAndUnsupportedRejection(t *testing.T) {
	t.Run("accepts full structured filters and sort when supported", func(t *testing.T) {
		p := &stubProvider{id: "netease", name: "Netease"}
		reg, _ := provider.NewRegistry(p)
		code, out, errOut := runApp(t, reg, nil, "",
			"--json", "platform", "track", "search",
			"--artist", "周杰伦",
			"--album", "叶惠美",
			"--time", "2003-07..2004-01",
			"--duration", "180..300",
			"--version", "studio",
			"--sort", "newest",
		)
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
		}
		if !p.searchCalled {
			t.Fatal("expected Search to be called")
		}
		if p.lastSearch.Artist != "周杰伦" || p.lastSearch.Album != "叶惠美" ||
			p.lastSearch.Time == nil || p.lastSearch.Time.From != "2003-07" || p.lastSearch.Time.To != "2004-01" ||
			p.lastSearch.Duration == nil || *p.lastSearch.Duration.MinSec != 180 || *p.lastSearch.Duration.MaxSec != 300 ||
			p.lastSearch.Version != v1.VersionStudio || p.lastSearch.Sort != v1.SortNewest {
			t.Fatalf("unexpected parsed query: %+v", p.lastSearch)
		}
	})

	t.Run("rejects search with no query, artist, or album", func(t *testing.T) {
		p := &stubProvider{id: "netease", name: "Netease"}
		reg, _ := provider.NewRegistry(p)
		code, _, errOut := runApp(t, reg, nil, "", "--json", "platform", "track", "search", "--time", "2024")
		if code != 2 {
			t.Fatalf("code=%d, want 2 (err=%q)", code, errOut)
		}
	})

	t.Run("rejects unsupported filter with UNSUPPORTED without calling provider", func(t *testing.T) {
		p := &stubProvider{
			id:   "qq",
			name: "QQ Music",
			searchCaps: &v1.SearchCapabilities{
				Filters: []v1.SearchFilter{v1.FilterArtist},
				Sorts:   []v1.TrackSort{v1.SortRelevance},
			},
		}
		reg, _ := provider.NewRegistry(p)
		code, _, errOut := runApp(t, reg, nil, "",
			"--json", "platform", "track", "search", "晴天", "--time", "2003-07")
		if code != 4 {
			t.Fatalf("code=%d, want 4 (err=%q)", code, errOut)
		}
		if p.searchCalled {
			t.Fatal("provider Search must not be called when filter is unsupported")
		}
		env := decodeEnvelope(t, errOut)
		if env.Error == nil || env.Error.Code != v1.UnsupportedCode {
			t.Fatalf("expected UNSUPPORTED, got %+v", env.Error)
		}
	})

	t.Run("rejects unsupported sort with UNSUPPORTED without calling provider", func(t *testing.T) {
		p := &stubProvider{
			id:   "spotify",
			name: "Spotify",
			searchCaps: &v1.SearchCapabilities{
				Filters: []v1.SearchFilter{v1.FilterArtist, v1.FilterAlbum, v1.FilterTime},
				Sorts:   []v1.TrackSort{v1.SortRelevance},
			},
		}
		reg, _ := provider.NewRegistry(p)
		code, _, errOut := runApp(t, reg, nil, "",
			"--json", "platform", "track", "search", "晴天", "--sort", "newest")
		if code != 4 {
			t.Fatalf("code=%d, want 4 (err=%q)", code, errOut)
		}
		if p.searchCalled {
			t.Fatal("provider Search must not be called when sort is unsupported")
		}
		env := decodeEnvelope(t, errOut)
		if env.Error == nil || env.Error.Code != v1.UnsupportedCode {
			t.Fatalf("expected UNSUPPORTED, got %+v", env.Error)
		}
	})
}

func TestGuidePerCommandHelpAndPlaylistDelete(t *testing.T) {
	t.Run("root guide text and json", func(t *testing.T) {
		code, out, errOut := runApp(t, nil, nil, "", "guide")
		if code != 0 || errOut != "" || !strings.Contains(out, "Music CLI") || !strings.Contains(out, "--yes") {
			t.Fatalf("guide text failed: code=%d out=%q err=%q", code, out, errOut)
		}
		code, out, errOut = runApp(t, nil, nil, "", "--json", "guide")
		if code != 0 || errOut != "" {
			t.Fatalf("guide json failed: code=%d err=%q", code, errOut)
		}
		env := decodeEnvelope(t, out)
		if !env.OK || env.Command != "guide" {
			t.Fatalf("unexpected guide envelope: %+v", env)
		}
	})

	t.Run("per-command and group help", func(t *testing.T) {
		cases := []struct {
			args     []string
			contains string
		}{
			{[]string{"platform", "--help"}, "platform auth"},
			{[]string{"platform", "track", "search", "--help"}, "--duration"},
			{[]string{"platform", "playlist", "delete", "--help"}, "--yes"},
			{[]string{"memory", "tag", "--help"}, "--stdin"},
		}
		for _, tc := range cases {
			code, out, errOut := runApp(t, nil, nil, "", tc.args...)
			if code != 0 || errOut != "" || !strings.Contains(out, tc.contains) {
				t.Fatalf("help %v failed: code=%d out=%q err=%q", tc.args, code, out, errOut)
			}
		}
	})

	t.Run("playlist delete requires --yes unless --dry-run", func(t *testing.T) {
		p := &stubProvider{id: "netease", name: "Netease"}
		reg, _ := provider.NewRegistry(p)

		// Without --yes and without --dry-run: rejected with exit code 2
		code, _, errOut := runApp(t, reg, nil, "", "--json", "platform", "playlist", "delete", "netease:playlist:99")
		if code != 2 {
			t.Fatalf("expected exit 2 without --yes, got %d (err=%q)", code, errOut)
		}
		if len(p.writtenIDs) != 0 {
			t.Fatalf("must not delete without --yes, got %v", p.writtenIDs)
		}

		// With --dry-run: allowed without --yes and does not write
		code, out, errOut := runApp(t, reg, nil, "", "--json", "platform", "playlist", "delete", "netease:playlist:99", "--dry-run")
		if code != 0 || errOut != "" || len(p.writtenIDs) != 0 {
			t.Fatalf("dry-run delete failed: code=%d out=%q err=%q written=%v", code, out, errOut, p.writtenIDs)
		}

		// With --yes: executes deletion
		code, out, errOut = runApp(t, reg, nil, "", "--json", "platform", "playlist", "delete", "netease:playlist:99", "--yes")
		if code != 0 || errOut != "" || len(p.writtenIDs) != 1 || p.writtenIDs[0] != "netease:playlist:99" {
			t.Fatalf("confirmed delete failed: code=%d out=%q err=%q written=%v", code, out, errOut, p.writtenIDs)
		}
	})
}

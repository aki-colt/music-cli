package memory

import (
	"context"
	"path/filepath"
	"testing"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func TestStoreSyncTagQueryAndFeedback(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "memory.db")
	store, err := Open(ctx, "sqlite", dbPath)
	if err != nil {
		t.Fatalf("Open sqlite failed: %v", err)
	}
	defer store.Close()

	dur1 := int64(250000)
	rel1 := "2015-05-26"
	plID := v1.ID("netease:playlist:100")

	// 1. Sync 3 tracks
	syncRes, err := store.SyncPlaylist(ctx, "netease", plID, []v1.Track{
		{ID: "netease:track:1", Title: "Song One", Artists: []v1.NameRef{{Name: "Artist A"}}, DurationMS: &dur1, ReleaseDate: &rel1},
		{ID: "netease:track:2", Title: "Song Two", Artists: []v1.NameRef{{Name: "Artist B"}}},
		{ID: "netease:track:3", Title: "Song Three", Artists: []v1.NameRef{{Name: "Artist C"}}},
	})
	if err != nil || syncRes.Synced != 3 {
		t.Fatalf("SyncPlaylist(3) failed: %+v %v", syncRes, err)
	}

	// 2. All 3 tracks should appear in --untagged query
	untagged, err := store.QueryTracks(ctx, v1.MemoryQuery{PlaylistID: &plID, Untagged: true}, v1.PageRequest{Limit: 10})
	if err != nil || len(untagged.Items) != 3 {
		t.Fatalf("QueryTracks(untagged) = %d, err=%v, want 3", len(untagged.Items), err)
	}

	// 3. Apply tags (idempotent add + remove)
	tagRes, err := store.ApplyTags(ctx, []v1.MemoryTagOp{
		{TrackID: "netease:track:1", Add: []string{"scene:coding", "mood:chill", "genre:post-punk"}},
		{TrackID: "netease:track:2", Add: []string{"scene:coding", "genre:soviet-rock"}},
	})
	if err != nil || len(tagRes) != 2 || len(tagRes[0].Tags) != 3 {
		t.Fatalf("ApplyTags failed: %+v %v", tagRes, err)
	}
	// Remove one tag and re-add existing tag to verify idempotency
	tagRes, err = store.ApplyTags(ctx, []v1.MemoryTagOp{
		{TrackID: "netease:track:1", Add: []string{"scene:coding"}, Remove: []string{"mood:chill"}},
	})
	if err != nil || len(tagRes[0].Tags) != 2 {
		t.Fatalf("ApplyTags remove failed: %+v %v", tagRes, err)
	}

	// 4. ListTags with namespace filter
	sceneTags, err := store.ListTags(ctx, "scene", v1.PageRequest{Limit: 10})
	if err != nil || len(sceneTags.Items) != 1 || sceneTags.Items[0].Tag != "scene:coding" || sceneTags.Items[0].Count != 2 {
		t.Fatalf("ListTags(scene) failed: %+v %v", sceneTags, err)
	}

	// 5. QueryTracks with all / any / untagged
	allMatch, err := store.QueryTracks(ctx, v1.MemoryQuery{
		Tags:       []v1.MemoryTag{{Namespace: "scene", Value: "coding"}, {Namespace: "genre", Value: "post-punk"}},
		Mode:       v1.MatchAll,
		PlaylistID: &plID,
	}, v1.PageRequest{Limit: 10})
	if err != nil || len(allMatch.Items) != 1 || allMatch.Items[0].Track.ID != "netease:track:1" {
		t.Fatalf("QueryTracks(all) failed: %+v %v", allMatch, err)
	}

	anyMatch, err := store.QueryTracks(ctx, v1.MemoryQuery{
		Tags: []v1.MemoryTag{{Namespace: "genre", Value: "post-punk"}, {Namespace: "genre", Value: "soviet-rock"}},
		Mode: v1.MatchAny,
	}, v1.PageRequest{Limit: 1})
	if err != nil || len(anyMatch.Items) != 1 || anyMatch.NextCursor == nil {
		t.Fatalf("QueryTracks(any, limit=1) failed: %+v %v", anyMatch, err)
	}

	untaggedAfter, err := store.QueryTracks(ctx, v1.MemoryQuery{PlaylistID: &plID, Untagged: true}, v1.PageRequest{Limit: 10})
	if err != nil || len(untaggedAfter.Items) != 1 || untaggedAfter.Items[0].Track.ID != "netease:track:3" {
		t.Fatalf("QueryTracks(untagged after) failed: %+v %v", untaggedAfter, err)
	}

	// 6. Re-sync playlist with 2 tracks removes stale playlist membership
	syncRes2, err := store.SyncPlaylist(ctx, "netease", plID, []v1.Track{
		{ID: "netease:track:1", Title: "Song One Updated", Artists: []v1.NameRef{{Name: "Artist A"}}},
		{ID: "netease:track:2", Title: "Song Two", Artists: []v1.NameRef{{Name: "Artist B"}}},
	})
	if err != nil || syncRes2.Synced != 2 {
		t.Fatalf("re-sync failed: %+v %v", syncRes2, err)
	}
	untaggedRe, err := store.QueryTracks(ctx, v1.MemoryQuery{PlaylistID: &plID, Untagged: true}, v1.PageRequest{Limit: 10})
	if err != nil || len(untaggedRe.Items) != 0 {
		t.Fatalf("expected 0 untagged after track 3 removed from playlist, got %+v %v", untaggedRe, err)
	}

	// 7. Feedback record & list
	fb, err := store.RecordFeedback(ctx, "netease:track:2", v1.FeedbackAccept, "great soviet rock energy")
	if err != nil || fb.Action != v1.FeedbackAccept {
		t.Fatalf("RecordFeedback failed: %+v %v", fb, err)
	}
	if _, err := store.RecordFeedback(ctx, "netease:track:3", v1.FeedbackReject, "too slow"); err != nil {
		t.Fatalf("RecordFeedback reject failed: %v", err)
	}
	rejected, err := store.ListFeedbacks(ctx, v1.FeedbackReject, v1.PageRequest{Limit: 10})
	if err != nil || len(rejected.Items) != 1 || rejected.Items[0].TrackID != "netease:track:3" {
		t.Fatalf("ListFeedbacks(reject) failed: %+v %v", rejected, err)
	}
}

func TestOpenRejectsUnknownDriver(t *testing.T) {
	if _, err := Open(context.Background(), "oracle", "dsn"); err == nil {
		t.Fatal("expected unsupported driver error")
	}
}

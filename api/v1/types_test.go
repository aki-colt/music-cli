package v1

import (
	"encoding/json"
	"testing"
)

func TestExactNamespacedIDs(t *testing.T) {
	provider, native, err := ParseID("netease:track:Mix_A.2", TrackKind)
	if err != nil || provider != "netease" || native != "Mix_A.2" {
		t.Fatalf("namespace or native value changed: %q %q %v", provider, native, err)
	}
	if p, n, err := ParseID("netease:playlist:12345", PlaylistKind); err != nil || p != "netease" || n != "12345" {
		t.Fatalf("playlist ID parse failed: %q %q %v", p, n, err)
	}
	if p, n, err := ParseID("qq:category:folk-ballad", CategoryKind); err != nil || p != "qq" || n != "folk-ballad" {
		t.Fatalf("category ID parse failed: %q %q %v", p, n, err)
	}
	for _, input := range []string{"Mix A", "netease:category:34", "netease:collection:12", "a:track:x/y", "EX:track:34", "a:track:x:1"} {
		if _, _, err := ParseID(input, TrackKind); err == nil {
			t.Errorf("accepted invalid track ID %q", input)
		}
	}
}

func TestAvailableEmptyIsNotUnsupported(t *testing.T) {
	cases := []struct {
		status Status
		want   string
	}{
		{Available, `{"status":"available","items":[]}`},
		{Unsupported, `{"status":"unsupported","items":null}`},
		{RequiresAuth, `{"status":"requires_auth","items":null}`},
	}
	for _, item := range cases {
		out, err := json.Marshal(NewLookup[Category](item.status))
		if err != nil || string(out) != item.want {
			t.Fatalf("%s %v, want %s", out, err, item.want)
		}
	}
}

func TestPaginationUsesEmptyArrayAndOpaqueCursor(t *testing.T) {
	token := "opaque"
	out, err := json.Marshal(NewPage[Track](nil, &token))
	if err != nil || string(out) != `{"items":[],"next_cursor":"opaque"}` {
		t.Fatalf("%s %v", out, err)
	}
}

func TestParseMemoryTagNormalizesAndValidates(t *testing.T) {
	tag, err := ParseMemoryTag("Scene:Late-Night_Coding")
	if err != nil {
		t.Fatalf("expected valid memory tag, got %v", err)
	}
	if tag.Namespace != "scene" || tag.Value != "late-night_coding" || tag.String() != "scene:late-night_coding" {
		t.Fatalf("unexpected normalized tag: %+v", tag)
	}
	for _, invalid := range []string{"", "chill", ":chill", "mood:", "a:b:c", "mood:bad space", "123:ok"} {
		if _, err := ParseMemoryTag(invalid); err == nil {
			t.Errorf("accepted invalid memory tag %q", invalid)
		}
	}
}

func TestBatchWriteResultSummarizesItems(t *testing.T) {
	id1 := ID("netease:track:1")
	id2 := ID("netease:track:2")
	res := NewBatchWriteResult([]WriteResult{
		{Changed: true, TrackID: &id1},
		{Changed: false, TrackID: &id2},
	})
	if res.Summary.Total != 2 || res.Summary.Changed != 1 || res.Summary.Unchanged != 1 || res.Summary.Failed != 0 {
		t.Fatalf("unexpected summary: %+v", res.Summary)
	}
	out, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if string(out) == "" {
		t.Fatalf("empty json output")
	}
}

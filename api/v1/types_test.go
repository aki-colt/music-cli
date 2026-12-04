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

func TestParseTimeRange(t *testing.T) {
	valid := []struct {
		input string
		from  string
		to    string
	}{
		{"2024", "2024", "2024"},
		{"2024-05", "2024-05", "2024-05"},
		{"2024-05-12", "2024-05-12", "2024-05-12"},
		{"2020-01..2024-06-30", "2020-01", "2024-06-30"},
		{"2020..", "2020", ""},
		{"..2019-12-31", "", "2019-12-31"},
	}
	for _, tc := range valid {
		tr, err := ParseTimeRange(tc.input)
		if err != nil {
			t.Fatalf("ParseTimeRange(%q) failed: %v", tc.input, err)
		}
		if tr.From != tc.from || tr.To != tc.to {
			t.Errorf("ParseTimeRange(%q) = %+v, want from=%q to=%q", tc.input, tr, tc.from, tc.to)
		}
	}

	invalid := []string{"", "..", "2024-13", "2024-02-30", "2025..2020", "2020-01..2019-12", "2020..2021..2022", "abc"}
	for _, input := range invalid {
		if _, err := ParseTimeRange(input); err == nil {
			t.Errorf("ParseTimeRange(%q) unexpectedly succeeded", input)
		}
	}
}

func TestParseDurationRange(t *testing.T) {
	valid := []struct {
		input string
		min   *int
		max   *int
	}{
		{"180", intPtr(180), intPtr(180)},
		{"120..300", intPtr(120), intPtr(300)},
		{"180..", intPtr(180), nil},
		{"..240", nil, intPtr(240)},
	}
	for _, tc := range valid {
		dr, err := ParseDurationRange(tc.input)
		if err != nil {
			t.Fatalf("ParseDurationRange(%q) failed: %v", tc.input, err)
		}
		if !equalIntPtr(dr.MinSec, tc.min) || !equalIntPtr(dr.MaxSec, tc.max) {
			t.Errorf("ParseDurationRange(%q) = %+v, want min=%v max=%v", tc.input, dr, tc.min, tc.max)
		}
	}

	invalid := []string{"", "..", "-10", "0", "300..120", "10..20..30", "abc"}
	for _, input := range invalid {
		if _, err := ParseDurationRange(input); err == nil {
			t.Errorf("ParseDurationRange(%q) unexpectedly succeeded", input)
		}
	}
}

func intPtr(v int) *int { return &v }

func equalIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

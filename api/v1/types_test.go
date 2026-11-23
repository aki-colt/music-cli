package v1

import (
	"encoding/json"
	"testing"
)

func TestExactNamespacedIDs(t *testing.T) {
	provider, native, err := ParseID("example:track:Mix_A.2", TrackKind)
	if err != nil || provider != "example" || native != "Mix_A.2" {
		t.Fatalf("namespace or native value changed: %q %q %v", provider, native, err)
	}
	for _, input := range []string{"Mix A", "example:tag:34", "a:track:x/y", "EX:track:34", "a:track:x:1"} {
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
		out, err := json.Marshal(NewLookup[Tag](item.status))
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

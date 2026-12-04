package netease

import (
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestEncryptWeAPIProducesValidParamsAndEncSecKey(t *testing.T) {
	form, err := encryptWeAPI(map[string]any{"s": "晴天", "type": 1, "limit": 10})
	if err != nil {
		t.Fatalf("encryptWeAPI failed: %v", err)
	}
	params := form.Get("params")
	encSecKey := form.Get("encSecKey")
	if params == "" || encSecKey == "" {
		t.Fatalf("expected non-empty params and encSecKey, got params=%q encSecKey=%q", params, encSecKey)
	}
	if _, err := base64.StdEncoding.DecodeString(params); err != nil {
		t.Fatalf("params is not valid base64: %v", err)
	}
	if len(encSecKey) != 256 {
		t.Fatalf("encSecKey hex length = %d, want 256", len(encSecKey))
	}
	if _, err := hex.DecodeString(encSecKey); err != nil {
		t.Fatalf("encSecKey is not valid hex: %v", err)
	}
}

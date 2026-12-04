// Package session persists provider session tokens/cookies locally with 0600 permissions.
package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const EnvPath = "MUSIC_CLI_SESSIONS_FILE"

// DefaultPath returns the local session file path.
func DefaultPath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv(EnvPath)); custom != "" {
		return custom, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "music-cli", "sessions.json"), nil
}

// Load returns the stored session string for providerID, or empty string if absent.
func Load(providerID string) (string, error) {
	path, err := DefaultPath()
	if err != nil {
		return "", err
	}
	data, err := readMap(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(data[providerID]), nil
}

// Save stores the session string for providerID with 0600 permissions.
func Save(providerID, value string) error {
	path, err := DefaultPath()
	if err != nil {
		return err
	}
	data, err := readMap(path)
	if err != nil {
		return err
	}
	data[providerID] = strings.TrimSpace(value)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func readMap(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	out := map[string]string{}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// Verified Spotify Web Player Pathfinder persisted query hashes.
const (
	opProfileAttributes     = "profileAttributes"
	hashProfileAttributes   = "53bcb064f6cd18c23f752bc324a791194d20df612d8e1239c735144ab0399ced"
	opSearchDesktop         = "searchDesktop"
	hashSearchDesktop       = "fcad5a3e0d5af727fb76966f06971c19cfa2275e6ff7671196753e008611873c"
	opGetTrack              = "getTrack"
	hashGetTrack            = "e7b1bf4e95cb3d733d48b442f93006e9712fd504e8b88d7a82e6e3bac9306a6b"
	opLibraryV3             = "libraryV3"
	hashLibraryV3           = "83c39c86ce0bd2f045ba068154ef1bf7a75483951fa1c7f1bf28a77b9540f38c"
	opFetchPlaylistContents = "fetchPlaylistContents"
	hashFetchPlaylist       = "9d10e82a075b6d371a5a8161fc8b1b802ca55971d52bb79d127a0251a432c57e"
	opFetchLibraryTracks    = "fetchLibraryTracks"
	hashFetchLibraryTracks  = "087278b20b743578a6262c2b0b4bcd20d879c503cc359a2285baf083ef944240"
	opAddToPlaylist         = "addToPlaylist"
	opRemoveFromPlaylist    = "removeFromPlaylist"
	hashMutatePlaylist      = "b907ad6b088d5bf7680fa81198996d58398c2d55dfcdf59fcc959e0be98a418a"
	opAddToLibrary          = "addToLibrary"
	opRemoveFromLibrary     = "removeFromLibrary"
	hashMutateLibrary       = "896ebcb47815681340860d121cb5d494e157e2a78d3950385cd54e0393c67148"
)

type spErrorEnvelope struct {
	Error *struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
	} `json:"error"`
}

func (p *Provider) requireSession() error {
	if !p.hasSession() {
		return &v1.Error{
			Code:    v1.AuthRequiredCode,
			Message: "spotify sp_dc cookie required; set MUSIC_CLI_SPOTIFY_COOKIE or run platform auth begin",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return nil
}

// doPathfinder executes a Spotify Web Player Pathfinder GraphQL persisted query.
func (p *Provider) doPathfinder(ctx context.Context, requireUser bool, opName, sha256Hash string, variables map[string]any, out any) error {
	if variables == nil {
		variables = map[string]any{}
	}
	payload, err := json.Marshal(map[string]any{
		"operationName": opName,
		"variables":     variables,
		"extensions": map[string]any{
			"persistedQuery": map[string]any{
				"version":    1,
				"sha256Hash": sha256Hash,
			},
		},
	})
	if err != nil {
		return &v1.Error{
			Code:    v1.InternalCode,
			Message: fmt.Sprintf("failed to encode spotify pathfinder request: %v", err),
			Details: map[string]any{"provider": ProviderID, "op": opName},
		}
	}

	endpoint := strings.TrimRight(p.partnerBaseURL, "/") + "/pathfinder/v2/query"
	for attempt := 0; attempt < 2; attempt++ {
		auth, err := p.ensureWebPlayerAuth(ctx, requireUser)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID, "op": opName}}
		}
		p.setWebPlayerAuthHeaders(req, auth)
		req.Header.Set("Content-Type", "application/json;charset=UTF-8")

		resp, err := p.httpClient.Do(req)
		if err != nil {
			return &v1.Error{
				Code:    v1.UpstreamCode,
				Message: fmt.Sprintf("spotify pathfinder %s failed: %v", opName, err),
				Details: map[string]any{"provider": ProviderID, "op": opName},
			}
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: "failed to read spotify pathfinder response", Details: map[string]any{"provider": ProviderID, "op": opName}}
		}

		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && attempt == 0 {
			p.invalidateWebPlayerAuth()
			continue
		}
		if resp.StatusCode >= 400 {
			return mapHTTPError(resp, body, "/pathfinder/v2/query:"+opName)
		}

		var env struct {
			Data   json.RawMessage `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: "could not decode spotify pathfinder response", Details: map[string]any{"provider": ProviderID, "op": opName}}
		}
		if len(env.Errors) > 0 && len(bytes.TrimSpace(env.Data)) == 0 {
			return &v1.Error{Code: v1.UpstreamCode, Message: env.Errors[0].Message, Details: map[string]any{"provider": ProviderID, "op": opName}}
		}
		if out != nil && len(bytes.TrimSpace(env.Data)) > 0 {
			if err := json.Unmarshal(env.Data, out); err != nil {
				return &v1.Error{Code: v1.UpstreamCode, Message: "could not decode spotify pathfinder data", Details: map[string]any{"provider": ProviderID, "op": opName}}
			}
		}
		return nil
	}
	return &v1.Error{Code: v1.AuthRequiredCode, Message: "spotify session unauthorized", Details: map[string]any{"provider": ProviderID, "op": opName}}
}

// doSpclient invokes Spotify's spclient JSON endpoints (e.g. playlist/v2).
func (p *Provider) doSpclient(ctx context.Context, method, path string, payload any, out any) error {
	var encoded []byte
	if payload != nil {
		var err error
		encoded, err = json.Marshal(payload)
		if err != nil {
			return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID, "path": path}}
		}
	}

	endpoint := strings.TrimRight(p.spclientBaseURL, "/") + path
	for attempt := 0; attempt < 2; attempt++ {
		auth, err := p.ensureWebPlayerAuth(ctx, true)
		if err != nil {
			return err
		}
		var bodyReader io.Reader
		if encoded != nil {
			bodyReader = bytes.NewReader(encoded)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			return &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID, "path": path}}
		}
		p.setWebPlayerAuthHeaders(req, auth)
		if encoded != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := p.httpClient.Do(req)
		if err != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("spotify spclient request failed: %v", err), Details: map[string]any{"provider": ProviderID, "path": path}}
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return &v1.Error{Code: v1.UpstreamCode, Message: "failed to read spotify spclient response", Details: map[string]any{"provider": ProviderID, "path": path}}
		}

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			p.invalidateWebPlayerAuth()
			continue
		}
		if resp.StatusCode >= 400 {
			return mapHTTPError(resp, body, path)
		}
		if out != nil && resp.StatusCode != http.StatusNoContent && len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, out); err != nil {
				return &v1.Error{Code: v1.UpstreamCode, Message: "could not decode spotify spclient payload", Details: map[string]any{"provider": ProviderID, "path": path}}
			}
		}
		return nil
	}
	return &v1.Error{Code: v1.AuthRequiredCode, Message: "spotify session unauthorized", Details: map[string]any{"provider": ProviderID, "path": path}}
}

func mapHTTPError(resp *http.Response, body []byte, path string) error {
	var env spErrorEnvelope
	_ = json.Unmarshal(body, &env)

	msg := ""
	if env.Error != nil {
		msg = strings.TrimSpace(env.Error.Message)
	}
	if msg == "" {
		msg = fmt.Sprintf("spotify returned HTTP %d", resp.StatusCode)
	}

	details := map[string]any{
		"provider":    ProviderID,
		"path":        path,
		"http_status": resp.StatusCode,
	}

	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
			details["retry_after"] = retryAfter
		}
		return &v1.Error{Code: v1.RateLimitedCode, Message: msg, Details: details}
	case http.StatusUnauthorized, http.StatusForbidden:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: msg, Details: details}
	case http.StatusNotFound:
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	default:
		return &v1.Error{Code: v1.UpstreamCode, Message: msg, Details: details}
	}
}

func parseSpotifyID(id v1.ID, want v1.Kind) (string, error) {
	prov, native, err := v1.ParseID(string(id), want)
	if err != nil {
		return "", &v1.Error{Code: v1.InvalidIDCode, Message: err.Error(), Details: map[string]any{"id": id}}
	}
	if prov != ProviderID {
		return "", &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: fmt.Sprintf("expected provider %q in ID %q", ProviderID, id),
			Details: map[string]any{"id": id, "provider": prov},
		}
	}
	return native, nil
}

func parseOffsetCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, &v1.Error{Code: v1.InvalidCursorCode, Message: "invalid pagination cursor", Details: map[string]any{"cursor": cursor}}
	}
	return n, nil
}

func clampLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

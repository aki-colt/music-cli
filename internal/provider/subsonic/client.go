package subsonic

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type subsonicEnvelope struct {
	SubsonicResponse json.RawMessage `json:"subsonic-response"`
}

type subsonicBaseResponse struct {
	Status        string         `json:"status"`
	Version       string         `json:"version"`
	Type          string         `json:"type,omitempty"`
	ServerVersion string         `json:"serverVersion,omitempty"`
	OpenSubsonic  bool           `json:"openSubsonic,omitempty"`
	Error         *subsonicError `json:"error,omitempty"`
}

type subsonicError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type subsonicSong struct {
	ID        string `json:"id"`
	Parent    string `json:"parent,omitempty"`
	Title     string `json:"title"`
	Album     string `json:"album,omitempty"`
	AlbumID   string `json:"albumId,omitempty"`
	Artist    string `json:"artist,omitempty"`
	ArtistID  string `json:"artistId,omitempty"`
	Genre     string `json:"genre,omitempty"`
	Year      int    `json:"year,omitempty"`
	Duration  int64  `json:"duration,omitempty"` // seconds
	Track     int    `json:"track,omitempty"`
	Starred   string `json:"starred,omitempty"`
	Created   string `json:"created,omitempty"`
	Played    string `json:"played,omitempty"`
	PlayCount int    `json:"playCount,omitempty"`
	Artists   []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artists,omitempty"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres,omitempty"`
}

func (s subsonicSong) toTrack() v1.Track {
	artists := make([]v1.NameRef, 0, max(len(s.Artists), 1))
	if len(s.Artists) > 0 {
		for _, a := range s.Artists {
			if strings.TrimSpace(a.Name) == "" {
				continue
			}
			var aid *v1.ID
			if a.ID != "" {
				id := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, a.ID))
				aid = &id
			}
			artists = append(artists, v1.NameRef{ID: aid, Name: a.Name})
		}
	} else if strings.TrimSpace(s.Artist) != "" {
		var aid *v1.ID
		if s.ArtistID != "" {
			id := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, s.ArtistID))
			aid = &id
		}
		artists = append(artists, v1.NameRef{ID: aid, Name: s.Artist})
	}

	var album *v1.NameRef
	if strings.TrimSpace(s.Album) != "" || s.AlbumID != "" {
		var alid *v1.ID
		if s.AlbumID != "" {
			id := v1.ID(fmt.Sprintf("%s:album:%s", ProviderID, s.AlbumID))
			alid = &id
		}
		album = &v1.NameRef{ID: alid, Name: s.Album}
	}

	var durationMS *int64
	if s.Duration > 0 {
		ms := s.Duration * 1000
		durationMS = &ms
	}

	var releaseDate *string
	if s.Year > 0 {
		yr := fmt.Sprintf("%04d", s.Year)
		releaseDate = &yr
	}

	return v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, s.ID)),
		Title:       s.Title,
		Artists:     artists,
		Album:       album,
		DurationMS:  durationMS,
		ReleaseDate: releaseDate,
	}
}

func (s subsonicSong) genreNames() []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(raw string) {
		g := strings.TrimSpace(raw)
		if g == "" {
			return
		}
		if _, dup := seen[g]; dup {
			return
		}
		seen[g] = struct{}{}
		out = append(out, g)
	}
	for _, g := range s.Genres {
		add(g.Name)
	}
	add(s.Genre)
	return out
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func (p *Provider) requireConfig() (baseURL, user, password string, err error) {
	baseURL, user, password = p.getConfig()
	if baseURL == "" || user == "" || password == "" {
		return "", "", "", &v1.Error{
			Code:    v1.NotConfiguredCode,
			Message: "subsonic server URL, username, and password must be configured",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return baseURL, user, password, nil
}

// generateAuthToken creates a random salt and computes token = md5(password + salt)
// per the Subsonic REST API v1.13+ token authentication specification.
func generateAuthToken(password string) (token, salt string, err error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	salt = hex.EncodeToString(buf)
	sum := md5.Sum([]byte(password + salt))
	token = hex.EncodeToString(sum[:])
	return token, salt, nil
}

// call invokes a Subsonic REST endpoint (e.g. "search3" -> "/rest/search3.view")
// using the provider's configured server URL and credentials.
func (p *Provider) call(ctx context.Context, endpoint string, params url.Values, out any) error {
	baseURL, user, password, err := p.requireConfig()
	if err != nil {
		return err
	}
	return p.callWithConfig(ctx, baseURL, user, password, endpoint, params, out)
}

// callWithConfig invokes a Subsonic REST endpoint with explicit server credentials.
func (p *Provider) callWithConfig(ctx context.Context, baseURL, user, password, endpoint string, params url.Values, out any) error {
	token, salt, err := generateAuthToken(password)
	if err != nil {
		return &v1.Error{
			Code:    v1.InternalCode,
			Message: fmt.Sprintf("failed to generate subsonic auth salt: %v", err),
			Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
		}
	}

	q := url.Values{}
	for k, vals := range params {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	q.Set("u", user)
	q.Set("t", token)
	q.Set("s", salt)
	q.Set("v", apiVersion)
	q.Set("c", clientName)
	q.Set("f", "json")

	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	reqURL := fmt.Sprintf("%s/rest/%s.view?%s", cleanBase, endpoint, q.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return &v1.Error{
			Code:    v1.InternalCode,
			Message: err.Error(),
			Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
		}
	}
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: fmt.Sprintf("subsonic request failed: %v", err),
			Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "failed to read subsonic response",
			Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
		}
	}

	var env subsonicEnvelope
	if len(body) > 0 {
		_ = json.Unmarshal(body, &env)
	}

	var base subsonicBaseResponse
	if len(env.SubsonicResponse) > 0 {
		_ = json.Unmarshal(env.SubsonicResponse, &base)
	}

	if resp.StatusCode >= 400 {
		if base.Error != nil {
			return mapSubsonicError(base.Error, resp.StatusCode, endpoint)
		}
		return mapHTTPStatusError(resp.StatusCode, endpoint)
	}

	if len(env.SubsonicResponse) == 0 {
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "subsonic response missing subsonic-response envelope",
			Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
		}
	}

	if base.Status != "ok" {
		if base.Error != nil {
			return mapSubsonicError(base.Error, resp.StatusCode, endpoint)
		}
		return &v1.Error{
			Code:    v1.UpstreamCode,
			Message: fmt.Sprintf("subsonic returned status %q", base.Status),
			Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
		}
	}

	if out != nil {
		if err := json.Unmarshal(env.SubsonicResponse, out); err != nil {
			return &v1.Error{
				Code:    v1.UpstreamCode,
				Message: "could not decode subsonic payload",
				Details: map[string]any{"provider": ProviderID, "endpoint": endpoint},
			}
		}
	}
	return nil
}

func mapHTTPStatusError(status int, endpoint string) error {
	details := map[string]any{
		"provider":    ProviderID,
		"endpoint":    endpoint,
		"http_status": status,
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: "subsonic authentication failed", Details: details}
	case http.StatusNotFound:
		return &v1.Error{Code: v1.NotFoundCode, Message: "subsonic resource not found", Details: details}
	case http.StatusTooManyRequests:
		return &v1.Error{Code: v1.RateLimitedCode, Message: "subsonic rate limited the request", Details: details}
	default:
		return &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("subsonic returned HTTP %d", status), Details: details}
	}
}

func mapSubsonicError(apiErr *subsonicError, httpStatus int, endpoint string) error {
	msg := strings.TrimSpace(apiErr.Message)
	if msg == "" {
		msg = fmt.Sprintf("subsonic API error %d", apiErr.Code)
	}
	details := map[string]any{
		"provider":      ProviderID,
		"endpoint":      endpoint,
		"http_status":   httpStatus,
		"upstream_code": apiErr.Code,
	}
	switch apiErr.Code {
	case 40, 41, 50:
		return &v1.Error{Code: v1.AuthRequiredCode, Message: msg, Details: details}
	case 70:
		return &v1.Error{Code: v1.NotFoundCode, Message: msg, Details: details}
	case 10:
		return &v1.Error{Code: v1.InvalidArgumentCode, Message: msg, Details: details}
	default:
		return &v1.Error{Code: v1.UpstreamCode, Message: msg, Details: details}
	}
}

func parseNativeID(id v1.ID, want v1.Kind) (string, error) {
	prov, native, err := v1.ParseID(string(id), want)
	if err != nil {
		return "", &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: err.Error(),
			Details: map[string]any{"provider": ProviderID, "id": string(id)},
		}
	}
	if prov != ProviderID {
		return "", &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: fmt.Sprintf("expected provider %q, got %q", ProviderID, prov),
			Details: map[string]any{"provider": ProviderID, "id": string(id)},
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
		return 0, &v1.Error{
			Code:    v1.InvalidCursorCode,
			Message: "invalid pagination cursor",
			Details: map[string]any{"cursor": cursor},
		}
	}
	return n, nil
}

func slicePage[T any](items []T, offset, limit int) v1.Page[T] {
	if limit <= 0 {
		limit = 20
	}
	if offset >= len(items) {
		return v1.NewPage[T](nil, nil)
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	var next *string
	if end < len(items) {
		token := strconv.Itoa(end)
		next = &token
	}
	return v1.NewPage(items[offset:end], next)
}

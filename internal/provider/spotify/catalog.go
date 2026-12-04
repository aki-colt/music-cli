package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type spArtist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type spAlbum struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ReleaseDate string `json:"release_date"`
}

type spTrack struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	DurationMS int64      `json:"duration_ms"`
	Artists    []spArtist `json:"artists"`
	Album      *spAlbum   `json:"album"`
	IsLocal    bool       `json:"is_local"`
}

func (t spTrack) toTrack() v1.Track {
	artists := make([]v1.NameRef, 0, len(t.Artists))
	for _, a := range t.Artists {
		var refID *v1.ID
		if a.ID != "" {
			id := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, a.ID))
			refID = &id
		}
		artists = append(artists, v1.NameRef{ID: refID, Name: a.Name})
	}

	var album *v1.NameRef
	var releaseDate *string
	if t.Album != nil {
		if t.Album.Name != "" {
			var aid *v1.ID
			if t.Album.ID != "" {
				id := v1.ID(fmt.Sprintf("%s:album:%s", ProviderID, t.Album.ID))
				aid = &id
			}
			album = &v1.NameRef{ID: aid, Name: t.Album.Name}
		}
		if d := strings.TrimSpace(t.Album.ReleaseDate); d != "" {
			releaseDate = &d
		}
	}

	var dur *int64
	if t.DurationMS > 0 {
		ms := t.DurationMS
		dur = &ms
	}

	return v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, t.ID)),
		Title:       t.Name,
		Artists:     artists,
		Album:       album,
		DurationMS:  dur,
		ReleaseDate: releaseDate,
	}
}

type pathfinderSearchResponse struct {
	Data struct {
		SearchV2 struct {
			TracksV2 pathfinderTrackConn `json:"tracksV2"`
			Tracks   pathfinderTrackConn `json:"tracks"`
		} `json:"searchV2"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type pathfinderTrackConn struct {
	TotalCount int `json:"totalCount"`
	Items      []struct {
		Item   *struct{ Data pathfinderTrack `json:"data"` } `json:"item"`
		ItemV2 *struct{ Data pathfinderTrack `json:"data"` } `json:"itemV2"`
		Data   *pathfinderTrack                              `json:"data"`
	} `json:"items"`
}

type pathfinderTrack struct {
	URI      string `json:"uri"`
	Name     string `json:"name"`
	Duration struct {
		TotalMilliseconds int64 `json:"totalMilliseconds"`
	} `json:"duration"`
	Artists struct {
		Items []struct {
			URI     string `json:"uri"`
			Profile struct {
				Name string `json:"name"`
			} `json:"profile"`
		} `json:"items"`
	} `json:"artists"`
	AlbumOfTrack struct {
		URI  string `json:"uri"`
		Name string `json:"name"`
	} `json:"albumOfTrack"`
}

func (t pathfinderTrack) toTrack() (v1.Track, bool) {
	nativeID := uriLastSegment(t.URI)
	if nativeID == "" || strings.TrimSpace(t.Name) == "" {
		return v1.Track{}, false
	}
	artists := make([]v1.NameRef, 0, len(t.Artists.Items))
	for _, a := range t.Artists.Items {
		name := strings.TrimSpace(a.Profile.Name)
		if name == "" {
			continue
		}
		var aid *v1.ID
		if raw := uriLastSegment(a.URI); raw != "" {
			id := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, raw))
			aid = &id
		}
		artists = append(artists, v1.NameRef{ID: aid, Name: name})
	}
	var album *v1.NameRef
	if strings.TrimSpace(t.AlbumOfTrack.Name) != "" {
		var alID *v1.ID
		if raw := uriLastSegment(t.AlbumOfTrack.URI); raw != "" {
			id := v1.ID(fmt.Sprintf("%s:album:%s", ProviderID, raw))
			alID = &id
		}
		album = &v1.NameRef{ID: alID, Name: strings.TrimSpace(t.AlbumOfTrack.Name)}
	}
	var dur *int64
	if t.Duration.TotalMilliseconds > 0 {
		ms := t.Duration.TotalMilliseconds
		dur = &ms
	}
	return v1.Track{
		ID:         v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, nativeID)),
		Title:      strings.TrimSpace(t.Name),
		Artists:    artists,
		Album:      album,
		DurationMS: dur,
	}, true
}

func uriLastSegment(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	if idx := strings.LastIndex(uri, ":"); idx >= 0 && idx+1 < len(uri) {
		return uri[idx+1:]
	}
	return uri
}

// Search queries Spotify's Web Player Pathfinder GraphQL endpoint,
// working both anonymously and with an authenticated sp_dc cookie.
func (p *Provider) Search(ctx context.Context, query v1.TrackSearchQuery, page v1.PageRequest) (v1.Page[v1.Track], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
	q, err := buildSearchQuery(query)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

	payload, err := json.Marshal(map[string]any{
		"operationName": webSearchOperation,
		"variables": map[string]any{
			"searchTerm":                    q,
			"offset":                        offset,
			"limit":                         limit,
			"numberOfTopResults":            5,
			"includeAudiobooks":             false,
			"includeArtistHasConcertsField": false,
			"includePreReleases":            true,
			"includeAuthors":                false,
		},
		"extensions": map[string]any{
			"persistedQuery": map[string]any{
				"version":    1,
				"sha256Hash": webSearchPersistedID,
			},
		},
	})
	if err != nil {
		return v1.Page[v1.Track]{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}

	endpoint := strings.TrimRight(p.partnerBaseURL, "/") + "/pathfinder/v2/query"
	var result pathfinderSearchResponse
	for attempt := 0; attempt < 2; attempt++ {
		auth, err := p.ensureWebPlayerAuth(ctx, false)
		if err != nil {
			return v1.Page[v1.Track]{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return v1.Page[v1.Track]{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
		}
		p.setWebPlayerAuthHeaders(req, auth)
		req.Header.Set("Content-Type", "application/json;charset=UTF-8")

		resp, err := p.httpClient.Do(req)
		if err != nil {
			return v1.Page[v1.Track]{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("spotify search failed: %v", err), Details: map[string]any{"provider": ProviderID}}
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return v1.Page[v1.Track]{}, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read spotify search response", Details: map[string]any{"provider": ProviderID}}
		}
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && attempt == 0 {
			p.invalidateWebPlayerAuth()
			continue
		}
		if resp.StatusCode >= 400 {
			return v1.Page[v1.Track]{}, mapHTTPError(resp, body, "/pathfinder/v2/query")
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return v1.Page[v1.Track]{}, &v1.Error{Code: v1.UpstreamCode, Message: "could not decode spotify search response", Details: map[string]any{"provider": ProviderID}}
		}
		break
	}

	conn := result.Data.SearchV2.TracksV2
	if len(conn.Items) == 0 {
		conn = result.Data.SearchV2.Tracks
	}
	if len(conn.Items) == 0 && len(result.Errors) > 0 && result.Errors[0].Message != "" {
		return v1.Page[v1.Track]{}, &v1.Error{Code: v1.UpstreamCode, Message: result.Errors[0].Message, Details: map[string]any{"provider": ProviderID}}
	}

	items := make([]v1.Track, 0, len(conn.Items))
	for _, entry := range conn.Items {
		var raw *pathfinderTrack
		switch {
		case entry.Item != nil:
			raw = &entry.Item.Data
		case entry.ItemV2 != nil:
			raw = &entry.ItemV2.Data
		default:
			raw = entry.Data
		}
		if raw == nil {
			continue
		}
		if tr, ok := raw.toTrack(); ok {
			items = append(items, tr)
			if len(items) >= limit {
				break
			}
		}
	}

	var next *string
	if len(items) > 0 && (conn.TotalCount == 0 && len(items) == limit || offset+len(items) < conn.TotalCount) {
		token := strconv.Itoa(offset + len(items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

// Track retrieves track metadata. Authenticated sessions query /v1/tracks/{id};
// anonymous calls (or rate-limited Web API calls) fall back to Spotify's public embed page.
func (p *Provider) Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error) {
	native, err := parseSpotifyID(id, v1.TrackKind)
	if err != nil {
		return v1.TrackDetails{}, err
	}

	if p.hasSession() {
		var track spTrack
		err := p.doJSON(ctx, http.MethodGet, "/tracks/"+url.PathEscape(native), nil, nil, &track)
		if err == nil {
			if track.ID == "" {
				return v1.TrackDetails{}, &v1.Error{
					Code:    v1.NotFoundCode,
					Message: "track not found",
					Details: map[string]any{"track_id": id},
				}
			}
			return v1.TrackDetails{
				Track:      track.toTrack(),
				Categories: v1.NewLookup[v1.Category](v1.Unsupported),
				Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
			}, nil
		}
		var apiErr *v1.Error
		if !errors.As(err, &apiErr) || apiErr.Code != v1.RateLimitedCode {
			return v1.TrackDetails{}, err
		}
	}

	return p.fetchEmbedTrack(ctx, id, native)
}

func (p *Provider) fetchEmbedTrack(ctx context.Context, id v1.ID, native string) (v1.TrackDetails, error) {
	endpoint := strings.TrimRight(p.openBaseURL, "/") + "/embed/track/" + url.PathEscape(native)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	req.Header.Set("User-Agent", webPlayerUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.UpstreamCode, Message: fmt.Sprintf("spotify embed fetch failed: %v", err), Details: map[string]any{"provider": ProviderID}}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.UpstreamCode, Message: "failed to read spotify embed page", Details: map[string]any{"provider": ProviderID}}
	}
	if resp.StatusCode == http.StatusNotFound {
		return v1.TrackDetails{}, &v1.Error{Code: v1.NotFoundCode, Message: "track not found", Details: map[string]any{"track_id": id}}
	}
	if resp.StatusCode >= 400 {
		return v1.TrackDetails{}, mapHTTPError(resp, body, "/embed/track/"+native)
	}

	const marker = `<script id="__NEXT_DATA__" type="application/json">`
	doc := string(body)
	start := strings.Index(doc, marker)
	if start < 0 {
		return v1.TrackDetails{}, &v1.Error{Code: v1.NotFoundCode, Message: "track not found", Details: map[string]any{"track_id": id}}
	}
	start += len(marker)
	end := strings.Index(doc[start:], "</script>")
	if end < 0 {
		return v1.TrackDetails{}, &v1.Error{Code: v1.UpstreamCode, Message: "malformed spotify embed data", Details: map[string]any{"provider": ProviderID}}
	}

	var parsed struct {
		Props struct {
			PageProps struct {
				State struct {
					Data struct {
						Entity struct {
							ID       string `json:"id"`
							Name     string `json:"name"`
							Duration int64  `json:"duration"`
							Artists  []struct {
								Name string `json:"name"`
								URI  string `json:"uri"`
							} `json:"artists"`
							ReleaseDate *struct {
								ISOString string `json:"isoString"`
							} `json:"releaseDate"`
						} `json:"entity"`
					} `json:"data"`
				} `json:"state"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(doc[start:start+end]), &parsed); err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.UpstreamCode, Message: "could not decode spotify embed data", Details: map[string]any{"provider": ProviderID}}
	}

	ent := parsed.Props.PageProps.State.Data.Entity
	if strings.TrimSpace(ent.ID) == "" && strings.TrimSpace(ent.Name) == "" {
		return v1.TrackDetails{}, &v1.Error{Code: v1.NotFoundCode, Message: "track not found", Details: map[string]any{"track_id": id}}
	}
	trackID := strings.TrimSpace(ent.ID)
	if trackID == "" {
		trackID = native
	}
	artists := make([]v1.NameRef, 0, len(ent.Artists))
	for _, a := range ent.Artists {
		if strings.TrimSpace(a.Name) == "" {
			continue
		}
		var aid *v1.ID
		if raw := uriLastSegment(a.URI); raw != "" {
			ref := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, raw))
			aid = &ref
		}
		artists = append(artists, v1.NameRef{ID: aid, Name: strings.TrimSpace(a.Name)})
	}
	var dur *int64
	if ent.Duration > 0 {
		ms := ent.Duration
		dur = &ms
	}
	var rel *string
	if ent.ReleaseDate != nil {
		iso := strings.TrimSpace(ent.ReleaseDate.ISOString)
		if len(iso) >= 10 {
			d := iso[:10]
			rel = &d
		} else if iso != "" {
			rel = &iso
		}
	}
	return v1.TrackDetails{
		Track: v1.Track{
			ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, trackID)),
			Title:       strings.TrimSpace(ent.Name),
			Artists:     artists,
			DurationMS:  dur,
			ReleaseDate: rel,
		},
		Categories: v1.NewLookup[v1.Category](v1.Unsupported),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

func buildSearchQuery(query v1.TrackSearchQuery) (string, error) {
	parts := make([]string, 0, 4)
	if q := strings.TrimSpace(query.Query); q != "" {
		parts = append(parts, q)
	}
	if artist := strings.TrimSpace(query.Artist); artist != "" {
		parts = append(parts, formatFieldFilter("artist", artist))
	}
	if album := strings.TrimSpace(query.Album); album != "" {
		parts = append(parts, formatFieldFilter("album", album))
	}
	if query.Time != nil {
		yearExpr, err := buildYearFilter(*query.Time)
		if err != nil {
			return "", err
		}
		if yearExpr != "" {
			parts = append(parts, yearExpr)
		}
	}
	if len(parts) == 0 {
		return "", &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "search query is required",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return strings.Join(parts, " "), nil
}

func formatFieldFilter(field, val string) string {
	if strings.ContainsAny(val, " \t") {
		return fmt.Sprintf(`%s:"%s"`, field, strings.ReplaceAll(val, `"`, `\"`))
	}
	return fmt.Sprintf("%s:%s", field, val)
}

func buildYearFilter(tr v1.TimeRange) (string, error) {
	fromYear, err := parseYearOnly(tr.From)
	if err != nil {
		return "", err
	}
	toYear, err := parseYearOnly(tr.To)
	if err != nil {
		return "", err
	}
	switch {
	case fromYear != "" && toYear != "":
		if fromYear == toYear {
			return "year:" + fromYear, nil
		}
		return fmt.Sprintf("year:%s-%s", fromYear, toYear), nil
	case fromYear != "":
		return fmt.Sprintf("year:%s-9999", fromYear), nil
	case toYear != "":
		return fmt.Sprintf("year:0000-%s", toYear), nil
	default:
		return "", nil
	}
}

func parseYearOnly(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if len(s) != 4 {
		return "", &v1.Error{
			Code:    v1.UnsupportedCode,
			Message: fmt.Sprintf("spotify --time only supports YYYY year filters, got %q", s),
			Details: map[string]any{"provider": ProviderID, "parameter": "time", "value": s},
		}
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return "", &v1.Error{
				Code:    v1.UnsupportedCode,
				Message: fmt.Sprintf("spotify --time only supports YYYY year filters, got %q", s),
				Details: map[string]any{"provider": ProviderID, "parameter": "time", "value": s},
			}
		}
	}
	return s, nil
}

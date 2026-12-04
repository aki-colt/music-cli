package spotify

import (
	"context"
	"fmt"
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

	params := url.Values{}
	params.Set("q", q)
	params.Set("type", "track")
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))

	var resp struct {
		Tracks struct {
			Items  []spTrack `json:"items"`
			Total  int       `json:"total"`
			Limit  int       `json:"limit"`
			Offset int       `json:"offset"`
			Next   string    `json:"next"`
		} `json:"tracks"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/search", params, nil, &resp); err != nil {
		return v1.Page[v1.Track]{}, err
	}

	items := make([]v1.Track, 0, len(resp.Tracks.Items))
	for _, item := range resp.Tracks.Items {
		if item.ID == "" {
			continue
		}
		items = append(items, item.toTrack())
	}

	var next *string
	if len(resp.Tracks.Items) > 0 && (resp.Tracks.Next != "" || offset+len(resp.Tracks.Items) < resp.Tracks.Total) {
		token := strconv.Itoa(offset + len(resp.Tracks.Items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

func (p *Provider) Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error) {
	native, err := parseSpotifyID(id, v1.TrackKind)
	if err != nil {
		return v1.TrackDetails{}, err
	}

	var track spTrack
	if err := p.doJSON(ctx, http.MethodGet, "/tracks/"+url.PathEscape(native), nil, nil, &track); err != nil {
		return v1.TrackDetails{}, err
	}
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
		parts = append(parts, yearExpr)
	}
	if len(parts) == 0 {
		return "", &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "search query must not be empty",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return strings.Join(parts, " "), nil
}

func formatFieldFilter(field, value string) string {
	clean := strings.ReplaceAll(value, `"`, "")
	if strings.ContainsAny(clean, " \t") {
		return fmt.Sprintf(`%s:"%s"`, field, clean)
	}
	return fmt.Sprintf("%s:%s", field, clean)
}

func buildYearFilter(tr v1.TimeRange) (string, error) {
	from := strings.TrimSpace(tr.From)
	to := strings.TrimSpace(tr.To)
	if from == "" && to == "" {
		return "", &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "time range must specify at least one bound",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	if from != "" && !isYearOnly(from) {
		return "", &v1.Error{
			Code:    v1.UnsupportedCode,
			Message: "spotify search time filter only supports year precision (YYYY or YYYY..YYYY)",
			Details: map[string]any{"provider": ProviderID, "filter": "time", "from": from},
		}
	}
	if to != "" && !isYearOnly(to) {
		return "", &v1.Error{
			Code:    v1.UnsupportedCode,
			Message: "spotify search time filter only supports year precision (YYYY or YYYY..YYYY)",
			Details: map[string]any{"provider": ProviderID, "filter": "time", "to": to},
		}
	}

	switch {
	case from != "" && to != "":
		if from == to {
			return "year:" + from, nil
		}
		return fmt.Sprintf("year:%s-%s", from, to), nil
	case from != "":
		return fmt.Sprintf("year:%s-9999", from), nil
	default:
		return fmt.Sprintf("year:0000-%s", to), nil
	}
}

func isYearOnly(v string) bool {
	if len(v) != 4 {
		return false
	}
	_, err := strconv.Atoi(v)
	return err == nil
}

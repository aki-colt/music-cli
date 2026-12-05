package subsonic

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func composeSearchQuery(q v1.TrackSearchQuery) string {
	parts := make([]string, 0, 3)
	if s := strings.TrimSpace(q.Query); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(q.Artist); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(q.Album); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

// Search queries /rest/search3.view for songs matching the composed query.
func (p *Provider) Search(ctx context.Context, query v1.TrackSearchQuery, page v1.PageRequest) (v1.Page[v1.Track], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	params := url.Values{}
	params.Set("query", composeSearchQuery(query))
	params.Set("songCount", strconv.Itoa(limit+1))
	params.Set("songOffset", strconv.Itoa(offset))
	params.Set("artistCount", "0")
	params.Set("albumCount", "0")

	var resp struct {
		SearchResult3 struct {
			Song []subsonicSong `json:"song"`
		} `json:"searchResult3"`
	}
	if err := p.call(ctx, "search3", params, &resp); err != nil {
		return v1.Page[v1.Track]{}, err
	}

	songs := resp.SearchResult3.Song
	var next *string
	if len(songs) > limit {
		songs = songs[:limit]
		token := strconv.Itoa(offset + limit)
		next = &token
	}

	tracks := make([]v1.Track, 0, len(songs))
	for _, s := range songs {
		tracks = append(tracks, s.toTrack())
	}
	return v1.NewPage(tracks, next), nil
}

// Track retrieves song metadata via /rest/getSong.view and populates genre categories.
func (p *Provider) Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error) {
	native, err := parseNativeID(id, v1.TrackKind)
	if err != nil {
		return v1.TrackDetails{}, err
	}

	params := url.Values{}
	params.Set("id", native)

	var resp struct {
		Song *subsonicSong `json:"song"`
	}
	if err := p.call(ctx, "getSong", params, &resp); err != nil {
		return v1.TrackDetails{}, err
	}
	if resp.Song == nil || resp.Song.ID == "" {
		return v1.TrackDetails{}, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "track not found",
			Details: map[string]any{"provider": ProviderID, "track_id": string(id)},
		}
	}

	genres := resp.Song.genreNames()
	cats := make([]v1.Category, 0, len(genres))
	for _, g := range genres {
		cats = append(cats, v1.Category{
			ID:       categoryID(g),
			Name:     g,
			Source:   ProviderID,
			Writable: false,
		})
	}

	return v1.TrackDetails{
		Track:      resp.Song.toTrack(),
		Categories: v1.NewLookup(v1.Available, cats...),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

// Related returns similar tracks via /rest/getSimilarSongs2.view, falling back
// to /rest/getSimilarSongs.view when needed.
func (p *Provider) Related(ctx context.Context, seed v1.ID, _ bool, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	native, err := parseNativeID(seed, v1.TrackKind)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	count := offset + limit + 1
	params := url.Values{}
	params.Set("id", native)
	params.Set("count", strconv.Itoa(count))

	var resp2 struct {
		SimilarSongs2 struct {
			Song []subsonicSong `json:"song"`
		} `json:"similarSongs2"`
	}
	songs := []subsonicSong(nil)
	err = p.call(ctx, "getSimilarSongs2", params, &resp2)
	if err == nil {
		songs = resp2.SimilarSongs2.Song
	} else {
		var apiErr *v1.Error
		if errors.As(err, &apiErr) && (apiErr.Code == v1.AuthRequiredCode || apiErr.Code == v1.NotConfiguredCode) {
			return v1.Page[v1.Candidate]{}, err
		}
	}

	if len(songs) == 0 {
		var resp1 struct {
			SimilarSongs struct {
				Song []subsonicSong `json:"song"`
			} `json:"similarSongs"`
		}
		if fbErr := p.call(ctx, "getSimilarSongs", params, &resp1); fbErr != nil {
			if err != nil {
				return v1.Page[v1.Candidate]{}, fbErr
			}
			// Original getSimilarSongs2 succeeded with empty list; return empty page.
		} else {
			songs = resp1.SimilarSongs.Song
		}
	}

	candidates := make([]v1.Candidate, 0, len(songs))
	for _, s := range songs {
		genres := s.genreNames()
		matched := make([]v1.Category, 0, len(genres))
		for _, g := range genres {
			matched = append(matched, v1.Category{
				ID:       categoryID(g),
				Name:     g,
				Source:   ProviderID,
				Writable: false,
			})
		}
		candidates = append(candidates, v1.Candidate{
			Track:             s.toTrack(),
			MatchedCategories: matched,
			Reason:            "similar_track",
		})
	}
	return slicePage(candidates, offset, limit), nil
}

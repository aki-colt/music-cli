package subsonic

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func encodeGenreNative(genre string) string {
	return "g_" + base64.RawURLEncoding.EncodeToString([]byte(genre))
}

func decodeGenreNative(native string) (string, error) {
	if !strings.HasPrefix(native, "g_") {
		return "", &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: "invalid subsonic category id",
			Details: map[string]any{"provider": ProviderID, "category": native},
		}
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(native, "g_"))
	if err != nil || len(raw) == 0 {
		return "", &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: "invalid subsonic category id",
			Details: map[string]any{"provider": ProviderID, "category": native},
		}
	}
	return string(raw), nil
}

func categoryID(genre string) v1.ID {
	return v1.ID(fmt.Sprintf("%s:category:%s", ProviderID, encodeGenreNative(genre)))
}

// ListCategories fetches server genres via /rest/getGenres.view.
func (p *Provider) ListCategories(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Category], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Category]{}, err
	}

	var resp struct {
		Genres struct {
			Genre []struct {
				Value      string `json:"value"`
				SongCount  int    `json:"songCount"`
				AlbumCount int    `json:"albumCount"`
			} `json:"genre"`
		} `json:"genres"`
	}
	if err := p.call(ctx, "getGenres", nil, &resp); err != nil {
		return v1.Page[v1.Category]{}, err
	}

	cats := make([]v1.Category, 0, len(resp.Genres.Genre))
	for _, g := range resp.Genres.Genre {
		name := strings.TrimSpace(g.Value)
		if name == "" {
			continue
		}
		cats = append(cats, v1.Category{
			ID:       categoryID(name),
			Name:     name,
			Source:   ProviderID,
			Writable: false,
		})
	}
	return slicePage(cats, offset, page.Limit), nil
}

// FindByCategories queries /rest/getSongsByGenre.view for tracks matching the
// requested genre category IDs.
func (p *Provider) FindByCategories(ctx context.Context, query v1.CategoryQuery, page v1.PageRequest) (v1.Page[v1.CategoryHit], error) {
	if len(query.CategoryIDs) == 0 {
		return v1.NewPage[v1.CategoryHit](nil, nil), nil
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	cats := make([]v1.Category, 0, len(query.CategoryIDs))
	for _, cid := range query.CategoryIDs {
		native, err := parseNativeID(cid, v1.CategoryKind)
		if err != nil {
			return v1.Page[v1.CategoryHit]{}, err
		}
		genre, err := decodeGenreNative(native)
		if err != nil {
			return v1.Page[v1.CategoryHit]{}, err
		}
		cats = append(cats, v1.Category{
			ID:       cid,
			Name:     genre,
			Source:   ProviderID,
			Writable: false,
		})
	}

	// Single-category fast path using native server-side offset & count.
	if len(cats) == 1 {
		params := url.Values{}
		params.Set("genre", cats[0].Name)
		params.Set("count", strconv.Itoa(limit+1))
		params.Set("offset", strconv.Itoa(offset))

		var resp struct {
			SongsByGenre struct {
				Song []subsonicSong `json:"song"`
			} `json:"songsByGenre"`
		}
		if err := p.call(ctx, "getSongsByGenre", params, &resp); err != nil {
			return v1.Page[v1.CategoryHit]{}, err
		}

		songs := resp.SongsByGenre.Song
		var next *string
		if len(songs) > limit {
			songs = songs[:limit]
			token := strconv.Itoa(offset + limit)
			next = &token
		}

		hits := make([]v1.CategoryHit, 0, len(songs))
		for _, s := range songs {
			hits = append(hits, v1.CategoryHit{
				Track:             s.toTrack(),
				MatchedCategories: []v1.Category{cats[0]},
			})
		}
		return v1.NewPage(hits, next), nil
	}

	// Multi-category path: fetch per genre and merge by MatchAll / MatchAny.
	type trackMatch struct {
		track   v1.Track
		matched []v1.Category
	}
	byID := make(map[v1.ID]*trackMatch)
	order := make([]v1.ID, 0)
	fetchCount := offset + limit + 50

	for _, cat := range cats {
		params := url.Values{}
		params.Set("genre", cat.Name)
		params.Set("count", strconv.Itoa(fetchCount))
		params.Set("offset", "0")

		var resp struct {
			SongsByGenre struct {
				Song []subsonicSong `json:"song"`
			} `json:"songsByGenre"`
		}
		if err := p.call(ctx, "getSongsByGenre", params, &resp); err != nil {
			return v1.Page[v1.CategoryHit]{}, err
		}

		seenInCat := make(map[v1.ID]struct{})
		for _, s := range resp.SongsByGenre.Song {
			tr := s.toTrack()
			if _, dup := seenInCat[tr.ID]; dup {
				continue
			}
			seenInCat[tr.ID] = struct{}{}
			if existing, ok := byID[tr.ID]; ok {
				existing.matched = append(existing.matched, cat)
			} else {
				byID[tr.ID] = &trackMatch{
					track:   tr,
					matched: []v1.Category{cat},
				}
				order = append(order, tr.ID)
			}
		}
	}

	hits := make([]v1.CategoryHit, 0, len(order))
	for _, tid := range order {
		m := byID[tid]
		if query.Mode == v1.MatchAll && len(m.matched) < len(cats) {
			continue
		}
		hits = append(hits, v1.CategoryHit{
			Track:             m.track,
			MatchedCategories: m.matched,
		})
	}
	return slicePage(hits, offset, limit), nil
}

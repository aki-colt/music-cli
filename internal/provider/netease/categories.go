package netease

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func (p *Provider) ListCategories(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Category], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Category]{}, err
	}
	var resp struct {
		Categories map[string]string `json:"categories"`
		Sub        []struct {
			Name     string `json:"name"`
			Category int    `json:"category"`
		} `json:"sub"`
	}
	if err := p.postWeAPI(ctx, "/weapi/playlist/catalogue", map[string]any{}, &resp); err != nil {
		return v1.Page[v1.Category]{}, err
	}

	all := make([]v1.Category, 0, len(resp.Sub))
	for _, sub := range resp.Sub {
		encoded := base64.RawURLEncoding.EncodeToString([]byte(sub.Name))
		all = append(all, v1.Category{
			ID:       v1.ID(fmt.Sprintf("%s:category:%s", ProviderID, encoded)),
			Name:     sub.Name,
			Group:    resp.Categories[strconv.Itoa(sub.Category)],
			Source:   ProviderID,
			Writable: false,
		})
	}
	return slicePage(all, offset, page.Limit), nil
}

func (p *Provider) FindByCategories(ctx context.Context, query v1.CategoryQuery, page v1.PageRequest) (v1.Page[v1.CategoryHit], error) {
	if len(query.CategoryIDs) == 0 {
		return v1.NewPage[v1.CategoryHit](nil, nil), nil
	}
	_, native, err := v1.ParseID(string(query.CategoryIDs[0]), v1.CategoryKind)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	catBytes, decErr := base64.RawURLEncoding.DecodeString(native)
	catName := native
	if decErr == nil && len(catBytes) > 0 {
		catName = string(catBytes)
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}

	var plResp struct {
		Playlists []struct {
			ID int64 `json:"id"`
		} `json:"playlists"`
	}
	if err := p.postWeAPI(ctx, "/weapi/playlist/list", map[string]any{
		"cat":    catName,
		"order":  "hot",
		"limit":  3,
		"offset": offset,
		"total":  true,
	}, &plResp); err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}

	matched := v1.Category{ID: query.CategoryIDs[0], Name: catName, Source: ProviderID}
	hits := make([]v1.CategoryHit, 0, page.Limit)
	seen := map[v1.ID]struct{}{}
	for _, pl := range plResp.Playlists {
		if len(hits) >= page.Limit {
			break
		}
		entries, err := p.Tracks(ctx, v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, pl.ID)), v1.PageRequest{Limit: page.Limit})
		if err != nil {
			continue
		}
		for _, entry := range entries.Items {
			if _, ok := seen[entry.Track.ID]; ok {
				continue
			}
			seen[entry.Track.ID] = struct{}{}
			hits = append(hits, v1.CategoryHit{
				Track:             entry.Track,
				MatchedCategories: []v1.Category{matched},
			})
			if len(hits) >= page.Limit {
				break
			}
		}
	}
	return v1.NewPage(hits, nil), nil
}

func slicePage[T any](items []T, offset, limit int) v1.Page[T] {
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

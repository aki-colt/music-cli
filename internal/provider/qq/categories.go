package qq

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func (p *Provider) ListCategories(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Category], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Category]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	var resp struct {
		Data struct {
			Categories []struct {
				GroupName string `json:"categoryGroupName"`
				Items     []struct {
					ID   int    `json:"categoryId"`
					Name string `json:"categoryName"`
				} `json:"items"`
			} `json:"categories"`
		} `json:"data"`
	}
	if err := p.getCJSON(ctx, "/splcloud/fcgi-bin/fcg_get_diss_tag_conf.fcg", nil, &resp); err != nil {
		return v1.Page[v1.Category]{}, err
	}

	all := make([]v1.Category, 0)
	for _, grp := range resp.Data.Categories {
		groupName := strings.TrimSpace(html.UnescapeString(grp.GroupName))
		for _, item := range grp.Items {
			name := strings.TrimSpace(html.UnescapeString(item.Name))
			if item.ID <= 0 || name == "" {
				continue
			}
			all = append(all, v1.Category{
				ID:       v1.ID(fmt.Sprintf("%s:category:%d", ProviderID, item.ID)),
				Name:     name,
				Group:    groupName,
				Source:   ProviderID,
				Writable: false,
			})
		}
	}
	return slicePage(all, offset, limit), nil
}

func (p *Provider) FindByCategories(ctx context.Context, query v1.CategoryQuery, page v1.PageRequest) (v1.Page[v1.CategoryHit], error) {
	if len(query.CategoryIDs) == 0 {
		return v1.NewPage[v1.CategoryHit](nil, nil), nil
	}
	_, native, err := v1.ParseID(string(query.CategoryIDs[0]), v1.CategoryKind)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	params := url.Values{}
	params.Set("categoryId", native)
	params.Set("sortId", "5")
	params.Set("sin", strconv.Itoa(offset))
	params.Set("ein", strconv.Itoa(offset+2))

	var plResp struct {
		Data struct {
			List []struct {
				DissID   string `json:"dissid"`
				DissName string `json:"dissname"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := p.getCJSON(ctx, "/splcloud/fcgi-bin/fcg_get_diss_by_tag.fcg", params, &plResp); err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}

	matched := v1.Category{ID: query.CategoryIDs[0], Name: native, Source: ProviderID}
	hits := make([]v1.CategoryHit, 0, limit)
	seen := map[v1.ID]struct{}{}
	for _, pl := range plResp.Data.List {
		if len(hits) >= limit {
			break
		}
		if strings.TrimSpace(pl.DissID) == "" {
			continue
		}
		entries, err := p.Tracks(ctx, v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, pl.DissID)), v1.PageRequest{Limit: limit})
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
			if len(hits) >= limit {
				break
			}
		}
	}
	return v1.NewPage(hits, nil), nil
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

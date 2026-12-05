package bilibili

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// Recent returns recently watched/played Bilibili archives via /x/web-interface/history/cursor.
func (p *Provider) Recent(ctx context.Context, _ v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	if _, err := p.requireMID(ctx); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 30 {
		limit = 30
	}

	params := url.Values{}
	params.Set("type", "archive")
	params.Set("ps", strconv.Itoa(limit))

	if page.Cursor != "" {
		maxID, viewAt, err := parseHistoryCursor(page.Cursor)
		if err != nil {
			return v1.Page[v1.PlayEvent]{}, err
		}
		params.Set("max", strconv.FormatInt(maxID, 10))
		params.Set("view_at", strconv.FormatInt(viewAt, 10))
	}

	var resp struct {
		Cursor struct {
			Max    int64 `json:"max"`
			ViewAt int64 `json:"view_at"`
			PS     int   `json:"ps"`
		} `json:"cursor"`
		List []struct {
			Title      string `json:"title"`
			AuthorName string `json:"author_name"`
			AuthorMid  int64  `json:"author_mid"`
			Duration   int64  `json:"duration"`
			ViewAt     int64  `json:"view_at"`
			History    struct {
				OID  int64  `json:"oid"`
				BVID string `json:"bvid"`
			} `json:"history"`
		} `json:"list"`
	}
	if err := p.getAPIJSON(ctx, "/x/web-interface/history/cursor", params, &resp); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	items := make([]v1.PlayEvent, 0, len(resp.List))
	for _, row := range resp.List {
		bvid := strings.TrimSpace(row.History.BVID)
		if bvid == "" {
			continue
		}
		artists := make([]v1.NameRef, 0, 1)
		if name := cleanBiliText(row.AuthorName); name != "" || row.AuthorMid > 0 {
			var refID *v1.ID
			if row.AuthorMid > 0 {
				id := v1.ID(fmt.Sprintf("%s:artist:%d", ProviderID, row.AuthorMid))
				refID = &id
			}
			artists = append(artists, v1.NameRef{ID: refID, Name: name})
		}

		var dur *int64
		if row.Duration > 0 {
			ms := row.Duration * 1000
			dur = &ms
		}

		ev := v1.PlayEvent{
			Track: v1.Track{
				ID:         v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, bvid)),
				Title:      cleanBiliText(row.Title),
				Artists:    artists,
				DurationMS: dur,
			},
		}
		if row.ViewAt > 0 {
			ev.PlayedAt = time.Unix(row.ViewAt, 0).UTC().Format(time.RFC3339)
		}
		items = append(items, ev)
	}

	var next *string
	if resp.Cursor.ViewAt > 0 && len(items) > 0 && len(resp.List) >= limit {
		token := fmt.Sprintf("%d:%d", resp.Cursor.Max, resp.Cursor.ViewAt)
		next = &token
	}
	return v1.NewPage(items, next), nil
}

// Top is not supported by Bilibili's web API and returns UNSUPPORTED honestly.
func (p *Provider) Top(_ context.Context, _ v1.HistoryWindow, _ v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	return v1.Page[v1.TopTrack]{}, &v1.Error{
		Code:    v1.UnsupportedCode,
		Message: `provider "bilibili" does not support top played tracks`,
		Details: map[string]any{"provider": ProviderID},
	}
}

func parseHistoryCursor(cursor string) (int64, int64, error) {
	left, right, ok := strings.Cut(cursor, ":")
	if !ok {
		return 0, 0, &v1.Error{
			Code:    v1.InvalidCursorCode,
			Message: "invalid history pagination cursor",
			Details: map[string]any{"cursor": cursor},
		}
	}
	maxID, err1 := strconv.ParseInt(left, 10, 64)
	viewAt, err2 := strconv.ParseInt(right, 10, 64)
	if err1 != nil || err2 != nil || maxID < 0 || viewAt < 0 {
		return 0, 0, &v1.Error{
			Code:    v1.InvalidCursorCode,
			Message: "invalid history pagination cursor",
			Details: map[string]any{"cursor": cursor},
		}
	}
	return maxID, viewAt, nil
}

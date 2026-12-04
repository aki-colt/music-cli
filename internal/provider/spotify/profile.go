package spotify

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func (p *Provider) Recent(ctx context.Context, window v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	limit := clampLimit(page.Limit, 20, 50)
	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit))

	if page.Cursor != "" {
		if _, err := strconv.ParseInt(page.Cursor, 10, 64); err != nil {
			return v1.Page[v1.PlayEvent]{}, &v1.Error{
				Code:    v1.InvalidCursorCode,
				Message: "invalid pagination cursor",
				Details: map[string]any{"cursor": page.Cursor},
			}
		}
		params.Set("before", page.Cursor)
	} else if window.Since != nil && strings.TrimSpace(*window.Since) != "" {
		sinceMS, err := parseSinceMillis(*window.Since)
		if err != nil {
			return v1.Page[v1.PlayEvent]{}, err
		}
		params.Set("after", strconv.FormatInt(sinceMS, 10))
	}

	var resp struct {
		Items []struct {
			Track    spTrack `json:"track"`
			PlayedAt string  `json:"played_at"`
		} `json:"items"`
		Cursors *struct {
			Before string `json:"before"`
			After  string `json:"after"`
		} `json:"cursors"`
		Next string `json:"next"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/me/player/recently-played", params, nil, &resp); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	events := make([]v1.PlayEvent, 0, len(resp.Items))
	for _, item := range resp.Items {
		if item.Track.ID == "" {
			continue
		}
		events = append(events, v1.PlayEvent{
			Track:    item.Track.toTrack(),
			PlayedAt: item.PlayedAt,
		})
	}

	var next *string
	if resp.Next != "" && resp.Cursors != nil && resp.Cursors.Before != "" {
		before := resp.Cursors.Before
		next = &before
	}
	return v1.NewPage(events, next), nil
}

func (p *Provider) Top(ctx context.Context, window v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.TopTrack]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

	timeRange := "short_term"
	timeframe := "week"
	if window.Range == "all" {
		timeRange = "long_term"
		timeframe = "all_time"
	}

	params := url.Values{}
	params.Set("time_range", timeRange)
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))

	var resp struct {
		Items []spTrack `json:"items"`
		Total int       `json:"total"`
		Next  string    `json:"next"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/me/top/tracks", params, nil, &resp); err != nil {
		return v1.Page[v1.TopTrack]{}, err
	}

	items := make([]v1.TopTrack, 0, len(resp.Items))
	for i, track := range resp.Items {
		if track.ID == "" {
			continue
		}
		items = append(items, v1.TopTrack{
			Track:     track.toTrack(),
			Rank:      offset + i + 1,
			Timeframe: timeframe,
		})
	}

	var next *string
	if len(resp.Items) > 0 && (resp.Next != "" || offset+len(resp.Items) < resp.Total) {
		token := strconv.Itoa(offset + len(resp.Items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

func parseSinceMillis(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC().UnixMilli(), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC().UnixMilli(), nil
	}
	return 0, &v1.Error{
		Code:    v1.InvalidArgumentCode,
		Message: "invalid since timestamp: expected RFC3339 or YYYY-MM-DD",
		Details: map[string]any{"since": raw},
	}
}

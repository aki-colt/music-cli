package netease

import (
	"context"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func (p *Provider) Recent(ctx context.Context, _ v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	if _, err := p.currentUserID(ctx); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}
	var resp struct {
		Data struct {
			List []struct {
				PlayTime int64   `json:"playTime"`
				Data     ncmSong `json:"data"`
			} `json:"list"`
		} `json:"data"`
	}
	err = p.postWeAPI(ctx, "/weapi/play-record/song/list", map[string]any{
		"limit": 300,
	}, &resp)
	if err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	events := make([]v1.PlayEvent, 0, len(resp.Data.List))
	for _, item := range resp.Data.List {
		playedAt := ""
		if item.PlayTime > 0 {
			playedAt = time.UnixMilli(item.PlayTime).UTC().Format(time.RFC3339)
		}
		events = append(events, v1.PlayEvent{
			Track:    item.Data.toTrack(),
			PlayedAt: playedAt,
		})
	}
	return slicePage(events, offset, page.Limit), nil
}

func (p *Provider) Top(ctx context.Context, window v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.Page[v1.TopTrack]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.TopTrack]{}, err
	}
	reqType := 1 // week
	timeframe := "week"
	if window.Range == "all" {
		reqType = 0
		timeframe = "all_time"
	}

	var resp struct {
		WeekData []struct {
			PlayCount int     `json:"playCount"`
			Song      ncmSong `json:"song"`
		} `json:"weekData"`
		AllData []struct {
			PlayCount int     `json:"playCount"`
			Song      ncmSong `json:"song"`
		} `json:"allData"`
	}
	err = p.postWeAPI(ctx, "/weapi/v1/play/record", map[string]any{
		"uid":  uid,
		"type": reqType,
	}, &resp)
	if err != nil {
		return v1.Page[v1.TopTrack]{}, err
	}

	src := resp.WeekData
	if reqType == 0 {
		src = resp.AllData
	} else if len(src) == 0 && len(resp.AllData) > 0 {
		timeframe = "all_time"
		src = resp.AllData
	}
	items := make([]v1.TopTrack, 0, len(src))
	for i, entry := range src {
		count := entry.PlayCount
		items = append(items, v1.TopTrack{
			Track:     entry.Song.toTrack(),
			PlayCount: &count,
			Rank:      i + 1,
			Timeframe: timeframe,
		})
	}
	return slicePage(items, offset, page.Limit), nil
}

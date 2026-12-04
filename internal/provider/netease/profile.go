package netease

import (
	"context"
	"time"

	v1 "musiccli/api/v1"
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

func (p *Provider) Top(ctx context.Context, _ v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.Page[v1.TopTrack]{}, err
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
	// type=1 returns weekly top tracks; falls back to allData when present.
	err = p.postWeAPI(ctx, "/weapi/v1/play/record", map[string]any{
		"uid":  uid,
		"type": 1,
	}, &resp)
	if err != nil {
		return v1.Page[v1.TopTrack]{}, err
	}

	timeframe := "week"
	src := resp.WeekData
	if len(src) == 0 && len(resp.AllData) > 0 {
		timeframe = "all_time"
		src = resp.AllData
	}
	limit := page.Limit
	if limit > len(src) {
		limit = len(src)
	}
	items := make([]v1.TopTrack, 0, limit)
	for i := 0; i < limit; i++ {
		count := src[i].PlayCount
		items = append(items, v1.TopTrack{
			Track:     src[i].Song.toTrack(),
			PlayCount: &count,
			Rank:      i + 1,
			Timeframe: timeframe,
		})
	}
	return v1.NewPage(items, nil), nil
}

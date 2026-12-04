package qq

import (
	"context"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// Recent returns recently played tracks from QQ Music's cloud play history.
func (p *Provider) Recent(ctx context.Context, _ v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	if _, err := p.requireUIN(ctx); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	reqCnt := offset + limit
	if reqCnt < 50 {
		reqCnt = 50
	}
	if reqCnt > 2500 {
		reqCnt = 2500
	}

	var resp struct {
		Data struct {
			SongList []struct {
				Track    qqSong `json:"track"`
				LastTime int64  `json:"lastTime"`
			} `json:"songList"`
		} `json:"data"`
	}
	if err := p.callMusicu(ctx, "req_recent", "music.musicasset.PlayRecentlyRead", "GetPlayRecentlyInfo", map[string]any{
		"requestCnt": reqCnt,
		"type":       2,
		"updateTime": 0,
		"lastTime":   0,
	}, &resp); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	items := make([]v1.PlayEvent, 0, len(resp.Data.SongList))
	for _, row := range resp.Data.SongList {
		if row.Track.nativeID() == "" {
			continue
		}
		ev := v1.PlayEvent{Track: row.Track.toTrack()}
		if row.LastTime > 0 {
			ev.PlayedAt = time.Unix(row.LastTime, 0).UTC().Format(time.RFC3339)
		}
		items = append(items, ev)
	}
	return slicePage(items, offset, limit), nil
}

// Top is not supported by QQ Music's web API and returns UNSUPPORTED honestly.
func (p *Provider) Top(_ context.Context, _ v1.HistoryWindow, _ v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	return v1.Page[v1.TopTrack]{}, &v1.Error{
		Code:    v1.UnsupportedCode,
		Message: `provider "qq" does not support top played tracks`,
		Details: map[string]any{"provider": ProviderID},
	}
}

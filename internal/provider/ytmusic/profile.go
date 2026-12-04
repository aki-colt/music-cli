package ytmusic

import (
	"context"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func (p *Provider) Recent(ctx context.Context, _ v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	if err := p.requireSession(); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": "FEmusic_history",
	}, &resp); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	var events []v1.PlayEvent
	for _, sec := range resp.sectionItems() {
		if sec.MusicShelfRenderer == nil {
			continue
		}
		playedAt := sec.MusicShelfRenderer.Title.text()
		for _, c := range sec.MusicShelfRenderer.Contents {
			if c.MusicResponsiveListItemRenderer == nil {
				continue
			}
			tr, ok := c.MusicResponsiveListItemRenderer.toTrack()
			if !ok {
				continue
			}
			events = append(events, v1.PlayEvent{
				Track:    tr,
				PlayedAt: playedAt,
			})
		}
	}

	return slicePage(events, offset, page.Limit), nil
}

func (p *Provider) Top(_ context.Context, _ v1.HistoryWindow, _ v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	return v1.Page[v1.TopTrack]{}, &v1.Error{
		Code:    v1.UnsupportedCode,
		Message: "youtube music does not provide top-tracks history",
		Details: map[string]any{"provider": ProviderID},
	}
}

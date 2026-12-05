package subsonic

import (
	"context"
	"net/url"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// Recent fetches recently played albums via /rest/getAlbumList2.view?type=recent&size=10
// and expands their tracks via /rest/getAlbum.view, deduplicated and paginated.
func (p *Provider) Recent(ctx context.Context, _ v1.HistoryWindow, page v1.PageRequest) (v1.Page[v1.PlayEvent], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	listParams := url.Values{}
	listParams.Set("type", "recent")
	listParams.Set("size", "10")

	var listResp struct {
		AlbumList2 struct {
			Album []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Played  string `json:"played"`
				Created string `json:"created"`
			} `json:"album"`
		} `json:"albumList2"`
	}
	if err := p.call(ctx, "getAlbumList2", listParams, &listResp); err != nil {
		return v1.Page[v1.PlayEvent]{}, err
	}

	seen := make(map[v1.ID]struct{})
	var events []v1.PlayEvent
	for _, al := range listResp.AlbumList2.Album {
		if al.ID == "" {
			continue
		}
		alParams := url.Values{}
		alParams.Set("id", al.ID)

		var alResp struct {
			Album *struct {
				ID      string         `json:"id"`
				Played  string         `json:"played"`
				Created string         `json:"created"`
				Song    []subsonicSong `json:"song"`
			} `json:"album"`
		}
		if err := p.call(ctx, "getAlbum", alParams, &alResp); err != nil || alResp.Album == nil {
			continue
		}

		fallbackPlayed := strings.TrimSpace(alResp.Album.Played)
		if fallbackPlayed == "" {
			fallbackPlayed = strings.TrimSpace(al.Played)
		}
		if fallbackPlayed == "" {
			fallbackPlayed = strings.TrimSpace(alResp.Album.Created)
		}
		if fallbackPlayed == "" {
			fallbackPlayed = strings.TrimSpace(al.Created)
		}

		for _, s := range alResp.Album.Song {
			tr := s.toTrack()
			if _, dup := seen[tr.ID]; dup {
				continue
			}
			seen[tr.ID] = struct{}{}
			playedAt := strings.TrimSpace(s.Played)
			if playedAt == "" {
				playedAt = fallbackPlayed
			}
			events = append(events, v1.PlayEvent{
				Track:    tr,
				PlayedAt: playedAt,
			})
		}
	}

	return slicePage(events, offset, page.Limit), nil
}

// Top is honestly unsupported because the Subsonic REST API does not expose a
// top-played-tracks endpoint.
func (p *Provider) Top(_ context.Context, _ v1.HistoryWindow, _ v1.PageRequest) (v1.Page[v1.TopTrack], error) {
	return v1.Page[v1.TopTrack]{}, &v1.Error{
		Code:    v1.UnsupportedCode,
		Message: "subsonic does not provide top-tracks history",
		Details: map[string]any{"provider": ProviderID},
	}
}

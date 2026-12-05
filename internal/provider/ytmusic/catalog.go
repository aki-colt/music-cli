package ytmusic

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const searchSongsParams = "EgWKAQIIAWoKEAkQBRAKEAMQBA%3D%3D"

// Common InnerTube JSON structures shared across catalog, categories, library, and profile.

type ytRuns struct {
	Runs []ytRun `json:"runs"`
}

func (r ytRuns) text() string {
	var sb strings.Builder
	for _, run := range r.Runs {
		sb.WriteString(run.Text)
	}
	return strings.TrimSpace(sb.String())
}

type ytRun struct {
	Text               string        `json:"text"`
	NavigationEndpoint *ytNavEndpoint `json:"navigationEndpoint"`
}

type ytNavEndpoint struct {
	WatchEndpoint  *ytWatchEndpoint  `json:"watchEndpoint"`
	BrowseEndpoint *ytBrowseEndpoint `json:"browseEndpoint"`
}

type ytWatchEndpoint struct {
	VideoID            string `json:"videoId"`
	PlaylistID         string `json:"playlistId"`
	PlaylistSetVideoID string `json:"playlistSetVideoId"`
}

type ytBrowseEndpoint struct {
	BrowseID string `json:"browseId"`
	Params   string `json:"params"`
	Configs  *struct {
		MusicConfig *struct {
			PageType string `json:"pageType"`
		} `json:"browseEndpointContextMusicConfig"`
	} `json:"browseEndpointContextSupportedConfigs"`
}

func (b *ytBrowseEndpoint) pageType() string {
	if b == nil || b.Configs == nil || b.Configs.MusicConfig == nil {
		return ""
	}
	return b.Configs.MusicConfig.PageType
}

type ytFlexColumn struct {
	Renderer *struct {
		Text ytRuns `json:"text"`
	} `json:"musicResponsiveListItemFlexColumnRenderer"`
}

type ytFixedColumn struct {
	Renderer *struct {
		Text ytRuns `json:"text"`
	} `json:"musicResponsiveListItemFixedColumnRenderer"`
}

type ytResponsiveListItem struct {
	PlaylistItemData *struct {
		VideoID            string `json:"videoId"`
		PlaylistSetVideoID string `json:"playlistSetVideoId"`
	} `json:"playlistItemData"`
	Overlay *struct {
		ThumbOverlay *struct {
			Content *struct {
				PlayButton *struct {
					PlayNavigationEndpoint *ytNavEndpoint `json:"playNavigationEndpoint"`
				} `json:"musicPlayButtonRenderer"`
			} `json:"content"`
		} `json:"musicItemThumbnailOverlayRenderer"`
	} `json:"overlay"`
	FlexColumns  []ytFlexColumn  `json:"flexColumns"`
	FixedColumns []ytFixedColumn `json:"fixedColumns"`
}

func (item *ytResponsiveListItem) videoID() string {
	if item == nil {
		return ""
	}
	if item.PlaylistItemData != nil && item.PlaylistItemData.VideoID != "" {
		return item.PlaylistItemData.VideoID
	}
	if item.Overlay != nil && item.Overlay.ThumbOverlay != nil &&
		item.Overlay.ThumbOverlay.Content != nil &&
		item.Overlay.ThumbOverlay.Content.PlayButton != nil &&
		item.Overlay.ThumbOverlay.Content.PlayButton.PlayNavigationEndpoint != nil &&
		item.Overlay.ThumbOverlay.Content.PlayButton.PlayNavigationEndpoint.WatchEndpoint != nil {
		if vid := item.Overlay.ThumbOverlay.Content.PlayButton.PlayNavigationEndpoint.WatchEndpoint.VideoID; vid != "" {
			return vid
		}
	}
	for _, col := range item.FlexColumns {
		if col.Renderer == nil {
			continue
		}
		for _, run := range col.Renderer.Text.Runs {
			if run.NavigationEndpoint != nil && run.NavigationEndpoint.WatchEndpoint != nil &&
				run.NavigationEndpoint.WatchEndpoint.VideoID != "" {
				return run.NavigationEndpoint.WatchEndpoint.VideoID
			}
		}
	}
	return ""
}

func (item *ytResponsiveListItem) setVideoID() string {
	if item != nil && item.PlaylistItemData != nil {
		return item.PlaylistItemData.PlaylistSetVideoID
	}
	return ""
}

func (item *ytResponsiveListItem) toTrack() (v1.Track, bool) {
	vid := item.videoID()
	if vid == "" {
		return v1.Track{}, false
	}

	var title string
	if len(item.FlexColumns) > 0 && item.FlexColumns[0].Renderer != nil {
		title = item.FlexColumns[0].Renderer.Text.text()
	}

	var artists []v1.NameRef
	var album *v1.NameRef
	var durMS *int64

	for i := 1; i < len(item.FlexColumns); i++ {
		col := item.FlexColumns[i]
		if col.Renderer == nil {
			continue
		}
		colArtists, colAlbum, colDur := parseMetaRuns(col.Renderer.Text.Runs, i == 1)
		artists = append(artists, colArtists...)
		if album == nil && colAlbum != nil {
			album = colAlbum
		}
		if durMS == nil && colDur != nil {
			durMS = colDur
		}
	}

	if durMS == nil {
		for _, fc := range item.FixedColumns {
			if fc.Renderer == nil {
				continue
			}
			if d := parseDurationText(fc.Renderer.Text.text()); d != nil {
				durMS = d
				break
			}
		}
	}

	if artists == nil {
		artists = []v1.NameRef{}
	}

	return v1.Track{
		ID:         v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, vid)),
		Title:      title,
		Artists:    artists,
		Album:      album,
		DurationMS: durMS,
	}, true
}

type ytTwoRowItem struct {
	Title              ytRuns         `json:"title"`
	Subtitle           ytRuns         `json:"subtitle"`
	NavigationEndpoint *ytNavEndpoint `json:"navigationEndpoint"`
}

func (item *ytTwoRowItem) toTrack() (v1.Track, bool) {
	if item == nil || item.NavigationEndpoint == nil || item.NavigationEndpoint.WatchEndpoint == nil {
		return v1.Track{}, false
	}
	vid := item.NavigationEndpoint.WatchEndpoint.VideoID
	if vid == "" {
		return v1.Track{}, false
	}
	artists, album, dur := parseMetaRuns(item.Subtitle.Runs, true)
	if artists == nil {
		artists = []v1.NameRef{}
	}
	return v1.Track{
		ID:         v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, vid)),
		Title:      item.Title.text(),
		Artists:    artists,
		Album:      album,
		DurationMS: dur,
	}, true
}

type ytSectionContent struct {
	MusicResponsiveListItemRenderer *ytResponsiveListItem `json:"musicResponsiveListItemRenderer"`
	MusicTwoRowItemRenderer         *ytTwoRowItem         `json:"musicTwoRowItemRenderer"`
}

type ytContinuation struct {
	NextContinuationData *struct {
		Continuation string `json:"continuation"`
	} `json:"nextContinuationData"`
}

type ytShelf struct {
	Title         ytRuns             `json:"title"`
	Contents      []ytSectionContent `json:"contents"`
	Continuations []ytContinuation   `json:"continuations"`
}

type ytCarouselShelf struct {
	Header *struct {
		BasicHeader *struct {
			Title ytRuns `json:"title"`
		} `json:"musicCarouselShelfBasicHeaderRenderer"`
	} `json:"header"`
	Contents []ytSectionContent `json:"contents"`
}

type ytGridItem struct {
	MusicNavigationButtonRenderer *ytNavButton  `json:"musicNavigationButtonRenderer"`
	MusicTwoRowItemRenderer       *ytTwoRowItem `json:"musicTwoRowItemRenderer"`
}

type ytNavButton struct {
	ButtonText   ytRuns         `json:"buttonText"`
	ClickCommand *ytNavEndpoint `json:"clickCommand"`
}

type ytGridRenderer struct {
	Header *struct {
		GridHeaderRenderer *struct {
			Title ytRuns `json:"title"`
		} `json:"gridHeaderRenderer"`
	} `json:"header"`
	Items []ytGridItem `json:"items"`
}

type ytCardShelf struct {
	Title    ytRuns             `json:"title"`
	Subtitle ytRuns             `json:"subtitle"`
	Contents []ytSectionContent `json:"contents"`
}

func (c *ytCardShelf) toTrack() (v1.Track, bool) {
	if c == nil {
		return v1.Track{}, false
	}
	var vid string
	for _, run := range c.Title.Runs {
		if run.NavigationEndpoint != nil && run.NavigationEndpoint.WatchEndpoint != nil &&
			run.NavigationEndpoint.WatchEndpoint.VideoID != "" {
			vid = run.NavigationEndpoint.WatchEndpoint.VideoID
			break
		}
	}
	if vid == "" {
		return v1.Track{}, false
	}
	artists, album, dur := parseMetaRuns(c.Subtitle.Runs, true)
	if artists == nil {
		artists = []v1.NameRef{}
	}
	return v1.Track{
		ID:         v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, vid)),
		Title:      c.Title.text(),
		Artists:    artists,
		Album:      album,
		DurationMS: dur,
	}, true
}

type ytSectionItem struct {
	MusicShelfRenderer         *ytShelf         `json:"musicShelfRenderer"`
	MusicPlaylistShelfRenderer *ytShelf         `json:"musicPlaylistShelfRenderer"`
	ItemSectionRenderer        *ytShelf         `json:"itemSectionRenderer"`
	MusicCardShelfRenderer     *ytCardShelf     `json:"musicCardShelfRenderer"`
	MusicCarouselShelfRenderer *ytCarouselShelf `json:"musicCarouselShelfRenderer"`
	GridRenderer               *ytGridRenderer  `json:"gridRenderer"`
}

type ytSectionList struct {
	Contents []ytSectionItem `json:"contents"`
}

type ytBrowseTab struct {
	TabRenderer *struct {
		Content *struct {
			SectionListRenderer *ytSectionList `json:"sectionListRenderer"`
		} `json:"content"`
	} `json:"tabRenderer"`
}

type ytBrowseResponse struct {
	Contents *struct {
		SingleColumnBrowseResultsRenderer *struct {
			Tabs []ytBrowseTab `json:"tabs"`
		} `json:"singleColumnBrowseResultsRenderer"`
		TwoColumnBrowseResultsRenderer *struct {
			Tabs              []ytBrowseTab `json:"tabs"`
			SecondaryContents *struct {
				SectionListRenderer *ytSectionList `json:"sectionListRenderer"`
			} `json:"secondaryContents"`
		} `json:"twoColumnBrowseResultsRenderer"`
	} `json:"contents"`
	ContinuationContents *struct {
		MusicShelfContinuation         *ytShelf `json:"musicShelfContinuation"`
		MusicPlaylistShelfContinuation *ytShelf `json:"musicPlaylistShelfContinuation"`
	} `json:"continuationContents"`
}

func (b *ytBrowseResponse) sectionItems() []ytSectionItem {
	var out []ytSectionItem
	if b == nil || b.Contents == nil {
		return out
	}
	if sc := b.Contents.SingleColumnBrowseResultsRenderer; sc != nil {
		for _, tab := range sc.Tabs {
			if tab.TabRenderer != nil && tab.TabRenderer.Content != nil && tab.TabRenderer.Content.SectionListRenderer != nil {
				out = append(out, tab.TabRenderer.Content.SectionListRenderer.Contents...)
			}
		}
	}
	if tc := b.Contents.TwoColumnBrowseResultsRenderer; tc != nil {
		if tc.SecondaryContents != nil && tc.SecondaryContents.SectionListRenderer != nil {
			out = append(out, tc.SecondaryContents.SectionListRenderer.Contents...)
		}
		for _, tab := range tc.Tabs {
			if tab.TabRenderer != nil && tab.TabRenderer.Content != nil && tab.TabRenderer.Content.SectionListRenderer != nil {
				out = append(out, tab.TabRenderer.Content.SectionListRenderer.Contents...)
			}
		}
	}
	return out
}

func parseMetaRuns(runs []ytRun, allowPlainArtist bool) (artists []v1.NameRef, album *v1.NameRef, durMS *int64) {
	var plainCandidates []string
	for _, run := range runs {
		text := strings.TrimSpace(run.Text)
		if text == "" || isSeparatorToken(text) || isMediaTypeLabel(text) {
			continue
		}
		if d := parseDurationText(text); d != nil {
			if durMS == nil {
				durMS = d
			}
			continue
		}
		if run.NavigationEndpoint != nil && run.NavigationEndpoint.BrowseEndpoint != nil {
			be := run.NavigationEndpoint.BrowseEndpoint
			pt := be.pageType()
			switch {
			case pt == "MUSIC_PAGE_TYPE_ALBUM" || strings.HasPrefix(be.BrowseID, "MPREb_"):
				if album == nil {
					var aid *v1.ID
					if be.BrowseID != "" {
						id := v1.ID(fmt.Sprintf("%s:album:%s", ProviderID, be.BrowseID))
						aid = &id
					}
					album = &v1.NameRef{ID: aid, Name: text}
				}
				continue
			case pt == "MUSIC_PAGE_TYPE_ARTIST" || pt == "MUSIC_PAGE_TYPE_USER_CHANNEL" || strings.HasPrefix(be.BrowseID, "UC"):
				var arid *v1.ID
				if be.BrowseID != "" {
					id := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, be.BrowseID))
					arid = &id
				}
				artists = append(artists, v1.NameRef{ID: arid, Name: text})
				continue
			}
		}
		plainCandidates = append(plainCandidates, text)
	}
	if len(artists) == 0 && allowPlainArtist && len(plainCandidates) > 0 {
		for _, name := range plainCandidates {
			if strings.Contains(strings.ToLower(name), "plays") || strings.Contains(strings.ToLower(name), "views") {
				continue
			}
			artists = append(artists, v1.NameRef{Name: name})
			break
		}
	}
	return artists, album, durMS
}

func isSeparatorToken(s string) bool {
	switch s {
	case "•", "&", ",", "-", "·", "|":
		return true
	default:
		return false
	}
}

func isMediaTypeLabel(s string) bool {
	switch strings.ToLower(s) {
	case "song", "video", "single", "ep", "album", "playlist":
		return true
	default:
		return false
	}
}

// parseDurationText parses "M:SS" or "H:MM:SS" strings into milliseconds.
func parseDurationText(s string) *int64 {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return nil
	}
	var totalSec int64
	for i, part := range parts {
		if part == "" || (i > 0 && len(part) != 2) {
			return nil
		}
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil || n < 0 {
			return nil
		}
		totalSec = totalSec*60 + n
	}
	if totalSec <= 0 {
		return nil
	}
	ms := totalSec * 1000
	return &ms
}

func (p *Provider) Search(ctx context.Context, query v1.TrackSearchQuery, page v1.PageRequest) (v1.Page[v1.Track], error) {
	parts := make([]string, 0, 3)
	if query.Query != "" {
		parts = append(parts, query.Query)
	}
	if query.Artist != "" {
		parts = append(parts, query.Artist)
	}
	if query.Album != "" {
		parts = append(parts, query.Album)
	}
	keywords := strings.Join(parts, " ")

	payload := map[string]any{
		"query":  keywords,
		"params": searchSongsParams,
	}
	if page.Cursor != "" {
		payload["continuation"] = page.Cursor
	}

	runSearch := func(reqPayload map[string]any) ([]v1.Track, *string, error) {
		var resp struct {
			Contents *struct {
				TabbedSearchResultsRenderer *struct {
					Tabs []ytBrowseTab `json:"tabs"`
				} `json:"tabbedSearchResultsRenderer"`
			} `json:"contents"`
			ContinuationContents *struct {
				MusicShelfContinuation *ytShelf `json:"musicShelfContinuation"`
			} `json:"continuationContents"`
		}
		if err := p.postInnerTube(ctx, "/youtubei/v1/search", reqPayload, &resp); err != nil {
			return nil, nil, err
		}

		var tracks []v1.Track
		seen := map[v1.ID]struct{}{}
		var nextCursor *string

		addTrack := func(tr v1.Track) {
			if _, dup := seen[tr.ID]; dup {
				return
			}
			seen[tr.ID] = struct{}{}
			tracks = append(tracks, tr)
		}

		collectShelf := func(shelf *ytShelf) {
			if shelf == nil {
				return
			}
			for _, c := range shelf.Contents {
				if c.MusicResponsiveListItemRenderer != nil {
					if tr, ok := c.MusicResponsiveListItemRenderer.toTrack(); ok {
						addTrack(tr)
					}
				}
			}
			if nextCursor == nil {
				for _, cont := range shelf.Continuations {
					if cont.NextContinuationData != nil && cont.NextContinuationData.Continuation != "" {
						token := cont.NextContinuationData.Continuation
						nextCursor = &token
						break
					}
				}
			}
		}

		if resp.ContinuationContents != nil {
			collectShelf(resp.ContinuationContents.MusicShelfContinuation)
		}
		if resp.Contents != nil && resp.Contents.TabbedSearchResultsRenderer != nil {
			for _, tab := range resp.Contents.TabbedSearchResultsRenderer.Tabs {
				if tab.TabRenderer == nil || tab.TabRenderer.Content == nil || tab.TabRenderer.Content.SectionListRenderer == nil {
					continue
				}
				for _, sec := range tab.TabRenderer.Content.SectionListRenderer.Contents {
					if sec.MusicCardShelfRenderer != nil {
						if tr, ok := sec.MusicCardShelfRenderer.toTrack(); ok {
							addTrack(tr)
						}
						for _, c := range sec.MusicCardShelfRenderer.Contents {
							if c.MusicResponsiveListItemRenderer != nil {
								if tr, ok := c.MusicResponsiveListItemRenderer.toTrack(); ok {
									addTrack(tr)
								}
							}
						}
					}
					collectShelf(sec.MusicShelfRenderer)
					collectShelf(sec.ItemSectionRenderer)
				}
			}
		}
		return tracks, nextCursor, nil
	}

	tracks, nextCursor, err := runSearch(payload)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
	if len(tracks) == 0 && page.Cursor == "" {
		if fallbackPayload, ok := payload["query"]; ok {
			if fbTracks, fbNext, fbErr := runSearch(map[string]any{"query": fallbackPayload}); fbErr == nil && len(fbTracks) > 0 {
				tracks, nextCursor = fbTracks, fbNext
			}
		}
	}

	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}
	if len(tracks) > limit {
		tracks = tracks[:limit]
	}
	return v1.NewPage(tracks, nextCursor), nil
}

func (p *Provider) Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error) {
	_, native, err := v1.ParseID(string(id), v1.TrackKind)
	if err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}

	var resp struct {
		PlayabilityStatus *struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"playabilityStatus"`
		VideoDetails *struct {
			VideoID       string `json:"videoId"`
			Title         string `json:"title"`
			Author        string `json:"author"`
			ChannelID     string `json:"channelId"`
			LengthSeconds string `json:"lengthSeconds"`
		} `json:"videoDetails"`
		Microformat *struct {
			MicroformatDataRenderer *struct {
				PublishDate string `json:"publishDate"`
			} `json:"microformatDataRenderer"`
		} `json:"microformat"`
	}
	if err := p.postInnerTube(ctx, "/youtubei/v1/player", map[string]any{"videoId": native}, &resp); err != nil {
		return v1.TrackDetails{}, err
	}

	if resp.VideoDetails == nil || resp.VideoDetails.VideoID == "" {
		msg := "track not found"
		if resp.PlayabilityStatus != nil && resp.PlayabilityStatus.Reason != "" {
			msg = resp.PlayabilityStatus.Reason
		}
		return v1.TrackDetails{}, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: msg,
			Details: map[string]any{"provider": ProviderID, "track_id": id},
		}
	}
	if resp.PlayabilityStatus != nil && resp.PlayabilityStatus.Status == "ERROR" {
		msg := resp.PlayabilityStatus.Reason
		if msg == "" {
			msg = "track not found"
		}
		return v1.TrackDetails{}, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: msg,
			Details: map[string]any{"provider": ProviderID, "track_id": id},
		}
	}

	vd := resp.VideoDetails
	var artists []v1.NameRef
	if vd.Author != "" {
		var arid *v1.ID
		if vd.ChannelID != "" {
			cid := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, vd.ChannelID))
			arid = &cid
		}
		artists = []v1.NameRef{{ID: arid, Name: vd.Author}}
	} else {
		artists = []v1.NameRef{}
	}

	var durMS *int64
	if sec, err := strconv.ParseInt(vd.LengthSeconds, 10, 64); err == nil && sec > 0 {
		ms := sec * 1000
		durMS = &ms
	}

	var releaseDate *string
	if resp.Microformat != nil && resp.Microformat.MicroformatDataRenderer != nil {
		if pd := strings.TrimSpace(resp.Microformat.MicroformatDataRenderer.PublishDate); len(pd) >= 10 {
			d := pd[:10]
			releaseDate = &d
		}
	}

	track := v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, vd.VideoID)),
		Title:       vd.Title,
		Artists:     artists,
		DurationMS:  durMS,
		ReleaseDate: releaseDate,
	}
	return v1.TrackDetails{
		Track:      track,
		Categories: v1.NewLookup[v1.Category](v1.Unsupported),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

func (p *Provider) Related(ctx context.Context, seed v1.ID, _ bool, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	_, native, err := v1.ParseID(string(seed), v1.TrackKind)
	if err != nil {
		return v1.Page[v1.Candidate]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	var resp struct {
		Contents *struct {
			SingleColumnMusicWatchNextResultsRenderer *struct {
				TabbedRenderer *struct {
					WatchNextTabbedResultsRenderer *struct {
						Tabs []struct {
							TabRenderer *struct {
								Content *struct {
									MusicQueueRenderer *struct {
										Content *struct {
											PlaylistPanelRenderer *struct {
												Contents []struct {
													PlaylistPanelVideoRenderer *struct {
														VideoID         string `json:"videoId"`
														Title           ytRuns `json:"title"`
														ShortBylineText ytRuns `json:"shortBylineText"`
														LongBylineText  ytRuns `json:"longBylineText"`
														LengthText      ytRuns `json:"lengthText"`
													} `json:"playlistPanelVideoRenderer"`
												} `json:"contents"`
											} `json:"playlistPanelRenderer"`
										} `json:"content"`
									} `json:"musicQueueRenderer"`
								} `json:"content"`
							} `json:"tabRenderer"`
						} `json:"tabs"`
					} `json:"watchNextTabbedResultsRenderer"`
				} `json:"tabbedRenderer"`
			} `json:"singleColumnMusicWatchNextResultsRenderer"`
		} `json:"contents"`
	}

	err = p.postInnerTube(ctx, "/youtubei/v1/next", map[string]any{
		"videoId":     native,
		"playlistId":  "RDAMVM" + native,
		"isAudioOnly": true,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	var items []v1.Candidate
	seen := map[string]struct{}{native: {}}

	if resp.Contents != nil && resp.Contents.SingleColumnMusicWatchNextResultsRenderer != nil &&
		resp.Contents.SingleColumnMusicWatchNextResultsRenderer.TabbedRenderer != nil &&
		resp.Contents.SingleColumnMusicWatchNextResultsRenderer.TabbedRenderer.WatchNextTabbedResultsRenderer != nil {
		for _, tab := range resp.Contents.SingleColumnMusicWatchNextResultsRenderer.TabbedRenderer.WatchNextTabbedResultsRenderer.Tabs {
			if tab.TabRenderer == nil || tab.TabRenderer.Content == nil ||
				tab.TabRenderer.Content.MusicQueueRenderer == nil ||
				tab.TabRenderer.Content.MusicQueueRenderer.Content == nil ||
				tab.TabRenderer.Content.MusicQueueRenderer.Content.PlaylistPanelRenderer == nil {
				continue
			}
			for _, entry := range tab.TabRenderer.Content.MusicQueueRenderer.Content.PlaylistPanelRenderer.Contents {
				vr := entry.PlaylistPanelVideoRenderer
				if vr == nil || vr.VideoID == "" {
					continue
				}
				if _, dup := seen[vr.VideoID]; dup {
					continue
				}
				seen[vr.VideoID] = struct{}{}

				byline := vr.LongBylineText
				if len(byline.Runs) == 0 {
					byline = vr.ShortBylineText
				}
				artists, album, dur := parseMetaRuns(byline.Runs, true)
				if dur == nil {
					dur = parseDurationText(vr.LengthText.text())
				}
				if artists == nil {
					artists = []v1.NameRef{}
				}
				items = append(items, v1.Candidate{
					Track: v1.Track{
						ID:         v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, vr.VideoID)),
						Title:      vr.Title.text(),
						Artists:    artists,
						Album:      album,
						DurationMS: dur,
					},
					MatchedCategories: []v1.Category{},
					Reason:            "ytmusic.watch_next",
				})
			}
		}
	}

	return slicePage(items, offset, page.Limit), nil
}

func (p *Provider) Recommend(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	if err := p.requireSession(); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{"browseId": "FEmusic_home"}, &resp); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	var items []v1.Candidate
	seen := map[v1.ID]struct{}{}

	addTrack := func(tr v1.Track, reason string) {
		if _, dup := seen[tr.ID]; dup {
			return
		}
		seen[tr.ID] = struct{}{}
		if reason == "" {
			reason = "ytmusic.home_recommend"
		}
		items = append(items, v1.Candidate{
			Track:             tr,
			MatchedCategories: []v1.Category{},
			Reason:            reason,
		})
	}

	collectBrowse := func(b ytBrowseResponse) {
		for _, sec := range b.sectionItems() {
			if sec.MusicCarouselShelfRenderer != nil {
				reason := ""
				if sec.MusicCarouselShelfRenderer.Header != nil && sec.MusicCarouselShelfRenderer.Header.BasicHeader != nil {
					reason = sec.MusicCarouselShelfRenderer.Header.BasicHeader.Title.text()
				}
				for _, c := range sec.MusicCarouselShelfRenderer.Contents {
					if c.MusicResponsiveListItemRenderer != nil {
						if tr, ok := c.MusicResponsiveListItemRenderer.toTrack(); ok {
							addTrack(tr, reason)
						}
					}
					if c.MusicTwoRowItemRenderer != nil {
						if tr, ok := c.MusicTwoRowItemRenderer.toTrack(); ok {
							addTrack(tr, reason)
						}
					}
				}
			}
			if sec.MusicShelfRenderer != nil {
				reason := sec.MusicShelfRenderer.Title.text()
				for _, c := range sec.MusicShelfRenderer.Contents {
					if c.MusicResponsiveListItemRenderer != nil {
						if tr, ok := c.MusicResponsiveListItemRenderer.toTrack(); ok {
							addTrack(tr, reason)
						}
					}
				}
			}
		}
	}

	collectBrowse(resp)
	if len(items) == 0 {
		var expResp ytBrowseResponse
		if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{"browseId": "FEmusic_explore"}, &expResp); err == nil {
			collectBrowse(expResp)
		}
	}

	return slicePage(items, offset, page.Limit), nil
}

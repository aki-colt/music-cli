package ytmusic

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func stripVLPrefix(id string) string {
	if strings.HasPrefix(id, "VL") && len(id) > 2 {
		return id[2:]
	}
	return id
}

func ensureVLPrefix(id string) string {
	if strings.HasPrefix(id, "VL") || strings.HasPrefix(id, "FEmusic_") {
		return id
	}
	return "VL" + id
}

func parseEntryCount(subtitle string) *int {
	lower := strings.ToLower(subtitle)
	fields := strings.Fields(lower)
	for i := 0; i < len(fields)-1; i++ {
		if strings.HasPrefix(fields[i+1], "song") || strings.HasPrefix(fields[i+1], "track") {
			cleaned := strings.ReplaceAll(fields[i], ",", "")
			if n, err := strconv.Atoi(cleaned); err == nil && n >= 0 {
				return &n
			}
		}
	}
	return nil
}

func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	if err := p.requireSession(); err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": "FEmusic_liked_playlists",
	}, &resp); err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	var items []v1.Playlist
	seen := map[string]struct{}{}

	addTwoRow := func(card *ytTwoRowItem) {
		if card == nil || card.NavigationEndpoint == nil || card.NavigationEndpoint.BrowseEndpoint == nil {
			return
		}
		browseID := card.NavigationEndpoint.BrowseEndpoint.BrowseID
		if browseID == "" || (!strings.HasPrefix(browseID, "VL") && !strings.HasPrefix(browseID, "PL") && browseID != "LM") {
			return
		}
		native := stripVLPrefix(browseID)
		if _, dup := seen[native]; dup {
			return
		}
		seen[native] = struct{}{}

		subtitle := card.Subtitle.text()
		plScope := v1.ScopeMine
		writable := true
		switch {
		case native == "LM":
			plScope = v1.ScopeLikes
			writable = true
		case strings.Contains(strings.ToLower(subtitle), "saved") || strings.HasPrefix(native, "RDCLAK"):
			plScope = v1.ScopeSaved
			writable = false
		}

		if scope != "" && scope != v1.ScopeAll && plScope != scope {
			return
		}

		items = append(items, v1.Playlist{
			ID:         v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, native)),
			Name:       card.Title.text(),
			Scope:      plScope,
			Writable:   writable,
			EntryCount: parseEntryCount(subtitle),
		})
	}

	for _, sec := range resp.sectionItems() {
		if sec.GridRenderer != nil {
			for _, item := range sec.GridRenderer.Items {
				addTwoRow(item.MusicTwoRowItemRenderer)
			}
		}
		if sec.MusicCarouselShelfRenderer != nil {
			for _, c := range sec.MusicCarouselShelfRenderer.Contents {
				addTwoRow(c.MusicTwoRowItemRenderer)
			}
		}
	}

	return slicePage(items, offset, page.Limit), nil
}

func (p *Provider) Tracks(ctx context.Context, playlistID v1.ID, page v1.PageRequest) (v1.Page[v1.PlaylistEntry], error) {
	_, native, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": ensureVLPrefix(native),
	}, &resp); err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	entries := extractPlaylistEntries(&resp)
	return slicePage(entries, offset, page.Limit), nil
}

func extractPlaylistEntries(resp *ytBrowseResponse) []v1.PlaylistEntry {
	var entries []v1.PlaylistEntry
	collectShelf := func(shelf *ytShelf) {
		if shelf == nil {
			return
		}
		for _, c := range shelf.Contents {
			item := c.MusicResponsiveListItemRenderer
			if item == nil {
				continue
			}
			tr, ok := item.toTrack()
			if !ok {
				continue
			}
			var entryID *v1.ID
			if setID := item.setVideoID(); setID != "" {
				eid := v1.ID(fmt.Sprintf("%s:entry:%s", ProviderID, setID))
				entryID = &eid
			}
			entries = append(entries, v1.PlaylistEntry{
				ID:    entryID,
				Track: tr,
			})
		}
	}

	for _, sec := range resp.sectionItems() {
		collectShelf(sec.MusicPlaylistShelfRenderer)
		collectShelf(sec.MusicShelfRenderer)
	}
	if resp.ContinuationContents != nil {
		collectShelf(resp.ContinuationContents.MusicPlaylistShelfContinuation)
		collectShelf(resp.ContinuationContents.MusicShelfContinuation)
	}
	return entries
}

func (p *Provider) FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error) {
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}
	if query.PlaylistID != nil {
		entries, err := p.Tracks(ctx, *query.PlaylistID, v1.PageRequest{Limit: 100})
		if err != nil {
			return v1.Page[v1.Membership]{}, err
		}
		var out []v1.Membership
		for _, e := range entries.Items {
			if e.Track.ID == query.TrackID {
				out = append(out, v1.Membership{
					Playlist: v1.Playlist{ID: *query.PlaylistID},
					EntryID:  e.ID,
					TrackID:  query.TrackID,
				})
				break
			}
		}
		return v1.NewPage(out, nil), nil
	}

	pls, err := p.Playlists(ctx, v1.ScopeAll, v1.PageRequest{Limit: 100})
	if err != nil {
		return v1.Page[v1.Membership]{}, err
	}
	var out []v1.Membership
	for _, pl := range pls.Items {
		entries, err := p.Tracks(ctx, pl.ID, v1.PageRequest{Limit: 100})
		if err != nil {
			continue
		}
		for _, e := range entries.Items {
			if e.Track.ID == query.TrackID {
				out = append(out, v1.Membership{
					Playlist: pl,
					EntryID:  e.ID,
					TrackID:  query.TrackID,
				})
				break
			}
		}
		if len(out) >= limit {
			break
		}
	}
	return v1.NewPage(out, nil), nil
}

func (p *Provider) Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error) {
	if err := p.requireSession(); err != nil {
		return v1.Page[v1.Like]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": "FEmusic_liked_videos",
	}, &resp); err != nil {
		return v1.Page[v1.Like]{}, err
	}

	entries := extractPlaylistEntries(&resp)
	likes := make([]v1.Like, 0, len(entries))
	for _, e := range entries {
		likes = append(likes, v1.Like{Track: e.Track})
	}
	return slicePage(likes, offset, page.Limit), nil
}

func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}

	var resp struct {
		PlaylistID string `json:"playlistId"`
	}
	err := p.postInnerTube(ctx, "/youtubei/v1/playlist/create", map[string]any{
		"title":         name,
		"privacyStatus": "PRIVATE",
	}, &resp)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if resp.PlaylistID == "" {
		return v1.WriteResult{}, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "ytmusic did not return a playlistId",
			Details: map[string]any{"provider": ProviderID},
		}
	}

	pid := v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, stripVLPrefix(resp.PlaylistID)))
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid}, nil
}

func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.WriteResult{}, err
	}
	_, pidNative, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
	if err != nil {
		return v1.WriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true, PlaylistID: &playlistID}, nil
	}

	err = p.postInnerTube(ctx, "/youtubei/v1/playlist/delete", map[string]any{
		"playlistId": stripVLPrefix(pidNative),
	}, nil)
	if err != nil {
		return v1.WriteResult{}, err
	}
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &playlistID}, nil
}

func (p *Provider) SetPlaylistEntry(ctx context.Context, playlistID, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error) {
	batch, err := p.SetPlaylistEntries(ctx, playlistID, []v1.ID{trackID}, present, options)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if len(batch.Items) == 0 {
		return v1.WriteResult{DryRun: options.DryRun, PlaylistID: &playlistID, TrackID: &trackID}, nil
	}
	return batch.Items[0], nil
}

// SetPlaylistEntries uses YouTube Music's native batch edit_playlist endpoint.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.BatchWriteResult{}, err
	}
	_, pidNative, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
	if err != nil {
		return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}

	nativeTrackIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		_, nid, err := v1.ParseID(string(tid), v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
		}
		nativeTrackIDs = append(nativeTrackIDs, nid)
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			pid := playlistID
			items = append(items, v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, PlaylistID: &pid, TrackID: &t})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	if len(nativeTrackIDs) == 0 {
		return v1.NewBatchWriteResult(nil), nil
	}

	// For removals, look up playlistSetVideoId values when available so InnerTube
	// can remove exact playlist entries.
	setIDByTrack := map[v1.ID]string{}
	if !present {
		if existing, err := p.Tracks(ctx, playlistID, v1.PageRequest{Limit: 1000}); err == nil {
			for _, e := range existing.Items {
				if e.ID != nil {
					if _, setNative, parseErr := v1.ParseID(string(*e.ID), v1.EntryKind); parseErr == nil {
						setIDByTrack[e.Track.ID] = setNative
					}
				}
			}
		}
	}

	actions := make([]map[string]any, 0, len(nativeTrackIDs))
	for i, nid := range nativeTrackIDs {
		if present {
			actions = append(actions, map[string]any{
				"action":       "ACTION_ADD_VIDEO",
				"addedVideoId": nid,
				"dedupeOption": "DEDUPE_OPTION_SKIP",
			})
		} else {
			act := map[string]any{
				"action":         "ACTION_REMOVE_VIDEO",
				"removedVideoId": nid,
			}
			if setID := setIDByTrack[trackIDs[i]]; setID != "" {
				act["setVideoId"] = setID
			}
			actions = append(actions, act)
		}
	}

	err = p.postInnerTube(ctx, "/youtubei/v1/browse/edit_playlist", map[string]any{
		"playlistId": stripVLPrefix(pidNative),
		"actions":    actions,
	}, nil)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}

	items := make([]v1.WriteResult, 0, len(trackIDs))
	for _, tid := range trackIDs {
		t := tid
		pid := playlistID
		would := true
		items = append(items, v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid, TrackID: &t})
	}
	return v1.NewBatchWriteResult(items), nil
}

func (p *Provider) SetLiked(ctx context.Context, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.WriteResult{}, err
	}
	_, nid, err := v1.ParseID(string(trackID), v1.TrackKind)
	if err != nil {
		return v1.WriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	if options.DryRun {
		return v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, TrackID: &trackID}, nil
	}

	path := "/youtubei/v1/like/removelike"
	if present {
		path = "/youtubei/v1/like/like"
	}
	err = p.postInnerTube(ctx, path, map[string]any{
		"target": map[string]any{"videoId": nid},
	}, nil)
	if err != nil {
		return v1.WriteResult{}, err
	}
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, TrackID: &trackID}, nil
}

func (p *Provider) SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	items := make([]v1.WriteResult, 0, len(trackIDs))
	for _, tid := range trackIDs {
		res, err := p.SetLiked(ctx, tid, present, options)
		if err != nil {
			t := tid
			var apiErr *v1.Error
			if vErr, ok := err.(*v1.Error); ok {
				apiErr = vErr
			} else {
				apiErr = &v1.Error{Code: v1.UpstreamCode, Message: err.Error()}
			}
			items = append(items, v1.WriteResult{DryRun: options.DryRun, TrackID: &t, Error: apiErr})
			continue
		}
		items = append(items, res)
	}
	return v1.NewBatchWriteResult(items), nil
}

package netease

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	var resp struct {
		More     bool `json:"more"`
		Playlist []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			UserID      int64  `json:"userId"`
			SpecialType int    `json:"specialType"`
			TrackCount  int    `json:"trackCount"`
		} `json:"playlist"`
	}
	err = p.postWeAPI(ctx, "/weapi/user/playlist", map[string]any{
		"uid":    uid,
		"limit":  page.Limit,
		"offset": offset,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	items := make([]v1.Playlist, 0, len(resp.Playlist))
	for _, pl := range resp.Playlist {
		plScope := v1.ScopeSaved
		writable := false
		if pl.UserID == uid {
			writable = true
			if pl.SpecialType == 5 {
				plScope = v1.ScopeLikes
			} else {
				plScope = v1.ScopeMine
			}
		}
		if scope != "" && scope != v1.ScopeAll && plScope != scope {
			continue
		}
		count := pl.TrackCount
		items = append(items, v1.Playlist{
			ID:         v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, pl.ID)),
			Name:       pl.Name,
			Scope:      plScope,
			Writable:   writable,
			EntryCount: &count,
		})
	}
	if len(items) > page.Limit {
		items = items[:page.Limit]
		token := strconv.Itoa(offset + len(items))
		return v1.NewPage(items, &token), nil
	}
	var next *string
	if resp.More && len(resp.Playlist) > 0 {
		token := strconv.Itoa(offset + len(resp.Playlist))
		next = &token
	}
	return v1.NewPage(items, next), nil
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

	var resp struct {
		Playlist struct {
			Tracks   []ncmSong `json:"tracks"`
			TrackIDs []struct {
				ID int64 `json:"id"`
			} `json:"trackIds"`
		} `json:"playlist"`
	}
	err = p.postWeAPI(ctx, "/weapi/v6/playlist/detail", map[string]any{
		"id": native,
		"n":  1000,
		"s":  0,
	}, &resp)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	songs := resp.Playlist.Tracks
	if len(resp.Playlist.TrackIDs) > len(songs) {
		end := offset + page.Limit
		if offset >= len(resp.Playlist.TrackIDs) {
			return v1.NewPage[v1.PlaylistEntry](nil, nil), nil
		}
		if end > len(resp.Playlist.TrackIDs) {
			end = len(resp.Playlist.TrackIDs)
		}
		batch := make([]string, 0, end-offset)
		for _, tid := range resp.Playlist.TrackIDs[offset:end] {
			batch = append(batch, strconv.FormatInt(tid.ID, 10))
		}
		detailed, err := p.fetchSongDetails(ctx, batch)
		if err != nil {
			return v1.Page[v1.PlaylistEntry]{}, err
		}
		entries := make([]v1.PlaylistEntry, 0, len(detailed))
		for _, s := range detailed {
			entries = append(entries, v1.PlaylistEntry{Track: s.toTrack()})
		}
		var next *string
		if end < len(resp.Playlist.TrackIDs) {
			token := strconv.Itoa(end)
			next = &token
		}
		return v1.NewPage(entries, next), nil
	}

	entries := make([]v1.PlaylistEntry, 0, len(songs))
	for _, s := range songs {
		entries = append(entries, v1.PlaylistEntry{Track: s.toTrack()})
	}
	return slicePage(entries, offset, page.Limit), nil
}

func (p *Provider) FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error) {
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
				out = append(out, v1.Membership{Playlist: pl, TrackID: query.TrackID})
				break
			}
		}
		if len(out) >= page.Limit {
			break
		}
	}
	return v1.NewPage(out, nil), nil
}

func (p *Provider) Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error) {
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	var resp struct {
		IDs []int64 `json:"ids"`
	}
	if err := p.postWeAPI(ctx, "/weapi/song/like/get", map[string]any{"uid": uid}, &resp); err != nil {
		return v1.Page[v1.Like]{}, err
	}
	if offset >= len(resp.IDs) {
		return v1.NewPage[v1.Like](nil, nil), nil
	}
	end := offset + page.Limit
	if end > len(resp.IDs) {
		end = len(resp.IDs)
	}
	batch := make([]string, 0, end-offset)
	for _, id := range resp.IDs[offset:end] {
		batch = append(batch, strconv.FormatInt(id, 10))
	}
	songs, err := p.fetchSongDetails(ctx, batch)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	likes := make([]v1.Like, 0, len(songs))
	for _, s := range songs {
		likes = append(likes, v1.Like{Track: s.toTrack()})
	}
	var next *string
	if end < len(resp.IDs) {
		token := strconv.Itoa(end)
		next = &token
	}
	return v1.NewPage(likes, next), nil
}

func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, err := p.currentUserID(ctx); err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}
	var resp struct {
		ID int64 `json:"id"`
	}
	err := p.postWeAPI(ctx, "/weapi/playlist/create", map[string]any{
		"name":    name,
		"privacy": 0,
		"type":    "NORMAL",
	}, &resp)
	if err != nil {
		return v1.WriteResult{}, err
	}
	pid := v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, resp.ID))
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid}, nil
}

func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, err := p.currentUserID(ctx); err != nil {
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
	err = p.postWeAPI(ctx, "/weapi/playlist/remove", map[string]any{
		"ids": "[" + pidNative + "]",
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

// SetPlaylistEntries uses Netease's native batch playlist track manipulation endpoint.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if _, err := p.currentUserID(ctx); err != nil {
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

	op := "del"
	if present {
		op = "add"
	}
	encodedIDs, _ := json.Marshal(nativeTrackIDs)
	err = p.postWeAPI(ctx, "/weapi/playlist/manipulate/tracks", map[string]any{
		"op":        op,
		"pid":       pidNative,
		"trackIds":  string(encodedIDs),
		"imme":      "true",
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
	if _, err := p.currentUserID(ctx); err != nil {
		return v1.WriteResult{}, err
	}
	_, nid, err := v1.ParseID(string(trackID), v1.TrackKind)
	if err != nil {
		return v1.WriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	if options.DryRun {
		return v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, TrackID: &trackID}, nil
	}
	err = p.postWeAPI(ctx, "/weapi/radio/like", map[string]any{
		"alg":     "itembased",
		"trackId": nid,
		"like":    present,
		"time":    3,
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

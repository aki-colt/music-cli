package qq

import (
	"context"
	"fmt"
	"strconv"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const qqLikesDirID = 201

func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	uin, err := p.requireUIN(ctx)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	var resp struct {
		Playlists []struct {
			DirID   int64  `json:"dirId"`
			TID     int64  `json:"tid"`
			DirName string `json:"dirName"`
			SongNum int    `json:"songNum"`
			UIN     string `json:"uin"`
		} `json:"v_playlist"`
	}
	err = p.callMusicu(ctx, "req_playlists", "music.musicasset.PlaylistBaseRead", "GetPlaylistByUin", map[string]any{
		"uin": uin,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	items := make([]v1.Playlist, 0, len(resp.Playlists))
	for _, pl := range resp.Playlists {
		plScope := v1.ScopeSaved
		writable := false
		if pl.UIN == "" || pl.UIN == uin {
			writable = true
			if pl.DirID == qqLikesDirID {
				plScope = v1.ScopeLikes
			} else {
				plScope = v1.ScopeMine
			}
		}
		if scope != "" && scope != v1.ScopeAll && plScope != scope {
			continue
		}
		nativeID := strconv.FormatInt(pl.TID, 10)
		if pl.TID <= 0 {
			nativeID = strconv.FormatInt(pl.DirID, 10)
		}
		count := pl.SongNum
		items = append(items, v1.Playlist{
			ID:         v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, nativeID)),
			Name:       pl.DirName,
			Scope:      plScope,
			Writable:   writable,
			EntryCount: &count,
		})
	}
	return slicePage(items, offset, limit), nil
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
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	param := map[string]any{
		"song_begin":   offset,
		"song_num":     limit,
		"onlysonglist": 0,
	}
	if native == strconv.Itoa(qqLikesDirID) {
		uin, err := p.requireUIN(ctx)
		if err != nil {
			return v1.Page[v1.PlaylistEntry]{}, err
		}
		param["dirid"] = qqLikesDirID
		param["uin"] = uin
	} else {
		var disstid any = native
		if numID, parseErr := strconv.ParseInt(native, 10, 64); parseErr == nil {
			disstid = numID
		}
		param["disstid"] = disstid
	}

	var resp struct {
		TotalSongNum int      `json:"total_song_num"`
		SongList     []qqSong `json:"songlist"`
	}
	err = p.callMusicu(ctx, "req_tracks", "music.srfDissInfo.aiDissInfo", "uniform_get_Dissinfo", param, &resp)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	entries := make([]v1.PlaylistEntry, 0, len(resp.SongList))
	for _, s := range resp.SongList {
		entries = append(entries, v1.PlaylistEntry{Track: s.toTrack()})
	}
	if len(entries) > limit {
		entries = entries[:limit]
	}
	var next *string
	if offset+len(entries) < resp.TotalSongNum && len(entries) > 0 {
		token := strconv.Itoa(offset + len(entries))
		next = &token
	}
	return v1.NewPage(entries, next), nil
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
		if len(out) >= limit {
			break
		}
	}
	return v1.NewPage(out, nil), nil
}

func (p *Provider) Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error) {
	uin, err := p.requireUIN(ctx)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	var resp struct {
		TotalSongNum int      `json:"total_song_num"`
		SongList     []qqSong `json:"songlist"`
	}
	err = p.callMusicu(ctx, "req_likes", "music.srfDissInfo.aiDissInfo", "uniform_get_Dissinfo", map[string]any{
		"dirid":        qqLikesDirID,
		"uin":          uin,
		"song_begin":   offset,
		"song_num":     limit,
		"onlysonglist": 0,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}

	likes := make([]v1.Like, 0, len(resp.SongList))
	for _, s := range resp.SongList {
		likes = append(likes, v1.Like{Track: s.toTrack()})
	}
	if len(likes) > limit {
		likes = likes[:limit]
	}
	var next *string
	if offset+len(likes) < resp.TotalSongNum && len(likes) > 0 {
		token := strconv.Itoa(offset + len(likes))
		next = &token
	}
	return v1.NewPage(likes, next), nil
}

func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, err := p.requireUIN(ctx); err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}
	var resp struct {
		TID   int64 `json:"tid"`
		DirID int64 `json:"dirId"`
	}
	err := p.callMusicu(ctx, "req_create", "music.musicasset.PlaylistBaseWrite", "AddPlaylist", map[string]any{
		"dirName": name,
	}, &resp)
	if err != nil {
		return v1.WriteResult{}, err
	}
	idVal := resp.TID
	if idVal <= 0 {
		idVal = resp.DirID
	}
	pid := v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, idVal))
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid}, nil
}

func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, err := p.requireUIN(ctx); err != nil {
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
	var dirParam any = pidNative
	if numID, parseErr := strconv.ParseInt(pidNative, 10, 64); parseErr == nil {
		dirParam = numID
	}
	err = p.callMusicu(ctx, "req_delete", "music.musicasset.PlaylistBaseWrite", "DelPlaylist", map[string]any{
		"dirId": dirParam,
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

// SetPlaylistEntries uses QQ Music's batch playlist songlist mutation RPC.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if _, err := p.requireUIN(ctx); err != nil {
		return v1.BatchWriteResult{}, err
	}
	_, pidNative, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
	if err != nil {
		return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}

	songInfos := make([]map[string]any, 0, len(trackIDs))
	for _, tid := range trackIDs {
		_, nid, err := v1.ParseID(string(tid), v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
		}
		songInfos = append(songInfos, buildSongInfoParam(nid))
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

	method := "DelSonglist"
	if present {
		method = "AddSonglist"
	}
	var dirParam any = pidNative
	if numID, parseErr := strconv.ParseInt(pidNative, 10, 64); parseErr == nil {
		dirParam = numID
	}
	err = p.callMusicu(ctx, "req_mutate", "music.musicasset.PlaylistDetailWrite", method, map[string]any{
		"dirId":      dirParam,
		"v_songInfo": songInfos,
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
	batch, err := p.SetLikedBatch(ctx, []v1.ID{trackID}, present, options)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if len(batch.Items) == 0 {
		return v1.WriteResult{DryRun: options.DryRun, TrackID: &trackID}, nil
	}
	return batch.Items[0], nil
}

// SetLikedBatch updates QQ Music's favorites playlist (dirId 201) in a single RPC call.
func (p *Provider) SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if _, err := p.requireUIN(ctx); err != nil {
		return v1.BatchWriteResult{}, err
	}
	songInfos := make([]map[string]any, 0, len(trackIDs))
	for _, tid := range trackIDs {
		_, nid, err := v1.ParseID(string(tid), v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
		}
		songInfos = append(songInfos, buildSongInfoParam(nid))
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			items = append(items, v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, TrackID: &t})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	method := "DelSonglist"
	if present {
		method = "AddSonglist"
	}
	err := p.callMusicu(ctx, "req_like", "music.musicasset.PlaylistDetailWrite", method, map[string]any{
		"dirId":      qqLikesDirID,
		"v_songInfo": songInfos,
	}, nil)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}

	items := make([]v1.WriteResult, 0, len(trackIDs))
	for _, tid := range trackIDs {
		t := tid
		would := true
		items = append(items, v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, TrackID: &t})
	}
	return v1.NewBatchWriteResult(items), nil
}

func buildSongInfoParam(nativeID string) map[string]any {
	if numID, err := strconv.ParseInt(nativeID, 10, 64); err == nil && numID > 0 {
		return map[string]any{"songType": 0, "songId": numID}
	}
	return map[string]any{"songType": 0, "songMid": nativeID}
}

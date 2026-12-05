package subsonic

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type subsonicPlaylist struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Owner     string         `json:"owner"`
	Public    bool           `json:"public"`
	SongCount int            `json:"songCount"`
	Duration  int64          `json:"duration"`
	Entry     []subsonicSong `json:"entry"`
}

func (pl subsonicPlaylist) toPlaylist(currentUser string) v1.Playlist {
	scope := v1.ScopeSaved
	writable := false
	if pl.Owner != "" && pl.Owner == currentUser {
		scope = v1.ScopeMine
		writable = true
	}
	count := pl.SongCount
	return v1.Playlist{
		ID:         v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, pl.ID)),
		Name:       pl.Name,
		Scope:      scope,
		Writable:   writable,
		EntryCount: &count,
	}
}

// Playlists lists playlists via /rest/getPlaylists.view.
func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	_, currentUser, _, err := p.requireConfig()
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	var resp struct {
		Playlists struct {
			Playlist []subsonicPlaylist `json:"playlist"`
		} `json:"playlists"`
	}
	if err := p.call(ctx, "getPlaylists", nil, &resp); err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	items := make([]v1.Playlist, 0, len(resp.Playlists.Playlist))
	for _, raw := range resp.Playlists.Playlist {
		pl := raw.toPlaylist(currentUser)
		if scope != "" && scope != v1.ScopeAll && pl.Scope != scope {
			continue
		}
		items = append(items, pl)
	}
	return slicePage(items, offset, page.Limit), nil
}

// Tracks fetches playlist entries via /rest/getPlaylist.view with 0-based index entry IDs.
func (p *Provider) Tracks(ctx context.Context, playlistID v1.ID, page v1.PageRequest) (v1.Page[v1.PlaylistEntry], error) {
	pidNative, err := parseNativeID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	params := url.Values{}
	params.Set("id", pidNative)

	var resp struct {
		Playlist *subsonicPlaylist `json:"playlist"`
	}
	if err := p.call(ctx, "getPlaylist", params, &resp); err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}
	if resp.Playlist == nil {
		return v1.Page[v1.PlaylistEntry]{}, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "playlist not found",
			Details: map[string]any{"provider": ProviderID, "playlist_id": string(playlistID)},
		}
	}

	entries := make([]v1.PlaylistEntry, 0, len(resp.Playlist.Entry))
	for i, s := range resp.Playlist.Entry {
		eid := v1.ID(fmt.Sprintf("%s:entry:%d", ProviderID, i))
		entries = append(entries, v1.PlaylistEntry{
			ID:    &eid,
			Track: s.toTrack(),
		})
	}
	return slicePage(entries, offset, page.Limit), nil
}

// FindTrack scans a specific playlist or all accessible playlists for a track.
func (p *Provider) FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error) {
	if _, err := parseNativeID(query.TrackID, v1.TrackKind); err != nil {
		return v1.Page[v1.Membership]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Membership]{}, err
	}
	_, currentUser, _, err := p.requireConfig()
	if err != nil {
		return v1.Page[v1.Membership]{}, err
	}

	if query.PlaylistID != nil {
		pidNative, err := parseNativeID(*query.PlaylistID, v1.PlaylistKind)
		if err != nil {
			return v1.Page[v1.Membership]{}, err
		}
		params := url.Values{}
		params.Set("id", pidNative)

		var resp struct {
			Playlist *subsonicPlaylist `json:"playlist"`
		}
		if err := p.call(ctx, "getPlaylist", params, &resp); err != nil {
			return v1.Page[v1.Membership]{}, err
		}
		if resp.Playlist == nil {
			return v1.Page[v1.Membership]{}, &v1.Error{
				Code:    v1.NotFoundCode,
				Message: "playlist not found",
				Details: map[string]any{"provider": ProviderID, "playlist_id": string(*query.PlaylistID)},
			}
		}

		pl := resp.Playlist.toPlaylist(currentUser)
		var out []v1.Membership
		for i, s := range resp.Playlist.Entry {
			tr := s.toTrack()
			if tr.ID == query.TrackID {
				eid := v1.ID(fmt.Sprintf("%s:entry:%d", ProviderID, i))
				out = append(out, v1.Membership{
					Playlist: pl,
					EntryID:  &eid,
					TrackID:  query.TrackID,
				})
				break
			}
		}
		return slicePage(out, offset, page.Limit), nil
	}

	var listResp struct {
		Playlists struct {
			Playlist []subsonicPlaylist `json:"playlist"`
		} `json:"playlists"`
	}
	if err := p.call(ctx, "getPlaylists", nil, &listResp); err != nil {
		return v1.Page[v1.Membership]{}, err
	}

	var out []v1.Membership
	for _, raw := range listResp.Playlists.Playlist {
		params := url.Values{}
		params.Set("id", raw.ID)

		var detailResp struct {
			Playlist *subsonicPlaylist `json:"playlist"`
		}
		if err := p.call(ctx, "getPlaylist", params, &detailResp); err != nil || detailResp.Playlist == nil {
			continue
		}
		pl := detailResp.Playlist.toPlaylist(currentUser)
		for i, s := range detailResp.Playlist.Entry {
			if s.toTrack().ID == query.TrackID {
				eid := v1.ID(fmt.Sprintf("%s:entry:%d", ProviderID, i))
				out = append(out, v1.Membership{
					Playlist: pl,
					EntryID:  &eid,
					TrackID:  query.TrackID,
				})
				break
			}
		}
	}
	return slicePage(out, offset, page.Limit), nil
}

// Likes lists starred tracks via /rest/getStarred2.view.
func (p *Provider) Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}

	var resp struct {
		Starred2 struct {
			Song []subsonicSong `json:"song"`
		} `json:"starred2"`
	}
	if err := p.call(ctx, "getStarred2", nil, &resp); err != nil {
		return v1.Page[v1.Like]{}, err
	}

	likes := make([]v1.Like, 0, len(resp.Starred2.Song))
	for _, s := range resp.Starred2.Song {
		var likedAt *string
		if ts := strings.TrimSpace(s.Starred); ts != "" {
			likedAt = &ts
		}
		likes = append(likes, v1.Like{
			Track:   s.toTrack(),
			LikedAt: likedAt,
		})
	}
	return slicePage(likes, offset, page.Limit), nil
}

// CreatePlaylist creates a new playlist via /rest/createPlaylist.view.
func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, _, _, err := p.requireConfig(); err != nil {
		return v1.WriteResult{}, err
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return v1.WriteResult{}, &v1.Error{
			Code:    v1.InvalidArgumentCode,
			Message: "playlist name must not be empty",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}

	params := url.Values{}
	params.Set("name", trimmed)

	var resp struct {
		Playlist *subsonicPlaylist `json:"playlist"`
	}
	if err := p.call(ctx, "createPlaylist", params, &resp); err != nil {
		return v1.WriteResult{}, err
	}

	var pidPtr *v1.ID
	if resp.Playlist != nil && resp.Playlist.ID != "" {
		pid := v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, resp.Playlist.ID))
		pidPtr = &pid
	}
	would := true
	return v1.WriteResult{
		Changed:     true,
		WouldChange: &would,
		DryRun:      false,
		PlaylistID:  pidPtr,
	}, nil
}

// DeletePlaylist deletes a playlist via /rest/deletePlaylist.view.
func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, _, _, err := p.requireConfig(); err != nil {
		return v1.WriteResult{}, err
	}
	pidNative, err := parseNativeID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{
			Changed:     false,
			WouldChange: &would,
			DryRun:      true,
			PlaylistID:  &playlistID,
		}, nil
	}

	params := url.Values{}
	params.Set("id", pidNative)

	if err := p.call(ctx, "deletePlaylist", params, nil); err != nil {
		return v1.WriteResult{}, err
	}
	would := true
	return v1.WriteResult{
		Changed:     true,
		WouldChange: &would,
		DryRun:      false,
		PlaylistID:  &playlistID,
	}, nil
}

// SetPlaylistEntry adds or removes a single track in a playlist.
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

// SetPlaylistEntries adds or removes tracks in a playlist in a single
// /rest/updatePlaylist.view call.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if _, _, _, err := p.requireConfig(); err != nil {
		return v1.BatchWriteResult{}, err
	}
	pidNative, err := parseNativeID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}

	nativeTrackIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		nid, err := parseNativeID(tid, v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, err
		}
		nativeTrackIDs = append(nativeTrackIDs, nid)
	}
	if len(trackIDs) == 0 {
		return v1.NewBatchWriteResult(nil), nil
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			pid := playlistID
			items = append(items, v1.WriteResult{
				Changed:     false,
				WouldChange: nil,
				DryRun:      true,
				PlaylistID:  &pid,
				TrackID:     &t,
			})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	if present {
		params := url.Values{}
		params.Set("playlistId", pidNative)
		for _, nid := range nativeTrackIDs {
			params.Add("songIdToAdd", nid)
		}
		if err := p.call(ctx, "updatePlaylist", params, nil); err != nil {
			return v1.BatchWriteResult{}, err
		}
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			pid := playlistID
			would := true
			items = append(items, v1.WriteResult{
				Changed:     true,
				WouldChange: &would,
				DryRun:      false,
				PlaylistID:  &pid,
				TrackID:     &t,
			})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	// Remove path: fetch current playlist entries to map track IDs to 0-based indices.
	getParams := url.Values{}
	getParams.Set("id", pidNative)
	var plResp struct {
		Playlist *subsonicPlaylist `json:"playlist"`
	}
	if err := p.call(ctx, "getPlaylist", getParams, &plResp); err != nil {
		return v1.BatchWriteResult{}, err
	}
	if plResp.Playlist == nil {
		return v1.BatchWriteResult{}, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "playlist not found",
			Details: map[string]any{"provider": ProviderID, "playlist_id": string(playlistID)},
		}
	}

	targetSet := make(map[string]struct{}, len(nativeTrackIDs))
	for _, nid := range nativeTrackIDs {
		targetSet[nid] = struct{}{}
	}

	foundSet := make(map[string]bool, len(nativeTrackIDs))
	var indicesToRemove []int
	for idx, entry := range plResp.Playlist.Entry {
		if _, wanted := targetSet[entry.ID]; wanted {
			indicesToRemove = append(indicesToRemove, idx)
			foundSet[entry.ID] = true
		}
	}

	if len(indicesToRemove) > 0 {
		// Sort descending so index removals remain valid on any server implementation.
		sort.Sort(sort.Reverse(sort.IntSlice(indicesToRemove)))
		updParams := url.Values{}
		updParams.Set("playlistId", pidNative)
		for _, idx := range indicesToRemove {
			updParams.Add("songIndexToRemove", strconv.Itoa(idx))
		}
		if err := p.call(ctx, "updatePlaylist", updParams, nil); err != nil {
			return v1.BatchWriteResult{}, err
		}
	}

	items := make([]v1.WriteResult, 0, len(trackIDs))
	for i, tid := range trackIDs {
		t := tid
		pid := playlistID
		changed := foundSet[nativeTrackIDs[i]]
		would := changed
		items = append(items, v1.WriteResult{
			Changed:     changed,
			WouldChange: &would,
			DryRun:      false,
			PlaylistID:  &pid,
			TrackID:     &t,
		})
	}
	return v1.NewBatchWriteResult(items), nil
}

// SetLiked stars or unstars a single track.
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

// SetLikedBatch stars or unstars multiple tracks in a single /rest/star.view or
// /rest/unstar.view call.
func (p *Provider) SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if _, _, _, err := p.requireConfig(); err != nil {
		return v1.BatchWriteResult{}, err
	}

	nativeTrackIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		nid, err := parseNativeID(tid, v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, err
		}
		nativeTrackIDs = append(nativeTrackIDs, nid)
	}
	if len(trackIDs) == 0 {
		return v1.NewBatchWriteResult(nil), nil
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			items = append(items, v1.WriteResult{
				Changed:     false,
				WouldChange: nil,
				DryRun:      true,
				TrackID:     &t,
			})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	params := url.Values{}
	for _, nid := range nativeTrackIDs {
		params.Add("id", nid)
	}

	endpoint := "unstar"
	if present {
		endpoint = "star"
	}
	if err := p.call(ctx, endpoint, params, nil); err != nil {
		return v1.BatchWriteResult{}, err
	}

	items := make([]v1.WriteResult, 0, len(trackIDs))
	for _, tid := range trackIDs {
		t := tid
		would := true
		items = append(items, v1.WriteResult{
			Changed:     true,
			WouldChange: &would,
			DryRun:      false,
			TrackID:     &t,
		})
	}
	return v1.NewBatchWriteResult(items), nil
}

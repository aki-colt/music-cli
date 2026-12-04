package spotify

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const (
	maxPlaylistBatch = 100
	maxLikesBatch    = 50
)

func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	if scope == v1.ScopeLikes {
		return v1.NewPage[v1.Playlist](nil, nil), nil
	}
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))

	var resp struct {
		Items []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			Collaborative bool   `json:"collaborative"`
			Owner         struct {
				ID string `json:"id"`
			} `json:"owner"`
			Tracks struct {
				Total int `json:"total"`
			} `json:"tracks"`
		} `json:"items"`
		Total int    `json:"total"`
		Next  string `json:"next"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/me/playlists", params, nil, &resp); err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	items := make([]v1.Playlist, 0, len(resp.Items))
	for _, pl := range resp.Items {
		plScope := v1.ScopeSaved
		writable := pl.Collaborative
		if pl.Owner.ID == uid {
			plScope = v1.ScopeMine
			writable = true
		}
		if scope != "" && scope != v1.ScopeAll && plScope != scope {
			continue
		}
		count := pl.Tracks.Total
		items = append(items, v1.Playlist{
			ID:         v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, pl.ID)),
			Name:       pl.Name,
			Scope:      plScope,
			Writable:   writable,
			EntryCount: &count,
		})
	}

	var next *string
	if len(resp.Items) > 0 && (resp.Next != "" || offset+len(resp.Items) < resp.Total) {
		token := strconv.Itoa(offset + len(resp.Items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

func (p *Provider) Tracks(ctx context.Context, playlistID v1.ID, page v1.PageRequest) (v1.Page[v1.PlaylistEntry], error) {
	native, err := parseSpotifyID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}
	limit := clampLimit(page.Limit, 50, 100)

	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))

	var resp struct {
		Items []struct {
			AddedAt string   `json:"added_at"`
			Track   *spTrack `json:"track"`
		} `json:"items"`
		Total int    `json:"total"`
		Next  string `json:"next"`
	}
	path := fmt.Sprintf("/playlists/%s/tracks", url.PathEscape(native))
	if err := p.doJSON(ctx, http.MethodGet, path, params, nil, &resp); err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	entries := make([]v1.PlaylistEntry, 0, len(resp.Items))
	for _, item := range resp.Items {
		if item.Track == nil || item.Track.ID == "" || item.Track.IsLocal {
			continue
		}
		var addedAt *string
		if ts := strings.TrimSpace(item.AddedAt); ts != "" {
			addedAt = &ts
		}
		entries = append(entries, v1.PlaylistEntry{
			Track:   item.Track.toTrack(),
			AddedAt: addedAt,
		})
	}

	var next *string
	if len(resp.Items) > 0 && (resp.Next != "" || offset+len(resp.Items) < resp.Total) {
		token := strconv.Itoa(offset + len(resp.Items))
		next = &token
	}
	return v1.NewPage(entries, next), nil
}

func (p *Provider) FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error) {
	if _, err := parseSpotifyID(query.TrackID, v1.TrackKind); err != nil {
		return v1.Page[v1.Membership]{}, err
	}
	limit := clampLimit(page.Limit, 20, 100)

	if query.PlaylistID != nil {
		found, err := p.playlistContainsTrack(ctx, *query.PlaylistID, query.TrackID)
		if err != nil {
			return v1.Page[v1.Membership]{}, err
		}
		var out []v1.Membership
		if found {
			out = append(out, v1.Membership{
				Playlist: v1.Playlist{ID: *query.PlaylistID},
				TrackID:  query.TrackID,
			})
		}
		return v1.NewPage(out, nil), nil
	}

	var out []v1.Membership
	cursor := ""
	for {
		pls, err := p.Playlists(ctx, v1.ScopeAll, v1.PageRequest{Limit: 50, Cursor: cursor})
		if err != nil {
			return v1.Page[v1.Membership]{}, err
		}
		for _, pl := range pls.Items {
			found, err := p.playlistContainsTrack(ctx, pl.ID, query.TrackID)
			if err != nil {
				continue
			}
			if found {
				out = append(out, v1.Membership{Playlist: pl, TrackID: query.TrackID})
				if len(out) >= limit {
					return v1.NewPage(out, nil), nil
				}
			}
		}
		if pls.NextCursor == nil || *pls.NextCursor == "" {
			break
		}
		cursor = *pls.NextCursor
	}
	return v1.NewPage(out, nil), nil
}

func (p *Provider) playlistContainsTrack(ctx context.Context, playlistID, trackID v1.ID) (bool, error) {
	cursor := ""
	for {
		entries, err := p.Tracks(ctx, playlistID, v1.PageRequest{Limit: 100, Cursor: cursor})
		if err != nil {
			return false, err
		}
		for _, e := range entries.Items {
			if e.Track.ID == trackID {
				return true, nil
			}
		}
		if entries.NextCursor == nil || *entries.NextCursor == "" {
			return false, nil
		}
		cursor = *entries.NextCursor
	}
}

func (p *Provider) Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))

	var resp struct {
		Items []struct {
			AddedAt string   `json:"added_at"`
			Track   *spTrack `json:"track"`
		} `json:"items"`
		Total int    `json:"total"`
		Next  string `json:"next"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/me/tracks", params, nil, &resp); err != nil {
		return v1.Page[v1.Like]{}, err
	}

	likes := make([]v1.Like, 0, len(resp.Items))
	for _, item := range resp.Items {
		if item.Track == nil || item.Track.ID == "" {
			continue
		}
		var likedAt *string
		if ts := strings.TrimSpace(item.AddedAt); ts != "" {
			likedAt = &ts
		}
		likes = append(likes, v1.Like{
			Track:   item.Track.toTrack(),
			LikedAt: likedAt,
		})
	}

	var next *string
	if len(resp.Items) > 0 && (resp.Next != "" || offset+len(resp.Items) < resp.Total) {
		token := strconv.Itoa(offset + len(resp.Items))
		next = &token
	}
	return v1.NewPage(likes, next), nil
}

func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}

	var resp struct {
		ID string `json:"id"`
	}
	path := fmt.Sprintf("/users/%s/playlists", url.PathEscape(uid))
	err = p.doJSON(ctx, http.MethodPost, path, nil, map[string]any{
		"name":   name,
		"public": false,
	}, &resp)
	if err != nil {
		return v1.WriteResult{}, err
	}
	pid := v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, resp.ID))
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid}, nil
}

func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if err := p.requireToken(); err != nil {
		return v1.WriteResult{}, err
	}
	native, err := parseSpotifyID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true, PlaylistID: &playlistID}, nil
	}

	path := fmt.Sprintf("/playlists/%s/followers", url.PathEscape(native))
	if err := p.doJSON(ctx, http.MethodDelete, path, nil, nil, nil); err != nil {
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

// SetPlaylistEntries adds or removes tracks in chunks of 100 using Spotify's
// native playlist items endpoints.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if err := p.requireToken(); err != nil {
		return v1.BatchWriteResult{}, err
	}
	pidNative, err := parseSpotifyID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}

	nativeTrackIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		nid, err := parseSpotifyID(tid, v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, err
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

	path := fmt.Sprintf("/playlists/%s/tracks", url.PathEscape(pidNative))
	items := make([]v1.WriteResult, 0, len(trackIDs))
	for start := 0; start < len(nativeTrackIDs); start += maxPlaylistBatch {
		end := start + maxPlaylistBatch
		if end > len(nativeTrackIDs) {
			end = len(nativeTrackIDs)
		}
		chunk := nativeTrackIDs[start:end]

		var callErr error
		if present {
			uris := make([]string, 0, len(chunk))
			for _, nid := range chunk {
				uris = append(uris, "spotify:track:"+nid)
			}
			callErr = p.doJSON(ctx, http.MethodPost, path, nil, map[string]any{"uris": uris}, nil)
		} else {
			tracks := make([]map[string]string, 0, len(chunk))
			for _, nid := range chunk {
				tracks = append(tracks, map[string]string{"uri": "spotify:track:" + nid})
			}
			callErr = p.doJSON(ctx, http.MethodDelete, path, nil, map[string]any{"tracks": tracks}, nil)
		}
		if callErr != nil {
			return v1.BatchWriteResult{}, callErr
		}

		for _, tid := range trackIDs[start:end] {
			t := tid
			pid := playlistID
			would := true
			items = append(items, v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid, TrackID: &t})
		}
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

// SetLikedBatch saves or removes liked tracks in chunks of 50 using Spotify's
// native /me/tracks endpoints.
func (p *Provider) SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if err := p.requireToken(); err != nil {
		return v1.BatchWriteResult{}, err
	}

	nativeTrackIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		nid, err := parseSpotifyID(tid, v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, err
		}
		nativeTrackIDs = append(nativeTrackIDs, nid)
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			items = append(items, v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, TrackID: &t})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	method := http.MethodDelete
	if present {
		method = http.MethodPut
	}

	items := make([]v1.WriteResult, 0, len(trackIDs))
	for start := 0; start < len(nativeTrackIDs); start += maxLikesBatch {
		end := start + maxLikesBatch
		if end > len(nativeTrackIDs) {
			end = len(nativeTrackIDs)
		}
		chunk := nativeTrackIDs[start:end]
		if err := p.doJSON(ctx, method, "/me/tracks", nil, map[string]any{"ids": chunk}, nil); err != nil {
			return v1.BatchWriteResult{}, err
		}
		for _, tid := range trackIDs[start:end] {
			t := tid
			would := true
			items = append(items, v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, TrackID: &t})
		}
	}
	return v1.NewBatchWriteResult(items), nil
}

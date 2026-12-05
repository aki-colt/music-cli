package bilibili

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type biliFavFolder struct {
	ID         int64  `json:"id"`
	FID        int64  `json:"fid"`
	Mid        int64  `json:"mid"`
	Attr       int    `json:"attr"`
	Title      string `json:"title"`
	MediaCount int    `json:"media_count"`
}

func (p *Provider) fetchFavFolders(ctx context.Context, mid int64) ([]biliFavFolder, error) {
	params := url.Values{}
	params.Set("up_mid", strconv.FormatInt(mid, 10))
	var resp struct {
		Count int             `json:"count"`
		List  []biliFavFolder `json:"list"`
	}
	if err := p.getAPIJSON(ctx, "/x/v3/fav/folder/created/list-all", params, &resp); err != nil {
		return nil, err
	}
	return resp.List, nil
}

func defaultFolderIndex(folders []biliFavFolder) int {
	if len(folders) == 0 {
		return -1
	}
	for i, f := range folders {
		if (f.Attr & 1) == 0 {
			return i
		}
	}
	return 0
}

func (p *Provider) defaultFavFolderID(ctx context.Context, mid int64) (int64, error) {
	folders, err := p.fetchFavFolders(ctx, mid)
	if err != nil {
		return 0, err
	}
	idx := defaultFolderIndex(folders)
	if idx < 0 {
		return 0, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "no bilibili favorites folder found",
			Details: map[string]any{"provider": ProviderID},
		}
	}
	return folders[idx].ID, nil
}

// Playlists lists the user's Bilibili favorites folders.
func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	mid, err := p.requireMID(ctx)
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

	folders, err := p.fetchFavFolders(ctx, mid)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	defIdx := defaultFolderIndex(folders)

	items := make([]v1.Playlist, 0, len(folders))
	for i, f := range folders {
		plScope := v1.ScopeMine
		if i == defIdx {
			plScope = v1.ScopeLikes
		}
		if scope != "" && scope != v1.ScopeAll && plScope != scope {
			continue
		}
		count := f.MediaCount
		items = append(items, v1.Playlist{
			ID:         v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, f.ID)),
			Name:       cleanBiliText(f.Title),
			Scope:      plScope,
			Writable:   true,
			EntryCount: &count,
		})
	}
	return slicePage(items, offset, limit), nil
}

type biliFavMedia struct {
	ID       int64     `json:"id"`
	BVID     string    `json:"bvid"`
	Title    string    `json:"title"`
	Duration int64     `json:"duration"`
	Upper    biliOwner `json:"upper"`
	FavTime  int64     `json:"fav_time"`
	PubTime  int64     `json:"pubtime"`
}

func (m biliFavMedia) toEntry() v1.PlaylistEntry {
	artists := make([]v1.NameRef, 0, 1)
	if name := cleanBiliText(m.Upper.Name); name != "" || m.Upper.Mid > 0 {
		var refID *v1.ID
		if m.Upper.Mid > 0 {
			id := v1.ID(fmt.Sprintf("%s:artist:%d", ProviderID, m.Upper.Mid))
			refID = &id
		}
		artists = append(artists, v1.NameRef{ID: refID, Name: name})
	}

	var dur *int64
	if m.Duration > 0 {
		ms := m.Duration * 1000
		dur = &ms
	}

	var releaseDate *string
	if m.PubTime > 0 {
		d := time.Unix(m.PubTime, 0).UTC().Format("2006-01-02")
		releaseDate = &d
	}

	var addedAt *string
	if m.FavTime > 0 {
		t := time.Unix(m.FavTime, 0).UTC().Format(time.RFC3339)
		addedAt = &t
	}

	return v1.PlaylistEntry{
		Track: v1.Track{
			ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, strings.TrimSpace(m.BVID))),
			Title:       cleanBiliText(m.Title),
			Artists:     artists,
			DurationMS:  dur,
			ReleaseDate: releaseDate,
		},
		AddedAt: addedAt,
	}
}

// Tracks lists media items inside a Bilibili favorites folder.
func (p *Provider) Tracks(ctx context.Context, playlistID v1.ID, page v1.PageRequest) (v1.Page[v1.PlaylistEntry], error) {
	if _, err := p.requireMID(ctx); err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}
	_, mediaID, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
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
	pageNum := offset/limit + 1

	params := url.Values{}
	params.Set("media_id", mediaID)
	params.Set("pn", strconv.Itoa(pageNum))
	params.Set("ps", strconv.Itoa(limit))
	params.Set("platform", "web")

	var resp struct {
		Info struct {
			MediaCount int `json:"media_count"`
		} `json:"info"`
		Medias  []biliFavMedia `json:"medias"`
		HasMore bool           `json:"has_more"`
	}
	if err := p.getAPIJSON(ctx, "/x/v3/fav/resource/list", params, &resp); err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	entries := make([]v1.PlaylistEntry, 0, len(resp.Medias))
	for _, m := range resp.Medias {
		if strings.TrimSpace(m.BVID) == "" {
			continue
		}
		entries = append(entries, m.toEntry())
	}

	var next *string
	if len(entries) > 0 && (resp.HasMore || offset+len(entries) < resp.Info.MediaCount) {
		token := strconv.Itoa(offset + len(entries))
		next = &token
	}
	return v1.NewPage(entries, next), nil
}

// FindTrack scans a specific favorites folder or all user favorites folders for trackID.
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

// Likes reads the user's default Bilibili favorites folder.
func (p *Provider) Likes(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Like], error) {
	mid, err := p.requireMID(ctx)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	folders, err := p.fetchFavFolders(ctx, mid)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	idx := defaultFolderIndex(folders)
	if idx < 0 {
		return v1.NewPage[v1.Like](nil, nil), nil
	}
	defaultID := v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, folders[idx].ID))
	entries, err := p.Tracks(ctx, defaultID, page)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	likes := make([]v1.Like, 0, len(entries.Items))
	for _, e := range entries.Items {
		likes = append(likes, v1.Like{
			Track:   e.Track,
			LikedAt: e.AddedAt,
		})
	}
	return v1.NewPage(likes, entries.NextCursor), nil
}

// CreatePlaylist creates a new private Bilibili favorites folder.
func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, err := p.requireMID(ctx); err != nil {
		return v1.WriteResult{}, err
	}
	csrf, err := p.requireCSRF()
	if err != nil {
		return v1.WriteResult{}, err
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}

	form := url.Values{}
	form.Set("title", name)
	form.Set("intro", "")
	form.Set("privacy", "1")
	form.Set("csrf", csrf)

	var resp struct {
		ID int64 `json:"id"`
	}
	if err := p.postAPIForm(ctx, "/x/v3/fav/folder/add", form, &resp); err != nil {
		return v1.WriteResult{}, err
	}
	pid := v1.ID(fmt.Sprintf("%s:playlist:%d", ProviderID, resp.ID))
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid}, nil
}

// DeletePlaylist deletes a Bilibili favorites folder.
func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if _, err := p.requireMID(ctx); err != nil {
		return v1.WriteResult{}, err
	}
	csrf, err := p.requireCSRF()
	if err != nil {
		return v1.WriteResult{}, err
	}
	_, mediaID, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
	if err != nil {
		return v1.WriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true, PlaylistID: &playlistID}, nil
	}

	form := url.Values{}
	form.Set("media_ids", mediaID)
	form.Set("csrf", csrf)

	if err := p.postAPIForm(ctx, "/x/v3/fav/folder/del", form, nil); err != nil {
		return v1.WriteResult{}, err
	}
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &playlistID}, nil
}

// SetPlaylistEntry adds or removes a single track in a Bilibili favorites folder.
func (p *Provider) SetPlaylistEntry(ctx context.Context, playlistID, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error) {
	batch, err := p.SetPlaylistEntries(ctx, playlistID, []v1.ID{trackID}, present, options)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if len(batch.Items) == 0 {
		return v1.WriteResult{DryRun: options.DryRun, PlaylistID: &playlistID, TrackID: &trackID}, nil
	}
	if batch.Items[0].Error != nil {
		return v1.WriteResult{}, batch.Items[0].Error
	}
	return batch.Items[0], nil
}

// SetPlaylistEntries adds or removes tracks in a Bilibili favorites folder via /x/v3/fav/resource/deal.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if _, err := p.requireMID(ctx); err != nil {
		return v1.BatchWriteResult{}, err
	}
	csrf, err := p.requireCSRF()
	if err != nil {
		return v1.BatchWriteResult{}, err
	}
	_, folderID, err := v1.ParseID(string(playlistID), v1.PlaylistKind)
	if err != nil {
		return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}

	nativeBVIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		_, bvid, err := v1.ParseID(string(tid), v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
		}
		nativeBVIDs = append(nativeBVIDs, bvid)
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

	return p.mutateFavFolder(ctx, folderID, &playlistID, trackIDs, nativeBVIDs, present, csrf), nil
}

// SetLiked adds or removes a track in the user's default Bilibili favorites folder.
func (p *Provider) SetLiked(ctx context.Context, trackID v1.ID, present bool, options v1.WriteOptions) (v1.WriteResult, error) {
	batch, err := p.SetLikedBatch(ctx, []v1.ID{trackID}, present, options)
	if err != nil {
		return v1.WriteResult{}, err
	}
	if len(batch.Items) == 0 {
		return v1.WriteResult{DryRun: options.DryRun, TrackID: &trackID}, nil
	}
	if batch.Items[0].Error != nil {
		return v1.WriteResult{}, batch.Items[0].Error
	}
	return batch.Items[0], nil
}

// SetLikedBatch adds or removes tracks in the user's default Bilibili favorites folder.
func (p *Provider) SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	mid, err := p.requireMID(ctx)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}
	csrf, err := p.requireCSRF()
	if err != nil {
		return v1.BatchWriteResult{}, err
	}

	nativeBVIDs := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		_, bvid, err := v1.ParseID(string(tid), v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
		}
		nativeBVIDs = append(nativeBVIDs, bvid)
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			items = append(items, v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, TrackID: &t})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	folderID, err := p.defaultFavFolderID(ctx, mid)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}
	return p.mutateFavFolder(ctx, strconv.FormatInt(folderID, 10), nil, trackIDs, nativeBVIDs, present, csrf), nil
}

func (p *Provider) mutateFavFolder(
	ctx context.Context,
	folderID string,
	playlistID *v1.ID,
	trackIDs []v1.ID,
	nativeBVIDs []string,
	present bool,
	csrf string,
) v1.BatchWriteResult {
	items := make([]v1.WriteResult, 0, len(trackIDs))
	for i, tid := range trackIDs {
		t := tid
		var pid *v1.ID
		if playlistID != nil {
			cp := *playlistID
			pid = &cp
		}
		aid, err := p.resolveAID(ctx, nativeBVIDs[i])
		if err != nil {
			items = append(items, v1.WriteResult{PlaylistID: pid, TrackID: &t, Error: toV1Error(err)})
			continue
		}

		form := url.Values{}
		form.Set("rid", strconv.FormatInt(aid, 10))
		form.Set("type", "2")
		form.Set("csrf", csrf)
		if present {
			form.Set("add_media_ids", folderID)
		} else {
			form.Set("del_media_ids", folderID)
		}

		if err := p.postAPIForm(ctx, "/x/v3/fav/resource/deal", form, nil); err != nil {
			items = append(items, v1.WriteResult{PlaylistID: pid, TrackID: &t, Error: toV1Error(err)})
			continue
		}
		would := true
		items = append(items, v1.WriteResult{
			Changed:     true,
			WouldChange: &would,
			DryRun:      false,
			PlaylistID:  pid,
			TrackID:     &t,
		})
	}
	return v1.NewBatchWriteResult(items)
}

func (p *Provider) resolveAID(ctx context.Context, bvid string) (int64, error) {
	if num, err := strconv.ParseInt(bvid, 10, 64); err == nil && num > 0 {
		return num, nil
	}
	archive, err := p.fetchArchiveView(ctx, bvid)
	if err != nil {
		return 0, err
	}
	if archive.AID <= 0 {
		return 0, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "bilibili archive aid not found",
			Details: map[string]any{"provider": ProviderID, "bvid": bvid},
		}
	}
	return archive.AID, nil
}

func toV1Error(err error) *v1.Error {
	var v1Err *v1.Error
	if errors.As(err, &v1Err) {
		return v1Err
	}
	return &v1.Error{
		Code:    v1.UpstreamCode,
		Message: err.Error(),
		Details: map[string]any{"provider": ProviderID},
	}
}

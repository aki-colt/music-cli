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

func (p *Provider) Playlists(ctx context.Context, scope v1.PlaylistScope, page v1.PageRequest) (v1.Page[v1.Playlist], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

	var resp struct {
		Me struct {
			LibraryV3 struct {
				TotalCount int `json:"totalCount"`
				Items      []struct {
					Item struct {
						Data struct {
							Typename string `json:"__typename"`
							URI      string `json:"uri"`
							Name     string `json:"name"`
							OwnerV2  struct {
								Data struct {
									Username string `json:"username"`
									URI      string `json:"uri"`
								} `json:"data"`
							} `json:"ownerV2"`
							Content struct {
								TotalCount int `json:"totalCount"`
							} `json:"content"`
						} `json:"data"`
					} `json:"item"`
				} `json:"items"`
			} `json:"libraryV3"`
		} `json:"me"`
	}

	err = p.doPathfinder(ctx, true, opLibraryV3, hashLibraryV3, map[string]any{
		"filters":                      []string{"Playlists"},
		"order":                        nil,
		"textFilter":                   "",
		"limit":                        limit,
		"offset":                       offset,
		"flatten":                      false,
		"expandedFolders":              []any{},
		"folderUri":                    nil,
		"includeFoldersWhenFlattening": true,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Playlist]{}, err
	}

	lib := resp.Me.LibraryV3
	items := make([]v1.Playlist, 0, len(lib.Items))
	for _, entry := range lib.Items {
		d := entry.Item.Data
		nativeID := uriLastSegment(d.URI)
		if nativeID == "" || strings.TrimSpace(d.Name) == "" {
			continue
		}
		owner := strings.TrimSpace(d.OwnerV2.Data.Username)
		if owner == "" {
			owner = uriLastSegment(d.OwnerV2.Data.URI)
		}
		plScope := v1.ScopeSaved
		writable := false
		if owner == "" || owner == uid {
			plScope = v1.ScopeMine
			writable = true
		}
		if scope != "" && scope != v1.ScopeAll && plScope != scope {
			continue
		}
		count := d.Content.TotalCount
		items = append(items, v1.Playlist{
			ID:         v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, nativeID)),
			Name:       strings.TrimSpace(d.Name),
			Scope:      plScope,
			Writable:   writable,
			EntryCount: &count,
		})
	}

	var next *string
	if len(lib.Items) > 0 && offset+len(lib.Items) < lib.TotalCount {
		token := strconv.Itoa(offset + len(lib.Items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

type pfPlaylistContentsResp struct {
	PlaylistV2 struct {
		Content struct {
			TotalCount int `json:"totalCount"`
			Items      []struct {
				UID     string `json:"uid"`
				AddedAt *struct {
					ISOString string `json:"isoString"`
				} `json:"addedAt"`
				ItemV2 struct {
					Data pathfinderTrack `json:"data"`
				} `json:"itemV2"`
			} `json:"items"`
		} `json:"content"`
	} `json:"playlistV2"`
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

	var resp pfPlaylistContentsResp
	err = p.doPathfinder(ctx, false, opFetchPlaylistContents, hashFetchPlaylist, map[string]any{
		"uri":    "spotify:playlist:" + native,
		"offset": offset,
		"limit":  limit,
	}, &resp)
	if err != nil {
		return v1.Page[v1.PlaylistEntry]{}, err
	}

	content := resp.PlaylistV2.Content
	entries := make([]v1.PlaylistEntry, 0, len(content.Items))
	for _, it := range content.Items {
		tr, ok := it.ItemV2.Data.toTrack()
		if !ok {
			continue
		}
		var entryID *v1.ID
		if uid := strings.TrimSpace(it.UID); uid != "" {
			eid := v1.ID(fmt.Sprintf("%s:entry:%s", ProviderID, uid))
			entryID = &eid
		}
		var addedAt *string
		if it.AddedAt != nil && strings.TrimSpace(it.AddedAt.ISOString) != "" {
			ts := strings.TrimSpace(it.AddedAt.ISOString)
			addedAt = &ts
		}
		entries = append(entries, v1.PlaylistEntry{
			ID:      entryID,
			Track:   tr,
			AddedAt: addedAt,
		})
	}

	var next *string
	if len(content.Items) > 0 && offset+len(content.Items) < content.TotalCount {
		token := strconv.Itoa(offset + len(content.Items))
		next = &token
	}
	return v1.NewPage(entries, next), nil
}

func (p *Provider) FindTrack(ctx context.Context, query v1.FindTrack, page v1.PageRequest) (v1.Page[v1.Membership], error) {
	if _, err := parseSpotifyID(query.TrackID, v1.TrackKind); err != nil {
		return v1.Page[v1.Membership]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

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
					EntryID:  e.ID,
				})
				break
			}
		}
		return v1.NewPage(out, nil), nil
	}

	pls, err := p.Playlists(ctx, v1.ScopeAll, v1.PageRequest{Limit: 50})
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
					TrackID:  query.TrackID,
					EntryID:  e.ID,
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
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}
	limit := clampLimit(page.Limit, 20, 50)

	var resp struct {
		Me struct {
			Library struct {
				Tracks struct {
					TotalCount int `json:"totalCount"`
					Items      []struct {
						AddedAt *struct {
							ISOString string `json:"isoString"`
						} `json:"addedAt"`
						Track struct {
							URI  string          `json:"_uri"`
							Data pathfinderTrack `json:"data"`
						} `json:"track"`
					} `json:"items"`
				} `json:"tracks"`
			} `json:"library"`
		} `json:"me"`
	}
	err = p.doPathfinder(ctx, true, opFetchLibraryTracks, hashFetchLibraryTracks, map[string]any{
		"offset": offset,
		"limit":  limit,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Like]{}, err
	}

	trkPage := resp.Me.Library.Tracks
	items := make([]v1.Like, 0, len(trkPage.Items))
	for _, it := range trkPage.Items {
		if it.Track.Data.URI == "" && it.Track.URI != "" {
			it.Track.Data.URI = it.Track.URI
		}
		tr, ok := it.Track.Data.toTrack()
		if !ok {
			continue
		}
		var likedAt *string
		if it.AddedAt != nil && strings.TrimSpace(it.AddedAt.ISOString) != "" {
			ts := strings.TrimSpace(it.AddedAt.ISOString)
			likedAt = &ts
		}
		items = append(items, v1.Like{Track: tr, LikedAt: likedAt})
	}

	var next *string
	if len(trkPage.Items) > 0 && offset+len(trkPage.Items) < trkPage.TotalCount {
		token := strconv.Itoa(offset + len(trkPage.Items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

func (p *Provider) CreatePlaylist(ctx context.Context, name string, options v1.WriteOptions) (v1.WriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.WriteResult{}, err
	}
	if strings.TrimSpace(name) == "" {
		return v1.WriteResult{}, &v1.Error{Code: v1.InvalidArgumentCode, Message: "playlist name is required"}
	}
	if options.DryRun {
		would := true
		return v1.WriteResult{Changed: false, WouldChange: &would, DryRun: true}, nil
	}

	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.WriteResult{}, err
	}

	var created struct {
		URI string `json:"uri"`
	}
	err = p.doSpclient(ctx, http.MethodPost, "/playlist/v2/playlist", map[string]any{
		"ops": []map[string]any{
			{
				"kind": "UPDATE_LIST_ATTRIBUTES",
				"updateListAttributes": map[string]any{
					"newAttributes": map[string]any{
						"values": map[string]any{
							"name": strings.TrimSpace(name),
						},
					},
				},
			},
		},
	}, &created)
	if err != nil {
		return v1.WriteResult{}, err
	}
	nativeID := uriLastSegment(created.URI)
	if nativeID == "" {
		return v1.WriteResult{}, &v1.Error{Code: v1.UpstreamCode, Message: "spotify create playlist returned empty uri", Details: map[string]any{"provider": ProviderID}}
	}

	// Attach newly created playlist to user's rootlist so it appears in their library.
	rootPath := fmt.Sprintf("/playlist/v2/user/%s/rootlist/changes", url.PathEscape(uid))
	err = p.doSpclient(ctx, http.MethodPost, rootPath, map[string]any{
		"deltas": []map[string]any{
			{
				"ops": []map[string]any{
					{
						"kind": "ADD",
						"add": map[string]any{
							"items":   []map[string]any{{"uri": "spotify:playlist:" + nativeID}},
							"addLast": true,
						},
					},
				},
			},
		},
	}, nil)
	if err != nil {
		return v1.WriteResult{}, err
	}

	pid := v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, nativeID))
	would := true
	return v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, PlaylistID: &pid}, nil
}

func (p *Provider) DeletePlaylist(ctx context.Context, playlistID v1.ID, options v1.WriteOptions) (v1.WriteResult, error) {
	if err := p.requireSession(); err != nil {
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

	uid, err := p.currentUserID(ctx)
	if err != nil {
		return v1.WriteResult{}, err
	}
	rootPath := fmt.Sprintf("/playlist/v2/user/%s/rootlist/changes", url.PathEscape(uid))
	err = p.doSpclient(ctx, http.MethodPost, rootPath, map[string]any{
		"deltas": []map[string]any{
			{
				"ops": []map[string]any{
					{
						"kind": "REM",
						"rem": map[string]any{
							"items":      []map[string]any{{"uri": "spotify:playlist:" + native}},
							"itemsAsKey": true,
						},
					},
				},
			},
		},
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

// SetPlaylistEntries adds or removes tracks via Pathfinder addToPlaylist / removeFromPlaylist
// in batches of up to 100 items.
func (p *Provider) SetPlaylistEntries(ctx context.Context, playlistID v1.ID, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.BatchWriteResult{}, err
	}
	plNative, err := parseSpotifyID(playlistID, v1.PlaylistKind)
	if err != nil {
		return v1.BatchWriteResult{}, err
	}
	natives := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		n, err := parseSpotifyID(tid, v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, err
		}
		natives = append(natives, n)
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

	playlistURI := "spotify:playlist:" + plNative
	if present {
		for start := 0; start < len(natives); start += 100 {
			end := start + 100
			if end > len(natives) {
				end = len(natives)
			}
			uris := make([]string, 0, end-start)
			for _, n := range natives[start:end] {
				uris = append(uris, "spotify:track:"+n)
			}
			err := p.doPathfinder(ctx, true, opAddToPlaylist, hashMutatePlaylist, map[string]any{
				"playlistItemUris": uris,
				"playlistUri":      playlistURI,
				"newPosition": map[string]any{
					"moveType": "BOTTOM_OF_PLAYLIST",
					"fromUid":  nil,
				},
			}, nil)
			if err != nil {
				return v1.BatchWriteResult{}, err
			}
		}
	} else {
		// Pathfinder removeFromPlaylist requires item UIDs from fetchPlaylistContents.
		uidMap, err := p.collectPlaylistUIDs(ctx, plNative)
		if err != nil {
			return v1.BatchWriteResult{}, err
		}
		uids := make([]string, 0, len(natives))
		for _, n := range natives {
			if found, ok := uidMap[n]; ok {
				uids = append(uids, found...)
			}
		}
		for start := 0; start < len(uids); start += 100 {
			end := start + 100
			if end > len(uids) {
				end = len(uids)
			}
			err := p.doPathfinder(ctx, true, opRemoveFromPlaylist, hashMutatePlaylist, map[string]any{
				"playlistUri": playlistURI,
				"uids":        uids[start:end],
			}, nil)
			if err != nil {
				return v1.BatchWriteResult{}, err
			}
		}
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

func (p *Provider) collectPlaylistUIDs(ctx context.Context, plNative string) (map[string][]string, error) {
	out := map[string][]string{}
	offset := 0
	for {
		var resp pfPlaylistContentsResp
		err := p.doPathfinder(ctx, true, opFetchPlaylistContents, hashFetchPlaylist, map[string]any{
			"uri":    "spotify:playlist:" + plNative,
			"offset": offset,
			"limit":  100,
		}, &resp)
		if err != nil {
			return nil, err
		}
		items := resp.PlaylistV2.Content.Items
		for _, it := range items {
			tid := strings.TrimSpace(it.ItemV2.Data.ID)
			if tid == "" {
				tid = uriLastSegment(it.ItemV2.Data.URI)
			}
			if tid != "" && strings.TrimSpace(it.UID) != "" {
				out[tid] = append(out[tid], strings.TrimSpace(it.UID))
			}
		}
		offset += len(items)
		if len(items) == 0 || offset >= resp.PlaylistV2.Content.TotalCount {
			break
		}
	}
	return out, nil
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

// SetLikedBatch adds or removes tracks in the user's Liked Songs via Pathfinder
// addToLibrary / removeFromLibrary in batches of up to 50 items.
func (p *Provider) SetLikedBatch(ctx context.Context, trackIDs []v1.ID, present bool, options v1.WriteOptions) (v1.BatchWriteResult, error) {
	if err := p.requireSession(); err != nil {
		return v1.BatchWriteResult{}, err
	}
	natives := make([]string, 0, len(trackIDs))
	for _, tid := range trackIDs {
		n, err := parseSpotifyID(tid, v1.TrackKind)
		if err != nil {
			return v1.BatchWriteResult{}, err
		}
		natives = append(natives, n)
	}

	if options.DryRun {
		items := make([]v1.WriteResult, 0, len(trackIDs))
		for _, tid := range trackIDs {
			t := tid
			items = append(items, v1.WriteResult{Changed: false, WouldChange: nil, DryRun: true, TrackID: &t})
		}
		return v1.NewBatchWriteResult(items), nil
	}

	op := opRemoveFromLibrary
	if present {
		op = opAddToLibrary
	}
	for start := 0; start < len(natives); start += 50 {
		end := start + 50
		if end > len(natives) {
			end = len(natives)
		}
		uris := make([]string, 0, end-start)
		for _, n := range natives[start:end] {
			uris = append(uris, "spotify:track:"+n)
		}
		if err := p.doPathfinder(ctx, true, op, hashMutateLibrary, map[string]any{"libraryItemUris": uris}, nil); err != nil {
			return v1.BatchWriteResult{}, err
		}
	}

	items := make([]v1.WriteResult, 0, len(trackIDs))
	for _, tid := range trackIDs {
		t := tid
		would := true
		items = append(items, v1.WriteResult{Changed: true, WouldChange: &would, DryRun: false, TrackID: &t})
	}
	return v1.NewBatchWriteResult(items), nil
}

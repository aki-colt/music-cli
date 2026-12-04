package netease

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type ncmArtist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ncmAlbum struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ncmSong struct {
	ID          int64       `json:"id"`
	Name        string      `json:"name"`
	DT          int64       `json:"dt"`
	Duration    int64       `json:"duration"`
	PublishTime int64       `json:"publishTime"`
	AR          []ncmArtist `json:"ar"`
	Artists     []ncmArtist `json:"artists"`
	AL          *ncmAlbum   `json:"al"`
	Album       *ncmAlbum   `json:"album"`
}

func (s ncmSong) toTrack() v1.Track {
	artistsSrc := s.AR
	if len(artistsSrc) == 0 {
		artistsSrc = s.Artists
	}
	artists := make([]v1.NameRef, 0, len(artistsSrc))
	for _, a := range artistsSrc {
		var refID *v1.ID
		if a.ID > 0 {
			id := v1.ID(fmt.Sprintf("%s:artist:%d", ProviderID, a.ID))
			refID = &id
		}
		artists = append(artists, v1.NameRef{ID: refID, Name: a.Name})
	}

	albumSrc := s.AL
	if albumSrc == nil {
		albumSrc = s.Album
	}
	var album *v1.NameRef
	if albumSrc != nil && albumSrc.Name != "" {
		var aid *v1.ID
		if albumSrc.ID > 0 {
			id := v1.ID(fmt.Sprintf("%s:album:%d", ProviderID, albumSrc.ID))
			aid = &id
		}
		album = &v1.NameRef{ID: aid, Name: albumSrc.Name}
	}

	var dur *int64
	ms := s.DT
	if ms == 0 {
		ms = s.Duration
	}
	if ms > 0 {
		dur = &ms
	}

	var releaseDate *string
	if s.PublishTime > 0 {
		d := time.UnixMilli(s.PublishTime).UTC().Format("2006-01-02")
		releaseDate = &d
	}

	return v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%d", ProviderID, s.ID)),
		Title:       s.Name,
		Artists:     artists,
		Album:       album,
		DurationMS:  dur,
		ReleaseDate: releaseDate,
	}
}

func (p *Provider) Search(ctx context.Context, query v1.TrackSearchQuery, page v1.PageRequest) (v1.Page[v1.Track], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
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

	var resp struct {
		Result struct {
			Songs     []ncmSong `json:"songs"`
			SongCount int       `json:"songCount"`
		} `json:"result"`
	}
	err = p.postEAPI(ctx, "/eapi/cloudsearch/pc", map[string]any{
		"s":      keywords,
		"type":   1,
		"limit":  page.Limit,
		"offset": offset,
		"total":  true,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}

	items := make([]v1.Track, 0, len(resp.Result.Songs))
	for _, s := range resp.Result.Songs {
		items = append(items, s.toTrack())
	}
	var next *string
	if offset+len(items) < resp.Result.SongCount && len(items) > 0 {
		token := strconv.Itoa(offset + len(items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

func (p *Provider) Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error) {
	_, native, err := v1.ParseID(string(id), v1.TrackKind)
	if err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	songs, err := p.fetchSongDetails(ctx, []string{native})
	if err != nil {
		return v1.TrackDetails{}, err
	}
	if len(songs) == 0 {
		return v1.TrackDetails{}, &v1.Error{Code: v1.NotFoundCode, Message: "track not found", Details: map[string]any{"track_id": id}}
	}
	return v1.TrackDetails{
		Track:      songs[0].toTrack(),
		Categories: v1.NewLookup[v1.Category](v1.Unsupported),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

func (p *Provider) fetchSongDetails(ctx context.Context, nativeIDs []string) ([]ncmSong, error) {
	if len(nativeIDs) == 0 {
		return nil, nil
	}
	type idItem struct {
		ID string `json:"id"`
	}
	cList := make([]idItem, 0, len(nativeIDs))
	for _, nid := range nativeIDs {
		cList = append(cList, idItem{ID: nid})
	}
	cJSON, _ := json.Marshal(cList)

	var resp struct {
		Songs []ncmSong `json:"songs"`
	}
	err := p.postWeAPI(ctx, "/weapi/v3/song/detail", map[string]any{
		"c": string(cJSON),
	}, &resp)
	if err != nil {
		return nil, err
	}
	return resp.Songs, nil
}

func (p *Provider) Related(ctx context.Context, seed v1.ID, _ bool, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	_, native, err := v1.ParseID(string(seed), v1.TrackKind)
	if err != nil {
		return v1.Page[v1.Candidate]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	var resp struct {
		Songs []ncmSong `json:"songs"`
	}
	err = p.postWeAPI(ctx, "/weapi/v1/discovery/simiSong", map[string]any{
		"songid": native,
		"limit":  page.Limit,
		"offset": 0,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	items := make([]v1.Candidate, 0, len(resp.Songs))
	for _, s := range resp.Songs {
		items = append(items, v1.Candidate{
			Track:             s.toTrack(),
			MatchedCategories: []v1.Category{},
			Reason:            "netease.simi_song",
		})
	}
	if len(items) > page.Limit {
		items = items[:page.Limit]
	}
	return v1.NewPage(items, nil), nil
}

func (p *Provider) Recommend(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	if _, err := p.currentUserID(ctx); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	var resp struct {
		Data struct {
			DailySongs []struct {
				ncmSong
				Reason string `json:"reason"`
			} `json:"dailySongs"`
		} `json:"data"`
	}
	if err := p.postWeAPI(ctx, "/weapi/v3/discovery/recommend/songs", map[string]any{}, &resp); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	items := make([]v1.Candidate, 0, len(resp.Data.DailySongs))
	for _, s := range resp.Data.DailySongs {
		reason := s.Reason
		if reason == "" {
			reason = "netease.daily_recommend"
		}
		items = append(items, v1.Candidate{
			Track:             s.toTrack(),
			MatchedCategories: []v1.Category{},
			Reason:            reason,
		})
	}
	return slicePage(items, offset, page.Limit), nil
}

func parseOffsetCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, &v1.Error{Code: v1.InvalidCursorCode, Message: "invalid pagination cursor", Details: map[string]any{"cursor": cursor}}
	}
	return n, nil
}

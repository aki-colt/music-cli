package qq

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type qqSinger struct {
	ID   int64  `json:"id"`
	MID  string `json:"mid"`
	Name string `json:"name"`
}

type qqAlbum struct {
	ID   int64  `json:"id"`
	MID  string `json:"mid"`
	Name string `json:"name"`
}

type qqSong struct {
	ID         int64      `json:"id"`
	SongID     int64      `json:"songid"`
	MID        string     `json:"mid"`
	SongMID    string     `json:"songmid"`
	Name       string     `json:"name"`
	Title      string     `json:"title"`
	SongName   string     `json:"songname"`
	Interval   int64      `json:"interval"`
	TimePublic string     `json:"time_public"`
	Singer     []qqSinger `json:"singer"`
	Album      *qqAlbum   `json:"album"`
	AlbumID    int64      `json:"albumid"`
	AlbumMID   string     `json:"albummid"`
	AlbumName  string     `json:"albumname"`
}

func (s qqSong) nativeID() string {
	if s.MID != "" {
		return s.MID
	}
	if s.SongMID != "" {
		return s.SongMID
	}
	if s.ID > 0 {
		return strconv.FormatInt(s.ID, 10)
	}
	if s.SongID > 0 {
		return strconv.FormatInt(s.SongID, 10)
	}
	return ""
}

func (s qqSong) displayTitle() string {
	if s.Name != "" {
		return s.Name
	}
	if s.Title != "" {
		return s.Title
	}
	return s.SongName
}

func (s qqSong) toTrack() v1.Track {
	artists := make([]v1.NameRef, 0, len(s.Singer))
	for _, a := range s.Singer {
		var refID *v1.ID
		switch {
		case a.MID != "":
			id := v1.ID(fmt.Sprintf("%s:artist:%s", ProviderID, a.MID))
			refID = &id
		case a.ID > 0:
			id := v1.ID(fmt.Sprintf("%s:artist:%d", ProviderID, a.ID))
			refID = &id
		}
		artists = append(artists, v1.NameRef{ID: refID, Name: a.Name})
	}

	var album *v1.NameRef
	if s.Album != nil && s.Album.Name != "" {
		var aid *v1.ID
		switch {
		case s.Album.MID != "":
			id := v1.ID(fmt.Sprintf("%s:album:%s", ProviderID, s.Album.MID))
			aid = &id
		case s.Album.ID > 0:
			id := v1.ID(fmt.Sprintf("%s:album:%d", ProviderID, s.Album.ID))
			aid = &id
		}
		album = &v1.NameRef{ID: aid, Name: s.Album.Name}
	} else if s.AlbumName != "" {
		var aid *v1.ID
		switch {
		case s.AlbumMID != "":
			id := v1.ID(fmt.Sprintf("%s:album:%s", ProviderID, s.AlbumMID))
			aid = &id
		case s.AlbumID > 0:
			id := v1.ID(fmt.Sprintf("%s:album:%d", ProviderID, s.AlbumID))
			aid = &id
		}
		album = &v1.NameRef{ID: aid, Name: s.AlbumName}
	}

	var dur *int64
	if s.Interval > 0 {
		ms := s.Interval * 1000
		dur = &ms
	}

	var releaseDate *string
	if pub := strings.TrimSpace(s.TimePublic); pub != "" && pub != "0000-00-00" {
		releaseDate = &pub
	}

	return v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, s.nativeID())),
		Title:       s.displayTitle(),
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
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}
	pageNum := offset/limit + 1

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
		Body struct {
			Song struct {
				List []qqSong `json:"list"`
			} `json:"song"`
		} `json:"body"`
		Meta struct {
			Sum int `json:"sum"`
		} `json:"meta"`
	}
	err = p.callMusicu(ctx, "req_search", "music.search.SearchCgiService", "DoSearchForQQMusicDesktop", map[string]any{
		"query":        keywords,
		"search_type":  0,
		"num_per_page": limit,
		"page_num":     pageNum,
	}, &resp)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}

	items := make([]v1.Track, 0, len(resp.Body.Song.List))
	for _, s := range resp.Body.Song.List {
		items = append(items, s.toTrack())
	}
	var next *string
	if offset+len(items) < resp.Meta.Sum && len(items) > 0 {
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
	param := map[string]any{"song_mid": native}
	if numID, parseErr := strconv.ParseInt(native, 10, 64); parseErr == nil && numID > 0 {
		param = map[string]any{"song_id": numID}
	}

	var resp struct {
		TrackInfo qqSong `json:"track_info"`
	}
	if err := p.callMusicu(ctx, "req_detail", "music.pf_song_detail_svr", "get_song_detail_yqq", param, &resp); err != nil {
		return v1.TrackDetails{}, err
	}
	if resp.TrackInfo.nativeID() == "" && resp.TrackInfo.displayTitle() == "" {
		return v1.TrackDetails{}, &v1.Error{Code: v1.NotFoundCode, Message: "track not found", Details: map[string]any{"track_id": id}}
	}
	return v1.TrackDetails{
		Track:      resp.TrackInfo.toTrack(),
		Categories: v1.NewLookup[v1.Category](v1.Unsupported),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

func (p *Provider) Recommend(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	if _, err := p.requireUIN(ctx); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	var resp struct {
		Tracks []struct {
			qqSong
			Reason string `json:"reason"`
		} `json:"v_track"`
	}
	if err := p.callMusicu(ctx, "req_rec", "music.recommend.TrackRecommendSvr", "get_daily_recommend", map[string]any{
		"num": limit,
	}, &resp); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	items := make([]v1.Candidate, 0, len(resp.Tracks))
	for _, s := range resp.Tracks {
		reason := s.Reason
		if reason == "" {
			reason = "qq.daily_recommend"
		}
		items = append(items, v1.Candidate{
			Track:             s.toTrack(),
			MatchedCategories: []v1.Category{},
			Reason:            reason,
		})
	}
	return slicePage(items, offset, limit), nil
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

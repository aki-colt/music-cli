package bilibili

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

type biliOwner struct {
	Mid  int64  `json:"mid"`
	Name string `json:"name"`
}

type biliArchive struct {
	BVID     string    `json:"bvid"`
	AID      int64     `json:"aid"`
	Title    string    `json:"title"`
	Owner    biliOwner `json:"owner"`
	Duration int64     `json:"duration"`
	PubDate  int64     `json:"pubdate"`
}

func (a biliArchive) toTrack() v1.Track {
	artists := make([]v1.NameRef, 0, 1)
	if name := cleanBiliText(a.Owner.Name); name != "" || a.Owner.Mid > 0 {
		var refID *v1.ID
		if a.Owner.Mid > 0 {
			id := v1.ID(fmt.Sprintf("%s:artist:%d", ProviderID, a.Owner.Mid))
			refID = &id
		}
		artists = append(artists, v1.NameRef{ID: refID, Name: name})
	}

	var dur *int64
	if a.Duration > 0 {
		ms := a.Duration * 1000
		dur = &ms
	}

	var releaseDate *string
	if a.PubDate > 0 {
		d := time.Unix(a.PubDate, 0).UTC().Format("2006-01-02")
		releaseDate = &d
	}

	return v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, strings.TrimSpace(a.BVID))),
		Title:       cleanBiliText(a.Title),
		Artists:     artists,
		DurationMS:  dur,
		ReleaseDate: releaseDate,
	}
}

type biliSearchItem struct {
	BVID     string `json:"bvid"`
	AID      int64  `json:"aid"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Mid      int64  `json:"mid"`
	Duration string `json:"duration"`
	PubDate  int64  `json:"pubdate"`
}

func (s biliSearchItem) toTrack() v1.Track {
	artists := make([]v1.NameRef, 0, 1)
	if name := cleanBiliText(s.Author); name != "" || s.Mid > 0 {
		var refID *v1.ID
		if s.Mid > 0 {
			id := v1.ID(fmt.Sprintf("%s:artist:%d", ProviderID, s.Mid))
			refID = &id
		}
		artists = append(artists, v1.NameRef{ID: refID, Name: name})
	}

	var dur *int64
	if ms, ok := parseDurationMS(s.Duration); ok {
		dur = &ms
	}

	var releaseDate *string
	if s.PubDate > 0 {
		d := time.Unix(s.PubDate, 0).UTC().Format("2006-01-02")
		releaseDate = &d
	}

	return v1.Track{
		ID:          v1.ID(fmt.Sprintf("%s:track:%s", ProviderID, strings.TrimSpace(s.BVID))),
		Title:       cleanBiliText(s.Title),
		Artists:     artists,
		DurationMS:  dur,
		ReleaseDate: releaseDate,
	}
}

func cleanBiliText(raw string) string {
	stripped := htmlTagRe.ReplaceAllString(raw, "")
	return strings.TrimSpace(html.UnescapeString(stripped))
}

// parseDurationMS parses Bilibili duration strings like "MM:SS" or "HH:MM:SS" to milliseconds.
func parseDurationMS(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	parts := strings.Split(raw, ":")
	switch len(parts) {
	case 2:
		mins, err1 := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		secs, err2 := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err1 != nil || err2 != nil || mins < 0 || secs < 0 {
			return 0, false
		}
		total := mins*60 + secs
		if total <= 0 {
			return 0, false
		}
		return total * 1000, true
	case 3:
		hrs, err1 := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		mins, err2 := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		secs, err3 := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || hrs < 0 || mins < 0 || secs < 0 {
			return 0, false
		}
		total := hrs*3600 + mins*60 + secs
		if total <= 0 {
			return 0, false
		}
		return total * 1000, true
	default:
		return 0, false
	}
}

func mapSearchOrder(sort v1.TrackSort) string {
	switch sort {
	case v1.SortPopularity:
		return "click"
	case v1.SortNewest:
		return "pubdate"
	default:
		return "totalrank"
	}
}

// Search queries Bilibili's WBI-signed video search endpoint, preferring the Music zone (tids=3)
// and falling back to an unfiltered search if the Music zone returns zero results.
func (p *Provider) Search(ctx context.Context, query v1.TrackSearchQuery, page v1.PageRequest) (v1.Page[v1.Track], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	pageNum := offset/limit + 1

	parts := make([]string, 0, 2)
	if q := strings.TrimSpace(query.Query); q != "" {
		parts = append(parts, q)
	}
	if a := strings.TrimSpace(query.Artist); a != "" {
		parts = append(parts, a)
	}
	keywords := strings.Join(parts, " ")

	order := mapSearchOrder(query.Sort)

	doSearch := func(withMusicZone bool) ([]biliSearchItem, int, error) {
		params := url.Values{}
		params.Set("search_type", "video")
		params.Set("keyword", keywords)
		params.Set("order", order)
		params.Set("page", strconv.Itoa(pageNum))
		params.Set("page_size", strconv.Itoa(limit))
		if withMusicZone {
			params.Set("tids", "3")
		}
		var resp struct {
			NumResults int              `json:"numResults"`
			Result     []biliSearchItem `json:"result"`
		}
		if err := p.getWBISignedJSON(ctx, "/x/web-interface/wbi/search/type", params, &resp); err != nil {
			return nil, 0, err
		}
		return resp.Result, resp.NumResults, nil
	}

	results, total, err := doSearch(true)
	if err != nil {
		return v1.Page[v1.Track]{}, err
	}
	if len(results) == 0 {
		results, total, err = doSearch(false)
		if err != nil {
			return v1.Page[v1.Track]{}, err
		}
	}

	items := make([]v1.Track, 0, len(results))
	for _, r := range results {
		if strings.TrimSpace(r.BVID) == "" {
			continue
		}
		items = append(items, r.toTrack())
	}

	var next *string
	if offset+len(items) < total && len(items) > 0 {
		token := strconv.Itoa(offset + len(items))
		next = &token
	}
	return v1.NewPage(items, next), nil
}

// Track retrieves metadata for a Bilibili archive by BV ID.
func (p *Provider) Track(ctx context.Context, id v1.ID) (v1.TrackDetails, error) {
	_, bvid, err := v1.ParseID(string(id), v1.TrackKind)
	if err != nil {
		return v1.TrackDetails{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}

	archive, err := p.fetchArchiveView(ctx, bvid)
	if err != nil {
		return v1.TrackDetails{}, err
	}
	if strings.TrimSpace(archive.BVID) == "" && strings.TrimSpace(archive.Title) == "" {
		return v1.TrackDetails{}, &v1.Error{
			Code:    v1.NotFoundCode,
			Message: "track not found",
			Details: map[string]any{"track_id": id},
		}
	}
	return v1.TrackDetails{
		Track:      archive.toTrack(),
		Categories: v1.NewLookup[v1.Category](v1.Unsupported),
		Variants:   v1.NewLookup[v1.Track](v1.Unsupported),
	}, nil
}

func (p *Provider) fetchArchiveView(ctx context.Context, bvid string) (biliArchive, error) {
	params := url.Values{}
	params.Set("bvid", bvid)
	var archive biliArchive
	if err := p.getAPIJSON(ctx, "/x/web-interface/view", params, &archive); err != nil {
		return biliArchive{}, err
	}
	return archive, nil
}

// Related returns related archives for a seed Bilibili BV ID.
func (p *Provider) Related(ctx context.Context, seed v1.ID, _ bool, page v1.PageRequest) (v1.Page[v1.Candidate], error) {
	_, bvid, err := v1.ParseID(string(seed), v1.TrackKind)
	if err != nil {
		return v1.Page[v1.Candidate]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Candidate]{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	params := url.Values{}
	params.Set("bvid", bvid)
	var list []biliArchive
	if err := p.getAPIJSON(ctx, "/x/web-interface/archive/related", params, &list); err != nil {
		return v1.Page[v1.Candidate]{}, err
	}

	items := make([]v1.Candidate, 0, len(list))
	for _, a := range list {
		if strings.TrimSpace(a.BVID) == "" {
			continue
		}
		items = append(items, v1.Candidate{
			Track:             a.toTrack(),
			MatchedCategories: []v1.Category{},
			Reason:            "bilibili.related_archive",
		})
	}
	return slicePage(items, offset, limit), nil
}

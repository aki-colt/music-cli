package ytmusic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

type categoryToken struct {
	BrowseID string `json:"b"`
	Params   string `json:"p,omitempty"`
	Name     string `json:"n,omitempty"`
}

func encodeCategoryNative(browseID, params, name string) string {
	raw, _ := json.Marshal(categoryToken{BrowseID: browseID, Params: params, Name: name})
	return "c_" + base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCategoryNative(native string) (categoryToken, error) {
	encoded := strings.TrimPrefix(native, "c_")
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return categoryToken{}, &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: "invalid ytmusic category id",
			Details: map[string]any{"provider": ProviderID, "category": native},
		}
	}
	var tok categoryToken
	if err := json.Unmarshal(raw, &tok); err != nil || tok.BrowseID == "" {
		return categoryToken{}, &v1.Error{
			Code:    v1.InvalidIDCode,
			Message: "invalid ytmusic category id",
			Details: map[string]any{"provider": ProviderID, "category": native},
		}
	}
	return tok, nil
}

func (p *Provider) ListCategories(ctx context.Context, page v1.PageRequest) (v1.Page[v1.Category], error) {
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.Category]{}, err
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
		"browseId": "FEmusic_moods_and_genres",
	}, &resp); err != nil {
		var apiErr *v1.Error
		if !errors.As(err, &apiErr) || apiErr.Code != v1.NotFoundCode {
			return v1.Page[v1.Category]{}, err
		}
		if fbErr := p.postInnerTube(ctx, "/youtubei/v1/browse", map[string]any{
			"browseId": "FEmusic_explore",
		}, &resp); fbErr != nil {
			return v1.Page[v1.Category]{}, fbErr
		}
	}

	var all []v1.Category
	for _, sec := range resp.sectionItems() {
		if sec.GridRenderer == nil {
			continue
		}
		group := ""
		if sec.GridRenderer.Header != nil && sec.GridRenderer.Header.GridHeaderRenderer != nil {
			group = sec.GridRenderer.Header.GridHeaderRenderer.Title.text()
		}
		for _, item := range sec.GridRenderer.Items {
			btn := item.MusicNavigationButtonRenderer
			if btn == nil || btn.ClickCommand == nil || btn.ClickCommand.BrowseEndpoint == nil {
				continue
			}
			be := btn.ClickCommand.BrowseEndpoint
			name := btn.ButtonText.text()
			if be.BrowseID == "" || name == "" {
				continue
			}
			native := encodeCategoryNative(be.BrowseID, be.Params, name)
			all = append(all, v1.Category{
				ID:       v1.ID(fmt.Sprintf("%s:category:%s", ProviderID, native)),
				Name:     name,
				Group:    group,
				Source:   ProviderID,
				Writable: false,
			})
		}
	}

	return slicePage(all, offset, page.Limit), nil
}

func (p *Provider) FindByCategories(ctx context.Context, query v1.CategoryQuery, page v1.PageRequest) (v1.Page[v1.CategoryHit], error) {
	if len(query.CategoryIDs) == 0 {
		return v1.NewPage[v1.CategoryHit](nil, nil), nil
	}
	_, native, err := v1.ParseID(string(query.CategoryIDs[0]), v1.CategoryKind)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, &v1.Error{Code: v1.InvalidIDCode, Message: err.Error()}
	}
	tok, err := decodeCategoryNative(native)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}
	offset, err := parseOffsetCursor(page.Cursor)
	if err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}

	payload := map[string]any{"browseId": tok.BrowseID}
	if tok.Params != "" {
		payload["params"] = tok.Params
	}

	var resp ytBrowseResponse
	if err := p.postInnerTube(ctx, "/youtubei/v1/browse", payload, &resp); err != nil {
		return v1.Page[v1.CategoryHit]{}, err
	}

	matched := v1.Category{
		ID:       query.CategoryIDs[0],
		Name:     tok.Name,
		Source:   ProviderID,
		Writable: false,
	}

	limit := page.Limit
	if limit <= 0 {
		limit = 20
	}

	var hits []v1.CategoryHit
	seen := map[v1.ID]struct{}{}
	var playlistIDs []string

	addTrack := func(tr v1.Track) {
		if _, dup := seen[tr.ID]; dup {
			return
		}
		seen[tr.ID] = struct{}{}
		hits = append(hits, v1.CategoryHit{
			Track:             tr,
			MatchedCategories: []v1.Category{matched},
		})
	}

	collectTwoRow := func(item *ytTwoRowItem) {
		if item == nil {
			return
		}
		if tr, ok := item.toTrack(); ok {
			addTrack(tr)
			return
		}
		if item.NavigationEndpoint != nil && item.NavigationEndpoint.BrowseEndpoint != nil {
			bid := item.NavigationEndpoint.BrowseEndpoint.BrowseID
			if strings.HasPrefix(bid, "VL") || strings.HasPrefix(bid, "PL") || strings.HasPrefix(bid, "RDCLAK") {
				playlistIDs = append(playlistIDs, stripVLPrefix(bid))
			}
		}
	}

	for _, sec := range resp.sectionItems() {
		if sec.MusicShelfRenderer != nil {
			for _, c := range sec.MusicShelfRenderer.Contents {
				if c.MusicResponsiveListItemRenderer != nil {
					if tr, ok := c.MusicResponsiveListItemRenderer.toTrack(); ok {
						addTrack(tr)
					}
				}
			}
		}
		if sec.MusicCarouselShelfRenderer != nil {
			for _, c := range sec.MusicCarouselShelfRenderer.Contents {
				if c.MusicResponsiveListItemRenderer != nil {
					if tr, ok := c.MusicResponsiveListItemRenderer.toTrack(); ok {
						addTrack(tr)
					}
				}
				collectTwoRow(c.MusicTwoRowItemRenderer)
			}
		}
		if sec.GridRenderer != nil {
			for _, item := range sec.GridRenderer.Items {
				collectTwoRow(item.MusicTwoRowItemRenderer)
			}
		}
	}

	// If the category browse page surfaced featured playlists rather than direct tracks,
	// expand up to 3 featured playlists to return track hits.
	const maxPlaylists = 3
	for i, pid := range playlistIDs {
		if i >= maxPlaylists || len(hits) >= offset+limit {
			break
		}
		entries, err := p.Tracks(ctx, v1.ID(fmt.Sprintf("%s:playlist:%s", ProviderID, pid)), v1.PageRequest{Limit: limit})
		if err != nil {
			continue
		}
		for _, e := range entries.Items {
			addTrack(e.Track)
		}
	}

	return slicePage(hits, offset, limit), nil
}

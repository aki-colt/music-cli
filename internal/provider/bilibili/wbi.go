package bilibili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const wbiCacheTTL = time.Hour

// mixinKeyEncTab is Bilibili's official 64-entry permutation table used to derive
// the 32-byte WBI mixin_key from img_key + sub_key.
var mixinKeyEncTab = [64]int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

func extractWBIKey(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	base := rawURL
	if err == nil && u.Path != "" {
		base = u.Path
	}
	name := path.Base(base)
	if dot := strings.LastIndex(name, "."); dot > 0 {
		return name[:dot]
	}
	return name
}

func computeMixinKey(imgKey, subKey string) string {
	orig := imgKey + subKey
	if len(orig) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(32)
	for _, idx := range mixinKeyEncTab {
		if idx < len(orig) {
			b.WriteByte(orig[idx])
			if b.Len() == 32 {
				break
			}
		}
	}
	return b.String()
}

func sanitizeWBIValue(val string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '!', '\'', '(', ')', '*':
			return -1
		default:
			return r
		}
	}, val)
}

// signWBIParams filters reserved characters, appends wts, sorts keys,
// and appends w_rid = md5(encodedQuery + mixinKey).
func signWBIParams(params url.Values, mixinKey string, now time.Time) string {
	filtered := make(map[string]string, len(params)+1)
	for k, vals := range params {
		if len(vals) == 0 {
			continue
		}
		filtered[k] = sanitizeWBIValue(vals[0])
	}
	filtered["wts"] = strconv.FormatInt(now.Unix(), 10)

	keys := make([]string, 0, len(filtered))
	for k := range filtered {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		encKey := strings.ReplaceAll(url.QueryEscape(k), "+", "%20")
		encVal := strings.ReplaceAll(url.QueryEscape(filtered[k]), "+", "%20")
		parts = append(parts, encKey+"="+encVal)
	}
	query := strings.Join(parts, "&")
	sum := md5.Sum([]byte(query + mixinKey))
	wRid := hex.EncodeToString(sum[:])
	return query + "&w_rid=" + wRid
}

func (p *Provider) cacheWBIFromURLs(imgURL, subURL string) string {
	imgKey := extractWBIKey(imgURL)
	subKey := extractWBIKey(subURL)
	if imgKey == "" || subKey == "" {
		return ""
	}
	mixin := computeMixinKey(imgKey, subKey)
	if mixin == "" {
		return ""
	}
	p.wbiMu.Lock()
	p.wbiMixinKey = mixin
	p.wbiFetched = p.now()
	p.wbiMu.Unlock()
	return mixin
}

func (p *Provider) ensureWBIMixinKey(ctx context.Context) (string, error) {
	p.wbiMu.Lock()
	if p.wbiMixinKey != "" && p.now().Sub(p.wbiFetched) < wbiCacheTTL {
		key := p.wbiMixinKey
		p.wbiMu.Unlock()
		return key, nil
	}
	p.wbiMu.Unlock()

	nav, err := p.fetchNavRaw(ctx)
	if err != nil {
		return "", err
	}
	mixin := p.cacheWBIFromURLs(nav.WBIImg.ImgURL, nav.WBIImg.SubURL)
	if mixin == "" {
		return "", &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "bilibili nav response missing wbi_img keys",
			Details: map[string]any{"provider": ProviderID, "op": "/x/web-interface/nav"},
		}
	}
	return mixin, nil
}

type navPayload struct {
	IsLogin bool   `json:"isLogin"`
	Mid     int64  `json:"mid"`
	Uname   string `json:"uname"`
	WBIImg  struct {
		ImgURL string `json:"img_url"`
		SubURL string `json:"sub_url"`
	} `json:"wbi_img"`
}

// fetchNavRaw calls /x/web-interface/nav and tolerates code -101 (unauthenticated)
// because Bilibili still returns wbi_img keys in data when not logged in.
func (p *Provider) fetchNavRaw(ctx context.Context) (navPayload, error) {
	const op = "/x/web-interface/nav"
	endpoint := strings.TrimRight(p.apiBaseURL, "/") + op
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return navPayload{}, &v1.Error{Code: v1.InternalCode, Message: err.Error(), Details: map[string]any{"provider": ProviderID}}
	}
	p.applyHeaders(req)

	body, _, err := p.doHTTP(req, op)
	if err != nil {
		return navPayload{}, err
	}

	var env biliEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return navPayload{}, &v1.Error{
			Code:    v1.UpstreamCode,
			Message: "invalid JSON from bilibili nav",
			Details: map[string]any{"provider": ProviderID, "op": op},
		}
	}
	if env.Code != 0 && env.Code != -101 {
		return navPayload{}, mapBiliError(env.Code, env.errMessage(), op)
	}
	var payload navPayload
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return navPayload{}, &v1.Error{
				Code:    v1.UpstreamCode,
				Message: "could not decode bilibili nav payload",
				Details: map[string]any{"provider": ProviderID, "op": op},
			}
		}
	}
	return payload, nil
}

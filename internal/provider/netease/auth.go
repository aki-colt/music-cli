package netease

import (
	"context"
	"fmt"

	v1 "musiccli/api/v1"
)

func (p *Provider) Status(ctx context.Context) (v1.AuthState, error) {
	if !p.hasSession() {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "set MUSIC_CLI_NETEASE_COOKIE or run platform auth begin for QR handoff",
		}, nil
	}
	var resp struct {
		Account *struct {
			ID int64 `json:"id"`
		} `json:"account"`
		Profile *struct {
			UserID   int64  `json:"userId"`
			Nickname string `json:"nickname"`
		} `json:"profile"`
	}
	if err := p.postWeAPI(ctx, "/weapi/nuser/account/get", map[string]any{}, &resp); err != nil {
		return v1.AuthState{}, err
	}
	if resp.Profile == nil || resp.Profile.UserID == 0 {
		return v1.AuthState{
			Provider:    ProviderID,
			Status:      v1.RequiresAuth,
			Method:      "qr_or_cookie",
			Description: "netease session expired or anonymous",
		}, nil
	}
	p.cacheUID(resp.Profile.UserID)
	return v1.AuthState{
		Provider:    ProviderID,
		Status:      v1.Available,
		Method:      "cookie",
		Description: fmt.Sprintf("signed in as %s (uid:%d)", resp.Profile.Nickname, resp.Profile.UserID),
	}, nil
}

func (p *Provider) Begin(ctx context.Context) (v1.AuthorizationStart, error) {
	var resp struct {
		Unikey string `json:"unikey"`
	}
	if err := p.postWeAPI(ctx, "/weapi/login/qrcode/unikey", map[string]any{"type": 1}, &resp); err != nil {
		return v1.AuthorizationStart{}, err
	}
	if resp.Unikey == "" {
		return v1.AuthorizationStart{}, &v1.Error{Code: v1.UpstreamCode, Message: "netease returned empty QR unikey"}
	}
	return v1.AuthorizationStart{
		Provider:   ProviderID,
		Method:     "qr",
		HandoffURL: "https://music.163.com/login?codekey=" + resp.Unikey,
	}, nil
}

func (p *Provider) currentUserID(ctx context.Context) (int64, error) {
	p.uidMu.Lock()
	if p.uidSet {
		uid := p.uidVal
		p.uidMu.Unlock()
		return uid, nil
	}
	p.uidMu.Unlock()

	if !p.hasSession() {
		return 0, &v1.Error{Code: v1.AuthRequiredCode, Message: "netease login required", Details: map[string]any{"provider": ProviderID}}
	}
	var resp struct {
		Account *struct {
			ID int64 `json:"id"`
		} `json:"account"`
		Profile *struct {
			UserID int64 `json:"userId"`
		} `json:"profile"`
	}
	if err := p.postWeAPI(ctx, "/weapi/nuser/account/get", map[string]any{}, &resp); err != nil {
		return 0, err
	}
	var uid int64
	if resp.Profile != nil && resp.Profile.UserID > 0 {
		uid = resp.Profile.UserID
	} else if resp.Account != nil && resp.Account.ID > 0 {
		uid = resp.Account.ID
	}
	if uid == 0 {
		return 0, &v1.Error{Code: v1.AuthRequiredCode, Message: "netease session expired", Details: map[string]any{"provider": ProviderID}}
	}
	p.cacheUID(uid)
	return uid, nil
}

func (p *Provider) cacheUID(uid int64) {
	p.uidMu.Lock()
	p.uidVal = uid
	p.uidSet = true
	p.uidMu.Unlock()
}

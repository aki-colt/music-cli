# Change: QQ Music Provider (`provider-qq`)

## 1. Goal
Implement the QQ Music (`qq`) platform provider using pure Go standard library HTTP/JSON clients, local `0600` session persistence (`internal/session`), honest capability reporting, and comprehensive offline `httptest.Server` verification.

## 2. Upstream Endpoints & Auth
- **Unified RPC Gateway**: `https://u.y.qq.com/cgi-bin/musicu.fcg` (JSON RPC for search, track detail, daily/radar recommendations, user playlists, playlist tracks, likes, and playlist/like mutations).
- **Catalog & Category JSON Endpoints**: `https://c.y.qq.com` (`splcloud/fcgi-bin/fcg_get_diss_tag_conf.fcg`, `splcloud/fcgi-bin/fcg_get_diss_by_tag.fcg`).
- **QR Authentication**: `https://ssl.ptlogin2.qq.com` (`/ptqrshow` to obtain `qrsig`, `/ptqrlogin` with `ptqrtoken` hash to poll `ptuiCB` login state and persist session cookies via `internal/session.Save("qq", ...)`).
- **Session Cookie**: Loaded from `MUSIC_CLI_QQ_COOKIE` or `~/.config/music-cli/sessions.json` (`qq` key). Account-scoped features require either `qm_keyst` or `qqmusic_key` in the cookie.

## 3. Honest Capability Matrix
| Interface / Capability | Status | Upstream Mapping |
| --- | --- | --- |
| `Catalog` (`platform.track.search`, `platform.track.get`) | `available` | `musicu.fcg` (`music.search.SearchCgiService.DoSearchForQQMusicDesktop`, `music.pf_song_detail_svr.get_song_detail_yqq`) |
| `SearchCapable` | `available` | Filters: `artist`, `album`; Sorts: `relevance` |
| `Categories` (`platform.category.list`, `platform.category.search`) | `available` | `c.y.qq.com` (`fcg_get_diss_tag_conf.fcg`, `fcg_get_diss_by_tag.fcg`) |
| `Recommender` (`platform.track.recommend`) | `requires_auth` / `available` | `musicu.fcg` (`music.recommend.TrackRecommendSvr.get_daily_recommend`) |
| `Library` (`platform.playlist.read`, `platform.playlist.likes.read`) | `requires_auth` / `available` | `musicu.fcg` (`PlaylistBaseRead.GetPlaylistByUin`, `aiDissInfo.uniform_get_Dissinfo`, `PlaylistDetailRead.GetFavoriteSongs`) |
| `LibraryWriter` & `BatchLibraryWriter` (`platform.playlist.create`, `platform.playlist.write`, `platform.playlist.likes.write`) | `requires_auth` / `available` | `musicu.fcg` (`PlaylistBaseWrite.AddPlaylist`, `PlaylistDetailWrite.AddSonglist`/`DelSonglist`) — all support `--dry-run` |
| `PlaylistDeleter` (`platform.playlist.delete`) | `requires_auth` / `available` | `musicu.fcg` (`PlaylistBaseWrite.DelPlaylist`) — supports `--dry-run` |
| `Auth` & `AuthPoller` (`platform.auth`) | `available` | `musicu.fcg` (`UserInfoServer.GetUserInfo`), `ssl.ptlogin2.qq.com` (`/ptqrshow`, `/ptqrlogin`) |
| `Discovery` (`platform.track.related`) | `unsupported` | Omitted — not implemented |
| `History` (`platform.profile.recent`, `platform.profile.top`) | `unsupported` | Omitted — not implemented |
| `Taste` (`platform.profile.taste`) | `unsupported` | Omitted — not implemented |

## 4. Non-Goals
- No third-party Go dependencies.
- No modifications to `internal/cli/` or `provider/`.
- No audio streaming, downloading, or caching.

## 5. Acceptance Criteria
- [x] Unauthenticated `CapabilityStatus` reports `requires_auth` for all account-scoped capabilities and `available` for public catalog/category/auth capabilities.
- [x] Unsupported capabilities (`related`, `recent`, `top`, `taste`) and unsupported search filters/sorts are honestly reported as `unsupported`.
- [x] All read, write, batch write, delete, `--dry-run`, QR auth, and error-mapping paths are verified with offline `httptest.Server` unit tests.
- [x] Provider is registered in `cmd/music/main.go` and appears in `music --json platform list`.
- [x] `go test -race -v ./...` and `go vet ./...` pass cleanly.

# Change: Bilibili Provider (`provider-bilibili`)

## 1. Goal
Implement the Bilibili (`bilibili`) platform provider using pure Go standard library HTTP/JSON clients, WBI request signing (`crypto/md5`), official Passport Web QR login with local `0600` session persistence (`internal/session`), honest capability reporting, and comprehensive offline `httptest.Server` verification.

## 2. Upstream Endpoints & Auth
- **Passport Web QR Authentication**:
  - `GET https://passport.bilibili.com/x/passport-login/web/qrcode/generate` to create a scannable QR login URL and `qrcode_key`.
  - `GET https://passport.bilibili.com/x/passport-login/web/qrcode/poll?qrcode_key=<key>` to poll QR states (`86101` pending, `86090` scanned, `86038` expired, `0` authorized) and persist `SESSDATA`, `bili_jct`, `DedeUserID`, `DedeUserID__ckMd5`, and `buvid3` via `internal/session.Save("bilibili", ...)`.
- **Session Verification & WBI Keys**:
  - `GET https://api.bilibili.com/x/web-interface/nav` verifies `isLogin` / `mid` / `uname` and supplies `wbi_img.img_url` and `wbi_img.sub_url` for deriving the 32-byte WBI `mixin_key`.
  - Session cookies load from `MUSIC_CLI_BILIBILI_COOKIE` with fallback to `~/.config/music-cli/sessions.json` (`bilibili` key).
- **Catalog & Discovery**:
  - WBI-signed `GET https://api.bilibili.com/x/web-interface/wbi/search/type` (preferring Music zone `tids=3`, retrying without `tids` on zero results).
  - `GET https://api.bilibili.com/x/web-interface/view?bvid=<bvid>` for track metadata and `bvid` -> `aid` resolution.
  - `GET https://api.bilibili.com/x/web-interface/archive/related?bvid=<bvid>` for related tracks.
- **Favorites Folders (Playlists & Likes)**:
  - `GET https://api.bilibili.com/x/v3/fav/folder/created/list-all?up_mid=<mid>`
  - `GET https://api.bilibili.com/x/v3/fav/resource/list?media_id=<id>&pn=<page>&ps=<limit>&platform=web`
  - `POST https://api.bilibili.com/x/v3/fav/folder/add` / `/x/v3/fav/folder/del`
  - `POST https://api.bilibili.com/x/v3/fav/resource/deal` (with `rid=<aid>&type=2&csrf=<bili_jct>`)
  - `Likes` and `SetLiked` / `SetLikedBatch` map to the user's default favorites folder (`(attr & 1) == 0`, fallback to first folder).
- **History**:
  - `GET https://api.bilibili.com/x/web-interface/history/cursor?type=archive&ps=<limit>` for `Recent`.
  - `Top` is honestly reported as `unsupported`.

## 3. Honest Capability Matrix
| Interface / Capability | Status | Upstream Mapping |
| --- | --- | --- |
| `Catalog` (`platform.track.search`, `platform.track.get`) | `available` | `/x/web-interface/wbi/search/type`, `/x/web-interface/view` |
| `SearchCapable` | `available` | Filters: `artist`; Sorts: `relevance` (`totalrank`), `popularity` (`click`), `newest` (`pubdate`) |
| `Discovery` (`platform.track.related`) | `available` | `/x/web-interface/archive/related` |
| `Library` (`platform.playlist.read`, `platform.playlist.likes.read`) | `requires_auth` / `available` | `/x/v3/fav/folder/created/list-all`, `/x/v3/fav/resource/list` |
| `LibraryWriter` & `BatchLibraryWriter` (`platform.playlist.create`, `platform.playlist.write`, `platform.playlist.likes.write`) | `requires_auth` / `available` | `/x/v3/fav/folder/add`, `/x/v3/fav/resource/deal` — all support `--dry-run` |
| `PlaylistDeleter` (`platform.playlist.delete`) | `requires_auth` / `available` | `/x/v3/fav/folder/del` — supports `--dry-run` |
| `History` (`platform.profile.recent`) | `requires_auth` / `available` | `/x/web-interface/history/cursor` |
| `History` (`platform.profile.top`) | `unsupported` | Returns `UNSUPPORTED` and overridden in `CapabilityStatus` |
| `Auth` & `AuthPoller` (`platform.auth`) | `available` | `/x/web-interface/nav`, `/x/passport-login/web/qrcode/generate`, `/x/passport-login/web/qrcode/poll` |
| `Recommender`, `Categories`, `Taste` | `unsupported` | Omitted — not implemented |

## 4. Non-Goals
- No third-party Go dependencies.
- No modifications to `internal/cli/`, `provider/`, or `api/v1/`.
- No audio streaming, downloading, or caching.

## 5. Acceptance Criteria
- [x] Unauthenticated `CapabilityStatus` reports `requires_auth` for all account-scoped capabilities and `available` for public catalog, discovery, and auth capabilities.
- [x] Unsupported capabilities (`recommend`, `category`, `top`, `taste`) are honestly reported as `unsupported`.
- [x] WBI signing, QR begin/poll + session save, nav status, search (HTML stripping, sort mapping, Music zone fallback, duration parsing), track get, related, favorites CRUD & likes, history recent/top, and error mapping (`-101`, `-404`/`62002`, `-412`) are verified with offline `httptest.Server` unit tests.
- [x] Provider is registered in `cmd/music/main.go`.
- [x] `go test -race ./...` and `go vet ./...` pass cleanly.

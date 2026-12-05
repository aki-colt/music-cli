# Change: Subsonic / Navidrome Provider (`provider-subsonic`)

## 1. Goal
Implement the Subsonic / Navidrome (`subsonic`) platform provider using pure Go standard library HTTP/JSON/crypto clients, salted MD5 token authentication, local `0600` session persistence (`internal/session`), honest capability reporting, and comprehensive offline `httptest.Server` verification.

## 2. Upstream Endpoints & Auth
- **Protocol**: Subsonic REST API v1.16.1 (`/rest/<endpoint>.view`, `v=1.16.1`, `c=music-cli`, `f=json`).
- **Token Authentication**: Per-request random salt `s` and MD5 digest `t = md5(password + s)` passed via query parameters (`u`, `t`, `s`), avoiding cleartext passwords on the wire.
- **Configuration & Persistence**: Loaded from `MUSIC_CLI_SUBSONIC_URL`, `MUSIC_CLI_SUBSONIC_USER`, and `MUSIC_CLI_SUBSONIC_PASSWORD`, with fallback to JSON `{url, user, password}` stored under the `subsonic` key in `~/.config/music-cli/sessions.json`.
- **Auth Verification & Polling**: `/rest/ping.view` verifies connectivity, reports server type (`Navidrome` / `Subsonic`) and version, and `AuthPoller.Poll` accepts `url|user|password` or JSON `{"url":"...","user":"...","password":"..."}` to verify and persist credentials locally.

## 3. Honest Capability Matrix
| Interface / Capability | Status | Upstream Mapping |
| --- | --- | --- |
| `Catalog` (`platform.track.search`, `platform.track.get`) | `not_configured` / `available` | `/rest/search3.view`, `/rest/getSong.view` (populates genre categories) |
| `SearchCapable` | `available` | Filters: `artist`, `album`; Sorts: `relevance` |
| `Discovery` (`platform.track.related`) | `not_configured` / `available` | `/rest/getSimilarSongs2.view` (fallback `/rest/getSimilarSongs.view`) |
| `Categories` (`platform.category.list`, `platform.category.search`) | `not_configured` / `available` | `/rest/getGenres.view`, `/rest/getSongsByGenre.view` (URL-safe `g_<base64url>` category IDs) |
| `Library` (`platform.playlist.read`, `platform.playlist.likes.read`) | `not_configured` / `available` | `/rest/getPlaylists.view`, `/rest/getPlaylist.view`, `/rest/getStarred2.view` |
| `LibraryWriter` & `BatchLibraryWriter` (`platform.playlist.create`, `platform.playlist.write`, `platform.playlist.likes.write`) | `not_configured` / `available` | `/rest/createPlaylist.view`, `/rest/updatePlaylist.view`, `/rest/star.view`, `/rest/unstar.view` — all support `--dry-run` |
| `PlaylistDeleter` (`platform.playlist.delete`) | `not_configured` / `available` | `/rest/deletePlaylist.view` — supports `--dry-run` |
| `History` (`platform.profile.recent`) | `not_configured` / `available` | `/rest/getAlbumList2.view?type=recent&size=10` + `/rest/getAlbum.view` |
| `History` (`platform.profile.top`) | `unsupported` | Returns `UNSUPPORTED` — Subsonic has no top-played-tracks endpoint |
| `Auth` & `AuthPoller` (`platform.auth`) | `available` | `/rest/ping.view`, `server_credentials` handoff & poll |
| `Recommender` (`platform.track.recommend`) | `unsupported` | Omitted — not implemented |
| `Taste` (`platform.profile.taste`) | `unsupported` | Omitted — not implemented |

## 4. Non-Goals
- No third-party Go dependencies.
- No modifications to `internal/cli/`, `provider/`, or `api/v1/`.
- No audio streaming, transcoding, downloading, or caching.

## 5. Acceptance Criteria
- [x] Unconfigured `CapabilityStatus` reports `not_configured` for all server-backed capabilities, `unsupported` for `platform.profile.top`, and `available` for `platform.auth`.
- [x] Unsupported capabilities (`recommend`, `top`, `taste`) and unsupported search filters/sorts are honestly reported as `unsupported`.
- [x] Genre names containing spaces or special characters (e.g. `Hip Hop`, `R&B`) encode to valid `subsonic:category:g_...` IDs passing `v1.ParseID`.
- [x] All read, write, batch write, delete, `--dry-run`, MD5 salt+token auth, ping/poll/status, and Subsonic error-code mapping paths (40, 70, 0) are verified with offline `httptest.Server` unit tests.
- [x] Provider is registered in `cmd/music/main.go`.
- [x] `go test -race ./...` and `go vet ./...` pass cleanly.

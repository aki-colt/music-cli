# Change: YouTube Music Provider (`provider-ytmusic`)

## 1. Goal
Implement a pure Go standard library YouTube Music (`ytmusic`) provider adapter using YouTube Music's InnerTube JSON API (`https://music.youtube.com/youtubei/v1/...`) and `SAPISIDHASH` authentication, enabling catalog search, discovery, home recommendations, mood/genre browsing, playlist management, likes, and listening history without any third-party Go dependencies.

## 2. Authentication (`SAPISIDHASH`)
YouTube Music InnerTube authenticates web sessions (`WEB_REMIX`) using browser cookies combined with a SHA-1 `SAPISIDHASH` `Authorization` header:

- **Credential Source**: `MUSIC_CLI_YTMUSIC_COOKIE` environment variable, falling back to `internal/session.Load("ytmusic")` (`~/.config/music-cli/sessions.json`).
- **Cookie Extraction**: Reads `SAPISID` (falling back to `__Secure-3PAPISID`) from the configured cookie string.
- **Header Format**:
  - `Origin: https://music.youtube.com`
  - `X-Origin: https://music.youtube.com`
  - `Authorization: SAPISIDHASH <unix_timestamp>_<sha1_hex("<unix_timestamp> <sapisid> <origin>")>`
- **Unauthenticated Behavior**: Public catalog, discovery, and mood/genre category endpoints remain `available`. Account-scoped capabilities dynamically report `requires_auth` via `CapabilityReporter`.
- **Auth Handoff**: `platform auth begin` returns handoff instructions pointing to `https://music.youtube.com` for browser cookie extraction.

## 3. Capability Matrix & InnerTube Endpoints

| Capability | Interface | InnerTube Endpoint / Payload | Auth Required |
| --- | --- | --- | --- |
| `platform.track.search` | `Catalog` + `SearchCapable` | `POST /youtubei/v1/search` (`params: EgWKAQIIAWoKEAkQBRAKEAMQBA%3D%3D`, filters: `artist`, `album`; sort: `relevance`) | No |
| `platform.track.get` | `Catalog` | `POST /youtubei/v1/player` (`videoId`) | No |
| `platform.track.related` | `Discovery` | `POST /youtubei/v1/next` (`videoId`, `playlistId: RDAMVM<videoId>`) | No |
| `platform.track.recommend` | `Recommender` | `POST /youtubei/v1/browse` (`browseId: FEmusic_home`) | Yes |
| `platform.category.list` | `Categories` | `POST /youtubei/v1/browse` (`browseId: FEmusic_moods_and_genres`) | No |
| `platform.category.search` | `Categories` | `POST /youtubei/v1/browse` (mood/genre `browseId` + `params`) | No |
| `platform.playlist.read` | `Library` | `POST /youtubei/v1/browse` (`FEmusic_liked_playlists`, `VL<playlistId>`) | Yes |
| `platform.playlist.likes.read` | `Library` | `POST /youtubei/v1/browse` (`browseId: FEmusic_liked_videos`) | Yes |
| `platform.playlist.create` | `LibraryWriter` | `POST /youtubei/v1/playlist/create` (`--dry-run` supported) | Yes |
| `platform.playlist.write` | `LibraryWriter` + `BatchLibraryWriter` | `POST /youtubei/v1/browse/edit_playlist` (batch `ACTION_ADD_VIDEO` / `ACTION_REMOVE_VIDEO`, `--dry-run` supported) | Yes |
| `platform.playlist.delete` | `PlaylistDeleter` | `POST /youtubei/v1/playlist/delete` (`--dry-run` supported) | Yes |
| `platform.playlist.likes.write` | `LibraryWriter` + `BatchLibraryWriter` | `POST /youtubei/v1/like/like`, `POST /youtubei/v1/like/removelike` (`--dry-run` supported) | Yes |
| `platform.profile.recent` | `History` | `POST /youtubei/v1/browse` (`browseId: FEmusic_history`) | Yes |
| `platform.profile.top` | `History` | Unsupported (`UNSUPPORTED`, honestly reported in `CapabilityStatus`) | N/A |
| `platform.auth` | `Auth` | `Status` checks authenticated library access (`FEmusic_liked_playlists`); `Begin` returns `https://music.youtube.com` handoff | No |

## 4. Non-Goals
- No audio streaming, downloading, or local audio caching.
- No OAuth device-code flow or browser automation inside the CLI.
- No changes to `internal/cli/`, `provider/`, or `api/v1/`.

## 5. Acceptance Criteria
- [x] Pure stdlib `SAPISIDHASH` header generation verified with deterministic unit tests.
- [x] All capabilities verified offline with `httptest.Server` unit tests (including batch playlist add/remove, `--dry-run`, pagination, and error mapping).
- [x] Unauthenticated provider reports `requires_auth` for account-scoped capabilities and `available` for public capabilities; `platform.profile.top` reports `unsupported`.
- [x] Registered in `cmd/music/main.go` and visible in `music --json platform list`.
- [x] `go test -race -v ./...` and `go vet ./...` pass cleanly with zero new third-party dependencies.

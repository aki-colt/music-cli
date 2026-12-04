# Change: Spotify Provider (`provider-spotify`)

## 1. Goal
Implement the Spotify Web API provider (`spotify`) using pure Go standard library HTTP/JSON/crypto (`net/http`, `encoding/json`, `crypto/sha256`, `crypto/rand`), OAuth 2.0 Bearer authentication with local `0600` session fallback, native Spotify search query translation, and comprehensive offline `httptest.Server` verification.

## 2. Honest Capability Matrix

All Spotify Web API endpoints require an OAuth 2.0 access token. When no token is configured (`MUSIC_CLI_SPOTIFY_TOKEN` or `~/.config/music-cli/sessions.json`), `CapabilityStatus` reports `requires_auth` for all API capabilities while keeping `platform.auth` `available`.

### Implemented Capabilities
- **`Catalog` + `SearchCapable`**:
  - `platform.track.search`: `GET /v1/search?type=track` translating `TrackSearchQuery` into Spotify `q` syntax (`artist:`, `album:`, `year:`). Declares filters `["artist", "album", "time"]` and sort `["relevance"]`. Because Spotify's `year:` operator only supports year precision (`YYYY` or `YYYY-YYYY`), sub-year `--time` filters (`YYYY-MM` or `YYYY-MM-DD`) fail fast with `UNSUPPORTED` (exit `4`).
  - `platform.track.get`: `GET /v1/tracks/{id}` (returns `categories` and `variants` lookups as `unsupported`).
- **`Library` + `LibraryWriter` + `BatchLibraryWriter` + `PlaylistDeleter`**:
  - `platform.playlist.read`: `GET /v1/me/playlists`, `GET /v1/playlists/{id}/tracks`, and `FindTrack`.
  - `platform.playlist.likes.read`: `GET /v1/me/tracks`.
  - `platform.playlist.create`: `POST /v1/users/{user_id}/playlists` (supports `--dry-run`).
  - `platform.playlist.write`: `POST /v1/playlists/{id}/tracks` and `DELETE /v1/playlists/{id}/tracks` chunked in batches of 100 tracks (supports `--dry-run`).
  - `platform.playlist.likes.write`: `PUT /v1/me/tracks` and `DELETE /v1/me/tracks` chunked in batches of 50 tracks (supports `--dry-run`).
  - `platform.playlist.delete`: `DELETE /v1/playlists/{id}/followers` to unfollow/delete an owned playlist (supports `--dry-run`).
- **`History`**:
  - `platform.profile.recent`: `GET /v1/me/player/recently-played` with cursor-based `before` pagination.
  - `platform.profile.top`: `GET /v1/me/top/tracks` mapping `--range week` to `short_term` and `--range all` to `long_term`.
- **`Auth`**:
  - `platform.auth` (`Status` via `GET /v1/me`; `Begin` generating a PKCE S256 OAuth 2.0 authorization URL with required scopes for user handoff).

### Intentionally Unsupported Capabilities
- **`platform.track.related` (`Discovery`) & `platform.track.recommend` (`Recommender`)**: Intentionally NOT implemented. Spotify deprecated `/v1/recommendations` and related-artist/related-track discovery endpoints for new and development-mode applications. Omitting these interfaces ensures `provider.Registry.Inspect` honestly reports them as `unsupported` rather than failing at runtime or returning fabricated results.
- **`platform.category.list` / `platform.category.search` (`Categories`) & `platform.profile.taste` (`Taste`)**: Intentionally NOT implemented (`unsupported`).

## 3. Configuration & Error Mapping
- Environment variables:
  - `MUSIC_CLI_SPOTIFY_TOKEN`: OAuth 2.0 Bearer access token (falls back to `internal/session.Load("spotify")`).
  - `MUSIC_CLI_SPOTIFY_CLIENT_ID`: Spotify application Client ID (required for `platform auth begin`).
  - `MUSIC_CLI_SPOTIFY_REDIRECT_URI`: OAuth redirect URI (defaults to `http://127.0.0.1:8888/callback`).
- HTTP status mapping:
  - `429` (+ `Retry-After` header) -> `RATE_LIMITED`
  - `401` -> `AUTH_REQUIRED`
  - `403` -> `AUTH_REQUIRED` (missing scope/auth) or `READ_ONLY` (write forbidden)
  - `404` -> `NOT_FOUND`
  - `5xx` -> `UPSTREAM_ERROR`

## 4. Acceptance Criteria
- [x] Zero new third-party Go dependencies; `internal/cli/` and `provider/` remain unmodified.
- [x] `Registry.Inspect` reports `platform.track.related` and `platform.track.recommend` as `unsupported`, and all API capabilities as `requires_auth` when unauthenticated.
- [x] Search translates `artist:`, `album:`, and year-precision `year:` filters, and rejects sub-year `--time` (`YYYY-MM`, `YYYY-MM-DD`) with `UNSUPPORTED`.
- [x] Batch playlist mutations chunk at 100 tracks; batch like mutations chunk at 50 tracks; all writes respect `--dry-run`.
- [x] Offline `httptest.Server` tests cover all capabilities and HTTP error mappings; `go test -race -v ./...` and `go vet ./...` pass.

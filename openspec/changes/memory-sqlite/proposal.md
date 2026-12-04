# Change: Open Relational Memory Store (`memory-sqlite`)

## 1. Goal
Implement `provider.MemoryStore` using `ent` ORM (zero-reflection, type-safe, auto-migrating), defaulting to local pure-Go SQLite (`modernc.org/sqlite`) while seamlessly supporting PostgreSQL (`github.com/lib/pq`) and MariaDB/MySQL (`github.com/go-sql-driver/mysql`) via environment variables.

## 2. Configuration
- `MUSIC_CLI_DB_DRIVER`: `sqlite` (default) | `postgres` | `mysql` (MariaDB compatible)
- `MUSIC_CLI_DB_DSN` / `MUSIC_CLI_DB`: Database DSN or SQLite file path (defaults to `$XDG_DATA_HOME/music-cli/memory.db`)
- Wrapped in `memory.LazyStore` so non-memory commands (`platform`, `guide`, `--help`) incur zero database I/O.

## 3. Schemas (`internal/memory/ent/schema/`)
- `Track`: Lightweight metadata snapshot (`track_id`, `provider`, `title`, `artists_json`, `album_json`, `duration_ms`, `release_date`, `synced_at`) — never audio.
- `PlaylistTrack`: Ordered playlist membership mapping (`playlist_id`, `track_id`, `position`, `synced_at`).
- `TrackTag`: Normalized multi-dimensional local tags (`track_id`, `namespace`, `value`, `updated_at`).
- `Feedback`: Recommendation feedback log (`id`, `track_id`, `action`, `reason`, `created_at`).

## 4. Acceptance Criteria
- [x] `SyncPlaylist`, `ApplyTags`, `ListTags`, `QueryTracks` (`all`/`any`/`--untagged`/`--playlist-id`), `RecordFeedback`, and `ListFeedbacks` verified via real SQLite tests (`store_test.go`).
- [x] Wired into `cmd/music/main.go` via `LazyStore`.
- [x] Live end-to-end verification syncing and tagging a real 546-track Netease playlist and organizing it into 6 structured playlists.
- [x] `go test -race ./...` and `go vet ./...` pass.

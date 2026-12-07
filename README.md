<p align="center">
  <img src="./docs/assets/logo.svg" width="96" height="96" alt="music-cli logo" />
</p>

<h1 align="center">music-cli</h1>

<p align="center">
  <strong>Agent-First Music CLI</strong><br />
  English | <a href="./README.zh-CN.md">简体中文</a>
</p>

An Agent-first, lightweight, GUI-free cross-platform music CLI. Music CLI never downloads or stores local audio files; instead, it connects directly to the music platforms you already use and pairs them with an open relational memory layer (`ent` ORM: local SQLite by default, or PostgreSQL / MariaDB / MySQL) so AI Agents can deliver **personalized music recommendations** and **large playlist governance**.

## Core Positioning

- **Agent-First**: Pure CLI with deterministic `--json` envelopes (stdout on success, stderr on error), stable exit codes and error codes, `--dry-run` previews, `--stdin` batch pipelines, `music guide`, and per-command `--help`.
- **Direct Platform Operations, Zero Audio Downloads**: All tracks stay on your music platforms; search, discovery, likes, and playlist mutations act directly on your account.
- **Two Clean Top-Level Namespaces**:
  - `platform`: Remote music platform operations across 6 live-verified providers (**Netease Cloud Music `netease`**, **QQ Music `qq`**, **Spotify `spotify`**, **YouTube Music `ytmusic`**, **Bilibili `bilibili`**, **Subsonic / Navidrome `subsonic`**) — zero third-party developer apps required.
  - `memory`: Local or external SQL cognitive layer storing lightweight track metadata snapshots, multi-dimensional tags (`namespace:value`), and recommendation feedback — never audio files.

## Build & Configuration

Requires Go (`ent` ORM + pure-Go drivers, zero CGO). Local SQLite works out of the box; switch to PostgreSQL or MariaDB/MySQL via environment variables:

- `MUSIC_CLI_DB_DRIVER`: `sqlite` (default) | `postgres` | `mysql` (MariaDB compatible)
- `MUSIC_CLI_DB_DSN` / `MUSIC_CLI_DB`: Database DSN or local SQLite path (defaults to `$XDG_DATA_HOME/music-cli/memory.db`)
- **Provider Sessions** (all persisted locally with `0600` permissions in `~/.config/music-cli/sessions.json` via `platform auth begin` / `poll`, or overridden via env vars):
  - `netease`: Desktop QR login (`platform auth begin --provider netease`) or `MUSIC_CLI_NETEASE_COOKIE`
  - `qq`: WeChat QR login (`platform auth begin --provider qq`) or `MUSIC_CLI_QQ_COOKIE`
  - `spotify`: Pure Web Player — search/track get work anonymously; library CRUD uses browser `sp_dc` cookie via `platform auth poll <sp_dc> --provider spotify` or `MUSIC_CLI_SPOTIFY_COOKIE`
  - `ytmusic`: Browser cookie (`SAPISID`/`__Secure-3PAPISID`) via `platform auth poll <cookie> --provider ytmusic` or `MUSIC_CLI_YTMUSIC_COOKIE`
  - `bilibili`: Passport Web QR login (`platform auth begin --provider bilibili`) or `MUSIC_CLI_BILIBILI_COOKIE`
  - `subsonic`: Self-hosted server credentials via `platform auth poll "<url>|<user>|<password>" --provider subsonic` or `MUSIC_CLI_SUBSONIC_URL` / `MUSIC_CLI_SUBSONIC_USER` / `MUSIC_CLI_SUBSONIC_PASSWORD`

```sh
go install github.com/aki-colt/music-cli/cmd/music@latest

# Or build from source:
go test -race ./...
go vet ./...
go build -o music ./cmd/music
./music guide
./music --json platform list
```

## Command Reference

Global flags: `--json` emits structured JSON envelopes; `--provider <id>` selects a provider when not inferred from an exact ID; paged commands accept `--limit 1..100` and `--cursor <token>`. Append `--help` to any group or command for exact usage.

### Root

| Command | Description |
| --- | --- |
| `guide` | Concise Agent capability overview, strengths, and safety rules (supports `--json`) |

### `platform` (Remote Music Platforms)

| Command | Description |
| --- | --- |
| `platform list` | List registered providers, capability statuses, and supported search filters/sorts |
| `platform auth status \| begin \| poll <key>` | Check auth status, start QR/OAuth handoff, or poll & persist session (`0600`) |
| `platform track search [<query>] [--artist NAME] [--album NAME] [--time SPEC] [--duration SPEC] [--version TYPE] [--sort MODE]` | Search catalog; passing an unsupported option fails fast with `UNSUPPORTED` (exit 4) |
| `platform track get <track-id>` | Get exact track details |
| `platform track related <track-id> [--include-known]` | Discover related candidate tracks from a seed track |
| `platform track recommend` | Fetch personalized account-level recommendations (e.g. daily recommendations) |
| `platform category list` | List read-only platform categories |
| `platform category search <category-id>... [--mode all\|any]` | Find tracks by platform category IDs |
| `platform playlist list [--scope all\|mine\|saved\|likes]` | List user-owned, saved, or liked playlists |
| `platform playlist tracks <playlist-id>` | List tracks inside a playlist |
| `platform playlist find <track-id> [--playlist-id ID]` | Find playlists containing a track |
| `platform playlist create <name> [--dry-run]` | Create a new user-owned playlist |
| `platform playlist delete <playlist-id> [--dry-run] [--yes]` | Delete a playlist (destructive: requires explicit user consent via `--yes` unless `--dry-run`) |
| `platform playlist add\|remove <playlist-id> <track-id>... [--stdin] [--dry-run]` | Batch add/remove playlist tracks with `--stdin` and `--dry-run` |
| `platform playlist likes` | List liked tracks |
| `platform playlist like\|unlike <track-id>... [--stdin] [--dry-run]` | Batch like/unlike tracks with `--stdin` and `--dry-run` |
| `platform profile recent [--since YYYY-MM-DD\|RFC3339]` | List recent play events |
| `platform profile top [--range week\|all] [--since YYYY-MM-DD\|RFC3339]` | List top played tracks (`week` or `all` time) |
| `platform profile taste [--since YYYY-MM-DD\|RFC3339]` | Retrieve platform-side taste summary when supported |

### `memory` (Relational Cognitive Layer)

| Command | Description |
| --- | --- |
| `memory sync <playlist-id> \| --likes [--provider ID]` | Sync track metadata snapshot from a platform playlist or likes list |
| `memory tag <track-id>... [--add k:v]... [--remove k:v]...` | Add/remove normalized multi-dimensional tags (`namespace:value`) |
| `memory tag --stdin` | Batch tag via JSONL (`{"track_id":"...","add":[...],"remove":[...]}`) |
| `memory tags [--namespace k]` | List existing tags and track counts |
| `memory query [--tag k:v]... [--mode all\|any] [--playlist-id ID] [--untagged]` | Query tracks by tags or list untagged tracks |
| `memory feedback <track-id> --action accept\|skip\|reject [--reason TEXT]` | Record recommendation feedback |
| `memory feedbacks [--action accept\|skip\|reject]` | List recorded recommendation feedback |

## Architecture & Contracts

- **Composable Provider Interfaces (`provider`)**: Adding a new platform only requires implementing `provider.Provider` plus whichever capability interfaces the platform supports (`Catalog`, `SearchCapable`, `Categories`, `Discovery`, `Recommender`, `Library`, `LibraryWriter`, `BatchLibraryWriter`, `PlaylistDeleter`, `History`, `Taste`, `Auth`, `AuthPoller`), then registering it in `cmd/music/main.go`. Capabilities are discovered automatically with zero changes to `cli`.
- **Exact Namespaced IDs**: All entity IDs follow `provider:kind:id` (e.g. `netease:track:186016`, `netease:playlist:12345`, `netease:category:...`). Cross-provider IDs in a single command are rejected.
- **JSON Envelope & Exit Codes**: `--json` writes success envelopes to stdout and error envelopes (`ok: false`, `error: {code, message, details}`) to stderr. Exit codes: `0` success; `2` usage / invalid input / missing `--yes`; `3` not found; `4` unsupported / not configured / auth required / read-only; `5` upstream / rate limited / internal error.

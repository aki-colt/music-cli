# Roadmap

Music CLI is an Agent-first, lightweight, GUI-free cross-platform music CLI focused on **personalized recommendation** and **large playlist governance** — without downloading local audio files.

## Completed Milestones

- [x] **Unified Agent-First CLI (`platform` + `memory` + `guide`)**
  - Deterministic `--json` envelopes, stable exit codes (`0`/`2`/`3`/`4`/`5`), per-command `--help`, and root `music guide`.
  - Structured track search (`--artist`, `--album`, `--time`, `--duration`, `--version`, `--sort`) with strict `UNSUPPORTED` enforcement.
  - Batch `--stdin` pipelines, `--dry-run` previews, and explicit `--yes` confirmation guard for destructive playlist deletion.
  - Composable `provider` interface layer with automatic capability discovery.
- [x] **Open Relational Cognitive Layer (`internal/memory`)**
  - Powered by `ent` ORM (zero reflection, type-safe, auto-migrating).
  - Local pure-Go SQLite out of the box, with seamless PostgreSQL and MariaDB/MySQL support via environment variables.
  - Supports playlist/likes metadata sync, multi-dimensional `namespace:value` tagging, untagged queries, and recommendation feedback.
- [x] **First Live-Verified Platform: Netease Cloud Music (`netease`)**
  - Pure standard-library `weapi` & `eapi` encryption, desktop QR login handoff + polling + `0600` local session storage.
  - Full live-verified search, details, related tracks, daily recommendations, categories, playlist CRUD (with native batch mutations), likes, recent plays, and weekly/all-time top tracks.

## Official Provider Roadmap

Each provider implements `provider.Provider` plus whichever capability interfaces the upstream platform genuinely supports; unsupported capabilities and search options are always declared honestly and rejected with `UNSUPPORTED`.

| Priority | Provider ID | Target Platform | Planned Scope & Notes | Status |
| :-: | --- | --- | --- | --- |
| 1 | `netease` | Netease Cloud Music | Full catalog, recommendations, categories, playlist CRUD, likes, recent & top history, QR auth | Done |
| 2 | `qq` | QQ Music | QQ/WeChat QR auth, catalog search, radar/guess recommendations, categories, playlist CRUD, likes | Planned |
| 3 | `ytmusic` | YouTube Music | InnerTube protocol, full playlist CRUD, likes, play history, related tracks & home recommendations | Planned |
| 4 | `spotify` | Spotify | OAuth 2.0, rich native search filters (`--artist`, `--album`, `--time`), playlist CRUD, likes, recent & top tracks (unsupported endpoints reported honestly) | Planned |
| 5 | `subsonic` | Subsonic / Navidrome | Standard open REST API for self-hosted libraries (search, playlist CRUD, starred likes, recent plays) | Planned |
| 6 | `bilibili` | Bilibili | QR auth, audio/video search, favorites/folder reading & management for ACG/doujin/cover discovery | Planned |

## Future Directions

- **Incremental Playlist Governance Helpers**: Better diffing and resumable batch checkpoints for multi-thousand-track libraries.
- **Cross-Platform Track Matching**: Optional ISRC / metadata matching helpers in the `memory` layer to assist Agents migrating or mirroring playlists across providers.
- **Read-Only Taste Signal Sources**: Optional enrichment adapters (e.g. Last.fm) to feed additional listening history and similarity signals into Agent recommendations.

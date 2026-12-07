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
- [x] **All 6 Official Roadmap Platforms Live-Verified (`v0.2.0`)**
  - **Netease Cloud Music (`netease`)**: Pure stdlib `weapi` & `eapi` encryption, desktop QR login, full catalog, related tracks, daily recommendations, categories, playlist CRUD (batch), likes, recent & weekly/all-time top tracks.
  - **QQ Music (`qq`)**: WeChat QR login (`music.login.LoginServer.Login`), catalog search, similar tracks, daily 30 recommendations, categories, playlist CRUD (auto `tid -> dirId` & `songMid -> songId`), likes, and recent plays.
  - **Spotify (`spotify`)**: Pure Web Player channel (Pathfinder GraphQL + `spclient` `playlist/v2`, zero Developer App or Premium required), anonymous catalog search (`--artist`, `--album`, year `--time`) & track details, plus `sp_dc` cookie playlist CRUD & likes.
  - **YouTube Music (`ytmusic`)**: InnerTube `WEB_REMIX` + SHA-1 `SAPISIDHASH` cookie auth, search, track details, related tracks, recommendations, categories, playlist CRUD (auto `setVideoId`), likes, and recent history.
  - **Bilibili (`bilibili`)**: Official Passport Web QR login, WBI MD5-signed search (`--artist`, `--sort popularity|newest`), track details, related videos, favorites folder CRUD (auto `bvid -> aid`), and watch history.
  - **Subsonic / Navidrome (`subsonic`)**: Standard Subsonic REST API v1.16.1 with MD5 salt+token auth, search, track details, similar tracks, genres, playlist CRUD (native batch), starred likes, and recent albums.

## Official Provider Roadmap

Each provider implements `provider.Provider` plus whichever capability interfaces the upstream platform genuinely supports; unsupported capabilities and search options are always declared honestly and rejected with `UNSUPPORTED`.

| Priority | Provider ID | Target Platform | Shipped Scope & Notes | Status |
| :-: | --- | --- | --- | --- |
| 1 | `netease` | Netease Cloud Music | Full catalog, related, recommendations, categories, playlist CRUD, likes, recent & top history, desktop QR auth | Done |
| 2 | `qq` | QQ Music | WeChat QR auth, catalog search, similar tracks, daily 30 recommendations, categories, playlist CRUD, likes, recent history | Done |
| 3 | `ytmusic` | YouTube Music | InnerTube `WEB_REMIX` + `SAPISIDHASH`, search, related, recommendations, categories, playlist CRUD, likes, recent history | Done |
| 4 | `spotify` | Spotify | Pure Web Player (Pathfinder + `spclient`, zero Developer App), anonymous search (`--artist`/`--album`/`--time`) & track get, `sp_dc` playlist CRUD & likes | Done |
| 5 | `subsonic` | Subsonic / Navidrome | Standard REST API v1.16.1 (MD5 salt+token), search, related, genres, playlist CRUD, starred likes, recent plays | Done |
| 6 | `bilibili` | Bilibili | Passport Web QR auth, WBI search (`--artist`/`--sort`), track get, related, favorites folder CRUD, watch history | Done |

## Future Directions

- **Incremental Playlist Governance Helpers**: Better diffing and resumable batch checkpoints for multi-thousand-track libraries.
- **Cross-Platform Track Matching**: Optional ISRC / metadata matching helpers in the `memory` layer to assist Agents migrating or mirroring playlists across providers.
- **Read-Only Taste Signal Sources**: Optional enrichment adapters (e.g. Last.fm) to feed additional listening history and similarity signals into Agent recommendations.

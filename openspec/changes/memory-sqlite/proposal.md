# Change: 标准 SQL 认知存储层 (`memory-sqlite`)

## 1. 目标

实现 `provider.MemoryStore` 的开放式标准 SQL 存储层（`internal/memory/sqlstore`）：默认开箱使用本地纯 Go SQLite，同时通过轻量 `Dialect` 抽象无缝支持 PostgreSQL、MariaDB/MySQL 等外部开源关系型数据库。

## 2. 约束与原则

- 仅存轻量曲目元数据快照、歌单归属映射、多维标签（`namespace:value`）和推荐反馈，**绝不存储音频文件**。
- 所有业务查询严格使用标准 SQL，仅通过 `Dialect` 接口隔离占位符（`?` vs `$1`）、自增主键 DDL 与 UPSERT 语法差异。
- 配置方式：
  - `MUSIC_CLI_DB_DRIVER`：`sqlite`（默认）| `postgres` | `mysql`（兼容 MariaDB）
  - `MUSIC_CLI_DB_DSN`（或 `MUSIC_CLI_DB`）：SQLite 文件路径或远端数据库连接串；未配置时默认 `$XDG_DATA_HOME/music-cli/memory.db`（回退 `~/.local/share/music-cli/memory.db`）。
- 所有批量写入（`SyncPlaylist`、`ApplyTags`）在单事务内原子提交。

## 3. 标准 SQL 表结构

- `tracks(track_id VARCHAR(255) PRIMARY KEY, provider VARCHAR(64), title TEXT, artists_json TEXT, album_json TEXT, duration_ms BIGINT, release_date VARCHAR(32), synced_at VARCHAR(64))`
- `playlist_tracks(playlist_id VARCHAR(255), track_id VARCHAR(255), position INTEGER, synced_at VARCHAR(64), PRIMARY KEY(playlist_id, track_id))`
- `track_tags(track_id VARCHAR(255), namespace VARCHAR(64), value VARCHAR(128), updated_at VARCHAR(64), PRIMARY KEY(track_id, namespace, value))`
- `feedbacks(id <auto_inc>, track_id VARCHAR(255), action VARCHAR(16), reason TEXT, created_at VARCHAR(64))`

## 4. 验收标准

- [x] `Dialect` 支持 `sqlite`、`postgres`、`mysql`（MariaDB）的占位符重写、DDL 生成与 UPSERT，具备单元测试。
- [x] `SyncPlaylist` 幂等同步曲目元数据与歌单曲目顺序映射。
- [x] `ApplyTags` 事务内原子增删 `namespace:value` 标签，返回每首曲目最终有序标签列表。
- [x] `ListTags` 支持按 `namespace` 过滤、按曲目数降序 + 标签名升序分页。
- [x] `QueryTracks` 支持 `--tag`（`all` / `any` 模式）、`--playlist-id`、`--untagged` 任意组合与分页。
- [x] `RecordFeedback` / `ListFeedbacks` 支持按 `action` 过滤与时间倒序分页。
- [x] 接入 `cmd/music/main.go`，用真实网易云歌单跑通 `memory sync → query --untagged → tag --stdin → tags → query --tag` 端到端实测。
- [x] `go test -race -v ./...` 与 `go vet ./...` 全部通过。

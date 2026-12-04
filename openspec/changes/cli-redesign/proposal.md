# Change: CLI v2 架构收敛与本地 SQLite 认知层设计 (`cli-v2-redesign`)

## 1. 背景与目标

`music-cli` 的核心定位是**面向 AI Agent 的跨平台音乐 CLI**：无 GUI、不做音频下载，直接连接用户正在使用的音乐平台，结合本地 SQLite 多维标签层，打通：
1. **个性化音乐推荐**：基于平台真实听歌数据与本地多维标签，在平台内发现候选并直接喜欢/收藏。
2. **平台歌单治理**：接管上千首混杂歌单，通过本地多维打标规划分拣方案，经 `--dry-run` 预演后批量在平台整理并持续维护。

原型阶段原有 10 个顶层命令组偏散，且缺少本地 SQLite 标签层与批量写入能力。本变更将顶层命令树收敛为 **`platform`（远端平台）** 与 **`memory`（本地 SQLite 认知层）** 两大命名空间，同时补齐批量操作与统一契约。

## 2. 非目标与反目标

- **不做**音频文件下载、无损音源解析或本地音乐文件缓存。
- **不做** Web UI / TUI 交互界面。
- **不在 CLI 内置**硬编码的推荐算法或自动分拣规则——决策与编排交给 AI Agent，CLI 只提供确定性、可组合、可预演的原语。
- **不向平台侧写标签**——平台原生标签保持只读，多维自定义标签全部沉淀在本地 SQLite。

## 3. 架构方案对比与选型

- **方案 1（未选）**：保留旧版 10 个顶层命令组，仅增量新增 `local` 组与批量参数。优点是零破坏，缺点是顶层工具面多达 11 个，Agent 认知负担重。
- **方案 2（已选）**：趁原型期直接重构收敛，将所有远端平台能力统一收口到 `platform` 下，本地 SQLite 认知能力收口到 `memory` 下。命令语义与边界（远端 vs 本地）零歧义。

## 4. CLI 命令树设计

全局选项：`--json`（输出 v1 JSON 信封，成功写 stdout，失败写 stderr）、`--provider <id>`（当 ID 无法推断平台或配置多平台时指定）、`--limit 1..100`、`--cursor <token>`。

### 4.1 `platform` — 远端音乐平台操作

```text
music platform list

music platform auth status
music platform auth begin

music platform track search [<query>] [--artist NAME] [--album NAME] [--time SPEC] [--duration SPEC] [--version TYPE] [--sort MODE] [--limit N] [--cursor TOKEN]
music platform track get <track-id>
music platform track related <track-id> [--include-known] [--limit N] [--cursor TOKEN]

music platform category list [--limit N] [--cursor TOKEN]
music platform category search <category-id>... [--mode all|any] [--limit N] [--cursor TOKEN]

music platform playlist list [--scope all|mine|saved|likes] [--limit N] [--cursor TOKEN]
music platform playlist tracks <playlist-id> [--limit N] [--cursor TOKEN]
music platform playlist find <track-id> [--playlist-id ID] [--limit N] [--cursor TOKEN]
music platform playlist create <name> [--dry-run]
music platform playlist add <playlist-id> <track-id>... [--stdin] [--dry-run]
music platform playlist remove <playlist-id> <track-id>... [--stdin] [--dry-run]
music platform playlist likes [--limit N] [--cursor TOKEN]
music platform playlist like <track-id>... [--stdin] [--dry-run]
music platform playlist unlike <track-id>... [--stdin] [--dry-run]

music platform profile recent [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]
music platform profile top [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]
music platform profile taste [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]
```

### 4.2 `memory` — 本地 SQLite 认知层（仅存元数据与标签，不存音频）

```text
music memory sync <playlist-id>
music memory sync --likes [--provider ID]

music memory tag <track-id>... [--add k:v]... [--remove k:v]...
music memory tag --stdin

music memory tags [--namespace k] [--limit N] [--cursor TOKEN]

music memory query [--tag k:v]... [--mode all|any] [--playlist-id ID] [--untagged] [--limit N] [--cursor TOKEN]

music memory feedback <track-id> --action accept|skip|reject [--reason TEXT]
music memory feedbacks [--action accept|skip|reject] [--limit N] [--cursor TOKEN]
```

## 5. 关键契约与设计决策

1. **精确 ID 统一命名**：
   - 原型期将原 `collection` 统一为 `playlist`（如 `netease:playlist:123`）。
   - 将平台侧只读标签统一重命名为 `category`（如 `netease:category:folk`），与本地 SQLite `memory` 的自定义 `tag`（`namespace:value`）彻底分离，避免概念混淆。
2. **批量写入与 `--stdin` 契约**：
   - `platform playlist add|remove` 与 `platform playlist like|unlike` 支持多个位置参数 `<track-id>...` 或 `--stdin`（每行一个 `track-id`）。
   - 批量写入返回逐条结果列表 `{items: [WriteResult...], summary: {total, changed, unchanged, failed}}`，支持整批 `--dry-run` 预演且保持幂等。
   - 批量操作严禁跨平台混传 ID（违者返回 `INVALID_ARGUMENT`）。
3. **结构化曲目搜索与“不支持参数必须报错”契约**：
   - `platform track search` 支持：
     - `[<query>]`：模糊关键词（`<query>`、`--artist`、`--album` 至少提供一个）
     - `--artist <name>`：歌手名
     - `--album <name>`：专辑名
     - `--time <spec>`：发行时间，支持 `YYYY`、`YYYY-MM`、`YYYY-MM-DD` 单值或 `..` 区间（如 `2020-01..2024-06-30`、`2020..`、`..2019-12-31`）
     - `--duration <spec>`：曲目时长（秒），支持精确值或 `..` 区间（如 `120..300`、`180..`、`..240`）
     - `--version <studio|live|acoustic|remaster|instrumental>`：版本类型
     - `--sort <relevance|newest|oldest|popularity>`：排序方式（默认 `relevance`）
   - **严禁静默忽略不支持的参数**：每个平台显式声明自身支持的搜索过滤项与排序方式（`SearchCapabilities`）。当调用方传入了当前平台不支持的过滤参数或排序方式（或平台不支持所传入的时间精度）时，CLI/Provider **必须直接返回 `UNSUPPORTED`（退出码 4）**，并在 `error.details` 中注明不支持的字段名，绝不允许静默忽略后返回宽泛结果。
4. **本地多维标签规范**：
   - 标签格式统一为 `namespace:value`（例如 `mood:chill`、`scene:coding`、`lang:jp`、`era:90s`），全部小写归一化存储。
   - `memory tag --stdin` 接受 JSONL 格式，便于 Agent 一次性给几十/上百首歌打标：
     ```json
     {"track_id":"netease:track:123","add":["scene:coding","mood:chill"],"remove":["mood:sad"]}
     ```
5. **SQLite 存储路径与轻量化**：
   - 默认路径：`$XDG_DATA_HOME/music-cli/memory.db`（未设置时回退到 `~/.local/share/music-cli/memory.db`），可通过环境变量 `MUSIC_CLI_DB` 或全局选项 `--db <path>` 覆盖（也方便测试隔离）。
   - 核心数据表：
     - `tracks`：曲目元数据快照（`track_id`, `provider`, `title`, `artists_json`, `album`, `duration_ms`, `synced_at`）
     - `playlist_tracks`：歌单与曲目映射快照（`playlist_id`, `track_id`, `position`, `synced_at`；喜欢列表使用 `<provider>:playlist:likes` 逻辑键）
     - `track_tags`：多维标签（`track_id`, `namespace`, `value`, `source`, `updated_at`）
     - `feedbacks`：推荐反馈（`id`, `track_id`, `action`, `reason`, `created_at`）
6. **错误码与退出码**：延续既有契约（0 正常；2 输入错误；3 未找到；4 不支持/未配置/需授权/只读；5 上游/内部错误），确保脚本与 Agent 可稳定分支处理。

## 6. 交付阶段划分

- **Phase 1（本变更先落地）**：CLI 命令树重构（`platform` + `memory` 解析与路由、`category` 与 `playlist` ID 统一、批量写入契约、结构化搜索参数与不支持参数强校验、更新 README 与完整单元测试）。
- **Phase 2（下一变更）**：本地 SQLite 存储层完整实现（接入 `memory` 命令组的所有读写、同步与查询能力）。
- **Phase 3（平台接入）**：按优先级依次接入首发三平台——**网易云音乐（`netease`）**、**QQ 音乐（`qq`）**、**Spotify（`spotify`）**，各平台诚实声明实际支持的能力矩阵（不支持的接口与搜索参数均显式返回 `UNSUPPORTED`）。

## 7. 验收标准

- [x] `music --help` 清晰展示 `platform` 与 `memory` 两大命令组及全部子命令。
- [x] `platform list`、`platform auth ...`、`platform track ...`、`platform category ...`、`platform playlist ...`、`platform profile ...` 参数校验、错误码、退出码、`--json` 输出全部有单元测试覆盖。
- [x] `platform playlist add|remove|like|unlike` 支持多 `<track-id>` 与 `--stdin` 批量输入及 `--dry-run`，拒绝跨平台 ID。
- [x] `platform track search` 支持 `--artist`、`--album`、`--time`、`--duration`、`--version`、`--sort`，且传入当前平台不支持的参数时直接报 `UNSUPPORTED`（退出码 4）。
- [x] `memory sync|tag|tags|query|feedback|feedbacks` 命令契约与参数校验完整定义并通过测试。
- [x] `go test ./...` 与 `go vet ./...` 全部通过。
- [x] [README.md](../../../README.md) 同步更新。

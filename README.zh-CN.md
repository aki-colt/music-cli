<p align="center">
  <img src="./docs/assets/logo.svg" width="96" height="96" alt="music-cli logo" />
</p>

<h1 align="center">music-cli</h1>

<p align="center">
  <strong>Agent-First Music CLI</strong><br />
  <a href="./README.md">English</a> | 简体中文
</p>

面向 AI Agent 的跨平台音乐 CLI。更轻、更快、无 GUI，不做音频下载，也不在本地保存歌曲文件，而是直接连接你正在使用的音乐平台，并搭配开放式关系型认知存储层（`ent` ORM：默认开箱本地 SQLite，无缝支持 PostgreSQL / MariaDB / MySQL），让 Agent 完成**理解口味 → 发现与推荐 → 直接收藏 → 治理与整理歌单**的完整闭环。

## 核心定位

- **Agent-First**：纯命令行工具，原生提供结构化 JSON（`--json`）、确定性退出码与错误码、`--dry-run` 预演、`--stdin` 批量管道、`music guide` 与全命令独立 `--help`。
- **不下载音频，直连平台**：所有曲目都留在你原本使用的音乐平台中，搜索、推荐、点喜欢和加歌单全部直接作用于平台账号。
- **两大顶层命名空间，边界零歧义**：
  - `platform`：远端音乐平台操作，已全量实机验证 **6 大平台**（**网易云 `netease`**、**QQ 音乐 `qq`**、**Spotify `spotify`**、**YouTube Music `ytmusic`**、**Bilibili `bilibili`**、**Subsonic / Navidrome `subsonic`**），全部免开发者应用开箱即用。
  - `memory`：本地/外置数据库认知层，只存曲目元数据快照、多维标签（`namespace:value`）和推荐反馈，绝不存音频。

## 构建和运行

核心使用 Go（`ent` ORM + 纯 Go 驱动，零 CGO 依赖），默认开箱即用本地 SQLite，也支持通过环境变量无缝切换至 PostgreSQL 或 MariaDB/MySQL：

- `MUSIC_CLI_DB_DRIVER`：`sqlite`（默认）| `postgres` | `mysql`（兼容 MariaDB）
- `MUSIC_CLI_DB_DSN` / `MUSIC_CLI_DB`：数据库连接串或本地 SQLite 路径（默认 `$XDG_DATA_HOME/music-cli/memory.db`）
- **平台会话配置**（均可通过 `platform auth begin` / `poll` 以 `0600` 权限落盘至 `~/.config/music-cli/sessions.json`，也支持环境变量覆盖）：
  - `netease`：桌面扫码登录（`platform auth begin --provider netease`）或 `MUSIC_CLI_NETEASE_COOKIE`
  - `qq`：微信扫码登录（`platform auth begin --provider qq`）或 `MUSIC_CLI_QQ_COOKIE`
  - `spotify`：纯 Web Player 通道——搜歌/详情免登录可用；个人歌单与红心通过浏览器 `sp_dc` Cookie（`platform auth poll <sp_dc> --provider spotify` 或 `MUSIC_CLI_SPOTIFY_COOKIE`）
  - `ytmusic`：浏览器 Cookie（含 `SAPISID` / `__Secure-3PAPISID`），通过 `platform auth poll <cookie> --provider ytmusic` 或 `MUSIC_CLI_YTMUSIC_COOKIE`
  - `bilibili`：官方 Passport 扫码登录（`platform auth begin --provider bilibili`）或 `MUSIC_CLI_BILIBILI_COOKIE`
  - `subsonic`：自托管服务凭据，通过 `platform auth poll "<url>|<user>|<password>" --provider subsonic` 或 `MUSIC_CLI_SUBSONIC_URL` / `MUSIC_CLI_SUBSONIC_USER` / `MUSIC_CLI_SUBSONIC_PASSWORD`

```sh
go install github.com/aki-colt/music-cli/cmd/music@latest

# 或从源码构建：
go test -race ./...
go vet ./...
go build -o music ./cmd/music
./music guide
./music --json platform list
```

## 命令速查

全局：`--json` 输出机器可读 JSON 信封；`--provider <平台>` 指定平台（由精确 ID 已能确定平台时可省略）；分页命令接受 `--limit 1..100` 和 `--cursor <游标>`。任意分组或子命令后均可追加 `--help` 查看详细用法。

### 根命令

| 命令 | 语义 |
| --- | --- |
| `guide` | 面向 Agent 的能力全景、核心强项与安全契约引导（支持 `--json`） |

### `platform`（远端音乐平台）

| 命令 | 语义 |
| --- | --- |
| `platform list` | 列出已注册平台、能力状态及支持的搜索过滤/排序项 |
| `platform auth status \| begin \| poll <key>` | 查询认证状态、启动扫码交接或轮询保存会话（`0600`） |
| `platform track search [<query>] [--artist NAME] [--album NAME] [--time SPEC] [--duration SPEC] [--version TYPE] [--sort MODE]` | 平台目录搜索；传入当前平台不支持的参数直接报 `UNSUPPORTED`（退出码 4） |
| `platform track get <track-id>` | 精确版本详情 |
| `platform track related <track-id> [--include-known]` | 从精确版本发现相似候选 |
| `platform track recommend` | 获取账号级个性化推荐曲目（如每日推荐及推荐理由） |
| `platform category list` | 读取平台原生分类（只读） |
| `platform category search <category-id>… [--mode all\|any]` | 按平台分类检索 |
| `platform playlist list [--scope all\|mine\|saved\|likes]` | 列出个人/收藏/喜欢歌单 |
| `platform playlist tracks <playlist-id>` | 查看歌单曲目及精确版本 |
| `platform playlist find <track-id> [--playlist-id ID]` | 查询曲目所在歌单 |
| `platform playlist create <name> [--dry-run]` | 显式创建自有歌单 |
| `platform playlist delete <playlist-id> [--dry-run] [--yes]` | 删除自有歌单（破坏性操作：非 `--dry-run` 时必须经用户同意并显式传 `--yes`） |
| `platform playlist add\|remove <playlist-id> <track-id>… [--stdin] [--dry-run]` | 批量增删歌单曲目，支持 `--stdin` 与预演 |
| `platform playlist likes` | 读取喜欢列表 |
| `platform playlist like\|unlike <track-id>… [--stdin] [--dry-run]` | 批量喜欢/取消喜欢，支持 `--stdin` 与预演 |
| `platform profile recent [--since YYYY-MM-DD\|RFC3339]` | 最近播放事件 |
| `platform profile top [--range week\|all] [--since YYYY-MM-DD\|RFC3339]` | 听歌排行（支持周榜 `week` 与历史总榜 `all`） |
| `platform profile taste [--since YYYY-MM-DD\|RFC3339]` | 平台侧口味摘要 |

### `memory`（关系型认知层）

| 命令 | 语义 |
| --- | --- |
| `memory sync <playlist-id> \| --likes [--provider ID]` | 将平台歌单或喜欢曲目元数据快照同步到本地/外置数据库 |
| `memory tag <track-id>… [--add k:v]… [--remove k:v]…` | 给曲目打/删多维标签（如 `scene:coding`、`mood:chill`） |
| `memory tag --stdin` | 通过 JSONL 批量打标（`{"track_id":"...","add":[...]}`） |
| `memory tags [--namespace k]` | 列出已有标签及曲目计数 |
| `memory query [--tag k:v]… [--mode all\|any] [--playlist-id ID] [--untagged]` | 多维标签筛选或查找未打标曲目 |
| `memory feedback <track-id> --action accept\|skip\|reject [--reason TEXT]` | 记录推荐反馈，避免重复踩雷 |
| `memory feedbacks [--action accept\|skip\|reject]` | 查询历史推荐反馈 |

## 接口与可扩展设计

- **零入侵接入新平台（`provider`）**：新平台只需实现 `provider.Provider` 及自身支持的若干小接口（`Catalog`、`SearchCapable`、`Categories`、`Discovery`、`Recommender`、`Library`、`LibraryWriter`、`BatchLibraryWriter`、`PlaylistDeleter`、`History`、`Taste`、`Auth`、`AuthPoller`），在 `cmd/music/main.go` 一行注册即可自动完成能力发现与路由，无需改动 `cli` 代码。
- **精确 ID**：统一为 `provider:kind:id`（如 `netease:track:186016`、`netease:playlist:12345`、`netease:category:...`）；拒绝跨平台混传 ID。
- **JSON 信封与退出码**：`--json` 成功只写 stdout，失败只写 stderr（`ok:false` + `error:{code,message,details}`）。退出码：0 正常；2 输入错误或缺少 `--yes`；3 找不到；4 不支持/未配置/需授权/只读；5 上游或内部错误。

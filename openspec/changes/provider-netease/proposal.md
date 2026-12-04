# Change: 接入网易云音乐 Provider (`provider-netease`)

## 1. 目标

实现第一个完整可用的真实音乐平台 Provider——**网易云音乐（`netease`）**，通过纯 Go 标准库完成 `weapi` 协议通信，并将 `netease` 注册进 `cmd/music/main.go`。

## 2. 能力矩阵与搜索契约

| 接口 | 支持能力 | 上游网易云接口 |
| --- | --- | --- |
| `Catalog` | `track search` / `track get` | `/weapi/cloudsearch/get/web`、`/weapi/v3/song/detail` |
| `SearchCapable` | Filters: `artist`, `album`；Sorts: `relevance`（其余参数由 CLI 自动拒为 `UNSUPPORTED`） | 同上 |
| `Discovery` | `track related` | `/weapi/v1/discovery/simiSong` |
| `Categories` | `category list` / `category search` | `/weapi/playlist/catalogue`、`/weapi/playlist/list` |
| `Library` | `playlist list` / `tracks` / `find` / `likes` | `/weapi/user/playlist`、`/weapi/v6/playlist/detail`、`/weapi/song/like/get` |
| `LibraryWriter` + `BatchLibraryWriter` | `playlist create` / 批量 `add`/`remove` / `like`/`unlike`（均支持 `--dry-run`） | `/weapi/playlist/create`、`/weapi/playlist/manipulate/tracks`、`/weapi/radio/like` |
| `History` | `profile recent` / `profile top` | `/weapi/play-record/song/list`、`/weapi/v1/play/record` |
| `Auth` | `auth status` / `auth begin`（二维码链接交接） | `/weapi/nuser/account/get`、`/weapi/login/qrcode/unikey` |

## 3. 鉴权与动态能力上报

- 通过环境变量 `MUSIC_CLI_NETEASE_COOKIE` 读取 Cookie（后续可扩展本地 session 文件）。
- 未配置 Cookie 时：`CapabilityStatus` 自动将 `playlist.*`、`profile.*` 上报为 `requires_auth`，调用时返回 `AUTH_REQUIRED`（退出码 4）；公开能力（`track search/get/related`、`category list/search`、`auth status/begin`）保持 `available`。
- 遵循“不在 CLI 采集密码/敏感凭据”原则，`auth begin` 申请二维码 `unikey` 并返回标准扫码链接 `https://music.163.com/login?codekey=<unikey>`。

## 4. 目录结构

```text
internal/provider/netease/
  crypto.go         # 纯标准库 weapi 加密（AES-128-CBC + RSA）
  client.go         # HTTP 客户端（支持自定义 BaseURL 与 *http.Client 以便 httptest 测试）
  provider.go       # Provider 根结构体、CapabilityReporter、SearchCapable
  catalog.go        # Catalog & Discovery
  categories.go     # Categories
  library.go        # Library, LibraryWriter & BatchLibraryWriter
  profile.go        # History (recent & top)
  auth.go           # Auth (status & begin)
  netease_test.go   # 全链路 httptest 单元测试
```

## 5. 验收标准

- [x] `weapi` 加密具备独立单元测试。
- [x] 所有已实现接口（搜索、详情、相似、分类、歌单读写、批量增删、喜欢、历史、认证）均通过 `httptest.Server` 单元测试验证请求路径、参数编码、响应映射与错误码转换。
- [x] 未登录态下访问需鉴权命令返回 `AUTH_REQUIRED`（退出码 4）；传入不支持的搜索参数（如 `--time`、`--sort newest`）返回 `UNSUPPORTED`（退出码 4）。
- [x] `music --json platform list` 正确展示 `netease` 及完整能力矩阵与 `search` 过滤/排序支持列表。
- [x] `go test -race -v ./...` 与 `go vet ./...` 全部通过。

# Netease Provider Implementation Plan (`provider-netease`)

**Spec:** [proposal.md](./proposal.md)

### Task 1: `weapi` 加密与 HTTP 客户端底座
**Files:** `internal/provider/netease/crypto.go`, `internal/provider/netease/client.go`, `internal/provider/netease/crypto_test.go`
- [x] **Step 1 (RED):** 编写 `crypto_test.go`，测试 `encryptWeAPI` 输出 `params`/`encSecKey` 格式与合法性。
- [x] **Step 2 (GREEN):** 用纯 Go 标准库实现 `crypto.go`（AES-128-CBC + RSA）和 `client.go`（支持自定义 `BaseURL`、`Cookie`、统一上游错误映射）。
- [x] **Step 3 (VERIFY):** 运行 `go test -v ./internal/provider/netease`。

### Task 2: Provider 根结构体与公开能力（`Catalog`、`Discovery`、`Categories`、`Auth`）
**Files:** `provider.go`, `catalog.go`, `categories.go`, `auth.go`, `netease_test.go`
- [x] **Step 1 (RED):** 在 `netease_test.go` 用 `httptest.Server` 编写搜索、详情、相似歌曲、分类列表/检索、认证状态/扫码交接及未登录 `CapabilityStatus` 测试。
- [x] **Step 2 (GREEN):** 实现 `provider.go`、`catalog.go`、`categories.go`、`auth.go`。
- [x] **Step 3 (VERIFY):** 运行 `go test -v ./internal/provider/netease`。

### Task 3: 个人音乐库、批量写入与听歌画像（`Library`、`LibraryWriter`、`BatchLibraryWriter`、`History`）
**Files:** `library.go`, `profile.go`, `netease_test.go`
- [x] **Step 1 (RED):** 补充歌单列表、歌单曲目、查找曲目、新建歌单（含 `--dry-run`）、批量增删歌单曲目（`/weapi/playlist/manipulate/tracks`）、喜欢列表/喜欢操作、最近播放/听歌排行测试。
- [x] **Step 2 (GREEN):** 实现 `library.go` 与 `profile.go`。
- [x] **Step 3 (VERIFY):** 运行 `go test -v ./internal/provider/netease`。

### Task 4: 注册到 `cmd/music/main.go` 与端到端验证
**Files:** `cmd/music/main.go`, `README.md`
- [x] **Step 1:** 在 `cmd/music/main.go` 中一行注册 `netease.NewFromEnv()`。
- [x] **Step 2:** 运行 `go test -race -v ./...`、`go vet ./...`、`go build` 并实测 `./music --json platform list`。

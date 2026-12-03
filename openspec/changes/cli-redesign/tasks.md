# CLI v2 Redesign Implementation Plan (`cli-v2-redesign`)

**Goal:** 将 `music-cli` 重构收敛为 `platform`（远端平台）与 `memory`（本地 SQLite 认知层）两大顶层命名空间，统一 `playlist`/`category` 精确 ID，补齐批量写入与 `--stdin` 契约，并建立全量单元测试。

**Architecture:** 在 `api/v1` 中统一资源 ID 与批量/本地标签数据契约；在 `provider` 中对齐 `Categories`/`Library`/`LibraryWriter` 并定义 `MemoryStore` 接口供 Phase 2 SQLite 注入；在 `internal/cli` 中实现两/三级命令解析、可重复选项与 `--stdin` 批量管道。

**Tech Stack:** Go 1.22+（Phase 1 保持零第三方依赖，仅使用 Go 标准库）。

**Spec:** [proposal.md](./proposal.md)

## Global Constraints
- Go 1.22+，Phase 1 不引入任何第三方模块。
- 精确 ID 格式严格为 `provider:kind:native_id`，统一使用 `playlist` 和 `category` 替代旧 `collection` 和 `tag`。
- `--json` 成功响应仅写 stdout，失败响应仅写 stderr；退出码保持 0/2/3/4/5。
- 批量写入严禁跨平台混传 ID，支持 `--dry-run` 且保持幂等。
- 本地多维标签格式为 `namespace:value`，小写归一化存储。

## Review Focus
1. **批量 `--stdin` 混入空行、空白字符或跨平台 ID**：空行应忽略，若有效输入为空返回 `INVALID_ARGUMENT`；任一条跨平台或非法 ID 必须整批拒绝且不执行任何写入。
2. **可重复选项与不可重复选项混用**：`--add`、`--remove`、`--tag` 允许重复指定；`--provider`、`--limit`、`--mode` 等单值选项重复仍须报 `USAGE`。
3. **`memory sync` 的互斥与必填校验**：必须二选一传入 `<playlist-id>` 或 `--likes`，同时传入或均未传入时返回 `USAGE` / `INVALID_ARGUMENT`。
4. **`memory tag` 的 `--stdin` 与位置参数互斥**：传 `--stdin` 时不可同时传位置 `<track-id>` 或 `--add`/`--remove`；非 `--stdin` 时至少需要一个 `<track-id>` 和至少一个 `--add` 或 `--remove`。
5. **`platform` 下非法子模块或缺少动作**：如 `music platform`、`music platform track`、`music platform unknown list` 须返回 `USAGE`（退出码 2），不发生 panic。

---

### Task 1: 升级 `api/v1` 类型与契约
**Files:**
- Modify: `api/v1/types.go`
- Modify: `api/v1/types_test.go`

- [x] **Step 1 (RED):** 更新 `api/v1/types_test.go`，新增 `PlaylistKind`/`CategoryKind` ID 解析、本地标签 `ParseMemoryTag`（`namespace:value` 校验与小写归一化）、`BatchWriteResult` JSON 序列化测试，运行 `go test ./api/v1` 确认失败。
- [x] **Step 2 (GREEN):** 更新 `api/v1/types.go`，完成 `Playlist`/`Category`/`BatchWriteResult`/`MemoryTag`/`FeedbackAction` 等类型与函数实现。
- [x] **Step 3 (VERIFY):** 运行 `go test -v ./api/v1` 确认全部通过。

### Task 2: 对齐 `provider` 接口与新增 `MemoryStore` 抽象
**Files:**
- Modify: `provider/interfaces.go`

- [x] **Step 1:** 将 `provider/interfaces.go` 中的 `Tags`/`Collection*` 接口对齐为 `Categories`/`Playlist*` 命名，并新增 `MemoryStore` 接口（`SyncPlaylist`、`SyncLikes`、`ApplyTags`、`ListTags`、`QueryTracks`、`RecordFeedback`、`ListFeedbacks`）供 CLI 与后续 SQLite 实现对接。
- [x] **Step 2:** 运行 `go vet ./provider` 确认编译通过。

### Task 3: 重构 `internal/cli` 为 v2 命令树（`platform` + `memory`）与批量管道
**Files:**
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/invoke.go`
- Modify: `internal/cli/cli_test.go`

- [x] **Step 1 (RED):** 重写 `internal/cli/cli_test.go`，覆盖：
  - `platform list`、`platform auth status|begin`、`platform track search|get|related`、`platform category list|search`、`platform playlist list|tracks|find|create|add|remove|likes|like|unlike`、`platform profile recent|top|taste`
  - `platform playlist add|remove|like|unlike` 的多参数、`--stdin`、空输入、跨平台拒绝、`--dry-run` 批量汇总
  - `memory sync|tag|tags|query|feedback|feedbacks` 的参数校验、可重复 flag、`--stdin` JSONL 批量打标及 `MemoryStore` 路由
  - `--help`、`--json` 信封与 0/2/3/4/5 退出码
  运行 `go test ./internal/cli` 确认失败。
- [x] **Step 2 (GREEN):** 重构 `internal/cli/cli.go` 与 `internal/cli/invoke.go`，实现新命令树解析、批量输入读取、`platform` 与 `memory` 执行分发。
- [x] **Step 3 (VERIFY):** 运行 `go test -v ./internal/cli` 确认全部通过。

### Task 4: 更新入口 `cmd/music/main.go`、`README.md` 与全量验证
**Files:**
- Modify: `cmd/music/main.go`
- Modify: `README.md`

- [x] **Step 1:** 更新 `cmd/music/main.go` 接入带 `os.Stdin` 与默认 `MemoryStore`（nil/未配置）的 `cli.Run`。
- [x] **Step 2:** 同步更新 `README.md` 中的命令速查与接口契约。
- [x] **Step 3:** 运行 `go test -v ./...`、`go vet ./...`、`go build -o music ./cmd/music` 并实测 `./music --help`、`./music --json platform list`，验证全部通过后勾选 `proposal.md` 与 `tasks.md`。

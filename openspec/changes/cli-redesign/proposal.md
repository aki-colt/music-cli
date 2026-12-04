# Change: Unified CLI Namespaces & Composable Provider Layer (`cli-redesign`)

## 1. Goals
Consolidate Music CLI into two clean top-level namespaces — `platform` (remote music platforms) and `memory` (local/external relational cognitive layer) — plus a root `guide` command and per-command `--help`, while introducing composable provider interfaces, structured search filters with strict `UNSUPPORTED` enforcement, and `--stdin` batch mutations.

## 2. Non-Goals
- No audio downloading, lossless stream extraction, or local audio caching.
- No GUI / Web UI / TUI.
- No hard-coded recommendation algorithms inside the CLI; orchestration belongs to the AI Agent.

## 3. Key Contracts
- **Exact IDs**: `provider:kind:id` using `track`, `playlist`, and `category` (separating read-only platform categories from local `memory` multi-dimensional `namespace:value` tags).
- **Structured Track Search**: `platform track search [<query>] [--artist] [--album] [--time] [--duration] [--version] [--sort]`. Any filter or sort not declared by the provider's `SearchCapabilities` must fail fast with `UNSUPPORTED` (exit `4`) and never be silently ignored.
- **Batch Mutations & Safety**: `playlist add|remove|like|unlike` support multi-arg and `--stdin` pipelines with `--dry-run`. `playlist delete` requires explicit `--yes` unless `--dry-run` is set. Cross-provider IDs are rejected.
- **Composable Provider Registry**: Adding a platform requires only implementing `provider.Provider` + supported optional capability interfaces and registering it in `cmd/music/main.go`.

## 4. Acceptance Criteria
- [x] Root `guide` command (text & `--json`) and per-group / per-command `--help`.
- [x] Full unit test coverage for `platform` and `memory` routing, flags, error codes, and exit codes.
- [x] Batch `--stdin` writes, `--dry-run`, `--yes` delete confirmation, and cross-provider ID rejection.
- [x] Strict `UNSUPPORTED` rejection for undeclared search filters/sorts.
- [x] `go test -race ./...` and `go vet ./...` pass.

# CLI Redesign Implementation Tasks (`cli-redesign`)

**Spec:** [proposal.md](./proposal.md)

- [x] **Task 1 (`api/v1`):** Define `PlaylistKind`, `CategoryKind`, `BatchWriteResult`, `MemoryTag`, `MemoryFeedback`, `TrackSearchQuery`, `TimeRange`, `DurationRange`, and `SearchCapabilities` with unit tests.
- [x] **Task 2 (`provider`):** Implement composable `Provider` interfaces (`Catalog`, `SearchCapable`, `Categories`, `Discovery`, `Recommender`, `Library`, `LibraryWriter`, `BatchLibraryWriter`, `PlaylistDeleter`, `History`, `Taste`, `Auth`, `AuthPoller`, `MemoryStore`) and automatic `Registry.Inspect` capability discovery.
- [x] **Task 3 (`internal/cli`):** Split CLI into `cli.go`, `parse.go`, `platform.go`, `memory.go`, `help.go`, and `guide.go`; implement batch `--stdin` pipelines, `--yes` delete guard, and strict `UNSUPPORTED` search validation with full unit tests.
- [x] **Task 4 (`cmd/music` & docs):** Wire `cli.App` in `cmd/music/main.go`, update `README.md`, and verify with `go test -race ./...` and `go vet ./...`.

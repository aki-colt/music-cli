# Contributing to Music CLI

Thank you for your interest in contributing to Music CLI! This guide explains the repository layout, how to add new music platform providers cleanly, and how to collaborate effectively using AI coding Agents.

## Principles & Standards

- **Idiomatic Go**: Favor small, composable interfaces, focused files, table-driven tests, and zero unnecessary dependencies.
- **English Everywhere**: Keep all Go comments, commit messages, OpenSpec documents, and default documentation in English (`README.zh-CN.md` is the only Chinese translation).
- **Honest Capability Reporting**: Never silently ignore unsupported flags or fake data. If a platform does not support a capability or search filter, omit the interface or declare it in `SearchCapabilities` so the CLI fails fast with `UNSUPPORTED` (exit `4`).
- **Safety First**: Mutations must support `--dry-run` and be idempotent. Destructive operations (`platform playlist delete`) require explicit user consent (`--yes`). Never download or cache audio files.

## Project Structure

```text
music-cli/
├── api/v1/                     # Shared JSON contracts, exact IDs, search ranges, error codes
├── cmd/music/                  # Binary entry point (wires providers & lazy memory store)
├── internal/
│   ├── cli/                    # Command parser, help registry, root guide, platform/memory dispatch
│   ├── memory/                 # ent-backed MemoryStore (SQLite default, Postgres, MySQL/MariaDB)
│   │   └── ent/schema/         # ent schema definitions (Track, PlaylistTrack, TrackTag, Feedback)
│   ├── provider/
│   │   └── netease/            # Netease Cloud Music adapter (reference implementation)
│   └── session/                # Local 0600 session persistence (~/.config/music-cli/sessions.json)
├── openspec/                   # Spec-driven development charter & change proposals
│   ├── project.md              # Project-wide architectural & workflow rules
│   ├── changes/                # Active/completed feature proposals & task checklists
│   └── specs/                  # Long-lived specifications
├── provider/                   # Composable Provider interfaces & automatic Registry.Inspect
├── ROADMAP.md                  # Official milestones & provider roadmap
└── README.md                   # English README (README.zh-CN.md for Simplified Chinese)
```

## Adding a New Platform Provider

Adding a platform from [ROADMAP.md](./ROADMAP.md) requires **zero changes** to `internal/cli` or `provider`:

1. Create a new package under `internal/provider/<id>/` (e.g. `internal/provider/qq/`).
2. Implement `provider.Provider` (`ID() string`, `DisplayName() string`).
3. Implement only the optional capability interfaces the platform genuinely supports (see `provider/interfaces.go`):
   - `Catalog`, `SearchCapable`, `Categories`, `Discovery`, `Recommender`
   - `Library`, `LibraryWriter`, `BatchLibraryWriter`, `PlaylistDeleter`
   - `History`, `Taste`, `Auth`, `AuthPoller`, `CapabilityReporter`
4. Keep HTTP clients and base URLs injectable via functional options (`WithBaseURL`, `WithHTTPClient`) so unit tests run deterministically offline against `httptest.Server`.
5. Register the provider with one line in `cmd/music/main.go`:
   ```go
   reg, _ := provider.NewRegistry(
       netease.NewFromEnv(),
       myprovider.NewFromEnv(),
   )
   ```
6. Run verification before opening a PR:
   ```sh
   go test -race -v ./...
   go vet ./...
   ```

## Developing with AI Coding Agents

Music CLI is built **for** Agents and **with** Agents using a spec-driven, test-driven closed loop:

1. **Prime the Agent with Context First**:
   Point your coding Agent to `openspec/project.md`, `ROADMAP.md`, and the relevant files in `provider/interfaces.go` before asking it to write code. You can also let the Agent run `./music --json guide` and `./music --json platform list` to inspect live CLI contracts.
2. **Spec Before Code (`openspec/changes/<change-id>/`)**:
   For any new feature or provider, ask the Agent to create:
   - `proposal.md`: Goals, capability matrix, non-goals, and concrete acceptance criteria.
   - `tasks.md`: Bite-sized, independently testable tasks.
   Review and approve the proposal before implementation begins.
3. **Enforce TDD (RED → GREEN → VERIFY)**:
   - Require failing unit tests first (using `httptest.Server` for providers and `t.TempDir()` SQLite files for memory store changes).
   - Never accept "looks good" without actual command output from `go test -race ./...` and `go vet ./...`.
4. **Live Verification & Safety**:
   - Test read endpoints and `--dry-run` writes first against real platform accounts.
   - Only run live write/delete verification on dedicated temporary playlists with explicit user approval, and clean them up afterward.
   - Never commit real cookies, tokens, or personal `sessions.json` / `memory.db` files.

## Database Schema Changes (`ent`)

If you modify schemas under `internal/memory/ent/schema/`, regenerate `ent` code and run tests:

```sh
go generate ./internal/memory/ent
go test -race ./...
```

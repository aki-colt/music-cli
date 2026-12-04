# Music CLI — OpenSpec Project Charter

## Product Positioning
An Agent-first, lightweight, GUI-free cross-platform music CLI. It never downloads or stores audio files locally. Instead, it connects directly to the user's music platforms and pairs them with an open relational cognitive layer (`ent` ORM: local SQLite by default, with seamless PostgreSQL and MariaDB/MySQL support) to power:
1. **Personalized Music Recommendation**: Combine real platform listening signals with multi-dimensional local tags to discover, recommend, and like/save tracks directly on the platform.
2. **Large Playlist Governance**: Turn messy thousand-track playlists into clean, structured playlists via multi-dimensional tagging, `--dry-run` previews, and batch platform mutations.

## Technical Constraints
- **Language & Architecture**: Idiomatic Go with composable small interfaces (`provider.Provider` + optional capability interfaces) so adding new platforms requires zero changes to `cli` or `provider`.
- **Output Contract**: `--json` writes structured JSON envelopes to stdout on success and stderr on failure, with deterministic exit codes (`0`/`2`/`3`/`4`/`5`).
- **Honest Capability Reporting**: Unsupported capabilities or search options (`--time`, `--duration`, `--version`, `--sort`) must fail fast with `UNSUPPORTED` (exit `4`) rather than being silently ignored.
- **Safety Boundaries**: All mutations support `--dry-run` and idempotency; destructive actions (`platform playlist delete`) require explicit user confirmation via `--yes`. Names are never used as mutation keys; exact namespaced IDs (`provider:kind:id`) are mandatory.
- **Documentation Language**: All code comments, specs, plans, and the default `README.md` are maintained in English (`README.zh-CN.md` is provided as a Chinese translation of the README).

## Closed-Loop Workflow (OpenSpec + Superpowers)
1. **Proposal & Plan (`openspec/changes/<change-id>/`)**: Write `proposal.md` (goals, non-goals, contracts, acceptance criteria) and `tasks.md` before implementation.
2. **TDD**: Write failing tests first (RED), implement minimal passing code (GREEN), and keep `go test -race ./...` and `go vet ./...` green.
3. **Verification**: Run real test suites and live verification before claiming completion.

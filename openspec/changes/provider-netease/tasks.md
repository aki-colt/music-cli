# Netease Provider Implementation Tasks (`provider-netease`)

**Spec:** [proposal.md](./proposal.md)

- [x] **Task 1:** Implement pure-stdlib `weapi` / `eapi` crypto and HTTP client (`crypto.go`, `client.go`, `crypto_test.go`).
- [x] **Task 2:** Implement `Provider`, `Catalog`, `Discovery`, `Recommender`, `Categories`, `Auth`, and `AuthPoller` with local `0600` session store (`internal/session`).
- [x] **Task 3:** Implement `Library`, `LibraryWriter`, native `BatchLibraryWriter`, `PlaylistDeleter`, and `History` (`recent` + `top --range week|all`).
- [x] **Task 4:** Register `netease.NewFromEnv()` in `cmd/music/main.go` and complete full unit + live verification.

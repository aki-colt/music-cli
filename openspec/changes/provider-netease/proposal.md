# Change: Netease Cloud Music Provider (`provider-netease`)

## 1. Goal
Implement the first full-featured music platform provider (`netease`) using pure Go standard library crypto (`weapi` AES-128-CBC + RSA and `eapi` AES-128-ECB + MD5), local `0600` session persistence, and complete live + `httptest` verification.

## 2. Capability Matrix
- `Catalog` + `SearchCapable`: `/eapi/cloudsearch/pc` (filters: `artist`, `album`; sort: `relevance`), `/weapi/v3/song/detail`
- `Discovery` + `Recommender`: `/weapi/v1/discovery/simiSong`, `/weapi/v3/discovery/recommend/songs`
- `Categories`: `/weapi/playlist/catalogue`, `/weapi/playlist/list`
- `Library` + `LibraryWriter` + `BatchLibraryWriter` + `PlaylistDeleter`: `/weapi/user/playlist`, `/weapi/v6/playlist/detail`, `/weapi/song/like/get`, `/weapi/playlist/create`, `/weapi/playlist/remove`, `/weapi/playlist/manipulate/tracks`, `/weapi/radio/like`
- `History`: `/weapi/play-record/song/list`, `/weapi/v1/play/record` (`--range week|all`)
- `Auth` + `AuthPoller`: `/weapi/nuser/account/get`, `/api/login/qrcode/unikey`, `/api/login/qrcode/client/login` (desktop UA + `X-Real-IP`, auto-saved to `~/.config/music-cli/sessions.json`)

## 3. Acceptance Criteria
- [x] Pure-stdlib `weapi` and `eapi` encryption unit tests pass.
- [x] All provider capabilities verified via `httptest.Server` unit tests and live Netease account integration (including full playlist CRUD and strict pagination).
- [x] Unauthenticated account capabilities report `requires_auth` (`AUTH_REQUIRED`, exit `4`); unsupported search filters fail with `UNSUPPORTED` (exit `4`).
- [x] `go test -race ./...` and `go vet ./...` pass.

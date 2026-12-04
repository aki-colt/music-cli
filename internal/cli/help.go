package cli

import "strings"

const rootHelpText = `Music CLI — Agent-first cross-platform music & playlist governance

Usage: music [--json] [--provider ID] <guide|platform|memory> ... [options]

  guide                       Concise Agent capability & contract guide
  platform ...                Remote music platform operations (use 'platform --help')
  memory ...                  Local SQLite metadata, tags & feedback (use 'memory --help')

Global options:
  --json                      Emit structured JSON envelope (stdout=ok, stderr=error)
  --provider ID               Select provider when not inferred from an exact ID
  -h, --help                  Show help for any group or command
`

var helpRegistry = map[string]string{
	"": rootHelpText,

	"guide": `Usage: music [--json] guide

Print a concise overview of Music CLI's capabilities, strengths, and safety rules for Agents.
`,

	"platform": `Usage: music [--json] [--provider ID] platform <domain> <action> [args] [options]

  platform list               List registered providers, capabilities, and search support
  platform auth ...           Authentication status, QR/OAuth handoff & polling
  platform track ...          Search catalog, inspect tracks, discover related tracks
  platform category ...       Browse and search read-only platform categories
  platform playlist ...       Read/write playlists and likes (supports --stdin & --dry-run)
  platform profile ...        Read recent plays, top tracks, and taste snapshot

Run 'music platform <domain> --help' or 'music platform <domain> <action> --help' for details.
`,

	"platform.list": `Usage: music [--json] platform list

List all registered music platform providers along with their capability matrix
and declared search filters/sorts.
`,

	"platform.auth": `Usage: music [--json] [--provider ID] platform auth <status|begin|poll>

  status                      Check current authentication status
  begin                       Start QR/OAuth handoff and return handoff_url + key
  poll <key>                  Poll QR/device authorization and persist session locally
`,

	"platform.auth.status": `Usage: music [--json] [--provider ID] platform auth status

Check whether the selected provider has an active authenticated session.
`,

	"platform.auth.begin": `Usage: music [--json] [--provider ID] platform auth begin

Start platform authorization handoff (e.g. QR login URL). Never collects passwords in CLI.
`,

	"platform.auth.poll": `Usage: music [--json] [--provider ID] platform auth poll <key>

Poll authorization status for <key>. When authorized, persists the session locally (0600).
`,

	"platform.track": `Usage: music [--json] [--provider ID] platform track <search|get|related|recommend>

  search [<query>] [filters]  Search platform catalog with structured filters/sort
  get <track-id>              Get exact track details
  related <track-id>          Discover related candidate tracks from a seed track
  recommend                   Get personalized account-level track recommendations
`,

	"platform.track.search": `Usage: music [--json] [--provider ID] platform track search [<query>] [options]

Search platform catalog. At least one of <query>, --artist, or --album is required.
Passing an option unsupported by the selected provider returns UNSUPPORTED (exit 4).

Options:
  --artist NAME               Filter by artist name
  --album NAME                Filter by album name
  --time SPEC                 Release date: YYYY, YYYY-MM, YYYY-MM-DD, or FROM..TO
  --duration SPEC             Duration in seconds: SEC or MIN..MAX
  --version TYPE              studio | live | acoustic | remaster | instrumental
  --sort MODE                 relevance | newest | oldest | popularity
  --limit N                   Page size (1..100, default 20)
  --cursor TOKEN              Opaque pagination cursor
`,

	"platform.track.get": `Usage: music [--json] platform track get <track-id>

Fetch exact details for a namespaced track ID (e.g. netease:track:186016).
`,

	"platform.track.related": `Usage: music [--json] platform track related <track-id> [--include-known] [--limit N] [--cursor TOKEN]

Discover related candidate tracks seeded from an exact track ID.
`,

	"platform.track.recommend": `Usage: music [--json] [--provider ID] platform track recommend [--limit N] [--cursor TOKEN]

Fetch personalized track recommendations for the authenticated account (e.g. daily recommendations).
`,

	"platform.category": `Usage: music [--json] [--provider ID] platform category <list|search>

  list                        List read-only platform categories
  search <category-id>...     Search tracks by platform category IDs
`,

	"platform.category.list": `Usage: music [--json] [--provider ID] platform category list [--limit N] [--cursor TOKEN]

List read-only platform categories (e.g. genres, scenes, languages).
`,

	"platform.category.search": `Usage: music [--json] platform category search <category-id>... [--mode all|any] [--limit N] [--cursor TOKEN]

Find tracks matching one or more platform category IDs from the same provider.
`,

	"platform.playlist": `Usage: music [--json] [--provider ID] platform playlist <action>

  list                        List playlists (--scope all|mine|saved|likes)
  tracks <playlist-id>        List tracks inside a playlist
  find <track-id>             Find which playlists contain a track
  create <name>               Create a new playlist (--dry-run)
  delete <playlist-id>        Delete a playlist (requires --yes or --dry-run)
  add <playlist-id> ...       Add tracks to a playlist (--stdin, --dry-run)
  remove <playlist-id> ...    Remove tracks from a playlist (--stdin, --dry-run)
  likes                       List liked tracks
  like <track-id>...          Like tracks (--stdin, --dry-run)
  unlike <track-id>...        Unlike tracks (--stdin, --dry-run)
`,

	"platform.playlist.list": `Usage: music [--json] [--provider ID] platform playlist list [--scope all|mine|saved|likes] [--limit N] [--cursor TOKEN]

List playlists for the authenticated account.
`,

	"platform.playlist.tracks": `Usage: music [--json] platform playlist tracks <playlist-id> [--limit N] [--cursor TOKEN]

List tracks inside an exact playlist ID (e.g. netease:playlist:12345).
`,

	"platform.playlist.find": `Usage: music [--json] platform playlist find <track-id> [--playlist-id ID] [--limit N] [--cursor TOKEN]

Find playlists containing <track-id>, optionally scoped to a single --playlist-id.
`,

	"platform.playlist.create": `Usage: music [--json] [--provider ID] platform playlist create <name> [--dry-run]

Create a new user-owned playlist on the platform.
`,

	"platform.playlist.delete": `Usage: music [--json] platform playlist delete <playlist-id> [--dry-run] [--yes]

Delete a user-owned playlist on the platform.
SAFETY: Destructive operation. Without --dry-run, you MUST obtain explicit user
consent and pass --yes; otherwise the command refuses to run (exit 2).
`,

	"platform.playlist.add": `Usage: music [--json] platform playlist add <playlist-id> <track-id>... [--stdin] [--dry-run]

Add one or more tracks to a playlist. All IDs must belong to the same provider.
Use --stdin to read one track ID per line.
`,

	"platform.playlist.remove": `Usage: music [--json] platform playlist remove <playlist-id> <track-id>... [--stdin] [--dry-run]

Remove one or more tracks from a playlist. All IDs must belong to the same provider.
Use --stdin to read one track ID per line.
`,

	"platform.playlist.likes": `Usage: music [--json] [--provider ID] platform playlist likes [--limit N] [--cursor TOKEN]

List tracks liked by the authenticated account.
`,

	"platform.playlist.like": `Usage: music [--json] platform playlist like <track-id>... [--stdin] [--dry-run]

Like one or more tracks on the platform. Use --stdin to read one track ID per line.
`,

	"platform.playlist.unlike": `Usage: music [--json] platform playlist unlike <track-id>... [--stdin] [--dry-run]

Unlike one or more tracks on the platform. Use --stdin to read one track ID per line.
`,

	"platform.profile": `Usage: music [--json] [--provider ID] platform profile <recent|top|taste>

  recent                      Recent play events (--since YYYY-MM-DD|RFC3339)
  top                         Top played tracks (--since YYYY-MM-DD|RFC3339)
  taste                       Platform taste summary (--since YYYY-MM-DD|RFC3339)
`,

	"platform.profile.recent": `Usage: music [--json] [--provider ID] platform profile recent [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]

List recent play events for the authenticated account.
`,

	"platform.profile.top": `Usage: music [--json] [--provider ID] platform profile top [--range week|all] [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]

List top played tracks for the authenticated account (default range: week).
`,

	"platform.profile.taste": `Usage: music [--json] [--provider ID] platform profile taste [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]

Retrieve platform-side taste summary when supported by the provider.
`,

	"memory": `Usage: music [--json] memory <sync|tag|tags|query|feedback|feedbacks> [options]

Local SQLite cognitive layer (metadata snapshots, multi-dimensional tags, and
recommendation feedback — never stores audio files).

  sync <playlist-id>|--likes  Sync track metadata from a platform playlist or likes
  tag ...                     Add/remove multi-dimensional tags (namespace:value)
  tags [--namespace k]        List local tags and track counts
  query [filters]             Query tracks by tags or find --untagged tracks
  feedback <track-id> ...     Record recommendation feedback (accept|skip|reject)
  feedbacks [--action ...]    List recorded feedback history

Run 'music memory <action> --help' for details.
`,

	"memory.sync": `Usage: music [--json] memory sync <playlist-id> | --likes [--provider ID]

Sync lightweight track metadata from a platform playlist or likes list into local SQLite.
`,

	"memory.tag": `Usage: music [--json] memory tag <track-id>... [--add k:v]... [--remove k:v]...
       music [--json] memory tag --stdin

Add or remove normalized multi-dimensional tags (namespace:value, e.g. scene:coding).
With --stdin, reads JSONL lines: {"track_id":"...","add":[...],"remove":[...]}.
`,

	"memory.tags": `Usage: music [--json] memory tags [--namespace k] [--limit N] [--cursor TOKEN]

List existing local tags and how many tracks carry each tag.
`,

	"memory.query": `Usage: music [--json] memory query [--tag k:v]... [--mode all|any] [--playlist-id ID] [--untagged] [--limit N] [--cursor TOKEN]

Query locally synced tracks by multi-dimensional tags, or list --untagged tracks.
`,

	"memory.feedback": `Usage: music [--json] memory feedback <track-id> --action accept|skip|reject [--reason TEXT]

Record user feedback on a recommended track to improve future recommendations.
`,

	"memory.feedbacks": `Usage: music [--json] memory feedbacks [--action accept|skip|reject] [--limit N] [--cursor TOKEN]

List historical recommendation feedback entries.
`,
}

func helpFor(pos []string) string {
	// Walk from most specific prefix (e.g. platform.playlist.delete) down to root.
	for n := min(len(pos), 3); n >= 1; n-- {
		key := strings.Join(pos[:n], ".")
		if text, ok := helpRegistry[key]; ok {
			return text
		}
	}
	return rootHelpText
}

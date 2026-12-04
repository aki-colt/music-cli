package cli

type guideDoc struct {
	Name        string            `json:"name"`
	Positioning string            `json:"positioning"`
	Strengths   []string          `json:"strengths"`
	Namespaces  map[string]string `json:"namespaces"`
	Rules       []string          `json:"rules"`
	ExitCodes   map[string]string `json:"exit_codes"`
}

func agentGuideDoc() guideDoc {
	return guideDoc{
		Name:        "Music CLI",
		Positioning: "Agent-first, lightweight, GUI-free cross-platform music CLI. Never downloads audio; operates directly on your music platforms with an optional local SQLite memory layer.",
		Strengths: []string{
			"Personalized music recommendation based on real platform playlists, likes, listening history, and local multi-dimensional tags.",
			"Large playlist governance: organize messy thousand-track playlists into clean, structured playlists by mood, scene, genre, language, or era.",
			"Direct platform mutations with --dry-run preview, batch --stdin pipelines, and idempotent writes — no local audio files needed.",
			"Honest cross-platform contracts: structured --json output, exact namespaced IDs (provider:kind:id), and strict UNSUPPORTED errors instead of silent fallbacks.",
		},
		Namespaces: map[string]string{
			"guide":    "Show this Agent capability overview and contract rules.",
			"platform": "Remote music platform operations: list, auth, track, category, playlist, profile.",
			"memory":   "Local SQLite cognitive layer (metadata snapshots, multi-dimensional namespace:value tags, recommendation feedback; zero audio).",
		},
		Rules: []string{
			"Always pass --json when invoked by an Agent or script (success on stdout, structured errors on stderr).",
			"Run 'music --json platform list' first to inspect each provider's available capabilities and supported search filters/sorts.",
			"Never guess IDs from names; always use exact provider:kind:id values returned by previous commands.",
			"Unsupported search options (--time, --duration, --version, --sort) fail fast with UNSUPPORTED (exit 4); never expect silent ignoring.",
			"Destructive operations such as 'platform playlist delete' require explicit user consent: preview with --dry-run first, and only pass --yes after the user agrees.",
			"Run '<command> --help' on any group or command for exact flags and usage.",
		},
		ExitCodes: map[string]string{
			"0": "success",
			"2": "usage, invalid ID, invalid argument, or missing confirmation (--yes)",
			"3": "resource not found",
			"4": "unsupported capability/option, not configured, requires auth, or read-only",
			"5": "upstream error, rate limited, or internal error",
		},
	}
}

const agentGuideText = `Music CLI — Agent Guide

What It Is:
  An Agent-first, lightweight, GUI-free cross-platform music CLI.
  It never downloads or stores audio files locally; it operates directly on
  the music platforms you already use, paired with a lightweight local SQLite
  memory layer for tags and feedback.

Core Strengths:
  1. Personalized Recommendation
     Read real listening signals (playlists, likes, recent plays, top tracks)
     plus local multi-dimensional tags to discover and recommend tracks, then
     like or add them directly to the user's platform playlists.
  2. Large Playlist Governance
     Turn messy thousand-track playlists into clean, well-structured playlists
     using local multi-dimensional tags (e.g. scene:coding, mood:chill, lang:jp)
     and safe batch playlist mutations (--stdin, --dry-run).
  3. Built for Agents
     Deterministic --json envelopes, exact namespaced IDs (provider:kind:id),
     batch pipelines, and honest capability reporting.

Top-Level Namespaces:
  music guide                 Show this overview (supports --json)
  music platform ...          Remote music platforms (list, auth, track, category, playlist, profile)
  music memory ...            Local SQLite metadata, tags & recommendation feedback

Key Contract & Safety Rules:
  - Always use --json in Agent/script calls (stdout=success, stderr=error).
  - Run 'music --json platform list' to check each platform's capabilities and supported search filters/sorts.
  - Passing an unsupported search option (--time, --duration, --version, --sort) returns UNSUPPORTED (exit 4) instead of silently ignoring it.
  - Deleting a playlist ('platform playlist delete') is destructive: always get explicit user consent first, preview with --dry-run, and pass --yes only after confirmation.
  - Append --help to any group or command (e.g. 'music platform track search --help') for exact flags.
`

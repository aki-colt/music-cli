// Package cli exposes the Music CLI command contract independently of any
// concrete music platform or storage backend.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	v1 "musiccli/api/v1"
	"musiccli/provider"
)

const helpText = `Music CLI — Agent-first cross-platform music & playlist governance

Usage: music [--json] [--provider ID] <platform|memory> ... [options]

Platform commands (remote music platforms):
  platform list
  platform auth status | begin | poll <key>
  platform track search [<query>] [--artist NAME] [--album NAME] [--time SPEC] [--duration SPEC] [--version TYPE] [--sort MODE] [--limit N] [--cursor TOKEN]
  platform track get <track-id>
  platform track related <track-id> [--include-known] [--limit N] [--cursor TOKEN]
  platform category list [--limit N] [--cursor TOKEN]
  platform category search <category-id>... [--mode all|any] [--limit N] [--cursor TOKEN]
  platform playlist list [--scope all|mine|saved|likes] [--limit N] [--cursor TOKEN]
  platform playlist tracks <playlist-id> [--limit N] [--cursor TOKEN]
  platform playlist find <track-id> [--playlist-id ID] [--limit N] [--cursor TOKEN]
  platform playlist create <name> [--dry-run]
  platform playlist add <playlist-id> <track-id>... [--stdin] [--dry-run]
  platform playlist remove <playlist-id> <track-id>... [--stdin] [--dry-run]
  platform playlist likes [--limit N] [--cursor TOKEN]
  platform playlist like <track-id>... [--stdin] [--dry-run]
  platform playlist unlike <track-id>... [--stdin] [--dry-run]
  platform profile recent [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]
  platform profile top [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]
  platform profile taste [--since YYYY-MM-DD|RFC3339] [--limit N] [--cursor TOKEN]

Memory commands (local SQLite metadata, tags & feedback — no audio stored):
  memory sync <playlist-id> | --likes [--provider ID]
  memory tag <track-id>... [--add k:v]... [--remove k:v]...
  memory tag --stdin
  memory tags [--namespace k] [--limit N] [--cursor TOKEN]
  memory query [--tag k:v]... [--mode all|any] [--playlist-id ID] [--untagged] [--limit N] [--cursor TOKEN]
  memory feedback <track-id> --action accept|skip|reject [--reason TEXT]
  memory feedbacks [--action accept|skip|reject] [--limit N] [--cursor TOKEN]

IDs use exact provider:kind:id (e.g. netease:track:123, netease:playlist:456).
Use --json for structured JSON envelopes (stdout on success, stderr on error).
`

// App wires CLI I/O streams, registered platform providers, and local memory store.
type App struct {
	Registry *provider.Registry
	Memory   provider.MemoryStore
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
}

// Run parses args, executes the command, writes formatted output, and returns a POSIX exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	stdout := a.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := a.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	stdin := a.Stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}

	asJSON := isJSON(args)
	inv, showHelp, cliErr := parse(args)
	if showHelp {
		_, _ = fmt.Fprint(stdout, helpText)
		return 0
	}

	envelope := v1.Envelope{SchemaVersion: v1.Version, Command: inv.command, Provider: inv.provider}
	if cliErr == nil {
		var result any
		if strings.HasPrefix(inv.command, "memory.") {
			envelope.Provider, result, cliErr = a.executeMemory(ctx, inv, stdin)
		} else {
			envelope.Provider, result, cliErr = a.executePlatform(ctx, inv, stdin)
		}
		if cliErr == nil {
			data, err := json.Marshal(result)
			if err == nil {
				envelope.OK, envelope.Data = true, data
				if asJSON {
					err = encode(stdout, envelope, false)
				} else {
					err = encode(stdout, result, true)
				}
				if err == nil {
					return 0
				}
			}
			envelope.OK, envelope.Data = false, nil
			cliErr = failure(v1.InternalCode, "could not encode output", nil)
		}
	}

	if asJSON {
		envelope.Error = cliErr
		_ = encode(stderr, envelope, false)
	} else {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", cliErr.Code, cliErr.Message)
	}
	return exitStatus(cliErr.Code)
}

func failure(code v1.Code, message string, details map[string]any) *v1.Error {
	if details == nil {
		details = map[string]any{}
	}
	return &v1.Error{Code: code, Message: message, Details: details}
}

func codeFor(status v1.Status) v1.Code {
	switch status {
	case v1.RequiresAuth:
		return v1.AuthRequiredCode
	case v1.NotConfigured:
		return v1.NotConfiguredCode
	default:
		return v1.UnsupportedCode
	}
}

func statusError(p string, cap v1.Capability, status v1.Status) *v1.Error {
	return failure(codeFor(status), fmt.Sprintf("%s is %s", cap, status),
		map[string]any{"provider": p, "capability": cap, "status": status})
}

func exitStatus(code v1.Code) int {
	switch code {
	case v1.UsageCode, v1.InvalidIDCode, v1.InvalidArgumentCode, v1.InvalidCursorCode:
		return 2
	case v1.NotFoundCode:
		return 3
	case v1.UnsupportedCode, v1.NotConfiguredCode, v1.AuthRequiredCode, v1.ReadOnlyCode:
		return 4
	default:
		return 5
	}
}

func encode(w io.Writer, value any, pretty bool) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(value)
}

func typed(err error) *v1.Error {
	var out *v1.Error
	if errors.As(err, &out) {
		if out.Details == nil {
			return failure(out.Code, out.Message, nil)
		}
		return out
	}
	return failure(v1.InternalCode, err.Error(), nil)
}

// Package cli exposes a versioned command contract independently of any service.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "musiccli/api/v1"
	"musiccli/provider"
)

const help = `Music CLI — vendor-neutral catalog and music library

Usage: music [--json] [--provider ID] <group> <command> [arguments] [options]

  platforms list
  catalog search <words> [--limit N] [--cursor TOKEN]
  tracks get <track-id>
  tags list | get <tag-id>
  tags search <tag-id>... [--mode all|any] [--limit N] [--cursor TOKEN]
  discover related <track-id> [--include-known]
  collections list [--scope all|mine|saved|likes]
  collections entries <collection-id>
  collections find-track <track-id> [--collection-id ID]
  collections create <name> [--dry-run]
  collections add|remove <collection-id> <track-id> [--dry-run]
  likes list | status <track-id>
  likes add|remove <track-id> [--dry-run]
  history recent|top [--since YYYY-MM-DD|RFC3339]
  taste snapshot [--since YYYY-MM-DD|RFC3339]
  auth status | begin

IDs are exact provider:kind:id. List-like commands accept --limit and --cursor.
An ID's provider can select the adapter; otherwise use --provider if necessary.
Use --json for a v1 machine-readable envelope; error envelopes go to stderr.
`

type command struct {
	min     int
	max     int
	kinds   []v1.Kind
	cap     v1.Capability
	paged   bool
	options []string
}

var contracts = map[string]command{
	"platforms.list":         {},
	"catalog.search":         {min: 1, max: 1, cap: v1.CatalogSearch, paged: true},
	"tracks.get":             {min: 1, max: 1, kinds: []v1.Kind{v1.TrackKind}, cap: v1.TrackGet},
	"tags.list":              {cap: v1.PlatformTags, paged: true},
	"tags.get":               {min: 1, max: 1, kinds: []v1.Kind{v1.TagKind}, cap: v1.PlatformTags},
	"tags.search":            {min: 1, max: 100, cap: v1.TagSearch, paged: true, options: []string{"mode"}},
	"discover.related":       {min: 1, max: 1, kinds: []v1.Kind{v1.TrackKind}, cap: v1.DiscoverBySeed, paged: true, options: []string{"include-known"}},
	"collections.list":       {cap: v1.CollectionRead, paged: true, options: []string{"scope"}},
	"collections.entries":    {min: 1, max: 1, kinds: []v1.Kind{v1.CollectionKind}, cap: v1.CollectionRead, paged: true},
	"collections.find-track": {min: 1, max: 1, kinds: []v1.Kind{v1.TrackKind}, cap: v1.CollectionRead, paged: true, options: []string{"collection-id"}},
	"collections.create":     {min: 1, max: 1, cap: v1.CollectionCreate, options: []string{"dry-run"}},
	"collections.add":        {min: 2, max: 2, kinds: []v1.Kind{v1.CollectionKind, v1.TrackKind}, cap: v1.CollectionWrite, options: []string{"dry-run"}},
	"collections.remove":     {min: 2, max: 2, kinds: []v1.Kind{v1.CollectionKind, v1.TrackKind}, cap: v1.CollectionWrite, options: []string{"dry-run"}},
	"likes.list":             {cap: v1.LikesRead, paged: true},
	"likes.status":           {min: 1, max: 1, kinds: []v1.Kind{v1.TrackKind}, cap: v1.LikesRead},
	"likes.add":              {min: 1, max: 1, kinds: []v1.Kind{v1.TrackKind}, cap: v1.LikesWrite, options: []string{"dry-run"}},
	"likes.remove":           {min: 1, max: 1, kinds: []v1.Kind{v1.TrackKind}, cap: v1.LikesWrite, options: []string{"dry-run"}},
	"history.recent":         {cap: v1.HistoryRecent, paged: true, options: []string{"since"}},
	"history.top":            {cap: v1.HistoryTop, paged: true, options: []string{"since"}},
	"taste.snapshot":         {cap: v1.TasteSnapshot, paged: true, options: []string{"since"}},
	"auth.status":            {},
	"auth.begin":             {cap: v1.AccountAuth},
}

type invocation struct {
	command  string
	provider string
	args     []string
	flags    map[string]string
	page     v1.PageRequest
}

func failure(code v1.Code, message string, details map[string]any) *v1.Error {
	if details == nil {
		details = map[string]any{}
	}
	return &v1.Error{Code: code, Message: message, Details: details}
}

func isJSON(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" {
			return true
		}
	}
	return false
}

func parse(args []string) (inv invocation, showHelp bool, err *v1.Error) {
	inv.flags = map[string]string{}
	inv.page.Limit = 20
	pos := make([]string, 0, len(args))
	known := map[string]bool{"json": true, "provider": false, "limit": false,
		"cursor": false, "mode": false, "scope": false, "collection-id": false,
		"dry-run": true, "include-known": true, "since": false}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if arg == "-h" || arg == "--help" {
			return inv, true, nil
		}
		if strings.HasPrefix(arg, "-") {
			name, value, inline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			isBool, exists := known[name]
			if !exists || !strings.HasPrefix(arg, "--") {
				return inv, false, failure(v1.UsageCode, "unknown option", map[string]any{"option": arg})
			}
			if _, duplicate := inv.flags[name]; duplicate {
				return inv, false, failure(v1.UsageCode, "repeated option", map[string]any{"option": arg})
			}
			if isBool {
				if inline {
					return inv, false, failure(v1.UsageCode, "boolean option does not take a value", map[string]any{"option": arg})
				}
				value = "true"
			} else if !inline {
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "--") {
					return inv, false, failure(v1.UsageCode, "option requires a value", map[string]any{"option": arg})
				}
				i++
				value = args[i]
			}
			if value == "" {
				return inv, false, failure(v1.InvalidArgumentCode, "option value is empty", map[string]any{"option": arg})
			}
			inv.flags[name] = value
		} else {
			pos = append(pos, arg)
		}
	}
	if len(pos) == 0 && len(inv.flags) == 0 {
		return inv, true, nil
	}
	if len(pos) < 2 {
		return inv, false, failure(v1.UsageCode, "expected a command group and action (use --help)", nil)
	}
	inv.command = pos[0] + "." + pos[1]
	inv.args = pos[2:]
	spec, ok := contracts[inv.command]
	if !ok || len(inv.args) < spec.min || len(inv.args) > spec.max {
		return inv, false, failure(v1.UsageCode, "unknown command or wrong argument count (use --help)", nil)
	}
	inv.provider = inv.flags["provider"]
	if inv.provider != "" && !v1.ValidProvider(inv.provider) {
		return inv, false, failure(v1.InvalidArgumentCode, "invalid provider ID", nil)
	}
	allowed := map[string]bool{"json": true, "provider": inv.command != "platforms.list"}
	for _, opt := range spec.options {
		allowed[opt] = true
	}
	if spec.paged {
		allowed["limit"], allowed["cursor"] = true, true
	}
	options := make([]string, 0, len(inv.flags))
	for name := range inv.flags {
		options = append(options, name)
	}
	sort.Strings(options)
	for _, name := range options {
		if !allowed[name] {
			return inv, false, failure(v1.UsageCode, "option is not valid for this command", map[string]any{"option": name})
		}
	}
	if raw := inv.flags["limit"]; raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return inv, false, failure(v1.InvalidArgumentCode, "limit must be from 1 to 100", nil)
		}
		inv.page.Limit = limit
	}
	inv.page.Cursor = inv.flags["cursor"]
	if len(inv.page.Cursor) > 4096 {
		return inv, false, failure(v1.InvalidCursorCode, "cursor is too long", nil)
	}
	if s := inv.flags["scope"]; s != "" && s != "all" && s != "mine" && s != "saved" && s != "likes" {
		return inv, false, failure(v1.InvalidArgumentCode, "unknown collection scope", nil)
	}
	if mode := strings.ToLower(inv.flags["mode"]); mode != "" && mode != "all" && mode != "any" {
		return inv, false, failure(v1.InvalidArgumentCode, "mode must be all or any", nil)
	}
	if since := inv.flags["since"]; since != "" {
		if _, dateErr := time.Parse("2006-01-02", since); dateErr != nil {
			if _, stampErr := time.Parse(time.RFC3339, since); stampErr != nil {
				return inv, false, failure(v1.InvalidArgumentCode, "since must be a date or RFC3339 timestamp", nil)
			}
		}
	}
	checkID := func(id string, kind v1.Kind) *v1.Error {
		p, _, err := v1.ParseID(id, kind)
		if err != nil {
			return failure(v1.InvalidIDCode, err.Error(), map[string]any{"value": id})
		}
		if inv.provider == "" {
			inv.provider = p
		}
		if inv.provider != p {
			return failure(v1.InvalidArgumentCode, "all IDs must belong to the selected provider", map[string]any{"value": id})
		}
		return nil
	}
	for i, kind := range spec.kinds {
		if err := checkID(inv.args[i], kind); err != nil {
			return inv, false, err
		}
	}
	if inv.command == "tags.search" {
		for _, raw := range inv.args {
			if err := checkID(raw, v1.TagKind); err != nil {
				return inv, false, err
			}
		}
	}
	if cid := inv.flags["collection-id"]; cid != "" {
		if err := checkID(cid, v1.CollectionKind); err != nil {
			return inv, false, err
		}
	}
	if (inv.command == "catalog.search" || inv.command == "collections.create") && strings.TrimSpace(inv.args[0]) == "" {
		return inv, false, failure(v1.InvalidArgumentCode, "argument must not be blank", nil)
	}
	return inv, false, nil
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

func Run(ctx context.Context, args []string, stdout, stderr io.Writer, registry provider.Registry) int {
	asJSON := isJSON(args)
	inv, showHelp, cliErr := parse(args)
	if showHelp {
		fmt.Fprint(stdout, help)
		return 0
	}
	envelope := v1.Envelope{SchemaVersion: v1.Version, Command: inv.command, Provider: inv.provider}
	if cliErr == nil {
		var result any
		envelope.Provider, result, cliErr = execute(ctx, inv, registry)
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
		fmt.Fprintf(stderr, "%s: %s\n", cliErr.Code, cliErr.Message)
	}
	return exitStatus(cliErr.Code)
}

func execute(ctx context.Context, inv invocation, registry provider.Registry) (string, any, *v1.Error) {
	if inv.command == "platforms.list" {
		keys := make([]string, 0, len(registry))
		for p := range registry {
			keys = append(keys, p)
		}
		sort.Strings(keys)
		infos := make([]v1.ProviderInfo, 0, len(keys))
		for _, p := range keys {
			if registry[p].Capabilities == nil {
				continue
			}
			info, err := registry[p].Capabilities.Info(ctx)
			if err != nil {
				return p, nil, typed(err)
			}
			infos = append(infos, info)
		}
		return "", v1.NewPage(infos, nil), nil
	}
	p := inv.provider
	if p == "" {
		if len(registry) > 1 {
			return p, nil, failure(v1.InvalidArgumentCode, "select a provider with --provider", nil)
		}
		for key := range registry {
			p = key
		}
	}
	set, ok := registry[p]
	if !ok {
		return p, nil, failure(v1.NotConfiguredCode, "no adapter configured for this provider", map[string]any{
			"provider": p, "capability": contracts[inv.command].cap, "status": v1.NotConfigured,
		})
	}
	if cap := contracts[inv.command].cap; cap != "" && set.Capabilities != nil {
		info, err := set.Capabilities.Info(ctx)
		if err != nil {
			return p, nil, typed(err)
		}
		if status := info.Capabilities[cap]; status != "" && status != v1.Available {
			return p, nil, statusError(p, cap, status)
		}
	}
	result, err := invoke(ctx, p, inv, set)
	if err != nil {
		return p, nil, typed(err)
	}
	return p, result, nil
}

func typed(err error) *v1.Error {
	var out *v1.Error
	if errors.As(err, &out) {
		if out.Details == nil {
			return failure(out.Code, out.Message, nil)
		}
		return out
	}
	return failure(v1.InternalCode, "provider returned an unclassified error", nil)
}

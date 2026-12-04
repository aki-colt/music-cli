package cli

import (
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

const unlimitedArgs = -1

type commandSpec struct {
	min     int
	max     int // -1 means unlimited
	cap     v1.Capability
	paged   bool
	options []string
}

var contracts = map[string]commandSpec{
	"guide":                    {min: 0, max: 0},
	"platform.list":            {min: 0, max: 0},
	"platform.auth.status":     {min: 0, max: 0},
	"platform.auth.begin":      {min: 0, max: 0, cap: v1.AccountAuth},
	"platform.auth.poll":       {min: 1, max: 1, cap: v1.AccountAuth},
	"platform.track.search":    {min: 0, max: 1, cap: v1.CatalogSearch, paged: true, options: []string{"artist", "album", "time", "duration", "version", "sort"}},
	"platform.track.get":       {min: 1, max: 1, cap: v1.TrackGet},
	"platform.track.related":   {min: 1, max: 1, cap: v1.DiscoverBySeed, paged: true, options: []string{"include-known"}},
	"platform.track.recommend": {min: 0, max: 0, cap: v1.TrackRecommend, paged: true},
	"platform.category.list":   {min: 0, max: 0, cap: v1.PlatformCategories, paged: true},
	"platform.category.search": {min: 1, max: 100, cap: v1.CategorySearch, paged: true, options: []string{"mode"}},
	"platform.playlist.list":   {min: 0, max: 0, cap: v1.PlaylistRead, paged: true, options: []string{"scope"}},
	"platform.playlist.tracks": {min: 1, max: 1, cap: v1.PlaylistRead, paged: true},
	"platform.playlist.find":   {min: 1, max: 1, cap: v1.PlaylistRead, paged: true, options: []string{"playlist-id"}},
	"platform.playlist.create": {min: 1, max: 1, cap: v1.PlaylistCreate, options: []string{"dry-run"}},
	"platform.playlist.delete": {min: 1, max: 1, cap: v1.PlaylistDelete, options: []string{"dry-run", "yes"}},
	"platform.playlist.add":    {min: 1, max: unlimitedArgs, cap: v1.PlaylistWrite, options: []string{"stdin", "dry-run"}},
	"platform.playlist.remove": {min: 1, max: unlimitedArgs, cap: v1.PlaylistWrite, options: []string{"stdin", "dry-run"}},
	"platform.playlist.likes":  {min: 0, max: 0, cap: v1.LikesRead, paged: true},
	"platform.playlist.like":   {min: 0, max: unlimitedArgs, cap: v1.LikesWrite, options: []string{"stdin", "dry-run"}},
	"platform.playlist.unlike": {min: 0, max: unlimitedArgs, cap: v1.LikesWrite, options: []string{"stdin", "dry-run"}},
	"platform.profile.recent":  {min: 0, max: 0, cap: v1.HistoryRecent, paged: true, options: []string{"since"}},
	"platform.profile.top":     {min: 0, max: 0, cap: v1.HistoryTop, paged: true, options: []string{"since", "range"}},
	"platform.profile.taste":   {min: 0, max: 0, cap: v1.TasteSnapshot, paged: true, options: []string{"since"}},

	"memory.sync":      {min: 0, max: 1, options: []string{"likes"}},
	"memory.tag":       {min: 0, max: unlimitedArgs, options: []string{"add", "remove", "stdin"}},
	"memory.tags":      {min: 0, max: 0, paged: true, options: []string{"namespace"}},
	"memory.query":     {min: 0, max: 0, paged: true, options: []string{"tag", "mode", "playlist-id", "untagged"}},
	"memory.feedback":  {min: 1, max: 1, options: []string{"action", "reason"}},
	"memory.feedbacks": {min: 0, max: 0, paged: true, options: []string{"action"}},
}

type flagDef struct {
	isBool     bool
	repeatable bool
}

var knownFlags = map[string]flagDef{
	"json":          {isBool: true},
	"provider":      {},
	"limit":         {},
	"cursor":        {},
	"mode":          {},
	"scope":         {},
	"playlist-id":   {},
	"dry-run":       {isBool: true},
	"yes":           {isBool: true},
	"stdin":         {isBool: true},
	"include-known": {isBool: true},
	"since":         {},
	"range":         {},
	"artist":        {},
	"album":         {},
	"time":          {},
	"duration":      {},
	"version":       {},
	"sort":          {},
	"likes":         {isBool: true},
	"add":           {repeatable: true},
	"remove":        {repeatable: true},
	"namespace":     {},
	"tag":           {repeatable: true},
	"untagged":      {isBool: true},
	"action":        {},
	"reason":        {},
}

type invocation struct {
	command  string
	provider string
	args     []string
	flags    map[string]string
	multi    map[string][]string
	page     v1.PageRequest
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

func parse(args []string) (inv invocation, helpOut string, err *v1.Error) {
	inv.flags = map[string]string{}
	inv.multi = map[string][]string{}
	inv.page.Limit = 20

	pos := make([]string, 0, len(args))
	wantHelp := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if arg == "-h" || arg == "--help" {
			wantHelp = true
			continue
		}
		if strings.HasPrefix(arg, "-") {
			name, value, inline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			def, exists := knownFlags[name]
			if !exists || !strings.HasPrefix(arg, "--") {
				if wantHelp {
					continue
				}
				return inv, "", failure(v1.UsageCode, "unknown option", map[string]any{"option": arg})
			}
			if !def.repeatable {
				if _, dup := inv.flags[name]; dup {
					return inv, "", failure(v1.UsageCode, "repeated option", map[string]any{"option": arg})
				}
			}
			if def.isBool {
				if inline {
					return inv, "", failure(v1.UsageCode, "boolean option does not take a value", map[string]any{"option": arg})
				}
				value = "true"
			} else if !inline {
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "--") {
					if wantHelp {
						continue
					}
					return inv, "", failure(v1.UsageCode, "option requires a value", map[string]any{"option": arg})
				}
				i++
				value = args[i]
			}
			if value == "" {
				return inv, "", failure(v1.InvalidArgumentCode, "option value is empty", map[string]any{"option": arg})
			}
			if def.repeatable {
				inv.multi[name] = append(inv.multi[name], value)
			} else {
				inv.flags[name] = value
			}
		} else {
			pos = append(pos, arg)
		}
	}

	if wantHelp {
		return inv, helpFor(pos), nil
	}
	if len(pos) == 0 && len(inv.flags) == 0 && len(inv.multi) == 0 {
		return inv, rootHelpText, nil
	}
	cmd, rest, cmdErr := resolveCommand(pos)
	if cmdErr != nil {
		return inv, "", cmdErr
	}
	inv.command = cmd
	inv.args = rest

	spec, ok := contracts[inv.command]
	if !ok || len(inv.args) < spec.min || (spec.max != unlimitedArgs && len(inv.args) > spec.max) {
		return inv, "", failure(v1.UsageCode, "unknown command or wrong argument count (use --help)", nil)
	}

	if err := validateOptions(&inv, spec); err != nil {
		return inv, "", err
	}
	if err := validateCommandArgs(&inv); err != nil {
		return inv, "", err
	}
	return inv, "", nil
}

func resolveCommand(pos []string) (string, []string, *v1.Error) {
	if len(pos) == 0 {
		return "", nil, failure(v1.UsageCode, "expected a command (use --help)", nil)
	}
	if pos[0] == "guide" {
		return "guide", pos[1:], nil
	}
	if len(pos) < 2 {
		return "", nil, failure(v1.UsageCode, "expected a command group and action (use --help)", nil)
	}
	switch pos[0] {
	case "platform":
		if pos[1] == "list" {
			return "platform.list", pos[2:], nil
		}
		if len(pos) < 3 {
			return "", nil, failure(v1.UsageCode, "expected platform <domain> <action> (use --help)", nil)
		}
		return "platform." + pos[1] + "." + pos[2], pos[3:], nil
	case "memory":
		return "memory." + pos[1], pos[2:], nil
	default:
		return "", nil, failure(v1.UsageCode, "unknown command group; expected guide, platform, or memory (use --help)", nil)
	}
}

func validateOptions(inv *invocation, spec commandSpec) *v1.Error {
	inv.provider = inv.flags["provider"]
	if inv.provider != "" && !v1.ValidProvider(inv.provider) {
		return failure(v1.InvalidArgumentCode, "invalid provider ID", nil)
	}

	allowed := map[string]bool{
		"json":     true,
		"provider": inv.command != "guide" && inv.command != "platform.list" && (!strings.HasPrefix(inv.command, "memory.") || inv.command == "memory.sync"),
	}
	for _, opt := range spec.options {
		allowed[opt] = true
	}
	if spec.paged {
		allowed["limit"], allowed["cursor"] = true, true
	}

	used := make([]string, 0, len(inv.flags)+len(inv.multi))
	for name := range inv.flags {
		used = append(used, name)
	}
	for name := range inv.multi {
		used = append(used, name)
	}
	sort.Strings(used)
	for _, name := range used {
		if !allowed[name] {
			return failure(v1.UsageCode, "option is not valid for this command", map[string]any{"option": name})
		}
	}

	if raw := inv.flags["limit"]; raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return failure(v1.InvalidArgumentCode, "limit must be from 1 to 100", nil)
		}
		inv.page.Limit = limit
	}
	inv.page.Cursor = inv.flags["cursor"]
	if len(inv.page.Cursor) > 4096 {
		return failure(v1.InvalidCursorCode, "cursor is too long", nil)
	}
	if s := inv.flags["scope"]; s != "" && s != "all" && s != "mine" && s != "saved" && s != "likes" {
		return failure(v1.InvalidArgumentCode, "unknown playlist scope", nil)
	}
	if mode := strings.ToLower(inv.flags["mode"]); mode != "" && mode != "all" && mode != "any" {
		return failure(v1.InvalidArgumentCode, "mode must be all or any", nil)
	}
	if since := inv.flags["since"]; since != "" {
		if _, dateErr := time.Parse("2006-01-02", since); dateErr != nil {
			if _, stampErr := time.Parse(time.RFC3339, since); stampErr != nil {
				return failure(v1.InvalidArgumentCode, "since must be a date or RFC3339 timestamp", nil)
			}
		}
	}
	if r := strings.ToLower(inv.flags["range"]); r != "" && r != "week" && r != "all" {
		return failure(v1.InvalidArgumentCode, "range must be week or all", nil)
	}
	if action := inv.flags["action"]; action != "" && !v1.ValidFeedbackAction(action) {
		return failure(v1.InvalidArgumentCode, "action must be accept, skip, or reject", nil)
	}
	return nil
}

func validateCommandArgs(inv *invocation) *v1.Error {
	checkID := func(id string, kind v1.Kind, enforceSameProvider bool) *v1.Error {
		p, _, err := v1.ParseID(id, kind)
		if err != nil {
			return failure(v1.InvalidIDCode, err.Error(), map[string]any{"value": id})
		}
		if enforceSameProvider {
			if inv.provider == "" {
				inv.provider = p
			}
			if inv.provider != p {
				return failure(v1.InvalidArgumentCode, "all IDs must belong to the selected provider", map[string]any{"value": id})
			}
		}
		return nil
	}

	switch inv.command {
	case "platform.track.search":
		var query string
		if len(inv.args) == 1 {
			query = strings.TrimSpace(inv.args[0])
			if query == "" {
				return failure(v1.InvalidArgumentCode, "search query must not be blank", nil)
			}
		}
		artist := strings.TrimSpace(inv.flags["artist"])
		album := strings.TrimSpace(inv.flags["album"])
		if query == "" && artist == "" && album == "" {
			return failure(v1.UsageCode, "expected a search query, --artist, or --album", nil)
		}
		if raw := inv.flags["time"]; raw != "" {
			if _, err := v1.ParseTimeRange(raw); err != nil {
				return failure(v1.InvalidArgumentCode, err.Error(), map[string]any{"option": "time", "value": raw})
			}
		}
		if raw := inv.flags["duration"]; raw != "" {
			if _, err := v1.ParseDurationRange(raw); err != nil {
				return failure(v1.InvalidArgumentCode, err.Error(), map[string]any{"option": "duration", "value": raw})
			}
		}
		if raw := strings.ToLower(inv.flags["version"]); raw != "" && !v1.ValidTrackVersion(raw) {
			return failure(v1.InvalidArgumentCode, "version must be studio, live, acoustic, remaster, or instrumental", map[string]any{"option": "version", "value": raw})
		}
		if raw := strings.ToLower(inv.flags["sort"]); raw != "" && !v1.ValidTrackSort(raw) {
			return failure(v1.InvalidArgumentCode, "sort must be relevance, newest, oldest, or popularity", map[string]any{"option": "sort", "value": raw})
		}
	case "platform.playlist.create":
		if strings.TrimSpace(inv.args[0]) == "" {
			return failure(v1.InvalidArgumentCode, "argument must not be blank", nil)
		}
	case "platform.track.get", "platform.track.related":
		return checkID(inv.args[0], v1.TrackKind, true)
	case "platform.category.search":
		for _, raw := range inv.args {
			if err := checkID(raw, v1.CategoryKind, true); err != nil {
				return err
			}
		}
	case "platform.playlist.tracks":
		return checkID(inv.args[0], v1.PlaylistKind, true)
	case "platform.playlist.delete":
		if err := checkID(inv.args[0], v1.PlaylistKind, true); err != nil {
			return err
		}
		if inv.flags["dry-run"] != "true" && inv.flags["yes"] != "true" {
			return failure(v1.InvalidArgumentCode, "deleting a playlist requires explicit user confirmation (--yes), or use --dry-run to preview", nil)
		}
	case "platform.playlist.find":
		if err := checkID(inv.args[0], v1.TrackKind, true); err != nil {
			return err
		}
		if pid := inv.flags["playlist-id"]; pid != "" {
			return checkID(pid, v1.PlaylistKind, true)
		}
	case "platform.playlist.add", "platform.playlist.remove":
		if err := checkID(inv.args[0], v1.PlaylistKind, true); err != nil {
			return err
		}
		useStdin := inv.flags["stdin"] == "true"
		if useStdin && len(inv.args) > 1 {
			return failure(v1.UsageCode, "cannot combine --stdin with positional track IDs", nil)
		}
		if !useStdin && len(inv.args) < 2 {
			return failure(v1.UsageCode, "expected at least one track ID or --stdin", nil)
		}
		for _, raw := range inv.args[1:] {
			if err := checkID(raw, v1.TrackKind, true); err != nil {
				return err
			}
		}
	case "platform.playlist.like", "platform.playlist.unlike":
		useStdin := inv.flags["stdin"] == "true"
		if useStdin && len(inv.args) > 0 {
			return failure(v1.UsageCode, "cannot combine --stdin with positional track IDs", nil)
		}
		if !useStdin && len(inv.args) == 0 {
			return failure(v1.UsageCode, "expected at least one track ID or --stdin", nil)
		}
		for _, raw := range inv.args {
			if err := checkID(raw, v1.TrackKind, true); err != nil {
				return err
			}
		}
	case "memory.sync":
		likes := inv.flags["likes"] == "true"
		if likes && len(inv.args) > 0 {
			return failure(v1.UsageCode, "cannot combine --likes with a playlist ID", nil)
		}
		if !likes && len(inv.args) == 0 {
			return failure(v1.UsageCode, "expected a playlist ID or --likes", nil)
		}
		if len(inv.args) == 1 {
			return checkID(inv.args[0], v1.PlaylistKind, true)
		}
	case "memory.tag":
		useStdin := inv.flags["stdin"] == "true"
		hasFlags := len(inv.multi["add"]) > 0 || len(inv.multi["remove"]) > 0
		if useStdin {
			if len(inv.args) > 0 || hasFlags {
				return failure(v1.UsageCode, "cannot combine --stdin with positional track IDs or --add/--remove", nil)
			}
			return nil
		}
		if len(inv.args) == 0 || !hasFlags {
			return failure(v1.UsageCode, "expected at least one track ID and --add or --remove (or use --stdin)", nil)
		}
		for _, raw := range inv.args {
			if err := checkID(raw, v1.TrackKind, false); err != nil {
				return err
			}
		}
		for _, raw := range append(append([]string(nil), inv.multi["add"]...), inv.multi["remove"]...) {
			if _, err := v1.ParseMemoryTag(raw); err != nil {
				return failure(v1.InvalidArgumentCode, err.Error(), map[string]any{"tag": raw})
			}
		}
	case "memory.query":
		if pid := inv.flags["playlist-id"]; pid != "" {
			if err := checkID(pid, v1.PlaylistKind, false); err != nil {
				return err
			}
		}
		if inv.flags["untagged"] == "true" && len(inv.multi["tag"]) > 0 {
			return failure(v1.UsageCode, "cannot combine --untagged with --tag", nil)
		}
		for _, raw := range inv.multi["tag"] {
			if _, err := v1.ParseMemoryTag(raw); err != nil {
				return failure(v1.InvalidArgumentCode, err.Error(), map[string]any{"tag": raw})
			}
		}
	case "memory.feedback":
		if err := checkID(inv.args[0], v1.TrackKind, false); err != nil {
			return err
		}
		if inv.flags["action"] == "" {
			return failure(v1.UsageCode, "--action is required (accept, skip, or reject)", nil)
		}
	}
	return nil
}

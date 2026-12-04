package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/provider"
)

func (a *App) executePlatform(ctx context.Context, inv invocation, stdin io.Reader) (string, any, *v1.Error) {
	if inv.command == "platform.list" {
		if a.Registry == nil {
			return "", v1.NewPage[v1.ProviderInfo](nil, nil), nil
		}
		infos, err := a.Registry.ListInfo(ctx)
		if err != nil {
			return "", nil, typed(err)
		}
		return "", v1.NewPage(infos, nil), nil
	}

	var batchTrackIDs []v1.ID
	if inv.flags["stdin"] == "true" && isBatchPlatformWrite(inv.command) {
		ids, inferredProvider, err := readTrackIDsFromStdin(stdin, inv.provider)
		if err != nil {
			return inv.provider, nil, err
		}
		batchTrackIDs = ids
		inv.provider = inferredProvider
	} else if isBatchPlatformWrite(inv.command) {
		start := 0
		if inv.command == "platform.playlist.add" || inv.command == "platform.playlist.remove" {
			start = 1
		}
		batchTrackIDs = dedupeIDs(inv.args[start:])
	}

	pID, p, cliErr := a.resolveProvider(inv)
	if cliErr != nil {
		return pID, nil, cliErr
	}

	if cap := contracts[inv.command].cap; cap != "" {
		info, err := provider.Inspect(ctx, p)
		if err != nil {
			return pID, nil, typed(err)
		}
		if status := info.Capabilities[cap]; status != "" && status != v1.Available {
			return pID, nil, statusError(pID, cap, status)
		}
	}

	result, err := invokePlatform(ctx, pID, inv, p, batchTrackIDs)
	if err != nil {
		return pID, nil, typed(err)
	}
	return pID, result, nil
}

func (a *App) resolveProvider(inv invocation) (string, provider.Provider, *v1.Error) {
	pID := inv.provider
	if pID == "" {
		if a.Registry != nil && a.Registry.Len() > 1 {
			return "", nil, failure(v1.InvalidArgumentCode, "select a provider with --provider", nil)
		}
		if a.Registry != nil {
			if sole, ok := a.Registry.Sole(); ok {
				pID = sole
			}
		}
	}
	p, ok := a.Registry.Get(pID)
	if !ok {
		return pID, nil, failure(v1.NotConfiguredCode, "no adapter configured for this provider", map[string]any{
			"provider": pID, "capability": contracts[inv.command].cap, "status": v1.NotConfigured,
		})
	}
	return pID, p, nil
}

func invokePlatform(ctx context.Context, pID string, inv invocation, p provider.Provider, batchTrackIDs []v1.ID) (any, error) {
	missing := func() (any, error) {
		return nil, statusError(pID, contracts[inv.command].cap, v1.Unsupported)
	}
	var window v1.HistoryWindow
	if raw := inv.flags["since"]; raw != "" {
		window.Since = &raw
	}
	if r := strings.ToLower(inv.flags["range"]); r != "" {
		window.Range = r
	}
	write := v1.WriteOptions{DryRun: inv.flags["dry-run"] == "true"}

	switch inv.command {
	case "platform.auth.status":
		if auth, ok := p.(provider.Auth); ok {
			return auth.Status(ctx)
		}
		return v1.AuthState{Provider: pID, Status: v1.Unsupported}, nil
	case "platform.auth.begin":
		if auth, ok := p.(provider.Auth); ok {
			return auth.Begin(ctx)
		}
	case "platform.auth.poll":
		if poller, ok := p.(provider.AuthPoller); ok {
			return poller.Poll(ctx, inv.args[0])
		}
	case "platform.track.search":
		if cat, ok := p.(provider.Catalog); ok {
			q := buildTrackSearchQuery(inv)
			if err := validateSearchSupport(pID, p, q); err != nil {
				return nil, err
			}
			return cat.Search(ctx, q, inv.page)
		}
	case "platform.track.get":
		if cat, ok := p.(provider.Catalog); ok {
			return cat.Track(ctx, v1.ID(inv.args[0]))
		}
	case "platform.track.related":
		if disc, ok := p.(provider.Discovery); ok {
			return disc.Related(ctx, v1.ID(inv.args[0]), inv.flags["include-known"] == "true", inv.page)
		}
	case "platform.track.recommend":
		if rec, ok := p.(provider.Recommender); ok {
			return rec.Recommend(ctx, inv.page)
		}
	case "platform.category.list":
		if cats, ok := p.(provider.Categories); ok {
			return cats.ListCategories(ctx, inv.page)
		}
	case "platform.category.search":
		if cats, ok := p.(provider.Categories); ok {
			mode := v1.MatchMode(strings.ToLower(inv.flags["mode"]))
			if mode == "" {
				mode = v1.MatchAll
			}
			return cats.FindByCategories(ctx, v1.CategoryQuery{CategoryIDs: dedupeIDs(inv.args), Mode: mode}, inv.page)
		}
	case "platform.playlist.list":
		if lib, ok := p.(provider.Library); ok {
			scope := v1.PlaylistScope(inv.flags["scope"])
			if scope == "" {
				scope = v1.ScopeAll
			}
			return lib.Playlists(ctx, scope, inv.page)
		}
	case "platform.playlist.tracks":
		if lib, ok := p.(provider.Library); ok {
			return lib.Tracks(ctx, v1.ID(inv.args[0]), inv.page)
		}
	case "platform.playlist.find":
		if lib, ok := p.(provider.Library); ok {
			req := v1.FindTrack{TrackID: v1.ID(inv.args[0])}
			if pid := v1.ID(inv.flags["playlist-id"]); pid != "" {
				req.PlaylistID = &pid
			}
			return lib.FindTrack(ctx, req, inv.page)
		}
	case "platform.playlist.create":
		if w, ok := p.(provider.LibraryWriter); ok {
			return w.CreatePlaylist(ctx, strings.TrimSpace(inv.args[0]), write)
		}
	case "platform.playlist.delete":
		if d, ok := p.(provider.PlaylistDeleter); ok {
			return d.DeletePlaylist(ctx, v1.ID(inv.args[0]), write)
		}
	case "platform.playlist.add", "platform.playlist.remove":
		present := inv.command == "platform.playlist.add"
		playlistID := v1.ID(inv.args[0])
		if bw, ok := p.(provider.BatchLibraryWriter); ok {
			return bw.SetPlaylistEntries(ctx, playlistID, batchTrackIDs, present, write)
		}
		if w, ok := p.(provider.LibraryWriter); ok {
			items := make([]v1.WriteResult, 0, len(batchTrackIDs))
			for _, tid := range batchTrackIDs {
				res, err := w.SetPlaylistEntry(ctx, playlistID, tid, present, write)
				if err != nil {
					t := tid
					items = append(items, v1.WriteResult{DryRun: write.DryRun, PlaylistID: &playlistID, TrackID: &t, Error: typed(err)})
					continue
				}
				items = append(items, res)
			}
			return v1.NewBatchWriteResult(items), nil
		}
	case "platform.playlist.likes":
		if lib, ok := p.(provider.Library); ok {
			return lib.Likes(ctx, inv.page)
		}
	case "platform.playlist.like", "platform.playlist.unlike":
		present := inv.command == "platform.playlist.like"
		if bw, ok := p.(provider.BatchLibraryWriter); ok {
			return bw.SetLikedBatch(ctx, batchTrackIDs, present, write)
		}
		if w, ok := p.(provider.LibraryWriter); ok {
			items := make([]v1.WriteResult, 0, len(batchTrackIDs))
			for _, tid := range batchTrackIDs {
				res, err := w.SetLiked(ctx, tid, present, write)
				if err != nil {
					t := tid
					items = append(items, v1.WriteResult{DryRun: write.DryRun, TrackID: &t, Error: typed(err)})
					continue
				}
				items = append(items, res)
			}
			return v1.NewBatchWriteResult(items), nil
		}
	case "platform.profile.recent":
		if hist, ok := p.(provider.History); ok {
			return hist.Recent(ctx, window, inv.page)
		}
	case "platform.profile.top":
		if hist, ok := p.(provider.History); ok {
			return hist.Top(ctx, window, inv.page)
		}
	case "platform.profile.taste":
		if taste, ok := p.(provider.Taste); ok {
			return taste.Snapshot(ctx, window, inv.page)
		}
	default:
		return nil, fmt.Errorf("command %q has no implementation", inv.command)
	}
	return missing()
}

func isBatchPlatformWrite(cmd string) bool {
	switch cmd {
	case "platform.playlist.add", "platform.playlist.remove", "platform.playlist.like", "platform.playlist.unlike":
		return true
	default:
		return false
	}
}

func dedupeIDs(raw []string) []v1.ID {
	ids := make([]v1.ID, 0, len(raw))
	seen := make(map[v1.ID]struct{}, len(raw))
	for _, s := range raw {
		id := v1.ID(s)
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids
}

func readTrackIDsFromStdin(r io.Reader, selectedProvider string) ([]v1.ID, string, *v1.Error) {
	scanner := bufio.NewScanner(r)
	var ids []v1.ID
	seen := map[v1.ID]struct{}{}
	p := selectedProvider
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		prov, _, err := v1.ParseID(line, v1.TrackKind)
		if err != nil {
			return nil, p, failure(v1.InvalidIDCode, err.Error(), map[string]any{"value": line})
		}
		if p == "" {
			p = prov
		}
		if p != prov {
			return nil, p, failure(v1.InvalidArgumentCode, "all IDs must belong to the selected provider", map[string]any{"value": line})
		}
		id := v1.ID(line)
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, p, failure(v1.InvalidArgumentCode, "failed to read stdin", map[string]any{"error": err.Error()})
	}
	if len(ids) == 0 {
		return nil, p, failure(v1.InvalidArgumentCode, "stdin contained no track IDs", nil)
	}
	return ids, p, nil
}

func buildTrackSearchQuery(inv invocation) v1.TrackSearchQuery {
	q := v1.TrackSearchQuery{
		Artist:  strings.TrimSpace(inv.flags["artist"]),
		Album:   strings.TrimSpace(inv.flags["album"]),
		Version: v1.TrackVersion(strings.ToLower(inv.flags["version"])),
		Sort:    v1.TrackSort(strings.ToLower(inv.flags["sort"])),
	}
	if len(inv.args) == 1 {
		q.Query = strings.TrimSpace(inv.args[0])
	}
	if raw := inv.flags["time"]; raw != "" {
		tr, _ := v1.ParseTimeRange(raw)
		q.Time = &tr
	}
	if raw := inv.flags["duration"]; raw != "" {
		dr, _ := v1.ParseDurationRange(raw)
		q.Duration = &dr
	}
	return q
}

func validateSearchSupport(pID string, p provider.Provider, q v1.TrackSearchQuery) *v1.Error {
	caps := provider.SearchCapabilitiesOf(p)
	hasFilter := func(want v1.SearchFilter) bool {
		for _, f := range caps.Filters {
			if f == want {
				return true
			}
		}
		return false
	}
	hasSort := func(want v1.TrackSort) bool {
		for _, s := range caps.Sorts {
			if s == want {
				return true
			}
		}
		return false
	}
	reject := func(param string, value any) *v1.Error {
		return failure(v1.UnsupportedCode, fmt.Sprintf("provider %q does not support search option --%s", pID, param), map[string]any{
			"provider":  pID,
			"parameter": param,
			"value":     value,
		})
	}
	if q.Artist != "" && !hasFilter(v1.FilterArtist) {
		return reject("artist", q.Artist)
	}
	if q.Album != "" && !hasFilter(v1.FilterAlbum) {
		return reject("album", q.Album)
	}
	if q.Time != nil && !hasFilter(v1.FilterTime) {
		return reject("time", q.Time)
	}
	if q.Duration != nil && !hasFilter(v1.FilterDuration) {
		return reject("duration", q.Duration)
	}
	if q.Version != "" && !hasFilter(v1.FilterVersion) {
		return reject("version", q.Version)
	}
	if q.Sort != "" && !hasSort(q.Sort) {
		return reject("sort", q.Sort)
	}
	return nil
}

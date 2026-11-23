package cli

import (
	"context"
	"fmt"
	"strings"

	v1 "musiccli/api/v1"
	"musiccli/provider"
)

func invoke(ctx context.Context, id string, inv invocation, set provider.Set) (any, error) {
	missing := func() (any, error) {
		return nil, statusError(id, contracts[inv.command].cap, v1.Unsupported)
	}
	var window v1.HistoryWindow
	if raw := inv.flags["since"]; raw != "" {
		window.Since = &raw
	}
	write := v1.WriteOptions{DryRun: inv.flags["dry-run"] == "true"}
	switch inv.command {
	case "catalog.search":
		if set.Catalog != nil {
			return set.Catalog.Search(ctx, inv.args[0], inv.page)
		}
	case "tracks.get":
		if set.Catalog != nil {
			return set.Catalog.Track(ctx, v1.ID(inv.args[0]))
		}
	case "tags.list":
		if set.Tags != nil {
			return set.Tags.ListTags(ctx, inv.page)
		}
	case "tags.get":
		if set.Tags != nil {
			return set.Tags.GetTag(ctx, v1.ID(inv.args[0]))
		}
	case "tags.search":
		if set.Tags != nil {
			mode := v1.MatchMode(strings.ToLower(inv.flags["mode"]))
			if mode == "" {
				mode = v1.MatchAll
			}
			ids := make([]v1.ID, 0, len(inv.args))
			seen := map[v1.ID]bool{}
			for _, raw := range inv.args {
				tag := v1.ID(raw)
				if !seen[tag] {
					ids = append(ids, tag)
					seen[tag] = true
				}
			}
			return set.Tags.FindByTags(ctx, v1.TagQuery{TagIDs: ids, Mode: mode}, inv.page)
		}
	case "discover.related":
		if set.Discovery != nil {
			return set.Discovery.Related(ctx, v1.ID(inv.args[0]), inv.flags["include-known"] == "true", inv.page)
		}
	case "collections.list":
		if set.Library != nil {
			scope := v1.CollectionScope(inv.flags["scope"])
			if scope == "" {
				scope = v1.ScopeAll
			}
			return set.Library.Collections(ctx, scope, inv.page)
		}
	case "collections.entries":
		if set.Library != nil {
			return set.Library.Entries(ctx, v1.ID(inv.args[0]), inv.page)
		}
	case "collections.find-track":
		if set.Library != nil {
			req := v1.FindTrack{TrackID: v1.ID(inv.args[0])}
			if cid := v1.ID(inv.flags["collection-id"]); cid != "" {
				req.CollectionID = &cid
			}
			return set.Library.FindTrack(ctx, req, inv.page)
		}
	case "collections.create":
		if set.Writer != nil {
			return set.Writer.CreateCollection(ctx, strings.TrimSpace(inv.args[0]), write)
		}
	case "collections.add", "collections.remove":
		if set.Writer != nil {
			return set.Writer.SetCollectionEntry(ctx, v1.ID(inv.args[0]), v1.ID(inv.args[1]), inv.command == "collections.add", write)
		}
	case "likes.list":
		if set.Library != nil {
			return set.Library.Likes(ctx, inv.page)
		}
	case "likes.status":
		if set.Library != nil {
			track := v1.ID(inv.args[0])
			liked, err := set.Library.IsLiked(ctx, track)
			return map[string]any{"track_id": track, "liked": liked}, err
		}
	case "likes.add", "likes.remove":
		if set.Writer != nil {
			return set.Writer.SetLiked(ctx, v1.ID(inv.args[0]), inv.command == "likes.add", write)
		}
	case "history.recent":
		if set.History != nil {
			return set.History.Recent(ctx, window, inv.page)
		}
	case "history.top":
		if set.History != nil {
			return set.History.Top(ctx, window, inv.page)
		}
	case "taste.snapshot":
		if set.Taste != nil {
			return set.Taste.Snapshot(ctx, window, inv.page)
		}
	case "auth.status":
		if set.Auth != nil {
			return set.Auth.Status(ctx)
		}
		return v1.AuthState{Provider: id, Status: v1.Unsupported}, nil
	case "auth.begin":
		if set.Auth != nil {
			return set.Auth.Begin(ctx)
		}
	default:
		return nil, fmt.Errorf("command %q has no implementation", inv.command)
	}
	return missing()
}

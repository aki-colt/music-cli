package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/provider"
)

func (a *App) executeMemory(ctx context.Context, inv invocation, stdin io.Reader) (string, any, *v1.Error) {
	if a.Memory == nil {
		return "", nil, failure(v1.NotConfiguredCode, "local memory store is not configured", map[string]any{
			"status": v1.NotConfigured,
		})
	}

	switch inv.command {
	case "memory.sync":
		return a.executeMemorySync(ctx, inv)
	case "memory.tag":
		ops, cliErr := buildTagOps(inv, stdin)
		if cliErr != nil {
			return "", nil, cliErr
		}
		res, err := a.Memory.ApplyTags(ctx, ops)
		if err != nil {
			return "", nil, typed(err)
		}
		return "", v1.NewPage(res, nil), nil
	case "memory.tags":
		ns := strings.ToLower(strings.TrimSpace(inv.flags["namespace"]))
		res, err := a.Memory.ListTags(ctx, ns, inv.page)
		if err != nil {
			return "", nil, typed(err)
		}
		return "", res, nil
	case "memory.query":
		mode := v1.MatchMode(strings.ToLower(inv.flags["mode"]))
		if mode == "" {
			mode = v1.MatchAll
		}
		tags := make([]v1.MemoryTag, 0, len(inv.multi["tag"]))
		for _, raw := range inv.multi["tag"] {
			tag, _ := v1.ParseMemoryTag(raw)
			tags = append(tags, tag)
		}
		q := v1.MemoryQuery{
			Tags:     tags,
			Mode:     mode,
			Untagged: inv.flags["untagged"] == "true",
		}
		if pid := v1.ID(inv.flags["playlist-id"]); pid != "" {
			q.PlaylistID = &pid
		}
		res, err := a.Memory.QueryTracks(ctx, q, inv.page)
		if err != nil {
			return "", nil, typed(err)
		}
		return "", res, nil
	case "memory.feedback":
		res, err := a.Memory.RecordFeedback(ctx, v1.ID(inv.args[0]), v1.FeedbackAction(inv.flags["action"]), strings.TrimSpace(inv.flags["reason"]))
		if err != nil {
			return "", nil, typed(err)
		}
		return "", res, nil
	case "memory.feedbacks":
		res, err := a.Memory.ListFeedbacks(ctx, v1.FeedbackAction(inv.flags["action"]), inv.page)
		if err != nil {
			return "", nil, typed(err)
		}
		return "", res, nil
	default:
		return "", nil, failure(v1.InternalCode, "memory command has no implementation", nil)
	}
}

func (a *App) executeMemorySync(ctx context.Context, inv invocation) (string, any, *v1.Error) {
	pID, p, cliErr := a.resolveProvider(inv)
	if cliErr != nil {
		return pID, nil, cliErr
	}
	lib, ok := p.(provider.Library)
	if !ok {
		return pID, nil, statusError(pID, v1.PlaylistRead, v1.Unsupported)
	}

	var tracks []v1.Track
	var playlistID v1.ID
	cursor := ""
	if inv.flags["likes"] == "true" {
		playlistID = v1.ID(pID + ":playlist:likes")
		for {
			page, err := lib.Likes(ctx, v1.PageRequest{Limit: 100, Cursor: cursor})
			if err != nil {
				return pID, nil, typed(err)
			}
			for _, like := range page.Items {
				tracks = append(tracks, like.Track)
			}
			if page.NextCursor == nil || *page.NextCursor == "" {
				break
			}
			cursor = *page.NextCursor
		}
	} else {
		playlistID = v1.ID(inv.args[0])
		for {
			page, err := lib.Tracks(ctx, playlistID, v1.PageRequest{Limit: 100, Cursor: cursor})
			if err != nil {
				return pID, nil, typed(err)
			}
			for _, entry := range page.Items {
				tracks = append(tracks, entry.Track)
			}
			if page.NextCursor == nil || *page.NextCursor == "" {
				break
			}
			cursor = *page.NextCursor
		}
	}

	res, err := a.Memory.SyncPlaylist(ctx, pID, playlistID, tracks)
	if err != nil {
		return pID, nil, typed(err)
	}
	return pID, res, nil
}

func buildTagOps(inv invocation, stdin io.Reader) ([]v1.MemoryTagOp, *v1.Error) {
	if inv.flags["stdin"] == "true" {
		return readTagOpsFromStdin(stdin)
	}
	add := normalizeTags(inv.multi["add"])
	remove := normalizeTags(inv.multi["remove"])
	ids := dedupeIDs(inv.args)
	ops := make([]v1.MemoryTagOp, 0, len(ids))
	for _, id := range ids {
		ops = append(ops, v1.MemoryTagOp{TrackID: id, Add: add, Remove: remove})
	}
	return ops, nil
}

func readTagOpsFromStdin(r io.Reader) ([]v1.MemoryTagOp, *v1.Error) {
	scanner := bufio.NewScanner(r)
	var ops []v1.MemoryTagOp
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var op v1.MemoryTagOp
		if err := json.Unmarshal([]byte(line), &op); err != nil {
			return nil, failure(v1.InvalidArgumentCode, "invalid JSONL tag operation", map[string]any{"line": lineNo})
		}
		if _, _, err := v1.ParseID(string(op.TrackID), v1.TrackKind); err != nil {
			return nil, failure(v1.InvalidIDCode, err.Error(), map[string]any{"line": lineNo, "value": op.TrackID})
		}
		if len(op.Add) == 0 && len(op.Remove) == 0 {
			return nil, failure(v1.InvalidArgumentCode, "tag operation must specify add or remove", map[string]any{"line": lineNo})
		}
		for i, raw := range op.Add {
			tag, err := v1.ParseMemoryTag(raw)
			if err != nil {
				return nil, failure(v1.InvalidArgumentCode, err.Error(), map[string]any{"line": lineNo, "tag": raw})
			}
			op.Add[i] = tag.String()
		}
		for i, raw := range op.Remove {
			tag, err := v1.ParseMemoryTag(raw)
			if err != nil {
				return nil, failure(v1.InvalidArgumentCode, err.Error(), map[string]any{"line": lineNo, "tag": raw})
			}
			op.Remove[i] = tag.String()
		}
		ops = append(ops, op)
	}
	if err := scanner.Err(); err != nil {
		return nil, failure(v1.InvalidArgumentCode, "failed to read stdin", map[string]any{"error": err.Error()})
	}
	if len(ops) == 0 {
		return nil, failure(v1.InvalidArgumentCode, "stdin contained no tag operations", nil)
	}
	return ops, nil
}

func normalizeTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, s := range raw {
		tag, _ := v1.ParseMemoryTag(s)
		norm := tag.String()
		if _, ok := seen[norm]; !ok {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	return out
}

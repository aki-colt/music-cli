// Package memory implements provider.MemoryStore on top of ent, defaulting to
// local pure-Go SQLite while seamlessly supporting PostgreSQL and MySQL/MariaDB.
package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"

	v1 "github.com/aki-colt/music-cli/api/v1"
	"github.com/aki-colt/music-cli/internal/memory/ent"
	"github.com/aki-colt/music-cli/internal/memory/ent/feedback"
	"github.com/aki-colt/music-cli/internal/memory/ent/playlisttrack"
	"github.com/aki-colt/music-cli/internal/memory/ent/track"
	"github.com/aki-colt/music-cli/internal/memory/ent/tracktag"
)

const (
	EnvDriver = "MUSIC_CLI_DB_DRIVER" // sqlite (default) | postgres | mysql | mariadb
	EnvDSN    = "MUSIC_CLI_DB_DSN"
	EnvDBPath = "MUSIC_CLI_DB" // shorthand for local SQLite file path
)

// Store implements provider.MemoryStore using an ent.Client.
type Store struct {
	client *ent.Client
}

// DefaultSQLitePath returns the default local SQLite database file path.
func DefaultSQLitePath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv(EnvDBPath)); custom != "" {
		return custom, nil
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "music-cli", "memory.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "music-cli", "memory.db"), nil
}

// OpenFromEnv opens the configured database backend, defaulting to local SQLite.
func OpenFromEnv(ctx context.Context) (*Store, error) {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv(EnvDriver)))
	if driver == "" {
		driver = "sqlite"
	}
	dsn := strings.TrimSpace(os.Getenv(EnvDSN))
	if dsn == "" && driver == "sqlite" {
		var err error
		dsn, err = DefaultSQLitePath()
		if err != nil {
			return nil, err
		}
	}
	return Open(ctx, driver, dsn)
}

// Open connects to sqlite, postgres, or mysql/mariadb via ent and runs auto-migration.
func Open(ctx context.Context, driverName, dsn string) (*Store, error) {
	driverName = strings.ToLower(strings.TrimSpace(driverName))
	var sqlDriver, entDialect string
	switch driverName {
	case "", "sqlite", "sqlite3":
		sqlDriver = "sqlite"
		entDialect = dialect.SQLite
		if dsn == "" {
			return nil, fmt.Errorf("sqlite path must not be empty")
		}
		if dsn != ":memory:" && !strings.HasPrefix(dsn, "file:") {
			if err := os.MkdirAll(filepath.Dir(dsn), 0o755); err != nil {
				return nil, fmt.Errorf("create sqlite directory: %w", err)
			}
			dsn = fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dsn)
		}
	case "postgres", "postgresql", "pg":
		sqlDriver = "postgres"
		entDialect = dialect.Postgres
		if dsn == "" {
			return nil, fmt.Errorf("MUSIC_CLI_DB_DSN is required for postgres")
		}
	case "mysql", "mariadb":
		sqlDriver = "mysql"
		entDialect = dialect.MySQL
		if dsn == "" {
			return nil, fmt.Errorf("MUSIC_CLI_DB_DSN is required for %s", driverName)
		}
	default:
		return nil, fmt.Errorf("unsupported database driver %q (expected sqlite, postgres, or mysql/mariadb)", driverName)
	}

	db, err := sql.Open(sqlDriver, dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s db: %w", driverName, err)
	}
	if sqlDriver == "sqlite" {
		db.SetMaxOpenConns(1)
	}
	drv := entsql.OpenDB(entDialect, db)
	client := ent.NewClient(ent.Driver(drv))
	if err := client.Schema.Create(ctx); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("migrate memory schema: %w", err)
	}
	return &Store{client: client}, nil
}

func (s *Store) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}

func (s *Store) SyncPlaylist(ctx context.Context, providerID string, playlistID v1.ID, tracks []v1.Track) (v1.MemorySyncResult, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return v1.MemorySyncResult{}, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	now := time.Now().UTC()
	if _, err := tx.PlaylistTrack.Delete().Where(playlisttrack.PlaylistIDEQ(string(playlistID))).Exec(ctx); err != nil {
		return v1.MemorySyncResult{}, err
	}

	seen := make(map[v1.ID]struct{}, len(tracks))
	pos := 0
	for _, tr := range tracks {
		if _, dup := seen[tr.ID]; dup {
			continue
		}
		seen[tr.ID] = struct{}{}

		artistsRaw, _ := json.Marshal(tr.Artists)
		var albumJSON *string
		if tr.Album != nil {
			b, _ := json.Marshal(tr.Album)
			s := string(b)
			albumJSON = &s
		}

		create := tx.Track.Create().
			SetID(string(tr.ID)).
			SetProvider(providerID).
			SetTitle(tr.Title).
			SetArtistsJSON(string(artistsRaw)).
			SetNillableAlbumJSON(albumJSON).
			SetNillableDurationMs(tr.DurationMS).
			SetNillableReleaseDate(tr.ReleaseDate).
			SetSyncedAt(now)
		if err := create.OnConflict().UpdateNewValues().Exec(ctx); err != nil {
			return v1.MemorySyncResult{}, err
		}

		if err := tx.PlaylistTrack.Create().
			SetPlaylistID(string(playlistID)).
			SetTrackID(string(tr.ID)).
			SetPosition(pos).
			SetSyncedAt(now).
			Exec(ctx); err != nil {
			return v1.MemorySyncResult{}, err
		}
		pos++
	}

	if err := tx.Commit(); err != nil {
		return v1.MemorySyncResult{}, err
	}
	tx = nil
	return v1.MemorySyncResult{
		Provider:   providerID,
		PlaylistID: playlistID,
		Synced:     pos,
	}, nil
}

func (s *Store) ApplyTags(ctx context.Context, ops []v1.MemoryTagOp) ([]v1.MemoryTagResult, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	now := time.Now().UTC()
	results := make([]v1.MemoryTagResult, 0, len(ops))
	for _, op := range ops {
		tid := string(op.TrackID)
		for _, raw := range op.Add {
			tag, parseErr := v1.ParseMemoryTag(raw)
			if parseErr != nil {
				return nil, &v1.Error{Code: v1.InvalidArgumentCode, Message: parseErr.Error()}
			}
			exists, err := tx.TrackTag.Query().
				Where(
					tracktag.TrackIDEQ(tid),
					tracktag.NamespaceEQ(tag.Namespace),
					tracktag.ValueEQ(tag.Value),
				).Exist(ctx)
			if err != nil {
				return nil, err
			}
			if !exists {
				if err := tx.TrackTag.Create().
					SetTrackID(tid).
					SetNamespace(tag.Namespace).
					SetValue(tag.Value).
					SetUpdatedAt(now).
					Exec(ctx); err != nil {
					return nil, err
				}
			}
		}
		for _, raw := range op.Remove {
			tag, parseErr := v1.ParseMemoryTag(raw)
			if parseErr != nil {
				return nil, &v1.Error{Code: v1.InvalidArgumentCode, Message: parseErr.Error()}
			}
			if _, err := tx.TrackTag.Delete().Where(
				tracktag.TrackIDEQ(tid),
				tracktag.NamespaceEQ(tag.Namespace),
				tracktag.ValueEQ(tag.Value),
			).Exec(ctx); err != nil {
				return nil, err
			}
		}
		rows, err := tx.TrackTag.Query().Where(tracktag.TrackIDEQ(tid)).All(ctx)
		if err != nil {
			return nil, err
		}
		tags := make([]string, 0, len(rows))
		for _, r := range rows {
			tags = append(tags, r.Namespace+":"+r.Value)
		}
		sort.Strings(tags)
		results = append(results, v1.MemoryTagResult{TrackID: op.TrackID, Tags: tags})
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return results, nil
}

func (s *Store) ListTags(ctx context.Context, namespace string, page v1.PageRequest) (v1.Page[v1.MemoryTagCount], error) {
	offset, err := parseOffset(page.Cursor)
	if err != nil {
		return v1.Page[v1.MemoryTagCount]{}, err
	}
	q := s.client.TrackTag.Query()
	if namespace != "" {
		q = q.Where(tracktag.NamespaceEQ(namespace))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return v1.Page[v1.MemoryTagCount]{}, err
	}

	counts := map[string]*v1.MemoryTagCount{}
	for _, r := range rows {
		key := r.Namespace + ":" + r.Value
		if item, ok := counts[key]; ok {
			item.Count++
		} else {
			counts[key] = &v1.MemoryTagCount{
				Namespace: r.Namespace,
				Value:     r.Value,
				Tag:       key,
				Count:     1,
			}
		}
	}
	all := make([]v1.MemoryTagCount, 0, len(counts))
	for _, c := range counts {
		all = append(all, *c)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Count != all[j].Count {
			return all[i].Count > all[j].Count
		}
		return all[i].Tag < all[j].Tag
	})
	return slicePage(all, offset, page.Limit), nil
}

func (s *Store) QueryTracks(ctx context.Context, query v1.MemoryQuery, page v1.PageRequest) (v1.Page[v1.MemoryTrack], error) {
	offset, err := parseOffset(page.Cursor)
	if err != nil {
		return v1.Page[v1.MemoryTrack]{}, err
	}

	var candidateIDs []string
	if query.PlaylistID != nil {
		ptRows, err := s.client.PlaylistTrack.Query().
			Where(playlisttrack.PlaylistIDEQ(string(*query.PlaylistID))).
			Order(ent.Asc(playlisttrack.FieldPosition)).
			All(ctx)
		if err != nil {
			return v1.Page[v1.MemoryTrack]{}, err
		}
		for _, r := range ptRows {
			candidateIDs = append(candidateIDs, r.TrackID)
		}
		if len(candidateIDs) == 0 {
			return v1.NewPage[v1.MemoryTrack](nil, nil), nil
		}
	}

	tq := s.client.Track.Query()
	if len(candidateIDs) > 0 {
		tq = tq.Where(track.IDIn(candidateIDs...))
	}
	trackRows, err := tq.All(ctx)
	if err != nil {
		return v1.Page[v1.MemoryTrack]{}, err
	}
	trackMap := make(map[string]*ent.Track, len(trackRows))
	orderedIDs := make([]string, 0, len(trackRows))
	for _, r := range trackRows {
		trackMap[r.ID] = r
	}
	if len(candidateIDs) > 0 {
		for _, id := range candidateIDs {
			if _, ok := trackMap[id]; ok {
				orderedIDs = append(orderedIDs, id)
			}
		}
	} else {
		for _, r := range trackRows {
			orderedIDs = append(orderedIDs, r.ID)
		}
		sort.Strings(orderedIDs)
	}

	if len(orderedIDs) == 0 {
		return v1.NewPage[v1.MemoryTrack](nil, nil), nil
	}

	tagRows, err := s.client.TrackTag.Query().Where(tracktag.TrackIDIn(orderedIDs...)).All(ctx)
	if err != nil {
		return v1.Page[v1.MemoryTrack]{}, err
	}
	tagsByTrack := make(map[string][]string, len(orderedIDs))
	tagSetByTrack := make(map[string]map[string]struct{}, len(orderedIDs))
	for _, r := range tagRows {
		t := r.Namespace + ":" + r.Value
		tagsByTrack[r.TrackID] = append(tagsByTrack[r.TrackID], t)
		if tagSetByTrack[r.TrackID] == nil {
			tagSetByTrack[r.TrackID] = map[string]struct{}{}
		}
		tagSetByTrack[r.TrackID][t] = struct{}{}
	}

	matched := make([]v1.MemoryTrack, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		tags := tagsByTrack[id]
		if query.Untagged {
			if len(tags) > 0 {
				continue
			}
		} else if len(query.Tags) > 0 {
			set := tagSetByTrack[id]
			if !matchesTags(set, query.Tags, query.Mode) {
				continue
			}
		}
		sort.Strings(tags)
		if tags == nil {
			tags = []string{}
		}
		matched = append(matched, v1.MemoryTrack{
			Track: entTrackToV1(trackMap[id]),
			Tags:  tags,
		})
	}
	return slicePage(matched, offset, page.Limit), nil
}

func (s *Store) RecordFeedback(ctx context.Context, trackID v1.ID, action v1.FeedbackAction, reason string) (v1.MemoryFeedback, error) {
	now := time.Now().UTC()
	row, err := s.client.Feedback.Create().
		SetTrackID(string(trackID)).
		SetAction(string(action)).
		SetReason(reason).
		SetCreatedAt(now).
		Save(ctx)
	if err != nil {
		return v1.MemoryFeedback{}, err
	}
	return v1.MemoryFeedback{
		TrackID:   v1.ID(row.TrackID),
		Action:    v1.FeedbackAction(row.Action),
		Reason:    row.Reason,
		CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func (s *Store) ListFeedbacks(ctx context.Context, action v1.FeedbackAction, page v1.PageRequest) (v1.Page[v1.MemoryFeedback], error) {
	offset, err := parseOffset(page.Cursor)
	if err != nil {
		return v1.Page[v1.MemoryFeedback]{}, err
	}
	q := s.client.Feedback.Query().Order(ent.Desc(feedback.FieldID))
	if action != "" {
		q = q.Where(feedback.ActionEQ(string(action)))
	}
	rows, err := q.Offset(offset).Limit(page.Limit + 1).All(ctx)
	if err != nil {
		return v1.Page[v1.MemoryFeedback]{}, err
	}
	var next *string
	if len(rows) > page.Limit {
		rows = rows[:page.Limit]
		token := strconv.Itoa(offset + page.Limit)
		next = &token
	}
	items := make([]v1.MemoryFeedback, 0, len(rows))
	for _, r := range rows {
		items = append(items, v1.MemoryFeedback{
			TrackID:   v1.ID(r.TrackID),
			Action:    v1.FeedbackAction(r.Action),
			Reason:    r.Reason,
			CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return v1.NewPage(items, next), nil
}

func matchesTags(have map[string]struct{}, want []v1.MemoryTag, mode v1.MatchMode) bool {
	if mode == v1.MatchAny {
		for _, w := range want {
			if _, ok := have[w.String()]; ok {
				return true
			}
		}
		return false
	}
	for _, w := range want {
		if _, ok := have[w.String()]; !ok {
			return false
		}
	}
	return true
}

func entTrackToV1(r *ent.Track) v1.Track {
	var artists []v1.NameRef
	_ = json.Unmarshal([]byte(r.ArtistsJSON), &artists)
	if artists == nil {
		artists = []v1.NameRef{}
	}
	var album *v1.NameRef
	if r.AlbumJSON != nil && *r.AlbumJSON != "" {
		var a v1.NameRef
		if json.Unmarshal([]byte(*r.AlbumJSON), &a) == nil {
			album = &a
		}
	}
	return v1.Track{
		ID:          v1.ID(r.ID),
		Title:       r.Title,
		Artists:     artists,
		Album:       album,
		DurationMS:  r.DurationMs,
		ReleaseDate: r.ReleaseDate,
	}
}

func parseOffset(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, &v1.Error{Code: v1.InvalidCursorCode, Message: "invalid pagination cursor", Details: map[string]any{"cursor": cursor}}
	}
	return n, nil
}

func slicePage[T any](items []T, offset, limit int) v1.Page[T] {
	if offset >= len(items) {
		return v1.NewPage[T](nil, nil)
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	var next *string
	if end < len(items) {
		token := strconv.Itoa(end)
		next = &token
	}
	return v1.NewPage(items[offset:end], next)
}

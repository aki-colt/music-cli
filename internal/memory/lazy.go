package memory

import (
	"context"
	"sync"

	v1 "github.com/aki-colt/music-cli/api/v1"
)

// LazyStore defers opening the underlying database until the first memory
// operation, keeping non-memory commands (e.g. platform, guide, --help) zero-IO.
type LazyStore struct {
	mu    sync.Mutex
	store *Store
}

func NewLazyFromEnv() *LazyStore {
	return &LazyStore{}
}

func (l *LazyStore) get(ctx context.Context) (*Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	s, err := OpenFromEnv(ctx)
	if err != nil {
		return nil, &v1.Error{Code: v1.InternalCode, Message: err.Error()}
	}
	l.store = s
	return s, nil
}

func (l *LazyStore) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store == nil {
		return nil
	}
	err := l.store.Close()
	l.store = nil
	return err
}

func (l *LazyStore) SyncPlaylist(ctx context.Context, providerID string, playlistID v1.ID, tracks []v1.Track) (v1.MemorySyncResult, error) {
	s, err := l.get(ctx)
	if err != nil {
		return v1.MemorySyncResult{}, err
	}
	return s.SyncPlaylist(ctx, providerID, playlistID, tracks)
}

func (l *LazyStore) ApplyTags(ctx context.Context, ops []v1.MemoryTagOp) ([]v1.MemoryTagResult, error) {
	s, err := l.get(ctx)
	if err != nil {
		return nil, err
	}
	return s.ApplyTags(ctx, ops)
}

func (l *LazyStore) ListTags(ctx context.Context, namespace string, page v1.PageRequest) (v1.Page[v1.MemoryTagCount], error) {
	s, err := l.get(ctx)
	if err != nil {
		return v1.Page[v1.MemoryTagCount]{}, err
	}
	return s.ListTags(ctx, namespace, page)
}

func (l *LazyStore) QueryTracks(ctx context.Context, query v1.MemoryQuery, page v1.PageRequest) (v1.Page[v1.MemoryTrack], error) {
	s, err := l.get(ctx)
	if err != nil {
		return v1.Page[v1.MemoryTrack]{}, err
	}
	return s.QueryTracks(ctx, query, page)
}

func (l *LazyStore) RecordFeedback(ctx context.Context, trackID v1.ID, action v1.FeedbackAction, reason string) (v1.MemoryFeedback, error) {
	s, err := l.get(ctx)
	if err != nil {
		return v1.MemoryFeedback{}, err
	}
	return s.RecordFeedback(ctx, trackID, action, reason)
}

func (l *LazyStore) ListFeedbacks(ctx context.Context, action v1.FeedbackAction, page v1.PageRequest) (v1.Page[v1.MemoryFeedback], error) {
	s, err := l.get(ctx)
	if err != nil {
		return v1.Page[v1.MemoryFeedback]{}, err
	}
	return s.ListFeedbacks(ctx, action, page)
}

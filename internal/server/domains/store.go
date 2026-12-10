package domains

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/kit/core"
)

// Store holds the shared single-source-of-truth persistence handle (*store.Service)
// and runtime dependencies injected into all domain services.
//
// All structured domain persistence MUST flow through SQL (*store.Service) over
// the verified 37-table SQLite/PostgreSQL schema — never custom blob/KV tables.
type Store struct {
	SQL      *store.Service
	Clock    core.Clock
	Home     string
	WorkRoot string
	Version  string
	Feed     *feed.StateFeed
	Storage  storage.Backend
	Tasks    *core.TaskGroup

	fallbackSeq atomic.Int64
}

// NewStore creates a Store bound to the verified *store.Service.
func NewStore(sqlSvc *store.Service, clock core.Clock, home, workRoot, version string, stateFeed *feed.StateFeed, backend storage.Backend, tasks *core.TaskGroup) *Store {
	if clock == nil {
		clock = core.SystemClock{}
	}
	if stateFeed == nil {
		stateFeed = feed.NewStateFeed()
	}
	if backend == nil {
		backend = storage.NewMemoryBackend(clock)
	}
	if tasks == nil {
		tasks = core.NewTaskGroup(context.Background())
	}
	st := &Store{
		SQL:      sqlSvc,
		Clock:    clock,
		Home:     home,
		WorkRoot: workRoot,
		Version:  version,
		Feed:     stateFeed,
		Storage:  backend,
		Tasks:    tasks,
	}
	if sqlSvc != nil && sqlSvc.Database != nil {
		if maxSeq := sqlSvc.Database.MaxSeqValue(context.Background()); maxSeq > 0 {
			st.fallbackSeq.Store(maxSeq)
		}
	}
	return st
}

// NowMS returns the current unix timestamp in milliseconds.
func (s *Store) NowMS() int64 {
	return s.Clock.Now().UnixMilli()
}

// NextSeq allocates the next monotonic server sequence number via storesql's seq_counter table.
func (s *Store) NextSeq(ctx context.Context) int64 {
	if s.SQL != nil && s.SQL.Database != nil {
		if seq, err := s.SQL.Database.NextSeq(ctx, "server", 1); err == nil {
			for {
				cur := s.fallbackSeq.Load()
				if seq <= cur {
					break
				}
				if s.fallbackSeq.CompareAndSwap(cur, seq) {
					break
				}
			}
			return seq
		}
	}
	return s.fallbackSeq.Add(1)
}

// NextSliceSeq allocates a strictly monotonic sequence number for read-only StateFeed
// slice publishes without contending for a SQLite BEGIN IMMEDIATE writer transaction.
func (s *Store) NextSliceSeq() int64 {
	return s.fallbackSeq.Add(1)
}

// CurrentSeq returns the latest observed sequence number.
func (s *Store) CurrentSeq() int64 {
	return s.fallbackSeq.Load()
}

// SyncSlices notifies the bound L4 slice projector to synchronously republish all slices in mask.
func (s *Store) SyncSlices(ctx context.Context, mask protocol.SliceMask) {
	if s == nil || s.Feed == nil || mask.IsEmpty() {
		return
	}
	s.Feed.FlushSync(ctx, mask)
}

// NewID generates a random prefixed identifier (e.g. "iss_...").
func NewID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	if prefix == "" {
		return hex.EncodeToString(buf[:])
	}
	return prefix + "_" + hex.EncodeToString(buf[:])
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

//go:fix inline
func int64Ptr(v int64) *int64 { return new(v) }

//go:fix inline
func boolPtr(v bool) *bool { return new(v) }

// MaskSecretHint returns a safe redacted key hint without leaking secret material.
func MaskSecretHint(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) <= 6 {
		h := "****"
		return &h
	}
	h := trimmed[:3] + "..." + trimmed[len(trimmed)-3:]
	return &h
}

// KeyStatusFor builds a redacted KeyStatus from settings and fallback env keys.
func KeyStatusFor(settingsKey, configKey string) protocol.KeyStatus {
	if k := strings.TrimSpace(settingsKey); k != "" {
		src := protocol.KeySourceSettings
		return protocol.KeyStatus{Source: &src, Hint: MaskSecretHint(k)}
	}
	if k := strings.TrimSpace(configKey); k != "" {
		src := protocol.KeySourceConfig
		return protocol.KeyStatus{Source: &src, Hint: MaskSecretHint(k)}
	}
	return protocol.KeyStatus{}
}

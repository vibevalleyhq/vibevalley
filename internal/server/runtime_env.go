package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/kit/core"
)

// serverEnv holds the shared L4 server composition-root infrastructure (SQLite/PG, Clock,
// StateFeed, CAS backend, TaskGroup, and monotonic sequence counter).
// L3 services under internal/server/svc/* NEVER receive serverEnv; they receive only their
// narrow explicit Deps fields.
type serverEnv struct {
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

func newServerEnv(sqlSvc *store.Service, clock core.Clock, home, workRoot, version string, stateFeed *feed.StateFeed, backend storage.Backend, tasks *core.TaskGroup) *serverEnv {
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
	env := &serverEnv{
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
			env.fallbackSeq.Store(maxSeq)
		}
	}
	return env
}

func (e *serverEnv) NowMS() int64 {
	return e.Clock.Now().UnixMilli()
}

func (e *serverEnv) NextSeq(ctx context.Context) int64 {
	if e.SQL != nil && e.SQL.Database != nil {
		if seq, err := e.SQL.Database.NextSeq(ctx, "server", 1); err == nil {
			for {
				cur := e.fallbackSeq.Load()
				if seq <= cur {
					break
				}
				if e.fallbackSeq.CompareAndSwap(cur, seq) {
					break
				}
			}
			return seq
		}
	}
	return e.fallbackSeq.Add(1)
}

func (e *serverEnv) NextSliceSeq() int64 {
	return e.fallbackSeq.Add(1)
}

func (e *serverEnv) CurrentSeq() int64 {
	return e.fallbackSeq.Load()
}

func (e *serverEnv) SyncSlices(ctx context.Context, mask protocol.SliceMask) {
	if e == nil || e.Feed == nil || mask.IsEmpty() {
		return
	}
	e.Feed.FlushSync(ctx, mask)
}

func newServerID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	if prefix == "" {
		return hex.EncodeToString(buf[:])
	}
	return prefix + "_" + hex.EncodeToString(buf[:])
}

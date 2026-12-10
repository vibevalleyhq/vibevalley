package store

import (
	"context"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// Exists checks whether a session row exists via a lightweight 1-column PK lookup
// without decoding JSON blobs or running the session_run subagent window scan.
func (s *SessionService) Exists(ctx context.Context, id string) (bool, error) {
	exec := s.db.reader()
	var err error
	if isPostgres(exec) {
		err = pgSessionExists(ctx, exec, id)
	} else {
		_, err = sqliteQ(exec).SessionExists(ctx, id)
	}
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.exists", err)
	}
	return true, nil
}

// telemetryDirtySessionIDs filters batches to only those session IDs whose events
// affect session telemetry (llm/usage, llm/retry, run/error).
func telemetryDirtySessionIDs(batches []SessionEventBatch) []string {
	var dirty []string
	var seen map[string]struct{}
	for _, b := range batches {
		affects := false
		for i := range b.Events {
			switch b.Events[i].Type {
			case protocol.SessionEventTypeLlmUsage,
				protocol.SessionEventTypeLlmRetry,
				protocol.SessionEventTypeRunError:
				affects = true
			}
			if affects {
				break
			}
		}
		if !affects {
			continue
		}
		if len(dirty) == 0 {
			dirty = append(dirty, b.SessionID)
			continue
		}
		if seen == nil {
			seen = map[string]struct{}{dirty[0]: {}}
		}
		if _, ok := seen[b.SessionID]; !ok {
			seen[b.SessionID] = struct{}{}
			dirty = append(dirty, b.SessionID)
		}
	}
	return dirty
}

const subagentCacheCap = 1024

// subagentSummaryCache caches the latest SessionSubagents summary per session ID
// (including verified negative entries where a session has no subagent runs) so
// high-frequency Session.All / Session.Get reads skip the un-indexable
// ROW_NUMBER() OVER (PARTITION BY session ...) window sort on session_run.
type subagentSummaryCache struct {
	mu    sync.RWMutex
	known map[string]*protocol.SessionSubagents
}

func newSubagentSummaryCache() *subagentSummaryCache {
	return &subagentSummaryCache{
		known: make(map[string]*protocol.SessionSubagents, 64),
	}
}

func (c *subagentSummaryCache) invalidate(sessionID string) {
	if c == nil || sessionID == "" {
		return
	}
	c.mu.Lock()
	delete(c.known, sessionID)
	c.mu.Unlock()
}

func (c *subagentSummaryCache) clearAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.known)
	c.mu.Unlock()
}

func (c *subagentSummaryCache) lookup(ids []string) (hits map[string]*protocol.SessionSubagents, missing []string) {
	if c == nil || len(ids) == 0 {
		return nil, ids
	}
	c.mu.RLock()
	for _, id := range ids {
		if val, ok := c.known[id]; ok {
			if val != nil {
				if hits == nil {
					hits = make(map[string]*protocol.SessionSubagents, len(ids))
				}
				cp := *val
				hits[id] = &cp
			}
		} else {
			missing = append(missing, id)
		}
	}
	c.mu.RUnlock()
	return hits, missing
}

func (c *subagentSummaryCache) fill(queried []string, found map[string]protocol.SessionSubagents) {
	if c == nil || len(queried) == 0 {
		return
	}
	c.mu.Lock()
	if len(c.known)+len(queried) > subagentCacheCap {
		clear(c.known)
	}
	for _, id := range queried {
		if sub, ok := found[id]; ok {
			cp := sub
			c.known[id] = &cp
		} else {
			c.known[id] = nil
		}
	}
	c.mu.Unlock()
}

func hydrateSessionRows(ctx context.Context, exec db.Executor, raw []sqlitegen.Session) ([]protocol.Session, error) {
	return hydrateSessionRowsCached(ctx, exec, raw, nil)
}

func hydrateSessionRowsCached(ctx context.Context, exec db.Executor, raw []sqlitegen.Session, cache *subagentSummaryCache) ([]protocol.Session, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	ids := make([]string, len(raw))
	for i, r := range raw {
		ids[i] = r.ID
	}

	var hits map[string]*protocol.SessionSubagents
	var missing []string
	if cache != nil {
		hits, missing = cache.lookup(ids)
	} else {
		missing = ids
	}

	var fetched map[string]protocol.SessionSubagents
	if len(missing) > 0 {
		var err error
		fetched, err = latestSubagentsForSessionsImpl(ctx, exec, missing)
		if err != nil {
			return nil, err
		}
		if cache != nil {
			cache.fill(missing, fetched)
		}
	}

	out := make([]protocol.Session, 0, len(raw))
	for _, r := range raw {
		var subPtr *protocol.SessionSubagents
		if hits != nil {
			if sub, ok := hits[r.ID]; ok && sub != nil {
				v := *sub
				subPtr = &v
			}
		}
		if subPtr == nil && fetched != nil {
			if sub, ok := fetched[r.ID]; ok {
				v := sub
				subPtr = &v
			}
		}
		s, err := sessionRowToProtocol(r, subPtr)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func allSessionsImpl(ctx context.Context, exec db.Executor, cache *subagentSummaryCache) ([]protocol.Session, error) {
	var raw []sqlitegen.Session
	if isPostgres(exec) {
		var err error
		raw, err = pgSessionListActive(ctx, exec)
		if err != nil {
			return nil, wrapErr("session.all", err)
		}
	} else {
		var err error
		raw, err = sqliteQ(exec).SessionListActive(ctx)
		if err != nil {
			return nil, wrapErr("session.all", err)
		}
	}
	return hydrateSessionRowsCached(ctx, exec, raw, cache)
}

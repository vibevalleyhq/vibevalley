package db

import (
	"context"
	"database/sql"
	"sync"
)

const maxCachedStmts = 512

// stmtCache caches prepared *sql.Stmt instances per SQLite *sql.DB pool.
// Entries are never evicted while live (preventing close-vs-use races with concurrent readers);
// once the bounded 512-entry table is full, uncached ad-hoc queries transparently fall back
// to direct *sql.DB execution. DDL scripts retire cached statements cleanly into `retired`,
// and all handles are closed during SqlPool.Close.
type stmtCache struct {
	mu      sync.RWMutex
	stmts   map[string]*sql.Stmt
	retired []*sql.Stmt
	closed  bool
}

func newStmtCache() *stmtCache {
	return &stmtCache{
		stmts: make(map[string]*sql.Stmt, 64),
	}
}

func (c *stmtCache) getOrPrepare(ctx context.Context, sqlDB *sql.DB, query string) (*sql.Stmt, bool) {
	if c == nil || sqlDB == nil || query == "" {
		return nil, false
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, false
	}

	c.mu.RLock()
	if c.closed {
		c.mu.RUnlock()
		return nil, false
	}
	if stmt, ok := c.stmts[query]; ok {
		c.mu.RUnlock()
		return stmt, true
	}
	full := len(c.stmts) >= maxCachedStmts
	c.mu.RUnlock()
	if full {
		return nil, false
	}

	// Prepare using context.Background so a short per-call deadline cannot poison a pooled *sql.Stmt.
	stmt, err := sqlDB.PrepareContext(context.Background(), query)
	if err != nil {
		return nil, false
	}

	c.mu.Lock()
	if c.closed || len(c.stmts) >= maxCachedStmts {
		c.mu.Unlock()
		_ = stmt.Close()
		return nil, false
	}
	if existing, ok := c.stmts[query]; ok {
		c.mu.Unlock()
		_ = stmt.Close()
		return existing, true
	}
	c.stmts[query] = stmt
	c.mu.Unlock()
	return stmt, true
}

func (c *stmtCache) invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if !c.closed && len(c.stmts) > 0 {
		for _, stmt := range c.stmts {
			c.retired = append(c.retired, stmt)
		}
		c.stmts = make(map[string]*sql.Stmt, 64)
	}
	c.mu.Unlock()
}

func (c *stmtCache) closeAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	toClose := make([]*sql.Stmt, 0, len(c.stmts)+len(c.retired))
	for _, stmt := range c.stmts {
		toClose = append(toClose, stmt)
	}
	toClose = append(toClose, c.retired...)
	c.stmts = nil
	c.retired = nil
	c.mu.Unlock()

	for _, stmt := range toClose {
		_ = stmt.Close()
	}
}

package storesql

import (
	"context"
	"database/sql"
	"errors"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// Exists checks whether a session row exists via a lightweight 1-column PK lookup
// without decoding JSON blobs or running the session_run subagent window scan.
func (s *SessionService) Exists(ctx context.Context, id string) (bool, error) {
	rq := db.NewRawQuery(s.db.reader().Backend()).
		SQL(`SELECT 1 FROM "session" WHERE "id" = `).Bind(db.TextVal(id)).SQL(` LIMIT 1`)
	rows, err := rq.QueryRows(ctx, s.db.reader())
	if err != nil {
		return false, wrapErr("session.exists", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, wrapErr("session.exists", err)
		}
		return false, nil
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

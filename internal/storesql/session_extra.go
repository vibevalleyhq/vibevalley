package storesql

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/kit/db"
)

func extraImpl(ctx context.Context, exec db.Executor, sessionID string) (*SessionExtra, error) {
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "agent_session", "run" FROM "session" WHERE "id" = `).Bind(db.TextVal(sessionID)).SQL(` LIMIT 1`)
	var agentSess, run sql.NullString
	err := rq.QueryRow(ctx, exec).Scan(&agentSess, &run)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.extra", err)
	}
	if !agentSess.Valid && !run.Valid {
		return &SessionExtra{}, nil
	}
	return &SessionExtra{AgentSession: optStringPtr(agentSess), Run: optStringPtr(run)}, nil
}

// Extra returns the persisted agent_session and run pointers for a single session.
func (s *SessionService) Extra(ctx context.Context, sessionID string) (*SessionExtra, error) {
	return extraImpl(ctx, s.db.reader(), sessionID)
}

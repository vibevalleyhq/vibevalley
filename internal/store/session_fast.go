package store

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// Exists checks whether a session row exists via a lightweight 1-column PK lookup.
func (s *SessionRepo) Exists(ctx context.Context, id string) (bool, error) {
	_, err := sqliteQ(s.db.reader()).SessionExists(ctx, id)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.exists", err)
	}
	return true, nil
}

func hydrateSessionRows(raw []sqlitegen.Session) ([]protocol.Session, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]protocol.Session, 0, len(raw))
	for _, r := range raw {
		s, err := sessionRowToProtocol(r)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func allSessionsImpl(ctx context.Context, exec db.Executor) ([]protocol.Session, error) {
	raw, err := sqliteQ(exec).SessionListActive(ctx)
	if err != nil {
		return nil, wrapErr("session.all", err)
	}
	return hydrateSessionRows(raw)
}

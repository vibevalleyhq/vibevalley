package store

import (
	"context"
	"database/sql"
	"math"
	"sort"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// RunPgid pairs a session_run ID with its OS process group ID.
type RunPgid struct {
	RunID string
	Pgid  uint32
}

func decodeSessionRunRow(r sqlitegen.SessionRun) (protocol.Run, error) {
	trig, err := db.DecodeJSON[protocol.RunTrigger](r.TriggeredBy)
	if err != nil {
		return protocol.Run{}, errCustom("corrupt session_run.triggered_by JSON: " + err.Error())
	}
	heard, err := db.DecodeJSON[[]string](r.Heard)
	if err != nil {
		return protocol.Run{}, errCustom("corrupt session_run.heard JSON: " + err.Error())
	}
	var outcome *protocol.Outcome
	if r.Outcome.Valid {
		ov, err := parseEnum("session_run.outcome", r.Outcome.String, protocol.ParseOutcome)
		if err != nil {
			return protocol.Run{}, err
		}
		outcome = &ov
	}
	var spent *protocol.Spent
	if r.Spent.Valid {
		sp, err := db.DecodeJSON[protocol.Spent](r.Spent.String)
		if err != nil {
			return protocol.Run{}, errCustom("corrupt session_run.spent JSON: " + err.Error())
		}
		spent = &sp
	}
	var sub *protocol.SessionSubagents
	if r.SubagentSummary.Valid {
		sb, err := db.DecodeJSON[protocol.SessionSubagents](r.SubagentSummary.String)
		if err != nil {
			return protocol.Run{}, errCustom("corrupt session_run.subagent_summary JSON: " + err.Error())
		}
		sub = &sb
	}
	var fix *protocol.Missing
	if r.Fix.Valid {
		fv, err := parseEnum("session_run.fix", r.Fix.String, protocol.ParseMissing)
		if err != nil {
			return protocol.Run{}, err
		}
		fix = &fv
	}
	return protocol.Run{
		NeedsReconciliation: r.NeedsReconciliation, Id: r.ID, Session: r.Session,
		Subagents: sub, TriggeredBy: trig, Heard: heard, StartedAt: r.StartedAt,
		EndedAt: optInt64Ptr(r.EndedAt), Outcome: outcome, Summary: r.Summary,
		Spent: spent, Fix: fix,
	}, nil
}

func (s *SessionRepo) ClearRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID string) error {
	err := sqliteQ(tx).SessionClearRun(ctx, sqlitegen.SessionClearRunParams{
		ID: sessionID, Run: sql.NullString{String: runID, Valid: true},
	})
	return wrapErr("session.clear_run", err)
}

func (s *SessionRepo) ActiveRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID, root string) (bool, error) {
	_, err := sqliteQ(tx).SessionHasActiveRun(ctx, sqlitegen.SessionHasActiveRunParams{
		ID: sessionID, Run: sql.NullString{String: runID, Valid: true},
		AgentSession: sql.NullString{String: root, Valid: true},
	})
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.active_run", err)
	}
	return true, nil
}

func findRunImpl(ctx context.Context, exec db.Executor, id string) (*protocol.Run, error) {
	r, err := sqliteQ(exec).SessionGetRun(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.run", err)
	}
	run, err := decodeSessionRunRow(r)
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (s *SessionRepo) Run(ctx context.Context, id string) (*protocol.Run, error) {
	return findRunImpl(ctx, s.db.reader(), id)
}

func (s *SessionRepo) RunInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Run, error) {
	return findRunImpl(ctx, tx, id)
}

func (s *SessionRepo) RunsForSessions(ctx context.Context, sessionIDs []string) ([]protocol.Run, error) {
	if len(sessionIDs) == 0 {
		return nil, nil
	}
	q := sqliteQ(s.db.reader())
	all, err := queryChunked(sessionIDs, func(chunk []string) ([]protocol.Run, error) {
		rows, err := q.SessionListRunsForSessions(ctx, chunk)
		if err != nil {
			return nil, wrapErr("session.runs_for_sessions", err)
		}
		out := make([]protocol.Run, 0, len(rows))
		for _, r := range rows {
			run, err := decodeSessionRunRow(r)
			if err != nil {
				return nil, err
			}
			out = append(out, run)
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].StartedAt != all[j].StartedAt {
			return all[i].StartedAt < all[j].StartedAt
		}
		if len(all[i].Id) != len(all[j].Id) {
			return len(all[i].Id) < len(all[j].Id)
		}
		return all[i].Id < all[j].Id
	})
	return all, nil
}

func (s *SessionRepo) PutRunInTx(ctx context.Context, tx *db.Tx, r protocol.Run) error {
	heard := r.Heard
	if heard == nil {
		heard = []string{}
	}
	trigJSON, err := encodeJSONString(r.TriggeredBy)
	if err != nil {
		return wrapErr("session.put_run", err)
	}
	heardJSON, err := encodeJSONString(heard)
	if err != nil {
		return wrapErr("session.put_run", err)
	}
	spentJSON, err := encodeOptJSONNullString(r.Spent)
	if err != nil {
		return wrapErr("session.put_run", err)
	}
	var outcomeStr, fixStr *string
	if r.Outcome != nil {
		v := string(*r.Outcome)
		outcomeStr = &v
	}
	if r.Fix != nil {
		v := string(*r.Fix)
		fixStr = &v
	}
	err = sqliteQ(tx).SessionUpsertRun(ctx, sqlitegen.SessionUpsertRunParams{
		ID: r.Id, Session: r.Session, TriggeredBy: trigJSON, Heard: heardJSON,
		StartedAt: r.StartedAt, EndedAt: nullInt64(r.EndedAt), Outcome: nullString(outcomeStr),
		Summary: r.Summary, Spent: spentJSON, NeedsReconciliation: r.NeedsReconciliation,
		Fix: nullString(fixStr),
	})
	if err == nil {
		s.subagentCache.invalidate(r.Session)
		sid := r.Session
		tx.OnCommit(func() { s.subagentCache.invalidate(sid) })
	}
	return wrapErr("session.put_run", err)
}

func (s *SessionRepo) SetRunPgid(ctx context.Context, runID string, pgid *uint32) error {
	var val sql.NullInt64
	if pgid != nil {
		val = sql.NullInt64{Int64: int64(*pgid), Valid: true}
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).SessionSetRunPgid(ctx, sqlitegen.SessionSetRunPgidParams{Pgid: val, ID: runID})
		return wrapErr("update session_run.pgid", err)
	})
}

func (s *SessionRepo) ActiveRunPgids(ctx context.Context) ([]RunPgid, error) {
	rows, err := sqliteQ(s.db.reader()).SessionListActiveRunPgids(ctx)
	if err != nil {
		return nil, wrapErr("session.active_run_pgids", err)
	}
	var out []RunPgid
	for _, r := range rows {
		if r.Pgid.Valid && r.Pgid.Int64 >= 0 && r.Pgid.Int64 <= math.MaxUint32 {
			out = append(out, RunPgid{RunID: r.ID, Pgid: uint32(r.Pgid.Int64)})
		}
	}
	return out, nil
}

func latestRunEndedBySession(ctx context.Context, exec db.Executor, sessionIDs []string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	q := sqliteQ(exec)
	for start := 0; start < len(sessionIDs); start += MaxSQLBindParams {
		chunk := sessionIDs[start:min(start+MaxSQLBindParams, len(sessionIDs))]
		rows, err := q.SessionListRunTimestampsForSessions(ctx, chunk)
		if err != nil {
			return nil, wrapErr("session.latest_run_ended", err)
		}
		for _, r := range rows {
			ts := r.StartedAt
			if r.EndedAt.Valid {
				ts = r.EndedAt.Int64
			}
			if prev, ok := out[r.Session]; !ok || ts > prev {
				out[r.Session] = ts
			}
		}
	}
	return out, nil
}

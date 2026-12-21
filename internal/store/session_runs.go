package store

import (
	"context"
	"sort"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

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

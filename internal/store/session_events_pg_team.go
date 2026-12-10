//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgSessionUpsertEvents(ctx context.Context, exec db.Executor, rows []sqlitegen.SessionUpsertEventParams) error {
	q := postgresQ(exec)
	for _, r := range rows {
		if err := q.SessionUpsertEvent(ctx, postgresgen.SessionUpsertEventParams(r)); err != nil {
			return err
		}
	}
	return nil
}

func pgSessionDeleteEvents(ctx context.Context, exec db.Executor, sessionID string) error {
	return postgresQ(exec).SessionDeleteEvents(ctx, sessionID)
}

func pgSessionMaxEventSeq(ctx context.Context, exec db.Executor, sessionID string) (int64, error) {
	return postgresQ(exec).SessionMaxEventSeq(ctx, sessionID)
}

func pgSessionListEventsDesc(ctx context.Context, exec db.Executor, sessionID, runID string, beforeSeq *int64, limit int) ([]string, error) {
	q := postgresQ(exec)
	lim := clampInt32(limit)
	switch {
	case runID != "" && beforeSeq != nil:
		return q.SessionListEventsBeforeByRun(ctx, postgresgen.SessionListEventsBeforeByRunParams{
			SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Seq: *beforeSeq, Limit: lim,
		})
	case runID != "":
		return q.SessionListEventsTailByRun(ctx, postgresgen.SessionListEventsTailByRunParams{
			SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Limit: lim,
		})
	case beforeSeq != nil:
		return q.SessionListEventsBefore(ctx, postgresgen.SessionListEventsBeforeParams{
			SessionID: sessionID, Seq: *beforeSeq, Limit: lim,
		})
	default:
		return q.SessionListEventsTail(ctx, postgresgen.SessionListEventsTailParams{SessionID: sessionID, Limit: lim})
	}
}

func pgSessionListEventsAfter(ctx context.Context, exec db.Executor, sessionID, runID string, afterSeq int64, limit int) ([]string, error) {
	q := postgresQ(exec)
	lim := clampInt32(limit)
	if runID != "" {
		return q.SessionListEventsAfterByRun(ctx, postgresgen.SessionListEventsAfterByRunParams{
			SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Seq: afterSeq, Limit: lim,
		})
	}
	return q.SessionListEventsAfter(ctx, postgresgen.SessionListEventsAfterParams{
		SessionID: sessionID, Seq: afterSeq, Limit: lim,
	})
}

func pgSessionListRecentRunSpanMins(ctx context.Context, exec db.Executor, sessionID string, beforeSeq *int64, limit int32) ([]int64, error) {
	q := postgresQ(exec)
	var spanMins []int64
	if beforeSeq != nil {
		rows, err := q.SessionListRecentRunSpansBefore(ctx, postgresgen.SessionListRecentRunSpansBeforeParams{
			SessionID: sessionID, Seq: *beforeSeq, Limit: limit,
		})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			spanMins = append(spanMins, r.MinSeq)
		}
		return spanMins, nil
	}
	rows, err := q.SessionListRecentRunSpans(ctx, postgresgen.SessionListRecentRunSpansParams{
		SessionID: sessionID, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		spanMins = append(spanMins, r.MinSeq)
	}
	return spanMins, nil
}

func pgSessionListEventsRangeOrFromDesc(ctx context.Context, exec db.Executor, sessionID string, minSeq int64, beforeSeq *int64, limit int32) ([]string, error) {
	q := postgresQ(exec)
	if beforeSeq != nil {
		return q.SessionListEventsRangeDesc(ctx, postgresgen.SessionListEventsRangeDescParams{
			SessionID: sessionID, Seq: minSeq, Seq_2: *beforeSeq, Limit: limit,
		})
	}
	return q.SessionListEventsFromSeqDesc(ctx, postgresgen.SessionListEventsFromSeqDescParams{
		SessionID: sessionID, Seq: minSeq, Limit: limit,
	})
}

func pgSessionHasOlderEvent(ctx context.Context, exec db.Executor, p sqlitegen.SessionHasOlderEventParams) error {
	_, err := postgresQ(exec).SessionHasOlderEvent(ctx, postgresgen.SessionHasOlderEventParams(p))
	return err
}

func pgSessionListTelemetryEvents(ctx context.Context, exec db.Executor, sessionID string) ([]string, error) {
	return postgresQ(exec).SessionListTelemetryEvents(ctx, sessionID)
}

func pgSessionListTelemetryEventsForSessions(ctx context.Context, exec db.Executor, ids []string) ([]sqlitegen.SessionListTelemetryEventsForSessionsRow, error) {
	pgRows, err := postgresQ(exec).SessionListTelemetryEventsForSessions(ctx, json.RawMessage(mustJSONStringSlice(ids)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListTelemetryEventsForSessionsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListTelemetryEventsForSessionsRow(r)
	}
	return rows, nil
}

func pgSessionListActiveIDs(ctx context.Context, exec db.Executor) ([]string, error) {
	return postgresQ(exec).SessionListActiveIDs(ctx)
}

func pgSessionListRunTimestampsForSessions(ctx context.Context, exec db.Executor, sessionIDs []string) ([]sqlitegen.SessionListRunTimestampsForSessionsRow, error) {
	pgRows, err := postgresQ(exec).SessionListRunTimestampsForSessions(ctx, json.RawMessage(mustJSONStringSlice(sessionIDs)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListRunTimestampsForSessionsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListRunTimestampsForSessionsRow(r)
	}
	return rows, nil
}

func pgSessionDeleteEventsBySeqs(ctx context.Context, exec db.Executor, sid string, seqs []int64) (int64, error) {
	return postgresQ(exec).SessionDeleteEventsBySeqs(ctx, postgresgen.SessionDeleteEventsBySeqsParams{
		SessionID: sid, SeqsJson: json.RawMessage(mustJSONInt64Slice(seqs)),
	})
}

func pgSessionListDepartedHiredAt(ctx context.Context, exec db.Executor) ([]sqlitegen.SessionListDepartedHiredAtRow, error) {
	pgRows, err := postgresQ(exec).SessionListDepartedHiredAt(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListDepartedHiredAtRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListDepartedHiredAtRow(r)
	}
	return rows, nil
}

func pgSessionListEventKeysForSessions(ctx context.Context, exec db.Executor, sessionIDs []string, limit int64) ([]sqlitegen.SessionListEventKeysForSessionsRow, error) {
	pgRows, err := postgresQ(exec).SessionListEventKeysForSessions(ctx, postgresgen.SessionListEventKeysForSessionsParams{
		SessionIdsJson: json.RawMessage(mustJSONStringSlice(sessionIDs)), Limit: clampInt64ToInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListEventKeysForSessionsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListEventKeysForSessionsRow(r)
	}
	return rows, nil
}

func pgSessionListExcessEventKeys(ctx context.Context, exec db.Executor, keepPerSession, limit int64) ([]sqlitegen.SessionListExcessEventKeysRow, error) {
	pgRows, err := postgresQ(exec).SessionListExcessEventKeys(ctx, postgresgen.SessionListExcessEventKeysParams{
		KeepPerSession: keepPerSession, BatchLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListExcessEventKeysRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListExcessEventKeysRow(r)
	}
	return rows, nil
}

func pgSessionListAllDepartedHiredAt(ctx context.Context, exec db.Executor) ([]sqlitegen.SessionListAllDepartedHiredAtRow, error) {
	pgRows, err := postgresQ(exec).SessionListAllDepartedHiredAt(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListAllDepartedHiredAtRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListAllDepartedHiredAtRow(r)
	}
	return rows, nil
}

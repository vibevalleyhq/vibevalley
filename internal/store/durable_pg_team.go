//go:build team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgDurableUpsertConversation(ctx context.Context, exec db.Executor, p sqlitegen.DurableUpsertConversationParams) error {
	return postgresQ(exec).DurableUpsertConversation(ctx, postgresgen.DurableUpsertConversationParams(p))
}

func pgDurableGetConversation(ctx context.Context, exec db.Executor, id string) (sqlitegen.DurableConversation, error) {
	r, err := postgresQ(exec).DurableGetConversation(ctx, id)
	return sqlitegen.DurableConversation(r), err
}

func pgDurableInsertEntry(ctx context.Context, exec db.Executor, p sqlitegen.DurableInsertEntryParams) error {
	return postgresQ(exec).DurableInsertEntry(ctx, postgresgen.DurableInsertEntryParams(p))
}

func pgDurableListEntries(ctx context.Context, exec db.Executor, conversationID string, afterSeq int64, limit int) ([]sqlitegen.DurableEntry, error) {
	var (
		pgRows []postgresgen.DurableEntry
		err    error
	)
	if limit > 0 {
		pgRows, err = postgresQ(exec).DurableListEntriesAfterLimit(ctx, postgresgen.DurableListEntriesAfterLimitParams{
			ConversationID: conversationID, Seq: afterSeq, Limit: clampInt32(limit),
		})
	} else {
		pgRows, err = postgresQ(exec).DurableListEntriesAfter(ctx, postgresgen.DurableListEntriesAfterParams{
			ConversationID: conversationID, Seq: afterSeq,
		})
	}
	if err != nil || len(pgRows) == 0 {
		return nil, err
	}
	rows := make([]sqlitegen.DurableEntry, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.DurableEntry(r)
	}
	return rows, nil
}

func pgDurableGetDocument(ctx context.Context, exec db.Executor, p sqlitegen.DurableGetDocumentParams) (sqlitegen.DurableDocument, error) {
	r, err := postgresQ(exec).DurableGetDocument(ctx, postgresgen.DurableGetDocumentParams(p))
	return sqlitegen.DurableDocument(r), err
}

func pgDurableInsertDocument(ctx context.Context, exec db.Executor, p sqlitegen.DurableInsertDocumentParams) error {
	return postgresQ(exec).DurableInsertDocument(ctx, postgresgen.DurableInsertDocumentParams(p))
}

func pgDurableUpdateDocumentCAS(ctx context.Context, exec db.Executor, p sqlitegen.DurableUpdateDocumentCASParams) (int64, error) {
	return postgresQ(exec).DurableUpdateDocumentCAS(ctx, postgresgen.DurableUpdateDocumentCASParams(p))
}

func pgDurableDocumentExists(ctx context.Context, exec db.Executor, p sqlitegen.DurableDocumentExistsParams) error {
	_, err := postgresQ(exec).DurableDocumentExists(ctx, postgresgen.DurableDocumentExistsParams(p))
	return err
}

func pgDurableUpsertSubmission(ctx context.Context, exec db.Executor, p sqlitegen.DurableUpsertSubmissionParams) error {
	return postgresQ(exec).DurableUpsertSubmission(ctx, postgresgen.DurableUpsertSubmissionParams(p))
}

func pgDurableGetSubmissionByRequest(ctx context.Context, exec db.Executor, p sqlitegen.DurableGetSubmissionByRequestParams) (sqlitegen.DurableSubmission, error) {
	r, err := postgresQ(exec).DurableGetSubmissionByRequest(ctx, postgresgen.DurableGetSubmissionByRequestParams(p))
	return sqlitegen.DurableSubmission(r), err
}

func pgDurableUpsertTask(ctx context.Context, exec db.Executor, t DurableTaskRecord) error {
	return postgresQ(exec).DurableUpsertTask(ctx, postgresgen.DurableUpsertTaskParams{
		ID: t.ID, ConversationID: t.ConversationID, OwnerTaskID: t.OwnerTaskID, DedupKey: t.DedupKey,
		Kind: t.Kind, IsModelTask: t.IsModelTask, Status: t.Status, TerminalReason: t.TerminalReason,
		RestartCount: t.RestartCount, RestartLimit: t.RestartLimit, PhaseName: t.PhaseName,
		CheckpointJson: t.CheckpointJSON, WakeUntilMs: t.WakeUntilMs, WaitMode: t.WaitMode,
		WaitTaskIdsJson: t.WaitTaskIDsJSON, WaitSignalName: t.WaitSignalName, MemoJson: t.MemoJSON,
		ResultJson: t.ResultJSON, ErrorText: t.ErrorText, CreatedAtMs: t.CreatedAtMs, UpdatedAtMs: t.UpdatedAtMs,
	})
}

func durableTaskFromPostgres(r postgresgen.DurableTask) DurableTaskRecord {
	return DurableTaskRecord{
		ID: r.ID, ConversationID: r.ConversationID, OwnerTaskID: r.OwnerTaskID, DedupKey: r.DedupKey,
		Kind: r.Kind, IsModelTask: r.IsModelTask, Status: r.Status, TerminalReason: r.TerminalReason,
		RestartCount: r.RestartCount, RestartLimit: r.RestartLimit, PhaseName: r.PhaseName,
		CheckpointJSON: r.CheckpointJson, WakeUntilMs: r.WakeUntilMs, WaitMode: r.WaitMode,
		WaitTaskIDsJSON: r.WaitTaskIdsJson, WaitSignalName: r.WaitSignalName, MemoJSON: r.MemoJson,
		ResultJSON: r.ResultJson, ErrorText: r.ErrorText, CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}
}

func pgDurableGetTask(ctx context.Context, exec db.Executor, id string) (DurableTaskRecord, error) {
	r, err := postgresQ(exec).DurableGetTask(ctx, id)
	if err != nil {
		return DurableTaskRecord{}, err
	}
	return durableTaskFromPostgres(r), nil
}

func pgDurableListTasksByStatus(ctx context.Context, exec db.Executor, status string) ([]DurableTaskRecord, error) {
	rows, err := postgresQ(exec).DurableListTasksByStatus(ctx, status)
	if err != nil {
		return nil, wrapErr("list durable_task", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]DurableTaskRecord, len(rows))
	for i, r := range rows {
		out[i] = durableTaskFromPostgres(r)
	}
	return out, nil
}

func pgDurableInsertSignal(ctx context.Context, exec db.Executor, p sqlitegen.DurableInsertSignalExplicitParams) error {
	return postgresQ(exec).DurableInsertSignalExplicit(ctx, postgresgen.DurableInsertSignalExplicitParams(p))
}

func pgDurableListPendingSignals(ctx context.Context, exec db.Executor, p sqlitegen.DurableListPendingSignalsParams) ([]sqlitegen.DurableSignal, error) {
	pgRows, err := postgresQ(exec).DurableListPendingSignals(ctx, postgresgen.DurableListPendingSignalsParams(p))
	if err != nil || len(pgRows) == 0 {
		return nil, err
	}
	rows := make([]sqlitegen.DurableSignal, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.DurableSignal(r)
	}
	return rows, nil
}

func pgDurableConsumeSignal(ctx context.Context, exec db.Executor, p sqlitegen.DurableConsumeSignalParams) (int64, error) {
	return postgresQ(exec).DurableConsumeSignal(ctx, postgresgen.DurableConsumeSignalParams(p))
}

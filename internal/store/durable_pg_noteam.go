//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgDurableUpsertConversation(_ context.Context, _ db.Executor, _ sqlitegen.DurableUpsertConversationParams) error {
	return wrapErr("upsert durable_conversation", db.ErrTeamNotEnabled)
}

func pgDurableGetConversation(_ context.Context, _ db.Executor, _ string) (sqlitegen.DurableConversation, error) {
	return sqlitegen.DurableConversation{}, wrapErr("get durable_conversation", db.ErrTeamNotEnabled)
}

func pgDurableInsertEntry(_ context.Context, _ db.Executor, _ sqlitegen.DurableInsertEntryParams) error {
	return wrapErr("append durable_entry", db.ErrTeamNotEnabled)
}

func pgDurableListEntries(_ context.Context, _ db.Executor, _ string, _ int64, _ int) ([]sqlitegen.DurableEntry, error) {
	return nil, wrapErr("list durable_entry", db.ErrTeamNotEnabled)
}

func pgDurableGetDocument(_ context.Context, _ db.Executor, _ sqlitegen.DurableGetDocumentParams) (sqlitegen.DurableDocument, error) {
	return sqlitegen.DurableDocument{}, wrapErr("get durable_document", db.ErrTeamNotEnabled)
}

func pgDurableInsertDocument(_ context.Context, _ db.Executor, _ sqlitegen.DurableInsertDocumentParams) error {
	return wrapErr("insert durable_document", db.ErrTeamNotEnabled)
}

func pgDurableUpdateDocumentCAS(_ context.Context, _ db.Executor, _ sqlitegen.DurableUpdateDocumentCASParams) (int64, error) {
	return 0, wrapErr("cas update durable_document", db.ErrTeamNotEnabled)
}

func pgDurableDocumentExists(_ context.Context, _ db.Executor, _ sqlitegen.DurableDocumentExistsParams) error {
	return wrapErr("cas update durable_document", db.ErrTeamNotEnabled)
}

func pgDurableUpsertSubmission(_ context.Context, _ db.Executor, _ sqlitegen.DurableUpsertSubmissionParams) error {
	return wrapErr("upsert durable_submission", db.ErrTeamNotEnabled)
}

func pgDurableGetSubmissionByRequest(_ context.Context, _ db.Executor, _ sqlitegen.DurableGetSubmissionByRequestParams) (sqlitegen.DurableSubmission, error) {
	return sqlitegen.DurableSubmission{}, wrapErr("get durable_submission", db.ErrTeamNotEnabled)
}

func pgDurableUpsertTask(_ context.Context, _ db.Executor, _ DurableTaskRecord) error {
	return wrapErr("upsert durable_task", db.ErrTeamNotEnabled)
}

func pgDurableGetTask(_ context.Context, _ db.Executor, _ string) (DurableTaskRecord, error) {
	return DurableTaskRecord{}, wrapErr("get durable_task", db.ErrTeamNotEnabled)
}

func pgDurableListTasksByStatus(_ context.Context, _ db.Executor, _ string) ([]DurableTaskRecord, error) {
	return nil, wrapErr("list durable_task", db.ErrTeamNotEnabled)
}

func pgDurableInsertSignal(_ context.Context, _ db.Executor, _ sqlitegen.DurableInsertSignalExplicitParams) error {
	return wrapErr("insert durable_signal", db.ErrTeamNotEnabled)
}

func pgDurableListPendingSignals(_ context.Context, _ db.Executor, _ sqlitegen.DurableListPendingSignalsParams) ([]sqlitegen.DurableSignal, error) {
	return nil, wrapErr("list durable_signal", db.ErrTeamNotEnabled)
}

func pgDurableConsumeSignal(_ context.Context, _ db.Executor, _ sqlitegen.DurableConsumeSignalParams) (int64, error) {
	return 0, wrapErr("consume durable_signal", db.ErrTeamNotEnabled)
}

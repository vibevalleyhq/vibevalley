//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func pgMemoryInsert(_ context.Context, _ db.Executor, _ NewMemory, _ protocol.MemoryKind) error {
	return wrapErr("memory.insert", db.ErrTeamNotEnabled)
}

func pgMemoryListByAgent(_ context.Context, _ db.Executor, _ string, _ bool) ([]protocol.Memory, error) {
	return nil, wrapErr("memory.list", db.ErrTeamNotEnabled)
}

func pgMemoryListActiveScope(_ context.Context, _ db.Executor, _ string, _ protocol.MemoryKind, _ string, _ *string) ([]protocol.Memory, error) {
	return nil, wrapErr("memory.list_active_scope", db.ErrTeamNotEnabled)
}

func pgMemoryMarkReplacedBy(_ context.Context, _ db.Executor, _ []string, _ string, _ int64) (int64, error) {
	return 0, wrapErr("memory.mark_replaced_by", db.ErrTeamNotEnabled)
}

func pgMemoryGet(_ context.Context, _ db.Executor, _ string) (memoryRow, error) {
	return memoryRow{}, wrapErr("memory.get", db.ErrTeamNotEnabled)
}

func pgMemoryListAllActive(_ context.Context, _ db.Executor) ([]protocol.Memory, error) {
	return nil, wrapErr("memory.list_all_active", db.ErrTeamNotEnabled)
}

func pgMemoryListFarmProfiles(_ context.Context, _ db.Executor) ([]protocol.Memory, error) {
	return nil, wrapErr("memory.list_farm_profiles", db.ErrTeamNotEnabled)
}

func pgMemoryDeleteNonUserNotes(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("memory.delete_agent_notes", db.ErrTeamNotEnabled)
}

func pgMemoryRecordRecalled(_ context.Context, _ db.Executor, _ []string, _ int64) (int64, error) {
	return 0, wrapErr("memory.record_recalled", db.ErrTeamNotEnabled)
}

func pgMemorySearchLike(_ context.Context, _ db.Executor, _, _ string, _ int64) ([]protocol.Memory, error) {
	return nil, wrapErr("memory.search", db.ErrTeamNotEnabled)
}

func pgMemoryDelete(_ context.Context, _ db.Executor, _, _ string) (int64, error) {
	return 0, wrapErr("memory.delete", db.ErrTeamNotEnabled)
}

func pgMemoryDeleteMany(_ context.Context, _ db.Executor, _ string, _ []string) (int64, error) {
	return 0, wrapErr("delete scoped chunked memory", db.ErrTeamNotEnabled)
}

func pgMemoryUpsertIssue(_ context.Context, _ db.Executor, _ NewMemory) error {
	return wrapErr("memory.upsert_issue_memory", db.ErrTeamNotEnabled)
}

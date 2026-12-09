//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

func pgMediaFindJob(_ context.Context, _ db.Executor, _ string) (*MediaJobRow, error) {
	return nil, wrapErr("media.find_job", db.ErrTeamNotEnabled)
}

func pgMediaSaveJob(_ context.Context, _ db.Executor, _ MediaJobRow) error {
	return wrapErr("media.save_job", db.ErrTeamNotEnabled)
}

func pgMediaFindLibraryItem(_ context.Context, _ db.Executor, _ string) (*protocol.LibraryItem, error) {
	return nil, wrapErr("media.find_library_item", db.ErrTeamNotEnabled)
}

func pgMediaKeepLibraryItem(_ context.Context, _ db.Executor, _, _, _ string, _ int64) error {
	return wrapErr("media.keep_library_item", db.ErrTeamNotEnabled)
}

func pgMediaRecordGeneratedLibraryItem(_ context.Context, _ db.Executor, _, _, _ string, _ int64, _ sql.NullString) error {
	return wrapErr("media.record_generated_library_item", db.ErrTeamNotEnabled)
}

func pgMediaListLibraryItems(_ context.Context, _ db.Executor, _ bool, _ string, _ bool, _, _, _ string, _ protocol.LibrarySort, _ int64) ([]protocol.LibraryItem, error) {
	return nil, wrapErr("media.list_library_items", db.ErrTeamNotEnabled)
}

func pgMediaSoftRemoveLibraryItem(_ context.Context, _ db.Executor, _ sql.NullInt64, _ string) error {
	return wrapErr("media.remove_library_item.soft", db.ErrTeamNotEnabled)
}

func pgMediaHardDeleteLibraryItem(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("media.remove_library_item.hard", db.ErrTeamNotEnabled)
}

func pgMediaCountJobsInPhases(_ context.Context, _ db.Executor, _ []string) (int64, error) {
	return 0, wrapErr("media.count_jobs_in_phases", db.ErrTeamNotEnabled)
}

func pgMediaListRecentJobs(_ context.Context, _ db.Executor, _ int) ([]MediaJobRow, error) {
	return nil, wrapErr("media.list_recent_jobs", db.ErrTeamNotEnabled)
}

func pgMediaListJobsByPhases(_ context.Context, _ db.Executor, _ []string, _ bool) ([]MediaJobRow, error) {
	return nil, wrapErr("media.list_jobs_by_phases", db.ErrTeamNotEnabled)
}

//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgSessionUpsertEvents(_ context.Context, _ db.Executor, _ []sqlitegen.SessionUpsertEventParams) error {
	return wrapErr("session.upsert_events", db.ErrTeamNotEnabled)
}

func pgSessionDeleteEvents(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("session.delete_events", db.ErrTeamNotEnabled)
}

func pgSessionMaxEventSeq(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("session.max_event_seq", db.ErrTeamNotEnabled)
}

func pgSessionListEventsDesc(_ context.Context, _ db.Executor, _, _ string, _ *int64, _ int) ([]string, error) {
	return nil, wrapErr("session.list_events_desc", db.ErrTeamNotEnabled)
}

func pgSessionListEventsAfter(_ context.Context, _ db.Executor, _, _ string, _ int64, _ int) ([]string, error) {
	return nil, wrapErr("session.list_events_after", db.ErrTeamNotEnabled)
}

func pgSessionListRecentRunSpanMins(_ context.Context, _ db.Executor, _ string, _ *int64, _ int32) ([]int64, error) {
	return nil, wrapErr("session.list_events_recent_runs.runs", db.ErrTeamNotEnabled)
}

func pgSessionListEventsRangeOrFromDesc(_ context.Context, _ db.Executor, _ string, _ int64, _ *int64, _ int32) ([]string, error) {
	return nil, wrapErr("session.list_events_recent_runs.events", db.ErrTeamNotEnabled)
}

func pgSessionHasOlderEvent(_ context.Context, _ db.Executor, _ sqlitegen.SessionHasOlderEventParams) error {
	return wrapErr("session.list_events_recent_runs.older", db.ErrTeamNotEnabled)
}

func pgSessionListTelemetryEvents(_ context.Context, _ db.Executor, _ string) ([]string, error) {
	return nil, wrapErr("session.telemetry_for_session", db.ErrTeamNotEnabled)
}

func pgSessionListTelemetryEventsForSessions(_ context.Context, _ db.Executor, _ []string) ([]sqlitegen.SessionListTelemetryEventsForSessionsRow, error) {
	return nil, wrapErr("session.telemetry_by_session", db.ErrTeamNotEnabled)
}

func pgSessionListActiveIDs(_ context.Context, _ db.Executor) ([]string, error) {
	return nil, wrapErr("session.telemetry_by_session.ids", db.ErrTeamNotEnabled)
}

func pgSessionListRunTimestampsForSessions(_ context.Context, _ db.Executor, _ []string) ([]sqlitegen.SessionListRunTimestampsForSessionsRow, error) {
	return nil, wrapErr("session.latest_run_ended", db.ErrTeamNotEnabled)
}

func pgSessionDeleteEventsBySeqs(_ context.Context, _ db.Executor, _ string, _ []int64) (int64, error) {
	return 0, wrapErr("session.delete_events_by_seqs", db.ErrTeamNotEnabled)
}

func pgSessionListDepartedHiredAt(_ context.Context, _ db.Executor) ([]sqlitegen.SessionListDepartedHiredAtRow, error) {
	return nil, wrapErr("session.prune_departed.select", db.ErrTeamNotEnabled)
}

func pgSessionListEventKeysForSessions(_ context.Context, _ db.Executor, _ []string, _ int64) ([]sqlitegen.SessionListEventKeysForSessionsRow, error) {
	return nil, wrapErr("session.prune_departed.events", db.ErrTeamNotEnabled)
}

func pgSessionListExcessEventKeys(_ context.Context, _ db.Executor, _, _ int64) ([]sqlitegen.SessionListExcessEventKeysRow, error) {
	return nil, wrapErr("session.prune_excess.select", db.ErrTeamNotEnabled)
}

func pgSessionListAllDepartedHiredAt(_ context.Context, _ db.Executor) ([]sqlitegen.SessionListAllDepartedHiredAtRow, error) {
	return nil, wrapErr("session.list_live_or_recent", db.ErrTeamNotEnabled)
}

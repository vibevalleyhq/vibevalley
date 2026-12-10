//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgNoteGet(context.Context, db.Executor, string) (sqlitegen.Note, error) {
	return sqlitegen.Note{}, wrapErr("note.get", db.ErrTeamNotEnabled)
}

func pgNoteSetSeq(context.Context, db.Executor, sqlitegen.NoteSetSeqParams) error {
	return wrapErr("note.update.seq", db.ErrTeamNotEnabled)
}

func pgNoteSetTitle(context.Context, db.Executor, sqlitegen.NoteSetTitleParams) error {
	return wrapErr("note.update.title", db.ErrTeamNotEnabled)
}

func pgNoteSetVersion(context.Context, db.Executor, sqlitegen.NoteSetVersionParams) error {
	return wrapErr("note.update.version", db.ErrTeamNotEnabled)
}

func pgNoteSetInTree(context.Context, db.Executor, sqlitegen.NoteSetInTreeParams) error {
	return wrapErr("note.update.in_tree", db.ErrTeamNotEnabled)
}

func pgNoteSetPreview(context.Context, db.Executor, sqlitegen.NoteSetPreviewParams) error {
	return wrapErr("note.update.preview_json", db.ErrTeamNotEnabled)
}

func pgNoteInsert(context.Context, db.Executor, sqlitegen.NoteInsertParams) error {
	return wrapErr("note.add", db.ErrTeamNotEnabled)
}

func pgNoteInsertVersion(context.Context, db.Executor, sqlitegen.NoteInsertVersionParams) error {
	return wrapErr("note.add_version", db.ErrTeamNotEnabled)
}

func pgNoteUpsertCollabSnapshot(context.Context, db.Executor, sqlitegen.NoteUpsertCollabSnapshotParams) error {
	return wrapErr("note.upsert_collab_snapshot", db.ErrTeamNotEnabled)
}

func pgNoteInsertFileChange(context.Context, db.Executor, sqlitegen.NoteInsertFileChangeParams) error {
	return wrapErr("note.add_file_change", db.ErrTeamNotEnabled)
}

func pgNoteResolveSuggestion(context.Context, db.Executor, sqlitegen.NoteResolveSuggestionParams) error {
	return wrapErr("note.resolve_suggestion", db.ErrTeamNotEnabled)
}

func pgNoteListLinkedIDs(context.Context, db.Executor, sqlitegen.NoteListLinkedIDsParams) ([]string, error) {
	return nil, wrapErr("note.list_linked.ids", db.ErrTeamNotEnabled)
}

func pgNoteListByIDs(context.Context, db.Executor, []string, *protocol.NoteType) ([]NoteRow, error) {
	return nil, wrapErr("note.list_linked.notes", db.ErrTeamNotEnabled)
}

func pgNoteListVersions(context.Context, db.Executor, string) ([]sqlitegen.NoteVersion, error) {
	return nil, wrapErr("note.versions", db.ErrTeamNotEnabled)
}

func pgNoteGetVersion(context.Context, db.Executor, sqlitegen.NoteGetVersionParams) (sqlitegen.NoteVersion, error) {
	return sqlitegen.NoteVersion{}, wrapErr("note.version", db.ErrTeamNotEnabled)
}

func pgNoteListVersionsByNoteIDs(context.Context, db.Executor, []string) ([]sqlitegen.NoteVersion, error) {
	return nil, wrapErr("note.versions_by_note_ids", db.ErrTeamNotEnabled)
}

func pgNoteInsertSuggestion(context.Context, db.Executor, sqlitegen.NoteInsertSuggestionParams) error {
	return wrapErr("note.add_suggestion", db.ErrTeamNotEnabled)
}

func pgNoteGetSuggestion(context.Context, db.Executor, string) (sqlitegen.NoteSuggestion, error) {
	return sqlitegen.NoteSuggestion{}, wrapErr("note.stored_suggestion", db.ErrTeamNotEnabled)
}

func pgNoteListSuggestions(context.Context, db.Executor, string, int) ([]sqlitegen.NoteSuggestion, error) {
	return nil, wrapErr("note.stored_suggestions", db.ErrTeamNotEnabled)
}

func pgNoteGetCollabSnapshot(context.Context, db.Executor, string) ([]byte, error) {
	return nil, wrapErr("note.collab_snapshot", db.ErrTeamNotEnabled)
}

func pgNoteListCollabSnapshots(context.Context, db.Executor, int) ([]CollabSnapshotRow, error) {
	return nil, wrapErr("note.list_collab_snapshots", db.ErrTeamNotEnabled)
}

func pgNoteListFileChangesAfter(context.Context, db.Executor, string, int64, int) ([]sqlitegen.NoteListFileChangesAfterRow, error) {
	return nil, wrapErr("note.file_changes_after", db.ErrTeamNotEnabled)
}

func pgNoteListChildren(context.Context, db.Executor, *string, *protocol.NoteType) ([]NoteRow, error) {
	return nil, wrapErr("note.list_children", db.ErrTeamNotEnabled)
}

func pgNoteList(context.Context, db.Executor, *protocol.NoteType, int) ([]NoteRow, error) {
	return nil, wrapErr("note.list", db.ErrTeamNotEnabled)
}

func pgNoteReparentChildrenToRoot(context.Context, db.Executor, sql.NullString) error {
	return wrapErr("note.delete.reparent", db.ErrTeamNotEnabled)
}

func pgNoteDelete(context.Context, db.Executor, string) error {
	return wrapErr("note.delete", db.ErrTeamNotEnabled)
}

func pgNoteListPendingLegacyMarkdownSeeds(context.Context, db.Executor) ([]LegacyMarkdownSeed, error) {
	return nil, wrapErr("note.pending_legacy_markdown_seeds", db.ErrTeamNotEnabled)
}

func pgNoteClearLegacyMarkdownSeed(context.Context, db.Executor, string) error {
	return wrapErr("note.clear_legacy_markdown_seed", db.ErrTeamNotEnabled)
}

func pgNoteListAllIDs(context.Context, db.Executor) ([]string, error) {
	return nil, wrapErr("note.list_all_note_ids", db.ErrTeamNotEnabled)
}

func pgNoteListExcessChangeKeys(context.Context, db.Executor, int64, int64) ([]sqlitegen.NoteListExcessChangeKeysRow, error) {
	return nil, wrapErr("note.prune_excess_changes.select", db.ErrTeamNotEnabled)
}

func pgNoteDeleteChangeByKey(context.Context, db.Executor, sqlitegen.NoteDeleteChangeByKeyParams) (int64, error) {
	return 0, wrapErr("note.prune_excess_changes.delete", db.ErrTeamNotEnabled)
}

func pgNoteSetParentOrder(context.Context, db.Executor, sqlitegen.NoteSetParentOrderParams) error {
	return wrapErr("note.set_parent_order", db.ErrTeamNotEnabled)
}

func pgNoteGetHumanTouchedPaths(context.Context, db.Executor, string) (string, error) {
	return "", wrapErr("note.human_touched.select", db.ErrTeamNotEnabled)
}

func pgNoteSetHumanTouchedPaths(context.Context, db.Executor, sqlitegen.NoteSetHumanTouchedPathsParams) error {
	return wrapErr("note.human_touched.update", db.ErrTeamNotEnabled)
}

//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func optNoteTypeNS(nt *protocol.NoteType) sql.NullString {
	if nt == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: string(*nt), Valid: true}
}

func noteRowsFromPG(rows []postgresgen.Note) ([]NoteRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]NoteRow, 0, len(rows))
	for _, r := range rows {
		nr, err := noteRowFromSQLite(sqlitegen.Note(r))
		if err != nil {
			return nil, err
		}
		out = append(out, nr)
	}
	return out, nil
}

func pgNoteGet(ctx context.Context, exec db.Executor, id string) (sqlitegen.Note, error) {
	pgRow, err := postgresQ(exec).NoteGet(ctx, id)
	return sqlitegen.Note(pgRow), err
}

func pgNoteSetSeq(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetSeqParams) error {
	return postgresQ(exec).NoteSetSeq(ctx, postgresgen.NoteSetSeqParams(arg))
}

func pgNoteSetTitle(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetTitleParams) error {
	return postgresQ(exec).NoteSetTitle(ctx, postgresgen.NoteSetTitleParams(arg))
}

func pgNoteSetVersion(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetVersionParams) error {
	return postgresQ(exec).NoteSetVersion(ctx, postgresgen.NoteSetVersionParams(arg))
}

func pgNoteSetInTree(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetInTreeParams) error {
	return postgresQ(exec).NoteSetInTree(ctx, postgresgen.NoteSetInTreeParams(arg))
}

func pgNoteSetPreview(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetPreviewParams) error {
	return postgresQ(exec).NoteSetPreview(ctx, postgresgen.NoteSetPreviewParams(arg))
}

func pgNoteInsert(ctx context.Context, exec db.Executor, arg sqlitegen.NoteInsertParams) error {
	return postgresQ(exec).NoteInsert(ctx, postgresgen.NoteInsertParams(arg))
}

func pgNoteInsertVersion(ctx context.Context, exec db.Executor, arg sqlitegen.NoteInsertVersionParams) error {
	return postgresQ(exec).NoteInsertVersion(ctx, postgresgen.NoteInsertVersionParams(arg))
}

func pgNoteUpsertCollabSnapshot(ctx context.Context, exec db.Executor, arg sqlitegen.NoteUpsertCollabSnapshotParams) error {
	return postgresQ(exec).NoteUpsertCollabSnapshot(ctx, postgresgen.NoteUpsertCollabSnapshotParams(arg))
}

func pgNoteInsertFileChange(ctx context.Context, exec db.Executor, arg sqlitegen.NoteInsertFileChangeParams) error {
	return postgresQ(exec).NoteInsertFileChange(ctx, postgresgen.NoteInsertFileChangeParams(arg))
}

func pgNoteResolveSuggestion(ctx context.Context, exec db.Executor, arg sqlitegen.NoteResolveSuggestionParams) error {
	return postgresQ(exec).NoteResolveSuggestion(ctx, postgresgen.NoteResolveSuggestionParams(arg))
}

func pgNoteListLinkedIDs(ctx context.Context, exec db.Executor, arg sqlitegen.NoteListLinkedIDsParams) ([]string, error) {
	return postgresQ(exec).NoteListLinkedIDs(ctx, postgresgen.NoteListLinkedIDsParams(arg))
}

func pgNoteListByIDs(ctx context.Context, exec db.Executor, chunk []string, noteType *protocol.NoteType) ([]NoteRow, error) {
	rows, err := postgresQ(exec).NoteListByIDs(ctx, postgresgen.NoteListByIDsParams{
		IdsJson:  json.RawMessage(mustJSONStringSlice(chunk)),
		NoteType: optNoteTypeNS(noteType),
	})
	if err != nil {
		return nil, wrapErr("note.list_linked.notes", err)
	}
	return noteRowsFromPG(rows)
}

func pgNoteListVersions(ctx context.Context, exec db.Executor, noteID string) ([]sqlitegen.NoteVersion, error) {
	pgRows, err := postgresQ(exec).NoteListVersions(ctx, noteID)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.NoteVersion, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.NoteVersion(r)
	}
	return rows, nil
}

func pgNoteGetVersion(ctx context.Context, exec db.Executor, arg sqlitegen.NoteGetVersionParams) (sqlitegen.NoteVersion, error) {
	pgRow, err := postgresQ(exec).NoteGetVersion(ctx, postgresgen.NoteGetVersionParams(arg))
	return sqlitegen.NoteVersion(pgRow), err
}

func pgNoteListVersionsByNoteIDs(ctx context.Context, exec db.Executor, chunk []string) ([]sqlitegen.NoteVersion, error) {
	pgRows, err := postgresQ(exec).NoteListVersionsByNoteIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.NoteVersion, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.NoteVersion(r)
	}
	return rows, nil
}

func pgNoteInsertSuggestion(ctx context.Context, exec db.Executor, arg sqlitegen.NoteInsertSuggestionParams) error {
	return postgresQ(exec).NoteInsertSuggestion(ctx, postgresgen.NoteInsertSuggestionParams(arg))
}

func pgNoteGetSuggestion(ctx context.Context, exec db.Executor, id string) (sqlitegen.NoteSuggestion, error) {
	pgRow, err := postgresQ(exec).NoteGetSuggestion(ctx, id)
	return sqlitegen.NoteSuggestion(pgRow), err
}

func pgNoteListSuggestions(ctx context.Context, exec db.Executor, noteID string, limit int) ([]sqlitegen.NoteSuggestion, error) {
	pgRows, err := postgresQ(exec).NoteListSuggestions(ctx, postgresgen.NoteListSuggestionsParams{
		NoteID: noteID, Limit: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.NoteSuggestion, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.NoteSuggestion(r)
	}
	return rows, nil
}

func pgNoteGetCollabSnapshot(ctx context.Context, exec db.Executor, noteID string) ([]byte, error) {
	return postgresQ(exec).NoteGetCollabSnapshot(ctx, noteID)
}

func pgNoteListCollabSnapshots(ctx context.Context, exec db.Executor, limit int) ([]CollabSnapshotRow, error) {
	rows, err := postgresQ(exec).NoteListCollabSnapshots(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]CollabSnapshotRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, CollabSnapshotRow{NoteID: r.NoteID, Snapshot: r.Snapshot, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

func pgNoteListFileChangesAfter(ctx context.Context, exec db.Executor, noteID string, seq int64, limit int) ([]sqlitegen.NoteListFileChangesAfterRow, error) {
	pgRows, err := postgresQ(exec).NoteListFileChangesAfter(ctx, postgresgen.NoteListFileChangesAfterParams{
		NoteID: noteID, Seq: seq, Limit: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.NoteListFileChangesAfterRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.NoteListFileChangesAfterRow(r)
	}
	return rows, nil
}

func pgNoteListChildren(ctx context.Context, exec db.Executor, parentID *string, noteType *protocol.NoteType) ([]NoteRow, error) {
	q := postgresQ(exec)
	var (
		rows []postgresgen.Note
		err  error
	)
	if parentID != nil {
		rows, err = q.NoteListChildrenByParent(ctx, postgresgen.NoteListChildrenByParentParams{
			ParentID: sql.NullString{String: *parentID, Valid: true},
			NoteType: optNoteTypeNS(noteType),
		})
	} else {
		rows, err = q.NoteListRootChildren(ctx, optNoteTypeNS(noteType))
	}
	if err != nil {
		return nil, wrapErr("note.list_children", err)
	}
	return noteRowsFromPG(rows)
}

func pgNoteList(ctx context.Context, exec db.Executor, noteType *protocol.NoteType, limit int) ([]NoteRow, error) {
	q := postgresQ(exec)
	var (
		rows []postgresgen.Note
		err  error
	)
	if limit > 0 {
		rows, err = q.NoteListLimited(ctx, postgresgen.NoteListLimitedParams{
			NoteType: optNoteTypeNS(noteType), RowLimit: int32(limit),
		})
	} else {
		rows, err = q.NoteList(ctx, optNoteTypeNS(noteType))
	}
	if err != nil {
		return nil, wrapErr("note.list", err)
	}
	return noteRowsFromPG(rows)
}

func pgNoteReparentChildrenToRoot(ctx context.Context, exec db.Executor, parentNS sql.NullString) error {
	return postgresQ(exec).NoteReparentChildrenToRoot(ctx, parentNS)
}

func pgNoteDelete(ctx context.Context, exec db.Executor, id string) error {
	return postgresQ(exec).NoteDelete(ctx, id)
}

func pgNoteListPendingLegacyMarkdownSeeds(ctx context.Context, exec db.Executor) ([]LegacyMarkdownSeed, error) {
	rows, err := postgresQ(exec).NoteListPendingLegacyMarkdownSeeds(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LegacyMarkdownSeed, 0, len(rows))
	for _, r := range rows {
		out = append(out, LegacyMarkdownSeed{NoteID: r.NoteID, Payload: r.Payload})
	}
	return out, nil
}

func pgNoteClearLegacyMarkdownSeed(ctx context.Context, exec db.Executor, noteID string) error {
	return postgresQ(exec).NoteClearLegacyMarkdownSeed(ctx, noteID)
}

func pgNoteListAllIDs(ctx context.Context, exec db.Executor) ([]string, error) {
	return postgresQ(exec).NoteListAllIDs(ctx)
}

func pgNoteListExcessChangeKeys(ctx context.Context, exec db.Executor, keepPerNote, limit int64) ([]sqlitegen.NoteListExcessChangeKeysRow, error) {
	pgKeys, err := postgresQ(exec).NoteListExcessChangeKeys(ctx, postgresgen.NoteListExcessChangeKeysParams{
		KeepPerNote: keepPerNote, BatchLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	keys := make([]sqlitegen.NoteListExcessChangeKeysRow, len(pgKeys))
	for i, k := range pgKeys {
		keys[i] = sqlitegen.NoteListExcessChangeKeysRow(k)
	}
	return keys, nil
}

func pgNoteDeleteChangeByKey(ctx context.Context, exec db.Executor, arg sqlitegen.NoteDeleteChangeByKeyParams) (int64, error) {
	return postgresQ(exec).NoteDeleteChangeByKey(ctx, postgresgen.NoteDeleteChangeByKeyParams(arg))
}

func pgNoteSetParentOrder(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetParentOrderParams) error {
	return postgresQ(exec).NoteSetParentOrder(ctx, postgresgen.NoteSetParentOrderParams(arg))
}

func pgNoteGetHumanTouchedPaths(ctx context.Context, exec db.Executor, noteID string) (string, error) {
	return postgresQ(exec).NoteGetHumanTouchedPaths(ctx, noteID)
}

func pgNoteSetHumanTouchedPaths(ctx context.Context, exec db.Executor, arg sqlitegen.NoteSetHumanTouchedPathsParams) error {
	return postgresQ(exec).NoteSetHumanTouchedPaths(ctx, postgresgen.NoteSetHumanTouchedPathsParams(arg))
}

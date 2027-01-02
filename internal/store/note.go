package store

import (
	"context"
	"database/sql"
	"sort"

	"cmp"
	"slices"
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

func newNoteRepo(d *Database) *NoteRepo {
	return &NoteRepo{db: d, locks: db.NewKeyLock[string]()}
}

func getNoteImpl(ctx context.Context, exec db.Executor, id string) (*NoteRow, error) {
	var (
		row sqlitegen.Note
		err error
	)
	row, err = sqliteQ(exec).NoteGet(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("note.get", err)
	}
	nr, err := noteRowFromSQLite(row)
	if err != nil {
		return nil, err
	}
	return &nr, nil
}

func setNoteSeqExec(ctx context.Context, exec db.Executor, id string, seq, at int64) error {
	arg := sqlitegen.NoteSetSeqParams{Seq: seq, UpdatedAt: at, ID: id}
	return wrapErr("note.update.seq", sqliteQ(exec).NoteSetSeq(ctx, arg))
}

func setNoteTitleExec(ctx context.Context, exec db.Executor, id, title string, at int64) error {
	arg := sqlitegen.NoteSetTitleParams{Title: title, UpdatedAt: at, ID: id}
	return wrapErr("note.update.title", sqliteQ(exec).NoteSetTitle(ctx, arg))
}

func setNoteVersionExec(ctx context.Context, exec db.Executor, id string, version, at int64) error {
	arg := sqlitegen.NoteSetVersionParams{Version: version, UpdatedAt: at, ID: id}
	return wrapErr("note.update.version", sqliteQ(exec).NoteSetVersion(ctx, arg))
}

func setNoteInTreeExec(ctx context.Context, exec db.Executor, id string, inTree bool, at int64) error {
	arg := sqlitegen.NoteSetInTreeParams{InTree: inTree, UpdatedAt: at, ID: id}
	return wrapErr("note.update.in_tree", sqliteQ(exec).NoteSetInTree(ctx, arg))
}

func setNotePreviewExec(ctx context.Context, exec db.Executor, id string, preview *protocol.NotePreview, at int64) error {
	var previewNS sql.NullString
	if preview != nil {
		encoded, err := db.EncodeJSON(preview)
		if err != nil {
			return wrapErr("note.set_preview.encode", err)
		}
		previewNS = sql.NullString{String: encoded, Valid: true}
	}
	arg := sqlitegen.NoteSetPreviewParams{PreviewJson: previewNS, UpdatedAt: at, ID: id}
	return wrapErr("note.update.preview_json", sqliteQ(exec).NoteSetPreview(ctx, arg))
}

func addNoteImpl(ctx context.Context, exec db.Executor, params NewNote) error {
	var previewNS sql.NullString
	if params.Preview != nil {
		encoded, err := db.EncodeJSON(params.Preview)
		if err != nil {
			return wrapErr("note.add.preview", err)
		}
		previewNS = sql.NullString{String: encoded, Valid: true}
	}
	arg := sqlitegen.NoteInsertParams{
		ID: params.ID, Title: params.Title, NoteType: string(params.NoteType),
		ParentID: nullString(params.ParentID), SortOrder: params.SortOrder, InTree: params.InTree,
		PreviewJson: previewNS, ByID: params.ByID, ByName: params.ByName,
		Version: params.Version, Seq: 0, HumanTouchedPaths: "[]",
		CreatedAt: params.CreatedAt, UpdatedAt: params.CreatedAt,
	}
	return wrapErr("note.add", sqliteQ(exec).NoteInsert(ctx, arg))
}

func addNoteVersionImpl(ctx context.Context, exec db.Executor, params NewVersion) error {
	arg := sqlitegen.NoteInsertVersionParams{
		NoteID: params.NoteID, Version: params.Version, StorageID: params.StorageID, Size: params.Size,
		Note: sql.NullString{String: params.Note, Valid: true},
		ByID: params.ByID, ByName: params.ByName, CreatedAt: params.CreatedAt,
	}
	return wrapErr("note.add_version", sqliteQ(exec).NoteInsertVersion(ctx, arg))
}

func upsertCollabSnapshotImpl(ctx context.Context, exec db.Executor, noteID string, snapshot []byte, updatedAt int64) error {
	arg := sqlitegen.NoteUpsertCollabSnapshotParams{NoteID: noteID, Snapshot: snapshot, UpdatedAt: updatedAt}
	return wrapErr("note.upsert_collab_snapshot", sqliteQ(exec).NoteUpsertCollabSnapshot(ctx, arg))
}

func addFileChangeImpl(ctx context.Context, exec db.Executor, noteID string, seq int64, actor string, frontiers *string, paths, deleted []string, createdAt int64) error {
	if paths == nil {
		paths = []string{}
	}
	if deleted == nil {
		deleted = []string{}
	}
	targetsStr, err := db.EncodeJSON(paths)
	if err != nil {
		return wrapErr("note.add_file_change.targets", err)
	}
	payloadStr, err := db.EncodeJSON(deleted)
	if err != nil {
		return wrapErr("note.add_file_change.payload", err)
	}
	arg := sqlitegen.NoteInsertFileChangeParams{
		NoteID: noteID, Seq: seq, BatchID: nullString(frontiers),
		Actor: actor, Targets: targetsStr, Payload: payloadStr, CreatedAt: createdAt,
	}
	return wrapErr("note.add_file_change", sqliteQ(exec).NoteInsertFileChange(ctx, arg))
}

func resolveSuggestionImpl(ctx context.Context, exec db.Executor, id string, status protocol.SuggestionStatus, at int64, by string) error {
	arg := sqlitegen.NoteResolveSuggestionParams{
		Status:     string(status),
		ResolvedAt: sql.NullInt64{Int64: at, Valid: true},
		ResolvedBy: sql.NullString{String: by, Valid: true},
		ID:         id,
	}
	return wrapErr("note.resolve_suggestion", sqliteQ(exec).NoteResolveSuggestion(ctx, arg))
}

func listLinkedNotesImpl(ctx context.Context, exec db.Executor, sourceKind protocol.EntityKind, sourceID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	arg := sqlitegen.NoteListLinkedIDsParams{SourceKind: string(sourceKind), SourceID: sourceID}
	var (
		linkedIDs []string
		err       error
	)
	linkedIDs, err = sqliteQ(exec).NoteListLinkedIDs(ctx, arg)
	if err != nil {
		return nil, wrapErr("note.list_linked.ids", err)
	}
	if len(linkedIDs) == 0 {
		return nil, nil
	}

	out, err := queryChunked(linkedIDs, func(chunk []string) ([]NoteRow, error) {
		rows, err := sqliteQ(exec).NoteListByIDs(ctx, sqlitegen.NoteListByIDsParams{
			Ids: chunk, NoteType: optNoteTypeAny(noteType),
		})
		if err != nil {
			return nil, wrapErr("note.list_linked.notes", err)
		}
		return noteRowsFromSQLite(rows)
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b NoteRow) int {
		return cmp.Or(
			cmp.Compare(a.SortOrder, b.SortOrder),
			cmp.Compare(b.UpdatedAt, a.UpdatedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out, nil
}

func (s *NoteRepo) Get(ctx context.Context, id string) (*NoteRow, error) {
	return getNoteImpl(ctx, s.db.reader(), id)
}

func (s *NoteRepo) AddInTx(ctx context.Context, tx *Tx, params NewNote) error {
	return addNoteImpl(ctx, tx.raw, params)
}

func (s *NoteRepo) Versions(ctx context.Context, noteID string) ([]VersionRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.NoteVersion
		err  error
	)
	rows, err = sqliteQ(exec).NoteListVersions(ctx, noteID)
	if err != nil {
		return nil, wrapErr("note.versions", err)
	}
	out := make([]VersionRow, len(rows))
	for i, r := range rows {
		out[i] = versionRowFromSQLite(r)
	}
	return out, nil
}

func (s *NoteRepo) Version(ctx context.Context, noteID string, version int64) (*VersionRow, error) {
	exec := s.db.reader()
	arg := sqlitegen.NoteGetVersionParams{NoteID: noteID, Version: version}
	var (
		row sqlitegen.NoteVersion
		err error
	)
	row, err = sqliteQ(exec).NoteGetVersion(ctx, arg)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("note.version", err)
	}
	v := versionRowFromSQLite(row)
	return &v, nil
}

func (s *NoteRepo) VersionsByNoteIDs(ctx context.Context, noteIDs []string) (map[string][]VersionRow, error) {
	exec := s.db.reader()
	out := make(map[string][]VersionRow)
	_, err := queryChunked(noteIDs, func(chunk []string) ([]struct{}, error) {
		var (
			rows []sqlitegen.NoteVersion
			err  error
		)
		rows, err = sqliteQ(exec).NoteListVersionsByNoteIDs(ctx, chunk)
		if err != nil {
			return nil, wrapErr("note.versions_by_note_ids", err)
		}
		for _, r := range rows {
			out[r.NoteID] = append(out[r.NoteID], versionRowFromSQLite(r))
		}
		return nil, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *NoteRepo) AddSuggestion(ctx context.Context, sug StoredSuggestion) error {
	changeStr, err := db.EncodeJSON(sug.Wire.Change)
	if err != nil {
		return wrapErr("note.add_suggestion.change", err)
	}
	var startOff, endOff sql.NullInt64
	if sug.Wire.StartOffset != nil {
		startOff = sql.NullInt64{Int64: int64(*sug.Wire.StartOffset), Valid: true}
	}
	if sug.Wire.EndOffset != nil {
		endOff = sql.NullInt64{Int64: int64(*sug.Wire.EndOffset), Valid: true}
	}
	arg := sqlitegen.NoteInsertSuggestionParams{
		ID: sug.Wire.ID, NoteID: sug.Wire.NoteId, Path: sug.Wire.Path, Author: sug.Wire.Author,
		Origin: nullString(sug.Origin), AtRev: sug.Wire.BaseRev, BaseHash: nullString(sug.Wire.BaseHash),
		Change: changeStr, CursorStart: nullString(sug.Wire.CursorStart), CursorEnd: nullString(sug.Wire.CursorEnd),
		StartOffset: startOff, EndOffset: endOff, CreatedAt: sug.Wire.CreatedAt,
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		return wrapErr("note.add_suggestion", sqliteQ(tx.raw).NoteInsertSuggestion(ctx, arg))
	})
}

func (s *NoteRepo) ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, by string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		return resolveSuggestionImpl(ctx, tx.raw, id, status, at, by)
	})
}

func (s *NoteRepo) StoredSuggestion(ctx context.Context, id string) (*StoredSuggestion, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.NoteSuggestion
		err error
	)
	row, err = sqliteQ(exec).NoteGetSuggestion(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("note.stored_suggestion", err)
	}
	item, err := suggestionFromSQLite(row)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *NoteRepo) StoredSuggestions(ctx context.Context, noteID string, limit int) ([]StoredSuggestion, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.NoteSuggestion
		err  error
	)
	rows, err = sqliteQ(exec).NoteListSuggestions(ctx, sqlitegen.NoteListSuggestionsParams{
		NoteID: noteID, Limit: int64(limit),
	})
	if err != nil {
		return nil, wrapErr("note.stored_suggestions", err)
	}
	var out []StoredSuggestion
	for _, r := range rows {
		item, err := suggestionFromSQLite(r)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *NoteRepo) CollabSnapshot(ctx context.Context, noteID string) ([]byte, error) {
	exec := s.db.reader()
	var (
		snap []byte
		err  error
	)
	snap, err = sqliteQ(exec).NoteGetCollabSnapshot(ctx, noteID)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("note.collab_snapshot", err)
	}
	return snap, nil
}

func (s *NoteRepo) UpsertCollabSnapshot(ctx context.Context, noteID string, snapshot []byte, updatedAt int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		return upsertCollabSnapshotImpl(ctx, tx.raw, noteID, snapshot, updatedAt)
	})
}

func (s *NoteRepo) AddFileChangeInTx(ctx context.Context, tx *Tx, noteID string, seq int64, actor string, frontiers *string, paths, deleted []string, createdAt int64) error {
	return addFileChangeImpl(ctx, tx.raw, noteID, seq, actor, frontiers, paths, deleted, createdAt)
}

func (s *NoteRepo) FileChangesAfter(ctx context.Context, noteID string, seq int64, limit int) ([]FileChangeRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.NoteListFileChangesAfterRow
		err  error
	)
	rows, err = sqliteQ(exec).NoteListFileChangesAfter(ctx, sqlitegen.NoteListFileChangesAfterParams{
		NoteID: noteID, Seq: seq, Limit: int64(limit),
	})
	if err != nil {
		return nil, wrapErr("note.file_changes_after", err)
	}
	var out []FileChangeRow
	for _, r := range rows {
		paths, err := db.DecodeJSON[[]string](r.Targets)
		if err != nil {
			return nil, errCustom("corrupt note_change.targets JSON: " + err.Error())
		}
		deleted, err := db.DecodeJSON[[]string](r.Payload)
		if err != nil {
			return nil, errCustom("corrupt note_change.payload JSON: " + err.Error())
		}
		out = append(out, FileChangeRow{
			Seq: r.Seq, Frontiers: optStringPtr(r.BatchID), Actor: r.Actor, Paths: paths, Deleted: deleted,
		})
	}
	return out, nil
}

func (s *NoteRepo) ListInChannel(ctx context.Context, channelID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	return listLinkedNotesImpl(ctx, s.db.reader(), protocol.EntityKindChannel, channelID, noteType)
}

func (s *NoteRepo) ListForIssue(ctx context.Context, issueID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	return listLinkedNotesImpl(ctx, s.db.reader(), protocol.EntityKindIssue, issueID, noteType)
}

func (s *NoteRepo) ListChildren(ctx context.Context, parentID *string, noteType *protocol.NoteType) ([]NoteRow, error) {
	exec := s.db.reader()
	q := sqliteQ(exec)
	var (
		rows []sqlitegen.Note
		err  error
	)
	if parentID != nil {
		rows, err = q.NoteListChildrenByParent(ctx, sqlitegen.NoteListChildrenByParentParams{
			ParentID: sql.NullString{String: *parentID, Valid: true},
			NoteType: optNoteTypeAny(noteType),
		})
	} else {
		rows, err = q.NoteListRootChildren(ctx, optNoteTypeAny(noteType))
	}
	if err != nil {
		return nil, wrapErr("note.list_children", err)
	}
	return noteRowsFromSQLite(rows)
}

func (s *NoteRepo) List(ctx context.Context, noteType *protocol.NoteType, limit int) ([]NoteRow, error) {
	exec := s.db.reader()
	q := sqliteQ(exec)
	var (
		rows []sqlitegen.Note
		err  error
	)
	if limit > 0 {
		rows, err = q.NoteListLimited(ctx, sqlitegen.NoteListLimitedParams{
			NoteType: optNoteTypeAny(noteType), RowLimit: int64(limit),
		})
	} else {
		rows, err = q.NoteList(ctx, optNoteTypeAny(noteType))
	}
	if err != nil {
		return nil, wrapErr("note.list", err)
	}
	return noteRowsFromSQLite(rows)
}

// ListSyntheticStubs returns legacy version=0/seq=0 synthetic body-note stub rows
// (including hidden in_tree=FALSE rows excluded by List).
func (s *NoteRepo) ListSyntheticStubs(ctx context.Context) ([]NoteRow, error) {
	rows, err := s.db.reader().QueryVal(ctx, `
		SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
		       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
		FROM note
		WHERE version = 0 AND seq = 0
		  AND (id LIKE 'issue-%' OR id LIKE 'note_iss_%')
		ORDER BY id ASC`)
	if err != nil {
		return nil, wrapErr("note.list_synthetic_stubs", err)
	}
	defer func() { _ = rows.Close() }()
	var out []NoteRow
	for rows.Next() {
		var r sqlitegen.Note
		if err := rows.Scan(
			&r.ID, &r.Title, &r.NoteType, &r.ParentID, &r.SortOrder, &r.InTree, &r.PreviewJson,
			&r.ByID, &r.ByName, &r.Version, &r.Seq, &r.HumanTouchedPaths, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, wrapErr("note.list_synthetic_stubs.scan", err)
		}
		nr, err := noteRowFromSQLite(r)
		if err != nil {
			return nil, err
		}
		out = append(out, nr)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("note.list_synthetic_stubs.iter", err)
	}
	return out, nil
}

func (s *NoteRepo) SetPreviewInTx(ctx context.Context, tx *Tx, id string, preview *protocol.NotePreview, at int64) error {
	if err := setNotePreviewExec(ctx, tx.raw, id, preview, at); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampNotes)
	return nil
}

// Delete re-parents direct children to root, removes all entity links touching id, and deletes the note.
func (s *NoteRepo) Delete(ctx context.Context, id string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		parentNS := sql.NullString{String: id, Valid: true}
		if err := sqliteQ(tx.raw).NoteReparentChildrenToRoot(ctx, parentNS); err != nil {
			return wrapErr("note.delete.reparent", err)
		}
		if err := deleteForEntityExec(ctx, tx.raw, protocol.EntityKindNote, id); err != nil {
			return err
		}
		if err := sqliteQ(tx.raw).NoteDelete(ctx, id); err != nil {
			return wrapErr("note.delete", err)
		}
		return nil
	})
}

func (s *NoteRepo) PruneExcessNoteChangesBatch(ctx context.Context, keepPerNote, limit int64) (int64, error) {
	if keepPerNote < 0 || limit <= 0 {
		return 0, nil
	}
	var total int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		keys, err := sqliteQ(tx.raw).NoteListExcessChangeKeys(ctx, sqlitegen.NoteListExcessChangeKeysParams{
			KeepPerNote: keepPerNote, BatchLimit: limit,
		})
		if err != nil {
			return wrapErr("note.prune_excess_changes.select", err)
		}
		for _, k := range keys {
			arg := sqlitegen.NoteDeleteChangeByKeyParams{NoteID: k.NoteID, Seq: k.Seq}
			n, err := sqliteQ(tx.raw).NoteDeleteChangeByKey(ctx, arg)
			if err != nil {
				return wrapErr("note.prune_excess_changes.delete", err)
			}
			total += n
		}
		return nil
	})
	return total, err
}

func setNoteParentOrderConn(ctx context.Context, exec db.Executor, id string, parentID *string, sortOrder, at int64) error {
	if parentID != nil {
		pid := *parentID
		if pid == id {
			return errRefused("note cannot be its own parent")
		}
		parentRow, err := getNoteImpl(ctx, exec, pid)
		if err != nil {
			return err
		}
		if parentRow == nil {
			return errRefused("parent note " + pid + " not found")
		}
		visited := map[string]struct{}{pid: {}}
		cursor := parentRow.ParentID
		for cursor != nil {
			anc := *cursor
			if anc == id {
				return errRefused("cannot move note under one of its descendants")
			}
			if _, seen := visited[anc]; seen {
				break
			}
			visited[anc] = struct{}{}
			ancRow, err := getNoteImpl(ctx, exec, anc)
			if err != nil {
				return err
			}
			if ancRow == nil {
				break
			}
			cursor = ancRow.ParentID
		}
	}
	arg := sqlitegen.NoteSetParentOrderParams{
		ParentID: nullString(parentID), SortOrder: sortOrder, UpdatedAt: at, ID: id,
	}
	return wrapErr("note.set_parent_order", sqliteQ(exec).NoteSetParentOrder(ctx, arg))
}

func recordHumanTouchedPathsConn(ctx context.Context, exec db.Executor, noteID string, paths []string) error {
	var added []string
	for _, p := range paths {
		if p != "manifest.json" {
			added = append(added, p)
		}
	}
	if len(added) == 0 {
		return nil
	}
	var (
		existingJSON string
		err          error
	)
	existingJSON, err = sqliteQ(exec).NoteGetHumanTouchedPaths(ctx, noteID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return wrapErr("note.human_touched.select", err)
	}
	existing, err := db.DecodeJSON[[]string](existingJSON)
	if err != nil {
		return errCustom("corrupt note.human_touched_paths JSON: " + err.Error())
	}
	set := make(map[string]struct{}, len(existing)+len(added))
	for _, p := range existing {
		set[p] = struct{}{}
	}
	before := len(set)
	for _, p := range added {
		set[p] = struct{}{}
	}
	if len(set) == before {
		return nil
	}
	updated := mapKeys(set)
	sort.Strings(updated)
	encoded, err := db.EncodeJSON(updated)
	if err != nil {
		return wrapErr("note.human_touched.encode", err)
	}
	arg := sqlitegen.NoteSetHumanTouchedPathsParams{HumanTouchedPaths: encoded, ID: noteID}
	return wrapErr("note.human_touched.update", sqliteQ(exec).NoteSetHumanTouchedPaths(ctx, arg))
}

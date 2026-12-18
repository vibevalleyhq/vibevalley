package store

import (
	"context"
	"database/sql"
	"sort"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// NoteService provides dual-backend persistence for all 5 note tables
// (`note`, `note_version`, `note_change`, `note_suggestion`, `note_collab`).
type NoteService struct {
	db    *Database
	locks *db.KeyLock[string]
}

func newNoteService(d *Database) *NoteService {
	return &NoteService{db: d, locks: db.NewKeyLock[string]()}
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
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *NoteService) Get(ctx context.Context, id string) (*NoteRow, error) {
	return getNoteImpl(ctx, s.db.reader(), id)
}

func (s *NoteService) AddInTx(ctx context.Context, tx *db.Tx, params NewNote) error {
	return addNoteImpl(ctx, tx, params)
}

func (s *NoteService) AddVersionInTx(ctx context.Context, tx *db.Tx, params NewVersion) error {
	return addNoteVersionImpl(ctx, tx, params)
}

func (s *NoteService) Versions(ctx context.Context, noteID string) ([]VersionRow, error) {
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

func (s *NoteService) Version(ctx context.Context, noteID string, version int64) (*VersionRow, error) {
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

func (s *NoteService) VersionsByNoteIDs(ctx context.Context, noteIDs []string) (map[string][]VersionRow, error) {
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

func (s *NoteService) AddSuggestion(ctx context.Context, sug StoredSuggestion) error {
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
	exec := s.db.writer()
	return wrapErr("note.add_suggestion", sqliteQ(exec).NoteInsertSuggestion(ctx, arg))
}

func (s *NoteService) ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, by string) error {
	return resolveSuggestionImpl(ctx, s.db.writer(), id, status, at, by)
}

func (s *NoteService) StoredSuggestion(ctx context.Context, id string) (*StoredSuggestion, error) {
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

func (s *NoteService) StoredSuggestions(ctx context.Context, noteID string, limit int) ([]StoredSuggestion, error) {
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

func (s *NoteService) CollabSnapshot(ctx context.Context, noteID string) ([]byte, error) {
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

func (s *NoteService) ListCollabSnapshots(ctx context.Context, limit int) ([]CollabSnapshotRow, error) {
	if limit < 1 {
		limit = 1
	}
	exec := s.db.reader()
	rows, err := sqliteQ(exec).NoteListCollabSnapshots(ctx, int64(limit))
	if err != nil {
		return nil, wrapErr("note.list_collab_snapshots", err)
	}
	var out []CollabSnapshotRow
	for _, r := range rows {
		out = append(out, CollabSnapshotRow{NoteID: r.NoteID, Snapshot: r.Snapshot, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

func (s *NoteService) UpsertCollabSnapshot(ctx context.Context, noteID string, snapshot []byte, updatedAt int64) error {
	return upsertCollabSnapshotImpl(ctx, s.db.writer(), noteID, snapshot, updatedAt)
}

func (s *NoteService) UpsertCollabSnapshotInTx(ctx context.Context, tx *db.Tx, noteID string, snapshot []byte, updatedAt int64) error {
	return upsertCollabSnapshotImpl(ctx, tx, noteID, snapshot, updatedAt)
}

func (s *NoteService) AddFileChangeInTx(ctx context.Context, tx *db.Tx, noteID string, seq int64, actor string, frontiers *string, paths, deleted []string, createdAt int64) error {
	return addFileChangeImpl(ctx, tx, noteID, seq, actor, frontiers, paths, deleted, createdAt)
}

func (s *NoteService) FileChangesAfter(ctx context.Context, noteID string, seq int64, limit int) ([]FileChangeRow, error) {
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

func (s *NoteService) ListInChannel(ctx context.Context, channelID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	return listLinkedNotesImpl(ctx, s.db.reader(), protocol.EntityKindChannel, channelID, noteType)
}

func (s *NoteService) ListForIssue(ctx context.Context, issueID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	return listLinkedNotesImpl(ctx, s.db.reader(), protocol.EntityKindIssue, issueID, noteType)
}

func (s *NoteService) ListChildren(ctx context.Context, parentID *string, noteType *protocol.NoteType) ([]NoteRow, error) {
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

func (s *NoteService) List(ctx context.Context, noteType *protocol.NoteType, limit int) ([]NoteRow, error) {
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

func (s *NoteService) SetVersionInTx(ctx context.Context, tx *db.Tx, id string, version, at int64) error {
	return setNoteVersionExec(ctx, tx, id, version, at)
}

func (s *NoteService) SetSeqInTx(ctx context.Context, tx *db.Tx, id string, seq, at int64) error {
	return setNoteSeqExec(ctx, tx, id, seq, at)
}

func (s *NoteService) RenameInTx(ctx context.Context, tx *db.Tx, id, title string, at int64) error {
	if err := setNoteTitleExec(ctx, tx, id, title, at); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab)
	return nil
}

func (s *NoteService) SetPreviewInTx(ctx context.Context, tx *db.Tx, id string, preview *protocol.NotePreview, at int64) error {
	if err := setNotePreviewExec(ctx, tx, id, preview, at); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab)
	return nil
}

// Delete re-parents direct children to root, removes all entity links touching id, and deletes the note.
func (s *NoteService) Delete(ctx context.Context, id string) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		parentNS := sql.NullString{String: id, Valid: true}
		if err := sqliteQ(tx).NoteReparentChildrenToRoot(ctx, parentNS); err != nil {
			return struct{}{}, wrapErr("note.delete.reparent", err)
		}
		if err := deleteForEntityExec(ctx, tx, protocol.EntityKindNote, id); err != nil {
			return struct{}{}, err
		}
		if err := sqliteQ(tx).NoteDelete(ctx, id); err != nil {
			return struct{}{}, wrapErr("note.delete", err)
		}
		s.db.markTxDirty(tx, protocol.SliceMaskCollab)
		return struct{}{}, nil
	})
	return err
}

func (s *NoteService) ListAllNoteIDs(ctx context.Context) (map[string]struct{}, error) {
	exec := s.db.reader()
	var (
		ids []string
		err error
	)
	ids, err = sqliteQ(exec).NoteListAllIDs(ctx)
	if err != nil {
		return nil, wrapErr("note.list_all_note_ids", err)
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out, nil
}

func (s *NoteService) PruneExcessNoteChangesBatch(ctx context.Context, keepPerNote, limit int64) (int64, error) {
	if keepPerNote < 0 || limit <= 0 {
		return 0, nil
	}
	deleted, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		var (
			keys []sqlitegen.NoteListExcessChangeKeysRow
			err  error
		)
		keys, err = sqliteQ(tx).NoteListExcessChangeKeys(ctx, sqlitegen.NoteListExcessChangeKeysParams{
			KeepPerNote: keepPerNote, BatchLimit: limit,
		})
		if err != nil {
			return 0, wrapErr("note.prune_excess_changes.select", err)
		}
		var total int64
		for _, k := range keys {
			arg := sqlitegen.NoteDeleteChangeByKeyParams{NoteID: k.NoteID, Seq: k.Seq}
			var (
				n   int64
				err error
			)
			n, err = sqliteQ(tx).NoteDeleteChangeByKey(ctx, arg)
			if err != nil {
				return 0, wrapErr("note.prune_excess_changes.delete", err)
			}
			total += n
		}
		return total, nil
	})
	return deleted, err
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

// NoteCommentRow is one persisted inline comment root or reply row in `note_comment`.
type NoteCommentRow struct {
	ID          string
	NoteID      string
	ParentID    *string
	BlockID     string
	Quote       string
	CursorStart *string
	CursorEnd   *string
	StartOffset uint32
	EndOffset   uint32
	AuthorID    string
	AuthorName  string
	AuthorKind  protocol.ActorRefKind
	Body        string
	Mentions    []protocol.ActorRef
	Status      protocol.NoteCommentStatus
	CreatedAt   int64
	UpdatedAt   int64
	ResolvedAt  *int64
	ResolvedBy  *string
}

func noteCommentRowFromSQLite(r sqlitegen.NoteComment) (NoteCommentRow, error) {
	var mentions []protocol.ActorRef
	if r.MentionsJson != "" && r.MentionsJson != "[]" {
		decoded, err := db.DecodeJSON[[]protocol.ActorRef](r.MentionsJson)
		if err != nil {
			return NoteCommentRow{}, wrapErr("note_comment.mentions", err)
		}
		mentions = decoded
	}
	kind := protocol.ActorRefKind(r.AuthorKind)
	if kind != protocol.ActorRefKindAgent {
		kind = protocol.ActorRefKindUser
	}
	st := protocol.NoteCommentStatus(r.Status)
	if st != protocol.NoteCommentStatusResolved {
		st = protocol.NoteCommentStatusOpen
	}
	start := uint32(0)
	if r.StartOffset > 0 {
		start = uint32(r.StartOffset)
	}
	end := start
	if r.EndOffset > int64(start) {
		end = uint32(r.EndOffset)
	}
	return NoteCommentRow{
		ID:          r.ID,
		NoteID:      r.NoteID,
		ParentID:    optStringPtr(r.ParentID),
		BlockID:     r.BlockID,
		Quote:       r.Quote,
		CursorStart: optStringPtr(r.CursorStart),
		CursorEnd:   optStringPtr(r.CursorEnd),
		StartOffset: start,
		EndOffset:   end,
		AuthorID:    r.AuthorID,
		AuthorName:  r.AuthorName,
		AuthorKind:  kind,
		Body:        r.Body,
		Mentions:    mentions,
		Status:      st,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		ResolvedAt:  optInt64Ptr(r.ResolvedAt),
		ResolvedBy:  optStringPtr(r.ResolvedBy),
	}, nil
}

// AddComment inserts a root inline comment thread or a reply row into `note_comment`.
func (s *NoteService) AddComment(ctx context.Context, row NoteCommentRow) error {
	mentions := row.Mentions
	if mentions == nil {
		mentions = []protocol.ActorRef{}
	}
	mentionsStr, err := db.EncodeJSON(mentions)
	if err != nil {
		return wrapErr("note.comment.encode_mentions", err)
	}
	kind := string(row.AuthorKind)
	if kind == "" {
		kind = string(protocol.ActorRefKindUser)
	}
	st := string(row.Status)
	if st == "" {
		st = string(protocol.NoteCommentStatusOpen)
	}
	var resAt sql.NullInt64
	if row.ResolvedAt != nil {
		resAt = sql.NullInt64{Int64: *row.ResolvedAt, Valid: true}
	}
	arg := sqlitegen.NoteInsertCommentParams{
		ID:           row.ID,
		NoteID:       row.NoteID,
		ParentID:     nullString(row.ParentID),
		BlockID:      row.BlockID,
		Quote:        row.Quote,
		CursorStart:  nullString(row.CursorStart),
		CursorEnd:    nullString(row.CursorEnd),
		StartOffset:  int64(row.StartOffset),
		EndOffset:    int64(row.EndOffset),
		AuthorID:     row.AuthorID,
		AuthorName:   row.AuthorName,
		AuthorKind:   kind,
		Body:         row.Body,
		MentionsJson: mentionsStr,
		Status:       st,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
		ResolvedAt:   resAt,
		ResolvedBy:   nullString(row.ResolvedBy),
	}
	_, _, txErr := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		if err := sqliteQ(tx).NoteInsertComment(ctx, arg); err != nil {
			return struct{}{}, wrapErr("note.comment.insert", err)
		}
		if row.ParentID != nil && *row.ParentID != "" {
			if err := sqliteQ(tx).NoteTouchCommentUpdated(ctx, sqlitegen.NoteTouchCommentUpdatedParams{
				UpdatedAt: row.UpdatedAt,
				ID:        *row.ParentID,
				NoteID:    row.NoteID,
			}); err != nil {
				return struct{}{}, wrapErr("note.comment.touch_parent", err)
			}
		}
		return struct{}{}, nil
	})
	return txErr
}

// GetComment fetches a single comment row by ID.
func (s *NoteService) GetComment(ctx context.Context, id string) (*NoteCommentRow, error) {
	raw, err := sqliteQ(s.db.reader()).NoteGetComment(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("note.comment.get", err)
	}
	out, err := noteCommentRowFromSQLite(raw)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListComments returns all root and reply comment rows for noteID ordered chronologically.
func (s *NoteService) ListComments(ctx context.Context, noteID string, limit int64) ([]NoteCommentRow, error) {
	if limit <= 0 {
		limit = 2000
	}
	rows, err := sqliteQ(s.db.reader()).NoteListComments(ctx, sqlitegen.NoteListCommentsParams{
		NoteID: noteID,
		Limit:  limit,
	})
	if err != nil {
		return nil, wrapErr("note.comment.list", err)
	}
	out := make([]NoteCommentRow, 0, len(rows))
	for _, r := range rows {
		parsed, err := noteCommentRowFromSQLite(r)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}

// SetCommentStatus resolves or reopens an inline comment thread.
func (s *NoteService) SetCommentStatus(ctx context.Context, noteID, commentID string, status protocol.NoteCommentStatus, at int64, resolvedBy *string) error {
	var resAt sql.NullInt64
	var resBy sql.NullString
	if status == protocol.NoteCommentStatusResolved {
		resAt = sql.NullInt64{Int64: at, Valid: true}
		if resolvedBy != nil && *resolvedBy != "" {
			resBy = sql.NullString{String: *resolvedBy, Valid: true}
		}
	}
	return wrapErr("note.comment.set_status", sqliteQ(s.db.writer()).NoteSetCommentStatus(ctx, sqlitegen.NoteSetCommentStatusParams{
		Status:     string(status),
		UpdatedAt:  at,
		ResolvedAt: resAt,
		ResolvedBy: resBy,
		ID:         commentID,
		NoteID:     noteID,
	}))
}

// DeleteCommentThread deletes a root inline comment and all of its replies.
func (s *NoteService) DeleteCommentThread(ctx context.Context, noteID, commentID string) error {
	return wrapErr("note.comment.delete", sqliteQ(s.db.writer()).NoteDeleteCommentThread(ctx, sqlitegen.NoteDeleteCommentThreadParams{
		NoteID:    noteID,
		CommentID: commentID,
	}))
}

// NoteRow is the persistence projection of a `note` row.
type NoteRow struct {
	ID                string
	Title             string
	NoteType          protocol.NoteType
	ParentID          *string
	SortOrder         int64
	InTree            bool
	Preview           *protocol.NotePreview
	ByID              string
	ByName            string
	Version           int64
	Seq               int64
	HumanTouchedPaths []string
	CreatedAt         int64
	UpdatedAt         int64
}

// NewNote is the insert payload for a `note` row.
type NewNote struct {
	ID        string
	Title     string
	NoteType  protocol.NoteType
	ParentID  *string
	SortOrder int64
	InTree    bool
	Preview   *protocol.NotePreview
	ByID      string
	ByName    string
	Version   int64
	CreatedAt int64
}

// VersionRow is the persistence projection of a `note_version` row.
type VersionRow struct {
	Version   int64
	StorageID string
	Size      int64
	Note      string
	ByID      string
	ByName    string
	CreatedAt int64
}

// NewVersion is the insert payload for a `note_version` row.
type NewVersion struct {
	NoteID    string
	Version   int64
	StorageID string
	Size      int64
	Note      string
	ByID      string
	ByName    string
	CreatedAt int64
}

// StoredSuggestion pairs the wire Suggestion with its optional internal origin tag.
type StoredSuggestion struct {
	Wire   protocol.Suggestion
	Origin *string
}

// CollabSnapshotRow represents a row from `note_collab`.
type CollabSnapshotRow struct {
	NoteID    string
	Snapshot  []byte
	UpdatedAt int64
}

// FileChangeRow represents a `files` row from `note_change`.
type FileChangeRow struct {
	Seq       int64
	Frontiers *string
	Actor     string
	Paths     []string
	Deleted   []string
}

// NoteCreateCommit carries all inputs for atomically creating a note, its initial version,
// collab snapshot, file change log, and entity links.
type NoteCreateCommit struct {
	Note        NewNote
	Version     NewVersion
	DocSnapshot []byte
	IssueID     *string
	ChannelID   *string
	Actor       string
	Frontiers   *string
	Paths       []string
	ParsedLinks []protocol.NoteLinkRef
	SyncPreview *protocol.NotePreview
	At          int64
}

// NoteCommitInput carries all inputs for atomically committing a note edit.
type NoteCommitInput struct {
	NoteID             string
	NoteType           protocol.NoteType
	DocSnapshot        []byte
	NewTitle           *string
	NewSeq             int64
	Actor              string
	Frontiers          *string
	WrittenPaths       []string
	DeletedPaths       []string
	RecordHumanTouched bool
	AcceptedSuggestion *AcceptedSuggestionRef
	ParsedLinks        *[]protocol.NoteLinkRef
	Preview            *protocol.NotePreview
	Acceptance         *protocol.AcceptanceProgress
	At                 int64
}

type AcceptedSuggestionRef struct {
	SuggestionID string
	Resolver     string
}

// NoteMetaUpdate carries optional metadata updates for a note, executed under per-note lock + CAS retry.
type NoteMetaUpdate struct {
	NoteID        string
	NewTitle      *string
	InTree        *bool
	TreeOrder     *NoteTreeOrderUpdate
	ExplicitIssue **string // non-nil outer pointer means update; inner nil clears issue link
	At            int64
}

type NoteTreeOrderUpdate struct {
	ParentID  *string
	SortOrder int64
}

func optNoteTypeAny(nt *protocol.NoteType) any {
	if nt == nil {
		return nil
	}
	return string(*nt)
}

func noteRowFromSQLite(r sqlitegen.Note) (NoteRow, error) {
	nt, err := parseEnum("note.note_type", r.NoteType, protocol.ParseNoteType)
	if err != nil {
		return NoteRow{}, err
	}
	var preview *protocol.NotePreview
	if r.PreviewJson.Valid {
		p, err := db.DecodeJSON[protocol.NotePreview](r.PreviewJson.String)
		if err != nil {
			return NoteRow{}, errCustom("corrupt note.preview_json: " + err.Error())
		}
		preview = &p
	}
	touched, err := db.DecodeJSON[[]string](r.HumanTouchedPaths)
	if err != nil {
		return NoteRow{}, errCustom("corrupt note.human_touched_paths JSON: " + err.Error())
	}
	return NoteRow{
		ID: r.ID, Title: r.Title, NoteType: nt, ParentID: optStringPtr(r.ParentID),
		SortOrder: r.SortOrder, InTree: r.InTree, Preview: preview,
		ByID: r.ByID, ByName: r.ByName, Version: r.Version, Seq: r.Seq,
		HumanTouchedPaths: touched, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, nil
}

func noteRowsFromSQLite(rows []sqlitegen.Note) ([]NoteRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]NoteRow, 0, len(rows))
	for _, r := range rows {
		nr, err := noteRowFromSQLite(r)
		if err != nil {
			return nil, err
		}
		out = append(out, nr)
	}
	return out, nil
}

func versionRowFromSQLite(r sqlitegen.NoteVersion) VersionRow {
	return VersionRow{
		Version: r.Version, StorageID: r.StorageID, Size: r.Size, Note: r.Note.String,
		ByID: r.ByID, ByName: r.ByName, CreatedAt: r.CreatedAt,
	}
}

func suggestionFromSQLite(r sqlitegen.NoteSuggestion) (StoredSuggestion, error) {
	change, err := db.DecodeJSON[protocol.SuggestionChange](r.Change)
	if err != nil {
		return StoredSuggestion{}, errCustom("corrupt note_suggestion.change JSON: " + err.Error())
	}
	status, err := parseEnum("note_suggestion.status", r.Status, protocol.ParseSuggestionStatus)
	if err != nil {
		return StoredSuggestion{}, err
	}
	var sOff, eOff *uint32
	if r.StartOffset.Valid && r.StartOffset.Int64 >= 0 {
		u := uint32(r.StartOffset.Int64)
		sOff = &u
	}
	if r.EndOffset.Valid && r.EndOffset.Int64 >= 0 {
		u := uint32(r.EndOffset.Int64)
		eOff = &u
	}
	return StoredSuggestion{
		Wire: protocol.Suggestion{
			ID: r.ID, NoteId: r.NoteID, Path: r.Path, Author: r.Author,
			BaseRev: r.AtRev, BaseHash: optStringPtr(r.BaseHash), Change: change,
			Status: status, CreatedAt: r.CreatedAt, ResolvedAt: optInt64Ptr(r.ResolvedAt),
			ResolvedBy: optStringPtr(r.ResolvedBy), CursorStart: optStringPtr(r.CursorStart),
			CursorEnd: optStringPtr(r.CursorEnd), StartOffset: sOff, EndOffset: eOff,
		},
		Origin: optStringPtr(r.Origin),
	}, nil
}

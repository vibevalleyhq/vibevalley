package storesql

import (
	"context"
	"database/sql"
	"sort"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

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

// LegacyMarkdownSeed holds a pending (NoteID, Payload) seed from `note_change`.
type LegacyMarkdownSeed struct {
	NoteID  string
	Payload string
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

// NoteService provides dual-backend persistence for all 5 note tables
// (`note`, `note_version`, `note_change`, `note_suggestion`, `note_collab`).
type NoteService struct {
	db    *Database
	locks *db.KeyLock[string]
}

func newNoteService(d *Database) *NoteService {
	return &NoteService{
		db:    d,
		locks: db.NewKeyLock[string](),
	}
}

func scanNoteRows(rows *sql.Rows) ([]NoteRow, error) {
	defer rows.Close()
	var out []NoteRow
	for rows.Next() {
		var (
			id, title, noteTypeStr string
			parentID               sql.NullString
			sortOrder              int64
			inTree                 sqlBool
			previewJSON            sql.NullString
			byID, byName           string
			version, seq           int64
			touchedJSON            string
			createdAt, updatedAt   int64
		)
		if err := rows.Scan(
			&id, &title, &noteTypeStr, &parentID, &sortOrder, &inTree, &previewJSON,
			&byID, &byName, &version, &seq, &touchedJSON, &createdAt, &updatedAt,
		); err != nil {
			return nil, wrapErr("note.scan", err)
		}
		nt, err := parseEnum("note.note_type", noteTypeStr, protocol.ParseNoteType)
		if err != nil {
			return nil, err
		}
		var preview *protocol.NotePreview
		if previewJSON.Valid {
			p, err := db.DecodeJSON[protocol.NotePreview](previewJSON.String)
			if err != nil {
				return nil, errCustom("corrupt note.preview_json: " + err.Error())
			}
			preview = &p
		}
		touched, err := db.DecodeJSON[[]string](touchedJSON)
		if err != nil {
			return nil, errCustom("corrupt note.human_touched_paths JSON: " + err.Error())
		}
		out = append(out, NoteRow{
			ID:                id,
			Title:             title,
			NoteType:          nt,
			ParentID:          optStringPtr(parentID),
			SortOrder:         sortOrder,
			InTree:            bool(inTree),
			Preview:           preview,
			ByID:              byID,
			ByName:            byName,
			Version:           version,
			Seq:               seq,
			HumanTouchedPaths: touched,
			CreatedAt:         createdAt,
			UpdatedAt:         updatedAt,
		})
	}
	return out, wrapErr("note.rows", rows.Err())
}

func scanVersionRows(rows *sql.Rows) ([]struct {
	noteID string
	row    VersionRow
}, error) {
	defer rows.Close()
	var out []struct {
		noteID string
		row    VersionRow
	}
	for rows.Next() {
		var (
			noteID   string
			v        VersionRow
			noteText sql.NullString
		)
		if err := rows.Scan(
			&noteID, &v.Version, &v.StorageID, &v.Size, &noteText, &v.ByID, &v.ByName, &v.CreatedAt,
		); err != nil {
			return nil, wrapErr("note_version.scan", err)
		}
		v.Note = noteText.String
		out = append(out, struct {
			noteID string
			row    VersionRow
		}{noteID: noteID, row: v})
	}
	return out, wrapErr("note_version.rows", rows.Err())
}

func scanStoredSuggestions(rows *sql.Rows) ([]StoredSuggestion, error) {
	defer rows.Close()
	var out []StoredSuggestion
	for rows.Next() {
		var (
			id, noteID, path, author string
			origin                   sql.NullString
			atRev                    int64
			baseHash                 sql.NullString
			changeJSON               string
			cursorStart, cursorEnd   sql.NullString
			startOff, endOff         sql.NullInt64
			statusStr                string
			createdAt                int64
			resolvedAt               sql.NullInt64
			resolvedBy               sql.NullString
		)
		if err := rows.Scan(
			&id, &noteID, &path, &author, &origin, &atRev, &baseHash, &changeJSON,
			&cursorStart, &cursorEnd, &startOff, &endOff, &statusStr,
			&createdAt, &resolvedAt, &resolvedBy,
		); err != nil {
			return nil, wrapErr("note_suggestion.scan", err)
		}
		change, err := db.DecodeJSON[protocol.SuggestionChange](changeJSON)
		if err != nil {
			return nil, errCustom("corrupt note_suggestion.change JSON: " + err.Error())
		}
		status, err := parseEnum("note_suggestion.status", statusStr, protocol.ParseSuggestionStatus)
		if err != nil {
			return nil, err
		}
		var sOff, eOff *uint32
		if startOff.Valid && startOff.Int64 >= 0 {
			u := uint32(startOff.Int64)
			sOff = &u
		}
		if endOff.Valid && endOff.Int64 >= 0 {
			u := uint32(endOff.Int64)
			eOff = &u
		}
		out = append(out, StoredSuggestion{
			Wire: protocol.Suggestion{
				ID:          id,
				NoteId:      noteID,
				Path:        path,
				Author:      author,
				BaseRev:     atRev,
				BaseHash:    optStringPtr(baseHash),
				Change:      change,
				Status:      status,
				CreatedAt:   createdAt,
				ResolvedAt:  optInt64Ptr(resolvedAt),
				ResolvedBy:  optStringPtr(resolvedBy),
				CursorStart: optStringPtr(cursorStart),
				CursorEnd:   optStringPtr(cursorEnd),
				StartOffset: sOff,
				EndOffset:   eOff,
			},
			Origin: optStringPtr(origin),
		})
	}
	return out, wrapErr("note_suggestion.rows", rows.Err())
}

func getNoteImpl(ctx context.Context, exec db.Executor, id string) (*NoteRow, error) {
	rows, err := db.From(tblNote).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("note.get", err)
	}
	items, err := scanNoteRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func updateNoteFieldImpl(ctx context.Context, exec db.Executor, id, col string, val db.Val, at int64) error {
	setter := db.NewSetter().Set(col, val).Set("updated_at", db.IntVal(at))
	_, err := db.ExecUpdate(ctx, exec, db.From(tblNote).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("note.update."+col, err)
}

func addNoteImpl(ctx context.Context, exec db.Executor, params NewNote) error {
	previewVal, err := db.OptJSONVal(params.Preview)
	if err != nil {
		return wrapErr("note.add.preview", err)
	}
	touchedVal, err := db.JSONVal([]string{})
	if err != nil {
		return wrapErr("note.add.touched", err)
	}
	setter := db.NewSetter().
		Set("id", db.TextVal(params.ID)).
		Set("title", db.TextVal(params.Title)).
		Set("note_type", db.TextVal(string(params.NoteType))).
		Set("parent_id", db.OptTextVal(params.ParentID)).
		Set("sort_order", db.IntVal(params.SortOrder)).
		Set("in_tree", db.BoolVal(params.InTree)).
		Set("preview_json", previewVal).
		Set("by_id", db.TextVal(params.ByID)).
		Set("by_name", db.TextVal(params.ByName)).
		Set("version", db.IntVal(params.Version)).
		Set("seq", db.IntVal(0)).
		Set("human_touched_paths", touchedVal).
		Set("created_at", db.IntVal(params.CreatedAt)).
		Set("updated_at", db.IntVal(params.CreatedAt))
	_, err = db.ExecInsert(ctx, exec, tblNote, setter)
	return wrapErr("note.add", err)
}

func addNoteVersionImpl(ctx context.Context, exec db.Executor, params NewVersion) error {
	setter := db.NewSetter().
		Set("note_id", db.TextVal(params.NoteID)).
		Set("version", db.IntVal(params.Version)).
		Set("storage_id", db.TextVal(params.StorageID)).
		Set("size", db.IntVal(params.Size)).
		Set("note", db.TextVal(params.Note)).
		Set("by_id", db.TextVal(params.ByID)).
		Set("by_name", db.TextVal(params.ByName)).
		Set("created_at", db.IntVal(params.CreatedAt))
	_, err := db.ExecInsert(ctx, exec, tblNoteVersion, setter)
	return wrapErr("note.add_version", err)
}

func upsertCollabSnapshotImpl(ctx context.Context, exec db.Executor, noteID string, snapshot []byte, updatedAt int64) error {
	setter := db.NewSetter().
		Set("note_id", db.TextVal(noteID)).
		Set("snapshot", db.BytesVal(snapshot)).
		Set("updated_at", db.IntVal(updatedAt))
	spec := db.NewUpsertSpec().UpdateCols("snapshot", "updated_at")
	_, err := db.ExecUpsert(ctx, exec, tblNoteCollab, []string{"note_id"}, setter, spec)
	return wrapErr("note.upsert_collab_snapshot", err)
}

func addFileChangeImpl(ctx context.Context, exec db.Executor, noteID string, seq int64, actor string, frontiers *string, paths, deleted []string, createdAt int64) error {
	if paths == nil {
		paths = []string{}
	}
	if deleted == nil {
		deleted = []string{}
	}
	targetsVal, err := db.JSONVal(paths)
	if err != nil {
		return wrapErr("note.add_file_change.targets", err)
	}
	payloadStr, err := db.EncodeJSON(deleted)
	if err != nil {
		return wrapErr("note.add_file_change.payload", err)
	}
	setter := db.NewSetter().
		Set("note_id", db.TextVal(noteID)).
		Set("seq", db.IntVal(seq)).
		Set("kind", db.TextVal("files")).
		Set("batch_id", db.OptTextVal(frontiers)).
		Set("actor", db.TextVal(actor)).
		Set("targets", targetsVal).
		Set("payload", db.TextVal(payloadStr)).
		Set("created_at", db.IntVal(createdAt))
	_, err = db.ExecInsert(ctx, exec, tblNoteChange, setter)
	return wrapErr("note.add_file_change", err)
}

func resolveSuggestionImpl(ctx context.Context, exec db.Executor, id string, status protocol.SuggestionStatus, at int64, by string) error {
	setter := db.NewSetter().
		Set("status", db.TextVal(string(status))).
		Set("resolved_at", db.IntVal(at)).
		Set("resolved_by", db.TextVal(by))
	_, err := db.ExecUpdate(
		ctx, exec,
		db.From(tblNoteSuggestion).WhereEq("id", db.TextVal(id)).WhereEq("status", db.TextVal(string(protocol.SuggestionStatusOpen))),
		setter,
	)
	return wrapErr("note.resolve_suggestion", err)
}

func listLinkedNotesImpl(ctx context.Context, exec db.Executor, sourceKind protocol.EntityKind, sourceID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	rows, err := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(sourceKind))).
		WhereEq("source_id", db.TextVal(sourceID)).
		WhereEq("target_kind", db.TextVal(string(protocol.EntityKindNote))).
		QueryRows(ctx, exec, "target_id")
	if err != nil {
		return nil, wrapErr("note.list_linked.ids", err)
	}
	var linkedIDs []string
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err != nil {
			rows.Close()
			return nil, wrapErr("note.list_linked.scan", err)
		}
		linkedIDs = append(linkedIDs, tid)
	}
	rows.Close()
	if len(linkedIDs) == 0 {
		return nil, nil
	}

	out, err := queryChunked(linkedIDs, func(chunk []string) ([]NoteRow, error) {
		q := db.From(tblNote).WhereInStrings("id", chunk)
		if noteType != nil {
			q.WhereEq("note_type", db.TextVal(string(*noteType)))
		}
		r, err := q.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("note.list_linked.notes", err)
		}
		return scanNoteRows(r)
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
	rows, err := db.From(tblNoteVersion).WhereEq("note_id", db.TextVal(noteID)).OrderAsc("version").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.versions", err)
	}
	raw, err := scanVersionRows(rows)
	if err != nil {
		return nil, err
	}
	out := make([]VersionRow, len(raw))
	for i, r := range raw {
		out[i] = r.row
	}
	return out, nil
}

func (s *NoteService) Version(ctx context.Context, noteID string, version int64) (*VersionRow, error) {
	rows, err := db.From(tblNoteVersion).
		WhereEq("note_id", db.TextVal(noteID)).
		WhereEq("version", db.IntVal(version)).
		Limit(1).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.version", err)
	}
	raw, err := scanVersionRows(rows)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	v := raw[0].row
	return &v, nil
}

func (s *NoteService) VersionsByNoteIDs(ctx context.Context, noteIDs []string) (map[string][]VersionRow, error) {
	out := make(map[string][]VersionRow)
	raw, err := queryChunked(noteIDs, func(chunk []string) ([]struct {
		noteID string
		row    VersionRow
	}, error) {
		rows, err := db.From(tblNoteVersion).
			WhereInStrings("note_id", chunk).
			OrderAsc("note_id").
			OrderAsc("version").
			QueryRows(ctx, s.db.reader())
		if err != nil {
			return nil, wrapErr("note.versions_by_note_ids", err)
		}
		return scanVersionRows(rows)
	})
	if err != nil {
		return nil, err
	}
	for _, item := range raw {
		out[item.noteID] = append(out[item.noteID], item.row)
	}
	return out, nil
}

func (s *NoteService) AddSuggestion(ctx context.Context, sug StoredSuggestion) error {
	changeVal, err := db.JSONVal(sug.Wire.Change)
	if err != nil {
		return wrapErr("note.add_suggestion.change", err)
	}
	var startOff, endOff *int64
	if sug.Wire.StartOffset != nil {
		v := int64(*sug.Wire.StartOffset)
		startOff = &v
	}
	if sug.Wire.EndOffset != nil {
		v := int64(*sug.Wire.EndOffset)
		endOff = &v
	}
	setter := db.NewSetter().
		Set("id", db.TextVal(sug.Wire.ID)).
		Set("note_id", db.TextVal(sug.Wire.NoteId)).
		Set("path", db.TextVal(sug.Wire.Path)).
		Set("author", db.TextVal(sug.Wire.Author)).
		Set("origin", db.OptTextVal(sug.Origin)).
		Set("at_rev", db.IntVal(sug.Wire.BaseRev)).
		Set("base_hash", db.OptTextVal(sug.Wire.BaseHash)).
		Set("change", changeVal).
		Set("cursor_start", db.OptTextVal(sug.Wire.CursorStart)).
		Set("cursor_end", db.OptTextVal(sug.Wire.CursorEnd)).
		Set("start_offset", db.OptIntVal(startOff)).
		Set("end_offset", db.OptIntVal(endOff)).
		Set("status", db.TextVal(string(protocol.SuggestionStatusOpen))).
		Set("created_at", db.IntVal(sug.Wire.CreatedAt)).
		Set("resolved_at", db.NullVal()).
		Set("resolved_by", db.NullVal())
	_, err = db.ExecInsert(ctx, s.db.writer(), tblNoteSuggestion, setter)
	return wrapErr("note.add_suggestion", err)
}

func (s *NoteService) ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, by string) error {
	return resolveSuggestionImpl(ctx, s.db.writer(), id, status, at, by)
}

func (s *NoteService) StoredSuggestion(ctx context.Context, id string) (*StoredSuggestion, error) {
	rows, err := db.From(tblNoteSuggestion).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.stored_suggestion", err)
	}
	items, err := scanStoredSuggestions(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (s *NoteService) StoredSuggestions(ctx context.Context, noteID string, limit int) ([]StoredSuggestion, error) {
	rows, err := db.From(tblNoteSuggestion).
		WhereEq("note_id", db.TextVal(noteID)).
		OrderAsc("created_at").
		OrderAsc("id").
		Limit(limit).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.stored_suggestions", err)
	}
	return scanStoredSuggestions(rows)
}

func (s *NoteService) CollabSnapshot(ctx context.Context, noteID string) ([]byte, error) {
	rows, err := db.From(tblNoteCollab).WhereEq("note_id", db.TextVal(noteID)).Limit(1).QueryRows(ctx, s.db.reader(), "snapshot")
	if err != nil {
		return nil, wrapErr("note.collab_snapshot", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("note.collab_snapshot.rows", rows.Err())
	}
	var snap []byte
	if err := rows.Scan(&snap); err != nil {
		return nil, wrapErr("note.collab_snapshot.scan", err)
	}
	return snap, nil
}

func (s *NoteService) ListCollabSnapshots(ctx context.Context, limit int) ([]CollabSnapshotRow, error) {
	if limit < 1 {
		limit = 1
	}
	rows, err := db.From(tblNoteCollab).OrderDesc("updated_at").OrderAsc("note_id").Limit(limit).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.list_collab_snapshots", err)
	}
	defer rows.Close()
	var out []CollabSnapshotRow
	for rows.Next() {
		var r CollabSnapshotRow
		if err := rows.Scan(&r.NoteID, &r.Snapshot, &r.UpdatedAt); err != nil {
			return nil, wrapErr("note.list_collab_snapshots.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("note.list_collab_snapshots.rows", rows.Err())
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
	rows, err := db.From(tblNoteChange).
		WhereEq("note_id", db.TextVal(noteID)).
		WhereEq("kind", db.TextVal("files")).
		WhereGt("seq", db.IntVal(seq)).
		OrderAsc("seq").
		Limit(limit).
		QueryRows(ctx, s.db.reader(), "seq", "batch_id", "actor", "targets", "payload")
	if err != nil {
		return nil, wrapErr("note.file_changes_after", err)
	}
	defer rows.Close()
	var out []FileChangeRow
	for rows.Next() {
		var (
			rowSeq      int64
			batchID     sql.NullString
			actor       string
			targetsJSON string
			payloadJSON string
		)
		if err := rows.Scan(&rowSeq, &batchID, &actor, &targetsJSON, &payloadJSON); err != nil {
			return nil, wrapErr("note.file_changes_after.scan", err)
		}
		paths, err := db.DecodeJSON[[]string](targetsJSON)
		if err != nil {
			return nil, errCustom("corrupt note_change.targets JSON: " + err.Error())
		}
		deleted, err := db.DecodeJSON[[]string](payloadJSON)
		if err != nil {
			return nil, errCustom("corrupt note_change.payload JSON: " + err.Error())
		}
		out = append(out, FileChangeRow{
			Seq:       rowSeq,
			Frontiers: optStringPtr(batchID),
			Actor:     actor,
			Paths:     paths,
			Deleted:   deleted,
		})
	}
	return out, wrapErr("note.file_changes_after.rows", rows.Err())
}

func (s *NoteService) ListInChannel(ctx context.Context, channelID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	return listLinkedNotesImpl(ctx, s.db.reader(), protocol.EntityKindChannel, channelID, noteType)
}

func (s *NoteService) ListForIssue(ctx context.Context, issueID string, noteType *protocol.NoteType) ([]NoteRow, error) {
	return listLinkedNotesImpl(ctx, s.db.reader(), protocol.EntityKindIssue, issueID, noteType)
}

func (s *NoteService) ListChildren(ctx context.Context, parentID *string, noteType *protocol.NoteType) ([]NoteRow, error) {
	q := db.From(tblNote)
	if parentID != nil {
		q.WhereEq("parent_id", db.TextVal(*parentID))
	} else {
		q.WhereNull("parent_id").WhereEq("in_tree", db.BoolVal(true))
	}
	if noteType != nil {
		q.WhereEq("note_type", db.TextVal(string(*noteType)))
	}
	rows, err := q.OrderAsc("sort_order").OrderDesc("updated_at").OrderAsc("id").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.list_children", err)
	}
	return scanNoteRows(rows)
}

func (s *NoteService) List(ctx context.Context, noteType *protocol.NoteType, limit int) ([]NoteRow, error) {
	q := db.From(tblNote).WhereEq("in_tree", db.BoolVal(true))
	if noteType != nil {
		q.WhereEq("note_type", db.TextVal(string(*noteType)))
	}
	if limit > 0 {
		q.Limit(limit)
	}
	rows, err := q.OrderAsc("sort_order").OrderDesc("updated_at").OrderAsc("id").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("note.list", err)
	}
	return scanNoteRows(rows)
}

func (s *NoteService) SetVersionInTx(ctx context.Context, tx *db.Tx, id string, version, at int64) error {
	return updateNoteFieldImpl(ctx, tx, id, "version", db.IntVal(version), at)
}

func (s *NoteService) SetSeqInTx(ctx context.Context, tx *db.Tx, id string, seq, at int64) error {
	return updateNoteFieldImpl(ctx, tx, id, "seq", db.IntVal(seq), at)
}

func (s *NoteService) RenameInTx(ctx context.Context, tx *db.Tx, id, title string, at int64) error {
	return updateNoteFieldImpl(ctx, tx, id, "title", db.TextVal(title), at)
}

func (s *NoteService) SetPreviewInTx(ctx context.Context, tx *db.Tx, id string, preview *protocol.NotePreview, at int64) error {
	val, err := db.OptJSONVal(preview)
	if err != nil {
		return wrapErr("note.set_preview.encode", err)
	}
	return updateNoteFieldImpl(ctx, tx, id, "preview_json", val, at)
}

// Delete re-parents direct children to root, removes all entity links touching id, and deletes the note.
func (s *NoteService) Delete(ctx context.Context, id string) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		if _, err := db.ExecUpdate(
			ctx, tx,
			db.From(tblNote).WhereEq("parent_id", db.TextVal(id)),
			db.NewSetter().Set("parent_id", db.NullVal()),
		); err != nil {
			return struct{}{}, wrapErr("note.delete.reparent", err)
		}
		if err := deleteForEntityExec(ctx, tx, protocol.EntityKindNote, id); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, deleteByID(ctx, tx, tblNote, "id", id)
	})
	return err
}

func (s *NoteService) PendingLegacyMarkdownSeeds(ctx context.Context) ([]LegacyMarkdownSeed, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "note_id", "payload" FROM "note_change" WHERE "seq" = 0 AND "kind" = `).
		Bind(db.TextVal("files")).
		SQL(` AND "actor" = `).
		Bind(db.TextVal("migration"))
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("note.pending_legacy_markdown_seeds", err)
	}
	defer rows.Close()
	var out []LegacyMarkdownSeed
	for rows.Next() {
		var seed LegacyMarkdownSeed
		if err := rows.Scan(&seed.NoteID, &seed.Payload); err != nil {
			return nil, wrapErr("note.pending_legacy_markdown_seeds.scan", err)
		}
		out = append(out, seed)
	}
	return out, wrapErr("note.pending_legacy_markdown_seeds.rows", rows.Err())
}

func (s *NoteService) ClearLegacyMarkdownSeedInTx(ctx context.Context, tx *db.Tx, noteID string) error {
	_, err := db.From(tblNoteChange).
		WhereEq("note_id", db.TextVal(noteID)).
		WhereEq("seq", db.IntVal(0)).
		WhereEq("kind", db.TextVal("files")).
		WhereEq("actor", db.TextVal("migration")).
		Delete(ctx, tx)
	return wrapErr("note.clear_legacy_markdown_seed", err)
}

func (s *NoteService) ListAllNoteIDs(ctx context.Context) (map[string]struct{}, error) {
	rows, err := db.From(tblNote).QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("note.list_all_note_ids", err)
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr("note.list_all_note_ids.scan", err)
		}
		out[id] = struct{}{}
	}
	return out, wrapErr("note.list_all_note_ids.rows", rows.Err())
}

func (s *NoteService) PruneExcessNoteChangesBatch(ctx context.Context, keepPerNote, limit int64) (int64, error) {
	if keepPerNote < 0 || limit <= 0 {
		return 0, nil
	}
	deleted, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		rq := db.NewRawQuery(tx.Backend())
		rq.SQL(`SELECT "note_id", "seq" FROM (SELECT "note_id", "seq", ROW_NUMBER() OVER (PARTITION BY "note_id" ORDER BY "seq" DESC) AS rn FROM "note_change") AS ranked WHERE rn > `).
			Bind(db.IntVal(keepPerNote)).SQL(` LIMIT `).Bind(db.IntVal(limit))
		rows, err := rq.QueryRows(ctx, tx)
		if err != nil {
			return 0, wrapErr("note.prune_excess_changes.select", err)
		}
		byNote := make(map[string][]int64)
		for rows.Next() {
			var noteID string
			var seq int64
			if err := rows.Scan(&noteID, &seq); err != nil {
				rows.Close()
				return 0, wrapErr("note.prune_excess_changes.scan", err)
			}
			byNote[noteID] = append(byNote[noteID], seq)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return 0, wrapErr("note.prune_excess_changes.rows", err)
		}
		rows.Close()
		var total int64
		for noteID, seqs := range byNote {
			for start := 0; start < len(seqs); start += defaultInChunkSize {
				end := min(start+defaultInChunkSize, len(seqs))
				n, err := db.From(tblNoteChange).
					WhereEq("note_id", db.TextVal(noteID)).
					WhereInInts("seq", seqs[start:end]).
					Delete(ctx, tx)
				if err != nil {
					return 0, wrapErr("note.prune_excess_changes.delete", err)
				}
				total += n
			}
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
	setter := db.NewSetter().
		Set("parent_id", db.OptTextVal(parentID)).
		Set("sort_order", db.IntVal(sortOrder)).
		Set("updated_at", db.IntVal(at))
	_, err := db.ExecUpdate(ctx, exec, db.From(tblNote).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("note.set_parent_order", err)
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
	rows, err := db.From(tblNote).WhereEq("id", db.TextVal(noteID)).Limit(1).QueryRows(ctx, exec, "human_touched_paths")
	if err != nil {
		return wrapErr("note.human_touched.select", err)
	}
	var existingJSON string
	found := false
	if rows.Next() {
		found = true
		if err := rows.Scan(&existingJSON); err != nil {
			rows.Close()
			return wrapErr("note.human_touched.scan", err)
		}
	}
	rows.Close()
	if !found {
		return nil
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
	val, err := db.JSONVal(updated)
	if err != nil {
		return wrapErr("note.human_touched.encode", err)
	}
	return updateColByID(ctx, exec, tblNote, "id", noteID, "human_touched_paths", val)
}

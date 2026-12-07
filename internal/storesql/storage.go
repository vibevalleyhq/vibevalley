package storesql

import (
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// StorageService provides dual-backend persistence for content-addressed attachments (`attachment`),
// staged media inputs (`media_input`), and job input pins (`media_input_pin`).
type StorageService struct {
	db *Database
}

func newStorageService(d *Database) *StorageService {
	return &StorageService{db: d}
}

// AttachmentAgeRecord holds (ID, Size, CreatedAt) for retention sweeps.
type AttachmentAgeRecord struct {
	ID        string
	Size      int64
	CreatedAt int64
}

type mediaInputRow struct {
	id        string
	metadata  string
	size      int64
	phase     string
	hash      sql.NullString
	createdAt int64
	expiresAt int64
}

func (r mediaInputRow) toProtocol(canDelete bool) (protocol.MediaInput, error) {
	meta, err := db.DecodeJSON[protocol.MediaInputRequest](r.metadata)
	if err != nil {
		return protocol.MediaInput{}, errCustom("corrupt media_input.metadata JSON: " + err.Error())
	}
	phase, err := parseEnum("media_input.phase", r.phase, protocol.ParseMediaInputPhase)
	if err != nil {
		return protocol.MediaInput{}, err
	}
	return protocol.MediaInput{
		Id:        r.id,
		Kind:      meta.Kind,
		Name:      meta.Name,
		Mime:      meta.Mime,
		Size:      meta.Size,
		Phase:     phase,
		Hash:      optStringPtr(r.hash),
		CreatedAt: r.createdAt,
		ExpiresAt: r.expiresAt,
		CanDelete: canDelete,
	}, nil
}

func scanMediaInputRows(rows *sql.Rows) ([]mediaInputRow, error) {
	defer rows.Close()
	var out []mediaInputRow
	for rows.Next() {
		var r mediaInputRow
		if err := rows.Scan(&r.id, &r.metadata, &r.size, &r.phase, &r.hash, &r.createdAt, &r.expiresAt); err != nil {
			return nil, wrapErr("storage.media_input.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("storage.media_input.rows", rows.Err())
}

func findMediaInputImpl(ctx context.Context, exec db.Executor, id string) (*protocol.MediaInput, error) {
	rows, err := db.From(tblMediaInput).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("storage.find_media_input", err)
	}
	raw, err := scanMediaInputRows(rows)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	pinned, err := db.From(tblMediaInputPin).WhereEq("input_id", db.TextVal(id)).Exists(ctx, exec)
	if err != nil {
		return nil, wrapErr("storage.find_media_input.pin", err)
	}
	mi, err := raw[0].toProtocol(!pinned)
	if err != nil {
		return nil, err
	}
	return &mi, nil
}

func listMediaInputsImpl(ctx context.Context, exec db.Executor) ([]protocol.MediaInput, error) {
	rows, err := db.From(tblMediaInput).OrderDesc("created_at").OrderAsc("id").QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("storage.list_media_inputs", err)
	}
	raw, err := scanMediaInputRows(rows)
	if err != nil {
		return nil, err
	}
	pinRows, err := db.From(tblMediaInputPin).Distinct().QueryRows(ctx, exec, "input_id")
	if err != nil {
		return nil, wrapErr("storage.list_media_inputs.pins", err)
	}
	defer pinRows.Close()
	pinned := make(map[string]struct{})
	for pinRows.Next() {
		var pid string
		if err := pinRows.Scan(&pid); err != nil {
			return nil, wrapErr("storage.list_media_inputs.pin_scan", err)
		}
		pinned[pid] = struct{}{}
	}
	if err := pinRows.Err(); err != nil {
		return nil, wrapErr("storage.list_media_inputs.pin_rows", err)
	}
	out := make([]protocol.MediaInput, 0, len(raw))
	for _, r := range raw {
		_, isPinned := pinned[r.id]
		mi, err := r.toProtocol(!isPinned)
		if err != nil {
			return nil, err
		}
		out = append(out, mi)
	}
	return out, nil
}

func mediaInputQuotaImpl(ctx context.Context, exec db.Executor) (MediaInputQuota, error) {
	var bytes, entries int64
	err := exec.QueryRowVal(ctx, `SELECT CAST(COALESCE(SUM("size"), 0) AS BIGINT) AS bytes, COUNT("id") AS entries FROM "media_input"`).Scan(&bytes, &entries)
	if db.IsNotFound(err) {
		return MediaInputQuota{}, nil
	}
	if err != nil {
		return MediaInputQuota{}, wrapErr("storage.media_input_quota", err)
	}
	return MediaInputQuota{Bytes: bytes, Entries: entries}, nil
}

func (s *StorageService) InsertAttachment(ctx context.Context, id, name, contentType string, size, createdAt int64) error {
	setter := db.NewSetter().
		Set("id", db.TextVal(id)).
		Set("name", db.TextVal(name)).
		Set("type", db.TextVal(contentType)).
		Set("size", db.IntVal(size)).
		Set("created_at", db.IntVal(createdAt))
	_, err := db.ExecUpsert(ctx, s.db.writer(), tblAttachment, []string{"id"}, setter, db.NewUpsertSpec())
	return wrapErr("storage.insert_attachment", err)
}

func (s *StorageService) FindAttachment(ctx context.Context, id string) (*protocol.Attachment, error) {
	rows, err := db.From(tblAttachment).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.db.reader(), "id", "name", "type", "size")
	if err != nil {
		return nil, wrapErr("storage.find_attachment", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("storage.find_attachment.rows", rows.Err())
	}
	var a protocol.Attachment
	if err := rows.Scan(&a.Id, &a.Name, &a.Type, &a.Size); err != nil {
		return nil, wrapErr("storage.find_attachment.scan", err)
	}
	return &a, nil
}

func (s *StorageService) FindAttachmentsMap(ctx context.Context, ids []string) (map[string]protocol.Attachment, error) {
	out := make(map[string]protocol.Attachment)
	if len(ids) == 0 {
		return out, nil
	}
	items, err := queryChunked(ids, func(chunk []string) ([]protocol.Attachment, error) {
		rows, err := db.From(tblAttachment).WhereInStrings("id", chunk).QueryRows(ctx, s.db.reader(), "id", "name", "type", "size")
		if err != nil {
			return nil, wrapErr("storage.find_attachments_map", err)
		}
		defer rows.Close()
		var part []protocol.Attachment
		for rows.Next() {
			var a protocol.Attachment
			if err := rows.Scan(&a.Id, &a.Name, &a.Type, &a.Size); err != nil {
				return nil, wrapErr("storage.find_attachments_map.scan", err)
			}
			part = append(part, a)
		}
		return part, wrapErr("storage.find_attachments_map.rows", rows.Err())
	})
	if err != nil {
		return nil, err
	}
	for _, a := range items {
		out[a.Id] = a
	}
	return out, nil
}

func (s *StorageService) FindMediaInput(ctx context.Context, id string) (*protocol.MediaInput, error) {
	return findMediaInputImpl(ctx, s.db.reader(), id)
}

func (s *StorageService) FindMediaInputWrite(ctx context.Context, id string) (*protocol.MediaInput, error) {
	return findMediaInputImpl(ctx, s.db.writer(), id)
}

func (s *StorageService) FindMediaInputInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.MediaInput, error) {
	return findMediaInputImpl(ctx, tx, id)
}

func (s *StorageService) ListMediaInputs(ctx context.Context) ([]protocol.MediaInput, error) {
	return listMediaInputsImpl(ctx, s.db.reader())
}

func (s *StorageService) ListMediaInputsWrite(ctx context.Context) ([]protocol.MediaInput, error) {
	return listMediaInputsImpl(ctx, s.db.writer())
}

// ReserveMediaInput atomically checks quota (entries < maxEntries && bytes + req.Size <= maxBytes)
// and inserts a reserved media_input row. Returns (nil, nil) if quota would be exceeded.
func (s *StorageService) ReserveMediaInput(ctx context.Context, id string, req protocol.MediaInputRequest, createdAt, expiresAt, maxEntries, maxBytes int64) (*protocol.MediaInput, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (*protocol.MediaInput, error) {
		quota, err := mediaInputQuotaImpl(ctx, tx)
		if err != nil {
			return nil, err
		}
		if quota.Entries >= maxEntries || quota.Bytes+req.Size > maxBytes {
			return nil, nil
		}
		metaVal, err := db.JSONVal(req)
		setter := db.NewSetter().
			Set("id", db.TextVal(id)).
			SetErr("metadata", metaVal, err).
			Set("size", db.IntVal(req.Size)).
			Set("phase", db.TextVal(string(protocol.MediaInputPhaseReserved))).
			Set("hash", db.NullVal()).
			Set("created_at", db.IntVal(createdAt)).
			Set("expires_at", db.IntVal(expiresAt))
		if _, err := db.ExecInsert(ctx, tx, tblMediaInput, setter); err != nil {
			return nil, wrapErr("storage.reserve_media_input.insert", err)
		}
		mi, err := findMediaInputImpl(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if mi == nil {
			return nil, errNotFound("media_input " + id + " missing after insert")
		}
		return mi, nil
	})
	return res, err
}

func (s *StorageService) SetMediaInputPhase(ctx context.Context, id string, phase protocol.MediaInputPhase) error {
	return updateColByID(ctx, s.db.writer(), tblMediaInput, "id", id, "phase", db.TextVal(string(phase)))
}

func (s *StorageService) SetMediaInputHash(ctx context.Context, id, hash string) error {
	return updateColByID(ctx, s.db.writer(), tblMediaInput, "id", id, "hash", db.TextVal(hash))
}

func (s *StorageService) MarkMediaInputReady(ctx context.Context, id string, expiresAt int64) error {
	setter := db.NewSetter().
		Set("phase", db.TextVal(string(protocol.MediaInputPhaseReady))).
		Set("expires_at", db.IntVal(expiresAt))
	_, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblMediaInput).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("storage.mark_media_input_ready", err)
}

func (s *StorageService) FailUploadingMediaInputs(ctx context.Context) (int64, error) {
	setter := db.NewSetter().Set("phase", db.TextVal(string(protocol.MediaInputPhaseFailed)))
	n, err := db.ExecUpdate(
		ctx, s.db.writer(),
		db.From(tblMediaInput).WhereEq("phase", db.TextVal(string(protocol.MediaInputPhaseUploading))),
		setter,
	)
	return n, wrapErr("storage.fail_uploading_media_inputs", err)
}

func (s *StorageService) MarkMediaInputDeletingIfUnpinned(ctx context.Context, id string) (bool, error) {
	exec := s.db.writer()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`UPDATE "media_input" SET "phase" = `).
		Bind(db.TextVal(string(protocol.MediaInputPhaseDeleting))).
		SQL(` WHERE "id" = `).
		Bind(db.TextVal(id)).
		SQL(` AND NOT EXISTS (SELECT 1 FROM "media_input_pin" WHERE "media_input_pin"."input_id" = "media_input"."id")`)
	n, err := rq.Exec(ctx, exec)
	return n > 0, wrapErr("storage.mark_media_input_deleting", err)
}

func (s *StorageService) DeleteMediaInput(ctx context.Context, id string) error {
	return deleteByID(ctx, s.db.writer(), tblMediaInput, "id", id)
}

func (s *StorageService) ListSweepableMediaInputIDs(ctx context.Context, nowMs int64) ([]string, error) {
	exec := s.db.writer()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "id" FROM "media_input" WHERE ("expires_at" <= `).
		Bind(db.IntVal(nowMs)).
		SQL(` OR "phase" = `).
		Bind(db.TextVal(string(protocol.MediaInputPhaseDeleting))).
		SQL(`) AND NOT EXISTS (SELECT 1 FROM "media_input_pin" WHERE "media_input_pin"."input_id" = "media_input"."id")`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("storage.list_sweepable_media_input_ids", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr("storage.list_sweepable_media_input_ids.scan", err)
		}
		out = append(out, id)
	}
	return out, wrapErr("storage.list_sweepable_media_input_ids.rows", rows.Err())
}

func (s *StorageService) PinMediaInputInTx(ctx context.Context, tx *db.Tx, inputID, holder string) error {
	setter := db.NewSetter().
		Set("input_id", db.TextVal(inputID)).
		Set("holder", db.TextVal(holder))
	_, err := db.ExecUpsert(ctx, tx, tblMediaInputPin, []string{"input_id", "holder"}, setter, db.NewUpsertSpec())
	return wrapErr("storage.pin_media_input", err)
}

func (s *StorageService) ReleaseMediaInputPins(ctx context.Context, holder string) (int64, error) {
	n, err := db.From(tblMediaInputPin).WhereEq("holder", db.TextVal(holder)).Delete(ctx, s.db.writer())
	return n, wrapErr("storage.release_media_input_pins", err)
}

func (s *StorageService) ListAttachmentsOlderThan(ctx context.Context, beforeMs int64) ([]AttachmentAgeRecord, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "id", "size", "created_at" FROM "attachment" WHERE "created_at" < `).
		Bind(db.IntVal(beforeMs)).
		SQL(` ORDER BY "created_at" ASC, "id" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("storage.list_attachments_older_than", err)
	}
	defer rows.Close()
	var out []AttachmentAgeRecord
	for rows.Next() {
		var r AttachmentAgeRecord
		if err := rows.Scan(&r.ID, &r.Size, &r.CreatedAt); err != nil {
			return nil, wrapErr("storage.list_attachments_older_than.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("storage.list_attachments_older_than.rows", rows.Err())
}

func (s *StorageService) ListAllAttachmentIDs(ctx context.Context) (map[string]struct{}, error) {
	rows, err := db.From(tblAttachment).QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("storage.list_all_attachment_ids", err)
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr("storage.list_all_attachment_ids.scan", err)
		}
		out[id] = struct{}{}
	}
	return out, wrapErr("storage.list_all_attachment_ids.rows", rows.Err())
}

// ListReferencedAttachmentIDs computes the set of attachment IDs / hashes referenced across
// media_input, active media_library_item, issue, issue_comment, media_job, and non-deleted channel_message rows.
func (s *StorageService) ListReferencedAttachmentIDs(ctx context.Context) (map[string]struct{}, error) {
	exec := s.db.reader()
	referenced := make(map[string]struct{})

	rows, err := db.From(tblMediaInput).WhereNotNull("hash").QueryRows(ctx, exec, "hash")
	if err != nil {
		return nil, wrapErr("storage.list_referenced.media_input", err)
	}
	for rows.Next() {
		var h sql.NullString
		if err := rows.Scan(&h); err != nil {
			rows.Close()
			return nil, wrapErr("storage.list_referenced.media_input.scan", err)
		}
		if h.Valid {
			referenced[h.String] = struct{}{}
		}
	}
	rows.Close()

	rows, err = db.From(tblMediaLibraryItem).WhereNull("removed_at").QueryRows(ctx, exec, "attachment_id")
	if err != nil {
		return nil, wrapErr("storage.list_referenced.library", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, wrapErr("storage.list_referenced.library.scan", err)
		}
		referenced[id] = struct{}{}
	}
	rows.Close()

	allIDsMap, err := s.ListAllAttachmentIDs(ctx)
	if err != nil {
		return nil, err
	}
	unreferenced := make([]string, 0, len(allIDsMap))
	for id := range allIDsMap {
		if _, ok := referenced[id]; !ok {
			unreferenced = append(unreferenced, id)
		}
	}
	if len(unreferenced) == 0 {
		return referenced, nil
	}

	retainUnreferenced := func(fields ...string) {
		n := 0
		for _, id := range unreferenced {
			found := false
			for _, f := range fields {
				if f != "" && strings.Contains(f, id) {
					found = true
					break
				}
			}
			if found {
				referenced[id] = struct{}{}
			} else {
				unreferenced[n] = id
				n++
			}
		}
		unreferenced = unreferenced[:n]
	}

	scanRefs := func(query string, cols int) error {
		if len(unreferenced) == 0 {
			return nil
		}
		r, err := exec.QueryVal(ctx, query)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			if cols == 3 {
				var a string
				var b, c sql.NullString
				if err := r.Scan(&a, &b, &c); err != nil {
					return err
				}
				retainUnreferenced(a, b.String, c.String)
			} else if cols == 2 {
				var a, b sql.NullString
				if err := r.Scan(&a, &b); err != nil {
					return err
				}
				retainUnreferenced(a.String, b.String)
			} else {
				var a sql.NullString
				if err := r.Scan(&a); err != nil {
					return err
				}
				retainUnreferenced(a.String)
			}
			if len(unreferenced) == 0 {
				break
			}
		}
		return r.Err()
	}

	if err := scanRefs(`SELECT "attachments", "answer", "delivery_evidence" FROM "issue"`, 3); err != nil {
		return nil, wrapErr("storage.list_referenced.issue", err)
	}
	if err := scanRefs(`SELECT "attachments", "body" FROM "issue_comment"`, 2); err != nil {
		return nil, wrapErr("storage.list_referenced.issue_comment", err)
	}
	if err := scanRefs(`SELECT "data" FROM "media_job"`, 1); err != nil {
		return nil, wrapErr("storage.list_referenced.media_job", err)
	}
	if err := scanRefs(`SELECT "meta", "body" FROM "channel_message" WHERE "deleted_at" IS NULL`, 2); err != nil {
		return nil, wrapErr("storage.list_referenced.channel_message", err)
	}
	return referenced, nil
}

func (s *StorageService) DeleteAttachmentsBatch(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		return deleteByIDsChunked(ctx, tx, tblAttachment, "id", ids)
	})
	return res, err
}

package store

import (
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// StorageRepo provides dual-backend persistence for content-addressed attachments (`attachment`),
// staged media inputs (`media_input`), and job input pins (`media_input_pin`).
type StorageRepo struct {
	db *Database
}

func newStorageRepo(d *Database) *StorageRepo {
	return &StorageRepo{db: d}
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

func mediaInputRowFromSQLite(r sqlitegen.MediaInput) mediaInputRow {
	return mediaInputRow{
		id:        r.ID,
		metadata:  r.Metadata,
		size:      r.Size,
		phase:     r.Phase,
		hash:      r.Hash,
		createdAt: r.CreatedAt,
		expiresAt: r.ExpiresAt,
	}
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

func findMediaInputImpl(ctx context.Context, exec db.Executor, id string) (*protocol.MediaInput, error) {
	var (
		row mediaInputRow
		err error
	)
	r, e := sqliteQ(exec).StorageFindMediaInput(ctx, id)
	err = e
	if err == nil {
		row = mediaInputRowFromSQLite(r)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("storage.find_media_input", err)
	}
	_, err = sqliteQ(exec).StorageMediaInputPinExists(ctx, id)
	pinned := true
	if db.IsNotFound(err) {
		pinned = false
		err = nil
	}
	if err != nil {
		return nil, wrapErr("storage.find_media_input.pin", err)
	}
	mi, err := row.toProtocol(!pinned)
	if err != nil {
		return nil, err
	}
	return &mi, nil
}

func listMediaInputsImpl(ctx context.Context, exec db.Executor) ([]protocol.MediaInput, error) {
	var (
		raw    []mediaInputRow
		pinIDs []string
		err    error
	)
	rows, e := sqliteQ(exec).StorageListMediaInputs(ctx)
	if e != nil {
		return nil, wrapErr("storage.list_media_inputs", e)
	}
	raw = make([]mediaInputRow, len(rows))
	for i, r := range rows {
		raw[i] = mediaInputRowFromSQLite(r)
	}
	pinIDs, err = sqliteQ(exec).StorageListPinnedMediaInputIDs(ctx)
	if err != nil {
		return nil, wrapErr("storage.list_media_inputs.pins", err)
	}
	pinned := make(map[string]struct{}, len(pinIDs))
	for _, pid := range pinIDs {
		pinned[pid] = struct{}{}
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
	q, err := sqliteQ(exec).StorageMediaInputQuota(ctx)
	if db.IsNotFound(err) {
		return MediaInputQuota{}, nil
	}
	if err != nil {
		return MediaInputQuota{}, wrapErr("storage.media_input_quota", err)
	}
	return MediaInputQuota{Bytes: q.Bytes, Entries: q.Entries}, nil
}

func (s *StorageRepo) InsertAttachment(ctx context.Context, id, name, contentType string, size, createdAt int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).StorageInsertAttachment(ctx, sqlitegen.StorageInsertAttachmentParams{
			ID:        id,
			Name:      name,
			Type:      contentType,
			Size:      size,
			CreatedAt: createdAt,
		})
		return wrapErr("storage.insert_attachment", err)
	})
}

func (s *StorageRepo) FindAttachment(ctx context.Context, id string) (*protocol.Attachment, error) {
	exec := s.db.reader()
	r, err := sqliteQ(exec).StorageFindAttachment(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("storage.find_attachment", err)
	}
	return &protocol.Attachment{Id: r.ID, Name: r.Name, Type: r.Type, Size: r.Size}, nil
}

func (s *StorageRepo) FindAttachmentsMap(ctx context.Context, ids []string) (map[string]protocol.Attachment, error) {
	out := make(map[string]protocol.Attachment)
	if len(ids) == 0 {
		return out, nil
	}
	exec := s.db.reader()
	items, err := queryChunked(ids, func(chunk []string) ([]protocol.Attachment, error) {
		rows, err := sqliteQ(exec).StorageFindAttachmentsByIDs(ctx, chunk)
		if err != nil {
			return nil, wrapErr("storage.find_attachments_map", err)
		}
		part := make([]protocol.Attachment, len(rows))
		for i, r := range rows {
			part[i] = protocol.Attachment{Id: r.ID, Name: r.Name, Type: r.Type, Size: r.Size}
		}
		return part, nil
	})
	if err != nil {
		return nil, err
	}
	for _, a := range items {
		out[a.Id] = a
	}
	return out, nil
}

func (s *StorageRepo) FindMediaInput(ctx context.Context, id string) (*protocol.MediaInput, error) {
	return findMediaInputImpl(ctx, s.db.reader(), id)
}

func (s *StorageRepo) FindMediaInputWrite(ctx context.Context, id string) (*protocol.MediaInput, error) {
	return findMediaInputImpl(ctx, s.db.Pool().Writer(), id)
}

func (s *StorageRepo) FindMediaInputInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.MediaInput, error) {
	return findMediaInputImpl(ctx, tx, id)
}

func (s *StorageRepo) ListMediaInputs(ctx context.Context) ([]protocol.MediaInput, error) {
	return listMediaInputsImpl(ctx, s.db.reader())
}

func (s *StorageRepo) ListMediaInputsWrite(ctx context.Context) ([]protocol.MediaInput, error) {
	return listMediaInputsImpl(ctx, s.db.Pool().Writer())
}

// ReserveMediaInput atomically checks quota (entries < maxEntries && bytes + req.Size <= maxBytes)
// and inserts a reserved media_input row. Returns (nil, nil) if quota would be exceeded.
func (s *StorageRepo) ReserveMediaInput(ctx context.Context, id string, req protocol.MediaInputRequest, createdAt, expiresAt, maxEntries, maxBytes int64) (*protocol.MediaInput, error) {
	var res *protocol.MediaInput
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		quota, err := mediaInputQuotaImpl(ctx, tx)
		if err != nil {
			return err
		}
		if quota.Entries >= maxEntries || quota.Bytes+req.Size > maxBytes {
			return nil
		}
		metaJSON, err := db.EncodeJSON(req)
		if err != nil {
			return wrapErr("storage.reserve_media_input.insert", err)
		}
		if err := sqliteQ(tx).StorageInsertMediaInput(ctx, sqlitegen.StorageInsertMediaInputParams{
			ID:        id,
			Metadata:  metaJSON,
			Size:      req.Size,
			Phase:     string(protocol.MediaInputPhaseReserved),
			CreatedAt: createdAt,
			ExpiresAt: expiresAt,
		}); err != nil {
			return wrapErr("storage.reserve_media_input.insert", err)
		}
		mi, err := findMediaInputImpl(ctx, tx, id)
		if err != nil {
			return err
		}
		if mi == nil {
			return errNotFound("media_input " + id + " missing after insert")
		}
		res = mi
		return nil
	})
	return res, err
}

func (s *StorageRepo) SetMediaInputPhase(ctx context.Context, id string, phase protocol.MediaInputPhase) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).StorageSetMediaInputPhase(ctx, sqlitegen.StorageSetMediaInputPhaseParams{
			Phase: string(phase),
			ID:    id,
		})
		return wrapErr("update media_input.phase", err)
	})
}

func (s *StorageRepo) SetMediaInputHash(ctx context.Context, id, hash string) error {
	ns := sql.NullString{String: hash, Valid: true}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).StorageSetMediaInputHash(ctx, sqlitegen.StorageSetMediaInputHashParams{
			Hash: ns,
			ID:   id,
		})
		return wrapErr("update media_input.hash", err)
	})
}

func (s *StorageRepo) MarkMediaInputReady(ctx context.Context, id string, expiresAt int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).StorageMarkMediaInputReady(ctx, sqlitegen.StorageMarkMediaInputReadyParams{
			ExpiresAt: expiresAt,
			ID:        id,
		})
		return wrapErr("storage.mark_media_input_ready", err)
	})
}

func (s *StorageRepo) FailUploadingMediaInputs(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).StorageFailUploadingMediaInputs(ctx)
		if err != nil {
			return wrapErr("storage.fail_uploading_media_inputs", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *StorageRepo) MarkMediaInputDeletingIfUnpinned(ctx context.Context, id string) (bool, error) {
	var marked bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).StorageMarkMediaInputDeletingIfUnpinned(ctx, id)
		if err != nil {
			return wrapErr("storage.mark_media_input_deleting", err)
		}
		marked = n > 0
		return nil
	})
	return marked, err
}

func (s *StorageRepo) DeleteMediaInput(ctx context.Context, id string) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("delete media_input", sqliteQ(tx).StorageDeleteMediaInput(ctx, id))
	})
}

func (s *StorageRepo) ListSweepableMediaInputIDs(ctx context.Context, nowMs int64) ([]string, error) {
	ids, err := sqliteQ(s.db.Pool().Writer()).StorageListSweepableMediaInputIDs(ctx, nowMs)
	return ids, wrapErr("storage.list_sweepable_media_input_ids", err)
}

func (s *StorageRepo) PinMediaInput(ctx context.Context, inputID, holder string) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return s.PinMediaInputInTx(ctx, tx, inputID, holder)
	})
}

func (s *StorageRepo) PinMediaInputInTx(ctx context.Context, tx *db.Tx, inputID, holder string) error {
	err := sqliteQ(tx).StoragePinMediaInput(ctx, sqlitegen.StoragePinMediaInputParams{
		InputID: inputID,
		Holder:  holder,
	})
	return wrapErr("storage.pin_media_input", err)
}

func (s *StorageRepo) ReleaseMediaInputPins(ctx context.Context, holder string) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).StorageReleaseMediaInputPins(ctx, holder)
		if err != nil {
			return wrapErr("storage.release_media_input_pins", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *StorageRepo) ListAttachmentsOlderThan(ctx context.Context, beforeMs int64) ([]AttachmentAgeRecord, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).StorageListAttachmentsOlderThan(ctx, beforeMs)
	if err != nil {
		return nil, wrapErr("storage.list_attachments_older_than", err)
	}
	out := make([]AttachmentAgeRecord, len(rows))
	for i, r := range rows {
		out[i] = AttachmentAgeRecord{ID: r.ID, Size: r.Size, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

func (s *StorageRepo) ListAllAttachmentIDs(ctx context.Context) (map[string]struct{}, error) {
	exec := s.db.reader()
	var (
		ids []string
		err error
	)
	ids, err = sqliteQ(exec).StorageListAllAttachmentIDs(ctx)
	if err != nil {
		return nil, wrapErr("storage.list_all_attachment_ids", err)
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out, nil
}

// ListReferencedAttachmentIDs computes the set of attachment IDs / hashes referenced across
// media_input, active media_library_item, issue, issue_comment, media_job, and non-deleted channel_message rows.
func (s *StorageRepo) ListReferencedAttachmentIDs(ctx context.Context) (map[string]struct{}, error) {
	exec := s.db.reader()
	referenced := make(map[string]struct{})

	var (
		hashes []sql.NullString
		libIDs []string
		err    error
	)
	hashes, err = sqliteQ(exec).StorageListMediaInputHashes(ctx)
	if err != nil {
		return nil, wrapErr("storage.list_referenced.media_input", err)
	}
	for _, h := range hashes {
		if h.Valid {
			referenced[h.String] = struct{}{}
		}
	}

	libIDs, err = sqliteQ(exec).StorageListActiveLibraryAttachmentIDs(ctx)
	if err != nil {
		return nil, wrapErr("storage.list_referenced.library", err)
	}
	for _, id := range libIDs {
		referenced[id] = struct{}{}
	}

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

	if len(unreferenced) > 0 {
		rows, err := sqliteQ(exec).StorageListIssueAttachmentRefs(ctx)
		if err != nil {
			return nil, wrapErr("storage.list_referenced.issue", err)
		}
		for _, r := range rows {
			retainUnreferenced(r.Attachments, r.Answer.String, r.DeliveryEvidence.String)
			if len(unreferenced) == 0 {
				break
			}
		}
	}

	if len(unreferenced) > 0 {
		rows, err := sqliteQ(exec).StorageListIssueCommentAttachmentRefs(ctx)
		if err != nil {
			return nil, wrapErr("storage.list_referenced.issue_comment", err)
		}
		for _, r := range rows {
			retainUnreferenced(r.Attachments, r.Body)
			if len(unreferenced) == 0 {
				break
			}
		}
	}

	if len(unreferenced) > 0 {
		var rows []string
		rows, err = sqliteQ(exec).StorageListMediaJobAttachmentRefs(ctx)
		if err != nil {
			return nil, wrapErr("storage.list_referenced.media_job", err)
		}
		for _, data := range rows {
			retainUnreferenced(data)
			if len(unreferenced) == 0 {
				break
			}
		}
	}

	if len(unreferenced) > 0 {
		rows, err := sqliteQ(exec).StorageListChannelMessageAttachmentRefs(ctx)
		if err != nil {
			return nil, wrapErr("storage.list_referenced.channel_message", err)
		}
		for _, r := range rows {
			retainUnreferenced(r.Meta.String, r.Body)
			if len(unreferenced) == 0 {
				break
			}
		}
	}

	return referenced, nil
}

func (s *StorageRepo) DeleteAttachmentsBatch(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var total int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		for start := 0; start < len(ids); start += defaultInChunkSize {
			end := min(start+defaultInChunkSize, len(ids))
			// Once the bytes expire, an old import path must not follow a future upload
			// of identical bytes. Generated rows still prevent jobs from being recorded twice.
			if err := sqliteQ(tx).StorageDeleteRemovedLibraryImports(ctx, ids[start:end]); err != nil {
				return wrapErr("storage.delete_removed_library_imports", err)
			}
			n, err := sqliteQ(tx).StorageDeleteAttachmentsByIDs(ctx, ids[start:end])
			if err != nil {
				return wrapErr("delete chunked attachment", err)
			}
			total += n
		}
		return nil
	})
	return total, err
}

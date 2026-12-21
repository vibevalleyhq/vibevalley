package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// ErrMediaCapacityExceeded indicates the active media job admission cap has been reached.
var ErrMediaCapacityExceeded = errors.New("media job capacity exceeded")

// MediaRepo provides dual-backend persistence for media library items (`media_library_item`)
// and asynchronous media generation jobs (`media_job`).
type MediaRepo struct {
	db *Database
}

func newMediaRepo(d *Database) *MediaRepo {
	return &MediaRepo{db: d}
}

func libraryItemFromFields(attID, originJSON string, addedAt, lastAt int64, name, contentType string, size int64) (protocol.LibraryItem, error) {
	origin, err := db.DecodeJSON[protocol.LibraryOrigin](originJSON)
	if err != nil {
		return protocol.LibraryItem{}, errCustom("corrupt media_library_item.origin JSON: " + err.Error())
	}
	return protocol.LibraryItem{
		Attachment: protocol.Attachment{
			Id:   attID,
			Name: name,
			Type: contentType,
			Size: size,
		},
		Origin:  origin,
		AddedAt: addedAt,
		LastAt:  lastAt,
	}, nil
}

func mediaJobFromSQLite(r sqlitegen.MediaJob) protocol.MediaJobRow {
	return protocol.MediaJobRow{
		Id:        r.ID,
		Kind:      r.Kind,
		Phase:     r.Phase,
		Data:      r.Data,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func mediaBoolToInt64(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func findMediaJobImpl(ctx context.Context, exec db.Executor, id string) (*protocol.MediaJobRow, error) {
	r, err := sqliteQ(exec).MediaFindJob(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("media.find_job", err)
	}
	row := mediaJobFromSQLite(r)
	return &row, nil
}

func saveMediaJobImpl(ctx context.Context, exec db.Executor, row protocol.MediaJobRow) error {
	err := sqliteQ(exec).MediaSaveJob(ctx, sqlitegen.MediaSaveJobParams{
		ID:        row.Id,
		Kind:      row.Kind,
		Phase:     row.Phase,
		Data:      row.Data,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	})
	return wrapErr("media.save_job", err)
}

func (s *MediaRepo) FindLibraryItem(ctx context.Context, attachmentID string) (*protocol.LibraryItem, error) {
	exec := s.db.reader()
	r, err := sqliteQ(exec).MediaFindLibraryItem(ctx, attachmentID)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("media.find_library_item", err)
	}
	item, err := libraryItemFromFields(r.AttachmentID, r.Origin, r.AddedAt, r.LastAt, r.Name, r.Type, r.Size)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

var mediaDirtyStamps = []protocol.DomainStampKind{protocol.StampMedia}

// KeepLibraryItem advances last_at. Adding an existing attachment back to the
// library restores its original provenance, including job and channel references.
func (s *MediaRepo) KeepLibraryItem(ctx context.Context, attachmentID string, origin protocol.LibraryOrigin, at int64) error {
	originJSON, err := db.EncodeJSON(origin)
	if err != nil {
		return wrapErr("media.keep_library_item", err)
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskOps, mediaDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("media.keep_library_item", sqliteQ(tx).MediaKeepLibraryItem(ctx, sqlitegen.MediaKeepLibraryItemParams{
			AttachmentID: attachmentID,
			Kind:         string(origin.Kind),
			Origin:       originJSON,
			AddedAt:      at,
			LastAt:       at,
		}))
	})
}

// RecordGeneratedLibraryItem records a media job's output attachment once per (attachment_id, source_job_id).
func (s *MediaRepo) RecordGeneratedLibraryItem(ctx context.Context, attachmentID, sourceJobID string, origin protocol.LibraryOrigin, at int64) error {
	originJSON, err := db.EncodeJSON(origin)
	if err != nil {
		return wrapErr("media.record_generated_library_item", err)
	}
	srcJob := sql.NullString{String: sourceJobID, Valid: true}
	return s.db.WriteTx(ctx, protocol.SliceMaskOps, mediaDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("media.record_generated_library_item", sqliteQ(tx).MediaRecordGeneratedLibraryItem(ctx, sqlitegen.MediaRecordGeneratedLibraryItemParams{
			AttachmentID: attachmentID,
			Kind:         string(origin.Kind),
			Origin:       originJSON,
			AddedAt:      at,
			LastAt:       at,
			SourceJobID:  srcJob,
		}))
	})
}

func (s *MediaRepo) ListLibraryItems(ctx context.Context, req protocol.LibraryListRequest, limit int64) ([]protocol.LibraryItem, error) {
	exec := s.db.reader()
	text := ""
	if req.Text != nil {
		text = strings.ToLower(strings.TrimSpace(*req.Text))
	}
	filterOrigin := false
	originStr := ""
	if req.Origin != nil {
		filterOrigin = true
		originStr = string(*req.Origin)
	}
	filterType := false
	fileType := ""
	fileTypePrefix := ""
	if req.Type != nil {
		switch *req.Type {
		case protocol.LibraryFileKindOther, protocol.LibraryFileKindImage, protocol.LibraryFileKindAudio, protocol.LibraryFileKindVideo:
			filterType = true
			fileType = string(*req.Type)
			fileTypePrefix = fileType + "/%"
		}
	}
	sortOrder := protocol.LibrarySortRecent
	if req.Sort != nil {
		sortOrder = *req.Sort
	}

	if text != "" {
		if phrase, useFTS := fts5TrigramPhrase(text); useFTS {
			var (
				rows []sqlitegen.MediaListLibraryItemsFTSRecentRow
				err  error
			)
			ftsArg := sqlitegen.MediaListLibraryItemsFTSRecentParams{
				FilterOrigin:   mediaBoolToInt64(filterOrigin),
				Origin:         originStr,
				FilterType:     mediaBoolToInt64(filterType),
				FileType:       fileType,
				FileTypePrefix: fileTypePrefix,
				FtsQuery:       sql.NullString{String: phrase, Valid: true},
				LimitN:         limit,
			}
			switch sortOrder {
			case protocol.LibrarySortName:
				r, qErr := sqliteQ(exec).MediaListLibraryItemsFTSByName(ctx, sqlitegen.MediaListLibraryItemsFTSByNameParams(ftsArg))
				err = qErr
				rows = make([]sqlitegen.MediaListLibraryItemsFTSRecentRow, len(r))
				for i, row := range r {
					rows[i] = sqlitegen.MediaListLibraryItemsFTSRecentRow(row)
				}
			case protocol.LibrarySortSize:
				r, qErr := sqliteQ(exec).MediaListLibraryItemsFTSBySize(ctx, sqlitegen.MediaListLibraryItemsFTSBySizeParams(ftsArg))
				err = qErr
				rows = make([]sqlitegen.MediaListLibraryItemsFTSRecentRow, len(r))
				for i, row := range r {
					rows[i] = sqlitegen.MediaListLibraryItemsFTSRecentRow(row)
				}
			default:
				rows, err = sqliteQ(exec).MediaListLibraryItemsFTSRecent(ctx, ftsArg)
			}
			if err != nil {
				return nil, wrapErr("media.list_library_items", err)
			}
			var out []protocol.LibraryItem
			for _, r := range rows {
				item, err := libraryItemFromFields(r.AttachmentID, r.Origin, r.AddedAt, r.LastAt, r.Name, r.Type, r.Size)
				if err != nil {
					return nil, err
				}
				out = append(out, item)
			}
			return out, nil
		}
	}

	var (
		rows []sqlitegen.MediaListLibraryItemsRecentRow
		err  error
	)
	listArg := sqlitegen.MediaListLibraryItemsRecentParams{
		FilterOrigin:   mediaBoolToInt64(filterOrigin),
		Origin:         originStr,
		FilterType:     mediaBoolToInt64(filterType),
		FileType:       fileType,
		FileTypePrefix: fileTypePrefix,
		FilterText:     mediaBoolToInt64(text != ""),
		TextPattern:    text,
		LimitN:         limit,
	}
	switch sortOrder {
	case protocol.LibrarySortName:
		r, qErr := sqliteQ(exec).MediaListLibraryItemsByName(ctx, sqlitegen.MediaListLibraryItemsByNameParams(listArg))
		err = qErr
		rows = make([]sqlitegen.MediaListLibraryItemsRecentRow, len(r))
		for i, row := range r {
			rows[i] = sqlitegen.MediaListLibraryItemsRecentRow(row)
		}
	case protocol.LibrarySortSize:
		r, qErr := sqliteQ(exec).MediaListLibraryItemsBySize(ctx, sqlitegen.MediaListLibraryItemsBySizeParams(listArg))
		err = qErr
		rows = make([]sqlitegen.MediaListLibraryItemsRecentRow, len(r))
		for i, row := range r {
			rows[i] = sqlitegen.MediaListLibraryItemsRecentRow(row)
		}
	default:
		rows, err = sqliteQ(exec).MediaListLibraryItemsRecent(ctx, listArg)
	}
	if err != nil {
		return nil, wrapErr("media.list_library_items", err)
	}
	var out []protocol.LibraryItem
	for _, r := range rows {
		item, err := libraryItemFromFields(r.AttachmentID, r.Origin, r.AddedAt, r.LastAt, r.Name, r.Type, r.Size)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// RemoveLibraryItem hides the item without discarding the origin needed by undo.
// Removed entries do not count as references during attachment garbage collection.
func (s *MediaRepo) RemoveLibraryItem(ctx context.Context, attachmentID string, at int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskOps, mediaDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("media.remove_library_item", sqliteQ(tx).MediaSoftRemoveLibraryItem(ctx, sqlitegen.MediaSoftRemoveLibraryItemParams{
			RemovedAt:    sql.NullInt64{Int64: at, Valid: true},
			AttachmentID: attachmentID,
		}))
	})
}

func (s *MediaRepo) FindJob(ctx context.Context, id string) (*protocol.MediaJobRow, error) {
	return findMediaJobImpl(ctx, s.db.reader(), id)
}

func (s *MediaRepo) FindJobInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.MediaJobRow, error) {
	return findMediaJobImpl(ctx, tx, id)
}

func (s *MediaRepo) CountJobsInPhasesInTx(ctx context.Context, tx *db.Tx, phases []string) (int64, error) {
	if len(phases) == 0 {
		return 0, nil
	}
	n, err := sqliteQ(tx).MediaCountJobsInPhases(ctx, phases)
	return n, wrapErr("media.count_jobs_in_phases", err)
}

func (s *MediaRepo) ListRecentJobs(ctx context.Context, limit int) ([]protocol.MediaJobRow, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).MediaListRecentJobs(ctx, int64(limit))
	if err != nil {
		return nil, wrapErr("media.list_recent_jobs", err)
	}
	out := make([]protocol.MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = mediaJobFromSQLite(r)
	}
	return out, nil
}

func (s *MediaRepo) ListJobsByPhases(ctx context.Context, phases []string, ascending bool) ([]protocol.MediaJobRow, error) {
	if len(phases) == 0 {
		return nil, nil
	}
	exec := s.db.reader()
	var (
		rows []sqlitegen.MediaJob
		err  error
	)
	if ascending {
		rows, err = sqliteQ(exec).MediaListJobsByPhasesAsc(ctx, phases)
	} else {
		rows, err = sqliteQ(exec).MediaListJobsByPhases(ctx, phases)
	}
	if err != nil {
		return nil, wrapErr("media.list_jobs_by_phases", err)
	}
	out := make([]protocol.MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = mediaJobFromSQLite(r)
	}
	return out, nil
}

func (s *MediaRepo) SaveJob(ctx context.Context, row protocol.MediaJobRow) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskOps, mediaDirtyStamps, func(tx *db.Tx) error {
		return saveMediaJobImpl(ctx, tx, row)
	})
}

func (s *MediaRepo) SaveJobInTx(ctx context.Context, tx *db.Tx, row protocol.MediaJobRow) error {
	if err := saveMediaJobImpl(ctx, tx, row); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskOps, protocol.StampMedia)
	return nil
}

// AdmitJob atomically deduplicates by ID, enforces active capacity across all media jobs,
// persists the new media_job row, pins staged media_input IDs, and enqueues outbox messages
// within a single SQLite write transaction.
func (s *MediaRepo) AdmitJob(
	ctx context.Context,
	id string,
	activePhases []string,
	maxAdmitted int,
	decide func(existing *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error),
) (protocol.MediaJobRow, bool, error) {
	var (
		row      protocol.MediaJobRow
		admitted bool
	)
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		existing, err := findMediaJobImpl(ctx, tx, id)
		if err != nil {
			return err
		}
		dec, err := decide(existing)
		if err != nil {
			return err
		}
		if dec.Existing != nil {
			row = *dec.Existing
			return nil
		}
		if dec.AdmitRow == nil {
			return errCustom("media.admit_job: empty admit decision")
		}
		if maxAdmitted > 0 && len(activePhases) > 0 {
			n, err := s.CountJobsInPhasesInTx(ctx, tx, activePhases)
			if err != nil {
				return err
			}
			if n >= int64(maxAdmitted) {
				return ErrMediaCapacityExceeded
			}
		}
		if err := saveMediaJobImpl(ctx, tx, *dec.AdmitRow); err != nil {
			return err
		}
		for _, pinID := range dec.PinInputIDs {
			if err := sqliteQ(tx).StoragePinMediaInput(ctx, sqlitegen.StoragePinMediaInputParams{
				InputID: pinID,
				Holder:  id,
			}); err != nil {
				return wrapErr("media.admit_job.pin_input", err)
			}
		}
		for _, ob := range dec.Outbox {
			if _, err := s.db.outbox.EnqueueInTx(ctx, tx, ob.Topic, ob.PayloadJSON, dec.AdmitRow.UpdatedAt, dec.AdmitRow.UpdatedAt); err != nil {
				return wrapErr("media.admit_job.outbox", err)
			}
		}
		s.db.markTxDirty(tx, protocol.SliceMaskOps, protocol.StampMedia)
		row = *dec.AdmitRow
		admitted = true
		return nil
	})
	if err != nil {
		return protocol.MediaJobRow{}, false, err
	}
	return row, admitted, nil
}

// MutateJob atomically loads, validates, capacity-checks (on reactivation), updates media_job,
// releases input pins, records generated library items, and enqueues outbox messages in one transaction.
func (s *MediaRepo) MutateJob(
	ctx context.Context,
	id string,
	activePhases []string,
	maxAdmitted int,
	patch func(row protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error),
) (bool, error) {
	var changed bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		existing, err := findMediaJobImpl(ctx, tx, id)
		if err != nil || existing == nil {
			return err
		}
		dec, err := patch(*existing)
		if err != nil || dec.Updated == nil {
			return err
		}
		if dec.NeedsCapacityCheck && maxAdmitted > 0 && len(activePhases) > 0 {
			n, err := s.CountJobsInPhasesInTx(ctx, tx, activePhases)
			if err != nil {
				return err
			}
			if n >= int64(maxAdmitted) {
				return ErrMediaCapacityExceeded
			}
		}
		if err := saveMediaJobImpl(ctx, tx, *dec.Updated); err != nil {
			return err
		}
		if dec.ReleaseInputPins {
			if _, err := sqliteQ(tx).StorageReleaseMediaInputPins(ctx, id); err != nil {
				return wrapErr("media.mutate_job.release_pins", err)
			}
		}
		if dec.GeneratedLibrary != nil {
			originJSON, err := db.EncodeJSON(dec.GeneratedLibrary.Origin)
			if err != nil {
				return wrapErr("media.mutate_job.library_origin", err)
			}
			if err := sqliteQ(tx).MediaRecordGeneratedLibraryItem(ctx, sqlitegen.MediaRecordGeneratedLibraryItemParams{
				AttachmentID: dec.GeneratedLibrary.AttachmentID,
				Kind:         string(dec.GeneratedLibrary.Origin.Kind),
				Origin:       originJSON,
				AddedAt:      dec.Updated.UpdatedAt,
				LastAt:       dec.Updated.UpdatedAt,
				SourceJobID:  sql.NullString{String: id, Valid: true},
			}); err != nil {
				return wrapErr("media.mutate_job.record_library", err)
			}
		}
		for _, ob := range dec.Outbox {
			if _, err := s.db.outbox.EnqueueInTx(ctx, tx, ob.Topic, ob.PayloadJSON, dec.Updated.UpdatedAt, dec.Updated.UpdatedAt); err != nil {
				return wrapErr("media.mutate_job.outbox", err)
			}
		}
		s.db.markTxDirty(tx, protocol.SliceMaskOps, protocol.StampMedia)
		changed = true
		return nil
	})
	return changed, err
}

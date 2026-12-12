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

// MediaOutboxMessage describes one outbox_item enqueued atomically inside a media job transaction.
type MediaOutboxMessage struct {
	Topic       string
	PayloadJSON string
}

// MediaGeneratedLibraryRecord records a ready job's output attachment in media_library_item atomically.
type MediaGeneratedLibraryRecord struct {
	AttachmentID string
	Origin       protocol.LibraryOrigin
}

// MediaJobAdmitDecision is returned by the callback inside MediaService.AdmitJob.
type MediaJobAdmitDecision struct {
	Existing    *MediaJobRow
	AdmitRow    *MediaJobRow
	PinInputIDs []string
	Outbox      []MediaOutboxMessage
}

// MediaJobMutateDecision is returned by the callback inside MediaService.MutateJob.
type MediaJobMutateDecision struct {
	Updated            *MediaJobRow
	NeedsCapacityCheck bool
	ReleaseInputPins   bool
	GeneratedLibrary   *MediaGeneratedLibraryRecord
	Outbox             []MediaOutboxMessage
}

// MediaService provides dual-backend persistence for media library items (`media_library_item`)
// and asynchronous media generation jobs (`media_job`).
type MediaService struct {
	db *Database
}

func newMediaService(d *Database) *MediaService {
	return &MediaService{db: d}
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

func mediaJobFromSQLite(r sqlitegen.MediaJob) MediaJobRow {
	return MediaJobRow{
		ID:        r.ID,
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

func findMediaJobImpl(ctx context.Context, exec db.Executor, id string) (*MediaJobRow, error) {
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

func saveMediaJobImpl(ctx context.Context, exec db.Executor, row MediaJobRow) error {
	var err error
	err = sqliteQ(exec).MediaSaveJob(ctx, sqlitegen.MediaSaveJobParams{
		ID:        row.ID,
		Kind:      row.Kind,
		Phase:     row.Phase,
		Data:      row.Data,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	})
	return wrapErr("media.save_job", err)
}

func (s *MediaService) FindLibraryItem(ctx context.Context, attachmentID string) (*protocol.LibraryItem, error) {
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

// KeepLibraryItem inserts or updates a library item; a later arrival on an active item only advances last_at.
func (s *MediaService) KeepLibraryItem(ctx context.Context, attachmentID string, origin protocol.LibraryOrigin, at int64) error {
	originJSON, err := db.EncodeJSON(origin)
	if err != nil {
		return wrapErr("media.keep_library_item", err)
	}
	exec := s.db.writer()
	err = sqliteQ(exec).MediaKeepLibraryItem(ctx, sqlitegen.MediaKeepLibraryItemParams{
		AttachmentID: attachmentID,
		Kind:         string(origin.Kind),
		Origin:       originJSON,
		AddedAt:      at,
		LastAt:       at,
	})
	return wrapErr("media.keep_library_item", err)
}

// RecordGeneratedLibraryItem records a media job's output attachment once per (attachment_id, source_job_id).
func (s *MediaService) RecordGeneratedLibraryItem(ctx context.Context, attachmentID, sourceJobID string, origin protocol.LibraryOrigin, at int64) error {
	originJSON, err := db.EncodeJSON(origin)
	if err != nil {
		return wrapErr("media.record_generated_library_item", err)
	}
	exec := s.db.writer()
	srcJob := sql.NullString{String: sourceJobID, Valid: true}
	err = sqliteQ(exec).MediaRecordGeneratedLibraryItem(ctx, sqlitegen.MediaRecordGeneratedLibraryItemParams{
		AttachmentID: attachmentID,
		Kind:         string(origin.Kind),
		Origin:       originJSON,
		AddedAt:      at,
		LastAt:       at,
		SourceJobID:  srcJob,
	})
	return wrapErr("media.record_generated_library_item", err)
}

func (s *MediaService) ListLibraryItems(ctx context.Context, req protocol.LibraryListRequest, limit int64) ([]protocol.LibraryItem, error) {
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

// RemoveLibraryItem soft-removes generated items (source_job_id IS NOT NULL) so they are not re-recorded,
// and hard-deletes uploaded/fetched items.
func (s *MediaService) RemoveLibraryItem(ctx context.Context, attachmentID string, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		removedAt := sql.NullInt64{Int64: at, Valid: true}
		var err error
		err = sqliteQ(tx).MediaSoftRemoveLibraryItem(ctx, sqlitegen.MediaSoftRemoveLibraryItemParams{
			RemovedAt:    removedAt,
			AttachmentID: attachmentID,
		})
		if err != nil {
			return struct{}{}, wrapErr("media.remove_library_item.soft", err)
		}
		err = sqliteQ(tx).MediaHardDeleteLibraryItem(ctx, attachmentID)
		return struct{}{}, wrapErr("media.remove_library_item.hard", err)
	})
	return err
}

func (s *MediaService) FindJob(ctx context.Context, id string) (*MediaJobRow, error) {
	return findMediaJobImpl(ctx, s.db.reader(), id)
}

func (s *MediaService) FindJobInTx(ctx context.Context, tx *db.Tx, id string) (*MediaJobRow, error) {
	return findMediaJobImpl(ctx, tx, id)
}

func (s *MediaService) CountJobsInPhasesInTx(ctx context.Context, tx *db.Tx, phases []string) (int64, error) {
	if len(phases) == 0 {
		return 0, nil
	}
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(tx).MediaCountJobsInPhases(ctx, phases)
	return n, wrapErr("media.count_jobs_in_phases", err)
}

func (s *MediaService) ListRecentJobs(ctx context.Context, limit int) ([]MediaJobRow, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).MediaListRecentJobs(ctx, int64(limit))
	if err != nil {
		return nil, wrapErr("media.list_recent_jobs", err)
	}
	out := make([]MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = mediaJobFromSQLite(r)
	}
	return out, nil
}

func (s *MediaService) ListRecentJobsByKinds(ctx context.Context, kinds []string, limit int) ([]MediaJobRow, error) {
	if len(kinds) == 0 {
		return s.ListRecentJobs(ctx, limit)
	}
	if limit <= 0 {
		return nil, nil
	}
	placeholders := strings.Repeat(",?", len(kinds))[1:]
	args := make([]any, 0, len(kinds)+1)
	for _, k := range kinds {
		args = append(args, k)
	}
	args = append(args, int64(limit))
	query := `SELECT id, kind, phase, data, created_at, updated_at FROM media_job WHERE kind IN (` + placeholders + `) ORDER BY created_at DESC, id ASC LIMIT ?`
	sqlRows, err := s.db.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, wrapErr("media.list_recent_jobs_by_kinds", err)
	}
	defer func() { _ = sqlRows.Close() }()
	var out []MediaJobRow
	for sqlRows.Next() {
		var r MediaJobRow
		if err := sqlRows.Scan(&r.ID, &r.Kind, &r.Phase, &r.Data, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, wrapErr("media.list_recent_jobs_by_kinds.scan", err)
		}
		out = append(out, r)
	}
	if err := sqlRows.Err(); err != nil {
		return nil, wrapErr("media.list_recent_jobs_by_kinds.rows", err)
	}
	return out, nil
}

func (s *MediaService) ListJobsByPhases(ctx context.Context, phases []string, ascending bool) ([]MediaJobRow, error) {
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
	out := make([]MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = mediaJobFromSQLite(r)
	}
	return out, nil
}

func (s *MediaService) ListJobsByKindsAndPhases(ctx context.Context, kinds, phases []string, ascending bool) ([]MediaJobRow, error) {
	if len(phases) == 0 {
		return nil, nil
	}
	if len(kinds) == 0 {
		return s.ListJobsByPhases(ctx, phases, ascending)
	}
	kindPH := strings.Repeat(",?", len(kinds))[1:]
	phasePH := strings.Repeat(",?", len(phases))[1:]
	args := make([]any, 0, len(kinds)+len(phases))
	for _, k := range kinds {
		args = append(args, k)
	}
	for _, p := range phases {
		args = append(args, p)
	}
	query := `SELECT id, kind, phase, data, created_at, updated_at FROM media_job WHERE kind IN (` + kindPH + `) AND phase IN (` + phasePH + `)`
	if ascending {
		query += ` ORDER BY created_at ASC, id ASC`
	} else {
		query += ` ORDER BY created_at DESC, id ASC`
	}
	sqlRows, err := s.db.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, wrapErr("media.list_jobs_by_kinds_and_phases", err)
	}
	defer func() { _ = sqlRows.Close() }()
	var out []MediaJobRow
	for sqlRows.Next() {
		var r MediaJobRow
		if err := sqlRows.Scan(&r.ID, &r.Kind, &r.Phase, &r.Data, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, wrapErr("media.list_jobs_by_kinds_and_phases.scan", err)
		}
		out = append(out, r)
	}
	if err := sqlRows.Err(); err != nil {
		return nil, wrapErr("media.list_jobs_by_kinds_and_phases.rows", err)
	}
	return out, nil
}

func (s *MediaService) SaveJob(ctx context.Context, row MediaJobRow) error {
	return saveMediaJobImpl(ctx, s.db.writer(), row)
}

func (s *MediaService) SaveJobInTx(ctx context.Context, tx *db.Tx, row MediaJobRow) error {
	return saveMediaJobImpl(ctx, tx, row)
}

// AdmitJob atomically deduplicates by ID, enforces active capacity across all media jobs,
// persists the new media_job row, pins staged media_input IDs, and enqueues outbox messages
// within a single SQLite write transaction.
func (s *MediaService) AdmitJob(
	ctx context.Context,
	id string,
	activePhases []string,
	maxAdmitted int,
	decide func(existing *MediaJobRow) (MediaJobAdmitDecision, error),
) (MediaJobRow, bool, error) {
	type txRes struct {
		row      MediaJobRow
		admitted bool
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (txRes, error) {
		existing, err := findMediaJobImpl(ctx, tx, id)
		if err != nil {
			return txRes{}, err
		}
		dec, err := decide(existing)
		if err != nil {
			return txRes{}, err
		}
		if dec.Existing != nil {
			return txRes{row: *dec.Existing, admitted: false}, nil
		}
		if dec.AdmitRow == nil {
			return txRes{}, errCustom("media.admit_job: empty admit decision")
		}
		if maxAdmitted > 0 && len(activePhases) > 0 {
			n, err := s.CountJobsInPhasesInTx(ctx, tx, activePhases)
			if err != nil {
				return txRes{}, err
			}
			if n >= int64(maxAdmitted) {
				return txRes{}, ErrMediaCapacityExceeded
			}
		}
		if err := saveMediaJobImpl(ctx, tx, *dec.AdmitRow); err != nil {
			return txRes{}, err
		}
		for _, pinID := range dec.PinInputIDs {
			if err := sqliteQ(tx).StoragePinMediaInput(ctx, sqlitegen.StoragePinMediaInputParams{
				InputID: pinID,
				Holder:  id,
			}); err != nil {
				return txRes{}, wrapErr("media.admit_job.pin_input", err)
			}
		}
		for _, ob := range dec.Outbox {
			if _, err := s.db.outbox.EnqueueInTx(ctx, tx, ob.Topic, ob.PayloadJSON, dec.AdmitRow.UpdatedAt, dec.AdmitRow.UpdatedAt); err != nil {
				return txRes{}, wrapErr("media.admit_job.outbox", err)
			}
		}
		return txRes{row: *dec.AdmitRow, admitted: true}, nil
	})
	if err != nil {
		return MediaJobRow{}, false, err
	}
	return res.row, res.admitted, nil
}

// MutateJob atomically loads, validates, capacity-checks (on reactivation), updates media_job,
// releases input pins, records generated library items, and enqueues outbox messages in one transaction.
func (s *MediaService) MutateJob(
	ctx context.Context,
	id string,
	activePhases []string,
	maxAdmitted int,
	patch func(row MediaJobRow) (MediaJobMutateDecision, error),
) (bool, error) {
	changed, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		existing, err := findMediaJobImpl(ctx, tx, id)
		if err != nil || existing == nil {
			return false, err
		}
		dec, err := patch(*existing)
		if err != nil || dec.Updated == nil {
			return false, err
		}
		if dec.NeedsCapacityCheck && maxAdmitted > 0 && len(activePhases) > 0 {
			n, err := s.CountJobsInPhasesInTx(ctx, tx, activePhases)
			if err != nil {
				return false, err
			}
			if n >= int64(maxAdmitted) {
				return false, ErrMediaCapacityExceeded
			}
		}
		if err := saveMediaJobImpl(ctx, tx, *dec.Updated); err != nil {
			return false, err
		}
		if dec.ReleaseInputPins {
			if _, err := sqliteQ(tx).StorageReleaseMediaInputPins(ctx, id); err != nil {
				return false, wrapErr("media.mutate_job.release_pins", err)
			}
		}
		if dec.GeneratedLibrary != nil {
			originJSON, err := db.EncodeJSON(dec.GeneratedLibrary.Origin)
			if err != nil {
				return false, wrapErr("media.mutate_job.library_origin", err)
			}
			if err := sqliteQ(tx).MediaRecordGeneratedLibraryItem(ctx, sqlitegen.MediaRecordGeneratedLibraryItemParams{
				AttachmentID: dec.GeneratedLibrary.AttachmentID,
				Kind:         string(dec.GeneratedLibrary.Origin.Kind),
				Origin:       originJSON,
				AddedAt:      dec.Updated.UpdatedAt,
				LastAt:       dec.Updated.UpdatedAt,
				SourceJobID:  sql.NullString{String: id, Valid: true},
			}); err != nil {
				return false, wrapErr("media.mutate_job.record_library", err)
			}
		}
		for _, ob := range dec.Outbox {
			if _, err := s.db.outbox.EnqueueInTx(ctx, tx, ob.Topic, ob.PayloadJSON, dec.Updated.UpdatedAt, dec.Updated.UpdatedAt); err != nil {
				return false, wrapErr("media.mutate_job.outbox", err)
			}
		}
		return true, nil
	})
	return changed, err
}

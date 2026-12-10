package store

import (
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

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
	if isPostgres(exec) {
		return pgMediaFindJob(ctx, exec, id)
	}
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
	if isPostgres(exec) {
		err = pgMediaSaveJob(ctx, exec, row)
	} else {
		err = sqliteQ(exec).MediaSaveJob(ctx, sqlitegen.MediaSaveJobParams{
			ID:        row.ID,
			Kind:      row.Kind,
			Phase:     row.Phase,
			Data:      row.Data,
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		})
	}
	return wrapErr("media.save_job", err)
}

func (s *MediaService) FindLibraryItem(ctx context.Context, attachmentID string) (*protocol.LibraryItem, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgMediaFindLibraryItem(ctx, exec, attachmentID)
	}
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
	if isPostgres(exec) {
		err = pgMediaKeepLibraryItem(ctx, exec, attachmentID, string(origin.Kind), originJSON, at)
	} else {
		err = sqliteQ(exec).MediaKeepLibraryItem(ctx, sqlitegen.MediaKeepLibraryItemParams{
			AttachmentID: attachmentID,
			Kind:         string(origin.Kind),
			Origin:       originJSON,
			AddedAt:      at,
			LastAt:       at,
		})
	}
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
	if isPostgres(exec) {
		err = pgMediaRecordGeneratedLibraryItem(ctx, exec, attachmentID, string(origin.Kind), originJSON, at, srcJob)
	} else {
		err = sqliteQ(exec).MediaRecordGeneratedLibraryItem(ctx, sqlitegen.MediaRecordGeneratedLibraryItemParams{
			AttachmentID: attachmentID,
			Kind:         string(origin.Kind),
			Origin:       originJSON,
			AddedAt:      at,
			LastAt:       at,
			SourceJobID:  srcJob,
		})
	}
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

	if isPostgres(exec) {
		return pgMediaListLibraryItems(ctx, exec, filterOrigin, originStr, filterType, fileType, fileTypePrefix, text, sortOrder, limit)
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
		if isPostgres(tx) {
			err = pgMediaSoftRemoveLibraryItem(ctx, tx, removedAt, attachmentID)
		} else {
			err = sqliteQ(tx).MediaSoftRemoveLibraryItem(ctx, sqlitegen.MediaSoftRemoveLibraryItemParams{
				RemovedAt:    removedAt,
				AttachmentID: attachmentID,
			})
		}
		if err != nil {
			return struct{}{}, wrapErr("media.remove_library_item.soft", err)
		}
		if isPostgres(tx) {
			err = pgMediaHardDeleteLibraryItem(ctx, tx, attachmentID)
		} else {
			err = sqliteQ(tx).MediaHardDeleteLibraryItem(ctx, attachmentID)
		}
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
	if isPostgres(tx) {
		n, err = pgMediaCountJobsInPhases(ctx, tx, phases)
	} else {
		n, err = sqliteQ(tx).MediaCountJobsInPhases(ctx, phases)
	}
	return n, wrapErr("media.count_jobs_in_phases", err)
}

func (s *MediaService) ListRecentJobs(ctx context.Context, limit int) ([]MediaJobRow, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgMediaListRecentJobs(ctx, exec, limit)
	}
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

func (s *MediaService) ListJobsByPhases(ctx context.Context, phases []string, ascending bool) ([]MediaJobRow, error) {
	if len(phases) == 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgMediaListJobsByPhases(ctx, exec, phases, ascending)
	}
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

func (s *MediaService) SaveJob(ctx context.Context, row MediaJobRow) error {
	return saveMediaJobImpl(ctx, s.db.writer(), row)
}

func (s *MediaService) SaveJobInTx(ctx context.Context, tx *db.Tx, row MediaJobRow) error {
	return saveMediaJobImpl(ctx, tx, row)
}

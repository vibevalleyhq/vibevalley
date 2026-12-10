//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func mediaJobFromPostgres(r postgresgen.MediaJob) MediaJobRow {
	return MediaJobRow{
		ID:        r.ID,
		Kind:      r.Kind,
		Phase:     r.Phase,
		Data:      r.Data,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func pgMediaFindJob(ctx context.Context, exec db.Executor, id string) (*MediaJobRow, error) {
	r, err := postgresQ(exec).MediaFindJob(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("media.find_job", err)
	}
	row := mediaJobFromPostgres(r)
	return &row, nil
}

func pgMediaSaveJob(ctx context.Context, exec db.Executor, row MediaJobRow) error {
	return postgresQ(exec).MediaSaveJob(ctx, postgresgen.MediaSaveJobParams{
		ID:        row.ID,
		Kind:      row.Kind,
		Phase:     row.Phase,
		Data:      row.Data,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	})
}

func pgMediaFindLibraryItem(ctx context.Context, exec db.Executor, attachmentID string) (*protocol.LibraryItem, error) {
	r, err := postgresQ(exec).MediaFindLibraryItem(ctx, attachmentID)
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

func pgMediaKeepLibraryItem(ctx context.Context, exec db.Executor, attachmentID, kind, originJSON string, at int64) error {
	return postgresQ(exec).MediaKeepLibraryItem(ctx, postgresgen.MediaKeepLibraryItemParams{
		AttachmentID: attachmentID,
		Kind:         kind,
		Origin:       originJSON,
		AddedAt:      at,
		LastAt:       at,
	})
}

func pgMediaRecordGeneratedLibraryItem(ctx context.Context, exec db.Executor, attachmentID, kind, originJSON string, at int64, srcJob sql.NullString) error {
	return postgresQ(exec).MediaRecordGeneratedLibraryItem(ctx, postgresgen.MediaRecordGeneratedLibraryItemParams{
		AttachmentID: attachmentID,
		Kind:         kind,
		Origin:       originJSON,
		AddedAt:      at,
		LastAt:       at,
		SourceJobID:  srcJob,
	})
}

func pgMediaListLibraryItems(ctx context.Context, exec db.Executor, filterOrigin bool, originStr string, filterType bool, fileType, fileTypePrefix, text string, sortOrder protocol.LibrarySort, limit int64) ([]protocol.LibraryItem, error) {
	textPattern := ""
	if text != "" {
		textPattern = "%" + db.EscapeLike(text) + "%"
	}
	rows, err := postgresQ(exec).MediaListLibraryItems(ctx, postgresgen.MediaListLibraryItemsParams{
		FilterOrigin:   filterOrigin,
		Origin:         originStr,
		FilterType:     filterType,
		FileType:       fileType,
		FileTypePrefix: fileTypePrefix,
		FilterText:     text != "",
		TextPattern:    textPattern,
		SortBy:         string(sortOrder),
		LimitN:         limit,
	})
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

func pgMediaSoftRemoveLibraryItem(ctx context.Context, exec db.Executor, removedAt sql.NullInt64, attachmentID string) error {
	return postgresQ(exec).MediaSoftRemoveLibraryItem(ctx, postgresgen.MediaSoftRemoveLibraryItemParams{
		RemovedAt:    removedAt,
		AttachmentID: attachmentID,
	})
}

func pgMediaHardDeleteLibraryItem(ctx context.Context, exec db.Executor, attachmentID string) error {
	return postgresQ(exec).MediaHardDeleteLibraryItem(ctx, attachmentID)
}

func pgMediaCountJobsInPhases(ctx context.Context, exec db.Executor, phases []string) (int64, error) {
	return postgresQ(exec).MediaCountJobsInPhases(ctx, json.RawMessage(mustJSONStringSlice(phases)))
}

func pgMediaListRecentJobs(ctx context.Context, exec db.Executor, limit int) ([]MediaJobRow, error) {
	rows, err := postgresQ(exec).MediaListRecentJobs(ctx, int32(limit))
	if err != nil {
		return nil, wrapErr("media.list_recent_jobs", err)
	}
	out := make([]MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = mediaJobFromPostgres(r)
	}
	return out, nil
}

func pgMediaListJobsByPhases(ctx context.Context, exec db.Executor, phases []string, ascending bool) ([]MediaJobRow, error) {
	var (
		rows []postgresgen.MediaJob
		err  error
	)
	raw := json.RawMessage(mustJSONStringSlice(phases))
	if ascending {
		rows, err = postgresQ(exec).MediaListJobsByPhasesAsc(ctx, raw)
	} else {
		rows, err = postgresQ(exec).MediaListJobsByPhases(ctx, raw)
	}
	if err != nil {
		return nil, wrapErr("media.list_jobs_by_phases", err)
	}
	out := make([]MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = mediaJobFromPostgres(r)
	}
	return out, nil
}

package storesql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// MediaService provides dual-backend persistence for media library items (`media_library_item`)
// and asynchronous media generation jobs (`media_job`).
type MediaService struct {
	db *Database
}

func newMediaService(d *Database) *MediaService {
	return &MediaService{db: d}
}

const libraryItemSelectFrom = `SELECT "media_library_item"."attachment_id", "media_library_item"."origin", ` +
	`"media_library_item"."added_at", "media_library_item"."last_at", ` +
	`"attachment"."name", "attachment"."type", "attachment"."size" ` +
	`FROM "media_library_item" ` +
	`INNER JOIN "attachment" ON "attachment"."id" = "media_library_item"."attachment_id"`

func pushMediaTypeCondition(rq *db.RawQuery, mediaType string) {
	rq.SQL(`(LOWER("attachment"."type") = `).
		Bind(db.TextVal(mediaType)).
		SQL(` OR LOWER("attachment"."type") LIKE `).
		Bind(db.TextVal(mediaType + "/%")).
		SQL(`)`)
}

func scanLibraryItems(rows *sql.Rows) ([]protocol.LibraryItem, error) {
	defer rows.Close()
	var out []protocol.LibraryItem
	for rows.Next() {
		var (
			attID       string
			originJSON  string
			addedAt     int64
			lastAt      int64
			name        string
			contentType string
			size        int64
		)
		if err := rows.Scan(&attID, &originJSON, &addedAt, &lastAt, &name, &contentType, &size); err != nil {
			return nil, wrapErr("media.library.scan", err)
		}
		origin, err := db.DecodeJSON[protocol.LibraryOrigin](originJSON)
		if err != nil {
			return nil, errCustom("corrupt media_library_item.origin JSON: " + err.Error())
		}
		out = append(out, protocol.LibraryItem{
			Attachment: protocol.Attachment{
				Id:   attID,
				Name: name,
				Type: contentType,
				Size: size,
			},
			Origin:  origin,
			AddedAt: addedAt,
			LastAt:  lastAt,
		})
	}
	return out, wrapErr("media.library.rows", rows.Err())
}

func scanMediaJobRows(rows *sql.Rows) ([]MediaJobRow, error) {
	defer rows.Close()
	var out []MediaJobRow
	for rows.Next() {
		var r MediaJobRow
		if err := rows.Scan(&r.ID, &r.Kind, &r.Phase, &r.Data, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, wrapErr("media.job.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("media.job.rows", rows.Err())
}

func findMediaJobImpl(ctx context.Context, exec db.Executor, id string) (*MediaJobRow, error) {
	rows, err := db.From(tblMediaJob).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("media.find_job", err)
	}
	items, err := scanMediaJobRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func saveMediaJobImpl(ctx context.Context, exec db.Executor, row MediaJobRow) error {
	setter := db.NewSetter().
		Set("id", db.TextVal(row.ID)).
		Set("kind", db.TextVal(row.Kind)).
		Set("phase", db.TextVal(row.Phase)).
		Set("data", db.TextVal(row.Data)).
		Set("created_at", db.IntVal(row.CreatedAt)).
		Set("updated_at", db.IntVal(row.UpdatedAt))
	spec := db.NewUpsertSpec().UpdateCols("phase", "data", "updated_at")
	_, err := db.ExecUpsert(ctx, exec, tblMediaJob, []string{"id"}, setter, spec)
	return wrapErr("media.save_job", err)
}

func (s *MediaService) FindLibraryItem(ctx context.Context, attachmentID string) (*protocol.LibraryItem, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(libraryItemSelectFrom).
		SQL(` WHERE "media_library_item"."removed_at" IS NULL AND "media_library_item"."attachment_id" = `).
		Bind(db.TextVal(attachmentID)).
		SQL(` LIMIT 1`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("media.find_library_item", err)
	}
	items, err := scanLibraryItems(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// KeepLibraryItem inserts or updates a library item; a later arrival on an active item only advances last_at.
func (s *MediaService) KeepLibraryItem(ctx context.Context, attachmentID string, origin protocol.LibraryOrigin, at int64) error {
	originVal, err := db.JSONVal(origin)
	setter := db.NewSetter().
		Set("attachment_id", db.TextVal(attachmentID)).
		Set("kind", db.TextVal(string(origin.Kind))).
		SetErr("origin", originVal, err).
		Set("added_at", db.IntVal(at)).
		Set("last_at", db.IntVal(at)).
		Set("source_job_id", db.NullVal()).
		Set("removed_at", db.NullVal())
	spec := db.NewUpsertSpec().
		SetRaw("kind", `CASE WHEN "media_library_item"."removed_at" IS NOT NULL THEN EXCLUDED."kind" ELSE "media_library_item"."kind" END`).
		SetRaw("origin", `CASE WHEN "media_library_item"."removed_at" IS NOT NULL THEN EXCLUDED."origin" ELSE "media_library_item"."origin" END`).
		SetRaw("last_at", `CASE WHEN "media_library_item"."last_at" >= EXCLUDED."last_at" THEN "media_library_item"."last_at" ELSE EXCLUDED."last_at" END`).
		SetVal("removed_at", db.NullVal())
	_, err = db.ExecUpsert(ctx, s.db.writer(), tblMediaLibraryItem, []string{"attachment_id"}, setter, spec)
	return wrapErr("media.keep_library_item", err)
}

// RecordGeneratedLibraryItem records a media job's output attachment once per (attachment_id, source_job_id).
func (s *MediaService) RecordGeneratedLibraryItem(ctx context.Context, attachmentID, sourceJobID string, origin protocol.LibraryOrigin, at int64) error {
	originVal, err := db.JSONVal(origin)
	setter := db.NewSetter().
		Set("attachment_id", db.TextVal(attachmentID)).
		Set("kind", db.TextVal(string(origin.Kind))).
		SetErr("origin", originVal, err).
		Set("added_at", db.IntVal(at)).
		Set("last_at", db.IntVal(at)).
		Set("source_job_id", db.TextVal(sourceJobID)).
		Set("removed_at", db.NullVal())
	_, err = db.ExecUpsert(ctx, s.db.writer(), tblMediaLibraryItem, nil, setter, db.NewUpsertSpec())
	return wrapErr("media.record_generated_library_item", err)
}

func (s *MediaService) ListLibraryItems(ctx context.Context, req protocol.LibraryListRequest, limit int64) ([]protocol.LibraryItem, error) {
	exec := s.db.reader()
	backend := exec.Backend()
	text := ""
	if req.Text != nil {
		text = strings.ToLower(strings.TrimSpace(*req.Text))
	}
	phrase, useFTS := "", false
	if text != "" && backend == db.BackendSQLite {
		phrase, useFTS = fts5TrigramPhrase(text)
	}

	rq := db.NewRawQuery(backend)
	rq.SQL(libraryItemSelectFrom)
	if useFTS {
		rq.SQL(` INNER JOIN "attachment_fts" ON "attachment_fts"."rowid" = "attachment"."rowid"`)
	}
	rq.SQL(` WHERE "media_library_item"."removed_at" IS NULL`)

	if req.Origin != nil {
		rq.SQL(` AND "media_library_item"."kind" = `).Bind(db.TextVal(string(*req.Origin)))
	}
	if req.Type != nil {
		switch *req.Type {
		case protocol.LibraryFileKindOther:
			rq.SQL(` AND NOT (`)
			pushMediaTypeCondition(rq, "image")
			rq.SQL(` OR `)
			pushMediaTypeCondition(rq, "audio")
			rq.SQL(` OR `)
			pushMediaTypeCondition(rq, "video")
			rq.SQL(`)`)
		case protocol.LibraryFileKindImage, protocol.LibraryFileKindAudio, protocol.LibraryFileKindVideo:
			rq.SQL(` AND `)
			pushMediaTypeCondition(rq, string(*req.Type))
		}
	}
	if useFTS {
		rq.SQL(` AND attachment_fts MATCH `).Bind(db.TextVal(phrase))
	} else if text != "" {
		rq.SQL(` AND LOWER("attachment"."name") LIKE `).
			Bind(db.TextVal("%" + db.EscapeLike(text) + "%")).
			SQL(` ESCAPE '\'`)
	}

	rq.SQL(` ORDER BY `)
	sortOrder := protocol.LibrarySortRecent
	if req.Sort != nil {
		sortOrder = *req.Sort
	}
	switch sortOrder {
	case protocol.LibrarySortName:
		rq.SQL(`LOWER("attachment"."name") ASC, `)
	case protocol.LibrarySortSize:
		rq.SQL(`"attachment"."size" DESC, `)
	}
	rq.SQL(fmt.Sprintf(`"media_library_item"."last_at" DESC, "media_library_item"."attachment_id" ASC LIMIT %d`, limit))

	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("media.list_library_items", err)
	}
	return scanLibraryItems(rows)
}

// RemoveLibraryItem soft-removes generated items (source_job_id IS NOT NULL) so they are not re-recorded,
// and hard-deletes uploaded/fetched items.
func (s *MediaService) RemoveLibraryItem(ctx context.Context, attachmentID string, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		_, err := db.ExecUpdate(
			ctx, tx,
			db.From(tblMediaLibraryItem).WhereEq("attachment_id", db.TextVal(attachmentID)).WhereNotNull("source_job_id"),
			db.NewSetter().Set("removed_at", db.IntVal(at)),
		)
		if err != nil {
			return struct{}{}, wrapErr("media.remove_library_item.soft", err)
		}
		_, err = db.From(tblMediaLibraryItem).
			WhereEq("attachment_id", db.TextVal(attachmentID)).
			WhereNull("source_job_id").
			Delete(ctx, tx)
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
	n, err := db.From(tblMediaJob).WhereInStrings("phase", phases).Count(ctx, tx)
	return n, wrapErr("media.count_jobs_in_phases", err)
}

func (s *MediaService) ListRecentJobs(ctx context.Context, limit int) ([]MediaJobRow, error) {
	rows, err := db.From(tblMediaJob).OrderDesc("created_at").OrderAsc("id").Limit(limit).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("media.list_recent_jobs", err)
	}
	return scanMediaJobRows(rows)
}

func (s *MediaService) ListJobsByPhases(ctx context.Context, phases []string, ascending bool) ([]MediaJobRow, error) {
	if len(phases) == 0 {
		return nil, nil
	}
	q := db.From(tblMediaJob).WhereInStrings("phase", phases).
		When(ascending, func(q *db.Query) { q.OrderAsc("created_at").OrderAsc("id") })
	rows, err := q.QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("media.list_jobs_by_phases", err)
	}
	return scanMediaJobRows(rows)
}

func (s *MediaService) SaveJob(ctx context.Context, row MediaJobRow) error {
	return saveMediaJobImpl(ctx, s.db.writer(), row)
}

func (s *MediaService) SaveJobInTx(ctx context.Context, tx *db.Tx, row MediaJobRow) error {
	return saveMediaJobImpl(ctx, tx, row)
}

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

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
func (s *NoteRepo) AddComment(ctx context.Context, row NoteCommentRow) error {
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
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		if err := sqliteQ(tx.raw).NoteInsertComment(ctx, arg); err != nil {
			return wrapErr("note.comment.insert", err)
		}
		if row.ParentID != nil && *row.ParentID != "" {
			if err := sqliteQ(tx.raw).NoteTouchCommentUpdated(ctx, sqlitegen.NoteTouchCommentUpdatedParams{
				UpdatedAt: row.UpdatedAt,
				ID:        *row.ParentID,
				NoteID:    row.NoteID,
			}); err != nil {
				return wrapErr("note.comment.touch_parent", err)
			}
		}
		return nil
	})
}

// GetComment fetches a single comment row by ID.
func (s *NoteRepo) GetComment(ctx context.Context, id string) (*NoteCommentRow, error) {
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
func (s *NoteRepo) ListComments(ctx context.Context, noteID string, limit int64) ([]NoteCommentRow, error) {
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
func (s *NoteRepo) SetCommentStatus(ctx context.Context, noteID, commentID string, status protocol.NoteCommentStatus, at int64, resolvedBy *string) error {
	var resAt sql.NullInt64
	var resBy sql.NullString
	if status == protocol.NoteCommentStatusResolved {
		resAt = sql.NullInt64{Int64: at, Valid: true}
		if resolvedBy != nil && *resolvedBy != "" {
			resBy = sql.NullString{String: *resolvedBy, Valid: true}
		}
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		return wrapErr("note.comment.set_status", sqliteQ(tx.raw).NoteSetCommentStatus(ctx, sqlitegen.NoteSetCommentStatusParams{
			Status:     string(status),
			UpdatedAt:  at,
			ResolvedAt: resAt,
			ResolvedBy: resBy,
			ID:         commentID,
			NoteID:     noteID,
		}))
	})
}

// DeleteCommentThread deletes a root inline comment and all of its replies.
func (s *NoteRepo) DeleteCommentThread(ctx context.Context, noteID, commentID string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *Tx) error {
		return wrapErr("note.comment.delete", sqliteQ(tx.raw).NoteDeleteCommentThread(ctx, sqlitegen.NoteDeleteCommentThreadParams{
			NoteID:    noteID,
			CommentID: commentID,
		}))
	})
}

package note

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

func resolveCommentAuthor(ctx context.Context, explicitID, explicitName *string, explicitKind *protocol.ActorRefKind) (id, name string, kind protocol.ActorRefKind) {
	act := actor.From(ctx)
	id = act.UserID
	if id == "" {
		id = "self"
	}
	name = act.DisplayName
	if name == "" {
		name = act.Handle
	}
	if name == "" {
		name = "You"
	}
	kind = protocol.ActorRefKindUser
	if explicitKind != nil && *explicitKind == protocol.ActorRefKindAgent {
		kind = protocol.ActorRefKindAgent
	}
	if explicitID != nil && strings.TrimSpace(*explicitID) != "" {
		id = strings.TrimSpace(*explicitID)
	}
	if explicitName != nil && strings.TrimSpace(*explicitName) != "" {
		name = strings.TrimSpace(*explicitName)
	}
	return id, name, kind
}

func storeRowsToCommentRecords(rows []store.NoteCommentRow) []note.CommentRecord {
	out := make([]note.CommentRecord, len(rows))
	for i, r := range rows {
		out[i] = note.CommentRecord{
			ID:          r.ID,
			NoteID:      protocol.NoteId(r.NoteID),
			ParentID:    r.ParentID,
			BlockID:     r.BlockID,
			Quote:       r.Quote,
			CursorStart: r.CursorStart,
			CursorEnd:   r.CursorEnd,
			StartOffset: r.StartOffset,
			EndOffset:   r.EndOffset,
			AuthorID:    r.AuthorID,
			AuthorName:  r.AuthorName,
			AuthorKind:  r.AuthorKind,
			Body:        r.Body,
			Mentions:    r.Mentions,
			Status:      r.Status,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
			ResolvedAt:  r.ResolvedAt,
			ResolvedBy:  r.ResolvedBy,
		}
	}
	return out
}

func findThreadByID(threads []protocol.NoteCommentThread, id string) (protocol.NoteCommentThread, bool) {
	for _, th := range threads {
		if string(th.ID) == id {
			return th, true
		}
	}
	return protocol.NoteCommentThread{}, false
}

// CommentList returns all CRDT-resolved inline comment threads and replies for a note.
func (n *Service) CommentList(ctx context.Context, req protocol.NoteCommentListInput) ([]protocol.NoteCommentThread, *protocol.ApiError) {
	noteID := strings.TrimSpace(string(req.ID))
	if noteID == "" {
		return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "note id is required")
	}
	rows, err := n.sql.Note.ListComments(ctx, noteID, 2000)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	threads, err := n.mgr.ResolveComments(ctx, protocol.NoteId(noteID), storeRowsToCommentRecords(rows))
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(threads), nil
}

// CommentCreate creates a new CRDT-anchored inline comment thread on a note block.
func (n *Service) CommentCreate(ctx context.Context, req protocol.NoteCommentCreateInput) (protocol.NoteCommentThread, *protocol.ApiError) {
	noteID := strings.TrimSpace(string(req.ID))
	blockID := strings.TrimSpace(req.BlockId)
	body := strings.TrimSpace(req.Body)
	if noteID == "" || blockID == "" {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "note id and blockId are required")
	}
	if body == "" {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "comment body cannot be empty")
	}
	anchor, err := n.mgr.AnchorCommentSpan(ctx, protocol.NoteId(noteID), blockID, req.StartOffset, req.EndOffset, req.Quote)
	if err != nil {
		return protocol.NoteCommentThread{}, note.AsApiError(err)
	}
	authorID, authorName, authorKind := resolveCommentAuthor(ctx, req.AuthorId, req.AuthorName, req.AuthorKind)
	now := n.nowMS()
	commentID := core.PrefixedID("ncm")
	row := store.NoteCommentRow{
		ID:          commentID,
		NoteID:      noteID,
		BlockID:     anchor.BlockID,
		Quote:       anchor.Quote,
		CursorStart: anchor.CursorStart,
		CursorEnd:   anchor.CursorEnd,
		StartOffset: anchor.StartOffset,
		EndOffset:   anchor.EndOffset,
		AuthorID:    authorID,
		AuthorName:  authorName,
		AuthorKind:  authorKind,
		Body:        body,
		Mentions:    note.ParseCommentMentions(body),
		Status:      protocol.NoteCommentStatusOpen,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := n.sql.Note.AddComment(ctx, row); err != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	n.notifyChange(noteID)
	threads, apiErr := n.CommentList(ctx, protocol.NoteCommentListInput{ID: protocol.NoteId(noteID)})
	if apiErr != nil {
		return protocol.NoteCommentThread{}, apiErr
	}
	if th, ok := findThreadByID(threads, commentID); ok {
		return th, nil
	}
	return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeNotFound, "created comment thread not found")
}

// CommentReply appends a threaded reply to an existing inline note comment thread.
func (n *Service) CommentReply(ctx context.Context, req protocol.NoteCommentReplyInput) (protocol.NoteCommentThread, *protocol.ApiError) {
	noteID := strings.TrimSpace(string(req.ID))
	parentID := strings.TrimSpace(string(req.CommentId))
	body := strings.TrimSpace(req.Body)
	if noteID == "" || parentID == "" || body == "" {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "id, commentId, and body are required")
	}
	parent, err := n.sql.Note.GetComment(ctx, parentID)
	if err != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if parent == nil || parent.NoteID != noteID || parent.ParentID != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeNotFound, "comment thread not found")
	}
	authorID, authorName, authorKind := resolveCommentAuthor(ctx, req.AuthorId, req.AuthorName, req.AuthorKind)
	now := n.nowMS()
	replyRow := store.NoteCommentRow{
		ID:         core.PrefixedID("ncr"),
		NoteID:     noteID,
		ParentID:   &parentID,
		BlockID:    parent.BlockID,
		AuthorID:   authorID,
		AuthorName: authorName,
		AuthorKind: authorKind,
		Body:       body,
		Mentions:   note.ParseCommentMentions(body),
		Status:     protocol.NoteCommentStatusOpen,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := n.sql.Note.AddComment(ctx, replyRow); err != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	n.notifyChange(noteID)
	threads, apiErr := n.CommentList(ctx, protocol.NoteCommentListInput{ID: protocol.NoteId(noteID)})
	if apiErr != nil {
		return protocol.NoteCommentThread{}, apiErr
	}
	if th, ok := findThreadByID(threads, parentID); ok {
		return th, nil
	}
	return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeNotFound, "comment thread not found")
}

// CommentResolve marks an inline comment thread resolved or reopens it.
func (n *Service) CommentResolve(ctx context.Context, req protocol.NoteCommentResolveInput) (protocol.NoteCommentThread, *protocol.ApiError) {
	noteID := strings.TrimSpace(string(req.ID))
	commentID := strings.TrimSpace(string(req.CommentId))
	if noteID == "" || commentID == "" {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "id and commentId are required")
	}
	existing, err := n.sql.Note.GetComment(ctx, commentID)
	if err != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil || existing.NoteID != noteID || existing.ParentID != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeNotFound, "comment thread not found")
	}
	st := protocol.NoteCommentStatusOpen
	var resolvedBy *string
	if req.Resolved {
		st = protocol.NoteCommentStatusResolved
		_, name, _ := resolveCommentAuthor(ctx, nil, nil, nil)
		resolvedBy = &name
	}
	now := n.nowMS()
	if err := n.sql.Note.SetCommentStatus(ctx, noteID, commentID, st, now, resolvedBy); err != nil {
		return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	n.notifyChange(noteID)
	threads, apiErr := n.CommentList(ctx, protocol.NoteCommentListInput{ID: protocol.NoteId(noteID)})
	if apiErr != nil {
		return protocol.NoteCommentThread{}, apiErr
	}
	if th, ok := findThreadByID(threads, commentID); ok {
		return th, nil
	}
	return protocol.NoteCommentThread{}, protocol.NewApiError(protocol.BizCodeNotFound, "comment thread not found")
}

// CommentDelete deletes an inline comment thread and all of its replies.
func (n *Service) CommentDelete(ctx context.Context, req protocol.NoteCommentDeleteInput) *protocol.ApiError {
	noteID := strings.TrimSpace(string(req.ID))
	commentID := strings.TrimSpace(string(req.CommentId))
	if noteID == "" || commentID == "" {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "id and commentId are required")
	}
	if err := n.sql.Note.DeleteCommentThread(ctx, noteID, commentID); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	n.notifyChange(noteID)
	return nil
}

package board

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) beginBodyCommentDraft(
	s *shell.Shell,
	ex *boardExtraState,
	blockID string,
	startOffset, endOffset uint32,
	quote string,
) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.bodyCommentDraft = &blockeditor.PendingCommentDraft{
		BlockID:     blockID,
		StartOffset: startOffset,
		EndOffset:   endOffset,
		Quote:       strings.TrimSpace(quote),
	}
	ext.bodyCommentRailOpen = true
	ext.bodyCommentRailTab = blockeditor.CommentRailTabComments
	ext.bodyCommentDraftSig.Set("")
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) submitBodyCommentDraft(
	s *shell.Shell,
	ex *boardExtraState,
	bodyID protocol.NoteId,
	draft blockeditor.PendingCommentDraft,
	body string,
) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	if s == nil || s.Bridge == nil || bodyID == "" {
		return
	}
	created, err := shell.CallRPC[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentCreate, protocol.NoteCommentCreateInput{
		ID:          bodyID,
		BlockId:     draft.BlockID,
		StartOffset: draft.StartOffset,
		EndOffset:   draft.EndOffset,
		Quote:       draft.Quote,
		Body:        body,
	})
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if err != nil || created.ID == "" {
		pg.extraMu.Unlock()
		ext.bodyCommentDraftSig.Set(body)
		s.NotifyError(locales.BoardCommentFailed(), err)
		return
	}
	ext.bodyComments[bodyID] = append(ext.bodyComments[bodyID], created)
	ext.bodyCommentDraft = nil
	ext.bodyActiveCommentID = string(created.ID)
	ext.bodyCommentRailOpen = true
	ext.bodyCommentRailTab = blockeditor.CommentRailTabComments
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) replyBodyComment(
	s *shell.Shell,
	ex *boardExtraState,
	bodyID protocol.NoteId,
	commentID, body string,
) {
	body = strings.TrimSpace(body)
	if body == "" || commentID == "" {
		return
	}
	if s == nil || s.Bridge == nil || bodyID == "" {
		return
	}
	updated, err := shell.CallRPC[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentReply, protocol.NoteCommentReplyInput{
		ID:        bodyID,
		CommentId: protocol.NoteCommentId(commentID),
		Body:      body,
	})
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if err != nil || updated.ID == "" {
		pg.extraMu.Unlock()
		ext.bodyCommentReplySig.Set(body)
		s.NotifyError(locales.BoardCommentFailed(), err)
		return
	}
	list := ext.bodyComments[bodyID]
	for i := range list {
		if string(list[i].ID) == commentID {
			list[i] = updated
			break
		}
	}
	ext.bodyComments[bodyID] = list
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) resolveBodyComment(
	s *shell.Shell,
	ex *boardExtraState,
	bodyID protocol.NoteId,
	commentID string,
	resolved bool,
) {
	if commentID == "" {
		return
	}
	if s == nil || s.Bridge == nil || bodyID == "" {
		return
	}
	updated, err := shell.CallRPC[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentResolve, protocol.NoteCommentResolveInput{
		ID:        bodyID,
		CommentId: protocol.NoteCommentId(commentID),
		Resolved:  resolved,
	})
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if err != nil || updated.ID == "" {
		pg.extraMu.Unlock()

		s.NotifyError(locales.BoardCommentFailed(), err)
		return
	}
	list := ext.bodyComments[bodyID]
	for i := range list {
		if string(list[i].ID) == commentID {
			list[i] = updated
			break
		}
	}
	ext.bodyComments[bodyID] = list
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) deleteBodyComment(
	s *shell.Shell,
	ex *boardExtraState,
	bodyID protocol.NoteId,
	commentID string,
) {
	if commentID == "" {
		return
	}
	if s != nil && s.Bridge != nil && bodyID != "" {
		_, err := s.Bridge.CallRaw(context.Background(), protocol.EndpointNoteCommentDelete.Op(), protocol.NoteCommentDeleteInput{
			ID:        bodyID,
			CommentId: protocol.NoteCommentId(commentID),
		})
		if err != nil {
			s.NotifyError(locales.BoardCommentFailed(), err)
			return
		}
	}
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	list := ext.bodyComments[bodyID]
	kept := make([]protocol.NoteCommentThread, 0, len(list))
	for _, th := range list {
		if string(th.ID) != commentID {
			kept = append(kept, th)
		}
	}
	ext.bodyComments[bodyID] = kept
	if ext.bodyActiveCommentID == commentID {
		ext.bodyActiveCommentID = ""
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func mutateTableInTree(blocks []protocol.DocBlock, blockID, op string, a, b int32, text *string) []protocol.DocBlock {
	return note.ReplaceBlockByID(blocks, blockID, func(cur *protocol.DocBlock) protocol.DocBlock {
		cp := *cur
		if cp.Kind.Table == nil {
			return cp
		}
		tbl := *cp.Kind.Table
		headers := append([]string(nil), tbl.Headers...)
		rows := make([][]string, len(tbl.Rows))
		for r := range tbl.Rows {
			rows[r] = append([]string(nil), tbl.Rows[r]...)
		}
		val := ""
		if text != nil {
			val = *text
		}
		switch op {
		case "setHeader":
			if int(a) >= 0 && int(a) < len(headers) {
				headers[a] = val
			}
		case "setCell":
			if int(a) >= 0 && int(a) < len(rows) && int(b) >= 0 && int(b) < len(rows[a]) {
				rows[a][b] = val
			}
		case "addRow":
			rows = append(rows, make([]string, len(headers)))
		case "addCol":
			headers = append(headers, fmt.Sprintf("Col %d", len(headers)+1))
			for r := range rows {
				rows[r] = append(rows[r], "")
			}
		case "deleteRow":
			if len(rows) > 1 && int(a) >= 0 && int(a) < len(rows) {
				rows = append(rows[:a], rows[a+1:]...)
			}
		case "deleteCol":
			if len(headers) > 1 && int(a) >= 0 && int(a) < len(headers) {
				headers = append(headers[:a], headers[a+1:]...)
				for r := range rows {
					if int(a) < len(rows[r]) {
						rows[r] = append(rows[r][:a], rows[r][a+1:]...)
					}
				}
			}
		}
		tbl.Headers = headers
		tbl.Rows = rows
		cp.Kind.Table = &tbl
		return cp
	})
}

func (pg *Page) renderBodyCollabToolbar(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	openComments, openSugs int,
	railOpen bool,
	peers []blockeditor.BlockPresence,
) {
	if openComments == 0 && openSugs == 0 && len(peers) == 0 && !railOpen {
		return
	}
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.End), style.Gap(8)).
		Children(func() {
			if len(peers) > 0 {
				blockeditor.PresenceStrip(p, peers, nil)
			}
			myui.ButtonBase().
				Label("issue-body-comments-toggle").
				Style(
					style.Direction(style.Horizontal),
					style.Height(24),
					style.PaddingX(8),
					style.Gap(5),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					pg.extraMu.Lock()
					e := ensureBoardExtLocked(ex)
					e.bodyCommentRailOpen = !e.bodyCommentRailOpen
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
				}).
				Children(func() {
					design.Icon("chat", 12, p.Muted)
					if openComments > 0 || openSugs == 0 {
						design.Text(fmt.Sprintf("%s · %d", locales.NotesComments(), openComments), design.RoleCaption, p, style.TextColor(p.Ink))
					}
					if openSugs > 0 {
						design.Text(fmt.Sprintf("%s · %d", locales.NotesSuggestions(), openSugs), design.RoleCaption, p, style.TextColor(p.Ink))
					}
				})
		})
}

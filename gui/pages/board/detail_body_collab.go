package board

import (
	"context"
	"fmt"
	"strings"
	"time"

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
	var created protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && bodyID != "" {
		if th, err := shell.CallRPC[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentCreate, protocol.NoteCommentCreateInput{
			ID:          bodyID,
			BlockId:     draft.BlockID,
			StartOffset: draft.StartOffset,
			EndOffset:   draft.EndOffset,
			Quote:       draft.Quote,
			Body:        body,
		}); err == nil && th.ID != "" {
			created = th
			rpcOK = true
		}
	}

	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if !rpcOK {
		ext.bodyNextCommentSeq++
		now := time.Now().UnixMilli()
		created = protocol.NoteCommentThread{
			ID:          protocol.NoteCommentId(fmt.Sprintf("iss-body-cmt-%d", ext.bodyNextCommentSeq)),
			NoteId:      bodyID,
			BlockId:     draft.BlockID,
			Quote:       draft.Quote,
			StartOffset: draft.StartOffset,
			EndOffset:   draft.EndOffset,
			AuthorId:    "user",
			AuthorName:  "User",
			AuthorKind:  protocol.ActorRefKindUser,
			Body:        body,
			Status:      protocol.NoteCommentStatusOpen,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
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
	var updated protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && bodyID != "" {
		if th, err := shell.CallRPC[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentReply, protocol.NoteCommentReplyInput{
			ID:        bodyID,
			CommentId: protocol.NoteCommentId(commentID),
			Body:      body,
		}); err == nil && th.ID != "" {
			updated = th
			rpcOK = true
		}
	}
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	list := ext.bodyComments[bodyID]
	for i := range list {
		if string(list[i].ID) == commentID {
			if rpcOK {
				list[i] = updated
			} else {
				ext.bodyNextCommentSeq++
				now := time.Now().UnixMilli()
				list[i].Replies = append(list[i].Replies, protocol.NoteCommentReply{
					ID:         protocol.NoteCommentId(fmt.Sprintf("iss-body-rep-%d", ext.bodyNextCommentSeq)),
					AuthorId:   "user",
					AuthorName: "User",
					AuthorKind: protocol.ActorRefKindUser,
					Body:       body,
					CreatedAt:  now,
				})
				list[i].UpdatedAt = now
			}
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
	var updated protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && bodyID != "" {
		if th, err := shell.CallRPC[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentResolve, protocol.NoteCommentResolveInput{
			ID:        bodyID,
			CommentId: protocol.NoteCommentId(commentID),
			Resolved:  resolved,
		}); err == nil && th.ID != "" {
			updated = th
			rpcOK = true
		}
	}
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	list := ext.bodyComments[bodyID]
	for i := range list {
		if string(list[i].ID) == commentID {
			if rpcOK {
				list[i] = updated
			} else if resolved {
				list[i].Status = protocol.NoteCommentStatusResolved
			} else {
				list[i].Status = protocol.NoteCommentStatusOpen
			}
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
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointNoteCommentDelete.Op(), protocol.NoteCommentDeleteInput{
			ID:        bodyID,
			CommentId: protocol.NoteCommentId(commentID),
		})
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

func splitBlockInTree(blocks []protocol.DocBlock, blockID, beforeText, afterText string) ([]protocol.DocBlock, string) {
	updated := updateBlockTextInTree(blocks, blockID, beforeText)
	nextBlk := blockeditor.DefaultBlockForKind(protocol.BlockKindTypeProse)
	nextBlk.ID = fmt.Sprintf("blk_%d", time.Now().UnixNano()%1_000_000)
	if ptr := nextBlk.Kind.PrimaryTextPtr(); ptr != nil {
		*ptr = afterText
	}
	return insertBlockAfterInTree(updated, blockID, nextBlk), nextBlk.ID
}

func mergeBackwardInTree(blocks []protocol.DocBlock, blockID, currentText string) ([]protocol.DocBlock, string, int, bool) {
	prevID, ok := note.NeighborBlockID(blocks, blockID, true)
	if !ok || prevID == "" {
		return blocks, "", 0, false
	}
	prevBlk := note.FindBlock(blocks, prevID)
	if prevBlk == nil {
		return blocks, "", 0, false
	}
	prevTxt, hasTxt := prevBlk.Kind.PrimaryText()
	if !hasTxt {
		return blocks, "", 0, false
	}
	caret := len([]rune(prevTxt))
	merged := updateBlockTextInTree(blocks, prevID, prevTxt+currentText)
	merged = deleteBlockFromTree(merged, blockID)
	return merged, prevID, caret, true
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
					total := openComments + openSugs
					if total > 0 {
						design.Text(fmt.Sprintf("%s · %d", locales.NotesComments(), total), design.RoleCaption, p, style.TextColor(p.Ink), style.FontFeatures("tnum"))
					} else {
						design.Text(locales.NotesComments(), design.RoleCaption, p, style.TextColor(p.Muted))
					}
				})
		})
}

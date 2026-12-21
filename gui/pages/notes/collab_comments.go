package notes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type noteCollabBundle struct {
	comments  []protocol.NoteCommentThread
	cErr      error
	presences []protocol.NotePresence
	pErr      error
	sugs      []protocol.Suggestion
	sErr      error
	fetched   bool
}

func fetchNoteCollabBundle(s *state.App, noteID string) noteCollabBundle {
	if s == nil || s.Bridge == nil || strings.TrimSpace(noteID) == "" {
		return noteCollabBundle{}
	}
	nid := protocol.NoteId(noteID)
	comments, cErr := s.Bridge.Call(context.Background(), protocol.OpNoteCommentList, protocol.NoteCommentListInput{ID: nid})
	presences, pErr := s.Bridge.Call(context.Background(), protocol.OpNotePresenceList, protocol.NotePresenceFollowRequest{ID: nid})
	sugs, sErr := s.Bridge.Call(context.Background(), protocol.OpNoteSuggestionList, protocol.NoteSuggestionListInput{ID: nid})
	return noteCollabBundle{
		comments:  comments,
		cErr:      cErr,
		presences: presences,
		pErr:      pErr,
		sugs:      sugs,
		sErr:      sErr,
		fetched:   true,
	}
}

func (st *Page) applyNoteCollabBundle(noteID string, b noteCollabBundle) {
	if !b.fetched {
		return
	}
	ux := st.uxLocked()
	if b.cErr == nil {
		ux.CommentsByNote[noteID] = b.comments
	}
	if b.pErr == nil {
		ux.RemotePresences[noteID] = b.presences
	} else {
		delete(ux.RemotePresences, noteID)
	}
	if b.sErr == nil {
		st.mergeServerSuggestionsLocked(noteID, b.sugs)
	}
}

func suggestionItemFromProtocol(noteID string, sg protocol.Suggestion) noteSuggestionItem {
	cp := sg
	status := "pending"
	switch sg.Status {
	case protocol.SuggestionStatusAccepted:
		status = "accepted"
	case protocol.SuggestionStatusRejected:
		status = "rejected"
	}
	var blockKey, afterText, summary string
	if sg.Change.Target != nil {
		blockKey = *sg.Change.Target
	}
	if sg.Change.Content != nil {
		afterText = *sg.Change.Content
	}
	if sg.Change.Summary != nil {
		summary = *sg.Change.Summary
	}
	return noteSuggestionItem{
		NoteID:    noteID,
		ID:        string(sg.ID),
		Author:    sg.Author,
		Path:      sg.Path,
		BlockKey:  blockKey,
		Summary:   summary,
		AfterText: afterText,
		Status:    status,
		Server:    true,
		Raw:       &cp,
	}
}

func (st *Page) mergeServerSuggestionsLocked(noteID string, sugs []protocol.Suggestion) {
	serverIDs := make(map[string]bool, len(sugs))
	merged := make([]noteSuggestionItem, 0, len(st.Suggestions)+len(sugs))
	for _, sg := range sugs {
		serverIDs[string(sg.ID)] = true
		merged = append(merged, suggestionItemFromProtocol(noteID, sg))
	}
	for _, existing := range st.Suggestions {
		if existing.NoteID == noteID && (existing.Server || serverIDs[existing.ID]) {
			continue
		}
		merged = append(merged, existing)
	}
	st.Suggestions = merged
}

func (st *Page) fetchNoteCollabData(s *state.App, noteID string) {
	st.applyNoteCollabBundle(noteID, fetchNoteCollabBundle(s, noteID))
}

func (st *Page) commentsForNoteLocked(noteID string) []protocol.NoteCommentThread {
	if noteID == "" {
		return nil
	}
	return append([]protocol.NoteCommentThread(nil), st.uxLocked().CommentsByNote[noteID]...)
}

func (st *Page) openCommentCountLocked(noteID string) int {
	n := 0
	for _, th := range st.uxLocked().CommentsByNote[noteID] {
		if th.Status == protocol.NoteCommentStatusOpen {
			n++
		}
	}
	return n
}

func (st *Page) activeProtocolSuggestionsLocked(noteID string) []protocol.Suggestion {
	var out []protocol.Suggestion
	for _, item := range st.Suggestions {
		if item.NoteID != noteID || (st.ServerSynced && !item.Server && item.ID == "sug-1") {
			continue
		}
		if item.Status != "pending" {
			continue
		}
		if item.Raw != nil {
			cp := *item.Raw
			cp.Status = protocol.SuggestionStatusOpen
			out = append(out, cp)
			continue
		}
		target := item.BlockKey
		after := item.AfterText
		summary := item.Summary
		out = append(out, protocol.Suggestion{
			ID:     protocol.SuggestionId(item.ID),
			NoteId: protocol.NoteId(noteID),
			Path:   item.Path,
			Author: item.Author,
			Status: protocol.SuggestionStatusOpen,
			Change: protocol.SuggestionChange{
				Target:  &target,
				Content: &after,
				Summary: &summary,
			},
		})
	}
	return out
}

func (st *Page) documentPresencesLocked(noteID string, blocks []protocol.DocBlock) []bizblock.BlockPresence {
	if len(blocks) == 0 {
		return nil
	}
	var out []bizblock.BlockPresence
	seen := make(map[string]bool)
	ux := st.uxLocked()

	now := time.Now().UnixMilli()
	for _, pr := range ux.RemotePresences[noteID] {
		if pr.UpdatedAt <= 0 || now-pr.UpdatedAt > note.DefaultPresenceTTLMS {
			continue
		}
		if pr.ID == "" || pr.ID == "human-1" || seen[pr.ID] {
			continue
		}
		var blockID string
		if pr.NodeId != nil && strings.TrimSpace(*pr.NodeId) != "" && note.FindBlock(blocks, *pr.NodeId) != nil {
			blockID = strings.TrimSpace(*pr.NodeId)
		}
		colHex := ""
		if pr.Color != nil {
			colHex = *pr.Color
		}
		seen[pr.ID] = true
		out = append(out, bizblock.BlockPresence{
			BlockID:   blockID,
			ActorID:   pr.ID,
			Name:      pr.Name,
			IsAgent:   strings.HasPrefix(pr.ID, "agent"),
			ColorHex:  colHex,
			Offset:    pr.Offset,
			EndOffset: pr.EndOffset,
		})
	}

	return out
}

func (st *Page) beginInlineCommentDraft(s *state.App, noteID, blockID string, startOffset, endOffset uint32, quote string) {
	_ = noteID
	ux := st.uxLocked()
	st.dismissNoteDrawersLocked()
	ux.CommentDraft = &bizblock.PendingCommentDraft{
		BlockID:     blockID,
		StartOffset: startOffset,
		EndOffset:   endOffset,
		Quote:       strings.TrimSpace(quote),
	}
	ux.OutlineHidden = false
	ux.RailTab = bizblock.CommentRailTabComments
	ux.CommentDraftText.Set("")
	s.BumpLocal(st.overlayRev, st.chromeRev)
}

func (st *Page) submitInlineCommentDraftRPC(s *state.App, noteID string, draft bizblock.PendingCommentDraft, body string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	var created protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && noteID != "" {
		if th, err := s.Bridge.Call(context.Background(), protocol.OpNoteCommentCreate, protocol.NoteCommentCreateInput{
			ID:          protocol.NoteId(noteID),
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

	ux := st.uxLocked()
	if !rpcOK {
		ux.NextCommentSeq++
		now := time.Now().UnixMilli()
		created = protocol.NoteCommentThread{
			ID:          protocol.NoteCommentId(fmt.Sprintf("cmt-local-%d", ux.NextCommentSeq)),
			NoteId:      protocol.NoteId(noteID),
			BlockId:     draft.BlockID,
			Quote:       draft.Quote,
			StartOffset: draft.StartOffset,
			EndOffset:   draft.EndOffset,
			AuthorId:    "user",
			AuthorName:  "你",
			AuthorKind:  protocol.ActorRefKindUser,
			Body:        body,
			Status:      protocol.NoteCommentStatusOpen,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	}
	ux.CommentsByNote[noteID] = append(ux.CommentsByNote[noteID], created)
	ux.CommentDraft = nil
	ux.ActiveCommentID = string(created.ID)
	ux.RailTab = bizblock.CommentRailTabComments
	ux.OutlineHidden = false

	st.bumpBlock(s, draft.BlockID)
	s.BumpLocal(st.overlayRev, st.chromeRev)
}

func (st *Page) replyInlineCommentRPC(s *state.App, noteID, commentID, body string) {
	body = strings.TrimSpace(body)
	if body == "" || commentID == "" {
		return
	}
	var updated protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && noteID != "" {
		if th, err := s.Bridge.Call(context.Background(), protocol.OpNoteCommentReply, protocol.NoteCommentReplyInput{
			ID:        protocol.NoteId(noteID),
			CommentId: protocol.NoteCommentId(commentID),
			Body:      body,
		}); err == nil && th.ID != "" {
			updated = th
			rpcOK = true
		}
	}

	ux := st.uxLocked()
	list := ux.CommentsByNote[noteID]
	for i := range list {
		if string(list[i].ID) == commentID {
			if rpcOK {
				list[i] = updated
			} else {
				ux.NextCommentSeq++
				now := time.Now().UnixMilli()
				list[i].Replies = append(list[i].Replies, protocol.NoteCommentReply{
					ID:         protocol.NoteCommentId(fmt.Sprintf("rep-local-%d", ux.NextCommentSeq)),
					AuthorId:   "user",
					AuthorName: "你",
					AuthorKind: protocol.ActorRefKindUser,
					Body:       body,
					CreatedAt:  now,
				})
				list[i].UpdatedAt = now
			}
			break
		}
	}
	ux.CommentsByNote[noteID] = list
	st.bumpOverlay(s)
}

func (st *Page) resolveInlineCommentRPC(s *state.App, noteID, commentID string, resolved bool) {
	if commentID == "" {
		return
	}
	var updated protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && noteID != "" {
		if th, err := s.Bridge.Call(context.Background(), protocol.OpNoteCommentResolve, protocol.NoteCommentResolveInput{
			ID:        protocol.NoteId(noteID),
			CommentId: protocol.NoteCommentId(commentID),
			Resolved:  resolved,
		}); err == nil && th.ID != "" {
			updated = th
			rpcOK = true
		}
	}

	var targetBlockID string
	ux := st.uxLocked()
	list := ux.CommentsByNote[noteID]
	for i := range list {
		if string(list[i].ID) == commentID {
			targetBlockID = list[i].BlockId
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
	ux.CommentsByNote[noteID] = list

	if targetBlockID != "" {
		st.bumpBlock(s, targetBlockID)
	} else {
		st.bumpAllMountedBlocks(s)
	}
	s.BumpLocal(st.overlayRev, st.chromeRev)
}

func (st *Page) deleteInlineCommentRPC(s *state.App, noteID, commentID string) {
	if commentID == "" {
		return
	}
	if s != nil && s.Bridge != nil && noteID != "" {
		_ = s.Bridge.CallVoid(context.Background(), protocol.OpNoteCommentDelete, protocol.NoteCommentDeleteInput{
			ID:        protocol.NoteId(noteID),
			CommentId: protocol.NoteCommentId(commentID),
		})
	}
	var targetBlockID string
	ux := st.uxLocked()
	list := ux.CommentsByNote[noteID]
	kept := make([]protocol.NoteCommentThread, 0, len(list))
	for _, th := range list {
		if string(th.ID) == commentID {
			targetBlockID = th.BlockId
			continue
		}
		kept = append(kept, th)
	}
	ux.CommentsByNote[noteID] = kept
	if ux.ActiveCommentID == commentID {
		ux.ActiveCommentID = ""
	}

	if targetBlockID != "" {
		st.bumpBlock(s, targetBlockID)
	}
	s.BumpLocal(st.overlayRev, st.chromeRev)
}

func (st *Page) selectInlineComment(s *state.App, noteID, commentID string) {
	ux := st.uxLocked()
	hadDrawer := st.HistoryOpen || st.FilesDrawerOpen
	st.dismissNoteDrawersLocked()
	prevID := ux.ActiveCommentID
	ux.ActiveCommentID = commentID
	ux.OutlineHidden = false
	var prevBlock, nextBlock string
	for _, th := range ux.CommentsByNote[noteID] {
		if string(th.ID) == prevID {
			prevBlock = th.BlockId
		}
		if string(th.ID) == commentID {
			nextBlock = th.BlockId
			if th.Status == protocol.NoteCommentStatusResolved {
				ux.RailTab = bizblock.CommentRailTabResolved
			} else {
				ux.RailTab = bizblock.CommentRailTabComments
			}
		}
	}

	if nextBlock != "" {
		st.scrollToDocBlock(nextBlock)
	}
	st.bumpBlock(s, prevBlock, nextBlock)
	if hadDrawer {
		s.BumpLocal(st.overlayRev, st.chromeRev)
	} else {
		st.bumpOverlay(s)
	}
}

func (st *Page) handleEditorSelectionChange(s *state.App, noteID, blockID string, startOffset, endOffset uint32) {
	now := time.Now().UnixMilli()
	ux := st.uxLocked()
	ux.CaretOffsetByBlock[blockID] = int(endOffset)
	sameRange := ux.LastSelBlockID == blockID && ux.LastSelStart == startOffset && ux.LastSelEnd == endOffset
	throttled := ux.LastSelStart == ux.LastSelEnd && now-ux.LastSelPresenceMs < 350 && endOffset == startOffset && ux.LastSelBlockID == blockID
	if sameRange || throttled {
		return
	}
	hadRange := ux.LastSelStart != ux.LastSelEnd
	ux.LastSelPresenceMs = now
	ux.LastSelBlockID = blockID
	ux.LastSelStart = startOffset
	ux.LastSelEnd = endOffset
	st.LastPresenceBlock = blockID
	if hadRange || startOffset != endOffset {
		st.bumpOverlay(s)
	}

	if s == nil || s.Bridge == nil || noteID == "" {
		return
	}
	color := "#4D7A2A"
	status := "editing"
	sOff, eOff := startOffset, endOffset
	kind := protocol.NotePresenceKindCursor
	if eOff > sOff {
		kind = protocol.NotePresenceKindSelection
	}
	s.CallOpVoid(st.ensureTasksLocked(), "notes-sel-presence-"+noteID, 10*time.Second, protocol.OpNotePresenceUpdate, protocol.NotePresenceUpdateRequest{
		ID: protocol.NoteId(noteID),
		Presence: &protocol.NotePresence{
			ID:        "human-1",
			Name:      "你",
			Color:     &color,
			Kind:      kind,
			NodeId:    &blockID,
			Offset:    &sOff,
			EndOffset: &eOff,
			Status:    &status,
			UpdatedAt: now,
		},
	}, nil)
}

func collectDocOutline(blocks []protocol.DocBlock) []noteOutlineItem {
	var out []noteOutlineItem
	var walk func(list []protocol.DocBlock)
	walk = func(list []protocol.DocBlock) {
		for _, blk := range list {
			if blk.Kind.Type == protocol.BlockKindTypeHeading && blk.Kind.Heading != nil && strings.TrimSpace(blk.Kind.Heading.Text) != "" {
				lvl := max(int(blk.Kind.Heading.Level)-1, 0)
				out = append(out, noteOutlineItem{
					ID:    blk.ID,
					Title: blk.Kind.Heading.Text,
					Level: lvl,
				})
			}
			if blk.Children != nil && len(*blk.Children) > 0 {
				walk(*blk.Children)
			}
		}
	}
	walk(blocks)
	return out
}

func (st *Page) scrollToDocBlock(blockID string) {
	if st == nil || st.docScroll == nil || blockID == "" {
		return
	}
	boundsReg := st.uxLocked().BlockBounds
	if boundsReg == nil {
		return
	}
	if rect, ok := boundsReg.Bounds(blockID); ok {
		targetY := max(st.docScroll.Y()+rect.Y-88, 0)
		st.docScroll.ScrollTo(0, targetY)
	}
}

func (st *Page) renderNotesCollabRail(
	p design.Palette,
	s *state.App,
	activeEntry noteEntry,
	docBlocks []protocol.DocBlock,
	outline []noteOutlineItem,
	activeOutline string,
) {
	ux := st.uxLocked()
	if ux.OutlineHidden {
		return
	}
	tab := ux.RailTab
	comments := st.commentsForNoteLocked(activeEntry.ID)
	sugs := st.activeProtocolSuggestionsLocked(activeEntry.ID)
	peers := st.documentPresencesLocked(activeEntry.ID, docBlocks)
	activeCommentID := ux.ActiveCommentID
	activeSugID := ux.ActiveSuggestionID
	var draftCopy *bizblock.PendingCommentDraft
	if ux.CommentDraft != nil {
		cp := *ux.CommentDraft
		draftCopy = &cp
	}
	draftSig := ux.CommentDraftText
	replySig := ux.CommentReplyText
	var commentSelection func()
	if id := ux.LastSelBlockID; id != "" && id == st.EditingBlockID && ux.LastSelStart != ux.LastSelEnd && draftCopy == nil {
		start, end := min(ux.LastSelStart, ux.LastSelEnd), max(ux.LastSelStart, ux.LastSelEnd)
		runes := []rune(st.EditDraft.Peek())
		if int(end) <= len(runes) {
			quote := string(runes[start:end])
			commentSelection = func() { st.beginInlineCommentDraft(s, activeEntry.ID, id, start, end, quote) }
		}
	}
	hasAgentOrig := st.LastAgentOrig != ""

	if tab == "" {
		tab = bizblock.CommentRailTabOutline
	}
	outlineItems := make([]bizblock.CommentOutlineItem, 0, len(outline))
	for _, it := range outline {
		outlineItems = append(outlineItems, bizblock.CommentOutlineItem{
			ID:    it.ID,
			Title: it.Title,
			Level: it.Level,
		})
	}

	bizblock.CommentRail(p, bizblock.CommentRailProps{
		ActiveTab: tab, OnCommentSelection: commentSelection,
		ShowOutlineTab:     true,
		Width:              notesCommentWidth,
		Peers:              peers,
		Comments:           comments,
		ActiveCommentID:    activeCommentID,
		Draft:              draftCopy,
		DraftText:          draftSig,
		ReplyText:          replySig,
		Suggestions:        sugs,
		ActiveSuggestionID: activeSugID,
		Outline:            outlineItems,
		ActiveOutlineID:    activeOutline,
		ScrollState:        s.ScrollState("notes:comment-rail:" + activeEntry.ID + ":" + string(tab)),
		NowMs:              time.Now().UnixMilli(),
		OutlineFooter: func() {
			if hasAgentOrig {
				myui.ButtonBase().Label("notes-undo-origin").
					Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() { st.undoOriginRPC(s, activeEntry.ID) }).
					Children(func() {
						design.Icon("undo", 11, p.Faint)
						design.Text(locales.NotesUndoAiOrigin(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
					})
			}
			myui.ButtonBase().Label("notes-tab-markdown").
				Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					st.ActiveTab = notesTabMarkdown
					st.bump(s)
				}).
				Children(func() {
					design.Icon("thread", 11, p.Faint)
					design.Text(locales.NotesMarkdownView(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
		},
		OnTabChange: func(next bizblock.CommentRailTab) {
			st.uxLocked().RailTab = next
			st.bumpOverlay(s)
		},
		OnSubmitDraft: func(draft bizblock.PendingCommentDraft, body string) {
			st.submitInlineCommentDraftRPC(s, activeEntry.ID, draft, body)
		},
		OnCancelDraft: func() {
			st.uxLocked().CommentDraft = nil
			st.bumpOverlay(s)
		},
		OnSelectComment: func(commentID string) {
			st.selectInlineComment(s, activeEntry.ID, commentID)
		},
		OnReplyComment: func(commentID, body string) {
			st.replyInlineCommentRPC(s, activeEntry.ID, commentID, body)
		},
		OnResolveComment: func(commentID string, resolved bool) {
			st.resolveInlineCommentRPC(s, activeEntry.ID, commentID, resolved)
		},
		OnDeleteComment: func(commentID string) {
			st.deleteInlineCommentRPC(s, activeEntry.ID, commentID)
		},
		OnSelectSuggestion: func(sugID string) {
			st.uxLocked().ActiveSuggestionID = sugID
			var targetBlock string
			for _, sg := range st.activeProtocolSuggestionsLocked(activeEntry.ID) {
				if string(sg.ID) == sugID && sg.Change.Target != nil {
					targetBlock = *sg.Change.Target
					break
				}
			}
			if targetBlock != "" {
				st.scrollToDocBlock(targetBlock)
			}
			st.bumpOverlay(s)
		},
		OnAcceptSuggestion: func(sugID string) {
			st.resolveSuggestionRPC(s, activeEntry.ID, sugID, true)
		},
		OnRejectSuggestion: func(sugID string) {
			st.resolveSuggestionRPC(s, activeEntry.ID, sugID, false)
		},
		OnSelectOutline: func(outlineID string) {
			st.ActiveOutline = outlineID
			st.scrollToDocBlock(outlineID)
			st.emitPresenceAsync(s, activeEntry.ID, outlineID, "reading")
			st.bumpOverlay(s)
		},
		OnPeerClick: func(peer bizblock.BlockPresence) {
			if peer.BlockID != "" {
				st.scrollToDocBlock(peer.BlockID)
			}
		},
	})
}

func (st *Page) renderNotesDocBacklinksFooter(p design.Palette, s *state.App, activeEntry noteEntry) {
	backlinks := st.resolveNoteBacklinks(s, activeEntry.ID, activeEntry.Title)
	if len(backlinks) == 0 {
		return
	}
	myui.Column().
		Label("notes-doc-backlinks-footer").
		Style(
			style.Width(style.Percent(100)),
			style.PaddingTop(14),
			style.MarginTop(8),
			style.Gap(6),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Text(fmt.Sprintf("%s · %d", locales.NotesBacklinks(), len(backlinks)), design.RoleCaption, p, style.TextColor(p.Faint), style.FontFeatures("tnum"))
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, bl := range backlinks {
					cur := bl
					icon := "notes"
					label := cur.Title
					switch cur.Kind {
					case noteBacklinkIssue:
						icon = "board"
						if cur.Number > 0 {
							label = fmt.Sprintf("#%d %s", cur.Number, cur.Title)
						}
					case noteBacklinkSession:
						icon = "thread"
					}
					myui.ButtonBase().
						Label("notes-doc-backlink-"+string(cur.Kind)+"-"+cur.ID).
						Style(
							style.Direction(style.Horizontal),
							style.Height(24),
							style.PaddingX(8),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.SM),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() { st.navigateToNoteBacklink(s, cur) }).
						Children(func() {
							design.Icon(icon, 11, p.Muted)
							design.Ellipsis(label, design.RoleCaption, p, style.MaxWidth(240), style.TextColor(p.Ink))
						})
				}
			})
		})
}

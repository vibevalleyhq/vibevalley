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
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) fetchNoteCollabData(s *shell.Shell, noteID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(noteID) == "" {
		return
	}
	nid := protocol.NoteId(noteID)
	comments, cErr := shell.CallServer[[]protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentList, protocol.NoteCommentListInput{ID: nid})
	presences, pErr := shell.CallServer[[]protocol.NotePresence](context.Background(), s, protocol.EndpointNotePresenceList, protocol.NotePresenceFollowRequest{ID: nid})
	sugs, sErr := shell.CallServer[[]protocol.Suggestion](context.Background(), s, protocol.EndpointNoteSuggestionList, protocol.NoteSuggestionListInput{ID: nid})

	st.mu.Lock()
	ux := st.uxLocked()
	if cErr == nil {
		ux.CommentsByNote[noteID] = comments
	}
	if pErr == nil {
		ux.RemotePresences[noteID] = presences
	} else {
		delete(ux.RemotePresences, noteID)
	}
	if sErr == nil {
		ux.ServerSuggestions[noteID] = sugs
	}
	st.mu.Unlock()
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
	ux := st.uxLocked()
	var out []protocol.Suggestion
	seen := make(map[string]bool)
	for _, sg := range ux.ServerSuggestions[noteID] {
		if sg.Status == protocol.SuggestionStatusOpen {
			seen[string(sg.ID)] = true
			out = append(out, sg)
		}
	}
	for _, local := range st.Suggestions {
		if local.NoteID != noteID || st.ServerSynced && local.ID == "sug-1" {
			continue
		}
		if local.Status != "pending" || seen[local.ID] {
			continue
		}
		target := local.BlockKey
		after := local.AfterText
		summary := local.Summary
		out = append(out, protocol.Suggestion{
			ID:     protocol.SuggestionId(local.ID),
			NoteId: protocol.NoteId(noteID),
			Path:   local.Path,
			Author: local.Author,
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

func (st *Page) beginInlineCommentDraft(s *shell.Shell, noteID, blockID string, startOffset, endOffset uint32, quote string) {
	_ = noteID
	st.mu.Lock()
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
	st.mu.Unlock()
	bumpSignal(st.outlineRev)
	st.bumpChrome(s)
}

func (st *Page) submitInlineCommentDraft(s *shell.Shell, noteID string, draft bizblock.PendingCommentDraft, body string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	var created protocol.NoteCommentThread
	var rpcOK bool
	if s != nil && s.Bridge != nil && noteID != "" {
		if th, err := shell.CallServer[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentCreate, protocol.NoteCommentCreateInput{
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

	st.mu.Lock()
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
	st.mu.Unlock()

	st.bumpBlock(s, draft.BlockID)
	bumpSignal(st.outlineRev)
	st.bumpChrome(s)
}

func (st *Page) updateCommentThread(noteID, commentID string, serverThread *protocol.NoteCommentThread, localFallback func(ux *notesUXState, th *protocol.NoteCommentThread)) string {
	var targetBlockID string
	st.mu.Lock()
	ux := st.uxLocked()
	list := ux.CommentsByNote[noteID]
	for i := range list {
		if string(list[i].ID) != commentID {
			continue
		}
		targetBlockID = list[i].BlockId
		if serverThread != nil {
			list[i] = *serverThread
		} else if localFallback != nil {
			localFallback(ux, &list[i])
		}
		break
	}
	ux.CommentsByNote[noteID] = list
	st.mu.Unlock()
	return targetBlockID
}

func (st *Page) replyInlineComment(s *shell.Shell, noteID, commentID, body string) {
	body = strings.TrimSpace(body)
	if body == "" || commentID == "" {
		return
	}
	var updated *protocol.NoteCommentThread
	if s != nil && s.Bridge != nil && noteID != "" {
		if th, err := shell.CallServer[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentReply, protocol.NoteCommentReplyInput{
			ID:        protocol.NoteId(noteID),
			CommentId: protocol.NoteCommentId(commentID),
			Body:      body,
		}); err == nil && th.ID != "" {
			updated = &th
		}
	}
	st.updateCommentThread(noteID, commentID, updated, func(ux *notesUXState, th *protocol.NoteCommentThread) {
		ux.NextCommentSeq++
		now := time.Now().UnixMilli()
		th.Replies = append(th.Replies, protocol.NoteCommentReply{
			ID:         protocol.NoteCommentId(fmt.Sprintf("rep-local-%d", ux.NextCommentSeq)),
			AuthorId:   "user",
			AuthorName: "你",
			AuthorKind: protocol.ActorRefKindUser,
			Body:       body,
			CreatedAt:  now,
		})
		th.UpdatedAt = now
	})
	bumpSignal(st.outlineRev)
}

func (st *Page) resolveInlineComment(s *shell.Shell, noteID, commentID string, resolved bool) {
	if commentID == "" {
		return
	}
	var updated *protocol.NoteCommentThread
	if s != nil && s.Bridge != nil && noteID != "" {
		if th, err := shell.CallServer[protocol.NoteCommentThread](context.Background(), s, protocol.EndpointNoteCommentResolve, protocol.NoteCommentResolveInput{
			ID:        protocol.NoteId(noteID),
			CommentId: protocol.NoteCommentId(commentID),
			Resolved:  resolved,
		}); err == nil && th.ID != "" {
			updated = &th
		}
	}
	targetBlockID := st.updateCommentThread(noteID, commentID, updated, func(_ *notesUXState, th *protocol.NoteCommentThread) {
		if resolved {
			th.Status = protocol.NoteCommentStatusResolved
		} else {
			th.Status = protocol.NoteCommentStatusOpen
		}
	})
	if targetBlockID != "" {
		st.bumpBlock(s, targetBlockID)
	} else {
		st.bumpAllMountedBlocks()
	}
	bumpSignal(st.outlineRev)
	st.bumpChrome(s)
}

func (st *Page) deleteInlineComment(s *shell.Shell, noteID, commentID string) {
	if commentID == "" {
		return
	}
	if s != nil && s.Bridge != nil && noteID != "" {
		_, _ = st.callNote(s, protocol.EndpointNoteCommentDelete.Op(), protocol.NoteCommentDeleteInput{
			ID:        protocol.NoteId(noteID),
			CommentId: protocol.NoteCommentId(commentID),
		})
	}
	var targetBlockID string
	st.mu.Lock()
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
	st.mu.Unlock()

	if targetBlockID != "" {
		st.bumpBlock(s, targetBlockID)
	}
	bumpSignal(st.outlineRev)
	st.bumpChrome(s)
}

func (st *Page) selectInlineComment(s *shell.Shell, noteID, commentID string) {
	st.mu.Lock()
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
	st.mu.Unlock()

	if nextBlock != "" {
		st.scrollToDocBlock(nextBlock)
	}
	st.bumpBlock(s, prevBlock, nextBlock)
	bumpSignal(st.outlineRev)
	if hadDrawer {
		st.bumpChrome(s)
	}
}

func (st *Page) handleEditorSelectionChange(s *shell.Shell, noteID, blockID string, startOffset, endOffset uint32) {
	now := time.Now().UnixMilli()
	st.mu.Lock()
	ux := st.uxLocked()
	ux.CaretOffsetByBlock[blockID] = int(endOffset)
	sameRange := ux.LastSelBlockID == blockID && ux.LastSelStart == startOffset && ux.LastSelEnd == endOffset
	throttled := ux.LastSelStart == ux.LastSelEnd && now-ux.LastSelPresenceMs < 350 && endOffset == startOffset && ux.LastSelBlockID == blockID
	if sameRange || throttled {
		st.mu.Unlock()
		return
	}
	hadRange := ux.LastSelStart != ux.LastSelEnd
	ux.LastSelPresenceMs = now
	ux.LastSelBlockID = blockID
	ux.LastSelStart = startOffset
	ux.LastSelEnd = endOffset
	st.LastPresenceBlock = blockID
	st.mu.Unlock()
	if hadRange || startOffset != endOffset {
		bumpSignal(st.outlineRev)
	}

	if s == nil || s.Bridge == nil || noteID == "" {
		return
	}
	send := func() {
		color := "#4D7A2A"
		status := "editing"
		sOff, eOff := startOffset, endOffset
		kind := protocol.NotePresenceKindCursor
		if eOff > sOff {
			kind = protocol.NotePresenceKindSelection
		}
		_, _ = st.callNote(s, protocol.EndpointNotePresenceUpdate.Op(), protocol.NotePresenceUpdateRequest{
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
		})
	}
	if platform.IsAppRunning() {
		st.mu.Lock()
		tg := st.ensureTasksLocked()
		st.mu.Unlock()
		tg.Go("notes-sel-presence-"+noteID, func(_ context.Context) { send() })
		return
	}
	send()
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
	st.mu.Lock()
	boundsReg := st.uxLocked().BlockBounds
	st.mu.Unlock()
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
	s *shell.Shell,
	activeEntry noteEntry,
	docBlocks []protocol.DocBlock,
	outline []noteOutlineItem,
	activeOutline string,
) {
	st.mu.Lock()
	ux := st.uxLocked()
	if ux.OutlineHidden {
		st.mu.Unlock()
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
	st.mu.Unlock()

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
					OnClick(func() { st.undoOrigin(s, activeEntry.ID) }).
					Children(func() {
						design.Icon("undo", 11, p.Faint)
						design.Text(locales.NotesUndoAiOrigin(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
					})
			}
			myui.ButtonBase().Label("notes-tab-markdown").
				Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabMarkdown
					st.mu.Unlock()
					st.markViewDirty(s)
				}).
				Children(func() {
					design.Icon("thread", 11, p.Faint)
					design.Text(locales.NotesMarkdownView(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
		},
		OnTabChange: func(next bizblock.CommentRailTab) {
			st.mu.Lock()
			st.uxLocked().RailTab = next
			st.mu.Unlock()
			bumpSignal(st.outlineRev)
			bumpSignal(st.overlayRev)
		},
		OnSubmitDraft: func(draft bizblock.PendingCommentDraft, body string) {
			st.submitInlineCommentDraft(s, activeEntry.ID, draft, body)
		},
		OnCancelDraft: func() {
			st.mu.Lock()
			st.uxLocked().CommentDraft = nil
			st.mu.Unlock()
			bumpSignal(st.outlineRev)
		},
		OnSelectComment: func(commentID string) {
			st.selectInlineComment(s, activeEntry.ID, commentID)
		},
		OnReplyComment: func(commentID, body string) {
			st.replyInlineComment(s, activeEntry.ID, commentID, body)
		},
		OnResolveComment: func(commentID string, resolved bool) {
			st.resolveInlineComment(s, activeEntry.ID, commentID, resolved)
		},
		OnDeleteComment: func(commentID string) {
			st.deleteInlineComment(s, activeEntry.ID, commentID)
		},
		OnSelectSuggestion: func(sugID string) {
			st.mu.Lock()
			st.uxLocked().ActiveSuggestionID = sugID
			var targetBlock string
			for _, sg := range st.activeProtocolSuggestionsLocked(activeEntry.ID) {
				if string(sg.ID) == sugID && sg.Change.Target != nil {
					targetBlock = *sg.Change.Target
					break
				}
			}
			st.mu.Unlock()
			if targetBlock != "" {
				st.scrollToDocBlock(targetBlock)
			}
			bumpSignal(st.outlineRev)
		},
		OnAcceptSuggestion: func(sugID string) {
			st.resolveSuggestion(s, activeEntry.ID, sugID, true)
		},
		OnRejectSuggestion: func(sugID string) {
			st.resolveSuggestion(s, activeEntry.ID, sugID, false)
		},
		OnSelectOutline: func(outlineID string) {
			st.mu.Lock()
			st.ActiveOutline = outlineID
			st.mu.Unlock()
			st.scrollToDocBlock(outlineID)
			st.emitPresenceAsync(s, activeEntry.ID, outlineID, "reading")
			bumpSignal(st.outlineRev)
		},
		OnPeerClick: func(peer bizblock.BlockPresence) {
			if peer.BlockID != "" {
				st.scrollToDocBlock(peer.BlockID)
			}
		},
	})
}

func (st *Page) renderNotesDocBacklinksFooter(p design.Palette, s *shell.Shell, activeEntry noteEntry) {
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

package notes

import (
	"fmt"
	"maps"
	"strings"

	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (st *Page) buildDocContext(
	p design.Palette,
	s *shell.Shell,
	activeEntry noteEntry,
	blocks []protocol.DocBlock,
	editingBlockID string,
	beginEdit func(blockID, initialText string),
) *bizblock.DocContext {
	noteID := activeEntry.ID

	st.mu.Lock()
	ux := st.uxLocked()
	selCopy := maps.Clone(ux.SelectedBlockIDs)
	dragID := ux.DraggingBlockID
	dropTargetID := ux.DropTargetID
	dropEdge := ux.DropTargetEdge
	pinsCopy := make(map[string][]bizblock.MediaPin, len(ux.MediaPinsByBlock))
	for k, v := range ux.MediaPinsByBlock {
		pinsCopy[k] = append([]bizblock.MediaPin(nil), v...)
	}
	noteCandidates := make([]bizblock.LinkCandidate, 0, len(st.Entries))
	for _, e := range st.Entries {
		noteCandidates = append(noteCandidates, bizblock.LinkCandidate{
			ID:       e.ID,
			Title:    e.Title,
			Subtitle: string(e.NoteType),
			Kind:     "note",
		})
	}
	presences := st.mergedBlockPresencesLocked(s, noteID, blocks)
	comments := st.commentsForNoteLocked(noteID)
	activeCommentID := ux.ActiveCommentID
	suggestions := st.activeProtocolSuggestionsLocked(noteID)
	activeSugID := ux.ActiveSuggestionID
	boundsReg := ux.BlockBounds
	var initialCaret *int
	if editingBlockID != "" && activeEntry.ID != "__overlay__" {
		initialCaret = st.consumePendingCaretLocked()
	}
	st.mu.Unlock()

	var issues []protocol.Issue
	if s != nil && s.Bridge != nil {
		if brd := s.Bridge.Board(); brd != nil {
			issues = brd.Issues
		}
	}

	resolveBlockIntentText := func(blockID string) (string, string) {
		st.mu.Lock()
		title := st.selectedEntryLocked().Title
		isActive := st.EditingBlockID == blockID
		blk := note.FindBlock(st.DocBlocks, blockID)
		st.mu.Unlock()
		txt := ""
		if isActive {
			txt = strings.TrimSpace(st.EditDraft.Peek())
		}
		if txt == "" && blk != nil {
			txt = docBlockPlainText(*blk)
		}
		return title, txt
	}

	return &bizblock.DocContext{
		NoteID:           noteID,
		DocTitle:         activeEntry.Title,
		Blocks:           blocks,
		Embedded:         true,
		KeepTitleBlock:   true,
		EditingBlockID:   editingBlockID,
		EditDraft:        st.EditDraft,
		InitialCaret:     initialCaret,
		IsActiveEditing: func(blockID string) bool {
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.EditingBlockID == blockID
		},
		SelectedBlockIDs: selCopy,
		DraggingBlockID:  dragID,
		DropTargetID:     dropTargetID,
		DropTargetEdge:   dropEdge,
		Notes:              noteCandidates,
		Issues:             issues,
		Presences:          presences,
		Comments:           comments,
		ActiveCommentID:    activeCommentID,
		Suggestions:        suggestions,
		ActiveSuggestionID: activeSugID,
		MediaPins:          pinsCopy,
		BlockBounds:        boundsReg,
		RenderBaseEmbed: func(targetNoteID, blockID string) bool {
			blk := protocol.DocBlock{
				ID: blockID,
				Kind: protocol.BlockKind{
					Type:      protocol.BlockKindTypeBaseEmbed,
					BaseEmbed: &protocol.BlockBaseEmbed{NoteId: protocol.NoteId(targetNoteID)},
				},
			}
			renderNotesBaseEmbedDocBlock(p, s, st, blk)
			return true
		},
		RenderCustomMedia: func(blk protocol.DocBlock) bool {
			if blk.Kind.Media != nil && blk.Kind.Media.MediaKind == protocol.MediaKindImage && strings.TrimSpace(blk.Kind.Media.Src) != "" {
				if health := st.lookupImageHealth(s, blk.Kind.Media.Src, ""); health.Missing {
					renderNotesMediaDocBlock(p, s, st, noteID, blk, beginEdit)
					return true
				}
			}
			return false
		},
		ResolveMediaPath: func(src string) string {
			return strings.TrimSpace(src)
		},
		BuildContextMenu: func(el myui.Element, _ protocol.DocBlock, plainText string) {
			if plainText != "" {
				attachNotesBlockContextMenu(el, s, st, plainText)
			}
		},
		OnUpdateBlock: func(blk protocol.DocBlock) {
			st.updateDocBlockRPC(s, noteID, blk)
		},
		OnInsertBlockAfter: func(afterID string, blk protocol.DocBlock) {
			st.insertDocBlockAtRPC(s, noteID, afterID, blk, true)
		},
		OnInsertBlockBefore: func(beforeID string, blk protocol.DocBlock) {
			st.insertDocBlockAtRPC(s, noteID, beforeID, blk, false)
		},
		OnDeleteBlock: func(blockID string) {
			st.deleteDocBlockRPC(s, noteID, blockID)
		},
		OnDeleteBlocks: func(blockIDs []string) {
			st.deleteDocBlocksBatchRPC(s, noteID, blockIDs)
		},
		OnDuplicateBlock: func(blockID string) {
			st.duplicateDocBlockRPC(s, noteID, blockID)
		},
		OnMoveBlock: func(blockID string, up bool) {
			delta := 1
			if up {
				delta = -1
			}
			st.moveDocBlockRPC(s, noteID, blockID, delta)
		},
		OnTurnInto: func(blockID string, targetKind protocol.BlockKindType, headingLevel uint8) {
			st.turnIntoDocBlockRPC(s, noteID, blockID, targetKind, headingLevel)
		},
		OnIndentBlock: func(blockID string) {
			st.indentDocBlockRPC(s, noteID, blockID)
		},
		OnOutdentBlock: func(blockID string) {
			st.outdentDocBlockRPC(s, noteID, blockID)
		},
		OnSplitBlock: func(blockID, beforeText, afterText string) {
			st.splitDocBlockRPC(s, noteID, blockID, beforeText, afterText)
		},
		OnMergeBackward: func(blockID, currentText string) bool {
			return st.mergeBackwardDocBlockRPC(s, noteID, blockID, currentText)
		},
		OnDropBlock: func(draggedID, targetID string, edge bizblock.DropEdge) {
			st.dropDocBlockRPC(s, noteID, draggedID, targetID, edge)
		},
		OnStartEdit: func(blockID, initialText string) {
			if beginEdit != nil {
				beginEdit(blockID, initialText)
			}
		},
		OnStartEditAt: func(blockID, initialText string, caretOffset int) {
			if beginEdit != nil {
				beginEdit(blockID, initialText)
				if caretOffset >= 0 {
					st.mu.Lock()
					st.pendingCaret = caretOffset
					st.mu.Unlock()
				}
			}
		},
		OnSelectionChange: func(blockID string, startOffset, endOffset uint32) {
			st.handleEditorSelectionChange(s, noteID, blockID, startOffset, endOffset)
		},
		OnDraftChange: func(blockID, markdown string) {
			st.handleBlockDraftChange(s, noteID, blockID, markdown)
		},
		OnKeyIntercept: func(blockID string, key myui.Key, mods myui.Modifiers, selStart, selEnd int, currentText string) bool {
			return st.handleBlockKeyIntercept(s, noteID, blockID, key, mods, selStart, selEnd, currentText)
		},
		OnBlurEdit: func(blockID, _ string) {
			st.mu.Lock()
			stillEditing := st.EditingBlockID == blockID
			st.BlockActionsOpen = false
			st.mu.Unlock()
			if stillEditing {
				st.commitEditDraftIfDirty(s, noteID, false)
			}
		},
		OnCommitEdit: func(blockID, text string) {
			st.mu.Lock()
			isCurrent := st.EditingBlockID == blockID
			st.mu.Unlock()
			st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, text, isCurrent)
		},
		OnCancelEdit: func(blockID string) {
			st.commitInlineBlockEditRPC(s, noteID, blockID, st.EditDraft.Peek())
		},
		OnBlockClick: func(blockID string) {
			st.mu.Lock()
			blk := note.FindBlock(st.DocBlocks, blockID)
			st.mu.Unlock()
			txt := ""
			if blk != nil {
				txt = docBlockPlainText(*blk)
			}
			if beginEdit != nil {
				beginEdit(blockID, txt)
			}
		},
		OnTableMutate: func(blockID, op string, a, b int32, text *string) {
			st.mutateDocTableRPC(s, noteID, blockID, op, a, b, text)
		},
		OnAddComment: func(blockID string, startOffset, endOffset uint32, quote string) {
			st.beginInlineCommentDraft(s, noteID, blockID, startOffset, endOffset, quote)
		},
		OnSelectComment: func(commentID string) {
			st.selectInlineComment(s, noteID, commentID)
		},
		OnAcceptSuggestion: func(sugID string) {
			st.resolveSuggestionRPC(s, noteID, sugID, true)
		},
		OnRejectSuggestion: func(sugID string) {
			st.resolveSuggestionRPC(s, noteID, sugID, false)
		},
		OnSelectBlock: func(blockID string, shiftHeld bool) {
			st.mu.Lock()
			ux := st.uxLocked()
			if shiftHeld && ux.SelectionAnchorID != "" {
				ux.SelectedBlockIDs = bizblock.SelectBlockRange(st.DocBlocks, ux.SelectionAnchorID, blockID)
			} else {
				ux.SelectionAnchorID = blockID
				ux.SelectedBlockIDs = bizblock.ToggleBlockSelection(ux.SelectedBlockIDs, blockID)
			}
			st.mu.Unlock()
			st.bumpDoc(s)
		},
		OnToggleSelectBlock: func(blockID string) {
			st.mu.Lock()
			ux := st.uxLocked()
			ux.SelectionAnchorID = blockID
			ux.SelectedBlockIDs = bizblock.ToggleBlockSelection(ux.SelectedBlockIDs, blockID)
			st.mu.Unlock()
			st.bumpDoc(s)
		},
		OnSelectAll: func() {
			st.mu.Lock()
			st.uxLocked().SelectedBlockIDs = bizblock.SelectAllBlockIDs(st.DocBlocks)
			st.mu.Unlock()
			st.bumpDoc(s)
		},
		OnClearSelection: func() {
			st.mu.Lock()
			ux := st.uxLocked()
			ux.SelectedBlockIDs = nil
			ux.SelectionAnchorID = ""
			st.mu.Unlock()
			st.bumpDoc(s)
		},
		OnOpenSlashMenu: func(blockID, query string) {
			st.mu.Lock()
			st.SlashMenuOpen = true
			st.SlashAfterBlockID = blockID
			st.uxLocked().SlashQuery = query
			st.mu.Unlock()
			st.bumpOverlay(s)
		},
		OnOpenWikilinkMenu: func(blockID, query string) {
			st.mu.Lock()
			ux := st.uxLocked()
			ux.WikilinkMenuOpen = true
			ux.WikilinkBlockID = blockID
			ux.WikilinkQuery = query
			st.mu.Unlock()
			st.bumpOverlay(s)
		},
		OnNavigateNote: func(targetNoteID string) {
			st.mu.Lock()
			var target *noteEntry
			for i := range st.Entries {
				if st.Entries[i].ID == targetNoteID {
					cp := st.Entries[i]
					target = &cp
					break
				}
			}
			st.mu.Unlock()
			if target != nil {
				st.selectAndLoadNoteRPC(s, *target)
			}
		},
		OnNavigateIssue: func(issueNumber uint32) {
			if s == nil || s.Bridge == nil || st.OnSelectIssue == nil {
				return
			}
			if brd := s.Bridge.Board(); brd != nil {
				for _, iss := range brd.Issues {
					if uint32(iss.Number) == issueNumber {
						st.OnSelectIssue(iss.Id)
						s.Navigate(string(shell.RouteBoard))
						return
					}
				}
			}
		},
		OnNavigateBlock: func(blockID string) {
			st.mu.Lock()
			st.ActiveOutline = blockID
			st.mu.Unlock()
			st.scrollToDocBlock(blockID)
			st.emitPresenceAsync(s, noteID, blockID, "reading")
			bumpSignal(st.outlineRev)
		},
		OnOpenURL: func(url string) {
			if st.OnOpenMarkdownLink != nil {
				st.OnOpenMarkdownLink(s, url)
			}
		},
		OnOpenLightbox: func(blockID, src, caption string) {
			st.mu.Lock()
			ux := st.uxLocked()
			ux.LightboxOpen = true
			ux.LightboxBlockID = blockID
			ux.LightboxSrc = src
			ux.LightboxCaption = caption
			st.mu.Unlock()
			st.bumpDoc(s)
		},
		OnAddMediaPin: func(blockID string, x, y float64, comment string) {
			st.addMediaPinRPC(s, noteID, blockID, x, y, comment)
		},
		OnGenerateAIImage: func(blockID, prompt string) {
			st.generateAIImageRPC(s, noteID, blockID, prompt)
		},
		OnCopyMarkdown: func(md string) {
			platform.ClipboardWrite(md)
		},
		OnCopyText: func(txt string) {
			platform.ClipboardWrite(txt)
		},
		OnShareBlockCard: func(blockID string) {
			title, txt := resolveBlockIntentText(blockID)
			st.openNotesShareCardStudio(s, title, txt)
		},
		OnSendBlockToAgent: func(blockID string) {
			title, txt := resolveBlockIntentText(blockID)
			st.dispatchNoteParagraphToProjectAgent(s, title, txt)
		},
	}
}

func (st *Page) buildBlockPresencesLocked(s *shell.Shell, blocks []protocol.DocBlock) []bizblock.BlockPresence {
	if len(blocks) == 0 {
		return nil
	}
	var out []bizblock.BlockPresence
	if !st.ServerSynced {
		for _, peer := range st.Peers {
			if !peer.Active {
				continue
			}
			idx := peer.BlockIndex
			if idx < 0 || idx >= len(blocks) {
				idx = 0
			}
			var offPtr *uint32
			if peer.Offset >= 0 {
				off := uint32(peer.Offset)
				offPtr = &off
			}
			out = append(out, bizblock.BlockPresence{
				BlockID: blocks[idx].ID,
				ActorID: peer.ActorID,
				Name:    peer.Name,
				IsAgent: strings.HasPrefix(peer.ActorID, "agent"),
				Offset:  offPtr,
			})
		}
	}
	// Also project active CollabSlice chat presence onto the active/first block when present.
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
			targetBlockID := st.LastPresenceBlock
			if targetBlockID == "" || note.FindBlock(blocks, targetBlockID) == nil {
				targetBlockID = blocks[0].ID
			}
			for _, m := range collab.Chat.UserMentions {
				name := strings.TrimSpace(m.Message.Name)
				if name == "" {
					name = strings.TrimSpace(m.Message.From)
				}
				if name == "" {
					continue
				}
				out = append(out, bizblock.BlockPresence{
					BlockID: targetBlockID,
					ActorID: "collab-" + name,
					Name:    name,
					IsAgent: m.Message.Agent != nil && *m.Message.Agent != "",
				})
				if len(out) >= 6 {
					break
				}
			}
		}
	}
	return out
}

func (st *Page) updateDocBlockRPC(s *shell.Shell, noteID string, updated protocol.DocBlock) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	next := note.ReplaceBlockByID(st.DocBlocks, updated.ID, func(_ *protocol.DocBlock) protocol.DocBlock {
		return updated
	})
	isHeading := updated.Kind.Type == protocol.BlockKindTypeHeading
	st.mu.Unlock()
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "update block "+updated.ID, platform.IsAppRunning())
	st.bumpBlock(s, updated.ID)
	if isHeading {
		bumpSignal(st.outlineRev)
		st.bumpChrome(s)
	}
}

func (st *Page) insertDocBlockAtRPC(s *shell.Shell, noteID, anchorID string, blk protocol.DocBlock, after bool) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	if blk.ID == "" {
		st.NextBlockSeq++
		blk.ID = fmt.Sprintf("blk_%d", st.NextBlockSeq)
	}
	var next []protocol.DocBlock
	if after {
		var afterPtr *string
		if anchorID != "" && note.FindBlock(st.DocBlocks, anchorID) != nil {
			afterPtr = &anchorID
		}
		next = note.InsertBlockAfter(st.DocBlocks, afterPtr, blk)
	} else {
		inserted := false
		next = make([]protocol.DocBlock, 0, len(st.DocBlocks)+1)
		for _, cur := range st.DocBlocks {
			if cur.ID == anchorID && !inserted {
				next = append(next, blk)
				inserted = true
			}
			next = append(next, cur)
		}
		if !inserted {
			next = append([]protocol.DocBlock{blk}, next...)
		}
	}
	st.mu.Unlock()
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "insert block "+blk.ID, platform.IsAppRunning())
	st.bumpDoc(s)
}

func (st *Page) deleteDocBlocksBatchRPC(s *shell.Shell, noteID string, blockIDs []string) {
	if len(blockIDs) == 0 {
		return
	}
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	next := cloneDocBlocksSlice(st.DocBlocks)
	for _, id := range blockIDs {
		next = note.DeleteBlockByID(next, id)
		if st.EditingBlockID == id {
			st.EditingBlockID = ""
		}
	}
	ux := st.uxLocked()
	ux.SelectedBlockIDs = nil
	ux.SelectionAnchorID = ""
	st.mu.Unlock()
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "batch delete blocks", platform.IsAppRunning())
	st.bumpDoc(s)
}

func (st *Page) turnIntoDocBlockRPC(s *shell.Shell, noteID, blockID string, targetKind protocol.BlockKindType, headingLevel uint8) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	curBlk := note.FindBlock(st.DocBlocks, blockID)
	if curBlk == nil {
		st.mu.Unlock()
		return
	}
	txt := docBlockPlainText(*curBlk)
	nextBlk := bizblock.DefaultBlockForKind(targetKind)
	nextBlk.ID = blockID
	nextBlk.Children = curBlk.Children
	if targetKind == protocol.BlockKindTypeHeading && nextBlk.Kind.Heading != nil {
		if headingLevel > 0 {
			nextBlk.Kind.Heading.Level = headingLevel
		}
		nextBlk.Kind.Heading.Text = txt
	} else {
		setDocBlockEditableText(&nextBlk, txt)
	}
	next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(_ *protocol.DocBlock) protocol.DocBlock {
		return nextBlk
	})
	st.mu.Unlock()
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "turn into "+string(targetKind), platform.IsAppRunning())
	st.bumpDoc(s)
}

func (st *Page) indentDocBlockRPC(s *shell.Shell, noteID, blockID string) bool {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	st.mu.Unlock()
	next, ok := bizblock.IndentBlock(prev, blockID)
	if !ok {
		return false
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "indent block "+blockID, platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *Page) outdentDocBlockRPC(s *shell.Shell, noteID, blockID string) bool {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	st.mu.Unlock()
	next, ok := bizblock.OutdentBlock(prev, blockID)
	if !ok {
		return false
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "outdent block "+blockID, platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *Page) splitDocBlockRPC(s *shell.Shell, noteID, blockID, beforeText, afterText string) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	st.NextBlockSeq++
	newID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
	st.mu.Unlock()

	if res, ok := bizblock.SplitListItem(prev, blockID, beforeText, afterText, &newID); ok && res != nil {
		st.commitDocBlocksMutationRPC(s, noteID, prev, res.Blocks, "split block "+blockID, platform.IsAppRunning())
		st.mu.Lock()
		st.EditingBlockID = res.Focus.BlockID
		st.pendingCaret = 0
		st.mu.Unlock()
		st.EditDraft.Set(afterText)
		st.bumpDoc(s)
		return
	}
	next := note.ReplaceBlockByID(prev, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		setDocBlockEditableText(&cp, beforeText)
		return cp
	})
	newBlk := protocol.DocBlock{
		ID:   newID,
		Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: afterText}},
	}
	afterPtr := blockID
	next = note.InsertBlockAfter(next, &afterPtr, newBlk)
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "split block "+blockID, platform.IsAppRunning())
	st.mu.Lock()
	st.EditingBlockID = newID
	st.pendingCaret = 0
	st.mu.Unlock()
	st.EditDraft.Set(afterText)
	st.bumpDoc(s)
}

func (st *Page) dropDocBlockRPC(s *shell.Shell, noteID, draggedID, targetID string, edge bizblock.DropEdge) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	ux := st.uxLocked()
	ux.DraggingBlockID = ""
	ux.DropTargetID = ""
	ux.DropTargetEdge = ""
	st.mu.Unlock()
	next := bizblock.ApplyDropEdge(prev, draggedID, targetID, edge)
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "drop block "+draggedID, platform.IsAppRunning())
	st.bumpDoc(s)
}

func (st *Page) mutateDocTableRPC(s *shell.Shell, noteID, blockID, op string, a, b int32, text *string) {
	switch op {
	case "addCol":
		op = "addColumn"
	case "delRow":
		op = "removeRow"
	case "delCol":
		op = "removeColumn"
	case "setHeader":
		op = "updateHeader"
	case "setCell":
		op = "updateCell"
	}
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(blk *protocol.DocBlock) protocol.DocBlock {
		return note.MutateTableBlock(blk, op, a, b, text)
	})
	st.mu.Unlock()
	st.commitDocBlocksMutationRPC(s, noteID, prev, next, "table "+op, platform.IsAppRunning())
	st.bumpDoc(s)
}

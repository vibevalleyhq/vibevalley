package notes

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) consumePendingCaretLocked() *int {
	if st.pendingCaret < 0 {
		return nil
	}
	c := st.pendingCaret
	st.pendingCaret = -1
	return &c
}

func (st *Page) handleBlockDraftChange(s *shell.Shell, noteID, blockID, val string) {
	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, val)

	slashQ, _, slashOpen := filterNotesSlashCommands(s, val)
	st.mu.Lock()
	caretPos := st.uxLocked().CaretOffsetByBlock[blockID]
	st.mu.Unlock()
	if caretPos <= 0 || caretPos > utf8.RuneCountInString(val) {
		caretPos = utf8.RuneCountInString(val)
	}
	wikiQ, _, _, wikiOpen := bizblock.DetectWikilinkTriggerAtCaret(val, caretPos)
	mentionOpenNext := strings.HasSuffix(val, "@")

	st.mu.Lock()
	ux := st.uxLocked()
	queryChanged := slashOpen && ux.SlashQuery != slashQ
	wikiChanged := ux.WikilinkMenuOpen != wikiOpen || (wikiOpen && ux.WikilinkQuery != wikiQ)
	changedOverlay := st.SlashMenuOpen != slashOpen || queryChanged || wikiChanged || (mentionOpenNext && !st.MentionMenuOpen)
	st.SlashMenuOpen = slashOpen
	if slashOpen {
		st.SlashAfterBlockID = blockID
		if queryChanged {
			ux.SlashQuery = slashQ
			st.SlashMenuIdx = 0
		}
	} else {
		ux.SlashQuery = ""
	}
	ux.WikilinkMenuOpen = wikiOpen
	if wikiOpen {
		ux.WikilinkBlockID = blockID
		ux.WikilinkQuery = wikiQ
	}
	if mentionOpenNext {
		st.MentionMenuOpen = true
	}
	st.mu.Unlock()
	if changedOverlay {
		st.bumpOverlay(s)
	}
}

func (st *Page) handleBlockKeyIntercept(
	s *shell.Shell,
	noteID, blockID string,
	key myui.Key,
	mods myui.Modifiers,
	selStart, selEnd int,
	curVal string,
) bool {
	cmd := mods&(myui.Cmd|myui.Ctrl) != 0
	if cmd {
		switch key {
		case myui.KeyZ:
			if mods&myui.Shift != 0 {
				return st.redoDocBlocks(s, noteID)
			}
			return st.undoDocBlocks(s, noteID)
		case myui.KeyK:
			if mods&myui.Shift == 0 {
				return false
			}
			st.applyInlineFormat(s, blockID, "link")
			return true
		}
	}

	st.mu.Lock()
	slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
	mentionOpen := st.MentionMenuOpen
	slashIdx, mentionIdx := st.SlashMenuIdx, st.MentionMenuIdx
	st.mu.Unlock()
	if slashOpen || mentionOpen {
		switch key {
		case myui.KeyUp, myui.KeyDown:
			delta := 1
			if key == myui.KeyUp {
				delta = -1
			}
			st.mu.Lock()
			if mentionOpen && len(notesMentionItems) > 0 {
				st.MentionMenuIdx = (st.MentionMenuIdx + delta + len(notesMentionItems)) % len(notesMentionItems)
			} else if slashOpen {
				if _, items, _ := filterNotesSlashCommands(s, curVal); len(items) > 0 {
					st.SlashMenuIdx = (st.SlashMenuIdx + delta + len(items)) % len(items)
				}
			}
			st.mu.Unlock()
			st.bumpOverlay(s)
			return true
		case myui.KeyEnter, myui.KeyTab:
			if mentionOpen && len(notesMentionItems) > 0 {
				st.insertInlineMention(s, notesMentionItems[max(mentionIdx%len(notesMentionItems), 0)].token)
				return true
			}
			if slashOpen {
				if _, items, _ := filterNotesSlashCommands(s, curVal); len(items) > 0 {
					idx := ((slashIdx % len(items)) + len(items)) % len(items)
					st.executeSlashCommand(s, noteID, blockID, items[idx])
					return true
				}
			}
		}
	}

	switch key {
	case myui.KeyEscape:
		st.mu.Lock()
		ux := st.uxLocked()
		overlayOpen := st.SlashMenuOpen || st.MentionMenuOpen || st.BlockActionsOpen || ux.WikilinkMenuOpen
		if overlayOpen {
			st.SlashMenuOpen, st.MentionMenuOpen, st.BlockActionsOpen, ux.WikilinkMenuOpen = false, false, false, false
		}
		st.mu.Unlock()
		if overlayOpen {
			if slashOpen {
				if prefix, ok := slashPrefix(curVal); ok {
					st.EditDraft.Set(prefix)
					st.handleBlockDraftChange(s, noteID, blockID, prefix)
					st.bumpBlock(s, blockID)
				}
			}
			st.bumpOverlay(s)
			return true
		}
		st.commitInlineBlockEdit(s, noteID, blockID, curVal)
		return true

	case myui.KeyUp, myui.KeyDown:
		if mods != 0 || selStart != selEnd {
			return false
		}
		return st.navigateNeighborBlock(s, noteID, blockID, key == myui.KeyUp, selStart, curVal)
	}
	return false
}

func (st *Page) mergeBackwardDocBlock(s *shell.Shell, noteID, blockID, curVal string) bool {
	st.mu.Lock()
	if note.FindBlock(st.DocBlocks, blockID) == nil {
		st.mu.Unlock()
		return false
	}
	prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
	if prev == nil {
		prev = cloneDocBlocksSlice(st.DocBlocks)
	}
	working := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		setDocBlockEditableText(&cp, curVal)
		return cp
	})
	st.mu.Unlock()

	mergeRes, ok := note.MergeBlockBackward(working, blockID)
	if !ok || len(mergeRes.Blocks) == 0 {
		return false
	}
	var focusTxt string
	if fBlk := note.FindBlock(mergeRes.Blocks, mergeRes.Focus.BlockID); fBlk != nil {
		focusTxt = docBlockPlainText(*fBlk)
	}
	caretRune := utf8.RuneCountInString(focusTxt)
	if mergeRes.Focus.Caret != nil {
		switch mergeRes.Focus.Caret.Kind {
		case note.FocusCaretStart:
			caretRune = 0
		case note.FocusCaretOffset:
			caretRune = utf16ToRuneOffset(focusTxt, int(mergeRes.Focus.Caret.Offset))
		}
	}
	st.commitDocBlocksMutation(s, noteID, prev, mergeRes.Blocks, "merge block "+blockID, platform.IsAppRunning())
	st.mu.Lock()
	st.EditingBlockID, st.pendingCaret, st.SlashMenuOpen, st.MentionMenuOpen = mergeRes.Focus.BlockID, caretRune, false, false
	st.mu.Unlock()
	st.EditDraft.Set(focusTxt)
	st.bumpDoc(s)
	return true
}

func (st *Page) navigateNeighborBlock(s *shell.Shell, noteID, blockID string, prev bool, caretPos int, curVal string) bool {
	runeTotal := utf8.RuneCountInString(curVal)
	atBoundary := (prev && caretPos == 0) || (!prev && caretPos >= runeTotal)
	if (strings.Contains(curVal, "\n") || runeTotal > 0) && !atBoundary {
		return false
	}
	st.mu.Lock()
	blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
	st.mu.Unlock()
	nextID, nextTxt, ok := findEditableNeighborBlock(blocksCopy, blockID, prev)
	if !ok {
		return false
	}
	st.commitInlineBlockEditWithExit(s, noteID, blockID, curVal, false)
	st.mu.Lock()
	st.EditingBlockID = nextID
	st.docSave.ResetClean(false)
	if prev {
		st.pendingCaret = -1
	} else {
		st.pendingCaret = 0
	}
	st.mu.Unlock()
	st.EditDraft.Set(nextTxt)
	st.bumpDoc(s)
	return true
}

// NewDocument follows the same creation path as the notes sidebar.
func (st *Page) NewDocument(s *shell.Shell) {
	st.createNote(s, "", protocol.NoteTypeDoc, "")
}

// OpenLinkedNote reuses the verified note.get result, even before the first tree load.
func (st *Page) OpenLinkedNote(s *shell.Shell, n protocol.Note) {
	entry := noteEntryFromProtocol(n)
	st.mu.Lock()
	refresh := !st.bootstrapped && platform.IsAppRunning()
	if refresh {
		st.Entries = nil
		st.bootstrapped = true
	}
	st.ServerSynced = true
	st.lastSubRoute = entry.ID
	found := false
	for _, e := range st.Entries {
		if e.ID == entry.ID {
			found = true
			break
		}
	}
	if !found {
		st.Entries = append(st.Entries, entry)
	}
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	st.selectAndLoadNoteWithSnapshot(s, entry, &n)
	if refresh {
		tg.Go("linked-note-tree", func(_ context.Context) {
			st.refreshNoteTree(s)
			st.wakeFromBackground(s)
		})
	}
}

// LocateNote restores the insertion position on return to the active document.
func (st *Page) LocateNote(s *shell.Shell, id string) bool {
	st.mu.Lock()
	if !st.ServerSynced && platform.IsAppRunning() {
		st.mu.Unlock()
		return false
	}
	if st.SelectedNoteID.Peek() == id {
		if caret, ok := st.uxLocked().CaretOffsetByBlock[st.EditingBlockID]; ok {
			st.pendingCaret = caret
		}
		st.mu.Unlock()
		return true
	}
	for _, e := range st.Entries {
		if e.ID == id {
			st.lastSubRoute = id
			st.mu.Unlock()
			st.selectAndLoadNote(s, e)
			return true
		}
	}
	st.mu.Unlock()
	return false
}

func slashPrefix(draft string) (string, bool) {
	if _, ok := extractSlashQuery(draft); !ok {
		return "", false
	}
	if strings.HasPrefix(draft, "/") {
		return "", true
	}
	prefix, _, ok := strings.CutLast(draft, " /")
	return prefix, ok
}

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
	presences := st.documentPresencesLocked(noteID, blocks)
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
		NoteID:         noteID,
		DocTitle:       activeEntry.Title,
		Blocks:         blocks,
		Embedded:       true,
		KeepTitleBlock: true,
		EditingBlockID: editingBlockID,
		EditDraft:      st.EditDraft,
		InitialCaret:   initialCaret,
		IsActiveEditing: func(blockID string) bool {
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.EditingBlockID == blockID
		},
		SelectedBlockIDs:   selCopy,
		DraggingBlockID:    dragID,
		DropTargetID:       dropTargetID,
		DropTargetEdge:     dropEdge,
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
			st.mu.Lock()
			defer st.mu.Unlock()
			for _, a := range st.Attachments {
				if a.AssetPath == src && a.LocalPath != "" {
					return a.LocalPath
				}
			}
			return strings.TrimSpace(src)
		},
		BuildContextMenu: func(el myui.Element, _ protocol.DocBlock, plainText string) {
			if plainText != "" {
				attachNotesBlockContextMenu(el, s, st, plainText)
			}
		},
		OnUpdateBlock: func(blk protocol.DocBlock) {
			st.updateDocBlock(s, noteID, blk)
		},
		OnInsertBlockAfter: func(afterID string, blk protocol.DocBlock) {
			st.insertDocBlockAt(s, noteID, afterID, blk, true)
		},
		OnInsertBlockBefore: func(beforeID string, blk protocol.DocBlock) {
			st.insertDocBlockAt(s, noteID, beforeID, blk, false)
		},
		OnDeleteBlock: func(blockID string) {
			st.deleteDocBlock(s, noteID, blockID)
		},
		OnDeleteBlocks: func(blockIDs []string) {
			st.deleteDocBlocksBatch(s, noteID, blockIDs)
		},
		OnDuplicateBlock: func(blockID string) {
			st.duplicateDocBlock(s, noteID, blockID)
		},
		OnMoveBlock: func(blockID string, up bool) {
			delta := 1
			if up {
				delta = -1
			}
			st.moveDocBlock(s, noteID, blockID, delta)
		},
		OnTurnInto: func(blockID string, targetKind protocol.BlockKindType, headingLevel uint8) {
			st.turnIntoDocBlock(s, noteID, blockID, targetKind, headingLevel)
		},
		OnIndentBlock: func(blockID string) {
			st.indentDocBlock(s, noteID, blockID)
		},
		OnOutdentBlock: func(blockID string) {
			st.outdentDocBlock(s, noteID, blockID)
		},
		OnSplitBlock: func(blockID, beforeText, afterText string) {
			st.splitDocBlock(s, noteID, blockID, beforeText, afterText)
		},
		OnMergeBackward: func(blockID, currentText string) bool {
			return st.mergeBackwardDocBlock(s, noteID, blockID, currentText)
		},
		OnDropBlock: func(draggedID, targetID string, edge bizblock.DropEdge) {
			st.dropDocBlock(s, noteID, draggedID, targetID, edge)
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
			if b := note.FindBlock(blocks, blockID); b != nil && b.Kind.Type == protocol.BlockKindTypeCode {
				st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, markdown)
				return
			}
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
			st.commitInlineBlockEditWithExit(s, noteID, blockID, text, isCurrent)
		},
		OnCancelEdit: func(blockID string) {
			st.commitInlineBlockEdit(s, noteID, blockID, st.EditDraft.Peek())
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
			st.mutateDocTable(s, noteID, blockID, op, a, b, text)
		},
		OnAddComment: func(blockID string, startOffset, endOffset uint32, quote string) {
			st.beginInlineCommentDraft(s, noteID, blockID, startOffset, endOffset, quote)
		},
		OnSelectComment: func(commentID string) {
			st.selectInlineComment(s, noteID, commentID)
		},
		OnAcceptSuggestion: func(sugID string) {
			st.resolveSuggestion(s, noteID, sugID, true)
		},
		OnRejectSuggestion: func(sugID string) {
			st.resolveSuggestion(s, noteID, sugID, false)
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
		OnInsertMenu: func(blockID string) {
			st.commitEditDraftIfDirty(s, noteID, true)
			st.mu.Lock()
			st.SlashMenuOpen = true
			st.SlashMenuIdx = 0
			st.SlashAfterBlockID = blockID
			st.uxLocked().SlashQuery = ""
			st.mu.Unlock()
			st.markViewDirty(s)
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
				st.selectAndLoadNote(s, *target)
			}
		},
		OnNavigateIssue: s.OpenIssueNumber,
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
			st.addMediaPin(s, noteID, blockID, x, y, comment)
		},
		OnGenerateAIImage: func(blockID, prompt string) {
			st.generateAIImage(s, noteID, blockID, prompt)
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

// mutateDocBlocks runs a single lock-clone-transform-commit-bump transaction over st.DocBlocks.
func (st *Page) mutateDocBlocks(s *shell.Shell, noteID, summary string, transformLocked func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool)) bool {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	next, ok := transformLocked(prev)
	st.mu.Unlock()
	if !ok {
		return false
	}
	st.commitDocBlocksMutation(s, noteID, prev, next, summary, platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *Page) updateDocBlock(s *shell.Shell, noteID string, updated protocol.DocBlock) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	next := note.ReplaceBlockByID(st.DocBlocks, updated.ID, func(_ *protocol.DocBlock) protocol.DocBlock {
		return updated
	})
	isHeading := updated.Kind.Type == protocol.BlockKindTypeHeading
	st.mu.Unlock()
	st.commitDocBlocksMutation(s, noteID, prev, next, "update block "+updated.ID, platform.IsAppRunning())
	st.bumpBlock(s, updated.ID)
	if isHeading {
		bumpSignal(st.outlineRev)
		st.bumpChrome(s)
	}
}

func (st *Page) insertDocBlockAt(s *shell.Shell, noteID, anchorID string, blk protocol.DocBlock, after bool) {
	st.mutateDocBlocks(s, noteID, "insert block "+blk.ID, func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		if blk.ID == "" {
			st.NextBlockSeq++
			blk.ID = fmt.Sprintf("blk_%d", st.NextBlockSeq)
		}
		if after {
			var afterPtr *string
			if anchorID != "" && note.FindBlock(prev, anchorID) != nil {
				afterPtr = &anchorID
			}
			return note.InsertBlockAfter(prev, afterPtr, blk), true
		}
		inserted := false
		next := make([]protocol.DocBlock, 0, len(prev)+1)
		for _, cur := range prev {
			if cur.ID == anchorID && !inserted {
				next = append(next, blk)
				inserted = true
			}
			next = append(next, cur)
		}
		if !inserted {
			next = append([]protocol.DocBlock{blk}, next...)
		}
		return next, true
	})
}

func (st *Page) deleteDocBlocksBatch(s *shell.Shell, noteID string, blockIDs []string) {
	if len(blockIDs) == 0 {
		return
	}
	st.mutateDocBlocks(s, noteID, "batch delete blocks", func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		next := cloneDocBlocksSlice(prev)
		for _, id := range blockIDs {
			next = note.DeleteBlockByID(next, id)
			if st.EditingBlockID == id {
				st.EditingBlockID = ""
			}
		}
		ux := st.uxLocked()
		ux.SelectedBlockIDs = nil
		ux.SelectionAnchorID = ""
		return next, true
	})
}

func (st *Page) turnIntoDocBlock(s *shell.Shell, noteID, blockID string, targetKind protocol.BlockKindType, headingLevel uint8) {
	st.mutateDocBlocks(s, noteID, "turn into "+string(targetKind), func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		curBlk := note.FindBlock(prev, blockID)
		if curBlk == nil {
			return nil, false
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
		return note.ReplaceBlockByID(prev, blockID, func(_ *protocol.DocBlock) protocol.DocBlock {
			return nextBlk
		}), true
	})
}

func (st *Page) indentDocBlock(s *shell.Shell, noteID, blockID string) bool {
	return st.mutateDocBlocks(s, noteID, "indent block "+blockID, func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		return bizblock.IndentBlock(prev, blockID)
	})
}

func (st *Page) outdentDocBlock(s *shell.Shell, noteID, blockID string) bool {
	return st.mutateDocBlocks(s, noteID, "outdent block "+blockID, func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		return bizblock.OutdentBlock(prev, blockID)
	})
}

func (st *Page) splitDocBlock(s *shell.Shell, noteID, blockID, beforeText, afterText string) {
	st.mu.Lock()
	prev := cloneDocBlocksSlice(st.DocBlocks)
	st.NextBlockSeq++
	newID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
	st.mu.Unlock()

	var next []protocol.DocBlock
	focusID := newID
	if res, ok := bizblock.SplitListItem(prev, blockID, beforeText, afterText, &newID); ok && res != nil {
		next = res.Blocks
		focusID = res.Focus.BlockID
	} else {
		next = note.ReplaceBlockByID(prev, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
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
	}
	st.commitDocBlocksMutation(s, noteID, prev, next, "split block "+blockID, platform.IsAppRunning())
	st.mu.Lock()
	st.EditingBlockID = focusID
	st.pendingCaret = 0
	st.mu.Unlock()
	st.EditDraft.Set(afterText)
	st.bumpDoc(s)
}

func (st *Page) dropDocBlock(s *shell.Shell, noteID, draggedID, targetID string, edge bizblock.DropEdge) {
	st.mutateDocBlocks(s, noteID, "drop block "+draggedID, func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		ux := st.uxLocked()
		ux.DraggingBlockID = ""
		ux.DropTargetID = ""
		ux.DropTargetEdge = ""
		return bizblock.ApplyDropEdge(prev, draggedID, targetID, edge), true
	})
}

func (st *Page) mutateDocTable(s *shell.Shell, noteID, blockID, op string, a, b int32, text *string) {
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
	st.mutateDocBlocks(s, noteID, "table "+op, func(prev []protocol.DocBlock) ([]protocol.DocBlock, bool) {
		return note.ReplaceBlockByID(prev, blockID, func(blk *protocol.DocBlock) protocol.DocBlock {
			return note.MutateTableBlock(blk, op, a, b, text)
		}), true
	})
}

// renderNotesDocBlockTree renders the desktop document block tree through the single
// isomorphic gui/components/blockeditor.RenderBlockTree component for both read and edit states.
func renderNotesDocBlockTree(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	activeEntry noteEntry,
	blocks []protocol.DocBlock,
	editingBlockID string,
	beginEdit func(blockID, initialText string),
) {
	if renderNotesPresentView(p, s, st, activeEntry, blocks) {
		return
	}
	if len(blocks) == 0 {
		return
	}
	ctx := st.buildDocContext(p, s, activeEntry, blocks, editingBlockID, beginEdit)
	bizblock.RenderBlockTree(p, ctx)
}

func renderNotesBaseEmbedDocBlock(p design.Palette, s *shell.Shell, st *Page, cur protocol.DocBlock) {
	var target noteEntry
	st.mu.Lock()
	var tables []noteEntry
	for _, e := range st.Entries {
		if e.NoteType != protocol.NoteTypeBase {
			continue
		}
		tables = append(tables, e)
		if cur.Kind.BaseEmbed != nil && e.ID == string(cur.Kind.BaseEmbed.NoteId) {
			target = e
		}
	}
	baseDoc := st.activeBaseDocLocked(target.ID)
	st.mu.Unlock()
	source := st.SelectedNoteID.Peek()
	if target.ID != "" && baseDoc == nil {
		shell.RequestServer(s, "notes-embed-"+cur.ID, 10*time.Second, protocol.EndpointNoteContentGet, protocol.NoteReadRequest{ID: protocol.NoteId(target.ID)}, func(content protocol.NoteContent, err error) {
			if err != nil || source != st.SelectedNoteID.Peek() {
				return
			}
			parsed, err := note.ParseBaseDocument(content.Content)
			if err != nil {
				return
			}
			st.mu.Lock()
			if st.BaseDocs[target.ID] == nil {
				st.BaseDocs[target.ID] = &parsed
			}
			st.mu.Unlock()
			st.bumpBlock(s, cur.ID)
		})
	}
	if target.ID == "" {
		myui.Column().Style(style.Padding(10), style.Gap(6), style.Background(p.Side)).Children(func() {
			design.Text(locales.NotesPickTable(), design.RoleMuted, p)
			if len(tables) == 0 {
				design.Text(locales.NotesNoPages(), design.RoleMuted, p)
			}
			for _, e := range tables {
				design.ActionButton(e.Title, design.ButtonSecondary, p).Label("notes-link-base-" + e.ID).OnClick(func() {
					updated := cur
					updated.Kind.BaseEmbed = &protocol.BlockBaseEmbed{NoteId: protocol.NoteId(e.ID)}
					st.updateDocBlock(s, source, updated)
				})
			}
		})
		return
	}
	myui.Column().Label("notes-base-embed-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("catalog", 13, p.Accent)
				design.Text(locales.NotesEmbeddedBase()+target.Title, design.RoleMuted, p, style.TextColor(p.Ink))
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				fIn := design.BareInput(st.BaseEmbedFilter, p)
				fIn.Placeholder(locales.NotesFilterRows2())
				fIn.Style(style.Width(130), style.Height(24), style.PaddingX(6), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				fIn.Label("notes-base-embed-filter-" + cur.ID)
				design.ActionButton(locales.NotesOpenBase(), design.ButtonSecondary, p).
					Label("notes-open-base-embed-" + cur.ID).
					OnClick(func() {
						st.mu.Lock()
						st.embedSource, st.embedTarget = source, target.ID
						st.mu.Unlock()
						st.selectAndLoadNote(s, target)
					})
			})
		})
		if baseDoc != nil && len(baseDoc.Sheets) > 0 {
			sheet := baseDoc.Sheets[0]
			titleCol := firstTitleColumn(sheet.Columns)
			statusCol := firstColumnOfKind(sheet.Columns, protocol.BaseColumnKindSelect)
			myui.Column().Label("notes-base-embed-rows-"+cur.ID).Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				myui.Dynamic(func() {
					filterQ := strings.ToLower(strings.TrimSpace(st.BaseEmbedFilter.Get()))
					for _, rawRow := range sheet.Rows {
						evalRow := note.EvaluateRowFormulas(sheet.Columns, rawRow)
						title := evalRow.ID
						if titleCol != nil {
							if t := note.CellAsText(evalRow.Cells[titleCol.ID]); t != "" {
								title = t
							}
						}
						statusVal := ""
						if statusCol != nil {
							statusVal = note.CellAsText(evalRow.Cells[statusCol.ID])
						}
						if filterQ != "" && !strings.Contains(strings.ToLower(title+" "+statusVal), filterQ) {
							continue
						}
						rowID := evalRow.ID
						myui.ButtonBase().
							Label("base-embed-row-"+cur.ID+"-"+rowID).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Padding(6, 8, 6, 8),
								style.Justify(style.SpaceBetween),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.MD),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.embedSource, st.embedTarget = source, target.ID
								st.mu.Unlock()
								st.selectAndLoadNote(s, target)
								st.BaseSelectedID.Set(rowID)
							}).
							Children(func() {
								design.Text(title, design.RoleMuted, p, style.TextColor(p.Ink))
								if statusVal != "" {
									design.Tag(baseStatusDisplay(statusVal), baseSelectTone(statusVal), p)
								}
							})
					}
				})
			})
		}
	})
}

func renderNotesRichInlineTextPlaceholder(p design.Palette, s *shell.Shell, st *Page, txt, placeholder string) {
	if strings.TrimSpace(txt) == "" && placeholder != "" {
		design.Text(placeholder, design.RoleBody, p, style.TextColor(p.Faint), style.LineHeight(1.6))
		return
	}
	if strings.ContainsAny(txt, "*`[") || strings.Contains(txt, "\n") {
		opts := widgets.PapertrailsMarkdownOptions(p)
		if st != nil && st.OnOpenMarkdownLink != nil {
			cb := st.OnOpenMarkdownLink
			opts.OnLink = func(url string) { cb(s, url) }
		}
		mymd.View(txt, opts).
			IgnoreInput(true).
			Style(style.Width(style.Percent(100)))
		return
	}
	design.Text(txt, design.RoleBody, p, style.LineHeight(1.6))
}

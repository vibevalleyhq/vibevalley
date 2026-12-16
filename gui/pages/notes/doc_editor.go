package notes

import (
	"context"
	"strings"
	"unicode/utf8"

	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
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
		st.commitInlineBlockEditRPC(s, noteID, blockID, curVal)
		return true

	case myui.KeyUp, myui.KeyDown:
		if mods != 0 || selStart != selEnd {
			return false
		}
		return st.navigateNeighborBlockRPC(s, noteID, blockID, key == myui.KeyUp, selStart, curVal)
	}
	return false
}

func (st *Page) mergeBackwardDocBlockRPC(s *shell.Shell, noteID, blockID, curVal string) bool {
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
	st.commitDocBlocksMutationRPC(s, noteID, prev, mergeRes.Blocks, "merge block "+blockID, platform.IsAppRunning())
	st.mu.Lock()
	st.EditingBlockID, st.pendingCaret, st.SlashMenuOpen, st.MentionMenuOpen = mergeRes.Focus.BlockID, caretRune, false, false
	st.mu.Unlock()
	st.EditDraft.Set(focusTxt)
	st.bumpDoc(s)
	return true
}

func (st *Page) navigateNeighborBlockRPC(s *shell.Shell, noteID, blockID string, prev bool, caretPos int, curVal string) bool {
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
	st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, curVal, false)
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
	st.createNoteRPC(s, "", protocol.NoteTypeDoc, "")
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
	st.selectAndLoadNote(s, entry, &n)
	if refresh {
		tg.Go("linked-note-tree", func(_ context.Context) {
			st.refreshNoteTreeRPC(s)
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
			st.selectAndLoadNoteRPC(s, e)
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

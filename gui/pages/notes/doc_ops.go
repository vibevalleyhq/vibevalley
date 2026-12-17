package notes

import (
	"context"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

const maxDocUndoDepth = 50

func (st *Page) applyEditToDocBlocksLocked(blockID, text string) (protocol.DocBlock, bool) {
	var updated protocol.DocBlock
	changed := false
	st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		setDocBlockEditableText(&cp, text)
		updated = cp
		changed = true
		return cp
	})
	return updated, changed
}

func (st *Page) syncPrimaryHeadingTitleLocked(noteID string, blocks []protocol.DocBlock) *string {
	if len(blocks) == 0 || blocks[0].Kind.Type != protocol.BlockKindTypeHeading || blocks[0].Kind.Heading == nil || blocks[0].Kind.Heading.Level != 1 {
		return nil
	}
	trimmed := strings.TrimSpace(blocks[0].Kind.Heading.Text)
	if trimmed == "" {
		return nil
	}
	for i := range st.Entries {
		if st.Entries[i].ID == noteID {
			if st.Entries[i].Title == trimmed {
				return nil
			}
			st.Entries[i].Title = trimmed
			if st.ActiveNote != nil && string(st.ActiveNote.ID) == noteID {
				st.ActiveNote.Title = trimmed
			}
			return &trimmed
		}
	}
	return nil
}

func (st *Page) dispatchTitleUpdateRPC(s *shell.Shell, noteID, newTitle string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(newTitle) == "" || noteID == "" {
		return
	}
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteUpdate.Op(), protocol.NoteUpdateRequest{
		ID:    protocol.NoteId(noteID),
		Title: &newTitle,
	})
}

func (st *Page) pushDocUndoLocked(snapshot []protocol.DocBlock) {
	if len(snapshot) == 0 {
		return
	}
	cp := cloneDocBlocksSlice(snapshot)
	st.docUndoStack = append(st.docUndoStack, cp)
	if len(st.docUndoStack) > maxDocUndoDepth {
		st.docUndoStack = st.docUndoStack[len(st.docUndoStack)-maxDocUndoDepth:]
	}
	st.docRedoStack = nil
}

func (st *Page) undoDocBlocks(s *shell.Shell, noteID string) bool {
	st.mu.Lock()
	if len(st.docUndoStack) == 0 {
		st.mu.Unlock()
		return false
	}
	prev := cloneDocBlocksSlice(st.DocBlocks)
	target := st.docUndoStack[len(st.docUndoStack)-1]
	st.docUndoStack = st.docUndoStack[:len(st.docUndoStack)-1]
	if len(prev) > 0 {
		st.docRedoStack = append(st.docRedoStack, prev)
	}
	st.DocBlocks = cloneDocBlocksSlice(target)
	st.syncNextBlockSeqLocked(st.DocBlocks)
	st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	st.docSave.FenceClean(false)
	editID := st.EditingBlockID
	var editText string
	if editID != "" {
		if blk := note.FindBlock(st.DocBlocks, editID); blk != nil {
			editText = docBlockPlainText(*blk)
		} else {
			st.EditingBlockID = ""
		}
	}
	st.mu.Unlock()
	if editID != "" {
		st.EditDraft.Set(editText)
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, cloneDocBlocksSlice(target), "undo", platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *Page) redoDocBlocks(s *shell.Shell, noteID string) bool {
	st.mu.Lock()
	if len(st.docRedoStack) == 0 {
		st.mu.Unlock()
		return false
	}
	prev := cloneDocBlocksSlice(st.DocBlocks)
	target := st.docRedoStack[len(st.docRedoStack)-1]
	st.docRedoStack = st.docRedoStack[:len(st.docRedoStack)-1]
	if len(prev) > 0 {
		st.docUndoStack = append(st.docUndoStack, prev)
	}
	st.DocBlocks = cloneDocBlocksSlice(target)
	st.syncNextBlockSeqLocked(st.DocBlocks)
	st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	st.docSave.FenceClean(false)
	editID := st.EditingBlockID
	var editText string
	if editID != "" {
		if blk := note.FindBlock(st.DocBlocks, editID); blk != nil {
			editText = docBlockPlainText(*blk)
		} else {
			st.EditingBlockID = ""
		}
	}
	st.mu.Unlock()
	if editID != "" {
		st.EditDraft.Set(editText)
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, cloneDocBlocksSlice(target), "redo", platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *Page) cancelInlineBlockEdit(s *shell.Shell, noteID string) {
	st.mu.Lock()
	// Bump LocalRev via FenceClean to cancel any pending debounced autosave goroutine.
	st.docSave.FenceClean(false)
	if st.lastPersistedBlocks != nil {
		st.DocBlocks = cloneDocBlocksSlice(st.lastPersistedBlocks)
		st.syncNextBlockSeqLocked(st.DocBlocks)
		st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	}
	st.EditingBlockID = ""
	st.MentionMenuOpen = false
	st.MentionMenuIdx = 0
	st.SlashMenuOpen = false
	st.SlashMenuIdx = 0
	st.mu.Unlock()
	st.bumpDoc(s)
}

func (st *Page) commitDocBlocksMutationRPC(s *shell.Shell, noteID string, prevBlocks, nextBlocks []protocol.DocBlock, summary string, async bool) {
	st.mu.Lock()
	base := prevBlocks
	// The draft in prevBlocks may never have crossed the RPC boundary.
	if st.docSave.Dirty() && st.lastPersistedBlocks != nil {
		base = st.lastPersistedBlocks
	}
	ops := note.ComputeDocMutationOps(base, nextBlocks)
	if len(ops) > 0 && summary != "undo" && summary != "redo" {
		st.pushDocUndoLocked(prevBlocks)
	}
	st.DocBlocks = nextBlocks
	st.syncNextBlockSeqLocked(nextBlocks)
	newTitle := st.syncPrimaryHeadingTitleLocked(noteID, nextBlocks)
	if len(ops) == 0 && st.pendingWrite == nil {
		st.docSave.FenceClean(true)
		st.lastPersistedBlocks = cloneDocBlocksSlice(nextBlocks)
		st.mu.Unlock()
		return
	}
	mySeq := st.docSave.BeginImmediateSave()
	write := st.queueDocWriteLocked(s, noteID, summary, mySeq, base, nextBlocks, newTitle)
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if async && platform.IsAppRunning() {
		tg.Go("notes-save-"+noteID, func(_ context.Context) {
			write()
			if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(func() {
					st.bumpChrome(s)
				})
			}
		})
		return
	}

	write()
}

func (st *Page) updateLocalBlockDraftAndScheduleSave(s *shell.Shell, noteID, blockID, text string) {
	st.mu.Lock()
	if st.lastPersistedBlocks == nil && len(st.DocBlocks) > 0 {
		st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	}
	inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
	if inDoc {
		_, _ = st.applyEditToDocBlocksLocked(blockID, text)
	} else {
		_ = st.CRDT.TextUpdateDiff(blockID, text)
	}
	mySeq := st.docSave.MarkDraftEdited()
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if !platform.IsAppRunning() || s == nil || s.Bridge == nil || !inDoc {
		return
	}

	tg.Go("notes-autosave-"+noteID, func(bgCtx context.Context) {
		timer := time.NewTimer(450 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-bgCtx.Done():
			return
		case <-timer.C:
		}
		st.mu.Lock()
		if !st.docSave.BeginDebouncedSave(mySeq) {
			st.mu.Unlock()
			return
		}
		curr := cloneDocBlocksSlice(st.DocBlocks)
		write := st.queueDocWriteLocked(s, noteID, "autosave "+blockID, mySeq, st.lastPersistedBlocks, curr, st.syncPrimaryHeadingTitleLocked(noteID, curr))
		st.mu.Unlock()
		write()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				st.bumpChrome(s)
			})
		}
	})
}

func (st *Page) commitEditDraftIfDirty(s *shell.Shell, noteID string, exitEdit bool) {
	st.mu.Lock()
	activeID := st.EditingBlockID
	dirty := st.docSave.Dirty()
	st.mu.Unlock()
	if activeID == "" || noteID == "" {
		return
	}
	if !dirty {
		if exitEdit {
			st.mu.Lock()
			if st.EditingBlockID == activeID {
				st.EditingBlockID = ""
			}
			st.mu.Unlock()
		}
		return
	}
	text := st.EditDraft.Get()
	st.commitInlineBlockEditWithExitRPC(s, noteID, activeID, text, exitEdit)
}

func (st *Page) commitInlineBlockEditRPC(s *shell.Shell, noteID, blockID, text string) {
	st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, text, true)
}

func (st *Page) commitInlineBlockEditWithExitRPC(s *shell.Shell, noteID, blockID, text string, exitEdit bool) {
	trimmed := strings.TrimSpace(text)
	st.mu.Lock()
	inCustom := st.LoadedCustomDoc || st.ServerSynced || note.FindBlock(st.DocBlocks, blockID) != nil
	if inCustom {
		prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
		if prev == nil {
			prev = cloneDocBlocksSlice(st.DocBlocks)
		}
		if _, ok := st.applyEditToDocBlocksLocked(blockID, text); ok {
			curr := cloneDocBlocksSlice(st.DocBlocks)
			if exitEdit && st.EditingBlockID == blockID {
				st.EditingBlockID = ""
				st.pendingCaret = -1
			}
			st.SlashMenuOpen = false
			st.MentionMenuOpen = false
			st.LastStatusMsg = "已更新块 " + blockID
			mySeq := st.docSave.BeginImmediateSave()
			write := st.queueDocWriteLocked(s, noteID, "update block "+blockID, mySeq, prev, curr, st.syncPrimaryHeadingTitleLocked(noteID, curr))
			tg := st.ensureTasksLocked()
			st.mu.Unlock()
			if platform.IsAppRunning() {
				tg.Go("notes-commit-"+noteID, func(_ context.Context) {
					write()
					st.emitPresenceRPC(s, noteID, blockID, "edited")
					if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
						s.Host.Update(func() { st.bumpChrome(s) })
					}
				})
				if exitEdit {
					st.bumpDoc(s)
				} else {
					st.bumpChrome(s)
				}
				return
			}

			write()
			st.emitPresenceRPC(s, noteID, blockID, "edited")
			st.bump(s)
			return
		}
	}

	var op protocol.DocMutationOp
	switch blockID {
	case "b0":
		if trimmed != "" {
			_ = st.CRDT.TextUpdateDiff("b0", trimmed)
			for i := range st.Entries {
				if st.Entries[i].ID == noteID {
					st.Entries[i].Title = trimmed
					break
				}
			}
			op = protocol.DocMutationOp{
				Op: protocol.DocMutationOpUpdateBlock,
				UpdateBlock: &protocol.DocMutationUpdateBlock{
					Block: protocol.DocBlock{
						ID:   "b0",
						Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: trimmed}},
					},
				},
			}
		}
	case "b1":
		_ = st.CRDT.TextUpdateDiff("b1", text)
		op = protocol.DocMutationOp{
			Op: protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{
				Block: protocol.DocBlock{
					ID:   "b1",
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: text}},
				},
			},
		}
	case "b2":
		_ = st.CRDT.TextUpdateDiff("b2", text)
		title := "本周封板与财务截单提醒"
		op = protocol.DocMutationOp{
			Op: protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{
				Block: protocol.DocBlock{
					ID:   "b2",
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneWarn, Title: &title, Text: text}},
				},
			},
		}
	}
	if op.Op != "" {
		_, _ = st.CRDT.Commit(crdt.CommitMeta{
			Author: "human",
			Origin: "human:edit",
			At:     st.nextClockLocked(),
		})
	}
	if exitEdit && st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
	}
	st.docSave.ResetClean(false)
	st.SlashMenuOpen = false
	st.MentionMenuOpen = false
	st.LastStatusMsg = "已更新块 " + blockID
	st.mu.Unlock()

	if op.Op != "" {
		_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{op}, "update block "+blockID)
	}
	st.emitPresenceRPC(s, noteID, blockID, "edited")
	st.bump(s)
}

// A save following an in-flight split must neither insert its new block
// twice nor lose the text of the preceding paragraph. Assign order while
// holding Page.mu and wait only in the writer, outside that lock.
type docWrite struct {
	noteID       string
	done         chan struct{}
	acknowledged []protocol.DocBlock
}

func (st *Page) queueDocWriteLocked(s *shell.Shell, id, summary string, seq uint64, base, next []protocol.DocBlock, title *string) func() {
	prev := st.pendingWrite
	current := &docWrite{noteID: id, done: make(chan struct{})}
	st.pendingWrite = current
	return func() {
		defer func() {
			st.mu.Lock()
			if st.pendingWrite == current {
				st.pendingWrite = nil
			}
			close(current.done)
			st.mu.Unlock()
		}()
		if prev != nil {
			<-prev.done
			if prev.noteID == id {
				base = prev.acknowledged
			}
		}
		current.acknowledged = base
		if title != nil {
			st.dispatchTitleUpdateRPC(s, id, *title)
		}
		ops := note.ComputeDocMutationOps(base, next)
		if err := st.applyDocOpsSeqRPC(s, id, ops, summary, seq, true); err == nil {
			current.acknowledged = next
			st.mu.Lock()
			if st.SelectedNoteID.Peek() == id && st.docSave.LocalRev > seq && st.docSave.SavedSeq == seq {
				st.lastPersistedBlocks = next
			}
			st.mu.Unlock()
		}
	}
}

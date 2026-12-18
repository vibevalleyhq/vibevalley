package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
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

func (st *Page) dispatchTitleUpdate(s *shell.Shell, noteID, newTitle string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(newTitle) == "" || noteID == "" {
		return
	}
	_, _ = st.callNote(s, protocol.EndpointNoteUpdate.Op(), protocol.NoteUpdateRequest{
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
	st.commitDocBlocksMutation(s, noteID, prev, cloneDocBlocksSlice(target), "undo", platform.IsAppRunning())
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
	st.commitDocBlocksMutation(s, noteID, prev, cloneDocBlocksSlice(target), "redo", platform.IsAppRunning())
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

func (st *Page) commitDocBlocksMutation(s *shell.Shell, noteID string, prevBlocks, nextBlocks []protocol.DocBlock, summary string, async bool) {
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
	st.commitInlineBlockEditWithExit(s, noteID, activeID, text, exitEdit)
}

func (st *Page) commitInlineBlockEdit(s *shell.Shell, noteID, blockID, text string) {
	st.commitInlineBlockEditWithExit(s, noteID, blockID, text, true)
}

func (st *Page) commitInlineBlockEditWithExit(s *shell.Shell, noteID, blockID, text string, exitEdit bool) {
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
					st.emitPresence(s, noteID, blockID, "edited")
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
			st.emitPresence(s, noteID, blockID, "edited")
			st.markViewDirty(s)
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
		_ = st.applyDocOps(s, noteID, []protocol.DocMutationOp{op}, "update block "+blockID)
	}
	st.emitPresence(s, noteID, blockID, "edited")
	st.markViewDirty(s)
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
			st.dispatchTitleUpdate(s, id, *title)
		}
		ops := note.ComputeDocMutationOps(base, next)
		if err := st.applyDocOpsSeq(s, id, ops, summary, seq, true); err == nil {
			current.acknowledged = next
			st.mu.Lock()
			if st.SelectedNoteID.Peek() == id && st.docSave.LocalRev > seq && st.docSave.SavedSeq == seq {
				st.lastPersistedBlocks = next
			}
			st.mu.Unlock()
		}
	}
}

// DocSavePhase is the L2 mutually exclusive document persistence phase derived from DocSaveMachine L1 facts.
type DocSavePhase uint8

const (
	DocSaveClean DocSavePhase = iota
	DocSaveDirty
	DocSaveSaving
	DocSaveFailed
)

// DocSaveMachine holds the L1 monotonic revision and active-RPC facts for Notes document persistence.
// L2 flags (Dirty, Saving, Phase) are purely derived so concurrent edits or cancellations while an RPC
// is in flight can never leak a stuck "Saving..." state or prematurely clear newer unsaved edits.
type DocSaveMachine struct {
	LocalRev uint64
	CleanRev uint64
	SavedSeq uint64
	InFlight int
	LastErr  string
}

// Dirty reports whether local working blocks are ahead of the last persisted/reverted baseline.
func (m DocSaveMachine) Dirty() bool {
	return m.LocalRev > m.CleanRev
}

// Saving reports whether at least one document save RPC is currently in flight.
func (m DocSaveMachine) Saving() bool {
	return m.InFlight > 0
}

// Phase derives the L2 persistence phase deterministically from L1 facts.
func (m DocSaveMachine) Phase() DocSavePhase {
	switch {
	case m.InFlight > 0:
		return DocSaveSaving
	case m.LastErr != "":
		return DocSaveFailed
	case m.LocalRev > m.CleanRev:
		return DocSaveDirty
	default:
		return DocSaveClean
	}
}

// MarkDraftEdited increments LocalRev on an inline draft edit, leaving CleanRev behind (Dirty() == true).
func (m *DocSaveMachine) MarkDraftEdited() uint64 {
	m.LocalRev++
	return m.LocalRev
}

// FenceClean increments LocalRev to invalidate any sleeping debounce timer and aligns CleanRev
// (used when reverting/cancelling an edit, switching notes, or finishing a no-op mutation).
func (m *DocSaveMachine) FenceClean(markSaved bool) uint64 {
	m.LocalRev++
	m.CleanRev = m.LocalRev
	m.LastErr = ""
	if markSaved {
		m.SavedSeq = m.LocalRev
	}
	return m.LocalRev
}

// ResetClean aligns CleanRev to current LocalRev without bumping the revision counter
// (used when entering/switching focus onto an unmodified block).
func (m *DocSaveMachine) ResetClean(clearErr bool) {
	m.CleanRev = m.LocalRev
	if clearErr {
		m.LastErr = ""
	}
}

// BeginImmediateSave increments LocalRev and records one in-flight save RPC.
func (m *DocSaveMachine) BeginImmediateSave() uint64 {
	m.LocalRev++
	m.InFlight++
	return m.LocalRev
}

// BeginDebouncedSave starts an in-flight save RPC only if mySeq is still the latest LocalRev and dirty.
func (m *DocSaveMachine) BeginDebouncedSave(mySeq uint64) bool {
	if m.LocalRev != mySeq || !m.Dirty() {
		return false
	}
	m.InFlight++
	return true
}

// AbortSaveNoOp decrements InFlight when diff computation finds zero mutation ops to send.
func (m *DocSaveMachine) AbortSaveNoOp(mySeq uint64) {
	if m.InFlight > 0 {
		m.InFlight--
	}
	if m.LocalRev == mySeq {
		m.CleanRev = mySeq
		m.SavedSeq = mySeq
	}
}

// FinishSave settles one completed save RPC (seq == 0 settles against current LocalRev).
// InFlight is unconditionally decremented when tracked, preventing stuck Saving spinners.
func (m *DocSaveMachine) FinishSave(seq uint64, trackedInFlight bool, errText string) {
	if trackedInFlight && m.InFlight > 0 {
		m.InFlight--
	}
	if errText != "" {
		m.LastErr = errText
		return
	}
	m.LastErr = ""
	target := seq
	if target == 0 {
		target = m.LocalRev
	}
	if target > m.CleanRev {
		m.CleanRev = target
	}
	if target > m.SavedSeq {
		m.SavedSeq = target
	}
}

func cloneDocBlocksSlice(blocks []protocol.DocBlock) []protocol.DocBlock {
	if len(blocks) == 0 {
		return nil
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		cp := make([]protocol.DocBlock, len(blocks))
		copy(cp, blocks)
		return cp
	}
	var out []protocol.DocBlock
	if err := json.Unmarshal(raw, &out); err != nil {
		cp := make([]protocol.DocBlock, len(blocks))
		copy(cp, blocks)
		return cp
	}
	return out
}

func syncNextBlockSeqRec(seq *int, blocks []protocol.DocBlock) {
	for _, b := range blocks {
		for _, pfx := range []string{"blk_", "b"} {
			if rest, ok := strings.CutPrefix(b.ID, pfx); ok {
				if n, err := strconv.Atoi(rest); err == nil && n >= *seq {
					*seq = n + 1
				}
			}
		}
		if b.Children != nil && len(*b.Children) > 0 {
			syncNextBlockSeqRec(seq, *b.Children)
		}
	}
}

func (st *Page) syncNextBlockSeqLocked(blocks []protocol.DocBlock) {
	syncNextBlockSeqRec(&st.NextBlockSeq, blocks)
}

func starterDocBlocksForCreatedNote(title string) []protocol.DocBlock {
	clean := strings.TrimSpace(title)
	if clean == "" {
		clean = locales.NotesEmptyTitlePlaceholder()
	}
	return []protocol.DocBlock{
		{
			ID:   "b1",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: clean}},
		},
		{
			ID:   "b2",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
		},
	}
}

func setDocBlockEditableText(blk *protocol.DocBlock, text string) {
	if blk == nil {
		return
	}
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		lvl := uint8(2)
		if blk.Kind.Heading != nil && blk.Kind.Heading.Level > 0 {
			lvl = blk.Kind.Heading.Level
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeHeading,
			Heading: &protocol.BlockHeading{Level: lvl, Text: text},
		}
	case protocol.BlockKindTypeBulleted:
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeBulleted,
			Bulleted: &protocol.BlockText{Text: text},
		}
	case protocol.BlockKindTypeNumbered:
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeNumbered,
			Numbered: &protocol.BlockText{Text: text},
		}
	case protocol.BlockKindTypeTodo:
		checked := blk.Kind.Todo != nil && blk.Kind.Todo.Checked
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeTodo,
			Todo: &protocol.BlockTodo{Checked: checked, Text: text},
		}
	case protocol.BlockKindTypeCallout:
		tone := protocol.CalloutToneTip
		var title *string
		if blk.Kind.Callout != nil {
			if blk.Kind.Callout.Tone != "" {
				tone = blk.Kind.Callout.Tone
			}
			title = blk.Kind.Callout.Title
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeCallout,
			Callout: &protocol.BlockCallout{Tone: tone, Title: title, Text: text},
		}
	case protocol.BlockKindTypeQuote:
		var attr *string
		if blk.Kind.Quote != nil {
			attr = blk.Kind.Quote.Attribution
		}
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeQuote,
			Quote: &protocol.BlockQuote{Text: text, Attribution: attr},
		}
	case protocol.BlockKindTypeCode:
		var lang *string
		if blk.Kind.Code != nil {
			lang = blk.Kind.Code.Language
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeCode,
			Code: &protocol.BlockCode{Language: lang, Code: text},
		}
	case protocol.BlockKindTypeToggle:
		blk.Kind = protocol.BlockKind{
			Type:   protocol.BlockKindTypeToggle,
			Toggle: &protocol.BlockToggle{Title: text},
		}
	case protocol.BlockKindTypeMath:
		var disp *bool
		if blk.Kind.Math != nil {
			disp = blk.Kind.Math.Display
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeMath,
			Math: &protocol.BlockMath{Expression: text, Display: disp},
		}
	case protocol.BlockKindTypeDiagram:
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeDiagram,
			Diagram: &protocol.BlockDiagram{Source: text},
		}
	case protocol.BlockKindTypeEmbed:
		var meta *protocol.EmbedMeta
		if blk.Kind.Embed != nil {
			meta = blk.Kind.Embed.Meta
		}
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeEmbed,
			Embed: &protocol.BlockEmbed{Url: strings.TrimSpace(text), Meta: meta},
		}
	case protocol.BlockKindTypeMedia:
		mk := protocol.MediaKindImage
		src := ""
		var anns *[]protocol.MediaAnnotation
		if blk.Kind.Media != nil {
			mk = blk.Kind.Media.MediaKind
			src = blk.Kind.Media.Src
			anns = blk.Kind.Media.Annotations
		}
		capCopy := text
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind:   mk,
				Src:         src,
				Caption:     &capCopy,
				Annotations: anns,
			},
		}
	default:
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeProse,
			Prose: &protocol.BlockText{Text: text},
		}
	}
}

func isDocBlockEditableKind(kind protocol.BlockKindType) bool {
	switch kind {
	case protocol.BlockKindTypeProse,
		protocol.BlockKindTypeHeading,
		protocol.BlockKindTypeBulleted,
		protocol.BlockKindTypeNumbered,
		protocol.BlockKindTypeTodo,
		protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeQuote,
		protocol.BlockKindTypeCode,
		protocol.BlockKindTypeToggle,
		protocol.BlockKindTypeMath,
		protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeEmbed,
		protocol.BlockKindTypeMedia:
		return true
	default:
		return false
	}
}

func findEditableNeighborBlock(blocks []protocol.DocBlock, currentID string, prev bool) (string, string, bool) {
	candID := currentID
	for range len(blocks) + 2 {
		nextID, ok := note.NeighborBlockID(blocks, candID, prev)
		if !ok || nextID == "" || nextID == candID {
			return "", "", false
		}
		blk := note.FindBlock(blocks, nextID)
		if blk != nil && isDocBlockEditableKind(blk.Kind.Type) {
			return blk.ID, docBlockPlainText(*blk), true
		}
		candID = nextID
	}
	return "", "", false
}

func runesToUTF16Offset(text string, runePos int) int {
	if runePos <= 0 {
		return 0
	}
	byteIdx := 0
	count := 0
	for byteIdx < len(text) && count < runePos {
		_, size := utf8.DecodeRuneInString(text[byteIdx:])
		byteIdx += size
		count++
	}
	return note.ByteToUTF16(text, byteIdx)
}

func utf16ToRuneOffset(text string, u16Offset int) int {
	byteIdx := note.UTF16ToByte(text, u16Offset)
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(text) {
		byteIdx = len(text)
	}
	return utf8.RuneCountInString(text[:byteIdx])
}

func docBlockPlainText(blk protocol.DocBlock) string {
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		if blk.Kind.Heading != nil {
			return blk.Kind.Heading.Text
		}
	case protocol.BlockKindTypeBulleted:
		if blk.Kind.Bulleted != nil {
			return blk.Kind.Bulleted.Text
		}
	case protocol.BlockKindTypeNumbered:
		if blk.Kind.Numbered != nil {
			return blk.Kind.Numbered.Text
		}
	case protocol.BlockKindTypeTodo:
		if blk.Kind.Todo != nil {
			return blk.Kind.Todo.Text
		}
	case protocol.BlockKindTypeCallout:
		if blk.Kind.Callout != nil {
			return blk.Kind.Callout.Text
		}
	case protocol.BlockKindTypeQuote:
		if blk.Kind.Quote != nil {
			return blk.Kind.Quote.Text
		}
	case protocol.BlockKindTypeCode:
		if blk.Kind.Code != nil {
			return blk.Kind.Code.Code
		}
	case protocol.BlockKindTypeToggle:
		if blk.Kind.Toggle != nil {
			return blk.Kind.Toggle.Title
		}
	case protocol.BlockKindTypeMath:
		if blk.Kind.Math != nil {
			return blk.Kind.Math.Expression
		}
	case protocol.BlockKindTypeDiagram:
		if blk.Kind.Diagram != nil {
			return blk.Kind.Diagram.Source
		}
	case protocol.BlockKindTypeEmbed:
		if blk.Kind.Embed != nil {
			return blk.Kind.Embed.Url
		}
	case protocol.BlockKindTypeMedia:
		if blk.Kind.Media != nil && blk.Kind.Media.Caption != nil {
			return *blk.Kind.Media.Caption
		}
	case protocol.BlockKindTypeProse:
		if blk.Kind.Prose != nil {
			return blk.Kind.Prose.Text
		}
	}
	return ""
}

type notesMentionItem struct {
	id    string
	token string
}

var notesMentionItems = []notesMentionItem{
	{"issue-5", "@issue #5"},
	{"issue-14", "@issue #14"},
	{"agent-shenkuo", "@agent 沈括"},
	{"agent-linhui", "@agent 林徽"},
}

func (st *Page) insertSlashBlock(s *shell.Shell, noteID string, kind protocol.BlockKindType) protocol.DocBlock {
	st.mu.Lock()
	st.NextBlockSeq++
	blockID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
	afterID := st.SlashAfterBlockID
	activeEditID := st.EditingBlockID
	replaceSlashTrigger := false
	if activeEditID != "" && afterID == activeEditID && note.FindBlock(st.DocBlocks, activeEditID) != nil {
		if strings.HasPrefix(strings.TrimSpace(st.EditDraft.Get()), "/") && len(strings.TrimSpace(st.EditDraft.Get())) <= 24 {
			replaceSlashTrigger = true
		}
	}
	var blk protocol.DocBlock
	switch kind {
	case protocol.BlockKindTypeHeading:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: ""}},
		}
		if !replaceSlashTrigger {
			blk.Kind.Heading.Text = "新章节标题"
		}
	case protocol.BlockKindTypeBulleted:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: ""}},
		}
	case protocol.BlockKindTypeNumbered:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: ""}},
		}
	case protocol.BlockKindTypeTodo:
		txt := "新增待办事项"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: txt}},
		}
	case protocol.BlockKindTypeCallout:
		title := "重点提示"
		txt := "在这里记录关键风险与协同约定。"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}},
		}
	case protocol.BlockKindTypeQuote:
		attr := "团队摘录"
		txt := "先定义清晰接口，再推进并发实现。"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt, Attribution: &attr}},
		}
	case protocol.BlockKindTypeCode:
		lang := "go"
		codeTxt := ""
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: codeTxt}},
		}
	case protocol.BlockKindTypeDivider:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeDivider},
		}
	case protocol.BlockKindTypeTable:
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeTable,
				Table: &protocol.BlockTable{
					Headers: []string{"项目", "状态", "备注"},
					Rows:    [][]string{{"", "", ""}},
				},
			},
		}
	case protocol.BlockKindTypeToggle:
		blk = protocol.DocBlock{
			ID:        blockID,
			Collapsed: new(false),
			Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "展开查看详细说明"}},
		}
	case protocol.BlockKindTypeBaseEmbed:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{}},
		}
	case protocol.BlockKindTypeMotionScene:
		title := "Motion 2D 动效演示"
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeMotionScene,
				MotionScene: &protocol.BlockMotionScene{
					Title:        &title,
					Source:       "scene('motion-embed', { duration: 3 })",
					DurationSecs: &dur,
					Height:       &h,
				},
			},
		}
	case protocol.BlockKindTypeProse:
		txt := "新段落内容"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}},
		}
	default:
		blk = bizblock.DefaultBlockForKind(kind)
		blk.ID = blockID
	}

	var ops []protocol.DocMutationOp
	var focusID string
	var focusDraft string
	if replaceSlashTrigger {
		// Replace the trigger block's kind in place while keeping its block ID.
		blk.ID = activeEditID
		st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, activeEditID, func(_ *protocol.DocBlock) protocol.DocBlock {
			return blk
		})
		ops = []protocol.DocMutationOp{{
			Op:          protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{Block: blk},
		}}
		if isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.docSave.ResetClean(false)
		} else {
			st.EditingBlockID = ""
		}
	} else {
		var afterPtr *string
		if afterID != "" && note.FindBlock(st.DocBlocks, afterID) != nil {
			afterPtr = &afterID
		}
		st.DocBlocks = note.InsertBlockAfter(st.DocBlocks, afterPtr, blk)
		ops = []protocol.DocMutationOp{{
			Op: protocol.DocMutationOpInsertBlock,
			InsertBlock: &protocol.DocMutationInsertBlock{
				Block:        blk,
				AfterBlockId: afterPtr,
			},
		}}
		if isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.docSave.ResetClean(false)
		}
	}
	st.SlashMenuOpen = false
	st.MentionMenuOpen = false
	st.SlashAfterBlockID = ""
	st.LastStatusMsg = fmt.Sprintf("已插入 %s 块", kind)
	st.mu.Unlock()

	if focusID != "" {
		st.EditDraft.Set(focusDraft)
	}
	_ = st.applyDocOps(s, noteID, ops, "insert "+string(kind))
	st.emitPresenceAsync(s, noteID, blk.ID, "inserting")
	st.markViewDirty(s)
	return blk
}

func (st *Page) deleteDocBlock(s *shell.Shell, noteID, blockID string) {
	st.mu.Lock()
	st.DocBlocks = note.DeleteBlockByID(st.DocBlocks, blockID)
	if st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
		st.docSave.ResetClean(false)
	}
	if strings.HasPrefix(st.editingTableCell, blockID+":") {
		st.editingTableCell = ""
	}
	st.LastStatusMsg = "已删除块 " + blockID
	st.mu.Unlock()

	op := protocol.DocMutationOp{
		Op:          protocol.DocMutationOpDeleteBlock,
		DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: blockID},
	}
	_ = st.applyDocOps(s, noteID, []protocol.DocMutationOp{op}, "delete block "+blockID)
	st.emitPresenceAsync(s, noteID, blockID, "deleted")
	st.bumpDoc(s)
}

func (st *Page) moveDocBlock(s *shell.Shell, noteID, blockID string, delta int) bool {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(st.DocBlocks) {
		st.mu.Unlock()
		return false
	}
	st.DocBlocks[idx], st.DocBlocks[target] = st.DocBlocks[target], st.DocBlocks[idx]
	var afterID *string
	if target > 0 {
		prev := st.DocBlocks[target-1].ID
		afterID = &prev
	}
	st.LastStatusMsg = fmt.Sprintf("已移动块 %s", blockID)
	st.mu.Unlock()

	_ = st.applyDocOps(s, noteID, []protocol.DocMutationOp{{
		Op: protocol.DocMutationOpMoveBlock,
		MoveBlock: &protocol.DocMutationMoveBlock{
			BlockId:      blockID,
			AfterBlockId: afterID,
		},
	}}, "move block "+blockID)
	st.markViewDirty(s)
	return true
}

func (st *Page) duplicateDocBlock(s *shell.Shell, noteID, blockID string) protocol.DocBlock {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return protocol.DocBlock{}
	}
	st.NextBlockSeq++
	clone := st.DocBlocks[idx]
	clone.ID = fmt.Sprintf("blk_%d", st.NextBlockSeq)
	updated := make([]protocol.DocBlock, 0, len(st.DocBlocks)+1)
	updated = append(updated, st.DocBlocks[:idx+1]...)
	updated = append(updated, clone)
	updated = append(updated, st.DocBlocks[idx+1:]...)
	st.DocBlocks = updated
	st.LastStatusMsg = "已复制块 " + clone.ID
	st.mu.Unlock()

	after := blockID
	_ = st.applyDocOps(s, noteID, []protocol.DocMutationOp{{
		Op: protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{
			AfterBlockId: &after,
			Block:        clone,
		},
	}}, "duplicate block "+blockID)
	st.markViewDirty(s)
	return clone
}

func (st *Page) convertDocBlockType(s *shell.Shell, noteID, blockID string, target protocol.BlockKindType) bool {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return false
	}
	txt := docBlockPlainText(st.DocBlocks[idx])
	if st.EditingBlockID == blockID {
		draftTxt := st.EditDraft.Get()
		if draftTxt != "" {
			txt = draftTxt
		}
	}
	if strings.TrimSpace(txt) == "" {
		txt = "新建内容块"
	}
	var nextKind protocol.BlockKind
	switch target {
	case protocol.BlockKindTypeHeading:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: txt}}
	case protocol.BlockKindTypeBulleted:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: txt}}
	case protocol.BlockKindTypeNumbered:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: txt}}
	case protocol.BlockKindTypeTodo:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: txt}}
	case protocol.BlockKindTypeCallout:
		title := "提示"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}}
	case protocol.BlockKindTypeQuote:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt}}
	case protocol.BlockKindTypeCode:
		lang := "go"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: txt}}
	case protocol.BlockKindTypeToggle:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: txt}}
	case protocol.BlockKindTypeBaseEmbed:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{}}
	case protocol.BlockKindTypeMotionScene:
		title := txt
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeMotionScene, MotionScene: &protocol.BlockMotionScene{Title: &title, Source: "scene('embed')", DurationSecs: &dur, Height: &h}}
	default:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}}
	}
	st.DocBlocks[idx].Kind = nextKind
	updatedBlk := st.DocBlocks[idx]
	st.LastStatusMsg = fmt.Sprintf("已转换为 %s", target)
	st.mu.Unlock()

	_ = st.applyDocOps(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpUpdateBlock,
		UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
	}}, "convert block "+blockID)
	st.bumpDoc(s)
	return true
}

func (st *Page) applyInlineFormat(s *shell.Shell, blockID, format string) {
	cur := st.EditDraft.Get()
	if cur == "" {
		cur = "选中文本"
	}
	switch format {
	case "bold":
		st.EditDraft.Set("**" + cur + "**")
	case "italic":
		st.EditDraft.Set("*" + cur + "*")
	case "code":
		st.EditDraft.Set("`" + cur + "`")
	case "link":
		st.EditDraft.Set("[" + cur + "](https://vibevalley.dev)")
	case "suggest":
		st.mu.Lock()
		st.NextBlockSeq++
		sugID := fmt.Sprintf("sug-inline-%d", st.NextBlockSeq)
		st.Suggestions = append([]noteSuggestionItem{{
			ID:         sugID,
			NoteID:     st.SelectedNoteID.Peek(),
			Origin:     "human:" + sugID,
			Author:     "user",
			Path:       "structure/doc.json",
			BlockKey:   blockID,
			Summary:    "建议修订: " + nfTruncateRunes(cur, 24),
			BeforeText: cur,
			AfterText:  cur,
			Status:     "pending",
		}}, st.Suggestions...)
		st.LastStatusMsg = "已提交内联建议 " + sugID
		st.mu.Unlock()
		st.bumpChrome(s)
		return
	}
	noteID := st.SelectedNoteID.Get()
	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, st.EditDraft.Get())
	if !platform.IsAppRunning() && s != nil {
		st.bumpDoc(s)
	}
}

func (st *Page) insertInlineMention(s *shell.Shell, token string) {
	cur := st.EditDraft.Get()
	if stripped, ok := strings.CutSuffix(cur, "@"); ok {
		cur = stripped
	}
	if cur != "" && !strings.HasSuffix(cur, " ") {
		cur += " "
	}
	nextVal := cur + token + " "
	st.EditDraft.Set(nextVal)
	st.mu.Lock()
	st.MentionMenuOpen = false
	blockID := st.EditingBlockID
	st.LastStatusMsg = "已插入引用 " + token
	st.mu.Unlock()
	if blockID != "" {
		st.updateLocalBlockDraftAndScheduleSave(s, st.SelectedNoteID.Get(), blockID, nextVal)
	}
	st.bumpOverlay(s)
}

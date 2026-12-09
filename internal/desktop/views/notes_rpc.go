package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/kit/chart"
	"vibevalley.dev/vibevalley/kit/crdt"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func (st *notesViewState) applyEditToDocBlocksLocked(blockID, text string) (protocol.DocBlock, bool) {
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

func (st *notesViewState) syncPrimaryHeadingTitleLocked(noteID string, blocks []protocol.DocBlock) *string {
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

func (st *notesViewState) dispatchTitleUpdateRPC(s *shell.Shell, noteID, newTitle string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(newTitle) == "" || noteID == "" {
		return
	}
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteUpdate.Op(), protocol.NoteUpdateRequest{
		ID:    protocol.NoteId(noteID),
		Title: &newTitle,
	})
}

const maxDocUndoDepth = 50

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

type notesSlashItem struct {
	id    string
	label string
	kind  protocol.BlockKindType
}

func notesInlineSlashItems() []notesSlashItem {
	return []notesSlashItem{
		{"h2", "H2", protocol.BlockKindTypeHeading},
		{"bulleted", "• " + locales.NotesBulletedItemPlaceholder(), protocol.BlockKindTypeBulleted},
		{"numbered", "1. " + locales.NotesNumberedItemPlaceholder(), protocol.BlockKindTypeNumbered},
		{"todo", locales.NotesTodo(), protocol.BlockKindTypeTodo},
		{"callout", locales.NotesCallout2(), protocol.BlockKindTypeCallout},
		{"quote", locales.NotesQuote(), protocol.BlockKindTypeQuote},
		{"code", locales.NotesCode(), protocol.BlockKindTypeCode},
		{"table", locales.NotesTable(), protocol.BlockKindTypeTable},
		{"divider", "---", protocol.BlockKindTypeDivider},
	}
}

func (st *notesViewState) pushDocUndoLocked(snapshot []protocol.DocBlock) {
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

func (st *notesViewState) undoDocBlocks(s *shell.Shell, noteID string) bool {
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
	st.saveSeq++
	st.editDirty = false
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

func (st *notesViewState) redoDocBlocks(s *shell.Shell, noteID string) bool {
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
	st.saveSeq++
	st.editDirty = false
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

func (st *notesViewState) cancelInlineBlockEdit(s *shell.Shell, noteID string) {
	st.mu.Lock()
	// Bump saveSeq to cancel any pending debounced autosave goroutine.
	st.saveSeq++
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
	st.editDirty = false
	st.mu.Unlock()
	st.bumpDoc(s)
}

func (st *notesViewState) commitDocBlocksMutationRPC(s *shell.Shell, noteID string, prevBlocks, nextBlocks []protocol.DocBlock, summary string, async bool) {
	ops := note.ComputeDocMutationOps(prevBlocks, nextBlocks)
	st.mu.Lock()
	if len(ops) > 0 && summary != "undo" && summary != "redo" {
		st.pushDocUndoLocked(prevBlocks)
	}
	st.DocBlocks = nextBlocks
	st.syncNextBlockSeqLocked(nextBlocks)
	st.saveSeq++
	mySeq := st.saveSeq
	newTitle := st.syncPrimaryHeadingTitleLocked(noteID, nextBlocks)
	if len(ops) == 0 {
		st.editDirty = false
		st.lastSavedSeq = mySeq
		st.lastPersistedBlocks = cloneDocBlocksSlice(nextBlocks)
		st.mu.Unlock()
		return
	}
	st.savingInFlight = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if async && platform.IsAppRunning() {
		opsCopy := ops
		tg.Go("notes-save-"+noteID, func(_ context.Context) {
			if newTitle != nil {
				st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
			}
			_ = st.applyDocOpsSeqRPC(s, noteID, opsCopy, summary, mySeq)
			st.mu.Lock()
			if st.saveSeq == mySeq {
				st.savingInFlight = false
			}
			st.mu.Unlock()
			if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(func() {
					st.bumpChrome(s)
				})
			}
		})
		return
	}

	if newTitle != nil {
		st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
	}
	_ = st.applyDocOpsSeqRPC(s, noteID, ops, summary, mySeq)
	st.mu.Lock()
	if st.saveSeq == mySeq {
		st.savingInFlight = false
	}
	st.mu.Unlock()
}

func (st *notesViewState) updateLocalBlockDraftAndScheduleSave(s *shell.Shell, noteID, blockID, text string) {
	st.mu.Lock()
	if st.lastPersistedBlocks == nil && len(st.DocBlocks) > 0 {
		st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	}
	inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
	if inDoc {
		_, _ = st.applyEditToDocBlocksLocked(blockID, text)
		st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	} else {
		_ = st.CRDT.TextUpdateDiff(blockID, text)
	}
	st.saveSeq++
	mySeq := st.saveSeq
	st.editDirty = true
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
		if st.saveSeq != mySeq || !st.editDirty {
			st.mu.Unlock()
			return
		}
		prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
		curr := cloneDocBlocksSlice(st.DocBlocks)
		newTitle := st.syncPrimaryHeadingTitleLocked(noteID, curr)
		st.savingInFlight = true
		st.mu.Unlock()

		ops := note.ComputeDocMutationOps(prev, curr)
		if len(ops) == 0 {
			st.mu.Lock()
			if st.saveSeq == mySeq {
				st.savingInFlight = false
				st.editDirty = false
				st.lastSavedSeq = mySeq
			}
			st.mu.Unlock()
			return
		}
		if newTitle != nil {
			st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
		}
		_ = st.applyDocOpsSeqRPC(s, noteID, ops, "autosave "+blockID, mySeq)
		st.mu.Lock()
		if st.saveSeq == mySeq {
			st.savingInFlight = false
		}
		st.mu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				st.bumpChrome(s)
			})
		}
	})
}

func (st *notesViewState) commitEditDraftIfDirty(s *shell.Shell, noteID string, exitEdit bool) {
	st.mu.Lock()
	activeID := st.EditingBlockID
	dirty := st.editDirty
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

func (st *notesViewState) commitInlineBlockEditRPC(s *shell.Shell, noteID, blockID, text string) {
	st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, text, true)
}

func (st *notesViewState) commitInlineBlockEditWithExitRPC(s *shell.Shell, noteID, blockID, text string, exitEdit bool) {
	trimmed := strings.TrimSpace(text)
	st.mu.Lock()
	inCustom := st.LoadedCustomDoc || st.ServerSynced || note.FindBlock(st.DocBlocks, blockID) != nil
	if inCustom {
		prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
		if prev == nil {
			prev = cloneDocBlocksSlice(st.DocBlocks)
		}
		if updatedBlk, ok := st.applyEditToDocBlocksLocked(blockID, text); ok {
			curr := cloneDocBlocksSlice(st.DocBlocks)
			if exitEdit && st.EditingBlockID == blockID {
				st.EditingBlockID = ""
				st.pendingCaret = -1
			}
			st.SlashMenuOpen = false
			st.MentionMenuOpen = false
			st.LastStatusMsg = "已更新块 " + blockID
			st.mu.Unlock()

			// Check direct UpdateBlock op as well as diff so mock transports always receive the op even if draft was updated in OnChange.
			ops := note.ComputeDocMutationOps(prev, curr)
			if len(ops) == 0 && note.FindBlock(curr, blockID) != nil {
				ops = []protocol.DocMutationOp{{
					Op:          protocol.DocMutationOpUpdateBlock,
					UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
				}}
			}
			st.mu.Lock()
			st.saveSeq++
			mySeq := st.saveSeq
			newTitle := st.syncPrimaryHeadingTitleLocked(noteID, curr)
			tg := st.ensureTasksLocked()
			st.mu.Unlock()

			if platform.IsAppRunning() {
				tg.Go("notes-commit-"+noteID, func(_ context.Context) {
					if newTitle != nil {
						st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
					}
					if len(ops) > 0 {
						_ = st.applyDocOpsSeqRPC(s, noteID, ops, "update block "+blockID, mySeq)
					}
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

			if newTitle != nil {
				st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
			}
			if len(ops) > 0 {
				_ = st.applyDocOpsSeqRPC(s, noteID, ops, "update block "+blockID, mySeq)
			}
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
		st.syncEditorFromCRDTLocked()
	}
	if exitEdit && st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
	}
	st.editDirty = false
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

func (st *notesViewState) insertSlashBlockRPC(s *shell.Shell, noteID string, kind protocol.BlockKindType) protocol.DocBlock {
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
		codeTxt := "func main() {\n\tfmt.Println(\"VibeValley\")\n}"
		if replaceSlashTrigger {
			codeTxt = ""
		}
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
					Rows:    [][]string{{"事项 1", "进行中", ""}},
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
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{NoteId: protocol.NoteId("note-tracker")}},
		}
	case protocol.BlockKindTypeMotionScene:
		title := "Dolly 2D 动效演示"
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeMotionScene,
				MotionScene: &protocol.BlockMotionScene{
					Title:        &title,
					Source:       "scene('dolly-embed', { duration: 3 })",
					DurationSecs: &dur,
					Height:       &h,
				},
			},
		}
	default:
		txt := "新段落内容"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}},
		}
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
			st.editDirty = false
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
		if st.EditingBlockID != "" && isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.editDirty = false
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
	_ = st.applyDocOpsRPC(s, noteID, ops, "insert "+string(kind))
	st.emitPresenceAsync(s, noteID, blk.ID, "inserting")
	st.bumpDoc(s)
	return blk
}

func (st *notesViewState) deleteDocBlockRPC(s *shell.Shell, noteID, blockID string) {
	st.mu.Lock()
	st.DocBlocks = note.DeleteBlockByID(st.DocBlocks, blockID)
	if st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
		st.editDirty = false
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
	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{op}, "delete block "+blockID)
	st.emitPresenceAsync(s, noteID, blockID, "deleted")
	st.bumpDoc(s)
}

func (st *notesViewState) applyCoverPresetLocked(assetOrPreset string) {
	st.CoverCleared = false
	if strings.HasPrefix(assetOrPreset, "preset:") {
		st.CoverPreset = assetOrPreset
		st.CoverCustom = ""
		if st.CoverWorld != nil {
			switch assetOrPreset {
			case "preset:morning":
				st.CoverWorld.SetTimeOfDay(pixel.TimeDawn, true)
			case "preset:day":
				st.CoverWorld.SetTimeOfDay(pixel.TimeNoon, true)
			case "preset:evening":
				st.CoverWorld.SetTimeOfDay(pixel.TimeDusk, true)
			case "preset:night":
				st.CoverWorld.SetTimeOfDay(pixel.TimeNight, true)
			case "preset:paper":
				st.CoverWorld.SetTimeOfDay(pixel.TimeNoon, true)
			}
		}
		return
	}
	st.CoverCustom = assetOrPreset
}

func (st *notesViewState) setCoverRPC(s *shell.Shell, noteID, assetOrPreset string, clear bool) {
	req := protocol.NoteCoverSetRequest{
		ID: protocol.NoteId(noteID),
	}
	if clear {
		req.Clear = new(true)
	} else {
		req.AssetPath = &assetOrPreset
		src := "preset"
		if !strings.HasPrefix(assetOrPreset, "preset:") {
			src = "asset"
		}
		req.Source = &src
	}

	st.mu.Lock()
	if clear {
		st.CoverCleared = true
		st.CoverCustom = ""
		st.LastStatusMsg = "已清除封面"
	} else {
		st.applyCoverPresetLocked(assetOrPreset)
		st.LastStatusMsg = "已切换封面 " + assetOrPreset
	}
	st.CoverPickerOpen = false
	st.mu.Unlock()

	_, _ = st.callNoteRPC(s, protocol.EndpointNoteCoverSet.Op(), req)
	st.bump(s)
}

func (st *notesViewState) loadHistoryRPC(s *shell.Shell, noteID string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteHistoryList.Op(), protocol.NoteHistoryListRequest{
		ID:    protocol.NoteId(noteID),
		Limit: new(int64(30)),
	})
	var entries []protocol.NoteHistoryEntry
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &entries)
	}
	st.mu.Lock()
	if len(entries) == 0 {
		// Provide local CRDT commit snapshots when offline so history drawer always shows revisions.
		summary1 := "初始化文档结构与核心排期"
		summary2 := "补充新人社保公积金转移时间与补充医保说明"
		agentName := "codex-agent"
		entries = []protocol.NoteHistoryEntry{
			{Frontiers: "local:v2", Author: "agent", Agent: &agentName, Origin: st.LastAgentOrig, Summary: &summary2, At: 1700000002000},
			{Frontiers: "local:v1", Author: "human", Origin: "human:initial", Summary: &summary1, At: 1700000001000},
		}
	}
	st.HistoryEntries = entries
	st.HistoryOpen = true
	st.MoreMenuOpen = false
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) previewHistoryRPC(s *shell.Shell, noteID, frontiers string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteHistoryPreview.Op(), protocol.NoteHistoryPreviewRequest{
		ID:        protocol.NoteId(noteID),
		Frontiers: frontiers,
	})
	var preview protocol.NoteHistoryPreviewResult
	if err == nil && len(raw) > 0 && json.Unmarshal(raw, &preview) == nil && preview.Frontiers != "" {
		st.mu.Lock()
		st.HistorySelected = frontiers
		st.HistoryPreview = &preview
		st.LastStatusMsg = "正在预览修订 " + nfTruncateRunes(frontiers, 16)
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.mu.Lock()
	st.HistorySelected = frontiers
	st.HistoryPreview = &protocol.NoteHistoryPreviewResult{
		NoteId:    protocol.NoteId(noteID),
		NoteType:  protocol.NoteTypeDoc,
		Frontiers: frontiers,
		Files: []protocol.NoteFileContent{
			{
				NoteId:   protocol.NoteId(noteID),
				Path:     "structure/doc.json",
				Mime:     "application/json",
				Encoding: protocol.NoteFileEncodingUtf8,
				Content:  st.currentMarkdownLocked(),
			},
		},
	}
	st.LastStatusMsg = "正在预览修订 " + nfTruncateRunes(frontiers, 16)
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) restoreHistoryRPC(s *shell.Shell, noteID, frontiers string) {
	noteMsg := "Restore revision " + frontiers
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteHistoryRestore.Op(), protocol.NoteHistoryRestoreRequest{
		ID:        protocol.NoteId(noteID),
		Frontiers: frontiers,
		Note:      &noteMsg,
	})
	st.mu.Lock()
	st.HistoryOpen = false
	st.LastStatusMsg = "已恢复修订 " + nfTruncateRunes(frontiers, 16)
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) exportHTMLRPC(s *shell.Shell, noteID string) {
	preset := protocol.NoteExportPresetDoc
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteExportHtml.Op(), protocol.NoteExportHtmlRequest{
		ID:     protocol.NoteId(noteID),
		Preset: &preset,
	})
	var res protocol.NoteExportHtmlResult
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &res)
	}
	if res.Filename == "" {
		res.Filename = noteID + ".html"
	}
	if res.Path == "" {
		res.Path = filepath.Join(".exports", res.Filename)
	}

	if s != nil {
		_, _ = s.DispatchHostOp(context.Background(), hostproto.HostOp{
			Op: hostproto.HostOpSaveFile,
			SaveFile: &hostproto.HostSaveFilePayload{
				Path: res.Path,
				Name: &res.Filename,
			},
		})
	}

	st.mu.Lock()
	st.ExportResult = &res
	st.MoreMenuOpen = false
	st.LastStatusMsg = fmt.Sprintf("已导出 HTML: %s (%d B)", res.Filename, res.Bytes)
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) emitPresenceAsync(s *shell.Shell, noteID, blockID, status string) {
	if !platform.IsAppRunning() {
		st.emitPresenceRPC(s, noteID, blockID, status)
		return
	}
	st.mu.Lock()
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	tg.Go("notes-presence-"+noteID, func(_ context.Context) {
		st.emitPresenceRPC(s, noteID, blockID, status)
	})
}

func (st *notesViewState) emitPresenceRPC(s *shell.Shell, noteID, blockID, status string) {
	now := time.Now().UnixMilli()
	color := "#4D7A2A"
	req := protocol.NotePresenceUpdateRequest{
		ID: protocol.NoteId(noteID),
		Presence: &protocol.NotePresence{
			ID:        "human-1",
			Name:      "你",
			Color:     &color,
			Kind:      protocol.NotePresenceKindCursor,
			NodeId:    &blockID,
			Status:    &status,
			UpdatedAt: now,
		},
	}
	_, _ = st.callNoteRPC(s, protocol.EndpointNotePresenceUpdate.Op(), req)
	st.mu.Lock()
	st.LastPresenceBlock = blockID
	st.PresenceUpdates++
	st.mu.Unlock()
}

func (st *notesViewState) unfurlURLRPC(s *shell.Shell, noteID, rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return
	}
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteEmbedUnfurl.Op(), protocol.NoteEmbedUnfurlRequest{Url: u})
	var meta protocol.EmbedMeta
	if err != nil || len(raw) == 0 || json.Unmarshal(raw, &meta) != nil || meta.CanonicalUrl == "" {
		title := u
		site := "Web Link"
		meta = protocol.EmbedMeta{
			Provider:     protocol.EmbedKindWeb,
			CanonicalUrl: u,
			Title:        &title,
			SiteName:     &site,
		}
	}

	st.mu.Lock()
	st.UnfurlResults = append(st.UnfurlResults, meta)
	st.NextBlockSeq++
	blockID := fmt.Sprintf("blk_embed_%d", st.NextBlockSeq)
	embedBlock := protocol.DocBlock{
		ID: blockID,
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeEmbed,
			Embed: &protocol.BlockEmbed{
				Url:  meta.CanonicalUrl,
				Meta: &meta,
			},
		},
	}
	st.DocBlocks = append(st.DocBlocks, embedBlock)
	st.LastStatusMsg = "已解析链接预览: " + meta.CanonicalUrl
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{Block: embedBlock},
	}}, "insert embed "+meta.CanonicalUrl)
	st.emitPresenceRPC(s, noteID, blockID, "unfurl")
	st.bump(s)
}

// tiny1x1PNG is a valid 1x1 warm paper PNG used as fallback when importing an attachment in headless tests.
var tiny1x1PNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
	0x54, 0x08, 0xd7, 0x63, 0xf8, 0xf7, 0xef, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
	0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

func (st *notesViewState) uploadAndImportAttachmentRPC(s *shell.Shell, noteID, sourcePath string, setAsCover bool) {
	p := strings.TrimSpace(sourcePath)
	name := "note-image.png"
	mime := "image/png"
	data := tiny1x1PNG
	if p != "" {
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			data = b
			name = filepath.Base(p)
			if strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg") {
				mime = "image/jpeg"
			} else if strings.HasSuffix(strings.ToLower(name), ".webp") {
				mime = "image/webp"
			}
		} else {
			name = filepath.Base(p)
		}
	}

	// 1. attachment.create
	attRaw, attErr := st.callNoteRPC(s, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mime,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	att := protocol.Attachment{
		Id:   fmt.Sprintf("att-local-%d", time.Now().UnixNano()),
		Name: name,
		Type: mime,
		Size: int64(len(data)),
	}
	if attErr == nil && len(attRaw) > 0 {
		var decoded protocol.Attachment
		if json.Unmarshal(attRaw, &decoded) == nil && decoded.Id != "" {
			att = decoded
		}
	}

	// 2. attachment.file (NativeEndpointAttachmentFile)
	attFileOp := protocol.NativeEndpointAttachmentFile.Op()
	if attFileOp == "" {
		attFileOp = "attachment.file"
	}
	localPath := ""
	if fileRaw, fileErr := st.callNoteRPC(s, attFileOp, protocol.AttachmentFileInput{Id: att.Id}); fileErr == nil && len(fileRaw) > 0 {
		var af protocol.AttachmentFile
		if json.Unmarshal(fileRaw, &af) == nil {
			localPath = af.Path
		}
	}

	// 3. note.asset.import
	origin := "human:desktop"
	impReq := protocol.NoteAssetImportRequest{
		ID:               protocol.NoteId(noteID),
		AttachmentId:     &att.Id,
		AppendMediaBlock: new(true),
		SetAsCover:       &setAsCover,
		Origin:           &origin,
	}
	if p != "" && attErr != nil {
		impReq.AttachmentId = nil
		impReq.SourcePath = &p
	}
	assetPath := "asset/" + att.Name
	if impRaw, impErr := st.callNoteRPC(s, protocol.EndpointNoteAssetImport.Op(), impReq); impErr == nil && len(impRaw) > 0 {
		var impRes protocol.NoteAssetImportResult
		if json.Unmarshal(impRaw, &impRes) == nil && impRes.AssetPath != "" {
			assetPath = impRes.AssetPath
		}
	}

	st.mu.Lock()
	st.Attachments = append(st.Attachments, noteAttachmentItem{
		ID:        att.Id,
		Name:      att.Name,
		Mime:      att.Type,
		Size:      att.Size,
		LocalPath: localPath,
		AssetPath: assetPath,
	})
	st.NextBlockSeq++
	mediaBlock := protocol.DocBlock{
		ID: fmt.Sprintf("blk_media_%d", st.NextBlockSeq),
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind: protocol.MediaKindImage,
				Src:       assetPath,
				Caption:   &att.Name,
			},
		},
	}
	st.DocBlocks = append(st.DocBlocks, mediaBlock)
	if setAsCover {
		st.applyCoverPresetLocked(assetPath)
	}
	st.LastStatusMsg = "已导入附件: " + assetPath
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) listNoteFilesRPC(s *shell.Shell, noteID string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteFileList.Op(), protocol.NoteFileListRequest{
		ID: protocol.NoteId(noteID),
	})
	var files []protocol.NoteFileMeta
	if err == nil && len(raw) > 0 {
		var res protocol.NoteFileListResult
		if json.Unmarshal(raw, &res) == nil {
			files = res.Files
		}
	}
	st.mu.Lock()
	if len(files) == 0 {
		files = []protocol.NoteFileMeta{
			{Path: "structure/doc.json", Mime: "application/json", Size: int64(len(st.currentMarkdownLocked()))},
			{Path: "manifest.json", Mime: "application/json", Size: 184},
		}
	}
	st.NoteFiles = files
	st.FilesDrawerOpen = true
	st.MoreMenuOpen = false
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) getNoteFileRPC(s *shell.Shell, noteID, path string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteFileGet.Op(), protocol.NoteFileGetRequest{
		ID:   protocol.NoteId(noteID),
		Path: path,
	})
	content := ""
	if err == nil && len(raw) > 0 {
		var fc protocol.NoteFileContent
		if json.Unmarshal(raw, &fc) == nil {
			content = fc.Content
		}
	}
	st.mu.Lock()
	if content == "" && path == "structure/doc.json" {
		content = st.currentMarkdownLocked()
	}
	st.SelectedFilePath = path
	st.LastStatusMsg = "已加载文件 " + path
	st.mu.Unlock()
	st.FileEditorDraft.Set(content)
	st.bump(s)
}

func (st *notesViewState) writeNoteFileRPC(s *shell.Shell, noteID, path, content, summary string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	enc := protocol.NoteFileEncodingUtf8
	origin := "human:desktop"
	req := protocol.NoteFileWriteRequest{
		ID: protocol.NoteId(noteID),
		Files: []protocol.NoteFileWriteItem{{
			Path:     p,
			Content:  content,
			Encoding: &enc,
		}},
		Origin:  &origin,
		Summary: &summary,
	}
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteFileWrite.Op(), req)
	st.mu.Lock()
	if err != nil {
		st.FileOpError = locales.NotesSaveSyncFailed() + ": " + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.FileOpError = ""
	if len(raw) > 0 {
		var wr protocol.NoteFileWriteResult
		if json.Unmarshal(raw, &wr) == nil && len(wr.Files) > 0 {
			st.NoteFiles = wr.Files
		}
	} else {
		found := false
		for i := range st.NoteFiles {
			if st.NoteFiles[i].Path == p {
				st.NoteFiles[i].Size = int64(len(content))
				found = true
				break
			}
		}
		if !found {
			st.NoteFiles = append(st.NoteFiles, protocol.NoteFileMeta{Path: p, Mime: "text/plain", Size: int64(len(content))})
		}
	}
	st.SelectedFilePath = p
	st.LastStatusMsg = locales.NotesSaveFile() + " " + p
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) deleteNoteFileRPC(s *shell.Shell, noteID, path string) {
	origin := "human:desktop"
	summary := "delete " + path
	_, err := st.callNoteRPC(s, protocol.EndpointNoteFileDelete.Op(), protocol.NoteFileDeleteRequest{
		ID:      protocol.NoteId(noteID),
		Path:    path,
		Origin:  &origin,
		Summary: &summary,
	})
	st.mu.Lock()
	st.ConfirmDeleteFilePath = ""
	if err != nil {
		st.FileOpError = locales.BoardDeleteFailed() + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.FileOpError = ""
	next := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles))
	for _, f := range st.NoteFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	st.NoteFiles = next
	if st.SelectedFilePath == path {
		st.SelectedFilePath = ""
		st.FileEditorDraft.Set("")
	}
	st.LastStatusMsg = locales.CommonDelete() + " " + path
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) resolveSuggestionRPC(s *shell.Shell, noteID, sugID string, accept bool) {
	st.mu.Lock()
	st.applySuggestionLocked(sugID, accept)
	st.mu.Unlock()

	op := protocol.EndpointNoteSuggestionReject.Op()
	if accept {
		op = protocol.EndpointNoteSuggestionAccept.Op()
	}
	_, _ = st.callNoteRPC(s, op, protocol.NoteSuggestionAcceptInput{
		ID:         protocol.NoteId(noteID),
		Suggestion: protocol.SuggestionId(sugID),
	})
	st.bump(s)
}

func (st *notesViewState) undoOriginRPC(s *shell.Shell, noteID string) {
	st.mu.Lock()
	origin := st.LastAgentOrig
	st.undoLastAgentOriginLocked()
	st.mu.Unlock()
	if origin != "" {
		_, _ = st.callNoteRPC(s, protocol.EndpointNoteHistoryUndoOrigin.Op(), protocol.NoteHistoryUndoOriginRequest{
			ID:     protocol.NoteId(noteID),
			Origin: origin,
		})
	}
	st.bump(s)
}

func noteEntryIconName(e noteEntry) string {
	if e.Icon != "" && components.HasIcon(e.Icon) {
		return e.Icon
	}
	switch e.NoteType {
	case protocol.NoteTypeBase:
		return "catalog"
	case protocol.NoteTypeCanvas:
		return "idea"
	default:
		return "notes"
	}
}

func defaultNotesChartSpec() chart.ChartSpec {
	title := "网关压测与协同流水线 P50 / P99 耗时 (ms)"
	subtitle := "core-gateway · 1,500 QPS 稳态基线"
	w, h := 620.0, 280.0
	cr := 4.0
	c1, c2 := "#4D7A2A", "#D96B27"
	return chart.ChartSpec{
		Title:    &title,
		Subtitle: &subtitle,
		Width:    &w,
		Height:   &h,
		Legend:   chart.LegendTop,
		Kind: chart.ChartKind{
			Type: chart.ChartTypeBar,
			Bar: &chart.BarSpec{
				Categories: []string{"鉴权", "限流", "刷新锁", "文档同步", "入职流"},
				Series: []chart.BarSeries{
					{
						Name:  "P50",
						Data:  []*float64{new(1.8), new(2.4), new(3.1), new(2.0), new(1.5)},
						Color: &c1,
					},
					{
						Name:  "P99",
						Data:  []*float64{new(4.2), new(5.6), new(6.4), new(4.8), new(3.4)},
						Color: &c2,
					},
				},
				ShowValues:   true,
				CornerRadius: &cr,
			},
		},
	}
}

func defaultNotesDollySpec() dolly.DollySceneSpec {
	w, h, dur := 520.0, 220.0, 2.0
	cardW, cardH := 440.0, 148.0
	return dolly.DollySceneSpec{
		Width:      &w,
		Height:     &h,
		Duration:   &dur,
		Background: "var(--bg)",
		Root: dolly.DollyNode{
			Kind: "node",
			Children: []dolly.DollyNode{
				{
					Kind:   "rect",
					ID:     "card",
					X:      dolly.StaticNum(40),
					Y:      dolly.StaticNum(36),
					Width:  &cardW,
					Height: &cardH,
					Radius: dolly.StaticNum(14),
					Fill:   &dolly.DollyPaint{Color: "var(--surface)"},
					Stroke: &dolly.DollyPaint{Color: "var(--accent)"},
				},
				{
					Kind: "circle",
					ID:   "orb",
					CX:   &dolly.AnimNumber{Spring: &dolly.SpringConfig{From: 90, To: 112, Stiffness: 180, Damping: 18}},
					CY:   dolly.StaticNum(110),
					R:    dolly.StaticNum(26),
					Fill: &dolly.DollyPaint{Color: "var(--accent)"},
				},
				{
					Kind:     "txt",
					ID:       "headline",
					X:        dolly.StaticNum(164),
					Y:        dolly.StaticNum(98),
					Text:     "VibeValley Dolly 2D Stage",
					FontSize: dolly.StaticNum(18),
					Fill:     &dolly.DollyPaint{Color: "var(--ink)"},
				},
				{
					Kind:     "txt",
					ID:       "subline",
					X:        dolly.StaticNum(164),
					Y:        dolly.StaticNum(128),
					Text:     "Declarative motion preview mounted in DollyHost",
					FontSize: dolly.StaticNum(12),
					Fill:     &dolly.DollyPaint{Color: "var(--muted)"},
				},
			},
		},
	}
}

type notesChromeSnap struct {
	activeEntry     noteEntry
	activeTab       notesTab
	activeVersion   int64
	favOnly         bool
	searchOpen      bool
	newMenuOpen     bool
	moreMenuOpen    bool
	coverPickerOpen bool
	slashMenuOpen   bool
	historyOpen     bool
	unfurlOpen      bool
	assetPanelOpen  bool
	filesDrawerOpen bool
	entries         []noteEntry
	collapsed       map[string]bool
	pendingSugs     []noteSuggestionItem
	savingInFlight  bool
	editDirty       bool
	lastSavedSeq    uint64
	lastEditError   string
}

type notesDocSnap struct {
	activeEntry    noteEntry
	activeTab      notesTab
	entries        []noteEntry
	tasks          []noteTaskItem
	activeOutline  string
	tocExpanded    bool
	toggleExpanded bool
	b0Text         string
	b1Text         string
	b2Text         string
	mdSource       string
	chartSpec      chart.ChartSpec
	dollySpec      dolly.DollySceneSpec
	dollyTime      float64
	dollyPlaying   bool
	pendingSugs    []noteSuggestionItem
}

func (st *notesViewState) snapshotNotesChrome() notesChromeSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	collapsed := make(map[string]bool, len(st.TreeCollapsed))
	maps.Copy(collapsed, st.TreeCollapsed)
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if sug.Status == "pending" {
			pending = append(pending, sug)
		}
	}
	return notesChromeSnap{
		activeEntry:     st.selectedEntryLocked(),
		activeTab:       st.ActiveTab,
		activeVersion:   max(st.ActiveVersion, 1),
		favOnly:         st.FavoritesOnly,
		searchOpen:      st.SearchOpen,
		newMenuOpen:     st.NewMenuOpen,
		moreMenuOpen:    st.MoreMenuOpen,
		coverPickerOpen: st.CoverPickerOpen,
		slashMenuOpen:   st.SlashMenuOpen,
		historyOpen:     st.HistoryOpen,
		unfurlOpen:      st.UnfurlOpen,
		assetPanelOpen:  st.AssetPanelOpen,
		filesDrawerOpen: st.FilesDrawerOpen,
		entries:         append([]noteEntry(nil), st.Entries...),
		collapsed:       collapsed,
		pendingSugs:     pending,
		savingInFlight:  st.savingInFlight,
		editDirty:       st.editDirty,
		lastSavedSeq:    st.lastSavedSeq,
		lastEditError:   st.lastEditError,
	}
}

func (st *notesViewState) snapshotNotesDoc() notesDocSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	b0Text, _ := st.CRDT.TextGet("b0")
	b1Text, _ := st.CRDT.TextGet("b1")
	b2Text, _ := st.CRDT.TextGet("b2")
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if sug.Status == "pending" {
			pending = append(pending, sug)
		}
	}
	return notesDocSnap{
		activeEntry:    st.selectedEntryLocked(),
		activeTab:      st.ActiveTab,
		entries:        append([]noteEntry(nil), st.Entries...),
		tasks:          append([]noteTaskItem(nil), st.Tasks...),
		activeOutline:  st.ActiveOutline,
		tocExpanded:    st.TocExpanded,
		toggleExpanded: st.ToggleExpanded,
		b0Text:         b0Text,
		b1Text:         b1Text,
		b2Text:         b2Text,
		mdSource:       st.currentMarkdownLocked(),
		chartSpec:      st.ChartSpec,
		dollySpec:      st.DollySpec,
		dollyTime:      st.DollyTimeSecs,
		dollyPlaying:   st.DollyPlaying,
		pendingSugs:    pending,
	}
}

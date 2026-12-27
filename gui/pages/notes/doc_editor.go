package notes

import (
	"context"
	"fmt"
	myui "github.com/egoist/mygo/ui"
	"strings"
	"time"
	"unicode/utf8"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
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

func (st *Page) handleBlockDraftChange(s *state.App, noteID, blockID, val string) {
	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, val)

	slashQ, _, slashOpen := filterNotesSlashCommands(s, val)
	caretPos := st.uxLocked().CaretOffsetByBlock[blockID]
	if caretPos <= 0 || caretPos > utf8.RuneCountInString(val) {
		caretPos = utf8.RuneCountInString(val)
	}
	wikiQ, _, _, wikiOpen := bizblock.DetectWikilinkTriggerAtCaret(val, caretPos)
	mentionOpenNext := strings.HasSuffix(val, "@")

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
	if changedOverlay {
		st.bumpOverlay(s)
	}
}

func (st *Page) handleBlockKeyIntercept(
	s *state.App,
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

	slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
	mentionOpen := st.MentionMenuOpen
	slashIdx, mentionIdx := st.SlashMenuIdx, st.MentionMenuIdx
	if slashOpen || mentionOpen {
		switch key {
		case myui.KeyUp, myui.KeyDown:
			delta := 1
			if key == myui.KeyUp {
				delta = -1
			}
			if mentionOpen && len(notesMentionItems) > 0 {
				st.MentionMenuIdx = (st.MentionMenuIdx + delta + len(notesMentionItems)) % len(notesMentionItems)
			} else if slashOpen {
				if _, items, _ := filterNotesSlashCommands(s, curVal); len(items) > 0 {
					st.SlashMenuIdx = (st.SlashMenuIdx + delta + len(items)) % len(items)
				}
			}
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
		ux := st.uxLocked()
		overlayOpen := st.SlashMenuOpen || st.MentionMenuOpen || st.BlockActionsOpen || ux.WikilinkMenuOpen
		if overlayOpen {
			st.SlashMenuOpen, st.MentionMenuOpen, st.BlockActionsOpen, ux.WikilinkMenuOpen = false, false, false, false
		}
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

func (st *Page) mergeBackwardDocBlockRPC(s *state.App, noteID, blockID, curVal string) bool {
	if note.FindBlock(st.DocBlocks, blockID) == nil {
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
	st.commitDocBlocksMutationRPC(s, noteID, prev, mergeRes.Blocks, "merge block "+blockID, true)
	st.EditingBlockID, st.pendingCaret, st.SlashMenuOpen, st.MentionMenuOpen = mergeRes.Focus.BlockID, caretRune, false, false
	st.EditDraft.Set(focusTxt)
	st.bumpDoc(s)
	return true
}

func (st *Page) navigateNeighborBlockRPC(s *state.App, noteID, blockID string, prev bool, caretPos int, curVal string) bool {
	runeTotal := utf8.RuneCountInString(curVal)
	atBoundary := (prev && caretPos == 0) || (!prev && caretPos >= runeTotal)
	if (strings.Contains(curVal, "\n") || runeTotal > 0) && !atBoundary {
		return false
	}
	blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
	nextID, nextTxt, ok := findEditableNeighborBlock(blocksCopy, blockID, prev)
	if !ok {
		return false
	}
	st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, curVal, false)
	st.EditingBlockID = nextID
	st.docSave.ResetClean(false)
	if prev {
		st.pendingCaret = -1
	} else {
		st.pendingCaret = 0
	}
	st.EditDraft.Set(nextTxt)
	st.bumpDoc(s)
	return true
}

// NewDocument follows the same creation path as the notes sidebar.
func (st *Page) NewDocument(s *state.App) {
	st.createNoteRPC(s, "", protocol.NoteTypeDoc, "")
}

// OpenLinkedNote reuses the verified note.get result, even before the first tree load.
func (st *Page) OpenLinkedNote(s *state.App, n protocol.Note) {
	entry := noteEntryFromProtocol(n)
	refresh := !st.bootstrapped && s != nil && s.IsLiveUI()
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
	st.selectAndLoadNote(s, entry, &n)
	if refresh && s.Bridge != nil {
		s.CallOp("notes-linked-note-tree", 10*time.Second, protocol.OpNoteList, protocol.NoteListRequest{}, func(notes []protocol.Note, err error) {
			if err != nil {
				return
			}
			st.mergeNoteTree(notes)
			st.bump(s)
		})
	}
}

// LocateNote restores the insertion position on return to the active document.
func (st *Page) LocateNote(s *state.App, id string) bool {
	if !st.ServerSynced && s != nil && s.IsLiveUI() {
		return false
	}
	if st.SelectedNoteID.Peek() == id {
		if caret, ok := st.uxLocked().CaretOffsetByBlock[st.EditingBlockID]; ok {
			st.pendingCaret = caret
		}
		return true
	}
	for _, e := range st.Entries {
		if e.ID == id {
			st.lastSubRoute = id
			st.selectAndLoadNoteRPC(s, e)
			return true
		}
	}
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

func (st *Page) saveAndRestoreNoteScroll(prevNoteID, nextNoteID string) {
	var prevY float32
	if st.docScroll != nil {
		prevY = st.docScroll.Y()
	}
	ux := st.uxLocked()
	if prevNoteID != "" {
		ux.ScrollByNoteID[prevNoteID] = prevY
	}
	targetY, seen := ux.ScrollByNoteID[nextNoteID]
	if !seen {
		targetY = 0
	}
	if st.docScroll != nil {
		st.docScroll.ScrollTo(0, targetY)
	}
}

func (st *Page) noteScrollOffset(noteID string) float32 {
	if st.ux == nil {
		return 0
	}
	return st.ux.ScrollByNoteID[noteID]
}

// --- #046: Keyboard-First Slash Command Menu (/code, /todo, /quote, /image, /share) ---

func allNotesSlashCommands(s *state.App) []bizblock.SlashCommand {
	items := append(bizblock.DefaultSlashCommands(), bizblock.SlashCommand{
		ID:       "present",
		Label:    locales.NotesSlashPresent(),
		Subtitle: locales.NotesSlashPresentHint(),
		Group:    bizblock.SlashGroupStructure,
		Kind:     protocol.BlockKindTypePageBreak,
		Keywords: []string{"present", "slides", "deck", "yanshi", "演示"},
	})

	aliases := map[string][]string{"quote": {"yy"}, "code": {"dm"}, "todo": {"任务"}, "image": {"img", "pic"}, "bulleted": {"ul"}, "numbered": {"ol", "编号"}, "callout": {"tip"}}
	for i := range items {
		items[i].Keywords = append(items[i].Keywords, aliases[items[i].ID]...)
	}
	return append(items, bizblock.SlashCommand{ID: "share", Label: locales.NotesShareCard(), Group: bizblock.SlashGroupEmbeds, Keywords: []string{"share", "分享", "卡片"}})
}

func extractSlashQuery(draft string) (string, bool) {
	trimmed := strings.TrimRight(draft, " ")
	if trimmed == "" {
		return "", false
	}
	if strings.HasPrefix(trimmed, "/") && !strings.Contains(trimmed, "\n") && len(trimmed) <= 24 {
		return strings.ToLower(strings.TrimPrefix(trimmed, "/")), true
	}
	if _, tail, ok := strings.CutLast(trimmed, " /"); ok {
		if !strings.ContainsAny(tail, " \t\n") && len(tail) <= 20 {
			return strings.ToLower(tail), true
		}
	}
	if _, hit := note.DetectSlashTrigger(draft, nil); hit {
		return "", true
	}
	return "", false
}

func filterNotesSlashCommands(s *state.App, draft string) (string, []bizblock.SlashCommand, bool) {
	q, ok := extractSlashQuery(draft)
	if !ok {
		return "", nil, false
	}
	return q, bizblock.FilterSlashCommands(allNotesSlashCommands(s), q), true
}

func (st *Page) executeSlashCommand(s *state.App, noteID, blockID string, cmd bizblock.SlashCommand) {
	if cmd.ID == "present" {
		st.SlashMenuOpen = false
		ux := st.uxLocked()
		ux.PresentMode = true
		ux.PresentSlideIdx = 0
		st.bump(s)
		return
	}
	if cmd.IsAI || cmd.ID == "ai-image" {
		blk := bizblock.DefaultBlockForKind(protocol.BlockKindTypeMedia)
		st.insertDocBlockAtRPC(s, noteID, blockID, blk, true)
		st.SlashMenuOpen = false
		st.bumpChrome(s)
		return
	}

	curDraft := st.EditDraft.Peek()
	switch cmd.ID {
	case "share":
		clean := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(curDraft), "/"+cmd.ID))
		if strings.HasPrefix(clean, "/") {
			clean = ""
		}
		st.SlashMenuOpen, st.SlashMenuIdx = false, 0
		st.uxLocked().SlashQuery = ""
		title := st.selectedEntryLocked().Title
		if clean == "" {
			clean = st.activeNoteExcerpt()
		}
		st.bumpOverlay(s)
		st.openNotesShareCardStudio(s, title, clean)
	case "image", "video", "audio":
		st.SlashMenuOpen, st.SlashMenuIdx, st.AssetPanelOpen = false, 0, true
		st.uxLocked().SlashQuery = ""
		st.assetAnchor = blockID
		fromEditor := blockID != "" && st.EditingBlockID == blockID
		if fromEditor {
			if prefix, ok := slashPrefix(curDraft); ok {
				st.EditDraft.Set(prefix)
				st.commitInlineBlockEditRPC(s, noteID, blockID, prefix)
			}
		}
		st.bump(s)
	default:
		blk := st.insertSlashBlockRPC(s, noteID, cmd.Kind)
		if cmd.Kind == protocol.BlockKindTypeHeading && cmd.HeadingLevel > 0 && blk.Kind.Heading != nil {
			blk.Kind.Heading.Level = cmd.HeadingLevel
			st.updateDocBlockRPC(s, noteID, blk)
		}
	}
}

// --- #060: Optimistic Tree Rename / Move with Rollback & Focus Recovery ---

func (st *Page) beginRenameNote(s *state.App, entry noteEntry) {
	ux := st.uxLocked()
	ux.RenamingNoteID, ux.MovingNoteID = entry.ID, ""
	ux.RenameDraft.Set(entry.Title)
	st.bumpChrome(s)
}

func (st *Page) optimisticRenameNoteRPC(s *state.App, noteID, rawTitle string) bool {
	newTitle := strings.TrimSpace(rawTitle)
	ux := st.uxLocked()
	idx := -1
	for i := range st.Entries {
		if st.Entries[i].ID == noteID {
			idx = i
			break
		}
	}
	if idx < 0 || newTitle == "" || st.Entries[idx].Title == newTitle {
		ux.RenamingNoteID = ""
		st.bumpChrome(s)
		return false
	}
	oldTitle := st.Entries[idx].Title
	st.Entries[idx].Title = newTitle
	if st.ActiveNote != nil && string(st.ActiveNote.ID) == noteID {
		st.ActiveNote.Title = newTitle
	}
	ux.RenamingNoteID = ""
	st.LastStatusMsg = locales.NotesRenamedTo(newTitle)
	st.bump(s)
	if s == nil || s.Bridge == nil {
		return true
	}
	ok := true
	s.CallOp("notes-rename-"+noteID, 10*time.Second, protocol.OpNoteUpdate, protocol.NoteUpdateRequest{ID: protocol.NoteId(noteID), Title: &newTitle}, func(_ protocol.Note, err error) {
		if err == nil {
			// A page rename follows the active title only while the first H1 still mirrors it.
			if st.SelectedNoteID.Peek() != noteID || st.ActiveTab != notesTabEditor || len(st.DocBlocks) == 0 {
				return
			}
			first := st.DocBlocks[0]
			h := first.Kind.Heading
			if h != nil && h.Level == 1 && h.Text == oldTitle {
				first.Kind.Heading = &protocol.BlockHeading{Level: 1, Text: newTitle}
				st.updateDocBlockRPC(s, noteID, first)
			}
			return
		}
		ok = false
		for i := range st.Entries {
			if st.Entries[i].ID == noteID {
				st.Entries[i].Title = oldTitle
				break
			}
		}
		if st.ActiveNote != nil && string(st.ActiveNote.ID) == noteID {
			st.ActiveNote.Title = oldTitle
		}
		ux := st.uxLocked()
		ux.RenamingNoteID = noteID
		ux.RenameDraft.Set(newTitle)
		st.LastStatusMsg = locales.NotesRenameFailedRolledBack(err.Error())
		if s.Toasts != nil {
			s.Toasts.Push(time.Now(), locales.NotesRenameFailed(), err.Error(), design.TagToneBad, 4*time.Second)
		}
		st.bump(s)
	})
	return ok
}

func (st *Page) isNoteDescendantLocked(candidateID, ancestorID string) bool {
	cur := candidateID
	for range len(st.Entries) + 1 {
		if cur == "" {
			return false
		}
		if cur == ancestorID {
			return true
		}
		next := ""
		for _, e := range st.Entries {
			if e.ID == cur {
				next = e.ParentID
				break
			}
		}
		cur = next
	}
	return false
}

func (st *Page) optimisticMoveNoteRPC(s *state.App, noteID, newParentID string) bool {
	ux := st.uxLocked()
	idx := -1
	for i := range st.Entries {
		if st.Entries[i].ID == noteID {
			idx = i
			break
		}
	}
	if idx < 0 || noteID == newParentID || (newParentID != "" && st.isNoteDescendantLocked(newParentID, noteID)) {
		ux.MovingNoteID = ""
		st.bumpChrome(s)
		return false
	}
	oldParentID := st.Entries[idx].ParentID
	if oldParentID == newParentID {
		ux.MovingNoteID = ""
		st.bumpChrome(s)
		return true
	}
	st.Entries[idx].ParentID = newParentID
	if newParentID != "" {
		st.TreeCollapsed[newParentID] = false
	}
	ux.MovingNoteID = ""
	st.LastStatusMsg = locales.NotesMovedToFolder()
	st.bump(s)
	if s == nil || s.Bridge == nil {
		return true
	}
	var parentPtr *protocol.NoteId
	if newParentID != "" {
		pid := protocol.NoteId(newParentID)
		parentPtr = &pid
	}
	ok := true
	s.CallOp("notes-move-"+noteID, 10*time.Second, protocol.OpNoteTreeMove, protocol.NoteTreeMoveRequest{ID: protocol.NoteId(noteID), ParentId: parentPtr, SortOrder: int64(idx)}, func(_ protocol.Note, err error) {
		if err == nil {
			return
		}
		ok = false
		for i := range st.Entries {
			if st.Entries[i].ID == noteID {
				st.Entries[i].ParentID = oldParentID
				break
			}
		}
		st.uxLocked().MovingNoteID = noteID
		st.LastStatusMsg = locales.NotesMoveFailedRolledBack(err.Error())
		if s.Toasts != nil {
			s.Toasts.Push(time.Now(), locales.NotesMoveFailed(), err.Error(), design.TagToneBad, 4*time.Second)
		}
		st.bump(s)
	})
	return ok
}

// --- #070: Undo-Over-Confirmation Soft-Delete (8s Trash Staging + NotifyUndo) ---

const notesSoftDeleteTTL = 8 * time.Second

func isIrreversibleNoteFile(path string) bool {
	c := strings.TrimSpace(path)
	return c == "structure/doc.json" || c == "manifest.json"
}

func (st *Page) softDeleteNoteRPC(s *state.App, target noteEntry) string {
	ux := st.uxLocked()
	ux.NextTrashSeq++
	trashID := fmt.Sprintf("trash-note-%d", ux.NextTrashSeq)
	origIdx := -1
	var kids []noteEntry
	kept := make([]noteEntry, 0, len(st.Entries))
	for i, e := range st.Entries {
		if e.ID == target.ID {
			origIdx = i
			continue
		}
		if e.ParentID == target.ID {
			kids = append(kids, e)
			continue
		}
		kept = append(kept, e)
	}
	if origIdx < 0 {
		return ""
	}
	prevSel, prevTab := st.SelectedNoteID.Peek(), st.ActiveTab
	ux.PendingTrashNotes[trashID] = &softDeletedNote{TrashID: trashID, Entry: target, Index: origIdx, Children: kids, PrevSel: prevSel, PrevTab: prevTab}
	st.Entries = kept
	var nextSel string
	if prevSel == target.ID && len(kept) > 0 {
		nextSel, st.ActiveTab = kept[0].ID, kept[0].Default
	}
	st.LastStatusMsg = locales.NotesMovedToTrash(target.Title)
	if nextSel != "" {
		st.SelectedNoteID.Set(nextSel)
	}
	if s != nil {
		title := locales.SettingsMovedNoteToTrash()
		s.NotifyUndo(title, target.Title, "", notesSoftDeleteTTL, func() { st.restoreSoftDeletedNote(s, trashID) })
	}
	if s != nil && s.IsLiveUI() {
		s.Tasks().Go("notes-soft-delete-"+trashID, func(ctx context.Context) {
			timer := time.NewTimer(notesSoftDeleteTTL)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			st.runOnMain(s, func() { st.commitSoftDeletedNote(s, trashID) })
		})
	}
	st.bump(s)
	return trashID
}

func (st *Page) restoreSoftDeletedNote(s *state.App, trashID string) bool {
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashNotes[trashID]
	if !ok || rec.Canceled {
		return false
	}
	rec.Canceled = true
	delete(ux.PendingTrashNotes, trashID)
	idx := min(max(rec.Index, 0), len(st.Entries))
	restored := make([]noteEntry, 0, len(st.Entries)+1+len(rec.Children))
	restored = append(restored, st.Entries[:idx]...)
	restored = append(restored, rec.Entry)
	restored = append(restored, rec.Children...)
	restored = append(restored, st.Entries[idx:]...)
	st.Entries, st.ActiveTab = restored, rec.PrevTab
	st.LastStatusMsg = locales.NotesRestoredNote(rec.Entry.Title)
	prevSel := rec.PrevSel
	if prevSel != "" {
		st.SelectedNoteID.Set(prevSel)
	}
	st.bump(s)
	return true
}

func (st *Page) commitSoftDeletedNote(s *state.App, trashID string) {
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashNotes[trashID]
	if !ok || rec.Canceled {
		return
	}
	delete(ux.PendingTrashNotes, trashID)
	if s == nil || s.Bridge == nil {
		return
	}
	req := protocol.NoteDeleteInput{ID: protocol.NoteId(rec.Entry.ID)}
	s.CallOpVoid("notes-delete-rpc-"+trashID, 10*time.Second, protocol.OpNoteDelete, req, nil)
}

func (st *Page) softDeleteNoteFileRPC(s *state.App, noteID string, meta protocol.NoteFileMeta) string {
	ux := st.uxLocked()
	ux.NextTrashSeq++
	trashID := fmt.Sprintf("trash-file-%d", ux.NextTrashSeq)
	origIdx := -1
	next := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles))
	for i, f := range st.NoteFiles {
		if f.Path == meta.Path {
			origIdx = i
			continue
		}
		next = append(next, f)
	}
	if origIdx < 0 {
		return ""
	}
	cached := ""
	if st.SelectedFilePath == meta.Path {
		cached = st.FileEditorDraft.Peek()
		st.SelectedFilePath = ""
	}
	ux.PendingTrashFiles[trashID] = &softDeletedNoteFile{TrashID: trashID, NoteID: noteID, Meta: meta, Index: origIdx, Content: cached}
	st.NoteFiles, st.ConfirmDeleteFilePath, st.FileOpError = next, "", ""
	st.LastStatusMsg = locales.NotesDeletedFile(meta.Path)
	if cached != "" {
		st.FileEditorDraft.Set("")
	}
	if s != nil {
		title := locales.SettingsDeletedFile()
		s.NotifyUndo(title, meta.Path, "", notesSoftDeleteTTL, func() { st.restoreSoftDeletedNoteFile(s, trashID) })
	}
	if s != nil && s.IsLiveUI() {
		s.Tasks().Go("notes-soft-delete-file-"+trashID, func(ctx context.Context) {
			timer := time.NewTimer(notesSoftDeleteTTL)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			st.runOnMain(s, func() { st.commitSoftDeletedNoteFile(s, trashID) })
		})
	}
	st.bump(s)
	return trashID
}

func (st *Page) restoreSoftDeletedNoteFile(s *state.App, trashID string) bool {
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashFiles[trashID]
	if !ok || rec.Canceled {
		return false
	}
	rec.Canceled = true
	delete(ux.PendingTrashFiles, trashID)
	idx := min(max(rec.Index, 0), len(st.NoteFiles))
	restored := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles)+1)
	restored = append(restored, st.NoteFiles[:idx]...)
	restored = append(restored, rec.Meta)
	restored = append(restored, st.NoteFiles[idx:]...)
	st.NoteFiles = restored
	if rec.Content != "" {
		st.SelectedFilePath = rec.Meta.Path
	}
	st.LastStatusMsg = locales.NotesRestoredFile(rec.Meta.Path)
	if rec.Content != "" {
		st.FileEditorDraft.Set(rec.Content)
	}
	st.bump(s)
	return true
}

func (st *Page) commitSoftDeletedNoteFile(s *state.App, trashID string) {
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashFiles[trashID]
	if !ok || rec.Canceled {
		return
	}
	delete(ux.PendingTrashFiles, trashID)
	st.deleteNoteFileRPC(s, rec.NoteID, rec.Meta.Path)
	if st.FileOpError != "" {
		idx := min(max(rec.Index, 0), len(st.NoteFiles))
		restored := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles)+1)
		restored = append(restored, st.NoteFiles[:idx]...)
		restored = append(restored, rec.Meta)
		restored = append(restored, st.NoteFiles[idx:]...)
		st.NoteFiles = restored
		st.bump(s)
	}
}

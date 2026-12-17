package notes

import (
	"context"
	"fmt"
	"strings"
	"time"

	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// --- #033: Per-Note Scroll Position Persistence ---

func (st *Page) saveAndRestoreNoteScroll(prevNoteID, nextNoteID string) {
	var prevY float32
	if st.docScroll != nil {
		prevY = st.docScroll.Y()
	}
	st.mu.Lock()
	ux := st.uxLocked()
	if prevNoteID != "" {
		ux.ScrollByNoteID[prevNoteID] = prevY
	}
	targetY, seen := ux.ScrollByNoteID[nextNoteID]
	if !seen {
		targetY = 0
	}
	st.mu.Unlock()
	if st.docScroll != nil {
		st.docScroll.ScrollTo(0, targetY)
	}
}

func (st *Page) noteScrollOffset(noteID string) float32 {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ux == nil {
		return 0
	}
	return st.ux.ScrollByNoteID[noteID]
}

// --- #046: Keyboard-First Slash Command Menu (/code, /todo, /quote, /image, /share) ---

func allNotesSlashCommands(s *shell.Shell) []bizblock.SlashCommand {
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
	return append(items, bizblock.SlashCommand{ID: "share", Label: design.PickLocale(!notesIsEn(s), "生成分享卡片", "Share card"), Group: bizblock.SlashGroupEmbeds, Keywords: []string{"share", "分享", "卡片"}})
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

func filterNotesSlashCommands(s *shell.Shell, draft string) (string, []bizblock.SlashCommand, bool) {
	q, ok := extractSlashQuery(draft)
	if !ok {
		return "", nil, false
	}
	return q, bizblock.FilterSlashCommands(allNotesSlashCommands(s), q), true
}

func (st *Page) executeSlashCommand(s *shell.Shell, noteID, blockID string, cmd bizblock.SlashCommand) {
	if cmd.ID == "present" {
		st.mu.Lock()
		st.SlashMenuOpen = false
		ux := st.uxLocked()
		ux.PresentMode = true
		ux.PresentSlideIdx = 0
		st.mu.Unlock()
		st.bump(s)
		return
	}
	if cmd.IsAI || cmd.ID == "ai-image" {
		blk := bizblock.DefaultBlockForKind(protocol.BlockKindTypeMedia)
		st.insertDocBlockAtRPC(s, noteID, blockID, blk, true)
		st.mu.Lock()
		st.SlashMenuOpen = false
		st.mu.Unlock()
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
		st.mu.Lock()
		st.SlashMenuOpen, st.SlashMenuIdx = false, 0
		st.uxLocked().SlashQuery = ""
		title := st.selectedEntryLocked().Title
		st.mu.Unlock()
		if clean == "" {
			clean = st.activeNoteExcerpt()
		}
		st.bumpOverlay(s)
		st.openNotesShareCardStudio(s, title, clean)
	case "image", "video", "audio":
		st.mu.Lock()
		st.SlashMenuOpen, st.SlashMenuIdx, st.AssetPanelOpen = false, 0, true
		st.uxLocked().SlashQuery = ""
		st.assetAnchor = blockID
		fromEditor := blockID != "" && st.EditingBlockID == blockID
		st.mu.Unlock()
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

func (st *Page) beginRenameNote(s *shell.Shell, entry noteEntry) {
	st.mu.Lock()
	ux := st.uxLocked()
	ux.RenamingNoteID, ux.MovingNoteID = entry.ID, ""
	draft := ux.RenameDraft
	st.mu.Unlock()
	draft.Set(entry.Title)
	st.bumpChrome(s)
}

func (st *Page) optimisticRenameNoteRPC(s *shell.Shell, noteID, rawTitle string) bool {
	newTitle := strings.TrimSpace(rawTitle)
	st.mu.Lock()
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
		st.mu.Unlock()
		st.bumpChrome(s)
		return false
	}
	oldTitle := st.Entries[idx].Title
	st.Entries[idx].Title = newTitle
	if st.ActiveNote != nil && string(st.ActiveNote.ID) == noteID {
		st.ActiveNote.Title = newTitle
	}
	ux.RenamingNoteID = ""
	st.LastStatusMsg = "已重命名为 " + newTitle
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	st.bump(s)
	if s == nil || s.Bridge == nil {
		return true
	}
	commit := func() bool {
		_, err := st.callNoteRPC(s, protocol.EndpointNoteUpdate.Op(), protocol.NoteUpdateRequest{ID: protocol.NoteId(noteID), Title: &newTitle})
		if err == nil {
			// A page rename follows the active title only while the first H1 still mirrors it.
			syncHeading := func() {
				st.mu.Lock()
				if st.SelectedNoteID.Peek() != noteID || st.ActiveTab != notesTabEditor || len(st.DocBlocks) == 0 {
					st.mu.Unlock()
					return
				}
				first := st.DocBlocks[0]
				h := first.Kind.Heading
				st.mu.Unlock()
				if h != nil && h.Level == 1 && h.Text == oldTitle {
					first.Kind.Heading = &protocol.BlockHeading{Level: 1, Text: newTitle}
					st.updateDocBlockRPC(s, noteID, first)
				}
			}
			if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(syncHeading)
			} else {
				syncHeading()
			}
			return true
		}
		st.mu.Lock()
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
		draft := ux.RenameDraft
		st.LastStatusMsg = "重命名失败，已回滚: " + err.Error()
		st.mu.Unlock()
		applyUI := func() {
			draft.Set(newTitle)
			if s.Toasts != nil {
				s.Toasts.Push(time.Now(), "重命名失败", err.Error(), design.TagToneBad, 4*time.Second)
			}
			st.bump(s)
		}
		if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(applyUI)
		} else {
			applyUI()
		}
		return false
	}
	if platform.IsAppRunning() {
		tg.Go("notes-rename-"+noteID, func(_ context.Context) { _ = commit() })
		return true
	}
	return commit()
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

func (st *Page) optimisticMoveNoteRPC(s *shell.Shell, noteID, newParentID string) bool {
	st.mu.Lock()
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
		st.mu.Unlock()
		st.bumpChrome(s)
		return false
	}
	oldParentID := st.Entries[idx].ParentID
	if oldParentID == newParentID {
		ux.MovingNoteID = ""
		st.mu.Unlock()
		st.bumpChrome(s)
		return true
	}
	st.Entries[idx].ParentID = newParentID
	if newParentID != "" {
		st.TreeCollapsed[newParentID] = false
	}
	ux.MovingNoteID = ""
	st.LastStatusMsg = "已移动笔记目录"
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	st.bump(s)
	if s == nil || s.Bridge == nil {
		return true
	}
	var parentPtr *protocol.NoteId
	if newParentID != "" {
		pid := protocol.NoteId(newParentID)
		parentPtr = &pid
	}
	commit := func() bool {
		_, err := st.callNoteRPC(s, protocol.EndpointNoteTreeMove.Op(), protocol.NoteTreeMoveRequest{ID: protocol.NoteId(noteID), ParentId: parentPtr, SortOrder: int64(idx)})
		if err == nil {
			return true
		}
		st.mu.Lock()
		for i := range st.Entries {
			if st.Entries[i].ID == noteID {
				st.Entries[i].ParentID = oldParentID
				break
			}
		}
		st.uxLocked().MovingNoteID = noteID
		st.LastStatusMsg = "移动目录失败，已回滚: " + err.Error()
		st.mu.Unlock()
		applyUI := func() {
			if s.Toasts != nil {
				s.Toasts.Push(time.Now(), "移动目录失败", err.Error(), design.TagToneBad, 4*time.Second)
			}
			st.bump(s)
		}
		if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(applyUI)
		} else {
			applyUI()
		}
		return false
	}
	if platform.IsAppRunning() {
		tg.Go("notes-move-"+noteID, func(_ context.Context) { _ = commit() })
		return true
	}
	return commit()
}

// --- #070: Undo-Over-Confirmation Soft-Delete (8s Trash Staging + NotifyUndo) ---

const notesSoftDeleteTTL = 8 * time.Second

func isIrreversibleNoteFile(path string) bool {
	c := strings.TrimSpace(path)
	return c == "structure/doc.json" || c == "manifest.json"
}

func (st *Page) softDeleteNoteRPC(s *shell.Shell, target noteEntry) string {
	st.mu.Lock()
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
		st.mu.Unlock()
		return ""
	}
	prevSel, prevTab := st.SelectedNoteID.Peek(), st.ActiveTab
	ux.PendingTrashNotes[trashID] = &softDeletedNote{TrashID: trashID, Entry: target, Index: origIdx, Children: kids, PrevSel: prevSel, PrevTab: prevTab}
	st.Entries = kept
	var nextSel string
	if prevSel == target.ID && len(kept) > 0 {
		nextSel, st.ActiveTab = kept[0].ID, kept[0].Default
	}
	st.LastStatusMsg = "已移至回收站: " + target.Title
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	if nextSel != "" {
		st.SelectedNoteID.Set(nextSel)
	}
	if s != nil {
		title := "已移至回收站"
		if notesIsEn(s) {
			title = "Moved note to trash"
		}
		s.NotifyUndo(title, target.Title, "", notesSoftDeleteTTL, func() { st.restoreSoftDeletedNote(s, trashID) })
	}
	if platform.IsAppRunning() {
		tg.Go("notes-soft-delete-"+trashID, func(ctx context.Context) {
			timer := time.NewTimer(notesSoftDeleteTTL)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			st.commitSoftDeletedNote(s, trashID)
		})
	}
	st.bump(s)
	return trashID
}

func (st *Page) restoreSoftDeletedNote(s *shell.Shell, trashID string) bool {
	st.mu.Lock()
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashNotes[trashID]
	if !ok || rec.Canceled {
		st.mu.Unlock()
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
	st.LastStatusMsg = "已恢复笔记: " + rec.Entry.Title
	prevSel := rec.PrevSel
	st.mu.Unlock()
	if prevSel != "" {
		st.SelectedNoteID.Set(prevSel)
	}
	st.bump(s)
	return true
}

func (st *Page) commitSoftDeletedNote(s *shell.Shell, trashID string) {
	st.mu.Lock()
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashNotes[trashID]
	if !ok || rec.Canceled {
		st.mu.Unlock()
		return
	}
	delete(ux.PendingTrashNotes, trashID)
	st.mu.Unlock()
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteDelete.Op(), protocol.NoteDeleteInput{ID: protocol.NoteId(rec.Entry.ID)})
}

func (st *Page) softDeleteNoteFileRPC(s *shell.Shell, noteID string, meta protocol.NoteFileMeta) string {
	st.mu.Lock()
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
		st.mu.Unlock()
		return ""
	}
	cached := ""
	if st.SelectedFilePath == meta.Path {
		cached = st.FileEditorDraft.Peek()
		st.SelectedFilePath = ""
	}
	ux.PendingTrashFiles[trashID] = &softDeletedNoteFile{TrashID: trashID, NoteID: noteID, Meta: meta, Index: origIdx, Content: cached}
	st.NoteFiles, st.ConfirmDeleteFilePath, st.FileOpError = next, "", ""
	st.LastStatusMsg = "已删除文件: " + meta.Path
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	if cached != "" {
		st.FileEditorDraft.Set("")
	}
	if s != nil {
		title := "已删除文件"
		if notesIsEn(s) {
			title = "Deleted file"
		}
		s.NotifyUndo(title, meta.Path, "", notesSoftDeleteTTL, func() { st.restoreSoftDeletedNoteFile(s, trashID) })
	}
	if platform.IsAppRunning() {
		tg.Go("notes-soft-delete-file-"+trashID, func(ctx context.Context) {
			timer := time.NewTimer(notesSoftDeleteTTL)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			st.commitSoftDeletedNoteFile(s, trashID)
		})
	}
	st.bump(s)
	return trashID
}

func (st *Page) restoreSoftDeletedNoteFile(s *shell.Shell, trashID string) bool {
	st.mu.Lock()
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashFiles[trashID]
	if !ok || rec.Canceled {
		st.mu.Unlock()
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
	st.LastStatusMsg = "已恢复文件: " + rec.Meta.Path
	st.mu.Unlock()
	if rec.Content != "" {
		st.FileEditorDraft.Set(rec.Content)
	}
	st.bump(s)
	return true
}

func (st *Page) commitSoftDeletedNoteFile(s *shell.Shell, trashID string) {
	st.mu.Lock()
	ux := st.uxLocked()
	rec, ok := ux.PendingTrashFiles[trashID]
	if !ok || rec.Canceled {
		st.mu.Unlock()
		return
	}
	delete(ux.PendingTrashFiles, trashID)
	st.mu.Unlock()
	st.deleteNoteFileRPC(s, rec.NoteID, rec.Meta.Path)
	st.mu.Lock()
	failed := st.FileOpError != ""
	if failed {
		idx := min(max(rec.Index, 0), len(st.NoteFiles))
		restored := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles)+1)
		restored = append(restored, st.NoteFiles[:idx]...)
		restored = append(restored, rec.Meta)
		restored = append(restored, st.NoteFiles[idx:]...)
		st.NoteFiles = restored
	}
	st.mu.Unlock()
	if failed {
		st.bump(s)
	}
}

package notes

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
		st.markViewDirty(s)
		return
	}
	if cmd.IsAI || cmd.ID == "ai-image" {
		blk := bizblock.DefaultBlockForKind(protocol.BlockKindTypeMedia)
		st.insertDocBlockAt(s, noteID, blockID, blk, true)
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
				st.commitInlineBlockEdit(s, noteID, blockID, prefix)
			}
		}
		st.markViewDirty(s)
	default:
		blk := st.insertSlashBlock(s, noteID, cmd.Kind)
		if cmd.Kind == protocol.BlockKindTypeHeading && cmd.HeadingLevel > 0 && blk.Kind.Heading != nil {
			blk.Kind.Heading.Level = cmd.HeadingLevel
			st.updateDocBlock(s, noteID, blk)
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

func (st *Page) optimisticRenameNote(s *shell.Shell, noteID, rawTitle string) bool {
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
	st.markViewDirty(s)
	if s == nil || s.Bridge == nil {
		return true
	}
	commit := func() bool {
		_, err := st.callNote(s, protocol.EndpointNoteUpdate.Op(), protocol.NoteUpdateRequest{ID: protocol.NoteId(noteID), Title: &newTitle})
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
					st.updateDocBlock(s, noteID, first)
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
			st.markViewDirty(s)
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

func (st *Page) optimisticMoveNote(s *shell.Shell, noteID, newParentID string) bool {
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
	st.markViewDirty(s)
	if s == nil || s.Bridge == nil {
		return true
	}
	var parentPtr *protocol.NoteId
	if newParentID != "" {
		pid := protocol.NoteId(newParentID)
		parentPtr = &pid
	}
	commit := func() bool {
		_, err := st.callNote(s, protocol.EndpointNoteTreeMove.Op(), protocol.NoteTreeMoveRequest{ID: protocol.NoteId(noteID), ParentId: parentPtr, SortOrder: int64(idx)})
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
			st.markViewDirty(s)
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

func (st *Page) softDeleteNote(s *shell.Shell, target noteEntry) string {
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
	st.markViewDirty(s)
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
	st.markViewDirty(s)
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
	_, _ = st.callNote(s, protocol.EndpointNoteDelete.Op(), protocol.NoteDeleteInput{ID: protocol.NoteId(rec.Entry.ID)})
}

func (st *Page) softDeleteNoteFile(s *shell.Shell, noteID string, meta protocol.NoteFileMeta) string {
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
	st.markViewDirty(s)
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
	st.markViewDirty(s)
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
	st.deleteNoteFile(s, rec.NoteID, rec.Meta.Path)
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
		st.markViewDirty(s)
	}
}

// --- #083: Broken / Missing Local Image Placeholder Card ---

func inspectLocalImageFile(src, localPath string) localImageHealth {
	cand := strings.TrimSpace(localPath)
	if cand == "" {
		cand = strings.TrimSpace(src)
	}
	if cand == "" {
		return localImageHealth{Missing: true, Reason: "未指定图片路径", Checked: true}
	}
	if strings.HasPrefix(cand, "http://") || strings.HasPrefix(cand, "https://") || strings.HasPrefix(cand, "preset:") || (strings.HasPrefix(cand, "asset/") && localPath == "") {
		return localImageHealth{ResolvedPath: cand, Missing: false, Checked: true}
	}
	cand = strings.TrimPrefix(cand, "file://")
	info, err := os.Stat(cand)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return localImageHealth{ResolvedPath: cand, Missing: true, Reason: "本地文件不存在或为空", Checked: true}
	}
	f, err := os.Open(cand)
	if err != nil {
		return localImageHealth{ResolvedPath: cand, Missing: true, Reason: "无法读取图片文件", Checked: true}
	}
	var hdr [16]byte
	n, _ := f.Read(hdr[:])
	_ = f.Close()
	if !isSupportedImageHeader(hdr[:n]) {
		return localImageHealth{ResolvedPath: cand, Missing: true, Reason: "图片文件已损坏或格式不受支持", Checked: true}
	}
	return localImageHealth{ResolvedPath: cand, Missing: false, Checked: true}
}

func isSupportedImageHeader(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	if (b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G') || (b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF) {
		return true
	}
	if string(b[:3]) == "GIF" || string(b[:4]) == "RIFF" || string(b[:2]) == "BM" {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(string(b)))
	return strings.HasPrefix(low, "<svg") || strings.HasPrefix(low, "<?xml")
}

func (st *Page) lookupImageHealth(s *shell.Shell, src, localPath string) localImageHealth {
	key := src + "|" + localPath
	st.mu.Lock()
	if cached, ok := st.uxLocked().ImageHealthCache[key]; ok && cached.Checked {
		st.mu.Unlock()
		return cached
	}
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	if !platform.IsAppRunning() {
		res := inspectLocalImageFile(src, localPath)
		st.mu.Lock()
		st.uxLocked().ImageHealthCache[key] = res
		st.mu.Unlock()
		return res
	}
	tg.Go("notes-img-probe-"+key, func(_ context.Context) {
		res := inspectLocalImageFile(src, localPath)
		st.mu.Lock()
		st.uxLocked().ImageHealthCache[key] = res
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
	return localImageHealth{ResolvedPath: src, Missing: strings.TrimSpace(src) == "", Checked: false}
}

func (st *Page) relinkMediaBlockPath(s *shell.Shell, noteID, blockID, newPath string) bool {
	clean := strings.TrimSpace(newPath)
	if clean == "" {
		return false
	}
	st.mu.Lock()
	st.uxLocked().ImageHealthCache = make(map[string]localImageHealth)
	var updated protocol.DocBlock
	found := false
	st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		mk := protocol.MediaKindImage
		var capPtr *string
		var anns *[]protocol.MediaAnnotation
		if cp.Kind.Media != nil {
			mk, capPtr, anns = cp.Kind.Media.MediaKind, cp.Kind.Media.Caption, cp.Kind.Media.Annotations
		}
		cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeMedia, Media: &protocol.BlockMedia{MediaKind: mk, Src: clean, Caption: capPtr, Annotations: anns}}
		updated, found = cp, true
		return cp
	})
	st.LastStatusMsg = "已更新图片路径: " + filepath.Base(clean)
	st.mu.Unlock()
	if found {
		_ = st.applyDocOps(s, noteID, []protocol.DocMutationOp{{Op: protocol.DocMutationOpUpdateBlock, UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updated}}}, "relink media "+blockID)
	}
	st.markViewDirty(s)
	return found
}

func nearestExistingPath(path string) string {
	cur := strings.TrimPrefix(strings.TrimSpace(path), "file://")
	for cur != "" && cur != "/" && cur != "." {
		if _, err := os.Stat(cur); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return path
}

func (st *Page) revealBrokenImageInFinder(s *shell.Shell, rawPath string) string {
	target := nearestExistingPath(rawPath)
	st.mu.Lock()
	st.uxLocked().LastRevealedPath = target
	st.LastStatusMsg = "已在 Finder 中定位: " + target
	st.mu.Unlock()
	if platform.IsAppRunning() && target != "" {
		_ = platform.RevealInFileManager(target)
	}
	st.bumpChrome(s)
	return target
}

func renderNotesMediaDocBlock(p design.Palette, s *shell.Shell, st *Page, noteID string, cur protocol.DocBlock, beginEdit func(blockID, initialText string)) {
	src, capTxt, localPath := "", "", ""
	if cur.Kind.Media != nil {
		src = cur.Kind.Media.Src
		if cur.Kind.Media.Caption != nil {
			capTxt = *cur.Kind.Media.Caption
		}
	}
	st.mu.Lock()
	for _, att := range st.Attachments {
		if att.AssetPath == src && att.LocalPath != "" {
			localPath = att.LocalPath
			break
		}
	}
	st.mu.Unlock()
	if health := st.lookupImageHealth(s, src, localPath); health.Missing {
		renderBrokenImagePlaceholderCard(p, s, st, noteID, cur.ID, src, capTxt, health.Reason)
		return
	}
	myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
		OnClick(func() { beginEdit(cur.ID, capTxt) }).
		Children(func() {
			design.Icon("media", 14, p.Accent)
			design.Text(src+" "+capTxt, design.RoleMuted, p, style.TextColor(p.Ink))
		})
}

func renderNotesMediaFilesTabUX(p design.Palette, s *shell.Shell, st *Page, noteID string) {
	st.mu.Lock()
	atts := append([]noteAttachmentItem(nil), st.Attachments...)
	st.mu.Unlock()
	if len(atts) == 0 {
		design.EmptyCard(locales.NotesNoAttachedFiles(), "", "", "", nil, p)
		return
	}
	myui.Column().Label("notes-media-files-list").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
		for i, att := range atts {
			cur := att
			if health := st.lookupImageHealth(s, cur.AssetPath, cur.LocalPath); health.Missing {
				renderBrokenImagePlaceholderCard(p, s, st, noteID, fmt.Sprintf("att-%d", i), cur.LocalPath, cur.Name, health.Reason)
				continue
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
				design.Icon("image", 14, p.Accent)
				design.Text(cur.Name+" · "+cur.AssetPath, design.RoleCode, p)
			})
		}
	})
}

func renderBrokenImagePlaceholderCard(p design.Palette, s *shell.Shell, st *Page, noteID, blockID, src, caption, reason string) {
	title, reselectLbl, finderLbl := "图片文件缺失或已损坏", "重新选择路径", "在 Finder 中定位"
	if notesIsEn(s) {
		title, reselectLbl, finderLbl = "Image missing or unreadable", "Reselect path", "Reveal in Finder"
	}
	pathDisp := strings.TrimSpace(src)
	if pathDisp == "" {
		pathDisp = "(empty path)"
	}
	myui.Column().Label("notes-broken-image-"+blockID).Style(style.Width(style.Percent(100)), style.Padding(14, 16), style.Gap(10), style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.LineStrong)).Children(func() {
		myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			myui.Box().Style(style.Width(36), style.Height(36), style.Radius(design.DefaultRadii.MD), style.Background(p.WarnSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				design.Icon("image", 18, p.WarnInk)
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				design.Text(title, design.RoleBody, p)
				sub := reason
				if caption != "" {
					sub = caption + " · " + reason
				}
				design.Text(sub, design.RoleCaption, p, style.TextColor(p.Muted))
				design.Text(nfTruncateRunes(pathDisp, 56), design.RoleCode, p, style.TextColor(p.Faint), style.SingleLine(true))
			})
		})
		myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			design.ActionButtonWithIcon("folder", reselectLbl, design.ButtonSecondary, p).Label("notes-broken-img-reselect-" + blockID).OnClick(func() {
				if s == nil {
					return
				}
				if picked, ok := s.PickFile(reselectLbl); ok {
					st.relinkMediaBlockPath(s, noteID, blockID, picked)
				}
			})
			design.ActionButtonWithIcon("open", finderLbl, design.ButtonGhost, p).Label("notes-broken-img-reveal-" + blockID).OnClick(func() {
				st.revealBrokenImageInFinder(s, src)
			})
		})
	})
}

// --- #095: Linked Issues & Sessions Pill + Direct Jump ---

func (st *Page) scheduleNoteBacklinksLoad(s *shell.Shell, noteID string) {
	if s == nil || s.Bridge == nil || noteID == "" {
		return
	}
	st.mu.Lock()
	ux := st.uxLocked()
	if ux.BacklinksRequested[noteID] {
		st.mu.Unlock()
		return
	}
	ux.BacklinksRequested[noteID] = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	load := func() {
		res, err := shell.CallServer[protocol.EntityLinkListResult](context.Background(), s, protocol.EndpointNoteLinkList, protocol.EntityLinkListRequest{EntityKind: protocol.EntityKindNote, EntityId: noteID})
		if err != nil {
			return
		}
		var items []noteBacklinkItem
		seen := make(map[string]bool)
		addLink := func(kind protocol.EntityKind, id string, title *string) {
			k := string(kind) + ":" + id
			if id == "" || seen[k] {
				return
			}
			seen[k] = true
			t := id
			if title != nil && strings.TrimSpace(*title) != "" {
				t = *title
			}
			if kind == protocol.EntityKindIssue {
				items = append(items, noteBacklinkItem{Kind: noteBacklinkIssue, ID: id, Title: t})
			} else if kind == protocol.EntityKindSession {
				items = append(items, noteBacklinkItem{Kind: noteBacklinkSession, ID: id, Title: t})
			} else if kind == protocol.EntityKindNote && id != noteID {
				items = append(items, noteBacklinkItem{Kind: noteBacklinkNote, ID: id, Title: t})
			}
		}
		for _, ln := range res.Backlinks {
			addLink(ln.SourceKind, ln.SourceId, ln.Title)
		}
		for _, ln := range res.Outgoing {
			addLink(ln.TargetKind, ln.TargetId, ln.Title)
		}
		st.mu.Lock()
		st.uxLocked().BacklinksByNoteID[noteID] = items
		st.mu.Unlock()
		if platform.IsAppRunning() {
			st.wakeFromBackground(s)
		}
	}
	if platform.IsAppRunning() {
		tg.Go("notes-backlinks-"+noteID, func(_ context.Context) { load() })
	} else {
		load()
	}
}

func (st *Page) resolveNoteBacklinks(s *shell.Shell, noteID, noteTitle string) []noteBacklinkItem {
	var out []noteBacklinkItem
	seen := make(map[string]bool)
	add := func(it noteBacklinkItem) {
		k := string(it.Kind) + ":" + it.ID
		if it.ID == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, it)
	}
	st.mu.Lock()
	if st.ux != nil {
		for _, it := range st.ux.BacklinksByNoteID[noteID] {
			add(it)
		}
	}
	st.mu.Unlock()
	if s != nil && s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range board.Issues {
				matched := string(iss.BodyNoteId) == noteID || (iss.AcceptanceNoteId != nil && string(*iss.AcceptanceNoteId) == noteID) ||
					(noteID != "" && strings.Contains(iss.Description, noteID)) || (noteTitle != "" && len([]rune(noteTitle)) >= 4 && strings.Contains(iss.Description, noteTitle))
				if matched {
					add(noteBacklinkItem{Kind: noteBacklinkIssue, ID: string(iss.Id), Number: iss.Number, Title: iss.Title, Status: iss.Status})
				}
			}
		}
		if sess := s.Bridge.Sessions(); sess != nil {
			for _, se := range sess.Sessions {
				if (noteID != "" && strings.Contains(se.Brief, noteID)) || (noteTitle != "" && len([]rune(noteTitle)) >= 4 && strings.Contains(se.Brief, noteTitle)) {
					add(noteBacklinkItem{Kind: noteBacklinkSession, ID: string(se.Id), Title: se.Name})
				}
			}
		}
	}
	return out
}

func (st *Page) navigateToNoteBacklink(s *shell.Shell, item noteBacklinkItem) {
	if st.backlinksSig != nil {
		st.backlinksSig.Set(false)
	}
	if item.Kind == noteBacklinkNote {
		st.mu.Lock()
		var target *noteEntry
		for i := range st.Entries {
			if st.Entries[i].ID == item.ID {
				cp := st.Entries[i]
				target = &cp
				break
			}
		}
		st.mu.Unlock()
		if target != nil {
			st.selectAndLoadNote(s, *target)
		}
		return
	}
	if s == nil {
		return
	}
	if item.Kind == noteBacklinkIssue {
		s.OpenTarget(shell.RouteBoard, item.ID)
		return
	}
	s.OpenTarget(shell.RouteSessions, item.ID)
}

func renderNotesBacklinksPill(p design.Palette, s *shell.Shell, st *Page, links []noteBacklinkItem) {
	issCount, sessCount := 0, 0
	for _, ln := range links {
		if ln.Kind == noteBacklinkIssue {
			issCount++
		} else {
			sessCount++
		}
	}
	var label string
	if notesIsEn(s) {
		switch {
		case issCount > 0 && sessCount > 0:
			label = fmt.Sprintf("Cited by %d issues, %d chats", issCount, sessCount)
		case issCount > 0:
			label = fmt.Sprintf("Cited by %d issues", issCount)
		default:
			label = fmt.Sprintf("Cited by %d chats", sessCount)
		}
	} else {
		switch {
		case issCount > 0 && sessCount > 0:
			label = fmt.Sprintf("被 %d 个工单 · %d 个对话引用", issCount, sessCount)
		case issCount > 0:
			label = fmt.Sprintf("被 %d 个工单引用", issCount)
		default:
			label = fmt.Sprintf("被 %d 个对话引用", sessCount)
		}
	}
	pillBtn := myui.ButtonBase().Label("notes-backlinks-pill").
		Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8), style.Gap(5), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
		OnClick(func() {
			if len(links) == 1 {
				st.navigateToNoteBacklink(s, links[0])
				return
			}
			next := !st.backlinksSig.Peek()
			st.moreMenuSig.Set(false)
			st.backlinksSig.Set(next)
		}).
		Children(func() {
			design.Icon("link", 11.5, p.Accent)
			design.Text(label, design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
		})
	endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
	design.Popover(pillBtn, st.backlinksSig, design.PopoverOptions{Width: 280, Placement: &endPlace}, func() {
		renderNotesBacklinksPopoverItems(p, s, st, links)
	}, p)
}

func renderNotesBacklinksPopoverItems(p design.Palette, s *shell.Shell, st *Page, links []noteBacklinkItem) {
	if len(links) == 0 {
		return
	}
	myui.Column().Label("notes-backlinks-popover").Style(style.Width(style.Percent(100)), style.Padding(4), style.Gap(4)).Children(func() {
		for i, ln := range links {
			cur := ln
			ic, pfx := "issues", "#"
			if cur.Kind == noteBacklinkSession {
				ic, pfx = "chat", ""
			} else if cur.Number > 0 {
				pfx = fmt.Sprintf("#%d ", cur.Number)
			}
			design.ActionButtonWithIcon(ic, pfx+nfTruncateRunes(cur.Title, 28), design.ButtonGhost, p).
				Label(fmt.Sprintf("notes-backlink-item-%d", i)).
				Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
				OnClick(func() {
					st.backlinksSig.Set(false)
					st.navigateToNoteBacklink(s, cur)
				})
		}
	})
}

// --- #107: Dispatch Note Paragraph to Project Assistant + Share Card Studio ---

func (st *Page) activeNoteExcerpt() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	// Other note types can retain blocks from the previously opened document.
	entry := st.selectedEntryLocked()
	if entry.NoteType != protocol.NoteTypeDoc {
		return ""
	}
	if len(st.DocBlocks) > 0 {
		var parts []string
		for _, b := range st.DocBlocks {
			if t := strings.TrimSpace(docBlockPlainText(b)); t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}
	if !st.ServerSynced && !st.LoadedCustomDoc && entry.ID == "note-arch" {
		return strings.TrimSpace(st.currentMarkdownLocked())
	}
	return ""
}

func (st *Page) openNotesShareCardStudio(s *shell.Shell, noteTitle, text string) {
	if s == nil {
		return
	}
	body := strings.TrimSpace(text)
	if body == "" {
		body = strings.TrimSpace(noteTitle)
	}
	if st != nil && st.OnOpenShareCard != nil {
		st.OnOpenShareCard(s, strings.TrimSpace(noteTitle), body)
	}
}

func (st *Page) dispatchNoteParagraphToProjectAgent(s *shell.Shell, noteTitle, paragraph string) string {
	clean := strings.TrimSpace(paragraph)
	if clean == "" {
		return ""
	}
	prompt := fmt.Sprintf("请根据笔记「%s」中的以下需求段落执行：\n\n%s", noteTitle, clean)
	if notesIsEn(s) {
		prompt = fmt.Sprintf("Execute based on note \"%s\":\n\n%s", noteTitle, clean)
	}
	if st != nil && st.OnDispatchToProjectAgent != nil {
		st.OnDispatchToProjectAgent(s, prompt)
	}
	return prompt
}

func attachNotesBlockContextMenu(el myui.Element, s *shell.Shell, st *Page, fallbackText string) {
	if s == nil || st == nil {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.EditItems()
		m.Separator()
		agentLbl := locales.ProjectBring()
		m.Item(agentLbl).OnClick(func() {
			txt := shell.ExtractSelectedText(el)
			if txt == "" {
				txt = fallbackText
			}
			st.mu.Lock()
			title := st.selectedEntryLocked().Title
			st.mu.Unlock()
			st.dispatchNoteParagraphToProjectAgent(s, title, txt)
		})
		m.Item(shareMenuLabel(s)).OnClick(func() {
			txt := shell.ExtractSelectedText(el)
			if txt == "" {
				txt = fallbackText
			}
			st.mu.Lock()
			title := st.selectedEntryLocked().Title
			st.mu.Unlock()
			st.openNotesShareCardStudio(s, title, txt)
		})
	})
}

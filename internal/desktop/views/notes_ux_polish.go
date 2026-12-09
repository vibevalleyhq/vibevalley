package views

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// --- Shared UX State (#018, #020, #033, #046, #060, #070, #083, #095, #107) ---

type noteBacklinkKind string

const (
	noteBacklinkIssue   noteBacklinkKind = "issue"
	noteBacklinkSession noteBacklinkKind = "session"
)

type noteBacklinkItem struct {
	Kind   noteBacklinkKind
	ID     string
	Number int64
	Title  string
	Status protocol.IssueStatus
}

type softDeletedNote struct {
	TrashID, PrevSel string
	Entry            noteEntry
	Index            int
	Children         []noteEntry
	PrevTab          notesTab
	Canceled         bool
}

type softDeletedNoteFile struct {
	TrashID, NoteID, Content string
	Meta                     protocol.NoteFileMeta
	Index                    int
	Canceled                 bool
}

type localImageHealth struct {
	ResolvedPath, Reason string
	Missing, Checked     bool
}

type notesUXState struct {
	workbench          *Workbench
	OutlineHidden      bool
	ScrollByNoteID     map[string]float32
	SlashQuery         string
	RenamingNoteID     string
	RenameDraft        *myui.Signal[string]
	MovingNoteID       string
	PendingTrashNotes  map[string]*softDeletedNote
	PendingTrashFiles  map[string]*softDeletedNoteFile
	NextTrashSeq       int
	ImageHealthCache   map[string]localImageHealth
	LastRevealedPath   string
	BacklinksByNoteID  map[string][]noteBacklinkItem
	BacklinksOpen      bool
	BacklinksRequested map[string]bool
}

func (st *notesViewState) uxLocked() *notesUXState {
	if st.ux == nil {
		st.ux = &notesUXState{
			ScrollByNoteID:     make(map[string]float32),
			RenameDraft:        myui.NewSignal(""),
			PendingTrashNotes:  make(map[string]*softDeletedNote),
			PendingTrashFiles:  make(map[string]*softDeletedNoteFile),
			ImageHealthCache:   make(map[string]localImageHealth),
			BacklinksByNoteID:  make(map[string][]noteBacklinkItem),
			BacklinksRequested: make(map[string]bool),
		}
	}
	if st.ux.RenameDraft == nil {
		st.ux.RenameDraft = myui.NewSignal("")
	}
	return st.ux
}

func (st *notesViewState) setWorkbench(w *Workbench) {
	if w == nil {
		return
	}
	st.mu.Lock()
	st.uxLocked().workbench = w
	st.mu.Unlock()
}

func notesIsEn(s *shell.Shell) bool { return s != nil && s.Locale == protocol.LocaleEn }

// --- #033: Per-Note Scroll Position Persistence ---

func (st *notesViewState) saveAndRestoreNoteScroll(prevNoteID, nextNoteID string) {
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

func (st *notesViewState) noteScrollOffset(noteID string) float32 {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ux == nil {
		return 0
	}
	return st.ux.ScrollByNoteID[noteID]
}

// --- #046: Keyboard-First Slash Command Menu (/code, /todo, /quote, /image, /share) ---

type notesSlashCommand struct {
	ID, Command, Label, Icon, Action string
	Aliases                          []string
	Kind                             protocol.BlockKindType
}

func allNotesSlashCommands(s *shell.Shell) []notesSlashCommand {
	lbl := func(zh, en string) string {
		if notesIsEn(s) {
			return en
		}
		return zh
	}
	return []notesSlashCommand{
		{ID: "code", Command: "/code", Aliases: []string{"code", "dm", "代码"}, Label: lbl("代码块", "Code block"), Icon: "terminal", Kind: protocol.BlockKindTypeCode},
		{ID: "todo", Command: "/todo", Aliases: []string{"todo", "task", "待办", "任务"}, Label: lbl("任务清单", "Task checklist"), Icon: "check", Kind: protocol.BlockKindTypeTodo},
		{ID: "quote", Command: "/quote", Aliases: []string{"quote", "yy", "引用"}, Label: lbl("引用块", "Quote"), Icon: "thread", Kind: protocol.BlockKindTypeQuote},
		{ID: "image", Command: "/image", Aliases: []string{"image", "img", "pic", "图片"}, Label: lbl("嵌入图片", "Embed image"), Icon: "image", Kind: protocol.BlockKindTypeMedia, Action: "image"},
		{ID: "share", Command: "/share", Aliases: []string{"share", "card", "分享", "卡片"}, Label: lbl("生成分享卡片", "Share card"), Icon: "open", Action: "share"},
		{ID: "h2", Command: "/h2", Aliases: []string{"h2", "heading", "标题"}, Label: lbl("二级标题", "Heading 2"), Icon: "notes", Kind: protocol.BlockKindTypeHeading},
		{ID: "bulleted", Command: "/bullet", Aliases: []string{"bullet", "ul", "list", "列表"}, Label: lbl("无序列表", "Bulleted list"), Icon: "indent", Kind: protocol.BlockKindTypeBulleted},
		{ID: "numbered", Command: "/number", Aliases: []string{"number", "ol", "编号"}, Label: lbl("有序列表", "Numbered list"), Icon: "indent", Kind: protocol.BlockKindTypeNumbered},
		{ID: "callout", Command: "/callout", Aliases: []string{"callout", "tip", "提示"}, Label: lbl("重点提示框", "Callout"), Icon: "info", Kind: protocol.BlockKindTypeCallout},
		{ID: "table", Command: "/table", Aliases: []string{"table", "表格"}, Label: lbl("表格", "Table"), Icon: "wbTable", Kind: protocol.BlockKindTypeTable},
		{ID: "divider", Command: "/divider", Aliases: []string{"divider", "hr", "分隔"}, Label: lbl("分隔线", "Divider"), Icon: "minus", Kind: protocol.BlockKindTypeDivider},
	}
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

func filterNotesSlashCommands(s *shell.Shell, draft string) (string, []notesSlashCommand, bool) {
	q, ok := extractSlashQuery(draft)
	if !ok {
		return "", nil, false
	}
	all := allNotesSlashCommands(s)
	if q == "" {
		return "", all, true
	}
	var prefix, sub []notesSlashCommand
	for _, cmd := range all {
		mp := strings.HasPrefix(strings.TrimPrefix(cmd.Command, "/"), q)
		ms := false
		for _, al := range cmd.Aliases {
			low := strings.ToLower(al)
			if strings.HasPrefix(low, q) {
				mp = true
			} else if strings.Contains(low, q) {
				ms = true
			}
		}
		if mp {
			prefix = append(prefix, cmd)
		} else if ms || strings.Contains(strings.ToLower(cmd.Label), q) {
			sub = append(sub, cmd)
		}
	}
	return q, append(prefix, sub...), true
}

func (st *notesViewState) executeSlashCommand(s *shell.Shell, noteID, blockID string, cmd notesSlashCommand) {
	curDraft := st.EditDraft.Peek()
	switch cmd.Action {
	case "share":
		clean := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(curDraft), cmd.Command))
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
		openNotesShareCardStudio(s, title, clean)
	case "image":
		st.mu.Lock()
		st.SlashMenuOpen, st.SlashMenuIdx, st.AssetPanelOpen = false, 0, true
		st.uxLocked().SlashQuery = ""
		st.NextBlockSeq++
		capTxt := "图片说明"
		if notesIsEn(s) {
			capTxt = "Image caption"
		}
		mediaBlk := protocol.DocBlock{
			ID: fmt.Sprintf("blk_media_%d", st.NextBlockSeq),
			Kind: protocol.BlockKind{
				Type:  protocol.BlockKindTypeMedia,
				Media: &protocol.BlockMedia{MediaKind: protocol.MediaKindImage, Src: "", Caption: &capTxt},
			},
		}
		var ops []protocol.DocMutationOp
		if strings.HasPrefix(strings.TrimSpace(curDraft), "/") && note.FindBlock(st.DocBlocks, blockID) != nil {
			mediaBlk.ID = blockID
			st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(_ *protocol.DocBlock) protocol.DocBlock { return mediaBlk })
			ops = []protocol.DocMutationOp{{Op: protocol.DocMutationOpUpdateBlock, UpdateBlock: &protocol.DocMutationUpdateBlock{Block: mediaBlk}}}
			st.EditingBlockID = ""
		} else {
			var afterPtr *string
			if blockID != "" && note.FindBlock(st.DocBlocks, blockID) != nil {
				after := blockID
				afterPtr = &after
			}
			st.DocBlocks = note.InsertBlockAfter(st.DocBlocks, afterPtr, mediaBlk)
			ops = []protocol.DocMutationOp{{Op: protocol.DocMutationOpInsertBlock, InsertBlock: &protocol.DocMutationInsertBlock{Block: mediaBlk, AfterBlockId: afterPtr}}}
		}
		st.LastStatusMsg = "已插入图片块，请选择图片文件"
		st.mu.Unlock()
		_ = st.applyDocOpsRPC(s, noteID, ops, "insert image block")
		st.bump(s)
	default:
		st.insertSlashBlockRPC(s, noteID, cmd.Kind)
	}
}

func renderNotesInlineSlashMenu(p components.Palette, s *shell.Shell, st *notesViewState, noteID, blockID string, slashIdx int) {
	_, items, _ := filterNotesSlashCommands(s, st.EditDraft.Peek())
	if len(items) == 0 {
		items = allNotesSlashCommands(s)
	}
	activeIdx := ((slashIdx % len(items)) + len(items)) % len(items)
	hintTxt := "Up/Down 选择 · Enter 插入 · Esc 关闭"
	if notesIsEn(s) {
		hintTxt = "Up/Down select · Enter insert · Esc close"
	}
	myui.Column().Label("notes-inline-slash-bar").Style(style.Padding(6, 8), style.Gap(4), style.Radius(components.DefaultRadii.MD), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
			for i, sit := range items {
				cur := sit
				bg, fg := p.Page, p.Ink
				if i == activeIdx {
					bg, fg = p.Selected, p.Accent
				}
				myui.ButtonBase().Label("notes-inline-slash-"+cur.ID).
					Style(style.Direction(style.Horizontal), style.Height(26), style.PaddingX(8), style.Gap(5), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() { st.executeSlashCommand(s, noteID, blockID, cur) }).
					Children(func() {
						components.Icon(cur.Icon, 12, fg)
						myui.Text(cur.Command).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
						myui.Text(cur.Label).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
					})
			}
		})
		myui.Text(hintTxt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
	})
}

// --- #060: Optimistic Tree Rename / Move with Rollback & Focus Recovery ---

func (st *notesViewState) beginRenameNote(s *shell.Shell, entry noteEntry) {
	st.mu.Lock()
	ux := st.uxLocked()
	ux.RenamingNoteID, ux.MovingNoteID = entry.ID, ""
	draft := ux.RenameDraft
	st.mu.Unlock()
	draft.Set(entry.Title)
	st.bumpChrome(s)
}

func (st *notesViewState) optimisticRenameNoteRPC(s *shell.Shell, noteID, rawTitle string) bool {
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
				s.Toasts.Push(time.Now(), "重命名失败", err.Error(), components.TagToneBad, 4*time.Second)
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

func (st *notesViewState) isNoteDescendantLocked(candidateID, ancestorID string) bool {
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

func (st *notesViewState) optimisticMoveNoteRPC(s *shell.Shell, noteID, newParentID string) bool {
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
				s.Toasts.Push(time.Now(), "移动目录失败", err.Error(), components.TagToneBad, 4*time.Second)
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

func (st *notesViewState) softDeleteNoteRPC(s *shell.Shell, target noteEntry) string {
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

func (st *notesViewState) restoreSoftDeletedNote(s *shell.Shell, trashID string) bool {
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

func (st *notesViewState) commitSoftDeletedNote(s *shell.Shell, trashID string) {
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

func (st *notesViewState) softDeleteNoteFileRPC(s *shell.Shell, noteID string, meta protocol.NoteFileMeta) string {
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

func (st *notesViewState) restoreSoftDeletedNoteFile(s *shell.Shell, trashID string) bool {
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

func (st *notesViewState) commitSoftDeletedNoteFile(s *shell.Shell, trashID string) {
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

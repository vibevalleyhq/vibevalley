package notes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

func (st *Page) applySuggestionLocked(id string, accept bool) bool {
	for i := range st.Suggestions {
		sug := &st.Suggestions[i]
		if sug.ID != id || sug.Status != "pending" {
			continue
		}
		if !accept {
			sug.Status = "rejected"
			st.LastStatusMsg = "已忽略建议 " + sug.ID
			return true
		}
		if sug.AnchorRange != nil {
			if _, err := st.CRDT.ApplyAnchoredReplacement(*sug.AnchorRange, sug.AfterText); err == nil {
				summary := "Accept " + sug.Summary
				_, _ = st.CRDT.Commit(crdt.CommitMeta{
					Author:  "human",
					Origin:  sug.Origin,
					Summary: &summary,
					At:      st.nextClockLocked(),
				})
				sug.Status = "accepted"
				st.LastAgentOrig = sug.Origin
				st.LastStatusMsg = "已接受建议"
				return true
			}
		}
		current, _ := st.CRDT.TextGet(sug.BlockKey)
		updated := strings.Replace(current, sug.BeforeText, sug.AfterText, 1)
		if updated == current {
			updated = current + " " + sug.AfterText
		}
		_ = st.CRDT.TextUpdateDiff(sug.BlockKey, updated)
		summary := "Accept " + sug.Summary
		_, _ = st.CRDT.Commit(crdt.CommitMeta{
			Author:  "human",
			Origin:  sug.Origin,
			Summary: &summary,
			At:      st.nextClockLocked(),
		})
		sug.Status = "accepted"
		st.LastAgentOrig = sug.Origin
		st.LastStatusMsg = "已接受建议"
		return true
	}
	return false
}

func (st *Page) undoLastAgentOriginLocked() int {
	if st.LastAgentOrig == "" {
		return 0
	}
	summary := "Undo origin " + st.LastAgentOrig
	count, err := st.CRDT.UndoOrigin(st.LastAgentOrig, crdt.CommitMeta{
		Author:  "human",
		Origin:  "human:undo",
		Summary: &summary,
		At:      st.nextClockLocked(),
	})
	if err != nil {
		st.LastStatusMsg = "Undo failed: " + err.Error()
		return 0
	}
	st.LastUndoCount = count
	st.LastStatusMsg = fmt.Sprintf("已回退 %d 条操作", count)
	return count
}

func (st *Page) createNoteLocked(title string, ty protocol.NoteType) noteEntry {
	id := fmt.Sprintf("note-custom-%d", st.NextNoteSeq)
	st.NextNoteSeq++
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("未命名笔记 %d", st.NextNoteSeq)
	}
	tab := notesTabEditor
	icon := "notes"
	switch ty {
	case protocol.NoteTypeBase:
		tab = notesTabBase
		icon = "catalog"
	case protocol.NoteTypeCanvas:
		tab = notesTabWhiteboard
		icon = "idea"
	}
	entry := noteEntry{
		Updated:  time.Now().UnixMilli(),
		ID:       id,
		Title:    title,
		NoteType: ty,
		Icon:     icon,
		Default:  tab,
	}
	st.Entries = append(st.Entries, entry)
	st.ActiveTab = tab
	st.LastStatusMsg = "已创建 " + title
	return entry
}

// --- Server RPC Wiring (18/18 Notes & Attachment Endpoints) ---

func (st *Page) callNoteRPC(s *shell.Shell, op string, req any) ([]byte, error) {
	if s == nil || s.Bridge == nil {
		return nil, fmt.Errorf("bridge unavailable")
	}
	reply, err := s.Bridge.CallRaw(context.Background(), op, req)
	if err != nil {
		return nil, err
	}
	return reply.Payload, nil
}

func (st *Page) ensureTasksLocked() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

func (st *Page) wakeFromBackground(s *shell.Shell) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bump(s)
		})
	}
}

func (st *Page) scheduleNotesBootstrap(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	sub := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/")
	st.mu.Lock()
	if st.loading {
		st.mu.Unlock()
		return
	}
	if st.bootstrapped && (sub == "" || sub == st.lastSubRoute) {
		st.mu.Unlock()
		return
	}
	st.bootstrapped = true
	st.loading = true
	st.lastSubRoute = sub
	st.noteLoadID = ""
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	tg.Go("notes-bootstrap", func(_ context.Context) {
		defer func() {
			st.mu.Lock()
			st.loading = false
			st.mu.Unlock()
		}()
		selected, ok := st.refreshNoteTreeFromServer(s, sub)
		if ok {
			st.fetchNoteDetailAndContent(s, selected, nil)
			if s.Host != nil && s.Host.MainWindow() != nil {
				selID := selected.ID
				s.Host.Update(func() {
					st.mu.Lock()
					current := st.noteLoadID == selID
					st.mu.Unlock()
					if !current {
						return
					}
					st.SelectedNoteID.Set(selID)
					st.bump(s)
				})
				return
			}
		}
		st.wakeFromBackground(s)
	})
}

func (st *Page) refreshNoteTreeFromServer(s *shell.Shell, subRouteID string) (noteEntry, bool) {
	var notes []protocol.Note
	var err error
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		notes, err = s.Store.Catalog.RefreshNotes(context.Background())
	} else {
		notes, err = shell.CallRPC[[]protocol.Note](context.Background(), s, protocol.EndpointNoteList, protocol.NoteListRequest{})
	}
	if err != nil {
		return noteEntry{}, false
	}
	st.mu.Lock()
	if st.noteLoadID != "" {
		st.mu.Unlock()
		return noteEntry{}, false
	}
	favs := make(map[string]bool, len(st.Entries))
	for _, e := range st.Entries {
		if e.Favorite {
			favs[e.ID] = true
		}
	}
	entries := make([]noteEntry, 0, len(notes))
	for _, n := range notes {
		ent := noteEntryFromProtocol(n)
		ent.Favorite = favs[ent.ID]
		entries = append(entries, ent)
	}
	st.Entries = entries
	st.ServerSynced = true
	st.CoverCleared = true
	st.uxLocked().OutlineHidden = true
	st.LastAgentOrig = ""
	st.Attachments = nil
	if len(entries) == 0 {
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
		st.LoadedCustomDoc = true
		st.mu.Unlock()
		return noteEntry{}, false
	}
	var chosen noteEntry
	found := false
	if subRouteID != "" {
		for _, e := range entries {
			if e.ID == subRouteID {
				chosen = e
				found = true
				break
			}
		}
	}
	if !found && subRouteID != "" {
		st.mu.Unlock()
		return noteEntry{}, false
	}
	if !found {
		for _, e := range entries {
			if e.ParentID == "" {
				chosen = e
				found = true
				break
			}
		}
	}
	if !found && len(entries) > 0 {
		chosen = entries[0]
		found = true
	}
	if found {
		st.noteLoadID = chosen.ID
		st.ActiveTab = chosen.Default
		st.LoadedCustomDoc = chosen.NoteType == protocol.NoteTypeDoc
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
	}
	st.mu.Unlock()
	return chosen, found
}

func (st *Page) refreshNoteTreeRPC(s *shell.Shell) {
	notes, err := shell.CallRPC[[]protocol.Note](context.Background(), s, protocol.EndpointNoteList, protocol.NoteListRequest{})
	if err != nil || len(notes) == 0 {
		return
	}
	st.mu.Lock()
	existing := make(map[string]int, len(st.Entries))
	for i, e := range st.Entries {
		existing[e.ID] = i
	}
	for _, n := range notes {
		ent := noteEntryFromProtocol(n)
		if idx, ok := existing[ent.ID]; ok {
			ent.Favorite = st.Entries[idx].Favorite
			st.Entries[idx] = ent
		} else {
			existing[ent.ID] = len(st.Entries)
			st.Entries = append(st.Entries, ent)
		}
	}
	st.mu.Unlock()
}

func (st *Page) createNoteRPC(s *shell.Shell, title string, ty protocol.NoteType, parentID string) noteEntry {
	prevNoteID := st.SelectedNoteID.Peek()
	if !st.finishBaseEdit(s, prevNoteID) {
		return noteEntry{}
	}
	st.mu.Lock()
	if strings.TrimSpace(title) == "" {
		switch ty {
		case protocol.NoteTypeBase:
			title = fmt.Sprintf("新建多维表 %d", st.NextNoteSeq)
		case protocol.NoteTypeCanvas:
			title = fmt.Sprintf("新建白板 %d", st.NextNoteSeq)
		default:
			if parentID != "" {
				title = fmt.Sprintf("新建子页面 %d", st.NextNoteSeq)
			} else {
				title = fmt.Sprintf("未命名笔记 %d", st.NextNoteSeq)
			}
		}
	}
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	if st.newMenuSig != nil {
		st.newMenuSig.Set(false)
	}

	req := protocol.NoteRequest{
		Title:    title,
		NoteType: ty,
		InTree:   new(true),
	}
	if parentID != "" {
		pid := protocol.NoteId(parentID)
		req.ParentId = &pid
	}

	created, err := shell.CallRPC[protocol.Note](context.Background(), s, protocol.EndpointNoteCreate, req)
	var createdEntry noteEntry
	if err == nil && created.ID != "" {
		createdEntry = noteEntryFromProtocol(created)
		starterBlocks := starterDocBlocksForCreatedNote(created.Title)
		if ty == protocol.NoteTypeDoc {
			if dv, dvErr := shell.CallRPC[protocol.DocView](context.Background(), s, protocol.EndpointNoteDocView, protocol.NoteDocViewRequest{ID: created.ID}); dvErr == nil && len(dv.Blocks) > 0 {
				starterBlocks = dv.Blocks
			}
		}

		editID := "b2"
		editText := ""
		if len(starterBlocks) > 1 {
			editID = starterBlocks[1].ID
			editText = docBlockPlainText(starterBlocks[1])
		} else if len(starterBlocks) == 1 {
			editID = starterBlocks[0].ID
			editText = docBlockPlainText(starterBlocks[0])
		}

		st.mu.Lock()
		found := false
		for i := range st.Entries {
			if st.Entries[i].ID == createdEntry.ID {
				st.Entries[i] = createdEntry
				found = true
				break
			}
		}
		if !found {
			st.Entries = append(st.Entries, createdEntry)
		}
		st.NextNoteSeq++
		st.ActiveNote = &created
		st.lastSubRoute = createdEntry.ID
		st.noteLoadID = createdEntry.ID
		st.ActiveVersion = max(created.Version, 1)
		st.ActiveTab = createdEntry.Default
		st.Attachments = nil
		st.AssetPanelOpen = false
		st.CoverCleared = true
		st.LastAgentOrig = ""
		st.uxLocked().OutlineHidden = true
		st.uxLocked().RailTab = ""
		st.uxLocked().SelectedBlockIDs = nil
		st.uxLocked().LastSelBlockID = ""
		st.uxLocked().ActiveCommentID = ""
		st.uxLocked().CommentDraft = nil
		st.docUndoStack, st.docRedoStack = nil, nil
		st.uxLocked().PresentMode = false
		st.dismissNoteDrawersLocked()
		st.LoadedCustomDoc = ty == protocol.NoteTypeDoc
		st.ServerSynced = true
		if ty == protocol.NoteTypeDoc {
			st.DocBlocks = starterBlocks
			st.lastPersistedBlocks = cloneDocBlocksSlice(starterBlocks)
			st.syncNextBlockSeqLocked(starterBlocks)
			st.EditingBlockID = editID
			st.pendingCaret = 0
		} else {
			st.DocBlocks = nil
			st.lastPersistedBlocks = nil
			st.EditingBlockID = ""
		}
		st.docSave.ResetClean(true)
		st.LastStatusMsg = "已创建 " + createdEntry.Title
		st.mu.Unlock()

		if ty == protocol.NoteTypeDoc {
			st.EditDraft.Set(editText)
		} else if ty == protocol.NoteTypeBase || ty == protocol.NoteTypeCanvas {
			st.fetchNoteDetailAndContent(s, createdEntry, &created)
		}
		st.saveAndRestoreNoteScroll(prevNoteID, createdEntry.ID)
		s.RecordSelection(shell.RouteNotes, createdEntry.ID)
		st.resetBaseView()
		st.SelectedNoteID.Set(createdEntry.ID)
		if platform.IsAppRunning() {
			tg.Go("notes-post-create-"+createdEntry.ID, func(_ context.Context) {
				st.refreshNoteTreeRPC(s)
				st.emitPresenceRPC(s, createdEntry.ID, editID, "creating")
				st.wakeFromBackground(s)
			})
			st.bumpDoc(s)
		} else {
			st.refreshNoteTreeRPC(s)
			st.emitPresenceRPC(s, createdEntry.ID, editID, "creating")
			st.bump(s)
		}
		return createdEntry
	}

	// Offline / standalone fallback keeps UI responsive.
	st.mu.Lock()
	createdEntry = st.createNoteLocked(title, ty)
	st.lastSubRoute = createdEntry.ID
	st.noteLoadID = createdEntry.ID
	if parentID != "" {
		createdEntry.ParentID = parentID
		st.Entries[len(st.Entries)-1].ParentID = parentID
	}
	st.ActiveVersion = 1
	st.LoadedCustomDoc = ty == protocol.NoteTypeDoc
	st.DocBlocks = starterDocBlocksForCreatedNote(createdEntry.Title)
	st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	st.EditingBlockID = "b2"
	st.pendingCaret = 0
	st.docSave.ResetClean(true)
	st.mu.Unlock()
	st.EditDraft.Set("")
	st.saveAndRestoreNoteScroll(prevNoteID, createdEntry.ID)
	s.RecordSelection(shell.RouteNotes, createdEntry.ID)
	st.resetBaseView()
	st.SelectedNoteID.Set(createdEntry.ID)
	st.emitPresenceRPC(s, createdEntry.ID, "b2", "editing")
	st.bump(s)
	return createdEntry
}

func (st *Page) selectAndLoadNoteRPC(s *shell.Shell, entry noteEntry) {
	st.selectAndLoadNote(s, entry, nil)
}

func (st *Page) selectAndLoadNote(s *shell.Shell, entry noteEntry, verified *protocol.Note) {
	prevNoteID := st.SelectedNoteID.Peek()
	if !st.finishBaseEdit(s, prevNoteID) {
		return
	}
	st.commitEditDraftIfDirty(s, prevNoteID, true)
	st.saveAndRestoreNoteScroll(prevNoteID, entry.ID)
	s.RecordSelection(shell.RouteNotes, entry.ID)
	if prevNoteID != entry.ID {
		st.resetBaseView()
	}
	st.SelectedNoteID.Set(entry.ID)
	st.scheduleNoteBacklinksLoad(s, entry.ID)
	st.mu.Lock()
	st.lastSubRoute = entry.ID
	st.noteLoadID = entry.ID
	if entry.ID != st.embedTarget {
		st.embedSource, st.embedTarget = "", ""
	}
	if st.ServerSynced {
		st.Attachments = nil
		st.AssetPanelOpen = false
		st.uxLocked().OutlineHidden = true
		st.LastAgentOrig = ""
		st.CoverCleared = true
	}
	st.ActiveTab = entry.Default
	st.EditingBlockID, st.editingTableCell, st.pendingCaret = "", "", -1
	st.docSave.FenceClean(false)
	st.SlashMenuOpen, st.MentionMenuOpen = false, false
	if st.newMenuSig != nil {
		st.newMenuSig.Set(false)
	}
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.HistoryPreview = nil
	st.HistorySelected = ""
	st.dismissNoteDrawersLocked()
	st.uxLocked().RailTab = ""
	st.uxLocked().SelectedBlockIDs = nil
	st.uxLocked().LastSelBlockID = ""
	st.uxLocked().ActiveCommentID = ""
	st.uxLocked().CommentDraft = nil
	st.docUndoStack, st.docRedoStack = nil, nil
	st.uxLocked().PresentMode = false
	st.uxLocked().SlashQuery = ""
	if st.ServerSynced {
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
		st.LoadedCustomDoc = entry.NoteType == protocol.NoteTypeDoc
	}

	st.LastStatusMsg = "已打开 " + entry.Title
	if entry.ID == "note-arch" && !st.ServerSynced {
		st.LoadedCustomDoc = false
	} else if st.ServerSynced && entry.NoteType == protocol.NoteTypeDoc {
		st.LoadedCustomDoc = true
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
	}
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if platform.IsAppRunning() {
		st.bump(s)
		tg.Go("notes-load-"+entry.ID, func(_ context.Context) {
			st.fetchNoteDetailAndContent(s, entry, verified)
			st.emitPresenceRPC(s, entry.ID, "b1", "viewing")
			st.wakeFromBackground(s)
		})
		return
	}

	st.fetchNoteDetailAndContent(s, entry, verified)
	st.emitPresenceRPC(s, entry.ID, "b1", "viewing")
	st.bump(s)
}

func (st *Page) fetchNoteDetailAndContent(s *shell.Shell, entry noteEntry, verified *protocol.Note) {
	noteID := protocol.NoteId(entry.ID)
	// 1. note.get
	if verified == nil {
		if loaded, err := shell.CallRPC[protocol.Note](context.Background(), s, protocol.EndpointNoteGet, protocol.NoteGetInput{ID: noteID}); err == nil && loaded.ID == noteID {
			verified = &loaded
		}
	}
	if verified != nil {
		st.mu.Lock()
		if st.noteLoadID != "" && st.noteLoadID != entry.ID {
			st.mu.Unlock()
			return
		}
		st.ActiveNote = verified
		st.ActiveVersion = max(verified.Version, 1)
		for i := range st.Entries {
			if st.Entries[i].ID == entry.ID {
				st.Entries[i].Title = verified.Title
				st.Entries[i].Updated = max(verified.Updated, verified.At, st.Entries[i].Updated)
				if verified.Preview != nil {
					st.Entries[i].Preview = verified.Preview
				}
				break
			}
		}
		if verified.Cover != nil && verified.Cover.AssetPath != nil {
			st.applyCoverPresetLocked(*verified.Cover.AssetPath)
		}
		st.mu.Unlock()
	}

	// 2. note.content.get
	if content, err := shell.CallRPC[protocol.NoteContent](context.Background(), s, protocol.EndpointNoteContentGet, protocol.NoteReadRequest{ID: noteID}); err == nil && strings.TrimSpace(content.Content) != "" {
		st.mu.Lock()
		if st.noteLoadID != "" && st.noteLoadID != entry.ID {
			st.mu.Unlock()
			return
		}
		if content.Version > 0 {
			st.ActiveVersion = content.Version
		}
		switch entry.NoteType {
		case protocol.NoteTypeBase:
			if parsed, perr := note.ParseBaseDocument(content.Content); perr == nil && len(parsed.Sheets) > 0 {
				docCopy := parsed
				st.BaseDocs[entry.ID] = &docCopy
			}
		case protocol.NoteTypeCanvas:
			if board, perr := wb.ParseBoardJSON(content.Content); perr == nil {
				st.WBCtrl = wb.NewWhiteboardController(board)
				st.WBCamera.Reset()
				st.WBGuidance.Clear()
				st.wbEdit = nil
				st.WBFollowActive, st.WBInteracting = false, false
			}
		default:
			parsed, perr := note.ParseDocDocument(content.Content)
			if perr != nil {
				parsed = note.DocFromMarkdown(content.Content)
			}
			st.DocBlocks = parsed.Blocks
			st.lastPersistedBlocks = cloneDocBlocksSlice(parsed.Blocks)
			st.syncNextBlockSeqLocked(parsed.Blocks)
			st.LoadedCustomDoc = true
			if len(parsed.Blocks) > 0 {
				if first, ok := parsed.Blocks[0].Kind.PrimaryText(); ok && strings.TrimSpace(first) != "" {
					_ = st.CRDT.TextUpdateDiff("b0", first)
				}
			}
		}
		st.mu.Unlock()
	}

	if entry.NoteType == protocol.NoteTypeDoc {
		st.resolveNoteImages(s, entry.ID)
	}
	// 3. note.comment.list + note.presence.list + note.suggestion.list
	st.fetchNoteCollabData(s, entry.ID)
}

func (st *Page) applyDocOpsRPC(s *shell.Shell, noteID string, ops []protocol.DocMutationOp, summary string) error {
	return st.applyDocOpsSeqRPC(s, noteID, ops, summary, 0, false)
}

func (st *Page) applyDocOpsSeqRPC(s *shell.Shell, noteID string, ops []protocol.DocMutationOp, summary string, seq uint64, trackedInFlight bool) error {
	if len(ops) == 0 {
		if trackedInFlight {
			st.mu.Lock()
			st.docSave.FinishSave(seq, true, "")
			st.mu.Unlock()
		}
		return nil
	}
	origin := "human:desktop"
	req := protocol.NoteDocApplyOpsRequest{
		ID:      protocol.NoteId(noteID),
		Ops:     ops,
		Origin:  &origin,
		Summary: &summary,
	}
	dv, err := shell.CallRPC[protocol.DocView](context.Background(), s, protocol.EndpointNoteDocApplyOps, req)
	st.mu.Lock()
	if err != nil {
		st.docSave.FinishSave(seq, trackedInFlight, locales.NotesSaveSyncFailed()+err.Error())
		st.mu.Unlock()
		return err
	}
	st.docSave.FinishSave(seq, trackedInFlight, "")
	for i := range st.Entries {
		if st.Entries[i].ID == noteID {
			st.Entries[i].Updated = time.Now().UnixMilli()
			break
		}
	}
	if seq == 0 || st.docSave.LocalRev == seq {
		st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	}
	if len(dv.Blocks) > 0 {
		if seq == 0 || st.docSave.LocalRev == seq {
			st.DocBlocks = dv.Blocks
			st.lastPersistedBlocks = cloneDocBlocksSlice(dv.Blocks)
			st.syncNextBlockSeqLocked(dv.Blocks)
		}
		st.LastStatusMsg = "已保存变更"
	}
	st.mu.Unlock()
	return nil
}

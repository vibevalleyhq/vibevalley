package notes

import (
	"context"
	"fmt"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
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

// --- Server RPC Wiring (Typed Bridge.Call + Solid-2 Stamp Watchers) ---

type noteDetailBundle struct {
	verified    *protocol.Note
	content     protocol.NoteContent
	hasContent  bool
	parsedBase  *note.BaseDocument
	parsedBoard *wb.BoardDoc
	parsedDoc   *note.DocDocument
	attachments []noteAttachmentItem
	collab      noteCollabBundle
}

func (st *Page) ensureTasksLocked() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

func (st *Page) wakeFromBackground(s *state.App) {
	if s != nil && s.HasLiveWindow() {
		s.UpdateOnMain(func() {
			st.bump(s)
		})
	}
}

func (st *Page) mountStampWatchers(s *state.App) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	notesStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Notes })
	myui.Watch(notesStamp.Get, func(cur, prev int64) {
		if cur <= 0 || cur == prev || s.Bridge == nil {
			return
		}
		st.refreshFromStamp(s, true)
	})
	agentsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Agents })
	myui.Watch(agentsStamp.Get, func(cur, prev int64) {
		if cur <= 0 || cur == prev || s.Bridge == nil {
			return
		}
		st.refreshFromStamp(s, false)
	})
}

func (st *Page) refreshFromStamp(s *state.App, includeTree bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	selID := st.SelectedNoteID.Peek()
	var active noteEntry
	for _, e := range st.Entries {
		if e.ID == selID {
			active = e
			break
		}
	}
	dirty := st.docSave.Dirty() || st.EditingBlockID != ""
	if includeTree {
		st.callRPC(s, "stamp-note-list", 10*time.Second, protocol.OpNoteList, protocol.NoteListRequest{}, func(notes []protocol.Note, err error) {
			if err == nil {
				st.mergeNoteTree(notes)
			}
			if active.ID != "" && !dirty && st.ServerSynced {
				st.loadNoteDetail(s, active, nil, false)
				return
			}
			st.bump(s)
		})
		return
	}
	if active.ID != "" && st.ServerSynced {
		if platform.IsAppRunning() && s.HasLiveWindow() {
			noteID := active.ID
			st.ensureTasksLocked().Go("notes-stamp-collab-"+noteID, func(_ context.Context) {
				bundle := fetchNoteCollabBundle(s, noteID)
				s.UpdateOnMain(func() {
					st.applyNoteCollabBundle(noteID, bundle)
					st.bump(s)
				})
			})
			return
		}
		st.applyNoteCollabBundle(active.ID, fetchNoteCollabBundle(s, active.ID))
		st.bump(s)
	}
}

func (st *Page) scheduleNotesBootstrap(s *state.App) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	sub := strings.TrimPrefix(strings.TrimSpace(s.CurrentSubRoute()), "/")
	if st.loading {
		return
	}
	if st.bootstrapped && (sub == "" || sub == st.lastSubRoute) {
		return
	}
	st.bootstrapped = true
	st.loading = true
	st.lastSubRoute = sub
	st.noteLoadID = ""
	tg := st.ensureTasksLocked()

	tg.Go("notes-bootstrap", func(ctx context.Context) {
		notes, err := s.Bridge.Call(ctx, protocol.OpNoteList, protocol.NoteListRequest{})
		st.runOnMain(s, func() {
			selected, ok := st.applyNoteTreeFromServer(notes, err, sub)
			if !ok {
				st.loading = false
				st.bump(s)
				return
			}
			st.loadNoteDetail(s, selected, nil, true)
		})
	})
}

func (st *Page) loadNoteDetail(s *state.App, entry noteEntry, verified *protocol.Note, selectAfter bool) {
	if platform.IsAppRunning() && s != nil && s.HasLiveWindow() {
		st.ensureTasksLocked().Go("notes-detail-"+entry.ID, func(_ context.Context) {
			bundle := fetchNoteDetailBundle(s, entry, verified)
			s.UpdateOnMain(func() {
				st.loading = false
				if st.applyNoteDetailBundle(entry, bundle) && selectAfter {
					st.SelectedNoteID.Set(entry.ID)
				}
				st.bump(s)
			})
		})
		return
	}
	bundle := fetchNoteDetailBundle(s, entry, verified)
	st.loading = false
	if st.applyNoteDetailBundle(entry, bundle) && selectAfter {
		st.SelectedNoteID.Set(entry.ID)
	}
	st.bump(s)
}

func (st *Page) refreshNoteTreeFromServer(s *state.App, subRouteID string) (noteEntry, bool) {
	if s == nil || s.Bridge == nil {
		return noteEntry{}, false
	}
	notes, err := s.Bridge.Call(context.Background(), protocol.OpNoteList, protocol.NoteListRequest{})
	return st.applyNoteTreeFromServer(notes, err, subRouteID)
}

func (st *Page) applyNoteTreeFromServer(notes []protocol.Note, err error, subRouteID string) (noteEntry, bool) {
	if err != nil {
		return noteEntry{}, false
	}
	if st.noteLoadID != "" {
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
	return chosen, found
}

func (st *Page) mergeNoteTree(notes []protocol.Note) {
	if len(notes) == 0 {
		return
	}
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
}

func (st *Page) refreshNoteTreeRPC(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	notes, err := s.Bridge.Call(context.Background(), protocol.OpNoteList, protocol.NoteListRequest{})
	if err != nil || len(notes) == 0 {
		return
	}
	st.mergeNoteTree(notes)
}

func (st *Page) createNoteRPC(s *state.App, title string, ty protocol.NoteType, parentID string) noteEntry {
	prevNoteID := st.SelectedNoteID.Peek()
	if !st.finishBaseEdit(s, prevNoteID) {
		return noteEntry{}
	}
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

	var created protocol.Note
	var err error
	if s != nil && s.Bridge != nil {
		created, err = s.Bridge.Call(context.Background(), protocol.OpNoteCreate, req)
	} else {
		err = fmt.Errorf("bridge unavailable")
	}
	var createdEntry noteEntry
	if err == nil && created.ID != "" {
		createdEntry = noteEntryFromProtocol(created)
		starterBlocks := starterDocBlocksForCreatedNote(created.Title)
		if ty == protocol.NoteTypeDoc && s != nil && s.Bridge != nil {
			if dv, dvErr := s.Bridge.Call(context.Background(), protocol.OpNoteDocView, protocol.NoteDocViewRequest{ID: created.ID}); dvErr == nil && len(dv.Blocks) > 0 {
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

		if ty == protocol.NoteTypeDoc {
			st.EditDraft.Set(editText)
		} else if ty == protocol.NoteTypeBase || ty == protocol.NoteTypeCanvas {
			st.fetchNoteDetailAndContent(s, createdEntry, &created)
		}
		st.saveAndRestoreNoteScroll(prevNoteID, createdEntry.ID)
		s.RecordSelection(state.RouteNotes, createdEntry.ID)
		st.resetBaseView()
		st.SelectedNoteID.Set(createdEntry.ID)
		if platform.IsAppRunning() {
			createdID := createdEntry.ID
			tg.Go("notes-post-create-"+createdID, func(ctx context.Context) {
				var notes []protocol.Note
				if s != nil && s.Bridge != nil {
					notes, _ = s.Bridge.Call(ctx, protocol.OpNoteList, protocol.NoteListRequest{})
				}
				sendPresenceRPC(s, createdID, editID, "creating")
				st.runOnMain(s, func() {
					st.mergeNoteTree(notes)
					st.recordPresence(editID)
					st.bump(s)
				})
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
	st.EditDraft.Set("")
	st.saveAndRestoreNoteScroll(prevNoteID, createdEntry.ID)
	s.RecordSelection(state.RouteNotes, createdEntry.ID)
	st.resetBaseView()
	st.SelectedNoteID.Set(createdEntry.ID)
	st.emitPresenceRPC(s, createdEntry.ID, "b2", "editing")
	st.bump(s)
	return createdEntry
}

func (st *Page) selectAndLoadNoteRPC(s *state.App, entry noteEntry) {
	st.selectAndLoadNote(s, entry, nil)
}

func (st *Page) selectAndLoadNote(s *state.App, entry noteEntry, verified *protocol.Note) {
	prevNoteID := st.SelectedNoteID.Peek()
	if !st.finishBaseEdit(s, prevNoteID) {
		return
	}
	st.commitEditDraftIfDirty(s, prevNoteID, true)
	st.saveAndRestoreNoteScroll(prevNoteID, entry.ID)
	s.RecordSelection(state.RouteNotes, entry.ID)
	if prevNoteID != entry.ID {
		st.resetBaseView()
	}
	st.SelectedNoteID.Set(entry.ID)
	st.scheduleNoteBacklinksLoad(s, entry.ID)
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

	if platform.IsAppRunning() {
		st.bump(s)
		tg.Go("notes-load-"+entry.ID, func(_ context.Context) {
			bundle := fetchNoteDetailBundle(s, entry, verified)
			sendPresenceRPC(s, entry.ID, "b1", "viewing")
			st.runOnMain(s, func() {
				st.applyNoteDetailBundle(entry, bundle)
				st.recordPresence("b1")
				st.bump(s)
			})
		})
		return
	}

	st.fetchNoteDetailAndContent(s, entry, verified)
	st.emitPresenceRPC(s, entry.ID, "b1", "viewing")
	st.bump(s)
}

func fetchNoteDetailBundle(s *state.App, entry noteEntry, verified *protocol.Note) noteDetailBundle {
	var out noteDetailBundle
	out.verified = verified
	if s == nil || s.Bridge == nil {
		return out
	}
	noteID := protocol.NoteId(entry.ID)
	if out.verified == nil {
		if loaded, err := s.Bridge.Call(context.Background(), protocol.OpNoteGet, protocol.NoteGetInput{ID: noteID}); err == nil && loaded.ID == noteID {
			out.verified = &loaded
		}
	}
	if content, err := s.Bridge.Call(context.Background(), protocol.OpNoteContentGet, protocol.NoteReadRequest{ID: noteID}); err == nil && strings.TrimSpace(content.Content) != "" {
		out.content = content
		out.hasContent = true
		switch entry.NoteType {
		case protocol.NoteTypeBase:
			if parsed, perr := note.ParseBaseDocument(content.Content); perr == nil && len(parsed.Sheets) > 0 {
				docCopy := parsed
				out.parsedBase = &docCopy
			}
		case protocol.NoteTypeCanvas:
			if board, perr := wb.ParseBoardJSON(content.Content); perr == nil {
				boardCopy := board
				out.parsedBoard = &boardCopy
			}
		default:
			parsed, perr := note.ParseDocDocument(content.Content)
			if perr != nil {
				parsed = note.DocFromMarkdown(content.Content)
			}
			out.parsedDoc = &parsed
		}
	}
	if entry.NoteType == protocol.NoteTypeDoc {
		coverPath := ""
		if out.verified != nil && out.verified.Cover != nil && out.verified.Cover.AssetPath != nil {
			coverPath = *out.verified.Cover.AssetPath
		}
		var blocks []protocol.DocBlock
		if out.parsedDoc != nil {
			blocks = out.parsedDoc.Blocks
		}
		out.attachments = resolveNoteImagesRPC(s, entry.ID, coverPath, blocks)
	}
	out.collab = fetchNoteCollabBundle(s, entry.ID)
	return out
}

func (st *Page) applyNoteDetailBundle(entry noteEntry, bundle noteDetailBundle) bool {
	if st.noteLoadID != "" && st.noteLoadID != entry.ID {
		return false
	}
	if bundle.verified != nil {
		st.ActiveNote = bundle.verified
		st.ActiveVersion = max(bundle.verified.Version, 1)
		for i := range st.Entries {
			if st.Entries[i].ID == entry.ID {
				st.Entries[i].Title = bundle.verified.Title
				st.Entries[i].Updated = max(bundle.verified.Updated, bundle.verified.At, st.Entries[i].Updated)
				if bundle.verified.Preview != nil {
					st.Entries[i].Preview = bundle.verified.Preview
				}
				break
			}
		}
		if bundle.verified.Cover != nil && bundle.verified.Cover.AssetPath != nil {
			st.applyCoverPresetLocked(*bundle.verified.Cover.AssetPath)
		}
	}
	if bundle.hasContent {
		if bundle.content.Version > 0 {
			st.ActiveVersion = bundle.content.Version
		}
		switch entry.NoteType {
		case protocol.NoteTypeBase:
			if bundle.parsedBase != nil {
				st.BaseDocs[entry.ID] = bundle.parsedBase
			}
		case protocol.NoteTypeCanvas:
			if bundle.parsedBoard != nil {
				st.WBCtrl = wb.NewWhiteboardController(*bundle.parsedBoard)
				st.WBCamera.Reset()
				st.WBGuidance.Clear()
				st.wbEdit = nil
				st.WBFollowActive, st.WBInteracting = false, false
			}
		default:
			if bundle.parsedDoc != nil {
				st.DocBlocks = bundle.parsedDoc.Blocks
				st.lastPersistedBlocks = cloneDocBlocksSlice(bundle.parsedDoc.Blocks)
				st.syncNextBlockSeqLocked(bundle.parsedDoc.Blocks)
				st.LoadedCustomDoc = true
				if len(bundle.parsedDoc.Blocks) > 0 {
					if first, ok := bundle.parsedDoc.Blocks[0].Kind.PrimaryText(); ok && strings.TrimSpace(first) != "" {
						_ = st.CRDT.TextUpdateDiff("b0", first)
					}
				}
			}
		}
	}
	if len(bundle.attachments) > 0 {
		st.Attachments = append(st.Attachments, bundle.attachments...)
	}
	st.applyNoteCollabBundle(entry.ID, bundle.collab)
	return true
}

func (st *Page) fetchNoteDetailAndContent(s *state.App, entry noteEntry, verified *protocol.Note) {
	bundle := fetchNoteDetailBundle(s, entry, verified)
	st.applyNoteDetailBundle(entry, bundle)
}

func (st *Page) applyDocOpsRPC(s *state.App, noteID string, ops []protocol.DocMutationOp, summary string) error {
	return st.applyDocOpsSeqRPC(s, noteID, ops, summary, 0, false)
}

func sendDocOpsRPC(s *state.App, noteID string, ops []protocol.DocMutationOp, summary string) (protocol.DocView, error) {
	if s == nil || s.Bridge == nil {
		return protocol.DocView{}, fmt.Errorf("bridge unavailable")
	}
	origin := "human:desktop"
	req := protocol.NoteDocApplyOpsRequest{
		ID:      protocol.NoteId(noteID),
		Ops:     ops,
		Origin:  &origin,
		Summary: &summary,
	}
	return s.Bridge.Call(context.Background(), protocol.OpNoteDocApplyOps, req)
}

func (st *Page) applyDocOpsResult(noteID string, dv protocol.DocView, err error, seq uint64, trackedInFlight bool) {
	if err != nil {
		st.docSave.FinishSave(seq, trackedInFlight, locales.NotesSaveSyncFailed()+err.Error())
		return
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
}

func (st *Page) applyDocOpsSeqRPC(s *state.App, noteID string, ops []protocol.DocMutationOp, summary string, seq uint64, trackedInFlight bool) error {
	if len(ops) == 0 {
		if trackedInFlight {
			st.docSave.FinishSave(seq, true, "")
		}
		return nil
	}
	dv, err := sendDocOpsRPC(s, noteID, ops, summary)
	st.applyDocOpsResult(noteID, dv, err, seq, trackedInFlight)
	return err
}

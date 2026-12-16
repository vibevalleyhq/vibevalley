package notes

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
)

type recordedNoteCall struct {
	Op   string
	Body json.RawMessage
}

type recordingNotesTransport struct {
	mu    sync.Mutex
	calls []recordedNoteCall
	seq   int64
}

func (r *recordingNotesTransport) Call(_ context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	r.mu.Lock()
	r.seq++
	seq := r.seq
	cp := append(json.RawMessage(nil), body...)
	r.calls = append(r.calls, recordedNoteCall{Op: op, Body: cp})
	r.mu.Unlock()

	encode := func(v any) (bridge.CallReply, error) {
		raw, err := json.Marshal(v)
		return bridge.CallReply{Seq: seq, Payload: raw}, err
	}

	switch op {
	case protocol.EndpointNoteList.Op():
		return encode([]protocol.Note{
			{ID: "note-arch", Title: "研发与人事协同总纲：网关高可用与 Q4 入职", NoteType: protocol.NoteTypeDoc, Version: 1},
		})
	case protocol.EndpointNoteCreate.Op():
		var req protocol.NoteRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.Note{
			ID:       protocol.NoteId("note-srv-" + string(req.NoteType)),
			Title:    req.Title,
			NoteType: req.NoteType,
			ParentId: req.ParentId,
			Version:  1,
		})
	case protocol.EndpointNoteGet.Op():
		var req protocol.NoteGetInput
		_ = json.Unmarshal(body, &req)
		preset := "preset:day"
		return encode(protocol.Note{
			ID:       req.ID,
			Title:    "OAuth2 令牌轮换与接口限流设计规范",
			NoteType: protocol.NoteTypeDoc,
			Version:  3,
			Cover:    &protocol.NoteCover{Path: preset, AssetPath: &preset},
		})
	case protocol.EndpointNoteContentGet.Op():
		docPayload, _ := json.Marshal(struct {
			SchemaVersion int                 `json:"schemaVersion"`
			Blocks        []protocol.DocBlock `json:"blocks"`
		}{
			SchemaVersion: 1,
			Blocks: []protocol.DocBlock{
				{ID: "srv_b0", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "OAuth2 令牌轮换与接口限流设计规范"}}},
				{ID: "srv_b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "来自 SQLite 持久化的真实文档正文内容。"}}},
			},
		})
		return encode(protocol.NoteContent{Version: 3, Content: string(docPayload)})
	case protocol.EndpointNoteDocApplyOps.Op():
		var req protocol.NoteDocApplyOpsRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.DocView{
			NoteId: req.ID,
			Title:  "Updated Doc",
			Blocks: []protocol.DocBlock{},
		})
	case protocol.EndpointNoteCoverSet.Op():
		var req protocol.NoteCoverSetRequest
		_ = json.Unmarshal(body, &req)
		if req.Clear != nil && *req.Clear {
			return encode(nil)
		}
		return encode(protocol.NoteCover{Path: "cover", AssetPath: req.AssetPath, Seq: seq})
	case protocol.EndpointNoteHistoryList.Op():
		sum := "SQLite 持久化修订记录"
		return encode([]protocol.NoteHistoryEntry{
			{Frontiers: "fr:002", Author: "human", Origin: "human:edit", Summary: &sum, At: 1700000010000},
			{Frontiers: "fr:001", Author: "agent", Origin: "agent:turn-42", Summary: &sum, At: 1700000005000},
		})
	case protocol.EndpointNoteHistoryPreview.Op():
		var req protocol.NoteHistoryPreviewRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteHistoryPreviewResult{
			NoteId:    req.ID,
			NoteType:  protocol.NoteTypeDoc,
			Frontiers: req.Frontiers,
			Files: []protocol.NoteFileContent{
				{NoteId: req.ID, Path: "structure/doc.json", Mime: "application/json", Encoding: protocol.NoteFileEncodingUtf8, Content: `{"schemaVersion":1,"blocks":[]}`},
			},
		})
	case protocol.EndpointNoteExportHtml.Op():
		var req protocol.NoteExportHtmlRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteExportHtmlResult{
			Path:     "/tmp/" + string(req.ID) + ".html",
			Url:      "/note/" + string(req.ID) + "/export.html",
			Filename: string(req.ID) + ".html",
			Bytes:    2048,
		})
	case protocol.EndpointNotePresenceUpdate.Op():
		return bridge.CallReply{Seq: seq}, nil
	case protocol.EndpointNoteCanvasApplyTemplate.Op():
		var req protocol.NoteCanvasApplyTemplateRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteCanvasApplyTemplateResult{
			NoteId:     req.ID,
			Seq:        seq,
			Template:   req.Template,
			Mode:       protocol.WhiteboardTemplateModeApply,
			FrameIds:   []string{"f1", "f2"},
			CreatedIds: []string{"f1", "f2"},
			MovedIds:   []string{},
		})
	case protocol.EndpointNoteEmbedUnfurl.Op():
		var req protocol.NoteEmbedUnfurlRequest
		_ = json.Unmarshal(body, &req)
		title := "VibeValley Docs"
		desc := "Native AI coding workbench"
		return encode(protocol.EmbedMeta{
			Provider:     protocol.EmbedKindWeb,
			CanonicalUrl: req.Url,
			Title:        &title,
			Description:  &desc,
		})
	case protocol.EndpointAttachmentCreate.Op():
		var req protocol.AttachmentUpload
		_ = json.Unmarshal(body, &req)
		return encode(protocol.Attachment{
			Id:   "att-sha256-test",
			Name: req.Name,
			Type: req.Type,
			Size: int64(len(req.Data)),
		})
	case protocol.NativeEndpointAttachmentFile.Op():
		var req protocol.AttachmentFileInput
		_ = json.Unmarshal(body, &req)
		return encode(protocol.AttachmentFile{
			Path: "/tmp/attachments/" + req.Id,
			Type: "image/png",
			Name: req.Id,
		})
	case protocol.EndpointNoteAssetImport.Op():
		var req protocol.NoteAssetImportRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteAssetImportResult{
			Note:      protocol.Note{ID: req.ID, Title: "Note", NoteType: protocol.NoteTypeDoc, Version: 1},
			AssetPath: "asset/imported-img.png",
			File:      protocol.NoteFileMeta{Path: "asset/imported-img.png", Mime: "image/png", Size: 68},
		})
	case protocol.EndpointNoteFileList.Op():
		var req protocol.NoteFileListRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteFileListResult{
			NoteId: req.ID,
			Seq:    seq,
			Files: []protocol.NoteFileMeta{
				{Path: "structure/doc.json", Mime: "application/json", Size: 512},
				{Path: "structure/notes.md", Mime: "text/markdown", Size: 120},
			},
		})
	case protocol.EndpointNoteFileGet.Op():
		var req protocol.NoteFileGetRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteFileContent{
			NoteId:   req.ID,
			Path:     req.Path,
			Mime:     "application/json",
			Encoding: protocol.NoteFileEncodingUtf8,
			Content:  `{"schemaVersion":1,"blocks":[]}`,
			Size:     31,
		})
	case protocol.EndpointNoteFileWrite.Op():
		var req protocol.NoteFileWriteRequest
		_ = json.Unmarshal(body, &req)
		files := make([]protocol.NoteFileMeta, 0, len(req.Files))
		for _, f := range req.Files {
			files = append(files, protocol.NoteFileMeta{Path: f.Path, Mime: "text/plain", Size: int64(len(f.Content))})
		}
		return encode(protocol.NoteFileWriteResult{NoteId: req.ID, Seq: seq, Files: files})
	case protocol.EndpointNoteFileDelete.Op():
		var req protocol.NoteFileDeleteRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteFileDeleteResult{NoteId: req.ID, Seq: seq, Path: req.Path})
	default:
		return bridge.CallReply{Seq: seq}, nil
	}
}

func (r *recordingNotesTransport) SnapshotBundle() protocol.SliceBundle {
	return protocol.SliceBundle{}
}

func (r *recordingNotesTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (r *recordingNotesTransport) hasOp(op string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.Op == op {
			return true
		}
	}
	return false
}

func (r *recordingNotesTransport) opCount(op string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if c.Op == op {
			n++
		}
	}
	return n
}

func newTestNotesShell(t *testing.T) (*Page, *shell.Shell, *bridge.Bridge) {
	t.Helper()
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	pg := New()
	t.Cleanup(func() { pg.Close() })
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { pg.Render(s) }
	return pg, sh, b
}

func TestNotesWorkbenchCRDTAndSuggestionsAndUndo(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	if err := b.AttachEmbedded(&failingNotesOpTransport{failOps: map[string]error{protocol.EndpointNoteContentGet.Op(): context.Canceled}}); err != nil {
		t.Fatal(err)
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			st.Render(sh)
		})
	}, 1280, 800)
	defer tester.Close()
	tester.Frame()

	st.mu.Lock()
	if peers := st.documentPresencesLocked("note-arch", st.DocBlocks); len(peers) != 0 {
		t.Fatalf("unexpected peers: %v", peers)
	}
	if len(st.Suggestions) != 1 || st.Suggestions[0].Status != "pending" {
		st.mu.Unlock()
		t.Fatalf("expected 1 pending note_suggestion, got %+v", st.Suggestions)
	}
	st.mu.Unlock()

	// Accept note_suggestion via UI button click and verify CRDT doc text updates.
	if err := tester.Click("suggestion-accept-sug-1"); err != nil {
		t.Fatalf("click Accept suggestion: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	b1AfterAccept, _ := st.CRDT.TextGet("b1")
	sugStatus := st.Suggestions[0].Status
	st.mu.Unlock()

	if sugStatus != "accepted" {
		t.Fatalf("expected suggestion status accepted, got %q", sugStatus)
	}
	if !strings.Contains(b1AfterAccept, "社保公积金与补充医保说明") {
		t.Fatalf("expected accepted suggestion text in CRDT block b1, got %q", b1AfterAccept)
	}

	// Undo AI Origin should revert only the agent origin without clobbering human initial text.
	if err := tester.Click("notes-undo-origin"); err != nil {
		t.Fatalf("click Undo AI Origin: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	b0AfterUndo, _ := st.CRDT.TextGet("b0")
	b1AfterUndo, _ := st.CRDT.TextGet("b1")
	undoCount := st.LastUndoCount
	st.mu.Unlock()

	if undoCount == 0 {
		t.Fatalf("expected undoOrigin to revert at least 1 op")
	}
	if !strings.Contains(b0AfterUndo, "研发与人事协同总纲") {
		t.Fatalf("human block b0 should remain intact after agent undo, got %q", b0AfterUndo)
	}
	if strings.Contains(b1AfterUndo, "社保公积金与补充医保说明") {
		t.Fatalf("agent suggestion origin should be reverted from b1, got %q", b1AfterUndo)
	}

	// Toggle Favorites filter & create a new note.
	if err := tester.Click("notes-filter-favorites"); err != nil {
		t.Fatalf("click favorites filter: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if !st.FavoritesOnly {
		st.mu.Unlock()
		t.Fatalf("expected FavoritesOnly=true after click")
	}
	prevCount := len(st.Entries)
	st.mu.Unlock()

	if err := tester.Click("notes-new-note"); err != nil {
		t.Fatalf("click + New Note: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-new-doc"); err != nil {
		t.Fatalf("click + New Doc: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if len(st.Entries) != prevCount+1 {
		st.mu.Unlock()
		t.Fatalf("expected entry count %d, got %d", prevCount+1, len(st.Entries))
	}
	st.mu.Unlock()

	// A server document can preview its own Markdown without entering unrelated sample views.
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-markdown"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, label := range []string{"notes-tab-chart", "notes-tab-motion", "notes-tab-base"} {
		if _, ok := tester.Find(label); ok {
			t.Fatalf("document exposes %s", label)
		}
	}
	if err := tester.Click("notes-tab-editor"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if st.ActiveTab != notesTabEditor {
		t.Fatal("cannot return to document")
	}

}

func TestNotesBaseAllFourViewsAndAcceptanceLock(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)

	st.SelectedNoteID.Set("note-tracker")
	st.mu.Lock()
	st.ActiveTab = notesTabBase
	trackerDoc := st.BaseDocs["note-tracker"]
	st.mu.Unlock()

	// Verify real formula evaluation on Base rows (Done rows double points: 8 * 2 = 16).
	sheet := trackerDoc.Sheets[0]
	evalRow0 := note.EvaluateRowFormulas(sheet.Columns, sheet.Rows[0])
	if got := note.CellAsText(evalRow0.Cells["weighted"]); got != "16" {
		t.Fatalf("expected formula cell weighted=16 for Done row, got %q", got)
	}
	evalRow1 := note.EvaluateRowFormulas(sheet.Columns, sheet.Rows[1])
	if got := note.CellAsText(evalRow1.Cells["weighted"]); got != "5" {
		t.Fatalf("expected formula cell weighted=5 for Doing row, got %q", got)
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			st.Render(sh)
		})
	}, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Cycle all 4 Base views: Table -> Board -> Gallery -> Calendar.
	for _, tc := range []struct {
		btn  string
		kind protocol.BaseViewKind
	}{
		{"base-view-btn-board", protocol.BaseViewKindBoard},
		{"base-view-btn-gallery", protocol.BaseViewKindGallery},
		{"base-view-btn-timeline", protocol.BaseViewKindTimeline},
		{"base-view-btn-table", protocol.BaseViewKindTable},
	} {
		if err := tester.Click(tc.btn); err != nil {
			t.Fatalf("click %s: %v", tc.btn, err)
		}
		tester.Frame()
		st.mu.Lock()
		got := st.BaseViewKind
		st.mu.Unlock()
		if got != tc.kind {
			t.Fatalf("expected BaseViewKind=%q, got %q", tc.kind, got)
		}
	}

	// Switch to Acceptance Base and verify IsAcceptanceTable lock badge & progress.
	st.SelectedNoteID.Set("note-accept")
	st.mu.Lock()
	accDoc := st.BaseDocs["note-accept"]
	st.mu.Unlock()

	if !note.IsAcceptanceTable(accDoc) {
		t.Fatalf("expected note-accept to be recognized as an acceptance table")
	}
	prog := note.AcceptanceProgress(accDoc)
	if prog.Total != 3 || prog.Passed != 1 {
		t.Fatalf("expected acceptance progress 1/3, got %+v", prog)
	}

	tester.Frame()
}

func TestNotesWhiteboardAndCanvasGuidance(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)

	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			st.Render(sh)
		})
	}, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Switch whiteboard tool via floating tool pill.
	if err := tester.Click("wb-tool-sticky"); err != nil {
		t.Fatalf("click wb-tool-sticky: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.WBCtrl.Tool.Kind != wb.ToolSticky {
		st.mu.Unlock()
		t.Fatalf("expected ToolSticky, got %v", st.WBCtrl.Tool)
	}
	st.mu.Unlock()

	// Trigger CanvasGuidance FocusElement + Highlight.
	if err := tester.Click("wb-guidance-focus"); err != nil {
		t.Fatalf("click wb-guidance-focus: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.WBGuidance.FocusElementID == nil || *st.WBGuidance.FocusElementID != "wb-node-crdt" {
		st.mu.Unlock()
		t.Fatalf("expected CanvasGuidance focus on wb-node-crdt, got %+v", st.WBGuidance)
	}
	if len(st.WBGuidance.HighlightIDs) != 2 {
		st.mu.Unlock()
		t.Fatalf("expected 2 highlighted elements, got %d", len(st.WBGuidance.HighlightIDs))
	}
	st.mu.Unlock()

	// Trigger CanvasGuidance Follow Agent.
	if err := tester.Click("wb-guidance-follow"); err != nil {
		t.Fatalf("click wb-guidance-follow: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if !st.WBFollowActive || st.WBGuidance.FollowActorID == nil || *st.WBGuidance.FollowActorID != "agent-codex" {
		st.mu.Unlock()
		t.Fatalf("expected FollowActorID=agent-codex, got active=%v guidance=%+v", st.WBFollowActive, st.WBGuidance)
	}
	st.mu.Unlock()

	// Zoom in and reset via HUD buttons.
	if err := tester.Click("wb-zoom-in"); err != nil {
		t.Fatalf("click wb-zoom-in: %v", err)
	}
	tester.Frame()
	if err := tester.Click("wb-zoom-reset"); err != nil {
		t.Fatalf("click wb-zoom-reset: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.WBCamera.Zoom != 1.0 || st.WBCamera.PanX != 0 || st.WBCamera.PanY != 0 {
		st.mu.Unlock()
		t.Fatalf("expected reset camera (0,0,1.0), got %+v", st.WBCamera)
	}
	st.mu.Unlock()
}

func TestNotesBlockDocUndoRedoAndCancelRevert(t *testing.T) {
	st, s, _ := newTestNotesShell(t)

	orig := []protocol.DocBlock{
		{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Original text"}}},
		{ID: "b2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Second block"}}},
	}
	st.mu.Lock()
	st.DocBlocks = cloneDocBlocksSlice(orig)
	st.lastPersistedBlocks = cloneDocBlocksSlice(orig)
	st.EditingBlockID = "b1"
	st.mu.Unlock()

	// 1. Draft edit followed by cancelInlineBlockEdit must bump LocalRev and genuinely revert DocBlocks.
	seqBefore := st.docSave.LocalRev
	st.updateLocalBlockDraftAndScheduleSave(s, "note-1", "b1", "Unsaved draft mutation")
	st.mu.Lock()
	if got := docBlockPlainText(st.DocBlocks[0]); got != "Unsaved draft mutation" {
		st.mu.Unlock()
		t.Fatalf("expected working draft text, got %q", got)
	}
	seqAfterDraft := st.docSave.LocalRev
	st.mu.Unlock()
	if seqAfterDraft <= seqBefore {
		t.Fatalf("expected LocalRev to increment on draft edit")
	}

	st.cancelInlineBlockEdit(s, "note-1")
	st.mu.Lock()
	reverted := docBlockPlainText(st.DocBlocks[0])
	seqAfterCancel := st.docSave.LocalRev
	editing := st.EditingBlockID
	dirty := st.docSave.Dirty()
	st.mu.Unlock()
	if reverted != "Original text" {
		t.Fatalf("expected cancelInlineBlockEdit to revert to %q, got %q", "Original text", reverted)
	}
	if seqAfterCancel <= seqAfterDraft {
		t.Fatalf("expected cancelInlineBlockEdit to bump saveSeq to cancel pending autosave")
	}
	if editing != "" || dirty {
		t.Fatalf("expected EditingBlockID=\"\" and editDirty=false after cancel, got editing=%q dirty=%v", editing, dirty)
	}

	// 2. Committed block mutation pushes undo stack; Undo restores original; Redo restores mutated.
	mutated := cloneDocBlocksSlice(orig)
	mutated[0].Kind.Prose.Text = "Committed edit"
	st.commitDocBlocksMutationRPC(s, "note-1", orig, mutated, "edit b1", false)

	if !st.undoDocBlocks(s, "note-1") {
		t.Fatal("expected undoDocBlocks to return true")
	}
	st.mu.Lock()
	afterUndo := docBlockPlainText(st.DocBlocks[0])
	st.mu.Unlock()
	if afterUndo != "Original text" {
		t.Fatalf("expected %q after undo, got %q", "Original text", afterUndo)
	}

	if !st.redoDocBlocks(s, "note-1") {
		t.Fatal("expected redoDocBlocks to return true")
	}
	st.mu.Lock()
	afterRedo := docBlockPlainText(st.DocBlocks[0])
	st.mu.Unlock()
	if afterRedo != "Committed edit" {
		t.Fatalf("expected %q after redo, got %q", "Committed edit", afterRedo)
	}
}

func TestNotesPageCloseAndExportedHelpers(t *testing.T) {
	pg, sh, _ := newTestNotesShell(t)

	revBefore := sh.Rev.Get()
	chromeBefore := sh.ChromeRev.Get()
	pg.BumpDoc(sh)
	if sh.Rev.Get() != revBefore || sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected BumpDoc not to bump Shell.Rev/ChromeRev")
	}

	pg.OpenFilesDrawer([]protocol.NoteFileMeta{{Path: "structure/spec.md", Mime: "text/markdown", Size: 42}}, "structure/spec.md", "unsaved")
	cnt, sel, opErr, draft := pg.FilesDrawerSnapshot()
	if cnt != 1 || sel != "structure/spec.md" || opErr != "" || draft != "unsaved" {
		t.Fatalf("unexpected FilesDrawerSnapshot: cnt=%d sel=%q err=%q draft=%q", cnt, sel, opErr, draft)
	}

	pg.Close()
	if pg.CoverSurface != nil {
		t.Fatalf("expected CoverSurface released and nil after Close")
	}
}

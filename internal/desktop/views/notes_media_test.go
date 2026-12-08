package views

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	wb "vibevalley.dev/vibevalley/kit/whiteboard"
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

func newTestNotesShell(t *testing.T) (*Workbench, *shell.Shell, *bridge.Bridge) {
	t.Helper()
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	w := &Workbench{
		BoardFilter:      myui.NewSignal(""),
		ChannelDraft:     myui.NewSignal(""),
		LocalMessages:    make(map[string][]LocalChatMessage),
		InboxArchived:    make(map[string]bool),
		RemoteURLInput:   myui.NewSignal(""),
		RemoteTokenInput: myui.NewSignal(""),
	}
	return w, sh, b
}

func TestNotesWorkbenchCRDTAndSuggestionsAndUndo(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1280, 800)
	tester.Frame()

	// Verify live CRDT peer cursors are initialized and initial suggestion is pending.
	st.mu.Lock()
	if len(st.Peers) < 2 {
		st.mu.Unlock()
		t.Fatalf("expected live CRDT peers, got %d", len(st.Peers))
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

	// Switch through Markdown, Chart, and Dolly preview tabs and render each cleanly.
	for _, tc := range []struct {
		label string
		want  notesTab
	}{
		{"notes-tab-markdown", notesTabMarkdown},
		{"notes-tab-chart", notesTabChart},
		{"notes-tab-dolly", notesTabDolly},
	} {
		if err := tester.Click(tc.label); err != nil {
			t.Fatalf("click %s: %v", tc.label, err)
		}
		tester.Frame()
		st.mu.Lock()
		got := st.ActiveTab
		st.mu.Unlock()
		if got != tc.want {
			t.Fatalf("expected active tab %q, got %q", tc.want, got)
		}
	}

	// Step Dolly stage time.
	if err := tester.Click("notes-dolly-step"); err != nil {
		t.Fatalf("click dolly step: %v", err)
	}
	tester.Frame()
}

func TestNotesBaseAllFourViewsAndAcceptanceLock(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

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
			renderNotesView(w, sh)
		})
	}, 1280, 800)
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
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1280, 800)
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

func TestNotesAll18ServerRPCsWired(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st := notesStateFor(w)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// 1. note.create (+ 新建 menu -> Doc / Sub-page)
	if err := tester.Click("notes-new-note"); err != nil {
		t.Fatalf("click notes-new-note: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-new-subpage"); err != nil {
		t.Fatalf("click notes-new-subpage: %v", err)
	}
	tester.Frame()

	// 2 & 3. note.get + note.content.get (select tree item note-oauth)
	if err := tester.Click("note-tree-note-oauth"); err != nil {
		t.Fatalf("click note-tree-note-oauth: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.ActiveVersion != 3 || !st.LoadedCustomDoc || len(st.DocBlocks) != 2 {
		st.mu.Unlock()
		t.Fatalf("expected server-loaded doc version=3 blocks=2, got ver=%d custom=%v blocks=%d", st.ActiveVersion, st.LoadedCustomDoc, len(st.DocBlocks))
	}
	st.mu.Unlock()

	// 4. note.doc.applyOps (inline edit block + slash insert H2/Todo/Callout/Quote/Code/Toggle/BaseEmbed + delete)
	if err := tester.Click("notes-block-srv_b1"); err != nil {
		t.Fatalf("click notes-block-srv_b1: %v", err)
	}
	tester.Frame()
	st.EditDraft.Set("更新后的持久化正文内容")
	if err := tester.Click("notes-block-save"); err != nil {
		t.Fatalf("click notes-block-save: %v", err)
	}
	tester.Frame()

	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-slash"); err != nil {
		t.Fatalf("click notes-menu-slash: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-slash-h2"); err != nil {
		t.Fatalf("click notes-slash-h2: %v", err)
	}
	tester.Frame()

	// 5. note.cover.set (click cover banner -> preset:evening -> preset:paper)
	if err := tester.Click("notes-doc-cover"); err != nil {
		t.Fatalf("click notes-doc-cover: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-cover-preset-evening"); err != nil {
		t.Fatalf("click notes-cover-preset-evening: %v", err)
	}
	tester.Frame()

	// 6 & 7. note.history.list & note.history.preview (click 第 N 稿 -> click revision item)
	if err := tester.Click("notes-history-trigger"); err != nil {
		t.Fatalf("click notes-history-trigger: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-history-item-0"); err != nil {
		t.Fatalf("click notes-history-item-0: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-history-close"); err != nil {
		t.Fatalf("click notes-history-close: %v", err)
	}
	tester.Frame()

	// 8. note.export.html (more menu -> export HTML)
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu for export: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-export-html"); err != nil {
		t.Fatalf("click notes-menu-export-html: %v", err)
	}
	tester.Frame()

	// 9. note.embed.unfurl (more menu -> unfurl URL)
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu for unfurl: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-unfurl"); err != nil {
		t.Fatalf("click notes-menu-unfurl: %v", err)
	}
	tester.Frame()
	st.UnfurlURL.Set("https://vibevalley.dev/docs/notes")
	if err := tester.Click("notes-unfurl-submit"); err != nil {
		t.Fatalf("click notes-unfurl-submit: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-unfurl-close"); err != nil {
		t.Fatalf("click notes-unfurl-close: %v", err)
	}
	tester.Frame()

	// 10, 11, 12. attachment.create + attachment.file + note.asset.import
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu for asset: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-asset"); err != nil {
		t.Fatalf("click notes-menu-asset: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-asset-import-submit"); err != nil {
		t.Fatalf("click notes-asset-import-submit: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-asset-close"); err != nil {
		t.Fatalf("click notes-asset-close: %v", err)
	}
	tester.Frame()

	// 13, 14, 15, 16. note.file.list + note.file.get + note.file.write + note.file.delete
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu for files: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-files"); err != nil {
		t.Fatalf("click notes-menu-files: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-file-row-0"); err != nil {
		t.Fatalf("click notes-file-row-0: %v", err)
	}
	tester.Frame()
	st.FileEditorDraft.Set(`{"schemaVersion":1,"blocks":[]}`)
	if err := tester.Click("notes-file-save"); err != nil {
		t.Fatalf("click notes-file-save: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-file-delete-0"); err != nil {
		t.Fatalf("click notes-file-delete-0: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-file-delete-confirm-0"); err != nil {
		t.Fatalf("click notes-file-delete-confirm-0: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-files-close"); err != nil {
		t.Fatalf("click notes-files-close: %v", err)
	}
	tester.Frame()

	// 17. note.canvas.applyTemplate (switch to canvas -> open templates -> apply architecture)
	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()
	st.bump(sh)
	tester.Frame()
	if err := tester.Click("wb-template-menu"); err != nil {
		t.Fatalf("click wb-template-menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("wb-template-architecture"); err != nil {
		t.Fatalf("click wb-template-architecture: %v", err)
	}
	tester.Frame()

	// 18. Verify ALL 18/18 required server RPCs were invoked with real protocol ops!
	required18 := []string{
		protocol.EndpointNoteCreate.Op(),
		protocol.EndpointNoteGet.Op(),
		protocol.EndpointNoteContentGet.Op(),
		protocol.EndpointNoteDocApplyOps.Op(),
		protocol.EndpointNoteCoverSet.Op(),
		protocol.EndpointNoteHistoryList.Op(),
		protocol.EndpointNoteHistoryPreview.Op(),
		protocol.EndpointNoteExportHtml.Op(),
		protocol.EndpointNotePresenceUpdate.Op(),
		protocol.EndpointNoteCanvasApplyTemplate.Op(),
		protocol.EndpointNoteEmbedUnfurl.Op(),
		protocol.EndpointNoteAssetImport.Op(),
		protocol.EndpointAttachmentCreate.Op(),
		protocol.NativeEndpointAttachmentFile.Op(),
		protocol.EndpointNoteFileList.Op(),
		protocol.EndpointNoteFileGet.Op(),
		protocol.EndpointNoteFileWrite.Op(),
		protocol.EndpointNoteFileDelete.Op(),
	}
	for _, op := range required18 {
		if !tr.hasOp(op) {
			t.Errorf("expected RPC %q to be invoked via notes UI, but it was not called", op)
		}
	}
}

func TestNotesBaseInteractiveCellEditAddRowAddCol(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st := notesStateFor(w)
	st.SelectedNoteID.Set("note-tracker")
	st.mu.Lock()
	st.ActiveTab = notesTabBase
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// Add Row -> persists via note.file.write
	if err := tester.Click("base-add-row"); err != nil {
		t.Fatalf("click base-add-row: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if got := len(st.BaseDocs["note-tracker"].Sheets[0].Rows); got != 5 {
		st.mu.Unlock()
		t.Fatalf("expected 5 base rows after add-row, got %d", got)
	}
	st.mu.Unlock()

	// Add Column -> persists via note.file.write
	if err := tester.Click("base-add-col-toggle"); err != nil {
		t.Fatalf("click base-add-col-toggle: %v", err)
	}
	tester.Frame()
	st.BaseNewColName.Set("负责人")
	if err := tester.Click("base-add-col-confirm"); err != nil {
		t.Fatalf("click base-add-col-confirm: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if got := len(st.BaseDocs["note-tracker"].Sheets[0].Columns); got != 6 {
		st.mu.Unlock()
		t.Fatalf("expected 6 base columns after add-column, got %d", got)
	}
	st.mu.Unlock()

	// Inline Select cell toggle: r2 status Doing -> Done doubles weighted points (5 * 2 = 10)
	if err := tester.Click("base-cell-r2-status"); err != nil {
		t.Fatalf("click base-cell-r2-status: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	sheet := st.BaseDocs["note-tracker"].Sheets[0]
	evalR2 := note.EvaluateRowFormulas(sheet.Columns, sheet.Rows[1])
	st.mu.Unlock()
	if got := note.CellAsText(evalR2.Cells["status"]); got != "Done" {
		t.Fatalf("expected r2 status=Done after click, got %q", got)
	}
	if got := note.CellAsText(evalR2.Cells["weighted"]); got != "10" {
		t.Fatalf("expected r2 formula weighted=10 after status=Done, got %q", got)
	}

	// Inline Text cell edit on r1 title
	if err := tester.Click("base-cell-r1-title"); err != nil {
		t.Fatalf("click base-cell-r1-title: %v", err)
	}
	tester.Frame()
	st.BaseEditDraft.Set("网关 OAuth2 令牌轮换（已验收）")
	if err := tester.Click("base-cell-save"); err != nil {
		t.Fatalf("click base-cell-save: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	gotTitle := note.CellAsText(st.BaseDocs["note-tracker"].Sheets[0].Rows[0].Cells["title"])
	st.mu.Unlock()
	if gotTitle != "网关 OAuth2 令牌轮换（已验收）" {
		t.Fatalf("expected updated title, got %q", gotTitle)
	}
	if tr.opCount(protocol.EndpointNoteFileWrite.Op()) < 4 {
		t.Fatalf("expected >=4 note.file.write calls from base mutations, got %d", tr.opCount(protocol.EndpointNoteFileWrite.Op()))
	}
}

func TestNotesWhiteboardInteractiveShapesConnectMoveTemplatesUndoRedo(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st := notesStateFor(w)
	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	st.mu.Lock()
	initialCount := len(st.WBCtrl.Doc.Elements)
	st.mu.Unlock()

	// Add shape & sticky & connect & move
	if err := tester.Click("wb-add-shape"); err != nil {
		t.Fatalf("click wb-add-shape: %v", err)
	}
	tester.Frame()
	if err := tester.Click("wb-add-sticky"); err != nil {
		t.Fatalf("click wb-add-sticky: %v", err)
	}
	tester.Frame()
	if err := tester.Click("wb-connect-nodes"); err != nil {
		t.Fatalf("click wb-connect-nodes: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	countAfterConnect := len(st.WBCtrl.Doc.Elements)
	hasArrow := false
	for _, el := range st.WBCtrl.Doc.Elements {
		if el.IsArrow() {
			hasArrow = true
			break
		}
	}
	st.mu.Unlock()
	if countAfterConnect != initialCount+3 || !hasArrow {
		t.Fatalf("expected %d elements with bound arrow after add+sticky+connect, got count=%d hasArrow=%v", initialCount+3, countAfterConnect, hasArrow)
	}

	// Undo removes the arrow, Redo restores it
	if err := tester.Click("wb-undo"); err != nil {
		t.Fatalf("click wb-undo: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	countAfterUndo := len(st.WBCtrl.Doc.Elements)
	st.mu.Unlock()
	if countAfterUndo != initialCount+2 {
		t.Fatalf("expected %d elements after undo, got %d", initialCount+2, countAfterUndo)
	}

	if err := tester.Click("wb-redo"); err != nil {
		t.Fatalf("click wb-redo: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	countAfterRedo := len(st.WBCtrl.Doc.Elements)
	st.mu.Unlock()
	if countAfterRedo != initialCount+3 {
		t.Fatalf("expected %d elements after redo, got %d", initialCount+3, countAfterRedo)
	}

	// Move selected node
	if err := tester.Click("wb-move-selected"); err != nil {
		t.Fatalf("click wb-move-selected: %v", err)
	}
	tester.Frame()

	// Apply template via note.canvas.applyTemplate
	if err := tester.Click("wb-template-menu"); err != nil {
		t.Fatalf("click wb-template-menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("wb-template-retro"); err != nil {
		t.Fatalf("click wb-template-retro: %v", err)
	}
	tester.Frame()
	if !tr.hasOp(protocol.EndpointNoteCanvasApplyTemplate.Op()) {
		t.Fatalf("expected note.canvas.applyTemplate RPC to be called")
	}
}

func TestMediaLibraryViewsFiltersAnd11StatusBadges(t *testing.T) {
	w, sh, b := newTestNotesShell(t)

	wavFmt := protocol.MediaAudioFormatWav
	jobs := []protocol.MediaJob{
		protocol.NewMediaJobImage(protocol.MediaImageJob{
			Kind:       protocol.MediaImageJobKindImage,
			Id:         "job-img-1",
			Prompt:     "Pixel art Jiangnan village at dusk",
			Model:      "gpt-image-1",
			Connection: "openai",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
			Phase:      protocol.MediaPhaseReady,
			PhaseText:  "Completed",
		}),
		protocol.NewMediaJobAudio(protocol.MediaAudioJob{
			Kind:       protocol.MediaAudioJobKindTranscription,
			Id:         "job-aud-1",
			Prompt:     "Meeting transcript",
			Model:      "whisper-v3",
			Connection: "openai",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
			Phase:      protocol.MediaPhaseGenerating,
			PhaseText:  "Transcribing audio",
			Format:     &wavFmt,
		}),
		protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{
			Kind:       protocol.MediaSpeechJobKindSpeech,
			Id:         "job-spc-1",
			Prompt:     "Daily standup narration",
			Model:      "tts-1-hd",
			Connection: "openai",
			Voice:      "alloy",
			Format:     protocol.MediaAudioFormatMp3,
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
			Phase:      protocol.MediaPhaseDownloadFailed,
			Problem:    "HTTP 503 upstream timeout",
		}),
		protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
			Kind:       protocol.MediaUnderstandingJobKindUnderstanding,
			Id:         "job-und-1",
			Prompt:     "Summarize architecture diagram",
			Model:      "gemini-2.5-pro",
			Connection: "gemini",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
			Phase:      protocol.MediaUnderstandingPhaseUploading,
			Cleanup:    protocol.MediaCleanupPending,
		}),
	}

	b.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{
		Ops: protocol.OpsSlice{
			Media: &jobs,
			MediaSummary: protocol.MediaSummary{
				ActiveCount: 2,
				ActiveIds:   []string{"job-aud-1", "job-und-1"},
			},
		},
	})

	st := mediaStateFor(w)
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderMediaView(w, sh)
		})
	}, 1280, 800)
	tester.Frame()

	// Select a card and verify inspector follows selection.
	if err := tester.Click("media-card-job-spc-1"); err != nil {
		t.Fatalf("click media card job-spc-1: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.SelectedJobID != "job-spc-1" {
		st.mu.Unlock()
		t.Fatalf("expected SelectedJobID=job-spc-1, got %q", st.SelectedJobID)
	}
	st.mu.Unlock()

	// Toggle List and back to Grid.
	if err := tester.Click("media-mode-list"); err != nil {
		t.Fatalf("click media-mode-list: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.Mode != mediaViewList {
		st.mu.Unlock()
		t.Fatalf("expected mediaViewList, got %q", st.Mode)
	}
	st.mu.Unlock()

	if err := tester.Click("media-mode-grid"); err != nil {
		t.Fatalf("click media-mode-grid: %v", err)
	}
	tester.Frame()

	// Exercise every category filter tab.
	for _, f := range []struct {
		btn  string
		want mediaFilterKind
	}{
		{"media-filter-image", mediaFilterImage},
		{"media-filter-audio", mediaFilterAudio},
		{"media-filter-speech", mediaFilterSpeech},
		{"media-filter-understanding", mediaFilterUnderstanding},
		{"media-filter-all", mediaFilterAll},
	} {
		if err := tester.Click(f.btn); err != nil {
			t.Fatalf("click %s: %v", f.btn, err)
		}
		tester.Frame()
		st.mu.Lock()
		got := st.Filter
		st.mu.Unlock()
		if got != f.want {
			t.Fatalf("expected filter %q, got %q", f.want, got)
		}
	}

	// Verify all 11 media job states map cleanly to badges & tones.
	all11States := []struct {
		phase string
		label string
		tone  components.TagTone
	}{
		{string(protocol.MediaUnderstandingPhaseAuthorized), "Authorized", components.TagToneInfo},
		{string(protocol.MediaPhaseQueued), "Queued", components.TagToneNeutral},
		{string(protocol.MediaUnderstandingPhaseUploading), "Uploading", components.TagToneInfo},
		{string(protocol.MediaPhaseGenerating), "Generating", components.TagToneWait},
		{string(protocol.MediaPhaseDownloading), "Downloading", components.TagToneInfo},
		{string(protocol.MediaPhaseReady), "Ready", components.TagToneOk},
		{string(protocol.MediaUnderstandingPhaseIncomplete), "Incomplete", components.TagToneWait},
		{string(protocol.MediaPhaseFailed), "Failed", components.TagToneBad},
		{string(protocol.MediaPhaseDownloadFailed), "Download Failed", components.TagToneBad},
		{string(protocol.MediaPhaseCanceled), "Canceled", components.TagToneNeutral},
		{string(protocol.MediaPhaseUnknown), "Unknown", components.TagToneWait},
	}
	for _, tc := range all11States {
		gotLabel, gotTone := mediaStatusBadge(tc.phase)
		if gotLabel != tc.label || gotTone != tc.tone {
			t.Fatalf("mediaStatusBadge(%q) = (%q, %q), want (%q, %q)", tc.phase, gotLabel, gotTone, tc.label, tc.tone)
		}
	}
}

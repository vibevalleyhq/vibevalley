package notes

import (
	"os"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
)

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

func TestNotesAll18ServerRPCsWired(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 900)
	defer tester.Close()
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

	// 4. note.doc.applyOps (inline edit block + slash insert H2)
	if err := tester.Click("block-read-srv_b1"); err != nil {
		t.Fatalf("click block-read-srv_b1: %v", err)
	}
	tester.Frame()
	st.EditDraft.Set("更新后的持久化正文内容")
	tester.Key(0, myui.KeyEscape)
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

	// 5. note.cover.set (click cover banner -> preset:evening)
	if err := tester.Click("notes-doc-cover"); err != nil {
		t.Fatalf("click notes-doc-cover: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-cover-preset-evening"); err != nil {
		t.Fatalf("click notes-cover-preset-evening: %v", err)
	}
	tester.Frame()

	// 6 & 7. note.history.list & note.history.preview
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

	// 8. note.export.html
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu for export: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-export-html"); err != nil {
		t.Fatalf("click notes-menu-export-html: %v", err)
	}
	tester.Frame()

	// 9. note.embed.unfurl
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
	imagePath := filepath.Join(t.TempDir(), "attachment.png")
	if err := os.WriteFile(imagePath, tiny1x1PNG, 0600); err != nil {
		t.Fatal(err)
	}
	st.AssetPathInput.Set(imagePath)
	beforeImport := tr.opCount(protocol.EndpointNoteDocApplyOps.Op())
	if err := tester.Click("notes-asset-import-submit"); err != nil {
		t.Fatalf("click notes-asset-import-submit: %v", err)
	}
	tester.Frame()
	if _, open := tester.Find("notes-asset-panel"); open || st.AssetPathInput.Peek() != "" {
		t.Fatal("import retained the file draft")
	}
	if tr.opCount(protocol.EndpointNoteDocApplyOps.Op()) != beforeImport+1 {
		t.Fatal("import must also persist a single document block")
	}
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

	// 17. note.canvas.applyTemplate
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
	st, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st.SelectedNoteID.Set("note-tracker")
	st.mu.Lock()
	st.ActiveTab = notesTabBase
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 900)
	defer tester.Close()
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
	tester.Frame()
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

	// Explicit Select choice: r2 status Doing -> Done doubles weighted points (5 * 2 = 10)
	if err := tester.Click("base-cell-r2-status"); err != nil {
		t.Fatalf("click base-cell-r2-status: %v", err)
	}
	tester.Frame()
	if got := note.CellAsText(st.BaseDocs["note-tracker"].Sheets[0].Rows[1].Cells["status"]); got != "Doing" {
		t.Fatal("opening the menu changed status")
	}
	if err := tester.Click("base-choice-Done"); err != nil {
		t.Fatal(err)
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

	// Switching cells must commit once, then Escape must discard only the new draft.
	if err := tester.Click("base-cell-r2-title"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	st.BaseEditDraft.Set("saved on blur")
	writes := tr.opCount(protocol.EndpointNoteFileWrite.Op())
	if err := tester.Click("base-cell-r1-title"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if tr.opCount(protocol.EndpointNoteFileWrite.Op()) != writes+1 || st.BaseEditRowID != "r1" {
		t.Fatal("cell switch did not save once and transfer focus")
	}
	st.BaseEditDraft.Set("discard this")
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if tr.opCount(protocol.EndpointNoteFileWrite.Op()) != writes+1 || st.BaseEditRowID != "" {
		t.Fatal("Escape did not discard the draft")
	}

	// Inline Text cell edit on r1 title
	if err := tester.Click("base-cell-r1-title"); err != nil {
		t.Fatalf("click base-cell-r1-title: %v", err)
	}
	tester.Frame()
	st.BaseEditDraft.Set("网关 OAuth2 令牌轮换（已验收）")
	if _, ok := tester.Find("base-cell-save"); ok {
		t.Fatal("editing should not reserve space for a confirm icon")
	}
	tester.Key(0, myui.KeyEnter)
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
	st, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 900)
	defer tester.Close()
	tester.Frame()

	st.mu.Lock()
	initialCount := len(st.WBCtrl.Doc.Elements)
	st.mu.Unlock()

	defer tester.Close()
	viewport := noteBounds(t, tester, "whiteboard-host")
	point := func(x, y float32) myui.Point { return myui.Point{X: viewport.X + x, Y: viewport.Y + y} }
	// Selecting a tool alone must not touch content.
	if err := tester.Click("wb-add-shape"); err != nil {
		t.Fatalf("click wb-add-shape: %v", err)
	}
	tester.Frame()
	if len(st.WBCtrl.Doc.Elements) != initialCount {
		t.Fatal("selecting a tool inserted a shape")
	}
	tester.ClickAt(point(240, 300))
	tester.Frame()
	if err := tester.Click("wb-add-sticky"); err != nil {
		t.Fatalf("click wb-add-sticky: %v", err)
	}
	tester.Frame()
	tester.ClickAt(point(620, 300))
	tester.Frame()
	if err := tester.Click("wb-save"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("wb-connect-nodes"); err != nil {
		t.Fatalf("click wb-connect-nodes: %v", err)
	}
	tester.Frame()
	tester.Drag(point(310, 300), point(530, 300))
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

	beforeHand, _ := wb.EncodeBoardJSON(&st.WBCtrl.Doc)
	if err := tester.Click("wb-move-selected"); err != nil {
		t.Fatalf("click wb-move-selected: %v", err)
	}
	tester.Frame()

	if after, _ := wb.EncodeBoardJSON(&st.WBCtrl.Doc); after != beforeHand {
		t.Fatal("hand tool moved content")
	}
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

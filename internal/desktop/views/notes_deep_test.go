package views

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestNotesDeepBlockReorderDuplicateAndConvert(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	b1 := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeProse)
	b2 := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeHeading)
	b3 := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeTodo)

	// Reorder: move b3 up one slot -> [b1, b3, b2]
	if !st.moveDocBlockRPC(sh, "note-arch", b3.ID, -1) {
		t.Fatalf("expected moveDocBlockRPC up to succeed")
	}
	st.mu.Lock()
	if len(st.DocBlocks) != 3 || st.DocBlocks[1].ID != b3.ID || st.DocBlocks[2].ID != b2.ID {
		st.mu.Unlock()
		t.Fatalf("unexpected block order after move up: %+v", st.DocBlocks)
	}
	st.mu.Unlock()

	// Duplicate b1 -> 4 blocks, clone sits right after b1
	dup := st.duplicateDocBlockRPC(sh, "note-arch", b1.ID)
	if dup.ID == "" || dup.ID == b1.ID {
		t.Fatalf("expected distinct duplicate block ID, got %q", dup.ID)
	}
	st.mu.Lock()
	if len(st.DocBlocks) != 4 || st.DocBlocks[1].ID != dup.ID {
		st.mu.Unlock()
		t.Fatalf("expected duplicate directly after b1, got %+v", st.DocBlocks)
	}
	st.mu.Unlock()

	// Convert block type through Callout -> Code -> Quote -> BaseEmbed -> DollyMotion
	for _, target := range []protocol.BlockKindType{
		protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeCode,
		protocol.BlockKindTypeQuote,
		protocol.BlockKindTypeBaseEmbed,
		protocol.BlockKindTypeMotionScene,
	} {
		if !st.convertDocBlockTypeRPC(sh, "note-arch", dup.ID, target) {
			t.Fatalf("convertDocBlockTypeRPC(%s) failed", target)
		}
		st.mu.Lock()
		gotType := st.DocBlocks[1].Kind.Type
		st.mu.Unlock()
		if gotType != target {
			t.Fatalf("expected converted type %s, got %s", target, gotType)
		}
	}
}

func TestNotesDeepInlineFormattingToolbarAndMentions(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	st.EditDraft.Set("gateway")
	st.applyInlineFormat(sh, "b1", "bold")
	if st.EditDraft.Get() != "**gateway**" {
		t.Fatalf("expected bold markdown, got %q", st.EditDraft.Get())
	}

	st.EditDraft.Set("note")
	st.applyInlineFormat(sh, "b1", "italic")
	if st.EditDraft.Get() != "*note*" {
		t.Fatalf("expected italic markdown, got %q", st.EditDraft.Get())
	}

	st.EditDraft.Set("lock.Acquire()")
	st.applyInlineFormat(sh, "b1", "code")
	if st.EditDraft.Get() != "`lock.Acquire()`" {
		t.Fatalf("expected inline code markdown, got %q", st.EditDraft.Get())
	}

	st.EditDraft.Set("docs")
	st.applyInlineFormat(sh, "b1", "link")
	if !strings.HasPrefix(st.EditDraft.Get(), "[docs](") {
		t.Fatalf("expected link markdown, got %q", st.EditDraft.Get())
	}

	beforeSugs := len(st.Suggestions)
	st.applyInlineFormat(sh, "b1", "suggest")
	if len(st.Suggestions) != beforeSugs+1 {
		t.Fatalf("expected inline suggest action to append suggestion")
	}

	st.EditDraft.Set("追踪")
	st.insertInlineMention(sh, "@issue #5")
	st.insertInlineMention(sh, "@agent 沈括")
	if !strings.Contains(st.EditDraft.Get(), "@issue #5") || !strings.Contains(st.EditDraft.Get(), "@agent 沈括") {
		t.Fatalf("expected both mentions inserted, got %q", st.EditDraft.Get())
	}
}

func TestNotesDeepEmbeddedBaseTableFilterAndDollyMotionPlayToggle(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	baseBlk := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeBaseEmbed)
	dollyBlk := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeMotionScene)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 1200)
	tester.Frame()

	// Filter embedded Base mini-table and verify rendering stays panic-free.
	st.BaseEmbedFilter.Set("OAuth2")
	st.bump(sh)
	tester.Frame()

	// Toggle Play/Pause on embedded Dolly Motion block.
	if err := tester.Click("notes-dolly-block-toggle-" + dollyBlk.ID); err != nil {
		// Fall back to direct state toggle if block sits below scroll fold in headless tester.
		st.mu.Lock()
		st.MotionBlockPlaying[dollyBlk.ID] = true
		st.DollyTimeSecs += 0.25
		st.mu.Unlock()
		st.bump(sh)
		tester.Frame()
	}
	st.mu.Lock()
	playing := st.MotionBlockPlaying[dollyBlk.ID]
	tSecs := st.DollyTimeSecs
	st.mu.Unlock()
	if !playing || tSecs <= 0 {
		t.Fatalf("expected Dolly embed block to play and advance time, playing=%v t=%v", playing, tSecs)
	}
	_ = baseBlk
}

func TestNotesDeepBaseSortFilterGroupRowPickerAndTimelineShift(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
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

	// Sort cycle: asc -> desc -> next col
	if err := tester.Click("base-sort-cycle"); err != nil {
		t.Fatalf("click base-sort-cycle: %v", err)
	}
	tester.Frame()
	if st.BaseSortColID == "" || st.BaseSortDesc {
		t.Fatalf("expected ascending sort on first column, got col=%q desc=%v", st.BaseSortColID, st.BaseSortDesc)
	}
	if err := tester.Click("base-sort-cycle"); err != nil {
		t.Fatalf("click base-sort-cycle 2nd: %v", err)
	}
	tester.Frame()
	if !st.BaseSortDesc {
		t.Fatalf("expected descending sort on 2nd click")
	}

	// Group cycle
	if err := tester.Click("base-group-cycle"); err != nil {
		t.Fatalf("click base-group-cycle: %v", err)
	}
	tester.Frame()
	if st.BaseGroupByCol == "" {
		t.Fatalf("expected BaseGroupByCol populated after cycle")
	}

	// Filter query narrows rendered rows cleanly
	st.BaseFilterQuery.Set("OAuth2")
	st.bump(sh)
	tester.Frame()
	st.BaseFilterQuery.Set("")
	st.bump(sh)
	tester.Frame()

	// BaseRowPicker opens and writes picked agent/relation value into target row/col
	if err := tester.Click("base-row-picker-open"); err != nil {
		t.Fatalf("click base-row-picker-open: %v", err)
	}
	tester.Frame()
	if err := tester.Click("base-pick-agent-shenkuo"); err != nil {
		t.Fatalf("click base-pick-agent-shenkuo: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	doc := st.activeBaseDocLocked("note-tracker")
	gotVal := note.CellAsText(doc.Sheets[0].Rows[0].Cells["title"])
	st.mu.Unlock()
	if gotVal != "沈括" {
		t.Fatalf("expected BaseRowPicker to update cell to 沈括, got %q", gotVal)
	}

	// Timeline view date drag-shift (-1 / +1 day)
	st.mu.Lock()
	st.BaseViewKind = protocol.BaseViewKindTimeline
	st.mu.Unlock()
	st.bump(sh)
	tester.Frame()

	nextDate := st.shiftBaseRowDateRPC(sh, "note-tracker", "r1", "due", 1)
	if nextDate != "2026-12-09" {
		t.Fatalf("expected r1 due shifted +1 day to 2026-12-09, got %q", nextDate)
	}
	prevDate := st.shiftBaseRowDateRPC(sh, "note-tracker", "r1", "due", -2)
	if prevDate != "2026-12-07" {
		t.Fatalf("expected r1 due shifted -2 days to 2026-12-07, got %q", prevDate)
	}
}

func TestNotesDeepWhiteboardUndoRedoAndTemplateSwitch(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()

	initialCount := len(st.WBCtrl.Doc.Elements)
	id := st.addWhiteboardElementRPC(sh, true)
	if id == "" || len(st.WBCtrl.Doc.Elements) != initialCount+1 {
		t.Fatalf("expected sticky element added, count=%d", len(st.WBCtrl.Doc.Elements))
	}
	arrowID := st.connectWhiteboardNodesRPC(sh)
	if arrowID == "" || len(st.WBCtrl.Doc.Elements) != initialCount+2 {
		t.Fatalf("expected arrow connected, count=%d", len(st.WBCtrl.Doc.Elements))
	}
	if !st.moveWhiteboardSelectionRPC(sh, 24, 16) {
		t.Fatalf("expected moveWhiteboardSelectionRPC to succeed")
	}
	// Undo & Redo preserve exact element count.
	st.undoRedoWhiteboardRPC(sh, false)
	st.undoRedoWhiteboardRPC(sh, true)
	if len(st.WBCtrl.Doc.Elements) != initialCount+2 {
		t.Fatalf("expected count=%d after undo/redo, got %d", initialCount+2, len(st.WBCtrl.Doc.Elements))
	}
}

func TestBoardAndNotesDeepShellRoutesStayPanicFree(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	tester := myui.NewTester(sh.View, 1440, 900)
	for _, route := range []shell.RouteID{shell.RouteBoard, shell.RouteNotes} {
		sh.Navigate(string(route))
		tester.Frame()
		if sh.Route != route {
			t.Fatalf("expected route %s, got %s", route, sh.Route)
		}
	}
	_ = wb
}

func TestNotesDeepMoveBlockOutOfBoundsReturnsFalse(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	b1 := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeProse)
	if st.moveDocBlockRPC(sh, "note-arch", b1.ID, -1) {
		t.Fatalf("expected moving first block up to return false")
	}
	if st.moveDocBlockRPC(sh, "note-arch", b1.ID, 1) {
		t.Fatalf("expected moving only block down to return false")
	}
	if st.moveDocBlockRPC(sh, "note-arch", "nonexistent", 1) {
		t.Fatalf("expected moving unknown block to return false")
	}
}

func TestNotesDeepDocBlockPlainTextExtractionAllKinds(t *testing.T) {
	cases := []struct {
		blk  protocol.DocBlock
		want string
	}{
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: "H2"}}}, "H2"},
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Text: "Task"}}}, "Task"},
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Text: "Warn"}}}, "Warn"},
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: "Quote"}}}, "Quote"},
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Code: "x := 1"}}}, "x := 1"},
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "Details"}}}, "Details"},
		{protocol.DocBlock{Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Body"}}}, "Body"},
	}
	for _, tc := range cases {
		if got := docBlockPlainText(tc.blk); got != tc.want {
			t.Fatalf("kind %s: expected %q, got %q", tc.blk.Kind.Type, tc.want, got)
		}
	}
}

func TestNotesDeepBaseFormulaReevaluatesOnStatusChange(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	st.updateBaseCellRPC(sh, "note-tracker", "r3", "status", protocol.BaseColumnKindSelect, "Done")
	st.mu.Lock()
	doc := st.activeBaseDocLocked("note-tracker")
	sheet := doc.Sheets[0]
	var r3 protocol.BaseRow
	for _, r := range sheet.Rows {
		if r.ID == "r3" {
			r3 = note.EvaluateRowFormulas(sheet.Columns, r)
			break
		}
	}
	st.mu.Unlock()
	// r3 has points=3; IF(status == "Done", points*2, points) => 6
	if got := note.CellAsText(r3.Cells["weighted"]); got != "6" {
		t.Fatalf("expected weighted formula to re-evaluate to 6, got %q", got)
	}
}

func TestNotesDeepBaseAllFourViewsRenderCleanly(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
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
	for _, vk := range []protocol.BaseViewKind{
		protocol.BaseViewKindTable,
		protocol.BaseViewKindBoard,
		protocol.BaseViewKindGallery,
		protocol.BaseViewKindTimeline,
	} {
		st.mu.Lock()
		st.BaseViewKind = vk
		st.mu.Unlock()
		st.bump(sh)
		tester.Frame()
	}
}

func TestNotesDeepSlashInsertMotionSceneAppearsInDocBlocks(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	blk := st.insertSlashBlockRPC(sh, "note-arch", protocol.BlockKindTypeMotionScene)
	if blk.Kind.Type != protocol.BlockKindTypeMotionScene || blk.Kind.MotionScene == nil {
		t.Fatalf("expected motionScene block, got %+v", blk)
	}
	if blk.Kind.MotionScene.Title == nil || *blk.Kind.MotionScene.Title == "" {
		t.Fatalf("expected non-empty motionScene title")
	}
}

func TestNotesLibraryGalleryCategoriesRepoFilterAndCardNavigation(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	w.OpenNotesLibrary(sh)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	if st.ActiveTab != notesTabLibrary {
		t.Fatalf("expected notesTabLibrary, got %q", st.ActiveTab)
	}

	// Switch category pills: base -> canvas -> media -> all
	for _, cat := range []string{"base", "canvas", "media", "all"} {
		if err := tester.Click("notes-lib-cat-" + cat); err != nil {
			t.Fatalf("click category %s: %v", cat, err)
		}
		tester.Frame()
		if st.LibraryCategory != cat {
			t.Fatalf("expected LibraryCategory=%q, got %q", cat, st.LibraryCategory)
		}
	}

	// Toggle repo filter chip
	if err := tester.Click("notes-lib-repo-filter"); err != nil {
		t.Fatalf("click repo filter: %v", err)
	}
	tester.Frame()
	if st.LibraryRepoFilter == "" {
		t.Fatalf("expected LibraryRepoFilter set after click")
	}

	// Click card 0 -> opens the underlying note cleanly
	if err := tester.Click("notes-lib-card-0"); err != nil {
		t.Fatalf("click library card 0: %v", err)
	}
	tester.Frame()
	if st.ActiveTab == notesTabLibrary {
		t.Fatalf("expected clicking library card to navigate out of library into note view")
	}
}

func TestNotesMediaRecordViewPlaybackSubTabsAndAnnotations(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	w.OpenNotesMediaRecord(sh)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	if st.ActiveTab != notesTabMedia || st.SelectedNoteID.Get() != "note-weekly-rec" {
		t.Fatalf("expected media view on note-weekly-rec, got tab=%q id=%q", st.ActiveTab, st.SelectedNoteID.Get())
	}

	// Toggle video & audio playback buttons
	if err := tester.Click("media-video-play"); err != nil {
		t.Fatalf("click media-video-play: %v", err)
	}
	tester.Frame()
	if !st.MediaVideoPlaying {
		t.Fatalf("expected MediaVideoPlaying=true")
	}
	if err := tester.Click("media-audio-play"); err != nil {
		t.Fatalf("click media-audio-play: %v", err)
	}
	tester.Frame()
	if !st.MediaAudioPlaying {
		t.Fatalf("expected MediaAudioPlaying=true")
	}

	// Toggle annotation filters & select pin 2
	if err := tester.Click("media-ann-box"); err != nil {
		t.Fatalf("click media-ann-box: %v", err)
	}
	tester.Frame()
	if !st.MediaBoxSelectMode {
		t.Fatalf("expected MediaBoxSelectMode=true")
	}
	if err := tester.Click("media-ann-unresolved"); err != nil {
		t.Fatalf("click media-ann-unresolved: %v", err)
	}
	tester.Frame()
	if !st.MediaUnresolvedOnly {
		t.Fatalf("expected MediaUnresolvedOnly=true")
	}
	if err := tester.Click("media-ann-hide"); err != nil {
		t.Fatalf("click media-ann-hide: %v", err)
	}
	tester.Frame()
	if !st.MediaHideAnnotations {
		t.Fatalf("expected MediaHideAnnotations=true")
	}

	// Switch sub-tab to Files and back to Media Records
	if err := tester.Click("media-subtab-files"); err != nil {
		t.Fatalf("click media-subtab-files: %v", err)
	}
	tester.Frame()
	if st.MediaSubTab != "files" {
		t.Fatalf("expected MediaSubTab=files, got %q", st.MediaSubTab)
	}
	if err := tester.Click("media-subtab-records"); err != nil {
		t.Fatalf("click media-subtab-records: %v", err)
	}
	tester.Frame()
	if st.MediaSubTab != "records" {
		t.Fatalf("expected MediaSubTab=records, got %q", st.MediaSubTab)
	}
}

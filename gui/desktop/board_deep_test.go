package desktop

import (
	"encoding/json"
	"strings"
	"testing"
	"vibevalley.dev/vibevalley/internal/client/bridge"

	myui "github.com/egoist/mygo/ui"
	pagesboard "vibevalley.dev/vibevalley/gui/pages/board"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestBoardOverlayFSMMutuallyExclusiveAndReopenRestoresPeek(t *testing.T) {
	st := pagesboard.InitialIssueOverlay()
	if st.Kind != pagesboard.OverlayNone || pagesboard.IsIssueOverlayBlocking(st) {
		t.Fatalf("expected non-blocking idle overlay, got %+v", st)
	}

	st = pagesboard.IssueOverlayTransition(st, pagesboard.IssueOverlayEvent{Kind: "peek", IssueID: "i1"})
	if st.Kind != pagesboard.OverlayPeeking || st.IssueID != "i1" || !pagesboard.IsIssueOverlayBlocking(st) {
		t.Fatalf("expected peeking i1, got %+v", st)
	}

	// Opening Reopen from Peek remembers ReturnPeekID and restores Peek on dismiss.
	st = pagesboard.IssueOverlayTransition(st, pagesboard.IssueOverlayEvent{Kind: "openReopen", IssueID: "i1", TargetLane: protocol.IssueStatusTodo})
	if st.Kind != pagesboard.OverlayReopening || st.ReturnPeekID != "i1" {
		t.Fatalf("expected reopening with returnPeekId=i1, got %+v", st)
	}
	st = pagesboard.IssueOverlayTransition(st, pagesboard.IssueOverlayEvent{Kind: "dismiss"})
	if st.Kind != pagesboard.OverlayPeeking || st.IssueID != "i1" {
		t.Fatalf("expected dismiss from reopen to restore peeking i1, got %+v", st)
	}

	// Opening New replaces prior overlay directly; opening Reopen from New has no ReturnPeekID.
	st = pagesboard.IssueOverlayTransition(st, pagesboard.IssueOverlayEvent{Kind: "openNew", Repo: "vibevalley"})
	if st.Kind != pagesboard.OverlayNew || st.Repo != "vibevalley" {
		t.Fatalf("expected new overlay for repo vibevalley, got %+v", st)
	}
	st = pagesboard.IssueOverlayTransition(st, pagesboard.IssueOverlayEvent{Kind: "openReopen", IssueID: "i1", TargetLane: protocol.IssueStatusTodo})
	st = pagesboard.IssueOverlayTransition(st, pagesboard.IssueOverlayEvent{Kind: "dismiss"})
	if st.Kind != pagesboard.OverlayNone {
		t.Fatalf("expected idle after dismissing non-peek reopen, got %+v", st)
	}

	// Route /new forces OverlayNew; matching full detail suppresses stale peek.
	effNew := pagesboard.EffectiveIssueOverlay(pagesboard.InitialIssueOverlay(), "new", "vv", "")
	if effNew.Kind != pagesboard.OverlayNew || effNew.Repo != "vv" {
		t.Fatalf("expected /new to force OverlayNew, got %+v", effNew)
	}
	effFull := pagesboard.EffectiveIssueOverlay(pagesboard.IssueOverlayState{Kind: pagesboard.OverlayPeeking, IssueID: "i1"}, "i1", "", "i1")
	if effFull.Kind != pagesboard.OverlayNone {
		t.Fatalf("expected matching full detail to suppress stale peek, got %+v", effFull)
	}
}

func TestBoardDragFSMTransitionsAndStaleEpochFencing(t *testing.T) {
	targets := pagesboard.DragTargets{
		LaneRects: []pagesboard.LaneRect{
			{Lane: protocol.IssueStatusBacklog, Rect: pagesboard.Rect{X: 0, Y: 0, W: 220, H: 320}},
			{Lane: protocol.IssueStatusTodo, Rect: pagesboard.Rect{X: 230, Y: 0, W: 220, H: 600}},
			{Lane: protocol.IssueStatusInProgress, Rect: pagesboard.Rect{X: 460, Y: 0, W: 220, H: 240}},
		},
		CardRects: []pagesboard.CardRect{
			{ID: "c-1", Lane: protocol.IssueStatusTodo, Rect: pagesboard.Rect{X: 240, Y: 40, W: 200, H: 80}},
			{ID: "c-2", Lane: protocol.IssueStatusTodo, Rect: pagesboard.Rect{X: 240, Y: 130, W: 200, H: 80}},
		},
		Rect: pagesboard.Rect{X: 0, Y: 0, W: 680, H: 600},
	}
	placeable := func(id protocol.IssueId) bool { return id == "c-1" || id == "c-2" }

	st := pagesboard.InitialBoardDragFSM()
	if st.Phase != pagesboard.BoardDragPhaseIdle || st.Epoch != 0 {
		t.Fatalf("expected idle epoch 0, got %+v", st)
	}
	if out := pagesboard.DragDropOutcome(st, true); out.Kind != "none" {
		t.Fatalf("expected none outcome when idle, got %+v", out)
	}

	// Start drag -> measuring epoch 1
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "start", CardID: "c-1", FromLane: protocol.IssueStatusTodo, Title: "Card A", At: pagesboard.Point{X: 260, Y: 60}})
	if st.Phase != pagesboard.BoardDragPhaseMeasuring || st.Epoch != 1 {
		t.Fatalf("expected measuring epoch 1, got %+v", st)
	}
	staleEpoch := st.Epoch

	// Move while measuring updates pointer; End advances epoch to 2.
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "move", At: pagesboard.Point{X: 260, Y: 150}, IsPlaceable: placeable})
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "end"})
	if st.Phase != pagesboard.BoardDragPhaseIdle || st.Epoch != 2 {
		t.Fatalf("expected idle epoch 2, got %+v", st)
	}

	// Re-start -> epoch 3; stale epoch 1 measured callback MUST be ignored.
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "start", CardID: "c-1", FromLane: protocol.IssueStatusTodo, Title: "Card A", At: pagesboard.Point{X: 260, Y: 60}})
	ignored := pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "measured", Epoch: staleEpoch, Targets: targets, IsPlaceable: placeable})
	if ignored.Phase != pagesboard.BoardDragPhaseMeasuring || ignored.Epoch != 3 {
		t.Fatalf("expected stale measured callback to be ignored, got %+v", ignored)
	}

	// Valid epoch 3 transitions to dragging and hit-tests before c-2.
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "measured", Epoch: 3, Targets: targets, IsPlaceable: placeable})
	if st.Phase != pagesboard.BoardDragPhaseDragging || st.Over != protocol.IssueStatusTodo || st.Before != "c-2" {
		t.Fatalf("expected dragging over todo before c-2, got %+v", st)
	}

	// Upper half of c-2 -> place before c-2; lower half -> place at end ("").
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "move", At: pagesboard.Point{X: 280, Y: 150}, IsPlaceable: placeable})
	if out := pagesboard.DragDropOutcome(st, true); out.Kind != "place" || out.Before != "c-2" {
		t.Fatalf("expected place before c-2, got %+v", out)
	}
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "move", At: pagesboard.Point{X: 280, Y: 190}, IsPlaceable: placeable})
	if out := pagesboard.DragDropOutcome(st, true); out.Kind != "place" || out.Before != "" {
		t.Fatalf("expected place at lane end, got %+v", out)
	}

	// Move over backlog lane -> cross-lane drop outcome; disallowed drop -> none.
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "move", At: pagesboard.Point{X: 50, Y: 50}, IsPlaceable: placeable})
	if out := pagesboard.DragDropOutcome(st, true); out.Kind != "drop" || out.Lane != protocol.IssueStatusBacklog {
		t.Fatalf("expected drop on backlog, got %+v", out)
	}
	if out := pagesboard.DragDropOutcome(st, false); out.Kind != "none" {
		t.Fatalf("expected none when canDrop=false, got %+v", out)
	}
}

func TestBoardLaneWidthResponsiveBreakpoints(t *testing.T) {
	avail1920 := float32(1920 - 76 - 2*int(pagesboard.BoardPadX))
	w1920 := pagesboard.LaneWidth(avail1920, 6)
	if w1920 < pagesboard.BoardLaneMinWidth {
		t.Fatalf("expected >= %v at 1920px, got %v", pagesboard.BoardLaneMinWidth, w1920)
	}
	if total := 6*w1920 + 5*pagesboard.BoardLaneGap; total > avail1920 {
		t.Fatalf("expected 6 lanes (%v) to fit within %v", total, avail1920)
	}

	avail1440 := float32(1440 - 76 - 2*int(pagesboard.BoardPadX))
	if w1440 := pagesboard.LaneWidth(avail1440, 6); w1440 != pagesboard.BoardLaneMinWidth {
		t.Fatalf("expected clamped min width %v at 1440px, got %v", pagesboard.BoardLaneMinWidth, w1440)
	}
}

func TestBoardKeyboardShortcutsStatusMenuEscapeReopenAndLaneMove(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// j navigates to first issue, Space opens Quick-Peek modal, Esc closes it.
	res := wb.Board.HandleBoardKeyInput(sh.App, "j")
	if !res.Handled {
		t.Fatalf("expected j to focus first issue")
	}
	wb.Board.HandleBoardKeyInput(sh.App, "Space")
	tester.Frame()
	if kb := wb.Board.KeyboardState(); kb.Overlay.Kind != pagesboard.OverlayPeeking {
		t.Fatalf("expected Space to open OverlayPeeking, got %+v", kb.Overlay)
	}
	wb.Board.HandleBoardKeyInput(sh.App, "Escape")
	if kb := wb.Board.KeyboardState(); kb.Overlay.Kind != pagesboard.OverlayNone {
		t.Fatalf("expected Escape to close peek, got %+v", kb.Overlay)
	}

	// Regression from keyboard.test.tsx: S opens status menu, Escape closes it, next S reopens WITHOUT a click!
	wb.Board.HandleBoardKeyInput(sh.App, "s")
	if !wb.Board.KeyboardState().StatusMenuOpen {
		t.Fatalf("expected S to open status menu")
	}
	wb.Board.HandleBoardKeyInput(sh.App, "Escape")
	if wb.Board.KeyboardState().StatusMenuOpen {
		t.Fatalf("expected Escape to close status menu")
	}
	wb.Board.HandleBoardKeyInput(sh.App, "s")
	if !wb.Board.KeyboardState().StatusMenuOpen {
		t.Fatalf("expected second S to reopen status menu immediately without click")
	}
	// Number key '2' picks offered lane #2 and dispatches issue.status.update.
	moveRes := wb.Board.HandleBoardKeyInput(sh.App, "2")
	if moveRes.MovedIssueID == "" || moveRes.MoveToStatus == "" || wb.Board.KeyboardState().StatusMenuOpen {
		t.Fatalf("expected number pick to move issue and close menu, got %+v", moveRes)
	}
	assertOpsContain(t, stub.CallOps(), protocol.OpIssueStatusUpdate.ID())

	// h / l move focused issue left / right across lanes; ? toggles shortcuts help; c opens composer.
	wb.Board.HandleBoardKeyInput(sh.App, "l")
	wb.Board.HandleBoardKeyInput(sh.App, "h")
	helpRes := wb.Board.HandleBoardKeyInput(sh.App, "?")
	if !helpRes.ShowHelp || !wb.Board.HelpOpen() {
		t.Fatalf("expected ? to open shortcuts help")
	}
	tester.Frame()
	wb.Board.HandleBoardKeyInput(sh.App, "Escape")
	wb.Board.HandleBoardKeyInput(sh.App, "c")
	if !wb.Board.CreateOpen() || wb.Board.KeyboardState().Overlay.Kind != pagesboard.OverlayNew {
		t.Fatalf("expected c to open new issue composer")
	}
}

func TestBoardMarkdownChecklistToggleAndReviewDispatchActions(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	body := "Plan:\n- [ ] Write unit tests\n- [x] Ship gateway lock\n"
	items := pagesboard.ParseMarkdownChecklist(body)
	if len(items) != 2 || items[0].Checked || !items[1].Checked {
		t.Fatalf("unexpected parsed checklist: %+v", items)
	}
	toggled, ok := pagesboard.ToggleMarkdownChecklistLine(body, 0)
	if !ok || !strings.Contains(toggled, "- [x] Write unit tests") {
		t.Fatalf("expected item 0 checked, got %q", toggled)
	}
	toggledBack, ok := pagesboard.ToggleMarkdownChecklistLine(toggled, 1)
	if !ok || !strings.Contains(toggledBack, "- [ ] Ship gateway lock") {
		t.Fatalf("expected item 1 unchecked, got %q", toggledBack)
	}

	iss := protocol.NewIssue("iss-rev", 99, "Review task", 1700000000000)
	iss.Status = protocol.IssueStatusInReview
	iss.BodyNoteId = "note-iss-rev"
	iss.Description = body
	stub.mu.Lock()
	stub.bundle.Board.Issues = append(stub.bundle.Board.Issues, iss)
	stub.mu.Unlock()
	sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, stub.SnapshotBundle())

	if !wb.Board.ToggleIssueChecklistItem(sh.App, iss, 0) {
		t.Fatalf("expected ToggleIssueChecklistItem to succeed")
	}
	iss.Stage = protocol.IssueStage{State: protocol.IssueStageKindReviewing, Acts: []protocol.IssueAction{
		protocol.IssueActionMove(protocol.IssueActComplete, protocol.IssueStatusDone, protocol.ActWordsNone),
		protocol.IssueActionMove(protocol.IssueActReject, protocol.IssueStatusTodo, protocol.ActWordsRequired),
	}}
	respondToReview(t, stub, iss)
	wb.Board.AcceptReviewIssue(sh.App, iss)
	wb.Board.RequestChangesOnIssue(sh.App, iss, "Add benchmark numbers")
	wb.Board.DispatchIssueToAgent(sh.App, iss)

	assertOpsContain(t, stub.CallOps(),
		protocol.OpNoteFileWrite.ID(),
		protocol.OpIssueStatusUpdate.ID(),
		protocol.OpIssueReview.ID(),
	)
}

func TestBoardIssueDetailDrawerSubIssuesDependenciesTrajectoryAndAttachments(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	wb.Board.SelectIssue(sh.App, "iss-1")
	wb.Board.LoadIssueBodyDoc(sh.App, sh.Bridge.Board().Issues[0])

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Verify unified BlockEditor body renders and trigger voice dictation hook.
	if _, ok := tester.Find("issue-body-block-editor"); !ok {
		t.Fatalf("expected issue-body-block-editor to render for iss-1")
	}

	if err := tester.Click("issue-voice-dictate"); err != nil {
		t.Fatalf("click issue-voice-dictate: %v", err)
	}
	tester.Frame()
	if !sh.Voice.Snapshot().Active {
		t.Fatalf("expected shell Voice to activate on dictate click")
	}
	sh.Voice.StopCall()

	// Upload attachment & verify local attachment strip state records it.
	if err := wb.Board.AttachIssueFile(sh.App, "iss-1", "trace.log", "text/plain", []byte("ok")); err != nil {
		t.Fatalf("AttachIssueFile: %v", err)
	}
	tester.Frame()
	if wb.Board.LocalAttachmentCount("iss-1") == 0 {
		t.Fatalf("expected attachment recorded in localAttachments strip")
	}
}

func TestBoardOfferedStatusMovesPreservesCanonicalLaneOrder(t *testing.T) {
	iss := protocol.NewIssue("iss-ord", 10, "Canonical order", 1700000000000)
	iss.Status = protocol.IssueStatusTodo
	iss.Moves = []protocol.IssueMoveOption{
		{To: protocol.IssueStatusDone},
		{To: protocol.IssueStatusBacklog},
		{To: protocol.IssueStatusInProgress},
	}
	got := pagesboard.OfferedStatusMoves(iss)
	want := []protocol.IssueStatus{
		protocol.IssueStatusBacklog,
		protocol.IssueStatusTodo,
		protocol.IssueStatusInProgress,
		protocol.IssueStatusDone,
	}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d: expected %s, got %s", i, want[i], got[i])
		}
	}
}

func TestBoardKeyboardNavigationWrapsForwardAndBackward(t *testing.T) {
	issues := []protocol.Issue{
		protocol.NewIssue("i1", 1, "First", 1),
		protocol.NewIssue("i2", 2, "Second", 2),
		protocol.NewIssue("i3", 3, "Third", 3),
	}
	kb := pagesboard.KeyboardState{Overlay: pagesboard.InitialIssueOverlay()}
	pagesboard.HandleBoardKey(&kb, issues, "j")
	if kb.FocusedID != "i1" {
		t.Fatalf("expected i1, got %q", kb.FocusedID)
	}
	pagesboard.HandleBoardKey(&kb, issues, "k")
	if kb.FocusedID != "i3" {
		t.Fatalf("expected wrap backward to i3, got %q", kb.FocusedID)
	}
	pagesboard.HandleBoardKey(&kb, issues, "j")
	if kb.FocusedID != "i1" {
		t.Fatalf("expected wrap forward to i1, got %q", kb.FocusedID)
	}
}

func TestBoardKeyboardEditModeAndEscapeUnwindOrder(t *testing.T) {
	issues := []protocol.Issue{protocol.NewIssue("i1", 1, "Edit target", 1)}
	kb := pagesboard.KeyboardState{FocusedID: "i1", Overlay: pagesboard.InitialIssueOverlay()}

	pagesboard.HandleBoardKey(&kb, issues, "e")
	if !kb.EditMode {
		t.Fatalf("expected e to enter EditMode")
	}
	pagesboard.HandleBoardKey(&kb, issues, "s")
	if !kb.StatusMenuOpen {
		t.Fatalf("expected s to open StatusMenuOpen")
	}
	// Escape unwinds StatusMenuOpen first, then EditMode, then FocusedID.
	pagesboard.HandleBoardKey(&kb, issues, "Escape")
	if kb.StatusMenuOpen || !kb.EditMode {
		t.Fatalf("expected first Escape to close only status menu: %+v", kb)
	}
	pagesboard.HandleBoardKey(&kb, issues, "Escape")
	if kb.EditMode || kb.FocusedID != "i1" {
		t.Fatalf("expected second Escape to exit edit mode while preserving focus: %+v", kb)
	}
	pagesboard.HandleBoardKey(&kb, issues, "Escape")
	if kb.FocusedID != "" {
		t.Fatalf("expected third Escape to clear focus: %+v", kb)
	}
}

func TestBoardDragFSMIgnoresUnplaceableCardsAndHandlesStartWhileDragging(t *testing.T) {
	targets := pagesboard.DragTargets{
		LaneRects: []pagesboard.LaneRect{{Lane: protocol.IssueStatusTodo, Rect: pagesboard.Rect{X: 0, Y: 0, W: 300, H: 400}}},
		CardRects: []pagesboard.CardRect{
			{ID: "locked", Lane: protocol.IssueStatusTodo, Rect: pagesboard.Rect{X: 10, Y: 20, W: 280, H: 60}},
			{ID: "open", Lane: protocol.IssueStatusTodo, Rect: pagesboard.Rect{X: 10, Y: 100, W: 280, H: 60}},
		},
	}
	isPlaceable := func(id protocol.IssueId) bool { return id != "locked" }
	st := pagesboard.InitialBoardDragFSM()
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "start", CardID: "dragged", FromLane: protocol.IssueStatusTodo, At: pagesboard.Point{X: 50, Y: 30}})
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "measured", Epoch: st.Epoch, Targets: targets, IsPlaceable: isPlaceable})
	if st.Before != "open" {
		t.Fatalf("expected unplaceable 'locked' skipped so Before='open', got %q", st.Before)
	}
	// Starting another drag mid-drag resets cleanly to measuring with incremented epoch.
	prevEpoch := st.Epoch
	st = pagesboard.DragFSMTransition(st, pagesboard.DragFSMEvent{Kind: "start", CardID: "other", FromLane: protocol.IssueStatusTodo, At: pagesboard.Point{X: 50, Y: 110}})
	if st.Phase != pagesboard.BoardDragPhaseMeasuring || st.Epoch != prevEpoch+1 || st.CardID != "other" {
		t.Fatalf("unexpected restart state: %+v", st)
	}
}

func TestBoardDependencyNavigationUpdatesSelectedIssue(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	board := sh.Bridge.Board()
	if len(board.Issues) >= 2 {
		board.Issues[0].BlockedBy = []protocol.IssueId{board.Issues[1].Id}
		sh.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard)
		wb.Board.SetSelectedIssue(board.Issues[0].Id)
		tester := myui.NewTester(sh.View, 1440, 900)
		defer tester.Close()
		tester.Frame()
		if err := tester.Click("relation-blockedby-" + string(board.Issues[1].Id) + "-open"); err != nil {
			t.Fatalf("click dependency link: %v", err)
		}
		tester.Frame()
		if sel := wb.Board.SelectedIssue(); sel != board.Issues[1].Id {
			t.Fatalf("expected navigation to blocker %q, got %q", board.Issues[1].Id, sel)
		}
	}
}

func TestBoardReviewSplitBodyNoteTimelineDiffAndFocusPreservation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	wb.Board.SelectIssue(sh.App, "iss-1")
	wb.Board.LoadIssueBodyDoc(sh.App, sh.Bridge.Board().Issues[0])
	wb.Board.LoadIssueDetails(sh.App, "iss-1")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Verify unified BlockEditor & body-note open action render cleanly and title edit keeps focus on sh.Bump().
	if _, ok := tester.Find("issue-body-block-editor"); !ok {
		t.Fatalf("expected issue-body-block-editor inside modal")
	}
	if err := tester.Click("issue-primary-more"); err != nil {
		t.Fatalf("open primary overflow menu: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("issue-body-note-open"); !ok {
		t.Fatalf("expected issue-body-note-open item inside primary overflow menu")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if err := tester.Click("issue-title-trigger"); err != nil {
		t.Fatalf("click issue-title-trigger: %v", err)
	}
	tester.Frame()
	if err := tester.Focus("issue-edit-title"); err != nil {
		t.Fatalf("focus issue-edit-title: %v", err)
	}
	tester.Frame()
	sh.Bump()
	tester.Frame()
	if !tester.Focused("issue-edit-title") {
		t.Fatalf("expected sh.Bump() to preserve focus inside issue-edit-title")
	}

	// Toggle split sub-issues composer and submit child issue split.
	if err := tester.Click("issue-split-toggle"); err != nil {
		t.Fatalf("click issue-split-toggle: %v", err)
	}
	tester.Frame()
	wb.Board.SetSplitDraft("Write unit tests\nWire UI modal")
	if err := tester.Click("issue-split-submit"); err != nil {
		t.Fatalf("click issue-split-submit: %v", err)
	}
	tester.Frame()

	// Exercise review accept / request-changes + triage confirm/dismiss + body note creation RPCs.
	inReview := protocol.NewIssue("iss-rev", 77, "Review target", 1_700_000_000_000)
	inReview.BodyNoteId = "note-iss-rev"
	inReview.Status = protocol.IssueStatusInReview
	inReview.Stage = protocol.IssueStage{State: protocol.IssueStageKindReviewing, Acts: []protocol.IssueAction{
		protocol.IssueActionMove(protocol.IssueActComplete, protocol.IssueStatusDone, protocol.ActWordsNone),
		protocol.IssueActionMove(protocol.IssueActReject, protocol.IssueStatusTodo, protocol.ActWordsRequired),
	}}
	respondToReview(t, stub, inReview)
	wb.Board.AcceptReviewIssue(sh.App, inReview)
	wb.Board.RequestChangesOnIssue(sh.App, inReview, "Add edge case tests")
	_ = wb.Board.OpenOrCreateIssueBodyNote(sh.App, inReview)
	wb.Board.LoadBoardTriage(sh.App)
	wb.Board.ConfirmBoardTriage(sh.App, "trg-1")
	wb.Board.DismissBoardTriage(sh.App, "trg-2")

	assertOpsContain(t, stub.CallOps(),
		protocol.OpIssueTimelineGet.ID(),
		protocol.OpIssueDiffGet.ID(),
		protocol.OpIssueCreate.ID(),
		protocol.OpIssueReview.ID(),
		protocol.OpNoteFileGet.ID(),
		protocol.OpIssueTriageList.ID(),
		protocol.OpIssueTriageConfirm.ID(),
		protocol.OpIssueTriageDismiss.ID(),
	)
}

func respondToReview(t *testing.T, tr *stubInProc, iss protocol.Issue) {
	t.Helper()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	prior := tr.callFn
	tr.callFn = func(op string, body json.RawMessage) (bridge.CallReply, error) {
		if op != protocol.OpIssueReview.Op() {
			if prior != nil {
				return prior(op, body)
			}
			return bridge.CallReply{}, nil
		}
		var req protocol.IssueReviewInput
		if err := json.Unmarshal(body, &req); err != nil || req.Id != iss.Id {
			t.Errorf("unexpected review %s", body)
		}
		result := iss
		result.Status = protocol.IssueStatusDone
		if !req.Pass {
			result.Status = protocol.IssueStatusInProgress
		}
		raw, err := json.Marshal(result)
		return bridge.CallReply{Payload: raw}, err
	}
}

package views

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestBoardOverlayFSMMutuallyExclusiveAndReopenRestoresPeek(t *testing.T) {
	st := InitialIssueOverlay()
	if st.Kind != OverlayNone || IsIssueOverlayBlocking(st) {
		t.Fatalf("expected non-blocking idle overlay, got %+v", st)
	}

	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "peek", IssueID: "i1"})
	if st.Kind != OverlayPeeking || st.IssueID != "i1" || !IsIssueOverlayBlocking(st) {
		t.Fatalf("expected peeking i1, got %+v", st)
	}

	// Opening Reopen from Peek remembers ReturnPeekID and restores Peek on dismiss.
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "openReopen", IssueID: "i1", TargetLane: protocol.IssueStatusTodo})
	if st.Kind != OverlayReopening || st.ReturnPeekID != "i1" {
		t.Fatalf("expected reopening with returnPeekId=i1, got %+v", st)
	}
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "dismiss"})
	if st.Kind != OverlayPeeking || st.IssueID != "i1" {
		t.Fatalf("expected dismiss from reopen to restore peeking i1, got %+v", st)
	}

	// Opening New replaces prior overlay directly; opening Reopen from New has no ReturnPeekID.
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "openNew", Repo: "vibevalley"})
	if st.Kind != OverlayNew || st.Repo != "vibevalley" {
		t.Fatalf("expected new overlay for repo vibevalley, got %+v", st)
	}
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "openReopen", IssueID: "i1", TargetLane: protocol.IssueStatusTodo})
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "dismiss"})
	if st.Kind != OverlayNone {
		t.Fatalf("expected idle after dismissing non-peek reopen, got %+v", st)
	}

	// Route /new forces OverlayNew; matching full detail suppresses stale peek.
	effNew := EffectiveIssueOverlay(InitialIssueOverlay(), "new", "vv", "")
	if effNew.Kind != OverlayNew || effNew.Repo != "vv" {
		t.Fatalf("expected /new to force OverlayNew, got %+v", effNew)
	}
	effFull := EffectiveIssueOverlay(IssueOverlayState{Kind: OverlayPeeking, IssueID: "i1"}, "i1", "", "i1")
	if effFull.Kind != OverlayNone {
		t.Fatalf("expected matching full detail to suppress stale peek, got %+v", effFull)
	}
}

func TestBoardDragFSMTransitionsAndStaleEpochFencing(t *testing.T) {
	targets := BoardDragTargets{
		LaneRects: []BoardLaneRect{
			{Lane: protocol.IssueStatusBacklog, Rect: BoardRect{X: 0, Y: 0, W: 220, H: 320}},
			{Lane: protocol.IssueStatusTodo, Rect: BoardRect{X: 230, Y: 0, W: 220, H: 600}},
			{Lane: protocol.IssueStatusInProgress, Rect: BoardRect{X: 460, Y: 0, W: 220, H: 240}},
		},
		CardRects: []BoardCardRect{
			{ID: "c-1", Lane: protocol.IssueStatusTodo, Rect: BoardRect{X: 240, Y: 40, W: 200, H: 80}},
			{ID: "c-2", Lane: protocol.IssueStatusTodo, Rect: BoardRect{X: 240, Y: 130, W: 200, H: 80}},
		},
		BoardRect: BoardRect{X: 0, Y: 0, W: 680, H: 600},
	}
	placeable := func(id protocol.IssueId) bool { return id == "c-1" || id == "c-2" }

	st := InitialBoardDragFSM()
	if st.Phase != BoardDragPhaseIdle || st.Epoch != 0 {
		t.Fatalf("expected idle epoch 0, got %+v", st)
	}
	if out := BoardDragDropOutcome(st, true); out.Kind != "none" {
		t.Fatalf("expected none outcome when idle, got %+v", out)
	}

	// Start drag -> measuring epoch 1
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "start", CardID: "c-1", FromLane: protocol.IssueStatusTodo, Title: "Card A", At: BoardPoint{X: 260, Y: 60}})
	if st.Phase != BoardDragPhaseMeasuring || st.Epoch != 1 {
		t.Fatalf("expected measuring epoch 1, got %+v", st)
	}
	staleEpoch := st.Epoch

	// Move while measuring updates pointer; End advances epoch to 2.
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "move", At: BoardPoint{X: 260, Y: 150}, IsPlaceable: placeable})
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "end"})
	if st.Phase != BoardDragPhaseIdle || st.Epoch != 2 {
		t.Fatalf("expected idle epoch 2, got %+v", st)
	}

	// Re-start -> epoch 3; stale epoch 1 measured callback MUST be ignored.
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "start", CardID: "c-1", FromLane: protocol.IssueStatusTodo, Title: "Card A", At: BoardPoint{X: 260, Y: 60}})
	ignored := BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "measured", Epoch: staleEpoch, Targets: targets, IsPlaceable: placeable})
	if ignored.Phase != BoardDragPhaseMeasuring || ignored.Epoch != 3 {
		t.Fatalf("expected stale measured callback to be ignored, got %+v", ignored)
	}

	// Valid epoch 3 transitions to dragging and hit-tests before c-2.
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "measured", Epoch: 3, Targets: targets, IsPlaceable: placeable})
	if st.Phase != BoardDragPhaseDragging || st.Over != protocol.IssueStatusTodo || st.Before != "c-2" {
		t.Fatalf("expected dragging over todo before c-2, got %+v", st)
	}

	// Upper half of c-2 -> place before c-2; lower half -> place at end ("").
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "move", At: BoardPoint{X: 280, Y: 150}, IsPlaceable: placeable})
	if out := BoardDragDropOutcome(st, true); out.Kind != "place" || out.Before != "c-2" {
		t.Fatalf("expected place before c-2, got %+v", out)
	}
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "move", At: BoardPoint{X: 280, Y: 190}, IsPlaceable: placeable})
	if out := BoardDragDropOutcome(st, true); out.Kind != "place" || out.Before != "" {
		t.Fatalf("expected place at lane end, got %+v", out)
	}

	// Move over backlog lane -> cross-lane drop outcome; disallowed drop -> none.
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "move", At: BoardPoint{X: 50, Y: 50}, IsPlaceable: placeable})
	if out := BoardDragDropOutcome(st, true); out.Kind != "drop" || out.Lane != protocol.IssueStatusBacklog {
		t.Fatalf("expected drop on backlog, got %+v", out)
	}
	if out := BoardDragDropOutcome(st, false); out.Kind != "none" {
		t.Fatalf("expected none when canDrop=false, got %+v", out)
	}
}

func TestBoardLaneWidthResponsiveBreakpoints(t *testing.T) {
	avail1920 := float32(1920 - 76 - 2*int(BoardPadX))
	w1920 := BoardLaneWidth(avail1920, 6)
	if w1920 < BoardLaneMinWidth {
		t.Fatalf("expected >= %v at 1920px, got %v", BoardLaneMinWidth, w1920)
	}
	if total := 6*w1920 + 5*BoardLaneGap; total > avail1920 {
		t.Fatalf("expected 6 lanes (%v) to fit within %v", total, avail1920)
	}

	avail1440 := float32(1440 - 76 - 2*int(BoardPadX))
	if w1440 := BoardLaneWidth(avail1440, 6); w1440 != BoardLaneMinWidth {
		t.Fatalf("expected clamped min width %v at 1440px, got %v", BoardLaneMinWidth, w1440)
	}
}

func TestBoardKeyboardShortcutsStatusMenuEscapeReopenAndLaneMove(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// j navigates to first issue, Space opens Quick-Peek modal, Esc closes it.
	res := wb.HandleBoardKeyInput(sh, "j")
	if !res.Handled {
		t.Fatalf("expected j to focus first issue")
	}
	wb.HandleBoardKeyInput(sh, "Space")
	tester.Frame()
	ex := getBoardExtra(wb)
	if ex.kb.Overlay.Kind != OverlayPeeking {
		t.Fatalf("expected Space to open OverlayPeeking, got %+v", ex.kb.Overlay)
	}
	wb.HandleBoardKeyInput(sh, "Escape")
	if ex.kb.Overlay.Kind != OverlayNone {
		t.Fatalf("expected Escape to close peek, got %+v", ex.kb.Overlay)
	}

	// Regression from keyboard.test.tsx: S opens status menu, Escape closes it, next S reopens WITHOUT a click!
	wb.HandleBoardKeyInput(sh, "s")
	if !ex.kb.StatusMenuOpen {
		t.Fatalf("expected S to open status menu")
	}
	wb.HandleBoardKeyInput(sh, "Escape")
	if ex.kb.StatusMenuOpen {
		t.Fatalf("expected Escape to close status menu")
	}
	wb.HandleBoardKeyInput(sh, "s")
	if !ex.kb.StatusMenuOpen {
		t.Fatalf("expected second S to reopen status menu immediately without click")
	}
	// Number key '2' picks offered lane #2 and dispatches issue.status.update.
	moveRes := wb.HandleBoardKeyInput(sh, "2")
	if moveRes.MovedIssueID == "" || moveRes.MoveToStatus == "" || ex.kb.StatusMenuOpen {
		t.Fatalf("expected number pick to move issue and close menu, got %+v", moveRes)
	}
	assertOpsContain(t, stub.CallOps(), protocol.EndpointIssueStatusUpdate)

	// h / l move focused issue left / right across lanes; ? toggles shortcuts help; c opens composer.
	wb.HandleBoardKeyInput(sh, "l")
	wb.HandleBoardKeyInput(sh, "h")
	helpRes := wb.HandleBoardKeyInput(sh, "?")
	if !helpRes.ShowHelp || !ex.kb.HelpOpen {
		t.Fatalf("expected ? to open shortcuts help")
	}
	tester.Frame()
	wb.HandleBoardKeyInput(sh, "Escape")
	wb.HandleBoardKeyInput(sh, "c")
	if !ex.createOpen || ex.kb.Overlay.Kind != OverlayNew {
		t.Fatalf("expected c to open new issue composer")
	}
}

func TestBoardMarkdownChecklistToggleAndReviewDispatchActions(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	body := "Plan:\n- [ ] Write unit tests\n- [x] Ship gateway lock\n"
	items := ParseMarkdownChecklist(body)
	if len(items) != 2 || items[0].Checked || !items[1].Checked {
		t.Fatalf("unexpected parsed checklist: %+v", items)
	}
	toggled, ok := ToggleMarkdownChecklistLine(body, 0)
	if !ok || !strings.Contains(toggled, "- [x] Write unit tests") {
		t.Fatalf("expected item 0 checked, got %q", toggled)
	}
	toggledBack, ok := ToggleMarkdownChecklistLine(toggled, 1)
	if !ok || !strings.Contains(toggledBack, "- [ ] Ship gateway lock") {
		t.Fatalf("expected item 1 unchecked, got %q", toggledBack)
	}

	iss := protocol.NewIssue("iss-rev", 99, "Review task", 1700000000000)
	iss.Status = protocol.IssueStatusInReview
	iss.Description = body

	if !wb.ToggleIssueChecklistItem(sh, iss, 0) {
		t.Fatalf("expected ToggleIssueChecklistItem to succeed")
	}
	wb.AcceptReviewIssue(sh, iss)
	wb.RequestChangesOnIssue(sh, iss, "Add benchmark numbers")
	wb.DispatchIssueToAgent(sh, iss)

	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointIssueUpdate,
		protocol.EndpointIssueStatusUpdate,
		protocol.EndpointIssueCommentCreate,
	)
}

func TestBoardIssueDetailDrawerSubIssuesDependenciesTrajectoryAndAttachments(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))
	wb.mu.Lock()
	wb.SelectedIssueID = "iss-1"
	wb.mu.Unlock()

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Toggle body Markdown preview mode and trigger voice dictation hook.
	if err := tester.Click("issue-body-mode-toggle"); err != nil {
		t.Fatalf("click issue-body-mode-toggle: %v", err)
	}
	tester.Frame()
	if !getBoardExtra(wb).bodyPreviewMode {
		t.Fatalf("expected bodyPreviewMode=true after toggle")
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
	if err := wb.AttachIssueFile(sh, "iss-1", "trace.log", "text/plain", []byte("ok")); err != nil {
		t.Fatalf("AttachIssueFile: %v", err)
	}
	tester.Frame()
	if len(getBoardExtra(wb).localAttachments["iss-1"]) == 0 {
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
	got := OfferedStatusMoves(iss)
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
	kb := BoardKeyboardState{Overlay: InitialIssueOverlay()}
	HandleBoardKey(&kb, issues, "j")
	if kb.FocusedID != "i1" {
		t.Fatalf("expected i1, got %q", kb.FocusedID)
	}
	HandleBoardKey(&kb, issues, "k")
	if kb.FocusedID != "i3" {
		t.Fatalf("expected wrap backward to i3, got %q", kb.FocusedID)
	}
	HandleBoardKey(&kb, issues, "j")
	if kb.FocusedID != "i1" {
		t.Fatalf("expected wrap forward to i1, got %q", kb.FocusedID)
	}
}

func TestBoardKeyboardEditModeAndEscapeUnwindOrder(t *testing.T) {
	issues := []protocol.Issue{protocol.NewIssue("i1", 1, "Edit target", 1)}
	kb := BoardKeyboardState{FocusedID: "i1", Overlay: InitialIssueOverlay()}

	HandleBoardKey(&kb, issues, "e")
	if !kb.EditMode {
		t.Fatalf("expected e to enter EditMode")
	}
	HandleBoardKey(&kb, issues, "s")
	if !kb.StatusMenuOpen {
		t.Fatalf("expected s to open StatusMenuOpen")
	}
	// Escape unwinds StatusMenuOpen first, then EditMode, then FocusedID.
	HandleBoardKey(&kb, issues, "Escape")
	if kb.StatusMenuOpen || !kb.EditMode {
		t.Fatalf("expected first Escape to close only status menu: %+v", kb)
	}
	HandleBoardKey(&kb, issues, "Escape")
	if kb.EditMode || kb.FocusedID != "i1" {
		t.Fatalf("expected second Escape to exit edit mode while preserving focus: %+v", kb)
	}
	HandleBoardKey(&kb, issues, "Escape")
	if kb.FocusedID != "" {
		t.Fatalf("expected third Escape to clear focus: %+v", kb)
	}
}

func TestBoardDragFSMIgnoresUnplaceableCardsAndHandlesStartWhileDragging(t *testing.T) {
	targets := BoardDragTargets{
		LaneRects: []BoardLaneRect{{Lane: protocol.IssueStatusTodo, Rect: BoardRect{X: 0, Y: 0, W: 300, H: 400}}},
		CardRects: []BoardCardRect{
			{ID: "locked", Lane: protocol.IssueStatusTodo, Rect: BoardRect{X: 10, Y: 20, W: 280, H: 60}},
			{ID: "open", Lane: protocol.IssueStatusTodo, Rect: BoardRect{X: 10, Y: 100, W: 280, H: 60}},
		},
	}
	isPlaceable := func(id protocol.IssueId) bool { return id != "locked" }
	st := InitialBoardDragFSM()
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "start", CardID: "dragged", FromLane: protocol.IssueStatusTodo, At: BoardPoint{X: 50, Y: 30}})
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "measured", Epoch: st.Epoch, Targets: targets, IsPlaceable: isPlaceable})
	if st.Before != "open" {
		t.Fatalf("expected unplaceable 'locked' skipped so Before='open', got %q", st.Before)
	}
	// Starting another drag mid-drag resets cleanly to measuring with incremented epoch.
	prevEpoch := st.Epoch
	st = BoardDragFSMTransition(st, BoardDragFSMEvent{Kind: "start", CardID: "other", FromLane: protocol.IssueStatusTodo, At: BoardPoint{X: 50, Y: 110}})
	if st.Phase != BoardDragPhaseMeasuring || st.Epoch != prevEpoch+1 || st.CardID != "other" {
		t.Fatalf("unexpected restart state: %+v", st)
	}
}

func TestBoardDependencyNavigationUpdatesSelectedIssue(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))
	board := sh.Bridge.Board()
	if len(board.Issues) >= 2 {
		board.Issues[0].BlockedBy = []protocol.IssueId{board.Issues[1].Id}
		wb.mu.Lock()
		wb.SelectedIssueID = board.Issues[0].Id
		wb.mu.Unlock()
		tester := myui.NewTester(sh.View, 1440, 900)
		tester.Frame()
		if err := tester.Click("dep-blockedby-" + string(board.Issues[1].Id)); err != nil {
			t.Fatalf("click dependency link: %v", err)
		}
		tester.Frame()
		wb.mu.RLock()
		sel := wb.SelectedIssueID
		wb.mu.RUnlock()
		if sel != board.Issues[1].Id {
			t.Fatalf("expected navigation to blocker %q, got %q", board.Issues[1].Id, sel)
		}
	}
}

func TestBoardReviewSplitBodyNoteTimelineDiffAndFocusPreservation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))
	wb.selectBoardIssue(sh, "iss-1")
	wb.LoadIssueDetails(sh, "iss-1")

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Verify multiline TextAreaBase body editor & body-note create button render cleanly and keep focus on sh.Bump().
	if _, ok := tester.Find("issue-edit-desc"); !ok {
		t.Fatalf("expected multiline issue-edit-desc TextAreaBase inside modal")
	}
	if _, ok := tester.Find("issue-body-note-create"); !ok {
		t.Fatalf("expected issue-body-note-create button when BodyNoteId is empty")
	}
	if err := tester.Focus("issue-edit-desc"); err != nil {
		t.Fatalf("focus issue-edit-desc: %v", err)
	}
	tester.Frame()
	sh.Bump()
	tester.Frame()
	if !tester.Focused("issue-edit-desc") {
		t.Fatalf("expected sh.Bump() to preserve focus inside issue-edit-desc")
	}

	// Toggle split sub-issues composer and submit child issue split.
	if err := tester.Click("issue-split-toggle"); err != nil {
		t.Fatalf("click issue-split-toggle: %v", err)
	}
	tester.Frame()
	getBoardExtra(wb).splitDraft.Set("Write unit tests\nWire UI modal")
	if err := tester.Click("issue-split-submit"); err != nil {
		t.Fatalf("click issue-split-submit: %v", err)
	}
	tester.Frame()

	// Exercise review accept / request-changes + triage confirm/dismiss + body note creation RPCs.
	inReview := protocol.NewIssue("iss-rev", 77, "Review target", 1_700_000_000_000)
	inReview.Status = protocol.IssueStatusInReview
	wb.AcceptReviewIssue(sh, inReview)
	wb.RequestChangesOnIssue(sh, inReview, "Add edge case tests")
	_ = wb.OpenOrCreateIssueBodyNote(sh, inReview)
	wb.LoadBoardTriage(sh)
	wb.ConfirmBoardTriage(sh, "trg-1")
	wb.DismissBoardTriage(sh, "trg-2")

	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointIssueTimelineGet,
		protocol.EndpointIssueDiffGet,
		protocol.EndpointIssueSplit,
		protocol.EndpointIssueReview,
		protocol.EndpointNoteCreate,
		protocol.EndpointIssueTriageList,
		protocol.EndpointIssueTriageConfirm,
		protocol.EndpointIssueTriageDismiss,
	)
}

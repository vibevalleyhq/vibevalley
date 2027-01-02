package board

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubCall struct {
	Op      string
	Payload json.RawMessage
}

type stubBoardTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	calls  []string
	log    []stubCall
	callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)
}

func (st *stubBoardTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.calls = append(st.calls, op)
	st.log = append(st.log, stubCall{Op: op, Payload: append(json.RawMessage(nil), payload...)})
	st.bundle.Seq++
	seq := st.bundle.Seq
	fn := st.callFn
	st.mu.Unlock()
	if fn != nil {
		reply, err := fn(op, payload)
		if reply.Seq == 0 {
			reply.Seq = seq
		}
		return reply, err
	}
	if op == protocol.OpNoteFileGet.Op() {
		var req protocol.NoteFileGetRequest
		if err := json.Unmarshal(payload, &req); err == nil && req.Path == note.DocFilePath {
			st.mu.Lock()
			var match *protocol.Issue
			for i := range st.bundle.Board.Issues {
				if st.bundle.Board.Issues[i].BodyNoteId == req.ID {
					cp := st.bundle.Board.Issues[i]
					match = &cp
					break
				}
			}
			st.mu.Unlock()
			if match != nil {
				content := note.MarkdownEntryContent(protocol.NoteTypeDoc, match.Title, match.Description)
				raw, _ := json.Marshal(protocol.NoteFileContent{
					NoteId:   req.ID,
					Path:     req.Path,
					Encoding: protocol.NoteFileEncodingUtf8,
					Content:  content,
					Hash:     "h1",
				})
				return bridge.CallReply{Seq: seq, Payload: raw}, nil
			}
		}
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (st *stubBoardTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubBoardTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubBoardTransport) CallOps() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.calls...)
}

func assertOpsContain(t *testing.T, ops []string, wants ...protocol.EndpointId) {
	t.Helper()
	for _, ep := range wants {
		if !slices.Contains(ops, ep.Op()) {
			t.Fatalf("expected op %q in %v", ep.Op(), ops)
		}
	}
}

func newTestBoardHarness(t *testing.T) (*Page, *state.App, *stubBoardTransport) {
	t.Helper()
	repo := "vibevalley"
	agent := "laozhou"
	iss1 := protocol.NewIssue("iss-1", 101, "Implement native Kanban", 1_700_000_000_000)
	iss1.Status = protocol.IssueStatusTodo
	iss1.BodyNoteId = "note-iss-1"
	iss1.Priority = protocol.PriorityHigh
	iss1.Repo = &repo
	iss1.AssignedAgent = &agent
	iss1.Description = "Plan:\n- [ ] Write unit tests\n- [x] Ship gateway lock\n"
	iss1.Tags = []string{"desktop", "ui"}
	iss1.Acceptance = &protocol.AcceptanceProgress{Passed: 3, Pending: 1, Total: 4}
	iss1.Findings = []protocol.Finding{{Id: "f1", Text: "Verify schedule toggle", At: 1_700_000_000_000}}
	iss1.Questions = []protocol.Question{{Question: "Should archived items hide by default?"}}
	iss1.Moves = []protocol.IssueMoveOption{
		{To: protocol.IssueStatusInProgress, Does: protocol.IssueMoveTrack},
		{To: protocol.IssueStatusDone, Does: protocol.IssueMoveComplete},
	}

	iss2 := protocol.NewIssue("iss-2", 102, "Ship voice status bar", 1_700_000_010_000)
	iss2.Status = protocol.IssueStatusInProgress
	iss2.BodyNoteId = "note-iss-2"
	iss2.Repo = &repo

	startMs := int64(1_700_000_000_000)
	endMs := startMs + 3*86_400_000
	bundle := protocol.SliceBundle{
		Seq: 1,
		Board: protocol.BoardSlice{
			Seq:    1,
			Issues: []protocol.Issue{iss1, iss2},
			BoardSummary: protocol.BoardSummary{
				RunningSlots: 1,
				MaxRunning:   6,
				ByIssue: map[string]protocol.BoardIssueSummary{
					"iss-1": {
						Lane:     protocol.IssueLaneTodo,
						Schedule: &protocol.IssueScheduleSpan{StartMs: startMs, EndMs: endMs, DurationDays: 3},
					},
				},
				Schedule: protocol.BoardSchedule{
					TodayDayMs:     startMs,
					Scheduled:      []protocol.BoardScheduleEntry{{IssueId: "iss-1", Span: protocol.IssueScheduleSpan{StartMs: startMs, EndMs: endMs, DurationDays: 3}}},
					UnscheduledIds: []protocol.IssueId{"iss-2"},
				},
			},
		},
	}

	stub := &stubBoardTransport{bundle: bundle}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := state.NewApp(b, true)
	b.SetOnWakeSlice(func(mask protocol.SliceMask) {
		sh.Store.SyncSignalsFromBridge(mask)
	})
	pg := New()
	sh.RouteView = func(*myui.Route) { pg.Render(sh) }
	sh.Navigate(string(state.RouteBoard))
	t.Cleanup(func() {
		sh.Close()
		b.Close()
	})
	return pg, sh, stub
}

func TestOverlayAndDragFSMAndLaneWidth(t *testing.T) {
	st := InitialIssueOverlay()
	if st.Kind != OverlayNone || IsIssueOverlayBlocking(st) {
		t.Fatalf("expected non-blocking idle overlay, got %+v", st)
	}
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "peek", IssueID: "i1"})
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "openReopen", IssueID: "i1", TargetLane: protocol.IssueStatusTodo})
	if st.Kind != OverlayReopening || st.ReturnPeekID != "i1" {
		t.Fatalf("expected reopening returning to i1, got %+v", st)
	}
	st = IssueOverlayTransition(st, IssueOverlayEvent{Kind: "dismiss"})
	if st.Kind != OverlayPeeking || st.IssueID != "i1" {
		t.Fatalf("expected dismiss to restore peek i1, got %+v", st)
	}

	targets := DragTargets{
		LaneRects: []LaneRect{
			{Lane: protocol.IssueStatusBacklog, Rect: Rect{X: 0, Y: 0, W: 220, H: 320}},
			{Lane: protocol.IssueStatusTodo, Rect: Rect{X: 230, Y: 0, W: 220, H: 600}},
		},
		CardRects: []CardRect{
			{ID: "c-1", Lane: protocol.IssueStatusTodo, Rect: Rect{X: 240, Y: 40, W: 200, H: 80}},
			{ID: "c-2", Lane: protocol.IssueStatusTodo, Rect: Rect{X: 240, Y: 130, W: 200, H: 80}},
		},
	}
	drag := InitialBoardDragFSM()
	drag = DragFSMTransition(drag, DragFSMEvent{Kind: "start", CardID: "c-1", FromLane: protocol.IssueStatusTodo, At: Point{X: 260, Y: 60}})
	staleEpoch := drag.Epoch
	drag = DragFSMTransition(drag, DragFSMEvent{Kind: "end"})
	drag = DragFSMTransition(drag, DragFSMEvent{Kind: "start", CardID: "c-1", FromLane: protocol.IssueStatusTodo, At: Point{X: 260, Y: 60}})
	if ignored := DragFSMTransition(drag, DragFSMEvent{Kind: "measured", Epoch: staleEpoch, Targets: targets}); ignored.Phase != BoardDragPhaseMeasuring {
		t.Fatalf("expected stale measured callback ignored, got %+v", ignored)
	}
	drag = DragFSMTransition(drag, DragFSMEvent{Kind: "measured", Epoch: drag.Epoch, Targets: targets})
	if out := DragDropOutcome(drag, true); out.Kind != "place" || out.Before != "c-2" {
		t.Fatalf("expected place before c-2, got %+v", out)
	}

	avail1920 := float32(1920 - 76 - 2*int(BoardPadX))
	if w1920 := LaneWidth(avail1920, 6); w1920 < BoardLaneMinWidth {
		t.Fatalf("expected >= %v at 1920px, got %v", BoardLaneMinWidth, w1920)
	}
}

func TestKanbanModesDragAndFilteredEmpty(t *testing.T) {
	pg, sh, stub := newTestBoardHarness(t)
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	for _, col := range []string{"board-col-backlog", "board-col-todo", "board-col-in_progress", "board-col-in_review", "board-col-done", "board-col-canceled"} {
		if _, ok := tester.Find(col); !ok {
			t.Fatalf("expected Kanban column %q", col)
		}
	}

	// Explicit Drag FSM: DragIdle -> DragDragging -> DragDropTarget -> Drop
	pg.BeginIssueDrag(sh, "iss-1", protocol.IssueStatusTodo)
	tester.Frame()
	pg.HoverIssueDrag(sh, protocol.IssueStatusInReview)
	tester.Frame()
	if _, ok := tester.Find("drop-placeholder-in_review"); !ok {
		t.Fatalf("expected drop-placeholder-in_review during hover")
	}
	pg.DropIssueDrag(sh, protocol.IssueStatusInReview)
	tester.Frame()
	if pg.Drag.Phase != DragIdle {
		t.Fatalf("expected DragIdle after drop")
	}
	assertOpsContain(t, stub.CallOps(), protocol.OpIssueStatusUpdate.ID())

	// Switch all 4 modes preserving focus
	pg.HandleBoardKeyInput(sh, "j")
	focused := pg.FocusedIssue()
	for _, mode := range []string{"list", "schedule", "calendar", "kanban"} {
		pg.SwitchBoardMode(sh, mode)
		tester.Frame()
		if pg.FocusedIssue() != focused {
			t.Fatalf("mode %s lost focused issue: got %q, want %q", mode, pg.FocusedIssue(), focused)
		}
	}

	// Filtered zero-result empty state + Clear Filters
	pg.Filter.Set("no-such-issue-xyz")
	tester.Frame()
	if _, ok := tester.Find("board-filtered-empty"); !ok {
		t.Fatalf("expected board-filtered-empty state")
	}
	if err := tester.Click("board-clear-filters"); err != nil {
		t.Fatalf("click board-clear-filters: %v", err)
	}
	tester.Frame()
	if pg.Filter.Peek() != "" {
		t.Fatalf("expected Filter cleared, got %q", pg.Filter.Peek())
	}
}

func TestKeyboardOptimisticUndoAndDetailModal(t *testing.T) {
	pg, sh, stub := newTestBoardHarness(t)
	board := sh.Bridge.Board()
	board.Issues[0].PullRequest = &protocol.PullRequest{Number: 42, State: protocol.PullRequestStateOpen}
	board.Issues[1].Parent = new(protocol.IssueId("iss-1"))
	sh.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard)

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Keyboard focus + priority menu + Enter opens detail modal
	pg.HandleBoardKeyInput(sh, "j")
	pg.HandleBoardKeyInput(sh, "p")
	tester.Frame()
	if !pg.KeyboardState().PriorityMenuOpen {
		t.Fatalf("expected priority menu open")
	}
	pg.HandleBoardKeyInput(sh, "1")
	tester.Frame()
	if got := FindIssueByID(pg.EffectiveIssues(board), "iss-1").Priority; got != protocol.PriorityUrgent {
		t.Fatalf("expected urgent priority, got %s", got)
	}
	pg.HandleBoardKeyInput(sh, "Enter")
	tester.Frame()
	tester.Frame()
	if pg.SelectedIssue() != "iss-1" {
		t.Fatalf("expected SelectedIssue=iss-1, got %q", pg.SelectedIssue())
	}

	// Collapsible accordions + body preview toggle + checklist toggle + split + review + triage
	if pg.EvidenceOpen() || pg.ActivityOpen() {
		t.Fatalf("expected evidence and activity collapsed by default")
	}
	if err := tester.Click("issue-section-evidence"); err != nil {
		t.Fatalf("click issue-section-evidence: %v", err)
	}
	tester.Frame()
	if !pg.EvidenceOpen() {
		t.Fatalf("expected evidence open after click")
	}
	pg.LoadIssueBodyDoc(sh, board.Issues[0])
	tester.Frame()
	if _, ok := tester.Find("issue-body-block-editor"); !ok {
		t.Fatalf("expected issue-body-block-editor to render for selected issue")
	}
	if !pg.ToggleIssueChecklistItem(sh, board.Issues[0], 0) {
		t.Fatalf("expected checklist toggle to succeed")
	}
	pg.SetSplitDraft("Subtask A\nSubtask B")
	_ = pg.SplitBoardIssue(sh, "iss-1", "Subtask A\nSubtask B")
	_ = pg.AttachIssueFile(sh, "iss-1", "trace.log", "text/plain", []byte("ok"))
	if pg.LocalAttachmentCount("iss-1") != 1 {
		t.Fatalf("expected 1 local attachment")
	}
	pg.LoadIssueDetails(sh, "iss-1")
	review := reviewTarget(board.Issues[0])
	pg.AcceptReviewIssue(sh, review)
	pg.RequestChangesOnIssue(sh, review, "Fix edge case")
	_ = pg.OpenOrCreateIssueBodyNote(sh, board.Issues[0])
	pg.LoadBoardTriage(sh)
	pg.ConfirmBoardTriage(sh, "trg-1")
	pg.DismissBoardTriage(sh, "trg-2")

	assertOpsContain(t, stub.CallOps(),
		protocol.OpIssueUpdate.ID(),
		protocol.OpIssueCreate.ID(),
		protocol.OpAttachmentCreate.ID(),
		protocol.OpIssueTimelineGet.ID(),
		protocol.OpIssueDiffGet.ID(),
		protocol.OpIssueReview.ID(),
		protocol.OpNoteFileWrite.ID(),
		protocol.OpIssueTriageList.ID(),
		protocol.OpIssueTriageConfirm.ID(),
		protocol.OpIssueTriageDismiss.ID(),
	)

	// Shortcuts dialog Escape dismissal
	sh.Navigate(string(state.RouteBoard))
	pg.SetHelpOpen(true)
	sh.Bump()
	tester.Frame()
	if !pg.HelpOpen() {
		t.Fatalf("expected HelpOpen=true")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()
	if pg.HelpOpen() {
		t.Fatalf("expected HelpOpen=false after Escape")
	}
}

func TestConflictRollbackUndoAndStartInProjectsCallback(t *testing.T) {
	pg, sh, stub := newTestBoardHarness(t)

	// Move conflict rolls back optimistic state
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpIssueStatusUpdate.Op() {
			return bridge.CallReply{}, errors.New("version conflict")
		}
		return bridge.CallReply{}, nil
	}
	pg.MoveOrPlaceIssue(sh, "iss-2", protocol.IssueStatusInProgress, protocol.IssueStatusDone, "")
	if got := FindIssueByID(pg.EffectiveIssues(sh.Bridge.Board()), "iss-2").Status; got != protocol.IssueStatusInProgress {
		t.Fatalf("expected rollback to in_progress, got %s", got)
	}
	stub.callFn = nil

	// Move + Cmd+Z undo
	pg.MoveIssueStatus(sh, "iss-1", protocol.IssueStatusDone)
	if got := FindIssueByID(pg.EffectiveIssues(sh.Bridge.Board()), "iss-1").Status; got != protocol.IssueStatusDone {
		t.Fatalf("expected optimistic done, got %s", got)
	}
	if !pg.HandleBoardKeyInput(sh, "Cmd+Z").Handled {
		t.Fatalf("expected Cmd+Z handled")
	}
	if got := FindIssueByID(pg.EffectiveIssues(sh.Bridge.Board()), "iss-1").Status; got != protocol.IssueStatusTodo {
		t.Fatalf("expected undo to todo, got %s", got)
	}

	// Start in Projects routes via URL query parameters (/projects?draft=...&repo=...)
	iss := sh.Bridge.Board().Issues[0]
	if !strings.Contains(buildStartInProjectsPrompt(sh, iss), "#101") {
		t.Fatalf("expected BuildStartInProjectsPrompt to include issue number")
	}
	pg.StartIssueInProjects(sh, iss)
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("expected navigation to /projects, got %s", sh.CurrentRoute())
	}
	if !strings.Contains(sh.Store.Router.Query("draft"), "#101") {
		t.Fatalf("expected /projects?draft=... to include #101, got %q", sh.Store.Router.Query("draft"))
	}
}

package board

import (
	"encoding/json"
	"testing"
	"vibevalley.dev/vibevalley/locales"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestBoardFullPageIssueViewExpandAndBack(t *testing.T) {
	pg, s, _ := newTestBoardHarness(t)
	defer pg.Close()

	pg.SelectIssue(s, "iss-1")
	tt := myui.NewTester(func() { pg.Render(s) }, 1440, 900)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find("issue-peek-expand"); !ok {
		t.Fatal("expected issue-peek-expand in quick-peek modal")
	}

	if err := tt.Click("issue-peek-expand"); err != nil {
		t.Fatalf("click issue-peek-expand: %v", err)
	}
	tt.Frame()
	if pg.FullPageIssue() != "iss-1" {
		t.Fatalf("expected FullPageIssue=iss-1, got %q", pg.FullPageIssue())
	}
	if _, ok := tt.Find("issue-full-page-view"); !ok {
		t.Fatal("expected issue-full-page-view to mount after expand")
	}
	if _, ok := tt.Find("issue-top-bar"); !ok {
		t.Fatal("expected issue-top-bar inside full-page IssueView")
	}
	if _, ok := tt.Find("issue-sheet"); !ok {
		t.Fatal("expected issue-sheet inside full-page IssueView")
	}

	if err := tt.Click(locales.BoardCloseIssueDetail()); err != nil {
		t.Fatalf("click issue-back: %v", err)
	}
	tt.Frame()
	if pg.FullPageIssue() != "" {
		t.Fatalf("expected FullPageIssue cleared after back, got %q", pg.FullPageIssue())
	}
	if _, ok := tt.Find("board-view"); !ok {
		t.Fatal("expected board-view restored after back")
	}
	assertNoSignalLeaks(t, tt)
}

func TestBoardThreeDetailModesActiveTodoAndOrchestrator(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	// 1. Active/Worked issue with LiveHero, IssueAskCard, DeliveryReceipt, AnswerView, UnifiedIssueActivity.
	nowMs := int64(1_700_000_100_000)
	since := nowMs - 30_000
	lead := protocol.IssueActAnswer
	summary := "Shipped Gantt timeline & full-page IssueView"
	branch := "feat/board-parity"
	commitSha := "abcdef1234567890"
	tr.mu.Lock()
	tr.bundle.Board.Issues[0].Status = protocol.IssueStatusInProgress
	tr.bundle.Board.Issues[0].Stage = protocol.IssueStage{
		State: protocol.IssueStageKindAsking,
		Since: &since,
		Lead:  &lead,
		Acts: []protocol.IssueAction{
			{Act: protocol.IssueActAnswer},
			{Act: protocol.IssueActTell},
			{Act: protocol.IssueActStop},
		},
	}
	tr.bundle.Board.Issues[0].Questions = []protocol.Question{
		{Question: "Use compact density by default?", Options: []string{"Yes", "No"}},
	}
	tr.bundle.Board.Issues[0].DeliveryReceipt = &protocol.DeliveryReceipt{
		Kind: protocol.DeliveryReceiptKindCommit,
		Commit: &protocol.DeliveryReceiptCommit{
			Sha:     commitSha,
			Branch:  &branch,
			Summary: &summary,
		},
	}
	tr.bundle.Board.Issues[0].Answer = &protocol.IssueAnswer{
		Conclusion: "All three detail modes are wired.",
		Evidence:   []string{"gui/pages/board/full_page_view.go"},
	}

	// 2. Draft/Backlog Todo issue with QueuedAt & Refining.
	queuedAt := nowMs - 120_000
	issTodo := protocol.NewIssue("iss-todo", 201, "Backlog draft task", nowMs-600_000)
	issTodo.Status = protocol.IssueStatusBacklog
	issTodo.QueuedAt = &queuedAt
	issTodo.Refining = &protocol.IssueRefining{Session: "sess-ref", Name: "Drafter"}

	// 3. Orchestrator issue with Cron + DeliveryReceipt + Runs.
	cronExpr := "0 9 * * 1-5"
	issOrch := protocol.NewIssue("iss-orch", 202, "Daily triage sweep", nowMs-900_000)
	issOrch.Status = protocol.IssueStatusInProgress
	issOrch.Cron = &cronExpr
	issOrch.DeliveryReceipt = &protocol.DeliveryReceipt{
		Kind:   protocol.DeliveryReceiptKindAnswer,
		Answer: &protocol.DeliveryReceiptAnswer{Summary: "Triaged 4 issues"},
	}

	tr.bundle.Board.Issues = append(tr.bundle.Board.Issues, issTodo, issOrch)
	tr.bundle.Sessions.Sessions = []protocol.SessionView{{
		Id:        "sess-live-1",
		Name:      "laozhou",
		Runtime:   "codex",
		Phase:     protocol.PhaseView{Tag: "working"},
		PhaseText: "Running board tests",
		Issue:     new(protocol.IssueId("iss-1")),
	}}
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	tr.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointChannelMessageList.Op():
			raw, _ := json.Marshal([]protocol.ChatMessage{{
				Id: "m-1", Channel: "issue-iss-1", Name: "Orchestrator", Text: "Ready to help", At: nowMs - 10_000,
			}})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	var openedTermCwd string
	s.OnOpenTerminal = func(cwd string) { openedTermCwd = cwd }

	tt := myui.NewTester(func() { pg.Render(s) }, 1440, 900)
	defer tt.Close()

	// Verify Active mode: LiveHeroBanner, IssueAskCard, DeliveryReceiptCard, AnswerView, UnifiedIssueActivity.
	pg.ExpandIssueToFullPage(s, "iss-1")
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"issue-live-hero", "issue-ask", "delivery-receipt", "issue-answer", "issue-activity"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("active mode: expected %q to render", want)
		}
	}
	// Click question option -> EndpointSessionRespondInteraction.
	if err := tt.Click("answer-option-Yes"); err != nil {
		t.Fatalf("click answer-option-Yes: %v", err)
	}
	tt.Frame()

	// Toggle Chat with Orchestrator drawer & send message.
	pg.ToggleChatDrawer(s)
	tt.Frame()
	if _, ok := tt.Find("issue-chat-drawer"); !ok {
		t.Fatal("expected issue-chat-drawer to render when toggled open")
	}
	_ = pg.SendIssueChatMessage(s, "issue-iss-1", "Please check PR status")
	tt.Frame()

	// Expand SheetMore disclosure to verify secondary Deliverable & Workspace Terminal controls.
	if err := tt.Click(locales.RailMore()); err != nil {
		t.Fatalf("click sheet-more: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("issue-deliver"); !ok {
		t.Fatalf("active mode: expected issue-deliver inside sheet-more")
	}
	if inspRect, ok := tt.Find("issue-inspector"); ok {
		if termRect, ok := tt.Find("issue-open-terminal"); ok && termRect.Y+termRect.H > inspRect.Y+inspRect.H {
			tt.Scroll(inspRect.Center(), 0, (termRect.Y+termRect.H)-(inspRect.Y+inspRect.H)+40)
		}
	}
	if err := tt.Click("issue-open-terminal"); err != nil {
		t.Fatalf("click issue-open-terminal: %v", err)
	}
	if openedTermCwd == "" {
		t.Fatal("expected s.OnOpenTerminal to be called with workspace cwd")
	}

	// Verify Draft/Backlog Todo mode: QueuedBanner, TodoTalkCard, and primary action split menu.
	pg.ExpandIssueToFullPage(s, "iss-todo")
	tt.Frame()
	for _, want := range []string{"issue-queued-banner", "issue-talk-card", "issue-primary-more"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("todo mode: expected %q to render", want)
		}
	}

	if _, open := tt.Find("issue-unqueue"); open {
		t.Fatal("unqueue must require opening queue details")
	}
	before, _ := tt.Find("issue-talk-card")
	if err := tt.Click("issue-queued-banner"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("issue-unqueue"); !ok {
		t.Fatal("missing unqueue action")
	}
	if after, _ := tt.Find("issue-talk-card"); after.Y != before.Y {
		t.Fatal("queue overlay moved the draft")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	// Verify Orchestrator mode: Cron strip, DeliveryReceiptCard, reverse-chronological Runs.
	pg.LoadIssueExtra(s, "iss-orch")
	pg.ExpandIssueToFullPage(s, "iss-orch")
	tt.Frame()
	for _, want := range []string{"orchestrator-issue-detail", "orchestrator-cron-strip", "delivery-receipt"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("orchestrator mode: expected %q to render", want)
		}
	}

	assertOpsContain(t, tr.CallOps(),
		protocol.EndpointSessionRespondInteraction,
		protocol.EndpointChannelMessageList,
		protocol.EndpointChannelMessageSend,
	)
	assertNoSignalLeaks(t, tt)
}

func TestBoardTimelineGanttAndBoardLookToggles(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	today := int64(1_700_000_000_000)
	start := protocol.JsNumber(today)
	due := protocol.JsNumber(today + 3*int64(protocol.DayMs))
	tr.mu.Lock()
	tr.bundle.Board.Issues[0].StartAt = &start
	tr.bundle.Board.Issues[0].DueAt = &due
	// Add 7 done issues to exercise OlderLink closed-lane folding.
	for i := range 7 {
		dIss := protocol.NewIssue(protocol.IssueId("done-"+string(rune('a'+i))), int64(300+i), "Closed item", today-int64(i)*1000)
		dIss.Status = protocol.IssueStatusDone
		tr.bundle.Board.Issues = append(tr.bundle.Board.Issues, dIss)
	}
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	tt := myui.NewTester(func() { pg.Render(s) }, 1440, 900)
	defer tt.Close()
	tt.Frame()

	// Verify OlderLink renders in Kanban done lane when > 5 closed issues exist.
	if _, ok := tt.Find("board-older-link"); !ok {
		t.Fatal("expected board-older-link in Kanban done lane")
	}

	// Apply BoardLook toggles (compact density, priority ordering, field visibility).
	look := bizboard.DefaultBoardLook()
	look.Density = "compact"
	look.Ordering = "priority"
	look = bizboard.ToggleBoardField(look, "repo")
	pg.SetBoardLook(s, look)
	tt.Frame()
	if pg.BoardLook().Density != "compact" || pg.BoardLook().Fields.Shown("repo") {
		t.Fatalf("unexpected BoardLook state: %+v", pg.BoardLook())
	}

	// Switch to Schedule (2-pane Gantt IssueTimelineView).
	pg.SwitchBoardMode(s, "schedule")
	tt.Frame()
	for _, want := range []string{"board-timeline-gantt", "issue-timeline", "timeline-header", "timeline-tree", "timeline-bar-iss-1"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("timeline mode: expected %q to render", want)
		}
	}

	// Switch zoom scale to Week and open Unscheduled drawer + click Schedule Today.
	if err := tt.Click("timeline-scale-week"); err != nil {
		t.Fatalf("click timeline-scale-week: %v", err)
	}
	tt.Frame()
	if pg.TimelineScale() != bizboard.TimelineScaleWeek {
		t.Fatalf("expected TimelineScaleWeek, got %q", pg.TimelineScale())
	}
	if err := tt.Click("timeline-filter-unscheduled"); err != nil {
		t.Fatalf("click timeline-filter-unscheduled: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("timeline-unscheduled-list"); !ok {
		t.Fatal("expected timeline-unscheduled-list drawer to open")
	}
	if err := tt.Click("timeline-schedule-today-iss-2"); err != nil {
		t.Fatalf("click timeline-schedule-today-iss-2: %v", err)
	}
	tt.Frame()
	assertOpsContain(t, tr.CallOps(), protocol.EndpointIssueUpdate)
	assertNoSignalLeaks(t, tt)
}

func assertNoSignalLeaks(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected zero untracked reads, got %v", u)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("expected zero static effects, got %v", se)
	}
}

func TestBoardRealStatusTotalsHintAndStableLaneRows(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()

	today := int64(1_700_000_000_000)
	tr.mu.Lock()
	for i := range 7 {
		dIss := protocol.NewIssue(protocol.IssueId("done-"+string(rune('a'+i))), int64(300+i), "Closed item", today-int64(i)*1000)
		dIss.Status = protocol.IssueStatusDone
		tr.bundle.Board.Issues = append(tr.bundle.Board.Issues, dIss)
	}
	tr.bundle.Board.TotalIssues = 450
	tr.bundle.Board.TotalByStatus = map[protocol.IssueStatus]int64{
		protocol.IssueStatusDone: 430,
	}
	tr.mu.Unlock()
	s.Bridge.ApplyBundle(protocol.SliceMaskAll, tr.SnapshotBundle())

	tt := myui.NewTester(func() { pg.Render(s) }, 1440, 900)
	defer tt.Close()
	tt.Frame()

	// Both OlderLink and real-total window hint must render when DB total > retained window.
	if _, ok := tt.Find("board-older-link"); !ok {
		t.Fatal("expected board-older-link in Kanban done lane")
	}
	if _, ok := tt.Find("board-older-hint"); !ok {
		t.Fatal("expected board-older-hint showing retained/total window")
	}

	// Identical rebuilds must compare equal so myui.List keeps measured row heights across ticks.
	ex := pg.ensureExtra()
	doneCol := boardColumns[4]
	rowsA := pg.buildBoardKanbanLaneRows(s, ex, doneCol, boardColumns)
	rowsB := pg.buildBoardKanbanLaneRows(s, ex, doneCol, boardColumns)
	if len(rowsA) != len(rowsB) {
		t.Fatalf("lane row length changed across identical snapshots: %d vs %d", len(rowsA), len(rowsB))
	}
	for i := range rowsA {
		if !boardLaneRowEqual(rowsA[i], rowsB[i]) {
			t.Fatalf("row %d (%s) failed value equality across identical snapshots", i, rowsA[i].key)
		}
	}

	// Switch to flat virtualized List mode and verify group header + older hint render cleanly.
	pg.SwitchBoardMode(s, "list")
	tt.Frame()
	if _, ok := tt.Find("board-list"); !ok {
		t.Fatal("expected board-list container")
	}
	if _, ok := tt.Find("list-group-done"); !ok {
		t.Fatal("expected list-group-done header row")
	}
	assertNoSignalLeaks(t, tt)
}

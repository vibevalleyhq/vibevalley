package desktop

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	pagesboard "vibevalley.dev/vibevalley/gui/pages/board"
	pagesdashboard "vibevalley.dev/vibevalley/gui/pages/dashboard"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// #007 Lane header total + blocked badge + flow rule tooltip
func TestBoardUX007LaneBlockedBadgeAndTooltip(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	board := sh.Bridge.Board()
	board.Issues[0].BlockedBy = []protocol.IssueId{"iss-2"}
	sh.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard)
	sh.Navigate(string(state.RouteBoard))

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	total, blocked := pagesboard.LaneStats(board.Issues, protocol.IssueStatusTodo)
	if total != 1 || blocked != 1 {
		t.Fatalf("expected todo total=1 blocked=1, got %d/%d", total, blocked)
	}
	if _, ok := tester.Find("board-lane-blocked-todo"); !ok {
		t.Fatalf("expected red blocked badge board-lane-blocked-todo in Todo header")
	}
	tip := pagesboard.LaneRuleTooltip(sh.App, protocol.IssueStatusInProgress, 2, 1)
	if !strings.Contains(tip, "WIP") || !strings.Contains(tip, "1") {
		t.Fatalf("expected informative lane flow rule tooltip, got %q", tip)
	}
	_ = wb
}

// #016 Issue detail modal collapsible accordions (Evidence, Dependencies, Activity)
func TestBoardUX016ModalCollapsibleAccordions(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	board := sh.Bridge.Board()
	board.Issues[0].PullRequest = &protocol.PullRequest{Number: 42, State: protocol.PullRequestStateOpen}
	board.Issues[0].BlockedBy = nil
	board.Issues[1].Parent = new(protocol.IssueId("iss-1"))
	sh.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard)

	sh.Navigate(string(state.RouteBoard))
	wb.Board.SelectIssue(sh.App, "iss-1")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if wb.Board.EvidenceOpen() || wb.Board.ActivityOpen() || wb.Board.DepsOpen("iss-1", false) {
		t.Fatalf("expected evidence/activity/non-blocked deps collapsed by default")
	}
	if err := tester.Click("issue-section-evidence"); err != nil {
		t.Fatalf("click issue-section-evidence: %v", err)
	}
	tester.Frame()
	if !wb.Board.EvidenceOpen() {
		t.Fatalf("expected evidence accordion to expand on click")
	}
	if _, ok := tester.Find("issue-section-activity"); ok {
		t.Fatal("empty changed-file disclosure duplicates activity")
	}
}

// #028 View mode switch preserves selected/focused issue and scrolls target view
func TestBoardUX028ModeSwitchPreservesSelectionAndScroll(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	wb.Board.HandleBoardKeyInput(sh.App, "j")
	wb.Board.HandleBoardKeyInput(sh.App, "j")
	focused := wb.Board.FocusedIssue()
	if focused == "" {
		t.Fatalf("expected focused issue before mode switch")
	}
	for _, mode := range []string{"list", "schedule", "calendar", "kanban"} {
		wb.Board.SwitchBoardMode(sh.App, mode)
		tester.Frame()
		if wb.Board.FocusedIssue() != focused {
			t.Fatalf("mode %s lost focused issue: got %q, want %q", mode, wb.Board.FocusedIssue(), focused)
		}
	}
}

// #035 Issue detail modal Prev/Next keeps modal mounted, resets scroll to 0, shows "N / M"
func TestBoardUX035ModalPrevNextScrollResetAndPosition(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	wb.Board.SelectIssue(sh.App, "iss-1")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	sh.ScrollState("board:modal:left").ScrollTo(0, 240)
	if _, ok := tester.Find("issue-modal-position"); !ok {
		t.Fatalf("expected issue-modal-position indicator in modal header")
	}
	if err := tester.Click("issue-step-next"); err != nil {
		t.Fatalf("click issue-step-next: %v", err)
	}
	tester.Frame()
	if wb.Board.SelectedIssue() != "iss-2" {
		t.Fatalf("expected SelectedIssueID=iss-2 after Next, got %q", wb.Board.SelectedIssue())
	}
	if y := sh.ScrollState("board:modal:left").Y(); y != 0 {
		t.Fatalf("expected left modal scroll reset to 0 on Next, got %v", y)
	}
}

// #041 Board keyboard navigation (J/K, H/L column switch, Enter detail, P priority, C create, S status)
func TestBoardUX041KeyboardNavigationColumnsEnterAndPriority(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// j focuses iss-1 (todo); l switches focus right to iss-2 (in_progress); h switches back to iss-1.
	wb.Board.HandleBoardKeyInput(sh.App, "j")
	if got := wb.Board.FocusedIssue(); got != "iss-1" {
		t.Fatalf("expected focus iss-1, got %q", got)
	}
	wb.Board.HandleBoardKeyInput(sh.App, "l")
	if got := wb.Board.FocusedIssue(); got != "iss-2" {
		t.Fatalf("expected l to switch column focus to iss-2, got %q", got)
	}
	wb.Board.HandleBoardKeyInput(sh.App, "h")
	if got := wb.Board.FocusedIssue(); got != "iss-1" {
		t.Fatalf("expected h to switch column focus back to iss-1, got %q", got)
	}

	// p opens priority menu, 1 sets urgent optimistically and dispatches issue.update.
	wb.Board.HandleBoardKeyInput(sh.App, "p")
	tester.Frame()
	if !wb.Board.KeyboardState().PriorityMenuOpen {
		t.Fatalf("expected PriorityMenuOpen=true after 'p'")
	}
	wb.Board.HandleBoardKeyInput(sh.App, "1")
	tester.Frame()
	if wb.Board.KeyboardState().PriorityMenuOpen {
		t.Fatalf("expected PriorityMenuOpen=false after picking '1'")
	}
	eff := wb.Board.EffectiveIssues(sh.Bridge.Board())
	if pagesboard.FindIssueByID(eff, "iss-1").Priority != protocol.PriorityUrgent {
		t.Fatalf("expected iss-1 optimistic priority=urgent")
	}
	assertOpsContain(t, stub.CallOps(), protocol.OpIssueUpdate.ID())

	// Enter opens full Issue Detail Modal.
	wb.Board.HandleBoardKeyInput(sh.App, "Enter")
	tester.Frame()
	if wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected Enter to open detail modal for iss-1, got %q", wb.Board.SelectedIssue())
	}
}

// #052 Optimistic Kanban drag move + conflict rollback with toast
func TestBoardUX052OptimisticDragAndConflictRollback(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Move iss-1 from todo -> in_review: effective projection updates immediately.
	wb.Board.MoveOrPlaceIssue(sh.App, "iss-1", protocol.IssueStatusTodo, protocol.IssueStatusInReview, "")
	eff := wb.Board.EffectiveIssues(sh.Bridge.Board())
	if got := pagesboard.FindIssueByID(eff, "iss-1").Status; got != protocol.IssueStatusInReview {
		t.Fatalf("expected optimistic status=in_review immediately, got %s", got)
	}
	tot, _ := pagesboard.LaneStats(eff, protocol.IssueStatusInReview)
	if tot != 1 {
		t.Fatalf("expected in_review count=1 immediately, got %d", tot)
	}

	// Conflict on next move rolls back card to original lane & pushes error toast.
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpIssueStatusUpdate.Op() {
			return bridge.CallReply{}, errors.New("version conflict")
		}
		return bridge.CallReply{}, nil
	}
	wb.Board.MoveOrPlaceIssue(sh.App, "iss-2", protocol.IssueStatusInProgress, protocol.IssueStatusDone, "")
	eff = wb.Board.EffectiveIssues(sh.Bridge.Board())
	if got := pagesboard.FindIssueByID(eff, "iss-2").Status; got != protocol.IssueStatusInProgress {
		t.Fatalf("expected conflict rollback to in_progress, got %s", got)
	}
	if len(sh.Toasts.Items()) == 0 {
		t.Fatalf("expected error toast on move conflict")
	}
}

// #053 Optimistic checklist toggle updates progress bar immediately (3/4 -> 4/4)
func TestBoardUX053OptimisticChecklistProgressAndPriority(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	board := sh.Bridge.Board()
	board.Issues[0].Description = "- [x] A\n- [x] B\n- [x] C\n- [ ] D"
	sh.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard)
	wb.Board.SelectIssue(sh.App, "iss-1")

	if !wb.Board.ToggleIssueChecklistItem(sh.App, board.Issues[0], 3) {
		t.Fatalf("expected ToggleIssueChecklistItem to succeed")
	}
	eff := pagesboard.FindIssueByID(wb.Board.EffectiveIssues(board), "iss-1")
	if eff == nil || eff.Acceptance == nil || eff.Acceptance.Passed != 4 || eff.Acceptance.Total != 4 {
		t.Fatalf("expected optimistic acceptance 4/4 immediately, got %+v", eff)
	}
}

// #064 Undo move / cancel / delete via Toast action and Cmd+Z
func TestBoardUX064BoardUndoToastAndCmdZ(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))

	// Move iss-1 todo -> done, then undo via Cmd+Z restores todo.
	wb.Board.MoveIssueStatus(sh.App, "iss-1", protocol.IssueStatusDone)
	if got := pagesboard.FindIssueByID(wb.Board.EffectiveIssues(sh.Bridge.Board()), "iss-1").Status; got != protocol.IssueStatusDone {
		t.Fatalf("expected iss-1 in done, got %s", got)
	}
	if len(sh.Toasts.Items()) == 0 {
		t.Fatalf("expected Undo toast after move")
	}
	res := wb.Board.HandleBoardKeyInput(sh.App, "Cmd+Z")
	if !res.Handled {
		t.Fatalf("expected Cmd+Z to be handled")
	}
	if got := pagesboard.FindIssueByID(wb.Board.EffectiveIssues(sh.Bridge.Board()), "iss-1").Status; got != protocol.IssueStatusTodo {
		t.Fatalf("expected Cmd+Z to restore iss-1 to todo, got %s", got)
	}

	// Delete iss-2 soft-hides it and pushes Undo toast; triggering toast action restores via issue.create.
	_ = wb.Board.DeleteBoardIssue(sh.App, "iss-2")
	if pagesboard.FindIssueByID(wb.Board.EffectiveIssues(sh.Bridge.Board()), "iss-2") != nil {
		t.Fatalf("expected deleted iss-2 hidden optimistically")
	}
	items := sh.Toasts.Items()
	lastToast := items[len(items)-1]
	if !sh.Toasts.TriggerAction(lastToast.ID) {
		t.Fatalf("expected Undo toast action to trigger")
	}
	assertOpsContain(t, stub.CallOps(), protocol.OpIssueDelete.ID(), protocol.OpIssueCreate.ID())
}

// #079 Filtered 0-result centered empty state with active tags + one-click Clear Filters
func TestBoardUX079FilteredZeroResultsAndClearButton(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	wb.Board.Filter.Set("nonexistent-xyz-token")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("board-filtered-empty"); !ok {
		t.Fatalf("expected centered board-filtered-empty state when filters match 0 issues")
	}
	if _, ok := tester.Find("board-active-filter-tags"); !ok {
		t.Fatalf("expected active filter tags listed in empty state")
	}
	if err := tester.Click("board-clear-filters"); err != nil {
		t.Fatalf("click board-clear-filters: %v", err)
	}
	tester.Frame()
	if wb.Board.Filter.Peek() != "" {
		t.Fatalf("expected BoardFilter cleared, got %q", wb.Board.Filter.Peek())
	}
	if _, ok := tester.Find("board-col-todo"); !ok {
		t.Fatalf("expected Kanban lanes restored after clearing filters")
	}
}

// #091 New issue inherits active BoardRepoFilter and clicked lane Status
func TestBoardUX091CreateInheritsRepoAndLaneStatus(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpIssueCreate.Op() {
			raw, _ := json.Marshal(map[string]any{"id": "iss-new-91", "status": "backlog"})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}
	wb.Board.SetRepoFilter("core-gateway")

	wb.Board.TriggerNewIssueInLane(sh.App, protocol.IssueStatusInProgress)
	if err := wb.Board.CreateBoardIssueWithContext(sh.App, "Inherited issue", "desc", "", wb.Board.CurrentCreateStatus(), protocol.PriorityHigh); err != nil {
		t.Fatalf("CreateBoardIssueWithContext: %v", err)
	}

	var createReq protocol.IssueRequest
	var movedTo protocol.IssueStatus
	stub.mu.Lock()
	for _, entry := range stub.log {
		switch entry.Op {
		case protocol.OpIssueCreate.Op():
			_ = json.Unmarshal(entry.Payload, &createReq)
		case protocol.OpIssueStatusUpdate.Op():
			var mv protocol.IssueStatusUpdateInput
			if json.Unmarshal(entry.Payload, &mv) == nil && mv.Id == "iss-new-91" {
				movedTo = mv.Status
			}
		}
	}
	stub.mu.Unlock()

	if createReq.Repo == nil || *createReq.Repo != "core-gateway" {
		t.Fatalf("expected inherited Repo=core-gateway, got %v", createReq.Repo)
	}
	if movedTo != protocol.IssueStatusInProgress {
		t.Fatalf("expected new issue moved to inherited lane in_progress, got %q", movedTo)
	}
}

// #102 Previewing an issue preserves the draft and leaves the issue untouched.
func TestBoardUX102StartIssueInProjects(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	label := locales.BoardBringToProjectChat()
	if _, ok := tester.Find(label); !ok {
		label = locales.BoardChooseProject()
	}
	wb.Projects.ChatDraft.Set("Keep me")
	if err := tester.Click(label); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("expected project preview, got %s", sh.CurrentRoute())
	}
	if got := wb.Projects.ChatDraft.Peek(); got != "Keep me" {
		t.Fatalf("preview overwrote draft: %q", got)
	}
	for _, op := range stub.CallOps() {
		if op == protocol.OpIssueStatusUpdate.Op() || op == protocol.OpSessionOpenWorkspace.Op() {
			t.Fatalf("preview unexpectedly called %s", op)
		}
	}
	if err := tester.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteBoard {
		t.Fatal("cancel did not restore board")
	}
}

// #034, #042, #054, #063, #106: Inbox focus continuity, keyboard triage, optimistic archive, archive-all undo, inline quick reply
func TestInboxUX034_042_054_063_106(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteInbox))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// #042: J moves focus to inb-1; U toggles read/unread.
	if !wb.Inbox.HandleKeyInput(sh.App, "j") {
		t.Fatalf("expected j handled")
	}
	if wb.Inbox.FocusedID() != "inb-1" {
		t.Fatalf("expected focused inb-1, got %q", wb.Inbox.FocusedID())
	}
	wb.Inbox.HandleKeyInput(sh.App, "u")
	if !wb.Inbox.IsItemRead("inb-1") {
		t.Fatalf("expected u to toggle inb-1 read state")
	}
	wb.Inbox.HandleKeyInput(sh.App, "u")
	if wb.Inbox.IsItemRead("inb-1") {
		t.Fatalf("expected second u to mark inb-1 unread again")
	}

	// #106: R opens inline quick reply; sending posts to #general & marks read.
	wb.Inbox.HandleKeyInput(sh.App, "r")
	tester.Frame()
	if _, ok := tester.Find("inbox-inline-reply-inb-1"); !ok {
		t.Fatalf("expected inline reply bar for inb-1")
	}
	if !wb.Inbox.SendInlineReply(sh.App, sh.Bridge.Inbox().Items[0], "Looking at the PR now!") {
		t.Fatalf("expected SendInlineReply to succeed")
	}
	if !wb.Inbox.IsItemRead("inb-1") {
		t.Fatalf("expected inb-1 automatically marked read after inline reply")
	}
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelMessageSend.ID())

	// #034 & #054: E archives focused item, advances focus smoothly to inb-2, and deducts sidebar badge count immediately.
	wb.Inbox.SetFocusedID("inb-1")
	wb.Inbox.HandleKeyInput(sh.App, "e")
	if wb.Inbox.FocusedID() != "inb-2" {
		t.Fatalf("expected focus to advance smoothly to inb-2 after archiving inb-1, got %q", wb.Inbox.FocusedID())
	}
	tester.Frame()
	if _, ok := tester.Find("inbox-item-inb-1"); ok || sh.InboxUnread() != 1 {
		t.Fatal("archived item stayed visible or changed another item's badge")
	}

	// #063: Archive All removes remaining items and pushes 6s Undo toast; clicking Undo restores unread state & slice items!
	wb.Inbox.ArchiveAll(sh.App)
	tester.Frame()
	if _, ok := tester.Find("inbox-item-inb-2"); ok || sh.InboxUnread() != 0 || len(sh.Bridge.Inbox().Items) != 2 {
		t.Fatal("archive all must hide items locally and preserve the server snapshot")
	}
	toasts := sh.Toasts.Items()
	if len(toasts) == 0 {
		t.Fatalf("expected Undo toast after ArchiveAll")
	}
	last := toasts[len(toasts)-1]
	if !sh.Toasts.TriggerAction(last.ID) {
		t.Fatalf("expected ArchiveAll Undo action to execute")
	}
	if sh.IsInboxArchived("inb-2") {
		t.Fatalf("expected inb-2 restored from archive after Undo")
	}
	if wb.Inbox.IsItemRead("inb-2") {
		t.Fatalf("expected inb-2 unread status restored after Undo")
	}
	tester.Frame()
	if _, ok := tester.Find("inbox-item-inb-2"); !ok || sh.InboxUnread() != 1 || !sh.IsInboxArchived("inb-1") {
		t.Fatal("undo did not restore exactly the visible and unread state before archive all")
	}
}

// #022 & #094: Dashboard progressive disclosure + time/work-state awareness & dynamic priority ranking
func TestDashboardUX022_094ProgressiveDisclosureAndWorkStatePriority(t *testing.T) {
	wb, sh, _ := newDashboardFixtureWorkbench(t, false)
	// Inject a stuck approval inbox item + morning greeting check.
	inbox := *sh.Bridge.Inbox()
	inbox.Items = append(inbox.Items, protocol.InboxItem{
		Id:     "inb-approval",
		Kind:   protocol.InboxKindAsk,
		Who:    "Claude Worker",
		Text:   "Need approval for shell.exec",
		Target: protocol.NewInboxTargetSession("sess-stuck-1"),
		Words:  protocol.InboxWords{Title: "Approve shell.exec", Body: "Needs approval"},
	})
	sh.Bridge.ApplyBundle(protocol.SliceMaskInbox, protocol.SliceBundle{Seq: 2, Inbox: inbox})
	sh.BumpSlice(protocol.SliceMaskInbox)
	sh.Navigate("/dashboard")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// #094: Time-of-day greeting varies by hour.
	morning, _ := pagesdashboard.TimeGreeting(sh.App, time.Date(2026, 5, 1, 9, 0, 0, 0, time.Local))
	evening, _ := pagesdashboard.TimeGreeting(sh.App, time.Date(2026, 5, 1, 20, 0, 0, 0, time.Local))
	if morning == evening {
		t.Fatalf("expected distinct morning vs evening greeting, both %q", morning)
	}

	// #094: Stuck approval is pinned #1 in decision queue and sections put decisions first.
	decisions := wb.Dashboard.BuildDecisionQueue(sh.App, sh.Bridge.Board(), sh.Bridge.Sessions(), sh.Bridge.Inbox())
	if len(decisions) == 0 || decisions[0].Category != "approval" || decisions[0].Item.Title != "Approve shell.exec" {
		t.Fatalf("expected stuck approval pinned #1, got %+v", decisions)
	}
	order := pagesdashboard.ComputeSectionOrder(decisions, nil)
	if !slices.Equal(order, []string{"decisions", "secondary", "digest"}) {
		t.Fatalf("expected decisions pinned first, got %v", order)
	}

	// #022: Decision card & Hero rendered; secondary metrics toggle collapses & re-expands cleanly.
	if _, ok := tester.Find("dashboard-context-hero"); !ok {
		t.Fatalf("expected dashboard-context-hero")
	}
	if _, ok := tester.Find("dashboard-decision-card"); !ok {
		t.Fatalf("expected dashboard-decision-card")
	}
	if wb.Dashboard.SecondaryOpen() {
		t.Fatalf("expected secondary metrics initially collapsed")
	}
	if err := tester.Click("dashboard-toggle-metrics"); err != nil {
		t.Fatalf("click dashboard-toggle-metrics: %v", err)
	}
	tester.Frame()
	if !wb.Dashboard.SecondaryOpen() {
		t.Fatalf("expected secondary metrics expanded after toggle")
	}
	if _, ok := tester.Find("dashboard-kpi-row"); !ok {
		t.Fatalf("expected KPI row after expansion")
	}
}

func TestInboxInlineReplyIsolatedRetryAndRead(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/inbox")
	item := sh.Bridge.Inbox().Items[0]
	var sends []protocol.SayRequest
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAttachmentCreate.Op():
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"draft-file"}`)}, nil
		case protocol.OpChannelMessageSend.Op():
			var req protocol.SayRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return bridge.CallReply{}, err
			}
			sends = append(sends, req)
			if len(sends) == 1 {
				if wb.Inbox.SendInlineReply(sh.App, item, "duplicate") {
					t.Error("accepted a concurrent submission")
				}
				return bridge.CallReply{}, errors.New("delivery timeout")
			}
		case protocol.OpIssueCommentCreate.Op():
			return bridge.CallReply{}, errors.New("closed issue")
		}
		return bridge.CallReply{}, nil
	}
	wb.Channels.SetSelectedChannel("general")
	wb.Channels.ChannelDraft.Set("unrelated draft")
	wb.Channels.SetPendingChannelNoteCard(sh.App, "note-arch")
	wb.Channels.SetChannelReplyingMessage(sh.App, &protocol.ChatMessage{Number: 41})
	if err := wb.Channels.UploadChannelAttachment(sh.App, "private.md", "text/markdown", []byte("draft")); err != nil {
		t.Fatal(err)
	}
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("inbox-reply-toggle-inb-1")
	tt.Type("reply only")
	tt.Frame()
	click("inbox-reply-send-inb-1")
	if wb.Inbox.IsItemRead(item.Id) || len(sends) != 1 || !strings.Contains(strings.Join(tt.Texts(), " "), "delivery timeout") || len(sh.Toasts.Items()) != 0 {
		t.Fatalf("failed reply lost its error or was marked successful: %+v %v", sends, tt.Texts())
	}
	click("inbox-reply-toggle-inb-2")
	tt.Type("issue response")
	tt.Frame()
	click("inbox-reply-send-inb-2")
	if wb.Inbox.IsItemRead("inb-2") || !strings.Contains(strings.Join(tt.Texts(), " "), "closed issue") {
		t.Fatal("issue failure was ignored")
	}
	click("inbox-reply-toggle-inb-1")
	click("inbox-reply-send-inb-1")
	if len(sends) != 2 || !wb.Inbox.IsItemRead(item.Id) || sh.InboxUnread() != 1 || len(sh.Toasts.Items()) != 1 {
		t.Fatalf("retry: %+v, %v", sends, sh.Toasts.Items())
	}
	for _, req := range sends {
		if req.Id != "general" || req.Text != "reply only" || req.ReplyTo != nil || req.Attachments != nil || req.SendKey == nil || *req.SendKey == "" || *req.SendKey != *sends[0].SendKey {
			t.Fatalf("unexpected wire reply: %+v", req)
		}
	}
	if wb.Channels.ChannelDraft.Peek() != "unrelated draft" || wb.Channels.PendingNoteCardID() != "note-arch" || wb.Channels.ReplyingMessage() == nil || wb.Channels.ReplyingMessage().Number != 41 || len(wb.Channels.LocalMessagesFor("general")) != 0 {
		t.Fatal("reply consumed the channel composer")
	}
	if wb.Inbox.SendInlineReply(sh.App, item, "reply only") || len(sends) != 2 || slices.Contains(stub.CallOps(), "inbox.markRead") {
		t.Fatal("completed reply was resent or marked via unsupported RPC")
	}
}

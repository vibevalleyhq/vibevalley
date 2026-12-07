package views

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubInProc struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	calls  []string
}

func (st *stubInProc) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.calls = append(st.calls, op)
	st.bundle.Seq++
	seq := st.bundle.Seq
	st.mu.Unlock()
	return bridge.CallReply{Seq: seq}, nil
}

func (st *stubInProc) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubInProc) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubInProc) CallOps() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]string, len(st.calls))
	copy(out, st.calls)
	return out
}

func newSeededWorkbench(t *testing.T) (*Workbench, *shell.Shell, *stubInProc) {
	t.Helper()
	repo := "vibevalley"
	agent := "laozhou"
	iss1 := protocol.NewIssue("iss-1", 101, "Implement native Kanban", 1_700_000_000_000)
	iss1.Status = protocol.IssueStatusTodo
	iss1.Priority = protocol.PriorityHigh
	iss1.Repo = &repo
	iss1.AssignedAgent = &agent
	iss1.Description = "Build pure-Go Kanban drag-and-drop and schedule timeline"
	iss1.Tags = []string{"desktop", "ui"}
	iss1.Acceptance = &protocol.AcceptanceProgress{Passed: 3, Failed: 0, Pending: 1, Total: 4}
	iss1.Findings = []protocol.Finding{{Id: "f1", Text: "Verify schedule toggle", At: 1_700_000_000_000, Resolved: false}}
	iss1.Questions = []protocol.Question{{Question: "Should archived items hide by default?"}}
	iss1.Moves = []protocol.IssueMoveOption{
		{To: protocol.IssueStatusInProgress, Does: protocol.IssueMoveTrack},
		{To: protocol.IssueStatusDone, Does: protocol.IssueMoveComplete},
	}

	iss2 := protocol.NewIssue("iss-2", 102, "Ship voice status bar", 1_700_000_010_000)
	iss2.Status = protocol.IssueStatusInProgress
	iss2.Repo = &repo

	unread := int64(2)
	orch := "orchestrator"
	chGeneral := protocol.Channel{
		Id:           "general",
		Type:         protocol.ChannelTypeChannel,
		Default:      true,
		Category:     "Workspace",
		Title:        "general",
		Description:  "Main engineering room",
		Repo:         &repo,
		Orchestrator: &orch,
		Unread:       &unread,
		Last:         &protocol.ChannelLast{Name: "Orchestrator", Text: "Ready for release check", At: 1_700_000_020_000},
	}
	archivedAt := int64(1_699_000_000_000)
	chOld := protocol.Channel{
		Id:       "legacy",
		Type:     protocol.ChannelTypeChannel,
		Title:    "legacy",
		Archived: &archivedAt,
	}

	mentionMsg := protocol.ChatMessage{
		Id:      "msg-1",
		Number:  1,
		Channel: "general",
		Name:    "Laozhou",
		Text:    "@user please check the design note",
		Note:    &protocol.NoteCard{ID: "note-design-1", Title: "Design Spec", NoteType: protocol.NoteTypeDoc},
	}

	inboxItems := []protocol.InboxItem{
		{
			Id:     "inb-1",
			Kind:   protocol.InboxKindMention,
			From:   protocol.InboxFrom{Kind: protocol.InboxFromKindSession},
			Who:    "Laozhou",
			Text:   "@user check PR",
			Target: protocol.NewInboxTargetChat("general"),
			Words:  protocol.InboxWords{Label: "Mention", Title: "Mentioned in #general", Body: "@user check PR"},
		},
		{
			Id:     "inb-2",
			Kind:   protocol.InboxKindReview,
			From:   protocol.InboxFrom{Kind: protocol.InboxFromKindSession},
			Who:    "Worker",
			Text:   "Ready for review",
			Target: protocol.NewInboxTargetIssue("iss-1"),
			Words:  protocol.InboxWords{Label: "Review", Title: "Issue #101 ready", Body: "All tests pass"},
		},
	}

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
						Lane: protocol.IssueLaneTodo,
						Schedule: &protocol.IssueScheduleSpan{
							StartMs: startMs, EndMs: endMs, DurationDays: 3,
						},
					},
				},
				Schedule: protocol.BoardSchedule{
					TodayDayMs: startMs,
					Scheduled: []protocol.BoardScheduleEntry{
						{IssueId: "iss-1", Span: protocol.IssueScheduleSpan{StartMs: startMs, EndMs: endMs, DurationDays: 3}},
					},
					UnscheduledIds: []protocol.IssueId{"iss-2"},
				},
			},
			RepoHealth: []protocol.RepoHealth{{Repo: "vibevalley", Status: protocol.RepoHealthStatusOnTrack}},
		},
		Collab: protocol.CollabSlice{
			Seq: 1,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{chGeneral, chOld},
				UserMentions: []protocol.UserMention{
					{Channel: "general", Address: "#general", Message: mentionMsg},
				},
			},
			ChannelSummary: protocol.ChannelSummary{
				UnreadTotal: 2,
				UnreadUnder: map[string]int64{"general": 2},
			},
			Connectors: []protocol.ConnectorStatus{{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateConnected}},
		},
		Inbox: protocol.InboxSlice{
			Seq:        1,
			Items:      inboxItems,
			Call:       protocol.CallStateIdle,
			CallReason: "Standby",
		},
	}

	stub := &stubInProc{bundle: bundle}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), true)
	wb := NewWorkbench()
	wb.Bind(sh)
	return wb, sh, stub
}

func TestBoardKanbanDragFSMScheduleAndDetail(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))

	tester := myui.NewTester(sh.View, 1280, 800)
	tester.Frame()

	// Select issue card -> opens detail drawer.
	if err := tester.Click("#101 Implement native Kanban"); err != nil {
		t.Fatalf("click issue card: %v", err)
	}
	tester.Frame()
	if wb.SelectedIssueID != "iss-1" {
		t.Fatalf("expected SelectedIssueID=iss-1, got %q", wb.SelectedIssueID)
	}

	// Explicit Kanban Drag FSM: DragIdle -> DragDragging -> DragDropTarget -> Drop (optimistic RPC).
	if wb.Drag.Phase != DragIdle {
		t.Fatalf("expected DragIdle initially, got %d", wb.Drag.Phase)
	}
	wb.BeginIssueDrag(sh, "iss-1", protocol.IssueStatusTodo)
	tester.Frame()
	if wb.Drag.Phase != DragDragging || wb.Drag.IssueID != "iss-1" {
		t.Fatalf("expected DragDragging for iss-1, got %+v", wb.Drag)
	}
	wb.HoverIssueDrag(sh, protocol.IssueStatusInReview)
	tester.Frame()
	if wb.Drag.Phase != DragDropTarget || wb.Drag.HoverStatus != protocol.IssueStatusInReview {
		t.Fatalf("expected DragDropTarget on in_review, got %+v", wb.Drag)
	}
	wb.DropIssueDrag(sh, protocol.IssueStatusInReview)
	tester.Frame()
	if wb.Drag.Phase != DragIdle {
		t.Fatalf("expected DragIdle after drop, got %+v", wb.Drag)
	}
	ops := stub.CallOps()
	if len(ops) == 0 || ops[0] != "issue.status" {
		t.Fatalf("expected optimistic issue.status RPC call, got %v", ops)
	}

	// Switch to Schedule timeline mode via header button.
	if err := tester.Click("Schedule"); err != nil {
		t.Fatalf("click Schedule toggle: %v", err)
	}
	tester.Frame()
	if wb.BoardMode != "schedule" {
		t.Fatalf("expected BoardMode=schedule, got %q", wb.BoardMode)
	}
}

func TestChannelsComposerOptimisticSendAndNoteCardNav(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))

	tester := myui.NewTester(sh.View, 1280, 800)
	tester.Frame()

	// Set draft + attach a NoteCard, then click Send.
	wb.ChannelDraft.Set("Shipping native Go composer")
	wb.SetPendingChannelNoteCard(sh, "note-release-1")
	tester.Frame()

	if err := tester.Click("Send"); err != nil {
		t.Fatalf("click Send: %v", err)
	}
	tester.Frame()

	msgs := wb.LocalMessages["general"]
	if len(msgs) != 1 || !msgs[0].Optimistic || msgs[0].NoteCardID != "note-release-1" {
		t.Fatalf("expected 1 optimistic local message with NoteCard, got %+v", msgs)
	}
	ops := stub.CallOps()
	if len(ops) == 0 || ops[0] != "channel.send" {
		t.Fatalf("expected channel.send optimistic RPC, got %v", ops)
	}

	// Click embedded NoteCard -> navigates to /notes/note-release-1.
	if err := tester.Click("NoteCard note-release-1"); err != nil {
		t.Fatalf("click NoteCard: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteNotes {
		t.Fatalf("expected RouteNotes after clicking NoteCard, got %s", sh.Route)
	}
}

func TestInboxFiltersBatchActionsVoiceBarAndNavigation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteInbox))

	tester := myui.NewTester(sh.View, 1280, 800)
	tester.Frame()

	// Filter tabs: Mentions -> All
	if err := tester.Click("Mentions"); err != nil {
		t.Fatalf("click Mentions filter: %v", err)
	}
	tester.Frame()
	if wb.InboxFilter != "mentions" {
		t.Fatalf("expected InboxFilter=mentions, got %q", wb.InboxFilter)
	}
	if err := tester.Click("All"); err != nil {
		t.Fatalf("click All filter: %v", err)
	}
	tester.Frame()

	// Live Voice Call bar: Start -> Mute -> End
	if err := tester.Click("Start Call"); err != nil {
		t.Fatalf("click Start Call: %v", err)
	}
	tester.Frame()
	if !sh.Voice.Snapshot().Active {
		t.Fatalf("expected Voice active after Start Call")
	}
	if err := tester.Click("Mute"); err != nil {
		t.Fatalf("click Mute: %v", err)
	}
	tester.Frame()
	if !sh.Voice.Snapshot().Muted {
		t.Fatalf("expected Voice muted after Mute")
	}
	if err := tester.Click("End Call"); err != nil {
		t.Fatalf("click End Call: %v", err)
	}
	tester.Frame()
	if sh.Voice.Snapshot().Active {
		t.Fatalf("expected Voice inactive after End Call")
	}

	// Click inbox item -> navigates to target issue on Board.
	if err := tester.Click("Open Inbox inb-2"); err != nil {
		t.Fatalf("click inbox item inb-2: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteBoard || wb.SelectedIssueID != "iss-1" {
		t.Fatalf("expected RouteBoard + SelectedIssueID=iss-1, got route=%s issue=%q", sh.Route, wb.SelectedIssueID)
	}

	// Navigate back to Inbox and run batch Mark All Read + Archive All.
	sh.Navigate(string(shell.RouteInbox))
	tester.Frame()
	if err := tester.Click("Mark All Read"); err != nil {
		t.Fatalf("click Mark All Read: %v", err)
	}
	tester.Frame()
	if ops := stub.CallOps(); len(ops) == 0 || ops[len(ops)-1] != "inbox.markRead" {
		t.Fatalf("expected inbox.markRead optimistic call, got %v", ops)
	}
	if err := tester.Click("Archive All"); err != nil {
		t.Fatalf("click Archive All: %v", err)
	}
	tester.Frame()
	if !wb.InboxArchived["inb-1"] || !wb.InboxArchived["inb-2"] {
		t.Fatalf("expected all inbox items archived, got %+v", wb.InboxArchived)
	}
}

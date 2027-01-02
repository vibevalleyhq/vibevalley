package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesboard "vibevalley.dev/vibevalley/gui/pages/board"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type stubCall struct {
	Op      string
	Payload json.RawMessage
}

type stubInProc struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	calls  []string
	log    []stubCall
	callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)
}

func (st *stubInProc) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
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
	if op == protocol.OpChannelThreadCreate.Op() {
		return bridge.CallReply{Seq: seq, Payload: json.RawMessage(`"thread-answered"`)}, nil
	}
	if op == protocol.OpConnectorOutboxClear.Op() {
		var input protocol.ConnectorOutboxClearInput
		_ = json.Unmarshal(payload, &input)
		resp, _ := json.Marshal(protocol.ConnectorOutboxClearResult{Id: input.Id})
		return bridge.CallReply{Seq: seq, Payload: resp}, nil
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

func newSeededWorkbench(t *testing.T) (*Workbench, *Shell, *stubInProc) {
	t.Helper()
	repo := "vibevalley"
	agent := "laozhou"
	iss1 := protocol.NewIssue("iss-1", 101, "Implement native Kanban", 1_700_000_000_000)
	iss1.Status = protocol.IssueStatusTodo
	iss1.BodyNoteId = "note-iss-1"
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
	iss2.BodyNoteId = "note-iss-2"
	iss2.Repo = &repo

	unread := int64(2)
	chMembers := []string{"agent:vivian"}
	chGeneral := protocol.Channel{
		Id:          "general",
		Type:        protocol.ChannelTypeChannel,
		Default:     true,
		Category:    "Workspace",
		Title:       "general",
		Description: "Main engineering room",
		Repo:        &repo,
		Members:     &chMembers,
		Unread:      &unread,
		Last:        &protocol.ChannelLast{Name: "Orchestrator", Text: "Ready for release check", At: 1_700_000_020_000},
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
	sh := NewShell(b, platform.NewHost(), true)
	b.SetOnWakeSlice(sh.Store.SyncSignalsFromBridge)
	wb := NewWorkbench()
	wb.Bind(sh)
	return wb, sh, stub
}

func TestBoardKanbanDragFSMScheduleAndDetail(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))

	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Verify all 6 status columns are visible by default with identical fixed lane width.
	allCols := []string{
		"board-col-backlog",
		"board-col-todo",
		"board-col-in_progress",
		"board-col-in_review",
		"board-col-done",
		"board-col-canceled",
	}
	var expectedColW float32
	for _, lbl := range allCols {
		el, ok := tester.Find(lbl)
		if !ok {
			t.Fatalf("expected default Kanban column %q to be visible", lbl)
		}
		if expectedColW == 0 {
			expectedColW = el.W
		} else if el.W != expectedColW {
			t.Fatalf("column %q width = %v, want fixed %v", lbl, el.W, expectedColW)
		}
	}
	cardBeforeDrag, ok := tester.Find("#101 Implement native Kanban")
	if !ok {
		t.Fatalf("expected issue card #101 to be present")
	}
	cardWBefore := cardBeforeDrag.W

	// Select issue card -> opens centered detail modal without squeezing board.
	if err := tester.Click("#101 Implement native Kanban"); err != nil {
		t.Fatalf("click issue card: %v", err)
	}
	tester.Frame()
	if wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected SelectedIssueID=iss-1, got %q", wb.Board.SelectedIssue())
	}
	// Close modal via Close button, then re-open to verify drag dismissal.
	if err := tester.Click("关闭详情"); err != nil {
		t.Fatalf("close issue detail modal: %v", err)
	}
	tester.Frame()
	if wb.Board.SelectedIssue() != "" {
		t.Fatalf("expected SelectedIssueID empty after closing modal, got %q", wb.Board.SelectedIssue())
	}
	if err := tester.Click("#101 Implement native Kanban"); err != nil {
		t.Fatalf("re-open issue card: %v", err)
	}
	tester.Frame()
	if wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected SelectedIssueID=iss-1 on reopen, got %q", wb.Board.SelectedIssue())
	}

	// Explicit Kanban Drag FSM: DragIdle -> DragDragging -> DragDropTarget -> Drop (optimistic RPC).
	if wb.Board.Drag.Phase != pagesboard.DragIdle {
		t.Fatalf("expected DragIdle initially, got %d", wb.Board.Drag.Phase)
	}
	wb.Board.BeginIssueDrag(sh.App, "iss-1", protocol.IssueStatusTodo)
	tester.Frame()
	if wb.Board.Drag.Phase != pagesboard.DragDragging || wb.Board.Drag.IssueID != "iss-1" {
		t.Fatalf("expected DragDragging for iss-1, got %+v", wb.Board.Drag)
	}
	wb.Board.HoverIssueDrag(sh.App, protocol.IssueStatusInReview)
	tester.Frame()
	if wb.Board.Drag.Phase != pagesboard.DragDropTarget || wb.Board.Drag.HoverStatus != protocol.IssueStatusInReview {
		t.Fatalf("expected DragDropTarget on in_review, got %+v", wb.Board.Drag)
	}
	if _, ok := tester.Find("drop-placeholder-in_review"); !ok {
		t.Fatalf("expected legacy Ghost card drop-placeholder-in_review while hovering in_review")
	}
	if todoCol, ok := tester.Find("board-col-todo"); !ok || todoCol.W != expectedColW {
		t.Fatalf("lane width changed during drag: got %v, want fixed %v", todoCol.W, expectedColW)
	}
	if cardDuringDrag, ok := tester.Find("#101 Implement native Kanban"); ok && cardDuringDrag.W != cardWBefore {
		t.Fatalf("card width changed during drag: got %v, want fixed %v", cardDuringDrag.W, cardWBefore)
	}
	wb.Board.DropIssueDrag(sh.App, protocol.IssueStatusInReview)
	tester.Frame()
	if wb.Board.Drag.Phase != pagesboard.DragIdle {
		t.Fatalf("expected DragIdle after drop, got %+v", wb.Board.Drag)
	}
	ops := stub.CallOps()
	if !slices.Contains(ops, protocol.OpIssueStatusUpdate.Op()) {
		t.Fatalf("expected optimistic %s RPC call, got %v", protocol.OpIssueStatusUpdate.Op(), ops)
	}

	// Switch to Schedule timeline mode via header button.
	if err := tester.Click(locales.BoardSchedule()); err != nil {
		t.Fatalf("click Schedule toggle: %v", err)
	}
	tester.Frame()
	if wb.Board.Mode != "schedule" {
		t.Fatalf("expected BoardMode=schedule, got %q", wb.Board.Mode)
	}
}

func TestChannelsComposerOptimisticSendAndNoteCardNav(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))

	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Set draft + attach a NoteCard, then click Send.
	wb.Channels.ChannelDraft.Set("Shipping native Go composer")
	wb.Channels.SetPendingChannelNoteCard(sh.App, "note-oauth")
	tester.Frame()

	if err := tester.Click("Send"); err != nil {
		t.Fatalf("click Send: %v", err)
	}
	tester.Frame()

	msgs := wb.Channels.LocalMessagesFor("general")
	if len(msgs) != 1 || !msgs[0].Optimistic || msgs[0].NoteCardID != "note-oauth" {
		t.Fatalf("expected 1 optimistic local message with NoteCard, got %+v", msgs)
	}
	ops := stub.CallOps()
	if !slices.Contains(ops, protocol.OpChannelMessageSend.Op()) {
		t.Fatalf("expected %s optimistic RPC, got %v", protocol.OpChannelMessageSend.Op(), ops)
	}

	// Click embedded NoteCard -> navigates to /notes/note-oauth.
	if err := tester.Click("NoteCard note-oauth"); err != nil {
		t.Fatalf("click NoteCard: %v", err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteNotes || wb.Notes.SelectedNoteID.Peek() != "note-oauth" {
		t.Fatalf("expected RouteNotes after clicking NoteCard, got %s", sh.CurrentRoute())
	}
}

func TestInboxFiltersBatchActionsVoiceBarAndNavigation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteInbox))

	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Filter tabs: Mentions -> All
	if err := tester.Click("Mentions"); err != nil {
		t.Fatalf("click Mentions filter: %v", err)
	}
	tester.Frame()
	if wb.Inbox.Filter.Peek() != "mentions" {
		t.Fatalf("expected InboxFilter=mentions, got %q", wb.Inbox.Filter.Peek())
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
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected RouteBoard + SelectedIssueID=iss-1, got route=%s issue=%q", sh.CurrentRoute(), wb.Board.SelectedIssue())
	}

	// Navigate back to Inbox and run batch Mark All Read + Archive All.
	sh.Navigate(string(state.RouteInbox))
	tester.Frame()
	if err := tester.Click("Mark All Read"); err != nil {
		t.Fatalf("click Mark All Read: %v", err)
	}
	tester.Frame()
	if !wb.Inbox.IsItemRead("inb-1") || !wb.Inbox.IsItemRead("inb-2") || sh.InboxUnread() != 0 {
		t.Fatal("expected mark all read to clear the inbox badge")
	}
	if err := tester.Click("Archive All"); err != nil {
		t.Fatalf("click Archive All: %v", err)
	}
	tester.Frame()
	if !sh.IsInboxArchived("inb-1") || !sh.IsInboxArchived("inb-2") {
		t.Fatalf("expected all inbox items archived, got %+v", sh.ArchivedInboxSnapshot())
	}
	if slices.Contains(stub.CallOps(), "inbox.markRead") {
		t.Fatal("local inbox triage attempted an unsupported RPC")
	}
}

func TestBoardAllModesAndChannelsRichTimelineVisualParity(t *testing.T) {
	baseTs := int64(1765153560000)
	pinAt := baseTs + 60000
	unreadOne := int64(1)
	repo := "core-gateway"

	iss4 := protocol.NewIssue("iss-4", 4, "网关 OAuth2 PKCE 令牌轮换与多租户限流改造", baseTs)
	iss4.Status = protocol.IssueStatusInProgress
	iss4.Priority = protocol.PriorityHigh
	iss4.Repo = &repo
	iss4.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss4.Tags = []string{"Backend", "Gateway", "Security"}
	iss4.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking}
	iss4.Acceptance = &protocol.AcceptanceProgress{Passed: 1, Pending: 2, Total: 3}
	due := protocol.JsNumber(baseTs + 3*86400000)
	iss4.DueAt = &due

	iss5 := protocol.NewIssue("iss-5", 5, "实现 Refresh Token 并发防重放锁与 Redis 降级限流", baseTs)
	iss5.Status = protocol.IssueStatusInReview
	iss5.Priority = protocol.PriorityUrgent
	iss5.Repo = &repo
	iss5.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss5.Tags = []string{"Rust", "OAuth2", "P0"}
	iss5.Stage = protocol.IssueStage{State: protocol.IssueStageKindAsking}
	iss5.Acceptance = &protocol.AcceptanceProgress{Passed: 0, Pending: 2, Total: 2}

	msg1 := protocol.ChatMessage{
		Id:      "m-1",
		Number:  1,
		Channel: "backend-arch",
		From:    "user",
		Name:    "你",
		Text:    "昨晚压测数据已同步至监控面板：\n- `core-gateway` 1,500 QPS 稳态 P99 耗时 **6.4 ms** (下降 3.1 ms)\n- 空闲连接回收延迟降至 **1.8 ms**\n- WebSocket 重连偏移校验 `lastSeq` 压测零丢失",
		At:      baseTs,
		Reactions: []protocol.Reaction{
			{Emoji: "👀", By: []string{"user"}},
			{Emoji: "🚀", By: []string{"shenkuo"}},
		},
	}
	msg2 := protocol.ChatMessage{
		Id:      "m-2",
		Number:  2,
		Channel: "backend-arch",
		From:    "user",
		Name:    "你",
		Text:    "```rust\nlet _guard = RefreshLock::acquire(&tenant_id);\n// Coalesce concurrent token rotation within KeyLock<TenantId>\nlet next = oauth.rotate_once(refresh_token).await?;\n```\n并发刷新冲突率已归零，请林徽同步联调控制台 #10 的 429 退避重试横幅。",
		At:      baseTs + 30000,
		Pinned:  &pinAt,
		Reactions: []protocol.Reaction{
			{Emoji: "📌", By: []string{"user"}},
			{Emoji: "👀", By: []string{"linhui"}},
		},
	}
	msg3 := protocol.ChatMessage{
		Id:      "m-3",
		Number:  3,
		Channel: "backend-arch",
		From:    "orchestrator",
		Name:    "全能主助手",
		Text:    "我还没有可用的对话模型 API 密钥，想不了事。请到「设置 -> 模型商」里配置 API 密钥，填好再跟我说一遍。",
		At:      baseTs + 60000,
	}
	msg4 := protocol.ChatMessage{
		Id:      "m-4",
		Number:  4,
		Channel: "backend-arch",
		From:    "user",
		Name:    "你",
		Text:    "做了「本周版本封板与行政采购周会纪要」",
		At:      baseTs + 90000,
		Note: &protocol.NoteCard{
			ID:       "note-weekly-rec",
			Title:    "本周版本封板与行政采购周会纪要",
			NoteType: protocol.NoteTypeDoc,
			Version:  1,
		},
		Reactions: []protocol.Reaction{{Emoji: "👀", By: []string{"user"}}},
	}

	b := bridge.NewBridge(nil)
	b.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Seq: 10,
		Board: protocol.BoardSlice{
			Seq:    10,
			Issues: []protocol.Issue{iss4, iss5},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 10,
			Sessions: []protocol.SessionView{
				{Id: "sess-1", Name: "Claude Code", Runtime: "claude", Runs: 4, Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking}, PhaseText: "执行中"},
				{Id: "sess-2", Name: "Codex", Runtime: "codex", Runs: 2, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
			},
		},
		Collab: protocol.CollabSlice{
			Seq: 10,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{
					{Id: "general", Type: protocol.ChannelTypeChannel, Title: "general", Description: "跨团队公告", At: baseTs},
					{
						Id: "backend-arch", Type: protocol.ChannelTypeChannel, Default: true,
						Title: "backend-arch", Description: "网关 OAuth2 PKCE、PostgreSQL 连接池、Outbox 性能与上线评审",
						Repo: &repo, Members: &[]string{"agent:vivian"},
						Last: &protocol.ChannelLast{Name: "你", Text: "做了「本周版本封板与行政采购周会纪要」", At: baseTs + 90000},
					},
					{
						Id: "product-console", Type: protocol.ChannelTypeChannel, Title: "product-console",
						Unread: &unreadOne,
						Last:   &protocol.ChannelLast{Name: "全能主助手", Text: "我还没有可用的...", At: baseTs + 60000},
					},
				},
				UserMentions: []protocol.UserMention{
					{Channel: "backend-arch", Address: "#backend-arch", Message: msg1},
					{Channel: "backend-arch", Address: "#backend-arch", Message: msg2},
					{Channel: "backend-arch", Address: "#backend-arch", Message: msg3},
					{Channel: "backend-arch", Address: "#backend-arch", Message: msg4},
				},
			},
			ChannelSummary: protocol.ChannelSummary{
				UnreadTotal: 2,
				UnreadUnder: map[string]int64{"product-console": 1},
			},
		},
	})

	sh := NewDefaultShell(b, platform.NewHost())
	sh.OpeningVisible = false
	wb := NewWorkbench()
	wb.Bind(sh)

	tester := myui.NewTester(sh.View, 1280, 760)
	defer tester.Close()

	// Exercise all 4 Board modes (kanban, list, schedule, calendar) + filter bar + dark mode.
	sh.Navigate(string(state.RouteBoard))
	tester.Frame()
	for _, btn := range []string{locales.CommonList(), locales.CommonCalendar(), locales.BoardSchedule(), locales.CommonBoard(), locales.BoardFilter(), locales.BoardDisplay()} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("board click %q: %v", btn, err)
		}
		tester.Frame()
	}

	// Render Channels rich timeline in Warm Light and Board in Warm Dark for optional visual review.
	sh.Navigate(string(state.RouteChannels))
	tester.Frame()
	if err := tester.Click("NoteCard note-weekly-rec"); err != nil {
		t.Fatalf("click rich NoteCard: %v", err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteNotes || wb.Notes.SelectedNoteID.Peek() != "note-weekly-rec" {
		t.Fatalf("expected RouteNotes, got %s", sh.CurrentRoute())
	}

	if outDir := os.Getenv("VV_ACCEPT_SHOTS_DIR"); outDir != "" {
		_ = os.MkdirAll(outDir, 0o755)
		sh.Navigate(string(state.RouteChannels))
		tester.Frame()
		var buf bytes.Buffer
		if err := png.Encode(&buf, tester.Image()); err == nil {
			_ = os.WriteFile(filepath.Join(outDir, "channels-rich-preview.png"), buf.Bytes(), 0o644)
		}

		sh.SetTheme("dark")
		sh.Navigate(string(state.RouteBoard))
		wb.Board.SetDisplayOptions(false, false)
		sh.Bump()
		tester.Frame()
		buf.Reset()
		if err := png.Encode(&buf, tester.Image()); err == nil {
			_ = os.WriteFile(filepath.Join(outDir, "board-dark-preview.png"), buf.Bytes(), 0o644)
		}
	}
}

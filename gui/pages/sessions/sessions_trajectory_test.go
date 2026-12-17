package sessions

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type recordedCall struct {
	Op      string
	Payload json.RawMessage
}

type stubSessionsTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	calls  []recordedCall
	callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)
}

func (st *stubSessionsTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.calls = append(st.calls, recordedCall{Op: op, Payload: append(json.RawMessage(nil), payload...)})
	fn := st.callFn
	st.bundle.Seq++
	seq := st.bundle.Seq
	st.mu.Unlock()
	if fn != nil {
		reply, err := fn(op, payload)
		if reply.Seq == 0 {
			reply.Seq = seq
		}
		return reply, err
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (st *stubSessionsTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubSessionsTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubSessionsTransport) callsFor(op string) []recordedCall {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []recordedCall
	for _, c := range st.calls {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return raw
}

func newSeededSessionsHarness(t *testing.T, sessions []protocol.SessionView, callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)) (*Page, *shell.Shell, *stubSessionsTransport, *myui.Tester) {
	t.Helper()
	stub := &stubSessionsTransport{
		bundle: protocol.SliceBundle{
			Seq: 1,
			Sessions: protocol.SessionsSlice{
				Seq:      1,
				Sessions: sessions,
			},
		},
		callFn: callFn,
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	b.SetStatus(bridge.ConnReady, "")

	s := shell.NewShell(b, platform.NewHost(), true)
	pg := New()
	s.ReactiveMainView = true
	s.RenderMainView = func(sh *shell.Shell) {
		pg.Render(sh)
	}
	s.Navigate(string(shell.RouteSessions))

	t.Cleanup(func() {
		pg.Close()
		s.Close()
		b.Close()
	})
	tt := myui.NewTester(s.View, 1280, 860)
	tt.Frame()
	return pg, s, stub, tt
}

func hasEl(tt *myui.Tester, label string) bool {
	_, ok := tt.Find(label)
	return ok
}

func assertCleanSignals(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("expected 0 untracked reads, got %d: %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("expected 0 static effects, got %d: %v", len(got), got)
	}
}

func sampleRunEvents() []protocol.SessionEvent {
	runID := "run-1"
	toolName := "Read"
	action := protocol.ToolActionReadFile
	input := `{"path":"main.go"}`
	output := "package main\nfunc main() {}\n"
	okVal := true
	return []protocol.SessionEvent{
		{Seq: 10, Run: &runID, Time: 1000, Type: protocol.SessionEventTypeRunStart},
		{Seq: 11, Run: &runID, Time: 1050, Type: protocol.SessionEventTypeUserMessage, Text: "Inspect main.go and fix bug"},
		{Seq: 12, Run: &runID, Time: 1500, Type: protocol.SessionEventTypeAssistantThinking, Text: "Checking main.go first"},
		{Seq: 13, Run: &runID, Time: 1800, Type: protocol.SessionEventTypeToolCall, Tool: &toolName, Action: &action, Input: &input, Output: &output, Ok: &okVal},
		{Seq: 14, Run: &runID, Time: 2400, Type: protocol.SessionEventTypeAssistantMessage, Text: "Read main.go successfully"},
		{Seq: 15, Run: &runID, Time: 2500, Type: protocol.SessionEventTypeRunEnd},
	}
}

func TestSessionsTrajectoryProjectionWaterfallAndInspector(t *testing.T) {
	ctxUsed := int64(70_000)
	ctxWin := int64(100_000)
	cny := protocol.JsNumber(1.25)
	repo := "vibevalley"
	cwd := "/tmp/vibevalley"
	issueID := protocol.IssueId("iss-42")
	thStatus := protocol.SubagentStatusRunning
	thTask := "Explore parser"
	events := sampleRunEvents()
	oldestSeq := int64(10)

	sess := protocol.SessionView{
		Id:        "sess-1",
		Name:      "Worker Alpha",
		Runtime:   "claude",
		Brief:     "Fix parser bug",
		Repo:      &repo,
		Cwd:       &cwd,
		Runs:      2,
		Issue:     &issueID,
		Phase:     protocol.PhaseView{Tag: protocol.PhaseKindWorking},
		PhaseText: "Editing parser",
		Spent:     &protocol.Spent{Tokens: 12000, Cny: &cny},
		Telemetry: &protocol.SessionTelemetry{
			InputTokens:     50_000,
			CacheReadTokens: 20_000,
			OutputTokens:    4_000,
			ContextUsed:     &ctxUsed,
			ContextWindow:   &ctxWin,
		},
		Subagents: &protocol.SessionSubagents{
			Run:          "run-1",
			RootThreadId: "root",
			Threads: []protocol.SubagentThread{
				{
					ThreadId:  "th-1",
					Task:      &thTask,
					Status:    &thStatus,
					UpdatedAt: 2000,
				},
			},
		},
	}

	pg, s, stub, tt := newSeededSessionsHarness(t, []protocol.SessionView{sess}, func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionEventList.Op():
			var in protocol.SessionEventListInput
			_ = json.Unmarshal(payload, &in)
			if in.BeforeSeq != nil {
				olderRun := "run-0"
				olderEvents := []protocol.SessionEvent{
					{Seq: 1, Run: &olderRun, Time: 100, Type: protocol.SessionEventTypeRunStart},
					{Seq: 2, Run: &olderRun, Time: 200, Type: protocol.SessionEventTypeUserMessage, Text: "Earlier task"},
					{Seq: 3, Run: &olderRun, Time: 400, Type: protocol.SessionEventTypeRunEnd},
				}
				return bridge.CallReply{Payload: mustJSON(t, protocol.SessionEventPage{
					Events:  olderEvents,
					HasMore: false,
				})}, nil
			}
			return bridge.CallReply{Payload: mustJSON(t, protocol.SessionEventPage{
				Events:    events,
				HasMore:   true,
				OldestSeq: &oldestSeq,
			})}, nil
		case protocol.EndpointSessionApprovalList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.SessionApproval{})}, nil
		case protocol.EndpointSessionChildTranscript.Op():
			msg := "Inspected AST nodes"
			return bridge.CallReply{Payload: mustJSON(t, protocol.SessionChildTranscript{
				ConversationId: "th-1",
				Steps: []protocol.SessionChildStep{
					{StepIndex: 1, Source: "assistant", Kind: "message", Content: &msg},
				},
			})}, nil
		}
		return bridge.CallReply{}, nil
	})
	tt.Frame()

	if calls := stub.callsFor(protocol.EndpointSessionEventList.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.event.list call, got %d", len(calls))
	}
	if !hasEl(tt, "sessions-run-header") {
		t.Fatal("expected sessions-run-header to render")
	}
	if !hasEl(tt, "sessions-header-saturation") {
		t.Fatal("expected sessions-header-saturation meter to render")
	}
	if !hasEl(tt, "waterfall") {
		t.Fatal("expected waterfall to render")
	}

	// Click tool step -> StepInspector opens and switches tabs.
	if err := tt.Click("trajectory-step-13"); err != nil {
		t.Fatalf("click trajectory-step-13: %v", err)
	}
	tt.Frame()
	if !hasEl(tt, "trajectory-inspector") {
		t.Fatal("expected trajectory-inspector to open on step click")
	}
	if err := tt.Click("trajectory-inspector-tab-payload"); err != nil {
		t.Fatalf("click payload tab: %v", err)
	}
	if err := tt.Click("trajectory-inspector-tab-result"); err != nil {
		t.Fatalf("click result tab: %v", err)
	}
	tt.Frame()

	// Click Load Older -> triggers paginated session.event.list with beforeSeq.
	if err := tt.Click("trajectory-load-older"); err != nil {
		t.Fatalf("click trajectory-load-older: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionEventList.Op()); len(calls) != 2 {
		t.Fatalf("expected 2 session.event.list calls after Load Older, got %d", len(calls))
	}

	// Toggle subagent thread -> triggers EndpointSessionChildTranscript.
	if err := tt.Click("subagent-toggle-th-1"); err != nil {
		t.Fatalf("click subagent-toggle-th-1: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionChildTranscript.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.childTranscript call, got %d", len(calls))
	}

	// Clicking open file from inspector opens the resolved path in the split viewer.
	if err := tt.Click("trajectory-inspector-open-file"); err != nil {
		t.Fatalf("click trajectory-inspector-open-file: %v", err)
	}
	tt.Frame()
	pg.mu.RLock()
	gotMode := pg.SplitMode
	gotPath := pg.ViewerFilePath
	pg.mu.RUnlock()
	if gotMode != "viewer" || !s.SplitPaneOpen {
		t.Fatalf("expected split viewer open after open-file, got mode=%q open=%v", gotMode, s.SplitPaneOpen)
	}
	if gotPath != "/tmp/vibevalley/main.go" {
		t.Fatalf("expected ViewerFilePath=/tmp/vibevalley/main.go, got %q", gotPath)
	}

	assertCleanSignals(t, tt)
}

func TestSessionsCompactRunCodeRerunMarkWrongAndApprovals(t *testing.T) {
	sess := protocol.SessionView{
		Id:      "sess-2",
		Name:    "Builder Beta",
		Runtime: "codex",
		Phase:   protocol.PhaseView{Tag: protocol.PhaseKindWorking},
		Runs:    1,
	}
	events := sampleRunEvents()
	compactSummary := "Compacted 18k tokens into 2k summary"

	pg, _, stub, tt := newSeededSessionsHarness(t, []protocol.SessionView{sess}, func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionEventList.Op():
			return bridge.CallReply{Payload: mustJSON(t, protocol.SessionEventPage{Events: events})}, nil
		case protocol.EndpointSessionApprovalList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.SessionApproval{
				{
					Id:            "sess-2",
					TaskId:        "task-1",
					ToolCallId:    "tc-99",
					ToolName:      "Bash",
					ArgumentsJson: `{"command":"rm -rf build"}`,
					Reason:        "Destructive command",
				},
			})}, nil
		case protocol.EndpointSessionCompact.Op():
			return bridge.CallReply{Payload: mustJSON(t, protocol.SessionCompactResult{
				Id:        "sess-2",
				Compacted: true,
				Summary:   &compactSummary,
			})}, nil
		case protocol.EndpointSessionEvalCreate.Op():
			return bridge.CallReply{Payload: mustJSON(t, protocol.SessionEval{
				Id:   "eval-1",
				File: "evals/eval-1.json",
			})}, nil
		}
		return bridge.CallReply{}, nil
	})
	tt.Frame()

	// Approve pending tool approval.
	if !hasEl(tt, "sessions-approvals-strip") {
		t.Fatal("expected sessions-approvals-strip to render")
	}
	if err := tt.Click("sessions-approval-approve-tc-99"); err != nil {
		t.Fatalf("click approve: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionApprovalResolve.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.approval.resolve call, got %d", len(calls))
	}
	if hasEl(tt, "sessions-approvals-strip") {
		t.Fatal("expected approvals strip to disappear after resolving last approval")
	}

	// Compact context -> shows CompactResultBanner.
	if err := tt.Click("sessions-action-compact"); err != nil {
		t.Fatalf("click compact: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionCompact.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.compact call, got %d", len(calls))
	}
	if !hasEl(tt, "compact-result") {
		t.Fatal("expected compact-result banner to render")
	}

	// Rerun dialog -> submit -> emits session.send.
	if err := tt.Click("sessions-action-rerun"); err != nil {
		t.Fatalf("click rerun: %v", err)
	}
	pg.RerunNote.Set("Re-verify edge cases")
	tt.Frame()
	if err := tt.Click("run-rerun-confirm"); err != nil {
		t.Fatalf("click run-rerun-confirm: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionSend.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.send call from rerun, got %d", len(calls))
	}

	// Mark Wrong -> emits session.eval.create.
	if err := tt.Click("trajectory-mark-11"); err != nil {
		t.Fatalf("click trajectory-mark-11: %v", err)
	}
	tt.Frame()
	pg.viewStateFor("sess-2").MarkWant.Set("Should have checked nil pointer")
	tt.Frame()
	if err := tt.Click("trajectory-mark-wrong-submit"); err != nil {
		t.Fatalf("click trajectory-mark-wrong-submit: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionEvalCreate.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.eval.create call, got %d", len(calls))
	}

	// Stop -> emits session.stop.
	if err := tt.Click("sessions-action-stop"); err != nil {
		t.Fatalf("click sessions-action-stop: %v", err)
	}
	tt.Frame()
	if calls := stub.callsFor(protocol.EndpointSessionStop.Op()); len(calls) != 1 {
		t.Fatalf("expected 1 session.stop call, got %d", len(calls))
	}

	assertCleanSignals(t, tt)
}

func TestSessionsSidebarScopesSortGroupingAndOlderToggle(t *testing.T) {
	repoA := "alpha-repo"
	repoB := "beta-repo"
	costLow := protocol.JsNumber(0.5)
	costHigh := protocol.JsNumber(9.9)
	list := make([]protocol.SessionView, 0, 11)
	for i := 0; i < 11; i++ {
		repo := repoA
		if i%2 == 1 {
			repo = repoB
		}
		phase := protocol.PhaseKindDone
		cost := &costLow
		if i == 0 {
			phase = protocol.PhaseKindWorking
		} else if i == 1 {
			phase = protocol.PhaseKindFailed
			cost = &costHigh
		}
		list = append(list, protocol.SessionView{
			Id:      protocol.SessionId("sess-" + string(rune('a'+i))),
			Name:    "Run " + string(rune('A'+i)),
			Runtime: "claude",
			Repo:    &repo,
			Phase:   protocol.PhaseView{Tag: phase},
			HiredAt: int64(10_000 - i*100),
			Spent:   &protocol.Spent{Tokens: int64(1000 * (i + 1)), Cny: cost},
		})
	}

	_, _, _, tt := newSeededSessionsHarness(t, list, nil)
	tt.Frame()

	if !hasEl(tt, "runs-project-header-alpha-repo") || !hasEl(tt, "runs-project-header-beta-repo") {
		t.Fatal("expected collapsible project headers for alpha-repo and beta-repo")
	}
	if hasEl(tt, "runs-toggle-older") {
		t.Fatal("expected all >8 sessions rendered directly in scrollable sidebar without runs-toggle-older button")
	}
	if !hasEl(tt, "session-sess-j") {
		t.Fatal("expected 10th session sess-j to be directly mounted without Show Older click")
	}
	if err := tt.Click("runs-sort-cost"); err != nil {
		t.Fatalf("click runs-sort-cost: %v", err)
	}
	if err := tt.Click("runs-project-header-alpha-repo"); err != nil {
		t.Fatalf("click collapse alpha-repo: %v", err)
	}
	tt.Frame()

	assertCleanSignals(t, tt)
}

func TestSessionWorkingScopeExcludesRestingDeepLink(t *testing.T) {
	list := []protocol.SessionView{{Id: "idle", Name: "Idle", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}}}
	pg, s, _, tt := newSeededSessionsHarness(t, list, nil)
	s.Navigate("/sessions/idle")
	tt.Frame()
	if err := tt.Click(locales.CommonActive()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snap := pg.snapshotSessions(s)
	if snap.ActiveCount != 0 || snap.RestingCount != 1 || snap.Selected != nil || len(snap.Sessions) != 0 || hasEl(tt, "session-idle") || !hasEl(tt, "sessions-empty") {
		t.Fatalf("idle session in running filter %+v", snap)
	}
	if err := tt.Click(locales.SessionsResting()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasEl(tt, "session-idle") {
		t.Fatal("resting filter omitted idle session")
	}
}

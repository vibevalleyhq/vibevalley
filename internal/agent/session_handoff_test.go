package agent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

type handoffTestRuntime struct {
	RuntimePort

	mu      sync.Mutex
	active  bool
	evicted []string
	turns   []LiveTurnRequest
}

func (r *handoffTestRuntime) IsFake() bool { return false }

func (r *handoffTestRuntime) HasActiveTurn(string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}

func (r *handoffTestRuntime) EvictIdleSession(sessionID string) {
	r.mu.Lock()
	r.evicted = append(r.evicted, sessionID)
	r.mu.Unlock()
}

func (r *handoffTestRuntime) SetConfig(context.Context, string, *string, *string, *protocol.SessionPermissionMode, *bool) error {
	return nil
}

func (r *handoffTestRuntime) SendTurn(_ context.Context, req LiveTurnRequest, sink LiveTurnSink) error {
	r.mu.Lock()
	r.turns = append(r.turns, req)
	idx := len(r.turns)
	r.mu.Unlock()

	if idx == 1 {
		resID := "claude-native-111"
		if sink.OnResumeID != nil {
			sink.OnResumeID(&resID)
		}
		if sink.OnToolCallStart != nil {
			sink.OnToolCallStart("c1", "Edit", []byte(`{"file_path":"pkg/foo.go"}`))
		}
		if sink.OnToolCallEnd != nil {
			sink.OnToolCallEnd("c1", "Edit", true, "updated foo.go")
		}
		if sink.OnTextDelta != nil {
			sink.OnTextDelta("I refactored pkg/foo.go and isolated the boundary.")
		}
	} else {
		resID := "codex-native-222"
		if sink.OnResumeID != nil {
			sink.OnResumeID(&resID)
		}
		if sink.OnTextDelta != nil {
			sink.OnTextDelta("Picked up from Claude handoff and added tests.")
		}
	}
	if sink.OnTurnFinished != nil {
		sink.OnTurnFinished(protocol.OutcomeCompleted, "end_turn")
	}
	return nil
}

func TestBuildSessionHandoffPrioritizesCompactionAndStripsReadOutput(t *testing.T) {
	okTrue := true
	okFalse := false
	failOut := "FAIL: TestFoo (0.01s) expected 42 got 0"
	readTool := "Read"
	editTool := "Edit"
	bashTool := "Bash"
	exit1 := 1

	events := []protocol.SessionEvent{
		protocol.NewSessionEvent(1, 1, 100, protocol.SessionEventTypeUserMessage, "old turn before compact"),
		protocol.NewSessionEvent(2, 1, 110, protocol.SessionEventTypeAssistantMessage, "old answer before compact"),
		protocol.NewSessionEvent(3, 1, 120, protocol.SessionEventTypeContextCompacted, "Compacted baseline: migrated database schema to v16."),
		protocol.NewSessionEvent(4, 1, 200, protocol.SessionEventTypeUserMessage, "Fix foo.go and run tests"),
		protocol.NewSessionEvent(5, 1, 210, protocol.SessionEventTypeAssistantThinking, "secret raw chain of thought that should never leak across vendors"),
		{
			Seq:      6,
			Revision: 1,
			Time:     220,
			Type:     protocol.SessionEventTypeToolCall,
			Tool:     &readTool,
			Ok:       &okTrue,
			ToolMeta: &sessionmodel.ToolMeta{Kind: sessionmodel.ToolMetaFile, FileOp: sessionmodel.FileOpRead, FilePath: "pkg/huge.go"},
		},
		{
			Seq:      7,
			Revision: 1,
			Time:     230,
			Type:     protocol.SessionEventTypeToolCall,
			Tool:     &editTool,
			Ok:       &okTrue,
			ToolMeta: &sessionmodel.ToolMeta{Kind: sessionmodel.ToolMetaFile, FileOp: sessionmodel.FileOpEdit, FilePath: "pkg/foo.go"},
		},
		{
			Seq:      8,
			Revision: 1,
			Time:     240,
			Type:     protocol.SessionEventTypeToolCall,
			Tool:     &bashTool,
			Ok:       &okFalse,
			Output:   &failOut,
			ToolMeta: &sessionmodel.ToolMeta{Kind: sessionmodel.ToolMetaCommand, Command: "go test ./pkg/...", ExitCode: &exit1},
		},
		protocol.NewSessionEvent(9, 1, 250, protocol.SessionEventTypeAssistantMessage, "Updated pkg/foo.go, but `go test` still fails on TestFoo."),
		protocol.NewSessionEvent(10, 1, 300, protocol.SessionEventTypeUserMessage, "Current prompt that must be excluded by beforeSeq"),
	}

	handoff := buildSessionHandoff("codex", events, 10, 12*1024)
	if !strings.Contains(handoff, `<session_handoff runtime="codex">`) {
		t.Fatalf("missing handoff header: %s", handoff)
	}
	if strings.Contains(handoff, "old turn before compact") {
		t.Fatalf("expected events prior to context/compacted to be pruned: %s", handoff)
	}
	if !strings.Contains(handoff, "Compacted baseline: migrated database schema to v16.") {
		t.Fatalf("missing compacted baseline: %s", handoff)
	}
	if strings.Contains(handoff, "secret raw chain of thought") {
		t.Fatalf("expected raw thinking to be stripped from cross-runtime handoff: %s", handoff)
	}
	if strings.Contains(handoff, "pkg/huge.go") {
		t.Fatalf("expected successful read-only tool call to be omitted so new runtime reads fresh disk state: %s", handoff)
	}
	if !strings.Contains(handoff, "edit pkg/foo.go") {
		t.Fatalf("missing file mutation action in handoff: %s", handoff)
	}
	if !strings.Contains(handoff, "go test ./pkg/...") || !strings.Contains(handoff, "TestFoo") {
		t.Fatalf("missing failed command summary in handoff: %s", handoff)
	}
	if strings.Contains(handoff, "Current prompt that must be excluded") {
		t.Fatalf("beforeSeq failed to exclude current prompt: %s", handoff)
	}
}

func TestSessionSwitchRuntimeMidConversationClearsResumeResolvesGatesAndSeedsHandoff(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)

	rt := &handoffTestRuntime{}
	svc.mu.Lock()
	svc.runtime = rt
	svc.mu.Unlock()

	claudeModel := "claude-sonnet-4-5"
	claudeEffort := "high"
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "claude",
		Model:   &claudeModel,
		Effort:  &claudeEffort,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}

	// Turn 1 on Claude.
	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{Id: ws.Id, Text: "Refactor pkg/foo.go"}); apiErr != nil {
		t.Fatalf("SessionSend turn 1: %v", apiErr)
	}
	waitForTurnCount(t, rt, 1)
	waitForSessionPhaseResting(t, ctx, db, ws.Id)

	extra, err := db.Session.Extra(ctx, ws.Id)
	if err != nil || extra == nil || extra.AgentSession == nil || *extra.AgentSession != "claude-native-111" {
		t.Fatalf("expected claude resume id persisted, got %+v (err=%v)", extra, err)
	}

	// Simulate a dangling permission request left unresolved before switching runtimes.
	maxSeq, _ := db.Session.MaxEventSeq(ctx, ws.Id)
	permEv := protocol.NewSessionEvent(maxSeq+1, 1, 500, protocol.SessionEventTypePermissionRequest, "Run rm -rf build")
	permEv.Permission = &protocol.SessionPermissionRequest{
		RequestId: "perm-dangling-1",
		Tool:      "Bash",
		Summary:   "rm -rf build",
	}
	if err := db.Session.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: ws.Id,
		Events:    []protocol.SessionEvent{permEv},
	}}); err != nil {
		t.Fatalf("UpsertEventsBatch perm: %v", err)
	}

	// Switching while active must be refused with BizCodeSessionRefused.
	rt.mu.Lock()
	rt.active = true
	rt.mu.Unlock()
	codexRT := "codex"
	if apiErr := svc.SessionSetConfig(ctx, protocol.SessionSetConfigInput{
		Id:      ws.Id,
		Runtime: &codexRT,
	}); apiErr == nil || apiErr.BizCode != protocol.BizCodeSessionRefused {
		t.Fatalf("expected BizCodeSessionRefused while active turn runs, got %v", apiErr)
	}

	// Once idle, switching to Codex without passing Model clears Claude's stale model, evicts idle process,
	// clears Claude's native resume ID, resolves dangling permission, and appends a notice event.
	rt.mu.Lock()
	rt.active = false
	rt.mu.Unlock()
	updatedWS, apiErr := svc.SessionSetConfigWorkspace(ctx, protocol.SessionSetConfigInput{
		Id:      ws.Id,
		Runtime: &codexRT,
	})
	if apiErr != nil {
		t.Fatalf("SessionSetConfigWorkspace switch to codex: %v", apiErr)
	}
	if updatedWS.Session.Runtime != "codex" {
		t.Fatalf("expected session.runtime=codex, got %q", updatedWS.Session.Runtime)
	}
	if updatedWS.Model != nil || updatedWS.Effort != nil {
		t.Fatalf("expected stale claude model/effort cleared on runtime switch, got model=%v effort=%v", updatedWS.Model, updatedWS.Effort)
	}
	extraAfterSwitch, err := db.Session.Extra(ctx, ws.Id)
	if err != nil || (extraAfterSwitch != nil && extraAfterSwitch.AgentSession != nil) {
		t.Fatalf("expected native AgentSession cleared after runtime switch, got %+v (err=%v)", extraAfterSwitch, err)
	}
	rt.mu.Lock()
	evicted := append([]string(nil), rt.evicted...)
	rt.mu.Unlock()
	if len(evicted) != 1 || evicted[0] != ws.Id {
		t.Fatalf("expected idle Claude process evicted for %s, got %+v", ws.Id, evicted)
	}
	if pending := svc.SessionApprovalList(ctx, protocol.SessionApprovalListInput{Id: &ws.Id}); len(pending) != 0 {
		t.Fatalf("expected dangling permission request auto-resolved on runtime switch, got %+v", pending)
	}

	// Turn 2 on Codex: Open.Resume must be nil and Open.HandoffContext must carry Turn 1's context.
	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{Id: ws.Id, Text: "Now add unit tests for foo.go"}); apiErr != nil {
		t.Fatalf("SessionSend turn 2: %v", apiErr)
	}
	waitForTurnCount(t, rt, 2)
	waitForSessionPhaseResting(t, ctx, db, ws.Id)

	rt.mu.Lock()
	turn2 := rt.turns[1]
	rt.mu.Unlock()
	if turn2.Open.RuntimeID != "codex" {
		t.Fatalf("turn2 RuntimeID = %q, want codex", turn2.Open.RuntimeID)
	}
	if turn2.Open.Resume != nil {
		t.Fatalf("turn2 Resume = %v, want nil for fresh Codex epoch", *turn2.Open.Resume)
	}
	if turn2.Open.HandoffContext == nil {
		t.Fatal("expected turn2 Open.HandoffContext to be populated")
	}
	handoff := turn2.Open.HandoffContext()
	if !strings.Contains(handoff, "Refactor pkg/foo.go") || !strings.Contains(handoff, "isolated the boundary") {
		t.Fatalf("expected turn2 handoff to include Turn 1 user+assistant context, got:\n%s", handoff)
	}
	if strings.Contains(handoff, "Now add unit tests for foo.go") {
		t.Fatalf("expected turn2 handoff not to duplicate Turn 2 prompt, got:\n%s", handoff)
	}
}

func waitForTurnCount(t *testing.T, rt *handoffTestRuntime, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rt.mu.Lock()
		n := len(rt.turns)
		rt.mu.Unlock()
		if n >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d turns", want)
}

func waitForSessionPhaseResting(t *testing.T, ctx context.Context, db *store.Store, id string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s, err := db.Session.Get(ctx, id)
		if err == nil && s != nil && s.Phase.Tag == protocol.PhaseKindResting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for session %s to return to resting", id)
}

func TestBotSessionLeaseRebindUnifiesChannelAndIssue(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)
	rt := &handoffTestRuntime{}
	svc.mu.Lock()
	svc.runtime = rt
	svc.mu.Unlock()

	bot, apiErr := svc.Create(ctx, protocol.Agent{
		Name:    "Fullstack",
		Runtime: "claude",
		Model:   "claude-sonnet",
		Effort:  "high",
		Enabled: true,
	})
	if apiErr != nil {
		t.Fatalf("Create bot: %v", apiErr)
	}

	// 1. Open canonical channel and issue sessions through EnsureBotSession.
	chSessID, apiErr := svc.EnsureBotSession(ctx, BotSessionSpec{
		Subject: protocol.SessionSubjectChannel("ch-general"),
		Title:   "Fullstack · #general",
		Agent:   bot,
	})
	if apiErr != nil || chSessID == "" {
		t.Fatalf("EnsureBotSession channel: id=%q err=%v", chSessID, apiErr)
	}
	issSessID, apiErr := svc.EnsureBotSession(ctx, BotSessionSpec{
		Subject: protocol.SessionSubjectIssue("iss-99"),
		Title:   "Fullstack · #99 Fix hang",
		Agent:   bot,
	})
	if apiErr != nil || issSessID != "sess_iss_iss-99_"+bot.Id {
		t.Fatalf("EnsureBotSession issue: id=%q err=%v", issSessID, apiErr)
	}

	// 2. Run Turn 1 on channel session and seed native resume leases on both.
	if _, apiErr := svc.RunChannelTurnSync(ctx, chSessID, bot, "Investigate sidebar menu", "", nil, nil); apiErr != nil {
		t.Fatalf("RunChannelTurnSync turn 1: %v", apiErr)
	}
	waitForTurnCount(t, rt, 1)
	waitForSessionPhaseResting(t, ctx, db, chSessID)

	issNative := "claude-iss-99"
	if err := db.Session.PutExtra(ctx, issSessID, store.SessionExtra{AgentSession: &issNative}); err != nil {
		t.Fatalf("PutExtra issue: %v", err)
	}

	// 3. Updating Bot runtime immediately rebinds idle channel + issue sessions in place,
	// preserving sess_* identity, clearing agent_session, and recording epoch switch notice.
	bot.Runtime = "antigravity"
	bot.Model = "gemini-pro"
	bot.Effort = "medium"
	if _, apiErr := svc.Update(ctx, bot); apiErr != nil {
		t.Fatalf("Update bot runtime: %v", apiErr)
	}

	for _, tc := range []struct {
		name string
		id   string
	}{
		{"channel", chSessID},
		{"issue", issSessID},
	} {
		got, err := db.Session.Get(ctx, tc.id)
		if err != nil || got == nil {
			t.Fatalf("get %s session: %v %v", tc.name, got, err)
		}
		if got.Runtime != "antigravity" {
			t.Fatalf("%s session runtime = %q, want antigravity", tc.name, got.Runtime)
		}
		extra, err := db.Session.Extra(ctx, tc.id)
		if err != nil || (extra != nil && extra.AgentSession != nil) {
			t.Fatalf("%s session expected cleared AgentSession lease, got %+v (err=%v)", tc.name, extra, err)
		}
		cfg, err := db.Session.Config(ctx, tc.id)
		if err != nil || cfg == nil || cfg.Model == nil || *cfg.Model != "gemini-pro" || cfg.Effort == nil || *cfg.Effort != "medium" {
			t.Fatalf("%s session expected synced model/effort, got %+v (err=%v)", tc.name, cfg, err)
		}
	}

	// EnsureBotSession reuses the exact same canonical session IDs (never creates duplicates).
	if reusedCh, err := svc.EnsureBotSession(ctx, BotSessionSpec{
		Subject: protocol.SessionSubjectChannel("ch-general"),
		Agent:   bot,
	}); err != nil || reusedCh != chSessID {
		t.Fatalf("reused channel session = %q (err=%v), want %q", reusedCh, err, chSessID)
	}

	// 4. Next turn on channel session runs on antigravity with Resume=nil and HandoffContext carrying Turn 1.
	if _, apiErr := svc.RunChannelTurnSync(ctx, chSessID, bot, "Continue on antigravity", "", nil, nil); apiErr != nil {
		t.Fatalf("RunChannelTurnSync turn 2: %v", apiErr)
	}
	waitForTurnCount(t, rt, 2)
	rt.mu.Lock()
	turn2 := rt.turns[1]
	rt.mu.Unlock()
	if turn2.Open.RuntimeID != "antigravity" || turn2.Open.Resume != nil {
		t.Fatalf("turn2 expected antigravity with Resume=nil, got rt=%q resume=%v", turn2.Open.RuntimeID, turn2.Open.Resume)
	}
	if turn2.Open.HandoffContext == nil || !strings.Contains(turn2.Open.HandoffContext(), "Investigate sidebar menu") {
		t.Fatalf("expected turn2 handoff context to preserve Turn 1")
	}

	// 5. Simulate a stale runtime lease (written while Bot was busy) and confirm store.Put atomically clears Extra
	// and syncs PermissionMode, and EnsureBotSession self-heals on idle re-entry.
	stale := "stale-claude-lease"
	if err := db.Session.PutExtra(ctx, issSessID, store.SessionExtra{AgentSession: &stale}); err != nil {
		t.Fatalf("PutExtra stale: %v", err)
	}
	issSess, _ := db.Session.Get(ctx, issSessID)
	issSess.Runtime = "codex"
	issSess.Policy.PermissionMode = protocol.SessionPermissionModePlan
	if err := db.Session.Put(ctx, issSess, false); err != nil {
		t.Fatalf("Put direct runtime+perm change: %v", err)
	}
	if ex, _ := db.Session.Extra(ctx, issSessID); ex != nil && ex.AgentSession != nil {
		t.Fatalf("expected store.Put runtime change to clear AgentSession atomically, got %+v", ex)
	}
	if gotIss, _ := db.Session.Get(ctx, issSessID); gotIss.Policy.PermissionMode != protocol.SessionPermissionModePlan {
		t.Fatalf("expected store.Put to sync permission_mode column, got %q", gotIss.Policy.PermissionMode)
	}

	// 6. Deleting the Bot detaches session.profile cleanly without deleting history.
	if apiErr := svc.Delete(ctx, bot.Id); apiErr != nil {
		t.Fatalf("Delete bot: %v", apiErr)
	}
	if gotCh, _ := db.Session.Get(ctx, chSessID); gotCh == nil || gotCh.Profile != nil {
		t.Fatalf("expected channel session profile detached after Bot delete, got %+v", gotCh)
	}
	if gotIss, _ := db.Session.Get(ctx, issSessID); gotIss == nil || gotIss.Profile != nil {
		t.Fatalf("expected issue session profile detached after Bot delete, got %+v", gotIss)
	}
}

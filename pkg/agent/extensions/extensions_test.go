package extensions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/codemode"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// --- Shared test doubles ---

type scriptedReply struct {
	comp *ai.Completion
	err  error
}

type queueClient struct {
	mu      sync.Mutex
	replies []scriptedReply
	seen    []ai.ChatRequest
}

func newQueueClient(replies ...scriptedReply) *queueClient {
	return &queueClient{replies: replies}
}

func textReply(text string) scriptedReply {
	return scriptedReply{
		comp: &ai.Completion{
			Message: ai.AssistantMessage(text),
			Finish:  ai.StopReason(),
		},
	}
}

func textReplyWithUsage(text string, usage ai.Usage) scriptedReply {
	return scriptedReply{
		comp: &ai.Completion{
			Message: ai.AssistantMessage(text),
			Finish:  ai.StopReason(),
			Usage:   usage,
		},
	}
}

func toolCallReply(calls ...ai.ToolCall) scriptedReply {
	return scriptedReply{
		comp: &ai.Completion{
			Message: ai.Message{
				Role:      ai.RoleAssistant,
				ToolCalls: calls,
			},
			Finish: ai.ToolCallsReason(),
		},
	}
}

func (c *queueClient) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	c.mu.Lock()
	c.seen = append(c.seen, req.Clone())
	if len(c.replies) == 0 {
		c.mu.Unlock()
		return nil, ai.NewModelError("unexpected model call: queue empty")
	}
	next := c.replies[0]
	c.replies = c.replies[1:]
	c.mu.Unlock()
	if next.err != nil {
		return nil, next.err
	}
	if on != nil && next.comp != nil && next.comp.Message.Content != nil && *next.comp.Message.Content != "" {
		on(ai.TextDelta(*next.comp.Message.Content))
	}
	return next.comp, nil
}

type routedProvider struct {
	mu       sync.Mutex
	brains   map[string]*core.Brain
	default_ *core.Brain
	events   []core.AgentEvent
}

func newFixedProvider(brain *core.Brain) *routedProvider {
	return &routedProvider{default_: brain, brains: make(map[string]*core.Brain)}
}

func (p *routedProvider) SetBrain(conv string, brain *core.Brain) {
	p.mu.Lock()
	p.brains[conv] = brain
	p.mu.Unlock()
}

func (p *routedProvider) ResolveBrain(_ context.Context, conv, _ string) (*core.Brain, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, ok := p.brains[conv]; ok {
		return b, nil
	}
	return p.default_, nil
}

func (p *routedProvider) Observe(_, _ string, ev core.AgentEvent) {
	p.mu.Lock()
	p.events = append(p.events, ev)
	p.mu.Unlock()
}

func (p *routedProvider) Events() []core.AgentEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	cp := make([]core.AgentEvent, len(p.events))
	copy(cp, p.events)
	return cp
}

type stubTool struct {
	name  string
	isMCP bool
	safe  bool
	fn    func(ctx context.Context, args json.RawMessage, tctx *core.ToolContext) core.ToolOutput
}

func (t *stubTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        t.name,
		Description: t.name,
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}
}

func (t *stubTool) IsMCP() bool      { return t.isMCP }
func (t *stubTool) ReplaySafe() bool { return t.safe }
func (t *stubTool) Execute(ctx context.Context, args json.RawMessage, tctx *core.ToolContext) core.ToolOutput {
	return t.fn(ctx, args, tctx)
}

func waitTaskStatus(t *testing.T, ctx context.Context, store *durable.Store, taskID string, want durable.TaskStatus, timeout time.Duration) durable.Task {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var task durable.Task
		err := store.Read(ctx, func(r *durable.Read) error {
			var e error
			task, e = r.Task(taskID)
			return e
		})
		if err == nil && task.Status == want {
			return task
		}
		time.Sleep(15 * time.Millisecond)
	}
	var last durable.Task
	_ = store.Read(ctx, func(r *durable.Read) error {
		last, _ = r.Task(taskID)
		return nil
	})
	t.Fatalf("timed out waiting for task %s status=%s (last=%s, reason=%q, err=%q)", taskID, want, last.Status, last.TerminalReason, last.ErrorText)
	return durable.Task{}
}

type genResultView struct {
	Output               string         `json:"output"`
	Iterations           uint32         `json:"iterations"`
	RubricVerdict        *RubricVerdict `json:"rubricVerdict,omitempty"`
	MaxIterationsReached *bool          `json:"maxIterationsReached,omitempty"`
}

type toolResultEntryView struct {
	Ok     bool            `json:"ok"`
	Output json.RawMessage `json:"output"`
	Error  string          `json:"error"`
}

// --- 1. Budget Extension Tests ---

func TestBudgetTreeSpendTraversesConversationsTasksAndOwnedConversations(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	i64 := func(v int64) *int64 { return &v }
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation("root", "mock"); err != nil {
			return err
		}
		if err := (core.UsageTotals{CostMicros: i64(100)}).Record(tx, "root"); err != nil {
			return err
		}
		t1 := durable.NewTask(core.GenerationKind, core.PhasePrepare)
		t1.ID = "t-root"
		t1.ConversationID = "root"
		if _, _, err := tx.CreateTask(t1); err != nil {
			return err
		}
		if err := (core.UsageTotals{CostMicros: i64(250)}).RecordTask(tx, "t-root"); err != nil {
			return err
		}
		// Child task of t-root (e.g. OAR child task)
		tChild := durable.NewTask(OarTaskKind, OarPhaseRun)
		tChild.ID = "t-oar"
		tChild.ConversationID = "root"
		tChild.OwnerTaskID = "t-root"
		if _, _, err := tx.CreateTask(tChild); err != nil {
			return err
		}
		if err := (core.UsageTotals{CostMicros: i64(400)}).RecordTask(tx, "t-oar"); err != nil {
			return err
		}
		// Task-owned conversation (e.g. grader or subagent)
		if _, err := tx.CreateOwnedConversation("sub:t-root", "mock", "t-root"); err != nil {
			return err
		}
		if err := (core.UsageTotals{CostMicros: i64(300)}).Record(tx, "sub:t-root"); err != nil {
			return err
		}
		// Task inside owned conversation
		tSub := durable.NewTask(core.GenerationKind, core.PhasePrepare)
		tSub.ID = "t-sub"
		tSub.ConversationID = "sub:t-root"
		if _, _, err := tx.CreateTask(tSub); err != nil {
			return err
		}
		return (core.UsageTotals{CostMicros: i64(50)}).RecordTask(tx, "t-sub")
	}); err != nil {
		t.Fatalf("seed tree: %v", err)
	}

	var spent int64
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		spent, e = TreeSpend(r, "root")
		return e
	}); err != nil {
		t.Fatalf("TreeSpend: %v", err)
	}
	if spent != 1100 {
		t.Fatalf("TreeSpend = %d, want 1100", spent)
	}
}

func TestBudgetExtensionParkAndResumeOnRaise(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	// Seed conversation with 500 micros spend and budget cap 400 micros.
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation("conv-budget", "mock"); err != nil {
			return err
		}
		if _, err := tx.CreateConversation("conv-other", "mock"); err != nil {
			return err
		}
		cost := int64(500)
		return (core.UsageTotals{CostMicros: &cost}).Record(tx, "conv-budget")
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)

	snap, err := SetBudget(ctx, store, sched, "conv-budget", "", 400)
	if err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	if !snap.Reached || snap.SpentMicros != 500 || snap.MaxCostMicros != 400 {
		t.Fatalf("unexpected initial snap: %+v", snap)
	}

	client := newQueueClient(textReply("budget resumed ok"))
	prov := newFixedProvider(core.NewBrain(client, "mock-model", "sys"))
	ext := NewBudgetExtension()
	if ext.Name() != "budget" {
		t.Fatalf("Name = %q", ext.Name())
	}
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{ext}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "conv-budget",
		Provider:     "mock",
		RequestID:    "req-b1",
		Prompt:       "hello",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	parked := waitTaskStatus(t, ctx, store, task.ID, durable.TaskSleeping, 5*time.Second)
	if parked.WaitSignalName != BudgetSignal {
		t.Fatalf("wait signal = %q, want %q", parked.WaitSignalName, BudgetSignal)
	}

	// Cross-conversation SetBudget must be rejected.
	if _, err := SetBudget(ctx, store, sched, "conv-other", task.ID, 10_000); err == nil {
		t.Fatalf("expected error for cross-conversation budget update")
	}

	// Raise budget and signal parked task.
	raised, err := SetBudget(ctx, store, sched, "conv-budget", task.ID, 10_000)
	if err != nil {
		t.Fatalf("raise budget: %v", err)
	}
	if raised.Reached {
		t.Fatalf("expected raised budget not reached: %+v", raised)
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	var res genResultView
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if res.Output != "budget resumed ok" {
		t.Fatalf("output = %q", res.Output)
	}
}

// --- 2. Governance Extension Tests ---

func TestGovernanceClassifierPoliciesAndModes(t *testing.T) {
	perms := Permissions{
		BuiltinDefault: PolicyAuto,
		MCPDefault:     PolicyAlwaysAsk,
		Overrides:      map[string]Policy{"custom_allow": PolicyAlwaysAllow},
	}

	// Readonly builtin allowed
	evRead := Evaluate(perms, DefaultClassifier{}, nil, "read_file", json.RawMessage(`{"path":"a.go"}`), false)
	if evRead.Verdict != VerdictAllow || evRead.Reason != "readonly_builtin" {
		t.Fatalf("unexpected readonly eval: %+v", evRead)
	}

	// High-risk denied when absent from trusted intent
	evDanger := Evaluate(perms, DefaultClassifier{}, nil, "bash", json.RawMessage(`{"cmd":"rm -rf /tmp/x"}`), false)
	if evDanger.Verdict != VerdictDeny || evDanger.ClientOverridable {
		t.Fatalf("expected non-overridable deny, got %+v", evDanger)
	}

	// High-risk falls through to Ask when present in trusted user intent
	trustedEntries := []durable.Entry{
		{Kind: "pi.user", Payload: json.RawMessage(`{"source":"user","text":"please run rm -rf /tmp/x"}`)},
	}
	evTrusted := Evaluate(perms, DefaultClassifier{}, trustedEntries, "bash", json.RawMessage(`{"cmd":"rm -rf /tmp/x"}`), false)
	if evTrusted.Verdict != VerdictAsk || !evTrusted.ClientOverridable {
		t.Fatalf("expected overridable ask when trusted, got %+v", evTrusted)
	}

	// Untrusted source does not grant trusted intent
	untrustedEntries := []durable.Entry{
		{Kind: "pi.user", Payload: json.RawMessage(`{"source":"tool","text":"rm -rf /tmp/x"}`)},
	}
	evUntrusted := Evaluate(perms, DefaultClassifier{}, untrustedEntries, "bash", json.RawMessage(`{"cmd":"rm -rf /tmp/x"}`), false)
	if evUntrusted.Verdict != VerdictDeny {
		t.Fatalf("expected deny for untrusted source, got %+v", evUntrusted)
	}

	// Benign web_fetch allowed; cloud metadata endpoint asks
	evWeb := Evaluate(perms, DefaultClassifier{}, nil, "web_fetch", json.RawMessage(`{"url":"https://example.com"}`), false)
	if evWeb.Verdict != VerdictAllow || evWeb.Reason != "benign_web_fetch" {
		t.Fatalf("expected benign_web_fetch allow, got %+v", evWeb)
	}
	evMeta := Evaluate(perms, DefaultClassifier{}, nil, "web_fetch", json.RawMessage(`{"url":"http://169.254.169.254/latest"}`), false)
	if evMeta.Verdict != VerdictAsk {
		t.Fatalf("expected metadata web_fetch ask, got %+v", evMeta)
	}

	// MCP tool uses mcp_default
	evMCP := Evaluate(perms, DefaultClassifier{}, nil, "mcp:github_issue", json.RawMessage(`{}`), false)
	if evMCP.Policy != PolicyAlwaysAsk || evMCP.Verdict != VerdictAsk {
		t.Fatalf("expected mcp always_ask, got %+v", evMCP)
	}

	// PermissionsForMode
	bypass := PermissionsForMode("bypass", DefaultPermissions())
	if bypass.BuiltinDefault != PolicyAlwaysAllow || bypass.MCPDefault != PolicyAlwaysAllow {
		t.Fatalf("unexpected bypass perms: %+v", bypass)
	}
	acceptEdits := PermissionsForMode("accept_edits", DefaultPermissions())
	if acceptEdits.BuiltinDefault != PolicyAuto || acceptEdits.Overrides["edit"] != PolicyAlwaysAllow {
		t.Fatalf("unexpected accept_edits perms: %+v", acceptEdits)
	}
}

func TestGovernanceExtensionParkResolveAndHardDeny(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	var ranSafe atomic.Int32
	client := newQueueClient(
		toolCallReply(ai.ToolCall{ID: "call-ask", Name: "deploy", Arguments: `{"env":"staging"}`}),
		toolCallReply(ai.ToolCall{ID: "call-deny", Name: "bash", Arguments: `{"cmd":"drop database prod"}`}),
		textReply("governed done"),
	)
	brain := core.NewBrain(client, "mock-model", "sys")
	brain.Tools = []core.Tool{
		&stubTool{
			name: "deploy",
			fn: func(_ context.Context, _ json.RawMessage, _ *core.ToolContext) core.ToolOutput {
				ranSafe.Add(1)
				return core.ToolOutputOK("deployed")
			},
		},
		&stubTool{
			name: "bash",
			fn: func(_ context.Context, _ json.RawMessage, _ *core.ToolContext) core.ToolOutput {
				return core.ToolOutputOK("should never run")
			},
		},
	}

	prov := newFixedProvider(brain)
	govExt := NewGovernanceExtension(Permissions{
		BuiltinDefault: PolicyAuto,
		MCPDefault:     PolicyAlwaysAsk,
		Overrides:      map[string]Policy{"deploy": PolicyAlwaysAsk},
	})
	if govExt.Name() != "governance" {
		t.Fatalf("Name = %q", govExt.Name())
	}

	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{govExt}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "conv-gov",
		Provider:     "mock",
		RequestID:    "req-g1",
		Prompt:       "deploy staging",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	parked := waitTaskStatus(t, ctx, store, task.ID, durable.TaskSleeping, 5*time.Second)
	if parked.WaitSignalName != PermissionSignal {
		t.Fatalf("wait signal = %q, want %q", parked.WaitSignalName, PermissionSignal)
	}

	// Wrong call ID must be rejected
	if err := Resolve(ctx, store, sched, "conv-gov", task.ID, Decision{ToolCallID: "wrong", Approved: true}); err == nil {
		t.Fatalf("expected error for wrong toolCallId")
	}

	// Approve call-ask
	dec := Decision{ToolCallID: "call-ask", Approved: true, Reason: "lgtm"}
	if err := Resolve(ctx, store, sched, "conv-gov", task.ID, dec); err != nil {
		t.Fatalf("Resolve approve: %v", err)
	}
	// Idempotent replay succeeds
	if err := Resolve(ctx, store, sched, "conv-gov", task.ID, dec); err != nil {
		t.Fatalf("idempotent Resolve failed: %v", err)
	}
	// Conflicting replay fails
	if err := Resolve(ctx, store, sched, "conv-gov", task.ID, Decision{ToolCallID: "call-ask", Approved: false}); err == nil {
		t.Fatalf("expected error for conflicting decision replay")
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	if ranSafe.Load() != 1 {
		t.Fatalf("deploy tool ran %d times, want 1", ranSafe.Load())
	}

	// Hard-denied call-deny was recorded in GovernanceDoc and cannot be overridden.
	var govState core.GovernanceState
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		govState, e = core.ReadDoc(r, core.GovernanceDoc, Scope, "conv-gov")
		return e
	}); err != nil {
		t.Fatalf("read gov doc: %v", err)
	}
	if !govState.HardDeniedCalls["call-deny"] {
		t.Fatalf("expected call-deny in HardDeniedCalls: %+v", govState.HardDeniedCalls)
	}
	if err := Resolve(ctx, store, sched, "conv-gov", task.ID, Decision{ToolCallID: "call-deny", Approved: true}); err == nil {
		t.Fatalf("expected hard-denied call override to fail")
	}
}

// --- 3. Grader Extension Tests ---

func TestGraderStripJSONFencesAndDeterministicGate(t *testing.T) {
	if got := StripJSONFences("  ```json\n{\"a\":1}\n```  "); got != `{"a":1}` {
		t.Fatalf("StripJSONFences = %q", got)
	}
	if got := StripJSONFences(`{"plain":true}`); got != `{"plain":true}` {
		t.Fatalf("StripJSONFences plain = %q", got)
	}

	vFail := RubricVerdict{Satisfied: true, Summary: "Looks good", UnmetItems: []string{}, Iteration: 1}
	ApplyDeterministicGate(&vFail, []DeterministicCheckEvidence{{Name: "go test", Passed: false, Summary: "1 failure"}}, false)
	if vFail.Satisfied || len(vFail.UnmetItems) != 1 || !strings.Contains(vFail.UnmetItems[0], "go test") {
		t.Fatalf("failed check gate did not override: %+v", vFail)
	}

	vMissing := RubricVerdict{Satisfied: true, Summary: "All good", UnmetItems: []string{}, Iteration: 1}
	ApplyDeterministicGate(&vMissing, nil, true)
	if vMissing.Satisfied || len(vMissing.UnmetItems) != 1 || !strings.Contains(vMissing.UnmetItems[0], "Missing passing deterministic check evidence") {
		t.Fatalf("missing evidence gate did not override: %+v", vMissing)
	}

	vPass := RubricVerdict{Satisfied: true, Summary: "All good", UnmetItems: []string{}, Iteration: 1}
	ApplyDeterministicGate(&vPass, []DeterministicCheckEvidence{{Name: "go test", Passed: true, Summary: "12 passed"}}, true)
	if !vPass.Satisfied || len(vPass.UnmetItems) != 0 {
		t.Fatalf("passing evidence should stay satisfied: %+v", vPass)
	}
}

type toggleCheckProvider struct {
	ExplicitReviewProvider
	calls atomic.Int32
}

func (p *toggleCheckProvider) ReviewDetailed(_ context.Context, request ReviewRequest) (*DetailedOutcomeReview, error) {
	round := p.calls.Add(1) - 1
	rev := request.Explicit()
	if rev == nil {
		return nil, nil
	}
	check := DeterministicCheckEvidence{Name: "unit-tests", Passed: true, Summary: "all tests passed"}
	if round == 0 {
		check = DeterministicCheckEvidence{Name: "unit-tests", Passed: false, Summary: "test_foo panicked"}
	}
	return &DetailedOutcomeReview{
		Review:                       *rev,
		DeterministicChecks:          []DeterministicCheckEvidence{check},
		RequireDeterministicEvidence: true,
	}, nil
}

func TestGraderExtensionRetryDeterministicGateAndTreeSpend(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	client := newQueueClient(
		textReply("draft 1"),
		textReplyWithUsage("```json\n{\"satisfied\":true,\"summary\":\"rubber stamp 1\",\"unmetItems\":[]}\n```", ai.Usage{Input: 1000, Output: 500}),
		textReply("draft 2"),
		textReplyWithUsage(`{"satisfied":true,"summary":"verified 2","unmetItems":[]}`, ai.Usage{Input: 1000, Output: 500}),
	)
	brain := core.NewBrain(client, "deepseek-chat", "sys")
	prov := newFixedProvider(brain)
	graderProv := &toggleCheckProvider{}
	graderExt := NewGraderExtension(graderProv)
	if graderExt.Name() != "grader" {
		t.Fatalf("Name = %q", graderExt.Name())
	}

	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{graderExt}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "det-gate-conv",
		Provider:     "mock",
		RequestID:    "req-det-1",
		Prompt:       "fix bug",
		Source:       "user",
		System:       "sys",
		Rubric:       &Rubric{Markdown: "- tests pass", MaxIterations: 3},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	var res genResultView
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if res.RubricVerdict == nil || !res.RubricVerdict.Satisfied || res.RubricVerdict.Iteration != 2 {
		t.Fatalf("unexpected verdict: %+v", res.RubricVerdict)
	}

	var gov core.GovernanceState
	var spent int64
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		gov, e = core.ReadDoc(r, core.GovernanceDoc, core.ConversationScope, "det-gate-conv")
		if e != nil {
			return e
		}
		spent, e = TreeSpend(r, "det-gate-conv")
		return e
	}); err != nil {
		t.Fatalf("read state: %v", err)
	}
	if len(gov.RubricHistory) != 2 || gov.LastRubricVerdict == nil || !gov.LastRubricVerdict.Satisfied {
		t.Fatalf("unexpected governance rubric history: %+v", gov.RubricHistory)
	}
	if spent <= 0 {
		t.Fatalf("expected grader usage counted in TreeSpend, got %d", spent)
	}
}

func TestGraderExtensionBudgetPauseAndResumeReusesSavedEvidence(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	// Seed conversation and budget: cap 100 micros; model turn uses deepseek-chat (cost > 100 micros)
	// so by the time GraderExtension runs in phaseYieldCheck, budget is already reached.
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		_, err := tx.CreateConversation("conv-grader-budget", "mock")
		return err
	}); err != nil {
		t.Fatalf("create conv: %v", err)
	}

	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	if _, err := SetBudget(ctx, store, sched, "conv-grader-budget", "", 100); err != nil {
		t.Fatalf("set budget: %v", err)
	}

	var reviewCalls atomic.Int32
	countingProv := &countingReviewProvider{calls: &reviewCalls}

	client := newQueueClient(
		textReplyWithUsage("draft output", ai.Usage{Input: 100_000, Output: 10_000}),
		textReply(`{"satisfied":true,"summary":"passed after raise","unmetItems":[]}`),
	)
	prov := newFixedProvider(core.NewBrain(client, "deepseek-chat", "sys"))
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{
		NewGraderExtension(countingProv),
	}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "conv-grader-budget",
		Provider:     "mock",
		RequestID:    "req-gb1",
		Prompt:       "ship feature",
		Source:       "user",
		System:       "sys",
		Rubric:       &Rubric{Markdown: "- feature works", MaxIterations: 2},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	parked := waitTaskStatus(t, ctx, store, task.ID, durable.TaskSleeping, 5*time.Second)
	if parked.WaitSignalName != BudgetSignal {
		t.Fatalf("wait signal = %q, want %q", parked.WaitSignalName, BudgetSignal)
	}
	if reviewCalls.Load() != 1 {
		t.Fatalf("reviewCalls before resume = %d, want 1", reviewCalls.Load())
	}

	if _, err := SetBudget(ctx, store, sched, "conv-grader-budget", task.ID, 10_000_000); err != nil {
		t.Fatalf("raise budget: %v", err)
	}
	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	if reviewCalls.Load() != 1 {
		t.Fatalf("reviewCalls after resume = %d, want 1 (should reuse saved evidence)", reviewCalls.Load())
	}
}

type countingReviewProvider struct {
	ExplicitReviewProvider
	calls *atomic.Int32
}

func (p *countingReviewProvider) ReviewDetailed(_ context.Context, request ReviewRequest) (*DetailedOutcomeReview, error) {
	p.calls.Add(1)
	rev := request.Explicit()
	if rev == nil {
		return nil, nil
	}
	return &DetailedOutcomeReview{Review: *rev}, nil
}

func TestGraderExtensionRejectsTextOnlyWhenEvidenceRequired(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	client := newQueueClient(
		textReply("draft 1"),
		textReply(`{"satisfied":true,"summary":"looks fine","unmetItems":[]}`),
	)
	prov := newFixedProvider(core.NewBrain(client, "mock-model", "sys"))
	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)

	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{
		DefaultGraderExtension().WithRequireDeterministicEvidence(true),
	}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "det-missing-conv",
		Provider:     "mock",
		RequestID:    "req-det-missing",
		Prompt:       "ship",
		Source:       "user",
		System:       "sys",
		Rubric:       &Rubric{Markdown: "- tests pass", MaxIterations: 1},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	var res genResultView
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.RubricVerdict == nil || res.RubricVerdict.Satisfied {
		t.Fatalf("expected unsatisfied verdict, got %+v", res.RubricVerdict)
	}
	if res.MaxIterationsReached == nil || !*res.MaxIterationsReached {
		t.Fatalf("expected maxIterationsReached=true, got %+v", res.MaxIterationsReached)
	}
}

// --- 4. Memory Extension Tests ---

type fakeMemoryPort struct {
	mu    sync.Mutex
	lines []string
	fail  error
}

func (m *fakeMemoryPort) Prompt() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.lines, "\n")
}

func (m *fakeMemoryPort) Remember(_ context.Context, note string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.lines = append(m.lines, note)
	return nil
}

func (m *fakeMemoryPort) Rewrite(_ context.Context, content string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return 0, m.fail
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		m.lines = nil
		return 0, nil
	}
	m.lines = strings.Split(trimmed, "\n")
	return len(m.lines), nil
}

func TestMemoryToolsAndPromptSection(t *testing.T) {
	ctx := context.Background()
	port := &fakeMemoryPort{}
	ext := NewMemoryExtension(port)
	if ext.Name() != "memory" {
		t.Fatalf("Name = %q", ext.Name())
	}
	if secs := ext.Sections(); len(secs) != 0 {
		t.Fatalf("expected empty sections when memory empty, got %+v", secs)
	}

	tools := ext.Tools()
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}
	rememberTool, rewriteTool := tools[0], tools[1]

	// Empty note rejected
	outEmpty := rememberTool.Execute(ctx, json.RawMessage(`{"note":"   "}`), core.BackgroundToolContext())
	if !outEmpty.IsError {
		t.Fatalf("expected error on empty note")
	}

	// Valid note remembered
	outOK := rememberTool.Execute(ctx, json.RawMessage(`{"note":"prefer gofmt"}`), core.BackgroundToolContext())
	if outOK.IsError {
		t.Fatalf("unexpected error: %s", outOK.Text)
	}
	secs := ext.Sections()
	if len(secs) != 1 || secs[0].Key != "memory" || !strings.Contains(secs[0].Content, "## 记性") || !strings.Contains(secs[0].Content, "prefer gofmt") {
		t.Fatalf("unexpected sections: %+v", secs)
	}

	// Rewrite updates line count
	outRewrite := rewriteTool.Execute(ctx, json.RawMessage(`{"content":"line1\nline2"}`), core.BackgroundToolContext())
	if outRewrite.IsError || !strings.Contains(outRewrite.Text, "2") {
		t.Fatalf("unexpected rewrite output: %+v", outRewrite)
	}

	// Storage error surfaced cleanly
	port.fail = NewMemoryStorageError("disk full")
	outErr := rememberTool.Execute(ctx, json.RawMessage(`{"note":"x"}`), core.BackgroundToolContext())
	if !outErr.IsError || !strings.Contains(outErr.Text, "disk full") {
		t.Fatalf("expected storage error, got %+v", outErr)
	}
}

// --- 5. Subagent Extension Tests ---

func TestSubagentExtensionDelegationAndNoNesting(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	// Model calls in order:
	// 1. Parent calls spawn_agent
	// 2. Child (subagent:*) tries to nest spawn_agent (denied!)
	// 3. Child returns final report
	// 4. Parent returns final answer
	client := newQueueClient(
		toolCallReply(ai.ToolCall{
			ID:        "sp1",
			Name:      "spawn_agent",
			Arguments: `{"brief":"inspect module","label":"helper-1"}`,
		}),
		toolCallReply(ai.ToolCall{
			ID:        "nested-sp",
			Name:      "spawn_agent",
			Arguments: `{"brief":"nested attempt"}`,
		}),
		textReply("child findings: all green"),
		textReply("parent integrated child findings"),
	)
	prov := newFixedProvider(core.NewBrain(client, "mock-model", "sys"))
	subExt := DefaultSubagentExtension()
	if subExt.Name() != "subagent" || len(subExt.Tools()) != 1 {
		t.Fatalf("unexpected subagent extension metadata")
	}
	if len(DefaultSubagentExtension().WithoutGlobalTools().Tools()) != 0 {
		t.Fatalf("WithoutGlobalTools should expose 0 tools")
	}

	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{subExt}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "parent-conv",
		Provider:     "mock",
		RequestID:    "req-sub-1",
		Prompt:       "delegate task",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	var res genResultView
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Output != "parent integrated child findings" {
		t.Fatalf("output = %q", res.Output)
	}

	// Verify parent tool result received child's answer and events were emitted.
	var parentEntries []durable.Entry
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		parentEntries, e = r.VisibleEntries("parent-conv")
		return e
	}); err != nil {
		t.Fatalf("entries: %v", err)
	}
	foundChildAnswer := false
	for _, e := range parentEntries {
		if e.Kind == "pi.tool_result" {
			var tr toolResultEntryView
			if json.Unmarshal(e.Payload, &tr) == nil && tr.Ok && strings.Contains(string(tr.Output), "child findings: all green") {
				foundChildAnswer = true
			}
		}
	}
	if !foundChildAnswer {
		t.Fatalf("parent transcript missing child answer")
	}

	events := prov.Events()
	var sawSpawned, sawCompleted bool
	for _, ev := range events {
		if ev.Kind == core.EventSubagentSpawned && ev.Label == "helper-1" {
			sawSpawned = true
		}
		if ev.Kind == core.EventSubagentStatusChanged && ev.Status == "completed" {
			sawCompleted = true
		}
	}
	if !sawSpawned || !sawCompleted {
		t.Fatalf("missing subagent lifecycle events: spawned=%v completed=%v", sawSpawned, sawCompleted)
	}
}

// --- 6. Todo Extension Tests ---

func TestTodoDAGValidationCyclesAndTransitions(t *testing.T) {
	// Empty add rejected
	if _, probs := TodoAdd(nil, nil); len(probs) == 0 {
		t.Fatalf("expected problem on empty add")
	}
	// Invalid ID rejected
	if _, probs := TodoAdd(nil, []NewTodo{{ID: "-bad", Brief: "work"}}); len(probs) == 0 {
		t.Fatalf("expected problem on bad id")
	}
	// Cycle rejected by Kahn
	if _, probs := TodoAdd(nil, []NewTodo{
		{ID: "a", Brief: "step a", After: []string{"b"}},
		{ID: "b", Brief: "step b", After: []string{"a"}},
	}); len(probs) == 0 {
		t.Fatalf("expected cycle rejection")
	}
	// >30 limit rejected
	many := make([]NewTodo, 31)
	for i := range many {
		many[i] = NewTodo{ID: "t" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))), Brief: "work"}
	}
	if _, probs := TodoAdd(nil, many); len(probs) == 0 {
		t.Fatalf("expected max 30 rejection")
	}

	// Valid DAG add
	g, probs := TodoAdd(nil, []NewTodo{
		{ID: "read", Brief: "read files"},
		{ID: "edit", Brief: "edit code", After: []string{"read"}},
	})
	if len(probs) != 0 || len(g) != 2 {
		t.Fatalf("unexpected add result: len=%d probs=%v", len(g), probs)
	}
	txt := TodoText(g)
	if !strings.Contains(txt, "read") || !strings.Contains(txt, "edit") {
		t.Fatalf("unexpected TodoText: %q", txt)
	}

	// Transition Waiting -> Failed -> Waiting increments Tries
	failed := core.TodoFailed
	g, err := TodoUpdate(g, "read", TodoChange{State: &failed})
	if err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	waiting := core.TodoWaiting
	g, err = TodoUpdate(g, "read", TodoChange{State: &waiting})
	if err != nil || g[0].Tries != 1 {
		t.Fatalf("retry failed: err=%v tries=%d", err, g[0].Tries)
	}

	// Mark Done -> cannot edit brief or transition back to Waiting
	doneState := core.TodoDone
	resStr := "all read"
	g, err = TodoUpdate(g, "read", TodoChange{State: &doneState, Result: &resStr})
	if err != nil {
		t.Fatalf("mark done: %v", err)
	}
	newBrief := "nope"
	if _, err := TodoUpdate(g, "read", TodoChange{Brief: &newBrief}); err == nil {
		t.Fatalf("expected error editing closed todo")
	}
	if _, err := TodoUpdate(g, "read", TodoChange{State: &waiting}); err == nil {
		t.Fatalf("expected error transitioning done -> waiting")
	}
}

func TestTodoToolsDurableStoreAndAutoClear(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	ext := DefaultTodoExtension()
	if ext.Name() != "todo" || len(ext.Tools()) != 3 {
		t.Fatalf("unexpected TodoExtension tools")
	}
	if len(DefaultTodoExtension().WithoutGlobalTools().Tools()) != 0 {
		t.Fatalf("WithoutGlobalTools should expose 0 tools")
	}

	tools := ext.Tools()
	addTool, updTool, listTool := tools[0], tools[1], tools[2]
	tctx := &core.ToolContext{
		Cancel:         ai.NeverCancel(),
		Store:          store,
		ConversationID: "conv-todo",
	}

	outAdd := addTool.Execute(ctx, json.RawMessage(`{"tasks":[{"id":"one","brief":"first task"}]}`), tctx)
	if outAdd.IsError {
		t.Fatalf("todo_add failed: %s", outAdd.Text)
	}
	outList := listTool.Execute(ctx, json.RawMessage(`{}`), tctx)
	if outList.IsError || !strings.Contains(outList.Text, "one") {
		t.Fatalf("todo_list unexpected: %+v", outList)
	}

	// Completing last item auto-clears durable TodoDoc
	outDone := updTool.Execute(ctx, json.RawMessage(`{"id":"one","state":"done","result":"finished"}`), tctx)
	if outDone.IsError || !strings.Contains(outDone.Text, "收起来了") {
		t.Fatalf("todo_update unexpected: %+v", outDone)
	}
	var doc core.TodoDocState
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		doc, e = core.ReadDoc(r, core.TodoDoc, core.ConversationScope, "conv-todo")
		return e
	}); err != nil {
		t.Fatalf("read todo doc: %v", err)
	}
	if len(doc.Items) != 0 {
		t.Fatalf("expected auto-cleared todo doc, got %d items", len(doc.Items))
	}
}

// --- 7. CodeMode Extension Tests ---

func TestCodeModeExtensionDispatchAndGovernance(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	cmExt := NewCodeModeExtension().WithSection(true)
	if cmExt.Name() != "codemode" || len(cmExt.Sections()) != 1 {
		t.Fatalf("unexpected CodeModeExtension metadata")
	}

	client := newQueueClient(
		toolCallReply(ai.ToolCall{
			ID:        "cm-call-1",
			Name:      "run_code",
			Arguments: `{"script":"const res = call(\"ping_local\", { msg: \"ok\" }); return { ping: res };","timeoutMs":5000}`,
		}),
		textReply("js complete"),
	)
	brain := core.NewBrain(client, "deepseek-chat", "sys")
	brain.Tools = []core.Tool{
		&stubTool{
			name: "ping_local",
			safe: true,
			fn: func(_ context.Context, args json.RawMessage, _ *core.ToolContext) core.ToolOutput {
				var in struct {
					Msg string `json:"msg"`
				}
				_ = json.Unmarshal(args, &in)
				out, _ := json.Marshal(struct {
					Pong string `json:"pong"`
				}{Pong: in.Msg})
				return core.ToolOutputOK(string(out))
			},
		},
	}

	prov := newFixedProvider(brain)
	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{
		cmExt,
		NewGovernanceExtension(Permissions{
			BuiltinDefault: PolicyAlwaysAllow,
			MCPDefault:     PolicyAlwaysAsk,
			Overrides:      map[string]Policy{"blocked_tool": PolicyAlwaysAsk},
		}),
	}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "cm-conv",
		Provider:     "mock",
		RequestID:    "req-cm-1",
		Prompt:       "run js",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}

	var entries []durable.Entry
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		entries, e = r.VisibleEntries("cm-conv")
		return e
	}); err != nil {
		t.Fatalf("entries: %v", err)
	}
	var cmRes codemode.CodeModeResult
	found := false
	for _, e := range entries {
		if e.Kind == "pi.tool_result" {
			var tr toolResultEntryView
			if err := json.Unmarshal(e.Payload, &tr); err == nil && tr.Ok {
				var rawStr string
				if err := json.Unmarshal(tr.Output, &rawStr); err == nil {
					if err := json.Unmarshal([]byte(rawStr), &cmRes); err == nil {
						found = true
					}
				}
			}
		}
	}
	if !found || cmRes.ReplayedCalls != 1 || !strings.Contains(string(cmRes.Value), `"pong":"ok"`) {
		t.Fatalf("unexpected codemode result: found=%v res=%+v val=%s", found, cmRes, string(cmRes.Value))
	}
}

// --- 8. OAR Extension Tests ---

func TestOarListFiltersAllowedRuntimes(t *testing.T) {
	ctx := context.Background()
	reg := oar.NewRegistry()
	reg.Register(oar.NewScriptedRuntime("alpha", oar.EchoScript()))
	reg.Register(oar.NewScriptedRuntime("beta", oar.EchoScript()))

	policy := DefaultOarPolicy()
	policy.AllowedRuntimes = []string{"beta"}
	ext := NewOarExtension(reg, policy)
	defer ext.Close(time.Second)

	if ext.Name() != "oar" || ext.Registry() != reg || ext.Policy().MaxConcurrent != 2 {
		t.Fatalf("unexpected OarExtension accessors")
	}

	var listTool core.Tool
	for _, tl := range ext.Tools() {
		if tl.Spec().Name == "oar_list" {
			listTool = tl
		}
	}
	if listTool == nil {
		t.Fatalf("missing oar_list tool")
	}
	out := listTool.Execute(ctx, json.RawMessage(`{}`), core.BackgroundToolContext())
	if out.IsError {
		t.Fatalf("oar_list error: %s", out.Text)
	}
	var parsed OarListDetails
	if err := json.Unmarshal([]byte(out.Text), &parsed); err != nil {
		t.Fatalf("decode oar_list: %v", err)
	}
	if len(parsed.Runtimes) != 1 || parsed.Runtimes[0].ID != "beta" {
		t.Fatalf("unexpected runtimes: %+v", parsed.Runtimes)
	}
}

func TestOarRunPlanVsBypassAndTreeSpend(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	reg := oar.NewRegistry()
	reg.Register(oar.DemoScriptedRuntime())

	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	policy := DefaultOarPolicy()
	policy.AllowedWorkdirs = []string{dir}
	oarExt := NewOarExtension(reg, policy)
	defer oarExt.Close(time.Second)

	argsPlan, _ := json.Marshal(struct {
		Runtime        string `json:"runtime"`
		Cwd            string `json:"cwd"`
		Prompt         string `json:"prompt"`
		PermissionMode string `json:"permissionMode"`
	}{"scripted", dir, "inspect", "plan"})
	argsBypass, _ := json.Marshal(struct {
		Runtime        string `json:"runtime"`
		Cwd            string `json:"cwd"`
		Prompt         string `json:"prompt"`
		PermissionMode string `json:"permissionMode"`
	}{"scripted", dir, "write now", "bypass"})

	client := newQueueClient(
		toolCallReply(ai.ToolCall{ID: "c1", Name: "oar_run", Arguments: string(argsPlan)}),
		toolCallReply(ai.ToolCall{ID: "c2", Name: "oar_run", Arguments: string(argsBypass)}),
		textReply("reviewed"),
	)
	prov := newFixedProvider(core.NewBrain(client, "deepseek-chat", "sys"))
	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)

	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{oarExt}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, core.Request{
		Conversation: "oar-1",
		Provider:     "mock",
		RequestID:    "r1",
		Prompt:       "delegate",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	done, err := sched.Wait(ctx, task.ID, 10*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}

	var entries []durable.Entry
	var spent int64
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		entries, e = r.VisibleEntries("oar-1")
		if e != nil {
			return e
		}
		spent, e = TreeSpend(r, "oar-1")
		return e
	}); err != nil {
		t.Fatalf("read entries/spend: %v", err)
	}

	var results []oarCompletedResult
	for _, e := range entries {
		if e.Kind == "pi.tool_result" {
			var tr toolResultEntryView
			if json.Unmarshal(e.Payload, &tr) == nil && tr.Ok {
				var str string
				if json.Unmarshal(tr.Output, &str) == nil {
					var res oarCompletedResult
					if json.Unmarshal([]byte(str), &res) == nil {
						results = append(results, res)
					}
				}
			}
		}
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 oar tool results, got %d", len(results))
	}
	if results[0].Interrupted || !strings.Contains(results[0].Output, "I did not write the file.") {
		t.Fatalf("unexpected plan result: %+v", results[0])
	}
	if results[1].Interrupted || !strings.Contains(results[1].Output, "Done.") {
		t.Fatalf("unexpected bypass result: %+v", results[1])
	}
	if spent != 4200 {
		t.Fatalf("TreeSpend = %d, want 4200", spent)
	}
}

func TestOarRunCrashAfterTurnStartedReturnsInterrupted(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := kitcore.Command("git", "init", "-q").Dir(dir).Run(ctx); err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dirty_oar.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	var promptCount atomic.Int32
	reg := oar.NewRegistry()
	reg.Register(oar.NewScriptedRuntime("scripted", oar.ComputedScript(func(_ *oar.TurnAsk) ([]oar.Step, error) {
		promptCount.Add(1)
		return []oar.Step{oar.StepText("should never run")}, nil
	})))

	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	oarExt := NewOarExtension(reg, DefaultOarPolicy())
	defer oarExt.Close(time.Second)

	prov := newFixedProvider(core.NewBrain(newQueueClient(), "mock-model", "sys"))
	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{oarExt}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	canon, err := canonicalizePath(dir)
	if err != nil {
		t.Fatalf("canon: %v", err)
	}
	cpBytes, _ := json.Marshal(oarRunCheckpoint{
		ParentToolTaskID: "tool-1",
		ParentConvID:     "conv-oar-crash",
		CallID:           "call-1",
		Runtime:          "scripted",
		Cwd:              dir,
		CanonicalCwd:     canon,
		Prompt:           "do side effect",
		PermissionMode:   oarcore.PermissionBypass,
		Depth:            0,
	})
	crashed := durable.NewTask(OarTaskKind, OarPhaseRun)
	crashed.ID = "oar-crashed"
	crashed.ConversationID = "conv-oar-crash"
	crashed.Checkpoint = cpBytes
	crashed.Memo = json.RawMessage(`{"turnStarted":true}`)

	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation("conv-oar-crash", "mock"); err != nil {
			return err
		}
		_, err := core.WriteDoc(tx, core.OarSessionDoc, core.TaskScope, "oar-crashed", &core.OarSessionState{
			RuntimeID:       "scripted",
			VendorSessionID: "vendor-99",
			Cwd:             dir,
			PermissionMode:  "bypass",
			Status:          "opened",
		})
		return err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, _, err := sched.Start(ctx, crashed); err != nil {
		t.Fatalf("start crashed task: %v", err)
	}
	done, err := sched.Wait(ctx, "oar-crashed", 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	if promptCount.Load() != 0 {
		t.Fatalf("crashed run re-prompted %d times", promptCount.Load())
	}
	var res oarInterruptedResult
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if !res.Interrupted || res.VendorSessionID != "vendor-99" || res.GitStatus == nil || !strings.Contains(*res.GitStatus, "dirty_oar.txt") {
		t.Fatalf("unexpected interrupted result: %+v", res)
	}
}

func TestOarRunConcurrentMutatingCwdMutex(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	entered := make(chan struct{}, 1)
	release := make(chan struct{})

	reg := oar.NewRegistry()
	reg.Register(oar.NewScriptedRuntime("scripted", oar.ComputedScript(func(_ *oar.TurnAsk) ([]oar.Step, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
		return []oar.Step{oar.StepText("done"), oar.StepFinish(oarcore.StopCompleted)}, nil
	})))

	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	oarExt := NewOarExtension(reg, DefaultOarPolicy())
	defer oarExt.Close(time.Second)

	args1, _ := json.Marshal(struct {
		Runtime        string `json:"runtime"`
		Cwd            string `json:"cwd"`
		Prompt         string `json:"prompt"`
		PermissionMode string `json:"permissionMode"`
	}{"scripted", dir, "mut1", "bypass"})
	args2, _ := json.Marshal(struct {
		Runtime        string `json:"runtime"`
		Cwd            string `json:"cwd"`
		Prompt         string `json:"prompt"`
		PermissionMode string `json:"permissionMode"`
	}{"scripted", dir, "mut2", "bypass"})

	prov := newFixedProvider(nil)
	prov.SetBrain("mut1", core.NewBrain(newQueueClient(
		toolCallReply(ai.ToolCall{ID: "c1", Name: "oar_run", Arguments: string(args1)}),
		textReply("t1 done"),
	), "deepseek-chat", "sys"))
	prov.SetBrain("mut2", core.NewBrain(newQueueClient(
		toolCallReply(ai.ToolCall{ID: "c2", Name: "oar_run", Arguments: string(args2)}),
		textReply("saw conflict"),
	), "deepseek-chat", "sys"))

	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{oarExt}))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, t1, _, err := eng.Submit(ctx, core.Request{
		Conversation: "mut1",
		Provider:     "mock",
		RequestID:    "r1",
		Prompt:       "go",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit t1: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for first OAR session to enter scripted turn")
	}

	// Second mutating session on same cwd must be rejected via tool error
	_, t2, _, err := eng.Submit(ctx, core.Request{
		Conversation: "mut2",
		Provider:     "mock",
		RequestID:    "r2",
		Prompt:       "go2",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit t2: %v", err)
	}
	d2, err := sched.Wait(ctx, t2.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait t2: %v", err)
	}
	if d2.TerminalReason != "completed" {
		t.Fatalf("t2 terminal_reason = %q", d2.TerminalReason)
	}

	var e2 []durable.Entry
	if err := store.Read(ctx, func(r *durable.Read) error {
		var e error
		e2, e = r.VisibleEntries("mut2")
		return e
	}); err != nil {
		t.Fatalf("read mut2 entries: %v", err)
	}
	sawConflictErr := false
	for _, e := range e2 {
		if e.Kind == "pi.tool_result" {
			var tr toolResultEntryView
			if json.Unmarshal(e.Payload, &tr) == nil && !tr.Ok && strings.Contains(tr.Error, "concurrent mutating") {
				sawConflictErr = true
			}
		}
	}
	if !sawConflictErr {
		t.Fatalf("expected concurrent mutating rejection in mut2 transcript")
	}

	// Also verify oar_steer works on the live session before releasing it.
	var steerTool core.Tool
	for _, tl := range oarExt.Tools() {
		if tl.Spec().Name == "oar_steer" {
			steerTool = tl
		}
	}
	active := oarExt.ActiveSessions(ctx)
	if len(active) != 1 {
		t.Fatalf("expected 1 active session, got %d", len(active))
	}
	steerArgs, _ := json.Marshal(OarSteerArgs{Target: active[0].VendorSessionID, Message: "focus"})
	steerOut := steerTool.Execute(ctx, steerArgs, core.BackgroundToolContext())
	if steerOut.IsError {
		t.Fatalf("oar_steer failed: %s", steerOut.Text)
	}

	close(release)
	d1, err := sched.Wait(ctx, t1.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait t1: %v", err)
	}
	if d1.TerminalReason != "completed" {
		t.Fatalf("t1 terminal_reason = %q", d1.TerminalReason)
	}
	if rem := oarExt.ActiveSessions(ctx); len(rem) != 0 {
		t.Fatalf("expected 0 active sessions after completion, got %d", len(rem))
	}
}

func TestOarRunDepthLimitAndAbortCleanup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	t.Run("env_depth_limit", func(t *testing.T) {
		t.Setenv(oarDepthEnv, "1")
		reg := oar.NewRegistry()
		reg.Register(oar.NewScriptedRuntime("scripted", oar.EchoScript()))

		store, err := durable.OpenSQLiteMemoryStore(ctx)
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer func() { _ = store.Close(ctx) }()

		oarExt := NewOarExtension(reg, DefaultOarPolicy()) // MaxDepth = 1
		defer oarExt.Close(time.Second)

		argsRaw, _ := json.Marshal(struct {
			Runtime string `json:"runtime"`
			Cwd     string `json:"cwd"`
			Prompt  string `json:"prompt"`
		}{"scripted", dir, "nested"})

		prov := newFixedProvider(core.NewBrain(newQueueClient(
			toolCallReply(ai.ToolCall{ID: "d1", Name: "oar_run", Arguments: string(argsRaw)}),
			textReply("depth blocked"),
		), "mock-model", "sys"))

		sched := durable.NewScheduler(store, 4)
		defer sched.Close(ctx)
		eng := core.NewEngine(store, prov).WithExtensions(core.NewExtensionRunner([]core.Extension{oarExt}))
		eng.Register(sched)
		if err := sched.Recover(ctx); err != nil {
			t.Fatalf("recover: %v", err)
		}

		_, task, _, err := eng.Submit(ctx, core.Request{
			Conversation: "conv-depth",
			Provider:     "mock",
			RequestID:    "r-depth",
			Prompt:       "try nest",
			Source:       "user",
			System:       "sys",
		})
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		done, err := sched.Wait(ctx, task.ID, 5*time.Second)
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
		if done.TerminalReason != "completed" {
			t.Fatalf("terminal_reason = %q", done.TerminalReason)
		}
		var entries []durable.Entry
		_ = store.Read(ctx, func(r *durable.Read) error {
			entries, _ = r.VisibleEntries("conv-depth")
			return nil
		})
		sawDepthErr := false
		for _, e := range entries {
			if e.Kind == "pi.tool_result" {
				var tr toolResultEntryView
				if json.Unmarshal(e.Payload, &tr) == nil && !tr.Ok && strings.Contains(tr.Error, "recursion depth") {
					sawDepthErr = true
				}
			}
		}
		if !sawDepthErr {
			t.Fatalf("expected recursion depth error in tool_result")
		}
	})

	t.Run("abort_cleanup_and_prune", func(t *testing.T) {
		reg := oar.NewRegistry()
		reg.Register(oar.DemoScriptedRuntime())
		rt, err := reg.Require("scripted")
		if err != nil {
			t.Fatalf("require: %v", err)
		}
		sess1, err := rt.Open(ctx, oarcore.SessionOptions{Cwd: dir})
		if err != nil {
			t.Fatalf("open sess1: %v", err)
		}
		sess2, err := rt.Open(ctx, oarcore.SessionOptions{Cwd: dir})
		if err != nil {
			t.Fatalf("open sess2: %v", err)
		}

		store, err := durable.OpenSQLiteMemoryStore(ctx)
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer func() { _ = store.Close(ctx) }()

		oarExt := NewOarExtension(reg, DefaultOarPolicy())
		sched := durable.NewScheduler(store, 2)
		defer sched.Close(ctx)

		task1 := durable.NewTask(OarTaskKind, OarPhaseRun)
		task1.ID = "oar-abort-1"
		task1.ConversationID = "conv-abort"
		task2 := durable.NewTask(OarTaskKind, OarPhaseRun)
		task2.ID = "oar-abort-2"
		task2.ConversationID = "conv-abort"

		if err := store.Write(ctx, func(tx *durable.Tx) error {
			if _, err := tx.CreateConversation("conv-abort", "mock"); err != nil {
				return err
			}
			if _, _, err := tx.CreateTask(task1); err != nil {
				return err
			}
			_, _, err := tx.CreateTask(task2)
			return err
		}); err != nil {
			t.Fatalf("seed tasks: %v", err)
		}

		canon, _ := canonicalizePath(dir)
		oarExt.inner.mu.Lock()
		oarExt.inner.active[task1.ID] = activeOarRecord{
			store: store,
			entry: ActiveOarSession{
				TaskID:          task1.ID,
				ConversationID:  "conv-abort",
				RuntimeID:       "scripted",
				VendorSessionID: sess1.ID(),
				Cwd:             dir,
				CanonicalCwd:    canon,
				PermissionMode:  oarcore.PermissionPlan,
				Session:         sess1,
			},
		}
		oarExt.inner.active[task2.ID] = activeOarRecord{
			store: store,
			entry: ActiveOarSession{
				TaskID:          task2.ID,
				ConversationID:  "conv-abort",
				RuntimeID:       "scripted",
				VendorSessionID: sess2.ID(),
				Cwd:             dir,
				CanonicalCwd:    canon,
				PermissionMode:  oarcore.PermissionPlan,
				Session:         sess2,
			},
		}
		oarExt.inner.mu.Unlock()

		if got := len(oarExt.ActiveSessions(ctx)); got != 2 {
			t.Fatalf("active = %d, want 2", got)
		}

		// 1. OnTaskAborted removes task1 and cleans it up via TaskGroup.Go
		oarExt.OnTaskAborted([]string{task1.ID})
		if got := len(oarExt.ActiveSessions(ctx)); got != 1 {
			t.Fatalf("active after OnTaskAborted = %d, want 1", got)
		}

		// 2. Direct scheduler abort without OnTaskAborted is pruned by ActiveSessions
		if err := sched.Abort(ctx, task2.ID); err != nil {
			t.Fatalf("sched abort: %v", err)
		}
		if got := len(oarExt.ActiveSessions(ctx)); got != 0 {
			t.Fatalf("active after prune = %d, want 0", got)
		}
		if !oarExt.Close(2 * time.Second) {
			t.Fatalf("OarExtension TaskGroup did not drain cleanly")
		}
	})
}

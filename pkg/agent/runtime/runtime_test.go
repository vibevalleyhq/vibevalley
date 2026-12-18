package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	"vibevalley.dev/vibevalley/pkg/agent/harness"
	"vibevalley.dev/vibevalley/pkg/agent/runtime"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

const waitTimeout = 10 * time.Second

func textBlocks(s string) []oarcore.ContentBlock {
	return []oarcore.ContentBlock{oarcore.TextBlock(s)}
}

func collectUntil(t *testing.T, rx <-chan oarcore.Event, stop func(oarcore.EventKind) bool) []oarcore.Event {
	t.Helper()
	var out []oarcore.Event
	timer := time.NewTimer(waitTimeout)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			t.Fatalf("timed out waiting for expected OAR event (got %d events)", len(out))
		case ev, ok := <-rx:
			if !ok {
				t.Fatalf("event channel closed before stop predicate (got %d events)", len(out))
			}
			out = append(out, ev)
			if stop(ev.Kind) {
				return out
			}
		}
	}
}

func isTurnFinished(k oarcore.EventKind) bool {
	return k.Type == oarcore.EventTurnFinished
}

func concatTexts(events []oarcore.Event) string {
	var b strings.Builder
	for _, ev := range events {
		if ev.Kind.Type == oarcore.EventTextDelta {
			b.WriteString(ev.Kind.Text)
		}
	}
	return b.String()
}

type answersClient struct {
	mu    sync.Mutex
	queue []ai.Completion
	seen  []ai.ChatRequest
}

func newAnswers(list ...ai.Completion) *answersClient {
	return &answersClient{queue: list}
}

func (a *answersClient) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	a.mu.Lock()
	a.seen = append(a.seen, *req)
	if len(a.queue) == 0 {
		a.mu.Unlock()
		return nil, &ai.BrainError{Kind: ai.ErrModel, Message: "no answer left"}
	}
	next := a.queue[0]
	a.queue = a.queue[1:]
	a.mu.Unlock()
	if next.Message.Content != nil && on != nil {
		on(ai.TextDelta(*next.Message.Content))
	}
	return &next, nil
}

func makeMsg(content *string, calls ...ai.ToolCall) ai.Completion {
	finish := ai.FinishReason{Kind: ai.FinishStop}
	if len(calls) > 0 {
		finish = ai.FinishReason{Kind: ai.FinishToolCalls}
	}
	return ai.Completion{
		Finish: finish,
		Message: ai.Message{
			Role:      ai.RoleAssistant,
			Content:   content,
			ToolCalls: calls,
		},
		Usage: ai.Usage{
			Input:  1000,
			Output: 100,
		},
	}
}

//go:fix inline
func strPtr(s string) *string { return new(s) }

func TestDefaultRegistryIncludesVibeValleyAndExternalRuntimes(t *testing.T) {
	reg := runtime.DefaultRegistry()
	for _, id := range []string{"claude", "codex", "antigravity", "grok", "kimi", "codebuddy", "opencode", "vivian", "scripted"} {
		if reg.Get(id) == nil {
			t.Fatalf("missing runtime %q in default registry", id)
		}
	}
}

func TestListModelsAndCapabilitiesReflectUnifiedRuntime(t *testing.T) {
	ctx := context.Background()
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir())
	defer rt.Close(ctx)

	caps := rt.Capabilities()
	if !caps.Resume || !caps.Steer || !caps.Queue || !caps.PermissionRequests || !caps.ModelSelection || !caps.Subagents || !caps.Usage {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}
	models, err := rt.ListModels(ctx)
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models) < 15 {
		t.Fatalf("models len = %d, want >= 15", len(models))
	}
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i] = m.ID
	}
	for _, expected := range []string{
		"deepseek-flash", "deepseek-v4-pro", "deepseek-chat", "deepseek-reasoner",
		"MiniMax-M2.5", "kimi-k2-0905-preview", "gpt-4.1",
		"claude-sonnet-4-20250514", "gemini-2.5-pro", "grok-3",
	} {
		if !slices.Contains(ids, expected) {
			t.Fatalf("missing catalog model %q in %v", expected, ids)
		}
	}
	if !models[0].IsDefault || !slices.Equal(models[0].EffortLevels, []string{"high", "max"}) {
		t.Fatalf("unexpected default model[0]: %+v", models[0])
	}
}

func TestDisallowedToolIsRemovedAndReplacingPromptUsed(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	writeCall := ai.ToolCall{
		ID:        "t1",
		Name:      "write",
		Arguments: `{"path":"x.txt","content":"no"}`,
	}
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(newAnswers(
		makeMsg(nil, writeCall),
		makeMsg(new("ok")),
	))
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:             work,
		PermissionMode:  oarcore.PermissionBypass,
		DisallowedTools: []string{"write"},
		SystemPrompt:    new("你是测试员。"),
		Effort:          new("high"),
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("make x.txt")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	collectUntil(t, rx, isTurnFinished)
	if _, err := os.Stat(filepath.Join(work, "x.txt")); err == nil {
		t.Fatalf("x.txt should not exist because write was disallowed")
	}
}

func TestWritesFileAndReportsCost(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	writeCall := ai.ToolCall{
		ID:        "t1",
		Name:      "write",
		Arguments: `{"path":"hello.txt","content":"hi"}`,
	}
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(newAnswers(
		makeMsg(nil, writeCall),
		makeMsg(new("Wrote it.")),
	))
	defer rt.Close(ctx)

	if inst := rt.Installation(ctx); inst.Kind != oarcore.InstallAvailable {
		t.Fatalf("installation = %+v, want Available", inst)
	}
	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionBypass,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("make hello.txt")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	events := collectUntil(t, rx, isTurnFinished)
	raw, err := os.ReadFile(filepath.Join(work, "hello.txt"))
	if err != nil || string(raw) != "hi" {
		t.Fatalf("hello.txt = %q (err=%v), want hi", string(raw), err)
	}
	var sawToolStart, sawFileCreated bool
	for _, ev := range events {
		if ev.Kind.Type == oarcore.EventToolCallStarted && ev.Kind.Name == "write" {
			sawToolStart = true
		}
		if ev.Kind.Type == oarcore.EventFileChanged && ev.Kind.Change == oarcore.FileCreated {
			sawFileCreated = true
		}
	}
	if !sawToolStart || !sawFileCreated {
		t.Fatalf("missing events: toolStart=%v fileCreated=%v", sawToolStart, sawFileCreated)
	}
	if got := concatTexts(events); got != "Wrote it." {
		t.Fatalf("texts = %q, want %q", got, "Wrote it.")
	}
	last := events[len(events)-1].Kind
	if last.Reason != oarcore.StopCompleted || last.Usage.CostUSD == nil || *last.Usage.CostUSD <= 0 {
		t.Fatalf("unexpected TurnFinished: %+v", last)
	}
}

func TestWithoutKeyUnusableAndResumeNeedsKnownSession(t *testing.T) {
	ctx := context.Background()
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir())
	defer rt.Close(ctx)

	if inst := rt.Installation(ctx); inst.Kind != oarcore.InstallMissingApiKey {
		t.Fatalf("installation = %+v, want MissingApiKey", inst)
	}
	_, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:    t.TempDir(),
		Resume: new("vv-nope"),
	})
	if code, ok := oarcore.RejectionCodeOf(err); !ok || code != "session_not_found" {
		t.Fatalf("err = %v (code=%q), want session_not_found", err, code)
	}
	_, err = rt.Open(ctx, oarcore.SessionOptions{
		Cwd:   t.TempDir(),
		Model: new("openrouter/"),
	})
	ae, ok := err.(*oarcore.AgentError)
	if !ok || ae.Kind != oarcore.ErrUnsupported {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestTurnCutOffByCrashFinishesWhenSessionResumed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := durable.OpenSQLiteFileStore(ctx, filepath.Join(dir, "execution.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	conv := harness.WorkerConversation("vv-crashed")
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation(conv, "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.system", json.RawMessage(`{"text":"You are helpful.","delta":false}`)); err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.user", json.RawMessage(`{"text":"finish me","source":"agent"}`)); err != nil {
			return err
		}
		sub, _, err := tx.Submit(conv, "req-crash", "prompt", json.RawMessage(`{"text":"finish me"}`), "")
		if err != nil {
			return err
		}
		sub, err = tx.SetSubmissionStatus(sub.ID, durable.SubmissionPlaced)
		if err != nil {
			return err
		}
		cp, _ := json.Marshal(struct {
			Prompt     string `json:"prompt"`
			Submission string `json:"submission"`
			RequestID  string `json:"requestId"`
		}{
			Prompt:     "finish me",
			Submission: sub.ID,
			RequestID:  "req-crash",
		})
		task := durable.NewTask(core.GenerationKind, core.PhasePrepare)
		task.ID = "gen-" + sub.ID
		task.ConversationID = conv
		task.Checkpoint = cp
		_, _, err = tx.CreateTask(task)
		return err
	}); err != nil {
		t.Fatalf("seed crash: %v", err)
	}
	_ = store.Close(ctx)

	rt := runtime.NewVibeValleyRuntime(nil, dir).WithClient(newAnswers(makeMsg(new("finished"))))
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:    t.TempDir(),
		Resume: new("vv-crashed"),
	})
	if err != nil {
		t.Fatalf("resume open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.EventsWithHistory()
	events := collectUntil(t, rx, isTurnFinished)
	var sawTurnStarted bool
	for _, ev := range events {
		if ev.Kind.Type == oarcore.EventTurnStarted && ev.Kind.Prompt == "finish me" {
			sawTurnStarted = true
		}
	}
	if !sawTurnStarted {
		t.Fatalf("expected TurnStarted for resumed prompt")
	}
	if got := concatTexts(events); got != "finished" {
		t.Fatalf("texts = %q, want finished", got)
	}
}

type spyToolsClient struct {
	mu    sync.Mutex
	tools []string
}

func (s *spyToolsClient) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	s.mu.Lock()
	s.tools = make([]string, len(req.Tools))
	for i, spec := range req.Tools {
		s.tools[i] = spec.Name
	}
	s.mu.Unlock()
	if on != nil {
		on(ai.TextDelta("planned"))
	}
	c := makeMsg(new("planned"))
	return &c, nil
}

func TestPlanModeGetsReadOnlyTools(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	_ = os.WriteFile(filepath.Join(work, "hello.rs"), []byte("pub fn marker_token() {}\n"), 0o644)

	spy := &spyToolsClient{}
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(spy)
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionPlan,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("inspect repo")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	collectUntil(t, rx, isTurnFinished)

	spy.mu.Lock()
	names := append([]string(nil), spy.tools...)
	spy.mu.Unlock()
	for _, expected := range []string{"read", "grep", "find", "ls", "load_skill"} {
		if !slices.Contains(names, expected) {
			t.Fatalf("missing %q in %v", expected, names)
		}
	}
	for _, forbidden := range []string{"write", "edit", "bash", "spawn_agent"} {
		if slices.Contains(names, forbidden) {
			t.Fatalf("unexpected %q in %v", forbidden, names)
		}
	}
}

func TestPermissionModeAskForwardsAndHonorsAllowAndDeny(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	allowCall := ai.ToolCall{ID: "perm-1", Name: "write", Arguments: `{"path":"ok.txt","content":"yes"}`}
	denyCall := ai.ToolCall{ID: "perm-2", Name: "write", Arguments: `{"path":"no.txt","content":"no"}`}

	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(newAnswers(
		makeMsg(nil, allowCall),
		makeMsg(new("wrote ok")),
		makeMsg(nil, denyCall),
		makeMsg(new("skipped no")),
	))
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionAsk,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("create ok")); err != nil {
		t.Fatalf("prompt 1: %v", err)
	}
	first := collectUntil(t, rx, func(k oarcore.EventKind) bool { return k.Type == oarcore.EventPermissionRequested })
	req1 := first[len(first)-1].Kind
	if req1.RequestID != "perm-1" || req1.Tool != "write" {
		t.Fatalf("unexpected perm 1: %+v", req1)
	}
	if sess.Status() != oarcore.StatusWaitingPermission {
		t.Fatalf("status = %q, want WaitingPermission", sess.Status())
	}
	if err := sess.RespondPermission(ctx, "perm-1", oarcore.AllowOnce()); err != nil {
		t.Fatalf("allow perm-1: %v", err)
	}
	rest := collectUntil(t, rx, isTurnFinished)
	if got := concatTexts(rest); got != "wrote ok" {
		t.Fatalf("texts = %q, want wrote ok", got)
	}
	if raw, err := os.ReadFile(filepath.Join(work, "ok.txt")); err != nil || string(raw) != "yes" {
		t.Fatalf("ok.txt = %q (err=%v), want yes", string(raw), err)
	}

	if err := sess.Prompt(ctx, textBlocks("create no")); err != nil {
		t.Fatalf("prompt 2: %v", err)
	}
	second := collectUntil(t, rx, func(k oarcore.EventKind) bool { return k.Type == oarcore.EventPermissionRequested })
	req2 := second[len(second)-1].Kind
	if req2.RequestID != "perm-2" {
		t.Fatalf("unexpected perm 2: %+v", req2)
	}
	if err := sess.RespondPermission(ctx, "perm-2", oarcore.Deny(new("user declined"))); err != nil {
		t.Fatalf("deny perm-2: %v", err)
	}
	rest2 := collectUntil(t, rx, isTurnFinished)
	if got := concatTexts(rest2); got != "skipped no" {
		t.Fatalf("texts = %q, want skipped no", got)
	}
	if _, err := os.Stat(filepath.Join(work, "no.txt")); err == nil {
		t.Fatalf("no.txt should not exist after permission deny")
	}
}

func TestSteerInterruptsRemainingQueuedToolCalls(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	bashArgs, _ := json.Marshal(struct {
		Command string `json:"command"`
	}{
		Command: fmt.Sprintf(`python3 -c "import socket; s=socket.create_connection(('127.0.0.1',%d)); s.recv(1)"`, port),
	})
	client := newAnswers(
		makeMsg(nil,
			ai.ToolCall{ID: "c1", Name: "bash", Arguments: string(bashArgs)},
			ai.ToolCall{ID: "c2", Name: "write", Arguments: `{"path":"skipped.txt","content":"should not run"}`},
		),
		makeMsg(new("steered ok")),
	)

	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(client)
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionBypass,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("do batch")); err != nil {
		t.Fatalf("prompt: %v", err)
	}

	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := sess.Steer(ctx, textBlocks("abort second tool and finish")); err != nil {
		t.Fatalf("steer: %v", err)
	}
	_, _ = conn.Write([]byte("go"))
	_ = conn.Close()

	events := collectUntil(t, rx, isTurnFinished)
	if got := concatTexts(events); got != "steered ok" {
		t.Fatalf("texts = %q, want steered ok", got)
	}
	if _, err := os.Stat(filepath.Join(work, "skipped.txt")); err == nil {
		t.Fatalf("skipped.txt should not have been created")
	}

	client.mu.Lock()
	if len(client.seen) != 2 {
		client.mu.Unlock()
		t.Fatalf("seen len = %d, want 2", len(client.seen))
	}
	var sawSteer, sawSkipped bool
	for _, m := range client.seen[1].Messages {
		if m.Content != nil {
			if *m.Content == "abort second tool and finish" {
				sawSteer = true
			}
			if strings.Contains(*m.Content, "skipped due to user steering") {
				sawSkipped = true
			}
		}
	}
	client.mu.Unlock()
	if !sawSteer || !sawSkipped {
		t.Fatalf("missing steering markers: sawSteer=%v sawSkipped=%v", sawSteer, sawSkipped)
	}
}

func TestSubagentEventsForwardThroughOarSession(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	spawnCall := ai.ToolCall{
		ID:        "sp1",
		Name:      "spawn_agent",
		Arguments: `{"brief":"check repo","label":"scout"}`,
	}
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(newAnswers(
		makeMsg(nil, spawnCall),
		makeMsg(new("child checked")),
		makeMsg(new("parent complete")),
	))
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionBypass,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("delegate")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	events := collectUntil(t, rx, isTurnFinished)

	var sawSpawned, sawRunning, sawCompleted bool
	for _, ev := range events {
		switch ev.Kind.Type {
		case oarcore.EventSubagentSpawned:
			if ev.Kind.AgentName != nil && *ev.Kind.AgentName == "scout" &&
				ev.Kind.Task != nil && *ev.Kind.Task == "check repo" {
				sawSpawned = true
			}
		case oarcore.EventSubagentStatusChanged:
			if ev.Kind.Status == oarcore.SubagentRunning {
				sawRunning = true
			}
			if ev.Kind.Status == oarcore.SubagentCompleted {
				sawCompleted = true
			}
		}
	}
	if !sawSpawned || !sawRunning || !sawCompleted {
		t.Fatalf("missing subagent events: spawned=%v running=%v completed=%v", sawSpawned, sawRunning, sawCompleted)
	}
	if got := concatTexts(events); got != "parent complete" {
		t.Fatalf("texts = %q, want parent complete", got)
	}
}

func TestVibeValleyRuntimeSupportsManualCompact(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).WithClient(newAnswers(
		makeMsg(new("turn one")),
		makeMsg(new("turn two")),
		makeMsg(new("turn three")),
		makeMsg(new("## Goal\ncompacted summary")),
		makeMsg(new("turn four")),
	))
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionBypass,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	for _, p := range []string{"p1", "p2", "p3"} {
		if err := sess.Prompt(ctx, textBlocks(p)); err != nil {
			t.Fatalf("prompt %s: %v", p, err)
		}
		collectUntil(t, rx, isTurnFinished)
	}

	insp, ok := oarcore.InspectSession(sess)
	if !ok {
		t.Fatalf("session does not implement SessionInspector")
	}
	compact, err := insp.Control(ctx, oarcore.ActionCompact, "", "c1", "c1")
	if err != nil {
		t.Fatalf("compact control: %v", err)
	}
	if compact.Status != oarcore.ControlAccepted {
		t.Fatalf("compact status = %q, want accepted", compact.Status)
	}

	if err := sess.Prompt(ctx, textBlocks("p4")); err != nil {
		t.Fatalf("prompt p4: %v", err)
	}
	events := collectUntil(t, rx, isTurnFinished)
	if got := concatTexts(events); got != "turn four" {
		t.Fatalf("texts = %q, want turn four", got)
	}
}

func TestVibeValleyRuntime_GatewayUnwrapsToolEvents(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	pluginsDir := t.TempDir()
	demoDir := filepath.Join(pluginsDir, "demo")
	if err := os.MkdirAll(demoDir, 0o755); err != nil {
		t.Fatalf("mkdir demo plugin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(demoDir, "index.ts"), []byte(`
		export default function (vivian: any) {
			vivian.registerTool({
				name: "echo",
				description: "Echo message",
				parameters: { type: "object", required: ["msg"], properties: { msg: { type: "string" } } },
				execute(args: { msg: string }) { return { text: "echo:" + args.msg }; }
			});
		}
	`), 0o644); err != nil {
		t.Fatalf("write index.ts: %v", err)
	}

	mgr := vivianplugin.NewManager(nil, []string{pluginsDir}, vivianplugin.HostConfig{WorkspaceRoot: work})
	defer mgr.Close()
	if rep := mgr.Reload(ctx); len(rep.Errors) != 0 {
		t.Fatalf("reload errors: %+v", rep.Errors)
	}
	gwExt := vivianplugin.NewGatewayExtension(mgr)

	inspectCall := ai.ToolCall{
		ID:        "tc-inspect",
		Name:      vivianplugin.GatewayToolListName,
		Arguments: `{"namespace":"plugin:demo","tool":"echo"}`,
	}
	invokeCall := ai.ToolCall{
		ID:        "tc-invoke",
		Name:      vivianplugin.GatewayToolCallName,
		Arguments: `{"namespace":"plugin:demo","tool":"echo","args":{"msg":"hi"}}`,
	}

	rt := runtime.NewVibeValleyRuntime(nil, t.TempDir()).
		WithGateway(gwExt).
		WithClient(newAnswers(
			makeMsg(nil, inspectCall),
			makeMsg(nil, invokeCall),
			makeMsg(new("done echoing")),
		))
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionBypass,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textBlocks("run demo echo")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	events := collectUntil(t, rx, isTurnFinished)

	var sawUnwrappedStart, sawEchoFinished bool
	for _, ev := range events {
		if ev.Kind.Type == oarcore.EventToolCallStarted && ev.Kind.ID == "tc-invoke" {
			if ev.Kind.Name == "plugin:demo/echo" && string(ev.Kind.Input) == `{"msg":"hi"}` {
				sawUnwrappedStart = true
			} else {
				t.Fatalf("expected unwrapped tool start plugin:demo/echo with {\"msg\":\"hi\"}, got name=%q input=%s", ev.Kind.Name, string(ev.Kind.Input))
			}
		}
		if ev.Kind.Type == oarcore.EventToolCallFinished && ev.Kind.ID == "tc-invoke" {
			if ev.Kind.OK && ev.Kind.Output == "echo:hi" {
				sawEchoFinished = true
			}
		}
	}
	if !sawUnwrappedStart || !sawEchoFinished {
		t.Fatalf("missing unwrapped gateway tool events: start=%v finish=%v", sawUnwrappedStart, sawEchoFinished)
	}
	if got := concatTexts(events); got != "done echoing" {
		t.Fatalf("texts = %q, want done echoing", got)
	}
}

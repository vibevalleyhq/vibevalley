package oar

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

func TestFailureClassificationAndAdvice(t *testing.T) {
	fd := core.ParseFailure("HTTP 429 rate_limit: 5-hour limit reached, resets at 2026-12-15T08:00:00Z, retry after 30s")
	if fd.Class != core.FailureRateLimit {
		t.Fatalf("class = %q, want rate_limit", fd.Class)
	}
	if fd.Status == nil || *fd.Status != 429 {
		t.Fatalf("status = %v, want 429", fd.Status)
	}
	if fd.ResetsAt == nil || *fd.ResetsAt != "2026-12-15T08:00:00Z" {
		t.Fatalf("resetsAt = %v, want ISO timestamp", fd.ResetsAt)
	}
	if fd.RetryAfterMs == nil || *fd.RetryAfterMs != 30_000 {
		t.Fatalf("retryAfterMs = %v, want 30000", fd.RetryAfterMs)
	}
	if fd.RateLimitType == nil || *fd.RateLimitType != "5h_window" {
		t.Fatalf("rateLimitType = %v, want 5h_window", fd.RateLimitType)
	}
	adv := core.AdviceForFailure(fd)
	if adv.Action != core.AdviceWaitUntilReset || !adv.Retryable {
		t.Fatalf("advice = %+v, want wait_until_reset retryable", adv)
	}

	ctxErr := core.ParseFailure("prompt is too long: maximum context length exceeded")
	if ctxErr.Class != core.FailureContextLength || core.AdviceForFailure(ctxErr).Action != core.AdviceCompactOrRecycle {
		t.Fatalf("unexpected context failure advice: %+v", ctxErr)
	}

	authErr := core.ParseFailure("error: 401 invalid_api_key provided")
	if authErr.Class != core.FailureAuth || authErr.Credential == nil || *authErr.Credential != "api_key" {
		t.Fatalf("unexpected auth classification: %+v", authErr)
	}

	// Verify failed session turns automatically populate structured EventKind.Failure.
	ctx := context.Background()
	failScript := NewScript().Turn([]Step{
		StepEmitEvent(core.EventKind{Type: core.EventError, Message: "429 rate limit exceeded, try again in 12s"}),
		StepFinish(core.StopError),
	})
	rt := NewScriptedRuntime("fail-rt", failScript)
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	res, err := core.PromptAndWait(ctx, sess, textContent("trigger"), core.TurnOptions{})
	if err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	if res.Reason != core.StopError || res.Failure == nil || res.Failure.Class != core.FailureRateLimit {
		t.Fatalf("expected structured rate_limit failure on TurnResult, got %+v", res)
	}
}

func TestDeliverAutoFallbackAndInterruptMerge(t *testing.T) {
	ctx := context.Background()

	// 1. Non-steerable runtime falls back to Queue when busy, then drains automatically.
	noSteerCaps := core.Capabilities{
		Queue:          true,
		ModelSelection: true,
		Usage:          true,
	}
	slowEcho := ComputedScript(func(ask *TurnAsk) ([]Step, error) {
		return []Step{
			StepSleepMs(70),
			StepText("echo:" + ask.Prompt),
		}, nil
	})
	rt := NewScriptedRuntime("nosteer", slowEcho).WithCapabilities(noSteerCaps)
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	d1, err := core.Deliver(ctx, sess, textContent("first"), core.DeliverOptions{InputID: "in-1"})
	if err != nil || !d1.Accepted || d1.Landed != core.LandedPrompted {
		t.Fatalf("d1 = %+v, err=%v", d1, err)
	}
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventTurnStarted })

	d2, err := core.Deliver(ctx, sess, textContent("second"), core.DeliverOptions{InputID: "in-2"})
	if err != nil || !d2.Accepted || d2.Landed != core.LandedQueued {
		t.Fatalf("d2 expected LandedQueued fallback, got %+v, err=%v", d2, err)
	}

	// Wait for both turns to finish.
	e1 := untilEvent(t, rx, isTurnFinished)
	e2 := untilEvent(t, rx, isTurnFinished)
	if !strings.Contains(collectTexts(e1), "echo:first") || !strings.Contains(collectTexts(e2), "echo:second") {
		t.Fatalf("unexpected drained texts: %q / %q", collectTexts(e1), collectTexts(e2))
	}

	// 2. DeliverInterrupt withdraws queued items, aborts running turn, merges, and prompts.
	d3, err := core.Deliver(ctx, sess, textContent("long-turn"), core.DeliverOptions{InputID: "in-3"})
	if err != nil || !d3.Accepted {
		t.Fatalf("d3: %+v %v", d3, err)
	}
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventTurnStarted })

	_, err = core.Deliver(ctx, sess, textContent("queued-a"), core.DeliverOptions{InputID: "q-a", When: core.DeliverQueue})
	if err != nil {
		t.Fatalf("queue q-a: %v", err)
	}

	dInt, err := core.Deliver(ctx, sess, textContent("urgent-b"), core.DeliverOptions{
		InputID: "int-1",
		When:    core.DeliverInterrupt,
	})
	if err != nil || !dInt.Accepted || dInt.Landed != core.LandedInterrupted {
		t.Fatalf("DeliverInterrupt = %+v, err=%v", dInt, err)
	}
	if len(dInt.Withdrawn) != 1 || dInt.Withdrawn[0] != "q-a" {
		t.Fatalf("withdrawn = %v, want [q-a]", dInt.Withdrawn)
	}

	// Drain until we see the merged echo turn finish cleanly.
	var combined strings.Builder
	deadline := time.After(3 * time.Second)
	for !strings.Contains(combined.String(), "urgent-b") {
		select {
		case ev := <-rx:
			if ev.Kind.Type == core.EventTextDelta {
				combined.WriteString(ev.Kind.Text)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for merged interrupt turn; got %q", combined.String())
		}
	}
	if !strings.Contains(combined.String(), "queued-a") || !strings.Contains(combined.String(), "urgent-b") {
		t.Fatalf("merged turn text missing queued-a or urgent-b: %q", combined.String())
	}
}

func TestCoalesceEventsAndSessionGraph(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := make(chan core.Event, 16)
	in <- core.Event{Seq: 1, AgentPath: []string{}, AtMs: 10, Kind: core.EventKind{Type: core.EventTextDelta, Text: "Hel"}}
	in <- core.Event{Seq: 2, AgentPath: []string{}, AtMs: 20, Kind: core.EventKind{Type: core.EventTextDelta, Text: "lo "}}
	in <- core.Event{Seq: 3, AgentPath: []string{"sub-1"}, AtMs: 25, Kind: core.EventKind{Type: core.EventTextDelta, Text: "child"}}
	in <- core.Event{Seq: 4, AgentPath: []string{}, AtMs: 30, Kind: core.EventKind{Type: core.EventTextDelta, Text: "world"}}
	close(in)

	var out []core.Event
	for ev := range core.CoalesceEvents(ctx, in, core.CoalesceOptions{}) {
		out = append(out, ev)
	}
	if len(out) != 3 {
		t.Fatalf("coalesced count = %d, want 3: %+v", len(out), out)
	}
	if out[0].Kind.Text != "Hello " || out[0].Seq != 2 || out[1].Kind.Text != "child" || out[2].Kind.Text != "world" {
		t.Fatalf("unexpected coalesced events: %+v", out)
	}

	agentName := "reviewer"
	g := core.GraphOfEvents("root-1", []core.Event{
		{
			Seq:       1,
			AgentPath: []string{"call-1"},
			Kind: core.EventKind{
				Type:           core.EventSubagentSpawned,
				ParentThreadID: "root-1",
				ThreadID:       "child-1",
				AgentName:      &agentName,
			},
		},
	})
	if len(g.Nodes) != 2 || len(g.Edges) != 1 || g.Edges[0].ChildSessionID != "child-1" || g.Edges[0].CallID != "call-1" {
		t.Fatalf("unexpected session graph: %+v", g)
	}

	vOld := "1.4.2"
	rep := core.CheckSuggestedVersion("antigravity", core.Installation{Kind: core.InstallAvailable, Version: &vOld})
	if rep.MeetsSuggestion || !rep.UpgradeSuggested {
		t.Fatalf("expected upgrade suggestion for agy 1.4.2, got %+v", rep)
	}
	vNew := "1.6.0"
	repOK := core.CheckSuggestedVersion("antigravity", core.Installation{Kind: core.InstallAvailable, Version: &vNew})
	if !repOK.MeetsSuggestion || repOK.UpgradeSuggested {
		t.Fatalf("expected agy 1.6.0 to meet suggestion, got %+v", repOK)
	}
}

func TestForkEphemeralServiceTierAndSideQuestion(t *testing.T) {
	dir := t.TempDir()
	forkOpts := core.SessionOptions{
		Cwd:               dir,
		Fork:              &core.SessionFork{SessionID: "orig-123"},
		Ephemeral:         true,
		UserConfiguration: core.UserConfigExclude,
	}
	cArgs := claudeLaunchArgs("ignored-new-id", &forkOpts)
	joined := strings.Join(cArgs, " ")
	for _, want := range []string{"--resume orig-123", "--fork-session", "--no-session-persistence", "--setting-sources project,local"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("ClaudeLaunchArgs missing %q in %q", want, joined)
		}
	}

	prio := "priority"
	cxOpts := core.SessionOptions{
		Cwd:         dir,
		Fork:        &core.SessionFork{SessionID: "thread-abc"},
		Ephemeral:   true,
		ServiceTier: &prio,
	}
	method, params := codexOpenRequest(&cxOpts)
	if method != "thread/fork" {
		t.Fatalf("CodexOpenRequest method = %q, want thread/fork", method)
	}
	if !strings.Contains(string(params), `"threadId":"thread-abc"`) ||
		!strings.Contains(string(params), `"ephemeral":true`) ||
		!strings.Contains(string(params), `"serviceTier":"priority"`) {
		t.Fatalf("unexpected CodexOpenRequest params: %s", string(params))
	}

	// Bogus service tiers fail upfront before binary resolution.
	bogus := "ultra-bogus"
	if _, err := newCodexRuntime().Open(context.Background(), core.SessionOptions{Cwd: dir, ServiceTier: &bogus}); err == nil {
		t.Fatalf("expected unsupported service_tier error on codex")
	}
	if _, err := newClaudeRuntime().Open(context.Background(), core.SessionOptions{Cwd: dir, ServiceTier: &bogus}); err == nil {
		t.Fatalf("expected unsupported service_tier error on claude")
	}
}

func TestCrewReportRoundTripReservationAndParentWakeup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// 1. FormatReport <-> ParseReport round-trip fidelity (including semicolons & multiline body).
	fd := core.ParseFailure("429 rate limit; resets soon")
	origRep := SubagentReport{
		ID:        "codex-1",
		Name:      "color-tuner",
		Runtime:   "codex",
		SessionID: "thr_99",
		Turn:      2,
		Outcome:   TurnOutcome{Kind: OutcomeFailed, Reason: "429 rate limit; resets soon", Failure: &fd},
		Text:      "Line 1\nLine 2 with [brackets]",
	}
	formatted := formatReport(origRep)
	parsed, ok := parseReport(formatted)
	if !ok {
		t.Fatalf("ParseReport failed on %q", formatted)
	}
	if parsed.ID != "codex-1" || parsed.Name != "color-tuner" || parsed.Runtime != "codex" ||
		parsed.Turn != 2 || parsed.SessionID != "thr_99" || parsed.Outcome.Kind != OutcomeFailed ||
		parsed.Body != origRep.Text {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}

	// 2. Multi-runtime Crew concurrency cap, Next reservation, and follow-up turns.
	reg := NewRegistry()
	reg.Register(NewScriptedRuntime("agy-neon", ComputedScript(func(ask *TurnAsk) ([]Step, error) {
		return []Step{StepSleepMs(50), StepText("neon-t" + string(rune('1'+ask.Turn)) + ":" + ask.Prompt)}, nil
	})))
	reg.Register(NewScriptedRuntime("codex-vis", ComputedScript(func(ask *TurnAsk) ([]Step, error) {
		return []Step{StepSleepMs(30), StepText("codex:" + ask.Prompt)}, nil
	})))

	zero := 0
	crew := newCrew(CrewOptions{
		Runtimes:     reg,
		MaxRunning:   2,
		MaxDepth:     1,
		CurrentDepth: &zero,
		Cwd:          dir,
		LogDir:       filepath.Join(dir, "logs"),
	})
	defer crew.Close(ctx)

	s1 := crew.Spawn(ctx, SpawnOptions{Runtime: "agy-neon", Name: "builder", Task: "build hero"})
	s2 := crew.Spawn(ctx, SpawnOptions{Runtime: "codex-vis", Name: "colorist", Task: "tune palette"})
	if s1.Refused != nil || s2.Refused != nil {
		t.Fatalf("unexpected refusal: s1=%+v s2=%+v", s1.Refused, s2.Refused)
	}
	// Third concurrent spawn exceeds MaxRunning=2 and is refused with running_limit.
	s3 := crew.Spawn(ctx, SpawnOptions{Runtime: "codex-vis", Task: "extra"})
	if s3.Refused == nil || s3.Refused.Code != RefusedRunningLimit {
		t.Fatalf("expected running_limit refusal, got %+v", s3.Refused)
	}

	// Reserve builder via Next() concurrently so an unscoped Wait() only consumes colorist!
	var builderRep *SubagentReport
	var wg sync.WaitGroup
	wg.Go(func() {
		r, _ := crew.Next(ctx, "builder")
		builderRep = r
	})
	time.Sleep(10 * time.Millisecond) // ensure reservation is active

	unscoped, err := crew.Wait(ctx, WaitOptions{Timeout: 2 * time.Second})
	if err != nil || len(unscoped) != 1 || unscoped[0].ID != "colorist" {
		t.Fatalf("unscoped Wait should only take colorist, got %+v err=%v", unscoped, err)
	}
	wg.Wait()
	if builderRep == nil || builderRep.Text != "neon-t1:build hero" {
		t.Fatalf("reserved Next(builder) got %+v", builderRep)
	}

	// Follow-up turn on existing builder subagent re-acquires slot and produces turn 2 report.
	sendRes, err := s1.Agent.Send(ctx, "refine spacing", nil, SendFollowup)
	if err != nil || !sendRes.Accepted {
		t.Fatalf("followup Send failed: %+v err=%v", sendRes, err)
	}
	rep2, err := crew.Next(ctx, "builder")
	if err != nil || rep2 == nil || rep2.Turn != 2 || rep2.Text != "neon-t2:refine spacing" {
		t.Fatalf("followup turn 2 report = %+v err=%v", rep2, err)
	}

	// 3. OnReport + DeliverReportToParent automatically wakes an idle parent session!
	parentRT := NewScriptedRuntime("parent-coord", EchoScript())
	parentSess, err := parentRT.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open parent: %v", err)
	}
	defer parentSess.Dispose(ctx)
	parentRx := parentSess.Events()

	unsub := crew.OnReport(func(r SubagentReport) {
		_, _ = deliverReportToParent(ctx, parentSess, r)
	})
	defer unsub()

	s4 := crew.Spawn(ctx, SpawnOptions{Runtime: "codex-vis", Name: "auditor", Task: "check contrast"})
	if s4.Refused != nil {
		t.Fatalf("spawn s4 refused: %+v", s4.Refused)
	}
	parentTurn := untilEvent(t, parentRx, isTurnFinished)
	parentText := collectTexts(parentTurn)
	if !strings.Contains(parentText, "[subagent auditor; runtime codex-vis; turn 1; completed;") ||
		!strings.Contains(parentText, "codex:check contrast") {
		t.Fatalf("parent session did not receive formatted subagent report: %q", parentText)
	}
}

func TestOarMcpServerToolsAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reg := NewRegistry()
	reg.Register(NewScriptedRuntime("fast-rt", ComputedScript(func(ask *TurnAsk) ([]Step, error) {
		if ask.Prompt == "slow" {
			return []Step{StepSleepMs(120), StepText("slow-done")}, nil
		}
		return []Step{StepText("fast:" + ask.Prompt)}, nil
	})))

	zero := 0
	handler := NewMCPHandler(MCPOptions{
		Crew: CrewOptions{
			Runtimes:     reg,
			MaxRunning:   4,
			MaxDepth:     1,
			CurrentDepth: &zero,
			Cwd:          t.TempDir(),
		},
	})

	clientInR, clientInW := io.Pipe()
	serverOutR, serverOutW := io.Pipe()

	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		_ = ServeMCPStdio(ctx, clientInR, serverOutW, handler)
		_ = serverOutW.Close()
	})

	reader := bufio.NewReader(serverOutR)
	callRPC := func(id int, method string, params any) mcp.RpcResponse {
		t.Helper()
		req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
		raw, _ := json.Marshal(req)
		if _, err := clientInW.Write(append(raw, '\n')); err != nil {
			t.Fatalf("write rpc: %v", err)
		}
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read rpc reply: %v", err)
		}
		var resp mcp.RpcResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("unmarshal rpc reply: %v (%s)", err, string(line))
		}
		return resp
	}

	// 1. tools/list returns all 8 tools with outputSchema.
	listResp := callRPC(1, "tools/list", map[string]any{})
	if listResp.Error != nil || !strings.Contains(string(listResp.Result), `"runtimes"`) || !strings.Contains(string(listResp.Result), `"outputSchema"`) {
		t.Fatalf("unexpected tools/list result: %s", string(listResp.Result))
	}

	// 2. `run` executes synchronously and returns structuredContent.
	runResp := callRPC(2, "tools/call", map[string]any{
		"name":      "run",
		"arguments": map[string]any{"runtime": "fast-rt", "task": "hello", "name": "w1"},
	})
	if runResp.Error != nil || !strings.Contains(string(runResp.Result), `"structuredContent"`) || !strings.Contains(string(runResp.Result), `"fast:hello"`) {
		t.Fatalf("unexpected run result: %s", string(runResp.Result))
	}

	// 3. Start a slow `run` (id=3), cancel it via `notifications/cancelled`, and verify its report remains available for `wait`!
	slowReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "run",
			"arguments": map[string]any{"runtime": "fast-rt", "task": "slow", "name": "slow-worker"},
		},
	})
	_, _ = clientInW.Write(append(slowReq, '\n'))
	time.Sleep(25 * time.Millisecond)

	cancelNotif, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/cancelled",
		"params":  map[string]any{"requestId": 3},
	})
	_, _ = clientInW.Write(append(cancelNotif, '\n'))

	// Wait for slow-worker's report via `wait` (id=4): must arrive intact!
	waitResp := callRPC(4, "tools/call", map[string]any{
		"name":      "wait",
		"arguments": map[string]any{"ids": []string{"slow-worker"}, "timeoutMs": 2000},
	})
	if waitResp.Error != nil || !strings.Contains(string(waitResp.Result), `"slow-done"`) {
		t.Fatalf("cancelled run should leave report for wait; got %s", string(waitResp.Result))
	}

	_ = clientInW.Close()
	serverWG.Wait()
}

func TestInventoriesAndBoundedOrient(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	home := t.TempDir()

	// Project skill overrides user skill of the same name; malformed user skill sets Partial=true.
	projSkill := filepath.Join(cwd, ".agents", "skills", "polish-ui")
	userSkillDup := filepath.Join(home, ".claude", "skills", "polish-ui")
	userSkillBad := filepath.Join(home, ".claude", "skills", "broken-skill")
	projCmd := filepath.Join(cwd, ".claude", "commands")

	for _, d := range []string{projSkill, userSkillDup, userSkillBad, projCmd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	_ = os.WriteFile(filepath.Join(projSkill, "SKILL.md"), []byte("---\nname: polish-ui\ndescription: Project visual polish\n---\nBody\n"), 0o644)
	_ = os.WriteFile(filepath.Join(userSkillDup, "SKILL.md"), []byte("---\nname: polish-ui\ndescription: User fallback\n---\n"), 0o644)
	_ = os.WriteFile(filepath.Join(userSkillBad, "SKILL.md"), []byte("---\nname: [unclosed yaml\n"), 0o644)
	_ = os.WriteFile(filepath.Join(projCmd, "ship.md"), []byte("---\ndescription: Ship release\nargument-hint: <tag>\n---\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cwd, ".mcp.json"), []byte(`{"mcpServers":{"vv":{"type":"http","url":"http://127.0.0.1:7531/mcp"}}}`), 0o644)
	_ = os.MkdirAll(filepath.Join(cwd, ".codex"), 0o755)
	_ = os.WriteFile(filepath.Join(cwd, ".codex", "config.toml"), []byte("[mcp_servers.oar]\ncommand = \"oar\"\n"), 0o644)

	invOpts := InventoryOptions{Cwd: cwd, HomeDir: home}

	skills := DiscoverSkills(ctx, "claude", invOpts)
	if skills.Kind != InventoryOK || !skills.Partial || len(skills.Items) != 2 {
		t.Fatalf("unexpected skills result: %+v", skills)
	}
	for _, s := range skills.Items {
		if s.Name == "polish-ui" && (s.Scope != "project" || s.Description != "Project visual polish") {
			t.Fatalf("project skill did not win precedence: %+v", s)
		}
	}

	cmds := DiscoverCommands(ctx, "claude", invOpts)
	if cmds.Kind != InventoryOK || len(cmds.Items) != 1 || cmds.Items[0].Name != "ship" || cmds.Items[0].ArgumentHint != "<tag>" {
		t.Fatalf("unexpected claude commands: %+v", cmds)
	}
	if unsup := DiscoverCommands(ctx, "codex", invOpts); unsup.Kind != InventoryUnsupported {
		t.Fatalf("expected codex independent commands to be InventoryUnsupported, got %+v", unsup)
	}

	claudeMcp := DiscoverMCPServers(ctx, "claude", invOpts)
	if claudeMcp.Kind != InventoryOK || len(claudeMcp.Items) != 1 || claudeMcp.Items[0].Name != "vv" || claudeMcp.Items[0].Transport != "http" {
		t.Fatalf("unexpected claude mcp inventory: %+v", claudeMcp)
	}
	codexMcp := DiscoverMCPServers(ctx, "codex", invOpts)
	if codexMcp.Kind != InventoryOK || len(codexMcp.Items) != 1 || codexMcp.Items[0].Name != "oar" || codexMcp.Items[0].Transport != "stdio" {
		t.Fatalf("unexpected codex mcp inventory: %+v", codexMcp)
	}
}

type crewCaptureRuntime struct {
	*ScriptedRuntime
	refused  []core.RefusableOption
	lastOpts core.SessionOptions
	mu       sync.Mutex
}

func (r *crewCaptureRuntime) RefusedOptions() []core.RefusableOption {
	return r.refused
}

func (r *crewCaptureRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	r.mu.Lock()
	r.lastOpts = opts
	r.mu.Unlock()
	return r.ScriptedRuntime.Open(ctx, opts)
}

func TestCrewSpawnAppendSystemPromptMcpServersAndPermissionMode(t *testing.T) {
	ctx := context.Background()
	var gotPrompt, gotSys string
	var gotMcp int

	makeRT := func(id string, refused []core.RefusableOption) *crewCaptureRuntime {
		return &crewCaptureRuntime{
			ScriptedRuntime: NewScriptedRuntime(id, ComputedScript(func(ask *TurnAsk) ([]Step, error) {
				gotPrompt = ask.Prompt
				if ask.AppendSystemPrompt != nil {
					gotSys = *ask.AppendSystemPrompt
				} else {
					gotSys = ""
				}
				gotMcp = len(ask.McpServers)
				return []Step{StepText("ok:" + id)}, nil
			})),
			refused: refused,
		}
	}

	directRT := makeRT("direct-rt", nil)
	fallbackRT := makeRT("fallback-rt", []core.RefusableOption{core.OptAppendSystemPrompt, core.OptEffort})

	reg := NewRegistry()
	reg.Register(directRT)
	reg.Register(fallbackRT)

	handler := NewMCPHandler(MCPOptions{
		Crew: CrewOptions{
			Runtimes: reg,
			Cwd:      t.TempDir(),
		},
	})
	defer handler.Close(ctx)

	// 1. Direct Spawn passes AppendSystemPrompt, McpServers, and keeps clean task in MembersSnapshot.
	sys := "You are a strict reviewer."
	effort := "high"
	mcpCfg := mcp.NewStreamableHTTPConfig("vv", "http://127.0.0.1:9999/mcp", true)
	res := handler.Crew().Spawn(ctx, SpawnOptions{
		Runtime:            "direct-rt",
		Name:               "Reviewer",
		Task:               "Review diff",
		Effort:             &effort,
		AppendSystemPrompt: &sys,
		McpServers:         []core.McpServer{core.McpServerFromConfig(&mcpCfg)},
	})
	if res.Refused != nil {
		t.Fatalf("unexpected refusal: %+v", res.Refused)
	}
	if _, err := handler.Crew().Next(ctx, res.Agent.ID()); err != nil {
		t.Fatalf("Next direct-rt: %v", err)
	}
	if gotSys != sys || gotPrompt != "Review diff" || gotMcp != 1 {
		t.Fatalf("direct-rt gotSys=%q gotPrompt=%q gotMcp=%d", gotSys, gotPrompt, gotMcp)
	}

	// 2. Runtime refusing OptAppendSystemPrompt & OptEffort inlines system prompt into opening turn
	// while keeping MembersSnapshot().Role uncluttered with the original task.
	res2 := handler.Crew().Spawn(ctx, SpawnOptions{
		Runtime:            "fallback-rt",
		Name:               "Fallback",
		Task:               "Check UI",
		Effort:             &effort,
		AppendSystemPrompt: &sys,
	})
	if res2.Refused != nil {
		t.Fatalf("unexpected fallback refusal: %+v", res2.Refused)
	}
	if _, err := handler.Crew().Next(ctx, res2.Agent.ID()); err != nil {
		t.Fatalf("Next fallback-rt: %v", err)
	}
	if gotSys != "" || !strings.Contains(gotPrompt, sys) || !strings.Contains(gotPrompt, "Check UI") {
		t.Fatalf("fallback-rt inline failed: gotSys=%q gotPrompt=%q", gotSys, gotPrompt)
	}
	if fallbackRT.lastOpts.Effort != nil {
		t.Fatalf("expected refused OptEffort cleared, got %v", fallbackRT.lastOpts.Effort)
	}
	for _, m := range handler.Crew().MembersSnapshot() {
		if m.Name == "Fallback" && m.Role != "Check UI" {
			t.Fatalf("expected clean task in MembersSnapshot.Role, got %q", m.Role)
		}
	}

	// 3. MCP `run` honors permissionMode override and rejects invalid values.
	badRes, rpcErr := handler.CallTool(ctx, nil, "run", json.RawMessage(`{"runtime":"direct-rt","task":"nope","permissionMode":"invalid"}`))
	if rpcErr == nil {
		t.Fatalf("expected invalidParams for bad permissionMode, got %+v", badRes)
	}
	okRes, rpcErr := handler.CallTool(ctx, nil, "run", json.RawMessage(`{"runtime":"direct-rt","task":"plan check","permissionMode":"plan"}`))
	if rpcErr != nil || okRes.IsError {
		t.Fatalf("run with permissionMode=plan failed: err=%v res=%+v", rpcErr, okRes)
	}
	directRT.mu.Lock()
	gotPerm := directRT.lastOpts.PermissionMode
	directRT.mu.Unlock()
	if gotPerm != core.PermissionPlan {
		t.Fatalf("expected PermissionPlan, got %q", gotPerm)
	}
}

func TestClaudeSendUserUniqueUUIDsAndCommandLifecycleGuard(t *testing.T) {
	// 1. Fresh UUIDs per outbound user frame across StartTurn and mid-turn Steer (never reusing SpanID).
	dir := t.TempDir()
	capture := filepath.Join(dir, "stdin.jsonl")
	scriptPath := filepath.Join(dir, "fake-claude.sh")
	script := "#!/bin/sh\nwhile IFS= read -r line; do printf '%s\\n' \"$line\" >> " + capture + "; printf 'ok\\n'; done\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	opts := testOpts(t)
	opts.Cwd = dir
	sc, err := core.OpenSessionCore("claude", "sess-resume-1", &opts, nil)
	if err != nil {
		t.Fatalf("OpenSessionCore: %v", err)
	}
	ackCh := make(chan struct{}, 8)
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:  "claude-uuid-test",
		Binary: scriptPath,
		Cwd:    dir,
	}, func(line string) {
		if strings.TrimSpace(line) == "ok" {
			ackCh <- struct{}{}
		}
	}, func(*int, string) {})
	if err != nil {
		t.Fatalf("SpawnLineChild: %v", err)
	}
	shared := &claudeShared{
		core:      sc,
		proc:      core.NewChildProcess(),
		projector: newClaudeProjector(),
		control:   core.NewPendingRPCCalls[string, claudeControlResult](),
		cwd:       dir,
	}
	shared.proc.Attach(child)
	drv := &claudeDriver{shared: shared}

	if err := drv.StartTurn(context.Background(), textContent("first")); err != nil {
		t.Fatalf("StartTurn 1: %v", err)
	}
	firstCmdUUID := shared.projector.activeCommandUUID
	if firstCmdUUID == "" {
		t.Fatal("expected activeCommandUUID populated on StartTurn")
	}
	if err := drv.Steer(context.Background(), textContent("steer-in")); err != nil {
		t.Fatalf("Steer: %v", err)
	}
	if shared.projector.activeCommandUUID != firstCmdUUID {
		t.Fatalf("expected Steer not to overwrite activeCommandUUID %q, got %q", firstCmdUUID, shared.projector.activeCommandUUID)
	}
	if err := drv.StartTurn(context.Background(), textContent("second")); err != nil {
		t.Fatalf("StartTurn 2: %v", err)
	}
	for range 3 {
		select {
		case <-ackCh:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for fake claude to capture 3 user frames")
		}
	}
	child.Kill(context.Background())

	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured stdin: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 captured user frames, got %d: %s", len(lines), string(raw))
	}
	seen := make(map[string]bool, 3)
	for i, ln := range lines {
		var frame struct {
			UUID string `json:"uuid"`
		}
		if err := json.Unmarshal([]byte(ln), &frame); err != nil {
			t.Fatalf("decode frame %d: %v", i, err)
		}
		if frame.UUID == "" || strings.HasPrefix(frame.UUID, "turn-") || seen[frame.UUID] {
			t.Fatalf("frame %d expected unique non-turn-N UUID, got %q (seen=%v)", i, frame.UUID, seen)
		}
		seen[frame.UUID] = true
	}

	// 2. Orphan terminal command_lifecycle without result emits EventError + EventTurnFinished (StopError).
	proj := newClaudeProjector()
	proj.activeCommandUUID = "cmd-orphan"
	outs := proj.Feed(json.RawMessage(`{"type":"command_lifecycle","command_uuid":"cmd-orphan","state":"completed"}`))
	if len(outs) != 2 || outs[0].Event.Type != core.EventError || outs[1].Event.Type != core.EventTurnFinished || outs[1].Event.Reason != core.StopError {
		t.Fatalf("expected EventError + StopError on orphan command_lifecycle, got %+v", outs)
	}
	if proj.activeCommandUUID != "" {
		t.Fatalf("expected activeCommandUUID cleared, got %q", proj.activeCommandUUID)
	}

	// 3. Normal result followed by command_lifecycle emits only ONE EventTurnFinished.
	proj.activeCommandUUID = "cmd-ok"
	resOuts := proj.Feed(json.RawMessage(`{"type":"result","subtype":"success","is_error":false}`))
	if len(resOuts) != 1 || resOuts[0].Event.Type != core.EventTurnFinished || resOuts[0].Event.Reason != core.StopCompleted {
		t.Fatalf("expected StopCompleted from result, got %+v", resOuts)
	}
	if tailOuts := proj.Feed(json.RawMessage(`{"type":"command_lifecycle","command_uuid":"cmd-ok","state":"completed"}`)); len(tailOuts) != 0 {
		t.Fatalf("expected trailing command_lifecycle ignored after result, got %+v", tailOuts)
	}
}

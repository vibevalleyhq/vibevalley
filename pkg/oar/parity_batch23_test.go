package oar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"vibevalley.dev/vibevalley/pkg/oar/acp"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestClaudeLiveToolInputStreaming(t *testing.T) {
	proj := NewClaudeProjector()

	startOuts := proj.Feed(json.RawMessage(`{
		"type":"stream_event",
		"event":{
			"type":"content_block_start",
			"index":1,
			"content_block":{"type":"tool_use","id":"toolu_1","name":"Bash"}
		}
	}`))
	if len(startOuts) != 1 || startOuts[0].Kind != ClaudeOutEvent || startOuts[0].Event.Type != core.EventToolCallStarted {
		t.Fatalf("expected single EventToolCallStarted from content_block_start, got %+v", startOuts)
	}
	if startOuts[0].Event.ID != "toolu_1" || startOuts[0].Event.Name != "Bash" {
		t.Fatalf("unexpected tool start payload: %+v", startOuts[0].Event)
	}

	deltaOuts := proj.Feed(json.RawMessage(`{
		"type":"stream_event",
		"event":{
			"type":"content_block_delta",
			"index":1,
			"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"ls\"}"}
		}
	}`))
	if len(deltaOuts) != 1 || deltaOuts[0].Event.Type != core.EventToolCallInputDelta || deltaOuts[0].Event.ID != "toolu_1" {
		t.Fatalf("expected EventToolCallInputDelta for toolu_1, got %+v", deltaOuts)
	}

	msgOuts := proj.Feed(json.RawMessage(`{
		"type":"assistant",
		"message":{
			"id":"msg_1",
			"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]
		}
	}`))
	for _, out := range msgOuts {
		if out.Kind == ClaudeOutEvent && out.Event.Type == core.EventToolCallStarted {
			t.Fatalf("expected no duplicate EventToolCallStarted on assistant message, got %+v", msgOuts)
		}
	}
	hasInput := slices.ContainsFunc(msgOuts, func(o ClaudeOut) bool {
		return o.Kind == ClaudeOutEvent && o.Event.Type == core.EventToolCallInput && o.Event.ID == "toolu_1"
	})
	if !hasInput {
		t.Fatalf("expected EventToolCallInput on complete assistant tool_use, got %+v", msgOuts)
	}
}

func TestClaudeContextBreakdownAndQwenContextUsage(t *testing.T) {
	bd, err := ParseClaudeContextBreakdown(json.RawMessage(`{
		"totalTokens": 42000,
		"maxTokens": 200000,
		"categories": [
			{"name":"System prompt","tokens":12000,"kind":"used"},
			{"name":"Memory files","tokens":900,"kind":"used"},
			{"name":"Skills","tokens":450,"kind":"used"},
			{"name":"MCP tools","tokens":600,"kind":"used"},
			{"name":"Autocompact buffer","tokens":20000,"kind":"buffer"},
			{"name":"Free space","tokens":158000,"kind":"free"}
		],
		"memoryFiles": [{"path":"CLAUDE.md","tokens":900}],
		"skills": {"skillFrontmatter":[{"name":"vv-arch","tokens":450}]},
		"mcpTools": [{"name":"mcp__oar__spawn","tokens":600,"isLoaded":true}]
	}`))
	if err != nil {
		t.Fatalf("ParseClaudeContextBreakdown: %v", err)
	}
	if bd.Tokens != 42000 || bd.ContextWindow != 200000 || len(bd.Categories) != 6 {
		t.Fatalf("unexpected breakdown: %+v", bd)
	}
	if len(bd.Categories[1].Items) != 1 || bd.Categories[1].Items[0].Name != "CLAUDE.md" {
		t.Fatalf("expected itemized memoryFiles on Memory files category, got %+v", bd.Categories[1])
	}
	if bd.Categories[4].Kind != ContextCategoryReserved {
		t.Fatalf("expected buffer -> ContextCategoryReserved, got %+v", bd.Categories[4])
	}

	used, win, ok := ParseQwenContextUsage(json.RawMessage(`{"totalTokens":15000,"contextWindowSize":131072,"isEstimated":false}`))
	if !ok || used != 15000 || win != 131072 {
		t.Fatalf("ParseQwenContextUsage = (%d, %d, %v)", used, win, ok)
	}
	estUsed, estWin, estOK := ParseQwenContextUsage(json.RawMessage(`{"totalTokens":15000,"contextWindowSize":131072,"isEstimated":true}`))
	if !estOK || estUsed != 0 || estWin != 131072 {
		t.Fatalf("ParseQwenContextUsage estimated = (%d, %d, %v)", estUsed, estWin, estOK)
	}

	ctx := context.Background()
	rt := NewScriptedRuntime("ctx-rt", NewScript().Turn([]Step{StepText("hi")}))
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	cs := sess.(*core.CoreSession)
	cs.Core().UpdateContextWindow(50_000, 200_000)
	cu := core.ReadContextWindow(sess)
	if cu == nil || cu.Tokens != 50_000 || cu.ContextWindow != 200_000 || cu.Percent != 25.0 {
		t.Fatalf("expected updated ReadContextWindow 50000/200000 (25%%), got %+v", cu)
	}
}

func TestRetainedBytesPayloadElision(t *testing.T) {
	ctx := context.Background()
	bigPayload := strings.Repeat("X", 2048)
	script := NewScript().
		Turn([]Step{
			StepEmitEvent(core.EventKind{
				Type:  core.EventToolCallStarted,
				ID:    "c1",
				Name:  "Read",
				Input: json.RawMessage(fmt.Sprintf(`{"blob":%q}`, bigPayload)),
			}),
			StepEmitEvent(core.EventKind{
				Type:   core.EventToolCallFinished,
				ID:     "c1",
				OK:     true,
				Output: bigPayload,
			}),
			StepText("done-1"),
		}).
		Turn([]Step{
			StepEmitEvent(core.EventKind{
				Type:  core.EventToolCallStarted,
				ID:    "c2",
				Name:  "Read",
				Input: json.RawMessage(fmt.Sprintf(`{"blob":%q}`, bigPayload)),
			}),
			StepEmitEvent(core.EventKind{
				Type:   core.EventToolCallFinished,
				ID:     "c2",
				OK:     true,
				Output: bigPayload,
			}),
			StepText("done-2"),
		})

	rt := NewScriptedRuntime("retain-rt", script)
	opts := testOpts(t)
	opts.RetainedBytes = 3000 // Enough for ~1 turn's tool payload, forcing Turn 1 elision when Turn 2 arrives.
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	liveCh := sess.Events()
	if _, err := core.PromptAndWait(ctx, sess, textContent("t1"), core.TurnOptions{}); err != nil {
		t.Fatalf("t1: %v", err)
	}
	if _, err := core.PromptAndWait(ctx, sess, textContent("t2"), core.TurnOptions{}); err != nil {
		t.Fatalf("t2: %v", err)
	}

	// Live subscriber received full un-elided c1 output.
	sawLiveFullC1 := false
drainLive:
	for {
		select {
		case ev, ok := <-liveCh:
			if !ok {
				break drainLive
			}
			if ev.Kind.Type == core.EventToolCallFinished && ev.Kind.ID == "c1" && ev.Kind.Output == bigPayload && !ev.Elided {
				sawLiveFullC1 = true
			}
		default:
			break drainLive
		}
	}
	if !sawLiveFullC1 {
		t.Fatalf("expected live subscriber to receive full un-elided c1 output")
	}

	// Retained records/history must have elided older c1 tool payload.
	insp, ok := core.InspectSession(sess)
	if !ok {
		t.Fatalf("expected SessionInspector")
	}
	sawElidedRecord := slices.ContainsFunc(insp.Records(), func(r core.VoyageRecord) bool {
		return r.Elided
	})
	if !sawElidedRecord {
		t.Fatalf("expected older VoyageRecord to be marked Elided under RetainedBytes=3000")
	}

	histCh := sess.EventsWithHistory()
	sawElidedC1 := false
drainHist:
	for {
		select {
		case ev, ok := <-histCh:
			if !ok {
				break drainHist
			}
			if ev.Kind.Type == core.EventToolCallFinished && ev.Kind.ID == "c1" && ev.Elided && ev.Kind.Output == "" {
				sawElidedC1 = true
			}
		default:
			break drainHist
		}
	}
	if !sawElidedC1 {
		t.Fatalf("expected retained EventHub history to elide c1 output")
	}
}

type childSpawningDriver struct {
	core.BaseDriver
	core      *core.SessionCore
	agentCmd  *exec.Cmd
	pidFile   string
	abortedCh chan struct{}
	mu        sync.Mutex
	turnCount int
}

func (d *childSpawningDriver) ProcessGroupID() *uint32 {
	if d.agentCmd == nil || d.agentCmd.Process == nil {
		return nil
	}
	pid := uint32(d.agentCmd.Process.Pid)
	return &pid
}

func (d *childSpawningDriver) CheckContent([]core.ContentBlock) error { return nil }
func (d *childSpawningDriver) Steer(context.Context, []core.ContentBlock) error {
	return core.UnsupportedError("steer", "not supported")
}
func (d *childSpawningDriver) RespondPermission(context.Context, string, core.PermissionDecision) error {
	return nil
}

func (d *childSpawningDriver) StartTurn(_ context.Context, _ []core.ContentBlock) error {
	d.mu.Lock()
	d.turnCount++
	turn := d.turnCount
	d.mu.Unlock()

	if turn == 1 {
		return nil
	}
	d.core.Spawn(func() {
		d.core.EmitRoot(core.EventKind{Type: core.EventTextDelta, Text: "turn-2-ok"})
		d.core.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopCompleted})
	})
	return nil
}

func (d *childSpawningDriver) Abort(context.Context) error {
	d.core.Spawn(func() {
		d.core.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopAborted})
		select {
		case d.abortedCh <- struct{}{}:
		default:
		}
	})
	return nil
}

func (d *childSpawningDriver) Dispose(context.Context) {
	if d.agentCmd != nil && d.agentCmd.Process != nil {
		_ = d.agentCmd.Process.Kill()
		_ = d.agentCmd.Wait()
	}
}

func TestEndTurnProcessesOnAbort(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pidFile := filepath.Join(tmp, "child.pid")

	rIn, wIn, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer func() { _ = rIn.Close() }()
	defer func() { _ = wIn.Close() }()

	// Persistent agent shell reading commands from pipe stdin.
	agentCmd := exec.Command("sh")
	agentCmd.Dir = tmp
	agentCmd.Stdin = rIn
	if err := agentCmd.Start(); err != nil {
		t.Fatalf("start agent sh: %v", err)
	}
	defer func() {
		_ = agentCmd.Process.Kill()
		_ = agentCmd.Wait()
	}()

	opts := core.SessionOptions{
		Cwd:                     tmp,
		EndTurnProcessesOnAbort: true,
	}
	sc, err := core.OpenSessionCore("claude", "abort-proc-sess", &opts, nil)
	if err != nil {
		t.Fatalf("OpenSessionCore: %v", err)
	}
	drv := &childSpawningDriver{
		core:      sc,
		agentCmd:  agentCmd, // Note: stdin is rIn; write commands to wIn below.
		pidFile:   pidFile,
		abortedCh: make(chan struct{}, 1),
	}
	cs := core.NewCoreSession(sc, drv, core.Capabilities{Queue: true})
	cs.ApplySessionOptions(&opts)
	defer cs.Dispose(ctx)

	rx := cs.Events()
	if _, err := core.Deliver(ctx, cs, textContent("start-turn-1"), core.DeliverOptions{InputID: "t1"}); err != nil {
		t.Fatalf("deliver t1: %v", err)
	}
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventTurnStarted })

	// Spawn a background child under agentCmd's process tree after pre-turn baseline was captured!
	// A shell blocked reading stdin may leave a terminated child as a zombie.
	// Reap it explicitly before returning to the command loop.
	if _, err := wIn.WriteString("sleep 30 &\nchild=$!\necho $child > child.pid\nwait $child\n"); err != nil {
		t.Fatal(err)
	}

	var childPID int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if raw, rErr := os.ReadFile(pidFile); rErr == nil {
			if p, pErr := strconv.Atoi(strings.TrimSpace(string(raw))); pErr == nil && p > 0 {
				childPID = p
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if childPID <= 0 {
		t.Fatalf("timed out waiting for spawned child PID file")
	}
	if err := syscall.Kill(childPID, 0); err != nil {
		t.Fatalf("expected child PID %d to be alive before abort: %v", childPID, err)
	}

	if err := cs.Abort(ctx); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)

	// Wait up to 3s for TurnProcessGuard to reap childPID while leaving agentCmd alive.
	killed := false
	waitDead := time.Now().Add(3 * time.Second)
	for time.Now().Before(waitDead) {
		if err := syscall.Kill(childPID, 0); err != nil {
			killed = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !killed {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("expected EndTurnProcessesOnAbort to terminate turn child PID %d", childPID)
	}
	if err := syscall.Kill(agentCmd.Process.Pid, 0); err != nil {
		t.Fatalf("expected root agent PID %d to remain alive after abort: %v", agentCmd.Process.Pid, err)
	}

	// Session must remain usable for Turn 2!
	res2, err := core.PromptAndWait(ctx, cs, textContent("turn-2"), core.TurnOptions{})
	if err != nil || res2.Reason != core.StopCompleted || !strings.Contains(res2.Text, "turn-2-ok") {
		t.Fatalf("expected Turn 2 to succeed after abort, got res=%+v err=%v", res2, err)
	}
}

func TestDiscoverToolsStdioMcpAndPiRpc(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// 1. Mock stdio MCP server script configured in .mcp.json -> ViewMcpOnly.
	mcpScript := filepath.Join(tmp, "mock-mcp.sh")
	scriptBody := `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"initialize"'*)
      echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"mock","version":"1.0"}}}'
      ;;
    *'"tools/list"'*)
      echo '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"search_docs","description":"Search docs","inputSchema":{"type":"object"}}]}}'
      exit 0
      ;;
  esac
done
`
	if err := os.WriteFile(mcpScript, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("write mock-mcp.sh: %v", err)
	}
	mcpJSON := fmt.Sprintf(`{"mcpServers":{"docs":{"command":%q}}}`, mcpScript)
	if err := os.WriteFile(filepath.Join(tmp, ".mcp.json"), []byte(mcpJSON), 0o644); err != nil {
		t.Fatalf("write .mcp.json: %v", err)
	}

	inv := DiscoverTools(ctx, "claude", InventoryOptions{
		Cwd:     tmp,
		HomeDir: tmp,
	})
	if inv.View != ViewMcpOnly || len(inv.Items) != 1 || inv.Items[0].Name != "search_docs" || inv.Items[0].McpServerID != "docs" {
		t.Fatalf("unexpected MCP tool discovery: %+v", inv)
	}

	// 2. Mock pi --mode rpc binary answering get_tools -> ViewRegistered.
	mockPi := filepath.Join(tmp, "mock-pi.sh")
	piBody := `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"get_tools"'*)
      echo '{"type":"response","id":"gt","command":"get_tools","success":true,"data":{"tools":[{"name":"bash","description":"Run shell","parameters":{"type":"object"}}]}}'
      exit 0
      ;;
  esac
done
`
	if err := os.WriteFile(mockPi, []byte(piBody), 0o755); err != nil {
		t.Fatalf("write mock-pi.sh: %v", err)
	}
	piInv := DiscoverTools(ctx, "pi", InventoryOptions{
		Cwd:     tmp,
		HomeDir: tmp,
		Binary:  mockPi,
	})
	if piInv.View != ViewRegistered || len(piInv.Items) != 1 || piInv.Items[0].Name != "bash" {
		t.Fatalf("unexpected Pi registered tool discovery: %+v", piInv)
	}
}

func TestPerAgentSessionUsageAndChildren(t *testing.T) {
	records := []core.VoyageRecord{
		{
			Seq:       1,
			SessionID: "parent-1",
			Kind:      core.VoyageFrame,
			AgentPath: []string{},
			Events: []json.RawMessage{
				json.RawMessage(`{"kind":"usage","usage":{"tokens":{"inputTokens":100,"outputTokens":50}}}`),
			},
		},
		{
			Seq:       2,
			SessionID: "parent-1",
			Kind:      core.VoyageFrame,
			AgentPath: []string{"call-sub-1"},
			Events: []json.RawMessage{
				json.RawMessage(`{"kind":"usage","usage":{"tokens":{"inputTokens":40,"outputTokens":20}}}`),
			},
		},
		{
			Seq:       3,
			SessionID: "parent-1",
			Kind:      core.VoyageFrame,
			AgentPath: []string{},
			Events: []json.RawMessage{
				// Whole-session reported total exceeds attributed (100+40=140 < 200 -> unattributed 60 in / 20 out).
				json.RawMessage(`{"kind":"usage","usage":{"total":{"inputTokens":200,"outputTokens":90}}}`),
			},
		},
		{
			Seq:       4,
			SessionID: "child-1",
			Kind:      core.VoyageFrame,
			AgentPath: []string{},
			Events: []json.RawMessage{
				json.RawMessage(`{"kind":"usage","usage":{"tokens":{"inputTokens":30,"outputTokens":10}}}`),
			},
		},
	}

	graph := &core.SessionGraph{
		RootID: "parent-1",
		Edges: []core.SessionEdge{
			{ParentSessionID: "parent-1", ChildSessionID: "child-1"},
		},
	}

	su := core.UsageOfRecords(records, "parent-1", graph)
	if su.Total == nil || su.Total.InputTokens != 200 || su.Total.OutputTokens != 90 {
		t.Fatalf("Total = %+v, want 200/90", su.Total)
	}
	if len(su.ByAgent) != 2 {
		t.Fatalf("ByAgent len = %d, want 2: %+v", len(su.ByAgent), su.ByAgent)
	}
	if su.Unattributed == nil || su.Unattributed.InputTokens != 60 || su.Unattributed.OutputTokens != 20 {
		t.Fatalf("Unattributed = %+v, want 60/20", su.Unattributed)
	}
	if su.WithChildren == nil || su.WithChildren.InputTokens != 230 || su.WithChildren.OutputTokens != 100 {
		t.Fatalf("WithChildren = %+v, want 230/100", su.WithChildren)
	}
}

func TestModelConfirmationErrorAndPiInputHandled(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	mockPi := filepath.Join(tmp, "mock-pi-session.sh")
	body := `#!/bin/sh
while IFS= read -r line; do
  id=$(printf '%s\n' "$line" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
  case "$line" in
    *'"get_state"'*)
      printf '{"type":"response","id":"%s","command":"get_state","success":true,"data":{"sessionId":"pi-sess-1","model":{"provider":"anthropic","id":"claude-sonnet-4-5"}}}\n' "$id"
      ;;
    *'"get_available_models"'*)
      printf '{"type":"response","id":"%s","command":"get_available_models","success":true,"data":{"models":[{"provider":"anthropic","id":"claude-sonnet-4-5"}]}}\n' "$id"
      ;;
    *'"get_commands"'*)
      printf '{"type":"response","id":"%s","command":"get_commands","success":true,"data":{"commands":[]}}\n' "$id"
      ;;
    *'"set_model"'*)
      printf '{"type":"response","id":"%s","command":"set_model","success":true,"data":{"provider":"anthropic","id":"wrong-model"}}\n' "$id"
      ;;
    *'"prompt"'*)
      printf '{"type":"response","id":"%s","command":"prompt","success":true,"data":{"disposition":"handled"}}\n' "$id"
      ;;
  esac
done
`
	if err := os.WriteFile(mockPi, []byte(body), 0o755); err != nil {
		t.Fatalf("write mock pi: %v", err)
	}

	piRt := NewPiRuntime()
	badModel := "anthropic/claude-opus-4-6"
	_, err := piRt.Open(ctx, core.SessionOptions{
		Cwd:     tmp,
		BinPath: mockPi,
		Model:   &badModel,
	})
	mcErr, ok := core.IsModelConfirmationError(err)
	if !ok || mcErr.Requested != badModel {
		t.Fatalf("expected ModelConfirmationError for mismatched Pi model, got err=%v", err)
	}

	// Without mismatched model: prompt with disposition=="handled" emits EventInputHandled and finishes turn cleanly!
	sess, err := piRt.Open(ctx, core.SessionOptions{
		Cwd:     tmp,
		BinPath: mockPi,
	})
	if err != nil {
		t.Fatalf("open pi session: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	res, err := core.PromptAndWait(ctx, sess, textContent("/clear"), core.TurnOptions{})
	if err != nil || res.Reason != core.StopCompleted {
		t.Fatalf("PromptAndWait handled command: res=%+v err=%v", res, err)
	}
	sawHandled := false
drainPi:
	for {
		select {
		case ev, ok := <-rx:
			if !ok {
				break drainPi
			}
			if ev.Kind.Type == core.EventInputHandled {
				sawHandled = true
			}
		default:
			break drainPi
		}
	}
	if !sawHandled {
		t.Fatalf("expected EventInputHandled when Pi responds with disposition=handled")
	}
}

func TestOpencodeV2ReleaseAndCapabilities(t *testing.T) {
	r1, ok := acp.ParseOpencodeRelease("1.18.30")
	if !ok || r1.Major != 1 || acp.HasOpencodeBackgroundChildUpdates(r1) {
		t.Fatalf("unexpected 1.18.30 parse: %+v ok=%v", r1, ok)
	}
	r2Beta, ok := acp.ParseOpencodeRelease("opencode v2.3.0-beta.1")
	if !ok || !r2Beta.Prerelease || acp.HasOpencodeBackgroundChildUpdates(r2Beta) {
		t.Fatalf("expected 2.3.0-beta.1 to NOT satisfy >=2.3.0 floor: %+v", r2Beta)
	}
	r23, ok := acp.ParseOpencodeRelease("2.3.0")
	if !ok || !acp.HasOpencodeBackgroundChildUpdates(r23) {
		t.Fatalf("expected 2.3.0 to enable background child updates: %+v", r23)
	}
	if !acp.OpencodeSteeringAdvertised(json.RawMessage(`{"protocolVersion":1,"_meta":{"steering":{"supported":true}}}`)) {
		t.Fatalf("expected OpencodeSteeringAdvertised=true")
	}
	if acp.OpencodeSteeringAdvertised(json.RawMessage(`{"protocolVersion":1}`)) {
		t.Fatalf("expected OpencodeSteeringAdvertised=false when absent")
	}

	// OpenCode < 2.3.0 must be rejected directly (latest-version-only policy).
	tmp := t.TempDir()
	oldOC := filepath.Join(tmp, "opencode-old.sh")
	if err := os.WriteFile(oldOC, []byte("#!/bin/sh\necho '1.18.30'\n"), 0o755); err != nil {
		t.Fatalf("write old opencode: %v", err)
	}
	ocRt := acp.NewAcpRuntime(acp.NewAcpAgentSpec("opencode", "OpenCode (ACP)", "opencode", "acp"))
	if _, err := ocRt.Open(context.Background(), core.SessionOptions{Cwd: tmp, BinPath: oldOC}); err == nil {
		t.Fatalf("expected OpenCode < 2.3.0 to be rejected")
	}
}

func TestMiniMaxCodeVersionModelsAndAccountUsage(t *testing.T) {
	if v, ok := ReadMiniMaxCodeVersion("0.8.8\n"); !ok || v != "0.8.8" {
		t.Fatalf("ReadMiniMaxCodeVersion = (%q, %v)", v, ok)
	}
	if _, ok := ReadMiniMaxCodeVersion("MiniMax Code 0.8.8"); ok {
		t.Fatalf("expected non-bare version string to fail strict mcode semver check")
	}

	reg := DefaultRuntimes()
	if reg.Get("minimax-code") == nil {
		t.Fatalf("expected minimax-code in DefaultRuntimes()")
	}
	for _, excluded := range []string{"devin", "factory", "bottega", "muse"} {
		if reg.Get(excluded) != nil || reg.Get("acp:"+excluded) != nil {
			t.Fatalf("expected %s to be excluded from DefaultRuntimes()", excluded)
		}
	}

	usage, err := ProjectMiniMaxCodeUsage(json.RawMessage(`{
		"base_resp":{"status_code":0},
		"model_remains":[
			{
				"model_name":"general",
				"current_interval_used_percent":"27.5%",
				"remains_time":3600000,
				"current_weekly_used_percent":20,
				"weekly_remains_time":86400000
			}
		]
	}`))
	if err != nil || usage.Kind != core.AccountUsageAvailable || len(usage.Windows) != 2 {
		t.Fatalf("unexpected MiniMax usage projection: %+v err=%v", usage, err)
	}
	// 72.5% remaining -> 0.275 used ratio; 80% remaining -> 0.20 used ratio.
	if usage.Windows[0].UsedRatio != 0.275 || usage.Windows[1].UsedRatio != 0.2 {
		t.Fatalf("unexpected used ratios: %+v", usage.Windows)
	}

	reauth, err := ProjectMiniMaxCodeUsage(json.RawMessage(`{"base_resp":{"status_code":1004}}`))
	if err != nil || reauth.Kind != core.AccountUsageReauthRequired {
		t.Fatalf("expected 1004 -> reauth_required, got %+v err=%v", reauth, err)
	}
}

func TestKimiKapEndToEndAndVersionFloor(t *testing.T) {
	if IsKimiKapCandidate("2.7.2") || !IsKimiKapCandidate("2.7.2-botiverse.1") || !IsKimiKapCandidate("kimi, version 2.7.3") {
		t.Fatalf("IsKimiKapCandidate boundary check failed")
	}

	var (
		wsMu     sync.Mutex
		wsConns  []*websocket.Conn
		steered  bool
		shutdown bool
	)

	writeWS := func(c *websocket.Conn, v any) {
		b, _ := json.Marshal(v)
		_ = c.Write(context.Background(), websocket.MessageText, b)
	}
	broadcastWS := func(v any) {
		wsMu.Lock()
		conns := append([]*websocket.Conn(nil), wsConns...)
		wsMu.Unlock()
		for _, c := range conns {
			writeWS(c, v)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/meta", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"data":{"capabilities":{"websocket":true,"tasks":true,"session_ephemeral_mcp":true,"session_append_system_prompt":true,"steer_parent_correlation":true}}}`)
	})
	mux.HandleFunc("/api/v1/auth", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"data":{"authenticated":true,"status":"authenticated"}}`)
	})
	mux.HandleFunc("/api/v1/sessions", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"data":{"id":"kap-sess-42"}}`)
	})
	mux.HandleFunc("/api/v1/sessions/kap-sess-42", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		_, _ = io.WriteString(w, `{"code":0,"data":{"id":"kap-sess-42","cwd":""}}`)
	})
	mux.HandleFunc("/api/v1/sessions/kap-sess-42/prompts", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
		go func() {
			time.Sleep(15 * time.Millisecond)
			broadcastWS(map[string]any{"type": "turn.started", "agent_id": "main", "turn": map[string]any{"turn_id": "t1"}})
			broadcastWS(map[string]any{"type": "item.started", "agent_id": "main", "turn_id": "t1", "item": map[string]any{"item_id": "i1", "type": "assistant_message", "text": ""}})
			broadcastWS(map[string]any{"type": "item.delta", "agent_id": "main", "turn_id": "t1", "item_id": "i1", "field": "text", "delta": "kap-hello"})
			broadcastWS(map[string]any{"type": "task", "agent_id": "main", "task_id": "tsk-1", "child_agent_id": "sub-1", "parent_tool_call_id": "tc-sub", "status": "running", "description": "helper"})
			broadcastWS(map[string]any{"type": "turn.ended", "agent_id": "main", "turn": map[string]any{"turn_id": "t1", "outcome": "completed", "usage": map[string]any{"input_tokens": 12, "output_tokens": 6}}})
		}()
	})
	mux.HandleFunc("/api/v1/sessions/kap-sess-42/steer", func(w http.ResponseWriter, _ *http.Request) {
		wsMu.Lock()
		steered = true
		wsMu.Unlock()
		_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
	})
	mux.HandleFunc("/api/v1/shutdown", func(w http.ResponseWriter, _ *http.Request) {
		wsMu.Lock()
		shutdown = true
		wsMu.Unlock()
		_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
	})
	mux.HandleFunc("/api/v1/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			Subprotocols: []string{"kimi-code.bearer.secret-tok"},
		})
		if err != nil {
			return
		}
		wsMu.Lock()
		wsConns = append(wsConns, c)
		wsMu.Unlock()
		for {
			_, raw, rErr := c.Read(r.Context())
			if rErr != nil {
				return
			}
			var msg struct {
				Type      string   `json:"type"`
				RequestID string   `json:"request_id"`
				AgentIDs  []string `json:"agent_ids"`
			}
			if json.Unmarshal(raw, &msg) == nil && msg.Type == "subscribe" {
				writeWS(c, map[string]any{"type": "response", "request_id": msg.RequestID, "code": 0})
				if slices.Contains(msg.AgentIDs, "main") {
					writeWS(c, map[string]any{"type": "agent", "agent_id": "main", "model": "kimi-k2.5"})
					writeWS(c, map[string]any{"type": "turns", "agent_id": "main", "turns": []any{}})
				}
			}
		}
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"

	tmp := t.TempDir()
	mockKimi := filepath.Join(tmp, "mock-kimi.sh")
	bootJSON, _ := json.Marshal(KapBootInfo{
		Origin:          srv.URL,
		WSURL:           wsURL,
		Token:           "secret-tok",
		ProtocolVersion: "1.0",
	})
	kimiScript := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "kimi, version 2.7.3"
  exit 0
fi
if [ "$1" = "web" ]; then
  echo '%s'
  sleep 30
  exit 0
fi
exit 1
`, string(bootJSON))
	if err := os.WriteFile(mockKimi, []byte(kimiScript), 0o755); err != nil {
		t.Fatalf("write mock-kimi.sh: %v", err)
	}

	ctx := context.Background()
	kimiRt := NewKimiRuntime()
	sess, err := kimiRt.Open(ctx, core.SessionOptions{
		Cwd:     tmp,
		BinPath: mockKimi,
	})
	if err != nil {
		t.Fatalf("KimiRuntime.Open KAP: %v", err)
	}
	if sess.ID() != "kap-sess-42" {
		t.Fatalf("sess.ID() = %q, want kap-sess-42", sess.ID())
	}

	res, err := core.PromptAndWait(ctx, sess, textContent("hello kap"), core.TurnOptions{})
	if err != nil || res.Reason != core.StopCompleted || !strings.Contains(res.Text, "kap-hello") {
		t.Fatalf("KAP PromptAndWait = %+v err=%v", res, err)
	}
	sess.Dispose(ctx)

	resumeID := "kap-sess-42"
	resumed, err := kimiRt.Open(ctx, core.SessionOptions{
		Cwd:     tmp,
		BinPath: mockKimi,
		Resume:  &resumeID,
	})
	if err != nil {
		t.Fatalf("KimiRuntime.Open KAP resume: %v", err)
	}
	if resumed.ID() != "kap-sess-42" {
		t.Fatalf("resumed.ID() = %q, want kap-sess-42", resumed.ID())
	}
	resumed.Dispose(ctx)

	wsMu.Lock()
	sawShutdown := shutdown
	_ = steered
	wsMu.Unlock()
	if !sawShutdown {
		t.Fatalf("expected KAP Dispose to POST /api/v1/shutdown")
	}

	// Kimi < 2.7.3 must be rejected cleanly without legacy ACP fallback.
	oldKimi := filepath.Join(tmp, "old-kimi.sh")
	if err := os.WriteFile(oldKimi, []byte("#!/bin/sh\necho 'kimi, version 2.6.0'\n"), 0o755); err != nil {
		t.Fatalf("write old-kimi.sh: %v", err)
	}
	if _, err := kimiRt.Open(ctx, core.SessionOptions{Cwd: tmp, BinPath: oldKimi}); err == nil {
		t.Fatalf("expected Kimi < 2.7.3 to be rejected without ACP fallback")
	}
}

func TestMachineLifecycleBrandsAndConfigForms(t *testing.T) {
	// 1. Install plans: OpenCode resolves directly to the v2 installer; MiniMax Code has official npm plan.
	v2Plan := PlanRuntimeInstall("opencode", InstallOptions{
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
	})
	if v2Plan.Kind != "plan" || len(v2Plan.Steps) != 1 || !strings.Contains(v2Plan.Steps[0].Display, "opencode.ai/v2/install") {
		t.Fatalf("unexpected opencode v2 plan: %+v", v2Plan)
	}
	mmPlan := PlanRuntimeInstall("minimax-code", InstallOptions{
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
	})
	if mmPlan.Kind != "plan" || len(mmPlan.Steps) != 1 || !strings.Contains(mmPlan.Steps[0].Display, "@minimax-ai/code") {
		t.Fatalf("unexpected minimax-code plan: %+v", mmPlan)
	}

	// 2. Offline RuntimeBrands including minimax-code, excluding devin/factory/bottega/muse.
	mmBrand, ok := BrandForRuntime("minimax-code")
	if !ok || mmBrand.Name != "MiniMax Code" || !strings.HasPrefix(RuntimeBrandIcon(mmBrand, "dark"), "data:image/svg+xml,") {
		t.Fatalf("unexpected minimax-code brand: %+v ok=%v", mmBrand, ok)
	}
	codexBrand, ok := BrandForRuntime("codex")
	if !ok || RuntimeBrandIcon(codexBrand, "light") == RuntimeBrandIcon(codexBrand, "dark") {
		t.Fatalf("expected distinct light/dark SVG data URIs for codex")
	}
	for _, excluded := range []string{"devin", "factory", "bottega", "muse"} {
		if _, exists := BrandForRuntime(excluded); exists {
			t.Fatalf("expected brand %s to be excluded", excluded)
		}
	}

	// 3. Declarative RuntimeConfigForm validation & launch mapping (`grok`).
	form := GrokConfigForm()
	models := []core.ModelInfo{
		{
			ID:           "grok-4",
			DisplayName:  "Grok 4",
			EffortLevels: []string{"low", "high"},
			IsDefault:    true,
		},
	}
	listing := ToModelListing(models, "", nil)
	issues := ValidateConfigForm(form, FormValues{
		"model":           FormModelPreset("grok-4"),
		"reasoningEffort": FormText("high"),
	}, ValidationContext{Mode: ValidationCreate, Models: listing})
	if len(issues) != 0 {
		t.Fatalf("expected valid grok create values, got %+v", issues)
	}

	// Edit preservation: stored unlisted model + effort remains valid when listing is unavailable.
	stored := FormValues{
		"model":           FormModelPreset("grok-legacy"),
		"reasoningEffort": FormText("max"),
	}
	editIssues := ValidateConfigForm(form, stored, ValidationContext{
		Mode:   ValidationEdit,
		Stored: stored,
		Models: ToModelListing(nil, ListingMachineOffline, nil),
	})
	if len(editIssues) != 0 {
		t.Fatalf("expected edit preservation on unavailable listing, got %+v", editIssues)
	}

	sOpts, lIssues := FormValuesToSessionOptions(form, LaunchValues{
		"model":           LaunchModelPreset("grok-4"),
		"reasoningEffort": LaunchText("high"),
	})
	if len(lIssues) != 0 || sOpts.Model == nil || *sOpts.Model != "grok-4" || sOpts.Effort == nil || *sOpts.Effort != "high" {
		t.Fatalf("FormValuesToSessionOptions = %+v, issues=%+v", sOpts, lIssues)
	}
}

func TestOarYoloNativePermissionsAndMultiQuestionRedaction(t *testing.T) {
	// 1. Default Effective() is YOLO (PermissionBypass); NativePermissions=inherit omits bypass flags.
	var emptyMode core.PermissionMode
	if emptyMode.Effective() != core.PermissionBypass {
		t.Fatalf("expected default PermissionMode.Effective() == PermissionBypass (YOLO), got %q", emptyMode.Effective())
	}

	tmp := t.TempDir()
	yoloClaudeArgs := strings.Join(ClaudeLaunchArgs("s-yolo", &core.SessionOptions{Cwd: tmp}), " ")
	if !strings.Contains(yoloClaudeArgs, "--permission-mode bypassPermissions") || !strings.Contains(yoloClaudeArgs, "--allow-dangerously-skip-permissions") {
		t.Fatalf("expected default ClaudeLaunchArgs to enable YOLO bypass, got %s", yoloClaudeArgs)
	}
	inheritClaudeArgs := strings.Join(ClaudeLaunchArgs("s-inh", &core.SessionOptions{
		Cwd:               tmp,
		NativePermissions: core.NativePermissionsInherit,
	}), " ")
	if strings.Contains(inheritClaudeArgs, "--allow-dangerously-skip-permissions") || !strings.Contains(inheritClaudeArgs, "--permission-mode default") {
		t.Fatalf("expected NativePermissionsInherit ClaudeLaunchArgs to omit bypass flag, got %s", inheritClaudeArgs)
	}

	_, yoloCodex := CodexOpenRequest(&core.SessionOptions{Cwd: tmp})
	if !strings.Contains(string(yoloCodex), `"approvalPolicy":"never"`) || !strings.Contains(string(yoloCodex), `"sandbox":"danger-full-access"`) {
		t.Fatalf("expected default CodexOpenRequest to use YOLO bypass, got %s", string(yoloCodex))
	}
	_, inheritCodex := CodexOpenRequest(&core.SessionOptions{
		Cwd:               tmp,
		NativePermissions: core.NativePermissionsInherit,
	})
	if strings.Contains(string(inheritCodex), `"approvalPolicy"`) || strings.Contains(string(inheritCodex), `"sandbox"`) {
		t.Fatalf("expected NativePermissionsInherit CodexOpenRequest to omit approvalPolicy/sandbox overrides, got %s", string(inheritCodex))
	}

	// 2. Multi-question UserQuestionPrompt + Secret redaction via CoreSession.AnswerQuestion!
	proj := NewCodexProjector("root")
	req := proj.ServerRequest("item/tool/requestUserInput", json.RawMessage(`{
		"questions": [
			{
				"id": "env",
				"header": "Target",
				"question": "Select deploy target",
				"options": [{"id": "stg", "label": "Staging"}, {"id": "prd", "label": "Prod"}]
			},
			{
				"id": "token",
				"header": "API Key",
				"question": "Enter deploy token",
				"isOther": true,
				"isSecret": true
			}
		]
	}`))
	if req.Kind != CodexReqQuestion || len(req.Questions) != 2 || !req.Questions[1].Secret || !req.Questions[1].AllowOther {
		t.Fatalf("unexpected Codex multi-question projection: %+v", req)
	}

	prompt := core.UserQuestionPrompt{RequestID: "q-42", Questions: req.Questions}
	redacted := core.RedactQuestionAnswer(&prompt, core.UserQuestionAnswer{
		Answers: map[string]core.QuestionItemAnswer{
			"env":   {Selected: []string{"stg"}},
			"token": {Text: "super-secret-value-999"},
		},
	})
	if redacted.Answers["token"].Text != "[REDACTED]" {
		t.Fatalf("expected secret answer to be [REDACTED], got %+v", redacted)
	}
	if redacted.Answers["env"].Selected[0] != "stg" {
		t.Fatalf("expected non-secret selection preserved, got %+v", redacted)
	}
}

func TestReadAuthStatusKimiCodeOAuth(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".kimi-code", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	binPath := filepath.Join(binDir, "kimi")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho 2.10.1\n"), 0o755); err != nil {
		t.Fatalf("write fake kimi: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("KIMI_API_KEY", "")
	t.Setenv("MOONSHOT_API_KEY", "")
	core.SetBinary("kimi", "")

	rt := NewKimiRuntime()
	before := ReadAuthStatus(t.Context(), rt, AuthStatusOptions{HomeDir: home})
	if before.Kind != "logged_out" {
		t.Fatalf("expected logged_out before oauth dir populated, got %+v", before)
	}

	oauthDir := filepath.Join(home, ".kimi-code", "oauth")
	if err := os.MkdirAll(oauthDir, 0o700); err != nil {
		t.Fatalf("mkdir oauth: %v", err)
	}
	if err := os.WriteFile(filepath.Join(oauthDir, "kimi-code"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("write oauth: %v", err)
	}

	after := ReadAuthStatus(t.Context(), rt, AuthStatusOptions{HomeDir: home})
	if after.Kind != "logged_in" || after.Source != "~/.kimi-code/oauth" {
		t.Fatalf("expected logged_in from ~/.kimi-code/oauth, got %+v", after)
	}
}

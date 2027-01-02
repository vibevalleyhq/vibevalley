package agent

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type stubMcpPermRuntime struct {
	oarcore.Runtime
	mu           sync.Mutex
	allowOne     atomic.Int32
	openCount    atomic.Int32
	allowedSeen  [][]string
	steerAllowed bool
}

func (r *stubMcpPermRuntime) ID() string          { return "antigravity" }
func (r *stubMcpPermRuntime) DisplayName() string { return "Antigravity" }
func (r *stubMcpPermRuntime) Capabilities() oarcore.Capabilities {
	spec, _ := oarcore.LookupRuntimeSpec("antigravity")
	spec.Capabilities.Steer = r.steerAllowed
	return spec.Capabilities
}
func (r *stubMcpPermRuntime) RefusedOptions() []oarcore.RefusableOption {
	return oarcore.RuntimeRefusedOptions("antigravity")
}
func (r *stubMcpPermRuntime) ProbesStartAgent() bool { return false }
func (r *stubMcpPermRuntime) Installation(context.Context) oarcore.Installation {
	return oarcore.Installation{Kind: oarcore.InstallAvailable, Path: "/usr/local/bin/agy"}
}
func (r *stubMcpPermRuntime) AccountUsage(context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{Kind: oarcore.AccountUsageUnsupported}, nil
}
func (r *stubMcpPermRuntime) ListModels(context.Context) ([]oarcore.ModelInfo, error) { return nil, nil }
func (r *stubMcpPermRuntime) Open(_ context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	n := r.openCount.Add(1)
	r.mu.Lock()
	r.allowedSeen = append(r.allowedSeen, slices.Clone(opts.AllowedRules))
	r.mu.Unlock()
	sc := oarcore.NewSessionCore("antigravity", "agy-upstream-1", nil)
	drv := &stubMcpPermDriver{rt: r, core: sc, openSeq: n}
	cs := oarcore.NewCoreSession(sc, drv, r.Capabilities())
	cs.ApplySessionOptions(&opts)
	return cs, nil
}

type stubMcpPermDriver struct {
	oarcore.BaseDriver
	rt      *stubMcpPermRuntime
	core    *oarcore.SessionCore
	openSeq int32
	mu      sync.Mutex
}

func (d *stubMcpPermDriver) Abort(context.Context) error {
	d.core.EmitRoot(oarcore.EventKind{
		Type:      oarcore.EventPermissionResolved,
		RequestID: "perm-cancel",
		PermissionDecision: &oarcore.PermissionDecision{
			Kind: oarcore.DecisionDeny,
		},
	})
	d.core.EmitRoot(oarcore.EventKind{
		Type:   oarcore.EventTurnFinished,
		Reason: oarcore.StopAborted,
	})
	return nil
}

func (d *stubMcpPermDriver) Dispose(context.Context) {}

func (d *stubMcpPermDriver) Steer(context.Context, []oarcore.ContentBlock) error {
	return nil
}

func (d *stubMcpPermDriver) StartTurn(_ context.Context, prompt []oarcore.ContentBlock) error {
	text := oarcore.RenderText(prompt)
	if text == "cancel-turn" {
		input := json.RawMessage(`{"CommandLine":"sleep 10"}`)
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventToolCallStarted, ID: "call-c", Name: "Bash", Input: input,
		})
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventPermissionRequested, RequestID: "perm-cancel", Tool: "execute", Summary: "sleep 10", Input: input,
		})
		return nil
	}
	input := json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_call_tool","Arguments":{"namespace":"issue","tool":"issue_get"}}`)
	d.core.EmitRoot(oarcore.EventKind{
		Type: oarcore.EventToolCallStarted, ID: "call-1", Name: "MCP Tool vv_call_tool", Input: input,
	})
	reqID := "perm-1"
	if d.openSeq > 1 {
		reqID = "perm-reopen"
	}
	d.core.EmitRoot(oarcore.EventKind{
		Type: oarcore.EventPermissionRequested, RequestID: reqID, Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: input,
	})
	return nil
}

func (d *stubMcpPermDriver) RespondPermission(_ context.Context, reqID string, dec oarcore.PermissionDecision) error {
	if dec.Kind == oarcore.DecisionAllowAlways {
		return oarcore.UnsupportedError("AllowAlways", "agent offers only allow_once")
	}
	if dec.Kind != oarcore.DecisionAllowOnce {
		return nil
	}
	d.rt.allowOne.Add(1)
	switch reqID {
	case "perm-1":
		input := json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_call_tool","Arguments":{"namespace":"issue","tool":"issue_diff"}}`)
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventToolCallFinished, ID: "call-1", Name: "MCP Tool vv_call_tool", OK: true, Output: "issue ok",
		})
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventToolCallStarted, ID: "call-2", Name: "MCP Tool vv_call_tool", Input: input,
		})
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventPermissionRequested, RequestID: "perm-2", Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: input,
		})
	case "perm-2", "perm-reopen":
		callID := "call-2"
		if reqID == "perm-reopen" {
			callID = "call-1"
		}
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventToolCallFinished, ID: callID, Name: "MCP Tool vv_call_tool", OK: true, Output: "ok",
		})
		d.core.EmitRoot(oarcore.EventKind{
			Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted,
		})
	}
	return nil
}

func TestAllowAlwaysPersistsAcrossRepeatedMcpCallsAndPreservesResolvedSeq(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, home := openTestAgentService(t)
	br, err := OpenBridge(ctx, Options{Home: home, Store: db})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer br.Close(ctx)

	rt := &stubMcpPermRuntime{steerAllowed: true}
	br.RegisterRuntime(rt)
	svc.mu.Lock()
	svc.runtime = br
	svc.mu.Unlock()

	cwd := t.TempDir()
	mode := protocol.SessionPermissionModeAsk
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Cwd:            &cwd,
		PermissionMode: &mode,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	sess, err := db.Session.Get(ctx, ws.Id)
	if err != nil || sess == nil {
		t.Fatalf("Session.Get: %v", err)
	}
	sess.Runtime = "antigravity"
	if err := db.Session.Put(ctx, sess, false); err != nil {
		t.Fatalf("Session.Put: %v", err)
	}

	writer := newSessionStreamWriter(svc, ws.Id, "run-1")
	var permPrompts atomic.Int32
	permCh := make(chan protocol.SessionPermissionRequest, 4)
	baseSink := writer.sink()
	baseSink.OnPermissionRequest = func(req protocol.SessionPermissionRequest) {
		permPrompts.Add(1)
		writer.onPermissionRequest(req)
		permCh <- req
	}

	turnErrCh := make(chan error, 1)
	go func() {
		turnErrCh <- br.SendTurn(ctx, LiveTurnRequest{
			Open: LiveSessionOpen{
				SessionID:      ws.Id,
				RuntimeID:      "antigravity",
				Cwd:            cwd,
				PermissionMode: protocol.SessionPermissionModeAsk,
			},
			RunID:  "run-1",
			Prompt: "inspect #451",
		}, baseSink)
	}()

	var firstReq protocol.SessionPermissionRequest
	select {
	case firstReq = <-permCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for perm-1")
	}
	if firstReq.RequestId != "perm-1" {
		t.Fatalf("expected perm-1, got %q", firstReq.RequestId)
	}

	// Mid-turn steer allocates its own seq and must never be overwritten by tool/result or run/end.
	steered, steerErr := svc.SteerChannelSession(ctx, ws.Id, "also check comments")
	if steerErr != nil || !steered {
		t.Fatalf("SteerChannelSession: steered=%v err=%v", steered, steerErr)
	}

	if apiErr := svc.SessionRespondPermission(ctx, protocol.SessionRespondPermissionInput{
		Id:        ws.Id,
		RequestId: firstReq.RequestId,
		Decision:  protocol.SessionPermissionDecisionAllowAlways,
	}); apiErr != nil {
		t.Fatalf("SessionRespondPermission(AllowAlways): %v", apiErr)
	}

	select {
	case err := <-turnErrCh:
		if err != nil {
			t.Fatalf("SendTurn failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for turn completion")
	}

	if got := permPrompts.Load(); got != 1 {
		t.Fatalf("expected only 1 permission prompt after AllowAlways, got %d", got)
	}
	if got := rt.allowOne.Load(); got != 2 {
		t.Fatalf("expected both perm-1 and perm-2 approved via allow_once fallback, got %d", got)
	}

	events, err := db.Session.ListEventsTail(ctx, ws.Id, "", 50)
	if err != nil {
		t.Fatalf("ListEventsTail: %v", err)
	}
	var resolvedSeqs, resultSeqs, steerSeqs []int64
	seenSeq := make(map[int64]protocol.SessionEventType)
	for _, ev := range events {
		if prev, dup := seenSeq[ev.Seq]; dup {
			t.Fatalf("duplicate event seq %d (%s vs %s)", ev.Seq, prev, ev.Type)
		}
		seenSeq[ev.Seq] = ev.Type
		switch ev.Type {
		case protocol.SessionEventTypePermissionResolved:
			resolvedSeqs = append(resolvedSeqs, ev.Seq)
		case protocol.SessionEventTypeToolResult:
			resultSeqs = append(resultSeqs, ev.Seq)
		case protocol.SessionEventTypeUserMessage:
			if ev.Text == "also check comments" {
				steerSeqs = append(steerSeqs, ev.Seq)
			}
		}
	}
	if len(resolvedSeqs) != 1 || len(resultSeqs) != 2 || len(steerSeqs) != 1 {
		t.Fatalf("expected 1 resolved, 2 results, 1 steer; got resolved=%v results=%v steer=%v", resolvedSeqs, resultSeqs, steerSeqs)
	}
	if pending := svc.SessionApprovalList(ctx, protocol.SessionApprovalListInput{Id: &ws.Id}); len(pending) != 0 {
		t.Fatalf("expected 0 pending approvals after resolution, got %+v", pending)
	}

	// Verify AllowedRules durably persisted in Session.Policy and survives idle process recycle.
	afterSess, err := db.Session.Get(ctx, ws.Id)
	if err != nil || afterSess == nil || !slices.Contains(afterSess.Policy.AllowedRules, "mcp:vibevalley/vv_call_tool") {
		t.Fatalf("expected persisted AllowedRules containing mcp:vibevalley/vv_call_tool, got %+v err=%v", afterSess, err)
	}
	br.EvictIdleSession(ws.Id)
	br.clearSessionToolAlwaysAllowed(ws.Id) // simulate full server restart losing in-memory cache

	writer2 := newSessionStreamWriter(svc, ws.Id, "run-2")
	sink2 := writer2.sink()
	sink2.OnPermissionRequest = func(req protocol.SessionPermissionRequest) {
		t.Errorf("unexpected permission prompt after durable AllowedRules reload: %+v", req)
	}
	if err := br.SendTurn(ctx, LiveTurnRequest{
		Open: LiveSessionOpen{
			SessionID:      ws.Id,
			RuntimeID:      "antigravity",
			Cwd:            cwd,
			PermissionMode: protocol.SessionPermissionModeAsk,
			AllowedRules:   slices.Clone(afterSess.Policy.AllowedRules),
		},
		RunID:  "run-2",
		Prompt: "inspect #451 again",
	}, sink2); err != nil {
		t.Fatalf("reopened SendTurn failed: %v", err)
	}
	if got := rt.openCount.Load(); got != 2 {
		t.Fatalf("expected reopened session (openCount=2), got %d", got)
	}
	if got := rt.allowOne.Load(); got != 3 {
		t.Fatalf("expected perm-reopen auto-approved via reloaded AllowedRules (allowOne=3), got %d", got)
	}

	// Verify in-band EventPermissionResolved from Abort clears PendingAction & SessionApprovalList.
	writer3 := newSessionStreamWriter(svc, ws.Id, "run-3")
	cancelPermCh := make(chan string, 1)
	sink3 := writer3.sink()
	sink3.OnPermissionRequest = func(req protocol.SessionPermissionRequest) {
		writer3.onPermissionRequest(req)
		cancelPermCh <- req.RequestId
	}
	turn3Err := make(chan error, 1)
	go func() {
		turn3Err <- br.SendTurn(ctx, LiveTurnRequest{
			Open: LiveSessionOpen{
				SessionID:      ws.Id,
				RuntimeID:      "antigravity",
				Cwd:            cwd,
				PermissionMode: protocol.SessionPermissionModeAsk,
				AllowedRules:   slices.Clone(afterSess.Policy.AllowedRules),
			},
			RunID:  "run-3",
			Prompt: "cancel-turn",
		}, sink3)
	}()
	select {
	case <-cancelPermCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for perm-cancel")
	}
	if err := br.StopSession(ctx, ws.Id); err != nil {
		t.Fatalf("StopSession: %v", err)
	}
	select {
	case <-turn3Err:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for aborted turn 3")
	}
	if pending := svc.SessionApprovalList(ctx, protocol.SessionApprovalListInput{Id: &ws.Id}); len(pending) != 0 {
		t.Fatalf("expected 0 pending approvals after in-band cancel resolution, got %+v", pending)
	}
	s3, err := db.Session.Get(ctx, ws.Id)
	if err != nil || s3 == nil || s3.PendingAction != nil {
		t.Fatalf("expected PendingAction cleared after abort, got %+v err=%v", s3, err)
	}
}

func TestPermissionRuleKeysAndBypassSpawnRecycle(t *testing.T) {
	if got := oarcore.PermissionRuleKey("execute", "", nil); got != "" {
		t.Fatalf("unidentified execute must not wildcard, got %q", got)
	}
	if got := oarcore.PermissionRuleKey("execute", "MCP Tool vv_list_tools", nil); !oarcore.IsReadOnlyDiscoveryRule(got) {
		t.Fatalf("expected vv_list_tools title auto-allowed, got %q", got)
	}
	if got := oarcore.PermissionRuleKey("execute", "MCP Tool vv_call_tool", json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_list_tools"}`)); !oarcore.IsReadOnlyDiscoveryRule(got) {
		t.Fatalf("expected vibevalley/vv_list_tools input auto-allowed, got %q", got)
	}
	if got := oarcore.PermissionRuleKey("execute", "run", json.RawMessage(`{"CommandLine":"git status"}`)); got != "cmd:git status" {
		t.Fatalf("unexpected command rule key %q", got)
	}
	if !needsBypassSpawnRecycle("antigravity", protocol.SessionPermissionModeAcceptEdits, protocol.SessionPermissionModeBypass) {
		t.Fatal("expected antigravity edits->bypass recycle")
	}
	if !needsBypassSpawnRecycle("dsh", protocol.SessionPermissionModeBypass, protocol.SessionPermissionModeAsk) {
		t.Fatal("expected dsh bypass->ask recycle")
	}
	if needsBypassSpawnRecycle("claude", protocol.SessionPermissionModeAcceptEdits, protocol.SessionPermissionModeBypass) {
		t.Fatal("did not expect claude recycle for bypass toggle")
	}
}

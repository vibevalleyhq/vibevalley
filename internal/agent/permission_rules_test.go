package agent

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type stubMcpPermRuntime struct {
	oarcore.Runtime
	mu       sync.Mutex
	allowOne atomic.Int32
}

func (r *stubMcpPermRuntime) ID() string          { return "antigravity" }
func (r *stubMcpPermRuntime) DisplayName() string { return "Antigravity" }
func (r *stubMcpPermRuntime) Capabilities() oarcore.Capabilities {
	spec, _ := oarcore.LookupRuntimeSpec("antigravity")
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
func (r *stubMcpPermRuntime) Open(context.Context, oarcore.SessionOptions) (oarcore.Session, error) {
	return &stubMcpPermSession{rt: r, events: make(chan oarcore.Event, 32)}, nil
}

type stubMcpPermSession struct {
	oarcore.Session
	rt        *stubMcpPermRuntime
	events    chan oarcore.Event
	closeOnce sync.Once
}

func (s *stubMcpPermSession) ID() string                    { return "agy-upstream-1" }
func (s *stubMcpPermSession) RuntimeID() string             { return "antigravity" }
func (s *stubMcpPermSession) Status() oarcore.SessionStatus { return oarcore.StatusIdle }
func (s *stubMcpPermSession) Events() <-chan oarcore.Event  { return s.events }
func (s *stubMcpPermSession) ResumeID() *string             { id := "agy-upstream-1"; return &id }
func (s *stubMcpPermSession) SessionTitle() *string         { return nil }
func (s *stubMcpPermSession) Abort(context.Context) error   { return nil }
func (s *stubMcpPermSession) Dispose(context.Context)       { s.closeOnce.Do(func() { close(s.events) }) }
func (s *stubMcpPermSession) Prompt(context.Context, []oarcore.ContentBlock) error {
	input := json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_call_tool","Arguments":{"namespace":"issue","tool":"issue_get"}}`)
	s.events <- oarcore.Event{Kind: oarcore.EventKind{
		Type: oarcore.EventToolCallStarted, ID: "call-1", Name: "MCP Tool vv_call_tool", Input: input,
	}}
	s.events <- oarcore.Event{Kind: oarcore.EventKind{
		Type: oarcore.EventPermissionRequested, RequestID: "perm-1", Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: input,
	}}
	return nil
}
func (s *stubMcpPermSession) RespondPermission(_ context.Context, reqID string, dec oarcore.PermissionDecision) error {
	if dec.Kind == oarcore.DecisionAllowAlways {
		return oarcore.UnsupportedError("AllowAlways", "agent offers only allow_once")
	}
	if dec.Kind != oarcore.DecisionAllowOnce {
		return nil
	}
	s.rt.allowOne.Add(1)
	if reqID == "perm-1" {
		input := json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_call_tool","Arguments":{"namespace":"issue","tool":"issue_diff"}}`)
		s.events <- oarcore.Event{Kind: oarcore.EventKind{
			Type: oarcore.EventToolCallFinished, ID: "call-1", Name: "MCP Tool vv_call_tool", OK: true, Output: "issue ok",
		}}
		s.events <- oarcore.Event{Kind: oarcore.EventKind{
			Type: oarcore.EventToolCallStarted, ID: "call-2", Name: "MCP Tool vv_call_tool", Input: input,
		}}
		s.events <- oarcore.Event{Kind: oarcore.EventKind{
			Type: oarcore.EventPermissionRequested, RequestID: "perm-2", Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: input,
		}}
		return nil
	}
	if reqID == "perm-2" {
		s.events <- oarcore.Event{Kind: oarcore.EventKind{
			Type: oarcore.EventToolCallFinished, ID: "call-2", Name: "MCP Tool vv_call_tool", OK: true, Output: "diff ok",
		}}
		s.events <- oarcore.Event{Kind: oarcore.EventKind{
			Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted,
		}}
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

	rt := &stubMcpPermRuntime{}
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

	writer := newSessionStreamWriter(svc, ws.Id, "run-1", 0)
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
	var resolvedSeqs, resultSeqs []int64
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
		}
	}
	if len(resolvedSeqs) != 1 || len(resultSeqs) != 2 {
		t.Fatalf("expected 1 permission/resolved and 2 tool/result preserved, got resolved=%v results=%v events=%+v", resolvedSeqs, resultSeqs, events)
	}
	if pending := svc.SessionApprovalList(ctx, protocol.SessionApprovalListInput{Id: &ws.Id}); len(pending) != 0 {
		t.Fatalf("expected 0 pending approvals after resolution, got %+v", pending)
	}
}

func TestPermissionRuleKeysAndBypassSpawnRecycle(t *testing.T) {
	if got := permissionAllowRuleKey("execute", "", nil); got != "" {
		t.Fatalf("unidentified execute must not wildcard, got %q", got)
	}
	if got := permissionAllowRuleKey("execute", "MCP Tool vv_list_tools", nil); !isAlwaysAutoAllowedRule(got) {
		t.Fatalf("expected vv_list_tools title auto-allowed, got %q", got)
	}
	if got := permissionAllowRuleKey("execute", "MCP Tool vv_call_tool", json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_list_tools"}`)); !isAlwaysAutoAllowedRule(got) {
		t.Fatalf("expected vibevalley/vv_list_tools input auto-allowed, got %q", got)
	}
	if got := permissionAllowRuleKey("execute", "run", json.RawMessage(`{"CommandLine":"git status"}`)); got != "cmd:git status" {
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

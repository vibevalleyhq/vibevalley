package core

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stubPermRuleDriver struct {
	BaseDriver
	mu           sync.Mutex
	allowOnceIDs []string
	denyIDs      []string
	core         *SessionCore
	allowOnceCnt atomic.Int32
}

func (d *stubPermRuleDriver) StartTurn(_ context.Context, _ []ContentBlock) error {
	return nil
}

func (d *stubPermRuleDriver) Steer(_ context.Context, _ []ContentBlock) error { return nil }
func (d *stubPermRuleDriver) Abort(_ context.Context) error                   { return nil }
func (d *stubPermRuleDriver) Dispose(context.Context)                         {}

func (d *stubPermRuleDriver) RespondPermission(_ context.Context, requestID string, decision PermissionDecision) error {
	if decision.Kind == DecisionAllowAlways {
		return UnsupportedError("AllowAlways", "driver supports only allow_once")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if decision.Kind == DecisionAllowOnce {
		d.allowOnceIDs = append(d.allowOnceIDs, requestID)
		d.allowOnceCnt.Add(1)
	} else {
		d.denyIDs = append(d.denyIDs, requestID)
	}
	return nil
}

func TestCoreSessionAutoAllowsDiscoveryAndPersistsAllowAlwaysRules(t *testing.T) {
	ctx := t.Context()
	sc := NewSessionCore("antigravity", "agy-1", nil)
	drv := &stubPermRuleDriver{core: sc}
	cs := NewCoreSession(sc, drv, Capabilities{PermissionRequests: true})

	var hookMu sync.Mutex
	var recorded []string
	cs.ApplySessionOptions(&SessionOptions{
		OnAllowRule: func(ruleKey string) {
			hookMu.Lock()
			recorded = append(recorded, ruleKey)
			hookMu.Unlock()
		},
	})
	rx := cs.Events()

	// 1. Read-only vibevalley/vv_list_tools auto-approves without emitting EventPermissionRequested.
	listIn := json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_list_tools"}`)
	sc.EmitRoot(EventKind{
		Type: EventPermissionRequested, RequestID: "perm-list", Tool: "execute", Summary: "MCP Tool vv_list_tools", Input: listIn,
	})
	waitCond(t, 2*time.Second, func() bool { return drv.allowOnceCnt.Load() == 1 })
	drainEventsAssertNoPermReq(t, rx)

	// 2. Two parallel MCP Tool vv_call_tool requests emit EventPermissionRequested.
	callIn := json.RawMessage(`{"ServerName":"vibevalley","ToolName":"vv_call_tool","Arguments":{"namespace":"issue"}}`)
	sc.EmitRoot(EventKind{
		Type: EventPermissionRequested, RequestID: "perm-1", Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: callIn,
	})
	sc.EmitRoot(EventKind{
		Type: EventPermissionRequested, RequestID: "perm-2", Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: callIn,
	})
	var seenReq []string
	deadline := time.After(2 * time.Second)
	for len(seenReq) < 2 {
		select {
		case ev := <-rx:
			if ev.Kind.Type == EventPermissionRequested {
				seenReq = append(seenReq, ev.Kind.RequestID)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for perm-1 and perm-2, got %v", seenReq)
		}
	}

	// Approving perm-1 with AllowAlways falls back to AllowOnce, persists rule via OnAllowRule,
	// and auto-resolves sibling perm-2 with EventPermissionResolved emitted for both.
	if err := cs.RespondPermission(ctx, "perm-1", AllowAlways()); err != nil {
		t.Fatalf("RespondPermission(AllowAlways): %v", err)
	}
	resolved := map[string]bool{}
	deadline = time.After(2 * time.Second)
	for len(resolved) < 2 {
		select {
		case ev := <-rx:
			if ev.Kind.Type == EventPermissionResolved {
				resolved[ev.Kind.RequestID] = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for both resolved events, got %v", resolved)
		}
	}
	if !resolved["perm-1"] || !resolved["perm-2"] {
		t.Fatalf("expected perm-1 and perm-2 resolved, got %v", resolved)
	}
	hookMu.Lock()
	gotRecorded := append([]string(nil), recorded...)
	hookMu.Unlock()
	if len(gotRecorded) != 1 || gotRecorded[0] != "mcp:vibevalley/vv_call_tool" {
		t.Fatalf("expected OnAllowRule([mcp:vibevalley/vv_call_tool]), got %v", gotRecorded)
	}

	// 3. Subsequent vv_call_tool request is intercepted without emitting EventPermissionRequested.
	sc.EmitRoot(EventKind{
		Type: EventPermissionRequested, RequestID: "perm-3", Tool: "execute", Summary: "MCP Tool vv_call_tool", Input: callIn,
	})
	waitCond(t, 2*time.Second, func() bool { return drv.allowOnceCnt.Load() == 4 })
	drainEventsAssertNoPermReq(t, rx)
}

func waitCond(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func drainEventsAssertNoPermReq(t *testing.T, rx <-chan Event) {
	t.Helper()
	for {
		select {
		case ev := <-rx:
			if ev.Kind.Type == EventPermissionRequested {
				t.Fatalf("unexpected EventPermissionRequested: %+v", ev.Kind)
			}
		default:
			return
		}
	}
}

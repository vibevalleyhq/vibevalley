package agent

import (
	"context"
	"errors"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type persistentOnlyRuntime struct{ LiveRuntimePort }

func (persistentOnlyRuntime) RespondPermission(_ context.Context, _, _ string, decision protocol.SessionPermissionDecision, _ *string) error {
	if decision == protocol.SessionPermissionDecisionAllowOnce {
		return errors.New("no one-time permission available")
	}
	return nil
}

func TestUnsupportedPermissionLeavesRequestUnresolved(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	svc.mu.Lock()
	svc.liveRuntime = persistentOnlyRuntime{}
	svc.fakeRuntime = nil
	svc.mu.Unlock()
	req := protocol.SessionRespondPermissionInput{Id: ws.Id, RequestId: "req", Decision: protocol.SessionPermissionDecisionAllowOnce}
	if err := svc.SessionRespondPermission(ctx, req); err == nil {
		t.Fatal("reported an unsupported permission as granted")
	}
	if events, err := db.Session.ListEventsTail(ctx, ws.Id, "", 10); err != nil || len(events) != 0 {
		t.Fatalf("persisted false grant %+v: %v", events, err)
	}
	req.Decision = protocol.SessionPermissionDecisionDeny
	if err := svc.SessionRespondPermission(ctx, req); err != nil {
		t.Fatal(err)
	}
	events, err := db.Session.ListEventsTail(ctx, ws.Id, "", 10)
	if err != nil || len(events) != 1 || events[0].Type != protocol.SessionEventTypePermissionResolved || events[0].Ok == nil || *events[0].Ok {
		t.Fatalf("expected only a denial, got %+v: %v", events, err)
	}
}

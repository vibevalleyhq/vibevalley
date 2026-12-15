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

func TestWorkspaceRestoresNativePermissionsAndQuestionPolicy(t *testing.T) {
	ctx := t.Context()
	svc, _, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, err := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd, Runtime: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if ws.PermissionMode != protocol.SessionPermissionModeBypass || ws.UserQuestions == nil || !*ws.UserQuestions {
		t.Fatal("expected bypass with host questions")
	}
	mode := protocol.SessionPermissionModeInherit
	enabled := false
	if err := svc.SessionSetConfig(ctx, protocol.SessionSetConfigInput{Id: ws.Id, PermissionMode: &mode, UserQuestions: &enabled}); err != nil {
		t.Fatal(err)
	}
	restored, err := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd, SessionId: &ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	if restored.Id != ws.Id || restored.PermissionMode != mode || restored.UserQuestions == nil || *restored.UserQuestions {
		t.Fatal("lost native mode or disabled questions on reopen")
	}
}

func TestUnmatchedQuestionDoesNotPersistPlaintext(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, err := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if err != nil {
		t.Fatal(err)
	}
	text := "private answer"
	if err := svc.SessionRespondInteraction(ctx, protocol.SessionRespondInteractionInput{Id: ws.Id, RequestId: "outside-window", Text: &text}); err != nil {
		t.Fatal(err)
	}
	events, e := db.Session.ListEventsTail(ctx, ws.Id, "", 1)
	if e != nil || len(events) != 1 {
		t.Fatalf("resolution missing: %v", e)
	}
	res := events[0].InteractionResolution
	if res == nil || res.Choice == nil || *res.Choice != "[REDACTED]" {
		t.Fatal("unmatched response was not redacted")
	}
}

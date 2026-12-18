package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

func persistentOnlyRuntime() *LiveRuntime {
	return &LiveRuntime{
		RespondPermission: func(_ context.Context, _, _ string, decision protocol.SessionPermissionDecision, _ *string) error {
			if decision == protocol.SessionPermissionDecisionAllowOnce {
				return errors.New("no one-time permission available")
			}
			return nil
		},
	}
}

type ssotCaptureRuntime struct {
	activeTurn        bool
	interactionErr    error
	lastInteractionID string
	lastPermissionID  string
	lastPermissionDec protocol.SessionPermissionDecision
	sendCh            chan LiveTurnRequest
}

func (r *ssotCaptureRuntime) liveRuntime() *LiveRuntime {
	return &LiveRuntime{
		HasActiveTurn: func(string) bool { return r.activeTurn },
		RespondPermission: func(_ context.Context, _, requestID string, decision protocol.SessionPermissionDecision, _ *string) error {
			r.lastPermissionID = requestID
			r.lastPermissionDec = decision
			return nil
		},
		RespondInteraction: func(_ context.Context, _, requestID string, _ bool, _ map[string]protocol.SessionQuestionItemAnswer) error {
			r.lastInteractionID = requestID
			return r.interactionErr
		},
		SendTurn: func(_ context.Context, req LiveTurnRequest, _ LiveTurnSink) error {
			if r.sendCh != nil {
				r.sendCh <- req
			}
			return nil
		},
		SetConfig: func(context.Context, string, *string, *string, *protocol.SessionPermissionMode, *bool) error {
			return nil
		},
	}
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
	svc.liveRuntime = persistentOnlyRuntime()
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
	mode := protocol.SessionPermissionModePlan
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
	if err := svc.SessionRespondInteraction(ctx, protocol.SessionRespondInteractionInput{
		Id:        ws.Id,
		RequestId: "outside-window",
		Answers:   map[string]protocol.SessionQuestionItemAnswer{"q1": {Text: "private answer"}},
	}); err != nil {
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

func TestSessionApprovalListAndResolveUnifiedWithPermissionEvents(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	rt := &ssotCaptureRuntime{}
	svc.mu.Lock()
	svc.liveRuntime = rt.liveRuntime()
	svc.fakeRuntime = nil
	svc.mu.Unlock()

	inputJSON := `{"cmd":"rm -rf tmp"}`
	ev := protocol.NewSessionEvent(1, 1, svc.nowMS(), protocol.SessionEventTypePermissionRequest, "run shell command")
	ev.Permission = &protocol.SessionPermissionRequest{
		RequestId: "perm-live-1",
		Tool:      "Bash",
		Summary:   "run shell command",
		Input:     &inputJSON,
	}
	if err := db.Session.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: ws.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		t.Fatalf("seed permission request: %v", err)
	}

	pending := svc.SessionApprovalList(ctx, protocol.SessionApprovalListInput{Id: &ws.Id})
	if len(pending) != 1 || pending[0].ToolCallId != "perm-live-1" || pending[0].ToolName != "Bash" {
		t.Fatalf("expected live permission request in SessionApprovalList, got %+v", pending)
	}

	if apiErr := svc.SessionApprovalResolve(ctx, protocol.SessionApprovalResolveInput{
		Id:         ws.Id,
		TaskId:     ws.Id,
		ToolCallId: "perm-live-1",
		Approved:   true,
	}); apiErr != nil {
		t.Fatalf("SessionApprovalResolve: %v", apiErr)
	}
	if rt.lastPermissionID != "perm-live-1" || rt.lastPermissionDec != protocol.SessionPermissionDecisionAllowOnce {
		t.Fatalf("expected live RespondPermission(perm-live-1, allow_once), got (%q, %q)", rt.lastPermissionID, rt.lastPermissionDec)
	}
	if after := svc.SessionApprovalList(ctx, protocol.SessionApprovalListInput{Id: &ws.Id}); len(after) != 0 {
		t.Fatalf("expected resolved permission to disappear from SessionApprovalList, got %+v", after)
	}
}

func TestSessionRespondInteractionResolvesAskAndPropagatesError(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	rt := &ssotCaptureRuntime{activeTurn: true, interactionErr: errors.New("interaction expired")}
	svc.mu.Lock()
	svc.liveRuntime = rt.liveRuntime()
	svc.fakeRuntime = nil
	svc.mu.Unlock()

	ev := protocol.NewSessionEvent(1, 1, svc.nowMS(), protocol.SessionEventTypeInteractionRequest, "choose target")
	ev.Interaction = &protocol.SessionInteractionRequest{
		RequestId: "ask-real-42",
		Questions: []protocol.SessionQuestionItem{{ID: "q1", Question: "choose target"}},
	}
	if err := db.Session.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: ws.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		t.Fatalf("seed interaction request: %v", err)
	}

	ans := map[string]protocol.SessionQuestionItemAnswer{"q1": {Selected: []string{"opt-a"}}}
	apiErr = svc.SessionRespondInteraction(ctx, protocol.SessionRespondInteractionInput{
		Id:        ws.Id,
		RequestId: "ask",
		Answers:   ans,
	})
	if apiErr == nil {
		t.Fatal("expected live RespondInteraction error to propagate")
	}
	if rt.lastInteractionID != "ask-real-42" {
		t.Fatalf("expected placeholder 'ask' to resolve to 'ask-real-42', got %q", rt.lastInteractionID)
	}

	rt.interactionErr = nil
	if apiErr := svc.SessionRespondInteraction(ctx, protocol.SessionRespondInteractionInput{
		Id:        ws.Id,
		RequestId: "ask",
		Answers:   ans,
	}); apiErr != nil {
		t.Fatalf("SessionRespondInteraction retry: %v", apiErr)
	}
	events, err := db.Session.ListEventsTail(ctx, ws.Id, "", 10)
	if err != nil || len(events) != 2 || events[1].InteractionResolution == nil || events[1].InteractionResolution.RequestId != "ask-real-42" {
		t.Fatalf("expected persisted InteractionResolution for ask-real-42, got %+v (err=%v)", events, err)
	}
}

func TestSessionSendLoadsProfileAndSetConfigSyncsPolicy(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)

	profWorkdir := t.TempDir()
	agentModel := "claude-sonnet-profile"
	agentEffort := "high"
	agentPersona := "You are a strict reviewer."
	created, apiErr := svc.Create(ctx, protocol.Agent{
		Name:    "Reviewer",
		Runtime: "claude",
		Model:   agentModel,
		Effort:  agentEffort,
		Persona: agentPersona,
		Workdir: profWorkdir,
		Env:     map[string]string{"REVIEW_MODE": "strict"},
	})
	if apiErr != nil {
		t.Fatalf("Create: %v", apiErr)
	}

	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Runtime: "claude"})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	sess, err := db.Session.Get(ctx, ws.Id)
	if err != nil || sess == nil {
		t.Fatalf("Session.Get: %v", err)
	}
	sess.Profile = &created.Id
	sess.Cwd = nil
	if err := db.Session.Put(ctx, sess, false); err != nil {
		t.Fatalf("Session.Put: %v", err)
	}

	rt := &ssotCaptureRuntime{sendCh: make(chan LiveTurnRequest, 1)}
	svc.mu.Lock()
	svc.liveRuntime = rt.liveRuntime()
	svc.fakeRuntime = nil
	svc.mu.Unlock()

	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{Id: ws.Id, Text: "review PR"}); apiErr != nil {
		t.Fatalf("SessionSend: %v", apiErr)
	}
	select {
	case turn := <-rt.sendCh:
		if turn.Open.Model == nil || *turn.Open.Model != agentModel {
			t.Fatalf("expected profile model %q, got %v", agentModel, turn.Open.Model)
		}
		if turn.Open.Effort == nil || *turn.Open.Effort != agentEffort {
			t.Fatalf("expected profile effort %q, got %v", agentEffort, turn.Open.Effort)
		}
		if turn.Open.AppendSystemPrompt == nil || *turn.Open.AppendSystemPrompt != agentPersona {
			t.Fatalf("expected profile persona %q, got %v", agentPersona, turn.Open.AppendSystemPrompt)
		}
		if turn.Open.Cwd != profWorkdir {
			t.Fatalf("expected profile workdir %q, got %q", profWorkdir, turn.Open.Cwd)
		}
		if turn.Open.Env["REVIEW_MODE"] != "strict" {
			t.Fatalf("expected profile env REVIEW_MODE=strict, got %+v", turn.Open.Env)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for live SendTurn")
	}

	planMode := protocol.SessionPermissionModePlan
	if apiErr := svc.SessionSetConfig(ctx, protocol.SessionSetConfigInput{
		Id:             ws.Id,
		PermissionMode: &planMode,
	}); apiErr != nil {
		t.Fatalf("SessionSetConfig: %v", apiErr)
	}
	updated, err := db.Session.Get(ctx, ws.Id)
	if err != nil || updated == nil || updated.Policy.PermissionMode != planMode {
		t.Fatalf("expected Session.Policy.PermissionMode=%q after SessionSetConfig, got %+v (err=%v)", planMode, updated, err)
	}
}

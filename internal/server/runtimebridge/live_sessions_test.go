package runtimebridge_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestNormalizeRuntimeAliasAndEnsureUserToolPath(t *testing.T) {
	runtimebridge.EnsureUserToolPath()
	for _, alias := range []string{"agy", "AGY", "acp:agy", "antigravity", "acp:antigravity"} {
		if got := svcagent.NormalizeRuntimeAlias(alias); got != "antigravity" {
			t.Fatalf("NormalizeRuntimeAlias(%q) = %q, want antigravity", alias, got)
		}
	}
	for _, alias := range []string{"dsh", "DSH", "acp:dsh", "deepseek", "acp:deepseek", "deepseek-harness"} {
		if got := svcagent.NormalizeRuntimeAlias(alias); got != "dsh" {
			t.Fatalf("NormalizeRuntimeAlias(%q) = %q, want dsh", alias, got)
		}
	}
	if got := svcagent.NormalizeRuntimeAlias("claude"); got != "claude" {
		t.Fatalf("NormalizeRuntimeAlias(claude) = %q, want claude", got)
	}
}

func invokeRPC[Out any](t *testing.T, ctx context.Context, inproc *gateway.InProcBridge, op string, req any) Out {
	t.Helper()
	var body json.RawMessage
	if req != nil {
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("marshal %s: %v", op, err)
		}
		body = raw
	}
	env := inproc.Call(ctx, op, body)
	if env.BizCode != uint32(protocol.BizCodeOk) {
		t.Fatalf("rpc %s failed: bizCode=%d msg=%s", op, env.BizCode, env.Message)
	}
	var out Out
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &out); err != nil {
			t.Fatalf("unmarshal %s: %v (raw=%s)", op, err, string(env.Data))
		}
	}
	return out
}

func TestLiveSessionStreamingMultiTurnPersistence(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	cfg := server.Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  false,
		TickCrons: false,
	}

	app, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// Register a deterministic multi-turn scripted runtime emitting thinking, tool call, text, and finish.
	script := oar.NewScript().
		Turn([]oar.Step{
			oar.StepThinking("checking workspace"),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:  oarcore.EventToolCallStarted,
				ID:    "tc-1",
				Name:  "Read",
				Input: json.RawMessage(`{"path":"README.md"}`),
			}),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:   oarcore.EventToolCallFinished,
				ID:     "tc-1",
				Name:   "Read",
				OK:     true,
				Output: "# core-gateway",
			}),
			oar.StepText("FIRST_TURN_"),
			oar.StepText("OK"),
		}).
		Turn([]oar.Step{
			oar.StepText("SECOND_TURN_OK"),
		})
	app.RuntimeBridge().RegisterRuntime(oar.NewScriptedRuntime("scripted-live", script))

	inproc := app.InProc()
	ws := invokeRPC[protocol.SessionWorkspace](t, ctx, inproc, protocol.EndpointSessionOpenWorkspace.Op(), protocol.SessionOpenWorkspaceInput{
		Runtime: "scripted-live",
		Cwd:     &home,
	})

	_ = invokeRPC[any](t, ctx, inproc, protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "run turn 1",
	})

	type idReq struct {
		ID string `json:"id"`
	}
	waitResting := func(wantSubstr string) []protocol.SessionEvent {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			sess := invokeRPC[protocol.Session](t, ctx, inproc, protocol.EndpointSessionGet.Op(), idReq{ID: ws.Id})
			if sess.Phase.Tag == protocol.PhaseKindResting {
				page := invokeRPC[protocol.SessionEventPage](t, ctx, inproc, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{Id: ws.Id})
				for _, ev := range page.Events {
					if ev.Type == protocol.SessionEventTypeAssistantMessage && strings.Contains(ev.Text, wantSubstr) {
						return page.Events
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		page := invokeRPC[protocol.SessionEventPage](t, ctx, inproc, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{Id: ws.Id})
		t.Fatalf("timed out waiting for resting + %q; events=%+v", wantSubstr, page.Events)
		return nil
	}

	events1 := waitResting("FIRST_TURN_OK")
	var sawThinking, sawToolCall, sawToolResult, sawRunEnd bool
	for _, ev := range events1 {
		switch ev.Type {
		case protocol.SessionEventTypeAssistantThinking:
			sawThinking = strings.Contains(ev.Text, "checking workspace")
		case protocol.SessionEventTypeToolCall:
			sawToolCall = ev.Tool != nil && *ev.Tool == "Read"
		case protocol.SessionEventTypeToolResult:
			sawToolResult = ev.Ok != nil && *ev.Ok
		case protocol.SessionEventTypeRunEnd:
			sawRunEnd = true
		}
	}
	if !sawThinking || !sawToolCall || !sawToolResult || !sawRunEnd {
		t.Fatalf("missing streamed events: thinking=%v toolCall=%v toolResult=%v runEnd=%v",
			sawThinking, sawToolCall, sawToolResult, sawRunEnd)
	}

	// Second turn reuses the same persistent live session.
	_ = invokeRPC[any](t, ctx, inproc, protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "run turn 2",
	})
	_ = waitResting("SECOND_TURN_OK")

	_ = invokeRPC[any](t, ctx, inproc, protocol.EndpointSessionCloseWorkspace.Op(), idReq{ID: ws.Id})
}

type gatedSession struct {
	oarcore.Session
	events      chan oarcore.Event
	promptGate  chan struct{}
	promptEnter chan struct{}
	failPrompt  atomic.Bool
	abortCount  atomic.Int32
	closed      atomic.Bool
	closeOnce   sync.Once
}

func newGatedSession() *gatedSession {
	return &gatedSession{
		events:      make(chan oarcore.Event, 32),
		promptEnter: make(chan struct{}, 8),
	}
}

func (s *gatedSession) ID() string                    { return "gated-sess" }
func (s *gatedSession) RuntimeID() string             { return "gated-rt" }
func (s *gatedSession) Status() oarcore.SessionStatus { return oarcore.StatusIdle }
func (s *gatedSession) ResumeID() *string             { return nil }
func (s *gatedSession) SessionTitle() *string         { return nil }
func (s *gatedSession) Events() <-chan oarcore.Event  { return s.events }
func (s *gatedSession) Dispose(_ context.Context) {
	s.closeOnce.Do(func() { s.closed.Store(true); close(s.events) })
}
func (s *gatedSession) Abort(_ context.Context) error { s.abortCount.Add(1); return nil }
func (s *gatedSession) Prompt(_ context.Context, _ []oarcore.ContentBlock) error {
	if s.failPrompt.Load() {
		return errors.New("prompt boom")
	}
	s.promptEnter <- struct{}{}
	return nil
}

type gatedRuntime struct {
	oarcore.Runtime
	sess *gatedSession
}

func (r *gatedRuntime) ID() string                         { return "gated-rt" }
func (r *gatedRuntime) DisplayName() string                { return "Gated" }
func (r *gatedRuntime) Capabilities() oarcore.Capabilities { return oarcore.Capabilities{Resume: true} }
func (r *gatedRuntime) ProbesStartAgent() bool             { return false }
func (r *gatedRuntime) Installation(_ context.Context) oarcore.Installation {
	return oarcore.Installation{Kind: oarcore.InstallAvailable, Path: "gated-rt"}
}
func (r *gatedRuntime) AccountUsage(_ context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{}, nil
}
func (r *gatedRuntime) ListModels(_ context.Context) ([]oarcore.ModelInfo, error) {
	return nil, nil
}
func (r *gatedRuntime) Open(_ context.Context, _ oarcore.SessionOptions) (oarcore.Session, error) {
	return r.sess, nil
}

func TestBridgeSendTurnConcurrentRejectAndCancelCleanup(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	cfg := server.Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}
	app, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	gs := newGatedSession()
	bridge := app.RuntimeBridge()
	bridge.RegisterRuntime(&gatedRuntime{sess: gs})

	openReq := svcagent.LiveSessionOpen{
		SessionID: "sess-concurrent",
		RuntimeID: "gated-rt",
		Cwd:       home,
	}

	// 1. Start turn 1 and wait until Prompt has been invoked.
	var turn1Text strings.Builder
	var turn1Mu sync.Mutex
	var turn1Finishes atomic.Int32
	turn1ErrCh := make(chan error, 1)
	go func() {
		turn1ErrCh <- bridge.SendTurn(ctx, svcagent.LiveTurnRequest{
			Open:   openReq,
			RunID:  "run-1",
			Prompt: "first",
		}, svcagent.LiveTurnSink{
			OnTextDelta: func(d string) {
				turn1Mu.Lock()
				turn1Text.WriteString(d)
				turn1Mu.Unlock()
			},
			OnTurnFinished: func(_ protocol.Outcome, _ string) {
				turn1Finishes.Add(1)
			},
		})
	}()

	select {
	case <-gs.promptEnter:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 1 Prompt")
	}

	// Emit a delta for turn 1.
	gs.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTextDelta, Text: "HELLO_"}}

	// 2. Concurrent turn 2 must be rejected immediately without disturbing turn 1.
	var turn2Text strings.Builder
	var turn2ErrMsg string
	var turn2Finishes atomic.Int32
	err2 := bridge.SendTurn(ctx, svcagent.LiveTurnRequest{
		Open:   openReq,
		RunID:  "run-2",
		Prompt: "second",
	}, svcagent.LiveTurnSink{
		OnTextDelta: func(d string) { turn2Text.WriteString(d) },
		OnError:     func(msg string) { turn2ErrMsg = msg },
		OnTurnFinished: func(_ protocol.Outcome, _ string) {
			turn2Finishes.Add(1)
		},
	})
	if err2 == nil || !strings.Contains(err2.Error(), "already has active turn") {
		t.Fatalf("expected concurrent SendTurn rejection, got %v", err2)
	}
	if turn2ErrMsg == "" || turn2Finishes.Load() != 1 {
		t.Fatalf("expected turn 2 error+finish callbacks once, got err=%q finishes=%d", turn2ErrMsg, turn2Finishes.Load())
	}

	// Complete turn 1 and verify no delta cross-talk.
	gs.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTextDelta, Text: "TURN1"}}
	gs.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}}

	select {
	case err1 := <-turn1ErrCh:
		if err1 != nil {
			t.Fatalf("turn 1 failed: %v", err1)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 1 completion")
	}
	turn1Mu.Lock()
	got1 := turn1Text.String()
	turn1Mu.Unlock()
	if got1 != "HELLO_TURN1" {
		t.Fatalf("turn 1 text = %q, want HELLO_TURN1", got1)
	}
	if turn2Text.String() != "" {
		t.Fatalf("turn 2 received leaked delta %q", turn2Text.String())
	}
	if turn1Finishes.Load() != 1 {
		t.Fatalf("turn 1 finish count = %d, want 1", turn1Finishes.Load())
	}

	// 3. Cancel turn 3 mid-flight; ms.active must be cleared so turn 4 can run.
	cancelCtx, cancel := context.WithCancel(ctx)
	var turn3Finishes atomic.Int32
	turn3ErrCh := make(chan error, 1)
	go func() {
		turn3ErrCh <- bridge.SendTurn(cancelCtx, svcagent.LiveTurnRequest{
			Open:   openReq,
			RunID:  "run-3",
			Prompt: "third",
		}, svcagent.LiveTurnSink{
			OnTurnFinished: func(_ protocol.Outcome, _ string) {
				turn3Finishes.Add(1)
			},
		})
	}()
	select {
	case <-gs.promptEnter:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 3 Prompt")
	}
	cancel()
	select {
	case err3 := <-turn3ErrCh:
		if !errors.Is(err3, context.Canceled) {
			t.Fatalf("turn 3 err = %v, want context.Canceled", err3)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled turn 3")
	}
	if turn3Finishes.Load() != 1 {
		t.Fatalf("turn 3 finish count = %d, want 1", turn3Finishes.Load())
	}

	// 4. Prompt error must also clear ms.active.
	gs.failPrompt.Store(true)
	err4 := bridge.SendTurn(ctx, svcagent.LiveTurnRequest{
		Open:   openReq,
		RunID:  "run-4",
		Prompt: "fourth",
	}, svcagent.LiveTurnSink{})
	if err4 == nil || !strings.Contains(err4.Error(), "prompt boom") {
		t.Fatalf("turn 4 err = %v, want prompt boom", err4)
	}
	gs.failPrompt.Store(false)

	// 5. Subsequent turn 5 succeeds cleanly on the same session.
	turn5ErrCh := make(chan error, 1)
	go func() {
		turn5ErrCh <- bridge.SendTurn(ctx, svcagent.LiveTurnRequest{
			Open:   openReq,
			RunID:  "run-5",
			Prompt: "fifth",
		}, svcagent.LiveTurnSink{})
	}()
	select {
	case <-gs.promptEnter:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 5 Prompt")
	}
	gs.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}}
	select {
	case err5 := <-turn5ErrCh:
		if err5 != nil {
			t.Fatalf("turn 5 failed: %v", err5)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 5 completion")
	}

	_ = bridge.CloseSession(ctx, openReq.SessionID)
}

type resumableFakeSession struct {
	oarcore.Session
	oarcore.SessionInspector
	id        string
	runtimeID string
	events    chan oarcore.Event

	mu        sync.Mutex
	resumeID  *string
	title     *string
	replyText string
	lateTitle string
	closed    bool
	closeOnce sync.Once
}

func newResumableFakeSession(id, runtimeID, replyText, lateTitle string) *resumableFakeSession {
	rid := id
	return &resumableFakeSession{
		id:        id,
		runtimeID: runtimeID,
		events:    make(chan oarcore.Event, 16),
		resumeID:  &rid,
		replyText: replyText,
		lateTitle: lateTitle,
	}
}

func (s *resumableFakeSession) ID() string                    { return s.id }
func (s *resumableFakeSession) RuntimeID() string             { return s.runtimeID }
func (s *resumableFakeSession) Status() oarcore.SessionStatus { return oarcore.StatusIdle }
func (s *resumableFakeSession) Events() <-chan oarcore.Event  { return s.events }
func (s *resumableFakeSession) ResumeID() *string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resumeID == nil {
		return nil
	}
	v := *s.resumeID
	return &v
}
func (s *resumableFakeSession) SessionTitle() *string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.title == nil {
		return nil
	}
	v := *s.title
	return &v
}
func (s *resumableFakeSession) Dispose(_ context.Context) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.events)
	})
}
func (s *resumableFakeSession) Abort(_ context.Context) error { return nil }
func (s *resumableFakeSession) Prompt(_ context.Context, _ []oarcore.ContentBlock) error {
	go func() {
		s.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTextDelta, Text: s.replyText}}
		s.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}}
		if s.lateTitle != "" {
			time.Sleep(150 * time.Millisecond)
			s.mu.Lock()
			t := s.lateTitle
			s.title = &t
			s.mu.Unlock()
		}
	}()
	return nil
}

type resumableFakeRuntime struct {
	oarcore.Runtime
	id string

	mu            sync.Mutex
	openCalls     []oarcore.SessionOptions
	rejectResumes map[string]bool
	nextSeq       int
	lateTitle     string
	replyText     string
}

func (r *resumableFakeRuntime) ID() string          { return r.id }
func (r *resumableFakeRuntime) DisplayName() string { return "ResumableFake" }
func (r *resumableFakeRuntime) Capabilities() oarcore.Capabilities {
	return oarcore.Capabilities{Resume: true}
}
func (r *resumableFakeRuntime) ProbesStartAgent() bool { return false }
func (r *resumableFakeRuntime) Installation(_ context.Context) oarcore.Installation {
	return oarcore.Installation{Kind: oarcore.InstallAvailable, Path: r.id}
}
func (r *resumableFakeRuntime) AccountUsage(_ context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{}, nil
}
func (r *resumableFakeRuntime) ListModels(_ context.Context) ([]oarcore.ModelInfo, error) {
	return nil, nil
}
func (r *resumableFakeRuntime) Open(_ context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	r.mu.Lock()
	r.openCalls = append(r.openCalls, opts)
	if opts.Resume != nil && r.rejectResumes[*opts.Resume] {
		r.mu.Unlock()
		return nil, oarcore.RejectedError("session_not_found: stale conversation")
	}
	var convID string
	if opts.Resume != nil && *opts.Resume != "" {
		convID = *opts.Resume
	} else {
		r.nextSeq++
		convID = "conv-upstream-" + string(rune('0'+r.nextSeq))
	}
	reply := r.replyText
	late := r.lateTitle
	r.mu.Unlock()
	return newResumableFakeSession(convID, r.id, reply, late), nil
}

func TestLiveSessionPersistsResumeIDAndTitleAcrossServerRestart(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	cfg := server.Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  false,
		TickCrons: false,
	}

	type idReq struct {
		ID string `json:"id"`
	}
	waitTurnReply := func(inproc *gateway.InProcBridge, sid, wantSubstr string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			sess := invokeRPC[protocol.Session](t, ctx, inproc, protocol.EndpointSessionGet.Op(), idReq{ID: sid})
			if sess.Phase.Tag == protocol.PhaseKindResting {
				page := invokeRPC[protocol.SessionEventPage](t, ctx, inproc, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{Id: sid})
				for _, ev := range page.Events {
					if ev.Type == protocol.SessionEventTypeAssistantMessage && strings.Contains(ev.Text, wantSubstr) {
						return
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for resting reply containing %q", wantSubstr)
	}

	// Boot #1: open workspace session, run turn 1, receive prompt-derived title and async runtime title.
	app1, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides #1: %v", err)
	}
	rt1 := &resumableFakeRuntime{
		id:        "resumable-live",
		replyText: "TURN1_REPLY",
		lateTitle: "Fix ChatUI Restart Continuity",
	}
	app1.RuntimeBridge().RegisterRuntime(rt1)

	ws := invokeRPC[protocol.SessionWorkspace](t, ctx, app1.InProc(), protocol.EndpointSessionOpenWorkspace.Op(), protocol.SessionOpenWorkspaceInput{
		Runtime: "resumable-live",
		Cwd:     &home,
	})
	_ = invokeRPC[any](t, ctx, app1.InProc(), protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "排查一下重启 chatui 之后为什么没有沿着上次继续聊天",
	})

	// Immediately after SessionSend, session name must already reflect the first prompt fallback.
	afterSend := invokeRPC[protocol.Session](t, ctx, app1.InProc(), protocol.EndpointSessionGet.Op(), idReq{ID: ws.Id})
	if !strings.Contains(afterSend.Name, "排查一下重启") {
		t.Fatalf("expected prompt-derived fallback title immediately after send, got %q", afterSend.Name)
	}

	waitTurnReply(app1.InProc(), ws.Id, "TURN1_REPLY")

	// Wait for post-turn async runtime title to upgrade session.Name + SessionConfig.Title.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur := invokeRPC[protocol.Session](t, ctx, app1.InProc(), protocol.EndpointSessionGet.Op(), idReq{ID: ws.Id})
		if cur.Name == "Fix ChatUI Restart Continuity" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	cur := invokeRPC[protocol.Session](t, ctx, app1.InProc(), protocol.EndpointSessionGet.Op(), idReq{ID: ws.Id})
	if cur.Name != "Fix ChatUI Restart Continuity" {
		t.Fatalf("expected runtime title to upgrade session name, got %q", cur.Name)
	}
	extra1, err := app1.SQL().Session.RuntimeRef(ctx, ws.Id)
	if err != nil || extra1 == nil || extra1.AgentSession == nil || *extra1.AgentSession != "conv-upstream-1" {
		t.Fatalf("expected persisted agent_session conv-upstream-1, got %+v (err=%v)", extra1, err)
	}
	if err := app1.Close(ctx); err != nil {
		t.Fatalf("app1.Close: %v", err)
	}

	// Boot #2 on the same home directory: turn 2 must pass opts.Resume == "conv-upstream-1".
	app2, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides #2: %v", err)
	}
	rt2 := &resumableFakeRuntime{
		id:        "resumable-live",
		replyText: "TURN2_RESUMED",
	}
	app2.RuntimeBridge().RegisterRuntime(rt2)

	_ = invokeRPC[any](t, ctx, app2.InProc(), protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "继续刚才的话题",
	})
	waitTurnReply(app2.InProc(), ws.Id, "TURN2_RESUMED")

	rt2.mu.Lock()
	calls2 := append([]oarcore.SessionOptions(nil), rt2.openCalls...)
	rt2.mu.Unlock()
	if len(calls2) != 1 || calls2[0].Resume == nil || *calls2[0].Resume != "conv-upstream-1" {
		t.Fatalf("expected restart turn 2 to open with Resume=conv-upstream-1, got calls=%+v", calls2)
	}
	if err := app2.Close(ctx); err != nil {
		t.Fatalf("app2.Close: %v", err)
	}

	// Boot #3: simulate upstream session_not_found on stale ResumeID -> must fallback cleanly and persist new ResumeID.
	app3, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides #3: %v", err)
	}
	defer func() { _ = app3.Close(ctx) }()
	rt3 := &resumableFakeRuntime{
		id:            "resumable-live",
		replyText:     "TURN3_FRESH_FALLBACK",
		rejectResumes: map[string]bool{"conv-upstream-1": true},
		nextSeq:       1,
	}
	app3.RuntimeBridge().RegisterRuntime(rt3)

	_ = invokeRPC[any](t, ctx, app3.InProc(), protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "fallback when upstream conversation disappeared",
	})
	waitTurnReply(app3.InProc(), ws.Id, "TURN3_FRESH_FALLBACK")

	rt3.mu.Lock()
	calls3 := append([]oarcore.SessionOptions(nil), rt3.openCalls...)
	rt3.mu.Unlock()
	if len(calls3) != 2 || calls3[0].Resume == nil || *calls3[0].Resume != "conv-upstream-1" || calls3[1].Resume != nil {
		t.Fatalf("expected resume attempt then fresh fallback, got calls=%+v", calls3)
	}
	extra3, err := app3.SQL().Session.RuntimeRef(ctx, ws.Id)
	if err != nil || extra3 == nil || extra3.AgentSession == nil || *extra3.AgentSession != "conv-upstream-2" {
		t.Fatalf("expected updated agent_session conv-upstream-2 after fallback, got %+v (err=%v)", extra3, err)
	}
}

type stubVivianClient struct {
	reply string
}

func (c stubVivianClient) Complete(_ context.Context, _ *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	if on != nil {
		on(ai.Delta{Kind: ai.DeltaText, Text: c.reply})
	}
	return &ai.Completion{
		Message: ai.AssistantMessage(c.reply),
		Finish:  ai.FinishReason{Kind: ai.FinishStop},
		Usage:   ai.Usage{Input: 12, Output: 6},
	}, nil
}

func TestBridgeVivianDurableSchedulerExecutesTurnsAndFailsFastWithoutKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Real OpenBridge must start Vivian's durable scheduler (via Recover) and
	//    register its standard extensions so turns complete instead of hanging in prepare.
	home1 := t.TempDir()
	b1, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home: home1,
	})
	if err != nil {
		t.Fatalf("OpenBridge #1: %v", err)
	}
	defer func() { _ = b1.Close(context.Background()) }()

	exts := b1.Execution.Harness.ExtensionNames()
	for _, want := range []string{"governance", "budget", "todo", "codemode"} {
		if !slices.Contains(exts, want) {
			t.Fatalf("expected standard Vivian extension %q registered on bridge harness, got %v", want, exts)
		}
	}

	b1.Vivian().WithClient(stubVivianClient{reply: "你好，我是 Vivian！"})
	var gotText strings.Builder
	var gotOutcome protocol.Outcome
	var gotErr string
	if err := b1.SendTurn(ctx, svcagent.LiveTurnRequest{
		Open: svcagent.LiveSessionOpen{
			SessionID: "sess-vivian-ok",
			RuntimeID: "vivian",
			Cwd:       home1,
		},
		RunID:  "run-vivian-ok",
		Prompt: "你好",
	}, svcagent.LiveTurnSink{
		OnTextDelta:    func(d string) { gotText.WriteString(d) },
		OnError:        func(msg string) { gotErr = msg },
		OnTurnFinished: func(o protocol.Outcome, _ string) { gotOutcome = o },
	}); err != nil {
		t.Fatalf("SendTurn vivian ok failed: %v", err)
	}
	if gotOutcome != protocol.OutcomeCompleted || gotErr != "" || !strings.Contains(gotText.String(), "你好，我是 Vivian") {
		t.Fatalf("unexpected vivian turn result: outcome=%q err=%q text=%q", gotOutcome, gotErr, gotText.String())
	}

	// 2. Without an API key, Vivian must fail fast (not hang forever in prepare).
	home2 := t.TempDir()
	b2, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home:      home2,
		KeySource: func() string { return "" },
	})
	if err != nil {
		t.Fatalf("OpenBridge #2: %v", err)
	}
	defer func() { _ = b2.Close(context.Background()) }()

	var noKeyOutcome protocol.Outcome
	var noKeyErr string
	if err := b2.SendTurn(ctx, svcagent.LiveTurnRequest{
		Open: svcagent.LiveSessionOpen{
			SessionID: "sess-vivian-nokey",
			RuntimeID: "vivian",
			Cwd:       home2,
		},
		RunID:  "run-vivian-nokey",
		Prompt: "hello without key",
	}, svcagent.LiveTurnSink{
		OnError:        func(msg string) { noKeyErr = msg },
		OnTurnFinished: func(o protocol.Outcome, _ string) { noKeyOutcome = o },
	}); err != nil {
		t.Fatalf("SendTurn vivian nokey returned transport error: %v", err)
	}
	if noKeyOutcome != protocol.OutcomeFailed || noKeyErr == "" {
		t.Fatalf("expected fast OutcomeFailed + error when key is missing, got outcome=%q err=%q", noKeyOutcome, noKeyErr)
	}
}

func TestProviderUpdateDeepSeekKeyRefreshesVivianRuntimeAvailability(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	home := t.TempDir()
	app, err := server.CreateAppWithOverrides(ctx, server.Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  false,
		TickCrons: false,
	}, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(context.Background()) }()

	findVivian := func() protocol.RuntimeInfo {
		t.Helper()
		list := invokeRPC[[]protocol.RuntimeInfo](t, ctx, app.InProc(), protocol.EndpointRuntimeList.Op(), nil)
		for _, rt := range list {
			if rt.Id == "vivian" {
				return rt
			}
		}
		t.Fatalf("vivian runtime not found in runtime.list")
		return protocol.RuntimeInfo{}
	}

	// Probe vivian with no DeepSeek key configured -> unsupported.
	refreshed := invokeRPC[protocol.RuntimeInfo](t, ctx, app.InProc(), protocol.EndpointRuntimeRefresh.Op(), protocol.RuntimeRefreshInput{Id: "vivian"})
	if refreshed.Installation.Status != protocol.InstallationStatusUnsupported {
		t.Fatalf("expected initial vivian status unsupported, got %q", refreshed.Installation.Status)
	}
	if st := findVivian().Installation.Status; st != protocol.InstallationStatusUnsupported {
		t.Fatalf("expected cached vivian status unsupported, got %q", st)
	}

	// Updating DeepSeek connection via provider.update must immediately flip vivian to available.
	ps := invokeRPC[protocol.ProviderStatus](t, ctx, app.InProc(), protocol.EndpointProviderGet.Op(), nil)
	dsKey := "sk-deepseek-from-provider-ui-7890"
	_ = invokeRPC[protocol.ProviderStatus](t, ctx, app.InProc(), protocol.EndpointProviderUpdate.Op(), protocol.ProviderUpdate{
		Revision: ps.Revision,
		Connections: []protocol.ProviderConnectionUpdate{
			{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &dsKey}},
		},
	})
	if st := findVivian().Installation.Status; st != protocol.InstallationStatusAvailable {
		t.Fatalf("expected vivian status available immediately after provider.update, got %q", st)
	}
}

func TestBridgeSteerSessionSupportedAndUnsupported(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	bridge, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home:     t.TempDir(),
		FakeMode: true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(context.Background()) }()

	// 1. Unknown session returns (false, nil).
	if ok, steerErr := bridge.SteerSession(ctx, "missing-sess", "hello"); steerErr != nil || ok {
		t.Fatalf("expected (false, nil) for unknown session, got (%v, %v)", ok, steerErr)
	}

	// 2. Active session on a Steer-capable runtime steers live mid-turn.
	slowScript := oar.NewScript().Turn([]oar.Step{
		oar.StepThinking("working"),
		oar.StepSleepMs(180),
		oar.StepText("done"),
	})
	bridge.Registry.Register(oar.NewScriptedRuntime("steer-rt", slowScript).WithCapabilities(oarcore.Capabilities{Steer: true}))

	turnStarted := make(chan struct{})
	turnDone := make(chan error, 1)
	go func() {
		turnDone <- bridge.SendTurn(ctx, svcagent.LiveTurnRequest{
			Open: svcagent.LiveSessionOpen{
				SessionID: "sess-steer-1",
				RuntimeID: "steer-rt",
				Cwd:       t.TempDir(),
			},
			RunID:  "run-steer-1",
			Prompt: "start long task",
		}, svcagent.LiveTurnSink{
			OnThinkingDelta: func(_ string) {
				select {
				case <-turnStarted:
				default:
					close(turnStarted)
				}
			},
		})
	}()

	select {
	case <-turnStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for scripted turn to start")
	}

	steered, steerErr := bridge.SteerSession(ctx, "sess-steer-1", "pivot to plan B")
	if steerErr != nil || !steered {
		t.Fatalf("expected active steer-capable session SteerSession=(true, nil), got (%v, %v)", steered, steerErr)
	}

	if err := <-turnDone; err != nil {
		t.Fatalf("SendTurn failed: %v", err)
	}

	// 3. Once idle after turn completion, SteerSession returns (false, nil).
	steeredAfter, steerErrAfter := bridge.SteerSession(ctx, "sess-steer-1", "late message")
	if steerErrAfter != nil || steeredAfter {
		t.Fatalf("expected idle session SteerSession=(false, nil), got (%v, %v)", steeredAfter, steerErrAfter)
	}

	// 4. Runtime without Steer capability returns (false, nil) even during an active turn.
	bridge.Registry.Register(oar.NewScriptedRuntime("nosteer-rt", slowScript).WithCapabilities(oarcore.Capabilities{Steer: false}))

	noSteerStarted := make(chan struct{})
	noSteerDone := make(chan error, 1)
	go func() {
		noSteerDone <- bridge.SendTurn(ctx, svcagent.LiveTurnRequest{
			Open: svcagent.LiveSessionOpen{
				SessionID: "sess-nosteer-1",
				RuntimeID: "nosteer-rt",
				Cwd:       t.TempDir(),
			},
			RunID:  "run-nosteer-1",
			Prompt: "start task",
		}, svcagent.LiveTurnSink{
			OnThinkingDelta: func(_ string) {
				select {
				case <-noSteerStarted:
				default:
					close(noSteerStarted)
				}
			},
		})
	}()
	select {
	case <-noSteerStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for nosteer turn to start")
	}
	okNoSteer, errNoSteer := bridge.SteerSession(ctx, "sess-nosteer-1", "try steer")
	if errNoSteer != nil || okNoSteer {
		t.Fatalf("expected Steer:false runtime to return (false, nil), got (%v, %v)", okNoSteer, errNoSteer)
	}
	if err := <-noSteerDone; err != nil {
		t.Fatalf("noSteer SendTurn failed: %v", err)
	}
}

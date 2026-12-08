package runtimebridge_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/domains"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	"vibevalley.dev/vibevalley/kit/oar"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

func TestNormalizeRuntimeAliasAndEnsureUserToolPath(t *testing.T) {
	runtimebridge.EnsureUserToolPath()
	for _, alias := range []string{"agy", "AGY", "acp:agy", "antigravity", "acp:antigravity"} {
		if got := domains.NormalizeRuntimeAlias(alias); got != "antigravity" {
			t.Fatalf("NormalizeRuntimeAlias(%q) = %q, want antigravity", alias, got)
		}
	}
	if got := domains.NormalizeRuntimeAlias("claude"); got != "claude" {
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
	app.RuntimeBridge().Registry.Register(oar.NewScriptedRuntime("scripted-live", script))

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

func (s *gatedSession) ID() string                     { return "gated-sess" }
func (s *gatedSession) RuntimeID() string              { return "gated-rt" }
func (s *gatedSession) Status() oarcore.SessionStatus  { return oarcore.StatusIdle }
func (s *gatedSession) Events() <-chan oarcore.Event   { return s.events }
func (s *gatedSession) Dispose(_ context.Context)      { s.closeOnce.Do(func() { s.closed.Store(true); close(s.events) }) }
func (s *gatedSession) Abort(_ context.Context) error  { s.abortCount.Add(1); return nil }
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

func (r *gatedRuntime) ID() string          { return "gated-rt" }
func (r *gatedRuntime) DisplayName() string { return "Gated" }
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
		FakeMode:  false,
		TickCrons: false,
	}
	app, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	gs := newGatedSession()
	bridge := app.RuntimeBridge()
	bridge.Registry.Register(&gatedRuntime{sess: gs})

	openReq := domains.LiveSessionOpen{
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
		turn1ErrCh <- bridge.SendTurn(ctx, domains.LiveTurnRequest{
			Open:   openReq,
			RunID:  "run-1",
			Prompt: "first",
		}, domains.LiveTurnSink{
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
	err2 := bridge.SendTurn(ctx, domains.LiveTurnRequest{
		Open:   openReq,
		RunID:  "run-2",
		Prompt: "second",
	}, domains.LiveTurnSink{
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
		turn3ErrCh <- bridge.SendTurn(cancelCtx, domains.LiveTurnRequest{
			Open:   openReq,
			RunID:  "run-3",
			Prompt: "third",
		}, domains.LiveTurnSink{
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
	err4 := bridge.SendTurn(ctx, domains.LiveTurnRequest{
		Open:   openReq,
		RunID:  "run-4",
		Prompt: "fourth",
	}, domains.LiveTurnSink{})
	if err4 == nil || !strings.Contains(err4.Error(), "prompt boom") {
		t.Fatalf("turn 4 err = %v, want prompt boom", err4)
	}
	gs.failPrompt.Store(false)

	// 5. Subsequent turn 5 succeeds cleanly on the same session.
	turn5ErrCh := make(chan error, 1)
	go func() {
		turn5ErrCh <- bridge.SendTurn(ctx, domains.LiveTurnRequest{
			Open:   openReq,
			RunID:  "run-5",
			Prompt: "fifth",
		}, domains.LiveTurnSink{})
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

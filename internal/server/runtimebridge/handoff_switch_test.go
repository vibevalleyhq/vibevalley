package runtimebridge_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestInSessionRuntimeSwitchEndToEndHandoff(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	app, err := server.CreateAppWithOverrides(ctx, server.Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  false,
		TickCrons: false,
	}, server.TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	var mu sync.Mutex
	var alphaPrompts, betaPrompts []string

	alphaScript := oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		mu.Lock()
		alphaPrompts = append(alphaPrompts, ask.Prompt)
		mu.Unlock()
		return []oar.Step{
			oar.StepText("ALPHA_ANSWER: root cause is nil pointer in handler.go"),
		}, nil
	})
	betaScript := oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		mu.Lock()
		betaPrompts = append(betaPrompts, ask.Prompt)
		mu.Unlock()
		return []oar.Step{
			oar.StepText("BETA_ANSWER: patched handler.go using handoff context"),
		}, nil
	})

	app.RuntimeBridge().RegisterRuntime(oar.NewScriptedRuntime("rt-alpha", alphaScript).WithCapabilities(oarcore.Capabilities{Resume: true}))
	app.RuntimeBridge().RegisterRuntime(oar.NewScriptedRuntime("rt-beta", betaScript).WithCapabilities(oarcore.Capabilities{Resume: true}))

	inproc := app.InProc()
	ws := invokeRPC[protocol.SessionWorkspace](t, ctx, inproc, protocol.EndpointSessionOpenWorkspace.Op(), protocol.SessionOpenWorkspaceInput{
		Runtime: "rt-alpha",
		Cwd:     &home,
	})

	// 1. Send Turn 1 on rt-alpha.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "Diagnose the crash in handler.go",
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	// 2. Switch runtime in-place on the SAME session to rt-beta via session.setConfig.
	betaID := "rt-beta"
	switchedWS := invokeRPC[protocol.SessionWorkspace](t, ctx, inproc, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
		Id:      ws.Id,
		Runtime: &betaID,
	})
	if switchedWS.Session.Runtime != "rt-beta" {
		t.Fatalf("switchedWS.Session.Runtime = %q, want rt-beta", switchedWS.Session.Runtime)
	}

	// 3. Send Turn 2 on rt-beta: must receive <session_handoff> containing Turn 1's diagnosis,
	//    while persisted user/message event stays clean.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "Apply the fix now",
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	// 4. Send Turn 3 on rt-beta: same epoch resumes natively, so <session_handoff> must NOT be repeated.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "Verify nothing else broke",
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	mu.Lock()
	gotAlpha := append([]string(nil), alphaPrompts...)
	gotBeta := append([]string(nil), betaPrompts...)
	mu.Unlock()

	if len(gotAlpha) != 1 || strings.Contains(gotAlpha[0], "<session_handoff") {
		t.Fatalf("unexpected alpha prompts: %+v", gotAlpha)
	}
	if len(gotBeta) != 2 {
		t.Fatalf("expected 2 beta turns, got %d: %+v", len(gotBeta), gotBeta)
	}
	if !strings.Contains(gotBeta[0], `<session_handoff runtime="rt-beta">`) ||
		!strings.Contains(gotBeta[0], "Diagnose the crash in handler.go") ||
		!strings.Contains(gotBeta[0], "ALPHA_ANSWER: root cause is nil pointer in handler.go") ||
		!strings.HasSuffix(gotBeta[0], "Apply the fix now") {
		t.Fatalf("expected first beta turn to carry structured handoff prelude + prompt, got:\n%s", gotBeta[0])
	}
	if strings.Contains(gotBeta[1], "<session_handoff") || gotBeta[1] != "Verify nothing else broke" {
		t.Fatalf("expected second beta turn on active beta session not to repeat handoff prelude, got:\n%s", gotBeta[1])
	}

	// 5. Verify canonical timeline events in SQLite: clean user messages + switch notice + both assistant replies.
	page := invokeRPC[protocol.SessionEventPage](t, ctx, inproc, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id: ws.Id,
	})
	var userTexts []string
	var sawSwitchNotice bool
	for _, ev := range page.Events {
		if ev.Type == protocol.SessionEventTypeUserMessage {
			userTexts = append(userTexts, ev.Text)
		}
		if ev.Type == protocol.SessionEventTypeHookNotice && strings.Contains(ev.Text, "rt-alpha") && strings.Contains(ev.Text, "rt-beta") {
			sawSwitchNotice = true
		}
	}
	if !sawSwitchNotice {
		t.Fatalf("expected runtime switch notice event in timeline, got %+v", page.Events)
	}
	if len(userTexts) != 3 || userTexts[1] != "Apply the fix now" {
		t.Fatalf("expected persisted user/message events to stay clean without raw handoff dump, got %+v", userTexts)
	}
}

func waitForSessionRestingRPC(t *testing.T, ctx context.Context, inproc *gateway.InProcBridge, sessionID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw := json.RawMessage(`{"id":"` + sessionID + `"}`)
		env := inproc.Call(ctx, protocol.EndpointSessionGet.Op(), raw)
		if env.BizCode == uint32(protocol.BizCodeOk) && strings.Contains(string(env.Data), `"resting"`) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for session %s to reach resting", sessionID)
}

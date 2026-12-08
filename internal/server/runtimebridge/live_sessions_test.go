package runtimebridge_test

import (
	"context"
	"encoding/json"
	"strings"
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

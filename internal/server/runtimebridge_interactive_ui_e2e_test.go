package server_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/pkg/genui"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestInteractiveUISessionCapabilityReconciliationAndStreamPersistence(t *testing.T) {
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

	type capturedTurn struct {
		prompt    string
		appendSys string
	}
	var mu sync.Mutex
	var captured []capturedTurn

	const uiBlock = "```ui\n" +
		`import { useState, Card, Slider, Metric, Progress, Tabs, Tab, Chart, Table, Diff } from "vv:ui";` + "\n" +
		`export default function CIPlan() {` + "\n" +
		`  const [n, setN] = useState(3);` + "\n" +
		`  const [tab, setTab] = useState("compare");` + "\n" +
		`  const [cache, setCache] = useState(false);` + "\n" +
		`  const mins = 2 + 2 * Math.ceil(12 / n);` + "\n" +
		`  return (` + "\n" +
		`    <Card title="CI Sizing">` + "\n" +
		`      <Slider label="Workers" value={n} min={1} max={6} step={1} unit="cores" onChange={setN} />` + "\n" +
		`      <Metric label="Minutes" value={String(mins)} />` + "\n" +
		`      <Progress label="Capacity" value={n} max={6} />` + "\n" +
		`      <Tabs active={tab} onChange={setTab}>` + "\n" +
		`        <Tab id="compare" label="Compare">` + "\n" +
		`          <Chart spec={{ type: "bar", categories: ["Serial", "Parallel"], series: [{ name: "Minutes", data: [26, mins] }] }} />` + "\n" +
		`          <Table columns={["Choice", "Workers"]} rows={[["Parallel", String(n)]]} />` + "\n" +
		`        </Tab>` + "\n" +
		`        <Tab id="review" label="Review">` + "\n" +
		`          <Diff label="Cache" before="cache: false" after="cache: true" checked={cache} onChange={setCache} />` + "\n" +
		`        </Tab>` + "\n" +
		`      </Tabs>` + "\n" +
		`    </Card>` + "\n" +
		`  );` + "\n" +
		`}` + "\n```"

	script := oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		var sys string
		if ask.AppendSystemPrompt != nil {
			sys = *ask.AppendSystemPrompt
		}
		mu.Lock()
		captured = append(captured, capturedTurn{prompt: ask.Prompt, appendSys: sys})
		turnNum := len(captured)
		mu.Unlock()
		if turnNum == 2 {
			// Stream the interactive UI fence across multiple deltas.
			mid := len(uiBlock) / 2
			return []oar.Step{
				oar.StepText("Conclusion first.\n\n"),
				oar.StepText(uiBlock[:mid]),
				oar.StepText(uiBlock[mid:]),
				oar.StepText("\n\nChoose above."),
			}, nil
		}
		return []oar.Step{oar.StepText("Plain markdown reply.")}, nil
	})

	app.RuntimeBridge().RegisterRuntime(
		oar.NewScriptedRuntime("rt-interactive", script).WithCapabilities(oarcore.Capabilities{Resume: true}),
	)

	inproc := app.InProc()
	ws := invokeRPC[protocol.SessionWorkspace](t, ctx, inproc, protocol.OpSessionOpenWorkspace.Op(), protocol.SessionOpenWorkspaceInput{
		Runtime: "rt-interactive",
		Cwd:     &home,
	})

	// Turn 1: non-interactive client (InteractiveUI=false) -> must NOT receive interactive instructions.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.OpSessionSend.Op(), protocol.SessionSendInput{
		Id:            ws.Id,
		Text:          "Turn 1 from CLI",
		InteractiveUI: false,
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	// Turn 2: desktop client on SAME session (InteractiveUI=true) -> must reconcile & deliver interactiveInstructions.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.OpSessionSend.Op(), protocol.SessionSendInput{
		Id:            ws.Id,
		Text:          "Compare parallel CI plans",
		InteractiveUI: true,
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	// Turn 3: non-interactive client on SAME session (InteractiveUI=false) -> must drop interactiveInstructions.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.OpSessionSend.Op(), protocol.SessionSendInput{
		Id:            ws.Id,
		Text:          "Turn 3 from Mobile",
		InteractiveUI: false,
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	mu.Lock()
	got := append([]capturedTurn(nil), captured...)
	mu.Unlock()

	if len(got) != 3 {
		t.Fatalf("expected 3 turns, got %d", len(got))
	}
	if strings.Contains(got[0].appendSys, "```ui") {
		t.Fatalf("turn 1 (InteractiveUI=false) unexpectedly received interactive instructions: %q", got[0].appendSys)
	}
	if !strings.Contains(got[1].appendSys, "```ui") || !strings.Contains(got[1].appendSys, "<Slider") {
		t.Fatalf("turn 2 (InteractiveUI=true) missing interactive instructions after session reconciliation: %q", got[1].appendSys)
	}
	if strings.Contains(got[2].appendSys, "```ui") {
		t.Fatalf("turn 3 (InteractiveUI=false) leaked interactive instructions from turn 2: %q", got[2].appendSys)
	}

	// Verify persisted Turn 2 assistant event compiles cleanly through pkg/genui.ComponentStream.
	page := invokeRPC[protocol.SessionEventPage](t, ctx, inproc, protocol.OpSessionEventList.Op(), protocol.SessionEventListInput{
		Id: ws.Id,
	})
	var foundUI string
	for _, ev := range page.Events {
		if ev.Type == protocol.SessionEventTypeAssistantMessage && strings.Contains(ev.Text, "```ui") {
			foundUI = ev.Text
			break
		}
	}
	if foundUI == "" {
		t.Fatalf("expected persisted assistant message with ui fence, got %+v", page.Events)
	}
	_, tail, ok := strings.Cut(foundUI, "```ui\n")
	body, _, closed := strings.Cut(tail, "\n```")
	if !ok || !closed {
		t.Fatalf("malformed persisted ui fence: %q", foundUI)
	}
	out, fault := genui.Eval(ctx, body, nil, genui.Context{}, genui.DefaultLimits())
	if fault != nil || out == nil || out.Tree.Kind != "card" {
		t.Fatalf("persisted TSX ui block failed Eval: out=%+v fault=%v", out, fault)
	}
}

type refusingOptionsRuntime struct {
	oarcore.Runtime
	refused []oarcore.RefusableOption
}

func (r refusingOptionsRuntime) RefusedOptions() []oarcore.RefusableOption { return r.refused }

func TestInteractiveUIRefusedSystemPromptFallbackOnCapabilitySwitch(t *testing.T) {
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
	var prompts []string
	script := oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		mu.Lock()
		prompts = append(prompts, ask.Prompt)
		mu.Unlock()
		return []oar.Step{oar.StepText("ok")}, nil
	})
	// Simulate a runtime like DSH that refuses OptAppendSystemPrompt but supports Resume.
	app.RuntimeBridge().RegisterRuntime(refusingOptionsRuntime{
		Runtime: oar.NewScriptedRuntime("rt-refuse-sys", script).WithCapabilities(oarcore.Capabilities{Resume: true}),
		refused: []oarcore.RefusableOption{oarcore.OptAppendSystemPrompt},
	})

	inproc := app.InProc()
	ws := invokeRPC[protocol.SessionWorkspace](t, ctx, inproc, protocol.OpSessionOpenWorkspace.Op(), protocol.SessionOpenWorkspaceInput{
		Runtime: "rt-refuse-sys",
		Cwd:     &home,
	})

	// Turn 1: non-interactive.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.OpSessionSend.Op(), protocol.SessionSendInput{
		Id:            ws.Id,
		Text:          "first plain turn",
		InteractiveUI: false,
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	// Turn 2: desktop InteractiveUI=true on resumed session -> must inline <system_context> with ui instructions.
	_ = invokeRPC[protocol.Session](t, ctx, inproc, protocol.OpSessionSend.Op(), protocol.SessionSendInput{
		Id:            ws.Id,
		Text:          "second interactive turn",
		InteractiveUI: true,
	})
	waitForSessionRestingRPC(t, ctx, inproc, ws.Id)

	mu.Lock()
	got := append([]string(nil), prompts...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("expected 2 prompts, got %d", len(got))
	}
	if strings.Contains(got[0], "<system_context>") {
		t.Fatalf("turn 1 should not inline system_context, got %q", got[0])
	}
	if !strings.Contains(got[1], "<system_context>") || !strings.Contains(got[1], "```ui") {
		t.Fatalf("turn 2 expected inlined <system_context> with interactive instructions on resumed refused-option runtime, got %q", got[1])
	}
}

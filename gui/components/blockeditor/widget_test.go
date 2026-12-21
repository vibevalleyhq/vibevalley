package blockeditor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/js"
)

func TestVvWidgetSandboxDeterminismInteractionAndFaults(t *testing.T) {
	ctx := context.Background()
	ctxInfo := BuildContext(`{"step":2}`, `{"note":{"id":"n1"}}`, false, false)

	src := `
export function render(state, ctx) {
  const count = state.get("count", 10);
  const step = (ctx.props && ctx.props.step) || 1;
  return vv.ui.Card({ title: "Counter", subtitle: "now=" + Date.now() }, [
    vv.ui.Metric({ label: "Count", value: String(count), delta: "+" + step }),
    vv.ui.Row({ gap: 8 }, [
      vv.ui.Button({
        label: "Increment",
        tone: "accent",
        onPress: () => {
          state.set("count", count + step);
          vv.action.copy("count=" + (count + step));
        }
      }),
      vv.ui.Canvas2D({
        width: 120,
        height: 40,
        commands: [{ op: "rect", x: 4, y: 4, w: 40, h: 20, fill: "#4d7a2a" }]
      })
    ])
  ]);
}
`
	lim := DefaultLimits()
	lim.Deterministic = &js.DeterministicConfig{StartTimeMs: 1700000000000, Seed: 42}

	out1, fault := EvalRender(ctx, src, nil, ctxInfo, lim)
	if fault != nil {
		t.Fatalf("unexpected fault: %v", fault)
	}
	if out1.Tree.Kind != "card" || out1.Tree.Title != "Counter" || out1.Tree.Subtitle != "now=1700000000000" {
		t.Fatalf("unexpected widget tree: %+v", out1.Tree)
	}

	sess := NewSession(nil)
	var stateEvents []StateEvent
	var actionEvents []ActionEvent
	p := design.LightPalette

	tester := myui.NewTester(func() {
		Render(p, Props{
			WidgetID:  "w_counter",
			Title:     "Counter",
			Source:    src,
			PropsJSON: `{"step":3}`,
			Session:   sess,
			Limits:    &lim,
			Width:     480,
			OnStateChange: func(ev StateEvent) {
				stateEvents = append(stateEvents, ev)
			},
			OnAction: func(ev ActionEvent) {
				actionEvents = append(actionEvents, ev)
			},
		})
	}, 520, 400)
	defer tester.Close()

	if !tester.HasText("Counter") || !tester.HasText("10") {
		t.Fatalf("expected Counter and initial 10, got texts=%v", tester.Texts())
	}

	if err := tester.Click("Increment"); err != nil {
		t.Fatalf("click Increment: %v", err)
	}
	if len(stateEvents) != 1 || !strings.Contains(stateEvents[0].StateJSON, `"count":13`) {
		t.Fatalf("expected state event with count=13, got %+v", stateEvents)
	}
	if len(actionEvents) != 1 || actionEvents[0].Action != "copy" || actionEvents[0].Payload.Text != "count=13" {
		t.Fatalf("expected copy action with count=13, got %+v", actionEvents)
	}
	if !tester.HasText("13") {
		t.Fatalf("expected updated count '13' rendered, got texts=%v", tester.Texts())
	}

	if _, f := EvalRender(ctx, "   ", nil, ctxInfo, lim); f == nil || f.Kind != FaultEmptySource {
		t.Fatalf("expected FaultEmptySource, got %v", f)
	}
	if _, f := EvalRender(ctx, "function render( { broken", nil, ctxInfo, lim); f == nil || f.Kind != FaultSyntax {
		t.Fatalf("expected FaultSyntax, got %v", f)
	}
	if _, f := EvalRender(ctx, `import fs from "fs";`, nil, ctxInfo, lim); f == nil || f.Kind != FaultSecurity {
		t.Fatalf("expected FaultSecurity, got %v", f)
	}
	fastLim := DefaultLimits()
	fastLim.Timeout = 15 * time.Millisecond
	if _, f := EvalRender(ctx, `function render() { while (true) {} }`, nil, ctxInfo, fastLim); f == nil || f.Kind != FaultTimeout {
		t.Fatalf("expected FaultTimeout, got %v", f)
	}
	oomLim := DefaultLimits()
	oomLim.Timeout = 2 * time.Second
	if _, f := EvalRender(ctx, `function render() { return vv.ui.Text({ value: "a".repeat(2000000) }); }`, nil, ctxInfo, oomLim); f == nil || f.Kind != FaultOutOfMemory {
		t.Fatalf("expected FaultOutOfMemory, got %v", f)
	}

	if _, f := EvalRender(ctx, `function render() { if (typeof fetch !== "undefined" || typeof process !== "undefined") throw new Error("leaked"); return vv.ui.Text({ value: "safe" }); }`, nil, ctxInfo, lim); f != nil {
		t.Fatalf("expected ambient IO globals blocked, got %v", f)
	}

	var faultAction string
	faultTester := myui.NewTester(func() {
		Render(p, Props{
			WidgetID: "w_bad",
			Title:    "Broken",
			Source:   "function render() { throw new Error('boom'); }",
			OnAction: func(ev ActionEvent) {
				faultAction = ev.Action
			},
		})
	}, 480, 260)
	defer faultTester.Close()
	faultTester.SetLocale("en")
	if !faultTester.HasText("RuntimeError") {
		t.Fatalf("expected RuntimeError badge on fault card, got texts=%v", faultTester.Texts())
	}
	if err := faultTester.Click("Ask Agent to Fix"); err != nil {
		t.Fatalf("click Ask Agent to Fix: %v", err)
	}
	faultTester.SetLocale("")
	if faultAction != "askAgentFix" {
		t.Fatalf("expected askAgentFix action, got %q", faultAction)
	}
}

func TestWidgetCanvas2DSVGCompilationAndXMLEscaping(t *testing.T) {
	svg := CompileCanvas2DSVG(200, 100, []CanvasCmd{
		{Op: "rect", X: 10, Y: 10, W: 50, H: 30, Fill: "#4d7a2a"},
		{Op: "circle", X: 80, Y: 50, R: 12, Stroke: "#111", StrokeWidth: new(float32(2))},
		{Op: "line", X1: 0, Y1: 0, X2: 100, Y2: 100, Stroke: "#333"},
		{Op: "text", X: 20, Y: 80, Text: `<script>&"safe"</script>`, Fill: "#222"},
	}, "Inter")
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("invalid SVG wrapper: %s", svg)
	}
	if strings.Contains(svg, "<script>") {
		t.Fatalf("SVG text failed XML escaping: %s", svg)
	}
	if !strings.Contains(svg, "&lt;script&gt;") || !strings.Contains(svg, "<rect") || !strings.Contains(svg, "<circle") {
		t.Fatalf("expected escaped text + rect + circle in SVG: %s", svg)
	}
	if got := CollabEntryKey("counter"); got != "widget:counter" {
		t.Fatalf("unexpected CollabEntryKey: %q", got)
	}
}

func TestWidgetFaultMetadataAndActionPayloadDecoding(t *testing.T) {
	f := NewFault(FaultRuntime, "nil ref").WithLocation(12, 4)
	if f.Kind.BadgeLabel() != "RuntimeError" || !strings.Contains(f.LocationHint(), "12") || !strings.Contains(f.Error(), "nil ref") {
		t.Fatalf("unexpected fault metadata: badge=%q loc=%q err=%q", f.Kind.BadgeLabel(), f.LocationHint(), f.Error())
	}
	th := ThemeForMode(true, true)
	if !th.Dark || !th.ReduceMotion || th.Tokens["page"] == "" {
		t.Fatalf("dark reduced-motion theme mismatch: %+v", th)
	}
	payload := DecodeActionPayload(json.RawMessage(`{"text":"copied!","href":"https://vibevalley.dev"}`))
	if payload.Text != "copied!" || payload.Href != "https://vibevalley.dev" {
		t.Fatalf("unexpected decoded action payload: %+v", payload)
	}
}

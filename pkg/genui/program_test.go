package genui_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/genui"
	"vibevalley.dev/vibevalley/pkg/js"
)

const fiveKModernTSX = `import { useState, Card, Row, Grid, Metric, Badge, Chart, Segmented, Slider, Button, Table } from "vv:ui";

type MetricView = "time" | "pace" | "hr";

interface RunRecord {
  id: string;
  run: string;
  date: string;
  sec: number;
  hr: number;
  cad: number;
  note: string;
}

const RUNS: RunRecord[] = [
  { id: "R1", run: "Run 1", date: "11-02", sec: 1690, hr: 174, cad: 172, note: "恢复跑 · 后程掉速" },
  { id: "R2", run: "Run 2", date: "11-09", sec: 1662, hr: 172, cad: 174, note: "湖滨匀速巡航" },
  { id: "R3", run: "Run 3", date: "11-15", sec: 1678, hr: 175, cad: 173, note: "逆风爬坡路段" },
  { id: "R4", run: "Run 4", date: "11-23", sec: 1630, hr: 171, cad: 176, note: "首次破 27:15" },
  { id: "R5", run: "Run 5", date: "11-30", sec: 1605, hr: 169, cad: 177, note: "后半程负配速" },
  { id: "R6", run: "Run 6", date: "12-07", sec: 1588, hr: 168, cad: 178, note: "阈值节奏达标" },
  { id: "R7", run: "Run 7", date: "12-14", sec: 1564, hr: 167, cad: 180, note: "末公里冲刺提速" },
  { id: "R8", run: "Run 8", date: "12-21", sec: 1540, hr: 165, cad: 182, note: "PB · 全程负配速" },
];

const fmtClock = (totalSec: number): string => {
  const s = Math.round(Math.abs(totalSec));
  const m = Math.floor(s / 60);
  const rem = String(s % 60).padStart(2, "0");
  return ` + "`${m}:${rem}`" + `;
};

export default function FiveKProgression() {
  const [selected, setSelected] = useState(7);
  const [metric, setMetric] = useState<MetricView>("time");
  const [goalMin, setGoalMin] = useState(26.0);

  const cur = RUNS[selected] ?? RUNS.at(-1)!;
  const diffFirst = cur.sec - RUNS[0].sec;
  const diffLabel = diffFirst === 0 ? "基准场次" : ` + "`${diffFirst < 0 ? \"-\" : \"+\"}${fmtClock(diffFirst)}`" + `;
  const goalSec = goalMin * 60;

  return (
    <Card title="最近八次 5 公里跑成绩" subtitle="11-02 至 12-21 · 点击图表数据点查看单场详情">
      <Segmented
        options={[
          { value: "time", label: "完赛用时" },
          { value: "pace", label: "单公里配速" },
          { value: "hr", label: "平均心率" },
        ]}
        value={metric}
        onChange={setMetric}
      />
      <Grid columns={3}>
        <Metric label="当前选中" value={` + "`${cur.run} · ${fmtClock(cur.sec)}`" + `} delta={diffLabel} tone="positive" />
        <Metric label="单公里配速" value={` + "`${fmtClock(cur.sec / 5)} /km`" + `} delta={` + "`${cur.hr} bpm`" + `} />
        <Metric label="目标线" value={fmtClock(goalSec)} delta={` + "`${RUNS.filter((r) => r.sec <= goalSec).length}/8 达标`" + `} />
      </Grid>
      <Chart
        title="5K 完赛趋势"
        value={` + "`${cur.run} · ${fmtClock(cur.sec)}`" + `}
        delta={diffLabel}
        deltaTone="positive"
        selectedIndex={selected}
        onSelect={(hit) => setSelected(hit.index)}
        type="area"
        categories={RUNS.map((r) => r.id)}
        series={[{ name: "完赛用时", data: RUNS.map((r) => r.sec) }]}
        smooth
        yAxis={{ format: "duration", min: 1470, max: 1740 }}
      />
      <Slider label="目标时间" value={goalMin} min={24.5} max={28.5} step={0.5} unit="min" onChange={setGoalMin} />
      <Row gap={6}>
        {RUNS.map((r, idx) => (
          <Button key={r.id} label={r.run} selected={idx === selected} onPress={() => setSelected(idx)} />
        ))}
      </Row>
      <Table
        columns={["场次", "日期", "成绩", "心率"]}
        rows={RUNS.map((r) => [r.run, r.date, fmtClock(r.sec), ` + "`${r.hr} bpm`" + `])}
        selectedRow={selected}
      />
      <Badge label={cur.note} tone="positive" />
    </Card>
  );
}
`

func TestModernTSXStreamingAutoCloseAndMidStreamStatePreservation(t *testing.T) {
	ctx := context.Background()
	ctxInfo := genui.Context{Locale: "zh-CN"}
	sess := genui.NewSession()

	sawCard := false
	sawChart := false
	dispatchedMidStream := false

	for end := 6; end < len(fiveKModernTSX); end += 6 {
		chunk := fiveKModernTSX[:end]
		sess.Sync(ctx, chunk, true, ctxInfo)
		if sess.Fault() != nil {
			t.Fatalf("unexpected fault during streaming at byte %d: %v", end, sess.Fault())
		}
		tree := sess.Tree()
		if tree == nil {
			continue
		}
		if tree.Kind == "card" {
			sawCard = true
		}
		if chartNode := findNodeByKind(tree, "chart"); chartNode != nil && chartNode.OnSelect != "" {
			sawChart = true
			if !dispatchedMidStream {
				payload, _ := json.Marshal(genui.ChartHitEvent{
					Index:          2,
					Label:          "R3",
					Value:          1678,
					FormattedValue: "27m 58s",
				})
				updated, fault := sess.Dispatch(ctx, chartNode.OnSelect, payload, ctxInfo)
				if fault != nil {
					t.Fatalf("mid-stream chart selection dispatch failed: %v", fault)
				}
				if !treeContainsText(updated, "Run 3 · 27:58") {
					t.Fatalf("expected mid-stream tree to reflect Run 3 · 27:58 immediately")
				}
				dispatchedMidStream = true
			}
		}
	}

	if !sawCard || !sawChart || !dispatchedMidStream {
		t.Fatalf("expected progressive streaming frames (card=%v chart=%v midDispatch=%v)", sawCard, sawChart, dispatchedMidStream)
	}

	sess.Sync(ctx, fiveKModernTSX, false, ctxInfo)
	if sess.Fault() != nil {
		t.Fatalf("final sync fault: %v", sess.Fault())
	}
	finalTree := sess.Tree()
	if !sess.IsComplete() || finalTree == nil {
		t.Fatalf("expected completed session with non-nil tree")
	}
	if !treeContainsText(finalTree, "Run 3 · 27:58") {
		t.Fatalf("expected mid-stream selected Run 3 · 27:58 to persist after stream completion")
	}
	if findNodeByKind(finalTree, "table") == nil {
		t.Fatalf("expected final tree to include completed <Table>")
	}

	chartNode := findNodeByKind(finalTree, "chart")
	payload, _ := json.Marshal(genui.ChartHitEvent{Index: 7, Label: "R8", Value: 1540})
	afterRun8, fault := sess.Dispatch(ctx, chartNode.OnSelect, payload, ctxInfo)
	if fault != nil {
		t.Fatalf("Run 8 selection failed: %v", fault)
	}
	if !treeContainsText(afterRun8, "Run 8 · 25:40") || !treeContainsText(afterRun8, "-2:30") {
		t.Fatalf("expected Run 8 · 25:40 and -2:30 delta after selecting Run 8")
	}
}

func TestSandboxSecurityTimeoutAndInteractivePrompt(t *testing.T) {
	ctx := context.Background()
	lim := genui.Limits{
		MaxMemoryBytes: 8 * 1024 * 1024,
		MaxCallStack:   128,
		Timeout:        15 * time.Millisecond,
	}

	// 1. Disallowed external module imports fail linking with FaultSecurity.
	_, fault := genui.Eval(ctx, `import fs from "node:fs"; export default function App() { return <Text>x</Text>; }`, nil, genui.Context{}, lim)
	if fault == nil || fault.Kind != genui.FaultSecurity {
		t.Fatalf("expected security fault on non-vv:ui import, got %+v", fault)
	}

	// 2. Ambient globals (fetch, process, WebSocket, require) are stripped.
	out, fault := genui.Eval(ctx, `
		export default function IsolationProbe() {
			const g = globalThis as Record<string, unknown>;
			const leaked = ["fetch", "process", "WebSocket", "require"].filter((k) => typeof g[k] !== "undefined");
			return <Text>{leaked.length === 0 ? "isolated" : leaked.join(",")}</Text>;
		}
	`, nil, genui.Context{}, lim)
	if fault != nil {
		t.Fatalf("unexpected fault: %v", fault)
	}
	if out.Tree.ValueString() != "isolated" {
		t.Fatalf("expected isolated realm, got %q", out.Tree.ValueString())
	}

	// 3. Infinite CPU loop is preempted by timeout.
	_, fault = genui.Eval(ctx, `export default function Hang() { while (true) {} return <Text>never</Text>; }`, nil, genui.Context{}, lim)
	if fault == nil || fault.Kind != genui.FaultTimeout {
		t.Fatalf("expected timeout fault on infinite loop, got %+v", fault)
	}

	// 4. Canonical ```ui TSX example inside InteractivePrompt() compiles and evaluates cleanly.
	prompt := genui.InteractivePrompt()
	_, tail, ok := strings.Cut(prompt, "```ui\n")
	uiExample, _, closed := strings.Cut(tail, "```")
	if !ok || !closed {
		t.Fatalf("InteractivePrompt() missing ```ui TSX example")
	}
	promptOut, fault := genui.Eval(ctx, uiExample, nil, genui.Context{}, lim)
	if fault != nil || promptOut == nil || promptOut.Tree.Kind != "card" {
		t.Fatalf("InteractivePrompt() TSX example failed: out=%+v fault=%v", promptOut, fault)
	}
}

func TestUnifiedHostPropsActionsDeterminismAndCanvas2D(t *testing.T) {
	ctx := context.Background()
	ctxInfo := genui.BuildContext(`{"step":3}`, `{"note":{"id":"n-42"}}`, false, false)
	lim := genui.DefaultLimits()
	lim.Deterministic = &js.DeterministicConfig{StartTimeMs: 1700000000000, Seed: 42}

	src := `import { useState, useProps, actions, Card, Metric, Button, Canvas2D } from "vv:ui";
export default function HostWidget() {
  const { step = 1 } = useProps<{ step?: number }>();
  const [count, setCount] = useState(10);
  return (
    <Card title="Unified Widget" subtitle={` + "`now=${Date.now()}`" + `}>
      <Metric label="Count" value={String(count)} delta={` + "`+${step}`" + `} />
      <Button label="Bump" onPress={() => { setCount(count + step); actions.copy(` + "`count=${count + step}`" + `); }} />
      <Canvas2D width={120} height={40} commands={[{ op: "rect", x: 4, y: 4, w: 40, h: 20, fill: "#4d7a2a" }]} />
    </Card>
  );
}`

	sess := genui.NewSession()
	sess.SetLimits(lim)
	sess.Sync(ctx, src, false, ctxInfo)
	if sess.Fault() != nil || sess.Tree() == nil {
		t.Fatalf("initial sync failed: fault=%v", sess.Fault())
	}
	if sess.Tree().Subtitle != "now=1700000000000" {
		t.Fatalf("expected deterministic clock subtitle, got %q", sess.Tree().Subtitle)
	}
	btn := findNodeByKind(sess.Tree(), "button")
	if btn == nil || btn.OnPress == "" {
		t.Fatalf("missing Bump button handler")
	}
	after, fault := sess.Dispatch(ctx, btn.OnPress, nil, ctxInfo)
	if fault != nil || !treeContainsText(after, "13") {
		t.Fatalf("expected count=13 after Bump, fault=%v", fault)
	}
	emitted := sess.DrainActions()
	if len(emitted) != 1 || emitted[0].Name != "copy" || emitted[0].Payload.Text != "count=13" {
		t.Fatalf("expected copy action count=13, got %+v", emitted)
	}

	svg := genui.CompileCanvas2DSVG(200, 100, []genui.CanvasCmd{
		{Op: "rect", X: 10, Y: 10, W: 50, H: 30, Fill: "#4d7a2a"},
		{Op: "text", X: 20, Y: 80, Text: `<script>&"safe"</script>`, Fill: "#222"},
	}, "Inter")
	if strings.Contains(svg, "<script>") || !strings.Contains(svg, "&lt;script&gt;") {
		t.Fatalf("Canvas2D XML escaping failed: %s", svg)
	}
	if got := genui.CollabEntryKey("counter"); got != "widget:counter" {
		t.Fatalf("unexpected CollabEntryKey: %q", got)
	}
}

func findNodeByKind(n *genui.Node, kind string) *genui.Node {
	if n == nil {
		return nil
	}
	if n.Kind == kind {
		return n
	}
	for i := range n.Children {
		if found := findNodeByKind(&n.Children[i], kind); found != nil {
			return found
		}
	}
	for i := range n.Tabs {
		for j := range n.Tabs[i].Children {
			if found := findNodeByKind(&n.Tabs[i].Children[j], kind); found != nil {
				return found
			}
		}
	}
	return nil
}

func treeContainsText(n *genui.Node, needle string) bool {
	if n == nil {
		return false
	}
	if strings.Contains(n.Title, needle) ||
		strings.Contains(n.Subtitle, needle) ||
		strings.Contains(n.Label, needle) ||
		strings.Contains(n.Delta, needle) ||
		strings.Contains(n.ValueString(), needle) {
		return true
	}
	for i := range n.Children {
		if treeContainsText(&n.Children[i], needle) {
			return true
		}
	}
	return false
}

func TestInspectStreamingShellProgressivePrefixes(t *testing.T) {
	// 1. Byte 0 / partial import right after ```ui opens: immediate Card-first fallback skeleton.
	h0 := genui.InspectStreamingShell("import { use")
	if !h0.HasMetrics || h0.MetricCols != 3 || !h0.HasChart {
		t.Fatalf("expected default Card-first hints at byte 0, got %+v", h0)
	}

	// 2. Settled import without Chart or Table only flags imported sections.
	h1 := genui.InspectStreamingShell(`import { useState, Card, Grid, Metric, Slider } from "vv:ui";` + "\nexport default function Calc() {")
	if !h1.HasMetrics || !h1.HasControls || h1.HasChart || h1.HasTable {
		t.Fatalf("expected selective hints after import line, got %+v", h1)
	}

	// 3. Mid-<Card> open tag extracts Title and partial UTF-8-safe Subtitle before '>' closes.
	raw := `import { Card, Metric, Chart, Table } from "vv:ui";
export default function FiveK() {
  return (
    <Card title="最近八次 5 公里跑成绩" subtitle="11月02日 – 12月`
	// Cut 1 byte off the trailing multibyte rune "月" to prove UTF-8 safety.
	h2 := genui.InspectStreamingShell(raw[:len(raw)-1])
	if h2.Title != "最近八次 5 公里跑成绩" || h2.Subtitle != "11月02日 – 12" {
		t.Fatalf("unexpected mid-tag header hint: %+v", h2)
	}
	if !h2.HasMetrics || !h2.HasChart || !h2.HasTable {
		t.Fatalf("expected Metric/Chart/Table flags, got %+v", h2)
	}
}

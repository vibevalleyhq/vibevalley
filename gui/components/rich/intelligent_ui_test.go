package rich_test

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
)

const fiveKAssistantStreamDoc = "过去 7 周你的 8 次 5 公里跑整体呈稳定提速趋势：完赛时间从首场的 **28:10** 缩短至第 8 场的 **25:40**（累计快了 **2 分 30 秒**，平均心率同步由 174 bpm 降至 165 bpm）。你可以直接点击下方图表中的数据点查看单场详情：\n\n```ui\n" + `import { useState, Card, Row, Grid, Metric, Badge, Chart, Segmented, Slider, Button, Table } from "vv:ui";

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
  const diffLabel = diffFirst === 0 ? "基准场次" : ` + "`较首场 ${diffFirst < 0 ? \"-\" : \"+\"}${fmtClock(diffFirst)}`" + `;
  const goalSec = goalMin * 60;
  const metGoalCount = RUNS.filter((r) => r.sec <= goalSec).length;

  return (
    <Card title="最近八次 5 公里跑成绩" subtitle="11月02日 – 12月21日 · 点击图表上的任意数据点或表格行查看单场配速与心率">
      <Row justify="between" align="center">
        <Segmented
          options={[
            { value: "time", label: "完赛用时" },
            { value: "pace", label: "单公里配速" },
            { value: "hr", label: "平均心率" },
          ]}
          value={metric}
          onChange={setMetric}
        />
        <Badge label={cur.sec <= goalSec ? ` + "`已达标 · ${cur.note}`" + ` : cur.note} tone={cur.sec <= goalSec ? "positive" : "default"} />
      </Row>
      <Grid columns={3}>
        <Metric label={` + "`选中场次 (${cur.date})`" + `} value={` + "`${cur.run} · ${fmtClock(cur.sec)}`" + `} delta={diffLabel} tone={diffFirst <= 0 ? "positive" : "warning"} />
        <Metric label="平均配速 / 心率" value={` + "`${fmtClock(cur.sec / 5)} /km`" + `} delta={` + "`${cur.hr} bpm · ${cur.cad} spm`" + `} />
        <Metric label="目标完赛线" value={fmtClock(goalSec)} delta={` + "`达标 ${metGoalCount} / 8 场`" + `} tone="accent" />
      </Grid>
      <Chart
        title={metric === "hr" ? "八场平均心率变化" : metric === "pace" ? "八场单公里配速趋势" : "八场 5 公里完赛趋势"}
        subtitle="支持悬停准星预览、直接点击数据点切换场次"
        value={metric === "hr" ? ` + "`${cur.run} · ${cur.hr} bpm`" + ` : metric === "pace" ? ` + "`${cur.run} · ${fmtClock(cur.sec / 5)} /km`" + ` : ` + "`${cur.run} · ${fmtClock(cur.sec)}`" + `}
        delta={diffLabel}
        deltaTone={diffFirst <= 0 ? "positive" : "warning"}
        height={215}
        selectedIndex={selected}
        onSelect={(hit) => setSelected(hit.index)}
        spec={metric === "hr"
          ? {
              type: "bar",
              categories: RUNS.map((r) => r.id),
              series: [{ name: "平均心率 (bpm)", data: RUNS.map((r) => r.hr), color: "#c26d3a" }],
              legend: "none",
              yAxis: { min: 155, max: 182 },
            }
          : metric === "pace"
          ? {
              type: "line",
              categories: RUNS.map((r) => r.id),
              series: [{ name: "单公里配速", data: RUNS.map((r) => Math.round(r.sec / 5)), color: "#2c6aa3" }],
              interpolation: "smooth",
              showPoints: true,
              legend: "none",
              yAxis: { format: "duration", min: 295, max: 350 },
              annotations: [{ type: "horizontalLine", value: Math.round(goalSec / 5), label: ` + "`目标配速 ${fmtClock(goalSec / 5)}`" + `, color: "#4d7a2a" }],
            }
          : {
              type: "area",
              categories: RUNS.map((r) => r.id),
              series: [{ name: "5K 完赛用时", data: RUNS.map((r) => r.sec), color: "#4d7a2a" }],
              interpolation: "smooth",
              showPoints: true,
              fillOpacity: 0.16,
              legend: "none",
              yAxis: { format: "duration", min: 1470, max: 1740 },
              annotations: [{ type: "horizontalLine", value: goalSec, label: ` + "`目标 ${fmtClock(goalSec)}`" + `, color: "#2c6aa3" }],
            }}
      />
      <Slider label="目标完赛线 (分钟)" value={goalMin} min={24.5} max={28.5} step={0.5} unit="min" onChange={setGoalMin} />
      <Row gap={6}>
        {RUNS.map((r, idx) => (
          <Button key={r.id} label={` + "`${r.id} · ${fmtClock(r.sec)}`" + `} selected={idx === selected} onPress={() => setSelected(idx)} />
        ))}
      </Row>
      <Table
        columns={["场次", "日期", "完赛用时", "配速", "心率 / 步频"]}
        rows={RUNS.map((r) => [r.run, r.date, fmtClock(r.sec), ` + "`${fmtClock(r.sec / 5)}/km`" + `, ` + "`${r.hr} bpm · ${r.cad}`" + `])}
        selectedRow={selected}
        onSelect={setSelected}
      />
    </Card>
  );
}` + "\n```"

func TestIntelligentUIFiveKStreamingAndChartHitInteraction(t *testing.T) {
	midGridIdx := strings.Index(fiveKAssistantStreamDoc, `<Metric label="平均配速 / 心率"`)
	afterChartIdx := strings.Index(fiveKAssistantStreamDoc, "<Slider")
	if midGridIdx <= 0 || afterChartIdx <= 0 {
		t.Fatal("missing stream markers")
	}

	palSig := myui.NewSignal(design.LightPalette)
	srcSig := myui.NewSignal(fiveKAssistantStreamDoc[:midGridIdx])
	streamFlag := myui.NewSignal(true)
	eng := rich.NewStreamDocEngine(false, true)

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			p := palSig.Get()
			myui.Column().Style(
				style.Width(640),
				style.Padding(16),
				style.Gap(10),
				style.Background(p.Page),
			).Children(func() {
				rich.VvStreamingMarkdownFunc(
					p,
					srcSig.Get,
					streamFlag.Get,
					rich.VvMarkdownProps{
						Width:              608,
						AllowInteractiveUI: true,
						StreamEngine:       eng,
					},
				)
			})
		})
	}, 640, 1080)
	t.Cleanup(tt.Close)
	tt.SetScale(2.0)
	tt.Frame()

	// 1. Mid-<Grid> stream cutoff: <Card>, <Segmented>, and 1st <Metric> are auto-closed and rendered!
	if !tt.HasText("最近八次 5 公里跑成绩") || !tt.HasText("Run 8 · 25:40") || !tt.HasText("Streaming") {
		t.Fatalf("expected auto-closed mid-stream TSX frame, texts=%v", tt.Texts())
	}
	saveProofPNG(t, tt, "01_mid_stream_auto_close.png")

	// 2. Advance stream past <Chart ... /> and click Run 3 directly on the GPU chart canvas WHILE STREAMING!
	srcSig.Set(fiveKAssistantStreamDoc[:afterChartIdx])
	tt.Frame()
	chartRect, ok := tt.Find("chart-host")
	if !ok || chartRect.W < 200 || chartRect.H < 100 {
		t.Fatalf("expected mounted chart-host GPU canvas mid-stream, got %v (ok=%v)", chartRect, ok)
	}
	run3Pt := myui.Point{
		X: chartRect.X + chartRect.W*0.35,
		Y: chartRect.Y + chartRect.H*0.48,
	}
	tt.MoveTo(run3Pt)
	tt.Frame()
	tt.ClickAt(run3Pt)
	tt.Frame()

	if !tt.HasText("Run 3 · 27:58") || !tt.HasText("较首场 -0:12") {
		t.Fatalf("expected clicking GPU chart point Run 3 mid-stream to select Run 3 · 27:58, texts=%v", tt.Texts())
	}

	// 3. Complete stream (`streaming = false`) and verify Run 3 selection survived reconciliation!
	srcSig.Set(fiveKAssistantStreamDoc)
	streamFlag.Set(false)
	tt.Frame()
	if !tt.HasText("Run 3 · 27:58") || !tt.HasText("心率 / 步频") {
		t.Fatalf("expected Run 3 · 27:58 and completed <Table> after stream end, texts=%v", tt.Texts())
	}

	// Hover Run 6 while Run 3 is selected.
	chartRect, _ = tt.Find("chart-host")
	tt.MoveTo(myui.Point{X: chartRect.X + chartRect.W*0.72, Y: chartRect.Y + chartRect.H*0.45})
	tt.Frame()
	saveProofPNG(t, tt, "02_chart_click_run3_hover_run6.png")

	// 4. Click rightmost point Run 8 (`25:40`, `-2:30`).
	tt.ClickAt(myui.Point{X: chartRect.X + chartRect.W*0.93, Y: chartRect.Y + chartRect.H*0.55})
	tt.MoveTo(myui.Point{X: 4, Y: 4})
	tt.Frame()
	if !tt.HasText("Run 8 · 25:40") || !tt.HasText("较首场 -2:30") {
		t.Fatalf("expected Run 8 · 25:40 (-2:30), texts=%v", tt.Texts())
	}
	saveProofPNG(t, tt, "03_run8_pb_complete_light.png")

	// 5. Switch to "单公里配速" + dark theme + click table-row-0 (Run 1).
	if err := tt.Click("单公里配速"); err != nil {
		t.Fatalf("click 单公里配速: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Run 8 · 5:08 /km") {
		t.Fatalf("expected Run 8 · 5:08 /km, texts=%v", tt.Texts())
	}
	palSig.Set(design.DarkPalette)
	tt.Frame()
	saveProofPNG(t, tt, "04_pace_mode_dark.png")

	if err := tt.Click("table-row-0"); err != nil {
		t.Fatalf("click table-row-0: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Run 1 · 28:10") || !tt.HasText("基准场次") {
		t.Fatalf("expected clicking table row 0 to select Run 1 · 28:10")
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactive hygiene violation: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestIntelligentUIProgressiveCardFirstTokenStream(t *testing.T) {
	fenceIdx := strings.Index(fiveKAssistantStreamDoc, "```ui\n")
	cardTitleIdx := strings.Index(fiveKAssistantStreamDoc, `subtitle="11月02日`)
	beforeChartIdx := strings.Index(fiveKAssistantStreamDoc, "<Chart")
	afterChartIdx := strings.Index(fiveKAssistantStreamDoc, "<Slider")
	if fenceIdx <= 0 || cardTitleIdx <= 0 || beforeChartIdx <= 0 || afterChartIdx <= 0 {
		t.Fatal("missing progressive stream markers")
	}

	// Stage A: ```ui just opened, imports & RUNS streaming — BEFORE <Card> exists!
	earlyFencePos := fenceIdx + len("```ui\nimport { useState, Card, Row, Grid, Metric, Badge, Chart, Segmented, Slider, Button, Table } from \"vv:ui\";\nconst RUNS")
	srcSig := myui.NewSignal(fiveKAssistantStreamDoc[:earlyFencePos])
	streamFlag := myui.NewSignal(true)
	eng := rich.NewStreamDocEngine(false, true)

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(640), style.Padding(16), style.Background(design.LightPalette.Page)).Children(func() {
			rich.VvStreamingMarkdownFunc(
				design.LightPalette,
				srcSig.Get,
				streamFlag.Get,
				rich.VvMarkdownProps{
					Width:              608,
					AllowInteractiveUI: true,
					StreamEngine:       eng,
				},
			)
		})
	}, 640, 1080)
	t.Cleanup(tt.Close)
	tt.SetScale(2.0)
	tt.Frame()

	// 1. Card-First ("先出卡片"): outer Card shell + progressive skeletons mount immediately!
	for _, want := range []string{"genui-card-shell", "genui-skeleton-controls", "genui-skeleton-metrics", "genui-skeleton-chart", "genui-skeleton-table"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("Stage A (Card-first): expected %q to be mounted immediately, texts=%v", want, tt.Texts())
		}
	}
	if !tt.HasText("Streaming") {
		t.Fatalf("Stage A: expected Streaming badge")
	}
	saveProofPNG(t, tt, "progressive_01_card_shell_first.png")

	// 2. Stage B: mid-<Card title="..." subtitle="... (BEFORE '>' closes <Card>!).
	srcSig.Set(fiveKAssistantStreamDoc[:cardTitleIdx+len(`subtitle="11月02日`)])
	tt.Frame()
	if !tt.HasText("最近八次 5 公里跑成绩") {
		t.Fatalf("Stage B: expected Card title to materialize mid-open-tag, texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("genui-skeleton-metrics"); !ok {
		t.Fatalf("Stage B: expected metric skeleton to hold space before <Grid>")
	}

	// 3. Stage C: <Segmented> + 3 <Metric> KPIs materialized, while <Chart> & <Table> skeletons hold space below!
	srcSig.Set(fiveKAssistantStreamDoc[:beforeChartIdx])
	tt.Frame()
	if !tt.HasText("Run 8 · 25:40") || !tt.HasText("5:08 /km") {
		t.Fatalf("Stage C: expected live KPI metrics, texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("genui-skeleton-metrics"); ok {
		t.Fatalf("Stage C: expected genui-skeleton-metrics to disappear once real <Grid> mounted")
	}
	if _, ok := tt.Find("genui-skeleton-chart"); !ok {
		t.Fatalf("Stage C: expected genui-skeleton-chart to remain while <Chart> streams")
	}
	if _, ok := tt.Find("genui-skeleton-table"); !ok {
		t.Fatalf("Stage C: expected genui-skeleton-table to remain while <Table> streams")
	}
	saveProofPNG(t, tt, "progressive_02_header_and_kpis.png")

	// 4. Stage D: <Chart> mounted & clickable mid-stream while <Table> skeleton still waits below!
	srcSig.Set(fiveKAssistantStreamDoc[:afterChartIdx])
	tt.Frame()
	if _, ok := tt.Find("genui-skeleton-chart"); ok {
		t.Fatalf("Stage D: expected genui-skeleton-chart to disappear once <Chart> mounted")
	}
	if _, ok := tt.Find("genui-skeleton-table"); !ok {
		t.Fatalf("Stage D: expected genui-skeleton-table to remain before <Table> arrives")
	}
	chartRect, ok := tt.Find("chart-host")
	if !ok {
		t.Fatalf("Stage D: expected mounted chart-host")
	}
	run3Pt := myui.Point{X: chartRect.X + chartRect.W*0.35, Y: chartRect.Y + chartRect.H*0.48}
	tt.MoveTo(run3Pt)
	tt.Frame()
	tt.ClickAt(run3Pt)
	tt.Frame()
	if !tt.HasText("Run 3 · 27:58") {
		t.Fatalf("Stage D: expected mid-stream chart click to select Run 3 · 27:58, texts=%v", tt.Texts())
	}
	saveProofPNG(t, tt, "progressive_03_chart_live_midstream.png")

	// 5. Stage E: Stream completes -> <Table> replaces table skeleton, Run 3 selection preserved!
	srcSig.Set(fiveKAssistantStreamDoc)
	streamFlag.Set(false)
	tt.Frame()
	for _, sk := range []string{"genui-skeleton-controls", "genui-skeleton-metrics", "genui-skeleton-chart", "genui-skeleton-table"} {
		if _, ok := tt.Find(sk); ok {
			t.Fatalf("Stage E: expected skeleton %q to be removed after stream end", sk)
		}
	}
	if tt.HasText("Streaming") {
		t.Fatalf("Stage E: expected Streaming badge to disappear after stream end")
	}
	if !tt.HasText("Run 3 · 27:58") || !tt.HasText("心率 / 步频") {
		t.Fatalf("Stage E: expected Run 3 selection and completed Table to survive stream settle")
	}
	saveProofPNG(t, tt, "progressive_04_settled_complete.png")

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactive hygiene violation: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func saveProofPNG(t *testing.T, tt *myui.Tester, filename string) {
	t.Helper()
	dir := os.Getenv("VV_CAPTURE_INTELLIGENT_UI_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	f, err := os.Create(filepath.Join(dir, filename))
	if err != nil {
		t.Fatalf("create %s: %v", filename, err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode %s: %v", filename, err)
	}
}

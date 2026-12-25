package story

import (
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/chart"
)

// FixtureName returns a realistic or worst-case person/agent name.
func fixtureName(d Dataset) string {
	if d == DataWorstCase {
		return "沈括-Alexander-Bartholomew-von-Humboldt-الرحمن-🚀🔥-ExtremelyLongUnbreakableTeammateIdentifier"
	}
	return "沈括"
}

// FixtureShortName returns a single-character or normal name.
func fixtureShortName(d Dataset) string {
	if d == DataWorstCase {
		return "X"
	}
	return "林徽"
}

// FixtureEmail returns a normal or unbreakable stress email.
func fixtureEmail(d Dataset) string {
	if d == DataWorstCase {
		return "super.long.unbreakable.service-account+vibevalley-production-cluster-eu-west-01@sub.enterprise.example.engineering"
	}
	return "shenkuo@vibevalley.dev"
}

// FixtureTitle returns a normal or overflow-stress heading.
func fixtureTitleImpl(d Dataset) string {
	if d == DataWorstCase {
		return "【紧急 P0】网关 OAuth2 PKCE 令牌轮换与多租户限流改造 + Zero-Downtime Failover Verification Across 128 Shards 🚀"
	}
	return "网关 OAuth2 PKCE 令牌轮换"
}

// FixtureSubtitle returns a normal or stress description.
func fixtureSubtitle(d Dataset) string {
	if d == DataWorstCase {
		return "包含超长路径 /Users/administrator/workspaces/vibevalley-monorepo/internal/server/gateway/rate_limiter_sliding_window_v2.go、CJK 混排、العربية 与极值数字 99,999,999。"
	}
	return "覆盖令牌签发、刷新与多租户滑动窗口限流。"
}

// FixtureCount returns a normal or extreme count.
func fixtureCount(d Dataset) int {
	if d == DataWorstCase {
		return 99999
	}
	return 12
}

// FixtureTags returns normal or stress tag labels.
func fixtureTags(d Dataset) []string {
	if d == DataWorstCase {
		return []string{
			"Backend-Infrastructure-Core-Gateway",
			"P0-阻塞🔥",
			"العربية",
			"i18n/zh-Hans-CN",
			"CGO_ENABLED=0",
			"99999+",
		}
	}
	return []string{"Backend", "Gateway", "Security"}
}

// FixtureCode returns Go source code for CodeBlock / DiffView / ViewerSurface stories.
func fixtureCode(d Dataset) string {
	if d == DataWorstCase {
		return `package gateway

// ExtremelyLongCommentLineWithoutNaturalBreakPoints_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz_测试中文与Emoji🚀🔥
func VerifySlidingWindowRateLimitAcrossMultiTenantClusters(ctx context.Context, tenantID string, burstLimit, sustainedPerMinute int64) error {
	if tenantID == "" || burstLimit <= 0 {
		return ErrInvalidTenantQuotaConfiguration
	}
	return nil
}
`
	}
	return `package design

// StoryPalette returns VibeValley's warm paper palette.
func StoryPalette(dark bool) Palette {
	if dark {
		return DarkPalette
	}
	return LightPalette
}
`
}

// FixtureDiffPair returns (oldText, newText) for DiffView stories.
func fixtureDiffPair(d Dataset) (string, string) {
	if d == DataWorstCase {
		return "const maxRetries = 3\nconst endpoint = \"https://api.old-cluster.internal/v1/sessions/stream?token=redacted_very_long_query_parameter_segment\"\n",
			"const maxRetries = 12\nconst endpoint = \"https://api.v2-multi-region-failover.vibevalley.dev/v2/sessions/stream?mode=sse&compress=zstd&shard=128\"\nconst enableCircuitBreaker = true\n"
	}
	return "const timeout = 5 * time.Second\nfunc Run() error {\n\treturn nil\n}\n",
		"const timeout = 15 * time.Second\nfunc Run(ctx context.Context) error {\n\treturn ctx.Err()\n}\n"
}

// FixtureMarkdown returns sample Markdown for VvMarkdown stories.
func fixtureMarkdown(d Dataset) string {
	if d == DataWorstCase {
		return "# 超长标题 · " + FixtureTitle(d) + "\n\n" +
			"联系 `" + fixtureEmail(d) + "` 查看 `gui/pages/story/view.go:1-120`。\n\n" +
			"- [x] 零 `Untracked` 信号读取\n- [ ] 极端长度表格与 emoji 🚀🔥\n\n" +
			"```go\n" + fixtureCode(d) + "```\n"
	}
	return "## Story Workbench\n\n" +
		"VibeValley runs **Run-Once** MyGo 1.0 components across Light & Dark paper themes.\n\n" +
		"- Zero `CGO_ENABLED=1` dependencies\n" +
		"- Fine-grained `myui.Signal` reactivity\n" +
		"- Built-in `LayerStack` Esc dismissal\n"
}

// FixtureSampleIssues returns realistic or stress protocol.Issue items.
func fixtureSampleIssues(d Dataset) []protocol.Issue {
	if d == DataWorstCase {
		return []protocol.Issue{
			{Id: "iss_99999", Number: 99999, Title: FixtureTitle(d), Status: protocol.IssueStatusInProgress, Priority: "urgent"},
			{Id: "iss_100000", Number: 100000, Title: "X", Status: protocol.IssueStatusBacklog, Priority: "low"},
		}
	}
	return []protocol.Issue{
		{Id: "iss_42", Number: 42, Title: "网关 OAuth2 PKCE 令牌轮换", Status: protocol.IssueStatusInProgress, Priority: "high"},
		{Id: "iss_43", Number: 43, Title: "补齐 Story 契约测试与预算探针", Status: protocol.IssueStatusInReview, Priority: "medium"},
		{Id: "iss_44", Number: 44, Title: "移动端列表滚动惯性微调", Status: protocol.IssueStatusDone, Priority: "low"},
	}
}

// FixtureTreeNodes returns sample TreeView nodes.
func fixtureTreeNodes(d Dataset) []design.TreeItemNode {
	if d == DataWorstCase {
		return []design.TreeItemNode{
			{
				ID: "root-worst", Label: "gui/components/extremely-deep-nested-workspace-directory-name-0123456789", Icon: "folder",
				Children: []design.TreeItemNode{
					{ID: "leaf-1", Label: "unbreakable_filename_with_many_segments_v2_final_revised.go", Icon: "file"},
					{ID: "leaf-2", Label: "中文文件名与Emoji🚀.md", Icon: "file"},
				},
			},
		}
	}
	return []design.TreeItemNode{
		{
			ID: "gui", Label: "gui", Icon: "folder",
			Children: []design.TreeItemNode{
				{ID: "design", Label: "design", Icon: "folder", Children: []design.TreeItemNode{
					{ID: "tokens", Label: "tokens.go", Icon: "file"},
					{ID: "paper", Label: "paper.go", Icon: "file"},
				}},
				{ID: "story", Label: "pages/story", Icon: "folder", Children: []design.TreeItemNode{
					{ID: "view", Label: "view.go", Icon: "file"},
					{ID: "registry", Label: "registry.go", Icon: "file"},
				}},
			},
		},
	}
}

// FixtureGitChanges returns sample ide.ChangeItem slices.
func fixtureGitChanges(d Dataset) []ide.ChangeItem {
	if d == DataWorstCase {
		return []ide.ChangeItem{
			{Path: "gui/pages/story/extremely_long_component_story_file_name_for_overflow_testing.go", Status: "M", Added: 9999, Removed: 4321, Staged: true},
			{Path: "docs/design/06-desktop-architecture-and-topology.md", Status: "A", Added: 1200, Removed: 0},
		}
	}
	return []ide.ChangeItem{
		{Path: "gui/desktop/shell.go", Status: "M", Added: 14, Removed: 4, Staged: true},
		{Path: "gui/pages/story/view.go", Status: "A", Added: 320, Removed: 0, Staged: true},
		{Path: "gui/desktop/registry.go", Status: "M", Added: 6, Removed: 0},
	}
}

// FixtureFileTree returns sample ide.FileTreeNode items.
func fixtureFileTree(d Dataset) []ide.FileTreeNode {
	if d == DataWorstCase {
		return []ide.FileTreeNode{
			{ID: "very-long", Label: "very-long-workspace-folder-name-without-spaces-0123456789", IsDir: true, Children: []ide.FileTreeNode{
				{ID: "very-long/ultra.go", Label: "ultra_long_source_file_name_testing_middle_truncation.go", GitStatus: "M"},
			}},
		}
	}
	return []ide.FileTreeNode{
		{ID: "gui", Label: "gui", IsDir: true, Children: []ide.FileTreeNode{
			{ID: "gui/design", Label: "design", IsDir: true, Children: []ide.FileTreeNode{
				{ID: "gui/design/tokens.go", Label: "tokens.go"},
			}},
			{ID: "gui/pages", Label: "pages", IsDir: true, Children: []ide.FileTreeNode{
				{ID: "gui/pages/story/view.go", Label: "story/view.go", GitStatus: "A"},
			}},
		}},
		{ID: "AGENTS.md", Label: "AGENTS.md"},
	}
}

func toFloatPtrs(vals []float64) []*float64 {
	out := make([]*float64, len(vals))
	for i, v := range vals {
		out[i] = chart.FloatPtr(v)
	}
	return out
}

// FixtureChartSpec builds a valid kit/chart.Spec for chart card stories.
func fixtureChartSpec(kind chart.Type, d Dataset) *chart.Spec {
	labels := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	valsA := []float64{24, 38, 31, 52, 47, 63, 58}
	valsB := []float64{18, 22, 29, 34, 41, 39, 46}
	if d == DataWorstCase {
		labels = []string{"2026-W01-Long", "2026-W02-Long", "2026-W03-Long", "2026-W04-Long", "2026-W05-Long"}
		valsA = []float64{0, 99999, 12345, 543210, 42}
		valsB = []float64{100000, 0, 50000, 12000, 88888}
	}
	title := "Weekly Throughput"
	if d == DataWorstCase {
		title = FixtureTitle(d)
	}
	var ck chart.Kind
	switch kind {
	case chart.ChartTypeBar:
		ck = chart.Kind{
			Type: chart.ChartTypeBar,
			Bar: &chart.BarSpec{
				Categories: labels,
				Series: []chart.BarSeries{
					{Name: "Completed", Data: toFloatPtrs(valsA)},
					{Name: "Reviewed", Data: toFloatPtrs(valsB)},
				},
			},
		}
	case chart.ChartTypeArea:
		ck = chart.Kind{
			Type: chart.ChartTypeArea,
			Area: &chart.AreaSpec{
				Categories: labels,
				Series: []chart.LineSeries{
					{Name: "Tokens (k)", Data: toFloatPtrs(valsA)},
					{Name: "Cached (k)", Data: toFloatPtrs(valsB)},
				},
			},
		}
	case chart.ChartTypeCombo:
		ck = chart.Kind{
			Type: chart.ChartTypeCombo,
			Combo: &chart.ComboSpec{
				Categories: labels,
				Bars:       []chart.BarSeries{{Name: "Runs", Data: toFloatPtrs(valsA)}},
				Lines:      []chart.ComboLineSeries{{Name: "Pass %", Data: toFloatPtrs(valsB)}},
			},
		}
	case chart.ChartTypeScatter:
		pts := make([]chart.ScatterPoint, len(valsA))
		for i := range valsA {
			pts[i] = chart.ScatterPoint{X: float64(i+1) * 10, Y: valsA[i], Label: chart.StringPtr(labels[i])}
		}
		ck = chart.Kind{
			Type: chart.ChartTypeScatter,
			Scatter: &chart.ScatterSpec{
				Series: []chart.ScatterSeries{{Name: "Latency vs Load", Points: pts}},
			},
		}
	case chart.ChartTypeHeatmap:
		ck = chart.Kind{
			Type: chart.ChartTypeHeatmap,
			Heatmap: &chart.HeatmapSpec{
				YLabels: []string{"AM", "PM", "Eve"},
				XLabels: labels[:5],
				Values: [][]*float64{
					toFloatPtrs([]float64{12, 24, 38, 19, 44}),
					toFloatPtrs([]float64{30, 52, 41, 63, 28}),
					toFloatPtrs([]float64{8, 15, 22, 31, 49}),
				},
			},
		}
	default:
		ck = chart.Kind{
			Type: chart.ChartTypeLine,
			Line: &chart.LineSpec{
				Categories: labels,
				Series: []chart.LineSeries{
					{Name: "Active Agents", Data: toFloatPtrs(valsA)},
					{Name: "Queue Depth", Data: toFloatPtrs(valsB)},
				},
			},
		}
	}
	spec := chart.NewChartSpec(ck)
	spec.Title = chart.StringPtr(title)
	return &spec
}

func fixtureFiveKIntelligentUIJSX(d Dataset) string {
	title := "最近八次 5 公里跑成绩"
	if d == DataWorstCase {
		title = "最近八次 5 公里耐力周期训练成绩 · 高原逆风压力测试样本"
	}
	return `import { useState, Card, Row, Grid, Metric, Badge, Chart, Segmented, Slider, Button, Table } from "vv:ui";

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
    <Card title="` + title + `" subtitle="11月02日 – 12月21日 · 点击图表上的任意数据点或表格行查看单场配速与心率">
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
}`
}

func fixtureFiveKIntelligentUIMarkdown(d Dataset) string {
	intro := "过去 7 周你的 8 次 5 公里跑整体呈稳定提速趋势：完赛时间从首场的 **28:10** 缩短至第 8 场的 **25:40**（累计快了 **2 分 30 秒**，平均心率同步由 174 bpm 降至 165 bpm）。你可以直接点击下方图表中的数据点查看任意场次详情，或拖动滑块调整目标线：\n\n"
	return intro + "```ui\n" + fixtureFiveKIntelligentUIJSX(d) + "\n```"
}

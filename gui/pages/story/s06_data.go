package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/kit/chart"
)

type storyTableRow struct {
	ID     string
	Name   string
	Role   string
	Status string
	Count  int
}

func stories06Data() []StorySpec {
	return []StorySpec{
		{
			ID: "stat-cards", Title: "Stat Cards", Group: GroupData, Ring: 2,
			GoPath: "gui/components/charts.StatCards", BoardUI: "https://www.boardui.com/components/stat-cards",
			Status: StatusReady, Summary: "Responsive horizontal row of KPI metric cards with tabular numerals and delta chips.",
			Keywords: []string{"指标卡", "统计卡", "kpi", "stat", "metrics"},
			Snippet:  "charts.StatCards(items, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				items := []charts.StatCardItem{
					{Label: "Resolved Issues", Value: fmt.Sprintf("%d", FixtureCount(d)), Delta: "+18%", Tone: design.TagToneOk, Icon: "check"},
					{Label: "Active Agents", Value: "6", Delta: "100%", Tone: design.TagToneInfo, Icon: "agent"},
					{Label: "Avg Latency", Value: "1.4s", Delta: "-12%", Tone: design.TagToneOk, Icon: "clock"},
					{Label: "Failed Runs", Value: "2", Delta: "+1", Tone: design.TagToneBad, Icon: "warn"},
				}
				if d == DataWorstCase {
					items[0].Label = FixtureTitle(d)
					items[0].Value = "9,999,999"
					items[1].Label = FixtureName(d)
				}
				charts.StatCards(items, p)
			},
		},
		{
			ID: "data-table", Title: "Data Table", Group: GroupData, Ring: 1,
			GoPath: "gui/widgets.DataTable", BoardUI: "https://www.boardui.com/components/data-table",
			Status: StatusReady, Summary: "Generic virtualized data table with typed row keys and selection.",
			Keywords: []string{"数据表", "表格", "table", "grid", "list"},
			Snippet:  "widgets.DataTable(p, widgets.DataTableOptions[Row, string]{Items: rows, Columns: cols, ...})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				sel := myui.NewSignal("r1")
				rows := []storyTableRow{
					{ID: "r1", Name: FixtureName(d), Role: "Backend", Status: "Active", Count: FixtureCount(d)},
					{ID: "r2", Name: FixtureShortName(d), Role: "Frontend", Status: "Review", Count: 4},
					{ID: "r3", Name: "周密", Role: "QA", Status: "Done", Count: 19},
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(180)).Children(func() {
					widgets.DataTable(p, widgets.DataTableOptions[storyTableRow, string]{
						Items:    rows,
						Key:      func(r storyTableRow) string { return r.ID },
						Selected: sel,
						Columns: []myui.TableColumn{
							{Title: "Teammate", Width: 160},
							{Title: "Role", Width: 90},
							{Title: "Status", Width: 80},
							{Title: "Tasks", Width: 60},
						},
						EmptyText: "No rows",
						RenderCell: func(item storyTableRow, col int) {
							switch col {
							case 0:
								design.EllipsisText(item.Name, style.FontSize(12), style.TextColor(p.Ink))
							case 1:
								myui.Text(item.Role).Style(style.FontSize(11), style.TextColor(p.Muted))
							case 2:
								design.Tag(item.Status, design.TagToneInfo, p)
							default:
								myui.Text(fmt.Sprintf("%d", item.Count)).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, 600, p.Ink)...)
							}
						},
					})
				})
			},
		},
		{
			ID: "virtual-list", Title: "Virtual List", Group: GroupData, Ring: 1,
			GoPath: "gui/widgets.VirtualList", BoardUI: "https://www.boardui.com/components/data-table",
			Status: StatusReady, Summary: "Fixed-row-height virtualized list handling thousands of items smoothly.",
			Keywords: []string{"虚拟列表", "滚动列表", "virtual", "list"},
			Snippet:  "widgets.VirtualList(p, widgets.VirtualListOptions[string, int]{Items: items, RowHeight: 32, ...})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				sel := myui.NewSignal(0)
				count := 20
				if d == DataWorstCase {
					count = 200
				}
				items := make([]int, count)
				for i := range items {
					items[i] = i + 1
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(160)).Children(func() {
					widgets.VirtualList(p, widgets.VirtualListOptions[int, int]{
						Items:     items,
						Key:       func(v int) int { return v },
						Selected:  sel,
						RowHeight: 30,
						EmptyText: "Empty list",
						RenderRow: func(item int, _ myui.ListRow) {
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.PaddingX(8)).Children(func() {
								myui.Text(fmt.Sprintf("Row #%d · %s", item, FixtureShortName(d))).Style(style.FontSize(12), style.TextColor(p.Ink))
								design.CountPill(fmt.Sprintf("%d", item*3), false, p)
							})
						},
					})
				})
			},
		},
		chartCardStory("area-chart-card", "Area Chart Card", "gui/components/charts.AreaChartCard", chart.ChartTypeArea, "https://www.boardui.com/components/area-chart-card", []string{"面积图", "流量", "area", "chart"}),
		chartCardStory("line-chart-card", "Line Chart Card", "gui/components/charts.LineChartCard", chart.ChartTypeLine, "https://www.boardui.com/components/line-chart-card", []string{"折线图", "趋势", "line", "chart"}),
		chartCardStory("bar-chart-card", "Bar Chart Card", "gui/components/charts.BarChartCard", chart.ChartTypeBar, "https://www.boardui.com/components/bar-chart-card", []string{"柱状图", "对比", "bar", "chart"}),
		chartCardStory("combo-chart-card", "Combo Chart Card", "gui/components/charts.ComboChartCard", chart.ChartTypeCombo, "https://www.boardui.com/components/combo-chart-card", []string{"组合图", "双轴", "combo", "chart"}),
		chartCardStory("scatter-chart-card", "Scatter Chart Card", "gui/components/charts.ScatterChartCard", chart.ChartTypeScatter, "https://www.boardui.com/components/scatter-chart-card", []string{"散点图", "分布", "scatter", "chart"}),
		chartCardStory("heatmap-chart-card", "Heatmap Chart Card", "gui/components/charts.HeatmapChartCard", chart.ChartTypeHeatmap, "https://www.boardui.com/components/heatmap-chart-card", []string{"热力图", "矩阵", "heatmap", "chart"}),
		{
			ID: "contributions-card", Title: "Contributions Card", Group: GroupData, Ring: 2,
			GoPath: "gui/components/charts.ContributionsCard", BoardUI: "https://www.boardui.com/components/contributions-card",
			Status: StatusReady, Summary: "GitHub-style 7-row contribution activity heatmap built on kit/chart.",
			Keywords: []string{"贡献图", "活跃度", "contributions", "calendar", "heatmap"},
			Snippet:  "charts.ContributionsCard(opts, 12, counts, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				counts := make([]int, 12*7)
				for i := range counts {
					counts[i] = (i*7 + i%5) % 9
				}
				title := "Agent Contributions"
				if d == DataWorstCase {
					title = FixtureTitle(d)
				}
				charts.ContributionsCard(charts.ChartCardOptions{
					Title:    title,
					Subtitle: "Commits & verified sessions over 12 weeks",
					Value:    "318",
					Delta:    "+24%",
					Height:   170,
				}, 12, counts, p)
			},
		},
		{
			ID: "bar-list-card", Title: "Bar List Card", Group: GroupData, Ring: 2,
			GoPath: "gui/components/charts.BarListCard", BoardUI: "https://www.boardui.com/components/bar-list-card",
			Status: StatusReady, Summary: "Ranked horizontal bar-list card with inline proportional fills and tabular values.",
			Keywords: []string{"排行条", "条形列表", "barlist", "ranking", "breakdown"},
			Snippet:  "charts.BarListCard(opts, items, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				items := []charts.BarListItem{
					{Label: "gui/pages/story", ValueLabel: "42.1k", Value: 42100, Tone: design.TagToneOk},
					{Label: "gui/design", ValueLabel: "28.4k", Value: 28400, Tone: design.TagToneInfo},
					{Label: "internal/server", ValueLabel: "19.7k", Value: 19700, Tone: design.TagToneWarn},
					{Label: FixtureName(d), ValueLabel: "8.2k", Value: 8200, Tone: design.TagToneNeutral},
				}
				charts.BarListCard(charts.ChartCardOptions{
					Title:    "Token Usage by Package",
					Subtitle: "Top active codebases this week",
					Value:    "98.4k",
					Delta:    "-6%",
				}, items, p)
			},
		},
		{
			ID: "activity-rings-card", Title: "Activity Rings Card", Group: GroupData, Ring: 2,
			GoPath: "gui/components/charts.ActivityRingsCard", BoardUI: "https://www.boardui.com/components/activity-rings-card",
			Status: StatusReady, Summary: "Concentric vector progress rings alongside a tabular completion legend.",
			Keywords: []string{"活动环", "同心圆", "rings", "activity", "progress"},
			Snippet:  "charts.ActivityRingsCard(opts, rings, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				rings := []charts.ActivityRingItem{
					{Label: "Story Coverage", ValueLabel: "92%", Ratio: 0.92, Color: p.Accent},
					{Label: "Ward Checks", ValueLabel: "100%", Ratio: 1.0, Color: p.Water},
					{Label: FixtureShortName(d) + " Reviews", ValueLabel: "64%", Ratio: 0.64, Color: p.Wheat},
				}
				charts.ActivityRingsCard(charts.ChartCardOptions{
					Title:    "Daily Quality Rings",
					Subtitle: "Contract tests, lint gates, and review throughput",
					Height:   136,
				}, rings, p)
			},
		},
	}
}

func chartCardStory(id, title, goPath string, kind chart.ChartType, boardURL string, keywords []string) StorySpec {
	return StorySpec{
		ID:       id,
		Title:    title,
		Group:    GroupData,
		Ring:     2,
		GoPath:   goPath,
		BoardUI:  boardURL,
		Status:   StatusReady,
		Summary:  "BoardUI chart card with KPI header, range switcher, and GPU-painted kit/chart surface.",
		Keywords: keywords,
		Snippet:  goPath + "(opts, spec, p)",
		Knobs: func(k *Knobs) {
			k.Enum("range", "Time Range", "7D", "7D", "30D", "90D")
		},
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			rangeSig := k.Enum("range", "Time Range", "7D", "7D", "30D", "90D")
			spec := FixtureChartSpec(kind, d)
			cardTitle := title
			if spec.Title != nil && *spec.Title != "" {
				cardTitle = *spec.Title
			}
			myui.Dynamic(func() {
				opts := charts.ChartCardOptions{
					Title:       cardTitle,
					Subtitle:    "Live telemetry · " + rangeSig.Get(),
					Value:       fmt.Sprintf("%d", FixtureCount(d)*4),
					Delta:       "+14.2%",
					DeltaTone:   design.TagToneOk,
					Height:      200,
					Ranges:      []string{"7D", "30D", "90D"},
					ActiveRange: rangeSig.Get(),
					OnRange:     func(r string) { rangeSig.Set(r) },
				}
				switch kind {
				case chart.ChartTypeArea:
					charts.AreaChartCard(opts, *spec.Kind.Area, p)
				case chart.ChartTypeBar:
					charts.BarChartCard(opts, *spec.Kind.Bar, p)
				case chart.ChartTypeCombo:
					charts.ComboChartCard(opts, *spec.Kind.Combo, p)
				case chart.ChartTypeScatter:
					charts.ScatterChartCard(opts, *spec.Kind.Scatter, p)
				case chart.ChartTypeHeatmap:
					charts.HeatmapChartCard(opts, *spec.Kind.Heatmap, p)
				default:
					charts.LineChartCard(opts, *spec.Kind.Line, p)
				}
			})
		},
	}
}

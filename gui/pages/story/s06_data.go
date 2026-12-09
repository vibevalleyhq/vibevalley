package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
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
		chartCardStory("line-chart-card", "Line Chart Card", chart.ChartTypeLine, "https://www.boardui.com/components/line-chart-card", []string{"折线图", "趋势", "line", "chart"}),
		chartCardStory("bar-chart-card", "Bar Chart Card", chart.ChartTypeBar, "https://www.boardui.com/components/bar-chart-card", []string{"柱状图", "对比", "bar", "chart"}),
		chartCardStory("area-chart-card", "Area Chart Card", chart.ChartTypeArea, "https://www.boardui.com/components/area-chart-card", []string{"面积图", "流量", "area", "chart"}),
		chartCardStory("combo-chart-card", "Combo Chart Card", chart.ChartTypeCombo, "https://www.boardui.com/components/combo-chart-card", []string{"组合图", "双轴", "combo", "chart"}),
		chartCardStory("scatter-chart-card", "Scatter Chart Card", chart.ChartTypeScatter, "https://www.boardui.com/components/scatter-chart-card", []string{"散点图", "分布", "scatter", "chart"}),
		chartCardStory("heatmap-chart-card", "Heatmap Chart Card", chart.ChartTypeHeatmap, "https://www.boardui.com/components/heatmap-chart-card", []string{"热力图", "贡献图", "heatmap", "contributions"}),
	}
}

func chartCardStory(id, title string, kind chart.ChartType, boardURL string, keywords []string) StorySpec {
	return StorySpec{
		ID:       id,
		Title:    title,
		Group:    GroupData,
		Ring:     2,
		GoPath:   "kit/chart.PaintSpec + gui/widgets.ChartHost",
		BoardUI:  boardURL,
		Status:   StatusReady,
		Summary:  "GPU-painted kit/chart surface hosted inside a paper card frame.",
		Keywords: keywords,
		Snippet:  "widgets.ChartHost(p, func(pt *myui.Painter, vp myui.Rect, _ widgets.CameraState) {\n\t_, _ = chart.PaintSpec(pt, spec, &chart.PainterOptions{Viewport: vp, Fit: true, Clip: true})\n}, nil)",
		Render: func(p design.Palette, _ *Knobs, d Dataset) {
			spec := FixtureChartSpec(kind, d)
			theme := chart.ThemeLight()
			if p.Dark {
				theme = chart.ThemeDark()
			}
			design.Card(p, func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					cardTitle := title
					if spec.Title != nil && *spec.Title != "" {
						cardTitle = *spec.Title
					}
					design.EllipsisText(cardTitle, style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
					design.PillBadge(string(kind), p)
				})
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(180)).Children(func() {
					widgets.ChartHost(p, func(pt *myui.Painter, vp myui.Rect, _ widgets.CameraState) {
						_, _ = chart.PaintSpec(pt, spec, &chart.PainterOptions{
							Viewport: vp,
							Fit:      true,
							Clip:     true,
							Render:   &chart.RenderOptions{Theme: theme},
						})
					}, nil)
				})
			}).Style(style.Width(style.Percent(100)))
		},
	}
}

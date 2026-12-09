package story

import (
	"vibevalley.dev/vibevalley/gui/components/git"
	"vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/chart"
)

// FixtureName returns a realistic or worst-case person/agent name.
func FixtureName(d Dataset) string {
	if d == DataWorstCase {
		return "沈括-Alexander-Bartholomew-von-Humboldt-الرحمن-🚀🔥-ExtremelyLongUnbreakableTeammateIdentifier"
	}
	return "沈括"
}

// FixtureShortName returns a single-character or normal name.
func FixtureShortName(d Dataset) string {
	if d == DataWorstCase {
		return "X"
	}
	return "林徽"
}

// FixtureEmail returns a normal or unbreakable stress email.
func FixtureEmail(d Dataset) string {
	if d == DataWorstCase {
		return "super.long.unbreakable.service-account+vibevalley-production-cluster-eu-west-01@sub.enterprise.example.engineering"
	}
	return "shenkuo@vibevalley.dev"
}

// FixtureTitle returns a normal or overflow-stress heading.
func FixtureTitle(d Dataset) string {
	if d == DataWorstCase {
		return "【紧急 P0】网关 OAuth2 PKCE 令牌轮换与多租户限流改造 + Zero-Downtime Failover Verification Across 128 Shards 🚀"
	}
	return "网关 OAuth2 PKCE 令牌轮换"
}

// FixtureSubtitle returns a normal or stress description.
func FixtureSubtitle(d Dataset) string {
	if d == DataWorstCase {
		return "包含超长路径 /Users/administrator/workspaces/vibevalley-monorepo/internal/server/gateway/rate_limiter_sliding_window_v2.go、CJK 混排、العربية 与极值数字 99,999,999。"
	}
	return "覆盖令牌签发、刷新与多租户滑动窗口限流。"
}

// FixtureCount returns a normal or extreme count.
func FixtureCount(d Dataset) int {
	if d == DataWorstCase {
		return 99999
	}
	return 12
}

// FixtureTags returns normal or stress tag labels.
func FixtureTags(d Dataset) []string {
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
func FixtureCode(d Dataset) string {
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
func FixtureDiffPair(d Dataset) (string, string) {
	if d == DataWorstCase {
		return "const maxRetries = 3\nconst endpoint = \"https://api.old-cluster.internal/v1/sessions/stream?token=redacted_very_long_query_parameter_segment\"\n",
			"const maxRetries = 12\nconst endpoint = \"https://api.v2-multi-region-failover.vibevalley.dev/v2/sessions/stream?mode=sse&compress=zstd&shard=128\"\nconst enableCircuitBreaker = true\n"
	}
	return "const timeout = 5 * time.Second\nfunc Run() error {\n\treturn nil\n}\n",
		"const timeout = 15 * time.Second\nfunc Run(ctx context.Context) error {\n\treturn ctx.Err()\n}\n"
}

// FixtureMarkdown returns sample Markdown for VvMarkdown stories.
func FixtureMarkdown(d Dataset) string {
	if d == DataWorstCase {
		return "# 超长标题 · " + FixtureTitle(d) + "\n\n" +
			"联系 `" + FixtureEmail(d) + "` 查看 `gui/pages/story/view.go:1-120`。\n\n" +
			"- [x] 零 `Untracked` 信号读取\n- [ ] 极端长度表格与 emoji 🚀🔥\n\n" +
			"```go\n" + FixtureCode(d) + "```\n"
	}
	return "## Story Workbench\n\n" +
		"VibeValley runs **Run-Once** MyGo 1.0 components across Light & Dark paper themes.\n\n" +
		"- Zero `CGO_ENABLED=1` dependencies\n" +
		"- Fine-grained `myui.Signal` reactivity\n" +
		"- Built-in `LayerStack` Esc dismissal\n"
}

// FixtureSampleIssues returns realistic or stress protocol.Issue items.
func FixtureSampleIssues(d Dataset) []protocol.Issue {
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
func FixtureTreeNodes(d Dataset) []widgets.TreeItemNode {
	if d == DataWorstCase {
		return []widgets.TreeItemNode{
			{
				ID: "root-worst", Label: "gui/components/extremely-deep-nested-workspace-directory-name-0123456789", Icon: "folder",
				Children: []widgets.TreeItemNode{
					{ID: "leaf-1", Label: "unbreakable_filename_with_many_segments_v2_final_revised.go", Icon: "file"},
					{ID: "leaf-2", Label: "中文文件名与Emoji🚀.md", Icon: "file"},
				},
			},
		}
	}
	return []widgets.TreeItemNode{
		{
			ID: "gui", Label: "gui", Icon: "folder",
			Children: []widgets.TreeItemNode{
				{ID: "design", Label: "design", Icon: "folder", Children: []widgets.TreeItemNode{
					{ID: "tokens", Label: "tokens.go", Icon: "file"},
					{ID: "paper", Label: "paper.go", Icon: "file"},
				}},
				{ID: "story", Label: "pages/story", Icon: "folder", Children: []widgets.TreeItemNode{
					{ID: "view", Label: "view.go", Icon: "file"},
					{ID: "registry", Label: "registry.go", Icon: "file"},
				}},
			},
		},
	}
}

// FixtureGitChanges returns sample git.ChangeItem slices.
func FixtureGitChanges(d Dataset) []git.ChangeItem {
	if d == DataWorstCase {
		return []git.ChangeItem{
			{Path: "gui/pages/story/extremely_long_component_story_file_name_for_overflow_testing.go", Status: "M", Added: 9999, Removed: 4321, Staged: true},
			{Path: "docs/design/06-desktop-architecture-and-topology.md", Status: "A", Added: 1200, Removed: 0},
		}
	}
	return []git.ChangeItem{
		{Path: "gui/shell/desktop/shell.go", Status: "M", Added: 14, Removed: 4, Staged: true},
		{Path: "gui/pages/story/view.go", Status: "A", Added: 320, Removed: 0, Staged: true},
		{Path: "gui/desktop/registry.go", Status: "M", Added: 6, Removed: 0},
	}
}

// FixtureFileTree returns sample workspace.FileTreeNode items.
func FixtureFileTree(d Dataset) []workspace.FileTreeNode {
	if d == DataWorstCase {
		return []workspace.FileTreeNode{
			{ID: "very-long", Label: "very-long-workspace-folder-name-without-spaces-0123456789", IsDir: true, Children: []workspace.FileTreeNode{
				{ID: "very-long/ultra.go", Label: "ultra_long_source_file_name_testing_middle_truncation.go", GitStatus: "M"},
			}},
		}
	}
	return []workspace.FileTreeNode{
		{ID: "gui", Label: "gui", IsDir: true, Children: []workspace.FileTreeNode{
			{ID: "gui/design", Label: "design", IsDir: true, Children: []workspace.FileTreeNode{
				{ID: "gui/design/tokens.go", Label: "tokens.go"},
			}},
			{ID: "gui/pages", Label: "pages", IsDir: true, Children: []workspace.FileTreeNode{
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

// FixtureChartSpec builds a valid kit/chart.ChartSpec for chart card stories.
func FixtureChartSpec(kind chart.ChartType, d Dataset) *chart.ChartSpec {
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
	var ck chart.ChartKind
	switch kind {
	case chart.ChartTypeBar:
		ck = chart.ChartKind{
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
		ck = chart.ChartKind{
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
		ck = chart.ChartKind{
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
		ck = chart.ChartKind{
			Type: chart.ChartTypeScatter,
			Scatter: &chart.ScatterSpec{
				Series: []chart.ScatterSeries{{Name: "Latency vs Load", Points: pts}},
			},
		}
	case chart.ChartTypeHeatmap:
		ck = chart.ChartKind{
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
		ck = chart.ChartKind{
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

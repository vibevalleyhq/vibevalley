package story

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/components/git"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/sharecard"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/chart"
)

func stories04Navigation() []StorySpec {
	return []StorySpec{
		{
			ID: "breadcrumb", Title: "Breadcrumb", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Breadcrumb",
			Status: StatusReady, Summary: "Horizontal ancestor navigation trail with clickable segments.",
			Keywords: []string{"面包屑", "路径导航", "breadcrumb", "trail", "navigation"},
			Snippet:  "design.Breadcrumb(items, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				active := myui.NewSignal("story")
				leaf := "Story Workbench"
				if d == DataWorstCase {
					leaf = FixtureTitle(d)
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					design.Breadcrumb([]design.BreadcrumbItem{
						{ID: "workspace", Label: "VibeValley", OnClick: func() { active.Set("workspace") }},
						{ID: "gui", Label: "gui/pages", OnClick: func() { active.Set("gui") }},
						{ID: "story", Label: leaf},
					}, p)
					myui.Text(func() string {
						return "Last clicked: " + active.Get()
					}).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
				})
			},
		},
		{
			ID: "pagination", Title: "Pagination", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Pagination",
			Status: StatusReady, Summary: "Previous/next navigation controls with numbered page window.",
			Keywords: []string{"分页", "页码", "pagination", "pages"},
			Snippet:  "design.Pagination(page, totalPages, onPage, p)",
			Knobs: func(k *Knobs) {
				k.Float("page", "Current Page", 3, 1, 12, 1)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				pageSig := k.Float("page", "Current Page", 3, 1, 12, 1)
				total := 12
				if d == DataWorstCase {
					total = 999
				}
				myui.Dynamic(func() {
					cur := int(pageSig.Get())
					myui.Column().Style(style.Gap(8)).Children(func() {
						design.Pagination(cur, total, func(next int) {
							pageSig.Set(float32(next))
						}, p)
						myui.Text(fmt.Sprintf("Page %d of %d", cur, total)).Style(
							design.FontMono(), style.FontSize(10), style.TextColor(p.Faint),
						)
					})
				})
			},
		},
		{
			ID: "drawer", Title: "Drawer", Group: GroupNavigation, Ring: 1,
			GoPath: "gui/widgets.Drawer",
			Status: StatusReady, Summary: "Edge-anchored slide-over panel registered in LayerStack for Escape dismissal.",
			Keywords: []string{"抽屉", "侧滑面板", "drawer", "sheet", "overlay"},
			Snippet:  "widgets.Drawer(p, layers, openSig, widgets.DrawerOptions{ID: \"details\", Title: \"Inspector\", Side: widgets.DrawerRight, Body: bodyFn})",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Drawer Open", false)
				k.Enum("side", "Edge Side", "right", "right", "left", "bottom")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Drawer Open", false)
				sideSig := k.Enum("side", "Edge Side", "right", "right", "left", "bottom")
				design.Button("Open Drawer", design.ButtonOptions{
					Tone:        design.ButtonPrimary,
					LeadingIcon: "sidebar",
				}, p).Label("story-demo-drawer-open").OnClick(func() {
					openSig.Set(true)
					k.NotifyLayers()
				})
				myui.Dynamic(func() {
					side := widgets.DrawerRight
					switch sideSig.Get() {
					case "left":
						side = widgets.DrawerLeft
					case "bottom":
						side = widgets.DrawerBottom
					}
					widgets.Drawer(p, k.LayerStack, openSig, widgets.DrawerOptions{
						ID:         "story-demo-drawer",
						Title:      FixtureTitle(d),
						CloseLabel: "Close drawer",
						Side:       side,
						OnClose:    func() { k.NotifyLayers() },
						Body: func() {
							myui.Text(FixtureSubtitle(d)).Style(
								design.FontSans(),
								style.FontSize(design.DefaultTypography.SizeSM.Size),
								style.TextColor(p.Muted),
								style.Wrap(true),
							)
						},
						Footer: func() {
							design.Button("Close", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM}, p).OnClick(func() {
								openSig.Set(false)
								k.NotifyLayers()
							})
							design.Button("Save", design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeSM}, p).OnClick(func() {
								openSig.Set(false)
								k.NotifyLayers()
							})
						},
					})
				})
			},
		},
		{
			ID: "tabs", Title: "Tabs", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Tabs",
			Status: StatusReady, Summary: "Underline and pill navigation tabs with optional icons and counters.",
			Keywords: []string{"标签页", "选项卡", "tabs", "navigation"},
			Snippet:  "design.Tabs(selectedSig, items, design.TabsUnderline, p)",
			Knobs: func(k *Knobs) {
				k.Enum("variant", "Variant", "underline", "underline", "pill")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				varSig := k.Enum("variant", "Variant", "underline", "underline", "pill")
				sel := myui.NewSignal(0)
				items := []design.TabItem{
					{ID: "overview", Label: "Overview", Icon: "catalog", Count: FixtureCount(d)},
					{ID: "diff", Label: "Diff", Icon: "branch", Count: 3},
					{ID: "logs", Label: "Logs", Icon: "terminal"},
				}
				myui.Dynamic(func() {
					v := design.TabVariantUnderline
					if varSig.Get() == "pill" {
						v = design.TabVariantPill
					}
					design.Tabs(sel, items, v, p)
				})
			},
		},
		{
			ID: "accordion", Title: "Accordion", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Accordion",
			Status: StatusReady, Summary: "Multi-section stacked disclosure panels.",
			Keywords: []string{"手风琴", "折叠面板", "accordion", "disclosure"},
			Snippet:  "design.Accordion(sections, p)",
			Knobs: func(k *Knobs) {
				k.Bool("firstOpen", "First Section Open", true)
				k.Bool("secondOpen", "Second Section Open", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				open1 := k.Bool("firstOpen", "First Section Open", true)
				open2 := k.Bool("secondOpen", "Second Section Open", false)
				sections := []design.AccordionSection{
					{
						Open:   open1,
						Header: design.CollapsibleHeader{Title: "Design Tokens", Subtitle: FixtureSubtitle(d), Badge: "R0", Icon: "catalog"},
						Body: func() {
							myui.Text("Warm paper surfaces with hairline borders and 4-level elevation.").Style(
								style.FontSize(12), style.TextColor(p.Muted),
							)
						},
					},
					{
						Open:   open2,
						Header: design.CollapsibleHeader{Title: "Contract Invariants", Subtitle: "Zero Untracked & StaticEffects", Badge: "CI", Icon: "check"},
						Body: func() {
							myui.Text("Every registered story is tested across Light/Dark and Demo/Worst-Case.").Style(
								style.FontSize(12), style.TextColor(p.Muted),
							)
						},
					},
				}
				design.Accordion(sections, p)
			},
		},
		{
			ID: "collapsible", Title: "Collapsible", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Collapsible",
			Status: StatusReady, Summary: "Single disclosure section backed by *myui.Signal[bool].",
			Keywords: []string{"折叠", "展开", "collapsible", "disclosure"},
			Snippet:  "design.Collapsible(openSig, header, bodyFn, p)",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Expanded", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Expanded", true)
				design.Collapsible(openSig, design.CollapsibleHeader{
					Title:    FixtureTitle(d),
					Subtitle: "Click header to toggle",
					Badge:    "3 items",
				}, func() {
					myui.Text(FixtureSubtitle(d)).Style(style.FontSize(12), style.TextColor(p.Muted))
				}, p)
			},
		},
		{
			ID: "divider", Title: "Divider", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Divider / PillDivider",
			Status: StatusReady, Summary: "1px hairline horizontal and inline toolbar separators.",
			Keywords: []string{"分割线", "分隔", "divider", "separator"},
			Snippet:  "design.Divider(p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					myui.Text("Above divider").Style(style.FontSize(12), style.TextColor(p.Ink))
					design.Divider(p)
					myui.Text("Below divider").Style(style.FontSize(12), style.TextColor(p.Muted))
				})
			},
		},
		{
			ID: "menu", Title: "Dropdown Menu", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.PopoverSurface / MenuRow / MenuDivider",
			Status: StatusConverge, Summary: "Floating menu surface with icon rows, shortcuts, dividers, and danger actions.",
			Keywords: []string{"菜单", "下拉菜单", "右键菜单", "menu", "dropdown", "context"},
			Snippet:  "design.PopoverSurface(220, p, func() { design.MenuRow(\"copy\", \"Copy\", \"⌘C\", false, p) })",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				design.PopoverSurface(220, p, func() {
					design.MenuRow("copy", "Copy Link", "⌘C", false, p)
					design.MenuRow("terminal", "Open Terminal", "⌘T", false, p)
					design.MenuDivider(p)
					design.MenuRow("delete", "Delete Item", "⌫", true, p)
				})
			},
		},
		{
			ID: "popover", Title: "Popover", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Popover",
			Status: StatusConverge, Summary: "Anchored floating popover with outside-click and Esc dismissal.",
			Keywords: []string{"气泡", "浮层", "popover", "floating"},
			Snippet:  "design.Popover(anchor, openSig, design.PopoverOptions{Width: 220}, bodyFn, p)",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Popover Open", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				openSig := k.Bool("open", "Popover Open", false)
				anchor := design.ActionButton("Toggle Popover", design.ButtonSecondary, p).
					Label("story-demo-popover-btn").
					OnClick(func() { openSig.Set(!openSig.Get()) })
				design.Popover(anchor, openSig, design.PopoverOptions{Width: 220}, func() {
					myui.Text("Anchored popover content").Style(style.FontSize(12), style.TextColor(p.Ink))
				}, p)
			},
		},
		{
			ID: "modal", Title: "Modal Dialog", Group: GroupNavigation, Ring: 1,
			GoPath: "gui/design.Dialog / gui/widgets.ModalDialog",
			Status: StatusConverge, Summary: "Backdrop modal dialog registered in LayerStack for single-Esc dismissal.",
			Keywords: []string{"弹窗", "对话框", "modal", "dialog"},
			Snippet:  "widgets.ModalDialog(p, layers, openSig, widgets.ModalOptions{Title: \"Confirm\"}, bodyFn, footerFn)",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Modal Open", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Modal Open", false)
				design.ActionButton("Open Modal Dialog", design.ButtonPrimary, p).
					Label("story-demo-modal-open").
					OnClick(func() {
						openSig.Set(true)
						k.NotifyLayers()
					})
				design.Dialog(openSig, design.DialogOptions{
					ID:         "story-demo-dialog",
					Title:      FixtureTitle(d),
					CloseLabel: "Close",
					Width:      420,
					OnClose:    func() { k.NotifyLayers() },
					Body: func() {
						myui.Text(FixtureSubtitle(d)).Style(style.FontSize(12), style.TextColor(p.Muted))
					},
					Footer: func() {
						design.ActionButton("Done", design.ButtonPrimary, p).OnClick(func() {
							openSig.Set(false)
							k.NotifyLayers()
						})
					},
				}, p)
			},
		},
		{
			ID: "tooltip", Title: "Tooltip", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Tooltip / TooltipBox",
			Status: StatusConverge, Summary: "Compact hover tooltip with optional keyboard shortcut cap.",
			Keywords: []string{"提示", "悬浮提示", "tooltip", "hint"},
			Snippet:  "design.TooltipBox(\"Toggle Sidebar (⌘B)\", p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					anchor := design.ActionButton("Hover Target", design.ButtonSecondary, p)
					design.Tooltip(anchor, "Quick action", "⌘K", p)
					design.TooltipBox("Static TooltipBox preview", p)
				})
			},
		},
		{
			ID: "command-palette", Title: "Command Palette", Group: GroupNavigation, Ring: 1,
			GoPath: "gui/widgets.CommandPaletteWithLabels",
			Status: StatusReady, Summary: "Global Cmd+K fuzzy command launcher integrated with LayerStack.",
			Keywords: []string{"命令面板", "快捷指令", "command", "palette", "cmdk"},
			Snippet:  "widgets.CommandPaletteWithLabels(p, layers, state, items, labels)",
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				st := widgets.NewCommandPaletteState()
				items := []widgets.CommandItem{
					{ID: "c1", Title: "Open Board", Category: "Navigate", Icon: "issues", Shortcut: "⌘2"},
					{ID: "c2", Title: "Toggle Theme", Category: "Appearance", Icon: "appearance"},
				}
				design.ActionButtonWithIcon("search", "Launch Command Palette", design.ButtonSecondary, p).
					Label("story-demo-cmdk-btn").
					OnClick(func() {
						st.Open.Set(!st.Open.Get())
						k.NotifyLayers()
					})
				widgets.CommandPaletteWithLabels(p, k.LayerStack, st, func() []widgets.CommandItem { return items }, widgets.CommandPaletteLabels{
					Placeholder: "Search commands...",
					EmptyText:   "No matches",
					ClearLabel:  "Close",
				})
			},
		},
		{
			ID: "tree-view", Title: "Tree View", Group: GroupNavigation, Ring: 1,
			GoPath: "gui/widgets.TreeView",
			Status: StatusReady, Summary: "Expandable hierarchical file and outline tree view.",
			Keywords: []string{"树形视图", "目录树", "tree", "hierarchy"},
			Snippet:  "widgets.TreeView(p, roots, selectedSig, onToggle, onSelect)",
			Knobs: func(k *Knobs) {
				k.String("selected", "Selected Node ID", "view")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				selSig := k.String("selected", "Selected Node ID", "view")
				roots := FixtureTreeNodes(d)
				myui.Box().Style(
					style.Width(style.Percent(100)), style.MaxWidth(340),
					style.Background(p.Card), style.BorderWidth(1), style.BorderColor(p.Line),
					style.Radius(design.DefaultRadii.MD), style.Padding(8),
				).Children(func() {
					widgets.TreeView(p, roots, selSig, func(id string) { selSig.Set(id) })
				})
			},
		},
	}
}

func stories05Feedback() []StorySpec {
	return []StorySpec{
		{
			ID: "chip", Title: "Tag", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Tag",
			Status: StatusReady, Summary: "Compact semantic tag badges with optional leading icons.",
			Keywords: []string{"标签", "徽章", "chip", "tag", "badge"},
			Snippet:  "design.TagWithIcon(\"check\", \"Passed\", design.TagToneOk, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				lbl := "Active"
				if d == DataWorstCase {
					lbl = "Extremely-Long-Tag-Label-99999🚀"
				}
				myui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
					design.Tag(lbl, design.TagToneNeutral, p)
					design.TagWithIcon("info", "Info", design.TagToneInfo, p)
					design.TagWithIcon("check", "Passed", design.TagToneOk, p)
					design.TagWithIcon("clock", "Pending", design.TagToneWarn, p)
					design.TagWithIcon("cross", "Failed", design.TagToneBad, p)
				})
			},
		},
		{
			ID: "counter", Title: "CountPill", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.CountPill",
			Status: StatusReady, Summary: "Tabular-numeral count pill badges in neutral and active states.",
			Keywords: []string{"计数", "角标", "数字", "counter", "count", "pill"},
			Snippet:  "design.CountPill(\"12\", true, p)",
			Knobs: func(k *Knobs) {
				k.Bool("active", "Active Accent", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				actSig := k.Bool("active", "Active Accent", true)
				n := FixtureCount(d)
				myui.Dynamic(func() {
					act := actSig.Get()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.CountPill(fmt.Sprintf("%d", n), act, p)
						design.CountPill("3", !act, p)
						design.CountPill("0", false, p)
					})
				})
			},
		},
		{
			ID: "status-dot", Title: "Status Dot", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.StatusDot",
			Status: StatusReady, Summary: "Crisp circular presence and health indicator dots.",
			Keywords: []string{"状态点", "在线", "status", "dot", "health"},
			Snippet:  "design.StatusDot(8, p.Leaf)",
			Knobs: func(k *Knobs) {
				k.Float("size", "Dot Size (px)", 8, 4, 16, 2)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				szSig := k.Float("size", "Dot Size (px)", 8, 4, 16, 2)
				myui.Dynamic(func() {
					sz := szSig.Get()
					myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
						design.StatusDot(sz, p.Leaf)
						design.StatusDot(sz, p.Water)
						design.StatusDot(sz, p.Wheat)
						design.StatusDot(sz, p.Berry)
						design.StatusDot(sz, p.Faint)
					})
				})
			},
		},
		{
			ID: "kbd", Title: "KeyCap", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.KeyCap",
			Status: StatusReady, Summary: "Tactile monospace keyboard shortcut keycap badges.",
			Keywords: []string{"快捷键", "键盘", "kbd", "keycap", "shortcut"},
			Snippet:  "design.KeyCap(\"⌘K\", p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					design.KeyCap("⌘K", p)
					design.KeyCap("⌘B", p)
					design.KeyCap("⌘⇧Z", p)
					design.KeyCap("Esc", p)
					design.KeyCap("?", p)
				})
			},
		},
		{
			ID: "progress", Title: "Progress Bar", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Progress",
			Status: StatusReady, Summary: "Horizontal linear progress bar supporting determinate ratios and indeterminate motion.",
			Keywords: []string{"进度条", "加载条", "progress", "bar", "loading"},
			Snippet:  "design.Progress(0.68, false, p)",
			Knobs: func(k *Knobs) {
				k.Float("pct", "Progress (%)", 68, 0, 100, 4)
				k.Bool("indeterminate", "Indeterminate", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				pctSig := k.Float("pct", "Progress (%)", 68, 0, 100, 4)
				indSig := k.Bool("indeterminate", "Indeterminate", false)
				myui.Dynamic(func() {
					pct := pctSig.Get()
					ratio := pct / 100
					ind := indSig.Get()
					myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
						design.Progress(ratio, ind, p)
						myui.Text(fmt.Sprintf("%.0f%%", pct)).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Muted)...)
					})
				})
			},
			Variants: []Variant{
				{Name: "Determinate", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					myui.Box().Style(style.Width(200)).Children(func() { design.Progress(0.75, false, p) })
				}},
				{Name: "Indeterminate", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					myui.Box().Style(style.Width(200)).Children(func() { design.Progress(0, true, p) })
				}},
			},
		},
		{
			ID: "meter", Title: "Meter", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Meter",
			Status: StatusReady, Summary: "Labeled horizontal gauge bar with semantic tone fill and tabular percentage.",
			Keywords: []string{"仪表盘", "配额条", "meter", "gauge", "usage"},
			Snippet:  "design.Meter(72, 100, \"Context Budget\", design.TagToneWarn, p)",
			Knobs: func(k *Knobs) {
				k.Float("val", "Usage (%)", 72, 0, 100, 4)
				k.Enum("tone", "Tone", "ok", "ok", "wait", "bad", "info", "neutral")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				valSig := k.Float("val", "Usage (%)", 72, 0, 100, 4)
				toneSig := k.Enum("tone", "Tone", "ok", "ok", "wait", "bad", "info", "neutral")
				lbl := "Context Window"
				if d == DataWorstCase {
					lbl = FixtureTitle(d)
				}
				myui.Dynamic(func() {
					val := valSig.Get()
					tone := parseTagTone(toneSig.Get())
					myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
						design.Meter(val, 100, lbl, tone, p)
					})
				})
			},
		},
		{
			ID: "announcement", Title: "Announcement", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Announcement",
			Status: StatusReady, Summary: "Soft-tinted top-of-page announcement strip with optional CTA and dismiss button.",
			Keywords: []string{"公告", "顶部横幅", "announcement", "banner", "release"},
			Snippet:  "design.Announcement(\"v1.2 Ready\", \"Restart to apply\", \"Update\", onAction, onDismiss, p)",
			Knobs: func(k *Knobs) {
				k.Bool("visible", "Visible", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				visSig := k.Bool("visible", "Visible", true)
				myui.Dynamic(func() {
					if !visSig.Get() {
						design.Button("Restore Announcement", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM}, p).
							OnClick(func() { visSig.Set(true) })
						return
					}
					design.Announcement(FixtureTitle(d), FixtureSubtitle(d), "Inspect", func() {}, func() { visSig.Set(false) }, p)
				})
			},
		},
		{
			ID: "notification", Title: "Notification", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Notification",
			Status: StatusReady, Summary: "Structured elevated notification card with tone icon, copy, action, and dismiss.",
			Keywords: []string{"通知卡片", "提醒", "notification", "alert", "card"},
			Snippet:  "design.Notification(design.NotificationOptions{Title: \"Build passed\", Body: \"All checks green\", Tone: design.TagToneOk}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("tone", "Tone", "info", "info", "ok", "wait", "bad")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				toneSig := k.Enum("tone", "Tone", "info", "info", "ok", "wait", "bad")
				myui.Dynamic(func() {
					tone := parseTagTone(toneSig.Get())
					myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(420)).Children(func() {
						design.Notification(design.NotificationOptions{
							Title:       FixtureTitle(d),
							Body:        FixtureSubtitle(d),
							ActionLabel: "View Details",
							Tone:        tone,
							OnAction:    func() {},
							OnDismiss:   func() {},
						}, p)
					})
				})
			},
		},
		{
			ID: "avatar", Title: "Avatar & Agent Pill", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.AgentAvatar / AvatarChip / AgentPill",
			Status: StatusReady, Summary: "Role-tinted teammate avatars, monogram chips, and compact agent pills.",
			Keywords: []string{"头像", "队友", "avatar", "agent", "pill"},
			Snippet:  "design.AgentAvatar(\"沈括\", \"backend\", 32, p)",
			Knobs: func(k *Knobs) {
				k.Float("size", "Avatar Size", 32, 18, 56, 6)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				szSig := k.Float("size", "Avatar Size", 32, 18, 56, 6)
				myui.Dynamic(func() {
					sz := szSig.Get()
					myui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
						design.AgentAvatar("owner", "owner", sz, p)
						design.AgentAvatar(FixtureName(d), "backend", sz, p)
						design.AgentAvatar(FixtureShortName(d), "frontend", sz, p)
						design.AvatarChip("VV", sz, p.Selected, p.Accent)
						design.AgentPill("BE", FixtureName(d), "backend", p)
					})
				})
			},
		},
		{
			ID: "engine-logo", Title: "Engine Logo", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.EngineLogo",
			Status: StatusReady, Summary: "VibeValley runtime engine badges (claude, codex, gemini, cursor, opencode).",
			Keywords: []string{"引擎", "运行时", "engine", "runtime", "logo"},
			Snippet:  "design.EngineLogo(\"claude\", 24, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				runtimes := []string{"claude", "codex", "gemini", "cursor", "opencode"}
				myui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
					for _, rt := range runtimes {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.EngineLogo(rt, 22, p)
							myui.Text(rt).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
						})
					}
				})
			},
		},
		{
			ID: "toast", Title: "Toast Stack", Group: GroupFeedback, Ring: 1,
			GoPath: "gui/widgets.ToastStack",
			Status: StatusReady, Summary: "Non-blocking transient toast queue with dismiss actions.",
			Keywords: []string{"轻提示", "通知", "toast", "snackbar"},
			Snippet:  "toasts := widgets.NewToastStack()\ntoasts.PushInfo(\"Saved\", \"Settings updated\")",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				ts := widgets.NewToastStack()
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					myui.Row().Style(style.Gap(8)).Children(func() {
						design.ActionButton("Push Info Toast", design.ButtonSecondary, p).
							Label("story-toast-info").
							OnClick(func() { ts.Push(time.Now(), "Story Toast", FixtureSubtitle(d), design.TagToneInfo, 4*time.Second) })
						design.ActionButton("Push Error Toast", design.ButtonDanger, p).
							Label("story-toast-err").
							OnClick(func() { ts.Push(time.Now(), "Delivery Failed", FixtureTitle(d), design.TagToneBad, 4*time.Second) })
					})
					myui.Dynamic(func() {
						_ = ts.Rev().Get()
						ts.Render(p)
					})
				})
			},
		},
		{
			ID: "notice-strip", Title: "Notice Strip", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.NoticeStrip",
			Status: StatusConverge, Summary: "Inline announcement and warning banner with optional CTA button.",
			Keywords: []string{"横幅", "公告", "提示条", "notice", "banner", "announcement"},
			Snippet:  "design.NoticeStrip(\"info\", \"Update ready\", \"Restart\", design.TagToneInfo, onClick, p)",
			Knobs: func(k *Knobs) {
				k.Enum("tone", "Tone", "info", "neutral", "info", "ok", "wait", "bad")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				toneSig := k.Enum("tone", "Tone", "info", "neutral", "info", "ok", "wait", "bad")
				myui.Dynamic(func() {
					design.NoticeStrip("info", FixtureSubtitle(d), "Inspect", parseTagTone(toneSig.Get()), func() {}, p)
				})
			},
		},
		{
			ID: "spinner", Title: "Spinner & Progress Ring", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Spinner / ProgressRing",
			Status: StatusReady, Summary: "Indeterminate spinner and determinate checklist progress ring.",
			Keywords: []string{"加载", "进度环", "spinner", "progress", "loading"},
			Snippet:  "design.ProgressRing(2, 5, p)",
			Knobs: func(k *Knobs) {
				k.Float("done", "Completed Steps", 3, 0, 5, 1)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				doneSig := k.Float("done", "Completed Steps", 3, 0, 5, 1)
				myui.Dynamic(func() {
					done := int(doneSig.Get())
					myui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
						design.Spinner(18, p.Accent)
						design.ProgressRing(done, 5, p)
						myui.Text(fmt.Sprintf("%d / 5", done)).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Ink)...)
					})
				})
			},
		},
		{
			ID: "skeleton", Title: "Skeleton", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Skeleton",
			Status: StatusReady, Summary: "Warm paper placeholder blocks for loading cards and lists.",
			Keywords: []string{"骨架屏", "占位", "skeleton", "placeholder"},
			Snippet:  "design.Skeleton(240, 14, 4, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(300)).Children(func() {
					myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						design.Skeleton(36, 36, 18, p)
						myui.Column().Style(style.Gap(6)).Children(func() {
							design.Skeleton(140, 12, 4, p)
							design.Skeleton(96, 10, 4, p)
						})
					})
					design.Skeleton(260, 10, 4, p)
					design.Skeleton(210, 10, 4, p)
				})
			},
		},
		{
			ID: "empty-state", Title: "Empty State", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.EmptyCard",
			Status: StatusConverge, Summary: "Structured empty view with title, guidance, primary CTA, and shortcut.",
			Keywords: []string{"空状态", "空白页", "empty", "zero"},
			Snippet:  "design.EmptyCard(\"No issues yet\", \"Create your first issue\", \"New Issue\", \"C\", onNew, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				design.EmptyCard(FixtureTitle(d), FixtureSubtitle(d), "New Issue", "C", func() {}, p)
			},
		},
		issueListStates(),
		{
			ID: "status-mark", Title: "Issue Status Mark", Group: GroupFeedback, Ring: 2,
			GoPath: "gui/components/blocks.IssueStatusMark",
			Status: StatusReady, Summary: "VibeValley issue lifecycle glyphs across all 6 workflow states.",
			Keywords: []string{"工单状态", "状态图标", "issue", "status", "mark"},
			Snippet:  "blocks.IssueStatusMark(protocol.IssueStatusInProgress, 16, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				statuses := []protocol.IssueStatus{
					protocol.IssueStatusBacklog,
					protocol.IssueStatusTodo,
					protocol.IssueStatusInProgress,
					protocol.IssueStatusInReview,
					protocol.IssueStatusDone,
					protocol.IssueStatusCanceled,
				}
				myui.Row().Style(style.Wrap(true), style.Gap(10)).Children(func() {
					for _, st := range statuses {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							blocks.IssueStatusMark(st, 16, p)
							myui.Text(core.IssueStatusLabel(st)).Style(style.FontSize(11), style.TextColor(p.Ink))
						})
					}
				})
			},
		},
	}
}

func issueListStates() StorySpec {
	state := func(k *Knobs) *myui.Signal[string] {
		return k.Enum("state", "List state", "empty", "empty", "error", "waiting", "long title")
	}
	return StorySpec{
		ID: "issue-list-states", Title: "Issue List States", Group: GroupFeedback, Ring: 0,
		GoPath: "gui/design.EmptyCard · NoticeStrip · Spinner · Ellipsis",
		Status: StatusReady, Summary: "Switch list states, retry a failed load or expand a long title at narrow widths.",
		Keywords: []string{"空状态", "错误", "重试", "等待", "极长文案", "empty", "error", "waiting", "overflow"},
		Snippet:  "design.NoticeStrip(\"warn\", \"Could not load issues.\", \"Retry\", design.TagToneBad, retry, p)",
		Knobs:    func(k *Knobs) { state(k) },
		Render: func(p design.Palette, k *Knobs, _ Dataset) {
			current := state(k)
			myui.Dynamic(func() {
				switch current.Get() {
				case "empty":
					design.EmptyCard("No issues yet", "Create an issue to track work here.", "New issue", "", func() { current.Set("long title") }, p)
				case "error":
					design.NoticeStrip("warn", "Could not load issues.", "Retry", design.TagToneBad, func() { current.Set("waiting") }, p)
				case "waiting":
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
						design.Spinner(16, p.Water)
						design.Text("Loading issues…", design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
						design.ActionButton("Cancel", design.ButtonSecondary, p).Style(style.NoShrink(true)).OnClick(func() { current.Set("empty") })
					})
				case "long title":
					full := myui.NewSignal(false)
					title := FixtureTitle(DataWorstCase)
					myui.Dynamic(func() {
						expanded := full.Get()
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8)).Children(func() {
							if expanded {
								design.Text(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
								design.ActionButton("Collapse", design.ButtonSecondary, p).Style(style.NoShrink(true)).OnClick(func() { full.Set(false) })
								return
							}
							design.Ellipsis(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
							design.ActionButton("Expand", design.ButtonSecondary, p).Style(style.NoShrink(true)).OnClick(func() { full.Set(true) })
						})
					})
				}
			})
		},
	}
}

func parseTagTone(name string) design.TagTone {
	switch name {
	case "info":
		return design.TagToneInfo
	case "ok":
		return design.TagToneOk
	case "wait":
		return design.TagToneWait
	case "bad":
		return design.TagToneBad
	default:
		return design.TagToneNeutral
	}
}

var storyListRowStyle = style.Of(
	style.Radius(6),
	style.Width(style.Percent(100)),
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
			GoPath: "gui/components/charts.StatCards",
			Status: StatusReady, Summary: "Responsive horizontal row of KPI metric cards with tabular numerals and delta chips.",
			Keywords: []string{"指标卡", "统计卡", "kpi", "stat", "metrics"},
			Snippet:  "charts.StatCards(items, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				items := []charts.StatCardItem{
					{Label: "Resolved Issues", Value: fmt.Sprintf("%d", FixtureCount(d)), Delta: "+18%", Tone: design.TagToneOk, Icon: "check"},
					{Label: "Active Agents", Value: "6", Delta: "100%", Tone: design.TagToneInfo, Icon: "agents"},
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
			GoPath: "gui/widgets.DataTable",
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
								myui.Text(fmt.Sprintf("%d", item.Count)).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Ink)...)
							}
						},
					})
				})
			},
		},
		{
			ID: "virtual-list", Title: "Virtual List", Group: GroupData, Ring: 1,
			GoPath: "github.com/egoist/mygo/ui.List",
			Status: StatusReady, Summary: "Fixed-row-height virtualized list handling thousands of items smoothly.",
			Keywords: []string{"虚拟列表", "滚动列表", "virtual", "list"},
			Snippet:  "myui.List(items, keyFn, renderRow).RowHeight(30).Select(sel)",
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
					myui.List(
						items,
						func(v int) int { return v },
						func(item int, _ myui.ListRow) {
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.PaddingX(8)).Children(func() {
								myui.Text(fmt.Sprintf("Row #%d · %s", item, FixtureShortName(d))).Style(style.FontSize(12), style.TextColor(p.Ink))
								design.CountPill(fmt.Sprintf("%d", item*3), false, p)
							})
						},
					).RowHeight(30).RowStyle(storyListRowStyle).Select(sel).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
				})
			},
		},
		chartCardStory("area-chart-card", "Area Chart Card", "gui/components/charts.AreaChartCard", chart.ChartTypeArea, []string{"面积图", "流量", "area", "chart"}),
		chartCardStory("line-chart-card", "Line Chart Card", "gui/components/charts.LineChartCard", chart.ChartTypeLine, []string{"折线图", "趋势", "line", "chart"}),
		chartCardStory("bar-chart-card", "Bar Chart Card", "gui/components/charts.BarChartCard", chart.ChartTypeBar, []string{"柱状图", "对比", "bar", "chart"}),
		chartCardStory("combo-chart-card", "Combo Chart Card", "gui/components/charts.ComboChartCard", chart.ChartTypeCombo, []string{"组合图", "双轴", "combo", "chart"}),
		chartCardStory("scatter-chart-card", "Scatter Chart Card", "gui/components/charts.ScatterChartCard", chart.ChartTypeScatter, []string{"散点图", "分布", "scatter", "chart"}),
		chartCardStory("heatmap-chart-card", "Heatmap Chart Card", "gui/components/charts.HeatmapChartCard", chart.ChartTypeHeatmap, []string{"热力图", "矩阵", "heatmap", "chart"}),
		{
			ID: "contributions-card", Title: "Contributions Card", Group: GroupData, Ring: 2,
			GoPath: "gui/components/charts.ContributionsCard",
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
			GoPath: "gui/components/charts.BarListCard",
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
			GoPath: "gui/components/charts.ActivityRingsCard",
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

func chartCardStory(id, title, goPath string, kind chart.ChartType, keywords []string) StorySpec {
	return StorySpec{
		ID:       id,
		Title:    title,
		Group:    GroupData,
		Ring:     2,
		GoPath:   goPath,
		Status:   StatusReady,
		Summary:  "Chart card with KPI header, range switcher, and GPU-painted kit/chart surface.",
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

func stories08Artifacts() []StorySpec {
	return []StorySpec{
		{
			ID: "markdown", Title: "VvMarkdown", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.VvMarkdown",
			Status: StatusReady, Summary: "Rich Papertrails Markdown renderer with headings, lists, and code blocks.",
			Keywords: []string{"文档", "富文本", "markdown", "rich"},
			Snippet:  "rich.VvMarkdown(p, rich.VvMarkdownProps{Source: src, Width: 560})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				rich.VvMarkdown(p, rich.VvMarkdownProps{
					Source: FixtureMarkdown(d),
					Width:  540,
				})
			},
		},
		{
			ID: "code-block", Title: "Code Block", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.CodeBlock",
			Status: StatusReady, Summary: "Syntax-highlighted Go/TS code block with line numbers and copy button.",
			Keywords: []string{"代码块", "高亮", "code", "syntax", "shiki"},
			Snippet:  "widgets.CodeBlock(p, widgets.CodeBlockOptions{Language: \"go\", Code: src, ShowLineNumbers: true})",
			Knobs: func(k *Knobs) {
				k.Bool("lineNums", "Line Numbers", true)
				k.Bool("wrap", "Wrap Lines", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				lnSig := k.Bool("lineNums", "Line Numbers", true)
				wrapSig := k.Bool("wrap", "Wrap Lines", false)
				myui.Dynamic(func() {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        "go",
						Code:            FixtureCode(d),
						ShowLineNumbers: lnSig.Get(),
						Wrap:            wrapSig.Get(),
						Highlight:       syntax.ShikiHighlight,
					})
				})
			},
		},
		{
			ID: "diff-view", Title: "Diff View", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.DiffView",
			Status: StatusReady, Summary: "Unified and split code diff viewer with hunk collapsing.",
			Keywords: []string{"差异", "对比", "diff", "git", "patch"},
			Snippet:  "widgets.DiffView(p, widgets.DiffViewOptions{Title: \"shell.go\", Lines: lines})",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Diff Mode", "unified", "unified", "split")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Diff Mode", "unified", "unified", "split")
				oldText, newText := FixtureDiffPair(d)
				lines := widgets.ComputeLineDiff(oldText, newText)
				myui.Dynamic(func() {
					mode := widgets.DiffUnified
					if modeSig.Get() == "split" {
						mode = widgets.DiffSplit
					}
					widgets.DiffView(p, widgets.DiffViewOptions{
						Title: "gui/shell/desktop/shell.go",
						Mode:  mode,
						Lines: lines,
					})
				})
			},
		},
		{
			ID: "block-editor", Title: "Block Editor", Group: GroupArtifacts, Ring: 1,
			GoPath: "github.com/egoist/mygo/ui/editor.View",
			Status: StatusReady, Summary: "Native mygo/ui/editor retained document editor primitive.",
			Keywords: []string{"块编辑器", "笔记", "editor", "blocks", "notes"},
			Snippet:  "editor.View(&editor.State{Buffer: editor.NewBuffer(text), SoftWrap: true})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				buf := editor.NewBuffer(FixtureTitle(d) + "\n\n" + FixtureSubtitle(d) + "\n- Zero-rebuild Run-Once MyGo 1.0 primitives")
				st := &editor.State{
					Buffer:          buf,
					Font:            editor.Font{Family: design.DefaultTypography.Sans, Size: 13},
					LineHeight:      1.5,
					SoftWrap:        true,
					LineNumbers:     editor.LineNumbersOff,
					NoIndentGuides:  true,
					NoFolding:       true,
					NoScrollPastEnd: true,
					Label:           "story-block-editor",
					Theme: &editor.Theme{
						Background: p.Page,
						Text:       p.Ink,
						LineNumber: p.Faint,
						Selection:  p.Selected,
					},
				}
				myui.Box().Style(
					style.Width(520),
					style.Height(180),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Radius(design.DefaultRadii.MD),
					style.Overflow(style.Clip),
				).Children(func() {
					editor.View(st).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Padding(8))
				})
			},
		},
		{
			ID: "issue-chip", Title: "Issue Chip", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.RenderIssueChip",
			Status: StatusReady, Summary: "Inline clickable #issue reference pill resolved from IssueDirectory.",
			Keywords: []string{"工单引用", "issue", "chip", "reference"},
			Snippet:  "rich.RenderIssueChip(p, 42, false, dir, onClick)",
			Knobs: func(k *Knobs) {
				k.Bool("compact", "Compact Chip", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				cmpSig := k.Bool("compact", "Compact Chip", false)
				issues := FixtureSampleIssues(d)
				entries := make([]rich.IssueEntry, len(issues))
				for i, iss := range issues {
					entries[i] = rich.IssueEntry{Number: iss.Number, Title: iss.Title, Status: string(iss.Status)}
				}
				rich.SetIssueDirectory(entries)
				myui.Dynamic(func() {
					cmp := cmpSig.Get()
					myui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
						for _, iss := range issues {
							rich.RenderIssueChip(p, uint32(iss.Number), cmp, nil, nil)
						}
					})
				})
			},
		},
		{
			ID: "file-link", Title: "File Link", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.RenderFileLink",
			Status: StatusReady, Summary: "Inline local source file link with line-range pill and icon.",
			Keywords: []string{"文件链接", "源码", "file", "link", "path"},
			Snippet:  "rich.RenderFileLink(p, parsed, \"view.go:1\", onClick)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				raw := "file:///Users/lucasay/orca/projects/vibevalley/gui/pages/story/view.go"
				parsed, _ := rich.ParseMarkdownLocalFileURL(raw)
				lbl := "gui/pages/story/view.go"
				if d == DataWorstCase {
					lbl = "gui/pages/story/extremely_long_unbreakable_filename_for_stress_test.go:1-999"
				}
				rich.RenderFileLink(p, parsed, lbl, func(string) {})
			},
		},
		{
			ID: "share-card", Title: "Share Card", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/sharecard.RenderShareCardView",
			Status: StatusReady, Summary: "Exportable paper editorial share card preview.",
			Keywords: []string{"分享卡", "海报", "share", "card", "export"},
			Snippet:  "sharecard.RenderShareCardView(cfg, nil, 0, 0)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				sharecard.RenderShareCardView(sharecard.ShareCardConfig{
					Text:        FixtureSubtitle(d),
					SourceLabel: FixtureTitle(d),
					AuthorLabel: FixtureName(d),
					ModelLabel:  "VibeValley Story",
					Timestamp:   "2026.12.09 17:30",
					Style:       sharecard.ShareCardStylePaper,
				}, nil, 0, 0)
			},
		},
		{
			ID: "git-changes", Title: "Git Changes Pane", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/git.ChangesPane",
			Status: StatusReady, Summary: "Staged/unstaged Git change list paired with commit bar and DiffView.",
			Keywords: []string{"变更", "提交", "git", "changes", "diff"},
			Snippet:  "git.ChangesPane(p, git.ChangesPaneProps{Changes: items, CommitMsg: msgSig, ListWidth: wSig})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				msgSig := myui.NewSignal("feat(story): add component catalog")
				wSig := myui.NewSignal[float32](220)
				oldText, newText := FixtureDiffPair(d)
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(240)).Children(func() {
					git.ChangesPane(p, git.ChangesPaneProps{
						Zh:               true,
						CommitMsg:        msgSig,
						ListWidth:        wSig,
						Changes:          FixtureGitChanges(d),
						CommitsCount:     4,
						DiffMode:         widgets.DiffUnified,
						SelectedDiffPath: "gui/shell/desktop/shell.go",
						DiffOldText:      oldText,
						DiffNewText:      newText,
					})
				})
			},
		},
		{
			ID: "files-pane", Title: "Workspace Files Pane", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/workspace.FilesPane",
			Status: StatusReady, Summary: "Repository file tree + open file tabs workspace pane.",
			Keywords: []string{"文件树", "工作区", "files", "workspace", "explorer"},
			Snippet:  "workspace.FilesPane(p, workspace.FilesPaneProps{RepoName: \"vibevalley\", Tree: nodes})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				wSig := myui.NewSignal[float32](200)
				visSig := myui.NewSignal(true)
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(200)).Children(func() {
					workspace.FilesPane(p, workspace.FilesPaneProps{
						RepoName:       "vibevalley",
						Tree:           FixtureFileTree(d),
						ExpandedDirs:   map[string]bool{"gui": true, "gui/pages": true},
						OpenFiles:      []workspace.OpenFileTab{{Path: "gui/pages/story/view.go", Title: "view.go"}},
						ActiveOpenFile: "gui/pages/story/view.go",
						TreeWidth:      wSig,
						TreeVisible:    visSig,
						RenderOpenFile: func(tab workspace.OpenFileTab) {
							myui.Box().Style(style.Padding(12)).Children(func() {
								myui.Text("Preview: "+tab.Path).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
							})
						},
					})
				})
			},
		},
		{
			ID: "canvas-host", Title: "GPU Canvas Host", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.CanvasHost",
			Status: StatusReady, Summary: "Direct mygo/ui GPU Painter surface for whiteboards, charts, and 2D/3D scenes.",
			Keywords: []string{"画布", "白板", "canvas", "painter", "gpu"},
			Snippet:  "widgets.CanvasHost(p, widgets.CanvasHostOptions{Label: \"demo\", Draw: drawFn})",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				cam := widgets.DefaultCameraState()
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(140)).Children(func() {
					widgets.CanvasHost(p, widgets.CanvasHostOptions{
						Label:      "story-demo-canvas",
						Kind:       widgets.HostWhiteboard,
						Camera:     &cam,
						Background: p.Card,
						Draw: func(pt *myui.Painter, vp myui.Rect, _ widgets.CameraState) {
							pt.Fill(myui.Rect{X: vp.X + 16, Y: vp.Y + 16, W: 96, H: 52}, p.Selected, 6)
							pt.Fill(myui.Rect{X: vp.X + 136, Y: vp.Y + 32, W: 112, H: 60}, p.Side, 6)
							pt.Fill(myui.Rect{X: vp.X + 24, Y: vp.Y + 24, W: 24, H: 24}, p.Accent, 4)
						},
					})
				})
			},
		},
	}
}

package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func stories04Navigation() []StorySpec {
	return []StorySpec{
		{
			ID: "breadcrumb", Title: "Breadcrumb", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Breadcrumb", BoardUI: "https://www.boardui.com/components/breadcrumb",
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
					}).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				})
			},
		},
		{
			ID: "pagination", Title: "Pagination", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Pagination", BoardUI: "https://www.boardui.com/components/pagination",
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
							style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint),
						)
					})
				})
			},
		},
		{
			ID: "drawer", Title: "Drawer", Group: GroupNavigation, Ring: 1,
			GoPath: "gui/widgets.Drawer", BoardUI: "https://www.boardui.com/components/drawer",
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
								style.Font(design.DefaultTypography.Sans),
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
			GoPath: "gui/design.Tabs", BoardUI: "https://www.boardui.com/components/tabs",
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
					{ID: "diff", Label: "Diff", Icon: "git", Count: 3},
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
			GoPath: "gui/design.Accordion", BoardUI: "https://www.boardui.com/components/accordion",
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
			GoPath: "gui/design.Collapsible", BoardUI: "https://www.boardui.com/components/accordion",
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
			GoPath: "gui/design.Divider / PillDivider", BoardUI: "https://www.boardui.com/components/divider",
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
			GoPath: "gui/design.PopoverSurface / MenuRow / MenuDivider", BoardUI: "https://www.boardui.com/components/dropdown",
			Status: StatusConverge, Summary: "Floating menu surface with icon rows, shortcuts, dividers, and danger actions.",
			Keywords: []string{"菜单", "下拉菜单", "右键菜单", "menu", "dropdown", "context"},
			Snippet:  "design.PopoverSurface(220, p, func() { design.MenuRow(\"copy\", \"Copy\", \"⌘C\", false, p) })",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				design.PopoverSurface(220, p, func() {
					design.MenuRow("copy", "Copy Link", "⌘C", false, p)
					design.MenuRow("terminal", "Open Terminal", "⌘T", false, p)
					design.MenuDivider(p)
					design.MenuRow("trash", "Delete Item", "⌫", true, p)
				})
			},
		},
		{
			ID: "popover", Title: "Popover", Group: GroupNavigation, Ring: 0,
			GoPath: "gui/design.Popover", BoardUI: "https://www.boardui.com/components/popover",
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
			GoPath: "gui/design.Dialog / gui/widgets.ModalDialog", BoardUI: "https://www.boardui.com/components/modal",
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
			GoPath: "gui/design.Tooltip / TooltipBox", BoardUI: "https://www.boardui.com/components/tooltip",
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
			GoPath: "gui/widgets.CommandPaletteWithLabels", BoardUI: "https://www.boardui.com/components/command-palette",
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
				widgets.CommandPaletteWithLabels(p, k.LayerStack, st, items, widgets.CommandPaletteLabels{
					Placeholder: "Search commands...",
					EmptyText:   "No matches",
					ClearLabel:  "Close",
				})
			},
		},
		{
			ID: "tree-view", Title: "Tree View", Group: GroupNavigation, Ring: 1,
			GoPath: "gui/widgets.TreeView", BoardUI: "https://www.boardui.com/components/tree-view",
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

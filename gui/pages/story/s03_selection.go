package story

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func stories03Selection() []StorySpec {
	return []StorySpec{
		{
			ID: "checkbox", Title: "Checkbox", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Checkbox", BoardUI: "https://www.boardui.com/components/checkbox",
			Status: StatusReady, Summary: "Run-Once signal-bound checkbox with zero-rebuild checked styling.",
			Keywords: []string{"复选框", "勾选", "checkbox", "toggle"},
			Snippet:  "design.Checkbox(checkedSig, \"Enable telemetry\", p)",
			Knobs: func(k *Knobs) {
				k.Bool("checked", "Checked", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				chk := k.Bool("checked", "Checked", true)
				label := "Run contract tests on save"
				if d == DataWorstCase {
					label = FixtureTitle(d)
				}
				design.Checkbox(chk, label, p).Label("story-demo-checkbox")
			},
		},
		{
			ID: "switch", Title: "Switch", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Switch / ToggleSwitch", BoardUI: "https://www.boardui.com/components/switch",
			Status: StatusConverge, Summary: "Binary toggle switch bound directly to *myui.Signal[bool].",
			Keywords: []string{"开关", "切换", "switch", "toggle"},
			Snippet:  "design.Switch(onSig, \"Auto-update\", p)",
			Knobs: func(k *Knobs) {
				k.Bool("on", "Enabled", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				onSig := k.Bool("on", "Enabled", true)
				label := "Live reload preview"
				if d == DataWorstCase {
					label = FixtureTitle(d)
				}
				design.Switch(onSig, label, p).Label("story-demo-switch")
			},
			Variants: []Variant{
				{Name: "On", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.ToggleSwitch(true, "Enabled", func() {}, p) }},
				{Name: "Off", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.ToggleSwitch(false, "Disabled", func() {}, p) }},
			},
		},
		{
			ID: "segmented-control", Title: "Segmented Control", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Segmented / SegmentedControl / SegmentedControlBlock", BoardUI: "https://www.boardui.com/components/segmented-control",
			Status: StatusConverge, Summary: "Mutually exclusive inline and block segmented view switchers.",
			Keywords: []string{"分段控制", "切换器", "segmented", "tabs", "switch"},
			Snippet:  "design.SegmentedControl(opts, activeID, onChange, p)",
			Knobs: func(k *Knobs) {
				k.Enum("active", "Active Option", "kanban", "kanban", "list", "gantt", "cal")
				k.Bool("block", "Full Width Block", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				actSig := k.Enum("active", "Active Option", "kanban", "kanban", "list", "gantt", "cal")
				blkSig := k.Bool("block", "Full Width Block", false)
				opts := []design.SegmentedOption{
					{ID: "kanban", Label: "Kanban"},
					{ID: "list", Label: "List"},
					{ID: "gantt", Label: "Gantt"},
					{ID: "cal", Label: "Calendar"},
				}
				if d == DataWorstCase {
					opts[0].Label = "Kanban-Board-Very-Long"
					opts[1].Label = "列表视图🚀"
				}
				myui.Dynamic(func() {
					active := actSig.Get()
					if blkSig.Get() {
						design.SegmentedControlBlock(opts, active, func(id string) { actSig.Set(id) }, p)
					} else {
						design.SegmentedControl(opts, active, func(id string) { actSig.Set(id) }, p)
					}
				})
			},
		},
		{
			ID: "combobox", Title: "Combobox", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Combobox", BoardUI: "https://www.boardui.com/components/combobox",
			Status: StatusReady, Summary: "Searchable paper dropdown backed by MyGo headless ComboboxBase.",
			Keywords: []string{"组合框", "下拉搜索", "combobox", "autocomplete", "select"},
			Snippet:  "design.Combobox(querySig, design.ComboboxOptions{Placeholder: \"Pick runtime...\"}, p)",
			Knobs: func(k *Knobs) {
				k.String("query", "Filter Query", "")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				qSig := k.String("query", "Filter Query", "")
				ph := "Search runtime..."
				if d == DataWorstCase {
					ph = FixtureEmail(d)
				}
				myui.Box().Style(style.Width(280)).Children(func() {
					design.Combobox(qSig, design.ComboboxOptions{
						Placeholder: ph,
					}, p)
				})
			},
		},
		{
			ID: "tag-group", Title: "Tag Group", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Tag / SoftChip", BoardUI: "https://www.boardui.com/components/tag-group",
			Status: StatusConverge, Summary: "Interactive multi-label tag strip for filtering and categorization.",
			Keywords: []string{"标签组", "筛选标签", "tags", "chips", "filter"},
			Snippet:  "design.SoftChip(\"Backend\", p.AccentSoft, p.Accent, p.Accent, \"\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("selected", "Selected Tag", "Backend", "Backend", "Gateway", "Security")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				selSig := k.Enum("selected", "Selected Tag", "Backend", "Backend", "Gateway", "Security")
				tags := FixtureTags(d)
				myui.Dynamic(func() {
					cur := selSig.Get()
					myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
						for _, t := range tags {
							label := t
							tone := design.TagToneNeutral
							if cur == label {
								tone = design.TagToneInfo
							}
							design.Tag(label, tone, p).OnClick(func() { selSig.Set(label) })
						}
					})
				})
			},
		},
		{
			ID: "priority-bars", Title: "Priority Bars", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.PriorityBars", BoardUI: "https://www.boardui.com/components/meter",
			Status: StatusReady, Summary: "4-level issue priority signal bars (urgent, high, medium, low).",
			Keywords: []string{"优先级", "priority", "bars", "urgent"},
			Snippet:  "design.PriorityBars(\"high\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("priority", "Priority", "high", "urgent", "high", "medium", "low")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				prioSig := k.Enum("priority", "Priority", "high", "urgent", "high", "medium", "low")
				myui.Dynamic(func() {
					prio := prioSig.Get()
					myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						design.PriorityBars(prio, p)
						myui.Text(prio).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
					})
				})
			},
			Variants: []Variant{
				{Name: "Urgent", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.PriorityBars("urgent", p) }},
				{Name: "High", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.PriorityBars("high", p) }},
				{Name: "Medium", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.PriorityBars("medium", p) }},
				{Name: "Low", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.PriorityBars("low", p) }},
			},
		},
		{
			ID: "channel-tile", Title: "Channel Tile", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.ChannelTile", BoardUI: "https://www.boardui.com/components/avatar",
			Status: StatusReady, Summary: "Deterministic warm monogram tile for channels and workspaces.",
			Keywords: []string{"频道图标", "channel", "tile", "monogram"},
			Snippet:  "design.ChannelTile(\"general\", 32, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				names := []string{"general", "backend", "design", "ops", FixtureShortName(d)}
				myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
					for _, name := range names {
						design.ChannelTile(name, 32, p)
					}
				})
			},
		},
		{
			ID: "theme-toggle", Title: "Theme Toggle", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.LightPalette / DarkPalette", BoardUI: "https://www.boardui.com/components/theme-toggle",
			Status: StatusConverge, Summary: "Papertrails Warm Light vs Warm Dark appearance preview toggle.",
			Keywords: []string{"主题切换", "深色", "浅色", "theme", "dark", "light"},
			Snippet:  "design.SegmentedControl(themeOpts, activeTheme, onThemeChange, p)",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Theme Mode", "light", "light", "dark", "system")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				modeSig := k.Enum("mode", "Theme Mode", "light", "light", "dark", "system")
				opts := []design.SegmentedOption{
					{ID: "light", Label: "Light"},
					{ID: "dark", Label: "Dark"},
					{ID: "system", Label: "System"},
				}
				myui.Dynamic(func() {
					design.SegmentedControl(opts, modeSig.Get(), func(id string) { modeSig.Set(id) }, p)
				})
			},
		},
	}
}

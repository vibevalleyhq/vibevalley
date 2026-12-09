package story

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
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
			ID: "checkbox-card", Title: "Checkbox Card", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.CheckboxCard", BoardUI: "https://www.boardui.com/components/checkbox-card",
			Status: StatusReady, Summary: "Selectable card row backed by CheckboxBase with title and description.",
			Keywords: []string{"复选卡片", "卡片勾选", "checkbox", "card"},
			Snippet:  "design.CheckboxCard(checkedSig, \"Auto-format\", \"Run gofmt on save\", p)",
			Knobs: func(k *Knobs) {
				k.Bool("checked", "Checked", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				chk := k.Bool("checked", "Checked", true)
				myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(420)).Children(func() {
					design.CheckboxCard(chk, FixtureTitle(d), FixtureSubtitle(d), p)
				})
			},
		},
		{
			ID: "radio", Title: "Radio Group", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Radio", BoardUI: "https://www.boardui.com/components/radio",
			Status: StatusReady, Summary: "Vertical radio option group backed by myui.RadioGroup and RadioBase.",
			Keywords: []string{"单选框", "单选组", "radio", "choice"},
			Snippet:  "design.Radio(selSig, options, p)",
			Knobs: func(k *Knobs) {
				k.Enum("choice", "Selected", "fast", "fast", "balanced", "thorough")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				sel := k.Enum("choice", "Selected", "fast", "fast", "balanced", "thorough")
				opts := []design.RadioOption{
					{Value: "fast", Label: "Fast", Desc: "Lowest latency for quick edits"},
					{Value: "balanced", Label: "Balanced", Desc: FixtureSubtitle(d)},
					{Value: "thorough", Label: "Thorough", Desc: "Full contract and ward verification"},
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(380)).Children(func() {
					design.Radio(sel, opts, p)
				})
			},
		},
		{
			ID: "radio-card", Title: "Radio Card", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.RadioCard", BoardUI: "https://www.boardui.com/components/radio-card",
			Status: StatusReady, Summary: "Card-styled mutually exclusive radio choices with active accent border.",
			Keywords: []string{"单选卡片", "选项卡片", "radio", "card"},
			Snippet:  "design.RadioCard(selSig, \"local\", \"Local SQLite\", \"Zero external deps\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("storage", "Storage", "sqlite", "sqlite", "postgres")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				sel := k.Enum("storage", "Storage", "sqlite", "sqlite", "postgres")
				myui.RadioGroup(func() {
					design.RadioCard(sel, "sqlite", "Local SQLite", "Single-file embedded store with zero CGo.", p)
					design.RadioCard(sel, "postgres", FixtureTitle(d), FixtureSubtitle(d), p)
				}).Style(style.Direction(style.Vertical), style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(420))
			},
		},
		{
			ID: "switch", Title: "Switch", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Switch / ToggleSwitch", BoardUI: "https://www.boardui.com/components/switch",
			Status: StatusReady, Summary: "Binary toggle switch bound directly to *myui.Signal[bool].",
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
			ID: "switch-card", Title: "Switch Card", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.SwitchCard", BoardUI: "https://www.boardui.com/components/switch-card",
			Status: StatusReady, Summary: "Settings-style card with title, description, and trailing binary switch.",
			Keywords: []string{"开关卡片", "设置行", "switch", "card", "settings"},
			Snippet:  "design.SwitchCard(onSig, \"Reduced Motion\", \"Disable pulse and shimmer animations\", p)",
			Knobs: func(k *Knobs) {
				k.Bool("on", "Enabled", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				onSig := k.Bool("on", "Enabled", true)
				myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(420)).Children(func() {
					design.SwitchCard(onSig, FixtureTitle(d), FixtureSubtitle(d), p)
				})
			},
		},
		{
			ID: "select", Title: "Select", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Select", BoardUI: "https://www.boardui.com/components/select",
			Status: StatusReady, Summary: "Dropdown selector backed by SelectBaseOpen with anchored option popup.",
			Keywords: []string{"下拉选择", "选择器", "select", "dropdown"},
			Snippet:  "design.Select(selSig, openSig, options, \"Choose model...\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("value", "Selected", "gemini", "gemini", "claude", "codex")
				k.Bool("open", "Popup Open", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				sel := k.Enum("value", "Selected", "gemini", "gemini", "claude", "codex")
				open := k.Bool("open", "Popup Open", false)
				opts := []design.SelectOption{
					{Value: "gemini", Label: "Gemini 4 Neon", Icon: "idea"},
					{Value: "claude", Label: "Claude Sonnet", Icon: "terminal"},
					{Value: "codex", Label: FixtureName(d), Icon: "git"},
				}
				myui.Box().Style(style.Width(260)).Children(func() {
					design.Select(sel, open, opts, "Select runtime...", p)
				})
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
			GoPath: "gui/design.TagGroup", BoardUI: "https://www.boardui.com/components/tag-group",
			Status: StatusReady, Summary: "Wrapping collection of interactive toggleable and removable tags.",
			Keywords: []string{"标签组", "筛选标签", "tags", "chips", "filter"},
			Snippet:  "design.TagGroup(items, onToggle, onRemove, \"No tags\", p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				raw := FixtureTags(d)
				items := make([]design.TagGroupItem, len(raw))
				for i, label := range raw {
					items[i] = design.TagGroupItem{
						ID:       label,
						Label:    label,
						Selected: i == 0,
						Tone:     design.TagToneNeutral,
					}
				}
				rev := myui.NewSignal(0)
				myui.Dynamic(func() {
					_ = rev.Get()
					design.TagGroup(items, func(id string) {
						for i := range items {
							if items[i].ID == id {
								items[i].Selected = !items[i].Selected
							}
						}
						rev.Set(rev.Peek() + 1)
					}, func(id string) {
						next := make([]design.TagGroupItem, 0, len(items))
						for _, it := range items {
							if it.ID != id {
								next = append(next, it)
							}
						}
						items = next
						rev.Set(rev.Peek() + 1)
					}, "All tags removed", p)
				})
			},
		},
		{
			ID: "date-calendar", Title: "Date Calendar", Group: GroupSelection, Ring: 1,
			GoPath: "gui/widgets.DateCalendar", BoardUI: "https://www.boardui.com/components/date-calendar",
			Status: StatusReady, Summary: "Month calendar grid with previous/next navigation backed by YYYY-MM-DD signal.",
			Keywords: []string{"日历", "日期选择", "calendar", "date", "month"},
			Snippet:  "widgets.DateCalendar(dateSig, p)",
			Knobs: func(k *Knobs) {
				k.String("date", "Selected Date", "2026-12-09")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				dateSig := k.String("date", "Selected Date", "2026-12-09")
				widgets.DateCalendar(dateSig, p)
			},
		},
		{
			ID: "date-picker", Title: "Date Picker", Group: GroupSelection, Ring: 1,
			GoPath: "gui/widgets.DatePicker", BoardUI: "https://www.boardui.com/components/date-picker",
			Status: StatusReady, Summary: "Date trigger button with an anchored DateCalendar popover.",
			Keywords: []string{"日期选择器", "日期", "datepicker", "calendar", "popover"},
			Snippet:  "widgets.DatePicker(dateSig, openSig, \"Pick a date\", p)",
			Knobs: func(k *Knobs) {
				k.String("date", "Selected Date", "2026-12-09")
				k.Bool("open", "Calendar Open", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				dateSig := k.String("date", "Selected Date", "2026-12-09")
				openSig := k.Bool("open", "Calendar Open", false)
				widgets.DatePicker(dateSig, openSig, "Pick target date", p)
			},
		},
		{
			ID: "color-picker", Title: "Color Picker", Group: GroupSelection, Ring: 1,
			GoPath: "gui/widgets.ColorPicker", BoardUI: "https://www.boardui.com/components/color-picker",
			Status: StatusReady, Summary: "Swatch grid, hex TextField, and synchronized RGB sliders.",
			Keywords: []string{"取色器", "颜色选择", "color", "swatch", "hex", "rgb"},
			Snippet:  "widgets.ColorPicker(hexSig, nil, p)",
			Knobs: func(k *Knobs) {
				k.String("hex", "Hex Color", "#4D7A2A")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				hexSig := k.String("hex", "Hex Color", "#4D7A2A")
				widgets.ColorPicker(hexSig, nil, p)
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

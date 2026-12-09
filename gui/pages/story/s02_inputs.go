package story

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func stories02Inputs() []StorySpec {
	return []StorySpec{
		{
			ID: "button", Title: "Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.ActionButton / ActionButtonWithIcon", BoardUI: "https://www.boardui.com/components/button",
			Status: StatusConverge, Summary: "Primary, Secondary, Ghost, and Danger action buttons with optional leading icons.",
			Keywords: []string{"按钮", "提交", "操作", "action", "cta", "primary"},
			Snippet:  "design.ActionButtonWithIcon(\"add\", \"New Issue\", design.ButtonPrimary, p)",
			Knobs: func(k *Knobs) {
				k.Enum("variant", "Variant", "primary", "primary", "secondary", "ghost", "danger")
				k.Bool("withIcon", "Leading Icon", true)
				k.String("label", "Button Label", "Create Issue")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				varSig := k.Enum("variant", "Variant", "primary", "primary", "secondary", "ghost", "danger")
				iconSig := k.Bool("withIcon", "Leading Icon", true)
				lblSig := k.String("label", "Button Label", "Create Issue")
				myui.Dynamic(func() {
					v := parseButtonVariant(varSig.Get())
					lbl := lblSig.Get()
					if d == DataWorstCase {
						lbl = FixtureTitle(d)
					}
					if iconSig.Get() {
						design.ActionButtonWithIcon("add", lbl, v, p).Label("story-demo-button")
					} else {
						design.ActionButton(lbl, v, p).Label("story-demo-button")
					}
				})
			},
			Variants: []Variant{
				{Name: "Primary", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.ActionButton("Primary", design.ButtonPrimary, p) }},
				{Name: "Secondary", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.ActionButton("Secondary", design.ButtonSecondary, p) }},
				{Name: "Ghost", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.ActionButton("Ghost", design.ButtonGhost, p) }},
				{Name: "Danger", Render: func(p design.Palette, _ *Knobs, _ Dataset) { design.ActionButton("Danger", design.ButtonDanger, p) }},
			},
		},
		{
			ID: "icon-button", Title: "Icon Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.IconButton / CompactIconButton / IconToggleButton", BoardUI: "https://www.boardui.com/components/button",
			Status: StatusConverge, Summary: "Square icon-only triggers including active toggle, compact, and danger tones.",
			Keywords: []string{"图标按钮", "icon", "toggle", "compact"},
			Snippet:  "design.IconButton(\"refresh\", \"Refresh\", false, p)",
			Knobs: func(k *Knobs) {
				k.Bool("active", "Active State", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				actSig := k.Bool("active", "Active State", false)
				myui.Dynamic(func() {
					act := actSig.Get()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.IconButton("refresh", "Refresh", act, p)
						design.IconButtonDanger("trash", "Delete", p)
						design.CompactIconButton("copy", "Copy", design.CompactToneDefault, p)
						design.IconToggleButton("pin", 14, "Pin", act, p)
					})
				})
			},
		},
		{
			ID: "close-button", Title: "Close Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.IconButton(\"close\", ...)", BoardUI: "https://www.boardui.com/components/close-button",
			Status: StatusConverge, Summary: "Compact dismiss trigger for drawers, modals, cards, and banners.",
			Keywords: []string{"关闭按钮", "dismiss", "close", "x"},
			Snippet:  "design.IconButton(\"close\", \"Close\", false, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					design.IconButton("close", "Close", false, p)
					design.CompactIconButton("close", "Dismiss", design.CompactToneDefault, p)
					design.IconButtonDanger("close", "Force Close", p)
				})
			},
		},
		{
			ID: "button-group", Title: "Button Group", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.FloatingPill / PillDivider", BoardUI: "https://www.boardui.com/components/button-group",
			Status: StatusConverge, Summary: "Fused floating toolbar group with hairline dividers.",
			Keywords: []string{"按钮组", "工具条", "group", "pill"},
			Snippet:  "design.FloatingPill(p, func() { ... })",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				design.FloatingPill(p, func() {
					design.IconButton("search", "Search", false, p)
					design.PillDivider(p)
					design.IconButton("filter", "Filter", true, p)
					design.PillDivider(p)
					design.IconButton("settings", "Display", false, p)
				})
			},
		},
		{
			ID: "input", Title: "Text Input", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.TextField", BoardUI: "https://www.boardui.com/components/input",
			Status: StatusConverge, Summary: "Single-line signal-bound text input preserving caret & IME state.",
			Keywords: []string{"输入框", "文本", "textfield", "input", "form"},
			Snippet:  "design.TextField(valSig, \"Enter title...\", p)",
			Knobs: func(k *Knobs) {
				k.String("value", "Input Value", "shenkuo@vibevalley.dev")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				valSig := k.String("value", "Input Value", "shenkuo@vibevalley.dev")
				ph := "Enter email or identifier..."
				if d == DataWorstCase {
					ph = FixtureEmail(d)
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
					design.TextField(valSig, ph, p).Label("story-demo-textfield")
					myui.Dynamic(func() {
						myui.Text("Value: " + valSig.Get()).Style(
							style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint),
						)
					})
				})
			},
		},
		{
			ID: "textarea", Title: "Textarea", Group: GroupInputs, Ring: 0,
			GoPath: "mygo/ui.TextArea", BoardUI: "https://www.boardui.com/components/textarea",
			Status: StatusConverge, Summary: "Multi-line native text editor with paper surface framing.",
			Keywords: []string{"多行输入", "文本域", "textarea", "multiline"},
			Snippet:  "myui.TextArea(sig).Placeholder(\"Write notes...\").Style(style.Height(96))",
			Knobs: func(k *Knobs) {
				k.String("body", "Body Text", "Drafting release checklist for Story workbench...")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				bodySig := k.String("body", "Body Text", "Drafting release checklist for Story workbench...")
				myui.TextArea(bodySig).
					Placeholder("Write multi-line prompt or note...").
					Label("story-demo-textarea").
					Style(
						style.Width(style.Percent(100)),
						style.Height(96),
						style.Padding(10),
						style.Background(p.Card),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(design.DefaultRadii.MD),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeSM.Size),
						style.TextColor(p.Ink),
					)
			},
		},
		{
			ID: "search-field", Title: "Search Field", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.SearchField / SearchFieldWithHint", BoardUI: "https://www.boardui.com/components/search-field",
			Status: StatusConverge, Summary: "Search input with magnifying glass icon, clear trigger, and shortcut hint.",
			Keywords: []string{"搜索框", "过滤", "search", "query", "find"},
			Snippet:  "design.SearchFieldWithHint(querySig, \"Search issues...\", \"⌘K\", p)",
			Knobs: func(k *Knobs) {
				k.String("query", "Search Query", "")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				qSig := k.String("query", "Search Query", "")
				ph := "Search components..."
				if d == DataWorstCase {
					ph = FixtureTitle(d)
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
					design.SearchField(qSig, ph, p).Label("story-demo-searchfield")
					design.SearchFieldWithHint(qSig, ph, "⌘K", p).Label("story-demo-searchfield-hint")
				})
			},
		},
		{
			ID: "icon-caret-button", Title: "Caret Trigger", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.IconCaretButton", BoardUI: "https://www.boardui.com/components/dropdown",
			Status: StatusReady, Summary: "Icon trigger with rotating caret indicator for menus and selectors.",
			Keywords: []string{"下拉触发", "caret", "dropdown", "trigger"},
			Snippet:  "design.IconCaretButton(\"filter\", \"Filter\", open, p)",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Open State", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				openSig := k.Bool("open", "Open State", false)
				myui.Dynamic(func() {
					open := openSig.Get()
					design.IconCaretButton("filter", "Filter options", open, p).
						Label("story-demo-caret").
						OnClick(func() { openSig.Set(!open) })
				})
			},
		},
		{
			ID: "token-input", Title: "Token Input Chips", Group: GroupInputs, Ring: 2,
			GoPath: "gui/components/chat.InlinePartChip", BoardUI: "https://www.boardui.com/components/token-input",
			Status: StatusConverge, Summary: "Removable inline @mention, #issue, and file reference chips for composers.",
			Keywords: []string{"标签输入", "提及", "token", "mention", "chip"},
			Snippet:  "chat.InlinePartChip(p, chat.DraftInlinePart{Kind: \"file\", Label: \"view.go\"}, onRemove)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				parts := []chat.DraftInlinePart{
					{Key: "p1", Kind: "file", Token: "@gui/pages/story/view.go", Label: "gui/pages/story/view.go"},
					{Key: "p2", Kind: "skill", Token: "/" + FixtureName(d), Label: "/" + FixtureName(d)},
					{Key: "p3", Kind: "issue", Token: "#42", Label: "#42"},
				}
				myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					for _, part := range parts {
						chat.InlinePartChip(p, part, func() {})
					}
				})
			},
		},
	}
}

func parseButtonVariant(name string) design.ButtonVariant {
	switch name {
	case "primary":
		return design.ButtonPrimary
	case "ghost":
		return design.ButtonGhost
	case "danger":
		return design.ButtonDanger
	default:
		return design.ButtonSecondary
	}
}

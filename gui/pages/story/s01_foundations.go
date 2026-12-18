package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func stories01Foundations() []StorySpec {
	return []StorySpec{
		{
			ID: "color", Title: "Color Palette", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.Palette",
			Status: StatusReady, Summary: "Warm paper 4-surface elevation tokens and semantic accents.",
			Keywords: []string{"颜色", "色板", "调色板", "palette", "surface", "accent"},
			Snippet:  "p := design.LightPalette // or design.DarkPalette\nmyui.Box().Style(style.Background(p.Surface), style.BorderColor(p.Line))",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				swatches := []struct {
					name string
					c    style.Color
				}{
					{"Rail", p.Rail}, {"Side", p.Side}, {"Page", p.Page}, {"Card", p.Card},
					{"Elevated", p.Elevated}, {"Accent", p.Accent}, {"Leaf", p.Leaf},
					{"Water", p.Water}, {"Wheat", p.Wheat}, {"Berry", p.Berry},
					{"Ink", p.Ink}, {"Muted", p.Muted},
				}
				myui.Row().Style(style.Wrap(true), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					for _, sw := range swatches {
						myui.Column().Style(
							style.Width(96), style.Padding(8), style.Gap(6),
							style.Background(p.Card), style.BorderWidth(1), style.BorderColor(p.Line),
							style.Radius(design.DefaultRadii.MD),
						).Children(func() {
							myui.Box().Style(
								style.Width(style.Percent(100)), style.Height(28),
								style.Radius(design.DefaultRadii.SM), style.Background(sw.c),
								style.BorderWidth(1), style.BorderColor(p.Line),
							)
							myui.Text(sw.name).Style(
								design.FontMono(),
								style.FontSize(10), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink),
							)
						})
					}
				})
			},
		},
		{
			ID: "typography", Title: "Typography Scale", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.TypographyTokens",
			Status: StatusReady, Summary: "Sans, Mono, Tabular numerals, EllipsisText, and MiddlePathText.",
			Keywords: []string{"字体", "排版", "字号", "text", "mono", "tabular"},
			Snippet:  "myui.Text(\"42\").Style(design.TabularTextStyle(design.DefaultTypography.SizeLG, 600, p.Ink)...)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				scales := []struct {
					name string
					sc   design.TextScale
				}{
					{"2XL", design.DefaultTypography.Size2XL},
					{"XL", design.DefaultTypography.SizeXL},
					{"LG", design.DefaultTypography.SizeLG},
					{"Base", design.DefaultTypography.SizeBase},
					{"SM", design.DefaultTypography.SizeSM},
					{"XS", design.DefaultTypography.SizeXS},
					{"2XS", design.DefaultTypography.Size2XS},
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					for _, s := range scales {
						myui.Row().Style(style.Gap(10), style.Align(style.Center), style.Width(style.Percent(100))).Children(func() {
							myui.Text(s.name).Style(
								style.Width(36), design.FontMono(),
								style.FontSize(10), style.TextColor(p.Faint),
							)
							design.EllipsisText(FixtureTitle(d), design.TextStyle(s.sc, design.FontWeightRegular, p.Ink)...)
						})
					}
					myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						myui.Text("PATH").Style(style.Width(36), design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
						design.MiddlePathText("/Users/lucasay/orca/projects/vibevalley/gui/pages/story/view.go", design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
					})
				})
			},
		},
		{
			ID: "radius-shadow", Title: "Radii & Surfaces", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.RadiusTokens",
			Status: StatusReady, Summary: "Corner radii tokens paired with Card, FloatingCard, SurfaceCard, and ColumnWell.",
			Keywords: []string{"圆角", "阴影", "卡片", "card", "radius", "elevation"},
			Snippet:  "design.Card(p, func() { myui.Text(\"Card body\") })",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				myui.Row().Style(style.Wrap(true), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					design.Card(p, func() {
						myui.Text("Card (MD)").Style(style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
						design.EllipsisText(FixtureSubtitle(d), style.FontSize(11), style.TextColor(p.Muted))
					}).Style(style.Width(170))
					design.FloatingCard(p, func() {
						myui.Text("FloatingCard").Style(style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
						myui.Text("Elevated surface").Style(style.FontSize(11), style.TextColor(p.Muted))
					}).Style(style.Width(170))
					design.Card(p, func() {
						myui.Text("SurfaceCard").Style(style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
						myui.Text("Inline container").Style(style.FontSize(11), style.TextColor(p.Muted))
					}).Style(style.Width(170))
					design.ColumnWell(p, func() {
						myui.Text("ColumnWell").Style(style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
						myui.Text("Kanban lane well").Style(style.FontSize(11), style.TextColor(p.Muted))
					}).Style(style.Width(170))
				})
			},
		},
		{
			ID: "motion", Title: "Motion Tokens", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.MotionTokens",
			Status: StatusReady, Summary: "Animation durations and reduced-motion override policy.",
			Keywords: []string{"动效", "动画", "motion", "reduced", "animation"},
			Snippet:  "disabled := design.MotionDisabled()\nd := design.DefaultMotion.Quick",
			Knobs: func(k *Knobs) {
				k.Bool("reduced", "Reduced Motion Preview", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				red := k.Bool("reduced", "Reduced Motion Preview", false)
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					myui.Dynamic(func() {
						msg := fmt.Sprintf("Motion Mode: Active (Fast=%v, Normal=%v, Slow=%v)",
							design.DefaultMotion.Fast, design.DefaultMotion.Normal, design.DefaultMotion.Slow)
						if red.Get() {
							msg = "Motion Mode: Reduced (instant 0ms transitions)"
						}
						myui.Text(msg).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
					})
					myui.Row().Style(style.Gap(8)).Children(func() {
						design.Tag("Quick", design.TagToneNeutral, p)
						design.Tag("Base", design.TagToneNeutral, p)
						design.Tag("Slow", design.TagToneNeutral, p)
					})
				})
			},
		},
		{
			ID: "icon", Title: "Kubai Icons (Line + Layered)", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.Icon / LayeredIcon",
			Status: StatusReady, Summary: "124 Kubai Line vector icons and 35 Layered 3D icons with semantic hover motion.",
			Keywords: []string{"图标", "矢量", "动效", "kubai", "glyph", "svg", "icon"},
			Snippet:  "design.Icon(\"settings\", 20, p.Ink)\ndesign.LayeredIcon(\"folder\", 32, design.LayeredIconOptions{Color: p.Accent})",
			Knobs: func(k *Knobs) {
				k.Float("size", "Icon Size (px)", 20, 12, 36, 4)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				szSig := k.Float("size", "Icon Size (px)", 20, 12, 36, 4)
				names := design.AllIconNames()
				layeredNames := design.AllLayeredIconNames()
				limit := 24
				if d == DataWorstCase && len(names) > 48 {
					limit = 48
				} else if len(names) < limit {
					limit = len(names)
				}
				myui.Dynamic(func() {
					sz := szSig.Get()
					myui.Column().Style(style.Gap(12), style.Width(style.Percent(100))).Children(func() {
						myui.Row().Style(style.Wrap(true), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
							for _, name := range names[:limit] {
								hg := design.NewHoverGroup()
								hg.Attach(myui.Column().Style(
									style.Width(68), style.Padding(6), style.Gap(4),
									style.Align(style.Center), style.Background(p.Card),
									style.BorderWidth(1), style.BorderColor(p.Line),
									style.Radius(design.DefaultRadii.SM),
									style.Hover(style.Background(p.Hover)),
								)).Children(func() {
									hg.Icon(name, sz, p.Ink)
									design.EllipsisText(name, design.FontMono(), style.FontSize(9), style.TextColor(p.Faint), style.MaxWidth(60))
								})
							}
						})
						layeredLimit := min(12, len(layeredNames))
						myui.Row().Style(style.Wrap(true), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
							for _, name := range layeredNames[:layeredLimit] {
								hg := design.NewHoverGroup()
								hg.Attach(myui.Column().Style(
									style.Width(76), style.Padding(8), style.Gap(6),
									style.Align(style.Center), style.Background(p.Card),
									style.BorderWidth(1), style.BorderColor(p.Line),
									style.Radius(design.DefaultRadii.MD),
									style.Hover(style.Background(p.Hover)),
								)).Children(func() {
									hg.LayeredIcon(name, max(sz+8, 24), design.LayeredIconOptions{
										Color:    p.Accent,
										Variant:  design.LayeredSoft,
										NoShadow: true,
									})
									design.EllipsisText(name, design.FontMono(), style.FontSize(9), style.TextColor(p.Faint), style.MaxWidth(64))
								})
							}
						})
					})
				})
			},
		},
		{
			ID: "file-icon", Title: "File Icons", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.FileIcon",
			Status: StatusReady, Summary: "Language-aware file and folder icons resolved from path extensions.",
			Keywords: []string{"文件图标", "目录", "file", "folder", "extension"},
			Snippet:  "design.FileIcon(\"view.go\", false, false, 18, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				samples := []struct {
					name  string
					isDir bool
					open  bool
				}{
					{"gui", true, true}, {"docs", true, false}, {"view.go", false, false},
					{"app.tsx", false, false}, {"tokens.json", false, false}, {"README.md", false, false},
					{"schema.sql", false, false}, {"hero.png", false, false}, {"script.sh", false, false},
				}
				myui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
					for _, s := range samples {
						myui.Row().Style(
							style.Gap(6), style.Align(style.Center), style.PaddingX(8), style.PaddingY(5),
							style.Background(p.Card), style.BorderWidth(1), style.BorderColor(p.Line),
							style.Radius(design.DefaultRadii.SM),
						).Children(func() {
							design.FileIcon(s.name, s.isDir, s.open, 16, p)
							myui.Text(s.name).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
						})
					}
				})
			},
		},
		{
			ID: "layer-stack", Title: "Layer Stack", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.LayerStack",
			Status: StatusReady, Summary: "Single dismissible overlay stack where Esc closes exactly one layer.",
			Keywords: []string{"层栈", "浮层", "esc", "overlay", "stack"},
			Snippet:  "layers.Push(design.LayerEntry{ID: \"demo\", Kind: design.LayerModal, Dismiss: closeFn})",
			Knobs: func(k *Knobs) {
				k.Bool("autoNotify", "Update Probe", true)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
					design.ActionButton("Push Demo Layer", design.ButtonPrimary, p).
						Label("story-layer-push").
						OnClick(func() {
							id := fmt.Sprintf("story-demo-layer-%d", k.LayerStack.Len()+1)
							k.LayerStack.Push(design.LayerEntry{
								ID:            id,
								Kind:          design.LayerPopover,
								CloseOnEscape: true,
								OnDismiss:     func() { k.NotifyLayers() },
							})
							k.NotifyLayers()
						})
					design.ActionButton("HandleEscape()", design.ButtonSecondary, p).
						Label("story-layer-esc").
						OnClick(func() {
							k.LayerStack.HandleEscape()
							k.NotifyLayers()
						})
					design.ActionButton("DismissAll()", design.ButtonGhost, p).
						Label("story-layer-clear").
						OnClick(func() {
							k.LayerStack.DismissAll()
							k.NotifyLayers()
						})
				})
			},
		},
		{
			ID: "layout", Title: "Layout Chrome", Group: GroupFoundations, Ring: 0,
			GoPath: "gui/design.Toolbar / ViewHeader / SectionTitle",
			Status: StatusReady, Summary: "Standard 44px ViewHeader, Toolbar, and SectionTitle scaffolding.",
			Keywords: []string{"布局", "工具栏", "页头", "toolbar", "header", "pane"},
			Snippet:  "design.ViewHeader(p, \"catalog\", \"Title\", \"Subtitle\", rightFn)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					design.ViewHeader(p, "catalog", FixtureTitle(d), FixtureSubtitle(d), func() {
						design.ActionButton("Primary", design.ButtonPrimary, p)
					})
					design.Toolbar(p, func() {
						design.SectionTitle(p, "Section", "Hint")
					}, func() {
						design.ActionButton("Filter", design.ButtonSecondary, p)
					})
				})
			},
		},
	}
}

func stories02Inputs() []StorySpec {
	return []StorySpec{
		{
			ID: "button", Title: "Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Button",
			Status: StatusReady, Summary: "Unified button supporting Primary, Secondary, Ghost, and Danger tones, sizes, and icons.",
			Keywords: []string{"按钮", "提交", "操作", "action", "cta", "primary"},
			Snippet:  "design.Button(\"Create Issue\", design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeMD, LeadingIcon: \"add\"}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("variant", "Variant", "primary", "primary", "secondary", "ghost", "danger")
				k.Enum("size", "Size", "md", "sm", "md", "lg")
				k.Bool("withIcon", "Leading Icon", true)
				k.String("label", "Button Label", "Create Issue")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				varSig := k.Enum("variant", "Variant", "primary", "primary", "secondary", "ghost", "danger")
				sizeSig := k.Enum("size", "Size", "md", "sm", "md", "lg")
				iconSig := k.Bool("withIcon", "Leading Icon", true)
				lblSig := k.String("label", "Button Label", "Create Issue")
				myui.Dynamic(func() {
					opts := design.ButtonOptions{
						Tone: parseButtonVariant(varSig.Get()),
						Size: parseControlSize(sizeSig.Get()),
					}
					if iconSig.Get() {
						opts.LeadingIcon = "add"
					}
					lbl := lblSig.Get()
					if d == DataWorstCase {
						lbl = FixtureTitle(d)
					}
					design.Button(lbl, opts, p).Label("story-demo-button")
				})
			},
			Variants: []Variant{
				{Name: "Primary", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Primary", design.ButtonOptions{Tone: design.ButtonPrimary}, p)
				}},
				{Name: "Secondary", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Secondary", design.ButtonOptions{Tone: design.ButtonSecondary}, p)
				}},
				{Name: "Ghost", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Ghost", design.ButtonOptions{Tone: design.ButtonGhost}, p)
				}},
				{Name: "Danger", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Danger", design.ButtonOptions{Tone: design.ButtonDanger}, p)
				}},
			},
		},
		{
			ID: "icon-button", Title: "Icon Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Button (IconOnly) / IconButton",
			Status: StatusReady, Summary: "Square icon-only triggers including active toggle, compact, and danger tones.",
			Keywords: []string{"图标按钮", "icon", "toggle", "compact"},
			Snippet:  "design.Button(\"\", design.ButtonOptions{Tone: design.ButtonSecondary, LeadingIcon: \"refresh\", IconOnly: true, Tooltip: \"Refresh\"}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("active", "Active State", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				actSig := k.Bool("active", "Active State", false)
				myui.Dynamic(func() {
					act := actSig.Get()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Button("", design.ButtonOptions{Tone: design.ButtonSecondary, LeadingIcon: "refresh", IconOnly: true, Active: act, Tooltip: "Refresh"}, p)
						design.Button("", design.ButtonOptions{Tone: design.ButtonDanger, LeadingIcon: "delete", IconOnly: true, Tooltip: "Delete"}, p)
						design.Button("", design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM, LeadingIcon: "copy", IconOnly: true, Tooltip: "Copy"}, p)
						design.IconToggleButton("pin", 14, "Pin", act, p)
					})
				})
			},
		},
		{
			ID: "close-button", Title: "Close Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.CloseButton",
			Status: StatusReady, Summary: "Compact ghost icon-only dismiss trigger for drawers, modals, cards, and banners.",
			Keywords: []string{"关闭按钮", "dismiss", "close", "x"},
			Snippet:  "design.CloseButton(\"Close\", p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				clicks := myui.NewSignal(0)
				myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					design.CloseButton("Close panel", p).Label("story-demo-close-btn").OnClick(func() {
						clicks.Set(clicks.Peek() + 1)
					})
					myui.Text(func() string {
						return fmt.Sprintf("Dismissed %d×", clicks.Get())
					}).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
				})
			},
		},
		{
			ID: "link-button", Title: "Link Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.LinkButton",
			Status: StatusReady, Summary: "Inline text-link action button with accent or subtle tone and optional icons.",
			Keywords: []string{"链接按钮", "跳转", "link", "inline", "action"},
			Snippet:  "design.LinkButton(\"View changelog\", design.LinkButtonOptions{TrailingIcon: \"next\"}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("subtle", "Subtle Tone", false)
				k.Bool("icon", "Trailing Icon", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				subSig := k.Bool("subtle", "Subtle Tone", false)
				iconSig := k.Bool("icon", "Trailing Icon", true)
				myui.Dynamic(func() {
					lbl := "View release notes"
					if d == DataWorstCase {
						lbl = FixtureTitle(d)
					}
					opts := design.LinkButtonOptions{Subtle: subSig.Get(), Tooltip: "Open details"}
					if iconSig.Get() {
						opts.TrailingIcon = "next"
					}
					design.LinkButton(lbl, opts, p).Label("story-demo-link-btn")
				})
			},
			Variants: []Variant{
				{Name: "Accent", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.LinkButton("Documentation", design.LinkButtonOptions{TrailingIcon: "next"}, p)
				}},
				{Name: "Subtle", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.LinkButton("Reset defaults", design.LinkButtonOptions{LeadingIcon: "refresh", Subtle: true}, p)
				}},
			},
		},
		{
			ID: "button-group", Title: "Button Group", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.ButtonGroup",
			Status: StatusReady, Summary: "Fused horizontal group of action buttons with shared hairline borders.",
			Keywords: []string{"按钮组", "工具条", "group", "pill"},
			Snippet:  "design.ButtonGroup(items, activeID, onSelect, p)",
			Knobs: func(k *Knobs) {
				k.Enum("active", "Active Segment", "board", "board", "list", "gantt")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				actSig := k.Enum("active", "Active Segment", "board", "board", "list", "gantt")
				items := []design.ButtonGroupItem{
					{ID: "board", Label: "Board", Icon: "issues", Tooltip: "Kanban view"},
					{ID: "list", Label: "List", Icon: "filter", Tooltip: "List view"},
					{ID: "gantt", Label: "Gantt", Icon: "calendar", Tooltip: "Timeline view"},
				}
				if d == DataWorstCase {
					items[0].Label = "Kanban-Board-View"
				}
				myui.Dynamic(func() {
					design.ButtonGroup(items, actSig.Get(), func(id string) { actSig.Set(id) }, p)
				})
			},
		},
		{
			ID: "input", Title: "Text Input", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Input",
			Status: StatusReady, Summary: "Single-line Papertrails input with leading icon, trailing unit, and invalid state.",
			Keywords: []string{"输入框", "文本", "textfield", "input", "form"},
			Snippet:  "design.Input(valSig, design.InputOptions{Placeholder: \"Enter email...\", LeadingIcon: \"search\"}, p)",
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
					design.Input(valSig, design.InputOptions{
						Placeholder:  ph,
						Label:        "story-demo-input",
						LeadingIcon:  "search",
						TrailingText: "UTF-8",
						Size:         design.ControlSizeMD,
					}, p)
					myui.Text(func() string {
						return "Value: " + valSig.Get()
					}).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
				})
			},
			Variants: []Variant{
				{Name: "Compact SM", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					sig := myui.NewSignal("compact")
					design.Input(sig, design.InputOptions{Placeholder: "Compact...", Size: design.ControlSizeSM}, p)
				}},
				{Name: "Invalid", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					sig := myui.NewSignal("invalid@@host")
					design.Input(sig, design.InputOptions{Placeholder: "Email", Invalid: true, TrailingText: "err"}, p)
				}},
			},
		},
		{
			ID: "textarea", Title: "Textarea", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Textarea",
			Status: StatusReady, Summary: "Multi-line Papertrails text area with focus and invalid border styling.",
			Keywords: []string{"多行输入", "文本域", "textarea", "multiline"},
			Snippet:  "design.Textarea(bodySig, design.TextareaOptions{Placeholder: \"Write notes...\", MinHeight: 96}, p)",
			Knobs: func(k *Knobs) {
				k.String("body", "Body Text", "Drafting release checklist for Story workbench...")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				bodySig := k.String("body", "Body Text", "Drafting release checklist for Story workbench...")
				ph := "Write multi-line prompt or note..."
				if d == DataWorstCase {
					ph = FixtureSubtitle(d)
				}
				design.Textarea(bodySig, design.TextareaOptions{
					Placeholder: ph,
					Label:       "story-demo-textarea",
					MinHeight:   96,
					MaxHeight:   180,
				}, p)
			},
			Variants: []Variant{
				{Name: "Invalid", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					sig := myui.NewSignal("Missing required description")
					design.Textarea(sig, design.TextareaOptions{MinHeight: 72, Invalid: true}, p)
				}},
			},
		},
		{
			ID: "number-field", Title: "Number Field", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.NumberField",
			Status: StatusReady, Summary: "Numeric stepper with minus/plus buttons, min/max clamping, and optional unit.",
			Keywords: []string{"数字输入", "步进器", "number", "stepper", "numeric"},
			Snippet:  "design.NumberField(valSig, design.NumberFieldOptions{Min: 0, Max: 120, Step: 5, Unit: \"s\"}, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				initVal := 30.0
				maxVal := 120.0
				if d == DataWorstCase {
					initVal = 99995.0
					maxVal = 100000.0
				}
				valSig := myui.NewSignal(initVal)
				myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					design.NumberField(valSig, design.NumberFieldOptions{
						Min:   0,
						Max:   maxVal,
						Step:  5,
						Unit:  "s",
						Label: "story-number-timeout",
					}, p)
					myui.Text(func() string {
						return fmt.Sprintf("Current: %.0fs", valSig.Get())
					}).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
				})
			},
		},
		{
			ID: "slider", Title: "Slider", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Slider",
			Status: StatusReady, Summary: "Range slider with custom painted Papertrails track, fill, and thumb.",
			Keywords: []string{"滑块", "范围", "slider", "range"},
			Snippet:  "design.Slider(valSig, 0, 100, 5, p)",
			Knobs: func(k *Knobs) {
				k.Float("val", "Value", 60, 0, 100, 5)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				valSig := k.Float("val", "Value", 60, 0, 100, 5)
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(320)).Children(func() {
					design.Slider(valSig, 0, 100, 5, p)
					myui.Text(func() string {
						return fmt.Sprintf("Value: %.0f%%", valSig.Get())
					}).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Ink)...)
				})
			},
		},
		{
			ID: "input-otp", Title: "Input OTP", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.InputOTP",
			Status: StatusReady, Summary: "Segmented N-digit one-time-passcode input backed by a reactive string signal.",
			Keywords: []string{"验证码", "一次性密码", "otp", "pin", "code"},
			Snippet:  "design.InputOTP(codeSig, 6, p)",
			Knobs: func(k *Knobs) {
				k.String("code", "Passcode", "4821")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				codeSig := k.String("code", "Passcode", "4821")
				design.InputOTP(codeSig, 6, p)
			},
		},
		{
			ID: "file-upload", Title: "File Upload", Group: GroupInputs, Ring: 1,
			GoPath: "gui/widgets.FileUpload",
			Status: StatusReady, Summary: "Dropzone upload card with file picker trigger and removable attached file list.",
			Keywords: []string{"文件上传", "附件", "upload", "dropzone", "file"},
			Snippet:  "widgets.FileUpload(widgets.FileUploadOptions{Title: \"Drop assets\", Files: files, OnPick: onPick, OnRemove: onRemove}, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				files := []widgets.FileUploadItem{
					{Name: "architecture-spec.md", SizeLabel: "42 KB"},
					{Name: "preview-light.png", SizeLabel: "1.4 MB"},
				}
				if d == DataWorstCase {
					files = []widgets.FileUploadItem{
						{Name: "extremely_long_unbreakable_release_bundle_v2_final_2026.tar.zst", SizeLabel: "999.9 MB"},
						{Name: FixtureTitle(d) + ".pdf", SizeLabel: "18.2 MB"},
					}
				}
				rev := myui.NewSignal(0)
				myui.Dynamic(func() {
					_ = rev.Get()
					myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(420)).Children(func() {
						widgets.FileUpload(widgets.FileUploadOptions{
							Title:       "Drop files or click to attach",
							Hint:        "PNG, PDF, Markdown, or Go source up to 25 MB",
							ButtonLabel: "Choose files",
							Files:       files,
							OnPick: func() {
								files = append(files, widgets.FileUploadItem{
									Name:      fmt.Sprintf("attachment-%d.txt", len(files)+1),
									SizeLabel: "12 KB",
								})
								rev.Set(rev.Peek() + 1)
							},
							OnRemove: func(idx int) {
								if idx < 0 || idx >= len(files) {
									return
								}
								files = append(files[:idx], files[idx+1:]...)
								rev.Set(rev.Peek() + 1)
							},
						}, p)
					})
				})
			},
		},
		{
			ID: "search-field", Title: "Search Field", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.SearchField / SearchFieldWithHint",
			Status: StatusReady, Summary: "Search input with magnifying glass icon, clear trigger, and shortcut hint.",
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
			ID: "icon-caret-button", Title: "Icon Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.IconButton",
			Status: StatusReady, Summary: "Standard 28x28 icon toggle button for toolbars and popovers.",
			Keywords: []string{"下拉触发", "caret", "dropdown", "trigger", "icon"},
			Snippet:  "design.IconButton(\"filter\", \"Filter\", open, p)",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Active State", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				openSig := k.Bool("open", "Active State", false)
				myui.Dynamic(func() {
					open := openSig.Get()
					design.IconButton("filter", "Filter options", open, p).
						Label("story-demo-caret").
						OnClick(func() { openSig.Set(!open) })
				})
			},
		},
		{
			ID: "token-input", Title: "Token Input Chips", Group: GroupInputs, Ring: 2,
			GoPath: "gui/components/chat.InlinePartChip",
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

func parseControlSize(name string) design.ControlSize {
	switch name {
	case "sm":
		return design.ControlSizeSM
	case "lg":
		return design.ControlSizeLG
	default:
		return design.ControlSizeMD
	}
}

func stories03Selection() []StorySpec {
	return []StorySpec{
		{
			ID: "checkbox", Title: "Checkbox", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Checkbox",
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
			GoPath: "gui/design.CheckboxCard",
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
			GoPath: "gui/design.Radio",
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
			GoPath: "gui/design.RadioCard",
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
			GoPath: "gui/design.Switch / ToggleSwitch",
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
			GoPath: "gui/design.SwitchCard",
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
			GoPath: "gui/design.Select",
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
					{Value: "codex", Label: FixtureName(d), Icon: "branch"},
				}
				myui.Box().Style(style.Width(260)).Children(func() {
					design.Select(sel, open, opts, "Select runtime...", p)
				})
			},
		},
		{
			ID: "segmented-control", Title: "Segmented Control", Group: GroupSelection, Ring: 0,
			GoPath: "gui/design.Segmented / SegmentedControl / SegmentedControlBlock",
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
			GoPath: "gui/design.Combobox",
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
			GoPath: "gui/design.TagGroup",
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
			GoPath: "gui/widgets.DateCalendar",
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
			GoPath: "gui/widgets.DatePicker",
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
			GoPath: "gui/widgets.ColorPicker",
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
			GoPath: "gui/design.PriorityBars",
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
						myui.Text(prio).Style(design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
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
			GoPath: "gui/design.ChannelTile",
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
			GoPath: "gui/design.LightPalette / DarkPalette",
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

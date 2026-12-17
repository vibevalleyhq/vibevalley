package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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

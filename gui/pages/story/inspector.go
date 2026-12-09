package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
)

func (pg *Page) renderInspector(p design.Palette, layers *design.LayerStack, layoutCache *design.LayoutCache) {
	myui.Column().
		Label("story-inspector").
		Style(
			style.Width(260),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(
				style.Height(44),
				style.NoShrink(true),
				style.Width(style.Percent(100)),
				style.PaddingX(12),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text("Inspector").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeSM.Size),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				design.IconButton("close", "Hide Inspector", false, p).
					Label("story-inspector-close").
					OnClick(func() { pg.InspectorOpen.Set(false) })
			})

			design.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(12), style.Gap(14), style.Width(style.Percent(100))).Children(func() {
					// 1. Live Signal Knobs (DynamicOn keyed on story ID so TextField knobs keep focus)
					design.SectionTitle(p, "Props / Knobs", "Live signals")
					myui.DynamicOn(func() string {
						return pg.SelectedID.Get()
					}, func(id string) {
						spec := pg.activeSpec(id)
						knobs := pg.knobsFor(spec, layers)
						RenderInspectorKnobs(p, knobs)
					})

					design.Divider(p)

					// 2. MyGo 1.0 Budget Probe
					design.SectionTitle(p, "MyGo 1.0 Budget Probe", "Run-Once")
					myui.Column().Style(
						style.Background(p.Card),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(design.DefaultRadii.MD),
						style.Padding(10),
						style.Gap(6),
						style.Width(style.Percent(100)),
					).Children(func() {
						probeRow(p, "Run-Once Rebuilds", "0 (zero-rebuild)")
						myui.Dynamic(func() {
							_ = pg.ProbeRev.Get()
							_ = pg.SelectedID.Get()
							depth := 0
							if layers != nil {
								depth = layers.Len()
							}
							probeRow(p, "LayerStack Depth", fmt.Sprintf("%d", depth))
							if layoutCache != nil {
								st := layoutCache.Stats()
								probeRow(p, "LayoutCache Entries", fmt.Sprintf("%d / %d", st.Entries, st.MaxEntries))
								probeRow(p, "LayoutCache Hits", fmt.Sprintf("%d (miss %d)", st.Hits, st.Misses))
							} else {
								probeRow(p, "LayoutCache", "0 / 0")
							}
						})
						design.ActionButton("Dismiss Top Layer (Esc)", design.ButtonSecondary, p).
							Label("story-probe-esc").
							OnClick(func() {
								if layers != nil {
									layers.HandleEscape()
								}
								pg.ProbeRev.Update(func(v uint64) uint64 { return v + 1 })
							})
					})

					design.Divider(p)

					// 3. Go Snippet + Copy
					design.SectionTitle(p, "Go Snippet", "Clipboard")
					myui.Dynamic(func() {
						spec := pg.activeSpec(pg.SelectedID.Get())
						copied := pg.CopiedNotice.Get()
						myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
							myui.Box().Style(
								style.Background(p.Card),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Radius(design.DefaultRadii.MD),
								style.Padding(8),
								style.Width(style.Percent(100)),
							).Children(func() {
								myui.Text(spec.Snippet).Style(
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(10),
									style.TextColor(p.Ink),
									style.Wrap(true),
								)
							})
							btnLabel := "Copy Go Snippet"
							if copied {
								btnLabel = "Copied!"
							}
							design.ActionButtonWithIcon("copy", btnLabel, design.ButtonPrimary, p).
								Label("story-copy-snippet").
								OnClick(func() {
									platform.ClipboardWrite(spec.Snippet)
									pg.CopiedNotice.Set(true)
								})
							if spec.BoardUI != "" {
								myui.Text(spec.BoardUI).Style(
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(10),
									style.TextColor(p.Faint),
									style.Wrap(true),
								)
							}
						})
					})
				})
			}).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)))
		})
}

type pillOption struct {
	id      string
	text    string
	active  func() bool
	onClick func()
}

func renderPillGroup(p design.Palette, opts []pillOption) {
	myui.Row().Style(
		style.Background(p.Card),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(design.DefaultRadii.MD),
		style.Padding(2),
		style.Gap(2),
	).Children(func() {
		for _, opt := range opts {
			o := opt
			myui.ButtonBase().
				Label(o.id).
				Style(
					style.Height(24),
					style.PaddingX(8),
					style.Radius(design.DefaultRadii.SM),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Cursor(style.CursorPointer),
					style.Dynamic(func() style.Attr {
						if o.active() {
							return style.Background(p.Selected)
						}
						return style.Background(style.Transparent)
					}),
				).
				OnClick(o.onClick).
				Children(func() {
					myui.Text(o.text).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(600),
						style.Dynamic(func() style.Attr {
							if o.active() {
								return style.TextColor(p.Accent)
							}
							return style.TextColor(p.Muted)
						}),
					)
				})
		}
	})
}

func probeRow(p design.Palette, key, val string) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
		myui.Text(key).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(design.DefaultTypography.Size2XS.Size),
			style.TextColor(p.Muted),
		)
		myui.Text(val).Style(design.TabularTextStyle(design.DefaultTypography.Size2XS, 600, p.Ink)...)
	})
}

func statusDotColor(st Status, p design.Palette) style.Color {
	switch st {
	case StatusReady:
		return p.Leaf
	case StatusConverge:
		return p.Wheat
	default:
		return p.Faint
	}
}

func ringTagTone(ring int) design.TagTone {
	switch ring {
	case 0:
		return design.TagToneInfo
	case 1:
		return design.TagToneOk
	case 2:
		return design.TagToneWait
	default:
		return design.TagToneNeutral
	}
}

func backdropColor(p design.Palette, surf SurfaceKind) style.Color {
	switch surf {
	case SurfaceRail:
		return p.Rail
	case SurfaceSide:
		return p.Side
	case SurfaceElevated:
		return p.Elevated
	default:
		return p.Page
	}
}

func surfaceName(surf SurfaceKind) string {
	switch surf {
	case SurfaceRail:
		return "rail"
	case SurfaceSide:
		return "side"
	case SurfaceElevated:
		return "elevated"
	default:
		return "page"
	}
}

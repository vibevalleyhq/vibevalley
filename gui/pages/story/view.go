package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	shell "vibevalley.dev/vibevalley/gui/shell/desktop"
)

// Page owns reactive state for VibeValley's 3-pane /story component catalog workbench.
type Page struct {
	SelectedID      *myui.Signal[string]
	SearchQuery     *myui.Signal[string]
	RingFilter      *myui.Signal[int]
	ThemeMode       *myui.Signal[ThemeMode]
	ViewportW       *myui.Signal[int]
	Dataset         *myui.Signal[Dataset]
	Surface         *myui.Signal[SurfaceKind]
	InspectorOpen   *myui.Signal[bool]
	ActiveFlowState *myui.Signal[string]
	StageMode       *myui.Signal[string] // "flow" | "playground"
	CollapsedGroups map[Group]*myui.Signal[bool]
	CopiedNotice    *myui.Signal[bool]
	ProbeRev        *myui.Signal[uint64]

	knobsByID       map[string]*Knobs
	layers          *design.LayerStack
	sidebarScroll   *myui.ScrollState
	stageScroll     *myui.ScrollState
	inspectorScroll *myui.ScrollState
}

// New constructs a Story workbench Page with sensible defaults.
func New() *Page {
	all := All()
	initialID := "color"
	if len(all) > 0 {
		initialID = all[0].ID
	}
	collapsed := make(map[Group]*myui.Signal[bool], len(AllGroups()))
	for _, g := range AllGroups() {
		collapsed[g.ID] = myui.NewSignal(false)
	}
	return &Page{
		SelectedID:      myui.NewSignal(initialID),
		SearchQuery:     myui.NewSignal(""),
		RingFilter:      myui.NewSignal(-1),
		ThemeMode:       myui.NewSignal(ThemeLight),
		ViewportW:       myui.NewSignal(768),
		Dataset:         myui.NewSignal(DataDemo),
		Surface:         myui.NewSignal(SurfacePage),
		InspectorOpen:   myui.NewSignal(true),
		ActiveFlowState: myui.NewSignal(""),
		StageMode:       myui.NewSignal("flow"),
		CollapsedGroups: collapsed,
		CopiedNotice:    myui.NewSignal(false),
		ProbeRev:        myui.NewSignal[uint64](0),
		knobsByID:       make(map[string]*Knobs, 64),
		layers:          design.NewLayerStack(),
		sidebarScroll:   myui.NewScrollState(),
		stageScroll:     myui.NewScrollState(),
		inspectorScroll: myui.NewScrollState(),
	}
}

func (pg *Page) knobsFor(spec StorySpec, layers *design.LayerStack) *Knobs {
	if k, ok := pg.knobsByID[spec.ID]; ok {
		if layers != nil {
			k.LayerStack = layers
		}
		return k
	}
	if layers == nil {
		layers = pg.layers
	}
	k := NewKnobs(layers, func() {
		pg.ProbeRev.Update(func(v uint64) uint64 { return v + 1 })
	})
	if spec.Knobs != nil {
		spec.Knobs(k)
	}
	pg.knobsByID[spec.ID] = k
	return k
}

func (pg *Page) activeSpec(id string) StorySpec {
	if spec, ok := ByID(id); ok {
		return spec
	}
	all := All()
	if len(all) > 0 {
		return all[0]
	}
	return StorySpec{ID: "empty", Title: "Empty"}
}

// Render builds the 3-pane Story workbench inside Shell's main content pane.
func (pg *Page) Render(s *shell.Shell) {
	p := design.LightPalette
	var layers *design.LayerStack = pg.layers
	var layoutCache *design.LayoutCache
	if s != nil && s.Env != nil {
		p = s.Env.Palette
		if s.Env.Layers != nil {
			layers = s.Env.Layers
		}
		layoutCache = s.Env.LayoutCache
	}
	pg.RenderWithPalette(p, layers, layoutCache)
}

// RenderWithPalette renders the full 3-pane Story workbench with explicit palette and probes.
func (pg *Page) RenderWithPalette(p design.Palette, layers *design.LayerStack, layoutCache *design.LayoutCache) {
	if layers == nil {
		layers = pg.layers
	}
	myui.Row().
		Label("story-workbench").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
		).
		Children(func() {
			pg.renderSidebar(p)
			pg.renderStage(p, layers)
			myui.Show(pg.InspectorOpen, func() {
				pg.renderInspector(p, layers, layoutCache)
			})
		})
}

func (pg *Page) renderSidebar(p design.Palette) {
	myui.Column().
		Label("story-sidebar").
		Style(
			style.Width(224),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Header + search + ring filter stay outside myui.Dynamic so SearchField retains focus.
			myui.Column().Style(
				style.PaddingX(10),
				style.PaddingTop(10),
				style.PaddingBottom(8),
				style.Gap(8),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
				style.NoShrink(true),
			).Children(func() {
				myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						design.Icon("catalog", 14, p.Accent)
						myui.Text("Story").Style(
							design.FontSans(),
							style.FontSize(design.DefaultTypography.SizeSM.Size),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
						)
					})
					design.CountPill(fmt.Sprintf("%d", len(All())), false, p)
				})

				design.SearchField(pg.SearchQuery, "Search / 拼音…", p).Label("story-search")

				myui.Row().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					for _, rf := range []struct {
						val   int
						label string
						id    string
					}{
						{-1, "All", "story-ring-all"},
						{0, "R0", "story-ring-r0"},
						{1, "R1", "story-ring-r1"},
						{2, "R2", "story-ring-r2"},
					} {
						ringVal := rf.val
						myui.ButtonBase().
							Label(rf.id).
							Style(
								style.Grow(1),
								style.Height(24),
								style.Radius(design.DefaultRadii.SM),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Cursor(style.CursorPointer),
								style.BorderWidth(1),
								style.Dynamic(func() style.Attr {
									if pg.RingFilter.Get() == ringVal {
										return style.Background(p.Selected)
									}
									return style.Background(p.Card)
								}),
								style.Dynamic(func() style.Attr {
									if pg.RingFilter.Get() == ringVal {
										return style.BorderColor(p.Accent)
									}
									return style.BorderColor(p.Line)
								}),
							).
							OnClick(func() { pg.RingFilter.Set(ringVal) }).
							Children(func() {
								myui.Text(rf.label).Style(
									design.FontSans(),
									style.FontSize(design.DefaultTypography.Size2XS.Size),
									style.FontWeight(design.FontWeightMedium),
									style.Dynamic(func() style.Attr {
										if pg.RingFilter.Get() == ringVal {
											return style.TextColor(p.Accent)
										}
										return style.TextColor(p.Muted)
									}),
								)
							})
					}
				})
			})

			// ScrollContainer stays outside myui.Dynamic; Dynamic sits inside Children.
			design.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(6), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					myui.Dynamic(func() {
						q := pg.SearchQuery.Get()
						rf := pg.RingFilter.Get()
						matched := Filter(q, rf)
						byGroup := make(map[Group][]StorySpec, 8)
						for _, spec := range matched {
							byGroup[spec.Group] = append(byGroup[spec.Group], spec)
						}
						if len(matched) == 0 {
							myui.Box().Style(style.Padding(12)).Children(func() {
								myui.Text("No matching stories").Style(
									design.FontSans(),
									style.FontSize(design.DefaultTypography.SizeXS.Size),
									style.TextColor(p.Faint),
								)
							})
							return
						}
						for _, gm := range AllGroups() {
							items := byGroup[gm.ID]
							if len(items) == 0 {
								continue
							}
							pg.renderSidebarGroup(p, gm, items, q != "")
						}
					})
				})
			}).TrackScroll(pg.sidebarScroll).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)))
		})
}

func (pg *Page) renderSidebarGroup(p design.Palette, gm GroupMeta, items []StorySpec, forceOpen bool) {
	collapsedSig := pg.CollapsedGroups[gm.ID]
	isCollapsed := !forceOpen && collapsedSig != nil && collapsedSig.Get()
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		groupHG := design.NewHoverGroup()
		groupHG.Attach(myui.ButtonBase().
			Label("story-group-"+string(gm.ID)).
			Style(
				style.Width(style.Percent(100)),
				style.Height(26),
				style.Padding(0, 8, 0, 6),
				style.Radius(design.DefaultRadii.SM),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			OnClick(func() {
				if collapsedSig != nil {
					collapsedSig.Set(!collapsedSig.Get())
				}
			})).
			Children(func() {
				myui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0), style.Grow(1)).Children(func() {
					iconName := "chevronDown"
					if isCollapsed {
						iconName = "chevronRight"
					}
					groupHG.Icon(iconName, 12, p.Faint)
					design.EllipsisText(
						gm.Code+" "+gm.Title,
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Muted),
					)
				})
				design.CountPill(fmt.Sprintf("%d", len(items)), false, p)
			})

		if isCollapsed {
			return
		}
		for _, spec := range items {
			pg.renderSidebarItem(p, spec)
		}
	})
}

func (pg *Page) renderSidebarItem(p design.Palette, spec StorySpec) {
	id := spec.ID
	dotColor := statusDotColor(spec.Status, p)
	myui.ButtonBase().
		Label("story-item-"+id).
		Style(
			style.Width(style.Percent(100)),
			style.Height(28),
			style.Padding(0, 8, 0, 22),
			style.Radius(design.DefaultRadii.SM),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Cursor(style.CursorPointer),
			style.Dynamic(func() style.Attr {
				if pg.SelectedID.Get() == id {
					return style.Background(p.Selected)
				}
				return style.Background(style.Transparent)
			}),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			pg.SelectedID.Set(id)
			pg.ActiveFlowState.Set("")
			pg.CopiedNotice.Set(false)
		}).
		Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0), style.Grow(1)).Children(func() {
				design.StatusDot(6, dotColor)
				design.EllipsisText(
					spec.ID,
					design.FontSans(),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.FontWeight(design.FontWeightRegular),
					style.Dynamic(func() style.Attr {
						if pg.SelectedID.Get() == id {
							return style.TextColor(p.Ink)
						}
						return style.TextColor(p.Muted)
					}),
				)
			})
			myui.Text(fmt.Sprintf("R%d", spec.Ring)).Style(
				design.FontMono(),
				style.FontSize(10),
				style.TextColor(p.Faint),
			)
		})
}

func (pg *Page) renderStage(p design.Palette, layers *design.LayerStack) {
	type stageKey struct {
		id      string
		theme   ThemeMode
		vw      int
		dataset Dataset
		surface SurfaceKind
	}

	myui.Column().
		Label("story-stage").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
		).
		Children(func() {
			// 44px Stage Header
			myui.Row().
				Label("story-stage-header").
				Style(
					style.Height(44),
					style.NoShrink(true),
					style.Width(style.Percent(100)),
					style.PaddingX(16),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.Background(p.Page),
				).
				Children(func() {
					myui.Dynamic(func() {
						spec := pg.activeSpec(pg.SelectedID.Get())
						myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0), style.Grow(1)).Children(func() {
							myui.Text(spec.ID).Style(
								design.FontMono(),
								style.FontSize(design.DefaultTypography.SizeSM.Size),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
							)
							design.Tag(fmt.Sprintf("R%d", spec.Ring), ringTagTone(spec.Ring), p)
							design.EllipsisText(
								spec.GoPath,
								design.FontMono(),
								style.FontSize(design.DefaultTypography.SizeXS.Size),
								style.TextColor(p.Muted),
							)
						})
					})
					myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						design.IconButton("sidebarRight", "Toggle Inspector", false, p).
							Label("story-inspector-toggle").
							OnClick(func() { pg.InspectorOpen.Set(!pg.InspectorOpen.Get()) })
					})
				})

			// Stage Toolbar: Theme / Viewport / Dataset / Surface Backdrop
			pg.renderStageToolbar(p)

			// Scrollable Stage Canvas (ScrollContainer outside Dynamic; DynamicOn inside)
			design.ScrollContainer(p, func() {
				myui.Column().Style(
					style.Padding(16),
					style.Gap(16),
					style.Width(style.Percent(100)),
				).Children(func() {
					myui.DynamicOn(func() stageKey {
						return stageKey{
							id:      pg.SelectedID.Get(),
							theme:   pg.ThemeMode.Get(),
							vw:      pg.ViewportW.Get(),
							dataset: pg.Dataset.Get(),
							surface: pg.Surface.Get(),
						}
					}, func(k stageKey) {
						spec := pg.activeSpec(k.id)
						knobs := pg.knobsFor(spec, layers)
						pg.renderStageContent(p, spec, knobs, k.theme, k.vw, k.dataset, k.surface)
					})
				})
			}).TrackScroll(pg.stageScroll).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)))
		})
}

func (pg *Page) renderStageToolbar(p design.Palette) {
	myui.Row().
		Label("story-stage-toolbar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(10),
			style.Wrap(true),
			style.Align(style.Center),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.Background(p.Side),
		).
		Children(func() {
			// Theme switcher
			renderPillGroup(p, []pillOption{
				{id: "story-theme-light", text: "Light", active: func() bool { return pg.ThemeMode.Get() == ThemeLight }, onClick: func() { pg.ThemeMode.Set(ThemeLight) }},
				{id: "story-theme-dark", text: "Dark", active: func() bool { return pg.ThemeMode.Get() == ThemeDark }, onClick: func() { pg.ThemeMode.Set(ThemeDark) }},
				{id: "story-theme-dual", text: "Dual", active: func() bool { return pg.ThemeMode.Get() == ThemeDual }, onClick: func() { pg.ThemeMode.Set(ThemeDual) }},
			})
			// Viewport width presets
			renderPillGroup(p, []pillOption{
				{id: "story-vw-360", text: "360", active: func() bool { return pg.ViewportW.Get() == 360 }, onClick: func() { pg.ViewportW.Set(360) }},
				{id: "story-vw-640", text: "640", active: func() bool { return pg.ViewportW.Get() == 640 }, onClick: func() { pg.ViewportW.Set(640) }},
				{id: "story-vw-768", text: "768", active: func() bool { return pg.ViewportW.Get() == 768 }, onClick: func() { pg.ViewportW.Set(768) }},
				{id: "story-vw-1280", text: "1280", active: func() bool { return pg.ViewportW.Get() == 1280 }, onClick: func() { pg.ViewportW.Set(1280) }},
			})
			// Dataset switcher
			renderPillGroup(p, []pillOption{
				{id: "story-dataset-demo", text: "Demo", active: func() bool { return pg.Dataset.Get() == DataDemo }, onClick: func() { pg.Dataset.Set(DataDemo) }},
				{id: "story-dataset-worst", text: "Worst-Case", active: func() bool { return pg.Dataset.Get() == DataWorstCase }, onClick: func() { pg.Dataset.Set(DataWorstCase) }},
			})
			// 4-Surface backdrop switcher
			renderPillGroup(p, []pillOption{
				{id: "story-surface-rail", text: "rail", active: func() bool { return pg.Surface.Get() == SurfaceRail }, onClick: func() { pg.Surface.Set(SurfaceRail) }},
				{id: "story-surface-side", text: "side", active: func() bool { return pg.Surface.Get() == SurfaceSide }, onClick: func() { pg.Surface.Set(SurfaceSide) }},
				{id: "story-surface-page", text: "page", active: func() bool { return pg.Surface.Get() == SurfacePage }, onClick: func() { pg.Surface.Set(SurfacePage) }},
				{id: "story-surface-elevated", text: "elevated", active: func() bool { return pg.Surface.Get() == SurfaceElevated }, onClick: func() { pg.Surface.Set(SurfaceElevated) }},
			})
		})
}

func (pg *Page) renderStageContent(
	hostP design.Palette,
	spec StorySpec,
	knobs *Knobs,
	theme ThemeMode,
	vw int,
	ds Dataset,
	surf SurfaceKind,
) {
	if spec.Summary != "" {
		myui.Text(spec.Summary).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.TextColor(hostP.Muted),
		)
	}

	if len(spec.Flow) > 0 {
		if spec.Render == nil {
			pg.renderFlowBoard(hostP, spec, theme, vw, ds, surf)
			return
		}
		myui.Dynamic(func() {
			mode := pg.StageMode.Get()
			if mode == "" {
				mode = "flow"
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "flow", Label: fmt.Sprintf("全状态叙事板 (%d)", len(spec.Flow)), TestLabel: "story-mode-flow"},
					{ID: "playground", Label: "交互调参", TestLabel: "story-mode-playground"},
				}, mode, func(next string) {
					pg.StageMode.Set(next)
				}, hostP)
			})
			if mode == "flow" {
				pg.renderFlowBoard(hostP, spec, theme, vw, ds, surf)
				return
			}
			pg.renderPlaygroundStage(hostP, spec, knobs, theme, vw, ds, surf)
		})
		return
	}
	pg.renderPlaygroundStage(hostP, spec, knobs, theme, vw, ds, surf)
}

func (pg *Page) renderPlaygroundStage(
	hostP design.Palette,
	spec StorySpec,
	knobs *Knobs,
	theme ThemeMode,
	vw int,
	ds Dataset,
	surf SurfaceKind,
) {

	renderOneCanvas := func(label string, stageP design.Palette, maxW float32) {
		bg := backdropColor(stageP, surf)
		myui.Column().
			Label("story-canvas-"+label).
			Style(
				style.Width(style.Percent(100)),
				style.MaxWidth(maxW),
				style.Background(bg),
				style.BorderWidth(1),
				style.BorderColor(stageP.Line),
				style.Radius(design.DefaultRadii.LG),
				style.Padding(16),
				style.Gap(12),
			).
			Children(func() {
				myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Text(label).Style(
						design.FontMono(),
						style.FontSize(10),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(stageP.Faint),
					)
					myui.Text(fmt.Sprintf("%dpx · %s", vw, surfaceName(surf))).Style(
						design.FontMono(),
						style.FontSize(10),
						style.TextColor(stageP.Faint),
					)
				})
				if spec.Render != nil {
					spec.Render(stageP, knobs, ds)
				}
			})
	}

	switch theme {
	case ThemeDual:
		myui.Row().Style(style.Gap(12), style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Start)).Children(func() {
			myui.Column().Style(style.Grow(1), style.MinWidth(280)).Children(func() {
				renderOneCanvas("light", design.LightPalette, float32(vw))
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(280)).Children(func() {
				renderOneCanvas("dark", design.DarkPalette, float32(vw))
			})
		})
	case ThemeDark:
		renderOneCanvas("dark", design.DarkPalette, float32(vw))
	default:
		renderOneCanvas("light", design.LightPalette, float32(vw))
	}

	if len(spec.Variants) > 0 {
		stageP := design.LightPalette
		if theme == ThemeDark {
			stageP = design.DarkPalette
		}
		myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
			design.SectionTitle(hostP, "Variant Matrix", fmt.Sprintf("%d variants", len(spec.Variants)))
			myui.Row().Style(style.Wrap(true), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				for _, v := range spec.Variants {
					variant := v
					myui.Column().Style(
						style.Background(backdropColor(stageP, surf)),
						style.BorderWidth(1),
						style.BorderColor(stageP.Line),
						style.Radius(design.DefaultRadii.MD),
						style.Padding(12),
						style.Gap(8),
						style.MinWidth(180),
					).Children(func() {
						myui.Text(variant.Name).Style(
							design.FontMono(),
							style.FontSize(10),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(stageP.Faint),
						)
						if variant.Render != nil {
							variant.Render(stageP, knobs, ds)
						}
					})
				}
			})
		})
	}
}

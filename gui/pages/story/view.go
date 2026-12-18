package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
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
					design.FontSans(),
					style.FontSize(design.DefaultTypography.SizeSM.Size),
					style.FontWeight(design.FontWeightMedium),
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
									design.FontMono(),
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
						})
					})
				})
			}).TrackScroll(pg.inspectorScroll).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)))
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
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(design.FontWeightMedium),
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
			design.FontSans(),
			style.FontSize(design.DefaultTypography.Size2XS.Size),
			style.TextColor(p.Muted),
		)
		myui.Text(val).Style(design.TabularTextStyle(design.DefaultTypography.Size2XS, design.FontWeightMedium, p.Ink)...)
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

func (pg *Page) renderFlowBoard(
	hostP design.Palette,
	spec StorySpec,
	theme ThemeMode,
	vw int,
	ds Dataset,
	surf SurfaceKind,
) {
	states := spec.Flow
	if len(states) == 0 {
		return
	}

	titleByID := make(map[string]string, len(states))
	indexByID := make(map[string]int, len(states))
	for i, st := range states {
		titleByID[st.ID] = st.Title
		indexByID[st.ID] = i + 1
	}

	myui.Column().
		Label("story-flow-board-"+spec.ID).
		Style(style.Width(style.Percent(100)), style.Gap(16)).
		Children(func() {
			// 1. Top Interactive Flow Map: scannable horizontal strip of all states + transitions.
			myui.Column().
				Label("story-flow-map").
				Style(
					style.Width(style.Percent(100)),
					style.Padding(12, 14, 12, 14),
					style.Gap(8),
					style.Radius(design.DefaultRadii.LG),
					style.Background(hostP.Side),
					style.BorderWidth(1),
					style.BorderColor(hostP.Line),
				).
				Children(func() {
					myui.Dynamic(func() {
						activeID := pg.ActiveFlowState.Get()
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								design.Icon("branch", 13, hostP.Accent)
								design.Text("状态流转总览", design.RoleCaption, hostP, style.TextColor(hostP.Ink), style.FontWeight(design.FontWeightMedium))
								design.CountPill(fmt.Sprintf("%d 个状态", len(states)), false, hostP)
							})
							if activeID != "" {
								design.ActionButton("显示全部状态", design.ButtonGhost, hostP).
									Label("story-flow-clear-focus").
									OnClick(func() { pg.ActiveFlowState.Set("") })
							} else {
								design.Text("点选任意状态节点可高亮上下游流转关系", design.RoleCaption, hostP, style.TextColor(hostP.Faint))
							}
						})

						myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
							for i, st := range states {
								cur := st
								idx := i + 1
								isSel := activeID == cur.ID
								bg := hostP.Elevated
								border := hostP.Line
								fg := hostP.Muted
								if isSel {
									bg = hostP.Selected
									border = hostP.Accent
									fg = hostP.Ink
								}
								myui.ButtonBase().
									Label("story-flow-node-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Height(28),
										style.Padding(0, 10, 0, 8),
										style.Gap(6),
										style.Align(style.Center),
										style.Radius(design.DefaultRadii.MD),
										style.Background(bg),
										style.BorderWidth(1),
										style.BorderColor(border),
										style.Hover(style.Background(hostP.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if pg.ActiveFlowState.Peek() == cur.ID {
											pg.ActiveFlowState.Set("")
										} else {
											pg.ActiveFlowState.Set(cur.ID)
										}
									}).
									Children(func() {
										myui.Textf("%02d", idx).Style(
											design.FontMono(),
											style.FontSize(10.5),
											style.FontWeight(design.FontWeightMedium),
											style.TextColor(hostP.Accent),
										)
										design.Text(cur.Title, design.RoleCaption, hostP, style.TextColor(fg), style.SingleLine(true))
									})
								if i < len(states)-1 {
									design.Icon("next", 11, hostP.Faint)
								}
							}
						})
					})
				})

			// 2. Multi-Artboard Grid: every state rendered statically side-by-side with zero backend.
			renderArtboardsForPalette := func(modeLabel string, stageP design.Palette) {
				myui.Dynamic(func() {
					activeID := pg.ActiveFlowState.Get()
					connected := make(map[string]bool, 4)
					if activeID != "" {
						connected[activeID] = true
						for _, st := range states {
							if st.ID == activeID {
								for _, tr := range st.Transitions {
									connected[tr.Target] = true
								}
							}
							for _, tr := range st.Transitions {
								if tr.Target == activeID {
									connected[st.ID] = true
								}
							}
						}
					}

					myui.Row().
						Label("story-flow-grid-"+modeLabel).
						Style(
							style.Width(style.Percent(100)),
							style.Wrap(true),
							style.Gap(16),
							style.Align(style.Start),
						).
						Children(func() {
							for i, st := range states {
								cur := st
								idx := i + 1
								isSel := activeID == cur.ID
								isRelated := activeID != "" && !isSel && connected[cur.ID]
								isDimmed := activeID != "" && !connected[cur.ID]

								cardW := cur.Width
								if cardW <= 0 {
									cardW = float32(min(vw, 640))
									if cardW < 340 {
										cardW = 340
									}
								}
								if vw > 0 && float32(vw) < cardW {
									cardW = float32(vw)
								}

								borderCol := stageP.Line
								if isSel {
									borderCol = stageP.Accent
								} else if isRelated {
									borderCol = stageP.Water.Alpha(0.6)
								}

								cardAttrs := []style.Attr{
									style.Width(style.Percent(100)),
									style.MaxWidth(cardW),
									style.Radius(design.DefaultRadii.LG),
									style.Background(stageP.Elevated),
									style.BorderWidth(1),
									style.BorderColor(borderCol),
									style.Overflow(style.Clip),
								}
								if isDimmed {
									cardAttrs = append(cardAttrs, style.Opacity(0.55))
								}

								myui.Column().
									Label("story-flow-state-" + cur.ID).
									Style(cardAttrs...).
									Children(func() {
										// Artboard Header.
										myui.ButtonBase().
											Label("story-flow-header-"+cur.ID).
											Style(
												style.Direction(style.Horizontal),
												style.Width(style.Percent(100)),
												style.Padding(10, 14, 10, 14),
												style.Gap(8),
												style.Align(style.Start),
												style.Justify(style.SpaceBetween),
												style.Background(stageP.Side),
												style.BorderWidth(0, 0, 1, 0),
												style.BorderColor(stageP.Line),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												if pg.ActiveFlowState.Peek() == cur.ID {
													pg.ActiveFlowState.Set("")
												} else {
													pg.ActiveFlowState.Set(cur.ID)
												}
											}).
											Children(func() {
												myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
													myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
														myui.Textf("%02d", idx).Style(
															design.FontMono(),
															style.FontSize(11),
															style.FontWeight(design.FontWeightSemibold),
															style.TextColor(stageP.Accent),
														)
														design.Text(cur.Title, design.RoleBody, stageP, style.FontSize(13), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
													})
													if cur.Subtitle != "" {
														design.Text(cur.Subtitle, design.RoleCaption, stageP, style.TextColor(stageP.Muted))
													}
												})
												myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
													if cur.Badge != "" {
														design.Tag(cur.Badge, cur.Tone, stageP)
													}
												})
											})

										// Pure-Mock Live Artboard Canvas.
										myui.Column().
											Style(
												style.Width(style.Percent(100)),
												style.Padding(14),
												style.Gap(10),
												style.Background(backdropColor(stageP, surf)),
											).
											Children(func() {
												if cur.Render != nil {
													cur.Render(stageP, ds)
												}
											})

										// Outgoing Transitions Footer.
										if len(cur.Transitions) > 0 {
											myui.Row().
												Style(
													style.Width(style.Percent(100)),
													style.Wrap(true),
													style.Padding(8, 12, 8, 12),
													style.Gap(6),
													style.Align(style.Center),
													style.Background(stageP.Side.Alpha(0.65)),
													style.BorderWidth(1, 0, 0, 0),
													style.BorderColor(stageP.Line),
												).
												Children(func() {
													design.Text("流转", design.RoleCaption, stageP, style.TextColor(stageP.Faint))
													for _, tr := range cur.Transitions {
														curTr := tr
														targetLbl := titleByID[curTr.Target]
														if targetLbl == "" {
															targetLbl = curTr.Target
														}
														targetIdx := indexByID[curTr.Target]
														pillBorder := stageP.Line
														pillFg := stageP.Ink
														iconCol := stageP.Accent
														switch curTr.Kind {
														case "error":
															pillBorder = stageP.Berry.Alpha(0.4)
															pillFg = stageP.Berry
															iconCol = stageP.Berry
														case "system":
															pillBorder = stageP.Water.Alpha(0.45)
															iconCol = stageP.Water
														}
														myui.ButtonBase().
															Label(fmt.Sprintf("story-flow-edge-%s-to-%s", cur.ID, curTr.Target)).
															Style(
																style.Direction(style.Horizontal),
																style.Height(24),
																style.Padding(0, 8, 0, 8),
																style.Gap(5),
																style.Align(style.Center),
																style.Radius(999),
																style.Background(stageP.Elevated),
																style.BorderWidth(1),
																style.BorderColor(pillBorder),
																style.Hover(style.Background(stageP.Hover)),
																style.Cursor(style.CursorPointer),
															).
															OnClick(func() {
																pg.ActiveFlowState.Set(curTr.Target)
															}).
															Children(func() {
																design.Text(curTr.Trigger, design.RoleCaption, stageP, style.TextColor(pillFg), style.SingleLine(true))
																design.Icon("next", 10, iconCol)
																myui.Textf("%02d %s", targetIdx, targetLbl).Style(
																	design.FontSans(),
																	style.FontSize(10.5),
																	style.TextColor(stageP.Muted),
																	style.SingleLine(true),
																)
															})
													}
												})
										}
									})
							}
						})
				})
			}

			switch theme {
			case ThemeDual:
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(20)).Children(func() {
					design.SectionTitle(hostP, "Light Mode", fmt.Sprintf("%d states", len(states)))
					renderArtboardsForPalette("light", design.LightPalette)
					design.SectionTitle(hostP, "Dark Mode", fmt.Sprintf("%d states", len(states)))
					renderArtboardsForPalette("dark", design.DarkPalette)
				})
			case ThemeDark:
				renderArtboardsForPalette("dark", design.DarkPalette)
			default:
				renderArtboardsForPalette("light", design.LightPalette)
			}
		})
}

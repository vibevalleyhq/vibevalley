package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// ThreePaneProps configures a persistent Sidebar | MainStage | RightPane split shell.
type ThreePaneProps struct {
	RootLabel         string
	SidebarSplitLabel string
	RightSplitLabel   string

	SidebarVisible   func() bool
	RightPaneVisible func() bool
	SidebarWidth     *myui.Signal[float32]
	RightPaneWidth   *myui.Signal[float32]

	MainMinW                                float32
	SidebarMinW, SidebarMaxW, SidebarResetW float32
	RightMinW, RightMaxW, RightResetW       float32

	RenderSidebar   func()
	RenderMainStage func()
	RenderRightPane func()
}

// ThreePane mounts a persistent 3-pane layout where MainStage stays permanently
// mounted across Sidebar and RightPane toggles, preventing costly teardown of
// editors, virtual lists, or composers.
func ThreePane(p Palette, props ThreePaneProps) {
	rootLbl := props.RootLabel
	if rootLbl == "" {
		rootLbl = "three-pane-view"
	}
	sideSplitLbl := props.SidebarSplitLabel
	if sideSplitLbl == "" {
		sideSplitLbl = "three-pane-sidebar-split"
	}
	rightSplitLbl := props.RightSplitLabel
	if rightSplitLbl == "" {
		rightSplitLbl = "three-pane-right-split"
	}
	sideMin, sideMax, sideReset := props.SidebarMinW, props.SidebarMaxW, props.SidebarResetW
	if sideMin <= 0 {
		sideMin = 180
	}
	if sideMax <= sideMin {
		sideMax = 420
	}
	if sideReset <= 0 {
		sideReset = 256
	}
	rightMin, rightMax, rightReset := props.RightMinW, props.RightMaxW, props.RightResetW
	if rightMin <= 0 {
		rightMin = 260
	}
	if rightMax <= rightMin {
		rightMax = 960
	}
	if rightReset <= 0 {
		rightReset = 376
	}

	renderStageAndRight := func() {
		stage := myui.Row()
		size := stage.Size()
		stage.
			Label(rightSplitLbl).
			Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Overflow(style.Clip)).
			Children(func() {
				if props.RenderMainStage != nil {
					props.RenderMainStage()
				}
				myui.Show(func() bool {
					return props.RightPaneVisible != nil && props.RightPaneVisible()
				}, func() {
					CollapsibleResizeDivider(p, props.RightPaneWidth, rightMin, rightMax, rightReset, true)
					myui.Box().
						Style(
							style.Width(func() style.Length {
								w := rightReset
								if props.RightPaneWidth != nil {
									w = props.RightPaneWidth.Get()
								}
								limit := rightMax
								if width := size.Get().Width; props.MainMinW > 0 && width > 0 {
									limit = min(limit, max(rightMin, width-props.MainMinW-6))
								}
								return style.Px(ClampFloat32(w, rightMin, limit))
							}),
							style.Height(style.Percent(100)),
							style.MinHeight(0),
							style.NoShrink(true),
							style.Overflow(style.Clip),
						).
						Children(func() {
							if props.RenderRightPane != nil {
								props.RenderRightPane()
							}
						})
				})
			})
	}

	root := myui.Row()
	rootSize := root.Size()
	root.Label(rootLbl).
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
		Children(func() {
			myui.Row().
				Label(sideSplitLbl).
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Overflow(style.Clip)).
				Children(func() {
					myui.Show(func() bool {
						return props.SidebarVisible != nil && props.SidebarVisible()
					}, func() {
						myui.Box().
							Style(
								style.Width(func() style.Length {
									w := sideReset
									if props.SidebarWidth != nil {
										w = props.SidebarWidth.Get()
									}
									limit := sideMax
									if props.MainMinW > 0 && props.RightPaneVisible != nil && props.RightPaneVisible() {
										if rw := rootSize.Get().Width; rw > 0 {
											limit = min(limit, max(sideMin, rw-props.MainMinW-rightMin-12))
										}
									}
									return style.Px(ClampFloat32(w, sideMin, limit))
								}),
								style.Height(style.Percent(100)),
								style.MinHeight(0),
								style.NoShrink(true),
								style.Overflow(style.Clip),
							).
							Children(func() {
								if props.RenderSidebar != nil {
									props.RenderSidebar()
								}
							})
						CollapsibleResizeDivider(p, props.SidebarWidth, sideMin, sideMax, sideReset, false)
					})
					renderStageAndRight()
				})
		})
}

// TwoPaneProps configures a reusable collapsible Sidebar | Main split layout.
type TwoPaneProps struct {
	RootLabel      string
	SidebarVisible func() bool
	SidebarWidth   *myui.Signal[float32]
	SidebarMinW    float32
	SidebarMaxW    float32
	SidebarResetW  float32
	RenderSidebar  func()
	RenderMain     func()
}

// TwoPane mounts a persistent Sidebar | Main split where Main stays mounted
// across Sidebar visibility toggles.
func TwoPane(p Palette, props TwoPaneProps) {
	rootLbl := props.RootLabel
	if rootLbl == "" {
		rootLbl = "two-pane-view"
	}
	sideMin, sideMax, sideReset := props.SidebarMinW, props.SidebarMaxW, props.SidebarResetW
	if sideMin <= 0 {
		sideMin = 180
	}
	if sideMax <= sideMin {
		sideMax = 420
	}
	if sideReset <= 0 {
		sideReset = 256
	}

	myui.Row().
		Label(rootLbl).
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
		Children(func() {
			myui.Show(func() bool {
				return props.SidebarVisible == nil || props.SidebarVisible()
			}, func() {
				myui.Box().
					Style(
						style.Width(func() style.Length {
							w := sideReset
							if props.SidebarWidth != nil {
								w = props.SidebarWidth.Get()
							}
							return style.Px(ClampFloat32(w, sideMin, sideMax))
						}),
						style.Height(style.Percent(100)),
						style.MinHeight(0),
						style.NoShrink(true),
						style.Overflow(style.Clip),
					).
					Children(func() {
						if props.RenderSidebar != nil {
							props.RenderSidebar()
						}
					})
				CollapsibleResizeDivider(p, props.SidebarWidth, sideMin, sideMax, sideReset, false)
			})
			myui.Box().
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Overflow(style.Clip)).
				Children(func() {
					if props.RenderMain != nil {
						props.RenderMain()
					}
				})
		})
}

// ClampFloat32 bounds v to the inclusive range [lo, hi].
func ClampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// CollapsibleResizeDivider renders a 1px hairline with a 6px hit target that
// drags widthSig horizontally and double-clicks back to resetW.
func CollapsibleResizeDivider(
	p Palette,
	widthSig *myui.Signal[float32],
	minW, maxW, resetW float32,
	secondPane bool,
) {
	dragging := false
	var dragFrom, dragStartX float32

	myui.Box().
		Group().
		Style(
			style.Position(style.Relative),
			style.Width(1),
			style.Height(style.Percent(100)),
			style.NoShrink(true),
			style.Background(p.Line),
			style.GroupHover(style.Background(p.Accent)),
		).
		Children(func() {
			myui.Box().
				Label("Divider").
				Style(
					style.Position(style.Absolute),
					style.Left(-3),
					style.Width(6),
					style.Top(0),
					style.Bottom(0),
					style.ZIndex(5),
					style.Cursor(style.CursorResizeEW),
				).
				OnPointer(func(ev myui.PointerEvent) {
					if widthSig == nil {
						return
					}
					if ev.Button != 0 && (ev.Kind == myui.PointerPress || ev.Kind == myui.PointerMove) {
						return
					}
					switch ev.Kind {
					case myui.PointerPress:
						if ev.Clicks == 2 {
							widthSig.Set(resetW)
							dragging = false
							return
						}
						dragFrom = ClampFloat32(widthSig.Peek(), minW, maxW)
						dragStartX = ev.Window.X
						dragging = true
					case myui.PointerMove:
						if !dragging {
							return
						}
						delta := ev.Window.X - dragStartX
						next := dragFrom + delta
						if secondPane {
							next = dragFrom - delta
						}
						widthSig.Set(ClampFloat32(next, minW, maxW))
					case myui.PointerRelease, myui.PointerCancel:
						dragging = false
					}
				})
		})
}

// PersistentScroll mounts ScrollContainer outside myui.Dynamic and tracks
// scroll position in state so reactive updates inside body never reset scroll.
func PersistentScroll(p Palette, state *myui.ScrollState, body func()) myui.Element {
	sv := ScrollContainer(p, func() {
		myui.Dynamic(body)
	})
	if state != nil {
		sv.TrackScroll(state)
	}
	return sv.Style(
		style.Grow(1),
		style.MinHeight(0),
		style.MinWidth(0),
		style.Width(style.Percent(100)),
		style.Height(style.Percent(100)),
	)
}

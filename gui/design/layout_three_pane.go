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
						if props.SidebarVisible == nil || !props.SidebarVisible() {
							return false
						}
						if props.MainMinW <= 0 || props.RightPaneVisible == nil || !props.RightPaneVisible() {
							return true
						}
						w := rootSize.Get().Width
						side := sideReset
						if props.SidebarWidth != nil {
							side = ClampFloat32(props.SidebarWidth.Get(), sideMin, sideMax)
						}
						return w == 0 || w >= side+props.MainMinW+rightReset+12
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
					renderStageAndRight()
				})
		})
}

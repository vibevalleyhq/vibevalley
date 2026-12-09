package layouts

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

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
func TwoPane(p design.Palette, props TwoPaneProps) {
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

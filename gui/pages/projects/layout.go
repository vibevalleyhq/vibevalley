package projects

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/layouts"
)

// LayoutProps configures the persistent 3-pane Projects page shell.
type LayoutProps struct {
	SidebarVisible   func() bool
	RightPaneVisible func() bool
	SidebarWidth     *myui.Signal[float32]
	RightPaneWidth   *myui.Signal[float32]
	RenderSidebar    func()
	RenderMainStage  func()
	RenderRightPane  func()
}

// RenderLayout mounts the persistent 3-pane Projects layout via gui/layouts.ThreePane.
func RenderLayout(p design.Palette, props LayoutProps) {
	layouts.ThreePane(p, layouts.ThreePaneProps{
		RootLabel:         "projects-view",
		SidebarSplitLabel: "projects-sidebar-split",
		RightSplitLabel:   "projects-right-split",
		SidebarVisible:    props.SidebarVisible,
		RightPaneVisible:  props.RightPaneVisible,
		SidebarWidth:      props.SidebarWidth,
		RightPaneWidth:    props.RightPaneWidth,
		SidebarMinW:       180,
		SidebarMaxW:       420,
		SidebarResetW:     256,
		RightMinW:         260,
		RightMaxW:         1200,
		RightResetW:       376,
		RenderSidebar:     props.RenderSidebar,
		RenderMainStage:   props.RenderMainStage,
		RenderRightPane:   props.RenderRightPane,
	})
}

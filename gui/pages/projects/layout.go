package projects

import (
	"vibevalley.dev/vibevalley/gui/design"
)

// RenderLayout mounts the persistent 3-pane Projects layout via gui/design.ThreePane.
func renderLayoutImpl(p design.Palette, props LayoutProps) {
	design.ThreePane(p, design.ThreePaneProps{
		RootLabel:         "projects-view",
		SidebarSplitLabel: "projects-sidebar-split",
		RightSplitLabel:   "projects-right-split",
		SidebarVisible:    props.SidebarVisible,
		RightPaneVisible:  props.RightPaneVisible,
		SidebarWidth:      props.SidebarWidth,
		RightPaneWidth:    props.RightPaneWidth,
		MainMinW:          490,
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

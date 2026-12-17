package chat

import (
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ---------------------------------------------------------------------------
// ThoughtChain
// ---------------------------------------------------------------------------

// ThoughtChainKind selects which process-tree step a ThoughtChainItem renders.
type ThoughtChainKind string

const (
	ThoughtChainThinking ThoughtChainKind = "thinking"
	ThoughtChainTool     ThoughtChainKind = "tool"
	ThoughtChainFiles    ThoughtChainKind = "files"
)

// ThoughtChainItem is one step inside ThoughtChain. Populate Thinking, Tool, or Files
// matching Kind (when Kind is empty, the first non-nil payload is used).
type ThoughtChainItem struct {
	Kind     ThoughtChainKind
	Thinking *ThinkingBlockProps
	Tool     *ToolUseBarProps
	Files    *FileChangeTreeProps
}

// ThoughtChainProps configures ThoughtChain: a declarative vertical process-tree container
// that automatically links ThinkingBlock, ToolUseBar, and FileChangeTree nodes along the
// continuous x = 11px vector spine with curved quadratic Bezier forks.
type ThoughtChainProps struct {
	Label        string
	Items        []ThoughtChainItem
	ConnectAbove bool
	ConnectBelow bool
}

var (
	thoughtChainRootStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(0),
		style.Overflow(style.Clip),
	)
)

func thoughtChainItemActive(it ThoughtChainItem) bool {
	switch thoughtChainResolvedKind(it) {
	case ThoughtChainThinking:
		return it.Thinking != nil && it.Thinking.Streaming
	case ThoughtChainTool:
		return it.Tool != nil && it.Tool.Running
	case ThoughtChainFiles:
		if it.Files == nil {
			return false
		}
		for _, f := range it.Files.Items {
			if f.Running {
				return true
			}
		}
	}
	return false
}

func thoughtChainResolvedKind(it ThoughtChainItem) ThoughtChainKind {
	if it.Kind != "" {
		return it.Kind
	}
	switch {
	case it.Thinking != nil:
		return ThoughtChainThinking
	case it.Tool != nil:
		return ThoughtChainTool
	case it.Files != nil:
		return ThoughtChainFiles
	default:
		return ""
	}
}

// ThoughtChain renders a declarative vertical process-tree connecting ThinkingBlock, ToolUseBar,
// and FileChangeTree steps along the x = 11px spine with automatic TreeSpineProps linking.
func ThoughtChain(p design.Palette, props ThoughtChainProps) myui.Element {
	lbl := props.Label
	if lbl == "" {
		lbl = "thought-chain"
	}
	// Precompute whether any item at or below index i is active so the spine highlights down to it.
	activeAtOrBelow := make([]bool, len(props.Items))
	running := false
	for i := len(props.Items) - 1; i >= 0; i-- {
		if thoughtChainItemActive(props.Items[i]) {
			running = true
		}
		activeAtOrBelow[i] = running
	}

	return myui.Column().Label(lbl).BaseStyle(thoughtChainRootStyle).Children(func() {
		for i, it := range props.Items {
			spine := TreeSpineProps{
				Enabled:      true,
				ConnectAbove: props.ConnectAbove || i > 0,
				ConnectBelow: props.ConnectBelow || i < len(props.Items)-1,
				ActiveBranch: activeAtOrBelow[i],
			}
			switch thoughtChainResolvedKind(it) {
			case ThoughtChainThinking:
				if it.Thinking != nil {
					cp := *it.Thinking
					cp.Spine = spine
					ThinkingBlock(p, cp)
				}
			case ThoughtChainTool:
				if it.Tool != nil {
					cp := *it.Tool
					cp.Spine = spine
					ToolUseBar(p, cp)
				}
			case ThoughtChainFiles:
				if it.Files != nil {
					cp := *it.Files
					cp.Spine = spine
					FileChangeTree(p, cp)
				}
			}
		}
	})
}

// ---------------------------------------------------------------------------
// AgentWorkspace
// ---------------------------------------------------------------------------

// WorkspaceTab identifies one segmented tab in AgentWorkspace.
type WorkspaceTab string

const (
	WorkspaceTabFiles    WorkspaceTab = "files"
	WorkspaceTabChanges  WorkspaceTab = "changes"
	WorkspaceTabTerminal WorkspaceTab = "terminal"
	WorkspaceTabPreview  WorkspaceTab = "preview"
)

// AgentWorkspaceProps configures the companion AgentWorkspace frame.
type AgentWorkspaceProps struct {
	ActiveTab    WorkspaceTab
	ChangesCount int
	ActivePath   string
	Collapsed    bool
	Zh           bool
	OnSelectTab  func(WorkspaceTab)
	OnToggle     func()
	Body         func()
}

var (
	agentWorkspaceRoot = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	agentWorkspaceHeader = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Padding(6, 8, 6, 8),
		style.Gap(8),
	)
	agentWorkspaceTabGroup = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Padding(2, 2, 2, 2),
		style.Gap(2),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
	)
	agentWorkspaceTabBtn = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(5),
		style.Height(24),
		style.PaddingX(8),
		style.Radius(design.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
	)
	agentWorkspaceCountBadge = style.Of(
		style.Padding(0.5, 5, 0.5, 5),
		style.Radius(design.DefaultRadii.Full),
		style.NoShrink(true),
	)
	agentWorkspaceBreadcrumb = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(5, 10, 5, 10),
		style.BorderWidth(1, 0, 0, 0),
	)
	agentWorkspaceBodySlot = style.Of(
		style.Width(style.Percent(100)),
		style.Grow(1),
		style.MinWidth(0),
		style.BorderWidth(1, 0, 0, 0),
	)
)

type workspaceTabSpec struct {
	tab   WorkspaceTab
	icon  string
	label string
	zh    string
}

var workspaceTabs = [...]workspaceTabSpec{
	{tab: WorkspaceTabFiles, icon: "folder", label: "Files", zh: "文件"},
	{tab: WorkspaceTabChanges, icon: "diff", label: "Changes", zh: "变更"},
	{tab: WorkspaceTabTerminal, icon: "terminal", label: "Terminal", zh: "终端"},
	{tab: WorkspaceTabPreview, icon: "web", label: "Preview", zh: "预览"},
}

// AgentWorkspace renders a companion agent workspace frame with a segmented tab header
// (Files, Changes with count badge, Terminal, Preview), active path breadcrumb, collapse action,
// and body slot.
func AgentWorkspace(p design.Palette, props AgentWorkspaceProps) myui.Element {
	active := props.ActiveTab
	if active == "" {
		active = WorkspaceTabFiles
	}
	return myui.Column().
		Label("agent-workspace").
		BaseStyle(agentWorkspaceRoot, style.Background(p.Elevated), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().
				BaseStyle(agentWorkspaceHeader, style.Background(p.Side)).
				Children(func() {
					myui.Row().
						BaseStyle(agentWorkspaceTabGroup, style.Background(p.Page), style.BorderColor(p.Line)).
						Children(func() {
							for _, spec := range workspaceTabs {
								sp := spec
								isActive := sp.tab == active
								bg := style.Transparent
								fg := p.Muted
								weight := design.FontWeightRegular
								if isActive {
									bg = p.Elevated
									fg = p.Ink
									weight = design.FontWeightMedium
								}
								btn := myui.ButtonBase().
									Label("agent-workspace-tab-"+string(sp.tab)).
									BaseStyle(
										agentWorkspaceTabBtn,
										style.Background(bg),
										style.Hover(style.Background(p.Hover)),
										style.FocusVisible(style.BorderColor(p.Focus)),
									)
								if props.OnSelectTab != nil {
									btn = btn.OnClick(func() { props.OnSelectTab(sp.tab) })
								}
								btn.Children(func() {
									design.Icon(sp.icon, 12, fg)
									myui.Text(design.PickLocale(props.Zh, sp.zh, sp.label)).Style(
										agentCaptionAttrs,
										style.FontWeight(weight),
										style.TextColor(fg),
									)
									if sp.tab == WorkspaceTabChanges && props.ChangesCount > 0 {
										myui.Box().
											Label("agent-workspace-changes-count").
											BaseStyle(agentWorkspaceCountBadge, style.Background(p.Water.Alpha(0.16))).
											Children(func() {
												myui.Text(strconv.Itoa(props.ChangesCount)).Style(
													agentMonoAttrs,
													style.TextColor(p.Water),
												)
											})
									}
								})
							}
						})
					agentSpacer()
					toggleIcon := "chevronDown"
					toggleTip := design.PickLocale(props.Zh, "收起工作区", "Collapse workspace")
					if props.Collapsed {
						toggleIcon = "chevronRight"
						toggleTip = design.PickLocale(props.Zh, "展开工作区", "Expand workspace")
					}
					btn := design.CompactIconButton(toggleIcon, toggleTip, design.CompactToneDefault, p).
						Label("agent-workspace-collapse")
					if props.OnToggle != nil {
						btn.OnClick(props.OnToggle)
					}
				})

			if props.Collapsed {
				return
			}

			if props.ActivePath != "" {
				myui.Row().
					Label("agent-workspace-breadcrumb").
					BaseStyle(agentWorkspaceBreadcrumb, style.Background(p.Page), style.BorderColor(p.Line)).
					Children(func() {
						design.FileIcon(props.ActivePath, false, false, 13, p)
						design.MiddlePathText(
							props.ActivePath,
							agentMonoAttrs,
							style.Grow(1),
							style.MinWidth(0),
							style.TextColor(p.Muted),
						)
					})
			}

			if props.Body != nil {
				myui.Column().
					Label("agent-workspace-body").
					BaseStyle(agentWorkspaceBodySlot, style.Background(p.Page), style.BorderColor(p.Line)).
					Children(props.Body)
			}
		})
}

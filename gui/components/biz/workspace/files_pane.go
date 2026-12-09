package workspace

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/layouts"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// OpenFileTab represents an open file tab inside the companion files viewer.
type OpenFileTab struct {
	Path  string
	Title string
	Slug  string
}

// FileTreeNode is a pure view-model node for the companion workspace file tree.
type FileTreeNode struct {
	ID        string
	Slug      string
	Label     string
	IsDir     bool
	GitStatus string // "M", "A", or ""
	Children  []FileTreeNode
}

// FilesPaneProps configures the pure business workspace FilesPane component.
type FilesPaneProps struct {
	RepoName       string
	Tree           []FileTreeNode
	ExpandedDirs   map[string]bool
	OpenFiles      []OpenFileTab
	ActiveOpenFile string
	TreeWidth      *myui.Signal[float32]
	TreeVisible    *myui.Signal[bool]
	RenderOpenFile func(tab OpenFileTab)

	OnBackToTree     func()
	OnSelectOpenFile func(path string)
	OnCloseOpenFile  func(path string)
	OnCollapseAll    func()
	OnToggleDir      func(id string)
	OnOpenFile       func(id string)
}

// FilesPane renders the companion right-hub Files tab: standalone file tree when no file is open,
// or an internal draggable Left (File Tree) | Right (Open-File Tabs & Code Viewer) TwoPane split.
func FilesPane(p design.Palette, props FilesPaneProps) {
	var currentOpen *OpenFileTab
	if props.ActiveOpenFile != "" {
		for i := range props.OpenFiles {
			if props.OpenFiles[i].Path == props.ActiveOpenFile {
				currentOpen = &props.OpenFiles[i]
				break
			}
		}
	}

	if currentOpen == nil {
		renderTreeColumn(p, props, true, p.Page)
		return
	}

	treeW := props.TreeWidth
	if treeW == nil {
		treeW = myui.NewSignal[float32](220)
	}
	treeVisible := func() bool {
		if props.TreeVisible == nil {
			return true
		}
		return props.TreeVisible.Get()
	}

	layouts.TwoPane(p, layouts.TwoPaneProps{
		RootLabel:      "projects-files-split",
		SidebarVisible: treeVisible,
		SidebarWidth:   treeW,
		SidebarMinW:    160,
		SidebarMaxW:    400,
		SidebarResetW:  220,
		RenderSidebar: func() {
			renderTreeColumn(p, props, false, p.Side)
		},
		RenderMain: func() {
			myui.Column().
				Label("projects-right-file-viewer").
				Style(
					style.Grow(1),
					style.MinWidth(0),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Background(p.Page),
				).
				Children(func() {
					myui.Row().
						Style(
							style.Height(32),
							style.Width(style.Percent(100)),
							style.NoShrink(true),
							style.PaddingX(8),
							style.Gap(4),
							style.Align(style.Center),
							style.Background(p.Side),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.ButtonBase().
								Label("right-files-back-tree").
								Style(
									style.Direction(style.Horizontal),
									style.Height(22),
									style.PaddingX(6),
									style.Gap(4),
									style.Align(style.Center),
									style.Radius(5),
									style.Cursor(style.CursorPointer),
									style.NoShrink(true),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if props.TreeVisible != nil {
										props.TreeVisible.Set(!props.TreeVisible.Peek())
									} else if props.OnBackToTree != nil {
										props.OnBackToTree()
									}
								}).
								Children(func() {
									components.Icon("folder", 12, p.Muted)
									myui.Text(locales.ProjectsTree()).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})

							myui.Box().Style(style.Width(1), style.Height(12), style.Background(p.Line), style.NoShrink(true))

							for _, f := range props.OpenFiles {
								of := f
								isAct := of.Path == currentOpen.Path
								bg := style.Transparent
								fg := p.Muted
								if isAct {
									bg = p.Page
									fg = p.Ink
								}
								myui.Row().
									Style(
										style.Height(22),
										style.Padding(0, 4, 0, 7),
										style.Gap(4),
										style.Align(style.Center),
										style.Radius(5),
										style.Background(bg),
										style.NoShrink(true),
									).
									Children(func() {
										myui.ButtonBase().
											Label("open-file-tab-" + of.Slug).
											Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).
											OnClick(func() {
												if props.OnSelectOpenFile != nil {
													props.OnSelectOpenFile(of.Path)
												}
											}).
											Children(func() {
												components.FileIcon(of.Path, false, false, 12, p)
												myui.Text(of.Title).Style(
													style.Font(design.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.FontWeight(500),
													style.TextColor(fg),
													style.SingleLine(true),
												)
											})
										myui.ButtonBase().
											Label("close-open-file-"+of.Slug).
											Style(
												style.Width(14),
												style.Height(14),
												style.Align(style.Center),
												style.Justify(style.Center),
												style.Radius(3),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												if props.OnCloseOpenFile != nil {
													props.OnCloseOpenFile(of.Path)
												}
											}).
											Children(func() {
												components.Icon("close", 9, p.Faint)
											})
									})
							}
						})

					if props.RenderOpenFile != nil {
						props.RenderOpenFile(*currentOpen)
					}
				})
		},
	})
}

func renderTreeColumn(p design.Palette, props FilesPaneProps, showResume bool, bg style.Color) {
	myui.Column().
		Label("projects-companion-files").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(bg),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Height(32),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Text(props.RepoName).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						if showResume && len(props.OpenFiles) > 0 {
							lastOpen := props.OpenFiles[len(props.OpenFiles)-1]
							myui.ButtonBase().
								Label("right-files-resume-open").
								Style(
									style.Height(22),
									style.PaddingX(6),
									style.Align(style.Center),
									style.Radius(5),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if props.OnSelectOpenFile != nil {
										props.OnSelectOpenFile(lastOpen.Path)
									}
								}).
								Children(func() {
									myui.Text(lastOpen.Title).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Accent),
										style.SingleLine(true),
									)
								})
						}
						myui.ButtonBase().
							Label("right-files-collapse-all").
							Tooltip(locales.ProjectsCollapseAllFolders()).
							Style(
								style.Width(22),
								style.Height(22),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnCollapseAll != nil {
									props.OnCollapseAll()
								}
							}).
							Children(func() {
								components.Icon("collapseAll", 12, p.Faint)
							})
					})
				})

			if len(props.Tree) == 0 {
				myui.Text(locales.ProjectsNoFilesFoundIn()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(12),
				)
				return
			}

			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(6, 8, 12, 8), style.Gap(1), style.Width(style.Percent(100))).
					Children(func() {
						renderFileTreeNodes(p, props.Tree, props.ExpandedDirs, props.ActiveOpenFile, 0, props.OnToggleDir, props.OnOpenFile)
					})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderFileTreeNodes(
	p design.Palette,
	nodes []FileTreeNode,
	expandedDirs map[string]bool,
	activeFile string,
	depth int,
	onToggleDir func(id string),
	onOpenFile func(id string),
) {
	for _, n := range nodes {
		node := n
		isDir := node.IsDir || len(node.Children) > 0
		isExp := expandedDirs[node.ID]
		isActive := !isDir && activeFile != "" && node.ID == activeFile

		rowBg := style.Transparent
		if isActive {
			rowBg = p.Selected
		}

		textCol := p.Ink
		var dotCol style.Color
		hasDot := false
		switch node.GitStatus {
		case "M":
			textCol = p.WarnInk
			dotCol = p.WarnInk
			hasDot = true
		case "A":
			textCol = p.Leaf
			dotCol = p.Leaf
			hasDot = true
		}

		indent := float32(depth * 14)
		if !isDir {
			indent += 14
		}

		myui.ButtonBase().
			Label("tree-node-"+node.Slug).
			Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Height(26),
				style.NoShrink(true),
				style.Padding(0, 8, 0, 6+indent),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(5),
				style.Background(rowBg),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			OnClick(func() {
				if isDir {
					if onToggleDir != nil {
						onToggleDir(node.ID)
					}
				} else if onOpenFile != nil {
					onOpenFile(node.ID)
				}
			}).
			Children(func() {
				if isDir {
					chev := "expand"
					if isExp {
						chev = "choose"
					}
					components.Icon(chev, 10, p.Faint)
					components.FileIcon(node.Label, true, isExp, 13.5, p)
				} else {
					components.FileIcon(node.Label, false, false, 13, p)
				}
				myui.Text(node.Label).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(400),
					style.TextColor(textCol),
					style.SingleLine(true),
					style.Overflow(style.Clip),
				)
				if hasDot {
					components.StatusDot(6, dotCol)
				}
			})

		if isDir && isExp && len(node.Children) > 0 {
			renderFileTreeNodes(p, node.Children, expandedDirs, activeFile, depth+1, onToggleDir, onOpenFile)
		}
	}
}

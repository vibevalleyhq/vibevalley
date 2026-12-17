package workspace

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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
	ID           string
	Slug         string
	Label        string
	IsDir        bool
	GitStatus    string // Git status code for files.
	ChangedFiles int    // Unique changed descendants for folders.
	Children     []FileTreeNode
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
	TreeScroll     *myui.ScrollState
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

	design.TwoPane(p, design.TwoPaneProps{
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
							style.Height(36),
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
									style.Height(24),
									style.PaddingX(7),
									style.Gap(5),
									style.Align(style.Center),
									style.Radius(6),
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
									design.Icon("sidebar", 12.5, p.Muted)
									design.Text(locales.ProjectsTree(), design.RoleMuted, p, style.SingleLine(true))
								})

							myui.Box().Style(style.Width(1), style.Height(14), style.Background(p.Line), style.NoShrink(true))

							for _, f := range props.OpenFiles {
								of := f
								isAct := of.Path == currentOpen.Path
								bg := style.Transparent
								borderCol := style.Transparent
								fg := p.Muted
								if isAct {
									bg = p.Page
									borderCol = p.Line
									fg = p.Ink
								}
								myui.Row().
									Style(
										style.Height(24),
										style.Padding(0, 5, 0, 8),
										style.Gap(5),
										style.Align(style.Center),
										style.Radius(6),
										style.Background(bg),
										style.BorderWidth(1),
										style.BorderColor(borderCol),
										style.NoShrink(true),
									).
									Children(func() {
										myui.ButtonBase().
											Label("open-file-tab-"+of.Slug).
											Drag(design.PathDrag{Path: of.Path}).
											Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).
											OnClick(func() {
												if props.OnSelectOpenFile != nil {
													props.OnSelectOpenFile(of.Path)
												}
											}).
											Children(func() {
												design.FileIcon(of.Path, false, false, 12, p)
												design.Text(of.Title, design.RoleMuted, p, style.TextColor(fg), style.SingleLine(true))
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
												design.Icon("close", 9, p.Faint)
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
			if len(props.Tree) == 0 {
				design.Text(locales.ProjectsNoFilesFoundIn(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(12))
				return
			}

			// Keep the controls outside the scrolling rows, including when the first
			// visible file has a Git status indicator at the trailing edge.
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Height(36), style.NoShrink(true),
					style.Align(style.Center), style.PaddingX(10), style.Gap(6),
					style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
				Children(func() {
					if showResume && len(props.OpenFiles) > 0 {
						lastOpen := props.OpenFiles[len(props.OpenFiles)-1]
						myui.ButtonBase().
							Label("right-files-resume-open").
							Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Height(24), style.PaddingX(6),
								style.Align(style.Center), style.Gap(5), style.Radius(6), style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnSelectOpenFile != nil {
									props.OnSelectOpenFile(lastOpen.Path)
								}
							}).
							Children(func() {
								design.FileIcon(lastOpen.Path, false, false, 13, p)
								design.Ellipsis(lastOpen.Title, design.RoleCode, p, style.TextColor(p.Accent), style.Grow(1), style.MinWidth(0))
							})
					} else {
						design.FileIcon(props.RepoName, true, true, 16, p)
						design.Ellipsis(props.RepoName, design.RoleBody, p,
							style.FontSize(12.5),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
							style.Grow(1),
							style.MinWidth(0),
						)
					}
					design.CompactIconButton("collapseAll", locales.ProjectsCollapseAllFolders(), design.CompactToneDefault, p).
						Label("right-files-collapse-all").
						OnClick(func() {
							if props.OnCollapseAll != nil {
								props.OnCollapseAll()
							}
						})
				})

			treeScroll := design.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(8, 8, 14, 8), style.Gap(2), style.Width(style.Percent(100))).
					Children(func() {
						if len(props.Tree) == 0 {
							design.Text(locales.ProjectsEmptyTreeHint(), design.RoleMuted, p)
						}
						renderFileTreeNodes(p, props.Tree, props.ExpandedDirs, props.ActiveOpenFile, 0, props.OnToggleDir, props.OnOpenFile)
					})
			})
			if props.TreeScroll != nil {
				treeScroll.TrackScroll(props.TreeScroll)
			}
			treeScroll.Style(style.Grow(1), style.MinHeight(0))
		})
}

const (
	fileTreeBasePadLeft float32 = 8
	fileTreeIndentStep  float32 = 16
	fileTreeGuideOffset float32 = 7 // aligns vertical hairline under the center of the parent 14.5px folder icon
)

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
		isDot := strings.HasPrefix(node.Label, ".")

		rowBg := style.Transparent
		if isActive {
			rowBg = p.Selected
		}

		textCol := p.Ink
		if isDot && !isActive {
			textCol = p.Muted
		}
		fontWeight := design.FontWeightRegular
		if isDir || isActive {
			fontWeight = design.FontWeightMedium
		}

		badge, tip := node.GitStatus, ""
		badgeFg, badgeBg := textCol, p.Hover
		if isDir {
			badge = ""
			if node.ChangedFiles > 0 {
				badge = strconv.Itoa(node.ChangedFiles)
				tip = locales.ProjectsGitChangedFiles(node.ChangedFiles)
				textCol = p.WarnInk
				badgeFg = p.WarnInk
				badgeBg = p.WarnSoft
			}
		} else {
			switch badge {
			case "A":
				tip, textCol, badgeFg, badgeBg = locales.ProjectsGitFileAdded(), p.Leaf, p.Leaf, p.OkSoft
			case "M":
				tip, textCol, badgeFg, badgeBg = locales.ProjectsGitFileModified(), p.WarnInk, p.WarnInk, p.WarnSoft
			case "D":
				tip, textCol, badgeFg, badgeBg = locales.ProjectsGitFileDeleted(), p.Berry, p.Berry, p.BadSoft
			case "R":
				tip, textCol, badgeFg, badgeBg = locales.ProjectsGitFileRenamed(), p.WarnInk, p.WarnInk, p.WarnSoft
			}
		}
		indent := float32(depth) * fileTreeIndentStep
		rowDepth := depth
		rowActive := isActive

		hg := design.NewHoverGroup()
		row := myui.ButtonBase().
			Label("tree-node-"+node.Slug).
			Drag(design.PathDrag{Path: node.ID, IsDir: isDir}).
			Style(
				style.Position(style.Relative),
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Height(28),
				style.NoShrink(true),
				style.Padding(0, 8, 0, fileTreeBasePadLeft+indent),
				style.Gap(7),
				style.Align(style.Center),
				style.Radius(7),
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
			})

		hg.Attach(row).Children(func() {
			if rowDepth > 0 || rowActive {
				myui.Box().
					Style(
						style.Position(style.Absolute),
						style.Left(0),
						style.Top(0),
						style.Right(0),
						style.Bottom(0),
					).
					Draw(func(pt *myui.Painter, r myui.Rect) {
						if rowDepth > 0 {
							guideCol := p.Line.Alpha(0.75)
							deepGuideCol := p.LineStrong.Alpha(0.55)
							for lvl := range rowDepth {
								gx := r.X + fileTreeBasePadLeft + fileTreeGuideOffset + float32(lvl)*fileTreeIndentStep
								col := guideCol
								if lvl == rowDepth-1 {
									col = deepGuideCol
								}
								pt.Fill(myui.Rect{X: gx, Y: r.Y - 1, W: 1, H: r.H + 2}, col, 0)
							}
						}
						if rowActive {
							barH := min(float32(14), max(float32(8), r.H-12))
							pt.Fill(myui.Rect{
								X: r.X + 2,
								Y: r.Y + (r.H-barH)*0.5,
								W: 2.5,
								H: barH,
							}, p.Accent, 1.25)
						}
					})
			}

			if isDir {
				design.FileIconWithHover(node.Label, true, isExp, 15, hg, p)
			} else {
				design.FileIconWithHover(node.Label, false, false, 14, hg, p)
			}
			design.Text(node.Label, design.RoleBody, p,
				style.FontSize(12.5),
				style.FontWeight(fontWeight),
				style.TextColor(textCol),
				style.Grow(1),
				style.MinWidth(0),
				style.SingleLine(true),
				style.Overflow(style.Clip),
			)
			if badge != "" {
				myui.Box().
					Tooltip(tip).
					Style(
						style.MinWidth(18),
						style.Height(16),
						style.PaddingX(5),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(8),
						style.Background(badgeBg),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Text(badge).
							Label("tree-change-"+node.Slug).
							Style(design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightMedium), style.NoShrink(true), style.TextColor(badgeFg))
					})
			}
		})

		if isDir && isExp && len(node.Children) > 0 {
			renderFileTreeNodes(p, node.Children, expandedDirs, activeFile, depth+1, onToggleDir, onOpenFile)
		}
	}
}

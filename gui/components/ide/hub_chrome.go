package ide

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// Hub tab identifiers shared between RightHubTabBar and GitSubBar.
const (
	HubTabFiles      = "files"
	HubTabChanges    = "changes"
	HubTabBranches   = "branches"
	HubTabCommits    = "commits"
	HubTabTerminal   = "terminal"
	HubTabTrajectory = "trajectory"
)

// RightHubTabBarProps configures the top-level IDE companion tab bar.
type RightHubTabBarProps struct {
	ActiveTab    string
	ChangedCount int
	Drawer       bool

	OnSelectTab func(tabID string)
	OnCollapse  func()
}

// RightHubTabBar renders the top-level Files / Changes / Terminal tab bar and optional collapse button.
func RightHubTabBar(p design.Palette, props RightHubTabBarProps) {
	tabIDs := []string{
		HubTabFiles, HubTabChanges, HubTabTerminal,
	}
	items := []design.TabItem{
		{ID: HubTabFiles, TestLabel: "right-tab-files", Label: locales.CommonFiles()},
		{ID: HubTabChanges, TestLabel: "right-tab-changes", Label: locales.ProjectsChanges(), Count: props.ChangedCount},
		{ID: HubTabTerminal, TestLabel: "right-tab-terminal", Label: locales.CommonTerminal()},
	}
	displayTab := props.ActiveTab
	if displayTab == HubTabBranches || displayTab == HubTabCommits {
		displayTab = HubTabChanges
	}
	activeIdx := 0
	for i, id := range tabIDs {
		if id == displayTab {
			activeIdx = i
			break
		}
	}
	tabSig := myui.NewSignal(activeIdx)
	first := true
	myui.Watch(tabSig.Get, func(idx, _ int) {
		if first {
			first = false
			return
		}
		if idx < 0 || idx >= len(tabIDs) {
			return
		}
		if props.OnSelectTab != nil {
			props.OnSelectTab(tabIDs[idx])
		}
	})

	myui.Row().
		Label("projects-companion-tabbar").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(8),
			style.Gap(2),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Tabs(tabSig, items, design.TabVariantPill, p)
			if props.Drawer {
				return // The drawer title bar owns dismissal at compact widths.
			}

			myui.Box().Style(style.Grow(1))

			myui.ButtonBase().
				Label("collapse-right-pane").
				Tooltip(locales.ProjectsCollapseRightPanel()).
				Style(
					style.Width(24),
					style.Height(24),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					if props.OnCollapse != nil {
						props.OnCollapse()
					}
				}).
				Children(func() {
					design.Icon("close", 12, p.Faint)
				})
		})
}

// GitSubBarProps configures the Git sub-navigation bar (Changes / Branches / Commits).
type GitSubBarProps struct {
	ActiveTab   string
	OnSelectTab func(tabID string)
}

// GitSubBar renders the segmented Changes / Branches / Commits sub-bar inside the Git companion view.
func GitSubBar(p design.Palette, props GitSubBarProps) {
	myui.Row().
		Label("projects-git-subbar").
		Style(
			style.Height(34),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(10),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			opts := []design.SegmentedOption{
				{ID: HubTabChanges, TestLabel: "right-tab-git-changes", Label: locales.ProjectsChanges()},
				{ID: HubTabBranches, TestLabel: "right-tab-branches", Label: locales.ProjectsBranches()},
				{ID: HubTabCommits, TestLabel: "right-tab-commits", Label: locales.ProjectsCommits()},
			}
			sel := myui.NewSignal(max(0, slices.IndexFunc(opts, func(o design.SegmentedOption) bool { return o.ID == props.ActiveTab })))
			design.Segmented(sel, opts, false, p).OnChange(func() {
				if props.OnSelectTab != nil {
					props.OnSelectTab(opts[sel.Peek()].ID)
				}
			})
		})
}

// OpenFileTabStripProps configures the open file tabs header bar inside the companion file viewer.
type OpenFileTabStripProps struct {
	OpenFiles    []OpenFileTab
	ActivePath   string
	TreeVisible  *myui.Signal[bool]
	OnBackToTree func()
	OnSelectTab  func(path string)
	OnCloseTab   func(path string)
}

// OpenFileTabStrip renders the tree toggle button and draggable open-file tabs bar.
func OpenFileTabStrip(p design.Palette, props OpenFileTabStripProps) {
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
					design.Icon("sidebar", 12, p.Muted)
					design.Text(locales.ProjectsTree(), design.RoleMuted, p, style.SingleLine(true))
				})

			myui.Box().Style(style.Width(1), style.Height(12), style.Background(p.Line), style.NoShrink(true))

			for _, f := range props.OpenFiles {
				of := f
				isAct := of.Path == props.ActivePath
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
							Label("open-file-tab-"+of.Slug).
							Drag(design.PathDrag{Path: of.Path}).
							Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.OnSelectTab != nil {
									props.OnSelectTab(of.Path)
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
								if props.OnCloseTab != nil {
									props.OnCloseTab(of.Path)
								}
							}).
							Children(func() {
								design.Icon("close", 9, p.Faint)
							})
					})
			}
		})
}

// NonGitEmptyStateProps configures the empty state shown when a directory is not yet a Git repository.
type NonGitEmptyStateProps struct {
	Label     string
	Zh        bool
	GitError  string
	OnInitGit func()
}

// NonGitEmptyState renders the "Not a Git repository yet" call-to-action pane.
func NonGitEmptyState(p design.Palette, props NonGitEmptyStateProps) {
	title := "Not a Git repository yet"
	desc := "Initialize Git here to inspect diffs, manage branches, view commit history, and ask AI to review changes."
	btnText := "Initialize Git Repository (git init)"
	if props.Zh {
		title = "当前文件夹尚未初始化 Git 仓库"
		desc = "初始化后即可在此查看变更 Diff、分支、提交历史，并一键让 AI 审查改动。"
		btnText = "初始化 Git 仓库 (git init)"
	}
	if props.GitError != "" {
		desc = props.GitError
	}
	myui.Column().Label(props.Label).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24), style.Gap(10)).Children(func() {
		myui.Box().Style(style.Width(42), style.Height(42), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			design.Icon("branch", 20, p.Accent)
		})
		design.Text(title, design.RoleHeading, p)
		design.Text(desc, design.RoleMuted, p, style.MaxWidth(280))
		design.ActionButtonWithIcon("add", btnText, design.ButtonPrimary, p).
			Label("projects-git-init").
			Style(style.Height(28)).
			OnClick(func() {
				if props.OnInitGit != nil {
					props.OnInitGit()
				}
			})
	})
}

// EditedFileItem is a pure presentation item for a session's edited files list.
type EditedFileItem struct {
	Path    string
	Added   int
	Removed int
}

// EditedFilesListProps configures the companion edited-files list in the trajectory/history view.
type EditedFilesListProps struct {
	Files      []EditedFileItem
	OnOpenFile func(path string)
}

// EditedFilesList renders a compact list of files edited in the current session.
func EditedFilesList(p design.Palette, props EditedFilesListProps) {
	if len(props.Files) == 0 {
		return
	}
	myui.Column().Style(style.Gap(4)).Children(func() {
		myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(props.Files)).Style(
			design.FontSans(),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Faint),
		)
		for _, fp := range props.Files {
			item := fp
			myui.ButtonBase().
				Label("traj-file-"+sanitizeSlug(filepath.Base(item.Path))).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(26),
					style.PaddingX(8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(6),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					if props.OnOpenFile != nil {
						props.OnOpenFile(item.Path)
					}
				}).
				Children(func() {
					design.Icon("file", 12, p.Accent)
					design.Text(item.Path, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if item.Added > 0 || item.Removed > 0 {
						myui.Textf("+%d -%d", item.Added, item.Removed).Style(
							design.FontMono(),
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					}
				})
		}
	})
}

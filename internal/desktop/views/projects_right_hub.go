package views

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/workspace"
	"vibevalley.dev/vibevalley/kit/shiki"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func renderRightFilesTab(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	tree := repo.Tree
	changes := append([]projectGitChange(nil), repo.Changes...)
	expandedDirs := make(map[string]bool, len(st.ExpandedTreeDirs))
	maps.Copy(expandedDirs, st.ExpandedTreeDirs)
	openFiles := append([]rightOpenFile(nil), st.OpenFiles...)
	activeFile := st.ActiveOpenFile
	st.mu.Unlock()

	var currentOpen *rightOpenFile
	if activeFile != "" {
		for i := range openFiles {
			if openFiles[i].Path == activeFile {
				currentOpen = &openFiles[i]
				break
			}
		}
	}

	// Open-file Code Viewer mode inside Right Column (with ← 文件树 + open-file sub-tabs)
	if currentOpen != nil {
		myui.Column().
			Label("projects-right-file-viewer").
			Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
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
								st.mu.Lock()
								st.ActiveOpenFile = ""
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								components.Icon("folder", 12, p.Muted)
								myui.Text(locales.ProjectsTree()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Muted),
									style.NoWrap(true),
								)
							})

						myui.Box().Style(style.Width(1), style.Height(12), style.Background(p.Line), style.NoShrink(true))

						for _, f := range openFiles {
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
										Label("open-file-tab-" + sanitizeProjectSlug(of.Title)).
										Style(style.Cursor(style.CursorPointer)).
										OnClick(func() {
											st.mu.Lock()
											st.ActiveOpenFile = of.Path
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											myui.Text(of.Title).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11.5),
												style.FontWeight(500),
												style.TextColor(fg),
												style.NoWrap(true),
											)
										})
									myui.ButtonBase().
										Label("close-open-file-"+sanitizeProjectSlug(of.Title)).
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
											st.closeOpenRightFile(s, of.Path)
										}).
										Children(func() {
											components.Icon("close", 9, p.Faint)
										})
								})
						}
					})

				renderProjectSourcePane(p, s, currentOpen.Path, currentOpen.Content, currentOpen.Lang, currentOpen.ErrMsg)
			})
		return
	}

	// Default File Tree view matching uploaded_media_1796701917455.jpg right column 1:1
	gitStatus := computeGitTreeStatus(changes)

	myui.Column().
		Label("projects-companion-files").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// 32px sub-header: <repo.Name> on left | collapseAll (⤡) on right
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
					myui.Text(repo.Name).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						if len(openFiles) > 0 {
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
									st.mu.Lock()
									st.ActiveOpenFile = openFiles[len(openFiles)-1].Path
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									myui.Text(openFiles[len(openFiles)-1].Title).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Accent),
										style.NoWrap(true),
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
								st.mu.Lock()
								clear(st.ExpandedTreeDirs)
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								components.Icon("collapseAll", 12, p.Faint)
							})
					})
				})

			if len(tree) == 0 {
				myui.Text(locales.ProjectsNoFilesFoundIn()).Style(
					style.Font(components.DefaultTypography.Sans),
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
						renderGitFileTreeNodes(p, s, st, repo, tree, gitStatus, expandedDirs, 0)
					})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderGitFileTreeNodes(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	nodes []widgets.TreeItemNode,
	gitStatus map[string]string,
	expandedDirs map[string]bool,
	depth int,
) {
	for _, n := range nodes {
		node := n
		isDir := node.Icon == "folder" || len(node.Children) > 0
		isExp := expandedDirs[node.ID]
		gst := gitStatus[filepath.ToSlash(node.ID)]

		textCol := p.Ink
		iconCol := p.Muted
		var dotCol style.Color
		hasDot := false
		switch gst {
		case "M":
			textCol = p.WarnInk
			iconCol = p.WarnInk
			dotCol = p.WarnInk
			hasDot = true
		case "A":
			textCol = p.Leaf
			iconCol = p.Leaf
			dotCol = p.Leaf
			hasDot = true
		}

		indent := float32(depth * 14)
		if !isDir {
			indent += 14
		}

		myui.ButtonBase().
			Label("tree-node-"+sanitizeProjectSlug(node.ID)).
			Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Height(26),
				style.NoShrink(true),
				style.Padding(0, 8, 0, 6+indent),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(5),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			OnClick(func() {
				if isDir {
					st.toggleTreeDir(s, repo, node.ID)
				} else {
					st.openFileInPrimarySource(s, repo, node.ID)
				}
			}).
			Children(func() {
				if isDir {
					chev := "expand"
					if isExp {
						chev = "choose"
					}
					components.Icon(chev, 10, p.Faint)
					components.Icon("folder", 13.5, iconCol)
				} else {
					components.Icon("file", 13, iconCol)
				}
				myui.Text(node.Label).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(400),
					style.TextColor(textCol),
					style.NoWrap(true),
					style.Overflow(style.Clip),
				)
				if hasDot {
					components.StatusDot(6, dotCol)
				}
			})

		if isDir && isExp && len(node.Children) > 0 {
			renderGitFileTreeNodes(p, s, st, repo, node.Children, gitStatus, expandedDirs, depth+1)
		}
	}
}

func renderRightBranchesTab(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	branchNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	branches := append([]projectGitBranch(nil), repo.Branches...)
	worktrees := append([]projectWorktreeItem(nil), repo.Worktrees...)
	isGit := repo.IsGit
	st.mu.Unlock()

	if !isGit {
		myui.Column().
			Label("projects-right-branches").
			Style(style.Grow(1), style.Padding(16)).
			Children(func() {
				myui.Text(locales.ProjectsNotAGitRepository()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
		return
	}

	var localBranches, remoteBranches []projectGitBranch
	for _, b := range branches {
		if b.Remote {
			remoteBranches = append(remoteBranches, b)
		} else {
			localBranches = append(localBranches, b)
		}
	}

	myui.Column().
		Label("projects-right-branches").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// Create new branch strip
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(10, 10, 10, 10),
					style.Gap(6),
					style.Align(style.Center),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.TextField(st.NewBranchInput, locales.ProjectsNewBranchName(), p).Style(style.Grow(1))
					components.ActionButtonWithIcon("add", locales.ProjectsCreate(), components.ButtonSecondary, p).
						Label("right-branch-create").
						Style(style.Height(26), style.NoShrink(true)).
						OnClick(func() {
							name := strings.TrimSpace(st.NewBranchInput.Get())
							if name == "" {
								return
							}
							if err := gitCreateBranch(wt, name); err != nil {
								st.mu.Lock()
								st.BranchNotice = err.Error()
								st.mu.Unlock()
							} else {
								st.NewBranchInput.Set("")
								st.mu.Lock()
								st.BranchNotice = locales.ProjectsCreatedCheckedOut() + name
								st.mu.Unlock()
								st.refreshRepoDiskState(repo)
							}
							st.bump(s)
						})
				})

			if branchNotice != "" {
				myui.Text(branchNotice).Style(
					style.Padding(6, 12, 2, 12),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.OkInk),
				)
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(10, 10, 14, 10), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
					// Local Branches
					myui.Column().Style(style.Gap(3)).Children(func() {
						myui.Textf("%s (%d)", locales.ProjectsLocalBranches(), len(localBranches)).Style(
							style.Padding(0, 4, 2, 4),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
						)
						for _, br := range localBranches {
							b := br
							bg := style.Transparent
							fg := p.Ink
							if b.Current {
								bg = p.Selected
							}
							myui.ButtonBase().
								Label("branch-row-"+sanitizeProjectSlug(b.Name)).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Height(28),
									style.PaddingX(8),
									style.Gap(6),
									style.Align(style.Center),
									style.Radius(6),
									style.Background(bg),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if b.Current {
										return
									}
									if err := gitCheckoutBranch(wt, b.Name); err != nil {
										st.mu.Lock()
										st.BranchNotice = err.Error()
										st.mu.Unlock()
									} else {
										st.mu.Lock()
										st.BranchNotice = locales.ProjectsSwitchedTo() + b.Name
										st.mu.Unlock()
										st.refreshRepoDiskState(repo)
									}
									st.bump(s)
								}).
								Children(func() {
									if b.Current {
										components.Icon("check", 12, p.Accent)
									} else {
										components.Icon("branch", 12, p.Faint)
									}
									myui.Text(b.Name).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(fg),
										style.NoWrap(true),
									)
									if b.Upstream != "" {
										myui.Text(b.Upstream).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
								})
						}
					})

					// Worktrees section
					if len(worktrees) > 0 {
						myui.Column().Style(style.Gap(3)).Children(func() {
							myui.Textf("%s (%d)", locales.ProjectsWorktrees(), len(worktrees)).Style(
								style.Padding(0, 4, 2, 4),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							for _, item := range worktrees {
								wItem := item
								isAct := filepath.Clean(wt) == filepath.Clean(wItem.Path)
								bg := p.Elevated
								border := p.Line
								if isAct {
									bg = p.Selected
									border = p.Accent
								}
								myui.ButtonBase().
									Label("right-worktree-"+sanitizeProjectSlug(wItem.Branch)).
									Style(
										style.Direction(style.Vertical),
										style.Align(style.Start),
										style.Width(style.Percent(100)),
										style.Padding(7, 8, 7, 8),
										style.Gap(3),
										style.Radius(7),
										style.Background(bg),
										style.BorderWidth(1),
										style.BorderColor(border),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										repo.ActiveWorktree = wItem.Path
										repo.Branch = wItem.Branch
										st.mu.Unlock()
										st.refreshRepoDiskState(repo)
										st.bump(s)
									}).
									Children(func() {
										myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
											components.Icon("branch", 11.5, p.Accent)
											myui.Text(wItem.Branch).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11.5),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											if wItem.Main {
												components.PillBadge(locales.ProjectsMain(), p)
											}
										})
										myui.Text(compactMiddlePath(wItem.Path, 38)).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									})
							}
						})
					}

					// Remote Branches
					if len(remoteBranches) > 0 {
						myui.Column().Style(style.Gap(2)).Children(func() {
							myui.Textf("%s (%d)", locales.ProjectsRemoteBranches(), len(remoteBranches)).Style(
								style.Padding(0, 4, 2, 4),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							for _, br := range remoteBranches {
								b := br
								myui.Row().Style(style.Height(24), style.PaddingX(8), style.Gap(6), style.Align(style.Center)).Children(func() {
									components.Icon("branch", 11, p.Faint)
									myui.Text(b.Name).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11.5),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
								})
							}
						})
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderRightCommitsTab(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	commits := append([]projectGitCommit(nil), repo.CommitsList...)
	selHash := st.SelectedCommitHash
	selDiff := st.SelectedCommitDiff
	isGit := repo.IsGit
	st.mu.Unlock()

	if !isGit {
		myui.Column().
			Label("projects-right-commits").
			Style(style.Grow(1), style.Padding(16)).
			Children(func() {
				myui.Text(locales.ProjectsNotAGitRepository()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
		return
	}

	myui.Column().
		Label("projects-right-commits").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// If a commit is selected, show its real git show diff with a back button
			if selHash != "" {
				var selCommit *projectGitCommit
				for i := range commits {
					if commits[i].Hash == selHash {
						selCommit = &commits[i]
						break
					}
				}
				myui.Row().
					Style(
						style.Height(32),
						style.Width(style.Percent(100)),
						style.NoShrink(true),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.ButtonBase().
							Label("right-commits-back").
							Style(
								style.Direction(style.Horizontal),
								style.Height(22),
								style.PaddingX(6),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.mu.Lock()
								st.SelectedCommitHash = ""
								st.SelectedCommitDiff = ""
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
									components.Icon("back", 12, p.Muted)
									myui.Text(locales.ProjectsCommits2()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
								})
							})
						if selCommit != nil {
							myui.Text(selCommit.ShortHash).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Accent),
								style.NoWrap(true),
							)
							myui.Text(projectsTruncateRunes(selCommit.Subject, 28)).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						}
					})

				components.ScrollContainer(p, func() {
					myui.Box().Style(style.Padding(10), style.Width(style.Percent(100))).Children(func() {
						widgets.CodeBlock(p, widgets.CodeBlockOptions{
							Language:        "diff",
							Code:            selDiff,
							Highlight:       widgets.ShikiHighlight,
							ShowLineNumbers: false,
							OnCopy: func(code string) {
								platform.ClipboardWrite(code)
							},
						})
					})
				}).Style(style.Grow(1), style.MinHeight(0))
				return
			}

			// Commit history list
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
					myui.Textf("%s · %d", repo.Branch, len(commits)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
					components.IconButton("refresh", locales.ProjectsRefreshCommits(), false, p).
						Label("right-commits-refresh").
						OnClick(func() {
							st.refreshRepoDiskState(repo)
							st.bump(s)
						})
				})

			if len(commits) == 0 {
				myui.Text(locales.ProjectsNoGitCommitsFound()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(14),
				)
				return
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8, 10, 12, 10), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					for _, cm := range commits {
						c := cm
						myui.ButtonBase().
							Label("commit-row-"+c.ShortHash).
							Style(
								style.Direction(style.Vertical),
								style.Align(style.Start),
								style.Width(style.Percent(100)),
								style.Padding(8, 10, 8, 10),
								style.Gap(4),
								style.Radius(7),
								style.Background(p.Elevated),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								diffText := loadRealGitCommitDiff(wt, c.Hash)
								st.mu.Lock()
								st.SelectedCommitHash = c.Hash
								st.SelectedCommitDiff = diffText
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Text(projectsTruncateRunes(c.Subject, 52)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.NoWrap(true),
									style.Overflow(style.Clip),
								)
								myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
									myui.Text(c.ShortHash).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.FontWeight(500),
										style.TextColor(p.Accent),
										style.NoWrap(true),
									)
									myui.Text(c.Author).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
									myui.Text(c.RelTime).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.NoWrap(true),
									)
								})
							})
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderRightTerminalTab(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-right-terminal").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// 32px multi-instance terminal sub-tab strip: [zsh 1 ×] [zsh 2 ×] [+]
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				st.mu.Lock()
				repo := st.activeRepoLocked()
				if repo == nil {
					st.mu.Unlock()
					return
				}
				wt := repo.ActiveWorktree
				if wt == "" {
					wt = repo.Path
				}
				if len(st.RightTerminals) == 0 {
					seq := st.NextTabSeq
					st.NextTabSeq++
					tid := fmt.Sprintf("term-%d", seq)
					st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
						TermID: tid,
						Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
					})
					st.ActiveRightTermID = tid
					st.ensurePTYLocked(s, tid, wt, p.Terminal)
				}
				terms := append([]rightTerminalTab(nil), st.RightTerminals...)
				activeID := st.ActiveRightTermID
				if activeID == "" && len(terms) > 0 {
					activeID = terms[0].TermID
					st.ActiveRightTermID = activeID
				}
				st.mu.Unlock()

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
						for _, rt := range terms {
							cur := rt
							isAct := cur.TermID == activeID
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
										Label("right-term-tab-"+cur.TermID).
										Style(
											style.Direction(style.Horizontal),
											style.Gap(4),
											style.Align(style.Center),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											st.mu.Lock()
											st.ActiveRightTermID = cur.TermID
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											components.Icon("terminal", 11.5, fg)
											myui.Text(cur.Title).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.FontWeight(500),
												style.TextColor(fg),
												style.NoWrap(true),
											)
										})
									myui.ButtonBase().
										Label("close-right-term-"+cur.TermID).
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
											st.closeRightTerminal(s, cur.TermID)
										}).
										Children(func() {
											components.Icon("close", 9, p.Faint)
										})
								})
						}

						myui.ButtonBase().
							Label("right-term-new").
							Tooltip(locales.ProjectsNewTerminal()).
							Style(
								style.Width(22),
								style.Height(22),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.openNewRightTerminal(p, s, repo)
							}).
							Children(func() {
								components.Icon("add", 12, p.Muted)
							})
					})
			})

			renderProjectTerminalPane(p, s, st)
		})
}

func renderCompanionGitDiff(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	diffMode widgets.DiffMode,
	selectedDiffPath string,
	selectedDiffStaged bool,
	diffOldText string,
	diffNewText string,
	commitNotice string,
	prNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	changes := make([]projectGitChange, len(repo.Changes))
	copy(changes, repo.Changes)
	isGit := repo.IsGit
	gitErr := repo.GitError
	st.mu.Unlock()

	if !isGit {
		msg := locales.ProjectsNotAGitRepository()
		if gitErr != "" {
			msg = gitErr
		}
		myui.Column().
			Label("projects-companion-diff").
			Style(style.Grow(1), style.Padding(20), style.Gap(8)).
			Children(func() {
				myui.Text(msg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Muted))
			})
		return
	}

	stagedCount := 0
	var activeChange *projectGitChange
	for i := range changes {
		if changes[i].Staged {
			stagedCount++
		}
		if changes[i].Path == selectedDiffPath && changes[i].Staged == selectedDiffStaged {
			activeChange = &changes[i]
		}
	}
	if activeChange == nil && len(changes) > 0 {
		activeChange = &changes[0]
	}

	myui.Column().
		Label("projects-companion-diff").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// Real Git Commit & PR strip
			myui.Column().
				Style(
					style.NoShrink(true),
					style.Padding(10, 12, 10, 12),
					style.Gap(8),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.TextField(st.CommitMsg, locales.ProjectsCommitMessage(), p)
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.ActionButtonWithIcon("check", fmt.Sprintf("%s (%d)", locales.ProjectsCommit(), stagedCount), components.ButtonPrimary, p).
							Label("projects-git-commit").
							Style(style.Height(26)).
							OnClick(func() {
								msg := strings.TrimSpace(st.CommitMsg.Get())
								if msg == "" {
									st.mu.Lock()
									st.CommitNotice = locales.ProjectsEnterACommitMessage()
									st.mu.Unlock()
									st.bump(s)
									return
								}
								if stagedCount == 0 {
									st.mu.Lock()
									st.CommitNotice = locales.ProjectsStageAtLeastOne()
									st.mu.Unlock()
									st.bump(s)
									return
								}
								if _, err := gitCommitStaged(wt, msg); err != nil {
									st.mu.Lock()
									st.CommitNotice = err.Error()
									st.mu.Unlock()
								} else {
									st.mu.Lock()
									st.CommitNotice = fmt.Sprintf("%s: %s", locales.ProjectsCommitted(), msg)
									st.mu.Unlock()
									st.CommitMsg.Set("")
									st.refreshRepoDiskState(repo)
								}
								st.bump(s)
							})

						components.ActionButton(locales.ProjectsStageAll(), components.ButtonSecondary, p).
							Label("projects-git-stage-all").
							Style(style.Height(26)).
							OnClick(func() {
								if err := gitStageAll(wt); err != nil {
									st.mu.Lock()
									st.CommitNotice = err.Error()
									st.mu.Unlock()
								} else {
									st.mu.Lock()
									st.CommitNotice = locales.ProjectsStagedAllChangesGit()
									st.mu.Unlock()
									st.refreshRepoDiskState(repo)
								}
								st.bump(s)
							})

						components.ActionButtonWithIcon("branch", locales.ProjectsCreatePr(), components.ButtonSecondary, p).
							Label("projects-git-pr").
							Style(style.Height(26)).
							OnClick(func() {
								notice := fmt.Sprintf("PR %s -> main", repo.Branch)
								if s.Bridge != nil {
									ctx, cancel := rpcTimeoutCtx()
									defer cancel()
									dry := true
									if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoPrSubmit.Op(), protocol.SubmitBranch{
										Cwd:    wt,
										Branch: repo.Branch,
										Base:   "main",
										Title:  "feat(" + repo.Name + "): workspace updates",
										DryRun: &dry,
									}); err != nil {
										notice = err.Error()
									}
								}
								st.mu.Lock()
								st.PRNotice = notice
								st.mu.Unlock()
								st.bump(s)
							})

						components.IconButton("refresh", locales.ProjectsRefreshGit(), false, p).
							Label("projects-git-refresh").
							OnClick(func() {
								st.refreshRepoDiskState(repo)
								st.bump(s)
							})
					})
					if commitNotice != "" {
						myui.Text(commitNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.OkInk))
					}
					if prNotice != "" {
						myui.Text(prNotice).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Water))
					}
				})

			// Real changed files list (grouped by 已暂存 / 未暂存) + real DiffView
			var stagedList, unstagedList []projectGitChange
			for _, ch := range changes {
				if ch.Staged {
					stagedList = append(stagedList, ch)
				} else {
					unstagedList = append(unstagedList, ch)
				}
			}

			renderChangeSection := func(sectionTitle string, list []projectGitChange) {
				if len(list) == 0 {
					return
				}
				myui.Column().Style(style.Gap(4)).Children(func() {
					myui.Textf("%s (%d)", sectionTitle, len(list)).Style(
						style.Padding(0, 2, 2, 2),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					for _, ch := range list {
						cur := ch
						isSel := activeChange != nil && activeChange.Path == cur.Path && activeChange.Staged == cur.Staged
						bg := p.Elevated
						border := p.Line
						if isSel {
							bg = p.Selected
							border = p.Accent
						}
						statusCol := p.WarnInk
						if cur.Status == "A" {
							statusCol = p.Leaf
						} else if cur.Status == "D" {
							statusCol = p.Berry
						}
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(5, 8, 5, 8),
								style.Gap(6),
								style.Align(style.Center),
								style.Radius(6),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
							).
							Children(func() {
								myui.ButtonBase().
									Label("diff-file-"+filepath.Base(cur.Path)).
									Style(
										style.Direction(style.Horizontal),
										style.Grow(1),
										style.MinWidth(0),
										style.Gap(6),
										style.Align(style.Center),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										st.SelectedDiffPath = cur.Path
										st.SelectedDiffStaged = cur.Staged
										repoID := repo.ID
										st.mu.Unlock()
										pending := &pendingDiffLoad{repoID: repoID, wt: wt, change: cur}
										if platform.IsAppRunning() {
											st.bump(s)
											st.runBackgroundTask("git-diff-"+cur.Path, func(context.Context) {
												st.applyPendingDiffLoad(pending)
												st.wakeFromBackground(s)
											})
											return
										}
										st.applyPendingDiffLoad(pending)
										st.bump(s)
									}).
									Children(func() {
										myui.Text(cur.Status).Style(
											style.Width(12),
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(statusCol),
										)
										myui.Text(cur.Path).Style(
											style.Grow(1),
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11.5),
											style.TextColor(p.Ink),
											style.NoWrap(true),
										)
										myui.Textf("+%d -%d", cur.Added, cur.Removed).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									})

								stageLbl := locales.ProjectsStage()
								stageIcon := "add"
								if cur.Staged {
									stageLbl = locales.ProjectsUnstage()
									stageIcon = "minus"
								}
								components.CompactIconButton(stageIcon, stageLbl, components.CompactToneDefault, p).
									Label("toggle-stage-" + filepath.Base(cur.Path)).
									OnClick(func() {
										runStage := func() {
											var err error
											if cur.Staged {
												err = gitUnstageFile(wt, cur.Path)
											} else {
												err = gitStageFile(wt, cur.Path)
											}
											if err != nil {
												st.mu.Lock()
												st.CommitNotice = err.Error()
												st.mu.Unlock()
											}
											st.refreshRepoDiskState(repo)
										}
										if platform.IsAppRunning() {
											st.runBackgroundTask("git-stage-"+cur.Path, func(context.Context) {
												runStage()
												st.wakeFromBackground(s)
											})
											return
										}
										runStage()
										st.bump(s)
									})
							})
					}
				})
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(10, 12, 12, 12), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					renderChangeSection(locales.ProjectsStaged(), stagedList)
					renderChangeSection(locales.ProjectsUnstaged(), unstagedList)

					if activeChange != nil {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text(activeChange.Path).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							modeID := "unified"
							if diffMode == widgets.DiffSplit {
								modeID = "split"
							}
							segmentedTabs([]labeledSegment{
								{ID: "unified", Display: locales.ProjectsUnified(), TestLabel: "Unified Diff"},
								{ID: "split", Display: locales.ProjectsSplit(), TestLabel: "Split Diff"},
							}, modeID, false, func(next string) {
								st.mu.Lock()
								if next == "split" {
									st.DiffMode = widgets.DiffSplit
								} else {
									st.DiffMode = widgets.DiffUnified
								}
								st.mu.Unlock()
								st.bump(s)
							}, p)
						})

						lines := widgets.ComputeLineDiff(diffOldText, diffNewText)
						if diffMode == widgets.DiffSplit {
							renderSideBySideDiff(p, activeChange.Path, lines)
						} else {
							widgets.DiffView(p, widgets.DiffViewOptions{
								Title: activeChange.Path,
								Mode:  widgets.DiffUnified,
								Lines: lines,
							})
						}
					} else {
						myui.Text(locales.ProjectsWorkingTreeCleanNo()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
							style.Padding(12),
						)
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderSideBySideDiff(p components.Palette, title string, lines []widgets.DiffLine) {
	myui.Column().
		Label("projects-split-diff").
		Style(
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(components.DefaultRadii.MD),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().Style(style.Height(26), style.PaddingX(10), style.Align(style.Center), style.Background(p.Side)).Children(func() {
				myui.Text(title+" · Split").Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})
			components.Divider(p)
			for _, line := range lines {
				l := line
				leftBg, rightBg := style.Transparent, style.Transparent
				leftText, rightText := "", ""
				switch l.Kind {
				case widgets.DiffRemoved:
					leftBg = p.RemovedBg
					leftText = "- " + l.Text
				case widgets.DiffAdded:
					rightBg = p.AddedBg
					rightText = "+ " + l.Text
				default:
					leftText = "  " + l.Text
					rightText = "  " + l.Text
				}
				myui.Row().Style(style.Width(style.Percent(100))).Children(func() {
					myui.Box().Style(
						style.Width(style.Percent(50)),
						style.Padding(2, 6, 2, 6),
						style.Background(leftBg),
						style.BorderWidth(0, 1, 0, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Text(leftText).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Ink),
						)
					})
					myui.Box().Style(
						style.Width(style.Percent(50)),
						style.Padding(2, 6, 2, 6),
						style.Background(rightBg),
					).Children(func() {
						myui.Text(rightText).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Ink),
						)
					})
				})
			}
		})
}

func renderCompanionTrajectoryMinimap(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), st.SessionEvents[sid]...)
	st.mu.Unlock()

	editedFiles := ExtractHudEditedFiles(events)

	components.ScrollContainer(p, func() {
		myui.Column().
			Label("projects-companion-history").
			Style(style.Padding(12), style.Gap(10), style.Width(style.Percent(100))).
			Children(func() {
				if len(editedFiles) > 0 {
					myui.Column().Style(style.Gap(4)).Children(func() {
						myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(editedFiles)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
						)
						for _, fp := range editedFiles {
							item := fp
							myui.ButtonBase().
								Label("traj-file-"+sanitizeProjectSlug(filepath.Base(item.Path))).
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
									st.openFileInPrimarySource(s, repo, item.Path)
								}).
								Children(func() {
									components.Icon("file", 12, p.Accent)
									myui.Text(item.Path).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11.5),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
									if item.Added > 0 || item.Removed > 0 {
										myui.Textf("+%d -%d", item.Added, item.Removed).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
								})
						}
					})
				}

				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(locales.ProjectsExecutionTrajectory()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					if sid != "" {
						components.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
							st.loadSessionEventsRPC(s, sid)
							st.bump(s)
						})
					}
				})
				if len(events) == 0 {
					myui.Text(locales.ProjectsNoPersistedTrajectoryEvents()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Faint),
						style.Padding(6),
					)
					return
				}
				stepDurations := ComputeStepDurations(events)
				zh := s != nil && s.Locale == protocol.LocaleZh
				for _, ev := range events {
					cur := ev
					if cur.Type == protocol.SessionEventTypeLlmUsage || cur.Type == protocol.SessionEventTypeRunStart || cur.Type == protocol.SessionEventTypeRunEnd {
						continue
					}
					dotCol := p.Leaf
					if cur.IsFailure() || (cur.Ok != nil && !*cur.Ok) {
						dotCol = p.Berry
					} else if cur.Type == protocol.SessionEventTypePermissionRequest || cur.Type == protocol.SessionEventTypeInteractionRequest {
						dotCol = p.Wheat
					} else if cur.Type == protocol.SessionEventTypeAssistantThinking {
						dotCol = p.Muted
					} else if cur.Type == protocol.SessionEventTypeToolCall && cur.Ok == nil {
						dotCol = p.Water
					}
					title := string(cur.Type)
					detail := cur.Summary()
					var pv ToolPreviewData
					isTool := cur.Type == protocol.SessionEventTypeToolCall
					switch cur.Type {
					case protocol.SessionEventTypeUserMessage:
						if zh {
							title = "用户消息"
						} else {
							title = "User"
						}
					case protocol.SessionEventTypeAssistantMessage:
						if zh {
							title = "回复"
						} else {
							title = "Assistant"
						}
					case protocol.SessionEventTypeAssistantThinking:
						if zh {
							title = "深度思考"
						} else {
							title = "Thinking"
						}
					case protocol.SessionEventTypeToolCall:
						pv = BuildToolPreview(cur)
						verb := ToolOperationVerb(cur, pv, zh)
						if verb != "" {
							title = verb
						} else {
							title = pv.ToolName
						}
						detail = pv.Title
					}
					dur := FormatChatDurationLocale(stepDurations[cur.Seq], zh)
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(7, 10, 7, 10),
							style.Gap(4),
							style.Radius(8),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
									components.StatusDot(6, dotCol)
									myui.Text(title).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
								})
								myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
									if isTool {
										renderToolHeaderChips(p, pv, zh)
									}
									if dur != "" {
										myui.Text(dur).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
								})
							})
							if txt := strings.TrimSpace(detail); txt != "" {
								fam := components.DefaultTypography.Sans
								if isTool && (pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewSearch || (pv.Kind == ToolPreviewBash && pv.Description == "")) {
									fam = components.DefaultTypography.Mono
								}
								myui.Text(projectsTruncateRunes(txt, 96)).Style(
									style.Font(fam),
									style.FontSize(11.5),
									style.TextColor(p.Muted),
								)
							}
						})
				}
			})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderProjectsEmptyState(p components.Palette, s *shell.Shell, _ *projectsViewState) {
	// Quiet centered muted text matching real pane_layout.rs:21-38 (zero giant card!)
	myui.Column().
		Label("projects-empty-state").
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Text(locales.ProjectsNoProjectOpenYet()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		})
}

func (st *projectsViewState) switchRightHubTab(s *shell.Shell, tab rightHubTab, toggleIfSame bool) {
	st.mu.Lock()
	if toggleIfSame && st.RightPaneOpen && st.ActiveRightTab == tab {
		st.RightPaneOpen = false
	} else {
		st.RightPaneOpen = true
		st.ActiveRightTab = tab
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) openOrFocusRightTerminal(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabTerminal
	if len(st.RightTerminals) == 0 {
		seq := st.NextTabSeq
		st.NextTabSeq++
		tid := fmt.Sprintf("term-%d", seq)
		st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
			TermID: tid,
			Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
		})
		st.ActiveRightTermID = tid
		st.ensurePTYLocked(s, tid, wt, p.Terminal)
		repo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
	} else if st.ActiveRightTermID == "" {
		st.ActiveRightTermID = st.RightTerminals[0].TermID
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) openNewRightTerminal(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	st.SessionMenuOpenID = ""
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabTerminal
	seq := st.NextTabSeq
	st.NextTabSeq++
	tid := fmt.Sprintf("term-%d", seq)
	st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
		TermID: tid,
		Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
	})
	st.ActiveRightTermID = tid
	st.ensurePTYLocked(s, tid, wt, p.Terminal)
	repo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) closeRightTerminal(s *shell.Shell, termID string) {
	st.mu.Lock()
	st.closePTYLocked(termID)
	next := make([]rightTerminalTab, 0, len(st.RightTerminals))
	for _, rt := range st.RightTerminals {
		if rt.TermID != termID {
			next = append(next, rt)
		}
	}
	st.RightTerminals = next
	if st.ActiveRightTermID == termID {
		if len(next) > 0 {
			st.ActiveRightTermID = next[len(next)-1].TermID
		} else {
			st.ActiveRightTermID = ""
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) closeOpenRightFile(s *shell.Shell, path string) {
	st.mu.Lock()
	next := make([]rightOpenFile, 0, len(st.OpenFiles))
	for _, f := range st.OpenFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	st.OpenFiles = next
	if st.ActiveOpenFile == path {
		if len(next) > 0 {
			st.ActiveOpenFile = next[len(next)-1].Path
		} else {
			st.ActiveOpenFile = ""
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) selectRepo(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	curDraft := ""
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	st.mu.Lock()
	st.saveActiveSessionUILocked(curDraft)
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	st.SessionMenuOpenID = ""
	st.SelectedCommitHash = ""
	st.SelectedCommitDiff = ""
	st.DiffOldText = ""
	st.DiffNewText = ""
	st.CommitNotice = ""
	st.PRNotice = ""
	st.BranchNotice = ""
	clear(st.ExpandedTreeDirs)
	var sid string
	var rt string
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
		sid = sess.SessionID()
		rt = sess.Chat.Kind.Runtime
		if sessCwd := strings.TrimSpace(sess.CWD()); sessCwd != "" {
			cleanCwd := filepath.Clean(sessCwd)
			if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
				repo.ActiveWorktree = cleanCwd
			}
		}
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile := st.restoreSessionUILocked(targetKey, rt)
	st.mu.Unlock()
	st.setWorkbenchSelectedSessionID(sid)
	if st.ChatDraft != nil {
		st.ChatDraft.Set(nextDraft)
	}
	if st.SelectedFileID != nil {
		st.SelectedFileID.Set(nextFile)
	}
	st.scheduleRepoDiskRefresh(s, repo)
	if sid != "" {
		if platform.IsAppRunning() {
			st.mu.Lock()
			tg := st.ensureTasksLocked()
			st.mu.Unlock()
			tg.Go("projects-session-events-"+sid, func(_ context.Context) {
				_, _ = st.fetchSessionEventsAndWake(s, sid)
			})
		} else {
			st.loadSessionEventsRPC(s, sid)
		}
	}
	st.bump(s)
}

func (st *projectsViewState) mountRepoPath(s *shell.Shell, rawPath string) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		st.mu.Lock()
		st.MountError = locales.ProjectsPleaseEnterALocal()
		st.mu.Unlock()
		st.bump(s)
		return
	}
	if strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			clean = filepath.Join(home, clean[2:])
		}
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		st.mu.Lock()
		st.MountError = locales.ProjectsDirectoryNotFound() + clean
		st.mu.Unlock()
		st.bump(s)
		return
	}

	name := filepath.Base(clean)
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoValidate.Op(), protocol.NewRepo{Name: name}); err != nil {
			st.mu.Lock()
			st.MountError = err.Error()
			st.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			st.bump(s)
			return
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: clean, Name: new(name)}); err != nil {
			st.mu.Lock()
			st.MountError = err.Error()
			st.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			st.bump(s)
			return
		}
	}

	entry := buildRealProjectRepoEntry(name, clean, nil, s.Bridge.Sessions().Sessions)
	st.mu.Lock()
	st.Repos = append(st.Repos, entry)
	st.ActiveRepoID = entry.ID
	st.ExpandedRepos[entry.ID] = true
	st.MountFormOpen = false
	st.MountError = ""
	pendingDiff := st.syncActiveRepoSelectionLocked(entry)
	st.mu.Unlock()
	st.applyPendingDiffLoad(pendingDiff)
	st.MountPathInput.Set("")
	st.bump(s)
}

func (st *projectsViewState) openFileInPrimarySource(s *shell.Shell, repo *projectRepoEntry, relPath string) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	content, err := readRealRepoFile(wt, relPath)
	lang := detectShikiLanguage(relPath)

	entry := rightOpenFile{
		Path:  relPath,
		Title: filepath.Base(relPath),
		Lang:  lang,
	}
	if err != nil {
		entry.ErrMsg = err.Error()
	} else {
		entry.Content = content
	}

	st.mu.Lock()
	st.SelectedFilePath = relPath
	st.SelectedFileLang = lang
	st.SelectedFileContent = entry.Content
	st.SelectedFileError = entry.ErrMsg
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabFiles
	st.ActiveOpenFile = relPath

	found := false
	for i := range st.OpenFiles {
		if st.OpenFiles[i].Path == relPath {
			st.OpenFiles[i] = entry
			found = true
			break
		}
	}
	if !found {
		st.OpenFiles = append(st.OpenFiles, entry)
	}
	repo.Layout.OpenCompanion(workspace.NewFilePane(relPath))
	st.mu.Unlock()
	st.SelectedFileID.Set(relPath)
	st.bump(s)
}

func projectsTruncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func compactMiddlePath(p string, maxLen int) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+"/") {
		p = "~" + p[len(home):]
	}
	r := []rune(p)
	if len(r) <= maxLen || maxLen < 12 {
		return p
	}
	headLen := (maxLen - 1) / 2
	tailLen := maxLen - 1 - headLen
	return string(r[:headLen]) + "…" + string(r[len(r)-tailLen:])
}

func detectShikiLanguage(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" || shiki.IsPlainLang(ext) {
		return "text"
	}
	switch ext {
	case "go", "json", "yaml", "yml", "toml", "sh", "bash", "zsh", "sql", "html", "css", "py", "python":
		return ext
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs":
		return "javascript"
	case "md", "markdown":
		return "markdown"
	case "rs":
		return "rust"
	default:
		return "go"
	}
}

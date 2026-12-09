package workspace

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Sidebar renders the two-level Projects -> Sessions tree using keyed myui.For
// and attribute-level reactive selection/menu bindings so switching sessions or
// opening a session menu never tears down existing rows.
func Sidebar(p components.Palette, props SidebarProps) {
	myui.Column().
		Label("projects-sidebar").
		Style(
			style.Width(style.Percent(100)),
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.Overflow(style.Clip),
		).
		Children(func() {
			renderSidebarHeader(p, props)

			repoItems := myui.NewMemoFunc(func() []RepoItem {
				if props.ReadRepos == nil {
					return nil
				}
				return props.ReadRepos()
			}, slices.Equal)

			sv := components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8, 8, 14, 8), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					myui.Show(func() bool { return len(repoItems.Get()) == 0 }, func() {
						myui.Text(locales.ProjectsNoMountedRepositoriesClick()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.Padding(10),
						)
					})
					myui.For(repoItems, func(it RepoItem) string { return it.ID }, func(it RepoItem) {
						renderSidebarRepoGroupRow(p, props, it)
					})
				})
			})
			if props.ScrollState != nil {
				sv.TrackScroll(props.ScrollState)
			}
			sv.Style(
				style.Grow(1),
				style.MinHeight(0),
				style.MinWidth(0),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
			)
		})
}

func renderSidebarHeader(p components.Palette, props SidebarProps) {
	mountOpen := props.MountOpenSig
	if mountOpen == nil {
		mountOpen = myui.NewSignal(false)
	}
	firstMountWatch := true
	myui.Watch(mountOpen.Get, func(open, _ bool) {
		if firstMountWatch {
			firstMountWatch = false
			return
		}
		if props.OnMountOpenChange != nil {
			props.OnMountOpenChange(open)
		} else if !open && props.OnCancelMount != nil {
			props.OnCancelMount()
		}
	})

	var addBtn myui.Element
	myui.Row().DragWindow().Style(style.Height(44), style.Width(style.Percent(100)), style.NoShrink(true), style.PaddingX(10), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
			components.IconToggleButton("sidebar", 14, locales.ProjectsCollapseSidebar(), false, p).
				Label("sidebar-toggle").
				OnClick(func() {
					if props.OnToggleSidebar != nil {
						props.OnToggleSidebar()
					}
				})
			myui.Text(locales.ProjectsProjects()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(600),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
		myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
			myui.Dynamic(func() {
				var hdr SidebarHeaderState
				if props.ReadHeader != nil {
					hdr = props.ReadHeader()
				}
				if hdr.RepoCount > 0 {
					foldIcon := "collapseAll"
					foldTip := locales.ProjectsCollapseAllRepos()
					if !hdr.AnyExpanded {
						foldIcon = "expandAll"
						foldTip = locales.ProjectsExpandAllRepos()
					}
					next := !hdr.AnyExpanded
					components.IconToggleButton(foldIcon, 13, foldTip, false, p).
						Label("sidebar-fold-all").
						OnClick(func() {
							if props.OnFoldAll != nil {
								props.OnFoldAll(next)
							}
						})
				}
			})
			components.IconToggleButton("repos", 13, locales.ProjectsManageRefreshRepos(), false, p).
				Label("sidebar-manage-repos").
				OnClick(func() {
					if props.OnRefreshRepos != nil {
						props.OnRefreshRepos()
					}
				})
			addBtn = myui.ButtonBase().
				Label("sidebar-add-repo").
				Tooltip(locales.ProjectsMountLocalRepo()).
				Style(
					style.Width(26),
					style.Height(26),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(components.DefaultRadii.MD),
					style.BorderWidth(1),
					style.BorderColor(style.Transparent),
					style.Background(func() style.Color {
						if mountOpen.Get() {
							return p.Selected
						}
						return style.Transparent
					}),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
					style.FocusVisible(style.BorderColor(p.Focus)),
					style.Pressed(style.Opacity(0.86)),
				).
				OnClick(func() {
					next := !mountOpen.Peek()
					mountOpen.Set(next)
					if props.MountOpenSig == nil && props.OnMountOpenChange == nil && props.OnToggleMountForm != nil {
						props.OnToggleMountForm()
					}
				}).
				Children(func() {
					myui.Dynamic(func() {
						col := p.Muted
						if mountOpen.Get() {
							col = p.Ink
						}
						components.Icon("folder", 13, col)
					})
				})
		})
	})

	confirmMount := func() {
		if props.OnConfirmMount == nil {
			return
		}
		var raw string
		if props.MountPathSig != nil {
			raw = strings.TrimSpace(props.MountPathSig.Peek())
		}
		props.OnConfirmMount(raw)
	}

	components.Popover(
		addBtn,
		mountOpen,
		components.PopoverOptions{
			Width:     268,
			Placement: &myui.Placement{Side: myui.SideBottom, Align: style.End, Offset: 6},
		},
		func() {
			myui.Column().
				Label("projects-mount-form").
				Style(style.Width(style.Percent(100)), style.Gap(8), style.Padding(4)).
				Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						myui.Text(locales.ProjectsMountLocalGitRepository()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						components.CompactIconButton("folder", locales.ProjectsBrowseFolder(), components.CompactToneDefault, p).
							Label("projects-pick-folder").
							OnClick(func() {
								if props.OnPickMountFolder != nil {
									props.OnPickMountFolder()
								}
							})
					})
					if props.MountPathSig != nil {
						inp := components.TextField(props.MountPathSig, locales.ProjectsAbsolutePathToRepo(), p)
						inp.Style(style.Width(style.Percent(100)))
						inp.OnSubmit(confirmMount)
					}
					myui.Dynamic(func() {
						var hdr SidebarHeaderState
						if props.ReadHeader != nil {
							hdr = props.ReadHeader()
						}
						if hdr.MountError != "" {
							myui.Text(hdr.MountError).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Berry),
							)
						}
					})
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Justify(style.End)).Children(func() {
						components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
							mountOpen.Set(false)
							if props.OnCancelMount != nil {
								props.OnCancelMount()
							}
						})
						components.ActionButton(locales.ProjectsMount(), components.ButtonPrimary, p).
							Label("projects-mount-confirm").
							OnClick(confirmMount)
					})
				})
		},
		p,
	)
}

func renderSidebarRepoGroupRow(p components.Palette, props SidebarProps, item RepoItem) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
		rowBg := style.Transparent
		if item.IsActiveRepo && !item.Expanded {
			rowBg = p.Selected
		}
		myui.Row().
			Label("workspace-repo-"+item.Name).
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.MinHeight(46),
				style.Padding(7, 6, 7, 8),
				style.Gap(6),
				style.Align(style.Start),
				style.Radius(7),
				style.Background(rowBg),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				myui.ButtonBase().
					Label("repo-"+item.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(8),
						style.Align(style.Start),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if props.OnClickRepo != nil {
							props.OnClickRepo(item.ID)
						}
					}).
					Children(func() {
						iconCol := p.Muted
						if item.IsActiveRepo {
							iconCol = p.Accent
						} else if item.Expanded {
							iconCol = p.Ink
						}
						myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
							components.Icon("repos", 14, iconCol)
						})
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(5)).Children(func() {
								components.EllipsisText(item.Name,
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								if item.ParentHint != "" {
									components.EllipsisText(item.ParentHint,
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
									)
								}
							})
							myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
								components.MiddlePathText(item.Path,
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.FontWeight(400),
									style.TextColor(p.Faint),
									style.SingleLine(true),
									style.Overflow(style.Clip),
								)
								if item.Branch != "" {
									myui.Row().
										Style(
											style.Align(style.Center),
											style.Gap(2.5),
											style.Padding(1, 5, 1, 4),
											style.Radius(4),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
											style.NoShrink(true),
										).
										Children(func() {
											components.Icon("branch", 9.5, p.Faint)
											myui.Text(truncateRunes(item.Branch, 11)).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(10),
												style.FontWeight(400),
												style.TextColor(p.Muted),
												style.SingleLine(true),
											)
										})
								}
							})
						})
					})

				myui.ButtonBase().
					Label("sidebar-new-chat-repo-"+item.Name).
					Tooltip(locales.ProjectsNewSession()).
					Style(
						style.Width(22),
						style.Height(22),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(5),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						style.Hover(style.Background(p.Selected)),
					).
					OnClick(func() {
						if props.OnNewSession != nil {
							props.OnNewSession(item.ID)
						}
					}).
					Children(func() {
						components.Icon("add", 12, p.Muted)
					})
			})

		if item.Expanded {
			repoID := item.ID
			sessionItems := myui.NewMemoFunc(func() []SessionItem {
				if props.ReadSessions == nil {
					return nil
				}
				return props.ReadSessions(repoID)
			}, slices.Equal)

			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3), style.PaddingTop(1)).Children(func() {
				myui.For(sessionItems, func(it SessionItem) string { return it.RowKey }, func(it SessionItem) {
					renderSidebarSessionRow(p, props, it, 16)
				})
			})
		}
	})
}

func renderSidebarSessionRow(p components.Palette, props SidebarProps, item SessionItem, indentLeft float32) {
	rowKey := item.RowKey
	isSelected := func() bool {
		if props.ActiveSessionSig == nil {
			return false
		}
		if sel := props.ActiveSessionSig.Get(); sel != "" {
			return sel == rowKey
		}
		if props.FallbackActiveSession != nil {
			return props.FallbackActiveSession() == rowKey
		}
		return false
	}

	rowMenuOpen := myui.NewSignal(props.MenuOpenSig != nil && props.MenuOpenSig.Peek() == rowKey)
	firstLocalMenu := true
	myui.Watch(rowMenuOpen.Get, func(open, _ bool) {
		if firstLocalMenu {
			firstLocalMenu = false
			return
		}
		if open {
			if props.MenuOpenSig != nil && props.MenuOpenSig.Peek() != rowKey {
				props.MenuOpenSig.Set(rowKey)
			}
			if props.OnSessionMenuChange != nil {
				props.OnSessionMenuChange(rowKey)
			}
		} else {
			if props.MenuOpenSig != nil && props.MenuOpenSig.Peek() == rowKey {
				props.MenuOpenSig.Set("")
			}
			if props.OnSessionMenuChange != nil {
				props.OnSessionMenuChange("")
			}
		}
	})
	if props.MenuOpenSig != nil {
		firstSharedMenu := true
		myui.Watch(props.MenuOpenSig.Get, func(cur, _ string) {
			if firstSharedMenu {
				firstSharedMenu = false
				return
			}
			want := cur == rowKey
			if rowMenuOpen.Peek() != want {
				rowMenuOpen.Set(want)
			}
		})
	}

	menu := components.Menu(rowMenuOpen, p)

	myui.Row().
		Label("sidebar-session-row-"+rowKey).
		Style(
			style.Width(style.Percent(100)),
			style.Height(30),
			style.Padding(0, 6, 0, indentLeft),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(func() style.Color {
				if isSelected() {
					return p.Selected
				}
				return style.Transparent
			}),
			style.Shadow(func() style.BoxShadow {
				if isSelected() {
					return style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}
				}
				return style.BoxShadow{}
			}),
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			myui.ButtonBase().
				Label("project-session-"+item.RepoName+"-"+fmt.Sprintf("%d", item.SessionIdx)).
				Style(
					style.Direction(style.Horizontal),
					style.Grow(1),
					style.MinWidth(0),
					style.Height(28),
					style.Gap(7),
					style.Align(style.Center),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					if props.OnSelectSession != nil {
						props.OnSelectSession(item)
					}
				}).
				Children(func() {
					renderRuntimeEmblem(p, item.Runtime, item.IsWorking)
					myui.Text(item.Title).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(func() style.Weight {
							if isSelected() {
								return style.Weight(500)
							}
							return style.Weight(400)
						}),
						style.TextColor(func() style.Color {
							if isSelected() {
								return p.Ink
							}
							return p.Muted
						}),
						style.SingleLine(true),
						style.Overflow(style.Clip),
					)
					myui.Show(func() bool { return item.HasDraft && !isSelected() }, func() {
						renderDraftBadge(p, item.LocaleZh)
					})
					if item.DiffBranch != "" {
						myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
							components.Icon("branch", 10, p.Faint)
							myui.Text(truncateRunes(item.DiffBranch, 10)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
					}
				})

			menu.Trigger.
				Label("sidebar-session-more-"+rowKey).
				Tooltip(locales.ProjectsSessionActions()).
				Style(
					style.Width(20),
					style.Height(20),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Background(func() style.Color {
						if rowMenuOpen.Get() {
							return p.Selected
						}
						return style.Transparent
					}),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
					style.Hover(style.Background(p.Hover)),
				).
				Children(func() {
					components.Icon("more", 12, p.Faint)
				})
		})

	menu.Parts.Popup(func(panel myui.Element) {
		panel.Label("sidebar-session-menu-"+rowKey).Style(
			style.Width(196),
			style.Padding(4),
			style.Gap(1),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
			components.DefaultMotion.Transition(components.MotionFast, components.DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
				tr.Pose = true
			}),
		)
		menu.Item("log", locales.ProjectsOpenTrajectory(), "", false, func() {
			if props.OnOpenTrajectory != nil {
				props.OnOpenTrajectory(item)
			}
		}).Label("session-action-trajectory-" + rowKey).Style(style.Width(style.Percent(100)))
		menu.Item("terminal", locales.ProjectsNewTerminalHere(), "", false, func() {
			if props.OnNewTerminal != nil {
				props.OnNewTerminal(item)
			}
		}).Label("session-action-terminal-" + rowKey).Style(style.Width(style.Percent(100)))
		menu.Item("folder", locales.ProjectsRevealInFinder(), "", false, func() {
			if props.OnRevealInFinder != nil {
				props.OnRevealInFinder(item)
			}
		}).Label("session-action-finder-" + rowKey).Style(style.Width(style.Percent(100)))
		menu.Item("copy", locales.ProjectsCopyPath(), "", false, func() {
			if props.OnCopyPath != nil {
				props.OnCopyPath(item)
			}
		}).Label("session-action-copy-" + rowKey).Style(style.Width(style.Percent(100)))
		menu.Separator()
		menu.Item("close", locales.ProjectsCloseSession(), "", true, func() {
			if props.OnCloseSession != nil {
				props.OnCloseSession(item)
			}
		}).Label("close-session-" + item.RepoName + "-" + fmt.Sprintf("%d", item.SessionIdx)).Style(style.Width(style.Percent(100)))
	}, myui.Placement{Side: myui.SideBottom, Align: style.End, Offset: 4})
}

func renderRuntimeEmblem(p components.Palette, runtime string, working bool) {
	myui.Box().
		Style(
			style.Position(style.Relative),
			style.Width(16),
			style.Height(16),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.NoShrink(true),
		).
		Children(func() {
			components.EngineLogo(runtime, 16, p)
			if working {
				myui.Box().
					Style(
						style.Position(style.Absolute),
						style.Right(-1),
						style.Bottom(-1),
						style.Width(6),
						style.Height(6),
						style.Radius(3),
						style.Background(p.Leaf),
						style.BorderWidth(1),
						style.BorderColor(p.Side),
					)
			}
		})
}

func renderDraftBadge(p components.Palette, zh bool) {
	lbl := "Draft"
	if zh {
		lbl = "草稿"
	}
	myui.Box().
		Label("sidebar-session-draft-badge").
		Style(
			style.Padding(1, 4, 1, 4),
			style.Radius(4),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(lbl).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(9.5),
				style.FontWeight(600),
				style.TextColor(p.WarnInk),
				style.SingleLine(true),
			)
		})
}

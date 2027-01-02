package ide

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// Sidebar renders the two-level Projects -> Sessions tree using keyed myui.For
// and attribute-level reactive selection/menu bindings so switching sessions or
// opening a session menu never tears down existing rows.
func Sidebar(p design.Palette, props SidebarProps) {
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

			sv := design.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8, 8, 14, 8), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					myui.Show(func() bool { return len(repoItems.Get()) == 0 }, func() {
						design.Text(locales.ProjectsNoMountedRepositoriesClick(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(10))
					})
					myui.For(repoItems, func(it RepoItem) string { return it.ID }, func(it RepoItem) {
						renderSidebarRepoGroupRow(p, props, it)
					})
					renderSidebarArchivedSection(p, props)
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

func renderSidebarHeader(p design.Palette, props SidebarProps) {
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
			design.IconToggleButton("sidebar", 14, locales.ProjectsCollapseSidebar(), false, p).
				Label("sidebar-toggle").
				OnClick(func() {
					if props.OnToggleSidebar != nil {
						props.OnToggleSidebar()
					}
				})
			design.Text(locales.ProjectsProjects(), design.RoleHeading, p, style.SingleLine(true))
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
					design.IconToggleButton(foldIcon, 13, foldTip, false, p).
						Label("sidebar-fold-all").
						OnClick(func() {
							if props.OnFoldAll != nil {
								props.OnFoldAll(next)
							}
						})
				}
			})
			design.IconToggleButton("refresh", 13, locales.ProjectsManageRefreshRepos(), false, p).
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
					style.Radius(design.DefaultRadii.MD),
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
						design.Icon("add", 14, col)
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
	confirmCreateProject := func() {
		if props.OnCreateProject == nil {
			return
		}
		var name string
		if props.ProjectNameSig != nil {
			name = strings.TrimSpace(props.ProjectNameSig.Peek())
		}
		props.OnCreateProject(name)
	}

	design.Popover(
		addBtn,
		mountOpen,
		design.PopoverOptions{
			Width:     280,
			Placement: &myui.Placement{Side: myui.SideBottom, Align: style.End, Offset: 6},
		},
		func() {
			myui.Column().
				Label("projects-mount-form").
				Style(style.Width(style.Percent(100)), style.Gap(10), style.Padding(4)).
				Children(func() {
					// 1. Create a lightweight logical Project (0 Repositories required).
					if props.ProjectNameSig != nil && props.OnCreateProject != nil {
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
							design.Text(locales.ProjectsNewBlankProject(), design.RoleHeading, p)
							design.Text(locales.ProjectsNoRepositoryRequired(), design.RoleMuted, p)
							myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
								inp := design.TextField(props.ProjectNameSig, locales.ProjectsProjectName(), p)
								inp.Label("projects-create-name-input")
								if props.MountPathSig == nil || strings.TrimSpace(props.MountPathSig.Peek()) == "" {
									inp.AutoFocus()
								}
								inp.Style(style.Grow(1), style.MinWidth(0))
								inp.OnSubmit(confirmCreateProject)
								design.ActionButton(locales.ProjectsConfirmCreation(), design.ButtonSecondary, p).
									Label("projects-create-confirm").
									OnClick(confirmCreateProject)
							})
						})
						design.Divider(p)
					}

					// 2. Mount an optional local Git Repository carrier.
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							design.Text(locales.ProjectsMountLocalGitRepository(), design.RoleHeading, p)
							design.CompactIconButton("folder", locales.ProjectsBrowseFolder(), design.CompactToneDefault, p).
								Label("projects-pick-folder").
								OnClick(func() {
									if props.OnPickMountFolder != nil {
										props.OnPickMountFolder()
									}
								})
						})
						if props.MountPathSig != nil {
							inp := design.TextField(props.MountPathSig, locales.ProjectsAbsolutePathToRepo(), p)
							inp.Style(style.Width(style.Percent(100)))
							if strings.TrimSpace(props.MountPathSig.Peek()) != "" {
								inp.AutoFocus()
							}
							inp.OnSubmit(confirmMount)
						}
						myui.Dynamic(func() {
							var hdr SidebarHeaderState
							if props.ReadHeader != nil {
								hdr = props.ReadHeader()
							}
							if hdr.MountError != "" {
								design.Text(hdr.MountError, design.RoleCaption, p, style.TextColor(p.Berry))
							}
						})
						myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center), style.Justify(style.End)).Children(func() {
							// Keep the selected folder identifiable when the path exceeds the input width.
							if props.MountPathSig != nil {
								myui.DynamicOn(props.MountPathSig.Get, func(path string) {
									if path = strings.TrimSpace(path); path != "" {
										design.Ellipsis(filepath.Base(path), design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
									}
								})
							}
							design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
								mountOpen.Set(false)
								if props.OnCancelMount != nil {
									props.OnCancelMount()
								}
							})
							design.ActionButton(locales.ProjectsMount(), design.ButtonPrimary, p).
								Key("projects-mount-confirm").
								OnClick(confirmMount)
						})
					})
				})
		},
		p,
	)
}

func renderSidebarRepoGroupRow(p design.Palette, props SidebarProps, item RepoItem) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		rowBg := style.Transparent
		if item.IsActiveRepo && !item.Expanded {
			rowBg = p.Selected
		}
		var tipParts []string
		if item.Path != "" && !item.IsLogical {
			tipParts = append(tipParts, item.Path)
		}
		if item.Branch != "" {
			tipParts = append(tipParts, item.Branch)
		}
		rowTip := strings.Join(tipParts, " · ")

		repoRow := myui.Row().
			Label("workspace-repo-"+item.Name).
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.Height(32),
				style.Padding(0, 6, 0, 8),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(7),
				style.Background(rowBg),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				btn := myui.ButtonBase().
					Label("repo-"+item.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Grow(1),
						style.MinWidth(0),
						style.Height(32),
						style.Gap(7),
						style.Align(style.Center),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if props.OnClickRepo != nil {
							props.OnClickRepo(item.ID)
						}
					})
				if rowTip != "" {
					btn = btn.Tooltip(rowTip)
				}
				btn.Children(func() {
					iconCol := p.Muted
					if item.IsActiveRepo {
						iconCol = p.Accent
					} else if item.Expanded {
						iconCol = p.Ink
					}
					iconName := "folder"
					if !item.IsLogical && item.Path != "" {
						iconName = "repos"
					}
					design.Icon(iconName, 14, iconCol)
					design.Ellipsis(item.Name, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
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
						design.Icon("add", 12, p.Muted)
					})
			})
		repoRow.ContextMenu(func(m *myui.Menu) {
			if props.OnNewSession != nil {
				m.Item(locales.ProjectsNewSession()).OnClick(func() {
					props.OnNewSession(item.ID)
				})
			}
			if props.OnRefreshRepos != nil {
				m.Item(locales.ProjectsManageRefreshRepos()).OnClick(func() {
					props.OnRefreshRepos()
				})
			}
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

func renderSidebarSessionRow(p design.Palette, props SidebarProps, item SessionItem, indentLeft float32) {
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
			if props.MenuOpenSig != nil {
				if props.MenuOpenSig.Peek() == rowKey {
					props.MenuOpenSig.Set("")
					if props.OnSessionMenuChange != nil {
						props.OnSessionMenuChange("")
					}
				}
			} else if props.OnSessionMenuChange != nil {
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

	var menu *design.PaperMenu

	rowEl := myui.Row().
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
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			rowBtnLabel := "project-session-" + item.RepoName + "-" + strconv.Itoa(item.SessionIdx)
			if item.Archived {
				rowBtnLabel = "archived-session-" + rowKey
			}
			myui.ButtonBase().
				Label(rowBtnLabel).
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
					design.Ellipsis(item.Title, design.RoleBody, p,
						style.Grow(1),
						style.MinWidth(0),
						style.TextColor(func() style.Color {
							if isSelected() {
								return p.Ink
							}
							return p.Muted
						}),
					)
					if item.DiffBranch != "" {
						myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
							design.Icon("branch", 10, p.Faint)
							design.Text(design.TruncateRunes(item.DiffBranch, 10), design.RoleCode, p,
								style.FontSize(10),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
					} else if item.Archived && item.RepoName != "" {
						design.Text(design.TruncateRunes(item.RepoName, 12), design.RoleCaption, p,
							style.FontSize(10),
							style.TextColor(p.Faint),
							style.SingleLine(true),
							style.NoShrink(true),
						)
					}
				})

			menu = design.Menu(rowMenuOpen, p)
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
					design.Icon("more", 12, p.Faint)
				})
		})
	rowEl.ContextMenu(func(m *myui.Menu) {
		m.Item(locales.ProjectsOpenTrajectory()).OnClick(func() {
			if props.OnOpenTrajectory != nil {
				props.OnOpenTrajectory(item)
			}
		})
		m.Item(locales.ProjectsNewTerminalHere()).OnClick(func() {
			if props.OnNewTerminal != nil {
				props.OnNewTerminal(item)
			}
		})
		m.Item(locales.ProjectsRevealInFinder()).OnClick(func() {
			if props.OnRevealInFinder != nil {
				props.OnRevealInFinder(item)
			}
		})
		m.Item(locales.ProjectsCopyPath()).OnClick(func() {
			if props.OnCopyPath != nil {
				props.OnCopyPath(item)
			}
		})
		m.Separator()
		if item.Archived {
			if props.OnUnarchiveSession != nil {
				m.Item(locales.ProjectsUnarchiveSession()).OnClick(func() {
					props.OnUnarchiveSession(item)
				})
			}
		} else if props.OnArchiveSession != nil {
			m.Item(locales.ProjectsArchiveSession()).OnClick(func() {
				props.OnArchiveSession(item)
			})
		}
		m.Item(locales.ProjectsCloseSession()).OnClick(func() {
			if props.OnCloseSession != nil {
				props.OnCloseSession(item)
			}
		})
	})

	menu.Parts.Popup(func(panel myui.Element) {
		panel.Label("sidebar-session-menu-"+rowKey).Style(
			style.Width(196),
			style.Padding(4),
			style.Gap(1),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
			design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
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
		if item.Archived {
			if props.OnUnarchiveSession != nil {
				menu.Item("archive", locales.ProjectsUnarchiveSession(), "", false, func() {
					props.OnUnarchiveSession(item)
				}).Label("session-action-unarchive-" + rowKey).Style(style.Width(style.Percent(100)))
			}
		} else if props.OnArchiveSession != nil {
			menu.Item("archive", locales.ProjectsArchiveSession(), "", false, func() {
				props.OnArchiveSession(item)
			}).Label("session-action-archive-" + rowKey).Style(style.Width(style.Percent(100)))
		}
		closeLabel := "close-session-" + item.RepoName + "-" + strconv.Itoa(item.SessionIdx)
		if item.Archived {
			closeLabel = "close-archived-session-" + rowKey
		}
		menu.Item("close", locales.ProjectsCloseSession(), "", true, func() {
			if props.OnCloseSession != nil {
				props.OnCloseSession(item)
			}
		}).Label(closeLabel).Style(style.Width(style.Percent(100)))
	}, myui.Placement{Side: myui.SideBottom, Align: style.End, Offset: 4})
}

func renderSidebarArchivedSection(p design.Palette, props SidebarProps) {
	if props.ReadArchivedSessions == nil {
		return
	}
	archivedItems := myui.NewMemoFunc(func() []SessionItem {
		return props.ReadArchivedSessions()
	}, slices.Equal)
	expandedSig := props.ArchivedExpandedSig
	if expandedSig == nil {
		expandedSig = myui.NewSignal(false)
	}
	myui.Show(func() bool { return len(archivedItems.Get()) > 0 }, func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3), style.PaddingTop(6)).Children(func() {
			design.Divider(p)
			myui.ButtonBase().
				Label("projects-archived-toggle").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(28),
					style.Padding(0, 8, 0, 8),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					expandedSig.Set(!expandedSig.Peek())
				}).
				Children(func() {
					myui.Dynamic(func() {
						chev := "chevronRight"
						if expandedSig.Get() {
							chev = "chevronDown"
						}
						design.Icon(chev, 11, p.Faint)
					})
					design.Icon("archive", 12, p.Faint)
					design.Text(locales.ProjectsArchivedSessions(), design.RoleCaption, p,
						style.Grow(1),
						style.MinWidth(0),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					myui.Dynamic(func() {
						design.Text(strconv.Itoa(len(archivedItems.Get())), design.RoleCaption, p,
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.SingleLine(true),
							style.NoShrink(true),
						)
					})
				})
			myui.Show(expandedSig.Get, func() {
				myui.Column().Label("projects-archived-list").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					myui.For(archivedItems, func(it SessionItem) string { return it.RowKey }, func(it SessionItem) {
						renderSidebarSessionRow(p, props, it, 12)
					})
				})
			})
		})
	})
}

func renderRuntimeEmblem(p design.Palette, runtime string, working bool) {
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
			design.EngineLogo(runtime, 16, p)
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

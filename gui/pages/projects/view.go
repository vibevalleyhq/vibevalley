package projects

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the persistent 3-pane Projects + Chat workspace route inside s.
func (pg *Page) Render(s *state.App) {
	if pg == nil || s == nil {
		return
	}
	p := s.Env.Palette
	pg.syncAtomicSignals()
	winCtx := myui.Current()
	drawer := myui.NewSignal(false)
	narrow := func() bool { w := design.WindowWidthOf(winCtx); return w > 0 && w < 1100 }
	myui.Watch(pg.domains.RightPaneOpen.Get, func(open, prev bool) {
		if !open {
			drawer.Set(false)
		} else if !prev && narrow() {
			drawer.Set(true)
		}
	})
	myui.Watch(narrow, func(compact, prev bool) {
		if !prev && compact && pg.domains.RightPaneOpen.Peek() {
			drawer.Set(true)
		} else if prev && !compact {
			drawer.Set(false)
		}
	})
	myui.OnCleanup(func() { s.Env.Layers.Remove("project-drawer") })

	pg.mountStampWatchers(s, winCtx)

	if s.Store != nil && s.Store.Sessions != nil {
		sessSeq := s.Store.Sessions.Select(func(sl *protocol.SessionsSlice) int64 { return sl.Seq })
		myui.Watch(sessSeq.Get, func(_, _ int64) {
			postProjectEffect(winCtx, func() {
				pg.scheduleBootstrap(s)
				pg.scheduleRuntimesSync(s, false)
			})
		})
	} else {
		myui.Watch(s.Store.SessionSeq.Get, func(_, _ int64) {
			postProjectEffect(winCtx, func() {
				pg.scheduleBootstrap(s)
				pg.scheduleRuntimesSync(s, false)
			})
		})
	}

	syncAndHydrate := func() *RepoEntry {
		if s.Store != nil {
			if s.Store.Sessions != nil {
				_ = s.Store.Sessions.Get()
			}
			if s.Store.Board != nil {
				_ = s.Store.Board.Get()
			}
		}
		state.TrackSeqSig(s.Store.SessionSeq)
		state.TrackSeqSig(s.Store.BoardSeq)
		s.TrackRev()
		if pg.domains != nil && pg.domains.NavRev != nil {
			_ = pg.domains.NavRev.Get()
		}
		pendingDiff := pg.syncReposFromBridgeLocked(s)
		activeRepo := pg.activeRepoLocked()
		pg.applyPendingDiffLoad(pendingDiff)
		pg.focusWorkspaceRepo(s, activeRepo)
		return activeRepo
	}

	// A late layout restore must not hide the mount form's sidebar anchor.
	showSidebar := func() bool { return pg.domains.SidebarVisible.Get() || pg.MountOpenSig.Get() }
	renderMainStage := func() {
		myui.Column().
			Label("projects-main-stage").
			Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
			Children(func() {
				myui.Dynamic(func() {
					activeRepo := syncAndHydrate()
					if pg.domains != nil {
						if pg.domains.ActiveSession != nil {
							_ = pg.domains.ActiveSession.Get()
						}
						if pg.domains.RightPaneOpen != nil {
							_ = pg.domains.RightPaneOpen.Get()
						}
					}
					rightPaneOpen := pg.RightPaneOpen
					if narrow() {
						rightPaneOpen = drawer.Get()
					}
					renderProjectsTopBar(p, s, pg, activeRepo, showSidebar(), rightPaneOpen, drawer)
				})
				pg.renderTransfer(p, s)
				myui.DynamicOn(func() bool { return syncAndHydrate() != nil }, func(hasRepo bool) {
					if !hasRepo {
						myui.Dynamic(func() { _ = syncAndHydrate(); renderProjectsEmptyState(p, s, pg) })
						return
					}
					myui.Column().Label("workspace-primary-chat").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).Children(func() {
						renderProjectSessionPane(p, s, pg)
					})
				})
			})
	}

	RenderLayout(p, LayoutProps{
		SidebarVisible: func() bool {
			// Empty projects have no local navigation while disconnected. Keep
			// the sidebar preference intact for the next successful connection.
			if s.Disconnected() && syncAndHydrate() == nil {
				return false
			}
			return showSidebar()
		},
		RightPaneVisible: func() bool {
			activeRepo := syncAndHydrate()
			open := activeRepo != nil && pg.domains != nil && pg.domains.RightPaneOpen != nil && pg.domains.RightPaneOpen.Get()
			return !narrow() && open
		},
		SidebarWidth:   pg.SidebarWidth,
		RightPaneWidth: pg.RightPaneWidth,
		RenderSidebar: func() {
			renderProjectsSidebar(p, s, pg, syncAndHydrate)
		},
		RenderMainStage: renderMainStage,
		RenderRightPane: func() {
			renderRightHubPane(p, s, pg, false)
		},
	})
	design.Drawer(p, s.Env.Layers, drawer, design.DrawerOptions{
		ID: "project-drawer", Title: locales.ProjectTools(), CloseLabel: locales.CommonClose(),
		Body: func() { renderRightHubPane(p, s, pg, true) },
	}).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.ZIndex(1050), style.Dynamic(func() style.Attr {
		if drawer.Get() {
			return style.Width(style.Fill)
		}
		return style.Width(0)
	}))

}

func normalizeWorktreeComparePath(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	// On macOS, /var and /tmp often resolve to /private/var and /private/tmp; normalize purely in memory.
	if strings.HasPrefix(clean, "/private/var/") || strings.HasPrefix(clean, "/private/tmp/") {
		return strings.TrimPrefix(clean, "/private")
	}
	return clean
}

func resolveSessionDiffBranch(sessCwd, primaryBranch string, worktrees []WorktreeItem) string {
	if sessCwd == "" || len(worktrees) <= 1 {
		return ""
	}
	cleanCwd := filepath.Clean(sessCwd)
	normCwd := normalizeWorktreeComparePath(cleanCwd)
	for _, wt := range worktrees {
		cleanWT := filepath.Clean(wt.Path)
		if cleanWT == cleanCwd ||
			(wt.ResolvedPath != "" && wt.ResolvedPath == cleanCwd) ||
			normalizeWorktreeComparePath(cleanWT) == normCwd ||
			(wt.ResolvedPath != "" && normalizeWorktreeComparePath(wt.ResolvedPath) == normCwd) {
			if wt.Branch != "" && wt.Branch != primaryBranch {
				return wt.Branch
			}
			return ""
		}
	}
	return ""
}

func renderProjectsTopBar(
	p design.Palette,
	s *state.App,
	pg *Page,
	activeRepo *RepoEntry,
	sidebarVisible bool,
	rightPaneOpen bool, drawer *myui.Signal[bool],
) {
	sessionTitle := locales.ProjectsProjects()
	if activeRepo != nil {
		sessionTitle = activeRepo.Name
		if sess := activeRepo.Layout.ActiveSessionPtr(); sess != nil && sess.Title != nil && *sess.Title != "" {
			if activeRepo.Name != *sess.Title {
				sessionTitle = activeRepo.Name + " / " + *sess.Title
			}
		}
	}

	// Clean 44px Center Session Header: title on left, right-panel toggle on right.
	myui.Row().
		Label("workspace-session-header").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(12),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.Align(style.Center), style.Gap(8), style.MinWidth(0)).Children(func() {
				if !sidebarVisible && (activeRepo != nil || !s.Disconnected()) {
					design.IconToggleButton("sidebar", 14, locales.ProjectsShowSidebar(), false, p).
						Label("expand-left-sidebar").
						OnClick(func() {
							pg.SidebarVisible = true
							pg.bumpDomains(s, DomainNav)
						})
				}
				design.Ellipsis(sessionTitle, design.RoleHeading, p, style.Grow(1), style.MinWidth(0)).Tooltip(sessionTitle)
			})

			if activeRepo != nil {
				design.IconToggleButton("sidebarRight", 13.5, locales.ProjectsToggleRightPanel(), rightPaneOpen, p).
					Label("header-toggle-right-pane").
					OnClick(func() {
						compact := design.WindowWidthOf(myui.Current()) < 1100
						if compact {
							drawer.Set(true)
							pg.RightPaneOpen = true
						} else {
							pg.RightPaneOpen = !pg.RightPaneOpen
						}
						pg.focusWorkspaceRepo(s, activeRepo)
						pg.bumpDomains(s, DomainRightHub)
					})
			}
		})
}

func renderProjectSessionPane(p design.Palette, s *state.App, pg *Page) {
	sessionDropOver := myui.NewSignal(false)
	zh := s != nil && s.Locale == protocol.LocaleZh
	paneCol := myui.Column().
		Label("projects-session-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip))
	chat.BindPathDropTarget(paneCol, sessionDropOver, func(paths []string) {
		pg.HandleChatDroppedPaths(s, paths)
	}).
		Children(func() {
			// Real ChatPane.tsx has NO sub-toolbar above ChatFeed — feed sits directly under the primary tab strip.
			myui.Dynamic(func() {
				if s != nil && s.Store.Rev != nil {
					_ = s.Store.Rev.Get()
				}
				if pg.domains != nil && pg.domains.FeedRev != nil {
					_ = pg.domains.FeedRev.Get()
				}
				snap := pg.snapshotSessionPane(s)
				if snap.Notice == locales.ProjectSessionNotOpened() {
					design.NoticeStrip("warn", snap.Notice, locales.CommonDismiss(), design.TagToneWait, func() { pg.SessionStatusNotice = ""; pg.bump(s) }, p)
				}
				// Optional collapsible multi-agent SwarmPanel
				if snap.SwarmOpen && snap.Swarm != nil {
					SwarmPanel(p, s, pg, snap.ActiveSessionID, snap.Swarm)
				}
			})

			// Full-bleed Feed Viewport with Floating Bottom Composer Dock overlay
			// (transparent surround so messages glide cleanly behind the elevated composer card).
			ux := chatUXFor(pg)
			myui.Box().
				Label("chat-feed-viewport").
				Style(
					style.Position(style.Relative),
					style.Grow(1),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Overflow(style.Clip),
				).
				Children(func() {
					ChatFeed(p, s, pg)

					myui.Dynamic(func() {
						if s != nil && s.Store.Rev != nil {
							_ = s.Store.Rev.Get()
						}
						if pg.domains != nil {
							if pg.domains.FeedRev != nil {
								_ = pg.domains.FeedRev.Get()
							}
							if pg.domains.ComposerRev != nil {
								_ = pg.domains.ComposerRev.Get()
							}
						}
						snap := pg.snapshotSessionPane(s)
						FloatingTaskHud(p, s, pg, snap.ComposerOpts)
					})

					chat.SessionDropOverlay(p, sessionDropOver.Get, zh)

					dockCol := myui.Column().
						Label("projects-floating-composer-dock").
						PassThrough(true).
						Style(
							style.Position(style.Absolute),
							style.Left(0),
							style.Right(0),
							style.Bottom(0),
							style.ZIndex(45),
							style.Width(style.Percent(100)),
						)
					dockSize := dockCol.Size()
					myui.Watch(dockSize.Get, func(sz, _ myui.Size) {
						if sz.Height > 0 {
							want := sz.Height + 12
							if cur := ux.composerReserveSig.Peek(); cur < want-1 || cur > want+1 {
								ux.composerReserveSig.Set(want)
							}
						}
					})
					dockCol.Children(func() {
						renderChatContextTelemetryDock(p, s, pg)
						renderSessionCrewDock(p, s, pg)
						ChatPromptDock(p, s, pg)
						ChatComposer(p, s, pg)
					})
				})
		})
}

func renderProjectsEmptyState(p design.Palette, s *state.App, pg *Page) {
	emptyCol := myui.Column().
		Label("projects-empty-state").
		Style(style.Grow(1), style.Width(style.Fill), style.Gap(12), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).
		OnFileDrop(func(files []string) {
			pg.handleEmptyStateDroppedPaths(s, files)
		})
	emptyCol.Children(func() {
		if s.Disconnected() {
			design.Text(locales.ProjectOffline(), design.RoleMuted, p)
			return
		}
		design.Icon("folder", 24, p.Muted)
		design.Text(locales.ProjectsNoProjectOpenYet(), design.RoleBody, p, style.TextColor(p.Muted))
		design.ActionButton(locales.ProjectOpenFolder(), design.ButtonPrimary, p).
			Key("open-local-project").OnClick(func() { pg.OpenLocalProject(s) })
		open := myui.NewSignal(false)
		btn := design.ActionButton(locales.ProjectsNewBlankProject(), design.ButtonSecondary, p).Label("projects-new-blank").OnClick(func() { open.Set(!open.Peek()) })
		design.Popover(btn, open, design.PopoverOptions{Width: 300}, func() {
			create := func() { pg.createLogicalProject(s, pg.NewProjectNameInput.Peek()) }
			design.Text(locales.ProjectsNoRepositoryRequired(), design.RoleMuted, p)
			inp := design.TextField(pg.NewProjectNameInput, locales.ProjectsProjectName(), p)
			inp.Label("projects-create-name-input")
			inp.AutoFocus()
			inp.OnSubmit(create)
			design.ActionButton(locales.ProjectsConfirmCreation(), design.ButtonPrimary, p).Label("projects-create-confirm").Disabled(func() bool { return strings.TrimSpace(pg.NewProjectNameInput.Get()) == "" }).OnClick(create)
			myui.Dynamic(func() {
				_ = pg.domains.ActiveSession.Get()
				if err := pg.MountError; err != "" {
					design.Text(err, design.RoleMuted, p, style.TextColor(p.Berry))
				}
			})
		}, p)
	})
}

func postProjectEffect(winCtx *myui.Context, fn func()) {
	if fn == nil {
		return
	}
	if winCtx != nil {
		winCtx.Post(fn)
		return
	}
	fn()
}

func (pg *Page) mountStampWatchers(s *state.App, winCtx *myui.Context) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	projectsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Projects })
	myui.Watch(projectsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			postProjectEffect(winCtx, func() {
				pg.SyncedRepoKeys = ""
				pg.bumpDomains(s, DomainNav)
			})
		}
	})
	reposStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Repos })
	myui.Watch(reposStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			postProjectEffect(winCtx, func() { pg.refreshRepos(s) })
		}
	})
	runtimesStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Runtimes })
	myui.Watch(runtimesStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			postProjectEffect(winCtx, func() { pg.reloadRuntimesRPC(s) })
		}
	})
	agentsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Agents })
	myui.Watch(agentsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			postProjectEffect(winCtx, func() { pg.reloadAgentsRPC(s) })
		}
	})
}

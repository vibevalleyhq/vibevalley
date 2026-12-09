package projects

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the persistent 3-pane Projects + Chat workspace route inside s.
func (pg *Page) Render(s *shell.Shell) {
	if pg == nil || s == nil {
		return
	}
	p := s.Env.Palette
	pg.syncAtomicSignals()
	winCtx := myui.Current()

	pg.scheduleBootstrap(s)
	pg.scheduleRuntimesSync(s, false)

	syncAndHydrate := func() *RepoEntry {
		shell.TrackSeqSig(s.SessionsSeq)
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		if pg.domains != nil && pg.domains.NavRev != nil {
			_ = pg.domains.NavRev.Get()
		}
		pg.mu.Lock()
		pendingDiff := pg.syncReposFromBridgeLocked(s)
		activeRepo := pg.activeRepoLocked()
		needActiveHydrate := activeRepo != nil && !activeRepo.GitLoaded && !activeRepo.DiskLoading
		pg.mu.Unlock()
		pg.applyPendingDiffLoad(pendingDiff)
		if needActiveHydrate {
			pg.scheduleRepoDiskRefresh(s, activeRepo)
		}
		return activeRepo
	}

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
						if pg.domains.SidebarVisible != nil {
							_ = pg.domains.SidebarVisible.Get()
						}
						if pg.domains.RightPaneOpen != nil {
							_ = pg.domains.RightPaneOpen.Get()
						}
						if pg.domains.ActiveRightTab != nil {
							_ = pg.domains.ActiveRightTab.Get()
						}
						if pg.domains.FeedRev != nil {
							_ = pg.domains.FeedRev.Get()
						}
						if pg.domains.RightHubRev != nil {
							_ = pg.domains.RightHubRev.Get()
						}
					}
					pg.mu.Lock()
					sidebarVisible, rightPaneOpen, activeRightTab := pg.SidebarVisible, pg.RightPaneOpen, pg.ActiveRightTab
					if activeRightTab == "" {
						activeRightTab = RightTabFiles
					}
					pg.mu.Unlock()
					renderProjectsTopBar(p, s, pg, activeRepo, sidebarVisible, rightPaneOpen, activeRightTab)
				})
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
			if pg.domains != nil && pg.domains.SidebarVisible != nil {
				return pg.domains.SidebarVisible.Get()
			}
			pg.mu.Lock()
			vis := pg.SidebarVisible
			pg.mu.Unlock()
			return vis
		},
		RightPaneVisible: func() bool {
			activeRepo := syncAndHydrate()
			winW := ui.WindowWidthOf(winCtx)
			open := activeRepo != nil && pg.domains != nil && pg.domains.RightPaneOpen != nil && pg.domains.RightPaneOpen.Get()
			return !(winW > 0 && winW < 1100) && open
		},
		SidebarWidth:   pg.SidebarWidth,
		RightPaneWidth: pg.RightPaneWidth,
		RenderSidebar: func() {
			renderProjectsSidebar(p, s, pg, syncAndHydrate)
		},
		RenderMainStage: renderMainStage,
		RenderRightPane: func() {
			renderRightHubPane(p, s, pg)
		},
	})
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
	p components.Palette,
	s *shell.Shell,
	pg *Page,
	activeRepo *RepoEntry,
	sidebarVisible bool,
	rightPaneOpen bool,
	activeRightTab RightHubTab,
) {
	var sessionTitle, repoSub string
	var isWorking bool

	if activeRepo != nil {
		pg.mu.Lock()
		sessionTitle = "Antigravity"
		if sess := activeRepo.Layout.ActiveSessionPtr(); sess != nil {
			if sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
				sessionTitle = *sess.Chat.Kind.Title
			}
			isWorking = pg.SessionWorking[sess.SessionID()]
		}
		repoSub = activeRepo.Name
		if activeRepo.Branch != "" {
			repoSub += " · " + activeRepo.Branch
		}
		pg.mu.Unlock()
	} else {
		sessionTitle = locales.ProjectsProjects()
	}

	// Clean 44px Center Session Header (NO sprawling file/terminal tab strip!)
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
			// Left: optional expand-sidebar + status dot + active session title + quiet repo·branch subtitle
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0)).Children(func() {
				if !sidebarVisible {
					components.IconToggleButton("sidebar", 14, locales.ProjectsShowSidebar(), false, p).
						Label("expand-left-sidebar").
						OnClick(func() {
							pg.mu.Lock()
							pg.SidebarVisible = true
							pg.mu.Unlock()
							pg.bumpDomains(s, DomainNav)
						})
				}
				if activeRepo != nil {
					dotCol := p.Accent
					if isWorking {
						dotCol = p.Leaf
					}
					components.StatusDot(6, dotCol)
				}
				myui.Text(sessionTitle).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				if repoSub != "" {
					myui.Text(repoSub).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(400), style.TextColor(p.Faint), style.SingleLine(true))
				}
				renderTopBarDiffStatPill(p, s, pg, activeRepo)
				renderTopBarContextPctPill(p, s, pg, activeRepo)
			})

			// Right: quick jump/toggle controls for the Right Hub (文件 / 变更 / 终端 | 切换右侧面板)
			if activeRepo != nil {
				myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
					components.IconToggleButton("folder", 13.5, locales.CommonFiles(), rightPaneOpen && activeRightTab == RightTabFiles, p).
						Label("header-toggle-files").
						OnClick(func() {
							pg.scheduleRepoDiskRefresh(s, activeRepo)
							pg.switchRightHubTab(s, RightTabFiles, true)
						})

					isGitTab := activeRightTab == RightTabChanges || activeRightTab == RightTabBranches || activeRightTab == RightTabCommits
					components.IconToggleButton("diff", 13.5, locales.ProjectsGitChanges(), rightPaneOpen && isGitTab, p).
						Label("header-toggle-diff").
						OnClick(func() {
							pg.scheduleRepoDiskRefresh(s, activeRepo)
							if !rightPaneOpen || !isGitTab {
								pg.ensureRightPaneWideForSplit(680)
							}
							pg.switchRightHubTab(s, RightTabChanges, true)
						})

					components.IconToggleButton("terminal", 13.5, locales.CommonTerminal(), rightPaneOpen && activeRightTab == RightTabTerminal, p).
						Label("header-new-terminal").
						OnClick(func() {
							pg.openOrFocusRightTerminal(p, s, activeRepo)
						})

					myui.Box().Style(
						style.Width(1),
						style.Height(14),
						style.MarginX(2),
						style.Background(p.Line),
						style.NoShrink(true),
					)

					components.IconToggleButton("sidebarRight", 13.5, locales.ProjectsToggleRightPanel(), rightPaneOpen, p).
						Label("header-toggle-right-pane").
						OnClick(func() {
							pg.mu.Lock()
							pg.RightPaneOpen = !pg.RightPaneOpen
							pg.mu.Unlock()
							pg.bumpDomains(s, DomainRightHub)
						})
				})
			}
		})
}

func renderProjectSessionPane(p components.Palette, s *shell.Shell, pg *Page) {
	myui.Column().
		Label("projects-session-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
		Children(func() {
			// Real ChatPane.tsx has NO sub-toolbar above ChatFeed — feed sits directly under the primary tab strip.
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if pg.domains != nil && pg.domains.FeedRev != nil {
					_ = pg.domains.FeedRev.Get()
				}
				snap := pg.snapshotSessionPane(s)
				// Optional collapsible multi-agent SwarmPanel
				if snap.SwarmOpen && snap.Swarm != nil {
					SwarmPanel(p, s, pg, snap.ActiveSessionID, snap.Swarm)
				}
			})

			// Feed Viewport (persistent ScrollView) + Absolute Top-Right FloatingTaskHud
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
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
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
				})

			renderChatContextTelemetryDock(p, s, pg)
			ChatPromptDock(p, s, pg)
			ChatComposer(p, s, pg)
		})
}

func renderProjectsEmptyState(p components.Palette, _ *shell.Shell, _ *Page) {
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

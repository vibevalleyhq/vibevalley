package desktop

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// View builds the root reactive mygo/ui tree for the VibeValley desktop shell.
// Outer structure only remounts on opening/theme/locale switches; active routes
// and split terminals stay mounted across s.Bump() refreshes so focused inputs
// and interactive Ghostty terminals never lose focus or drop IME composition.
func (s *Shell) View() {
	// Replay any ConnReady / slice notifications that completed before MainWindow existed.
	s.FlushPendingWake()
	s.SyncChromeSignals()
	myui.Watch(func() bool {
		return myui.Current().Preferences().ReduceMotion
	}, func(reduce, _ bool) {
		design.SetSystemReduceMotion(reduce)
	})
	if s.Store != nil && s.Store.Router != nil {
		myui.Watch(s.Store.Router.Location, func(loc, _ string) {
			s.SyncLocationFromRouter(loc)
			if s.OnRouterLocation != nil {
				s.OnRouterLocation(loc)
			}
		})
	}

	type shellOuterKey struct {
		opening bool
		dark    bool
		locale  protocol.Locale
	}

	myui.DynamicOn(func() shellOuterKey {
		_ = s.ChromeRev.Get()
		connStatus := s.Store.ConnStatus.Get()
		if connStatus == bridge.ConnReady && s.OpeningVisible {
			s.OpeningVisible = false
		}
		return shellOuterKey{
			opening: s.OpeningVisible && connStatus == bridge.ConnBooting,
			dark:    s.Env.Palette.Dark,
			locale:  s.Locale,
		}
	}, func(ok shellOuterKey) {
		s.Env.BeginFrame()
		p := s.Env.Palette
		winSize := myui.Current().Size()

		myui.Shortcut(myui.Cmd, myui.KeyN, s.NewItem)
		myui.Shortcut(myui.Cmd, myui.KeyK, s.ToggleCommandPalette)
		myui.Shortcut(myui.Cmd, myui.KeyJ, s.TriggerQuickSwitcher)
		myui.Shortcut(myui.Cmd, myui.KeyI, func() { s.Navigate(string(state.RouteInbox)) })
		shellRow := myui.Row().
			Label("vibevalley-shell").
			Style(
				style.Grow(1),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Background(p.Page),
			).
			OnShortcut(myui.Cmd, myui.KeyB, func() { s.ToggleSidebar() }).
			OnShortcut(myui.Cmd, myui.KeyBackslash, func() { s.ToggleSplitPane() }).
			OnShortcut(myui.Cmd, myui.KeyComma, func() { s.Navigate(string(state.RouteSettings)) }).
			OnShortcut(myui.Cmd, myui.Key0, func() { s.Navigate(string(state.RouteDashboard)) }).
			OnShortcut(myui.Cmd, myui.Key1, func() { s.Navigate(string(state.RouteChannels)) }).
			OnShortcut(myui.Cmd, myui.Key2, func() { s.Navigate(string(state.RouteBoard)) }).
			OnShortcut(myui.Cmd, myui.Key3, func() { s.Navigate(string(state.RouteProjects)) }).
			OnShortcut(myui.Cmd, myui.Key4, func() { s.Navigate(string(state.RouteSessions)) }).
			OnShortcut(myui.Cmd, myui.Key5, func() { s.Navigate(string(state.RouteNotes)) }).
			OnShortcut(myui.Cmd, myui.Key6, func() { s.Navigate(string(state.RouteMedia)) }).
			OnShortcut(myui.Cmd, myui.Key7, func() { s.Navigate(string(state.RouteFarm)) }).
			OnShortcut(myui.Cmd, myui.Key8, func() { s.Navigate(string(state.RouteRuntimes)) }).
			OnShortcut(myui.Cmd, myui.Key9, func() { s.Navigate(string(state.RouteAgents)) }).
			OnShortcut(myui.Cmd|myui.Shift, myui.KeyV, func() { s.ToggleVoiceCall(string(s.Route)) }).
			OnShortcut(myui.Cmd|myui.Shift, myui.KeyM, func() { s.ToggleVoiceMute() }).
			OnShortcut(myui.Cmd|myui.Shift, myui.KeyPeriod, func() { s.EmergencyStopComputerAndVoiceTask() }).
			OnKey(s.handleEscapeKey)
		design.OnKeyOutsideText(shellRow, myui.Shift, myui.KeySlash, func() { s.ToggleShortcutsModal() }).
			Children(func() {
				if ok.opening {
					s.renderOpeningView(p)
					return
				}

				myui.Dynamic(func() {
					_ = s.ChromeRev.Get()
					_ = s.RouteSig.Get()
					if s.Store.Inbox != nil {
						_ = s.Store.Inbox.Get()
					}
					if s.Store.Collab != nil {
						_ = s.Store.Collab.Get()
					}
					if s.Store.Sessions != nil {
						_ = s.Store.Sessions.Get()
					}
					connStatus := s.Store.ConnStatus.Get()
					compactRail := isCompactRailWidth(readWindowWidth(winSize))
					if s.SidebarSig.Get() {
						s.renderRail(p, connStatus, compactRail)
					} else {
						s.renderCollapsedRailStrip(p)
					}
				})

				// Main content area sits directly beside the Papertrails rail with NO
				// redundant shell top bar — each view owns its own single clean 44px draggable header.
				myui.Column().Style(
					style.Grow(1), style.MinWidth(0), style.MinHeight(0),
					style.Height(style.Percent(100)),
					style.Background(p.Page),
				).Children(func() {
					s.renderComputerControl(p)
					s.renderLiveVoiceStrip(p)
					s.renderReturn(p)
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
						renderMainPane := func() {
							myui.Column().Style(
								style.Grow(1),
								style.MinWidth(0), style.MinHeight(0),
								style.Width(style.Percent(100)),
								style.Height(style.Percent(100)),
								style.Overflow(style.Clip),
							).Children(func() {
								if s.RenderMainView != nil {
									if s.ReactiveMainView {
										s.Store.Router.View(func(_ *myui.Route) {
											s.RenderMainView(s)
										})
									} else {
										myui.Dynamic(func() {
											_ = s.RouteSig.Get()
											_ = s.ChromeRev.Get()
											_ = s.Store.Rev.Get()
											s.RenderMainView(s)
										})
									}
									return
								}
								if s.RenderRouter != nil {
									s.Store.Router.View(s.RenderRouter)
									return
								}
								s.Store.Router.View(func(_ *myui.Route) {
									s.renderDefaultPlaceholder(p)
								})
							})
						}
						renderRightSplit := func() {
							myui.Column().
								Label("shell-right-split-pane").
								Style(
									style.Grow(1),
									style.MinWidth(0), style.MinHeight(0),
									style.Width(style.Percent(100)),
									style.Height(style.Percent(100)),
									style.Background(p.Side),
									style.Overflow(style.Clip),
								).Children(func() {
								if s.ReactiveMainView && s.RenderSplitPane != nil {
									s.RenderSplitPane(s)
								} else {
									myui.Dynamic(func() {
										_ = s.ChromeRev.Get()
										_ = s.Store.Rev.Get()
										if s.RenderSplitPane != nil {
											s.RenderSplitPane(s)
										} else {
											myui.Box().Style(style.Padding(16), style.MinWidth(0)).Children(func() {
												design.EllipsisText(locales.ShellSplitPane(), style.TextColor(p.Muted))
											})
										}
									})
								}
							})
						}
						myui.Watch(s.SplitPercentSig.Get, func(pct, _ float32) {
							s.syncSplitRatioFromPercent(pct)
						})
						if s.SidebarWidthSig != nil {
							myui.Watch(s.SidebarWidthSig.Get, func(w, _ float32) { s.syncSidebarWidth(w) })
						}
						if s.RightPaneWidthSig != nil {
							myui.Watch(s.RightPaneWidthSig.Get, func(w, _ float32) { s.syncRightPaneWidth(w) })
						}
						myui.DynamicOn(func() bool {
							return s.SplitSig.Get() && !shouldAutoCollapseRightPane(readWindowWidth(winSize))
						}, func(open bool) {
							if !open {
								renderMainPane()
								return
							}
							design.SplitPercent(s.SplitPercentSig, renderMainPane, renderRightSplit).
								Limits(myui.SplitLimits{FirstMin: ResponsiveMinMainReadingWidth, SecondMin: 240}).
								Reset(defaultSplitRatio * 100).
								Label("shell-split-pane")
						})
					})
					myui.DynamicOn(s.Disconnected, func(disconnected bool) {
						if disconnected {
							details := myui.NewSignal(false)
							myui.Dynamic(func() { s.renderReconnectBanner(p, details) })
						}
					})
				})

				paletteLabels := design.CommandPaletteLabels{
					Placeholder: "搜索页面、工单、频道或命令…",
					EmptyText:   "没有匹配的命令",
					ClearLabel:  locales.CommonClose(),
				}
				if ok.locale == protocol.LocaleEn {
					paletteLabels = design.CommandPaletteLabels{
						Placeholder: "Search pages, issues, channels, or commands...",
						EmptyText:   "No matching commands",
						ClearLabel:  locales.CommonClose(),
					}
				}
				design.CommandPaletteWithLabels(p, s.Env.Layers, s.PaletteState, func() []design.CommandItem {
					if s.Store.Board != nil {
						_ = s.Store.Board.Get()
					}
					if s.Store.Collab != nil {
						_ = s.Store.Collab.Get()
					}
					_ = s.RouteSig.Get()
					return s.Commands()
				}, paletteLabels)
				s.renderShortcutsModal(p)
				s.RenderClearOutbox(p)
				if s.ExtraOverlay != nil {
					s.ExtraOverlay(p)
				}
				if s.Toasts != nil {
					s.Toasts.SetLabels(design.ToastLabels{DismissLabel: locales.CommonDismiss()})
					s.Toasts.Render(p)
				}
			})
	})
}

// SetOpeningStep updates the pending boot stage without touching UI signals
// on the server goroutine. The locale is resolved at render time.
func (s *Shell) SetOpeningStep(label func() string) {
	s.mu.Lock()
	s.openingStep = label
	s.mu.Unlock()
	s.WakeFromBackground()
}

func (s *Shell) renderOpeningView(p design.Palette) {
	myui.Column().
		Label("opening-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Gap(12),
			style.Background(p.Page),
		).
		Children(func() {
			design.AgentAvatar("owner", "owner", 52, p)
			myui.Text("VibeValley").Style(
				design.FontSans(),
				style.FontSize(design.DefaultTypography.Size2XL.Size),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Ink),
			)
			myui.Dynamic(func() {
				_ = s.ChromeRev.Get()
				s.mu.RLock()
				step := s.openingStep
				s.mu.RUnlock()
				if step == nil {
					step = locales.ShellConnectingService
				}
				myui.Text(step()).Label("opening-service-step").Style(
					design.FontSans(),
					style.FontSize(design.DefaultTypography.SizeSM.Size),
					style.TextColor(p.Muted),
				)
			})
		})
}

func (s *Shell) navItemActive(it NavItem) bool {
	s.mu.RLock()
	route := s.Route
	sub := s.SubRoute
	s.mu.RUnlock()

	switch it.Route {
	case state.RouteProjects:
		return route == state.RouteProjects
	case state.RouteRuntimes:
		return route == state.RouteRuntimes || (route == state.RouteSettings && strings.HasPrefix(sub, "/runtimes"))
	case state.RouteAgents:
		return route == state.RouteAgents || (route == state.RouteSettings && strings.HasPrefix(sub, "/agents"))
	case state.RouteStory:
		return route == state.RouteStory
	case state.RouteSettings:
		return route == state.RouteSettings && !strings.HasPrefix(sub, "/runtimes") && !strings.HasPrefix(sub, "/agents")
	default:
		return route == it.Route
	}
}

func (s *Shell) navItemTitle(it NavItem) string {
	if it.LabelFn != nil {
		if translated := it.LabelFn(); translated != "" {
			return translated
		}
	}
	return it.Label
}

func (s *Shell) renderCollapsedRailStrip(p design.Palette) {
	myui.Column().
		Label("nav-rail-reopen").
		Style(
			style.Width(36),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Align(style.Center),
			style.Background(p.Rail),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Box().DragWindow().Style(
				style.Dynamic(func() style.Attr {
					topSpacer := float32(28)
					if bar := myui.Current().TitleBar().Get(); bar.Bottom+4 > topSpacer {
						topSpacer = bar.Bottom + 4
					}
					return style.Height(topSpacer)
				}),
				style.Width(style.Percent(100)),
				style.NoShrink(true),
			)
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.PaddingTop(6),
				style.Align(style.Center),
			).Children(func() {
				design.IconButton("sidebar", locales.ProjectsShowSidebar(), false, p).
					Key("nav-rail-reopen-btn").
					OnClick(func() { s.SetSidebarOpen(true) })
			})
		})
}

func (s *Shell) renderRail(p design.Palette, connStatus bridge.ConnectionStatus, compact bool) {
	railW := fullRailWidth
	if compact {
		railW = compactRailWidth
	}

	myui.Column().
		Label("nav-rail").
		Style(
			style.Width(railW),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.PaddingLeft(1),
			style.Align(style.Center),
			style.Background(p.Rail),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Top 28px (h-7) draggable window titlebar strip aligning with macOS traffic lights at (12, 11).
			myui.Box().DragWindow().Style(
				style.Dynamic(func() style.Attr {
					topSpacer := float32(28)
					if bar := myui.Current().TitleBar().Get(); bar.Bottom+4 > topSpacer {
						topSpacer = bar.Bottom + 4
					}
					return style.Height(topSpacer)
				}),
				style.Width(style.Percent(100)),
				style.NoShrink(true),
			)

			// Hero owner avatar slot ("总览") with pt-1 pb-2 matching apps/mac/ui/app/Shell.tsx:317.
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingTop(4),
				style.PaddingBottom(8),
				style.Align(style.Center),
			).Children(func() {
				s.renderRailHeroSlot(p, connStatus, compact)
			})

			s.renderRailDivider(p, 0, 0, compact)

			// Primary work & setup navigation groups (py-2, gap-1 = 4px).
			myui.Column().TrackScroll(s.ScrollState("shell:rail")).Style(
				style.Grow(1), style.Overflow(style.Scroll),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.PaddingY(8),
				style.Gap(4),
				style.Align(style.Center),
			).Children(func() {
				for _, item := range DefaultNavItems {
					if item.Group != "work" || !s.railVisible(item) {
						continue
					}
					s.renderRailNavSlot(item, s.navBadgeForRoute(item.Route), compact, p)
				}

				s.renderRailDivider(p, 4, 4, compact)

				for _, item := range DefaultNavItems {
					if (item.Group != "setup" && item.Group != "debug") || !s.railVisible(item) {
						continue
					}
					s.renderRailNavSlot(item, navBadgeInfo{}, compact, p)
				}

				if s.DebugEnabled {
					s.renderRailNavSlot(NavItem{
						Route: state.RouteDev, Path: string(state.RouteDev), Icon: "bug", Label: "DevTools",
					}, navBadgeInfo{}, compact, p)
				}
			})

			// Bottom pinned section: divider + optional update slot + Settings slot.
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingTop(8),
				style.PaddingBottom(12),
				style.Gap(4),
				style.Align(style.Center),
			).Children(func() {
				s.renderRailDivider(p, 0, 4, compact)
				s.renderRailUpdateSlot(p, compact)
				for _, item := range DefaultNavItems {
					if item.Group == "bottom" {
						s.renderRailNavSlot(item, navBadgeInfo{}, compact, p)
					}
				}
			})
		})
}

func (s *Shell) renderRailDivider(p design.Palette, marginTop, marginBottom float32, compact bool) {
	divW := float32(32)
	if compact {
		divW = 24
	}
	attrs := []style.Attr{
		style.Height(1),
		style.Width(divW),
		style.NoShrink(true),
		style.Background(p.OnRail.Alpha(0.10)),
	}
	if marginTop > 0 {
		attrs = append(attrs, style.MarginTop(marginTop))
	}
	if marginBottom > 0 {
		attrs = append(attrs, style.MarginBottom(marginBottom))
	}
	myui.Box().Style(attrs...)
}

func (s *Shell) renderRailHeroSlot(p design.Palette, connStatus bridge.ConnectionStatus, compact bool) {
	active := s.Route == state.RouteDashboard
	title := locales.WebBasePlaceDashboardLabel()
	if title == "" {
		title = locales.ShellOverview()
	}
	slotW, slotH, avSz, barTop := float32(64), float32(64), float32(40), float32(24)
	if compact {
		slotW, slotH, avSz, barTop = 40, 40, 32, 12
	}

	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Width(slotW), style.Height(slotH), style.PaddingX(2), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(2),
		style.Radius(design.DefaultRadii.LG), style.Cursor(style.CursorPointer),
	}
	textColor := p.OnRail.Alpha(0.65)
	if active {
		attrs = append(attrs, style.Background(p.RailActive))
		textColor = p.OnRail
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}

	dotColor := p.Leaf
	if connStatus == bridge.ConnFailed {
		dotColor = p.Berry
	} else if connStatus == bridge.ConnReconnecting || connStatus == bridge.ConnBooting {
		dotColor = p.Faint
	}

	myui.ButtonBase().
		Label(title).Key("rail-dashboard").
		Tooltip(s.heroTooltip(title)).
		Style(attrs...).
		OnClick(func() { s.Navigate(string(state.RouteDashboard)) }).
		Children(func() {
			if active {
				myui.Box().Style(
					style.Position(style.Absolute), style.Left(0), style.Top(barTop),
					style.Width(2), style.Height(16), style.Radius(1), style.Background(p.Accent),
				)
			}
			myui.Box().Style(style.Width(avSz), style.Height(avSz), style.NoShrink(true)).Children(func() {
				design.AgentAvatar("owner", "owner", avSz, p)
				myui.Box().Style(
					style.Position(style.Absolute), style.Right(-2), style.Bottom(-2),
					style.Width(12), style.Height(12), style.Radius(6),
					style.Background(dotColor), style.BorderWidth(2), style.BorderColor(p.Rail),
				)
			})
			if !compact {
				design.EllipsisText(
					title,
					design.FontSans(),
					style.FontSize(design.DefaultTypography.Size2XS.Size),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(textColor),
					style.MaxWidth(60),
				)
			}
		})
}

func (s *Shell) renderRailNavSlot(it NavItem, badge navBadgeInfo, compact bool, p design.Palette) {
	active := s.navItemActive(it)
	title := s.navItemTitle(it)
	targetPath := it.Path
	if targetPath == "" {
		targetPath = string(it.Route)
	}
	slotW, slotH, iconSz, barTop := float32(64), float32(50), float32(24), float32(17)
	if compact {
		slotW, slotH, iconSz, barTop = 40, 40, 20, 12
	}

	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Width(slotW), style.Height(slotH), style.PaddingX(2), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(2),
		style.Radius(design.DefaultRadii.LG), style.Cursor(style.CursorPointer),
	}
	iconColor := p.OnRail.Alpha(0.65)
	textColor := p.OnRail.Alpha(0.65)
	if active {
		attrs = append(attrs, style.Background(p.RailActive))
		iconColor = p.OnRail
		textColor = p.OnRail
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}

	slot := myui.ButtonBase().Label(title).Key("rail-" + string(it.Route))
	if compact || buildNavTooltip(title, badge) != title {
		slot.Tooltip(buildNavTooltip(title, badge))
	}
	slot.
		Style(attrs...).
		OnClick(func() { s.Navigate(targetPath) }).
		Children(func() {
			if active {
				myui.Box().Style(
					style.Position(style.Absolute), style.Left(0), style.Top(barTop),
					style.Width(2), style.Height(16), style.Radius(1), style.Background(p.Accent),
				)
			}
			design.Icon(it.Icon, iconSz, iconColor)
			if !compact {
				// VV-058: Lock rail nav label to constant Regular weight to prevent layout shift on active switch.
				design.EllipsisText(
					title,
					design.FontSans(),
					style.FontSize(design.DefaultTypography.Size2XS.Size),
					style.FontWeight(style.Weight(design.FontWeightRegular)),
					style.TextColor(textColor),
					style.MaxWidth(60),
				)
			}
			renderRailBadge(badge, compact, p)
		})
}

func (s *Shell) renderRailUpdateSlot(p design.Palette, compact bool) {
	st := s.UpdateSnapshot()
	slotW, slotH, iconSz := float32(64), float32(50), float32(20)
	if compact {
		slotW, slotH, iconSz = 40, 40, 18
	}
	switch st.Phase {
	case updater.UpdateReady:
		tip := locales.ShellUpdateReadyTooltip()
		if st.NextVersion != "" {
			tip = fmt.Sprintf("v%s · %s", st.NextVersion, tip)
		}
		myui.ButtonBase().
			Label("rail-update-ready").
			Tooltip(tip).
			Style(
				style.Direction(style.Vertical),
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.OkSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Accent.Alpha(0.32)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Accent.Alpha(0.18))),
				style.Pressed(style.Opacity(0.86)),
			).
			OnClick(func() {
				if err := s.InstallUpdateAndRestart(); err != nil {
					s.NotifyError(locales.SettingsUpdateRestartInstall(), err)
				}
				s.BumpChrome()
			}).
			Children(func() {
				design.Icon("update", iconSz, p.OkInk)
				if !compact {
					design.EllipsisText(
						locales.ShellUpdateReady(),
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(design.FontWeightRegular)),
						style.TextColor(p.OkInk),
						style.MaxWidth(60),
					)
				}
			})

	case updater.UpdateInstalling:
		myui.Column().
			Label("rail-update-installing").
			Style(
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Selected),
			).
			Children(func() {
				design.Icon("update", iconSz, p.Muted)
				if !compact {
					design.EllipsisText(
						locales.ShellUpdateInstalling(),
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(design.FontWeightRegular)),
						style.TextColor(p.Muted),
						style.MaxWidth(60),
					)
				}
			})

	case updater.UpdateManual:
		tip := locales.SettingsUpdateManualHint()
		if st.NextVersion != "" {
			tip = fmt.Sprintf("v%s · %s", st.NextVersion, tip)
		}
		myui.ButtonBase().
			Label("rail-update-manual").
			Tooltip(tip).
			Style(
				style.Direction(style.Vertical),
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.WarnSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Wheat.Alpha(0.45)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Wheat.Alpha(0.22))),
				style.Pressed(style.Opacity(0.86)),
			).
			OnClick(func() {
				s.Navigate(string(state.RouteSettings) + "/updates")
			}).
			Children(func() {
				design.Icon("update", iconSz, p.WarnInk)
				if !compact {
					design.EllipsisText(
						locales.ShellUpdateManual(),
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(design.FontWeightRegular)),
						style.TextColor(p.WarnInk),
						style.MaxWidth(60),
					)
				}
			})
	}
}

func (s *Shell) renderDefaultPlaceholder(p design.Palette) {
	myui.Box().Style(style.Grow(1), style.Padding(24)).Children(func() {
		myui.Text(routeDisplayName(s.Route)).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXL.Size),
			style.FontWeight(design.FontWeightMedium),
			style.TextColor(p.Ink),
		)
	})
}

func routeDisplayName(r state.RouteID) string {
	switch r {
	case state.RouteDashboard, state.RouteInbox:
		return "总览"
	case state.RouteBoard:
		return "工单"
	case state.RouteProjects, state.RouteSessions:
		return "项目"
	case state.RouteChannels:
		return "频道"
	case state.RouteNotes:
		return "笔记"
	case state.RouteMedia:
		return "媒体"
	case state.RouteFarm:
		return "农场"
	case state.RouteRuntimes:
		return "环境"
	case state.RouteAgents:
		return "队友"
	case state.RouteStory:
		return "组件"
	case state.RouteSettings:
		return "设置"
	case state.RouteDev:
		return "调试"
	default:
		return "VibeValley"
	}
}

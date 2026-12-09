package runtimes

import (
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Runtimes management route inside the desktop Shell.
func (st *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	snapSelected := func() ([]protocol.RuntimeInfo, string, *protocol.RuntimeInfo, bool, bool, bool) {
		ensureRuntimesLoaded(s, st, false)
		st.mu.Lock()
		defer st.mu.Unlock()
		list := slices.Clone(st.runtimes)
		selID := st.selectedID
		if selID == "" && len(list) > 0 {
			selID = list[0].Id
			st.selectedID = selID
		}
		var selected *protocol.RuntimeInfo
		for i := range list {
			if list[i].Id == selID {
				cp := list[i]
				selected = &cp
				break
			}
		}
		if selected == nil && len(list) > 0 {
			cp := list[0]
			selected = &cp
			st.selectedID = cp.Id
		}
		return list, selID, selected, st.sidebarOpen, st.inspectorOpen, st.modelPickerOpen
	}

	myui.Row().
		Label("runtimes-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.DynamicOn(func() bool {
				trackSignals(s)
				_, _, _, open, _, _ := snapSelected()
				return open
			}, func(open bool) {
				if !open {
					return
				}
				myui.Column().
					Label("runtimes-sidebar").
					Style(
						style.Width(256),
						style.NoShrink(true),
						style.MinHeight(0),
						style.Height(style.Percent(100)),
						style.Background(p.Side),
						style.BorderWidth(0, 1, 0, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Dynamic(func() {
							trackSignals(s)
							list, _, _, _, _, _ := snapSelected()
							renderRuntimesSidebarHeader(s, p, st, len(list))
						})
						myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
							s.PersistentScroll(p, "runtimes:sidebar", func() {
								trackSignals(s)
								list, selID, _, _, _, _ := snapSelected()
								renderRuntimesSidebarList(s, p, st, list, selID)
							})
						})
					})
			})
			myui.Column().
				Label("runtimes-main").
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					myui.Dynamic(func() {
						trackSignals(s)
						_, _, selected, sidebarOpen, inspectorOpen, _ := snapSelected()
						renderRuntimesDetailTopBar(s, p, st, selected, sidebarOpen, inspectorOpen)
					})
					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						s.PersistentScroll(p, "runtimes:main", func() {
							trackSignals(s)
							_, _, selected, _, _, modelPickerOpen := snapSelected()
							renderRuntimesMainBody(s, p, st, selected, modelPickerOpen)
						})
					})
				})
			myui.Dynamic(func() {
				trackSignals(s)
				_, _, selected, _, inspectorOpen, _ := snapSelected()
				if inspectorOpen && selected != nil {
					renderRuntimeInspector(s, p, st, *selected)
				}
			})
		})
}

func renderRuntimesMainBody(s *shell.Shell, p components.Palette, st *Page, selected *protocol.RuntimeInfo, modelPickerOpen bool) {
	if selected == nil {
		myui.Box().Style(style.Grow(1), style.Padding(32)).Children(func() {
			components.EmptyCard(
				locales.RuntimesNoRuntimesDetected(),
				locales.RuntimesInstallClaudeCodeCodex(),
				locales.RuntimesRecheck(),
				"",
				func() {
					ensureRuntimesLoaded(s, st, true)
					s.Bump()
				},
				p,
			)
		})
		return
	}
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(24, 32, 40, 32)).
		Children(func() {
			myui.Column().
				Label("runtime-detail").
				Style(style.Width(style.Percent(100)), style.MaxWidth(780), style.Gap(24)).
				Children(func() {
					renderRuntimeHero(s, p, st, *selected)
					renderRuntimeUnavailableDiagnostic(s, p, *selected)
					renderRuntimeAccountCard(s, p, *selected)
					renderRuntimeRunStatsCard(s, p, st, *selected)
					renderRuntimeSettingsCard(s, p, st, *selected, modelPickerOpen)
					renderRuntimeModelsCard(s, p, *selected)
				})
		})
}

func renderRuntimesSidebarHeader(s *shell.Shell, p components.Palette, st *Page, count int) {
	myui.Row().
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(10),
			style.Gap(6),
			style.Align(style.Center),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.IconButton("sidebar", locales.RuntimesToggleSidebar(), true, p).OnClick(func() {
				st.mu.Lock()
				st.sidebarOpen = false
				st.mu.Unlock()
				s.Bump()
			})
			myui.Text(locales.RuntimesRuntimes()).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13.5),
				style.FontWeight(600),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			guiui.CountPill(count, p)
			components.IconButton("refresh", locales.RuntimesRefreshAllRuntimes(), false, p).OnClick(func() {
				ensureRuntimesLoaded(s, st, true)
				s.Bump()
			})
		})
}

func renderRuntimesSidebarList(s *shell.Shell, p components.Palette, st *Page, list []protocol.RuntimeInfo, selID string) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(8, 8, 24, 8), style.Gap(2)).Children(func() {
		// Machine header ("● Local ... 本机")
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Gap(6),
			style.Align(style.Center),
		).Children(func() {
			components.StatusDot(6, p.Leaf)
			myui.Text("Local").Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(500),
				style.TextColor(p.Faint),
				style.SingleLine(true),
			)
			myui.Box().Style(
				style.Radius(999),
				style.Background(p.Hover),
				style.PaddingX(6),
				style.PaddingY(1),
			).Children(func() {
				myui.Text(locales.RuntimesLocal()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(10.5),
					style.FontWeight(400),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			})
		})

		for _, rt := range list {
			cur := rt
			active := cur.Id == selID
			rowAttrs := []style.Attr{
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Height(40),
				style.PaddingX(10),
				style.Gap(10),
				style.Align(style.Center),
				style.Radius(components.DefaultRadii.MD),
				style.Cursor(style.CursorPointer),
			}
			fg := p.Muted
			if active {
				rowAttrs = append(rowAttrs, style.Background(p.Selected))
				fg = p.Ink
			} else {
				rowAttrs = append(rowAttrs, style.Hover(style.Background(p.Hover)))
			}

			ver := runtimeVersionString(cur)
			dotColor := runtimeStatusDotColor(cur, p)

			myui.ButtonBase().
				Label("Runtime " + cur.Preset.Label).
				Style(rowAttrs...).
				OnClick(func() {
					selectRuntimeItem(st, cur)
					s.Bump()
				}).
				Children(func() {
					if active {
						myui.Box().Style(
							style.Position(style.Absolute),
							style.Left(1),
							style.Top(11),
							style.Width(2),
							style.Height(16),
							style.Radius(2),
							style.Background(p.Accent),
						)
					}
					runtimeEmblem(cur.Id, 18, p)
					myui.Text(cur.Preset.Label).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(500),
						style.TextColor(fg),
						style.SingleLine(true),
					)
					if ver != "" {
						myui.Text(ver).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					} else if cur.Installation.Status == protocol.InstallationStatusNotFound || cur.Installation.Status == protocol.InstallationStatusUnsupported {
						hint := locales.RuntimesNotFound()
						if cur.Installation.Status == protocol.InstallationStatusUnsupported {
							hint = locales.RuntimesSignInRequired()
						}
						myui.Text(hint).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(10.5),
							style.TextColor(p.WarnInk),
							style.SingleLine(true),
						)
					}
					components.StatusDot(7, dotColor)

					if cur.Quota != nil && cur.Quota.Left != nil {
						pct := float32(cur.Quota.Left.Get())
						if pct < 0 {
							pct = 0
						}
						if pct > 100 {
							pct = 100
						}
						barCol := p.Leaf
						if pct < 15 {
							barCol = p.Berry
						} else if pct < 35 {
							barCol = p.Wheat
						}
						myui.Box().Style(
							style.Position(style.Absolute),
							style.Left(10),
							style.Right(10),
							style.Bottom(2),
							style.Height(2),
							style.Radius(1),
							style.Background(p.Hover),
							style.Overflow(style.Clip),
						).Children(func() {
							myui.Box().Style(
								style.Width(style.Percent(pct)),
								style.Height(style.Percent(100)),
								style.Background(barCol),
							)
						})
					}
				})
		}
	})
}

func renderRuntimesDetailTopBar(s *shell.Shell, p components.Palette, st *Page, selected *protocol.RuntimeInfo, sidebarOpen, inspectorOpen bool) {
	myui.Row().
		Label("runtimes-detail-header").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				if !sidebarOpen {
					components.IconButton("sidebar", locales.RuntimesShowSidebar(), false, p).OnClick(func() {
						st.mu.Lock()
						st.sidebarOpen = true
						st.mu.Unlock()
						s.Bump()
					})
				}
				if selected != nil {
					runtimeEmblem(selected.Id, 18, p)
					myui.Text(selected.Preset.Label).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Row().Style(
						style.Height(20),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(999),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						components.StatusDot(6, p.Leaf)
						myui.Text("Local").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				} else {
					myui.Text(locales.RuntimesRuntimes()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
				}
			})

			myui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				components.IconButton("refresh", locales.RuntimesRecheckRuntime(), false, p).OnClick(func() {
					if selected != nil {
						refreshSingleRuntime(s, st, selected.Id)
					} else {
						ensureRuntimesLoaded(s, st, true)
					}
					s.Bump()
				})
				components.IconButton("sidebarRight", locales.RuntimesToggleInspector(), inspectorOpen, p).OnClick(func() {
					st.mu.Lock()
					st.inspectorOpen = !st.inspectorOpen
					st.mu.Unlock()
					s.Bump()
				})
			})
		})
}

func renderRuntimeHero(s *shell.Shell, p components.Palette, st *Page, rt protocol.RuntimeInfo) {
	badgeBg, badgeFg, dotCol, badgeText := runtimeHeroBadge(s, rt, p)

	myui.Row().
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Justify(style.SpaceBetween), style.Gap(16)).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Start), style.Gap(14)).Children(func() {
				myui.Box().Style(
					style.Width(42),
					style.Height(42),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(10),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					runtimeEmblem(rt.Id, 28, p)
				})
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Text(rt.Preset.Label).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(20),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						myui.Row().Style(
							style.Height(20),
							style.PaddingX(8),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(999),
							style.Background(badgeBg),
						).Children(func() {
							components.StatusDot(6, dotCol)
							myui.Text(badgeText).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(badgeFg),
								style.SingleLine(true),
							)
						})
					})
					if rt.Preset.Blurb != "" {
						myui.Text(rt.Preset.Blurb).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(400),
							style.TextColor(p.Muted),
						)
					}
				})
			})

			myui.Row().Style(style.NoShrink(true), style.PaddingTop(4), style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(locales.RuntimesEnableRuntime()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
				components.ToggleSwitch(rt.Settings.Enabled, "Toggle Runtime "+rt.Id, func() {
					next := rt.Settings
					next.Enabled = !next.Enabled
					saveRuntimeSettings(s, st, rt.Id, next)
					s.Bump()
				}, p)
			})
		})
}

func renderRuntimeAccountCard(s *shell.Shell, p components.Palette, rt protocol.RuntimeInfo) {
	renderRuntimeGroup(locales.RuntimesAccount(), "", nil, p, func() {
		if rt.Usage == nil {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				myui.Text(locales.RuntimesUnableToReadAccount()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
			return
		}
		switch rt.Usage.Status {
		case protocol.AccountUsageStatusOk:
			if rt.Usage.Ok != nil && len(rt.Usage.Ok.Windows) > 0 {
				for i, win := range rt.Usage.Ok.Windows {
					if i > 0 {
						components.Divider(p)
					}
					used := win.UsedPercent.Get()
					left := math.Max(0, math.Min(100, 100-used))
					myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(6)).Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text(win.Label).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							myui.Textf(locales.Runtimes0fUsed0fLeft(), used, left).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						})
						barCol := p.Leaf
						if left < 15 {
							barCol = p.Berry
						} else if left < 35 {
							barCol = p.Wheat
						}
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(3), style.Background(p.Hover), style.Overflow(style.Clip)).Children(func() {
							myui.Box().Style(style.Width(style.Percent(float32(left))), style.Height(style.Percent(100)), style.Background(barCol))
						})
					})
				}
				return
			}
		case protocol.AccountUsageStatusBalance:
			if rt.Usage.Balance != nil {
				myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Text(rt.Usage.Balance.Provider).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					balText := "—"
					if len(rt.Usage.Balance.Balances) > 0 {
						b := rt.Usage.Balance.Balances[0]
						balText = fmt.Sprintf("%s %.2f", b.Currency, b.Amount.Get())
					}
					components.PillBadge(balText, p)
				})
				return
			}
		case protocol.AccountUsageStatusLoginRequired:
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("warn", 14, p.WarnInk)
				myui.Text(locales.RuntimesSignInToThis()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.WarnInk),
				)
			})
			return
		}
		myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
			myui.Text(locales.RuntimesUnableToReadAccount()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.TextColor(p.Muted),
			)
		})
	})
}

func renderRuntimeRunStatsCard(s *shell.Shell, p components.Palette, st *Page, rt protocol.RuntimeInfo) {
	sessionsSlice := s.Bridge.Sessions()
	var matching []protocol.SessionView
	var totalRuns int64
	if sessionsSlice != nil {
		for _, sess := range sessionsSlice.Sessions {
			if sess.Runtime == rt.Id {
				matching = append(matching, sess)
				totalRuns += sess.Runs
			}
		}
	}

	headerAction := func() {
		myui.ButtonBase().
			Label("View All Runtime Runs").
			Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(3), style.Cursor(style.CursorPointer)).
			OnClick(func() {
				if st.OnOpenDashboardTab != nil {
					st.OnOpenDashboardTab("runs")
				}
				s.Navigate("/dashboard")
			}).
			Children(func() {
				myui.Text(locales.RuntimesViewAllRuns()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
				components.Icon("next", 11, p.Faint)
			})
	}

	renderRuntimeGroup(locales.RuntimesRecentRunStats(), "", headerAction, p, func() {
		if len(matching) == 0 {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				myui.Text(locales.RuntimesNoRecentRunsOn()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
			return
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(24)).Children(func() {
			myui.Column().Style(style.Gap(2)).Children(func() {
				myui.Text(locales.RuntimesSessions()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
				myui.Textf("%d", len(matching)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(18), style.FontWeight(500), style.TextColor(p.Ink))
			})
			myui.Column().Style(style.Gap(2)).Children(func() {
				myui.Text(locales.RuntimesTotalRuns()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
				myui.Textf("%d", totalRuns).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(18), style.FontWeight(500), style.TextColor(p.Ink))
			})
		})
	})
}

func renderRuntimeGroup(title, note string, action func(), p components.Palette, body func()) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Muted),
			)
			if action != nil {
				action()
			} else if note != "" {
				myui.Text(note).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
			}
		})
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).Children(body)
	})
}

func renderSettingLineRow(title, hint string, last bool, p components.Palette, control func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(54),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Row().Style(attrs...).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.TextColor(p.Ink),
			)
			if hint != "" {
				myui.Text(hint).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
			}
		})
		myui.Box().Style(style.NoShrink(true)).Children(control)
	})
}

// runtimeEmblem draws the Papertrails cardstock engine logo PNG when available,
// falling back cleanly to a crisp geometric brand mark.
func runtimeEmblem(runtimeID string, size float32, p components.Palette) myui.Element {
	return components.EngineLogo(runtimeID, size, p)
}

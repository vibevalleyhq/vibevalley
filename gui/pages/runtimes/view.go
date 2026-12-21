package runtimes

import (
	"fmt"
	"math"
	"net/url"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) track(s *state.App) {
	s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskOps)
	state.TrackLocal(st.ensureRev())
}

// Render mounts the Runtimes management route inside the desktop Shell.
func (st *Page) Render(s *state.App) {
	p := s.Env.Palette
	myui.Watch(func() int64 {
		if s == nil || s.Store == nil || s.Store.Sessions == nil {
			return 0
		}
		return s.Store.Sessions.Get().Seq
	}, func(_, _ int64) {
		ensureRuntimesLoaded(s, st, false)
	})
	st.mountStampWatchers(s)
	snapSelected := func() ([]protocol.RuntimeInfo, string, *protocol.RuntimeInfo, bool, bool) {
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
		return list, selID, selected, st.sidebarOpen, st.inspectorOpen
	}

	myui.Row().
		Label("runtimes-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.DynamicOn(func() bool {
				st.track(s)
				_, _, _, open, _ := snapSelected()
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
							st.track(s)
							list, _, _, _, _ := snapSelected()
							renderRuntimesSidebarHeader(s, p, st, len(list))
						})
						myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
							s.PersistentScroll(p, "runtimes:sidebar", func() {
								renderRuntimesSidebarList(s, p, st, snapSelected)
							})
						})
					})
			})
			myui.Column().
				Label("runtimes-main").
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					myui.Dynamic(func() {
						st.track(s)
						_, _, selected, sidebarOpen, inspectorOpen := snapSelected()
						renderRuntimesDetailTopBar(s, p, st, selected, sidebarOpen, inspectorOpen)
					})
					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						s.PersistentScroll(p, "runtimes:main", func() {
							renderRuntimesMainBody(s, p, st, snapSelected)
						})
					})
				})
			myui.Dynamic(func() {
				st.track(s)
				_, _, selected, _, inspectorOpen := snapSelected()
				if inspectorOpen && selected != nil {
					renderRuntimeInspector(s, p, st, *selected)
				}
			})
		})
}

type runtimeSidebarEntry struct {
	rt     protocol.RuntimeInfo
	active bool
}

type runtimesSnapFn func() ([]protocol.RuntimeInfo, string, *protocol.RuntimeInfo, bool, bool)

func renderRuntimesMainBody(s *state.App, p design.Palette, st *Page, snapSelected runtimesSnapFn) {
	selectedMemo := myui.NewMemoFunc(func() *protocol.RuntimeInfo {
		st.track(s)
		_, _, selected, _, _ := snapSelected()
		return selected
	}, nil)

	myui.Show(func() bool { return selectedMemo.Get() != nil }, func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(24, 32, 40, 32)).
			Children(func() {
				myui.Column().
					Label("runtime-detail").
					Style(style.Width(style.Percent(100)), style.MaxWidth(780), style.Gap(24)).
					Children(func() {
						myui.Dynamic(func() {
							sel := selectedMemo.Get()
							if sel == nil {
								return
							}
							renderRuntimeHero(s, p, st, *sel)
							renderRuntimeSetup(s, p, st, *sel)
							renderRuntimeUnavailableDiagnostic(s, p, *sel)
							renderRuntimeAccountCard(s, p, *sel)
						})
						myui.Dynamic(func() {
							sel := selectedMemo.Get()
							if sel == nil {
								return
							}
							renderRuntimeRunStatsCard(s, p, st, *sel)
						})
						myui.Dynamic(func() {
							sel := selectedMemo.Get()
							if sel == nil {
								return
							}
							renderRuntimeSettingsCard(s, p, st, *sel)
							renderRuntimeModelsCard(s, p, *sel)
							renderRuntimeOarSections(s, p, st, *sel)
						})
					})
			})
	}, func() {
		myui.Box().Style(style.Grow(1), style.Padding(32)).Children(func() {
			design.EmptyCard(
				locales.RuntimesNoRuntimesDetected(),
				locales.RuntimesInstallClaudeCodeCodex(),
				locales.RuntimesRecheck(),
				"",
				func() {
					ensureRuntimesLoaded(s, st, true)
					st.bump(s)
				},
				p,
			)
		})
	})
}

func renderRuntimesSidebarHeader(s *state.App, p design.Palette, st *Page, count int) {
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
			design.IconButton("sidebar", locales.RuntimesToggleSidebar(), true, p).OnClick(func() {
				st.sidebarOpen = false
				st.bump(s)
			})
			design.Text(locales.RuntimesRuntimes(), design.RoleHeading, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			design.CountPill(fmt.Sprintf("%d", count), false, p)
			design.IconButton("refresh", locales.RuntimesRefreshAllRuntimes(), false, p).OnClick(func() {
				ensureRuntimesLoaded(s, st, true)
				st.bump(s)
			})
		})
}

func renderRuntimesSidebarList(s *state.App, p design.Palette, st *Page, snapSelected runtimesSnapFn) {
	rowsMemo := myui.NewMemoFunc(func() []runtimeSidebarEntry {
		st.track(s)
		list, selID, _, _, _ := snapSelected()
		out := make([]runtimeSidebarEntry, 0, len(list))
		for _, rt := range list {
			out = append(out, runtimeSidebarEntry{
				rt:     rt,
				active: rt.Id == selID,
			})
		}
		return out
	}, nil)

	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(8, 8, 24, 8), style.Gap(2)).Children(func() {
		// Machine header ("● Local ... 本机")
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Gap(6),
			style.Align(style.Center),
		).Children(func() {
			design.StatusDot(6, p.Leaf)
			design.Text("Local", design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			myui.Box().Style(
				style.Radius(999),
				style.Background(p.Hover),
				style.PaddingX(6),
				style.PaddingY(1),
			).Children(func() {
				design.Text(locales.RuntimesLocal(), design.RoleCaption, p, style.SingleLine(true))
			})
		})

		myui.ForStore(rowsMemo, func(r runtimeSidebarEntry) string { return r.rt.Id }, func(row *myui.Store[runtimeSidebarEntry]) {
			myui.Dynamic(func() {
				entry := row.Get()
				renderRuntimeSidebarRow(s, p, st, entry.rt, entry.active)
			})
		})
	})
}

func renderRuntimeSidebarRow(s *state.App, p design.Palette, st *Page, cur protocol.RuntimeInfo, active bool) {
	rowAttrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinHeight(40),
		style.PaddingY(7),
		style.PaddingX(10),
		style.Gap(10),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.MD),
		style.Cursor(style.CursorPointer),
	}
	fg := p.Muted
	if active {
		rowAttrs = append(rowAttrs, style.Background(p.Selected))
		fg = p.Ink
	} else {
		rowAttrs = append(rowAttrs, style.Hover(style.Background(p.Hover)))
	}

	subtitle := runtimeVersionString(cur)
	subColor := p.Muted
	switch cur.Installation.Status {
	case protocol.InstallationStatusNotFound:
		subtitle, subColor = locales.RuntimesNotFound(), p.WarnInk
	case protocol.InstallationStatusUnsupported:
		subtitle, subColor = locales.RuntimesSignInRequired(), p.WarnInk
	case protocol.InstallationStatusChecking:
		subtitle = locales.RuntimesChecking()
	}
	tooltip := cur.Preset.Label
	if subtitle != "" {
		tooltip += "\n" + subtitle
	}
	dotColor := runtimeStatusDotColor(cur, p)

	myui.ButtonBase().
		Label("Runtime " + cur.Preset.Label).
		Tooltip(tooltip).
		AccessSelected(active).
		Style(rowAttrs...).
		OnClick(func() {
			selectRuntimeItem(st, cur)
			st.bump(s)
		}).
		Children(func() {
			if active {
				myui.Box().Style(
					style.Position(style.Absolute),
					style.Left(1),
					style.Top(style.Percent(25)),
					style.Width(2),
					style.Height(style.Percent(50)),
					style.Radius(2),
					style.Background(p.Accent),
				)
			}
			runtimeEmblem(cur.Id, 18, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				design.Ellipsis(cur.Preset.Label, design.RoleBody, p, style.TextColor(fg), style.Width(style.Percent(100)))
				if subtitle != "" {
					design.Ellipsis(subtitle, design.RoleCaption, p, style.TextColor(subColor), style.Width(style.Percent(100)))
				}
			})
			design.StatusDot(7, dotColor)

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

func renderRuntimesDetailTopBar(s *state.App, p design.Palette, st *Page, selected *protocol.RuntimeInfo, sidebarOpen, inspectorOpen bool) {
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
					design.IconButton("sidebar", locales.RuntimesShowSidebar(), false, p).OnClick(func() {
						st.sidebarOpen = true
						st.bump(s)
					})
				}
				if selected != nil {
					runtimeEmblem(selected.Id, 18, p)
					design.Ellipsis(selected.Preset.Label, design.RoleHeading, p, style.MinWidth(0))
					myui.Row().Style(
						style.Height(20),
						style.NoShrink(true),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(999),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						design.StatusDot(6, p.Leaf)
						design.Text("Local", design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
					})
				} else {
					design.Text(locales.RuntimesRuntimes(), design.RoleHeading, p)
				}
			})

			myui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				refreshing := selected != nil && st.isRuntimeRefreshing(selected.Id)
				refreshBtn := design.IconButton("refresh", locales.RuntimesRecheckRuntime(), refreshing, p)
				if refreshing {
					refreshBtn.Disabled(true)
				}
				refreshBtn.OnClick(func() {
					if selected != nil {
						refreshSingleRuntime(s, st, selected.Id)
					} else {
						ensureRuntimesLoaded(s, st, true)
					}
					st.bump(s)
				})
				design.IconButton("sidebarRight", locales.RuntimesToggleInspector(), inspectorOpen, p).OnClick(func() {
					st.inspectorOpen = !st.inspectorOpen
					st.bump(s)
				})
			})
		})
}

func renderRuntimeHero(s *state.App, p design.Palette, st *Page, rt protocol.RuntimeInfo) {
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
						design.Text(rt.Preset.Label, design.RoleTitle, p, style.FontWeight(design.FontWeightSemibold), style.MinWidth(0))
						myui.Row().Style(
							style.Height(20),
							style.NoShrink(true),
							style.PaddingX(8),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(999),
							style.Background(badgeBg),
						).Children(func() {
							design.StatusDot(6, dotCol)
							design.Text(badgeText, design.RoleCaption, p, style.TextColor(badgeFg), style.SingleLine(true))
						})
					})
					if version := runtimeVersionString(rt); version != "" {
						design.Ellipsis(version, design.RoleCode, p, style.Width(style.Percent(100)), style.TextColor(p.Muted))
					}
					if rt.Preset.Blurb != "" {
						design.Text(rt.Preset.Blurb, design.RoleBody, p, style.TextColor(p.Muted))
					}
				})
			})

			myui.Row().Style(style.NoShrink(true), style.PaddingTop(4), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Text(locales.RuntimesEnableRuntime(), design.RoleMuted, p, style.SingleLine(true))
				rtSig := myui.NewSignal(rt.Settings.Enabled)
				design.Switch(rtSig, "Toggle Runtime "+rt.Id, p).OnChange(func() {
					next := rt.Settings
					next.Enabled = rtSig.Peek()
					saveRuntimeSettings(s, st, rt.Id, next)
					st.bump(s)
				})
			})
		})
}

func renderRuntimeSetup(s *state.App, p design.Palette, st *Page, rt protocol.RuntimeInfo) {
	next, failed := st.failedSettings[rt.Id]
	busy := st.pendingSettings[rt.Id]
	if busy {
		design.Text(locales.SetupRuntimeSaving(), design.RoleMuted, p)
		return
	}
	if failed {
		msg := locales.SetupRuntimeSaveFailed(rt.Preset.Label)
		if rt.Settings.Enabled && !next.Enabled {
			msg = locales.SetupRuntimeDisableFailed(rt.Preset.Label)
		}
		myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
			design.Text(msg, design.RoleBody, p, style.TextColor(p.Berry)).Label("runtime-save-error-" + rt.Id)
			design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("runtime-save-retry-" + rt.Id).OnClick(func() {
				saveRuntimeSettings(s, st, rt.Id, next)
				st.bump(s)
			})
		})
	}
	if rt.Installation.Status != protocol.InstallationStatusAvailable {
		return
	}
	if !rt.Settings.Enabled {
		design.Text(locales.SetupEnableRuntime(), design.RoleMuted, p).Label("runtime-enable-hint-" + rt.Id)
		return
	}
	chatReady := s != nil && s.Store != nil && s.Store.Ops != nil && s.Store.Ops.Get().ChatProviderReady
	if (rt.Installation.Available == nil || rt.Installation.Available.Via != protocol.ViaExecutable) && !chatReady {
		design.ActionButton(locales.SetupRuntimeNeedsKey(), design.ButtonSecondary, p).Label("runtime-needs-key-" + rt.Id).OnClick(func() { s.Navigate("/settings/providers") })
		return
	}
	myui.Row().Children(func() {
		design.ActionButtonWithIcon("chat", locales.SetupStartChat(), design.ButtonPrimary, p).Label("runtime-start-chat-" + rt.Id).OnClick(func() {
			s.Navigate("/projects?runtime=" + url.QueryEscape(rt.Id))
		})
	})
}

func renderRuntimeAccountCard(s *state.App, p design.Palette, rt protocol.RuntimeInfo) {
	renderRuntimeGroup(locales.RuntimesAccount(), "", nil, p, func() {
		if rt.Usage == nil {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				design.Text(locales.RuntimesUnableToReadAccount(), design.RoleBody, p, style.TextColor(p.Muted))
			})
			return
		}
		switch rt.Usage.Status {
		case protocol.AccountUsageStatusOk:
			if rt.Usage.Ok != nil && len(rt.Usage.Ok.Windows) > 0 {
				for i, win := range rt.Usage.Ok.Windows {
					if i > 0 {
						design.Divider(p)
					}
					used := win.UsedPercent.Get()
					left := math.Max(0, math.Min(100, 100-used))
					myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(6)).Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
							design.Text(win.Label, design.RoleBody, p)
							myui.Textf(locales.Runtimes0fUsed0fLeft(), used, left).Style(
								design.FontSans(),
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
					design.Text(rt.Usage.Balance.Provider, design.RoleBody, p)
					balText := "—"
					if len(rt.Usage.Balance.Balances) > 0 {
						b := rt.Usage.Balance.Balances[0]
						balText = fmt.Sprintf("%s %.2f", b.Currency, b.Amount.Get())
					}
					design.Tag(balText, design.TagToneNeutral, p)
				})
				return
			}
		case protocol.AccountUsageStatusLoginRequired:
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 14, p.WarnInk)
				design.Text(locales.RuntimesSignInToThis(), design.RoleBody, p, style.TextColor(p.WarnInk))
			})
			return
		}
		myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
			design.Text(locales.RuntimesUnableToReadAccount(), design.RoleBody, p, style.TextColor(p.Muted))
		})
	})
}

func renderRuntimeRunStatsCard(s *state.App, p design.Palette, st *Page, rt protocol.RuntimeInfo) {
	var matching []protocol.SessionView
	var totalRuns int64
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		for _, sess := range s.Store.Sessions.Get().Sessions {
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
				s.Navigate("/dashboard/runs")
			}).
			Children(func() {
				design.Text(locales.RuntimesViewAllRuns(), design.RoleMuted, p, style.SingleLine(true))
				design.Icon("next", 11, p.Faint)
			})
	}

	renderRuntimeGroup(locales.RuntimesRecentRunStats(), "", headerAction, p, func() {
		if len(matching) == 0 {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				design.Text(locales.RuntimesNoRecentRunsOn(), design.RoleBody, p, style.TextColor(p.Muted))
			})
			return
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(24)).Children(func() {
			myui.Column().Style(style.Gap(2)).Children(func() {
				design.Text(locales.RuntimesSessions(), design.RoleMuted, p)
				myui.Textf("%d", len(matching)).Style(design.FontSans(), style.FontSize(18), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
			})
			myui.Column().Style(style.Gap(2)).Children(func() {
				design.Text(locales.RuntimesTotalRuns(), design.RoleMuted, p)
				myui.Textf("%d", totalRuns).Style(design.FontSans(), style.FontSize(18), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
			})
		})
	})
}

func renderRuntimeGroup(title, note string, action func(), p design.Palette, body func()) {
	if action == nil {
		design.SectionGroup(title, note, p, body)
		return
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Text(title, design.RoleMuted, p)
			action()
		})
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).Children(body)
	})
}

func renderSettingLineRow(title, hint string, last bool, p design.Palette, control func()) {
	design.SettingRow(title, hint, last, p, func() {
		myui.Box().Style(style.NoShrink(true)).Children(control)
	})
}

// runtimeEmblem draws the Papertrails cardstock engine logo PNG when available,
// falling back cleanly to a crisp geometric brand mark.
func runtimeEmblem(runtimeID string, size float32, p design.Palette) myui.Element {
	return design.EngineLogo(runtimeID, size, p)
}

func (st *Page) mountStampWatchers(s *state.App) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	runtimesStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Runtimes })
	myui.Watch(runtimesStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			ensureRuntimesLoaded(s, st, true)
		}
	})
	skillsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Skills })
	myui.Watch(skillsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			clear(st.oarInventory)
			st.bump(s)
		}
	})
}

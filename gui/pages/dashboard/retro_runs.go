package dashboard

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderDashboardRetro(s *shell.Shell, p components.Palette, st *Page) {
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}

	st.mu.Lock()
	win := st.retroWindow
	if win == "" {
		win = protocol.RetroWindowDays7
	}
	st.mu.Unlock()

	report := st.ResolveRetroReport(s, board, win)

	myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(20, 24, 32, 24)).Children(func() {
		myui.Column().Label("dashboard-retro-view").Style(style.Width(style.Percent(100)), style.MaxWidth(1024), style.Gap(16)).Children(func() {
			// Window Selector Bar
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(locales.DashboardDeliveryRetrospectiveCycleMetrics()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				guiui.SegmentedTabs([]guiui.LabeledSegment{
					{ID: string(protocol.RetroWindowDays7), Display: locales.Dashboard7d(), TestLabel: "Retro 7d"},
					{ID: string(protocol.RetroWindowDays14), Display: locales.Dashboard14d(), TestLabel: "Retro 14d"},
					{ID: string(protocol.RetroWindowDays30), Display: locales.Dashboard30d(), TestLabel: "Retro 30d"},
					{ID: string(protocol.RetroWindowAll), Display: locales.CommonAll(), TestLabel: "Retro All"},
				}, string(win), false, func(next string) {
					st.mu.Lock()
					st.retroWindow = protocol.RetroWindow(next)
					st.retro = nil
					st.mu.Unlock()
					s.Bump()
				}, p)
			})

			// 4 Retro KPIs
			compRate := "—"
			if report.CompletionRatePct != nil {
				compRate = fmt.Sprintf("%.1f%%", report.CompletionRatePct.Get())
			}
			cycleText := "—"
			if report.CycleTime.MedianMs != nil {
				cycleText = formatDurationCompact(*report.CycleTime.MedianMs, s)
			}
			reworkRate := "—"
			if report.ReworkRatePct != nil {
				reworkRate = fmt.Sprintf("%.1f%%", report.ReworkRatePct.Get())
			}

			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
				renderDashboardKpiCard("retro-kpi-completed", "check", locales.DashboardCompleted(), fmt.Sprintf("%d", report.CompletedCount), "ok", false, nil, p)
				renderDashboardKpiCard("retro-kpi-rate", "issues", locales.DashboardCompletionRate(), compRate, "", false, nil, p)
				renderDashboardKpiCard("retro-kpi-cycle", "clock", locales.DashboardMedianCycleTime(), cycleText, "", false, nil, p)
				renderDashboardKpiCard("retro-kpi-rework", "retry", locales.DashboardReworkRate(), reworkRate, "", report.ReworkIssueCount > 0, nil, p)
			})

			// Breakdown by Repo & Agent
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).Children(func() {
				renderRetroBreakdownCard(s, p, locales.DashboardByRepository(), report.ByRepo, locales.DashboardNoRepo())
				renderRetroBreakdownCard(s, p, locales.DashboardByTeammate(), report.ByAgent, locales.DashboardUnassigned())
			})
		})
	})
}

func renderRetroBreakdownCard(s *shell.Shell, p components.Palette, title string, buckets []protocol.RetroBreakdownBucket, emptyKeyLabel string) {
	myui.Column().Style(
		style.Grow(1),
		style.MinWidth(0),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 16, 10, 16),
			style.Align(style.Center),
			style.Gap(8),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Muted),
			)
			guiui.CountPill(len(buckets), p)
		})
		if len(buckets) == 0 {
			myui.Box().Style(style.Padding(16)).Children(func() {
				myui.Text(locales.DashboardNoIssueActivityIn()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})
			return
		}
		myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(10)).Children(func() {
			maxTotal := int64(1)
			for _, b := range buckets {
				if b.TotalCount > maxTotal {
					maxTotal = b.TotalCount
				}
			}
			for _, b := range buckets {
				name := b.Key
				if name == "" {
					name = emptyKeyLabel
				}
				pct := float32(b.CompletedCount) / float32(maxTotal) * 100
				if pct < 4 && b.TotalCount > 0 {
					pct = 8
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
						myui.Text(name).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						myui.Textf(locales.DashboardDDoneD(), b.CompletedCount, b.TotalCount).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					})
					myui.Box().Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(3), style.Background(p.Hover), style.Overflow(style.Clip)).Children(func() {
						myui.Box().Style(style.Width(style.Percent(pct)), style.Height(style.Percent(100)), style.Radius(3), style.Background(p.Leaf))
					})
				})
			}
		})
	})
}

func renderDashboardRuns(s *shell.Shell, p components.Palette, st *Page, sessionsSlice *protocol.SessionsSlice) {
	st.mu.Lock()
	filter := st.runsFilter
	if filter == "" {
		filter = "all"
	}
	st.mu.Unlock()

	filtered := make([]protocol.SessionView, 0, len(sessionsSlice.Sessions))
	for _, sess := range sessionsSlice.Sessions {
		if sess.FreeUser {
			continue
		}
		isWorking := sess.Phase.Tag == protocol.PhaseKindWorking
		if filter == "active" && !isWorking {
			continue
		}
		if filter == "ended" && isWorking {
			continue
		}
		filtered = append(filtered, sess)
	}

	myui.Column().Label("dashboard-runs-view").Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(20, 24, 32, 24)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(1024), style.Gap(14)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(locales.DashboardSessionRunHistory()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					guiui.CountPill(len(filtered), p)
				})
				guiui.SegmentedTabs([]guiui.LabeledSegment{
					{ID: "all", Display: locales.CommonAll(), TestLabel: "Runs All"},
					{ID: "active", Display: locales.CommonActive(), TestLabel: "Runs Active"},
					{ID: "ended", Display: locales.DashboardEnded(), TestLabel: "Runs Ended"},
				}, filter, false, func(next string) {
					st.mu.Lock()
					st.runsFilter = next
					st.mu.Unlock()
					s.Bump()
				}, p)
			})

			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.Radius(12),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Overflow(style.Clip),
			).Children(func() {
				if len(filtered) == 0 {
					myui.Box().Style(style.Padding(20)).Children(func() {
						myui.Text(locales.DashboardNoMatchingRunRecords()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.TextColor(p.Muted),
						)
					})
					return
				}
				for i, sess := range filtered {
					cur := sess
					if i > 0 {
						components.Divider(p)
					}
					dotCol := p.Leaf
					statusText := locales.DashboardIdle()
					switch cur.Phase.Tag {
					case protocol.PhaseKindWorking:
						dotCol = p.Water
						statusText = locales.DashboardWorking()
					case protocol.PhaseKindFailed:
						dotCol = p.Berry
						statusText = locales.DashboardFailed()
					}
					role := "worker"
					if cur.Orchestrator {
						role = "orchestrator"
					}
					myui.ButtonBase().
						Label("Run Row "+cur.Id).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(12, 16, 12, 16),
							style.Gap(12),
							style.Align(style.Center),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if st.OnSelectSession != nil {
								st.OnSelectSession(cur.Id)
							}
							s.Navigate("/sessions/" + cur.Id)
						}).
						Children(func() {
							components.StatusDot(7, dotCol)
							components.AgentAvatar(cur.Name, role, 28, p)
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									myui.Text(cur.Name).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
									components.PillBadge(cur.Runtime, p)
								})
								detail := cur.PhaseText
								if detail == "" {
									detail = fmt.Sprintf(locales.DashboardDRunsS(), cur.Runs, statusText)
								}
								myui.Text(detail).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.TextColor(p.Muted),
								)
							})
							myui.Text(statusText).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
							components.Icon("next", 13, p.Faint)
						})
				}
			})
		})
	})
}

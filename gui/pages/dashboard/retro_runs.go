package dashboard

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func renderDashboardRetro(s *shell.Shell, p design.Palette, st *Page) {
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
				design.Text(locales.DashboardDeliveryRetrospectiveCycleMetrics(), design.RoleHeading, p)
				design.SegmentedControl([]design.SegmentedOption{
					{ID: string(protocol.RetroWindowDays7), Label: locales.Dashboard7d(), TestLabel: "Retro 7d"},
					{ID: string(protocol.RetroWindowDays14), Label: locales.Dashboard14d(), TestLabel: "Retro 14d"},
					{ID: string(protocol.RetroWindowDays30), Label: locales.Dashboard30d(), TestLabel: "Retro 30d"},
					{ID: string(protocol.RetroWindowAll), Label: locales.CommonAll(), TestLabel: "Retro All"},
				}, string(win), func(next string) {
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

func renderRetroBreakdownCard(s *shell.Shell, p design.Palette, title string, buckets []protocol.RetroBreakdownBucket, emptyKeyLabel string) {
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
			design.Text(title, design.RoleMuted, p)
			design.CountPill(fmt.Sprintf("%d", len(buckets)), false, p)
		})
		if len(buckets) == 0 {
			myui.Box().Style(style.Padding(16)).Children(func() {
				design.Text(locales.DashboardNoIssueActivityIn(), design.RoleMuted, p)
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
						design.Text(name, design.RoleBody, p)
						myui.Textf(locales.DashboardDDoneD(), b.CompletedCount, b.TotalCount).Style(
							style.Font(design.DefaultTypography.Sans),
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

func renderDashboardRuns(s *shell.Shell, p design.Palette, st *Page, sessionsSlice *protocol.SessionsSlice) {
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
					design.Text(locales.DashboardSessionRunHistory(), design.RoleHeading, p)
					design.CountPill(fmt.Sprintf("%d", len(filtered)), false, p)
				})
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "all", Label: locales.CommonAll(), TestLabel: "Runs All"},
					{ID: "active", Label: locales.CommonActive(), TestLabel: "Runs Active"},
					{ID: "ended", Label: locales.DashboardEnded(), TestLabel: "Runs Ended"},
				}, filter, func(next string) {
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
						design.Text(locales.DashboardNoMatchingRunRecords(), design.RoleBody, p, style.TextColor(p.Muted))
					})
					return
				}
				for i, sess := range filtered {
					cur := sess
					if i > 0 {
						design.Divider(p)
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
							design.StatusDot(7, dotCol)
							design.AgentAvatar(cur.Name, role, 28, p)
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									design.Text(cur.Name, design.RoleBody, p)
									design.Tag(cur.Runtime, design.TagToneNeutral, p)
								})
								detail := cur.PhaseText
								if detail == "" {
									detail = fmt.Sprintf(locales.DashboardDRunsS(), cur.Runs, statusText)
								}
								design.Text(detail, design.RoleMuted, p)
							})
							design.Text(statusText, design.RoleMuted, p, style.SingleLine(true))
							design.Icon("next", 13, p.Faint)
						})
				}
			})
		})
	})
}

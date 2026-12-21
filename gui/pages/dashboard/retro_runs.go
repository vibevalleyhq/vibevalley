package dashboard

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func renderDashboardRetro(s *state.App, p design.Palette, st *Page, retroAsync *myui.Async[protocol.IssueRetroReport]) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(20, 24, 32, 24)).Children(func() {
		myui.Column().Label("dashboard-retro-view").Style(style.Width(style.Percent(100)), style.MaxWidth(1024), style.Gap(16)).Children(func() {
			// Window Selector Bar (kept mounted across async loading/error states)
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.DashboardDeliveryRetrospectiveCycleMetrics(), design.RoleHeading, p)
				myui.Dynamic(func() {
					win := st.ensureRetroWindowSig().Get()
					if win == "" {
						win = protocol.RetroWindowDays7
					}
					winOpts := []design.SegmentedOption{
						{ID: string(protocol.RetroWindowDays7), Label: locales.Dashboard7d(), TestLabel: "Retro 7d"},
						{ID: string(protocol.RetroWindowDays14), Label: locales.Dashboard14d(), TestLabel: "Retro 14d"},
						{ID: string(protocol.RetroWindowDays30), Label: locales.Dashboard30d(), TestLabel: "Retro 30d"},
						{ID: string(protocol.RetroWindowAll), Label: locales.CommonAll(), TestLabel: "Retro All"},
					}
					winSel := myui.NewSignal(max(0, slices.IndexFunc(winOpts, func(o design.SegmentedOption) bool { return o.ID == string(win) })))
					design.Segmented(winSel, winOpts, false, p).OnChange(func() {
						st.ensureRetroWindowSig().Set(protocol.RetroWindow(winOpts[winSel.Peek()].ID))
						st.retro = nil
						s.Invalidate()
					})
				})
			})

			renderDashboardAsyncSection(s, p, "retro", retroAsync, func(report protocol.IssueRetroReport) {
				renderDashboardRetroBody(s, p, report)
			})
		})
	})
}

func renderDashboardRetroBody(s *state.App, p design.Palette, report protocol.IssueRetroReport) {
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

	myui.Column().Label("dashboard-retro-body").Style(style.Width(style.Percent(100)), style.Gap(16)).Children(func() {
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
}

func renderRetroBreakdownCard(s *state.App, p design.Palette, title string, buckets []protocol.RetroBreakdownBucket, emptyKeyLabel string) {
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
							design.FontSans(),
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

type runRowEntry struct {
	session     protocol.SessionView
	showDivider bool
}

func renderDashboardRuns(s *state.App, p design.Palette, st *Page) {
	rowsMemo := myui.NewMemoFunc(func() []runRowEntry {
		sessionsSlice := sessionsSliceGet(s)
		filter := st.ensureRunsFilterSig().Get()
		if filter == "" {
			filter = "all"
		}
		out := make([]runRowEntry, 0, len(sessionsSlice.Sessions))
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
			out = append(out, runRowEntry{
				session:     sess,
				showDivider: len(out) > 0,
			})
		}
		return out
	}, nil)

	myui.Column().Label("dashboard-runs-view").Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(20, 24, 32, 24)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(1024), style.Gap(14)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					design.Text(locales.DashboardSessionRunHistory(), design.RoleHeading, p)
					myui.Dynamic(func() {
						design.CountPill(fmt.Sprintf("%d", len(rowsMemo.Get())), false, p)
					})
				})
				myui.Dynamic(func() {
					filter := st.ensureRunsFilterSig().Get()
					if filter == "" {
						filter = "all"
					}
					filterOpts := []design.SegmentedOption{
						{ID: "all", Label: locales.CommonAll(), TestLabel: "Runs All"},
						{ID: "active", Label: locales.CommonActive(), TestLabel: "Runs Active"},
						{ID: "ended", Label: locales.DashboardEnded(), TestLabel: "Runs Ended"},
					}
					filterSel := myui.NewSignal(max(0, slices.IndexFunc(filterOpts, func(o design.SegmentedOption) bool { return o.ID == filter })))
					design.Segmented(filterSel, filterOpts, false, p).OnChange(func() {
						st.ensureRunsFilterSig().Set(filterOpts[filterSel.Peek()].ID)
						s.Invalidate()
					})
				})
			})

			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.Radius(12),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Overflow(style.Clip),
			).Children(func() {
				myui.Show(func() bool { return len(rowsMemo.Get()) > 0 }, func() {
					myui.ForStore(rowsMemo, func(r runRowEntry) string { return r.session.Id }, func(row *myui.Store[runRowEntry]) {
						showDiv := row.Select(func(r *runRowEntry) bool { return r.showDivider })
						myui.Show(showDiv.Get, func() { design.Divider(p) })
						myui.Dynamic(func() {
							cur := row.Get().session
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
							sessID := cur.Id
							myui.ButtonBase().
								Label("Run Row "+sessID).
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
									s.OpenTarget(state.RouteSessions, sessID)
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
						})
					})
				}, func() {
					myui.Box().Style(style.Padding(20)).Children(func() {
						design.Text(locales.DashboardNoMatchingRunRecords(), design.RoleBody, p, style.TextColor(p.Muted))
					})
				})
			})
		})
	})
}

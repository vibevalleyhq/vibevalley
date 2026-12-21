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

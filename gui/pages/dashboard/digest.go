package dashboard

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func renderMorningDigestCard(s *state.App, p design.Palette, st *Page, digestAsync *myui.Async[protocol.MorningDigest]) {
	myui.Column().
		Label("dashboard-morning-digest").
		Style(
			style.Width(style.Percent(100)),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Card Header (kept mounted across async loading/error states so Refresh stays interactive)
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(12, 16, 12, 16),
				style.Gap(12),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					design.Text(locales.DashboardMorningDigest(), design.RoleBody, p, style.TextColor(p.Muted))
					design.Text(locales.DashboardOvernightProgressRepositoryHealth(), design.RoleMuted, p, style.TextColor(p.Faint))
				})
				myui.ButtonBase().
					Label("Refresh Digest").
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(10),
						style.Gap(5),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.digest = nil
						st.bumpDigestReload()
					}).
					Children(func() {
						design.Icon("refresh", 12, p.Muted)
						design.Text(locales.CommonRefresh(), design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
					})
			})

			// Card Body (native myui.Errored + myui.Loading + myui.IsPending)
			myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
				renderDashboardAsyncSection(s, p, "digest", digestAsync, func(digest protocol.MorningDigest) {
					renderMorningDigestBody(s, p, st, digest)
				})
			})
		})
}

func renderMorningDigestBody(s *state.App, p design.Palette, st *Page, digest protocol.MorningDigest) {
	pendingTriage := make([]protocol.BacklogTriageSuggestion, 0, len(digest.Triage))
	for _, t := range digest.Triage {
		if st.triageConfirmed[t.Id] || st.triageDismissed[t.Id] {
			continue
		}
		pendingTriage = append(pendingTriage, t)
	}

	myui.Column().Label("dashboard-morning-digest-body").Style(style.Width(style.Percent(100)), style.Gap(16)).Children(func() {
				// Part 1: Overnight Progress
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					design.Text(locales.Dashboard1OvernightProgressPending(), design.RoleBody, p)
					prog := digest.Progress
					runsSummary := fmt.Sprintf(
						locales.DashboardDRunsTotalD(),
						prog.RunsTotal, prog.RunsCompleted, prog.RunsFailed, prog.RunsInterrupted,
					)
					if prog.TokensSpent > 0 {
						runsSummary += fmt.Sprintf(" · %s tok", design.FormatCompactTokens(prog.TokensSpent))
					}
					if prog.RunsTotal > 0 || prog.TokensSpent > 0 {
						design.Text(runsSummary, design.RoleMuted, p)
					}

					if len(prog.CompletedRecent) > 0 {
						// Wrapping green-check pill chips matching dashboard-light.png (3 per row).
						myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
							limit := min(len(prog.CompletedRecent), 6)
							for i := range limit {
								ref := prog.CompletedRecent[i]
								issueID := ref.Id
								labelText := fmt.Sprintf("#%d %s", ref.Number, ref.Title)
								myui.ButtonBase().
									Label("Digest Issue "+issueID).
									Style(
										style.Direction(style.Horizontal),
										style.Height(24),
										style.MinWidth(220),
										style.MaxWidth(280),
										style.PaddingX(8),
										style.Gap(5),
										style.Align(style.Center),
										style.Radius(design.DefaultRadii.MD),
										style.Background(p.OkSoft.Alpha(0.45)),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										s.OpenTarget(state.RouteBoard, issueID)
									}).
									Children(func() {
										design.Icon("check", 11, p.Leaf)
										design.Ellipsis(labelText, design.RoleCaption, p, style.TextColor(p.Ink), style.MinWidth(0))
									})
							}
						})
					}
				})

				// Part 2: Repo Health
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.PaddingTop(12),
					style.Gap(6),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).Children(func() {
					design.Text(locales.Dashboard2RepositoryHealth(), design.RoleBody, p)
					if len(digest.RepoHealth) == 0 {
						design.Text(locales.DashboardNoRepositoryHealthData(), design.RoleMuted, p)
					} else {
						nowMs := time.Now().UnixMilli()
						myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
							for i, rh := range digest.RepoHealth {
								repoItem := rh
								if i > 0 {
									design.Divider(p)
								}
								badgeBg, badgeFg, badgeText := repoHealthBadgeStyle(s, repoItem.Status, p)
								detail := repoHealthDetailText(s, repoItem, nowMs)
								myui.ButtonBase().
									Label("Repo Health "+repoItem.Repo).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Padding(9, 6, 9, 6),
										style.Gap(10),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Radius(design.DefaultRadii.MD),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										s.Navigate("/board?repo=" + url.QueryEscape(repoItem.Repo))
									}).
									Children(func() {
										myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
											design.Text(repoItem.Repo, design.RoleBody, p, style.SingleLine(true))
											myui.Box().Style(
												style.Radius(design.DefaultRadii.SM),
												style.Background(badgeBg),
												style.PaddingX(6),
												style.PaddingY(2),
											).Children(func() {
												design.Text(badgeText, design.RoleCaption, p, style.TextColor(badgeFg), style.SingleLine(true))
											})
										})
										design.Text(detail, design.RoleMuted, p, style.SingleLine(true))
									})
							}
						})
					}
				})

				// Part 3: Confirmable Backlog Triage Suggestions (shown when present).
				if len(pendingTriage) > 0 {
					myui.Column().Style(
						style.Width(style.Percent(100)),
						style.PaddingTop(12),
						style.Gap(8),
						style.BorderWidth(1, 0, 0, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							design.Text(locales.Dashboard3BacklogTriageSuggestions(), design.RoleBody, p)
							design.CountPill(fmt.Sprintf("%d", len(pendingTriage)), false, p)
						})
						for _, item := range pendingTriage {
							sug := item
							myui.Row().Style(
								style.Width(style.Percent(100)),
								style.Padding(10, 12, 10, 12),
								style.Gap(10),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(8),
								style.Background(p.Side),
							).Children(func() {
								myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									design.Text(sug.Summary, design.RoleBody, p)
									myui.Textf("#%d %s · %s", sug.IssueNumber, sug.IssueTitle, sug.Reason).Style(
										design.FontSans(),
										style.FontSize(11.5),
										style.TextColor(p.Muted),
									)
								})
								myui.Row().Style(style.NoShrink(true), style.Gap(6)).Children(func() {
									design.ActionButton(locales.DashboardApply(), design.ButtonSecondary, p).OnClick(func() {
										if s.Bridge != nil {
											_, _ = s.Bridge.Call(context.Background(), protocol.OpIssueTriageConfirm, protocol.BacklogTriageConfirmInput{Id: sug.Id})
										}
										st.triageConfirmed[sug.Id] = true
										s.Bump()
									})
									design.ActionButton(locales.DashboardDismiss(), design.ButtonGhost, p).OnClick(func() {
										if s.Bridge != nil {
											_ = s.Bridge.CallVoid(context.Background(), protocol.OpIssueTriageDismiss, protocol.BacklogTriageDismissInput{Id: sug.Id})
										}
										st.triageDismissed[sug.Id] = true
										s.Bump()
									})
								})
							})
						}
					})
				}
			})
}

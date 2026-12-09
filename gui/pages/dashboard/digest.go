package dashboard

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderMorningDigestCard(s *shell.Shell, p components.Palette, st *Page, digest protocol.MorningDigest) {
	st.mu.Lock()
	confirmed := make(map[string]bool, len(st.triageConfirmed))
	dismissed := make(map[string]bool, len(st.triageDismissed))
	maps.Copy(confirmed, st.triageConfirmed)
	maps.Copy(dismissed, st.triageDismissed)
	st.mu.Unlock()

	pendingTriage := make([]protocol.BacklogTriageSuggestion, 0, len(digest.Triage))
	for _, t := range digest.Triage {
		if confirmed[t.Id] || dismissed[t.Id] {
			continue
		}
		pendingTriage = append(pendingTriage, t)
	}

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
			// Card Header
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
					myui.Text(locales.DashboardMorningDigest()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Muted),
					)
					myui.Text(locales.DashboardOvernightProgressRepositoryHealth()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.FontWeight(400),
						style.TextColor(p.Faint),
					)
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
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.mu.Lock()
						st.digestLoaded = false
						st.refreshCount++
						st.mu.Unlock()
						s.Bump()
					}).
					Children(func() {
						components.Icon("refresh", 12, p.Muted)
						myui.Text(locales.CommonRefresh()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
			})

			// Card Body
			myui.Column().Style(style.Width(style.Percent(100)), style.Padding(16), style.Gap(16)).Children(func() {
				// Part 1: Overnight Progress
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					myui.Text(locales.Dashboard1OvernightProgressPending()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					prog := digest.Progress
					runsSummary := fmt.Sprintf(
						locales.DashboardDRunsTotalD(),
						prog.RunsTotal, prog.RunsCompleted, prog.RunsFailed, prog.RunsInterrupted,
					)
					if prog.TokensSpent > 0 {
						runsSummary += fmt.Sprintf(" · %s tok", formatCompactTokens(prog.TokensSpent))
					}
					myui.Text(runsSummary).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
					)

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
										style.Radius(components.DefaultRadii.MD),
										style.Background(p.OkSoft.Alpha(0.45)),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if st.OnSelectIssue != nil {
											st.OnSelectIssue(issueID)
										}
										s.Navigate("/board/" + issueID)
									}).
									Children(func() {
										components.Icon("check", 11, p.Leaf)
										components.EllipsisText(labelText,
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(p.Ink),
										)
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
					myui.Text(locales.Dashboard2RepositoryHealth()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					if len(digest.RepoHealth) == 0 {
						myui.Text(locales.DashboardNoRepositoryHealthData()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					} else {
						nowMs := time.Now().UnixMilli()
						myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
							for i, rh := range digest.RepoHealth {
								repoItem := rh
								if i > 0 {
									components.Divider(p)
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
										style.Radius(components.DefaultRadii.MD),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if st.OnFilterBoardRepo != nil {
											st.OnFilterBoardRepo(repoItem.Repo)
										}
										s.Navigate("/board")
									}).
									Children(func() {
										myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
											myui.Text(repoItem.Repo).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.SingleLine(true),
											)
											myui.Box().Style(
												style.Radius(components.DefaultRadii.SM),
												style.Background(badgeBg),
												style.PaddingX(6),
												style.PaddingY(2),
											).Children(func() {
												myui.Text(badgeText).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11),
													style.FontWeight(500),
													style.TextColor(badgeFg),
													style.SingleLine(true),
												)
											})
										})
										myui.Text(detail).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(400),
											style.TextColor(p.Muted),
											style.SingleLine(true),
										)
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
							myui.Text(locales.Dashboard3BacklogTriageSuggestions()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							guiui.CountPill(len(pendingTriage), p)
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
									myui.Text(sug.Summary).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
									myui.Textf("#%d %s · %s", sug.IssueNumber, sug.IssueTitle, sug.Reason).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.TextColor(p.Muted),
									)
								})
								myui.Row().Style(style.NoShrink(true), style.Gap(6)).Children(func() {
									components.ActionButton(locales.DashboardApply(), components.ButtonSecondary, p).OnClick(func() {
										if s.Bridge != nil {
											_, _ = s.Bridge.Call(context.Background(), "issue.triage.confirm", protocol.BacklogTriageConfirmInput{Id: sug.Id})
										}
										st.mu.Lock()
										st.triageConfirmed[sug.Id] = true
										st.mu.Unlock()
										s.Bump()
									})
									components.ActionButton(locales.DashboardDismiss(), components.ButtonGhost, p).OnClick(func() {
										if s.Bridge != nil {
											_, _ = s.Bridge.Call(context.Background(), "issue.triage.dismiss", protocol.BacklogTriageDismissInput{Id: sug.Id})
										}
										st.mu.Lock()
										st.triageDismissed[sug.Id] = true
										st.mu.Unlock()
										s.Bump()
									})
								})
							})
						}
					})
				}
			})
		})
}

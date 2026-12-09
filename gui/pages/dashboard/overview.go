package dashboard

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Dashboard Overview/Retro/Runs route inside the desktop Shell.
func (st *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	readTab := func() string {
		st.mu.Lock()
		defer st.mu.Unlock()
		if strings.HasPrefix(s.SubRoute, "/retro") {
			st.tab = "retro"
		} else if strings.HasPrefix(s.SubRoute, "/runs") {
			st.tab = "runs"
		}
		if st.tab == "" {
			st.tab = "overview"
		}
		return st.tab
	}

	myui.Column().
		Label("dashboard-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSignals(s)
				sessionsSlice := s.Bridge.Sessions()
				if sessionsSlice == nil {
					sessionsSlice = &protocol.SessionsSlice{}
				}
				renderDashboardHeader(s, p, st, readTab(), countWorkingSessions(sessionsSlice.Sessions))
			})
			myui.DynamicOn(func() string { trackSignals(s); return readTab() }, func(tab string) {
				myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
					s.PersistentScroll(p, "dashboard:"+tab, func() {
						trackSignals(s)
						switch tab {
						case "retro":
							renderDashboardRetro(s, p, st)
						case "runs":
							sessionsSlice := s.Bridge.Sessions()
							if sessionsSlice == nil {
								sessionsSlice = &protocol.SessionsSlice{}
							}
							renderDashboardRuns(s, p, st, sessionsSlice)
						default:
							renderDashboardOverview(s, p, st)
						}
					})
				})
			})
		})
}

func renderDashboardHeader(s *shell.Shell, p components.Palette, st *Page, tab string, activeCount int) {
	maxW := float32(1024)
	if tab == "runs" {
		maxW = 0
	}
	myui.Row().
		Label("dashboard-header").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.Justify(style.Center),
			style.Align(style.Center),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			innerAttrs := []style.Attr{
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.PaddingX(24),
				style.Gap(12),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
			}
			if maxW > 0 {
				innerAttrs = append(innerAttrs, style.MaxWidth(maxW))
			}
			myui.Row().Style(innerAttrs...).Children(func() {
				myui.Text(locales.DashboardOverview()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)

				myui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					guiui.SegmentedTabs([]guiui.LabeledSegment{
						{ID: "overview", Display: locales.CommonOverview(), TestLabel: "Overview"},
						{ID: "retro", Display: locales.DashboardRetro(), TestLabel: "Retro"},
						{ID: "runs", Display: locales.DashboardRuns(), TestLabel: "Runs", Count: activeCount},
					}, tab, false, func(next string) {
						st.mu.Lock()
						st.tab = next
						st.mu.Unlock()
						s.SubRoute = ""
						s.Bump()
					}, p)

					// "问助手" pill button matching dashboard-light.png top-right.
					myui.ButtonBase().
						Label("Ask Assistant").
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(10),
							style.Gap(5),
							style.NoShrink(true),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover), style.BorderColor(p.LineStrong)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.OpenOrchestratorChat(s, "orchestrator")
						}).
						Children(func() {
							components.Icon("chat", 13.5, p.Muted)
							myui.Text(locales.DashboardAskAssistant()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(400),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						})
				})
			})
		})
}

func renderDashboardOverview(s *shell.Shell, p components.Palette, st *Page) {
	renderDashboardOverviewUX(s, p, st)
}

func renderDashboardKpiCard(
	label string,
	iconName string,
	title string,
	value string,
	tone string,
	alert bool,
	onClick func(),
	p components.Palette,
) {
	bg := p.Elevated
	border := p.Line
	valColor := p.Ink
	if alert || tone == "bad" {
		bg = p.BadSoft.Alpha(0.38)
		border = p.Berry.Alpha(0.42)
		valColor = p.Berry
	} else if tone == "warn" {
		bg = p.WarnSoft.Alpha(0.45)
		border = p.Wheat.Alpha(0.55)
		valColor = p.WarnInk
	} else if tone == "ok" {
		bg = p.OkSoft.Alpha(0.32)
		border = p.Leaf.Alpha(0.40)
		valColor = p.OkInk
	}

	btn := myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Vertical),
			style.Align(style.Start),
			style.Grow(1),
			style.MinWidth(0),
			style.Padding(12, 14, 12, 14),
			style.Gap(6),
			style.Radius(12),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Hover(style.BorderColor(p.LineStrong)),
			style.Cursor(style.CursorPointer),
		)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
			components.Icon(iconName, 14, p.Muted)
		})
		myui.Text(value).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(22),
			style.FontFeatures("tnum"),
			style.FontWeight(600),
			style.TextColor(valColor),
			style.SingleLine(true),
		)
	})
}

func renderDashboardPulseCard(
	st *Page,
	s *shell.Shell,
	p components.Palette,
	working []protocol.SessionView,
	board *protocol.BoardSlice,
) {
	issueMap := make(map[string]protocol.Issue, len(board.Issues))
	for _, iss := range board.Issues {
		issueMap[iss.Id] = iss
	}

	myui.Column().
		Label("dashboard-pulse-card").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(10, 16, 10, 16),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(locales.DashboardActiveRuntimesExecutionPulse()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					guiui.CountPill(len(working), p)
				})
				if len(working) > 0 {
					myui.ButtonBase().Label("Open Runs").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						st.mu.Lock()
						st.tab = "runs"
						st.mu.Unlock()
						s.Bump()
					}).Children(func() {
						myui.Text(locales.DashboardRuns()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				}
			})

			if len(working) == 0 {
				myui.Box().Style(style.Padding(18, 16, 20, 16)).Children(func() {
					myui.Text(locales.DashboardNoActiveExecutionSessions()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(400),
						style.TextColor(p.Muted),
					)
				})
				return
			}

			limit := min(len(working), 6)
			for i := range limit {
				sess := working[i]
				if i > 0 {
					components.Divider(p)
				}
				subtitle := sess.PhaseText
				if subtitle == "" && sess.Issue != nil {
					if iss, ok := issueMap[*sess.Issue]; ok {
						subtitle = fmt.Sprintf("#%d %s", iss.Number, iss.Title)
					} else {
						subtitle = *sess.Issue
					}
				}
				if subtitle == "" {
					subtitle = sess.Runtime
				}
				role := "worker"
				if sess.Orchestrator {
					role = "orchestrator"
				}
				sessID := sess.Id
				myui.ButtonBase().
					Label("Pulse Session "+sessID).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Padding(10, 16, 10, 16),
						style.Gap(10),
						style.Align(style.Center),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if st.OnSelectSession != nil {
							st.OnSelectSession(sessID)
						}
						s.Navigate("/sessions/" + sessID)
					}).
					Children(func() {
						components.AgentAvatar(sess.Name, role, 26, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(sess.Name).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							myui.Text(subtitle).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						})
						components.StatusDot(7, p.Water)
					})
			}
		})
}

func renderDashboardOverviewUX(s *shell.Shell, p components.Palette, st *Page) {
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}
	sessionsSlice := s.Bridge.Sessions()
	if sessionsSlice == nil {
		sessionsSlice = &protocol.SessionsSlice{}
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil {
		inbox = &protocol.InboxSlice{}
	}

	working := workingSessionsOf(sessionsSlice.Sessions)
	waitingCount := countWaitingInbox(inbox.Items)
	openIssues, reviewIssues := countDashboardIssues(board)
	decisions := st.buildDecisionQueue(s, board, sessionsSlice, inbox)
	digest := st.ResolveMorningDigest(s, board, sessionsSlice)
	order := ComputeSectionOrder(decisions, working)
	ux := st.ux

	greeting, greetIcon := TimeGreeting(s, time.Now())
	ctaLabel, ctaIcon := uxText(s, "新建工单", "New Issue"), "add"
	ctaHeadline := uxText(s, "当前没有阻塞项，可以按计划推进待办。", "All clear — no blockers waiting on you.")
	ctaAction := func() {
		s.Navigate("/board")
		if st.OnNewIssue != nil {
			st.OnNewIssue(s, protocol.IssueStatusTodo)
		}
	}
	if len(decisions) > 0 {
		top := decisions[0]
		switch top.Category {
		case "approval":
			ctaHeadline = uxText(s, fmt.Sprintf("有 %d 项待审批/阻塞需要你第一时间决策。", len(decisions)), fmt.Sprintf("%d urgent decision(s) waiting on your approval.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "立即处理", "Review Now"), "warn"
			ctaAction = func() { st.openDecisionTarget(s, top.Item) }
		case "mention":
			ctaHeadline = uxText(s, fmt.Sprintf("收件箱有 %d 条待处理提及与通知。", len(decisions)), fmt.Sprintf("%d unread mention(s) waiting in Inbox.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "回复 @提及", "Reply Mentions"), "mention"
			ctaAction = func() { s.Navigate("/inbox") }
		case "review":
			ctaHeadline = uxText(s, fmt.Sprintf("有 %d 条工单等待验收，点击即可进入审阅。", reviewIssues), fmt.Sprintf("%d issue(s) waiting for your review.", reviewIssues))
			ctaLabel, ctaIcon = uxText(s, "验收首条工单", "Review First Issue"), "check"
			ctaAction = func() { st.openDecisionTarget(s, top.Item) }
		default:
			ctaHeadline = uxText(s, fmt.Sprintf("共有 %d 条高优待办，可一键开工。", len(decisions)), fmt.Sprintf("%d high-priority issue(s) ready to start.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "打开看板", "Open Board"), "issues"
			ctaAction = func() { st.openDecisionTarget(s, top.Item) }
		}
	} else if len(working) > 0 {
		ctaHeadline = uxText(s, fmt.Sprintf("当前有 %d 个 Agent 会话正在执行中。", len(working)), fmt.Sprintf("%d active agent session(s) running.", len(working)))
		ctaLabel, ctaIcon = uxText(s, "查看运行脉冲", "View Active Runs"), "play"
		ctaAction = func() {
			st.mu.Lock()
			st.tab, st.runsFilter = "runs", "active"
			st.mu.Unlock()
			s.Bump()
		}
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(1024), style.Padding(20, 24, 32, 24), style.Gap(16)).Children(func() {
			myui.Row().
				Label("dashboard-context-hero").
				Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(12), style.Align(style.Center),
					style.Justify(style.SpaceBetween), style.Radius(12), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
						components.Icon(greetIcon, 18, p.Accent)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(greeting).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
							myui.Text(ctaHeadline).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted), style.SingleLine(true))
						})
					})
					components.ActionButtonWithIcon(ctaIcon, ctaLabel, components.ButtonPrimary, p).
						Label("dashboard-hero-cta").OnClick(ctaAction)
				})

			for _, section := range order {
				switch section {
				case "decisions":
					renderDashboardDecisionCard(s, p, st, decisions)
				case "secondary":
					renderDashboardSecondaryCollapsible(s, p, st, ux, working, board, waitingCount, openIssues, reviewIssues)
				case "digest":
					renderMorningDigestCard(s, p, st, digest)
				}
			}
		})
	})
}

func renderDashboardDecisionCard(s *shell.Shell, p components.Palette, st *Page, items []DecisionItem) {
	borderCol := p.Line
	if len(items) > 0 && items[0].Category == "approval" {
		borderCol = p.Berry.Alpha(0.42)
	}
	myui.Column().
		Label("dashboard-decision-card").
		Style(style.Width(style.Percent(100)), style.Radius(12), style.Background(p.Elevated),
			style.BorderWidth(1), style.BorderColor(borderCol), style.Overflow(style.Clip)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Align(style.Center),
				style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(uxText(s, "此刻需要你决策", "Needs Your Decision Now")).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.Ink), style.SingleLine(true))
					if len(items) > 0 {
						guiui.CountPill(len(items), p)
					}
				})
				if len(items) > 0 {
					myui.ButtonBase().Label("Open Inbox From Decision").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						s.Navigate("/inbox")
					}).Children(func() {
						myui.Text(locales.InboxInbox()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					})
				}
			})
			if len(items) == 0 {
				myui.Row().Style(style.Padding(16), style.Gap(10), style.Align(style.Center)).Children(func() {
					components.Icon("check", 16, p.Leaf)
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Text(locales.DashboardAllClear()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
						myui.Text(locales.DashboardReviewsAlertsAndMentions()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
					})
				})
				return
			}
			for i, it := range items {
				cur := it
				if i > 0 {
					components.Divider(p)
				}
				dotColor := p.Wheat
				if cur.Item.Tone == "bad" {
					dotColor = p.Berry
				} else if cur.Item.Tone == "info" {
					dotColor = p.Water
				}
				catLabel, catTone := decisionCategoryLabel(s, cur.Category)
				myui.ButtonBase().
					Label("Attention "+cur.Item.Title).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16),
						style.Gap(10), style.Align(style.Center), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() { st.openDecisionTarget(s, cur.Item) }).
					Children(func() {
						components.StatusDot(7, dotColor)
						components.Tag(catLabel, catTone, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(cur.Item.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
							myui.Text(cur.Item.Subtitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(400), style.TextColor(p.Muted), style.SingleLine(true))
						})
						components.Icon("open", 13, p.Faint)
					})
			}
		})
}

// #022: Secondary metrics (KPI cards + Active Pulse) cleanly foldable so overview stays focused.
func renderDashboardSecondaryCollapsible(
	s *shell.Shell, p components.Palette, st *Page, ux *dashboardUXState,
	working []protocol.SessionView, board *protocol.BoardSlice, waitingCount, openIssues, reviewIssues int,
) {
	open := ux.secondaryOpen.Peek()
	summary := fmt.Sprintf("%s %d · %s %d · %s %d · %s %d",
		locales.DashboardRunningSessions(), len(working), locales.DashboardWaitingOnYou(), waitingCount,
		locales.DashboardTodoInProgress(), openIssues, locales.DashboardInReview(), reviewIssues,
	)
	myui.Column().Label("dashboard-secondary-metrics").Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
		myui.ButtonBase().
			Label("dashboard-toggle-metrics").
			Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12),
				style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(10),
				style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
			OnClick(func() {
				ux.secondaryOpen.Set(!open)
				s.Bump()
			}).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0), style.Grow(1)).Children(func() {
					toggleIcon := "expand"
					if open {
						toggleIcon = "collapse"
					}
					components.Icon(toggleIcon, 12, p.Muted)
					myui.Text(uxText(s, "运行态指标与脉冲", "Secondary Metrics & Pulse")).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
					if !open {
						components.EllipsisText(summary, style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					}
				})
				toggleText := uxText(s, "展开", "Expand")
				if open {
					toggleText = uxText(s, "收起", "Collapse")
				}
				myui.Text(toggleText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted), style.SingleLine(true))
			})
		if !open {
			return
		}
		myui.Row().Label("dashboard-kpi-row").Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
			renderDashboardKpiCard("dashboard-kpi-working", "log", locales.DashboardRunningSessions(), fmt.Sprintf("%d", len(working)), "", false, func() {
				st.mu.Lock()
				st.tab, st.runsFilter = "runs", "active"
				st.mu.Unlock()
				s.Bump()
			}, p)
			renderDashboardKpiCard("dashboard-kpi-waiting", "chat", locales.DashboardWaitingOnYou(), fmt.Sprintf("%d", waitingCount), "", waitingCount > 0, func() {
				if waitingCount > 0 {
					s.Navigate("/inbox")
				} else {
					s.Navigate("/channels")
				}
			}, p)
			renderDashboardKpiCard("dashboard-kpi-open", "issues", locales.DashboardTodoInProgress(), fmt.Sprintf("%d", openIssues), "", false, func() {
				if st.OnSetBoardScope != nil {
					st.OnSetBoardScope("active")
				}
				s.Navigate("/board")
			}, p)
			reviewTone := ""
			if reviewIssues > 0 {
				reviewTone = "warn"
			}
			renderDashboardKpiCard("dashboard-kpi-review", "check", locales.DashboardInReview(), fmt.Sprintf("%d", reviewIssues), reviewTone, false, func() {
				if st.OnSetBoardScope != nil {
					st.OnSetBoardScope("active")
				}
				s.Navigate("/board")
			}, p)
		})
		renderDashboardPulseCard(st, s, p, working, board)
	})
}

package dashboard

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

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
				s.TrackSlices(protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskCollab | protocol.SliceMaskInbox)
				sessionsSlice := s.Bridge.Sessions()
				if sessionsSlice == nil {
					sessionsSlice = &protocol.SessionsSlice{}
				}
				renderDashboardHeader(s, p, st, readTab(), countWorkingSessions(sessionsSlice.Sessions))
			})
			myui.DynamicOn(func() string {
				s.TrackSlices(protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskCollab | protocol.SliceMaskInbox)
				return readTab()
			}, func(tab string) {
				myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
					s.PersistentScroll(p, "dashboard:"+tab, func() {
						s.TrackSlices(protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskCollab | protocol.SliceMaskInbox)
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

func renderDashboardHeader(s *shell.Shell, p design.Palette, st *Page, tab string, activeCount int) {
	maxW := float32(1024)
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
				design.Text(locales.DashboardOverview(), design.RoleHeading, p, style.SingleLine(true))

				myui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "overview", Label: locales.CommonOverview(), TestLabel: "Overview"},
						{ID: "retro", Label: locales.DashboardRetro(), TestLabel: "Retro"},
						{ID: "runs", Label: locales.DashboardRuns(), TestLabel: "Runs", Count: activeCount},
					}, tab, func(next string) {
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
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover), style.BorderColor(p.LineStrong)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if st.OnOpenChat != nil {
								st.OnOpenChat(s, "orchestrator")
							}
						}).
						Children(func() {
							design.Icon("chat", 13.5, p.Muted)
							design.Text(locales.DashboardAskAssistant(), design.RoleBody, p, style.SingleLine(true))
						})
				})
			})
		})
}

func renderDashboardOverview(s *shell.Shell, p design.Palette, st *Page) {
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
	p design.Palette,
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
			design.Text(title, design.RoleMuted, p, style.SingleLine(true))
			design.Icon(iconName, 14, p.Muted)
		})
		design.Text(value, design.RolePageTitle, p, style.TextColor(valColor), style.FontFeatures("tnum"), style.SingleLine(true))
	})
}

func renderDashboardPulseCard(
	st *Page,
	s *shell.Shell,
	p design.Palette,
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
					design.Text(locales.DashboardActiveRuntimesExecutionPulse(), design.RoleMuted, p, style.SingleLine(true))
					design.CountPill(fmt.Sprintf("%d", len(working)), false, p)
				})
				if len(working) > 0 {
					myui.ButtonBase().Label("Open Runs").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						st.mu.Lock()
						st.tab = "runs"
						st.mu.Unlock()
						s.Bump()
					}).Children(func() {
						design.Text(locales.DashboardRuns(), design.RoleMuted, p, style.SingleLine(true))
					})
				}
			})

			if len(working) == 0 {
				myui.Box().Style(style.Padding(18, 16, 20, 16)).Children(func() {
					design.Text(locales.DashboardNoActiveExecutionSessions(), design.RoleBody, p, style.TextColor(p.Muted))
				})
				return
			}

			limit := min(len(working), 6)
			for i := range limit {
				sess := working[i]
				if i > 0 {
					design.Divider(p)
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
						s.OpenTarget(shell.RouteSessions, sessID)
					}).
					Children(func() {
						design.AgentAvatar(sess.Name, role, 26, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							design.Text(sess.Name, design.RoleBody, p, style.SingleLine(true))
							design.Text(subtitle, design.RoleMuted, p, style.SingleLine(true))
						})
						design.StatusDot(7, p.Water)
					})
			}
		})
}

func renderDashboardOverviewUX(s *shell.Shell, p design.Palette, st *Page) {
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
	firstRun := len(decisions) == 0 && len(board.Issues) == 0 && board.TotalIssues == 0 && len(board.RepoHealth) == 0 &&
		len(sessionsSlice.Projects) == 0 && len(sessionsSlice.Sessions) == 0
	if firstRun {
		ctaHeadline = locales.DashboardEmptyStart()
	} else if len(decisions) > 0 {
		top := decisions[0]
		switch top.Category {
		case "failed":
			ctaHeadline = top.Item.Title
			ctaLabel, ctaIcon = uxText(s, "查看原因", "View cause"), "warn"
			ctaAction = func() { st.openOverviewDecision(s, top) }
		case "approval":
			ctaHeadline = top.Item.Title
			ctaLabel, ctaIcon = uxText(s, "查看问题", "View question"), "open"
			ctaAction = func() { st.openOverviewDecision(s, top) }
		case "mention":
			ctaHeadline = uxText(s, fmt.Sprintf("收件箱有 %d 条待处理提及与通知。", len(decisions)), fmt.Sprintf("%d unread mention(s) waiting in Inbox.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "回复 @提及", "Reply Mentions"), "mention"
			ctaAction = func() { s.Navigate("/inbox") }
		case "review":
			ctaHeadline = uxText(s, fmt.Sprintf("有 %d 条工单等待验收，点击即可进入审阅。", reviewIssues), fmt.Sprintf("%d issue(s) waiting for your review.", reviewIssues))
			ctaLabel, ctaIcon = uxText(s, "审阅变更", "Review changes"), "check"
			ctaAction = func() { st.openOverviewDecision(s, top) }
		default:
			ctaHeadline = uxText(s, fmt.Sprintf("共有 %d 条高优待办，可一键开工。", len(decisions)), fmt.Sprintf("%d high-priority issue(s) ready to start.", len(decisions)))
			ctaLabel, ctaIcon = uxText(s, "打开看板", "Open Board"), "issues"
			ctaAction = func() { st.openOverviewDecision(s, top) }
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
	} else {
		var latest int64
		for _, issue := range board.Issues {
			if issue.Id == "" || issue.CreatedAt < latest || issue.Status == protocol.IssueStatusCanceled {
				continue
			}
			latest = issue.CreatedAt
			ctaHeadline = fmt.Sprintf("#%d · %s", issue.Number, issue.Title)
			ctaLabel, ctaIcon = uxText(s, "打开最近工单", "Open recent issue"), "issues"
			ctaAction = func() { s.OpenTarget(shell.RouteBoard, string(issue.Id)) }
		}
		for _, session := range sessionsSlice.Sessions {
			if session.Id == "" || session.LastRun == nil || session.LastRun.At < latest {
				continue
			}
			latest = session.LastRun.At
			ctaHeadline = session.Name
			ctaLabel, ctaIcon = uxText(s, "查看最近运行", "View recent run"), "clock"
			ctaAction = func() { s.OpenTarget(shell.RouteSessions, session.Id) }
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
						design.Icon(greetIcon, 18, p.Accent)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							design.Text(greeting, design.RoleHeading, p)
							design.Text(ctaHeadline, design.RoleMuted, p, style.SingleLine(true))
						})
					})
					if firstRun {
						design.ActionButtonWithIcon("folder", locales.DashboardOpenFirstProject(), design.ButtonSecondary, p).
							Label("dashboard-open-project").OnClick(func() { s.Navigate("/projects") })
					}
					design.ActionButtonWithIcon(ctaIcon, ctaLabel, design.ButtonPrimary, p).
						Label("dashboard-hero-cta").OnClick(ctaAction)
				})

			for _, section := range order {
				switch section {
				case "decisions":
					if len(decisions) > 0 {
						renderDashboardDecisionCard(s, p, st, decisions, reviewIssues)
					}
				case "secondary":
					renderDashboardSecondaryCollapsible(s, p, st, ux, working, board, waitingCount, openIssues, reviewIssues)
				case "digest":
					if len(board.RepoHealth)+len(digest.RepoHealth)+len(digest.Triage) > 0 || ux.secondaryOpen.Peek() {
						renderMorningDigestCard(s, p, st, digest)
					}
				}
			}
		})
	})
}

func (st *Page) openOverviewDecision(s *shell.Shell, decision DecisionItem) {
	if decision.Category == "review" && decision.Item.TargetKind == "issue" && st.OnSetBoardScope != nil {
		st.OnSetBoardScope("review")
	}
	st.openDecisionTarget(s, decision.Item)
}

func (st *Page) openReviews(s *shell.Shell) {
	if st.OnSetBoardScope != nil {
		st.OnSetBoardScope("review")
	}
	s.Navigate("/board")
}

func renderDashboardDecisionCard(s *shell.Shell, p design.Palette, st *Page, items []DecisionItem, reviewIssues int) {
	borderCol := p.Line
	if len(items) > 0 && items[0].Category == "failed" {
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
					design.Text(uxText(s, "此刻需要你决策", "Needs Your Decision Now"), design.RoleHeading, p, style.SingleLine(true))
					if len(items) > 0 {
						design.CountPill(fmt.Sprintf("%d", len(items)), false, p)
					}
				})
				myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					if reviewIssues > 3 {
						design.ActionButton(locales.DashboardViewReviews(reviewIssues), design.ButtonSecondary, p).
							Label("dashboard-view-reviews").OnClick(func() { st.openReviews(s) })
					}
					if len(items) > 0 {
						myui.ButtonBase().Label("Open Inbox From Decision").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
							s.Navigate("/inbox")
						}).Children(func() {
							design.Text(locales.InboxInbox(), design.RoleMuted, p)
						})
					}
				})
			})
			for i, it := range items[:min(len(items), 3)] {
				cur := it
				if i > 0 {
					design.Divider(p)
				}
				dotColor := p.Wheat
				if cur.Item.Tone == "bad" {
					dotColor = p.Berry
				} else if cur.Item.Tone == "info" {
					dotColor = p.Muted
				}
				catLabel, catTone := decisionCategoryLabel(s, cur.Category)
				myui.ButtonBase().
					Label("Attention "+cur.Item.Title).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16),
						style.Gap(10), style.Align(style.Center), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() { st.openOverviewDecision(s, cur) }).
					Children(func() {
						design.StatusDot(7, dotColor)
						design.Tag(catLabel, catTone, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							design.Text(cur.Item.Title, design.RoleBody, p, style.SingleLine(true))
							design.Text(cur.Item.Subtitle, design.RoleMuted, p, style.SingleLine(true))
						})
						design.Icon("open", 13, p.Faint)
					})
			}
		})
}

// #022: Secondary metrics (KPI cards + Active Pulse) cleanly foldable so overview stays focused.
func renderDashboardSecondaryCollapsible(
	s *shell.Shell, p design.Palette, st *Page, ux *dashboardUXState,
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
					toggleIcon := "chevronRight"
					if open {
						toggleIcon = "chevronDown"
					}
					design.Icon(toggleIcon, 12, p.Muted)
					design.Text(uxText(s, "运行态指标与脉冲", "Secondary Metrics & Pulse"), design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
					if !open {
						design.Ellipsis(summary, design.RoleMuted, p)
					}
				})
				toggleText := uxText(s, "展开", "Expand")
				if open {
					toggleText = uxText(s, "收起", "Collapse")
				}
				design.Text(toggleText, design.RoleMuted, p, style.SingleLine(true))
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
			renderDashboardKpiCard("dashboard-kpi-review", "check", locales.DashboardInReview(), fmt.Sprintf("%d", reviewIssues), reviewTone, false, func() { st.openReviews(s) }, p)
		})
		renderDashboardPulseCard(st, s, p, working, board)
	})
}

package views

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func init() {
	RegisterDashboardView(renderDashboardView)
}

type dashboardViewState struct {
	tab               string // "overview" | "retro" | "runs"
	retroWindow       protocol.RetroWindow
	runsFilter        string // "all" | "active" | "ended"
	digest            *protocol.MorningDigest
	digestLoaded      bool
	digestBoardSeq    int64
	digestLoading     bool
	retro             *protocol.IssueRetroReport
	retroWindowLoaded protocol.RetroWindow
	retroBoardSeq     int64
	retroLoading      bool
	tasks             *kitcore.TaskGroup
	triageConfirmed   map[string]bool
	triageDismissed   map[string]bool
	refreshCount      int
}

var dashboardStateMu sync.Mutex

func getDashboardState(w *Workbench) *dashboardViewState {
	dashboardStateMu.Lock()
	defer dashboardStateMu.Unlock()
	if w != nil && w.dashboardState != nil {
		return w.dashboardState
	}
	st := &dashboardViewState{
		tab:             "overview",
		retroWindow:     protocol.RetroWindowDays7,
		runsFilter:      "all",
		triageConfirmed: map[string]bool{},
		triageDismissed: map[string]bool{},
	}
	if w != nil {
		w.dashboardState = st
	}
	return st
}

func renderDashboardView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := getDashboardState(w)

	dashboardStateMu.Lock()
	if strings.HasPrefix(s.SubRoute, "/retro") {
		st.tab = "retro"
	} else if strings.HasPrefix(s.SubRoute, "/runs") {
		st.tab = "runs"
	}
	tab := st.tab
	if tab == "" {
		tab = "overview"
		st.tab = tab
	}
	dashboardStateMu.Unlock()

	sessionsSlice := s.Bridge.Sessions()
	if sessionsSlice == nil {
		sessionsSlice = &protocol.SessionsSlice{}
	}
	activeCount := countWorkingSessions(sessionsSlice.Sessions)

	myui.Column().
		Label("dashboard-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Single 44px Papertrails header aligned with the 1024px manage reading column
			// matching apps/mac/ui/features/dashboard/DashboardPage.tsx & dashboard-light.png.
			renderDashboardHeader(w, s, p, tab, activeCount)

			switch tab {
			case "retro":
				renderDashboardRetro(w, s, p, st)
			case "runs":
				renderDashboardRuns(w, s, p, st, sessionsSlice)
			default:
				renderDashboardOverview(w, s, p, st)
			}
		})
}

func renderDashboardHeader(w *Workbench, s *shell.Shell, p components.Palette, tab string, activeCount int) {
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
					style.NoWrap(true),
				)

				myui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					segmentedTabs([]labeledSegment{
						{ID: "overview", Display: locales.CommonOverview(), TestLabel: "Overview"},
						{ID: "retro", Display: locales.DashboardRetro(), TestLabel: "Retro"},
						{ID: "runs", Display: locales.DashboardRuns(), TestLabel: "Runs", Count: activeCount},
					}, tab, false, func(next string) {
						st := getDashboardState(w)
						dashboardStateMu.Lock()
						st.tab = next
						dashboardStateMu.Unlock()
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
							openOrchestratorChat(w, s, "orchestrator")
						}).
						Children(func() {
							components.Icon("chat", 13.5, p.Muted)
							myui.Text(locales.DashboardAskAssistant()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(400),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						})
				})
			})
		})
}

func openOrchestratorChat(w *Workbench, s *shell.Shell, agentID string) {
	if agentID == "" {
		agentID = "orchestrator"
	}
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), "channel.direct.create", protocol.ChannelDirectCreateInput{Agent: agentID}); err == nil && len(reply.Payload) > 0 {
			var chID string
			if json.Unmarshal(reply.Payload, &chID) == nil && strings.TrimSpace(chID) != "" {
				w.mu.Lock()
				w.SelectedChannelID = strings.TrimSpace(chID)
				w.mu.Unlock()
				s.Navigate("/channels/" + strings.TrimSpace(chID))
				return
			}
		}
	}
	s.Navigate("/channels")
}

func renderDashboardOverview(w *Workbench, s *shell.Shell, p components.Palette, st *dashboardViewState) {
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
	attention := buildDashboardAttentionQueue(s, board, sessionsSlice, inbox)
	digest := resolveMorningDigest(s, st, board, sessionsSlice)

	myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
		components.ScrollContainer(p, func() {
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
				).
				Children(func() {
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.MaxWidth(1024),
							style.Padding(24, 24, 32, 24),
							style.Gap(20),
						).
						Children(func() {
							// 1. 4 KPI Metric Cards Row.
							myui.Row().
								Label("dashboard-kpi-row").
								Style(style.Width(style.Percent(100)), style.Gap(12)).
								Children(func() {
									renderDashboardKpiCard(
										"dashboard-kpi-working",
										"log",
										locales.DashboardRunningSessions(),
										fmt.Sprintf("%d", len(working)),
										"",
										false,
										func() {
											dashboardStateMu.Lock()
											st.tab = "runs"
											st.runsFilter = "active"
											dashboardStateMu.Unlock()
											s.Bump()
										},
										p,
									)
									renderDashboardKpiCard(
										"dashboard-kpi-waiting",
										"chat",
										locales.DashboardWaitingOnYou(),
										fmt.Sprintf("%d", waitingCount),
										"",
										waitingCount > 0,
										func() {
											if waitingCount > 0 {
												s.Navigate("/inbox")
											} else {
												s.Navigate("/channels")
											}
										},
										p,
									)
									renderDashboardKpiCard(
										"dashboard-kpi-open",
										"issues",
										locales.DashboardTodoInProgress(),
										fmt.Sprintf("%d", openIssues),
										"",
										false,
										func() {
											w.mu.Lock()
											w.BoardScope = "active"
											w.mu.Unlock()
											s.Navigate("/board")
										},
										p,
									)
									reviewTone := ""
									if reviewIssues > 0 {
										reviewTone = "warn"
									}
									renderDashboardKpiCard(
										"dashboard-kpi-review",
										"check",
										locales.DashboardInReview(),
										fmt.Sprintf("%d", reviewIssues),
										reviewTone,
										false,
										func() {
											w.mu.Lock()
											w.BoardScope = "active"
											w.mu.Unlock()
											s.Navigate("/board")
										},
										p,
									)
								})

							// 2. 2-Column Mid Section: Active Pulse + Attention Queue.
							myui.Row().
								Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).
								Children(func() {
									renderDashboardPulseCard(w, s, p, st, working, board)
									renderDashboardAttentionCard(w, s, p, attention)
								})

							// 3. Bottom Card: Morning Digest ("晨间简报").
							renderMorningDigestCard(w, s, p, st, digest)
						})
				})
		})
	})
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
				style.NoWrap(true),
			)
			components.Icon(iconName, 14, p.Muted)
		})
		myui.Text(value).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(22),
			style.FontWeight(600),
			style.TextColor(valColor),
			style.NoWrap(true),
		)
	})
}

func renderDashboardPulseCard(
	w *Workbench,
	s *shell.Shell,
	p components.Palette,
	st *dashboardViewState,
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
						style.NoWrap(true),
					)
					countPill(len(working), p)
				})
				if len(working) > 0 {
					myui.ButtonBase().Label("Open Runs").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						dashboardStateMu.Lock()
						st.tab = "runs"
						dashboardStateMu.Unlock()
						s.Bump()
					}).Children(func() {
						myui.Text(locales.DashboardRuns()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.NoWrap(true),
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
						w.mu.Lock()
						w.SelectedSessionID = sessID
						w.mu.Unlock()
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
								style.NoWrap(true),
							)
							myui.Text(subtitle).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						})
						components.StatusDot(7, p.Water)
					})
			}
		})
}

type dashboardAttentionItem struct {
	Key        string
	Title      string
	Subtitle   string
	Tone       string // "warn" | "bad" | "info"
	IssueID    string
	SessionID  string
	ChannelID  string
	TargetKind string // "issue" | "session" | "channel" | "inbox"
}

func buildDashboardAttentionQueue(
	s *shell.Shell,
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
) []dashboardAttentionItem {
	out := make([]dashboardAttentionItem, 0, 8)
	seenIssue := map[string]bool{}

	for _, item := range inbox.Items {
		if item.Target.Kind == protocol.InboxTargetKindChat {
			continue
		}
		if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
			seenIssue[item.Target.Issue.Id] = true
		}
		title := item.Words.Title
		if title == "" {
			title = item.Who
		}
		if title == "" {
			title = locales.DashboardWaitingOnYou2()
		}
		sub := inboxKindLabel(s, item.Kind, item.Text)
		tone := "warn"
		if item.Kind == protocol.InboxKindFix || item.Kind == protocol.InboxKindConflict || item.Kind == protocol.InboxKindInterrupted {
			tone = "bad"
		}
		att := dashboardAttentionItem{
			Key:        "inbox:" + item.Id,
			Title:      title,
			Subtitle:   sub,
			Tone:       tone,
			TargetKind: "inbox",
		}
		if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
			att.TargetKind = "issue"
			att.IssueID = item.Target.Issue.Id
		} else if item.Target.Kind == protocol.InboxTargetKindSession && item.Target.Session != nil {
			att.TargetKind = "session"
			att.SessionID = item.Target.Session.Id
		}
		out = append(out, att)
	}

	for _, sess := range sessions.Sessions {
		if sess.Phase.Tag == protocol.PhaseKindFailed {
			out = append(out, dashboardAttentionItem{
				Key:        "sess:" + sess.Id,
				Title:      sess.Name,
				Subtitle:   locales.DashboardSessionNeedsAttention(),
				Tone:       "bad",
				SessionID:  sess.Id,
				TargetKind: "session",
			})
		}
	}

	for _, iss := range board.Issues {
		if iss.Status != protocol.IssueStatusInReview || seenIssue[iss.Id] {
			continue
		}
		out = append(out, dashboardAttentionItem{
			Key:        "review:" + iss.Id,
			Title:      fmt.Sprintf("#%d %s", iss.Number, iss.Title),
			Subtitle:   locales.DashboardIssueInReview(),
			Tone:       "warn",
			IssueID:    iss.Id,
			TargetKind: "issue",
		})
	}

	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func renderDashboardAttentionCard(w *Workbench, s *shell.Shell, p components.Palette, items []dashboardAttentionItem) {
	myui.Column().
		Label("dashboard-attention-card").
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
					myui.Text(locales.DashboardNeedsAttention()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
					if len(items) > 0 {
						countPill(len(items), p)
					}
				})
			})

			if len(items) == 0 {
				myui.Row().Style(style.Padding(18, 16, 20, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
					components.Icon("check", 16, p.Leaf)
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Text(locales.DashboardAllClear()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						myui.Text(locales.DashboardReviewsAlertsAndMentions()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					})
				})
				return
			}

			for i, it := range items {
				item := it
				if i > 0 {
					components.Divider(p)
				}
				dotColor := p.Wheat
				if item.Tone == "bad" {
					dotColor = p.Berry
				} else if item.Tone == "info" {
					dotColor = p.Water
				}
				myui.ButtonBase().
					Label("Attention "+item.Title).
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
						switch item.TargetKind {
						case "issue":
							w.mu.Lock()
							w.SelectedIssueID = item.IssueID
							w.mu.Unlock()
							s.Navigate("/board/" + item.IssueID)
						case "session":
							w.mu.Lock()
							w.SelectedSessionID = item.SessionID
							w.mu.Unlock()
							s.Navigate("/sessions/" + item.SessionID)
						default:
							s.Navigate("/inbox")
						}
					}).
					Children(func() {
						components.StatusDot(7, dotColor)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(item.Title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							myui.Text(item.Subtitle).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						})
						components.Icon("open", 13, p.Faint)
					})
			}
		})
}

func (st *dashboardViewState) ensureTasksLocked() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

func resolveMorningDigest(s *shell.Shell, st *dashboardViewState, board *protocol.BoardSlice, sessions *protocol.SessionsSlice) protocol.MorningDigest {
	boardSeq := board.Seq
	dashboardStateMu.Lock()
	cached := st.digest
	loaded := st.digestLoaded && st.digestBoardSeq == boardSeq
	alreadyLoading := st.digestLoading
	if !loaded && !alreadyLoading && platform.IsAppRunning() && s.Bridge != nil {
		st.digestLoading = true
		tg := st.ensureTasksLocked()
		dashboardStateMu.Unlock()
		tg.Go("dashboard-digest", func(parentCtx context.Context) {
			ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
			reply, err := s.Bridge.Call(ctx, "issue.digest.get", protocol.IssueDigestGetInput{})
			cancel()
			dashboardStateMu.Lock()
			st.digestLoading = false
			if err == nil && len(reply.Payload) > 0 {
				var got protocol.MorningDigest
				if json.Unmarshal(reply.Payload, &got) == nil {
					st.digest = &got
					st.digestLoaded = true
					st.digestBoardSeq = boardSeq
				}
			}
			dashboardStateMu.Unlock()
			s.WakeSliceFromBackground(protocol.SliceMaskBoard)
		})
		if cached != nil {
			return *cached
		}
		return deriveMorningDigestFromSlices(board, sessions)
	}
	dashboardStateMu.Unlock()

	if loaded && cached != nil {
		return *cached
	}

	if s.Bridge != nil && !platform.IsAppRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		reply, err := s.Bridge.Call(ctx, "issue.digest.get", protocol.IssueDigestGetInput{})
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var got protocol.MorningDigest
			if json.Unmarshal(reply.Payload, &got) == nil {
				dashboardStateMu.Lock()
				st.digest = &got
				st.digestLoaded = true
				st.digestBoardSeq = boardSeq
				dashboardStateMu.Unlock()
				return got
			}
		}
	}

	derived := deriveMorningDigestFromSlices(board, sessions)
	dashboardStateMu.Lock()
	st.digest = &derived
	st.digestLoaded = true
	st.digestBoardSeq = boardSeq
	dashboardStateMu.Unlock()
	return derived
}

func deriveMorningDigestFromSlices(board *protocol.BoardSlice, sessions *protocol.SessionsSlice) protocol.MorningDigest {
	nowMs := time.Now().UnixMilli()
	var completed []protocol.DigestIssueRef
	for _, iss := range board.Issues {
		if iss.Status == protocol.IssueStatusDone {
			completed = append(completed, protocol.DigestIssueRef{
				Id:     iss.Id,
				Number: iss.Number,
				Title:  iss.Title,
			})
		}
	}
	if len(completed) > 6 {
		completed = completed[:6]
	}

	var runsTotal, runsCompleted int64
	for _, sess := range sessions.Sessions {
		runsTotal += sess.Runs
		if sess.Phase.Tag == protocol.PhaseKindResting || sess.Phase.Tag == protocol.PhaseKindDone {
			runsCompleted += sess.Runs
		}
	}

	health := slices.Clone(board.RepoHealth)
	if len(health) == 0 {
		byRepo := map[string]*protocol.RepoHealth{}
		for _, iss := range board.Issues {
			if iss.Repo == nil || strings.TrimSpace(*iss.Repo) == "" {
				continue
			}
			repoName := strings.TrimSpace(*iss.Repo)
			rh, ok := byRepo[repoName]
			if !ok {
				nowCopy := nowMs
				rh = &protocol.RepoHealth{
					Repo:         repoName,
					Status:       protocol.RepoHealthStatusOnTrack,
					LastCommitAt: &nowCopy,
					EvaluatedAt:  nowMs,
				}
				byRepo[repoName] = rh
			}
			if !iss.Status.IsClosed() {
				rh.OpenIssues++
			}
			if iss.Status == protocol.IssueStatusInProgress {
				rh.InProgressIssues++
			}
			if iss.Status == protocol.IssueStatusInReview {
				rh.InReviewIssues++
			}
		}
		for _, rh := range byRepo {
			health = append(health, *rh)
		}
		slices.SortFunc(health, func(a, b protocol.RepoHealth) int {
			return strings.Compare(a.Repo, b.Repo)
		})
	}

	return protocol.MorningDigest{
		GeneratedAt: nowMs,
		Progress: protocol.DigestProgressSummary{
			CompletedRecent: completed,
			RunsTotal:       runsTotal,
			RunsCompleted:   runsCompleted,
		},
		RepoHealth: health,
	}
}

func renderMorningDigestCard(w *Workbench, s *shell.Shell, p components.Palette, st *dashboardViewState, digest protocol.MorningDigest) {
	dashboardStateMu.Lock()
	confirmed := make(map[string]bool, len(st.triageConfirmed))
	dismissed := make(map[string]bool, len(st.triageDismissed))
	maps.Copy(confirmed, st.triageConfirmed)
	maps.Copy(dismissed, st.triageDismissed)
	dashboardStateMu.Unlock()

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
						dashboardStateMu.Lock()
						st.digestLoaded = false
						st.refreshCount++
						dashboardStateMu.Unlock()
						s.Bump()
					}).
					Children(func() {
						components.Icon("refresh", 12, p.Muted)
						myui.Text(locales.CommonRefresh()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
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
								labelText := truncateRunes(fmt.Sprintf("#%d %s", ref.Number, ref.Title), 22)
								myui.ButtonBase().
									Label("Digest Issue "+issueID).
									Style(
										style.Direction(style.Horizontal),
										style.Height(24),
										style.MinWidth(220),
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
										w.mu.Lock()
										w.SelectedIssueID = issueID
										w.mu.Unlock()
										s.Navigate("/board/" + issueID)
									}).
									Children(func() {
										components.Icon("check", 11, p.Leaf)
										myui.Text(labelText).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(p.Ink),
											style.NoWrap(true),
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
										w.mu.Lock()
										w.BoardRepoFilter = repoItem.Repo
										w.mu.Unlock()
										s.Navigate("/board")
									}).
									Children(func() {
										myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
											myui.Text(repoItem.Repo).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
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
													style.NoWrap(true),
												)
											})
										})
										myui.Text(detail).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(400),
											style.TextColor(p.Muted),
											style.NoWrap(true),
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
							countPill(len(pendingTriage), p)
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
										dashboardStateMu.Lock()
										st.triageConfirmed[sug.Id] = true
										dashboardStateMu.Unlock()
										s.Bump()
									})
									components.ActionButton(locales.DashboardDismiss(), components.ButtonGhost, p).OnClick(func() {
										if s.Bridge != nil {
											_, _ = s.Bridge.Call(context.Background(), "issue.triage.dismiss", protocol.BacklogTriageDismissInput{Id: sug.Id})
										}
										dashboardStateMu.Lock()
										st.triageDismissed[sug.Id] = true
										dashboardStateMu.Unlock()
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

func renderDashboardRetro(w *Workbench, s *shell.Shell, p components.Palette, st *dashboardViewState) {
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}

	dashboardStateMu.Lock()
	win := st.retroWindow
	if win == "" {
		win = protocol.RetroWindowDays7
	}
	dashboardStateMu.Unlock()

	report := resolveRetroReport(s, st, board, win)

	myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
		components.ScrollContainer(p, func() {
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
						segmentedTabs([]labeledSegment{
							{ID: string(protocol.RetroWindowDays7), Display: locales.Dashboard7d(), TestLabel: "Retro 7d"},
							{ID: string(protocol.RetroWindowDays14), Display: locales.Dashboard14d(), TestLabel: "Retro 14d"},
							{ID: string(protocol.RetroWindowDays30), Display: locales.Dashboard30d(), TestLabel: "Retro 30d"},
							{ID: string(protocol.RetroWindowAll), Display: locales.CommonAll(), TestLabel: "Retro All"},
						}, string(win), false, func(next string) {
							dashboardStateMu.Lock()
							st.retroWindow = protocol.RetroWindow(next)
							st.retro = nil
							dashboardStateMu.Unlock()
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
		})
	})
}

func resolveRetroReport(s *shell.Shell, st *dashboardViewState, board *protocol.BoardSlice, win protocol.RetroWindow) protocol.IssueRetroReport {
	boardSeq := board.Seq
	dashboardStateMu.Lock()
	if st.retro != nil && st.retroWindowLoaded == win && st.retroBoardSeq == boardSeq {
		out := *st.retro
		dashboardStateMu.Unlock()
		return out
	}
	cached := st.retro
	alreadyLoading := st.retroLoading
	if !alreadyLoading && platform.IsAppRunning() && s.Bridge != nil {
		st.retroLoading = true
		tg := st.ensureTasksLocked()
		dashboardStateMu.Unlock()
		wCopy := win
		tg.Go("dashboard-retro", func(parentCtx context.Context) {
			ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
			reply, err := s.Bridge.Call(ctx, "issue.retro.get", protocol.IssueRetroGetInput{Window: &wCopy})
			cancel()
			dashboardStateMu.Lock()
			st.retroLoading = false
			if err == nil && len(reply.Payload) > 0 {
				var got protocol.IssueRetroReport
				if json.Unmarshal(reply.Payload, &got) == nil {
					st.retro = &got
					st.retroWindowLoaded = win
					st.retroBoardSeq = boardSeq
				}
			}
			dashboardStateMu.Unlock()
			s.WakeSliceFromBackground(protocol.SliceMaskBoard)
		})
		if cached != nil && st.retroWindowLoaded == win {
			return *cached
		}
		return core.IssueRetro(board.Issues, win, time.Now().UnixMilli())
	}
	dashboardStateMu.Unlock()

	if s.Bridge != nil && !platform.IsAppRunning() {
		wCopy := win
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		reply, err := s.Bridge.Call(ctx, "issue.retro.get", protocol.IssueRetroGetInput{Window: &wCopy})
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var got protocol.IssueRetroReport
			if json.Unmarshal(reply.Payload, &got) == nil {
				dashboardStateMu.Lock()
				st.retro = &got
				st.retroWindowLoaded = win
				st.retroBoardSeq = boardSeq
				dashboardStateMu.Unlock()
				return got
			}
		}
	}

	computed := core.IssueRetro(board.Issues, win, time.Now().UnixMilli())
	dashboardStateMu.Lock()
	st.retro = &computed
	st.retroWindowLoaded = win
	st.retroBoardSeq = boardSeq
	dashboardStateMu.Unlock()
	return computed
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
			countPill(len(buckets), p)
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

func renderDashboardRuns(w *Workbench, s *shell.Shell, p components.Palette, st *dashboardViewState, sessionsSlice *protocol.SessionsSlice) {
	dashboardStateMu.Lock()
	filter := st.runsFilter
	if filter == "" {
		filter = "all"
	}
	dashboardStateMu.Unlock()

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

	myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
		components.ScrollContainer(p, func() {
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
							countPill(len(filtered), p)
						})
						segmentedTabs([]labeledSegment{
							{ID: "all", Display: locales.CommonAll(), TestLabel: "Runs All"},
							{ID: "active", Display: locales.CommonActive(), TestLabel: "Runs Active"},
							{ID: "ended", Display: locales.DashboardEnded(), TestLabel: "Runs Ended"},
						}, filter, false, func(next string) {
							dashboardStateMu.Lock()
							st.runsFilter = next
							dashboardStateMu.Unlock()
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
									w.mu.Lock()
									w.SelectedSessionID = cur.Id
									w.mu.Unlock()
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
										style.NoWrap(true),
									)
									components.Icon("next", 13, p.Faint)
								})
						}
					})
				})
			})
		})
	})
}

func countWorkingSessions(sessions []protocol.SessionView) int {
	n := 0
	for _, sess := range sessions {
		if !sess.FreeUser && sess.Phase.Tag == protocol.PhaseKindWorking {
			n++
		}
	}
	return n
}

func workingSessionsOf(sessions []protocol.SessionView) []protocol.SessionView {
	out := make([]protocol.SessionView, 0)
	for _, sess := range sessions {
		if !sess.FreeUser && sess.Phase.Tag == protocol.PhaseKindWorking {
			out = append(out, sess)
		}
	}
	return out
}

func countWaitingInbox(items []protocol.InboxItem) int {
	n := 0
	for _, it := range items {
		if it.Kind == protocol.InboxKindAsk || it.Kind == protocol.InboxKindCronAsk || it.Kind == protocol.InboxKindMention {
			n++
		}
	}
	return n
}

func countDashboardIssues(board *protocol.BoardSlice) (openCount int, reviewCount int) {
	lc := board.BoardSummary.LaneCounts
	if lc.Todo+lc.InProgress+lc.InReview+lc.Backlog+lc.Done+lc.Canceled > 0 {
		return int(lc.Todo + lc.InProgress), int(lc.InReview)
	}
	for _, iss := range board.Issues {
		switch iss.Status {
		case protocol.IssueStatusTodo, protocol.IssueStatusInProgress:
			openCount++
		case protocol.IssueStatusInReview:
			reviewCount++
		}
	}
	return openCount, reviewCount
}

func repoHealthBadgeStyle(s *shell.Shell, status protocol.RepoHealthStatus, p components.Palette) (bg, fg style.Color, text string) {
	switch status {
	case protocol.RepoHealthStatusAtRisk:
		return p.WarnSoft, p.WarnInk, locales.DashboardAtRisk()
	case protocol.RepoHealthStatusOffTrack:
		return p.BadSoft, p.Berry, locales.DashboardOffTrack()
	default:
		return p.OkSoft, p.OkInk, locales.DashboardOnTrack()
	}
}

func repoHealthDetailText(s *shell.Shell, rh protocol.RepoHealth, nowMs int64) string {
	if rh.Status != protocol.RepoHealthStatusOnTrack && len(rh.Reasons) > 0 {
		parts := make([]string, 0, len(rh.Reasons))
		for _, r := range rh.Reasons {
			parts = append(parts, repoHealthReasonLabel(s, r))
		}
		return strings.Join(parts, "、")
	}
	if rh.LastCommitAt != nil && *rh.LastCommitAt > 0 {
		return locales.DashboardLastCommit() + relativeAgoText(s, *rh.LastCommitAt, nowMs)
	}
	return fmt.Sprintf(locales.DashboardDActiveDIn(), rh.InProgressIssues, rh.InReviewIssues)
}

func repoHealthReasonLabel(s *shell.Shell, r protocol.RepoHealthReason) string {
	switch r {
	case protocol.RepoHealthReasonBlockedIssues:
		return locales.DashboardHasBlockedIssues()
	case protocol.RepoHealthReasonOverdueIssues:
		return locales.DashboardHasOverdueIssues()
	case protocol.RepoHealthReasonStuckIssues:
		return locales.DashboardHasStuckIssues()
	case protocol.RepoHealthReasonFailedChecks:
		return locales.DashboardHasFailedChecks()
	case protocol.RepoHealthReasonAskingUser:
		return locales.DashboardWaitingOnResponse()
	case protocol.RepoHealthReasonNoActiveProgress:
		return locales.DashboardNoActiveProgress()
	case protocol.RepoHealthReasonStaleActivity:
		return locales.DashboardStaleActivity()
	default:
		return locales.DashboardOnTrack()
	}
}

func relativeAgoText(s *shell.Shell, tsMs, nowMs int64) string {
	diff := nowMs - tsMs
	if diff < 60_000 {
		return locales.DashboardJustNow()
	}
	mins := diff / 60_000
	if mins < 60 {
		return fmt.Sprintf(locales.DashboardDmAgo(), mins)
	}
	hours := mins / 60
	if hours < 24 {
		return fmt.Sprintf(locales.DashboardDhAgo(), hours)
	}
	days := hours / 24
	return fmt.Sprintf(locales.DashboardDdAgo(), days)
}

func formatCompactTokens(tokens int64) string {
	if tokens >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000)
	}
	if tokens >= 1_000 {
		return fmt.Sprintf("%.1fk", float64(tokens)/1_000)
	}
	return fmt.Sprintf("%d", tokens)
}

func formatDurationCompact(ms int64, s *shell.Shell) string {
	if ms < 60_000 {
		return fmt.Sprintf(locales.DashboardDs(), max(1, ms/1000))
	}
	mins := ms / 60_000
	if mins < 60 {
		return fmt.Sprintf(locales.DashboardDm(), mins)
	}
	hours := float64(ms) / 3_600_000.0
	return fmt.Sprintf(locales.Dashboard1fh(), hours)
}

func truncateRunes(text string, limit int) string {
	rs := []rune(text)
	if len(rs) <= limit || limit <= 1 {
		return text
	}
	return string(rs[:limit-1]) + "..."
}

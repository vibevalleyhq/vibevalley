package views

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

var (
	inboxReadMu sync.Mutex
	inboxReadBy = map[*Workbench]map[string]bool{}
)

func inboxReadSet(w *Workbench) map[string]bool {
	inboxReadMu.Lock()
	defer inboxReadMu.Unlock()
	m, ok := inboxReadBy[w]
	if !ok {
		m = make(map[string]bool)
		inboxReadBy[w] = m
	}
	return m
}

func isInboxItemRead(w *Workbench, id string) bool {
	inboxReadMu.Lock()
	defer inboxReadMu.Unlock()
	return inboxReadBy[w][id]
}

type inboxBatchPayload struct {
	Ids []string `json:"ids"`
}

// MarkAllInboxRead marks all non-archived inbox items read locally and notifies Bridge.CallOptimistic.
func (w *Workbench) MarkAllInboxRead(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil {
		return
	}
	w.mu.RLock()
	archived := make(map[string]bool, len(w.InboxArchived))
	maps.Copy(archived, w.InboxArchived)
	w.mu.RUnlock()

	var ids []string
	inboxReadMu.Lock()
	readSet, ok := inboxReadBy[w]
	if !ok {
		readSet = make(map[string]bool)
		inboxReadBy[w] = readSet
	}
	for _, item := range inbox.Items {
		if archived[item.Id] {
			continue
		}
		readSet[item.Id] = true
		ids = append(ids, item.Id)
	}
	inboxReadMu.Unlock()

	if len(ids) > 0 {
		w.mu.Lock()
		w.NextLocalMsgSeq++
		seq := w.NextLocalMsgSeq
		w.mu.Unlock()
		_, _ = s.Bridge.CallOptimistic(
			context.Background(),
			protocol.SliceKindInbox,
			fmt.Sprintf("inbox:read-all:%d", seq),
			"Mark all inbox read",
			"inbox.markRead",
			inboxBatchPayload{Ids: ids},
		)
	}
	s.Bump()
}

// ArchiveAllInbox archives all visible inbox items in w.InboxArchived.
func (w *Workbench) ArchiveAllInbox(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil {
		return
	}
	w.mu.Lock()
	if w.InboxArchived == nil {
		w.InboxArchived = make(map[string]bool)
	}
	for _, item := range inbox.Items {
		w.InboxArchived[item.Id] = true
	}
	w.mu.Unlock()
	s.Bump()
}

func (w *Workbench) navigateInboxTarget(s *shell.Shell, item protocol.InboxItem) {
	inboxReadSet(w)
	inboxReadMu.Lock()
	inboxReadBy[w][item.Id] = true
	inboxReadMu.Unlock()

	switch item.Target.Kind {
	case protocol.InboxTargetKindIssue:
		if item.Target.Issue != nil {
			w.mu.Lock()
			w.SelectedIssueID = item.Target.Issue.Id
			w.mu.Unlock()
			s.Navigate("/board/" + item.Target.Issue.Id)
			return
		}
		s.Navigate("/board")
	case protocol.InboxTargetKindChat:
		if item.Target.Chat != nil {
			w.mu.Lock()
			w.SelectedChannelID = item.Target.Chat.Channel
			w.mu.Unlock()
			s.Navigate("/channels/" + item.Target.Chat.Channel)
			return
		}
		s.Navigate("/channels")
	case protocol.InboxTargetKindSession:
		if item.Target.Session != nil {
			w.mu.Lock()
			w.SelectedSessionID = item.Target.Session.Id
			w.mu.Unlock()
			s.Navigate("/sessions/" + item.Target.Session.Id)
			return
		}
		s.Navigate("/sessions")
	case protocol.InboxTargetKindRuntime:
		if item.Target.Runtime != nil && item.Target.Runtime.SessionId != nil && *item.Target.Runtime.SessionId != "" {
			w.mu.Lock()
			w.SelectedSessionID = *item.Target.Runtime.SessionId
			w.mu.Unlock()
			s.Navigate("/sessions/" + *item.Target.Runtime.SessionId)
			return
		}
		s.Navigate("/sessions")
	default:
		s.Navigate("/board")
	}
}

func (w *Workbench) renderInboxView(s *shell.Shell) {
	p := s.Env.Palette
	inbox := s.Bridge.Inbox()
	if inbox == nil {
		inbox = &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}

	w.mu.RLock()
	filter := w.InboxFilter
	archived := make(map[string]bool, len(w.InboxArchived))
	maps.Copy(archived, w.InboxArchived)
	w.mu.RUnlock()
	if filter == "" {
		filter = "all"
	}

	unreadCount := 0
	mentionCount := 0
	visible := make([]protocol.InboxItem, 0, len(inbox.Items))
	for _, item := range inbox.Items {
		if archived[item.Id] {
			continue
		}
		read := isInboxItemRead(w, item.Id)
		if !read {
			unreadCount++
		}
		isMention := item.Kind == protocol.InboxKindMention || item.Target.Kind == protocol.InboxTargetKindChat
		if isMention {
			mentionCount++
		}
		if filter == "unread" && read {
			continue
		}
		if filter == "mentions" && !isMention {
			continue
		}
		visible = append(visible, item)
	}

	myui.Column().
		Label("inbox-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Single clean 52px Papertrails toolbar matching dashboard/inbox baseline.
			components.Toolbar(p, func() {
				myui.Text(s.L("收件箱", "Inbox")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				countPill(len(visible), p)
				myui.Box().Style(style.Width(4))
				segmentedTabs([]labeledSegment{
					{ID: "all", Display: s.L("全部", "All"), TestLabel: "All"},
					{ID: "unread", Display: s.L("未读", "Unread"), TestLabel: "Unread", Count: unreadCount},
					{ID: "mentions", Display: s.L("提及", "Mentions"), TestLabel: "Mentions", Count: mentionCount},
				}, filter, false, func(next string) {
					w.mu.Lock()
					w.InboxFilter = next
					w.mu.Unlock()
					s.Bump()
				}, p)
			}, func() {
				myui.ButtonBase().
					Label("Mark All Read").
					Style(
						style.Direction(style.Horizontal),
						style.Height(30),
						style.PaddingX(10),
						style.Gap(5),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.ShellBorder),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() { w.MarkAllInboxRead(s) }).
					Children(func() {
						components.Icon("check", 13, p.Muted)
						myui.Text(s.L("全部已读", "Mark All Read")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})

				myui.ButtonBase().
					Label("Archive All").
					Style(
						style.Direction(style.Horizontal),
						style.Height(30),
						style.PaddingX(10),
						style.Gap(5),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(style.Transparent),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() { w.ArchiveAllInbox(s) }).
					Children(func() {
						components.Icon("archive", 13, p.Muted)
						myui.Text(s.L("全部归档", "Archive All")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
			})

			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				components.ScrollContainer(p, func() {
					myui.Column().
						Style(style.Width(style.Percent(100)), style.Padding(16, 24, 24, 24), style.Gap(14)).
						Children(func() {
							// Voice Call status card (sleek Papertrails card strip)
							w.renderVoiceCallStatusBar(s, p, inbox)

							// Main Inbox feed card ("工作台待关注" style from live VDP dashboard-light.png)
							myui.Column().
								Label("inbox-items-list").
								Style(
									style.Width(style.Percent(100)),
									style.Radius(12),
									style.Background(p.Card),
									style.BorderWidth(1),
									style.BorderColor(p.ShellBorder),
									style.Overflow(style.Clip),
								).
								Children(func() {
									myui.Row().Style(
										style.Height(40),
										style.PaddingX(16),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Background(p.Well),
										style.BorderWidth(0, 0, 1, 0),
										style.BorderColor(p.Line),
									).Children(func() {
										myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
											myui.Text(s.L("工作台待关注", "Attention Queue")).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12.5),
												style.FontWeight(600),
												style.TextColor(p.Ink),
											)
											countPill(len(visible), p)
										})
										if unreadCount > 0 {
											myui.Text(fmt.Sprintf("%d %s", unreadCount, s.L("条未读", "unread"))).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11.5),
												style.TextColor(p.Muted),
											)
										}
									})

									if len(visible) == 0 {
										myui.Box().Style(style.Padding(20)).Children(func() {
											components.EmptyCard(
												s.L("收件箱已清空", "Inbox zero"),
												s.L("所有提及、待验收与待拍板事项都已处理完毕。", "All mentions, reviews, and approvals are caught up."),
												"", "", nil, p,
											)
										})
									}
									for i, item := range visible {
										if i > 0 {
											components.Divider(p)
										}
										w.renderInboxItemRow(s, p, item, isInboxItemRead(w, item.Id))
									}
								})
						})
				})
			})
		})
}

func (w *Workbench) renderVoiceCallStatusBar(s *shell.Shell, p components.Palette, inbox *protocol.InboxSlice) {
	voiceSnap := s.Voice.Snapshot()
	live := voiceSnap.Active || inbox.Call == protocol.CallStateLive
	dotColor := p.Idle
	statusLabel := s.L("语音连线 · 待机", "Voice Call · Standby")
	bg := p.Well
	border := p.ShellBorder
	if live {
		dotColor = p.Leaf
		bg = p.OkSoft
		border = p.Accent.Alpha(0.32)
		if voiceSnap.SessionID != "" {
			statusLabel = s.L("语音通话中 · ", "Live Voice Call · ") + voiceSnap.SessionID
		} else {
			statusLabel = s.L("语音通话中", "Live Voice Call")
		}
	} else if inbox.Call == protocol.CallStateConnecting {
		dotColor = p.Wheat
		bg = p.WarnSoft
		border = p.Wheat.Alpha(0.4)
		statusLabel = s.L("语音连线 · 连接中...", "Voice Call · Connecting...")
	} else if inbox.Call == protocol.CallStateError {
		dotColor = p.Berry
		bg = p.BadSoft
		border = p.Berry.Alpha(0.35)
		statusLabel = s.L("语音连线 · 异常", "Voice Call · Error")
	}

	myui.Row().
		Label("inbox-voice-call-bar").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 14, 10, 14),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(10),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.StatusDot(8, dotColor)
				components.Icon("call", 14, p.Ink)
				myui.Text(statusLabel).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				if inbox.CallReason != "" {
					components.PillBadge(inbox.CallReason, p)
				}
				if voiceSnap.Muted {
					components.Tag(s.L("已静音", "Muted"), components.TagToneWait, p)
				}
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if live {
					muteDisplay := s.L("静音", "Mute")
					muteTestLabel := "Mute"
					if voiceSnap.Muted {
						muteDisplay = s.L("取消静音", "Unmute")
						muteTestLabel = "Unmute"
					}
					myui.ButtonBase().Label(muteTestLabel).Style(
						style.Height(28),
						style.PaddingX(10),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.ShellBorder),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						s.Voice.SetMuted(!voiceSnap.Muted)
						s.Bump()
					}).Children(func() {
						myui.Text(muteDisplay).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})

					myui.ButtonBase().Label("End Call").Style(
						style.Height(28),
						style.PaddingX(10),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Berry),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						s.Voice.StopCall()
						s.Bump()
					}).Children(func() {
						myui.Text(s.L("结束通话", "End Call")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(600),
							style.TextColor(p.OnAccent),
							style.NoWrap(true),
						)
					})
				} else {
					myui.ButtonBase().Label("Start Call").Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(11),
						style.Gap(5),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Accent),
						style.Hover(style.Background(p.AccentHover)),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						s.Voice.StartCall("voice-inbox")
						s.Bump()
					}).Children(func() {
						components.Icon("call", 12.5, p.OnAccent)
						myui.Text(s.L("发起语音", "Start Call")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(600),
							style.TextColor(p.OnAccent),
							style.NoWrap(true),
						)
					})
				}
			})
		})
}

func (w *Workbench) renderInboxItemRow(s *shell.Shell, p components.Palette, item protocol.InboxItem, read bool) {
	itemCopy := item
	title := item.Words.Title
	if title == "" {
		title = item.Text
	}
	body := item.Words.Body
	if body == "" {
		body = item.Text
	}
	label := inboxKindLabel(s, item.Kind, item.Words.Label)

	dotCol := p.Wheat
	if read {
		dotCol = p.LineStrong
	} else if item.Kind == protocol.InboxKindFix || item.Kind == protocol.InboxKindConflict {
		dotCol = p.Berry
	} else if item.Kind == protocol.InboxKindMention {
		dotCol = p.Accent
	}

	myui.Row().
		Label("inbox-item-"+item.Id).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(12),
			style.Align(style.Center),
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			components.StatusDot(7, dotCol)
			components.AgentAvatar(item.Who, "worker", 30, p)

			myui.ButtonBase().
				Label("Open Inbox "+item.Id).
				Style(style.Grow(1), style.MinWidth(0), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					w.navigateInboxTarget(s, itemCopy)
				}).
				Children(func() {
					myui.Column().Style(style.Gap(3), style.Width(style.Percent(100))).Children(func() {
						myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
							components.Tag(label, inboxKindTone(item.Kind), p)
							if item.Who != "" {
								myui.Text(item.Who).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(600),
									style.TextColor(p.Ink),
									style.NoWrap(true),
								)
							}
							myui.Text(title).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						})
						if body != "" && body != title {
							myui.Text(body).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						}
					})
				})

			itemID := item.Id
			myui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				components.IconButton("open", s.L("打开目标", "Open target"), false, p).OnClick(func() {
					w.navigateInboxTarget(s, itemCopy)
				})
				components.IconButton("archive", "Archive "+item.Id, false, p).OnClick(func() {
					w.mu.Lock()
					if w.InboxArchived == nil {
						w.InboxArchived = make(map[string]bool)
					}
					w.InboxArchived[itemID] = true
					w.mu.Unlock()
					s.Bump()
				})
			})
		})
}

func inboxKindLabel(s *shell.Shell, k protocol.InboxKind, fallback string) string {
	switch k {
	case protocol.InboxKindReview:
		return s.L("工单待验收", "Review")
	case protocol.InboxKindMention:
		return s.L("频道提及", "Mention")
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		return s.L("等你拍板", "Asking")
	case protocol.InboxKindFix, protocol.InboxKindConflict:
		return s.L("需要处理", "Fix")
	case protocol.InboxKindBudgetReached:
		return s.L("额度预警", "Budget")
	case protocol.InboxKindInterrupted:
		return s.L("运行中断", "Interrupted")
	default:
		if fallback != "" {
			return fallback
		}
		return string(k)
	}
}

func inboxKindTone(k protocol.InboxKind) components.TagTone {
	switch k {
	case protocol.InboxKindFix, protocol.InboxKindConflict, protocol.InboxKindBudgetReached:
		return components.TagToneBad
	case protocol.InboxKindAsk, protocol.InboxKindQuiet, protocol.InboxKindInterrupted, protocol.InboxKindCronAsk:
		return components.TagToneWait
	case protocol.InboxKindReview, protocol.InboxKindMention:
		return components.TagToneInfo
	default:
		return components.TagToneNeutral
	}
}

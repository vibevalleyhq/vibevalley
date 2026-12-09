package views

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

var inboxReadMu sync.Mutex

func inboxReadSet(w *Workbench) map[string]bool {
	inboxReadMu.Lock()
	defer inboxReadMu.Unlock()
	if w != nil && w.inboxRead != nil {
		return w.inboxRead
	}
	m := make(map[string]bool)
	if w != nil {
		w.inboxRead = m
	}
	return m
}

func isInboxItemRead(w *Workbench, id string) bool {
	inboxReadMu.Lock()
	defer inboxReadMu.Unlock()
	if w == nil || w.inboxRead == nil {
		return false
	}
	return w.inboxRead[id]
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
	readSet := w.inboxRead
	if readSet == nil {
		readSet = make(map[string]bool)
		w.inboxRead = readSet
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

// ArchiveAllInbox archives all visible inbox items optimistically with an Undo toast (#054, #063).
func (w *Workbench) ArchiveAllInbox(s *shell.Shell) {
	w.archiveAllInboxWithUndo(s)
}

func (w *Workbench) navigateInboxTarget(s *shell.Shell, item protocol.InboxItem) {
	inboxReadSet(w)
	inboxReadMu.Lock()
	w.inboxRead[item.Id] = true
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
	snapshotInbox := func() (*protocol.InboxSlice, string, int, int, []protocol.InboxItem) {
		return w.visibleInboxItems(s)
	}

	myui.Column().
		Label("inbox-view").
		Focusable().
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		OnKey(func(ev myui.KeyEvent) bool {
			if c := myui.Current(); c != nil && c.FocusTakesText() {
				if ev.Key == myui.KeyEscape {
					return w.HandleInboxKeyInput(s, "Escape")
				}
				return false
			}
			key := mapInboxKeyEvent(ev)
			if key == "" {
				return false
			}
			return w.HandleInboxKeyInput(s, key)
		}).
		Children(func() {
			myui.Dynamic(func() {
				trackInboxSignals(s)
				_, filter, unreadCount, mentionCount, visible := snapshotInbox()
				// Single clean 44px Papertrails toolbar matching dashboard/inbox baseline.
				components.Toolbar(p, func() {
					myui.Text(locales.InboxInbox()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					countPill(len(visible), p)
					myui.Box().Style(style.Width(4))
					segmentedTabs([]labeledSegment{
						{ID: "all", Display: locales.CommonAll(), TestLabel: "All"},
						{ID: "unread", Display: locales.InboxUnread(), TestLabel: "Unread", Count: unreadCount},
						{ID: "mentions", Display: locales.InboxMentions(), TestLabel: "Mentions", Count: mentionCount},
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
							style.Height(28),
							style.PaddingX(10),
							style.Gap(6),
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
						OnClick(func() { w.MarkAllInboxRead(s) }).
						Children(func() {
							components.Icon("check", 14, p.Muted)
							myui.Text(locales.InboxMarkAllRead()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(400),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						})

					myui.ButtonBase().
						Label("Archive All").
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(10),
							style.Gap(6),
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
							components.Icon("archive", 14, p.Muted)
							myui.Text(locales.InboxArchiveAll()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						})
				})
			})

			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				persistentScroll(p, s, "inbox:main", func() {
					trackInboxSignals(s)
					inbox, _, unreadCount, _, visible := snapshotInbox()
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
											myui.Text(locales.InboxAttentionQueue()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12.5),
												style.FontWeight(500),
												style.TextColor(p.Ink),
											)
											countPill(len(visible), p)
										})
										myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
											w.renderInboxShortcutHints(s, p)
											if unreadCount > 0 {
												myui.Textf("%d %s", unreadCount, locales.InboxUnread2()).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.TextColor(p.Muted),
												)
											}
										})
									})

									if len(visible) == 0 {
										myui.Box().Style(style.Padding(20)).Children(func() {
											components.EmptyCard(
												locales.InboxInboxZero(),
												locales.InboxAllMentionsReviewsAnd(),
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
	statusLabel := locales.InboxVoiceCallStandby()
	bg := p.Well
	border := p.ShellBorder
	if live {
		dotColor = p.Leaf
		bg = p.OkSoft
		border = p.Accent.Alpha(0.32)
		if voiceSnap.SessionID != "" {
			statusLabel = locales.InboxLiveVoiceCall2() + voiceSnap.SessionID
		} else {
			statusLabel = locales.InboxLiveVoiceCall()
		}
	} else if inbox.Call == protocol.CallStateConnecting {
		dotColor = p.Wheat
		bg = p.WarnSoft
		border = p.Wheat.Alpha(0.4)
		statusLabel = locales.InboxVoiceCallConnecting()
	} else if inbox.Call == protocol.CallStateError {
		dotColor = p.Berry
		bg = p.BadSoft
		border = p.Berry.Alpha(0.35)
		statusLabel = locales.InboxVoiceCallError()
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
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				if inbox.CallReason != "" {
					components.PillBadge(inbox.CallReason, p)
				}
				if voiceSnap.Muted {
					components.Tag(locales.InboxMuted(), components.TagToneWait, p)
				}
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if live {
					muteDisplay := locales.CommonMute()
					muteTestLabel := "Mute"
					if voiceSnap.Muted {
						muteDisplay = locales.InboxUnmute()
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
							style.SingleLine(true),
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
						myui.Text(locales.InboxEndCall()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.OnAccent),
							style.SingleLine(true),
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
						myui.Text(locales.InboxStartCall()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.OnAccent),
							style.SingleLine(true),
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

	focused := w.InboxFocusedID() == item.Id
	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	replyOpen := ux.replyingID == item.Id
	dashboardStateMu.Unlock()

	rowAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(12, 16, 12, 16),
		style.Gap(12),
		style.Align(style.Center),
		style.Hover(style.Background(p.Hover)),
	}
	if focused {
		rowAttrs = append(rowAttrs,
			style.Background(p.Selected),
			style.BorderWidth(0, 0, 0, 2),
			style.BorderColor(p.Accent),
		)
	}

	myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
		myui.Row().
			Label("inbox-item-" + item.Id).
			Style(rowAttrs...).
			Children(func() {
				components.StatusDot(7, dotCol)
				components.AgentAvatar(item.Who, "worker", 30, p)

				myui.ButtonBase().
					Label("Open Inbox "+item.Id).
					Style(style.Grow(1), style.MinWidth(0), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						w.SetInboxFocusedID(itemCopy.Id)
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
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
								}
								myui.Text(title).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
							})
							if body != "" && body != title {
								myui.Text(body).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.TextColor(p.Muted),
									style.SingleLine(true),
								)
							}
						})
					})

				myui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
					if inboxCanInlineReply(itemCopy) {
						components.IconButton("reply", uxText(s, "快速回复 (R)", "Quick Reply (R)"), replyOpen, p).
							Label("inbox-reply-toggle-" + itemCopy.Id).
							OnClick(func() {
								w.ToggleInboxInlineReply(s, itemCopy.Id)
							})
					}
					components.IconButton("open", locales.InboxOpenTarget(), false, p).OnClick(func() {
						w.navigateInboxTarget(s, itemCopy)
					})
					components.IconButton("archive", "Archive "+item.Id, false, p).OnClick(func() {
						w.ArchiveInboxItem(s, itemCopy)
					})
				})
			})
		if replyOpen {
			w.renderInboxInlineReplyBar(s, p, itemCopy)
		}
	})
}

func inboxKindLabel(s *shell.Shell, k protocol.InboxKind, fallback string) string {
	switch k {
	case protocol.InboxKindReview:
		return locales.InboxReview()
	case protocol.InboxKindMention:
		return locales.InboxMention()
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		return locales.CommonAsking()
	case protocol.InboxKindFix, protocol.InboxKindConflict:
		return locales.InboxFix()
	case protocol.InboxKindBudgetReached:
		return locales.InboxBudget()
	case protocol.InboxKindInterrupted:
		return locales.InboxInterrupted()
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

func (w *Workbench) visibleInboxItems(s *shell.Shell) (*protocol.InboxSlice, string, int, int, []protocol.InboxItem) {
	var inbox *protocol.InboxSlice
	if s != nil && s.Bridge != nil {
		inbox = s.Bridge.Inbox()
	}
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
	unreadCount, mentionCount := 0, 0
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
		if (filter == "unread" && read) || (filter == "mentions" && !isMention) {
			continue
		}
		visible = append(visible, item)
	}
	return inbox, filter, unreadCount, mentionCount, visible
}

// #034: Compute the next focus target before removing an item so J/K triage never loses focus.
func nextInboxFocusAfter(visible []protocol.InboxItem, removedID string) string {
	idx := -1
	for i, it := range visible {
		if it.Id == removedID {
			idx = i
			break
		}
	}
	if idx < 0 {
		if len(visible) > 0 {
			return visible[0].Id
		}
		return ""
	}
	if idx+1 < len(visible) {
		return visible[idx+1].Id
	}
	if idx-1 >= 0 {
		return visible[idx-1].Id
	}
	return ""
}

func (w *Workbench) InboxFocusedID() string {
	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	defer dashboardStateMu.Unlock()
	return ux.focusedID
}

func (w *Workbench) SetInboxFocusedID(id string) {
	ux := getInboxUX(w)
	dashboardStateMu.Lock()
	ux.focusedID = id
	dashboardStateMu.Unlock()
}

// #054: Optimistically remove archived items from Bridge.Inbox() so sidebar unread badge drops at once.
func applyOptimisticInboxRemove(s *shell.Shell, removeIDs map[string]bool) {
	if s == nil || s.Bridge == nil || len(removeIDs) == 0 {
		return
	}
	cur := s.Bridge.Inbox()
	if cur == nil || len(cur.Items) == 0 {
		return
	}
	next := *cur
	filtered := make([]protocol.InboxItem, 0, len(cur.Items))
	for _, it := range cur.Items {
		if !removeIDs[it.Id] {
			filtered = append(filtered, it)
		}
	}
	next.Items = filtered
	s.Bridge.ApplyBundle(protocol.SliceMaskInbox, protocol.SliceBundle{Seq: next.Seq, Inbox: next})
}

func applyOptimisticInboxRestore(s *shell.Shell, items []protocol.InboxItem) {
	if s == nil || s.Bridge == nil || len(items) == 0 {
		return
	}
	cur := s.Bridge.Inbox()
	if cur == nil {
		cur = &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	existing := make(map[string]bool, len(cur.Items))
	for _, it := range cur.Items {
		existing[it.Id] = true
	}
	next := *cur
	merged := make([]protocol.InboxItem, 0, len(cur.Items)+len(items))
	for _, it := range items {
		if !existing[it.Id] {
			merged = append(merged, it)
			existing[it.Id] = true
		}
	}
	merged = append(merged, cur.Items...)
	next.Items = merged
	s.Bridge.ApplyBundle(protocol.SliceMaskInbox, protocol.SliceBundle{Seq: next.Seq, Inbox: next})
}

// ToggleInboxItemUnread flips an inbox item's read/unread state (key 'U').
func (w *Workbench) ToggleInboxItemUnread(s *shell.Shell, id string) {
	if id == "" {
		return
	}
	inboxReadSet(w)
	inboxReadMu.Lock()
	if w.inboxRead[id] {
		delete(w.inboxRead, id)
	} else {
		w.inboxRead[id] = true
	}
	inboxReadMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// #106: Inline quick reply eligibility for channel mentions & issue notifications.
func inboxCanInlineReply(item protocol.InboxItem) bool {
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil && item.Target.Chat.Channel != "" {
		return true
	}
	return item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil && item.Target.Issue.Id != ""
}

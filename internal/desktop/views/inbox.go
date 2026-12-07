package views

import (
	"context"
	"fmt"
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
	for k, v := range w.InboxArchived {
		archived[k] = v
	}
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
	for k, v := range w.InboxArchived {
		archived[k] = v
	}
	w.mu.RUnlock()
	if filter == "" {
		filter = "all"
	}

	visible := make([]protocol.InboxItem, 0, len(inbox.Items))
	for _, item := range inbox.Items {
		if archived[item.Id] {
			continue
		}
		if filter == "unread" && isInboxItemRead(w, item.Id) {
			continue
		}
		if filter == "mentions" && item.Kind != protocol.InboxKindMention && item.Target.Kind != protocol.InboxTargetKindChat {
			continue
		}
		visible = append(visible, item)
	}

	myui.Column().
		Label("inbox-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			viewHeader(p, "inbox", "Inbox", fmt.Sprintf("%d items", len(visible)), func() {
				for _, tab := range []struct {
					ID    string
					Label string
				}{
					{"all", "All"},
					{"unread", "Unread"},
					{"mentions", "Mentions"},
				} {
					tabID := tab.ID
					variant := components.ButtonSecondary
					if filter == tabID {
						variant = components.ButtonPrimary
					}
					components.ActionButton(tab.Label, variant, p).OnClick(func() {
						w.mu.Lock()
						w.InboxFilter = tabID
						w.mu.Unlock()
						s.Bump()
					})
				}
				components.ActionButton("Mark All Read", components.ButtonSecondary, p).OnClick(func() {
					w.MarkAllInboxRead(s)
				})
				components.ActionButton("Archive All", components.ButtonGhost, p).OnClick(func() {
					w.ArchiveAllInbox(s)
				})
			})

			w.renderVoiceCallStatusBar(s, p, inbox)

			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0), style.Padding(16)).Children(func() {
				components.ScrollContainer(p, func() {
					myui.Column().Label("inbox-items-list").Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
						if len(visible) == 0 {
							myui.Column().
								Style(style.Padding(24), style.Align(style.Center), style.Gap(6)).
								Children(func() {
									components.Icon("check", 20, p.Leaf)
									myui.Text("Inbox zero — all caught up").Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.TextColor(p.Muted),
									)
								})
						}
						for _, item := range visible {
							w.renderInboxItemRow(s, p, item, isInboxItemRead(w, item.Id))
						}
					})
				})
			})
		})
}

func (w *Workbench) renderVoiceCallStatusBar(s *shell.Shell, p components.Palette, inbox *protocol.InboxSlice) {
	voiceSnap := s.Voice.Snapshot()
	live := voiceSnap.Active || inbox.Call == protocol.CallStateLive
	dotColor := p.Muted
	statusLabel := "Voice Call: Idle"
	bg := p.Side
	if live {
		dotColor = p.Leaf
		bg = p.OkSoft
		if voiceSnap.SessionID != "" {
			statusLabel = "Live Voice Call · " + voiceSnap.SessionID
		} else {
			statusLabel = "Live Voice Call"
		}
	} else if inbox.Call == protocol.CallStateConnecting {
		dotColor = p.Wheat
		bg = p.WarnSoft
		statusLabel = "Voice Call: Connecting..."
	} else if inbox.Call == protocol.CallStateError {
		dotColor = p.Berry
		bg = p.BadSoft
		statusLabel = "Voice Call: Error"
	}

	myui.Row().
		Label("inbox-voice-call-bar").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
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
					components.Tag("Muted", components.TagToneWait, p)
				}
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if live {
					muteLabel := "Mute"
					if voiceSnap.Muted {
						muteLabel = "Unmute"
					}
					components.ActionButton(muteLabel, components.ButtonSecondary, p).OnClick(func() {
						s.Voice.SetMuted(!voiceSnap.Muted)
						s.Bump()
					})
					components.ActionButton("End Call", components.ButtonDanger, p).OnClick(func() {
						s.Voice.StopCall()
						s.Bump()
					})
				} else {
					components.ActionButton("Start Call", components.ButtonPrimary, p).OnClick(func() {
						s.Voice.StartCall("voice-inbox")
						s.Bump()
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
	label := item.Words.Label
	if label == "" {
		label = string(item.Kind)
	}

	bg := p.Elevated
	if read {
		bg = p.Side
	}

	myui.Row().
		Label("inbox-item-"+item.Id).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			if !read {
				components.StatusDot(7, p.Accent)
			} else {
				components.StatusDot(7, p.Faint)
			}
			myui.ButtonBase().
				Label("Open Inbox "+item.Id).
				Style(style.Grow(1), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					w.navigateInboxTarget(s, itemCopy)
				}).
				Children(func() {
					myui.Column().Style(style.Gap(3)).Children(func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.Tag(label, inboxKindTone(item.Kind), p)
							myui.Text(item.Who).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(600),
								style.TextColor(p.Ink),
							)
							myui.Text(title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.TextColor(p.Ink),
							)
						})
						if body != "" {
							myui.Text(body).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						}
					})
				})
			itemID := item.Id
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

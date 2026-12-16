package inbox

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type inboxLayout int

const (
	stacked inboxLayout = iota
	compact
	wide
)

// Render keeps the toolbar and keyboard guide outside the scrolling queue.
func (pg *Page) Render(s *shell.Shell) {
	pg.ensureSignals()
	p := s.Env.Palette
	page := myui.Column().
		Label("inbox-view").
		Focusable().
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		OnKey(func(ev myui.KeyEvent) bool {
			if c := myui.Current(); c != nil && c.FocusTakesText() {
				if ev.Key == myui.KeyEscape {
					return pg.HandleKeyInput(s, "Escape")
				}
				return false
			}
			key := mapInboxKeyEvent(ev)
			if key == "" {
				return false
			}
			return pg.HandleKeyInput(s, key)
		})
	size, window := page.Size(), myui.Current().Size()
	// An element reports its measured size after layout. Estimate the first frame
	// from the shell so the toolbar stays mounted and clickable on navigation.
	layout := myui.NewMemo(func() inboxLayout {
		width := size.Get().Width
		if width == 0 {
			width = window.Get().Width
			if s.SidebarSig.Get() {
				width -= shell.ResponsiveLayoutForWidth(width).RailWidth
			}
		}
		switch {
		case width < 530:
			return stacked
		case width < 860:
			return compact
		default:
			return wide
		}
	})
	queue := myui.NewMemo(func() *inboxQueue {
		s.TrackSlices(protocol.SliceMaskInbox)
		shell.TrackLocal(pg.localRev)
		_ = pg.Filter.Get()
		return pg.queue(s)
	})
	page.Children(func() {
		myui.Dynamic(func() { pg.renderToolbar(s, p, queue.Get(), layout.Get()) })

		pane := myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0))
		viewport := pane.Size()
		pane.Children(func() {
			s.PersistentScroll(p, "inbox:main", func() {
				shell.TrackSeqSig(s.CollabSeq)
				q := queue.Get()
				if len(q.items) == 0 {
					emptyQueue(s, p, q.filter, viewport)
					return
				}
				sources := sourcesFor(s)
				now := queueClock()
				myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(12, 14, 26, 14)).Children(func() {
					myui.Column().Label("inbox-items-list").Style(style.Width(style.Percent(100)), style.MaxWidth(920)).Children(func() {
						var day string
						for i, item := range q.items {
							next := ""
							if item.At > 0 {
								next = board.UnifiedDayKey(item.At, time.Local)
							}
							if next != "" && next != day {
								renderDay(p, item.At, now)
							} else if i > 0 {
								myui.Box().Style(style.PaddingX(12)).Children(func() { design.Divider(p) })
							}
							day = next
							pg.renderItemRow(s, p, item, sources, now)
						}
					})
				})
			})
		})
		myui.Show(func() bool {
			return len(queue.Get().items) > 0 && layout.Get() != stacked
		}, func() { pg.renderShortcutHints(s, p) })
	})
}

func (pg *Page) renderToolbar(s *shell.Shell, p design.Palette, q *inboxQueue, layout inboxLayout) {
	idle := !s.Voice.Snapshot().Active && (q.inbox.Call == protocol.CallStateIdle || q.inbox.Call == "")
	tabs := func() {
		design.SegmentedControl([]design.SegmentedOption{
			{ID: "all", Label: locales.CommonAll(), TestLabel: "All"},
			{ID: "unread", Label: locales.InboxUnread(), TestLabel: "Unread", Count: q.unread},
			{ID: "mentions", Label: locales.InboxMentions(), TestLabel: "Mentions", Count: q.mentions},
		}, q.filter, func(next string) {
			pg.Filter.Set(next)
			s.ScrollState("inbox:main").ScrollTo(0, 0)
		}, p)
	}

	design.Toolbar(p, func() {
		design.Text(locales.InboxInbox(), design.RoleTitle, p, style.SingleLine(true), style.NoShrink(true))
		if layout != stacked {
			myui.Box().Style(style.Width(6))
			tabs()
		}
	}, func() {
		if len(q.items) > 0 {
			scope := uxText(s, "本页", "shown")
			if q.filter == "all" {
				scope = uxText(s, "全部", "all")
			}
			markLabel := uxText(s, fmt.Sprintf("标记%s %d 条已读", scope, q.visibleUnread), fmt.Sprintf("Mark %s read (%d)", scope, q.visibleUnread))
			archiveLabel := uxText(s, fmt.Sprintf("归档%s %d 条", scope, len(q.items)), fmt.Sprintf("Archive %s (%d)", scope, len(q.items)))
			batch := func(icon, text string) myui.Element {
				if layout != wide {
					return design.IconButton(icon, text, false, p)
				}
				return design.ActionButtonWithIcon(icon, text, design.ButtonGhost, p)
			}
			batch("check", markLabel).Label("Mark All Read").Disabled(q.visibleUnread == 0).Style(style.Disabled(style.Opacity(.42))).OnClick(func() { pg.markRead(s, q.items) })
			batch("archive", archiveLabel).Label("Archive All").OnClick(func() { pg.archive(s, q.items, "", true) })
			if idle {
				myui.Box().Style(style.Height(18), style.Width(1), style.Background(p.LineStrong))
			}
		}
		if idle {
			var call myui.Element
			if layout != wide || len(q.items) == 0 {
				call = design.IconButton("call", locales.InboxStartCall(), false, p)
			} else {
				call = design.ActionButtonWithIcon("call", locales.InboxStartCall(), design.ButtonSecondary, p)
			}
			call.Label("Start Call").OnClick(func() { s.StartVoiceCall("inbox"); pg.bumpLocalAndBadge(s) })
		}
	}).Style(style.Height(56))
	if layout == stacked {
		myui.Row().Style(style.Padding(10, 16, 0, 16), style.NoShrink(true)).Children(tabs)
	}
	if !idle {
		pg.renderVoiceCallStatusBar(s, p, q.inbox)
	}
}

func emptyQueue(s *shell.Shell, p design.Palette, filter string, viewport myui.Reader[myui.Size]) {
	title, detail := locales.InboxInboxZero(), locales.InboxAllMentionsReviewsAnd()
	switch filter {
	case "mentions":
		title, detail = uxText(s, "没有提及", "No mentions"), uxText(s, "有人在频道里提到你时，消息会出现在这里。", "Messages that mention you will appear here.")
	case "unread":
		title, detail = uxText(s, "没有未读消息", "No unread messages"), uxText(s, "切换到「全部」查看已读消息。", "Switch to All to see messages you’ve read.")
	}
	myui.Column().Label("inbox-items-list").Style(
		style.Width(style.Percent(100)), style.MinHeight(func() float32 { return viewport.Get().Height * .84 }),
		style.Justify(style.Center), style.Align(style.Center), style.Gap(9), style.PaddingX(20),
	).Children(func() {
		myui.Box().Style(
			style.Width(52), style.Height(52), style.Background(p.OkSoft),
			style.Radius(18), style.Align(style.Center), style.Justify(style.Center),
		).Children(func() {
			design.Icon("inbox", 26, p.OkInk)
		})
		design.Text(title, design.RoleTitle, p, style.PaddingTop(6))
		design.Text(detail, design.RoleBody, p, style.TextColor(p.Muted), style.TextAlign(style.Center))
	})
}

// The labels tick independently so a minute change never remounts a reply editor.
func queueClock() myui.Reader[int64] {
	c := myui.Current()
	now := myui.NewSignal(c.Now().UnixMilli())
	var tick, cancel func()
	tick = func() {
		now.Set(c.Now().UnixMilli())
		cancel = c.After(time.Minute, tick)
	}
	cancel = c.After(time.Minute, tick)
	myui.OnCleanup(func() { cancel() })
	return now
}

func renderDay(p design.Palette, at int64, now myui.Reader[int64]) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Padding(15, 12, 6, 12), style.Align(style.Center), style.Gap(12)).Children(func() {
		myui.Text(func() string { return board.UnifiedDayLabel(at, now.Get(), time.Local) }).
			Style(design.TextAttrs(design.RoleMuted, p)...).
			Style(style.FontWeight(design.FontWeightSemibold), style.SingleLine(true))
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
	})
}

type inboxAuthor struct{ name, role string }

type inboxSources struct {
	channels map[string]string
	authors  map[protocol.MessageId]inboxAuthor
}

// Resolve against the same collaboration slice as the channel timeline.
func sourcesFor(s *shell.Shell) inboxSources {
	if s.Bridge == nil {
		return inboxSources{}
	}
	collab := s.Bridge.Collab()
	if collab == nil || collab.Chat == nil {
		return inboxSources{}
	}
	chat := collab.Chat
	src := inboxSources{channels: make(map[string]string, len(chat.Channels)), authors: make(map[protocol.MessageId]inboxAuthor, len(chat.UserMentions))}
	for _, ch := range chat.Channels {
		name := ch.Title
		if name == "" && ch.Name != nil {
			name = *ch.Name
		}
		if name == "" {
			name = ch.Id
		}
		if ch.Type != protocol.ChannelTypeDirect {
			name = "#" + name
		}
		src.channels[ch.Id] = name
	}
	for _, mention := range chat.UserMentions {
		msg := mention.Message
		src.authors[msg.Id] = inboxAuthor{name: msg.Name, role: blocks.ChatAuthorRole(msg)}
	}
	return src
}

func (src inboxSources) channel(item protocol.InboxItem) string {
	if item.Target.Kind != protocol.InboxTargetKindChat || item.Target.Chat == nil {
		return ""
	}
	id := item.Target.Chat.Channel
	if name := src.channels[id]; name != "" {
		return name
	}
	if id == "" {
		return ""
	}
	return "#" + id
}

func (pg *Page) renderVoiceCallStatusBar(s *shell.Shell, p design.Palette, inbox *protocol.InboxSlice) {
	voiceSnap := s.Voice.Snapshot()
	isEn := s.LocaleCode() == "en"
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
	} else if inbox.Call == protocol.CallStateConnecting || voiceSnap.State == protocol.CallStateConnecting {
		dotColor = p.Wheat
		bg = p.WarnSoft
		border = p.Wheat.Alpha(0.4)
		statusLabel = locales.InboxVoiceCallConnecting()
	} else if inbox.Call == protocol.CallStateError || voiceSnap.State == protocol.CallStateError {
		dotColor = p.Berry
		bg = p.BadSoft
		border = p.Berry.Alpha(0.35)
		statusLabel = locales.InboxVoiceCallError()
	}

	phaseSummary := ""
	if live || inbox.Call == protocol.CallStateConnecting {
		phaseSummary = shell.VoiceTurnPhaseSummary(voiceSnap, isEn)
	}
	subtitle := strings.TrimSpace(voiceSnap.Said)
	if voiceSnap.TurnPhase == "user_speaking" && strings.TrimSpace(voiceSnap.Heard) != "" {
		subtitle = strings.TrimSpace(voiceSnap.Heard)
	} else if subtitle == "" {
		subtitle = strings.TrimSpace(voiceSnap.Heard)
	}

	myui.Row().
		Label("inbox-voice-call-bar").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 14, 10, 14),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.NoShrink(true),
			style.Background(bg),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(border),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.StatusDot(8, dotColor)
				design.Icon("call", 14, p.Ink)
				design.Ellipsis(statusLabel, design.RoleBody, p, style.MinWidth(0))
				if phaseSummary != "" {
					design.Tag(phaseSummary, design.TagToneInfo, p)
				}
				if voiceSnap.Muted {
					design.Tag(locales.InboxMuted(), design.TagToneWait, p)
				}
				if inbox.CallReason != "" {
					design.Ellipsis(inbox.CallReason, design.RoleMuted, p, style.MinWidth(0))
				} else if subtitle != "" {
					design.Ellipsis(subtitle, design.RoleMuted, p, style.MinWidth(0))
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
					design.ActionButton(muteDisplay, design.ButtonSecondary, p).Label(muteTestLabel).OnClick(func() {
						s.SetVoiceMuted(!voiceSnap.Muted)
						pg.bumpLocalAndBadge(s)
					})
					design.ActionButton(locales.InboxEndCall(), design.ButtonDanger, p).Label("End Call").OnClick(func() {
						s.StopVoiceCall("inbox hangup")
						pg.bumpLocalAndBadge(s)
					})
				} else {
					design.ActionButtonWithIcon("call", locales.InboxStartCall(), design.ButtonPrimary, p).
						Label("Start Call").OnClick(func() { s.StartVoiceCall("inbox"); pg.bumpLocalAndBadge(s) })
				}
			})
		})
}

func (pg *Page) renderItemRow(s *shell.Shell, p design.Palette, item protocol.InboxItem, sources inboxSources, now myui.Reader[int64]) {
	author := inboxAuthor{name: item.Who, role: "worker"}
	if item.Kind == protocol.InboxKindMention {
		if sender, ok := sources.authors[item.Id]; ok {
			author.role = sender.role
			if sender.name != "" {
				author.name = sender.name
			}
		}
	}
	channel := sources.channel(item)
	read := pg.isItemRead(item.Id)
	pg.mu.RLock()
	focused, replyOpen := pg.ux.focusedID == item.Id, pg.ux.replyingID == item.Id
	pg.mu.RUnlock()
	background := style.Transparent
	if focused || replyOpen {
		background = p.Accent.Alpha(.10)
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Background(background), style.Radius(9)).Children(func() {
		myui.Row().Group().Label("inbox-item-"+item.Id).Style(
			style.Width(style.Percent(100)), style.Align(style.Center), style.Radius(9),
			style.Padding(13, 12), style.Gap(10), style.Hover(style.Background(p.Hover)),
		).Children(func() {
			dot := style.Transparent
			if !read {
				dot = p.Accent
			}
			design.StatusDot(7, dot)
			myui.ButtonBase().Label("Open Inbox "+item.Id).Style(
				style.Grow(1), style.MinWidth(0), style.Direction(style.Horizontal),
				style.Align(style.Center), style.Gap(12), style.Cursor(style.CursorPointer),
			).OnClick(func() {
				pg.SetFocusedID(item.Id)
				pg.navigateTarget(s, item)
			}).Children(func() {
				design.AgentAvatar(author.name, author.role, 38, p)
				renderPreview(p, item, author.name, channel, read)
			})
			myui.Box().Style(style.Width(92), style.Height(38), style.NoShrink(true), style.Align(style.End), style.Justify(style.Center)).Children(func() {
				if !focused && !replyOpen && item.At > 0 {
					myui.Text(func() string {
						ms := now.Get()
						if ms-item.At < time.Hour.Milliseconds() {
							return board.UnifiedShortMoment(item.At, ms, time.Local)
						}
						return time.UnixMilli(item.At).Format("15:04")
					}).Style(design.TextAttrs(design.RoleMuted, p)...).Style(
						style.TextColor(p.Faint), style.FontFeatures("tnum"),
						style.Position(style.Absolute), style.Right(0), style.Top(0),
						style.GroupHover(style.Opacity(0)), style.GroupFocusWithin(style.Opacity(0)),
					)
				}
				actions := myui.Row().Style(style.Align(style.Center), style.Gap(2))
				if !focused && !replyOpen {
					actions.Style(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.GroupFocusWithin(style.Opacity(1)))
				}
				actions.Children(func() {
					if inboxCanInlineReply(item) {
						design.IconButton("reply", uxText(s, "快速回复 (R)", "Quick Reply (R)"), replyOpen, p).
							Label("inbox-reply-toggle-" + item.Id).OnClick(func() { pg.ToggleInlineReply(s, item.Id) })
					}
					design.IconButton("open", locales.InboxOpenTarget(), false, p).OnClick(func() { pg.navigateTarget(s, item) })
					design.IconButton("archive", uxText(s, "归档 (E)", "Archive (E)"), false, p).Label("Archive " + item.Id).OnClick(func() { pg.ArchiveItem(s, item) })
				})
			})
		})
		if replyOpen {
			pg.renderInlineReplyBar(s, p, item, channel)
		}
	})
}

func renderPreview(p design.Palette, item protocol.InboxItem, author, source string, read bool) {
	title, body := item.Words.Title, item.Words.Body
	if title == "" {
		title = item.Text
	}
	if body == "" {
		body = item.Text
	}
	if item.Kind == protocol.InboxKindMention && author != "" {
		title = author
	} else if source == "" && !strings.Contains(title, author) {
		source = author
	}
	titleColor, weight := p.Ink, design.FontWeightSemibold
	if read {
		titleColor, weight = p.Muted, design.FontWeightRegular
	}
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			design.Ellipsis(title, design.RoleHeading, p, style.MinWidth(0), style.TextColor(titleColor), style.FontWeight(weight), style.FontSize(14))
			if source != "" {
				design.Ellipsis(source, design.RoleMuted, p, style.MinWidth(0), style.MaxWidth(style.Percent(40)), style.TextColor(p.Faint))
			}
			if item.Kind != protocol.InboxKindMention {
				design.Tag(blocks.InboxKindLabel(item.Kind, item.Words.Label), blocks.InboxKindTone(item.Kind), p)
			}
		})
		if body != "" && body != title {
			design.Ellipsis(body, design.RoleBody, p, style.Width(style.Percent(100)), style.MinWidth(0), style.TextColor(p.Muted))
		}
	})
}

func (pg *Page) renderShortcutHints(s *shell.Shell, p design.Palette) {
	myui.Row().Label("inbox-shortcut-hints").Style(
		style.Height(42), style.Width(style.Percent(100)), style.NoShrink(true),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
		style.Gap(18), style.Justify(style.Center), style.Align(style.Center),
	).Children(func() {
		for _, h := range [][2]string{
			{"J/K", uxText(s, "移动", "Move")},
			{"E", uxText(s, "归档", "Archive")},
			{"Enter", uxText(s, "打开", "Open")},
			{"U", uxText(s, "切换已读", "Toggle read")},
			{"R", uxText(s, "回复", "Reply")},
		} {
			myui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				design.KeyCap(h[0], p)
				design.Text(h[1], design.RoleCaption, p, style.SingleLine(true))
			})
		}
	})
}

func (pg *Page) renderInlineReplyBar(s *shell.Shell, p design.Palette, item protocol.InboxItem, channel string) {
	pg.mu.RLock()
	reply := pg.ux.replies[item.Id]
	if reply == nil {
		pg.mu.RUnlock()
		return
	}
	draft, busy, problem := reply.draft, reply.sending, reply.problem
	pg.mu.RUnlock()
	label := uxText(s, "发送", "Send")
	if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
		label = uxText(s, "发评论", "Comment")
		myui.Dynamic(func() {
			shell.TrackSeqSig(s.BoardSeq)
			target := uxText(s, "回复至工单", "Reply to issue")
			if board := s.Bridge.Board(); board != nil {
				for _, iss := range board.Issues {
					if iss.Id == item.Target.Issue.Id {
						target = fmt.Sprintf("%s #%d", target, iss.Number)
						break
					}
				}
			}
			design.Text(target, design.RoleCaption, p, style.Padding(0, 12, 4, 79)).Label("inbox-reply-target-" + item.Id)
		})
	}
	if busy {
		label = uxText(s, "发送中…", "Sending…")
	} else if problem != "" {
		label = uxText(s, "重试", "Retry")
	}
	placeholder := uxText(s, "输入回复内容，回车发送…", "Write a quick reply, Enter to send...")
	if channel != "" {
		placeholder = uxText(s, "回复 "+channel+"，回车发送…", "Reply in "+channel+" (Enter to send)...")
	}
	submit := func() { pg.SendInlineReply(s, item, draft.Peek()) }
	myui.Row().
		Label("inbox-inline-reply-"+item.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 12, 12, 79), style.Gap(8), style.Align(style.Center)).
		Children(func() {
			in := design.TextField(draft, placeholder, p)
			in.Disabled(busy)
			in.Label("inbox-reply-input-" + item.Id)
			in.Style(style.Grow(1), style.MinWidth(0), style.Height(32))
			in.AutoFocus(myui.FocusOptions{PreventScroll: true})
			in.OnSubmit(submit)
			design.ActionButtonWithIcon("send", label, design.ButtonPrimary, p).
				Label("inbox-reply-send-" + item.Id).Disabled(busy).OnClick(submit)
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
				Label("inbox-reply-cancel-" + item.Id).Disabled(busy).OnClick(func() { pg.ToggleInlineReply(s, item.Id) })
		})
	if problem != "" {
		design.Text(problem, design.RoleMuted, p, style.TextColor(p.Berry), style.Padding(0, 16, 8, 79))
	}
}

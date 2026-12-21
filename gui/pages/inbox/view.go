package inbox

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type inboxLayout int

const (
	stacked inboxLayout = iota
	compact
	wide
)

type inboxRowEntry struct {
	item         protocol.InboxItem
	showDay      bool
	showDivider  bool
	read         bool
	focused      bool
	replyOpen    bool
	replySending bool
	replyProblem string
	author       inboxAuthor
	channel      string
}

// Render keeps the toolbar and keyboard guide outside the scrolling queue.
func (pg *Page) Render(s *state.App) {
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
				width -= state.ResponsiveLayoutForWidth(width).RailWidth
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
		inbox := inboxSliceGet(s)
		state.TrackLocal(pg.localRev)
		var archived map[string]bool
		if s != nil && s.ArchivedInbox != nil {
			archived = s.ArchivedInbox.Get()
		}
		return pg.queueFrom(inbox, pg.Filter.Get(), archived)
	})
	sourcesMemo := myui.NewMemoFunc(func() inboxSources {
		return sourcesForCollab(collabSliceGet(s))
	}, nil)
	rowsMemo := myui.NewMemoFunc(func() []inboxRowEntry {
		q := queue.Get()
		sources := sourcesMemo.Get()
		rows := make([]inboxRowEntry, 0, len(q.items))
		var day string
		for i, item := range q.items {
			next := ""
			if item.At > 0 {
				next = board.UnifiedDayKey(item.At, time.Local)
			}
			showDay := next != "" && next != day
			showDivider := !showDay && i > 0
			day = next

			author := inboxAuthor{name: item.Who, role: "worker"}
			if item.Kind == protocol.InboxKindMention {
				if sender, ok := sources.authors[item.Id]; ok {
					author.role = sender.role
					if sender.name != "" {
						author.name = sender.name
					}
				}
			}
			var sending bool
			var problem string
			if reply := pg.ux.replies[item.Id]; reply != nil {
				sending = reply.sending
				problem = reply.problem
			}
			rows = append(rows, inboxRowEntry{
				item:         item,
				showDay:      showDay,
				showDivider:  showDivider,
				read:         pg.isItemRead(item.Id),
				focused:      pg.ux.focusedID == item.Id,
				replyOpen:    pg.ux.replyingID == item.Id,
				replySending: sending,
				replyProblem: problem,
				author:       author,
				channel:      sources.channel(item),
			})
		}
		return rows
	}, nil)
	hasItems := myui.NewMemo(func() bool {
		return len(queue.Get().items) > 0
	})

	page.Children(func() {
		myui.Dynamic(func() { pg.renderToolbar(s, p, queue.Get(), layout.Get()) })

		pane := myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0))
		viewport := pane.Size()
		pane.Children(func() {
			s.PersistentScroll(p, "inbox:main", func() {
				myui.Show(hasItems.Get, func() {
					now := queueClock()
					myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(12, 14, 26, 14)).Children(func() {
						myui.Column().Label("inbox-items-list").Style(style.Width(style.Percent(100)), style.MaxWidth(920)).Children(func() {
							myui.ForStore(rowsMemo, func(r inboxRowEntry) string { return r.item.Id }, func(row *myui.Store[inboxRowEntry]) {
								pg.renderItemRowStore(s, p, row, now)
							})
						})
					})
				}, func() {
					myui.Dynamic(func() {
						emptyQueue(s, p, queue.Get().filter, viewport)
					})
				})
			})
		})
		myui.Show(func() bool {
			return hasItems.Get() && layout.Get() != stacked
		}, func() { pg.renderShortcutHints(s, p) })
	})
}

func (pg *Page) renderToolbar(s *state.App, p design.Palette, q *inboxQueue, layout inboxLayout) {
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

func emptyQueue(s *state.App, p design.Palette, filter string, viewport myui.Reader[myui.Size]) {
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
func sourcesForCollab(collab *protocol.CollabSlice) inboxSources {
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
		src.authors[msg.Id] = inboxAuthor{name: msg.Name, role: rich.ChatAuthorRole(msg)}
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

func (pg *Page) renderVoiceCallStatusBar(s *state.App, p design.Palette, inbox *protocol.InboxSlice) {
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
		phaseSummary = state.VoiceTurnPhaseSummary(voiceSnap, isEn)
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

func (pg *Page) renderItemRowStore(s *state.App, p design.Palette, row *myui.Store[inboxRowEntry], now myui.Reader[int64]) {
	sepSig := row.Select(func(r *inboxRowEntry) int64 {
		if r.showDay {
			return r.item.At
		}
		if r.showDivider {
			return -1
		}
		return 0
	})
	highlighted := row.Select(func(r *inboxRowEntry) bool { return r.focused || r.replyOpen })
	replyOpen := row.Select(func(r *inboxRowEntry) bool { return r.replyOpen })
	itemID := row.Peek().item.Id

	myui.DynamicOn(sepSig.Get, func(sep int64) {
		switch {
		case sep > 0:
			renderDay(p, sep, now)
		case sep == -1:
			myui.Box().Style(style.PaddingX(12)).Children(func() { design.Divider(p) })
		}
	})

	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Radius(9),
		style.Dynamic(func() style.Attr {
			if highlighted.Get() {
				return style.Background(p.Accent.Alpha(.10))
			}
			return style.Background(style.Transparent)
		}),
	).Children(func() {
		myui.Dynamic(func() {
			cur := row.Get()
			item := cur.item
			myui.Row().Group().Label("inbox-item-"+itemID).Style(
				style.Width(style.Percent(100)), style.Align(style.Center), style.Radius(9),
				style.Padding(13, 12), style.Gap(10), style.Hover(style.Background(p.Hover)),
			).Children(func() {
				dot := style.Transparent
				if !cur.read {
					dot = p.Accent
				}
				design.StatusDot(7, dot)
				myui.ButtonBase().Label("Open Inbox "+itemID).Style(
					style.Grow(1), style.MinWidth(0), style.Direction(style.Horizontal),
					style.Align(style.Center), style.Gap(12), style.Cursor(style.CursorPointer),
				).OnClick(func() {
					pg.SetFocusedID(itemID)
					pg.navigateTarget(s, row.Peek().item)
				}).Children(func() {
					design.AgentAvatar(cur.author.name, cur.author.role, 38, p)
					renderPreview(p, item, cur.author.name, cur.channel, cur.read)
				})
				myui.Box().Style(style.Width(92), style.Height(38), style.NoShrink(true), style.Align(style.End), style.Justify(style.Center)).Children(func() {
					if !cur.focused && !cur.replyOpen && item.At > 0 {
						itemAt := item.At
						myui.Text(func() string {
							ms := now.Get()
							if ms-itemAt < time.Hour.Milliseconds() {
								return board.UnifiedShortMoment(itemAt, ms, time.Local)
							}
							return time.UnixMilli(itemAt).Format("15:04")
						}).Style(design.TextAttrs(design.RoleMuted, p)...).Style(
							style.TextColor(p.Faint), style.FontFeatures("tnum"),
							style.Position(style.Absolute), style.Right(0), style.Top(0),
							style.GroupHover(style.Opacity(0)), style.GroupFocusWithin(style.Opacity(0)),
						)
					}
					actions := myui.Row().Style(style.Align(style.Center), style.Gap(2))
					if !cur.focused && !cur.replyOpen {
						actions.Style(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.GroupFocusWithin(style.Opacity(1)))
					}
					actions.Children(func() {
						if inboxCanInlineReply(item) {
							design.IconButton("reply", uxText(s, "快速回复 (R)", "Quick Reply (R)"), cur.replyOpen, p).
								Label("inbox-reply-toggle-" + itemID).OnClick(func() { pg.ToggleInlineReply(s, itemID) })
						}
						design.IconButton("open", locales.InboxOpenTarget(), false, p).OnClick(func() { pg.navigateTarget(s, row.Peek().item) })
						design.IconButton("archive", uxText(s, "归档 (E)", "Archive (E)"), false, p).Label("Archive " + itemID).OnClick(func() { pg.ArchiveItem(s, row.Peek().item) })
					})
				})
			})
		})
		myui.Show(replyOpen.Get, func() {
			myui.Dynamic(func() {
				cur := row.Get()
				pg.renderInlineReplyBar(s, p, cur.item, cur.channel)
			})
		})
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
				design.Tag(rich.InboxKindLabel(item.Kind, item.Words.Label), rich.InboxKindTone(item.Kind), p)
			}
		})
		if body != "" && body != title {
			design.Ellipsis(body, design.RoleBody, p, style.Width(style.Percent(100)), style.MinWidth(0), style.TextColor(p.Muted))
		}
	})
}

func (pg *Page) renderShortcutHints(s *state.App, p design.Palette) {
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

func (pg *Page) renderInlineReplyBar(s *state.App, p design.Palette, item protocol.InboxItem, channel string) {
	reply := pg.ux.replies[item.Id]
	if reply == nil {
		return
	}
	draft, busy, problem := reply.draft, reply.sending, reply.problem
	label := uxText(s, "发送", "Send")
	if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
		label = uxText(s, "发评论", "Comment")
		myui.Dynamic(func() {
			target := uxText(s, "回复至工单", "Reply to issue")
			if board := boardSliceGet(s); board != nil {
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

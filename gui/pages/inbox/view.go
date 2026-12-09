package inbox

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Inbox triage route inside the desktop Shell.
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	snapshotInbox := func() (*protocol.InboxSlice, string, int, int, []protocol.InboxItem) {
		return pg.visibleItems(s)
	}

	myui.Column().
		Label("inbox-view").
		Focusable().
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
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
		}).
		Children(func() {
			myui.Dynamic(func() {
				trackSignals(s)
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
					guiui.CountPill(len(visible), p)
					myui.Box().Style(style.Width(4))
					guiui.SegmentedTabs([]guiui.LabeledSegment{
						{ID: "all", Display: locales.CommonAll(), TestLabel: "All"},
						{ID: "unread", Display: locales.InboxUnread(), TestLabel: "Unread", Count: unreadCount},
						{ID: "mentions", Display: locales.InboxMentions(), TestLabel: "Mentions", Count: mentionCount},
					}, filter, false, func(next string) {
						pg.mu.Lock()
						pg.Filter = next
						pg.mu.Unlock()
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
						OnClick(func() { pg.MarkAllRead(s) }).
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
						OnClick(func() { pg.ArchiveAll(s) }).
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
				s.PersistentScroll(p, "inbox:main", func() {
					trackSignals(s)
					inbox, _, unreadCount, _, visible := snapshotInbox()
					myui.Column().
						Style(style.Width(style.Percent(100)), style.Padding(16, 24, 24, 24), style.Gap(14)).
						Children(func() {
							// Voice Call status card (sleek Papertrails card strip)
							pg.renderVoiceCallStatusBar(s, p, inbox)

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
											guiui.CountPill(len(visible), p)
										})
										myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
											pg.renderShortcutHints(s, p)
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
										pg.renderItemRow(s, p, item, pg.isItemRead(item.Id))
									}
								})
						})
				})
			})
		})
}

func (pg *Page) renderVoiceCallStatusBar(s *shell.Shell, p components.Palette, inbox *protocol.InboxSlice) {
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

func (pg *Page) renderItemRow(s *shell.Shell, p components.Palette, item protocol.InboxItem, read bool) {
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

	focused := pg.FocusedID() == item.Id
	ux := pg.ux
	pg.mu.Lock()
	replyOpen := ux.replyingID == item.Id
	pg.mu.Unlock()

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
						pg.SetFocusedID(itemCopy.Id)
						pg.navigateTarget(s, itemCopy)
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
								pg.ToggleInlineReply(s, itemCopy.Id)
							})
					}
					components.IconButton("open", locales.InboxOpenTarget(), false, p).OnClick(func() {
						pg.navigateTarget(s, itemCopy)
					})
					components.IconButton("archive", "Archive "+item.Id, false, p).OnClick(func() {
						pg.ArchiveItem(s, itemCopy)
					})
				})
			})
		if replyOpen {
			pg.renderInlineReplyBar(s, p, itemCopy)
		}
	})
}

func (pg *Page) renderShortcutHints(s *shell.Shell, p components.Palette) {
	myui.Row().Label("inbox-shortcut-hints").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		for _, h := range [][2]string{
			{"J/K", uxText(s, "移动", "Move")},
			{"E", uxText(s, "归档", "Archive")},
			{"Enter", uxText(s, "打开", "Open")},
			{"U", uxText(s, "未读", "Unread")},
			{"R", uxText(s, "回复", "Reply")},
		} {
			myui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				components.KeyCap(h[0], p)
				myui.Text(h[1]).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
			})
		}
	})
}

func (pg *Page) renderInlineReplyBar(s *shell.Shell, p components.Palette, item protocol.InboxItem) {
	ux := pg.ux
	itemCopy := item
	placeholder := uxText(s, "输入回复内容，回车发送…", "Write a quick reply, Enter to send...")
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil {
		placeholder = uxText(s, "回复 #"+item.Target.Chat.Channel+"，回车即发送并已读…", "Reply in #"+item.Target.Chat.Channel+" (Enter to send)...")
	}
	submit := func() { pg.SendInlineReply(s, itemCopy, ux.replyDraft.Peek()) }
	myui.Row().
		Label("inbox-inline-reply-"+item.Id).
		Style(style.Width(style.Percent(100)), style.Padding(8, 16, 10, 56), style.Gap(8), style.Align(style.Center), style.Background(p.Side)).
		Children(func() {
			in := myui.TextInput(ux.replyDraft)
			in.Label("inbox-reply-input-" + item.Id)
			in.Placeholder(placeholder)
			in.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			in.AutoFocus(myui.FocusOptions{PreventScroll: true})
			in.OnSubmit(submit)
			components.ActionButtonWithIcon("send", uxText(s, "发送", "Send"), components.ButtonPrimary, p).
				Label("inbox-reply-send-" + item.Id).OnClick(submit)
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
				Label("inbox-reply-cancel-" + item.Id).OnClick(func() { pg.ToggleInlineReply(s, itemCopy.Id) })
		})
}

// ── Dashboard Overview UX (#022 Progressive Disclosure & #094 Work-State Awareness) ─

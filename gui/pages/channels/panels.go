package channels

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// RenderEmojiPicker renders the interactive EmojiPicker body inside an anchored Popover.
func (pg *Page) RenderEmojiPicker(s *state.App, p design.Palette) {
	ex := pg.getExtra()

	myui.Column().
		Label("channel-emoji-picker").
		Style(style.Width(style.Percent(100)), style.Padding(4), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				design.Text(locales.ChannelsEmojiPicker(), design.RoleMuted, p, style.TextColor(p.Ink))
				design.IconButton("close", locales.ChannelsCloseEmojipicker(), false, p).Label("emoji-picker-close").OnClick(func() {
					if ex.emojiPickerSig != nil {
						ex.emojiPickerSig.Set(false)
					}
					pg.bump(s)
				})
			})
			inp := design.BareInput(ex.emojiSearchQuery, p)
			inp.Placeholder(locales.ChannelsSearchEmojiGroups())
			inp.Style(style.Width(style.Percent(100)), style.Height(26), style.FontSize(12))
			inp.Label("emoji-picker-search")

			// Category quick-filter tabs so all 42 emojis are discoverable without typing
			myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				allLabel := "Quick"
				if s != nil && s.Locale == protocol.LocaleZh {
					allLabel = "常用"
				}
				myui.ButtonBase().Label("emoji-cat-quick").Style(
					style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM),
					style.Background(p.Side), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
				).OnClick(func() { ex.emojiSearchQuery.Set("") }).Children(func() {
					design.Text(allLabel, design.RoleCaption, p, style.TextColor(p.Muted))
				})
				for _, grp := range ChannelEmojiGroups {
					g := grp
					myui.ButtonBase().Label("emoji-cat-"+g.ID).Style(
						style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM),
						style.Background(p.Side), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
					).OnClick(func() { ex.emojiSearchQuery.Set(g.ID) }).Children(func() {
						design.Text(emojiGroupLabel(g.ID), design.RoleCaption, p, style.TextColor(p.Muted))
					})
				}
			})

			myui.Dynamic(func() {
				pickedEmojis := FilterChannelEmojis(ex.emojiSearchQuery.Get())
				myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					for idx, em := range pickedEmojis {
						emoji := em
						myui.ButtonBase().
							Label(fmt.Sprintf("emoji-pick-%d", idx)).
							Style(
								style.Width(30),
								style.Height(30),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(6),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								targetMsgID := ex.emojiPickerMsgID
								sig := ex.emojiPickerSig
								if sig != nil {
									sig.Set(false)
								}
								if targetMsgID != "" {
									_ = pg.ToggleMessageReaction(s, targetMsgID, emoji, true)
								} else if pg.ChannelDraft != nil {
									pg.ChannelDraft.Set(pg.ChannelDraft.Get() + emoji)
									pg.bump(s)
								}
							}).
							Children(func() {
								myui.Text(emoji).Style(style.FontSize(16))
							})
					}
				})
			})
		})
}

// RenderQuickSwitcher renders the ⌘J QuickSwitcher fuzzy channel/thread/DM jump modal.
func (pg *Page) RenderQuickSwitcher(s *state.App, p design.Palette, channels []protocol.Channel, sessions []protocol.SessionView) {
	ex := pg.getExtra()
	resolveTargets := func() ([]protocol.Channel, []protocol.SessionView) {
		if channels != nil || sessions != nil {
			return channels, sessions
		}
		var chs []protocol.Channel
		var sess []protocol.SessionView
		if c := collabSlicePeek(s); c != nil && c.Chat != nil {
			chs = c.Chat.Channels
		}
		if ss := sessionsSlicePeek(s); ss != nil {
			sess = ss.Sessions
		}
		return chs, sess
	}

	pickTarget := func(cur QuickSwitchTarget) {
		pg.OpenQuickSwitcher(s, false)
		switch cur.Kind {
		case "profile":
			pg.OpenDirectChannel(s, cur.AgentID)
		case "workspace":
			if s != nil && s.Store != nil && s.Store.Router != nil {
				s.Navigate("/projects?session=" + url.QueryEscape(cur.ID))
			} else {
				s.NotifyInfo(locales.ChannelsQuickSwitcherJ(), uxSwitchLabel(s, "请先打开对应项目", "Open the associated project first"))
			}
		case "session":
			s.OpenTarget(state.RouteSessions, cur.ID)
		default:
			s.OpenTarget(state.RouteChannels, cur.ID)
		}
	}
	recentIDs := func() []string {
		return append([]string(nil), getChannelUX(ex).recentChannels...)
	}

	design.Dialog(ex.quickSwitcherOpenSig, design.DialogOptions{
		ID:         "channel-quick-switcher",
		Title:      locales.ChannelsQuickSwitcherJ(),
		CloseLabel: locales.CommonClose(),
		Width:      440,
		OnClose: func() {
			pg.OpenQuickSwitcher(s, false)
		},
		Body: func() {
			myui.Column().
				Label("channel-quick-switcher").
				Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).
				Children(func() {
					selected := myui.NewSignal(0)
					myui.Watch(ex.quickSwitchQuery.Get, func(_, _ string) { selected.Set(0) })
					inp := design.BareInput(ex.quickSwitchQuery, p)
					inp.Placeholder(locales.ChannelsTypeAChannelThread())
					inp.AutoFocus()
					inp.OnTextKey(func(ev myui.TextKey) bool {
						chs, sess := resolveTargets()
						targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Peek(), recentIDs())
						limit := min(len(targets), 10)
						switch ev.Key {
						case myui.KeyEscape:
							pg.OpenQuickSwitcher(s, false)
							return true
						case myui.KeyDown, myui.KeyUp:
							if limit > 0 {
								delta := 1
								if ev.Key == myui.KeyUp {
									delta = -1
								}
								selected.Set((selected.Peek() + delta + limit) % limit)
							}
							return true
						case myui.KeyEnter:
							if limit > 0 {
								pickTarget(targets[selected.Peek()%limit])
							}
							return true
						}
						return false
					})
					inp.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(design.DefaultTypography.SizeSM.Size))
					inp.Label("switcher-input")

					myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.MaxHeight(260), style.Overflow(style.Scroll)).Children(func() {
						myui.Dynamic(func() {
							if s.Store != nil {
								if s.Store.Collab != nil {
									_ = s.Store.Collab.Get()
								}
								if s.Store.Sessions != nil {
									_ = s.Store.Sessions.Get()
								}
							}
							chs, sess := resolveTargets()
							recents := recentIDs()
							targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Get(), recents)
							if len(targets) == 0 {
								design.Text(locales.ChannelsNoMatchingChannelsOr(), design.RoleMuted, p, style.TextColor(p.Faint))
								return
							}
							recentSet := make(map[string]bool, len(recents))
							for _, id := range recents {
								recentSet[id] = true
							}
							recentBadge := "最近"
							if !isChannelZh(s) {
								recentBadge = "Recent"
							}
							limit := min(len(targets), 10)
							activeIdx := selected.Get() % limit
							for i := range limit {
								cur := targets[i]
								prefix := "#"
								switch cur.Kind {
								case "direct":
									prefix = "@"
								case "profile":
									prefix = uxSwitchLabel(s, "发起私聊 · ", "New DM · ")
								case "session":
									prefix = uxSwitchLabel(s, "查看轨迹 · ", "View run · ")
								case "workspace":
									prefix = uxSwitchLabel(s, "继续对话 · ", "Continue · ")
								}
								rowBg := style.Transparent
								if i == activeIdx {
									rowBg = p.Selected
								}
								myui.ButtonBase().
									Label("switcher-item-"+cur.Kind+"-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.MinWidth(0),
										style.Padding(7, 10, 7, 10),
										style.Gap(8),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Radius(design.DefaultRadii.SM),
										style.Background(rowBg),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										pickTarget(cur)
									}).
									Children(func() {
										myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
											design.Ellipsis(prefix+cur.Label, design.RoleBody, p, style.MinWidth(0))
											if cur.Detail != "" {
												design.Ellipsis(cur.Detail, design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
											}
										})
										if cur.Unread > 0 {
											greenUnreadPill(int(cur.Unread), p)
										} else if recentSet[cur.ID] {
											design.Tag(recentBadge, design.TagToneNeutral, p)
										}
									})
							}
						})
					})
				})
		},
	}, p)
}

// RenderChannelPanels renders the toggleable Right Drawer (Thread / Pins / Search / Channel Info & Settings).
func (pg *Page) RenderChannelPanels(
	s *state.App,
	p design.Palette,
	activeCh *protocol.Channel,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) {
	ex := pg.getExtra()
	kind := ex.rightPanelSig.Get()
	threadRoot := ex.threadRootMsg
	threadKey := activeID
	if threadRoot != nil && threadRoot.Id != "" {
		threadKey = string(threadRoot.Id)
	}
	threadReplies := append([]LocalChatMessage(nil), ex.threadReplies[threadKey]...)
	var draft *threadDraft
	if kind == ChannelPanelThread {
		draft = ex.draftForThread(threadKey)
	}
	searchHits := append([]protocol.ChatMessage(nil), ex.searchResults...)
	pinnedList := append([]protocol.ChatMessage(nil), ex.pinnedMessages...)
	previewDelInfo := ex.previewDeleteInfo
	statusNotice, noticeErr := ex.statusNotice, ex.statusNoticeIsErr

	if kind == ChannelPanelNone {
		return
	}

	title := locales.ChannelsChannelInfo()
	switch kind {
	case ChannelPanelThread:
		title = locales.ChannelsThreadReplies()
	case ChannelPanelPins:
		title = locales.ChannelsPinnedMessages()
	case ChannelPanelSearch:
		title = locales.ChannelsSearchMessages()
	}

	myui.Column().
		Label("channel-right-panel-"+string(kind)).
		Style(
			style.Width(320),
			style.MinWidth(280),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Keep the close action visible while scrolling the panel.
			myui.Row().Style(
				style.Height(44),
				style.PaddingX(14),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
				style.NoShrink(true),
			).Children(func() {
				design.Text(title, design.RoleHeading, p)
				design.IconButton("close", locales.ChannelsClosePanel(), false, p).Label("channel-panel-close").OnClick(func() {
					pg.OpenChannelPanel(s, ChannelPanelNone, nil)
				})
			})

			if statusNotice != "" {
				tone := p.Accent
				if noticeErr {
					tone = p.Berry
				}
				design.Text(statusNotice, design.RoleMuted, p, style.TextColor(tone), style.Padding(6, 12, 0, 12), style.NoShrink(true)).Label("channel-panel-notice")
			}
			myui.Column().TrackScroll(s.ScrollState("channels:panel:"+string(kind)+":"+activeID)).Style(style.Grow(1), style.Padding(12), style.Gap(10), style.Overflow(style.Scroll)).Children(func() {
				switch kind {
				case ChannelPanelThread:
					if threadRoot != nil {
						myui.Column().Style(style.Padding(10), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							design.Text(threadRoot.Name, design.RoleMuted, p, style.TextColor(p.Ink))
							design.Text(threadRoot.Text, design.RoleBody, p, style.LineHeight(1.45))
						})
					}
					for _, rep := range threadReplies {
						myui.Column().Style(style.Padding(8), style.Gap(2), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							design.Text(rep.Author, design.RoleMuted, p)
							design.Text(rep.Body, design.RoleBody, p)
						})
					}
					sendThreadReply := func() {
						pg.replyInThread(s, threadKey, threadRoot, draft)
					}
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						tIn := design.TextField(draft.text, locales.ChannelsReplyInThread2(), p)
						tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						tIn.Label("channel-thread-reply-input")
						tIn.OnSubmit(sendThreadReply)
						design.ActionButton(locales.ChannelsReply(), design.ButtonPrimary, p).Label("channel-thread-reply-send").Disabled(draft.sending.Get).OnClick(sendThreadReply)
					})

				case ChannelPanelPins:
					design.ActionButton(locales.ChannelsRefreshPins(), design.ButtonSecondary, p).Label("channel-pins-refresh").OnClick(func() {
						_ = pg.LoadChannelPins(s, activeID)
					})
					shownPins := pinnedList
					if len(shownPins) == 0 {
						for _, m := range chanMsgs {
							if m.Pinned != nil && *m.Pinned > 0 {
								shownPins = append(shownPins, m)
							}
						}
					}
					if len(shownPins) == 0 {
						pg.renderChannelPinsEmptyState(s, p)
					}
					for _, pm := range shownPins {
						cur := pm
						myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(10), style.Gap(6), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
								design.Text(cur.Name, design.RoleMuted, p, style.TextColor(p.Ink))
								design.ActionButton(locales.ChannelsUnpin(), design.ButtonGhost, p).Label("panel-unpin-" + string(cur.Id)).OnClick(func() {
									_ = pg.SetMessagePinned(s, cur.Id, false)
								})
							})
							design.Ellipsis(cur.Text, design.RoleMuted, p, style.Width(style.Percent(100)), style.MinWidth(0))
						})
					}

				case ChannelPanelSearch:
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						sIn := design.BareInput(ex.searchQuery, p)
						sIn.Placeholder(locales.ChannelsSearchMessages2())
						sIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						sIn.Label("channel-search-panel-input")
						sIn.OnSubmit(func() { _ = pg.SearchChannelMessages(s, activeID, ex.searchQuery.Get()) })
						design.ActionButton(locales.ChannelsSearch(), design.ButtonPrimary, p).Label("channel-search-panel-submit").OnClick(func() {
							_ = pg.SearchChannelMessages(s, activeID, ex.searchQuery.Get())
						})
					})
					myui.Dynamic(func() {
						rawQ := ex.searchQuery.Get()
						hits := searchHits
						if len(hits) == 0 {
							q := strings.ToLower(strings.TrimSpace(rawQ))
							if q != "" {
								for _, m := range chanMsgs {
									if strings.Contains(strings.ToLower(m.Text), q) || strings.Contains(strings.ToLower(m.Name), q) {
										hits = append(hits, m)
									}
								}
							}
						}
						if len(hits) == 0 {
							pg.renderChannelSearchEmptyState(s, p, ex, rawQ, chanMsgs)
							return
						}
						for _, hit := range hits {
							cur := hit
							myui.ButtonBase().
								Label("search-jump-"+string(cur.Id)).
								Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(8), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
								OnClick(func() {
									ex.activeMsgID = cur.Id
									ex.editMsgDraft.Set(cur.Text)
									pg.bump(s)
								}).
								Children(func() {
									design.Text(cur.Name, design.RoleMuted, p, style.TextColor(p.Ink))
									design.Ellipsis(cur.Text, design.RoleMuted, p, style.Width(style.Percent(100)), style.MinWidth(0))
								})
						}
					})

				default: // ChannelPanelInfo
					archived := activeCh != nil && activeCh.Archived != nil
					design.Text(locales.ChannelsChannelName(), design.RoleMuted, p)
					design.TextField(ex.editChName, locales.ChannelsChannelName2(), p).Style(style.Width(style.Percent(100)))
					design.Text(locales.ChannelsDescription(), design.RoleMuted, p)
					design.TextField(ex.editChDesc, locales.ChannelsDescriptionOptional(), p).Style(style.Width(style.Percent(100)))
					design.ActionButton(locales.ChannelsNameAndDescription(), design.ButtonPrimary, p).Label("channel-panel-save").OnClick(func() {
						_ = pg.UpdateChannel(s, activeID, ex.editChName.Get(), ex.editChDesc.Get())
					})
					design.Divider(p)
					notify := protocol.NotifyAll
					if activeCh != nil && activeCh.Notify != "" {
						notify = activeCh.Notify
					}
					notifyOpts := []design.SegmentedOption{
						{ID: string(protocol.NotifyAll), Label: locales.ChannelsAll(), TestLabel: "panel-notify-all"},
						{ID: string(protocol.NotifyMentions), Label: locales.ChannelsMentions(), TestLabel: "panel-notify-mentions"},
						{ID: string(protocol.NotifyNone), Label: locales.CommonMute(), TestLabel: "panel-notify-none"},
					}
					notifySel := myui.NewSignal(max(0, slices.IndexFunc(notifyOpts, func(o design.SegmentedOption) bool { return o.ID == string(notify) })))
					design.Segmented(notifySel, notifyOpts, true, p).OnChange(func() {
						_ = pg.SetChannelNotify(s, activeID, protocol.Notify(notifyOpts[notifySel.Peek()].ID))
					})
					design.Divider(p)
					pg.renderChannelResidentBindingMenu(s, p, ex, activeCh, activeID, nil)
					if activeCh != nil && activeCh.Type == protocol.ChannelTypeChannel {
						agents := pg.availableChannelAgents(ex)
						if len(agents) > 0 {
							design.Divider(p)
							design.Text(uxSwitchLabel(s, "群聊 Agent 成员", "Channel Agents"), design.RoleMuted, p)
							var curMembers []string
							if activeCh.Members != nil {
								curMembers = *activeCh.Members
							}
							myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Wrap(true)).Children(func() {
								for _, ag := range agents {
									agCopy := ag
									pid := protocol.ParticipantAgent(agCopy.Id).String()
									inChannel := slices.Contains(curMembers, pid) || slices.Contains(curMembers, agCopy.Id)
									bg, fg, bd := p.Page, p.Muted, p.Line
									if inChannel {
										bg, fg, bd = p.Accent.Alpha(0.14), p.Accent, p.Accent
									}
									lbl := strings.TrimSpace(agCopy.Name)
									if lbl == "" {
										lbl = agCopy.Id
									}
									myui.ButtonBase().
										Label("panel-member-"+agCopy.Id).
										Style(
											style.Direction(style.Horizontal), style.Height(26), style.PaddingX(8),
											style.Gap(4), style.Align(style.Center), style.Radius(design.DefaultRadii.SM),
											style.Background(bg), style.BorderWidth(1), style.BorderColor(bd),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											if inChannel {
												_ = pg.RemoveChannelMember(s, activeID, pid)
											} else {
												_ = pg.AddChannelMember(s, activeID, pid)
											}
										}).
										Children(func() {
											myui.Text(lbl).Style(design.FontSans(), style.FontSize(11.5), style.TextColor(fg), style.SingleLine(true))
										})
								}
							})
						}
					}
					design.Divider(p)

					myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						archLbl := locales.ChannelsArchive2()
						if archived {
							archLbl = locales.ChannelsUnarchive()
						}
						design.ActionButton(archLbl, design.ButtonGhost, p).Label("panel-archive-toggle").OnClick(func() {
							_ = pg.SetChannelArchived(s, activeID, !archived)
						})
						design.ActionButton(locales.ChannelsPreviewDelete(), design.ButtonGhost, p).Label("panel-delete-preview").OnClick(func() {
							_ = pg.PreviewDeleteChannel(s, activeID)
						})
						if previewDelInfo != "" {
							design.ActionButton(locales.CommonConfirmDelete(), design.ButtonDanger, p).Label("panel-delete-confirm").OnClick(func() {
								_ = pg.DeleteChannel(s, activeID)
							})
						}
					})
					if previewDelInfo != "" {
						myui.Text(previewDelInfo).Style(style.FontSize(11.5), style.TextColor(p.Berry))
					}
				}

			})
		})
}

func uxSwitchLabel(s *state.App, zh, en string) string {
	if isChannelZh(s) {
		return zh
	}
	return en
}

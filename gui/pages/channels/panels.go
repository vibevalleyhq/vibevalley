package channels

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// RenderEmojiPicker renders the interactive EmojiPicker popover (quick reactions + search + categorized groups).
func (pg *Page) RenderEmojiPicker(s *shell.Shell, p components.Palette) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	targetMsgID := ex.emojiPickerMsgID
	pg.extraMu.Unlock()

	myui.Column().
		Label("channel-emoji-picker").
		Style(
			style.Position(style.Absolute),
			style.Right(24),
			style.Bottom(104),
			style.Width(312),
			style.Padding(12),
			style.Gap(8),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.ChannelsEmojiPicker()).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				components.IconButton("close", locales.ChannelsCloseEmojipicker(), false, p).Label("emoji-picker-close").OnClick(func() {
					pg.extraMu.Lock()
					ex.emojiPickerOpen = false
					pg.extraMu.Unlock()
					s.Bump()
				})
			})
			inp := myui.TextInput(ex.emojiSearchQuery)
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
					style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Radius(components.DefaultRadii.SM),
					style.Background(p.Side), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
				).OnClick(func() { ex.emojiSearchQuery.Set("") }).Children(func() {
					myui.Text(allLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
				})
				for _, grp := range ChannelEmojiGroups {
					g := grp
					myui.ButtonBase().Label("emoji-cat-"+g.ID).Style(
						style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Radius(components.DefaultRadii.SM),
						style.Background(p.Side), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
					).OnClick(func() { ex.emojiSearchQuery.Set(g.ID) }).Children(func() {
						myui.Text(emojiGroupLabel(g.ID)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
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
								pg.extraMu.Lock()
								ex.emojiPickerOpen = false
								pg.extraMu.Unlock()
								if targetMsgID != "" {
									_ = pg.ToggleMessageReaction(s, targetMsgID, emoji, true)
								} else if pg.ChannelDraft != nil {
									pg.ChannelDraft.Set(pg.ChannelDraft.Get() + emoji)
									s.Bump()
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
func (pg *Page) RenderQuickSwitcher(s *shell.Shell, p components.Palette, channels []protocol.Channel, sessions []protocol.SessionView) {
	ex := pg.getExtra()
	resolveTargets := func() ([]protocol.Channel, []protocol.SessionView) {
		if channels != nil || sessions != nil {
			return channels, sessions
		}
		snap := pg.snapshotChannelView(s)
		return snap.Channels, snap.Sessions
	}

	pickTarget := func(cur QuickSwitchTarget) {
		pg.OpenQuickSwitcher(s, false)
		if cur.Kind == "profile" {
			_ = pg.OpenDirectChannel(s, cur.AgentID)
		} else {
			pg.switchSelectedChannel(s, cur.ID)
		}
	}
	recentIDs := func() []string {
		pg.extraMu.Lock()
		defer pg.extraMu.Unlock()
		return append([]string(nil), getChannelUXLocked(ex).recentChannels...)
	}

	components.Dialog(ex.quickSwitcherOpenSig, components.DialogOptions{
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
					inp := myui.TextInput(ex.quickSwitchQuery)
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
						case myui.KeyDown:
							if limit > 0 {
								pg.extraMu.Lock()
								ex.quickSwitchIdx = (ex.quickSwitchIdx + 1) % limit
								pg.extraMu.Unlock()
								s.Bump()
							}
							return true
						case myui.KeyUp:
							if limit > 0 {
								pg.extraMu.Lock()
								ex.quickSwitchIdx = (ex.quickSwitchIdx - 1 + limit) % limit
								pg.extraMu.Unlock()
								s.Bump()
							}
							return true
						case myui.KeyEnter:
							if limit > 0 {
								pg.extraMu.Lock()
								idx := ex.quickSwitchIdx % limit
								ex.quickSwitchIdx = 0
								pg.extraMu.Unlock()
								pickTarget(targets[idx])
								return true
							}
						}
						return false
					})
					inp.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(components.DefaultTypography.SizeSM.Size))
					inp.Label("switcher-input")

					myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.MaxHeight(260), style.Overflow(style.Scroll)).Children(func() {
						myui.Dynamic(func() {
							s.TrackRev()
							chs, sess := resolveTargets()
							recents := recentIDs()
							targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Get(), recents)
							if len(targets) == 0 {
								myui.Text(locales.ChannelsNoMatchingChannelsOr()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(components.DefaultTypography.SizeXS.Size), style.TextColor(p.Faint))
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
							pg.extraMu.Lock()
							activeIdx := ex.quickSwitchIdx % limit
							pg.extraMu.Unlock()
							for i := range limit {
								cur := targets[i]
								prefix := "#"
								if cur.Kind == "direct" || cur.Kind == "profile" {
									prefix = "@"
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
										style.Radius(components.DefaultRadii.SM),
										style.Background(rowBg),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										pickTarget(cur)
									}).
									Children(func() {
										myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
											myui.Text(prefix+cur.Label).Style(
												style.NoShrink(true),
												style.Font(components.DefaultTypography.Sans), style.FontSize(components.DefaultTypography.SizeSM.Size), style.FontWeight(500), style.TextColor(p.Ink))
											if cur.Detail != "" {
												components.EllipsisText(cur.Detail,
													style.Grow(1), style.MinWidth(0),
													style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
											}
										})
										if cur.Unread > 0 {
											greenUnreadPill(int(cur.Unread), p)
										} else if recentSet[cur.ID] {
											components.Tag(recentBadge, components.TagToneNeutral, p)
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
	s *shell.Shell,
	p components.Palette,
	activeCh *protocol.Channel,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	kind := ex.rightPanel
	threadRoot := ex.threadRootMsg
	threadKey := activeID
	if threadRoot != nil && threadRoot.Id != "" {
		threadKey = string(threadRoot.Id)
	}
	threadReplies := append([]LocalChatMessage(nil), ex.threadReplies[threadKey]...)
	searchHits := append([]protocol.ChatMessage(nil), ex.searchResults...)
	pinnedList := append([]protocol.ChatMessage(nil), ex.pinnedMessages...)
	previewDelInfo := ex.previewDeleteInfo
	statusNotice := ex.statusNotice
	pg.extraMu.Unlock()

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
			// Drawer 44px header + panel switcher pills
			myui.Row().Style(
				style.Height(44),
				style.PaddingX(14),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
				style.NoShrink(true),
			).Children(func() {
				myui.Text(title).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				components.IconButton("close", locales.ChannelsClosePanel(), false, p).Label("channel-panel-close").OnClick(func() {
					pg.OpenChannelPanel(s, ChannelPanelNone, nil)
				})
			})

			myui.Column().Style(style.Grow(1), style.Padding(12), style.Gap(10), style.Overflow(style.Scroll)).Children(func() {
				switch kind {
				case ChannelPanelThread:
					if threadRoot != nil {
						myui.Column().Style(style.Padding(10), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(threadRoot.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(threadRoot.Text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.LineHeight(1.45), style.TextColor(p.Ink))
						})
					}
					for _, rep := range threadReplies {
						myui.Column().Style(style.Padding(8), style.Gap(2), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(rep.Author).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
							myui.Text(rep.Body).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Ink))
						})
					}
					sendThreadReply := func() {
						body := strings.TrimSpace(ex.threadReplyDraft.Get())
						if body == "" {
							return
						}
						pg.extraMu.Lock()
						ex.threadReplies[threadKey] = append(ex.threadReplies[threadKey], LocalChatMessage{Author: locales.CommonYou(), Body: body})
						ex.threadReplyDraft.Set("")
						pg.extraMu.Unlock()
						if threadRoot != nil {
							_ = pg.CreateMessageThread(s, threadRoot.Id)
							pg.SendChannelMessage(s, string(threadRoot.Id), body, "")
						} else {
							pg.SendChannelMessage(s, activeID, body, "")
						}
					}
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						tIn := components.TextField(ex.threadReplyDraft, locales.ChannelsReplyInThread2(), p)
						tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						tIn.Label("channel-thread-reply-input")
						tIn.OnSubmit(sendThreadReply)
						components.ActionButton(locales.ChannelsReply(), components.ButtonPrimary, p).Label("channel-thread-reply-send").OnClick(sendThreadReply)
					})

				case ChannelPanelPins:
					components.ActionButton(locales.ChannelsRefreshPins(), components.ButtonSecondary, p).Label("channel-pins-refresh").OnClick(func() {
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
								myui.Text(cur.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
								components.ActionButton(locales.ChannelsUnpin(), components.ButtonGhost, p).Label("panel-unpin-" + string(cur.Id)).OnClick(func() {
									_ = pg.SetMessagePinned(s, cur.Id, false)
								})
							})
							components.EllipsisText(cur.Text, style.Width(style.Percent(100)), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						})
					}

				case ChannelPanelSearch:
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						sIn := myui.TextInput(ex.searchQuery)
						sIn.Placeholder(locales.ChannelsSearchMessages2())
						sIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						sIn.Label("channel-search-panel-input")
						sIn.OnSubmit(func() { _ = pg.SearchChannelMessages(s, activeID, ex.searchQuery.Get()) })
						components.ActionButton(locales.ChannelsSearch(), components.ButtonPrimary, p).Label("channel-search-panel-submit").OnClick(func() {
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
									pg.extraMu.Lock()
									ex.activeMsgID = cur.Id
									ex.editMsgDraft.Set(cur.Text)
									pg.extraMu.Unlock()
									s.Bump()
								}).
								Children(func() {
									myui.Text(cur.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
									components.EllipsisText(cur.Text, style.Width(style.Percent(100)), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
								})
						}
					})

				default: // ChannelPanelInfo
					archived := activeCh != nil && activeCh.Archived != nil
					nIn := myui.TextInput(ex.editChName)
					nIn.Placeholder(locales.ChannelsChannelName2())
					nIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					dIn := myui.TextInput(ex.editChDesc)
					dIn.Placeholder(locales.ChannelsDescription())
					dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					components.ActionButton(locales.ChannelsSaveSettings(), components.ButtonPrimary, p).Label("channel-panel-save").OnClick(func() {
						_ = pg.UpdateChannel(s, activeID, ex.editChName.Get(), ex.editChDesc.Get())
					})
					myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						components.ActionButton(locales.ChannelsAll(), components.ButtonSecondary, p).Label("panel-notify-all").OnClick(func() {
							_ = pg.SetChannelNotify(s, activeID, protocol.NotifyAll)
						})
						components.ActionButton(locales.ChannelsMentions(), components.ButtonSecondary, p).Label("panel-notify-mentions").OnClick(func() {
							_ = pg.SetChannelNotify(s, activeID, protocol.NotifyMentions)
						})
						components.ActionButton(locales.CommonMute(), components.ButtonSecondary, p).Label("panel-notify-none").OnClick(func() {
							_ = pg.SetChannelNotify(s, activeID, protocol.NotifyNone)
						})
					})
					myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						archLbl := locales.ChannelsArchive2()
						if archived {
							archLbl = locales.ChannelsUnarchive()
						}
						components.ActionButton(archLbl, components.ButtonGhost, p).Label("panel-archive-toggle").OnClick(func() {
							_ = pg.SetChannelArchived(s, activeID, !archived)
						})
						components.ActionButton(locales.ChannelsPreviewDelete(), components.ButtonGhost, p).Label("panel-delete-preview").OnClick(func() {
							_ = pg.PreviewDeleteChannel(s, activeID)
						})
						if previewDelInfo != "" {
							components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).Label("panel-delete-confirm").OnClick(func() {
								_ = pg.DeleteChannel(s, activeID)
							})
						}
					})
					if previewDelInfo != "" {
						myui.Text(previewDelInfo).Style(style.FontSize(11.5), style.TextColor(p.Berry))
					}
				}
				if statusNotice != "" {
					myui.Text(statusNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Accent))
				}
			})
		})
}

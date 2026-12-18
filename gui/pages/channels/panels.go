package channels

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// RenderEmojiPicker renders the interactive EmojiPicker body inside an anchored Popover.
func (pg *Page) RenderEmojiPicker(s *shell.Shell, p design.Palette) {
	ex := pg.channelState()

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
					pg.markViewDirty(s)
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
								pg.extraMu.Lock()
								targetMsgID := ex.emojiPickerMsgID
								sig := ex.emojiPickerSig
								pg.extraMu.Unlock()
								if sig != nil {
									sig.Set(false)
								}
								if targetMsgID != "" {
									_ = pg.ToggleMessageReaction(s, targetMsgID, emoji, true)
								} else if pg.ChannelDraft != nil {
									pg.ChannelDraft.Set(pg.ChannelDraft.Get() + emoji)
									pg.markViewDirty(s)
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
func (pg *Page) RenderQuickSwitcher(s *shell.Shell, p design.Palette, channels []protocol.Channel, sessions []protocol.SessionView) {
	ex := pg.channelState()
	design.Dialog(ex.quickSwitcherOpenSig, design.DialogOptions{
		ID:         "channel-quick-switcher",
		Title:      locales.ChannelsQuickSwitcherJ(),
		CloseLabel: locales.CommonClose(),
		Width:      440,
		OnClose: func() {
			pg.OpenQuickSwitcher(s, false)
		},
		Body: func() {
			renderQuickSwitcherBody(pg, s, p, ex, channels, sessions)
		},
	}, p)
}

func renderQuickSwitcherBody(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *channelUIState,
	channels []protocol.Channel,
	sessions []protocol.SessionView,
) {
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
				return handleQuickSwitchKey(pg, s, ex, selected, channels, sessions, ev)
			})
			inp.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(design.DefaultTypography.SizeSM.Size))
			inp.Label("switcher-input")

			myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.MaxHeight(260), style.Overflow(style.Scroll)).Children(func() {
				myui.Dynamic(func() {
					renderQuickSwitchResults(pg, s, p, ex, selected, channels, sessions)
				})
			})
		})
}

func resolveQuickSwitchTargets(s *shell.Shell, channels []protocol.Channel, sessions []protocol.SessionView) ([]protocol.Channel, []protocol.SessionView) {
	if channels != nil || sessions != nil {
		return channels, sessions
	}
	if s.Bridge == nil {
		return nil, nil
	}
	var chs []protocol.Channel
	var sess []protocol.SessionView
	if c := s.Bridge.Collab(); c != nil && c.Chat != nil {
		chs = c.Chat.Channels
	}
	if ss := s.Bridge.Sessions(); ss != nil {
		sess = ss.Sessions
	}
	return chs, sess
}

func recentQuickSwitchIDs(pg *Page, ex *channelUIState) []string {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return append([]string(nil), getChannelUXLocked(ex).recentChannels...)
}

func pickQuickSwitchTarget(pg *Page, s *shell.Shell, cur QuickSwitchTarget) {
	pg.OpenQuickSwitcher(s, false)
	switch cur.Kind {
	case "profile":
		pg.OpenDirectChannel(s, cur.AgentID)
	case "workspace":
		if pg.OnContinueSession == nil || !pg.OnContinueSession(s, cur.ID) {
			s.NotifyInfo(locales.ChannelsQuickSwitcherJ(), uxSwitchLabel(s, "请先打开对应项目", "Open the associated project first"))
		}
	case "session":
		s.OpenTarget(shell.RouteSessions, cur.ID)
	default:
		s.OpenTarget(shell.RouteChannels, cur.ID)
	}
}

func handleQuickSwitchKey(
	pg *Page,
	s *shell.Shell,
	ex *channelUIState,
	selected *myui.Signal[int],
	channels []protocol.Channel,
	sessions []protocol.SessionView,
	ev myui.TextKey,
) bool {
	chs, sess := resolveQuickSwitchTargets(s, channels, sessions)
	targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Peek(), recentQuickSwitchIDs(pg, ex))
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
			pickQuickSwitchTarget(pg, s, targets[selected.Peek()%limit])
		}
		return true
	}
	return false
}

func renderQuickSwitchResults(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *channelUIState,
	selected *myui.Signal[int],
	channels []protocol.Channel,
	sessions []protocol.SessionView,
) {
	shell.TrackSeqSig(s.CollabSeq)
	shell.TrackSeqSig(s.SessionsSeq)
	chs, sess := resolveQuickSwitchTargets(s, channels, sessions)
	recents := recentQuickSwitchIDs(pg, ex)
	targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Get(), recents)
	if len(targets) == 0 {
		design.Text(locales.ChannelsNoMatchingChannelsOr(), design.RoleMuted, p, style.TextColor(p.Faint))
		return
	}
	recentSet := make(map[string]bool, len(recents))
	for _, id := range recents {
		recentSet[id] = true
	}
	recentBadge := uxSwitchLabel(s, "最近", "Recent")
	limit := min(len(targets), 10)
	activeIdx := selected.Get() % limit
	for i := range limit {
		cur := targets[i]
		renderQuickSwitchRow(pg, s, p, cur, i == activeIdx, recentSet[cur.ID], recentBadge)
	}
}

func renderQuickSwitchRow(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	cur QuickSwitchTarget,
	active, isRecent bool,
	recentBadge string,
) {
	prefix := quickSwitchPrefix(s, cur.Kind)
	rowBg := style.Transparent
	if active {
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
			pickQuickSwitchTarget(pg, s, cur)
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
			} else if isRecent {
				design.Tag(recentBadge, design.TagToneNeutral, p)
			}
		})
}

func quickSwitchPrefix(s *shell.Shell, kind string) string {
	switch kind {
	case "direct":
		return "@"
	case "profile":
		return uxSwitchLabel(s, "发起私聊 · ", "New DM · ")
	case "session":
		return uxSwitchLabel(s, "查看轨迹 · ", "View run · ")
	case "workspace":
		return uxSwitchLabel(s, "继续对话 · ", "Continue · ")
	default:
		return "#"
	}
}

type channelPanelSnapshot struct {
	kind           ChannelPanelKind
	threadRoot     *protocol.ChatMessage
	threadKey      string
	threadReplies  []LocalChatMessage
	draft          *threadDraft
	searchHits     []protocol.ChatMessage
	pinnedList     []protocol.ChatMessage
	previewDelInfo string
	statusNotice   string
	noticeErr      bool
}

func snapshotChannelPanelState(pg *Page, ex *channelUIState, activeID string) channelPanelSnapshot {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()

	st := channelPanelSnapshot{
		kind:           ex.rightPanel,
		threadRoot:     ex.threadRootMsg,
		threadKey:      activeID,
		searchHits:     append([]protocol.ChatMessage(nil), ex.searchResults...),
		pinnedList:     append([]protocol.ChatMessage(nil), ex.pinnedMessages...),
		previewDelInfo: ex.previewDeleteInfo,
		statusNotice:   ex.statusNotice,
		noticeErr:      ex.statusNoticeIsErr,
	}
	if st.threadRoot != nil && st.threadRoot.Id != "" {
		st.threadKey = string(st.threadRoot.Id)
	}
	st.threadReplies = append([]LocalChatMessage(nil), ex.threadReplies[st.threadKey]...)
	if st.kind == ChannelPanelThread {
		st.draft = ex.draftForThread(st.threadKey)
	}
	return st
}

func channelPanelTitle(kind ChannelPanelKind) string {
	switch kind {
	case ChannelPanelThread:
		return locales.ChannelsThreadReplies()
	case ChannelPanelPins:
		return locales.ChannelsPinnedMessages()
	case ChannelPanelSearch:
		return locales.ChannelsSearchMessages()
	default:
		return locales.ChannelsChannelInfo()
	}
}

// RenderChannelPanels renders the toggleable Right Drawer (Thread / Pins / Search / Channel Info & Settings).
func (pg *Page) RenderChannelPanels(
	s *shell.Shell,
	p design.Palette,
	activeCh *protocol.Channel,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) {
	ex := pg.channelState()
	st := snapshotChannelPanelState(pg, ex, activeID)
	if st.kind == ChannelPanelNone {
		return
	}

	myui.Column().
		Label("channel-right-panel-"+string(st.kind)).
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
			renderChannelPanelHeader(pg, s, p, channelPanelTitle(st.kind))
			if st.statusNotice != "" {
				tone := p.Accent
				if st.noticeErr {
					tone = p.Berry
				}
				design.Text(st.statusNotice, design.RoleMuted, p, style.TextColor(tone), style.Padding(6, 12, 0, 12), style.NoShrink(true)).Label("channel-panel-notice")
			}
			myui.Column().TrackScroll(s.ScrollState("channels:panel:"+string(st.kind)+":"+activeID)).Style(style.Grow(1), style.Padding(12), style.Gap(10), style.Overflow(style.Scroll)).Children(func() {
				renderChannelPanelBody(pg, s, p, ex, st, activeCh, activeID, chanMsgs)
			})
		})
}

func renderChannelPanelHeader(pg *Page, s *shell.Shell, p design.Palette, title string) {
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
}

func renderChannelPanelBody(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *channelUIState,
	st channelPanelSnapshot,
	activeCh *protocol.Channel,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) {
	switch st.kind {
	case ChannelPanelThread:
		renderChannelThreadPanel(pg, s, p, st)
	case ChannelPanelPins:
		renderChannelPinsPanel(pg, s, p, activeID, st.pinnedList, chanMsgs)
	case ChannelPanelSearch:
		renderChannelSearchPanel(pg, s, p, ex, activeID, st.searchHits, chanMsgs)
	default:
		renderChannelInfoPanel(pg, s, p, ex, activeCh, activeID, st.previewDelInfo)
	}
}

func renderChannelThreadPanel(pg *Page, s *shell.Shell, p design.Palette, st channelPanelSnapshot) {
	if st.threadRoot != nil {
		myui.Column().Style(style.Padding(10), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			design.Text(st.threadRoot.Name, design.RoleMuted, p, style.TextColor(p.Ink))
			design.Text(st.threadRoot.Text, design.RoleBody, p, style.LineHeight(1.45))
		})
	}
	for _, rep := range st.threadReplies {
		myui.Column().Style(style.Padding(8), style.Gap(2), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			design.Text(rep.Author, design.RoleMuted, p)
			design.Text(rep.Body, design.RoleBody, p)
		})
	}
	sendThreadReply := func() {
		pg.replyInThread(s, st.threadKey, st.threadRoot, st.draft)
	}
	myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		tIn := design.TextField(st.draft.text, locales.ChannelsReplyInThread2(), p)
		tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
		tIn.Label("channel-thread-reply-input")
		tIn.OnSubmit(sendThreadReply)
		design.ActionButton(locales.ChannelsReply(), design.ButtonPrimary, p).Label("channel-thread-reply-send").Disabled(st.draft.sending.Get).OnClick(sendThreadReply)
	})
}

func renderChannelPinsPanel(pg *Page, s *shell.Shell, p design.Palette, activeID string, pinnedList, chanMsgs []protocol.ChatMessage) {
	design.ActionButton(locales.ChannelsRefreshPins(), design.ButtonSecondary, p).Label("channel-pins-refresh").OnClick(func() {
		_ = pg.LoadChannelPins(s, activeID)
	})
	shownPins := resolveChannelShownPins(pinnedList, chanMsgs)
	if len(shownPins) == 0 {
		pg.renderChannelPinsEmptyState(s, p)
		return
	}
	for _, pm := range shownPins {
		renderChannelPinnedMessageCard(pg, s, p, pm)
	}
}

func resolveChannelShownPins(pinnedList, chanMsgs []protocol.ChatMessage) []protocol.ChatMessage {
	if len(pinnedList) > 0 {
		return pinnedList
	}
	var shown []protocol.ChatMessage
	for _, m := range chanMsgs {
		if m.Pinned != nil && *m.Pinned > 0 {
			shown = append(shown, m)
		}
	}
	return shown
}

func renderChannelPinnedMessageCard(pg *Page, s *shell.Shell, p design.Palette, cur protocol.ChatMessage) {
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

func renderChannelSearchPanel(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState, activeID string, searchHits, chanMsgs []protocol.ChatMessage) {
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
		hits := resolveChannelSearchHits(searchHits, rawQ, chanMsgs)
		if len(hits) == 0 {
			pg.renderChannelSearchEmptyState(s, p, ex, rawQ, chanMsgs)
			return
		}
		for _, hit := range hits {
			renderChannelSearchHitButton(pg, s, p, ex, hit)
		}
	})
}

func resolveChannelSearchHits(searchHits []protocol.ChatMessage, rawQ string, chanMsgs []protocol.ChatMessage) []protocol.ChatMessage {
	if len(searchHits) > 0 {
		return searchHits
	}
	q := strings.ToLower(strings.TrimSpace(rawQ))
	if q == "" {
		return nil
	}
	var hits []protocol.ChatMessage
	for _, m := range chanMsgs {
		if strings.Contains(strings.ToLower(m.Text), q) || strings.Contains(strings.ToLower(m.Name), q) {
			hits = append(hits, m)
		}
	}
	return hits
}

func renderChannelSearchHitButton(pg *Page, s *shell.Shell, p design.Palette, ex *channelUIState, cur protocol.ChatMessage) {
	myui.ButtonBase().
		Label("search-jump-"+string(cur.Id)).
		Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(8), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
		OnClick(func() {
			pg.extraMu.Lock()
			ex.activeMsgID = cur.Id
			ex.editMsgDraft.Set(cur.Text)
			pg.extraMu.Unlock()
			pg.markViewDirty(s)
		}).
		Children(func() {
			design.Text(cur.Name, design.RoleMuted, p, style.TextColor(p.Ink))
			design.Ellipsis(cur.Text, design.RoleMuted, p, style.Width(style.Percent(100)), style.MinWidth(0))
		})
}

func renderChannelInfoPanel(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *channelUIState,
	activeCh *protocol.Channel,
	activeID, previewDelInfo string,
) {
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
	design.SegmentedControlBlock([]design.SegmentedOption{
		{ID: string(protocol.NotifyAll), Label: locales.ChannelsAll(), TestLabel: "panel-notify-all"},
		{ID: string(protocol.NotifyMentions), Label: locales.ChannelsMentions(), TestLabel: "panel-notify-mentions"},
		{ID: string(protocol.NotifyNone), Label: locales.CommonMute(), TestLabel: "panel-notify-none"},
	}, string(notify), func(next string) {
		_ = pg.SetChannelNotify(s, activeID, protocol.Notify(next))
	}, p)
	design.Divider(p)
	pg.renderChannelResidentBindingMenu(s, p, ex, activeCh, activeID, nil)
	design.Divider(p)
	renderChannelInfoDangerRow(pg, s, p, activeID, archived, previewDelInfo)
}

func renderChannelInfoDangerRow(pg *Page, s *shell.Shell, p design.Palette, activeID string, archived bool, previewDelInfo string) {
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

func uxSwitchLabel(s *shell.Shell, zh, en string) string {
	if isChannelZh(s) {
		return zh
	}
	return en
}

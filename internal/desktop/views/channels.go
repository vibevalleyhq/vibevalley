package views

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

type channelComposerExtra struct {
	pendingNoteCardID string
	pendingAttachment string
	teammatesOpen     bool
}

var (
	channelExtraMu sync.Mutex
	channelExtras  = map[*Workbench]*channelComposerExtra{}
)

func getChannelExtra(w *Workbench) *channelComposerExtra {
	channelExtraMu.Lock()
	defer channelExtraMu.Unlock()
	ex, ok := channelExtras[w]
	if !ok {
		ex = &channelComposerExtra{teammatesOpen: true}
		channelExtras[w] = ex
	}
	return ex
}

// SetPendingChannelNoteCard attaches or clears a NoteCard embed on the channel composer.
func (w *Workbench) SetPendingChannelNoteCard(s *shell.Shell, noteID string) {
	channelExtraMu.Lock()
	ex, ok := channelExtras[w]
	if !ok {
		ex = &channelComposerExtra{teammatesOpen: true}
		channelExtras[w] = ex
	}
	ex.pendingNoteCardID = strings.TrimSpace(noteID)
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

type channelSendPayload struct {
	Channel    string `json:"channel"`
	Text       string `json:"text"`
	NoteCardId string `json:"noteCardId,omitempty"`
	SendKey    string `json:"sendKey"`
}

// SendChannelMessage appends an optimistic LocalChatMessage and dispatches Bridge.CallOptimistic.
func (w *Workbench) SendChannelMessage(s *shell.Shell, channelID, body, noteCardID string) {
	text := strings.TrimSpace(body)
	noteCard := strings.TrimSpace(noteCardID)
	if channelID == "" || (text == "" && noteCard == "") {
		return
	}

	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	msgID := fmt.Sprintf("local-msg-%d", seq)
	author := "你"
	if s != nil && s.LocaleCode() == "en" {
		author = "You"
	}
	msg := LocalChatMessage{
		ID:         msgID,
		Author:     author,
		Body:       text,
		NoteCardID: noteCard,
		Optimistic: true,
	}
	if w.LocalMessages == nil {
		w.LocalMessages = make(map[string][]LocalChatMessage)
	}
	w.LocalMessages[channelID] = append(w.LocalMessages[channelID], msg)
	w.mu.Unlock()

	if w.ChannelDraft != nil {
		w.ChannelDraft.Set("")
	}
	channelExtraMu.Lock()
	if ex, ok := channelExtras[w]; ok {
		ex.pendingNoteCardID = ""
		ex.pendingAttachment = ""
	}
	channelExtraMu.Unlock()

	if s != nil && s.Bridge != nil {
		reqKey := fmt.Sprintf("collab:send:%s:%d", channelID, seq)
		_, _ = s.Bridge.CallOptimistic(
			context.Background(),
			protocol.SliceKindCollab,
			reqKey,
			"Send message to #"+channelID,
			"channel.send",
			channelSendPayload{
				Channel:    channelID,
				Text:       text,
				NoteCardId: noteCard,
				SendKey:    reqKey,
			},
		)
	}
	if s != nil {
		s.Bump()
	}
}

func (w *Workbench) renderChannelsView(s *shell.Shell) {
	p := s.Env.Palette
	collab := s.Bridge.Collab()
	if collab == nil {
		collab = &protocol.CollabSlice{}
	}
	var channels []protocol.Channel
	var mentions []protocol.UserMention
	if collab.Chat != nil {
		channels = collab.Chat.Channels
		mentions = collab.Chat.UserMentions
	}

	mentionCountByChannel := make(map[string]int, len(mentions))
	for _, m := range mentions {
		mentionCountByChannel[m.Channel]++
	}

	w.mu.RLock()
	activeID := w.SelectedChannelID
	chFilter := w.ChannelFilter
	chTab := w.ChannelTab
	w.mu.RUnlock()
	if chFilter == "" {
		chFilter = "all"
	}
	if chTab == "" {
		chTab = "chat"
	}

	if activeID == "" && len(channels) > 0 {
		for _, ch := range channels {
			if ch.Default {
				activeID = ch.Id
				break
			}
		}
		if activeID == "" {
			activeID = channels[0].Id
		}
		w.mu.Lock()
		w.SelectedChannelID = activeID
		w.mu.Unlock()
	}

	var activeCh *protocol.Channel
	for i := range channels {
		if channels[i].Id == activeID {
			activeCh = &channels[i]
			break
		}
	}

	// Exact 2-column Papertrails Chat layout matching live VDP chat-channel-light.png:
	// left 252px sidebar + right main timeline extending cleanly from top to bottom.
	myui.Row().
		Label("channels-view").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			w.renderChannelSidebar(s, p, channels, collab.ChannelSummary, mentionCountByChannel, activeID, chFilter)
			w.renderChannelTimelinePane(s, p, activeCh, activeID, chTab, mentions)
		})
}

func (w *Workbench) renderChannelSidebar(
	s *shell.Shell,
	p components.Palette,
	channels []protocol.Channel,
	summary protocol.ChannelSummary,
	mentionsByChannel map[string]int,
	activeID string,
	chFilter string,
) {
	query := ""
	if w.ChannelSearch != nil {
		query = strings.TrimSpace(strings.ToLower(w.ChannelSearch.Get()))
	}

	var visible []protocol.Channel
	var archived []protocol.Channel
	hasDirectOrch := false
	for _, ch := range channels {
		if ch.Archived != nil {
			archived = append(archived, ch)
			continue
		}
		if ch.Type == protocol.ChannelTypeDirect {
			hasDirectOrch = true
		}
		if chFilter == "channel" && ch.Type == protocol.ChannelTypeDirect {
			continue
		}
		if chFilter == "direct" && ch.Type != protocol.ChannelTypeDirect {
			continue
		}
		name := strings.ToLower(channelDisplayName(ch))
		if query != "" && !strings.Contains(name, query) && !strings.Contains(strings.ToLower(ch.Description), query) {
			continue
		}
		visible = append(visible, ch)
	}

	unreadTotal := summary.UnreadTotal
	if unreadTotal == 0 {
		for _, ch := range channels {
			if ch.Unread != nil {
				unreadTotal += *ch.Unread
			}
		}
	}

	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	teammatesOpen := ex.teammatesOpen
	channelExtraMu.Unlock()

	sessions := s.Bridge.Sessions().Sessions

	myui.Column().
		Label("channel-sidebar").
		Style(
			style.Width(288),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Sidebar 44px header (TSX ChannelSidebar.tsx:182: h-11 px-3.5 windowDrag)
			myui.Row().DragWindow().Style(
				style.Height(44),
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingX(14),
				style.Gap(6),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(s.L("频道", "Channels")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
					if unreadTotal > 0 {
						greenUnreadPill(int(unreadTotal), p)
					}
					components.IconButton("clock", s.L("运行记录", "Runs & Sessions"), false, p).OnClick(func() {
						s.Navigate(string(shell.RouteSessions))
					})
					components.IconButton("add", s.L("新建频道", "New Channel"), false, p).OnClick(func() {
						if s.Toasts != nil {
							s.Toasts.Push(time.Now(), s.L("新建频道", "New Channel"), s.L("新建频道面板已就绪", "New channel dialog ready"), components.TagToneInfo, 2*time.Second)
						}
						s.Bump()
					})
				})
			})

			// Jump-to search input + Segmented tabs (TSX ChannelSidebar.tsx:252-287)
			myui.Column().Style(style.Padding(10, 12, 8, 12), style.Gap(8), style.NoShrink(true)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
					myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						components.SearchFieldWithHint(w.ChannelSearch, s.L("跳到...", "Jump to..."), "⌘J", p)
					})
					myui.ButtonBase().Label("Search messages").Style(
						style.Width(28),
						style.Height(28),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						s.ToggleCommandPalette()
					}).Children(func() {
						components.Icon("search", 14, p.Muted)
					})
				})

				components.SegmentedControlBlock([]components.SegmentedOption{
					{ID: "all", Label: s.L("全部", "All")},
					{ID: "channel", Label: s.L("频道", "Channels")},
					{ID: "direct", Label: s.L("私聊", "Direct")},
				}, chFilter, func(next string) {
					w.mu.Lock()
					w.ChannelFilter = next
					w.mu.Unlock()
					s.Bump()
				}, p)
			})

			// Scrollable channel & local teammates list
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(2, 8, 12, 8), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
					if len(visible) == 0 {
						myui.Text(s.L("暂无匹配频道", "No matching channels")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
							style.Padding(10),
						)
					}
					for _, ch := range visible {
						w.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
					}

					// Always surface the resident Orchestrator row when not explicitly in channel list.
					if !hasDirectOrch && chFilter != "channel" {
						w.renderOrchestratorSidebarRow(s, p, activeID == "orchestrator")
					}

					// Local Teammates section ("本地队友") matching live VDP chat-channel-light.png.
					if len(sessions) > 0 && chFilter != "channel" {
						myui.Box().Style(style.Height(8))
						myui.ButtonBase().Label("toggle-local-teammates").Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(26),
							style.PaddingX(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(components.DefaultRadii.SM),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).OnClick(func() {
							channelExtraMu.Lock()
							ex.teammatesOpen = !ex.teammatesOpen
							channelExtraMu.Unlock()
							s.Bump()
						}).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
								chev := "choose"
								if !teammatesOpen {
									chev = "next"
								}
								components.Icon(chev, 10, p.Faint)
								myui.Text(s.L("本地队友", "Local Teammates")).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Muted),
								)
							})
							countPill(len(sessions), p)
						})

						if teammatesOpen {
							for _, sess := range sessions {
								sessCopy := sess
								w.renderTeammateRow(s, p, sessCopy)
							}
						}
					}

					if len(archived) > 0 {
						myui.Box().Style(style.Height(8))
						myui.Text(s.L("已归档", "ARCHIVED")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(10.5),
							style.FontWeight(600),
							style.TextColor(p.Faint),
							style.PaddingX(8),
							style.PaddingY(4),
						)
						for _, ch := range archived {
							w.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
						}
					}
				})
			})
		})
}

func (w *Workbench) renderChannelListItem(
	s *shell.Shell,
	p components.Palette,
	ch protocol.Channel,
	summary protocol.ChannelSummary,
	mentionCount int,
	selected bool,
) {
	chID := ch.Id
	display := channelDisplayName(ch)
	var unread int64
	if u, ok := summary.UnreadUnder[ch.Id]; ok {
		unread = u
	} else if ch.Unread != nil {
		unread = *ch.Unread
	} else if !selected && mentionCount > 0 && len(summary.UnreadUnder) == 0 {
		unread = int64(mentionCount)
	}
	if selected {
		unread = 0
	}

	preview := s.L("暂无消息", "No messages yet")
	timeLabel := ""
	if ch.Last != nil {
		if ch.Last.Name != "" && ch.Last.Text != "" {
			preview = ch.Last.Name + ": " + ch.Last.Text
		} else if ch.Last.Text != "" {
			preview = ch.Last.Text
		}
		if ch.Last.At > 0 {
			timeLabel = formatHHMM(ch.Last.At)
		}
	}

	bg := style.Transparent
	nameWeight := style.Weight(500)
	if selected {
		bg = p.Selected
	} else if unread > 0 {
		nameWeight = style.Weight(600)
	}

	myui.ButtonBase().
		Label("channel-item-"+ch.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 6),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedChannelID = chID
			w.mu.Unlock()
			s.Bump()
		}).
		Children(func() {
			// Active 2x14px olive left accent bar (TSX ActiveBar)
			barCol := style.Transparent
			if selected {
				barCol = p.Accent
			}
			myui.Box().Style(style.Width(2), style.Height(14), style.NoShrink(true), style.Radius(999), style.Background(barCol))

			if ch.Type == protocol.ChannelTypeDirect {
				components.AgentAvatar(display, "orchestrator", 36, p)
			} else {
				channelAvatarTile(ch.Id, display, 36, p)
			}

			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
					myui.Text(display).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(nameWeight),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					if timeLabel != "" {
						myui.Text(timeLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.Overflow(style.Clip)).Children(func() {
					maxCols := 26
					if unread > 0 {
						maxCols = 20
					}
					myui.Text(truncateDisplayCols(preview, maxCols)).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
					if unread > 0 {
						greenUnreadPill(int(unread), p)
					}
				})
			})
		})
}

func (w *Workbench) renderOrchestratorSidebarRow(s *shell.Shell, p components.Palette, selected bool) {
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("channel-item-orchestrator").
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(50),
			style.Padding(6, 8, 6, 10),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.LG),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedChannelID = "orchestrator"
			w.mu.Unlock()
			s.Bump()
		}).
		Children(func() {
			components.AgentAvatar(s.L("全能主助手", "Orchestrator"), "orchestrator", 32, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Text(s.L("全能主助手", "Orchestrator")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				hasProvider := false
				w.mu.RLock()
				for _, cfg := range w.ProviderConfigs {
					if cfg.Configured {
						hasProvider = true
						break
					}
				}
				w.mu.RUnlock()
				if hasProvider {
					myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						components.StatusDot(6, p.Leaf)
						myui.Text(s.L("在线监听", "Listening")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
				} else {
					myui.Text(s.L("不可用", "Unavailable")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
				}
			})
		})
}

func (w *Workbench) renderTeammateRow(s *shell.Shell, p components.Palette, sess protocol.SessionView) {
	name := sess.Name
	if name == "" {
		name = string(sess.Id)
	}
	sub := sess.Runtime
	if sub == "" {
		sub = "agent"
	}
	statusText := s.L("就绪", "Ready")
	dotCol := p.Leaf
	if sess.Phase.Tag == protocol.PhaseKindWorking {
		statusText = s.L("执行中", "Working")
		dotCol = p.Water
	} else if sess.Phase.Tag == protocol.PhaseKindFailed {
		statusText = s.L("异常", "Error")
		dotCol = p.Berry
	}
	sessID := string(sess.Id)

	myui.ButtonBase().
		Label("teammate-"+sessID).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(42),
			style.Padding(4, 8, 4, 10),
			style.Gap(9),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedSessionID = sessID
			w.mu.Unlock()
			s.Navigate(string(shell.RouteSessions))
		}).
		Children(func() {
			components.AgentAvatar(name, sub, 28, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				myui.Text(name).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					components.StatusDot(5, dotCol)
					myui.Text(sub+" · "+statusText).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
				})
			})
		})
}

func (w *Workbench) renderChannelTimelinePane(
	s *shell.Shell,
	p components.Palette,
	activeCh *protocol.Channel,
	activeID string,
	chTab string,
	allMentions []protocol.UserMention,
) {
	w.mu.RLock()
	localMsgs := append([]LocalChatMessage(nil), w.LocalMessages[activeID]...)
	providers := w.ProviderConfigs
	w.mu.RUnlock()

	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	pendingNote := ex.pendingNoteCardID
	pendingAttach := ex.pendingAttachment
	channelExtraMu.Unlock()

	hasConfiguredProvider := false
	for _, pc := range providers {
		if pc.Configured {
			hasConfiguredProvider = true
			break
		}
	}

	displayName := "general"
	desc := ""
	var repoName string
	if activeCh != nil {
		displayName = channelDisplayName(*activeCh)
		desc = activeCh.Description
		if activeCh.Repo != nil && *activeCh.Repo != "" {
			repoName = *activeCh.Repo
		}
	} else if activeID != "" {
		displayName = activeID
	}
	aboutLine := desc
	if repoName != "" {
		repoHint := s.L("默认仓库 ", "Default repo ") + repoName
		if aboutLine != "" {
			aboutLine += " · " + repoHint
		} else {
			aboutLine = repoHint
		}
	}

	// Collect messages for this channel from UserMentions (ordered by Number/At) + Last fallback + local optimistic.
	var chanMsgs []protocol.ChatMessage
	for _, m := range allMentions {
		if m.Channel == activeID {
			chanMsgs = append(chanMsgs, m.Message)
		}
	}
	slices.SortStableFunc(chanMsgs, func(a, b protocol.ChatMessage) int {
		if a.Number != b.Number {
			if a.Number < b.Number {
				return -1
			}
			return 1
		}
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	})

	myui.Column().
		Label("channel-timeline-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Background(p.Page)).
		Children(func() {
			// Single clean 44px channel top header matching live VDP chat-channel-light.png.
			components.Toolbar(p, func() {
				if activeCh != nil && activeCh.Type == protocol.ChannelTypeDirect {
					components.AgentAvatar(displayName, "orchestrator", 22, p)
				} else {
					myui.Box().Style(
						style.Width(22),
						style.Height(22),
						style.NoShrink(true),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Wheat.Alpha(0.16)),
						style.Align(style.Center),
						style.Justify(style.Center),
					).Children(func() {
						myui.Text("#").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(600),
							style.TextColor(p.WarnInk),
							style.NoWrap(true),
						)
					})
				}
				myui.Text(displayName).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				if aboutLine != "" {
					myui.Text(truncateDisplayCols(aboutLine, 64)).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
				}
			}, func() {
				// Mode pills: 频道 / 工单 / 定时任务
				for _, tb := range []struct {
					id    string
					icon  string
					label string
				}{
					{"chat", "chat", s.L("频道", "Chat")},
					{"issues", "issues", s.L("工单", "Issues")},
					{"crons", "clock", s.L("定时任务", "Crons")},
				} {
					tabID := tb.id
					active := chTab == tabID
					attrs := []style.Attr{
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(9),
						style.Gap(5),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Cursor(style.CursorPointer),
					}
					fg := p.Muted
					if active {
						fg = p.Ink
						attrs = append(attrs,
							style.Background(p.Selected),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						)
					} else {
						attrs = append(attrs, style.Hover(style.Background(p.Hover)))
					}
					myui.ButtonBase().Label("channel-tab-" + tabID).Style(attrs...).OnClick(func() {
						w.mu.Lock()
						w.ChannelTab = tabID
						w.mu.Unlock()
						s.Bump()
					}).Children(func() {
						components.Icon(tb.icon, 12.5, fg)
						myui.Text(tb.label).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(fg),
							style.NoWrap(true),
						)
					})
				}

				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
				components.IconButton("record", s.L("语音播报", "Voice mode"), s.Voice.Snapshot().Active, p).OnClick(func() {
					if s.Voice.Snapshot().Active {
						s.Voice.StopCall()
					} else {
						s.Voice.StartCall("voice-" + activeID)
					}
					s.Bump()
				})
				components.IconButton("search", s.L("搜索消息", "Search channel"), false, p).OnClick(func() {
					s.ToggleCommandPalette()
				})
				components.IconButton("more", s.L("更多选项", "Channel options"), false, p).OnClick(func() {
					s.Navigate(string(shell.RouteSettings))
				})
			})

			switch chTab {
			case "issues":
				w.renderChannelIssuesTab(s, p, repoName)
				return
			case "crons":
				w.renderChannelCronsTab(s, p, displayName)
				return
			}

			// Bubble-free Papertrails message timeline centered to max-w-3xl (768px) per MessageList.tsx:223.
			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				components.ScrollContainer(p, func() {
					myui.Column().
						Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(16, 16, 16, 16)).
						Children(func() {
							myui.Column().
								Label("channel-messages").
								Style(style.Width(style.Percent(100)), style.MaxWidth(768), style.Gap(16)).
								Children(func() {
									for _, msg := range chanMsgs {
										w.renderChannelMessageRow(s, p, channelMsgView{
											Author:    msg.Name,
											Role:      messageRoleHint(msg),
											Text:      msg.Text,
											At:        msg.At,
											Pinned:    msg.Pinned != nil && *msg.Pinned > 0,
											Reactions: msg.Reactions,
											Note:      msg.Note,
										})
									}
									if len(chanMsgs) == 0 && activeCh != nil && activeCh.Last != nil {
										last := activeCh.Last
										w.renderChannelMessageRow(s, p, channelMsgView{
											Author: last.Name,
											Role:   "orchestrator",
											Text:   last.Text,
											At:     last.At,
										})
									}
									for _, lm := range localMsgs {
										var nc *protocol.NoteCard
										if lm.NoteCardID != "" {
											nc = &protocol.NoteCard{
												ID:       lm.NoteCardID,
												Title:    lm.NoteCardID,
												NoteType: protocol.NoteTypeDoc,
												Version:  1,
											}
										}
										w.renderChannelMessageRow(s, p, channelMsgView{
											Author:     lm.Author,
											Role:       "owner",
											Text:       lm.Body,
											Note:       nc,
											Optimistic: lm.Optimistic,
										})
									}
									if len(chanMsgs) == 0 && (activeCh == nil || activeCh.Last == nil) && len(localMsgs) == 0 {
										components.EmptyCard(
											s.L("还没有消息", "No messages yet"),
											s.L("发一句话，或用 @ 叫队友和全能主助手一起推进任务。", "Say something or @mention a teammate or orchestrator to get started."),
											"", "", nil, p,
										)
									}
								})
						})
				})
			})

			// Bottom Composer Area matching Composer.tsx (max-w-3xl, rounded-lg border-line bg-page, no resting shadow)
			myui.Column().
				Label("channel-composer").
				Style(
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.Padding(10, 16, 14, 16),
					style.Align(style.Center),
					style.Background(p.Page),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Column().Style(
						style.Width(style.Percent(100)),
						style.MaxWidth(768),
						style.Radius(components.DefaultRadii.LG),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Overflow(style.Clip),
					).Children(func() {
						// Flush soft-rose readiness strip when no chat model API key is configured.
						if !hasConfiguredProvider && activeCh != nil && activeCh.Orchestrator != nil && *activeCh.Orchestrator != "" {
							myui.Row().Style(
								style.Width(style.Percent(100)),
								style.Padding(4, 4, 4, 12),
								style.Gap(8),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Background(p.BadSoft),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line),
							).Children(func() {
								myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
									components.Icon("warn", 13, p.Berry)
									myui.Text(s.L("回不了话：还没填对话模型的 API 密钥", "Can't reply yet: configure a chat model API key")).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Berry),
										style.NoWrap(true),
									)
								})
								myui.ButtonBase().Label(s.L("去设置", "Settings")).Style(
									style.Height(24),
									style.PaddingX(8),
									style.NoShrink(true),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(components.DefaultRadii.MD),
									style.Background(p.Page),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
								).OnClick(func() {
									s.Navigate("/settings/providers")
								}).Children(func() {
									myui.Text(s.L("去设置", "Settings")).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Berry),
										style.NoWrap(true),
									)
								})
							})
						}

						// Pending NoteCard / Attachment strip
						if pendingNote != "" || pendingAttach != "" {
							myui.Row().Style(style.Padding(8, 12, 0, 12), style.Gap(6), style.Align(style.Center)).Children(func() {
								if pendingNote != "" {
									softChip("NoteCard: "+pendingNote, p.InfoSoft, p.Water.Alpha(0.25), p.InfoInk, "notes", p.InfoInk)
									components.IconButton("close", s.L("移除笔记卡片", "Remove NoteCard"), false, p).OnClick(func() {
										w.SetPendingChannelNoteCard(s, "")
									})
								}
								if pendingAttach != "" {
									softChip(pendingAttach, p.Side, p.Line, p.Muted, "attach", p.Muted)
								}
							})
						}

						// Borderless input line (Composer.tsx:580: min-h-12 px-3 pt-2.5 pb-1.5 text-sm)
						myui.Box().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 6, 12)).Children(func() {
							inp := myui.TextInputBase(w.ChannelDraft)
							inp.Style(
								style.Width(style.Percent(100)),
								style.Height(30),
								style.Padding(0),
								style.Background(style.Transparent),
								style.BorderWidth(0),
								style.TextColor(p.Ink),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
							)
							inp.Placeholder(fmt.Sprintf("%s #%s", s.L("发送消息至", "Message"), displayName))
						})

						// Bottom composer icon bar (Composer.tsx:645: h-9 px-2 pb-1.5 gap-1)
						myui.Row().Style(style.Height(36), style.Width(style.Percent(100)), style.Padding(0, 8, 6, 8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.IconButton("mention", s.L("提及队友 (@)", "Mention (@)"), false, p).OnClick(func() {
									if w.ChannelDraft != nil {
										w.ChannelDraft.Set(w.ChannelDraft.Get() + "@")
									}
									s.Bump()
								})
								components.IconButton("command", s.L("快捷指令 (/)", "Slash command (/)"), false, p).OnClick(func() {
									if w.ChannelDraft != nil {
										w.ChannelDraft.Set("/")
									}
									s.Bump()
								})
							})

							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.IconButton("record", s.L("语音输入", "Voice dictation"), false, p).OnClick(func() {
									s.Bump()
								})
								components.IconButton("attach", s.L("添加附件", "Attach File"), pendingAttach != "", p).OnClick(func() {
									channelExtraMu.Lock()
									if ex.pendingAttachment == "" {
										ex.pendingAttachment = "screenshot.png"
									} else {
										ex.pendingAttachment = ""
									}
									channelExtraMu.Unlock()
									s.Bump()
								})
								components.IconButton("notes", s.L("挂载笔记卡片", "Attach Note"), pendingNote != "", p).OnClick(func() {
									if pendingNote == "" {
										w.SetPendingChannelNoteCard(s, "note-spec-1")
									} else {
										w.SetPendingChannelNoteCard(s, "")
									}
								})
								components.IconButton("react", s.L("表情", "Emoji"), false, p).OnClick(func() {
									s.Bump()
								})

								targetChannel := activeID
								if targetChannel == "" {
									targetChannel = "general"
								}
								canSend := (w.ChannelDraft != nil && strings.TrimSpace(w.ChannelDraft.Get()) != "") || pendingNote != ""
								sendBg := p.Side
								sendFg := p.Faint
								if canSend {
									sendBg = p.Accent
									sendFg = p.OnAccent
								}
								myui.ButtonBase().
									Label("Send").
									Tooltip(s.L("发送消息", "Send")).
									Style(
										style.Width(28),
										style.Height(28),
										style.NoShrink(true),
										style.Align(style.Center),
										style.Justify(style.Center),
										style.Radius(components.DefaultRadii.MD),
										style.Background(sendBg),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										channelExtraMu.Lock()
										noteCard := ex.pendingNoteCardID
										channelExtraMu.Unlock()
										w.SendChannelMessage(s, targetChannel, w.ChannelDraft.Get(), noteCard)
									}).
									Children(func() {
										components.Icon("send", 13.5, sendFg)
									})
							})
						})
					})
				})
		})
}

type channelMsgView struct {
	Author     string
	Role       string
	Text       string
	At         int64
	Pinned     bool
	Reactions  []protocol.Reaction
	Note       *protocol.NoteCard
	Optimistic bool
}

func (w *Workbench) renderChannelMessageRow(s *shell.Shell, p components.Palette, msg channelMsgView) {
	author := msg.Author
	if author == "" {
		author = s.L("成员", "Member")
	}
	timeText := ""
	if msg.At > 0 {
		timeText = formatChannelClock(s, msg.At)
	}

	myui.Row().
		Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Start)).
		Children(func() {
			components.AgentAvatar(author, msg.Role, 36, p)

			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				// Header row: Author (13px 600) + Time (12px 400 muted) + Pinned + Optimistic
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					myui.Text(author).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					if timeText != "" {
						myui.Text(timeText).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					}
					if msg.Pinned {
						myui.Text(s.L("已置顶", "Pinned")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
					}
					if msg.Optimistic {
						components.Tag(s.L("发送中", "Sending"), components.TagToneWait, p)
					}
				})

				// Rich message body (paragraphs, bullet lists with inline code pills, warm Shiki code blocks)
				if strings.TrimSpace(msg.Text) != "" {
					renderChannelRichBody(s, p, msg.Text)
				}

				// Crisp Papertrails NoteCard embed matching chat-channel-light.png
				if msg.Note != nil && msg.Note.ID != "" {
					w.renderChannelNoteCard(s, p, msg.Note)
				}

				// Emoji reaction pills (TSX MessageParts.tsx:421-425: rounded-full border-line bg-page px-2 py-0.5 text-xs 400 text-ink)
				if len(msg.Reactions) > 0 {
					myui.Row().Style(style.Gap(6), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
						for _, rx := range msg.Reactions {
							count := len(rx.By)
							if count == 0 {
								count = 1
							}
							myui.Row().Style(
								style.NoShrink(true),
								style.PaddingX(8),
								style.PaddingY(2),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(999),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).Children(func() {
								myui.Text(fmt.Sprintf("%s %d", rx.Emoji, count)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(400),
									style.TextColor(p.Ink),
									style.NoWrap(true),
								)
							})
						}
					})
				}
			})
		})
}

func (w *Workbench) renderChannelNoteCard(s *shell.Shell, p components.Palette, note *protocol.NoteCard) {
	nid := note.ID
	title := note.Title
	if title == "" {
		title = nid
	}
	ver := note.Version
	if ver <= 0 {
		ver = 1
	}
	typeLabel := s.L("块文档", "Doc")
	switch note.NoteType {
	case protocol.NoteTypeBase:
		typeLabel = "Base"
	case protocol.NoteTypeCanvas:
		typeLabel = s.L("白板", "Whiteboard")
	case protocol.NoteTypeMedia:
		typeLabel = s.L("媒体", "Media")
	}

	// TSX NoteCard.tsx:79-93: max-w-md (448), rounded-lg (8), px-3 py-2.5 gap-3, border-line bg-page
	myui.ButtonBase().
		Label("NoteCard "+nid).
		Style(
			style.Direction(style.Horizontal),
			style.Width(448),
			style.Padding(10, 12, 10, 12),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			s.Navigate("/notes/" + nid)
		}).
		Children(func() {
			myui.Box().Style(
				style.Width(36),
				style.Height(36),
				style.NoShrink(true),
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Side),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				components.Icon("notes", 18, p.Muted)
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(title).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					myui.Box().Style(
						style.NoShrink(true),
						style.Radius(components.DefaultRadii.XS),
						style.Background(p.Hover),
						style.PaddingX(6),
						style.PaddingY(1),
					).Children(func() {
						myui.Text(typeLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
				})
				myui.Text(fmt.Sprintf("%s %d %s", s.L("第", "v"), ver, s.L("稿", ""))).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.NoWrap(true),
				)
			})
			components.Icon("next", 12, p.Faint)
		})
}

func renderChannelRichBody(s *shell.Shell, p components.Palette, text string) {
	lines := strings.Split(text, "\n")
	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if lang, ok := strings.CutPrefix(trimmed, "```"); ok {
			lang = strings.TrimSpace(lang)
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++ // skip closing fence
			}
			codeBody := strings.Join(codeLines, "\n")
			renderChannelCodeBlock(s, p, lang, codeBody, len(codeLines))
			continue
		}
		if trimmed == "" {
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "• ") {
			bulletText := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(trimmed, "- "), "* "), "• "))
			myui.Row().Style(style.PaddingLeft(12), style.Gap(7), style.Align(style.Center)).Children(func() {
				myui.Text("•").Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				renderInlineMarkdownLine(p, bulletText)
			})
			i++
			continue
		}
		renderInlineMarkdownLine(p, lines[i])
		i++
	}
}

func renderChannelCodeBlock(s *shell.Shell, p components.Palette, lang, code string, lineCount int) {
	if lang == "" {
		lang = "text"
	}
	highlighted := widgets.ShikiHighlight(lang, code, p.Dark)
	if len(highlighted) == 0 {
		highlighted = widgets.PlainCodeLines(code, p.CodeInk)
	}
	headerMeta := fmt.Sprintf("%s · %d %s", lang, lineCount, s.L("行", "lines"))

	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Background(p.CodeBg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(components.DefaultRadii.LG),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Row().Style(
			style.Height(30),
			style.PaddingX(12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(headerMeta).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(s.L("换行", "Wrap")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				components.IconButton("copy", s.L("复制代码", "Copy code"), false, p).OnClick(func() {
					platform.ClipboardWrite(code)
				})
			})
		})
		myui.Column().Style(style.Padding(10, 14, 12, 14), style.Gap(3)).Children(func() {
			for _, line := range highlighted {
				spans := make([]myui.Span, 0, len(line.Tokens))
				for _, tok := range line.Tokens {
					fg := tok.Color
					if fg.A == 0 {
						fg = p.CodeInk
					}
					attrs := []style.Attr{
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12),
						style.TextColor(fg),
					}
					if tok.Bold {
						attrs = append(attrs, style.FontWeight(600))
					}
					if tok.Italic {
						attrs = append(attrs, style.Italic(true))
					}
					spans = append(spans, myui.Span{Text: tok.Text, Style: style.Of(attrs...)})
				}
				if len(spans) == 0 {
					spans = append(spans, myui.Span{Text: " ", Style: style.Of(style.Font(components.DefaultTypography.Mono), style.FontSize(12))})
				}
				myui.RichText(func() {
					myui.Spans(spans)
				}).PreserveSpaces().Selectable()
			}
		})
	})
}

func renderInlineMarkdownLine(p components.Palette, line string) {
	// Parse inline `code` pills and **bold** spans cleanly on warm Papertrails typography (text-base = 14px, 1.57).
	if !strings.Contains(line, "`") && !strings.Contains(line, "**") {
		myui.Text(line).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(400),
			style.LineHeight(1.57),
			style.TextColor(p.Ink),
		)
		return
	}

	parts := strings.Split(line, "`")
	if len(parts) < 3 {
		renderBoldSpans(p, line)
		return
	}

	myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
		for idx, seg := range parts {
			if seg == "" {
				continue
			}
			if idx%2 == 1 {
				myui.Box().Style(
					style.NoShrink(true),
					style.Radius(components.DefaultRadii.SM),
					style.Background(p.CodeBg),
					style.PaddingX(5),
					style.PaddingY(1),
				).Children(func() {
					myui.Text(seg).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12.5),
						style.FontWeight(400),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
				})
			} else {
				renderBoldSpans(p, strings.TrimSpace(seg))
			}
		}
	})
}

func renderBoldSpans(p components.Palette, text string) {
	if !strings.Contains(text, "**") {
		myui.Text(text).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(400),
			style.LineHeight(1.57),
			style.TextColor(p.Ink),
		)
		return
	}
	parts := strings.Split(text, "**")
	spans := make([]myui.Span, 0, len(parts))
	for i, seg := range parts {
		if seg == "" {
			continue
		}
		weight := style.Weight(400)
		if i%2 == 1 {
			weight = style.Weight(600)
		}
		spans = append(spans, myui.Span{
			Text: seg,
			Style: style.Of(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(14),
				style.FontWeight(weight),
				style.TextColor(p.Ink),
			),
		})
	}
	if len(spans) > 0 {
		myui.RichText(func() {
			myui.Spans(spans)
		})
	}
}

func (w *Workbench) renderChannelIssuesTab(s *shell.Shell, p components.Palette, repoName string) {
	board := s.Bridge.Board()
	var issues []protocol.Issue
	if board != nil {
		for _, iss := range board.Issues {
			if repoName == "" || (iss.Repo != nil && *iss.Repo == repoName) {
				issues = append(issues, iss)
			}
		}
	}
	myui.Column().Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		if len(issues) == 0 {
			components.EmptyCard(s.L("该频道暂无关联工单", "No linked issues in this channel"), "", "", "", nil, p)
			return
		}
		for _, iss := range issues {
			issID := iss.Id
			myui.ButtonBase().Label("ch-iss-"+issID).Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(8),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.ShellBorder),
				style.Cursor(style.CursorPointer),
			).OnClick(func() {
				w.mu.Lock()
				w.SelectedIssueID = issID
				w.mu.Unlock()
				s.Navigate(string(shell.RouteBoard))
			}).Children(func() {
				statusMark(normalizeBoardStatus(iss.Status), 14, p)
				myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
					style.Grow(1),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
			})
		}
	})
}

func (w *Workbench) renderChannelCronsTab(s *shell.Shell, p components.Palette, channelName string) {
	myui.Column().Style(style.Grow(1), style.Padding(24)).Children(func() {
		components.EmptyCard(
			s.L("暂无定时任务", "No scheduled crons"),
			fmt.Sprintf("%s #%s %s", s.L("在", "Schedule recurring digests or checks for"), channelName, s.L("里配置每日简报或自动巡检。", "")),
			s.L("新建定时任务", "New Cron"),
			"",
			func() {
				if s.Toasts != nil {
					s.Toasts.Push(time.Now(), s.L("定时任务", "Cron"), s.L("定时任务编辑器已就绪", "Cron editor ready"), components.TagToneInfo, 2*time.Second)
				}
				s.Bump()
			},
			p,
		)
	})
}

func channelAvatarTile(seed, display string, size float32, p components.Palette) myui.Element {
	// Exact TSX ChannelSidebar.tsx:42-59 deterministic tone hash.
	key := seed
	if key == "" {
		key = display
	}
	var h uint32
	for _, r := range key {
		h = h*31 + uint32(r)
	}
	type tonePair struct {
		base style.Color
		ink  style.Color
	}
	tones := []tonePair{
		{p.Accent, p.Accent},
		{p.Water, p.Water},
		{p.Leaf, p.OkInk},
		{p.Wheat, p.WarnInk},
		{p.Berry, p.Berry},
	}
	tp := tones[h%uint32(len(tones))]
	glyph := "#"
	trimmed := strings.TrimSpace(strings.TrimPrefix(display, "#"))
	if size >= 32 && trimmed != "" {
		rs := []rune(trimmed)
		glyph = "#" + strings.ToUpper(string(rs[0]))
	}
	fontSize := float32(12)
	if size < 32 {
		fontSize = 13
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
		style.Radius(components.DefaultRadii.MD),
		style.Background(tp.base.Alpha(0.16)),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Text(glyph).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(fontSize),
			style.FontWeight(600),
			style.TextColor(tp.ink),
			style.NoWrap(true),
		)
	})
}

func greenUnreadPill(n int, p components.Palette) myui.Element {
	return myui.Box().Style(
		style.Height(18),
		style.MinWidth(18),
		style.PaddingX(5),
		style.NoShrink(true),
		style.Radius(9),
		style.Background(p.Accent),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Text(fmt.Sprintf("%d", n)).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(10.5),
			style.FontWeight(600),
			style.TextColor(p.OnAccent),
			style.NoWrap(true),
		)
	})
}

func channelDisplayName(ch protocol.Channel) string {
	if ch.Title != "" {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" {
		return *ch.Name
	}
	return ch.Id
}

func messageRoleHint(m protocol.ChatMessage) string {
	low := strings.ToLower(m.Name + " " + m.From)
	if strings.Contains(low, "user") || strings.Contains(low, "owner") || m.Name == "你" || m.Name == "You" {
		return "owner"
	}
	if strings.Contains(low, "orchestrator") || strings.Contains(low, "助手") || strings.Contains(low, "assistant") {
		return "orchestrator"
	}
	return "worker"
}

func formatHHMM(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("15:04")
}

func formatChannelClock(s *shell.Shell, ms int64) string {
	t := time.UnixMilli(ms).UTC()
	if s.LocaleCode() == "en" {
		return t.Format("03:04 PM")
	}
	prefix := "上午"
	hour := t.Hour()
	if hour >= 12 {
		prefix = "下午"
	}
	h12 := hour % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%s %d:%02d", prefix, h12, t.Minute())
}

func truncateDisplayCols(s string, maxCols int) string {
	if maxCols <= 2 {
		return s
	}
	cols := 0
	var b strings.Builder
	for _, r := range s {
		w := 1
		if r > 0x7f {
			w = 2
		}
		if cols+w > maxCols-1 {
			b.WriteRune('…')
			return b.String()
		}
		b.WriteRune(r)
		cols += w
	}
	return s
}

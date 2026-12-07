package views

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type channelComposerExtra struct {
	pendingNoteCardID string
	pendingAttachment string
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
		ex = &channelComposerExtra{}
		channelExtras[w] = ex
	}
	return ex
}

// SetPendingChannelNoteCard attaches or clears a NoteCard embed on the channel composer.
func (w *Workbench) SetPendingChannelNoteCard(s *shell.Shell, noteID string) {
	channelExtraMu.Lock()
	ex, ok := channelExtras[w]
	if !ok {
		ex = &channelComposerExtra{}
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
	msg := LocalChatMessage{
		ID:         msgID,
		Author:     "You",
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
	w.mu.RUnlock()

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

	myui.Column().
		Label("channels-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			subtitle := fmt.Sprintf("%d channels", len(channels))
			viewHeader(p, "chat", "Channels & Orchestrator", subtitle, func() {
				if collab.ChannelSummary.UnreadTotal > 0 {
					components.Tag(fmt.Sprintf("%d unread", collab.ChannelSummary.UnreadTotal), components.TagToneWait, p)
				}
				if len(mentions) > 0 {
					components.Tag(fmt.Sprintf("%d mentions", len(mentions)), components.TagToneBad, p)
				}
				for _, conn := range collab.Connectors {
					tone := components.TagToneNeutral
					if conn.State == protocol.ConnectorStateConnected {
						tone = components.TagToneOk
					}
					components.Tag(string(conn.Id)+": "+string(conn.State), tone, p)
				}
			})

			myui.Row().
				Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
				Children(func() {
					w.renderChannelSidebar(s, p, channels, collab.ChannelSummary, mentionCountByChannel, activeID)
					w.renderChannelTimelinePane(s, p, activeCh, activeID, mentions)
				})
		})
}

func (w *Workbench) renderChannelSidebar(
	s *shell.Shell,
	p components.Palette,
	channels []protocol.Channel,
	summary protocol.ChannelSummary,
	mentionsByChannel map[string]int,
	activeID string,
) {
	activeByCategory := map[string][]protocol.Channel{}
	var archived []protocol.Channel
	var categories []string
	for _, ch := range channels {
		if ch.Archived != nil {
			archived = append(archived, ch)
			continue
		}
		cat := strings.TrimSpace(ch.Category)
		if cat == "" {
			cat = "Channels"
		}
		if _, exists := activeByCategory[cat]; !exists {
			categories = append(categories, cat)
		}
		activeByCategory[cat] = append(activeByCategory[cat], ch)
	}
	slices.Sort(categories)

	myui.Column().
		Label("channel-sidebar").
		Style(
			style.Width(240),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Padding(10),
			style.Gap(8),
		).
		Children(func() {
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					if len(channels) == 0 {
						myui.Text("No channels yet").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
						)
					}
					for _, cat := range categories {
						myui.Text(strings.ToUpper(cat)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(10.5),
							style.FontWeight(600),
							style.TextColor(p.Faint),
							style.PaddingX(6),
						)
						for _, ch := range activeByCategory[cat] {
							w.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
						}
					}
					if len(archived) > 0 {
						myui.Text("ARCHIVED").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(10.5),
							style.FontWeight(600),
							style.TextColor(p.Faint),
							style.PaddingX(6),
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
	display := ch.Title
	if display == "" && ch.Name != nil {
		display = *ch.Name
	}
	if display == "" {
		display = ch.Id
	}
	var unread int64
	if u, ok := summary.UnreadUnder[ch.Id]; ok {
		unread = u
	} else if ch.Unread != nil {
		unread = *ch.Unread
	}

	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	iconName := "chat"
	if ch.Type == protocol.ChannelTypeThread {
		iconName = "thread"
	}

	myui.ButtonBase().
		Label("channel-item-"+ch.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(30),
			style.PaddingX(8),
			style.Gap(6),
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
			components.Icon(iconName, 13, p.Muted)
			myui.Text("#"+display).Style(
				style.Grow(1),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
			if mentionCount > 0 {
				components.Tag("@"+formatCount(mentionCount), components.TagToneBad, p)
			} else if unread > 0 {
				components.PillBadge(fmt.Sprintf("%d", unread), p)
			}
		})
}

func (w *Workbench) renderChannelTimelinePane(
	s *shell.Shell,
	p components.Palette,
	activeCh *protocol.Channel,
	activeID string,
	allMentions []protocol.UserMention,
) {
	w.mu.RLock()
	localMsgs := append([]LocalChatMessage(nil), w.LocalMessages[activeID]...)
	w.mu.RUnlock()

	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	pendingNote := ex.pendingNoteCardID
	pendingAttach := ex.pendingAttachment
	channelExtraMu.Unlock()

	title := "#general"
	desc := ""
	if activeCh != nil {
		if activeCh.Title != "" {
			title = "#" + activeCh.Title
		} else {
			title = "#" + activeCh.Id
		}
		desc = activeCh.Description
	} else if activeID != "" {
		title = "#" + activeID
	}

	myui.Column().
		Label("channel-timeline-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0)).
		Children(func() {
			// Channel title bar
			myui.Row().
				Style(
					style.PaddingX(16),
					style.PaddingY(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Text(title).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(14),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						if desc != "" {
							myui.Text(desc).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						}
					})
					if activeCh != nil {
						myui.Row().Style(style.Gap(6)).Children(func() {
							if activeCh.Repo != nil && *activeCh.Repo != "" {
								components.PillBadge("repo: "+*activeCh.Repo, p)
							}
							if activeCh.Orchestrator != nil && *activeCh.Orchestrator != "" {
								components.Tag("orch: "+*activeCh.Orchestrator, components.TagToneInfo, p)
							}
						})
					}
				})

			// Timeline body
			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0), style.Padding(16)).Children(func() {
				components.ScrollContainer(p, func() {
					myui.Column().Label("channel-messages").Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
						if activeCh != nil && activeCh.Last != nil {
							last := activeCh.Last
							renderTimelineBubble(s, p, last.Name, last.Text, "", false)
						}
						for _, m := range allMentions {
							if m.Channel != activeID {
								continue
							}
							noteID := ""
							if m.Message.Note != nil {
								noteID = m.Message.Note.ID
							}
							renderTimelineBubble(s, p, m.Message.Name, m.Message.Text, noteID, false)
						}
						for _, lm := range localMsgs {
							renderTimelineBubble(s, p, lm.Author, lm.Body, lm.NoteCardID, lm.Optimistic)
						}
						if (activeCh == nil || activeCh.Last == nil) && len(localMsgs) == 0 {
							myui.Text("Start a conversation or @mention an agent...").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.TextColor(p.Faint),
							)
						}
					})
				})
			})

			// Multimodal composer
			myui.Column().
				Label("channel-composer").
				Style(
					style.Padding(12),
					style.Gap(8),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					if pendingNote != "" || pendingAttach != "" {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							if pendingNote != "" {
								components.Tag("NoteCard: "+pendingNote, components.TagToneInfo, p)
								components.IconButton("close", "Remove NoteCard", false, p).OnClick(func() {
									w.SetPendingChannelNoteCard(s, "")
								})
							}
							if pendingAttach != "" {
								components.PillBadge("Attachment: "+pendingAttach, p)
							}
						})
					}
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.IconButton("notes", "Attach Note", pendingNote != "", p).OnClick(func() {
							if pendingNote == "" {
								w.SetPendingChannelNoteCard(s, "note-spec-1")
							} else {
								w.SetPendingChannelNoteCard(s, "")
							}
						})
						components.IconButton("attach", "Attach File", pendingAttach != "", p).OnClick(func() {
							channelExtraMu.Lock()
							if ex.pendingAttachment == "" {
								ex.pendingAttachment = "screenshot.png"
							} else {
								ex.pendingAttachment = ""
							}
							channelExtraMu.Unlock()
							s.Bump()
						})
						myui.Box().Style(style.Grow(1)).Children(func() {
							components.TextField(w.ChannelDraft, "Message "+title+"...", p)
						})
						targetChannel := activeID
						if targetChannel == "" {
							targetChannel = "general"
						}
						components.ActionButton("Send", components.ButtonPrimary, p).OnClick(func() {
							channelExtraMu.Lock()
							noteCard := ex.pendingNoteCardID
							channelExtraMu.Unlock()
							w.SendChannelMessage(s, targetChannel, w.ChannelDraft.Get(), noteCard)
						})
					})
				})
		})
}

func renderTimelineBubble(s *shell.Shell, p components.Palette, author, body, noteCardID string, optimistic bool) {
	initials := "VV"
	if len(author) >= 1 {
		initials = strings.ToUpper(author[:1])
	}
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Gap(10),
			style.Padding(10),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.AvatarChip(initials, 26, p.Accent, p.OnAccent)
			myui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					myui.Text(author).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					if optimistic {
						components.Tag("Optimistic", components.TagToneWait, p)
					}
				})
				if body != "" {
					myui.Text(body).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.TextColor(p.Ink),
					)
				}
				if noteCardID != "" {
					nid := noteCardID
					myui.ButtonBase().
						Label("NoteCard "+nid).
						Style(
							style.Direction(style.Horizontal),
							style.Padding(8),
							style.Gap(8),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.LineStrong),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							s.Navigate("/notes/" + nid)
						}).
						Children(func() {
							components.Icon("notes", 14, p.Accent)
							myui.Text("NoteCard: "+nid).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Link),
							)
						})
				}
			})
		})
}

package board

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// LoadIssueChatMessages fetches channel messages for channelID via EndpointChannelMessageList.
func (pg *Page) LoadIssueChatMessages(s *shell.Shell, channelID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).chatLoading = true
	pg.extraMu.Unlock()

	msgs, err := shell.CallRPC[[]protocol.ChatMessage](context.Background(), s, protocol.EndpointChannelMessageList, protocol.ChannelMessageListInput{
		Id: channelID,
	})
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	ps.chatLoading = false
	if err == nil {
		ps.chatMessages[channelID] = msgs
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

// SendIssueChatMessage sends a message to the issue's orchestrator channel via EndpointChannelMessageSend.
func (pg *Page) SendIssueChatMessage(s *shell.Shell, channelID, text string) error {
	text = strings.TrimSpace(text)
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || text == "" {
		return nil
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	if ps.chatSending {
		pg.extraMu.Unlock()
		return nil
	}
	ps.chatSending = true
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)

	_, err := s.Bridge.CallRaw(context.Background(), protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
		Id:   channelID,
		Text: text,
	})
	pg.extraMu.Lock()
	ps = ensureBoardParityLocked(ex)
	ps.chatSending = false
	if err == nil {
		if strings.TrimSpace(ps.chatDraft.Peek()) == text {
			ps.chatDraft.Set("")
		}
		ps.chatMessages[channelID] = append(ps.chatMessages[channelID], protocol.ChatMessage{
			Id:      protocol.MessageId("local-" + channelID),
			Channel: channelID,
			Name:    locales.CommonYou(),
			Text:    text,
			At:      time.Now().UnixMilli(),
		})
	}
	pg.extraMu.Unlock()
	if err != nil {
		s.NotifyError(locales.MobileMessageFailed(), err)
	}
	ex.bumpModalMeta(s)
	return err
}

func (pg *Page) renderIssueChatDrawer(s *shell.Shell, p design.Palette, ex *boardExtraState, iss protocol.Issue) {
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	open := ps.chatDrawerOpen
	loading := ps.chatLoading
	sending := ps.chatSending
	draft := ps.chatDraft
	chID := pg.issueChannelIDLocked(ex, iss.Id)
	msgs := append([]protocol.ChatMessage(nil), ps.chatMessages[chID]...)
	pg.extraMu.Unlock()

	if !open {
		return
	}

	nowMs := time.Now().UnixMilli()
	myui.Column().
		Label("issue-chat-drawer").
		Style(
			style.Width(340),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.MinHeight(0),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(
				style.Width(style.Percent(100)), style.Height(40), style.NoShrink(true), style.PaddingX(12),
				style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8),
				style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
			).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Icon("chat", 13, p.Water)
					myui.Text(uxText(s, "与编排器对话", "Chat with Orchestrator")).Style(
						design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
					design.KeyCap("⌘.", p)
				})
				design.IconButton("close", locales.CommonClose(), false, p).
					Label("issue-chat-drawer-close").
					OnClick(func() { pg.ToggleChatDrawer(s) })
			})

			chatSV := design.ScrollContainer(p, func() {
				myui.Column().Label("issue-chat-messages").Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(8)).Children(func() {
					if loading && len(msgs) == 0 {
						myui.Text(uxText(s, "加载消息中…", "Loading messages…")).Style(
							design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
						return
					}
					if len(msgs) == 0 {
						myui.Text(uxText(s, "向编排器发送指令或询问此工单进度。", "Message the orchestrator about this issue.")).Style(
							design.FontSans(), style.FontSize(12), style.TextColor(p.Faint))
						return
					}
					for i, m := range msgs {
						who := m.Name
						if strings.TrimSpace(who) == "" {
							who = m.From
						}
						if strings.TrimSpace(who) == "" {
							who = locales.AgentsOrchestrator()
						}
						myui.Column().Label("issue-chat-msg-"+string(m.Id)).Style(
							style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10), style.Gap(4),
							style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
							style.BorderWidth(1), style.BorderColor(p.Line),
						).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Text(who).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
								if m.At > 0 {
									myui.Text(bizboard.UnifiedShortMoment(m.At, nowMs, nil)).Style(
										design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
								}
							})
							rich.VvMarkdown(p, rich.VvMarkdownProps{Source: m.Text, Size: rich.MarkdownSizeSm})
							_ = i
						})
					}
				})
			})
			chatSV.TrackScroll(s.ScrollState("board:issue:chat:" + chID))

			myui.Row().Style(
				style.Width(style.Percent(100)), style.NoShrink(true), style.Padding(10), style.Gap(6),
				style.Align(style.Center), style.Background(p.Side),
				style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
			).Children(func() {
				inp := design.BareInput(draft, p)
				inp.Label("issue-chat-input")
				inp.Placeholder(uxText(s, "发送消息给编排器…", "Message orchestrator…"))
				inp.Style(style.Grow(1), style.Height(30), style.FontSize(12))
				send := func() {
					if sending {
						return
					}
					_ = pg.SendIssueChatMessage(s, chID, draft.Peek())
				}
				inp.OnSubmit(send)
				design.ActionButtonWithIcon("send", uxText(s, "发送", "Send"), design.ButtonPrimary, p).
					Label("issue-chat-send").
					Disabled(sending).
					OnClick(send)
			})
		})
}

func (pg *Page) issueChannelIDLocked(ex *boardExtraState, issueID protocol.IssueId) string {
	convID := ensureBoardExtLocked(ex).conversationByIssue[issueID]
	if strings.TrimSpace(convID) != "" {
		return strings.TrimSpace(convID)
	}
	return "issue-" + string(issueID)
}

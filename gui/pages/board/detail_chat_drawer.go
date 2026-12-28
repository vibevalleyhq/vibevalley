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
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// SendIssueChatMessage sends a message to the issue's orchestrator channel via OpChannelMessageSend.
func (pg *Page) SendIssueChatMessage(s *state.App, channelID, text string) error {
	text = strings.TrimSpace(text)
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || text == "" {
		return nil
	}
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	if ps.chatSending {
		return nil
	}
	ps.chatSending = true
	ex.bumpModalMeta(s)

	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: text,
	})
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
		if fetched, fErr := s.Bridge.Call(context.Background(), protocol.OpChannelMessageList, protocol.ChannelMessageListInput{Id: channelID}); fErr == nil && len(fetched) > 0 {
			ps.chatMessages[channelID] = fetched
		}
	} else {
		s.NotifyError(locales.MobileMessageFailed(), err)
	}
	ex.bumpModalMeta(s)
	return err
}

func (pg *Page) renderIssueChatDrawer(s *state.App, p design.Palette, ex *boardExtraState, iss protocol.Issue) {
	ps := ensureBoardParity(ex)
	if ps.chatOpenSig == nil || !ps.chatOpenSig.Get() {
		return
	}
	sending := ps.chatSending
	draft := ps.chatDraft
	chID := pg.issueChannelID(iss.Id)
	msgs := ps.chatMessages[chID]
	chatAsync := ps.chatAsync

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
					myui.Text(locales.BoardChatWithOrchestrator()).Style(
						design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
					design.KeyCap("⌘.", p)
				})
				design.IconButton("close", locales.CommonClose(), false, p).
					Label("issue-chat-drawer-close").
					OnClick(func() { pg.ToggleChatDrawer(s) })
			})

			chatSV := design.ScrollContainer(p, func() {
				myui.Column().Label("issue-chat-messages").Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(8)).Children(func() {
					if len(msgs) == 0 {
						myui.Show(func() bool {
							return chatAsync != nil && myui.IsPending(func() { _ = chatAsync.Get() })
						}, func() {
							myui.Text(locales.BoardLoadingMessages()).Style(
								design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
						}, func() {
							myui.Text(locales.BoardMessageTheOrchestratorAboutThis()).Style(
								design.FontSans(), style.FontSize(12), style.TextColor(p.Faint))
						})
						return
					}
					for _, m := range msgs {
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
				inp.Placeholder(locales.BoardMessageOrchestrator())
				inp.Style(style.Grow(1), style.Height(30), style.FontSize(12))
				send := func() {
					if sending {
						return
					}
					_ = pg.SendIssueChatMessage(s, chID, draft.Peek())
				}
				inp.OnSubmit(send)
				design.ActionButtonWithIcon("send", locales.MobileSendAction(), design.ButtonPrimary, p).
					Label("issue-chat-send").
					Disabled(sending).
					OnClick(send)
			})
		})
}

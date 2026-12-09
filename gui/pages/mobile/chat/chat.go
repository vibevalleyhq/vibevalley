// Package chat implements VibeValley Mobile's Channels & Coordinator conversation screen,
// reusing internal/client/rich GPU Markdown rendering and real-time CollabSlice updates.
package chat

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// Screen holds retained mobile chat message list and composer state.
type Screen struct {
	messages      *myui.Signal[[]protocol.ChatMessage]
	loadedChannel string
	loadedSeq     int64
	draft         *myui.Signal[string]
	sending       *myui.Signal[bool]
	streamCache   *rich.StreamDocEngineCache
}

// New creates a mobile Chat Screen controller.
func New() *Screen {
	return &Screen{
		messages: myui.NewSignalFunc([]protocol.ChatMessage{}, func(a, b []protocol.ChatMessage) bool {
			return len(a) == len(b) && slices.EqualFunc(a, b, func(x, y protocol.ChatMessage) bool {
				return x.Id == y.Id && x.Revision == y.Revision && x.Text == y.Text
			})
		}),
		draft:       myui.NewSignal(""),
		sending:     myui.NewSignal(false),
		streamCache: rich.NewStreamDocEngineCache(64),
	}
}

// Render mounts the mobile channel selector, rich Markdown timeline, and touch composer.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Store.Env.Palette

	type loadKey struct {
		channel string
		seq     int64
	}
	myui.Watch(func() loadKey {
		collabSeq := s.Store.CollabSeq.Get()
		_ = s.Store.Rev.Get()
		activeCh, _ := resolveActiveChannel(s, s.SelectedChannel.Get())
		return loadKey{channel: activeCh, seq: collabSeq}
	}, func(cur, _ loadKey) {
		if cur.channel != "" && (sc.loadedChannel != cur.channel || sc.loadedSeq != cur.seq) {
			sc.loadedChannel = cur.channel
			sc.loadedSeq = cur.seq
			sc.loadMessages(s, cur.channel)
		}
	})

	hasMessages := myui.NewMemo(func() bool {
		return len(sc.messages.Get()) > 0
	})

	myui.Column().
		Label("mobile-chat-screen").
		Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).
		Children(func() {
			myui.Dynamic(func() {
				_ = s.Store.CollabSeq.Get()
				_ = s.Store.Rev.Get()
				activeCh, channels := resolveActiveChannel(s, s.SelectedChannel.Get())
				if len(channels) == 0 {
					return
				}
				myui.Row().
					Label("mobile-channel-pills").
					Style(
						style.Width(style.Fill),
						style.PaddingX(12),
						style.PaddingY(8),
						style.Gap(6),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						for i := range channels {
							ch := channels[i]
							variant := design.ButtonSecondary
							if ch.Id == activeCh {
								variant = design.ButtonPrimary
							}
							name := ch.Id
							if ch.Name != nil && *ch.Name != "" {
								name = *ch.Name
							}
							design.ActionButton(name, variant, p).
								Label("mobile-channel-pill-" + ch.Id).
								OnClick(func() {
									s.SelectedChannel.Set(ch.Id)
									device.HapticSelection()
								})
						}
					})
			})

			design.ScrollContainer(p, func() {
				myui.Column().
					Label("mobile-chat-messages").
					Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).
					Children(func() {
						myui.Show(hasMessages, func() {
							myui.For(sc.messages, func(msg protocol.ChatMessage) protocol.MessageId {
								return msg.Id
							}, func(msg protocol.ChatMessage) {
								shell.Card("mobile-msg-"+string(msg.Id), p, func() {
									sender := msg.Name
									if sender == "" {
										sender = msg.From
									}
									myui.Text(sender).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(600),
										style.TextColor(p.Muted),
									)
									rich.RenderMarkdown(p, rich.VvMarkdownProps{
										Source:       msg.Text,
										Width:        320,
										Cache:        s.Store.Env.LayoutCache,
										Highlight:    widgets.ShikiHighlight,
										StreamEngine: sc.streamCache.Get("mobile-msg:"+string(msg.Id), false, false),
									})
								})
							})
						}, func() {
							shell.EmptyState("chat", locales.MobileChatPlaceholder(), p)
						})
					})
			})

			myui.Row().
				Label("mobile-chat-composer").
				Style(
					style.Width(style.Fill),
					style.Padding(10),
					style.Gap(8),
					style.Align(style.Center),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					design.TextField(sc.draft, locales.MobileChatPlaceholder(), p).
						ReturnKey(myui.ReturnSend).
						OnSubmit(func() {
							sc.sendMessage(s)
						}).
						Label("mobile-chat-input").
						Style(style.Grow(1))
					design.ActionButton(locales.MobileSendAction(), design.ButtonPrimary, p).
						Label("mobile-chat-send").
						Disabled(sc.sending).
						OnClick(func() {
							sc.sendMessage(s)
						})
				})
		})
}

func (sc *Screen) loadMessages(s *shell.Shell, channelID string) {
	_ = s.Tasks.Go("mobile-chat-list", func(ctx context.Context) {
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointChannelMessageList.Op(), protocol.ChannelMessageListInput{
			Id: channelID,
		})
		if err != nil {
			return
		}
		var list []protocol.ChatMessage
		if json.Unmarshal(rep.Payload, &list) != nil {
			return
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.messages.Set(slices.Clone(list))
		})
	})
}

func (sc *Screen) sendMessage(s *shell.Shell) {
	text := strings.TrimSpace(sc.draft.Peek())
	if text == "" || sc.sending.Peek() {
		return
	}
	channelID, _ := resolveActiveChannel(s, strings.TrimSpace(s.SelectedChannel.Peek()))
	if channelID == "" {
		return
	}
	sc.draft.Set("")
	sc.sending.Set(true)
	_ = s.Tasks.Go("mobile-chat-send", func(ctx context.Context) {
		_, err := s.Store.Bridge.Call(ctx, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
			Id:   channelID,
			Text: text,
		})
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.sending.Set(false)
			if err != nil {
				sc.draft.Set(text)
				return
			}
			device.HapticSuccess()
			sc.loadMessages(s, channelID)
		})
	})
}

func resolveActiveChannel(s *shell.Shell, requested string) (string, []protocol.Channel) {
	collab := s.Store.Bridge.Collab()
	if collab == nil || collab.Chat == nil || len(collab.Chat.Channels) == 0 {
		return requested, nil
	}
	channels := collab.Chat.Channels
	if requested != "" {
		for _, ch := range channels {
			if ch.Id == requested || (ch.Name != nil && strings.EqualFold(*ch.Name, requested)) {
				return ch.Id, channels
			}
		}
	}
	for _, ch := range channels {
		if ch.Default {
			return ch.Id, channels
		}
	}
	return channels[0].Id, channels
}

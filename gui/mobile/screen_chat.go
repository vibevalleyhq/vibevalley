package mobile

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type destination struct{ server, channel string }

type composer struct {
	draft, notice      *myui.Signal[string]
	sending, uncertain *myui.Signal[bool]
	reload             *myui.Signal[uint64]
	sendKey, submitted string
}

type chatScreen struct {
	drafts  map[destination]*composer
	chooser *myui.Signal[bool]
}

func newChatScreen() *chatScreen {
	return &chatScreen{
		drafts:  make(map[destination]*composer),
		chooser: myui.NewSignal(false),
	}
}

func (sc *chatScreen) composer(dest destination) *composer {
	if d := sc.drafts[dest]; d != nil {
		return d
	}
	d := &composer{
		draft:     myui.NewSignal(""),
		notice:    myui.NewSignal(""),
		sending:   myui.NewSignal(false),
		uncertain: myui.NewSignal(false),
		reload:    myui.NewSignal[uint64](0),
	}
	sc.drafts[dest] = d
	return d
}

func (sc *chatScreen) render(a *App, routeChannelID string, p design.Palette) {
	isDetail := routeChannelID != ""
	requestedID := func() string {
		if isDetail {
			return routeChannelID
		}
		return a.Store.Router.Query("channel")
	}

	myui.Column().Label("mobile-chat-screen").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		myui.Dynamic(func() {
			_ = a.Store.Collab.Get()
			id, channels := resolveActiveChannel(a, requestedID())
			if len(channels) == 0 {
				return
			}
			title := locales.MobileChannelsHeader()
			for _, ch := range channels {
				if ch.Id == id {
					title = channelTitle(ch)
					break
				}
			}
			myui.Row().Style(style.Width(style.Fill), style.PaddingX(10), style.PaddingTop(8), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if isDetail && !a.Store.Router.InSystemStack() && a.Store.Router.CanGoBack() {
					ActionButton(locales.MobileBack(), design.ButtonGhost, p).OnClick(a.CloseChannel)
				}
				myui.ButtonBase().Key("mobile-channel-picker").Label(locales.MobileChannelsHeader()+" · "+title).Style(style.Direction(style.Horizontal), style.Height(48), style.Grow(1), style.MinWidth(0), style.PaddingX(12), style.Gap(8), style.Align(style.Center), style.Background(p.Selected), style.Radius(design.DefaultRadii.MD)).Children(func() {
					design.Ellipsis(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
					design.Icon("choose", 16, p.Ink)
				}).OnClick(func() { sc.chooser.Set(true) })
			})
		})
		BottomSheet(sc.chooser, locales.MobileChannelsHeader(), nil, p, func() {
			design.ScrollContainer(p, func() {
				myui.Column().Label("mobile-channel-list").Style(style.Width(style.Fill), style.Padding(12), style.Gap(6)).Children(func() {
					design.Text(locales.MobileChannelsHeader(), design.RoleHeading, p)
					myui.Dynamic(func() {
						_ = a.Store.Collab.Get()
						id, channels := resolveActiveChannel(a, requestedID())
						for _, ch := range channels {
							Choice(channelTitle(ch), id == ch.Id, p).Key("mobile-channel-pill-" + ch.Id).OnClick(func() {
								sc.chooser.Set(false)
								if isDetail {
									a.OpenChannel(ch.Id)
									return
								}
								a.Store.Router.Replace("/chat?channel=" + url.QueryEscape(ch.Id))
								device.HapticSelection()
							})
						}
					})
				})
			}).TrackScroll(a.ScrollState("mobile:chat:channels"))
		})
		// Mount a fresh read when the identity changes. NewAsync drops responses from
		// disposed owners, including a late A response after A -> B -> A.
		type channelView struct {
			dest      destination
			recipient string
		}
		myui.DynamicOn(func() channelView {
			_ = a.Store.Collab.Get()
			id, channels := resolveActiveChannel(a, requestedID())
			view := channelView{dest: destination{a.Store.Bridge.RemoteURL(), id}}
			for _, ch := range channels {
				if ch.Id == id {
					view.recipient = channelTitle(ch)
					if ch.Type != protocol.ChannelTypeDirect {
						view.recipient = "#" + strings.TrimPrefix(view.recipient, "#")
					}
					break
				}
			}
			return view
		}, func(view channelView) {
			dest := view.dest
			if dest.channel == "" {
				EmptyState("chat", locales.MobileNoChannel(), p)
				return
			}
			d := sc.composer(dest)
			d.render(a, dest, p, view.recipient)
		})
	})
}

func channelTitle(ch protocol.Channel) string {
	if ch.Name != nil && strings.TrimSpace(*ch.Name) != "" {
		return *ch.Name
	}
	return ch.Id
}

type listKey struct {
	seq    int64
	reload uint64
}

func messages(ctx context.Context, b *bridge.Bridge, dest destination) ([]protocol.ChatMessage, error) {
	if dest.server != b.RemoteURL() {
		return nil, context.Canceled
	}
	return b.Call(ctx, protocol.OpChannelMessageList, protocol.ChannelMessageListInput{Id: dest.channel})
}

func (d *composer) render(a *App, dest destination, p design.Palette, recipient string) {
	data := myui.NewAsync(func() listKey { return listKey{a.Store.Collab.Get().Seq, d.reload.Get()} }, func(ctx context.Context, _ listKey) ([]protocol.ChatMessage, error) {
		return messages(ctx, a.Store.Bridge, dest)
	})
	design.ScrollContainer(p, func() {
		AsyncContent(p, data, func(list []protocol.ChatMessage) {
			if len(list) == 0 {
				EmptyState("chat", locales.MobileNoMessages(), p)
				return
			}
			width := max(1, myui.Current().Size().Get().Width-50)
			myui.Column().Label("mobile-chat-messages").Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
				for _, msg := range list {
					if msg.Channel != "" && msg.Channel != dest.channel {
						continue
					}
					Card("mobile-msg-"+string(msg.Id), p, func() {
						sender := msg.Name
						if sender == "" {
							sender = msg.From
						}
						design.Text(sender, design.RoleHeading, p, style.TextColor(p.Muted))
						rich.RenderMarkdown(p, rich.VvMarkdownProps{
							Source:             msg.Text,
							Width:              width,
							AllowInteractiveUI: true,
							Cache:              a.Store.Env.LayoutCache,
							Highlight:          design.ShikiHighlight,
						})
						for _, file := range msg.Attachments {
							design.Text(file.Name, design.RoleMuted, p)
						}
					})
				}
			})
		})
	}).TrackScroll(a.ScrollState("mobile:chat:msgs:" + dest.channel))
	Notice(d.notice, p)
	myui.Row().Label("mobile-chat-composer").Style(style.Width(style.Fill), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Background(p.Elevated), style.NoShrink(true)).Children(func() {
		input := TextField(d.draft, locales.MobilePostTo(recipient), p)
		input.ReturnKey(myui.ReturnSend).OnSubmit(func() {
			if !input.Composing() {
				d.send(a, dest)
			}
		}).Key("mobile-chat-input").Style(style.Grow(1))
		myui.Show(d.uncertain, func() {
			ActionButton(locales.MobileCheckStatus(), design.ButtonSecondary, p).Disabled(d.sending).OnClick(func() { d.check(a, dest) })
		}, func() {
			ActionButton(locales.MobileSendAction(), design.ButtonPrimary, p).Key("mobile-chat-send").Disabled(func() bool {
				return d.sending.Get() || strings.TrimSpace(d.draft.Get()) == ""
			}).OnClick(func() { d.send(a, dest) })
		})
	})
}

func (d *composer) send(a *App, dest destination) {
	text := strings.TrimSpace(d.draft.Peek())
	if text == "" || d.sending.Peek() || d.uncertain.Peek() {
		return
	}
	active, _ := resolveActiveChannel(a, a.activeChannelParam())
	if active == "" || active != dest.channel || dest.server != a.Store.Bridge.RemoteURL() {
		d.notice.Set(locales.MobileTargetUnavailable())
		return
	}
	if d.submitted != text || d.sendKey == "" {
		d.sendKey = kitcore.PrefixedID("mobile")
		d.submitted = text
	}
	key := d.sendKey
	d.notice.Set(locales.ChannelsSending())
	d.sending.Set(true)
	_ = a.Tasks.Go("mobile-chat-send", func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		err := a.Store.Bridge.CallVoid(ctx, protocol.OpChannelMessageSend, protocol.SayRequest{Id: dest.channel, Text: text, SendKey: &key})
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		a.Store.DispatchUI(func() {
			d.sending.Set(false)
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
					d.uncertain.Set(true)
					d.notice.Set(locales.BoardResultUnknown())
				} else {
					d.notice.Set(locales.MobileMessageFailed())
				}
				return
			}
			d.confirm(a, dest)
		})
	})
}

// Checking an uncertain send only reads messages. Explicit retries of the same
// text keep the original send key so the server can deduplicate them.
func (d *composer) check(a *App, dest destination) {
	if d.sending.Peek() || !d.uncertain.Peek() {
		return
	}
	d.sending.Set(true)
	_ = a.Tasks.Go("mobile-chat-check", func(ctx context.Context) {
		list, err := messages(ctx, a.Store.Bridge, dest)
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		a.Store.DispatchUI(func() {
			d.sending.Set(false)
			if err != nil {
				d.notice.Set(locales.BoardResultUnknown())
				return
			}
			for _, msg := range list {
				if msg.SendKey != nil && *msg.SendKey == d.sendKey && (msg.Channel == "" || msg.Channel == dest.channel) {
					d.confirm(a, dest)
					return
				}
			}
			d.uncertain.Set(false)
			d.notice.Set(locales.BoardResultUnknown())
		})
	})
}

func (d *composer) confirm(a *App, dest destination) {
	if strings.TrimSpace(d.draft.Peek()) == d.submitted {
		d.draft.Set("")
	}
	d.submitted, d.sendKey = "", ""
	d.uncertain.Set(false)
	d.notice.Set(locales.MobileMessageSent())
	d.reload.Update(func(n uint64) uint64 { return n + 1 })
	active, _ := resolveActiveChannel(a, a.activeChannelParam())
	if a.ActiveTabIndex() == TabChat && active == dest.channel && dest.server == a.Store.Bridge.RemoteURL() {
		device.HapticSuccess()
	}
}

func resolveActiveChannel(a *App, requested string) (string, []protocol.Channel) {
	if a == nil || a.Store == nil || a.Store.Collab == nil {
		return "", nil
	}
	c := a.Store.Collab.Peek()
	if c.Chat == nil || len(c.Chat.Channels) == 0 {
		return "", nil
	}
	channels := c.Chat.Channels
	if requested != "" {
		for _, ch := range channels {
			if ch.Id == requested {
				return ch.Id, channels
			}
		}
		return "", channels
	}
	for _, ch := range channels {
		if ch.Default {
			return ch.Id, channels
		}
	}
	return channels[0].Id, channels
}

package shell

import (
	"crypto/rand"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type shareRecipient struct{ id, name, audience string }

func shareRecipients(channels []protocol.Channel) []shareRecipient {
	var out []shareRecipient
	for _, ch := range channels {
		if ch.Type != protocol.ChannelTypeChannel || ch.Archived != nil || strings.TrimSpace(ch.Id) == "" {
			continue
		}
		name := ch.Id
		if ch.Name != nil && strings.TrimSpace(*ch.Name) != "" {
			name = strings.TrimSpace(*ch.Name)
		}
		scope := locales.ShareChannelMembers()
		if ch.Visibility != nil {
			switch *ch.Visibility {
			case protocol.ChannelVisibilityPublic:
				scope = locales.SharePublicAudience()
			case protocol.ChannelVisibilityPrivate:
				scope = locales.SharePrivateAudience()
			}
		}
		out = append(out, shareRecipient{ch.Id, name, scope})
	}
	return out
}

// ShareToChannel returns a preview opener. The sender must deliver done on the UI thread.
// Resolve the same ID, name and visibility again at confirmation, independent of list order.
func ShareToChannel(p design.Palette, title string, channels func() []protocol.Channel, send func(protocol.SayRequest, func(error))) func(text string) {
	open, busy := myui.NewSignal(false), myui.NewSignal(false)
	selected, notice, body := myui.NewSignal(""), myui.NewSignal(""), myui.NewSignal("")
	choices := myui.NewSignalFunc([]shareRecipient{}, nil)
	recipient := myui.NewMemo(func() shareRecipient {
		id := selected.Get()
		for _, r := range choices.Get() {
			if r.id == id {
				return r
			}
		}
		return shareRecipient{}
	})
	// A timeout can follow a successful send. Only reuse the key while retrying
	// the same preview and recipient, never after changing the destination.
	var sendKey *string
	myui.Watch(selected.Get, func(id, _ string) {
		sendKey = nil
		if id != "" {
			notice.Set("")
		}
	})
	confirm := func() {
		target := recipient.Peek()
		if !open.Peek() || busy.Peek() || target.id == "" || strings.TrimSpace(body.Peek()) == "" {
			return
		}
		current := shareRecipients(channels())
		if !slices.Contains(current, target) {
			selected.Set("")
			choices.Set(current)
			notice.Set(locales.ShareChannelChanged())
			return
		}
		busy.Set(true)
		notice.Set("")
		if sendKey == nil {
			sendKey = new(rand.Text())
		}
		send(protocol.SayRequest{Id: target.id, Text: body.Peek(), SendKey: sendKey}, func(err error) {
			busy.Set(false)
			if err != nil {
				notice.Set(locales.ShareSendFailed())
				return
			}
			open.Set(false)
		})
	}
	design.Dialog(open, design.DialogOptions{
		ID: "share-channel", Title: title, CloseLabel: locales.CommonClose(),
		Body: func() {
			myui.Dynamic(func() {
				list := choices.Get()
				if len(list) == 0 {
					design.Text(locales.MobileNoChannel(), design.RoleMuted, p)
					return
				}
				opts := make([]design.SelectOption, 0, len(list))
				for _, r := range list {
					opts = append(opts, design.SelectOption{Value: r.id, Label: "#" + r.name})
				}
				design.Select(selected, nil, opts, locales.ShareChooseChannel(), p).Disabled(busy)
			})
			myui.Dynamic(func() {
				r := recipient.Get()
				if r.id != "" {
					design.Text(r.audience+" · "+r.id, design.RoleMuted, p)
				}
			})
			design.ScrollContainer(p, func() {
				myui.Text(body).Style(design.FontSans(), style.FontSize(14), style.TextColor(p.Ink), style.Width(style.Fill))
			}).Style(style.Grow(0), style.MaxHeight(160), style.Padding(10), style.Background(p.Side), style.Radius(design.DefaultRadii.MD))
			myui.Dynamic(func() {
				if msg := notice.Get(); msg != "" {
					design.Text(msg, design.RoleBody, p, style.TextColor(p.Berry))
				}
			})
		},
		Footer: func() {
			design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).Disabled(busy).OnClick(func() { open.Set(false) })
			myui.Dynamic(func() {
				r := recipient.Get()
				label := locales.MobileSendAction()
				if r.id != "" {
					label = locales.ShareSendTo(r.name)
				}
				design.ActionButton(label, design.ButtonPrimary, p).Disabled(func() bool { return busy.Get() || r.id == "" || strings.TrimSpace(body.Get()) == "" }).OnClick(confirm)
			})
		},
	}, p)
	return func(text string) {
		if busy.Peek() || open.Peek() {
			return
		}
		sendKey = nil
		selected.Set("")
		notice.Set("")
		body.Set(text)
		choices.Set(shareRecipients(channels()))
		open.Set(true)
	}
}

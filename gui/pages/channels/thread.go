package channels

import (
	"crypto/rand"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// A thread owns its input and retry identity independently of the channel composer.
type threadDraft struct {
	text               *myui.Signal[string]
	sending            *myui.Signal[bool]
	submitted, sendKey string
	threadID           string
}

func (ex *channelComposerExtra) draftForThread(key string) *threadDraft {
	if d := ex.threadDrafts[key]; d != nil {
		return d
	}
	d := &threadDraft{text: myui.NewSignal(""), sending: myui.NewSignal(false)}
	ex.threadDrafts[key] = d
	return d
}

func (pg *Page) replyInThread(s *shell.Shell, key string, root *protocol.ChatMessage, d *threadDraft) {
	raw := d.text.Peek()
	body := strings.TrimSpace(raw)
	if d.sending.Peek() || body == "" || s == nil || s.Bridge == nil {
		return
	}
	if key == "" || root == nil || root.Id == "" {
		s.NotifyError(locales.ChannelThreadNotReady(), nil)
		return
	}
	d.sending.Set(true)
	if d.submitted != body || d.sendKey == "" {
		d.submitted, d.sendKey = body, rand.Text()
	}
	sendKey := d.sendKey
	send := func(id string) {
		req := protocol.SayRequest{Id: id, Text: body, SendKey: &sendKey}
		s.RunRPCAsync("reply-in-thread-"+key, 10*time.Second, protocol.EndpointChannelMessageSend.Op(), req, func(_ bridge.CallReply, err error) {
			d.sending.Set(false)
			if err != nil {
				s.NotifyError(locales.ChannelReplyNotSent(), err)
				return
			}
			d.submitted, d.sendKey = "", ""
			if d.text.Peek() == raw {
				d.text.Set("")
			}
			ex := pg.getExtra()
			pg.extraMu.Lock()
			ex.threadReplies[key] = append(ex.threadReplies[key], LocalChatMessage{Author: locales.CommonYou(), Body: body})
			pg.extraMu.Unlock()
			pg.bump(s)
		})
	}
	if d.threadID != "" {
		send(d.threadID)
		return
	}
	shell.CallRPCAsync[string](s, "open-thread-"+key, 10*time.Second, protocol.EndpointChannelThreadCreate, protocol.ChannelThreadCreateInput{Id: root.Id}, func(id string, err error) {
		if err != nil || strings.TrimSpace(id) == "" {
			d.sending.Set(false)
			s.NotifyError(locales.ChannelThreadNotReady(), err)
			return
		}
		d.threadID = id
		send(id)
	})
}

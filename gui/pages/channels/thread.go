package channels

import (
	"crypto/rand"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// A thread owns its input, fetched messages, and retry identity independently of the channel composer.
type threadDraft struct {
	text               *myui.Signal[string]
	sending            *myui.Signal[bool]
	submitted, sendKey string
	threadID           string
	messages           []protocol.ChatMessage
	fetchedSeq         int64
	fetched            bool
	loading            bool
}

func (ex *channelComposerExtra) draftForThread(key string) *threadDraft {
	if d := ex.threadDrafts[key]; d != nil {
		return d
	}
	d := &threadDraft{text: myui.NewSignal(""), sending: myui.NewSignal(false)}
	ex.threadDrafts[key] = d
	return d
}

func (pg *Page) ensureThreadLoaded(s *state.App, key string, root *protocol.ChatMessage, d *threadDraft) {
	if s == nil || s.Bridge == nil || d == nil || root == nil || root.Id == "" || d.loading {
		return
	}
	var seq int64
	if col := collabSlicePeek(s); col != nil {
		seq = col.Seq
		if d.threadID == "" && col.Chat != nil {
			for _, ch := range col.Chat.Channels {
				if ch.Type == protocol.ChannelTypeThread && ch.Root != nil && *ch.Root == root.Id {
					d.threadID = ch.Id
					break
				}
			}
		}
	}
	if d.threadID == "" {
		return
	}
	if d.fetched && d.fetchedSeq == seq {
		return
	}
	d.loading = true
	inSyncCall := true
	s.CallOp("channels-load-thread-"+key, 10*time.Second, protocol.OpChannelMessageList, protocol.ChannelMessageListInput{Id: d.threadID}, func(msgs []protocol.ChatMessage, err error) {
		d.loading = false
		if err == nil {
			d.messages = msgs
			d.fetched = true
			d.fetchedSeq = seq
		}
		if !inSyncCall {
			pg.bump(s)
		}
	})
	inSyncCall = false
}

func (pg *Page) replyInThread(s *state.App, key string, root *protocol.ChatMessage, d *threadDraft) {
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
		s.CallOpVoid("channels-reply-in-thread-"+key, 10*time.Second, protocol.OpChannelMessageSend, req, func(err error) {
			d.sending.Set(false)
			if err != nil {
				s.NotifyError(locales.ChannelReplyNotSent(), err)
				return
			}
			d.submitted, d.sendKey = "", ""
			if d.text.Peek() == raw {
				d.text.Set("")
			}
			d.fetched = false
			d.fetchedSeq = -1
			ex := pg.getExtra()
			ex.threadReplies[key] = append(ex.threadReplies[key], LocalChatMessage{Author: locales.CommonYou(), Body: body})
			pg.ensureThreadLoaded(s, key, root, d)
			pg.bump(s)
		})
	}
	if d.threadID != "" {
		send(d.threadID)
		return
	}
	s.CallOp("channels-open-thread-"+key, 10*time.Second, protocol.OpChannelThreadCreate, protocol.ChannelThreadCreateInput{Id: root.Id}, func(id string, err error) {
		if err != nil || strings.TrimSpace(id) == "" {
			d.sending.Set(false)
			s.NotifyError(locales.ChannelThreadNotReady(), err)
			return
		}
		d.threadID = id
		send(id)
	})
}

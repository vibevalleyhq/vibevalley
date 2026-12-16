package channels

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// Each channel owns a draft. Only the active draft's text is bound to the shared
// editor. Async completions retain the original draft even while it is parked.
type channelDraft struct {
	text              string
	composerCaret     int
	pendingNoteCardID string
	pendingAttachment string
	pendingAttachID   string
	pendingAttachImg  myui.ImageSource
	pickedNames       []PickedChannelName
	replyingMsg       *protocol.ChatMessage
	statusNotice      string
	statusNoticeIsErr bool
	uploadGeneration  uint64
	uploading         bool
	retry             channelIntent
	sendKey           string
	sending           bool
	deliveryError     string
}

// draftFor is called with extraMu held, including when a file picker returns late.
func (ex *channelComposerExtra) draftFor(activeID, targetID string) *channelDraft {
	if activeID == targetID {
		return ex.channelDraft
	}
	d := ex.draftByChannel[targetID]
	if d == nil {
		d = &channelDraft{}
		ex.draftByChannel[targetID] = d
	}
	return d
}

type channelIntent struct {
	wireText, noteID, attachmentID string
	reply                          int64
}

func (d *channelDraft) intent(text, note string) channelIntent {
	i := channelIntent{wireText: SpellOutChannelMentions(strings.TrimSpace(text), d.pickedNames), noteID: note, attachmentID: d.pendingAttachID}
	if d.replyingMsg != nil {
		i.reply = d.replyingMsg.Number
	}
	return i
}

// SendChannelMessage keeps the editable input until the server acknowledges
// this particular intent. A retry of a failed intent reuses only its own key.
func (pg *Page) SendChannelMessage(s *shell.Shell, channelID, body, noteCardID string) {
	channelID = strings.TrimSpace(channelID)
	if s == nil || s.Bridge == nil || channelID == "" {
		return
	}
	ex := pg.getExtra()
	active := pg.SelectedChannel()
	text := strings.TrimSpace(body)
	if text == "/" && s.Route != shell.RouteInbox {
		return
	}
	note := strings.TrimSpace(noteCardID)
	pg.extraMu.Lock()
	// Inbox replies have a separate editor. They must not borrow an open channel's context.
	fromComposer := active == channelID && s.Route != shell.RouteInbox
	d := &channelDraft{}
	if fromComposer {
		d = ex.channelDraft
		if note == "" {
			note = d.pendingNoteCardID
		}
	}
	if d.uploading || d.sending || text == "" && note == "" && d.pendingAttachID == "" {
		pg.extraMu.Unlock()
		return
	}
	intent := d.intent(text, note)
	if d.sendKey == "" || d.retry != intent {
		d.sendKey = kitcore.NewToken()
		d.retry = intent
	}
	key := d.sendKey
	d.sending = true
	d.deliveryError = ""
	d.statusNotice, d.statusNoticeIsErr = locales.ChannelsSending(), false
	if fromComposer {
		clearChannelScrollAnchorLocked(ex)
	}
	pg.extraMu.Unlock()
	req := protocol.SayRequest{Id: channelID, Text: intent.wireText, SendKey: &key}
	if intent.reply > 0 {
		req.ReplyTo = &intent.reply
	}
	if intent.attachmentID != "" {
		req.Attachments = &[]string{intent.attachmentID}
	}
	if note != "" {
		req.ViewContext = &protocol.NoteViewContext{NoteId: note, NoteType: protocol.NoteTypeDoc, Title: note}
	}
	pg.mu.Lock()
	pg.LocalMessages[channelID] = append(pg.LocalMessages[channelID], LocalChatMessage{ID: key, Author: locales.CommonYou(), Body: text, NoteCardID: note, Optimistic: true})
	pg.mu.Unlock()
	if fromComposer && ex.scrollState != nil {
		ex.scrollState.ScrollTo(0, math.MaxFloat32)
	}
	bumpIntSignal(ex.timelineRev)
	pg.bump(s)
	s.RunRPCAsync("send-channel-message", 15*time.Second, protocol.EndpointChannelMessageSend.Op(), req, func(_ bridge.CallReply, err error) {
		if err != nil {
			pg.mu.Lock()
			pg.LocalMessages[channelID] = slices.DeleteFunc(pg.LocalMessages[channelID], func(m LocalChatMessage) bool { return m.ID == key })
			pg.mu.Unlock()
		}
		pg.extraMu.Lock()
		activeNow := ex.channelDraft == d
		d.sending = false
		if activeNow {
			d.text = pg.ChannelDraft.Peek()
		}
		clearText := false
		if err != nil {
			d.statusNotice, d.statusNoticeIsErr = locales.MobileMessageFailed(), true
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				d.statusNotice = locales.ChannelsCheckDelivery()
			}
			d.deliveryError = d.statusNotice
		} else {
			d.statusNotice, d.statusNoticeIsErr = "", false
			clearText = d.acknowledge(body) && activeNow
		}
		message := d.statusNotice
		ex.timelineCacheValid = false
		pg.extraMu.Unlock()
		if clearText {
			pg.ChannelDraft.Set("")
		}
		if err != nil && !activeNow {
			s.NotifyError(channelID+" · "+message, nil)
		}
		bumpIntSignal(ex.timelineRev)
		pg.bump(s)
	})
}

// acknowledge settles the originally submitted intent. Later edits belong to a new message.
func (d *channelDraft) acknowledge(body string) bool {
	intent := d.retry
	clearText := false
	d.deliveryError = ""
	d.retry, d.sendKey = channelIntent{}, ""
	// Settle the pieces that were sent without discarding newer edits
	// or carrying an already-sent attachment into the next message.
	current := d.intent(d.text, d.pendingNoteCardID)
	if d.text == body && current.wireText == intent.wireText {
		d.text, d.pickedNames = "", nil
		d.composerCaret = 0
		clearText = true
	}
	if current.noteID == intent.noteID {
		d.pendingNoteCardID = ""
	}
	if current.attachmentID == intent.attachmentID {
		d.pendingAttachment, d.pendingAttachID, d.pendingAttachImg = "", "", nil
	}
	if current.reply == intent.reply {
		d.replyingMsg = nil
	}
	return clearText
}

func (pg *Page) confirmDelivery(s *shell.Shell, channelID string, delivered map[string]bool) {
	if len(delivered) == 0 {
		return
	}
	ex := pg.getExtra()
	selected := pg.SelectedChannel()
	pg.extraMu.Lock()
	d := ex.channelDraft
	if selected != channelID {
		d = ex.draftByChannel[channelID]
	}
	if d == nil || d.deliveryError == "" || !delivered[d.sendKey] {
		pg.extraMu.Unlock()
		return
	}
	if selected == channelID {
		d.text = pg.ChannelDraft.Peek()
	}
	if d.statusNotice == d.deliveryError {
		d.statusNotice, d.statusNoticeIsErr = "", false
	}
	clearText := d.acknowledge(d.text) && selected == channelID
	pg.extraMu.Unlock()
	if clearText {
		pg.ChannelDraft.Set("")
	}
	pg.bump(s)
}

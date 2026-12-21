package channels

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// Each channel owns a draft with its own canonical reactive text signal.
// pg.ChannelDraft always aliases the active channel's text signal with zero shadow copies.
type channelDraft struct {
	text              *myui.Signal[string]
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

func newChannelDraft() *channelDraft {
	return &channelDraft{text: myui.NewSignal("")}
}

func (ex *channelComposerExtra) draftFor(activeID, targetID string) *channelDraft {
	if activeID == targetID {
		return ex.channelDraft
	}
	d := ex.draftByChannel[targetID]
	if d == nil {
		d = newChannelDraft()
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
func (pg *Page) SendChannelMessage(s *state.App, channelID, body, noteCardID string) {
	channelID = strings.TrimSpace(channelID)
	if s == nil || s.Bridge == nil || channelID == "" {
		return
	}
	ex := pg.getExtra()
	active := pg.SelectedChannel()
	text := strings.TrimSpace(body)
	if text == "/" && s.CurrentRoute() != state.RouteInbox {
		return
	}
	note := strings.TrimSpace(noteCardID)
	// Inbox replies have a separate editor. They must not borrow an open channel's context.
	fromComposer := active == channelID && s.CurrentRoute() != state.RouteInbox
	d := newChannelDraft()
	if fromComposer {
		d = ex.channelDraft
		if note == "" {
			note = d.pendingNoteCardID
		}
	}
	if d.uploading || d.sending || text == "" && note == "" && d.pendingAttachID == "" {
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
		clearChannelScrollAnchor(ex)
	}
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
	pg.LocalMessages[channelID] = append(pg.LocalMessages[channelID], LocalChatMessage{ID: key, Author: locales.CommonYou(), Body: text, NoteCardID: note, Optimistic: true})
	if fromComposer && ex.scrollState != nil {
		ex.scrollState.ScrollTo(0, math.MaxFloat32)
	}
	bumpIntSignal(ex.timelineRev)
	pg.bump(s)
	s.CallOpVoid(pg.ensureTasks(), "channels-send-channel-message", 15*time.Second, protocol.OpChannelMessageSend, req, func(err error) {
		if err != nil {
			pg.LocalMessages[channelID] = slices.DeleteFunc(pg.LocalMessages[channelID], func(m LocalChatMessage) bool { return m.ID == key })
		}
		activeNow := ex.channelDraft == d
		d.sending = false
		if err != nil {
			d.statusNotice, d.statusNoticeIsErr = locales.MobileMessageFailed(), true
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				d.statusNotice = locales.ChannelsCheckDelivery()
			}
			d.deliveryError = d.statusNotice
		} else {
			d.statusNotice, d.statusNoticeIsErr = "", false
			d.acknowledge(body)
		}
		message := d.statusNotice
		ex.timelineCacheValid = false
		if err != nil && !activeNow {
			s.NotifyError(channelID+" · "+message, nil)
		}
		bumpIntSignal(ex.timelineRev)
		pg.bump(s)
	})
}

// acknowledge settles the originally submitted intent. Later edits belong to a new message.
func (d *channelDraft) acknowledge(body string) {
	intent := d.retry
	d.deliveryError = ""
	d.retry, d.sendKey = channelIntent{}, ""
	// Settle the pieces that were sent without discarding newer edits
	// or carrying an already-sent attachment into the next message.
	curText := ""
	if d.text != nil {
		curText = d.text.Peek()
	}
	current := d.intent(curText, d.pendingNoteCardID)
	if curText == body && current.wireText == intent.wireText {
		if d.text != nil {
			d.text.Set("")
		}
		d.pickedNames = nil
		d.composerCaret = 0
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
}

func (pg *Page) confirmDelivery(s *state.App, channelID string, delivered map[string]bool) {
	if len(delivered) == 0 {
		return
	}
	ex := pg.getExtra()
	selected := pg.SelectedChannel()
	d := ex.channelDraft
	if selected != channelID {
		d = ex.draftByChannel[channelID]
	}
	if d == nil || d.deliveryError == "" || !delivered[d.sendKey] {
		return
	}
	if d.statusNotice == d.deliveryError {
		d.statusNotice, d.statusNoticeIsErr = "", false
	}
	curText := ""
	if d.text != nil {
		curText = d.text.Peek()
	}
	d.acknowledge(curText)
	pg.bump(s)
}

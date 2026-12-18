package channels

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestComposerAttachmentAndQuoteStayWithOriginalChannel(t *testing.T) {
	pg, s, tr := newSeededChannelsHarness(t)
	s.Navigate(string(shell.RouteChannels))
	pg.SwitchSelectedChannel(s, "general")
	pg.ChannelDraft.Set("A @Ada")
	pg.SetPendingChannelNoteCard(s, "spec-A")
	pg.SetChannelReplyingMessage(s, &protocol.ChatMessage{Id: "msg-A", Channel: "general", Number: 7})
	ex := pg.channelState()
	ex.pickedNames = []PickedChannelName{{Shown: "@Ada", Token: "@agent:ada"}}
	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op != protocol.EndpointAttachmentCreate.Op() {
			return bridge.CallReply{}, nil
		}
		var req protocol.AttachmentUpload
		if err := json.Unmarshal(payload, &req); err != nil {
			t.Fatal(err)
		}
		if req.Name == "A.txt" {
			// In headless mode RunServerAction completes inline, so switch before returning the reply.
			pg.SwitchSelectedChannel(s, "release-ops")
			if pg.ChannelDraft.Peek() != "" || pg.ReplyingMessage() != nil || pg.PendingNoteCardID() != "" || len(ex.pickedNames) > 0 {
				t.Fatal("A draft leaked into B")
			}
			pg.ChannelDraft.Set("B")
			pg.SetPendingChannelNoteCard(s, "spec-B")
			pg.SetChannelReplyingMessage(s, &protocol.ChatMessage{Id: "msg-B", Channel: "release-ops", Number: 2})
			if err := pg.UploadChannelAttachment(s, "B.txt", "text/plain", []byte("B")); err != nil {
				t.Fatal(err)
			}
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"att-A"}`)}, nil
		}
		return bridge.CallReply{Payload: json.RawMessage(`{"id":"att-B"}`)}, nil
	}
	if err := pg.UploadChannelAttachment(s, "A.txt", "text/plain", []byte("A")); err != nil {
		t.Fatal(err)
	}
	check := func(body, attachment, note, reply string) {
		t.Helper()
		msg := pg.ReplyingMessage()
		if pg.ChannelDraft.Peek() != body || ex.pendingAttachID != attachment || pg.PendingNoteCardID() != note || msg == nil || msg.Id != reply {
			t.Fatalf("mixed composer %q %q %q %+v", pg.ChannelDraft.Peek(), ex.pendingAttachID, pg.PendingNoteCardID(), msg)
		}
	}
	check("B", "att-B", "spec-B", "msg-B")
	pg.LocateChannel(s, "general")
	check("A @Ada", "att-A", "spec-A", "msg-A")
	if SpellOutChannelMentions(pg.ChannelDraft.Peek(), ex.pickedNames) != "A @agent:ada" {
		t.Fatal("lost mention token")
	}
	pg.SetSelectedChannel("release-ops")
	check("B", "att-B", "spec-B", "msg-B")
	tr.callFn = func(string, json.RawMessage) (bridge.CallReply, error) {
		return bridge.CallReply{}, errors.New("upload denied")
	}
	if err := pg.uploadChannelAttachmentFor(s, "general", "new.txt", "text/plain", nil); err == nil {
		t.Fatal("upload unexpectedly accepted")
	}
	check("B", "att-B", "spec-B", "msg-B")
	pg.SwitchSelectedChannel(s, "general")
	check("A @Ada", "att-A", "spec-A", "msg-A")
	if _, bad := pg.StatusNotice(); !bad {
		t.Fatal("missing A attachment error")
	}
}

func TestSendKeepsDraftAndRetriesExactlyOneIntent(t *testing.T) {
	pg, s, tr := newSeededChannelsHarness(t)
	s.Navigate(string(shell.RouteChannels))
	pg.SwitchSelectedChannel(s, "general")
	pg.ChannelDraft.Set("@Ada ready")
	pg.SetPendingChannelNoteCard(s, "note-A")
	pg.SetChannelReplyingMessage(s, &protocol.ChatMessage{Id: "quoted", Number: 8, Channel: "general"})
	ex := pg.channelState()
	ex.pickedNames = []PickedChannelName{{Shown: "@Ada", Token: "@agent:ada"}}
	ex.pendingAttachID, ex.pendingAttachment = "att-A", "A.txt"
	var calls []protocol.SayRequest
	send := func() { pg.SendChannelMessage(s, pg.SelectedChannel(), pg.ChannelDraft.Peek(), pg.PendingNoteCardID()) }
	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op != protocol.EndpointChannelMessageSend.Op() {
			return bridge.CallReply{}, nil
		}
		var req protocol.SayRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			t.Fatal(err)
		}
		if req.SendKey == nil || *req.SendKey == "" {
			t.Fatal("missing send key")
		}
		calls = append(calls, req)
		switch len(calls) {
		case 1:
			send()
			pg.SwitchSelectedChannel(s, "release-ops")
			pg.ChannelDraft.Set("B")
			return bridge.CallReply{}, context.DeadlineExceeded
		case 2:
			return bridge.CallReply{}, errors.New("rejected")
		case 3:
			pg.SwitchSelectedChannel(s, "release-ops")
		}
		return bridge.CallReply{}, nil
	}
	send()
	if len(calls) != 1 || len(pg.LocalMessagesFor("general")) != 0 || pg.ChannelDraft.Peek() != "B" {
		t.Fatalf("timeout crossed drafts or left false echo: %v", calls)
	}
	pg.SwitchSelectedChannel(s, "general")
	if _, isErr := pg.StatusNotice(); !isErr {
		t.Fatal("missing timeout notice")
	}
	send()
	if len(calls) != 2 || *calls[0].SendKey != *calls[1].SendKey || len(pg.LocalMessagesFor("general")) != 0 {
		t.Fatal("retry was not idempotent")
	}
	if pg.ChannelDraft.Peek() != "@Ada ready" || pg.PendingNoteCardID() != "note-A" || pg.ReplyingMessage() == nil || ex.pendingAttachID != "att-A" {
		t.Fatal("failed send lost draft")
	}
	for _, r := range calls {
		if r.Text != "@agent:ada ready" || r.Id != "general" || r.Attachments == nil || !slices.Equal(*r.Attachments, []string{"att-A"}) || r.ViewContext == nil || r.ViewContext.NoteId != "note-A" || r.ReplyTo == nil || *r.ReplyTo != 8 {
			t.Fatalf("incomplete intent %+v", r)
		}
	}
	pg.SetChannelReplyingMessage(s, nil)
	send()
	if len(calls) != 3 || *calls[1].SendKey == *calls[2].SendKey || calls[2].ReplyTo != nil {
		t.Fatal("changed reply target reused the previous intent")
	}
	if pg.ChannelDraft.Peek() != "B" {
		t.Fatal("late A success erased B")
	}
	pg.SwitchSelectedChannel(s, "general")
	if pg.ChannelDraft.Peek() != "" || ex.pendingAttachment != "" || pg.PendingNoteCardID() != "" || len(pg.LocalMessagesFor("general")) != 1 {
		t.Fatal("confirmed A was not settled")
	}
	pg.ChannelDraft.Set("same")
	send()
	pg.ChannelDraft.Set("same")
	send()
	if len(calls) != 5 || *calls[3].SendKey == *calls[4].SendKey {
		t.Fatal("new identical text after success did not get a fresh key")
	}
	restarted := New()
	defer restarted.Close()
	restarted.SetSelectedChannel("general")
	restarted.ChannelDraft.Set("same")
	restarted.SendChannelMessage(s, "general", "same", "")
	if len(calls) != 6 || *calls[3].SendKey == *calls[5].SendKey || *calls[0].SendKey == *calls[5].SendKey {
		t.Fatal("send key reused after restart")
	}
}

func TestLateUploadAndSendDoNotOverwriteNewerEdits(t *testing.T) {
	pg, s, tr := newSeededChannelsHarness(t)
	s.Navigate(string(shell.RouteChannels))
	pg.SwitchSelectedChannel(s, "general")
	ex := pg.channelState()
	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAttachmentCreate.Op():
			var upload protocol.AttachmentUpload
			if err := json.Unmarshal(payload, &upload); err != nil {
				t.Fatal(err)
			}
			if upload.Name == "first.txt" {
				if err := pg.UploadChannelAttachment(s, "second.txt", "text/plain", []byte("second")); err != nil {
					t.Fatal(err)
				}
				return bridge.CallReply{Payload: json.RawMessage(`{"id":"old"}`)}, nil
			}
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"new"}`)}, nil
		case protocol.EndpointChannelMessageSend.Op():
			pg.ChannelDraft.Set("next draft")
			pg.SetPendingChannelNoteCard(s, "new-note")
			pg.SetChannelReplyingMessage(s, &protocol.ChatMessage{Channel: "general", Number: 12})
		}
		return bridge.CallReply{}, nil
	}
	if err := pg.UploadChannelAttachment(s, "first.txt", "text/plain", []byte("first")); err != nil {
		t.Fatal(err)
	}
	if ex.pendingAttachID != "new" || ex.pendingAttachment != "second.txt" {
		t.Fatal("slow upload replaced the later selection")
	}
	pg.ChannelDraft.Set("sending now")
	pg.SetChannelReplyingMessage(s, &protocol.ChatMessage{Channel: "general", Number: 11})
	pg.SendChannelMessage(s, "general", pg.ChannelDraft.Peek(), "")
	if pg.ChannelDraft.Peek() != "next draft" || pg.PendingNoteCardID() != "new-note" || pg.ReplyingMessage() == nil || pg.ReplyingMessage().Number != 12 {
		t.Fatal("outgoing acknowledgment cleared newer input")
	}
	if ex.pendingAttachID != "" || ex.pendingAttachment != "" {
		t.Fatal("outgoing attachment should not be sent twice")
	}
}

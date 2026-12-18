package channels

import (
	"context"
	"encoding/json"
	"testing"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestThreadReplyUsesServerTargetAndNeverConsumesComposer(t *testing.T) {
	pg, s, stub := newSeededChannelsHarness(t)
	root := &protocol.ChatMessage{Id: "message-a"}
	ex := pg.channelState()
	pg.ChannelDraft.Set("untouched")
	ex.pendingAttachID = "unrelated"
	d := ex.draftForThread("message-a")
	d.text.Set("reply")
	ex.draftForThread("message-b").text.Set("B")
	var keys []string
	failOpen := true
	opened := 0
	stub.callFn = func(op string, b json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointChannelThreadCreate.Op():
			opened++
			if failOpen {
				return bridge.CallReply{}, nil
			}
			return bridge.CallReply{Payload: json.RawMessage(`"thread-a"`)}, nil
		case protocol.EndpointChannelMessageSend.Op():
			var req protocol.SayRequest
			if json.Unmarshal(b, &req) != nil || req.Id != "thread-a" || req.Text != "reply" || req.SendKey == nil || req.Attachments != nil {
				t.Fatalf("wrong thread payload %s", b)
			}
			keys = append(keys, *req.SendKey)
			if len(keys) == 1 {
				return bridge.CallReply{}, context.DeadlineExceeded
			}
		}
		return bridge.CallReply{}, nil
	}
	pg.replyInThread(s, "message-a", root, d)
	if len(keys) > 0 || d.text.Peek() != "reply" {
		t.Fatal("sent without thread ID")
	}
	failOpen = false
	pg.replyInThread(s, "message-a", root, d)
	if d.text.Peek() != "reply" || len(ex.threadReplies["message-a"]) > 0 {
		t.Fatal("acknowledged timeout")
	}
	pg.replyInThread(s, "message-a", root, d)
	if opened != 2 {
		t.Fatalf("reopened thread for retry: %d", opened)
	}
	if len(keys) != 2 || keys[0] != keys[1] || len(ex.threadReplies["message-a"]) != 1 || d.text.Peek() != "" {
		t.Fatalf("incorrect retry %v", keys)
	}
	if pg.ChannelDraft.Peek() != "untouched" || ex.pendingAttachID != "unrelated" || ex.draftForThread("message-b").text.Peek() != "B" {
		t.Fatal("changed another composer")
	}
}

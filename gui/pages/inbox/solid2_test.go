package inbox

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubInboxTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	ops    []string
}

func (st *stubInboxTransport) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.ops = append(st.ops, op)
	st.mu.Unlock()
	if op == protocol.OpIssueCommentCreate.Op() {
		raw, _ := json.Marshal(protocol.Applied{Seq: 1})
		return bridge.CallReply{Seq: 1, Payload: raw}, nil
	}
	return bridge.CallReply{Seq: 1}, nil
}

func (st *stubInboxTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubInboxTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubInboxTransport) callOps() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.ops)
}

func TestInboxSolid2ForStoreAndTypedInlineReply(t *testing.T) {
	now := time.Now().UnixMilli()
	stub := &stubInboxTransport{
		bundle: protocol.SliceBundle{
			Seq: 1,
			Inbox: protocol.InboxSlice{
				Seq: 1,
				Items: []protocol.InboxItem{
					{
						Id:     "m-1",
						Kind:   protocol.InboxKindMention,
						Who:    "Alice",
						At:     now - 60_000,
						Target: protocol.NewInboxTargetChat("general"),
						Words:  protocol.InboxWords{Title: "Ping", Body: "Please check PR"},
					},
					{
						Id:     "i-1",
						Kind:   protocol.InboxKindReview,
						Who:    "Codex",
						At:     now - 120_000,
						Target: protocol.NewInboxTargetIssue("iss-1"),
						Words:  protocol.InboxWords{Title: "Ready for review", Body: "All tests pass"},
					},
				},
			},
			Board: protocol.BoardSlice{
				Seq:    1,
				Issues: []protocol.Issue{protocol.NewIssue("iss-1", 42, "Ship Solid-2", now)},
			},
		},
	}

	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	s := state.NewApp(b, false)
	pg := New()
	defer func() {
		pg.Close()
		s.Close()
		b.Close()
	}()

	tt := myui.NewTester(func() { pg.Render(s) }, 1100, 800)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find("inbox-item-m-1"); !ok {
		t.Fatal("expected inbox-item-m-1 rendered")
	}
	if _, ok := tt.Find("inbox-item-i-1"); !ok {
		t.Fatal("expected inbox-item-i-1 rendered")
	}

	// Open inline reply on chat mention and send via typed OpChannelMessageSend.
	pg.ToggleInlineReply(s, "m-1")
	tt.Frame()
	if _, ok := tt.Find("inbox-inline-reply-m-1"); !ok {
		t.Fatal("expected inline reply bar for m-1")
	}
	if !pg.SendInlineReply(s, stub.bundle.Inbox.Items[0], "On it!") {
		t.Fatal("expected chat inline reply to succeed")
	}
	tt.Frame()

	// Open inline reply on issue notification and send via typed OpIssueCommentCreate.
	pg.ToggleInlineReply(s, "i-1")
	tt.Frame()
	if !pg.SendInlineReply(s, stub.bundle.Inbox.Items[1], "LGTM") {
		t.Fatal("expected issue inline reply to succeed")
	}
	tt.Frame()

	ops := stub.callOps()
	if !slices.Contains(ops, protocol.OpChannelMessageSend.Op()) {
		t.Fatalf("expected %s in %v", protocol.OpChannelMessageSend.Op(), ops)
	}
	if !slices.Contains(ops, protocol.OpIssueCommentCreate.Op()) {
		t.Fatalf("expected %s in %v", protocol.OpIssueCommentCreate.Op(), ops)
	}

	// Update inbox slice reactively via Bridge + BumpSlice.
	nextBundle := stub.SnapshotBundle()
	nextBundle.Seq = 2
	nextBundle.Inbox.Seq = 2
	nextBundle.Inbox.Items = append(nextBundle.Inbox.Items, protocol.InboxItem{
		Id:     "m-2",
		Kind:   protocol.InboxKindMention,
		Who:    "Bob",
		At:     now,
		Target: protocol.NewInboxTargetChat("design"),
		Words:  protocol.InboxWords{Title: "New mockups", Body: "Check Figma"},
	})
	s.Bridge.ApplyBundle(protocol.SliceMaskInbox, nextBundle)
	s.BumpSlice(protocol.SliceMaskInbox)
	tt.Frame()
	if _, ok := tt.Find("inbox-item-m-2"); !ok {
		t.Fatal("expected inbox-item-m-2 after Solid-2 Store reconciliation")
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.StoreWrites()) != 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v storeWrites=%v", tt.Untracked(), tt.StaticEffects(), tt.StoreWrites())
	}
}

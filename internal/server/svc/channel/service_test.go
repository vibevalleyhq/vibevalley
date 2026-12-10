package channel

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestChannelServiceIsolatedLifecycle(t *testing.T) {
	ctx := context.Background()
	sqlSvc, err := store.OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	var synced protocol.SliceMask
	svc := Open(ctx, Deps{
		ChannelRepo: sqlSvc.Channel,
		UserRepo:    sqlSvc.User,
		BeginTx:     sqlSvc.BeginTx,
		Clock:       kitcore.NewManualClock(1_735_000_000_000),
		SyncSlices: func(_ context.Context, mask protocol.SliceMask) {
			synced |= mask
		},
	})

	// Default "general" channel exists.
	chs := svc.List(ctx)
	if len(chs) == 0 || chs[0].Id != "general" {
		t.Fatalf("expected default general channel, got %+v", chs)
	}

	// Create channel, send message, react, pin, thread, mark read/unread, delete.
	chID, apiErr := svc.Create(ctx, protocol.ChannelRequest{Name: "architecture"})
	if apiErr != nil || chID == "" {
		t.Fatalf("create channel: id=%q err=%v", chID, apiErr)
	}
	if synced&protocol.SliceMaskCollab == 0 {
		t.Fatalf("expected Create to sync SliceMaskCollab")
	}

	synced = 0
	msg, apiErr := svc.Send(ctx, protocol.SayRequest{Id: chID, Text: "Hello isolated channel!"})
	if apiErr != nil || msg.Number <= 0 {
		t.Fatalf("send message: msg=%+v err=%v", msg, apiErr)
	}
	if synced&(protocol.SliceMaskCollab|protocol.SliceMaskInbox) != protocol.SliceMaskCollab|protocol.SliceMaskInbox {
		t.Fatalf("expected Send to sync Collab|Inbox, got %v", synced)
	}

	if _, apiErr := svc.ReactionSet(ctx, protocol.ReactionSet{Id: msg.Id, Emoji: "🎉", On: true}); apiErr != nil {
		t.Fatalf("react: %v", apiErr)
	}
	if _, apiErr := svc.PinSet(ctx, protocol.ChannelPinSetInput{Id: msg.Id, On: true}); apiErr != nil {
		t.Fatalf("pin: %v", apiErr)
	}
	pins, apiErr := svc.PinList(ctx, chID)
	if apiErr != nil || len(pins) != 1 {
		t.Fatalf("pin list: len=%d err=%v", len(pins), apiErr)
	}
	if _, apiErr := svc.ThreadCreate(ctx, protocol.ChannelThreadCreateInput{Id: msg.Id}); apiErr != nil {
		t.Fatalf("thread create: %v", apiErr)
	}
	if apiErr := svc.MarkRead(ctx, protocol.ChannelMarkReadInput{Id: chID, Number: msg.Number}); apiErr != nil {
		t.Fatalf("mark read: %v", apiErr)
	}
	if apiErr := svc.Delete(ctx, chID); apiErr != nil {
		t.Fatalf("delete channel: %v", apiErr)
	}
}

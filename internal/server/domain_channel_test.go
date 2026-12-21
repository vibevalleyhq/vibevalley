package server

import (
	"context"
	"reflect"
	"testing"

	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestSendPreservesUploadedAttachmentsAndViewContext(t *testing.T) {
	ctx := t.Context()
	sqlSvc, err := store.OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })
	clock := kitcore.NewManualClock(1_735_000_000_000)
	objects := storage.NewMemoryBackend(clock)
	deps := channelDeps{
		ChannelRepo: sqlSvc.Channel, UserRepo: sqlSvc.User,
		StorageRepo: sqlSvc.Storage, Storage: objects, Clock: clock,
	}
	svc := openChannelService(ctx, deps)
	upload := func(name, mime string) protocol.Attachment {
		t.Helper()
		data := []byte(name)
		id := kitcore.SHA256Hex(data)
		obj, err := objects.Put(ctx, storage.AttachmentKey(id), data, mime)
		if err != nil {
			t.Fatal(err)
		}
		if err := sqlSvc.Storage.InsertAttachment(ctx, id, name, mime, obj.Size, clock.NowMS()); err != nil {
			t.Fatal(err)
		}
		return protocol.Attachment{Id: id, Name: name, Type: mime, Size: obj.Size}
	}
	a, b := upload("diagram.png", "image/png"), upload("brief.txt", "text/plain")
	view := &protocol.NoteViewContext{NoteId: "note-test", NoteType: protocol.NoteTypeDoc, Title: "Brief", Seq: new(int64(3))}
	req := protocol.SayRequest{
		Id: "general", Text: "Review", SendKey: new("review-1"),
		Attachments: &[]string{b.Id, a.Id}, ViewContext: view,
	}
	check := func(msg protocol.ChatMessage) {
		t.Helper()
		if !reflect.DeepEqual(msg.Attachments, []protocol.Attachment{b, a}) || !reflect.DeepEqual(msg.ViewContext, view) {
			t.Fatalf("incorrect message metadata: %+v %+v", msg.Attachments, msg.ViewContext)
		}
	}
	for range 2 {
		msg, e := svc.Send(ctx, req)
		if e != nil {
			t.Fatal(e)
		}
		check(msg)
	}
	// Open another service over the same store to force a fresh projection.
	svc = openChannelService(ctx, deps)
	list := func() {
		t.Helper()
		msgs, e := svc.MessageList(ctx, protocol.ChannelMessageListInput{Id: "general"})
		if e != nil || len(msgs) != 1 {
			t.Fatalf("list returned %d messages: %v", len(msgs), e)
		}
		check(msgs[0])
	}
	list()

	if _, err := objects.Delete(ctx, storage.AttachmentKey(a.Id)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]protocol.BizCode{
		"../other": protocol.BizCodeInvalidInput,
		kitcore.SHA256Hex([]byte("not uploaded")): protocol.BizCodeNotFound,
		a.Id: protocol.BizCodeNotFound,
	} {
		_, e := svc.Send(ctx, protocol.SayRequest{Id: "general", Text: "Rejected", Attachments: &[]string{b.Id, id}})
		if e == nil || e.BizCode != want {
			t.Fatalf("expected %v, got %v", want, e)
		}
	}
	list()
}

func TestChannelServiceIsolatedLifecycle(t *testing.T) {
	ctx := context.Background()
	sqlSvc, err := store.OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	var synced protocol.SliceMask
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) {
		synced |= mask
	})
	svc := openChannelService(ctx, channelDeps{
		ChannelRepo: sqlSvc.Channel,
		UserRepo:    sqlSvc.User,
		Clock:       kitcore.NewManualClock(1_735_000_000_000),
		MarkDirty: func(mask protocol.SliceMask) {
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

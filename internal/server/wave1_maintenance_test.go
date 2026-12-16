package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestOrchestrationMaintenanceAndDebouncedFeedFlusher(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	now := int64(2_000_000_000_000)
	clock := core.NewManualClock(now)

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.2.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		Clock:        clock,
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	orch := app.router.d.orch

	// 1. Seed expired done outbox item (>7 days old).
	oldTime := now - 10*24*3600*1000
	obID, err := app.store.SQL.Outbox.Enqueue(ctx, "test.topic", `{}`, oldTime)
	if err != nil {
		t.Fatalf("Outbox.Enqueue: %v", err)
	}
	if err := app.store.SQL.Outbox.Complete(ctx, obID); err != nil {
		t.Fatalf("Outbox.Complete: %v", err)
	}

	// 2. Seed expired unpinned media_input + storage blob.
	expiredInputID := "mi-expired-1"
	if _, err := app.store.SQL.Storage.ReserveMediaInput(ctx, expiredInputID, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindVideo,
		Name: "clip.mp4",
		Mime: "video/mp4",
		Size: 16,
	}, oldTime, now-1000, 256, 4<<30); err != nil {
		t.Fatalf("ReserveMediaInput: %v", err)
	}
	if _, err := app.store.Storage.Put(ctx, "media_inputs/"+expiredInputID, []byte("0123456789abcdef"), "video/mp4"); err != nil {
		t.Fatalf("Storage.Put: %v", err)
	}

	// 3. Seed stale and fresh turn-attachment files.
	attachDir := filepath.Join(home, "turn-attachments")
	if err := os.MkdirAll(attachDir, 0o755); err != nil {
		t.Fatal(err)
	}
	staleFile := filepath.Join(attachDir, "stale.png")
	freshFile := filepath.Join(attachDir, "fresh.png")
	if err := os.WriteFile(staleFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshFile, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldMod := time.UnixMilli(now).Add(-10 * 24 * time.Hour)
	newMod := time.UnixMilli(now)
	if err := os.Chtimes(staleFile, oldMod, oldMod); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(freshFile, newMod, newMod); err != nil {
		t.Fatal(err)
	}

	// 4. Seed 505 note_change rows for one note so PruneExcessNoteChangesBatch trims 5.
	noteID := "note-prune-1"
	if _, _, err := db.RunTx(ctx, app.store.SQL.Pool(), func(tx *db.Tx) (struct{}, error) {
		if err := app.store.SQL.Note.AddInTx(ctx, tx, store.NewNote{
			ID:        noteID,
			Title:     "Prune Test",
			NoteType:  protocol.NoteTypeDoc,
			InTree:    true,
			ByID:      "user",
			ByName:    "User",
			Version:   1,
			CreatedAt: oldTime,
		}); err != nil {
			return struct{}{}, err
		}
		for seq := int64(1); seq <= 505; seq++ {
			if err := app.store.SQL.Note.AddFileChangeInTx(ctx, tx, noteID, seq, "user", nil, []string{"doc.md"}, nil, oldTime+seq); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("seed note changes: %v", err)
	}

	// Run maintenance via tickOnce (first call runs immediately, second call within 1 hour is throttled).
	orch.tickOnce(ctx)

	if _, err := os.Stat(staleFile); !os.IsNotExist(err) {
		t.Fatalf("expected stale turn-attachment to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(freshFile); err != nil {
		t.Fatalf("expected fresh turn-attachment to be preserved, stat err=%v", err)
	}
	if _, ok, err := app.store.Storage.Head(ctx, "media_inputs/"+expiredInputID); err != nil || ok {
		t.Fatalf("expected expired media_input blob to be deleted, ok=%v err=%v", ok, err)
	}
	if inp, err := app.store.SQL.Storage.FindMediaInput(ctx, expiredInputID); err != nil || inp != nil {
		t.Fatalf("expected expired media_input DB row deleted, got %+v err=%v", inp, err)
	}

	// Verify RunMaintenance report directly on a second expired outbox item.
	obID2, _ := app.store.SQL.Outbox.Enqueue(ctx, "test.topic", `{}`, oldTime)
	_ = app.store.SQL.Outbox.Complete(ctx, obID2)
	// tickOnce within 20s must NOT prune obID2 (hourly throttle).
	clock.Advance(20 * 1000)
	orch.tickOnce(ctx)
	rep := orch.RunMaintenance(ctx)
	if rep.OutboxPruned != 1 {
		t.Fatalf("expected hourly throttle to defer obID2 until RunMaintenance, got OutboxPruned=%d", rep.OutboxPruned)
	}

	// 5. Verify VV-032: 100 channels + PublishCollab + ChannelName work cleanly.
	for i := range 100 {
		name := fmt.Sprintf("Topic %03d", i)
		if _, apiErr := app.router.d.channel.Create(ctx, protocol.ChannelRequest{Name: name}); apiErr != nil {
			t.Fatalf("Create channel %d: %v", i, apiErr)
		}
	}
	app.router.d.projector.Flush(ctx, protocol.SliceMaskCollab)
	collabSnap := app.store.Feed.Collab().Load()
	if collabSnap == nil || collabSnap.Data.Chat == nil || len(collabSnap.Data.Chat.Channels) < 100 {
		t.Fatalf("expected >=100 channels in CollabSlice")
	}
	targetID := collabSnap.Data.Chat.Channels[50].Id
	targetTitle := collabSnap.Data.Chat.Channels[50].Title
	if got := orch.ChannelName(ctx, &targetID); got != targetTitle {
		t.Fatalf("ChannelName(%s) = %q, want %q", targetID, got, targetTitle)
	}

	// 6. Verify VV-035 debounced StateFeed flusher coalesces 50 MarkDirty calls into <=5 publishes.
	sessSub, sessUnsub := app.store.Feed.Sessions().Subscribe()
	defer sessUnsub()
	beforeSeq := app.store.Feed.Sessions().Load().Seq
	for range 50 {
		app.store.Feed.MarkDirty(protocol.SliceMaskSessions)
	}
	publishes := 0
	deadline := time.After(feedFlushDebounceInterval + 150*time.Millisecond)
	for {
		select {
		case <-sessSub:
			publishes++
		case <-deadline:
			goto doneFlush
		}
	}
doneFlush:
	afterSeq := app.store.Feed.Sessions().Load().Seq
	if afterSeq <= beforeSeq || publishes == 0 {
		t.Fatalf("expected debounced flusher to publish SessionsSlice, before=%d after=%d publishes=%d", beforeSeq, afterSeq, publishes)
	}
	if publishes > 5 {
		t.Fatalf("expected coalesced <=5 publishes from 50 MarkDirty bursts, got %d", publishes)
	}
}

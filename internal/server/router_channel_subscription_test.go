package server

import (
	"encoding/json"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func TestRouterSubscriptionsKeepOnlyNotePresenceFollow(t *testing.T) {
	ctx := t.Context()
	cfg := ConfigForTest(t.TempDir())
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(ctx, cfg, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Close(ctx) }()

	owner := gateway.LocalOwnerContext()
	for _, retired := range []string{
		"channel.follow",
		"channel.reports",
		"note.follow",
		"note.suggestion.follow",
		"session.watch",
		"issue.watch",
	} {
		if _, stop, apiErr := app.Server().Subscribe(ctx, owner, retired, json.RawMessage(`{}`)); apiErr == nil || apiErr.BizCode != protocol.BizCodeRouteNotFound {
			if stop != nil {
				stop()
			}
			t.Fatalf("retired subscription %q should return BizCodeRouteNotFound, got %v", retired, apiErr)
		}
	}

	subCh, cancel, apiErr := app.Server().Subscribe(ctx, owner, protocol.SubscriptionNotePresenceFollow.Name(), json.RawMessage(`{"noteId":"note-1"}`))
	if apiErr != nil {
		t.Fatalf("note.presence.follow subscribe failed: %v", apiErr)
	}
	defer cancel()
	select {
	case ev, ok := <-subCh:
		if !ok || ev.Event != protocol.SubscriptionNotePresenceFollow.Name() {
			t.Fatalf("unexpected note.presence.follow event: ok=%v ev=%+v", ok, ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial note.presence.follow snapshot")
	}
}

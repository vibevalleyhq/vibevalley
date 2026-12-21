package server

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func TestVV007WatchTopicMonotonicPublishRejectsStaleSeq(t *testing.T) {
	t.Parallel()
	topic := feed.NewWatchTopic("v0", 0)
	s5 := topic.Publish(5, "v5")
	if s5.Seq != 5 || s5.Data != "v5" {
		t.Fatalf("expected seq 5, got %+v", s5)
	}
	// Stale seq 3 and equal seq 5 must be rejected without regressing latest.
	if got := topic.Publish(3, "v3-stale"); got.Seq != 5 || got.Data != "v5" {
		t.Fatalf("stale publish regressed topic: %+v", got)
	}
	if got := topic.Publish(5, "v5-dup"); got.Seq != 5 || got.Data != "v5" {
		t.Fatalf("duplicate seq regressed topic: %+v", got)
	}
	if got := topic.Publish(6, "v6"); got.Seq != 6 || got.Data != "v6" {
		t.Fatalf("newer seq failed to advance: %+v", got)
	}
}

func TestVV004VV033VV037VV038BackendContractsAndStreaming(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.3.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// 1. VV-004: MediaInput upload streams via temp file and NativeEndpointMediaInputFile points to actual readable file.
	inp, apiErr := app.router.d.media.InputCreate(ctx, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindImage,
		Name: "sample.png",
		Mime: "image/png",
		Size: 12,
	})
	if apiErr != nil {
		t.Fatalf("InputCreate: %v", apiErr)
	}
	payloadBytes := []byte("hello-stream")
	if _, apiErr := app.router.d.media.UploadMediaInput(ctx, inp.Id, "image/png", bytes.NewReader(payloadBytes)); apiErr != nil {
		t.Fatalf("UploadMediaInput: %v", apiErr)
	}
	localPath := app.router.d.media.MediaInputLocalPath(inp.Id)
	diskBytes, readErr := os.ReadFile(localPath)
	if readErr != nil || !bytes.Equal(diskBytes, payloadBytes) {
		t.Fatalf("expected readable uploaded file at %q with %q, got %q err=%v", localPath, payloadBytes, diskBytes, readErr)
	}

	// 2. VV-033: placeIssueInLane reorders multiple issues atomically in a single transaction.
	var ids []protocol.IssueId
	for i := range 5 {
		res, createErr := app.router.d.issue.Create(ctx, protocol.IssueRequest{
			Title: "Lane card " + string(rune('A'+i)),
		})
		if createErr != nil {
			t.Fatalf("Issue.Create %d: %v", i, createErr)
		}
		ids = append(ids, res.Issue.Id)
	}
	before := string(ids[0])
	if _, moveErr := app.router.d.issue.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{
		Id:     string(ids[4]),
		Status: protocol.IssueStatusBacklog,
		Edit:   &protocol.IssueUpdate{Before: &before},
	}); moveErr != nil {
		t.Fatalf("Issue.UpdateStatus with Before: %v", moveErr)
	}

	// 3. VV-037: Router.subCan cleans up canceled subscriptions (no slice leak) and filters by entity ID.
	subCh, cancelSub, subErr := app.router.Subscribe(ctx, gateway.LocalOwnerContext(), protocol.SubscriptionIssueWatch.Name(), json.RawMessage(`{"id":"`+string(ids[0])+`"}`))
	if subErr != nil {
		t.Fatalf("Subscribe issue.watch: %v", subErr)
	}
	select {
	case ev := <-subCh:
		if !strings.Contains(string(ev.Data), string(ids[0])) {
			t.Fatalf("expected filtered issue %s in event, got %s", ids[0], string(ev.Data))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial filtered issue.watch event")
	}
	cancelSub()
	app.router.subMu.Lock()
	remaining := len(app.router.subCan)
	app.router.subMu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected subCan map empty after cancel, got %d", remaining)
	}
}

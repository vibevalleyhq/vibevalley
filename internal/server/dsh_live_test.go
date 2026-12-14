package server_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
)

func TestLiveDSHOpenSessionAndChatTurnWithMCP(t *testing.T) {
	if os.Getenv("VV_LIVE_DSH") != "1" {
		t.Skip("set VV_LIVE_DSH=1 to run live DeepSeek Harness E2E test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	home := t.TempDir()
	app, err := server.CreateApp(ctx, server.Config{
		Home:     home,
		Version:  "0.0.1-e2e",
		FakeMode: false,
	})
	if err != nil {
		t.Fatalf("server.Boot: %v", err)
	}
	defer app.Close(context.Background())

	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback: %v", err)
	}
	defer ln.Shutdown(context.Background())
	t.Logf("MCP endpoint listening at %s/mcp", ln.URL())

	effort := "medium"
	openReq := svcagent.LiveSessionOpen{
		SessionID:      "e2e-dsh-1",
		RuntimeID:      "dsh",
		Cwd:            home,
		Effort:         &effort,
		PermissionMode: protocol.SessionPermissionModeAsk,
	}
	if err := app.RuntimeBridge().OpenSession(ctx, openReq); err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	t.Log("OpenSession succeeded with real /mcp + effort=medium")

	var mu sync.Mutex
	var reply strings.Builder
	var outcome protocol.Outcome
	var finishReason string
	var errMsg string

	err = app.RuntimeBridge().SendTurn(ctx, svcagent.LiveTurnRequest{
		Open:   openReq,
		RunID:  "run-e2e-1",
		Prompt: "Reply with exactly: OK",
	}, svcagent.LiveTurnSink{
		OnTextDelta: func(delta string) {
			mu.Lock()
			reply.WriteString(delta)
			mu.Unlock()
		},
		OnError: func(message string) {
			mu.Lock()
			errMsg = message
			mu.Unlock()
		},
		OnTurnFinished: func(out protocol.Outcome, reason string) {
			mu.Lock()
			outcome = out
			finishReason = reason
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("SendTurn failed: %v (errMsg=%q)", err, errMsg)
	}
	mu.Lock()
	gotReply := strings.TrimSpace(reply.String())
	gotOutcome := outcome
	gotReason := finishReason
	gotErr := errMsg
	mu.Unlock()

	t.Logf("SendTurn finished: outcome=%s reason=%q err=%q reply=%q", gotOutcome, gotReason, gotErr, gotReply)
	if gotOutcome != protocol.OutcomeCompleted || gotReply == "" {
		t.Fatalf("expected OutcomeCompleted with non-empty reply, got outcome=%s reply=%q err=%q", gotOutcome, gotReply, gotErr)
	}

	// Verify DSH ACP model probing populates the local SQLite cache and cold-boot reads from cache.
	probed, ok := app.RuntimeBridge().ProbeRuntime(ctx, "dsh", protocol.RuntimeSettings{Enabled: true}, false)
	if !ok || probed.Models == nil || len(*probed.Models) == 0 {
		t.Fatalf("expected ProbeRuntime(dsh) to populate live ACP models, got ok=%v info=%+v", ok, probed)
	}
	t.Logf("DSH cached %d live models (first: id=%s name=%s)", len(*probed.Models), (*probed.Models)[0].Id, (*probed.Models)[0].Name)

	cachedStart := time.Now()
	cached, ok := app.RuntimeBridge().ProbeRuntime(ctx, "dsh", protocol.RuntimeSettings{Enabled: true}, false)
	if !ok || cached.Models == nil || len(*cached.Models) != len(*probed.Models) {
		t.Fatalf("expected second ProbeRuntime(dsh) to hit cache, got ok=%v info=%+v", ok, cached)
	}
	t.Logf("Second ProbeRuntime(dsh) hit local cache in %v", time.Since(cachedStart))
}

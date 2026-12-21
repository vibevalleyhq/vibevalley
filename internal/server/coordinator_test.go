package server

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestOrchestrationIssueNoteAndChannelAgent(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	orch := app.orch
	if orch == nil {
		t.Fatal("expected non-nil Orchestration on app")
	}

	// CreateWrapUpIssue + IssueBodyNoteID coordinate Issue <-> Note cleanly via unified L4 Orchestration.
	id, num, ok := orch.CreateWrapUpIssue(ctx, "L4 orch wrap-up", nil)
	if !ok || id == "" || num <= 0 {
		t.Fatalf("CreateWrapUpIssue = (%q, %d, %v), want valid issue", id, num, ok)
	}
	canonID, bodyNoteID, found := orch.IssueBodyNoteID(ctx, id)
	if !found || canonID != id || bodyNoteID == "" {
		t.Fatalf("IssueBodyNoteID = (%q, %q, %v), want (%q, non-empty, true)", canonID, bodyNoteID, found, id)
	}

	// ResolveChannelAgent resolves custom orchestrator and falls back to DefaultOrchestrator.
	customOrch := "coder-1"
	chID, apiErr := app.router.d.channel.Create(ctx, protocol.ChannelRequest{
		Name:         "coord-room",
		Orchestrator: &customOrch,
	})
	if apiErr != nil {
		t.Fatalf("channel.Create: %v", apiErr)
	}
	if got := orch.ResolveChannelAgent(ctx, chID); got != customOrch {
		t.Fatalf("ResolveChannelAgent(%q) = %q, want %q", chID, got, customOrch)
	}
	if got := orch.ResolveChannelAgent(ctx, "nonexistent"); got != protocol.DefaultOrchestrator {
		t.Fatalf("ResolveChannelAgent(nonexistent) = %q, want %q", got, protocol.DefaultOrchestrator)
	}
}

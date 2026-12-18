package server

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestDomainCoordinatorIssueNoteAndChannelAgent(t *testing.T) {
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

	coord := app.router.d.coord
	if coord == nil {
		t.Fatal("expected non-nil domainCoordinator on router")
	}

	// CreateWrapUpIssue + IssueBodyNoteID coordinate Issue <-> Note cleanly via L4.
	id, num, ok := coord.CreateWrapUpIssue(ctx, "L4 coord wrap-up", nil)
	if !ok || id == "" || num <= 0 {
		t.Fatalf("CreateWrapUpIssue = (%q, %d, %v), want valid issue", id, num, ok)
	}
	canonID, bodyNoteID, found := coord.IssueBodyNoteID(ctx, id)
	if !found || canonID != id || bodyNoteID == "" {
		t.Fatalf("IssueBodyNoteID = (%q, %q, %v), want (%q, non-empty, true)", canonID, bodyNoteID, found, id)
	}

	// ResolveChannelAgent resolves active channel agent members and falls back cleanly.
	coder, agErr := app.router.d.agent.Create(ctx, protocol.Agent{
		Id:          "coder-1",
		Code:        "coder-1",
		Name:        "Coder 1",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	if agErr != nil {
		t.Fatalf("agent.Create: %v", agErr)
	}
	chID, apiErr := app.router.d.channel.Create(ctx, protocol.ChannelRequest{
		Name:    "coord-room",
		Members: []string{coder.Id},
	})
	if apiErr != nil {
		t.Fatalf("channel.Create: %v", apiErr)
	}
	if got := coord.ResolveChannelAgent(ctx, chID); got != coder.Id {
		t.Fatalf("ResolveChannelAgent(%q) = %q, want %q", chID, got, coder.Id)
	}
	if got := coord.ResolveChannelAgent(ctx, "nonexistent"); got != coder.Id {
		t.Fatalf("ResolveChannelAgent(nonexistent) = %q, want first enabled agent %q", got, coder.Id)
	}
}

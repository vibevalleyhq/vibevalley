package projects

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestLogicalProjectZeroRepositoryAndLazyDiskRefreshGate(t *testing.T) {
	pg := New()
	defer pg.Close()

	// 1. rightHubNeedsDiskLocked stays false while right pane is closed or on non-disk tabs.
	pg.mu.Lock()
	pg.RightPaneOpen = false
	pg.ActiveRightTab = RightTabFiles
	if pg.rightHubNeedsDiskLocked() {
		pg.mu.Unlock()
		t.Fatal("expected rightHubNeedsDiskLocked=false when RightPaneOpen=false")
	}
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabTrajectory
	if pg.rightHubNeedsDiskLocked() {
		pg.mu.Unlock()
		t.Fatal("expected rightHubNeedsDiskLocked=false on RightTabTrajectory")
	}
	pg.ActiveRightTab = RightTabChanges
	if !pg.rightHubNeedsDiskLocked() {
		pg.mu.Unlock()
		t.Fatal("expected rightHubNeedsDiskLocked=true on RightTabChanges with RightPaneOpen=true")
	}
	pg.mu.Unlock()

	// 2. Pure logical Project (0 Repositories) materializes cleanly with zero disk/Git I/O
	// and attaches zero-repository sessions via ProjectId even when Cwd is nil.
	projID := protocol.ProjectId("proj_research")
	proj := protocol.Project{
		Id:           projID,
		Name:         "Research Notes",
		Repositories: []string{},
	}
	sess := protocol.SessionView{
		Id:        "sess-zero-repo",
		Name:      "Architecture Brainstorm",
		Runtime:   "vivian",
		ProjectId: &projID,
		Phase:     protocol.PhaseView{Tag: protocol.PhaseKindResting},
	}
	entry := BuildLogicalProjectEntry(proj, []protocol.SessionView{sess})
	if !entry.IsLogical || entry.Path != "" {
		t.Fatalf("expected pure logical project entry with empty path, got %+v", entry)
	}
	if !entry.GitLoaded || !entry.TreeLoaded {
		t.Fatalf("expected logical project to skip disk/git loading")
	}
	if len(entry.Layout.Sessions) != 1 || entry.Layout.Sessions[0].SessionID() != "sess-zero-repo" {
		t.Fatalf("expected zero-repository session attached under logical project, got %+v", entry.Layout.Sessions)
	}
	// Refreshing disk state on a logical project must remain a safe no-op.
	pg.refreshRepoDiskState(entry)
	if entry.IsGit {
		t.Fatalf("expected IsGit=false on logical project")
	}
}

package projects

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectsCompanionTrajectoryWaterfallSubagentsAndInspector(t *testing.T) {
	pg, s, _ := newSeededProjectsHarness(t)
	repoDir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("proj-repo", repoDir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-proj-1", "claude", repoDir, new("Workspace Agent"))

	runID := "run-proj-1"
	toolEdit := "Edit"
	actEdit := protocol.ToolActionEditFile
	input := `{"path":"main.go","old_string":"func main() {}","new_string":"func main() { println(1) }"}`
	output := "edited main.go"
	okVal := true
	thStatus := protocol.SubagentStatusRunning
	thTask := "Check tests"

	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.SessionEvents["sess-proj-1"] = []protocol.SessionEvent{
		{Seq: 1, Run: &runID, Time: 1000, Type: protocol.SessionEventTypeRunStart},
		{Seq: 2, Run: &runID, Time: 1100, Type: protocol.SessionEventTypeUserMessage, Text: "Update main.go"},
		{Seq: 3, Run: &runID, Time: 1500, Type: protocol.SessionEventTypeToolCall, Tool: &toolEdit, Action: &actEdit, Input: &input, Output: &output, Ok: &okVal},
		{Seq: 4, Run: &runID, Time: 2200, Type: protocol.SessionEventTypeAssistantMessage, Text: "Updated main.go"},
		{Seq: 5, Run: &runID, Time: 2300, Type: protocol.SessionEventTypeRunEnd},
	}
	pg.mu.Unlock()
	pg.switchRightHubTab(s, RightTabTrajectory, false)

	s.Bridge.ApplyBundle(protocol.SliceMaskSessions, protocol.SliceBundle{
		Seq: 2,
		Sessions: protocol.SessionsSlice{
			Seq: 2,
			Sessions: []protocol.SessionView{
				{
					Id:      "sess-proj-1",
					Name:    "Workspace Agent",
					Runtime: "claude",
					Phase:   protocol.PhaseView{Tag: protocol.PhaseKindWorking},
					Subagents: &protocol.SessionSubagents{
						Run:          runID,
						RootThreadId: "root",
						Threads: []protocol.SubagentThread{
							{ThreadId: "th-proj-1", Task: &thTask, Status: &thStatus, UpdatedAt: 2000},
						},
					},
				},
			},
		},
	})
	s.MarkDirty()

	tt := myui.NewTester(s.View, 1280, 820)
	defer tt.Close()
	tt.Frame()

	has := func(label string) bool {
		_, ok := tt.Find(label)
		return ok
	}
	if !has("projects-companion-history") {
		t.Fatal("expected projects-companion-history container")
	}
	if !has("trajectory-back-files") {
		t.Fatal("expected trajectory-back-files button")
	}
	if !has("traj-file-main-go") {
		t.Fatal("expected traj-file-main-go button for edited file")
	}
	if !has("waterfall") {
		t.Fatal("expected embedded WaterfallView in companion trajectory")
	}
	if !has("subagent-progress") {
		t.Fatal("expected embedded SubagentProgress in companion trajectory")
	}
	if !has("projects-trajectory-summary") {
		t.Fatal("expected projects-trajectory-summary")
	}

	// Clicking waterfall bar for tool step opens the compact StepInspector.
	if err := tt.Click("waterfall-bar-3"); err != nil {
		t.Fatalf("click waterfall-bar-3: %v", err)
	}
	tt.Frame()
	if !has("trajectory-inspector") {
		t.Fatal("expected trajectory-inspector to open on waterfall bar click")
	}

	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("expected 0 untracked reads, got %d: %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("expected 0 static effects, got %d: %v", len(got), got)
	}
}

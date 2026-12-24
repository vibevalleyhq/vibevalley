package desktop_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectsSidebarMenusSurviveRouteRevisit(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	dir := t.TempDir()
	resting := protocol.PhaseView{Tag: protocol.PhaseKindResting, Resting: &protocol.PhaseResting{}}
	sessions := []protocol.SessionView{
		{Id: "sess-1", Name: "Session 1", Runtime: "antigravity", Cwd: &dir, Phase: resting},
		{Id: "sess-2", Name: "Session 2", Runtime: "antigravity", Cwd: &dir, Phase: resting},
	}
	b.ApplyBundle(protocol.SliceMaskSessions, protocol.SliceBundle{
		Sessions: protocol.SessionsSlice{Seq: 2, Sessions: sessions},
	})
	sh := desktop.NewShell(b, platform.NewHost(), true)
	wb := desktop.NewWorkbench()
	wb.Bind(sh)

	repo := pagesprojects.BuildRepoEntry("demo", dir, nil, sessions)
	wb.Projects.Repos = []*pagesprojects.RepoEntry{repo}
	wb.Projects.ActiveRepoID = repo.ID
	wb.Projects.ExpandedRepos[repo.ID] = true

	tt := myui.NewTester(sh.View, 1280, 800)
	defer tt.Close()

	// 1st visit to /projects.
	sh.Navigate(string(state.RouteProjects))
	tt.Frame()
	if err := tt.Click("sidebar-add-repo"); err != nil {
		t.Fatalf("visit 1 click sidebar-add-repo: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("projects-mount-form"); !ok {
		t.Fatalf("visit 1: expected projects-mount-form open")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// Leave /projects for other rail routes and revisit /projects twice.
	sh.Navigate(string(state.RouteBoard))
	tt.Frame()
	sh.Navigate(string(state.RouteProjects))
	tt.Frame()
	sh.Navigate(string(state.RouteChannels))
	tt.Frame()
	sh.Navigate(string(state.RouteProjects))
	tt.Frame()

	// Mount popover (+) must stay open across subsequent frames (no hidden page anchor dismissing it).
	if err := tt.Click("sidebar-add-repo"); err != nil {
		t.Fatalf("revisit click sidebar-add-repo: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("projects-mount-form"); !ok {
		t.Fatalf("revisit: sidebar-add-repo popover dismissed unexpectedly (MountOpenSig=%v)", wb.Projects.MountOpenSig.Peek())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// Session more menu (•••) must stay open across subsequent frames.
	if err := tt.Click("sidebar-session-more-sess-1"); err != nil {
		t.Fatalf("revisit click sidebar-session-more-sess-1: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("sidebar-session-menu-sess-1"); !ok {
		t.Fatalf("revisit: sidebar-session-menu-sess-1 dismissed unexpectedly")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// Clicking Open Trajectory on non-active session sess-2 must activate it AND open the right pane.
	if err := tt.Click("sidebar-session-more-sess-2"); err != nil {
		t.Fatalf("revisit click sidebar-session-more-sess-2: %v", err)
	}
	tt.Frame()
	if err := tt.Click("session-action-trajectory-sess-2"); err != nil {
		t.Fatalf("click session-action-trajectory-sess-2: %v", err)
	}
	tt.Frame()
	if !wb.Projects.RightPaneOpen() || wb.Projects.ActiveRightTab() != pagesprojects.RightTabTrajectory {
		t.Fatalf("expected trajectory right pane open for sess-2, got open=%v tab=%q", wb.Projects.RightPaneOpen(), wb.Projects.ActiveRightTab())
	}
}

package desktop

import (
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Without a native window, the same action should reveal the path input
// instead of leaving the user on the Projects landing page.
func TestEmptyBoardOpensProjectMountForm(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	defer sh.Bridge.Close()
	defer sh.Close()
	defer wb.Close()
	sh.Bridge.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Board: protocol.BoardSlice{Seq: 2}, Sessions: protocol.SessionsSlice{Seq: 2},
	})
	sh.Navigate("/board")
	tt := myui.NewTester(sh.View, 1060, 720)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(locales.BoardOpenProject()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find(locales.ProjectsMount()); !ok || sh.CurrentRoute() != shell.RouteProjects || !wb.Projects.MountOpenSig.Peek() {
		t.Fatalf("expected Projects confirmation, got %s %v", sh.CurrentRoute(), tt.Texts())
	}
	if slices.Contains(stub.CallOps(), protocol.EndpointRepoMount.Op()) {
		t.Fatal("opening the form must not mount anything")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

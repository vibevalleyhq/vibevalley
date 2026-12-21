package desktop

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
)

func TestBoardAndNotesDeepShellRoutesStayPanicFree(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	for _, route := range []state.RouteID{state.RouteBoard, state.RouteNotes} {
		sh.Navigate(string(route))
		tester.Frame()
		if sh.CurrentRoute() != route {
			t.Fatalf("expected route %s, got %s", route, sh.CurrentRoute())
		}
	}
	_ = wb
}

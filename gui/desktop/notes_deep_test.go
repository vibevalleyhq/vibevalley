package desktop

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

func TestBoardAndNotesDeepShellRoutesStayPanicFree(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	for _, route := range []shell.RouteID{shell.RouteBoard, shell.RouteNotes} {
		sh.Navigate(string(route))
		tester.Frame()
		if sh.Route != route {
			t.Fatalf("expected route %s, got %s", route, sh.Route)
		}
	}
	_ = wb
}

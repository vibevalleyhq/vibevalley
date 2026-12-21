package desktop

import (
	"fmt"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestDashboardReviewListAndStepper(t *testing.T) {
	wb, sh, _ := newDashboardFixtureWorkbench(t, false)
	defer sh.Bridge.Close()
	defer sh.Close()
	defer wb.Close()
	sh.Navigate("/dashboard")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	verifyQueue := func() {
		t.Helper()
		for _, id := range []int{5, 16, 18, 19} {
			if !tt.HasText(fmt.Sprintf("#%d ", id)) {
				t.Fatalf("missing #%d in review list: %v", id, tt.Texts())
			}
		}
		if tt.HasText("#31 ") || tt.HasText("#33 ") {
			t.Fatal("unrelated work in review list")
		}
		click("board-clear-applied")
		if !tt.HasText("#31 ") || !tt.HasText("#33 ") {
			t.Fatal("clearing review filter did not restore open work")
		}
		sh.Navigate("/dashboard")
		tt.Frame()
	}
	wb.Board.Filter.Set("stale-search")
	wb.Board.SetRepoFilter("console-web")
	click("dashboard-view-reviews")
	verifyQueue()
	click("dashboard-toggle-metrics")
	click("dashboard-kpi-review")
	verifyQueue()
	click("dashboard-hero-cta")
	for _, id := range []string{"iss-5", "iss-16", "iss-18", "iss-19"} {
		if id != "iss-5" {
			click("issue-step-next")
		}
		if wb.Board.SelectedIssue() != id {
			t.Fatalf("selected %q, expected %s", wb.Board.SelectedIssue(), id)
		}
	}
	if !tt.HasText(locales.DashboardReviewEnd()) || !tt.HasText("4 / 4") {
		t.Fatalf("missing end indicator: %v", tt.Texts())
	}
	_ = tt.Click("issue-step-next")
	if wb.Board.SelectedIssue() != "iss-19" {
		t.Fatal("stepped past the last review")
	}
	click(sh.ReturnLabel())
	if sh.CurrentRoute() != state.RouteDashboard {
		t.Fatalf("back route=%s", sh.CurrentRoute())
	}
}

func TestDashboardFirstProjectAndFirstIssue(t *testing.T) {
	wb, sh, _ := newDashboardFixtureWorkbench(t, false)
	defer sh.Bridge.Close()
	defer sh.Close()
	defer wb.Close()
	sh.Bridge.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Board: protocol.BoardSlice{Seq: 2}, Sessions: protocol.SessionsSlice{Seq: 2},
	})
	sh.Navigate("/dashboard")
	tt := myui.NewTester(sh.View, 1280, 760)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText(locales.DashboardEmptyStart()) {
		t.Fatalf("missing first-run headline: %v", tt.Texts())
	}
	if err := tt.Click("dashboard-open-project"); err != nil || sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("opening projects %v: %s", err, sh.CurrentRoute())
	}
	sh.Navigate("/dashboard")
	tt.Frame()
	if err := tt.Click("dashboard-hero-cta"); err != nil || sh.CurrentRoute() != state.RouteBoard || !wb.Board.CreateOpen() {
		t.Fatalf("creating first issue %v: %s", err, sh.CurrentRoute())
	}
}

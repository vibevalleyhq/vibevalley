package layouts_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/layouts"
)

func TestThreePanePreservesMainStageAcrossToggles(t *testing.T) {
	sideVis := myui.NewSignal(true)
	rightVis := myui.NewSignal(true)
	sideW := myui.NewSignal[float32](240)
	rightW := myui.NewSignal[float32](360)
	mainMounts := 0

	tester := myui.NewTester(func() {
		layouts.ThreePane(design.LightPalette, layouts.ThreePaneProps{
			SidebarVisible:   sideVis.Get,
			RightPaneVisible: rightVis.Get,
			SidebarWidth:     sideW,
			RightPaneWidth:   rightW,
			RenderSidebar: func() {
				myui.Box().Label("tp-sidebar").Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)))
			},
			RenderMainStage: func() {
				mainMounts++
				myui.Box().Label("tp-main").Style(style.Grow(1), style.Height(style.Percent(100)))
			},
			RenderRightPane: func() {
				myui.Box().Label("tp-right").Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)))
			},
		})
	}, 1280, 720)
	defer tester.Close()
	tester.Frame()

	if mainMounts != 1 {
		t.Fatalf("expected initial mainMounts=1, got %d", mainMounts)
	}
	sideVis.Set(false)
	rightVis.Set(false)
	tester.Frame()
	if _, ok := tester.Find("tp-sidebar"); ok {
		t.Fatalf("expected tp-sidebar hidden")
	}
	if _, ok := tester.Find("tp-right"); ok {
		t.Fatalf("expected tp-right hidden")
	}
	if mainMounts != 1 {
		t.Fatalf("expected MainStage never torn down across toggles, got mainMounts=%d", mainMounts)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestTwoPaneAndPersistentScrollCleanLifecycle(t *testing.T) {
	sideVis := myui.NewSignal(true)
	sideW := myui.NewSignal[float32](220)
	scrollState := myui.NewScrollState()
	rev := myui.NewSignal(0)

	tester := myui.NewTester(func() {
		layouts.TwoPane(design.LightPalette, layouts.TwoPaneProps{
			SidebarVisible: sideVis.Get,
			SidebarWidth:   sideW,
			RenderSidebar: func() {
				myui.Box().Label("two-pane-side").Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)))
			},
			RenderMain: func() {
				layouts.PersistentScroll(design.LightPalette, scrollState, func() {
					_ = rev.Get()
					myui.Text("Scrollable body")
				})
			},
		})
	}, 900, 600)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("Divider"); !ok {
		t.Fatalf("expected Divider element mounted in TwoPane")
	}
	rev.Set(1)
	sideVis.Set(false)
	tester.Frame()
	if _, ok := tester.Find("two-pane-side"); ok {
		t.Fatalf("expected two-pane-side hidden")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

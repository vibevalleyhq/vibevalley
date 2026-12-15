package engine

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

func TestAStarPathCrossesStoneArchBridge(t *testing.T) {
	w := NewDemoWorld()
	// Route from left bank (3, 5) to right bank (12, 5): must cross canal via bridge rows [7, 9).
	path := FindPath(w.Size, w.IsWalkable, 3, 5, 12, 5)
	if len(path) == 0 {
		t.Fatal("expected A* to find a path across the Stone Arch Bridge")
	}
	crossedBridge := false
	for _, pt := range path {
		if w.IsWater(pt[0], pt[1]) {
			t.Fatalf("path stepped into open water tile %v", pt)
		}
		if pt[0] >= CanalMinX && pt[0] < CanalMaxX && pt[1] >= BridgeMinZ && pt[1] < BridgeMaxZ {
			crossedBridge = true
		}
	}
	if !crossedBridge {
		t.Fatalf("expected path from left bank to right bank to cross bridge rows [%d,%d)", BridgeMinZ, BridgeMaxZ)
	}
}

func TestClickWaterTriggersRippleKoiAndTempTag(t *testing.T) {
	w := NewDemoWorld()
	s := NewSurface()
	s.lastBounds = myui.Rect{X: 0, Y: 0, W: 960, H: 540}
	s.syncCamera(s.lastBounds, w)
	ox, oy := s.viewportCenter(s.lastBounds)

	// Project a water tile at (8.0, 3.8)
	sx, sy, _ := s.Camera.Project(math3d.V3(8.0, 0, 3.8), ox, oy)
	out := s.Click(sx, sy, w)
	if out.Kind != InteractWater {
		t.Fatalf("expected InteractWater, got %+v", out)
	}
	if len(w.Water.Ripples) != 1 {
		t.Fatalf("expected 1 ripple spawned, got %d", len(w.Water.Ripples))
	}
	if !strings.Contains(out.Summary, "水冷回路正常") {
		t.Fatalf("expected cooling temp summary, got %q", out.Summary)
	}
	if len(w.Tags) == 0 {
		t.Fatal("expected floating cooling temperature tag")
	}
}

func TestInteractPlotAndApplySync(t *testing.T) {
	w := NewWorld()
	tod := TimeDusk
	w.ApplySync(&SnapshotSync{
		TimeOfDay: &tod,
		Plots: []PlotSync{
			{Index: 0, IssueID: "iss-1024", Stage: StageFlowering, Species: SpeciesPython, Title: "feat: login #1024"},
		},
		Helpers: []HelperSync{
			{ID: "sess-1", Name: "小青", HomePlot: 0, State: HelperStateTesting},
		},
		Decorations: []DecorationSync{
			{ID: "shop-pavilion", Asset: "tea-pavilion", X: 4.0, Z: 13.0, Scale: 1.0},
		},
	})

	if w.TimeOfDay != TimeDusk {
		t.Fatalf("expected TimeDusk, got %v", w.TimeOfDay)
	}
	if w.Plots[0].Stage != StageFlowering || w.Plots[0].Species != SpeciesPython {
		t.Fatalf("plot 0 sync failed: %+v", w.Plots[0])
	}
	if len(w.Helpers) != 1 || w.Helpers[0].State != HelperStateTesting {
		t.Fatalf("helper sync failed: %+v", w.Helpers)
	}

	out, err := w.InteractPlot(0)
	if err != nil {
		t.Fatalf("InteractPlot failed: %v", err)
	}
	if out.ID != "iss-1024" || out.NextStage != StageFlowering || w.Plots[0].Stage != StageFlowering || out.HarvestDelta != 0 || w.TotalHarvests != 0 {
		t.Fatalf("click altered a live plot, got %+v (total=%d)", out, w.TotalHarvests)
	}
}

func TestSurfaceRendererQueuesFacesForAllMoods(t *testing.T) {
	w := NewDemoWorld()
	w.RainEnabled = true
	s := NewSurface()
	bounds := myui.Rect{X: 0, Y: 0, W: 960, H: 540}

	for _, tod := range []TimeOfDay{TimeDawn, TimeNoon, TimeDusk, TimeNight} {
		w.SetTimeOfDay(tod)
		w.Update(0.05)
		s.syncCamera(bounds, w)
		ox, oy := s.viewportCenter(bounds)
		mood := render.MoodFor(w.TimeOfDay.String())
		s.Renderer.Reset()
		s.registerLights(w)
		s.Renderer.Submit(s.islandBase, math3d.IdentityTransform(), render.LayerPlinth, s.Camera, ox, oy, mood)
		s.submitCourtyardGround(w, ox, oy, mood)
		w.Water.Submit(s.Renderer, s.Camera, ox, oy, mood)
		if s.Renderer.QueueLen() < 100 {
			t.Fatalf("expected queued faces for %s, got %d", tod, s.Renderer.QueueLen())
		}
	}
}

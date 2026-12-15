package engine

import (
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestFarmClockHandlesRepaintsAndResume(t *testing.T) {
	w, s := NewDemoWorld(), NewSurface()
	now := time.Unix(42, 0)
	s.advance(w, now)
	s.advance(w, now.Add(time.Second/6))
	if abs(w.SimTime-1./6) > .00001 {
		t.Fatalf("ambient clock drift: %g", w.SimTime)
	}
	frame := computeFullKey(myui.Rect{}, w)
	s.advance(w, now.Add(time.Second/6))
	if frame != computeFullKey(myui.Rect{}, w) {
		t.Fatal("repeated paint moved the scene")
	}
	s.advance(w, now.Add(time.Hour))
	if abs(w.SimTime-1./6-.2) > .00001 {
		t.Fatalf("hidden window replayed elapsed time: %g", w.SimTime)
	}
	s.Release()
	s.advance(w, now.Add(2*time.Hour))
	if abs(w.SimTime-1./6-.2) > .00001 {
		t.Fatal("retained old clock across release")
	}
}

func TestCanopyAndHelperPick(t *testing.T) {
	w, s := NewDemoWorld(), NewValleySurface()
	s.lastBounds = myui.Rect{X: 75, Y: 20, W: 1290, H: 854}
	w.SetCameraPreset(CameraTown)
	s.syncCamera(s.lastBounds, w)
	ox, oy := s.viewportCenter(myui.Rect{W: 1290, H: 854})
	// The top bamboo crossbar projects beyond the soil diamond.
	pl := w.Plots[0]
	x, y, _ := s.Camera.Project(math3d.V3(pl.X, 1.35, pl.Z), ox, oy)
	if got := s.Click(x, y, w); got.Kind != InteractPlot || got.Index != 0 || got.NextStage != StageHarvested {
		t.Fatalf("trellis: %+v", got)
	}
	if w.Tags[0].stage != StageHarvested {
		t.Fatal("missing harvest feedback")
	}
	h := &w.Helpers[0]
	x, y, _ = s.Camera.Project(math3d.V3(h.X, bridgeHeight(h.X, h.Z)+.7, h.Z), ox, oy)
	if got := s.Click(x, y, w); got.Kind != InteractHelper || got.ID != h.ID {
		t.Fatalf("bridge: %+v", got)
	}
	if w.findHelper(w.Tags[1].helperID) != h {
		t.Fatal("route not attached to selected helper")
	}
	for range 90 {
		w.Update(1. / 30)
	}
	if len(w.Tags) != 0 || w.TotalHarvests != 1 {
		t.Fatal("transient feedback affected harvest count or failed to expire")
	}
}

func TestWeatherAndRippleInvalidation(t *testing.T) {
	w := NewWorld()
	key := func() surfaceFullKey { return computeFullKey(myui.Rect{}, w) }
	day := key()
	w.ToggleRain()
	if key().base == day.base {
		t.Fatal("rain must invalidate the sunlit backdrop")
	}
	for range 12 {
		w.Water.AddRipple(8, 6)
	}
	before := key()
	w.Water.AddRipple(8, 10)
	if after := key(); after == before || after.base != before.base {
		t.Fatal("replacing a ripple should invalidate only the paused frame")
	}
}

func TestRiverbankReflections(t *testing.T) {
	valley := sharedValley()
	for _, tr := range moorings {
		cam := math3d.NewIsoCamera(0)
		cam.Target = math3d.Vec3{}
		cam.TileScale = 1
		x, y, _ := cam.Project(tr.Pos, 0, 0)
		found := false
		for _, r := range valley.reflections {
			if r.x <= x && r.x+r.width >= x && r.y > y && r.y < y+.6 {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("boat at %+v lacks reflected hull", tr.Pos)
		}
	}
}

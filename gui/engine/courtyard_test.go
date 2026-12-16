package engine

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestCourtyardBedsAndAisles(t *testing.T) {
	w := NewWorld()
	for count := 6; count <= MaxPlots; count++ {
		w.Plots = defaultPlotSlots(count)
		for i, p := range w.Plots {
			if p.X < plotHalfSize || p.Z < plotHalfSize || p.X > WorldSize-plotHalfSize || p.Z > WorldSize-plotHalfSize ||
				(p.X+plotHalfSize > CanalMinX && p.X-plotHalfSize < CanalMaxX) {
				t.Fatalf("plot %d lies outside its bank", i)
			}
			for j, q := range w.Plots[:i] {
				if math.Abs(float64(p.X-q.X)) < 2*plotHalfSize && math.Abs(float64(p.Z-q.Z)) < 2*plotHalfSize {
					t.Fatalf("plots %d and %d overlap", j, i)
				}
			}
			h := Helper{X: 3.5, Z: 4.5, HomePlot: i, State: HelperStateWorking}
			w.assignHelperPath(&h)
			if len(h.Path) == 0 {
				t.Fatalf("%d beds: plot %d unreachable from study", count, i)
			}
			for _, step := range h.Path {
				if !w.IsWalkable(step[0], step[1]) {
					t.Fatalf("%d beds: crossed blocked tile %v on path to plot %d", count, step, i)
				}
			}
			last := h.Path[len(h.Path)-1]
			if math.Hypot(float64(last[0])+.5-float64(p.X), float64(last[1])+.5-float64(p.Z)) > 1.7 {
				t.Fatalf("%d beds: route ends at %v away from plot %d", count, last, i)
			}
		}
	}
}

func TestCourtyardInitialFrameIncludesGround(t *testing.T) {
	w, s := NewDemoWorld(), NewSurface()
	tester := myui.NewTester(func() {
		myui.Box().Style(style.Width(style.Px(960)), style.Height(style.Px(640))).Draw(func(p *myui.Painter, b myui.Rect) {
			s.Draw(p, b, w)
		})
	}, 960, 640)
	defer tester.Close()
	// Inspect a bare grass tile before a second paint can repair a missing base canvas.
	ox, oy := s.viewportCenter(s.lastBounds)
	x, y, _ := s.Camera.Project(math3d.V3(3.5, 0, 10.5), ox, oy)
	r, g, b, _ := tester.Image().At(int(x), int(y)).RGBA()
	if g <= r || g <= b {
		t.Fatalf("expected grass on first paint, got rgb(%d, %d, %d)", r, g, b)
	}
}

func TestCourtyardPresetPicking(t *testing.T) {
	w, s := NewDemoWorld(), NewSurface()
	s.lastBounds = myui.Rect{X: 76, Y: 35, W: 1090, H: 730}
	ox, oy := s.viewportCenter(s.lastBounds)
	for _, preset := range []CameraPreset{CameraTown, CameraVillage, CameraOverview} {
		w.SetCameraPreset(preset)
		s.syncCamera(s.lastBounds, w)
		plot := w.Plots[3]
		point := math3d.V3(plot.X, .36, plot.Z)
		kind := InteractPlot
		if preset == CameraVillage {
			point = math3d.V3(3.1, .7, 2.6)
			kind = InteractBuilding
		} else if !s.lastBounds.Contains(s.PlotAnchor(plot)) {
			t.Fatalf("%s: callout anchor outside viewport", preset)
		}
		x, y, _ := s.Camera.Project(point, ox, oy)
		if hit := s.Click(x-s.lastBounds.X, y-s.lastBounds.Y, w); hit.Kind != kind || (kind == InteractPlot && hit.Index != plot.Index) {
			t.Fatalf("%s: unexpected pick %+v", preset, hit)
		}
	}
}

func TestCourtyardParcelAndWheel(t *testing.T) {
	w, s := NewDemoWorld(), NewSurface()
	before := computeFullKey(myui.Rect{}, w)
	w.Helpers[0].Path = nil
	after := computeFullKey(myui.Rect{}, w)
	if before == after || before.base != after.base {
		t.Fatal("dropping parcel should invalidate only the dynamic layer")
	}
	s.turnWheel(1)
	if s.rotor.Faces[0].V[0] == s.wheel.Faces[0].V[0] {
		t.Fatal("rotor did not turn independently from its template")
	}
	s.turnWheel(0)
	if s.rotor.Faces[0].V[0] != s.wheel.Faces[0].V[0] {
		t.Fatal("rotation accumulated across draws")
	}
}

func TestCourtyardClearingsYieldToBedsAndDecorations(t *testing.T) {
	w := NewWorld()
	for _, c := range []clearing{wellSite, cartSite} {
		if !c.vacant(w) || w.IsWalkable(int(c.x), int(c.z)) {
			t.Fatalf("the initial prop at %+v should be visible and block its tile", c)
		}
	}
	w.ApplySync(&SnapshotSync{Decorations: []DecorationSync{{ID: "placed", Asset: "flower", X: wellSite.x, Z: wellSite.z, Scale: 1}}})
	if wellSite.vacant(w) || !w.IsWalkable(int(wellSite.x), int(wellSite.z)) || !cartSite.vacant(w) {
		t.Fatal("placing flowers by the well should release only the well footprint")
	}
	w = NewWorld()
	w.Plots = defaultPlotSlots(8)
	if cartSite.vacant(w) || !wellSite.vacant(w) {
		t.Fatal("the eighth plot should replace the cart")
	}
	w.Plots = defaultPlotSlots(MaxPlots)
	if cartSite.vacant(w) || wellSite.vacant(w) {
		t.Fatal("full beds must displace both props")
	}
	for _, d := range w.Decorations {
		if d.Asset == "willow" && !d.inForeground(w) {
			t.Fatal("willow must sort with the crops behind its branches")
		}
	}
}

func TestCropCacheTransitions(t *testing.T) {
	w := NewWorld()
	key := func(stage PlotStage) surfaceFullKey {
		w.Plots[0].Stage = stage
		return computeFullKey(myui.Rect{W: 640, H: 480}, w)
	}
	planted := key(StageSeeding)
	for _, stage := range []PlotStage{StageEmpty, StageSprout, StageGrowing, StageFlowering, StageWaiting, StageBroken, StageHarvested} {
		if k := key(stage); k == planted || k.base != planted.base {
			t.Fatalf("crop transition to %s should refresh only the foreground", stage)
		}
	}
	w.Plots[0].Species = SpeciesJS
	if k := key(StageSeeding); k == planted || k.base != planted.base {
		t.Fatal("species change should update only the foreground")
	}
	w.Plots[0].X++
	if key(StageSeeding).base == planted.base {
		t.Fatal("moving a chassis must invalidate the ground and contact shadow")
	}
}

func TestWheelInstancesRotateIndependently(t *testing.T) {
	a, b := NewSurface(), NewSurface()
	a.turnWheel(1)
	if a.wheel != b.wheel || b.rotor.Faces[0] != b.wheel.Faces[0] {
		t.Fatal("rotating a surface should leave the shared template and other views untouched")
	}
}

func TestOppositeBridgeTraffic(t *testing.T) {
	w := NewWorld()
	for _, trip := range []struct {
		x     float32
		state HelperState
		row   int
	}{
		{3.5, HelperStateTesting, BridgeMaxZ - 1},
		{12.5, HelperStateReading, BridgeMinZ},
	} {
		h := Helper{X: trip.x, Z: 4.5, State: trip.state}
		w.assignHelperPath(&h)
		crossed := 0
		for _, step := range h.Path {
			if step[0] >= CanalMinX && step[0] < CanalMaxX {
				if step[1] != trip.row {
					t.Errorf("wrong lane from %v at %v", trip.x, step)
				}
				crossed++
			}
		}
		if crossed != CanalMaxX-CanalMinX {
			t.Fatalf("expected a straight crossing, got %v", h.Path)
		}
	}
}

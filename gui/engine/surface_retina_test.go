package engine

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestSurfaceCanvasResolution(t *testing.T) {
	for _, c := range []struct {
		w, h, device, want float32
	}{
		{1280, 800, 1, 1},
		{1280, 800, 1.5, 1.5},
		{1280, 800, 3, 2},
		{1920, 1080, 2, 2},
		{2560, 1440, 2, 1.5},
		{8192, 800, 2, .5},
	} {
		got := canvasScale(myui.Rect{W: c.w, H: c.h}, c.device)
		if math.Abs(float64(got-c.want)) > 1e-5 {
			t.Errorf("canvas %gx%g at %gx: got scale %g, want %g", c.w, c.h, c.device, got, c.want)
		}
	}
	key := computeFullKey(myui.Rect{W: 3000.6, H: 2764.6}, NewWorld()).base
	if key.w*key.h > maxCanvasPixels {
		t.Fatalf("rounded %dx%d canvas exceeds the texture budget", key.w, key.h)
	}
}

func TestSurfaceRetinaCache(t *testing.T) {
	const width, height = 960, 640
	w, s := NewDemoWorld(), NewValleySurface()
	s.Camera.PanX, s.Camera.PanY = 13, -9
	frame := myui.NewSignal(0)
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = frame.Get()
			myui.Box().Style(style.Width(style.Px(width)), style.Height(style.Px(height))).Draw(func(p *myui.Painter, b myui.Rect) {
				s.Draw(p, b, w)
			})
		})
	}, width, height)
	defer tester.Close()
	camera := *s.Camera
	plot := w.Plots[3]
	anchor := s.PlotAnchor(plot)
	tester.SetScale(2)
	if *s.Camera != camera || anchor != s.PlotAnchor(plot) {
		t.Fatal("moving to a Retina display changed the logical camera or the plot anchor")
	}
	if s.fullValid {
		t.Fatal("a first paint should not allocate a still frame while rebuilding the base")
	}
	frame.Set(1)
	tester.Frame()
	for _, cv := range []*myui.Canvas{s.baseCanvas, s.fullCanvas} {
		if cv == nil {
			t.Fatal("missing Retina canvas")
		}
		if cw, ch := cv.Size(); cw != 2*width || ch != 2*height {
			t.Fatalf("expected a full-resolution cache, got %dx%d", cw, ch)
		}
	}
	ox, oy := s.viewportCenter(s.lastBounds)
	x, y, _ := s.Camera.Project(math3d.V3(3.5, 0, 10.5), ox, oy)
	r, g, b, _ := tester.Image().At(int(2*x), int(2*y)).RGBA()
	if g <= r || g <= b {
		t.Fatalf("missing grass at the projected Retina pixel, got rgb(%d, %d, %d)", r, g, b)
	}
	w.SelectedPlot = plot.Index
	w.ShowFloatingTag(plot.X, 1.35, plot.Z, plot.Title)
	fullDrawn, baseDrawn := s.fullDrawn, s.baseDrawn
	frame.Set(2)
	tester.Frame()
	if !s.fullValid || s.fullDrawn != fullDrawn || s.baseDrawn != baseDrawn {
		t.Fatal("highlighting a plot should reuse both canvases")
	}
	w.Update(1.0 / 30)
	frame.Set(3)
	tester.Frame()
	if s.fullValid || s.baseDrawn != baseDrawn {
		t.Fatal("animated frame should reuse only the base canvas")
	}
	x, y, _ = camera.Project(math3d.V3(plot.X, .36, plot.Z), ox, oy)
	if hit := s.Click(x, y, w); hit.Kind != InteractPlot || hit.Index != plot.Index {
		t.Fatalf("incorrect Retina pick: %+v", hit)
	}
}

// Measure window paint recording after the terrain has warmed up. Image()
// would separately measure MyGo's software renderer, not GPU presentation.
func BenchmarkValleyRetina(b *testing.B) {
	for _, preset := range []CameraPreset{CameraOverview, CameraTown} {
		b.Run(string(preset), func(b *testing.B) {
			w, s := NewDemoWorld(), NewValleySurface()
			w.SetCameraPreset(preset)
			frame := myui.NewSignal(0)
			tester := myui.NewTester(func() {
				myui.Dynamic(func() {
					_ = frame.Get()
					myui.Box().Style(style.Width(style.Px(1280)), style.Height(style.Px(800))).Draw(func(p *myui.Painter, bounds myui.Rect) {
						s.Draw(p, bounds, w)
					})
				})
			}, 1280, 800)
			defer tester.Close()
			tester.SetScale(2)
			b.ReportAllocs()
			for i := 1; b.Loop(); i++ {
				w.Update(1.0 / 30)
				frame.Set(i)
				tester.Frame()
			}
		})
	}
}

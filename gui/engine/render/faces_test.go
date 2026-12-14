package render

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

// Record the two outer districts with a fresh renderer every pass.
// Exercise native instance recording without a software shader replay.
func BenchmarkColdRiverbanks(b *testing.B) {
	tea, town := mesh.BuildTeaTerraces(), mesh.BuildRiverTown()
	cam := math3d.NewIsoCamera(0)
	cam.Target, cam.TileScale = math3d.V3(6.5, 0, 6.5), 1280/36.8
	mood := MoodFor("noon")
	var view myui.Element
	var visible int
	tt := myui.NewTester(func() {
		myui.Box().Ref(&view).Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *myui.Painter, bounds myui.Rect) {
			r := NewRenderer()
			r.SetViewport(bounds)
			r.Submit(tea, math3d.IdentityTransform(), LayerPlinth, cam, 640, 416, mood)
			r.Submit(town, math3d.IdentityTransform(), LayerPlinth, cam, 640, 416, mood)
			visible = r.QueueLen()
			r.drawInstances(p, r.sortedFaces())
		})
	}, 1280, 800)
	defer tt.Close()
	b.ReportAllocs()
	for b.Loop() {
		view.Repaint()
		tt.Frame()
	}
	b.ReportMetric(float64(visible), "faces/op")
}

func TestFaceInstancesCoverageAndOrder(t *testing.T) {
	r := NewRenderer()
	// Submit the nearer green face first. Rendering in submission order
	// instead of depth order would cover it with red in the overlap.
	r.queue = []projectedFace{
		{Count: 3, Depth: 1, Color: style.RGBA(0, 180, 10, 1), Pts: [4]math3d.Vec2{{X: 10, Y: 10}, {X: 28, Y: 10}, {X: 28, Y: 28}}},
		{Count: 4, Color: style.RGBA(220, 15, 10, 1), Pts: [4]math3d.Vec2{{X: 2, Y: 2}, {X: 2, Y: 22}, {X: 22, Y: 22}, {X: 22, Y: 2}}},
	}
	// Force the native-window batch through the small software shader
	// interpreter, since a Tester normally takes the path branch.
	tt := myui.NewTester(func() {
		myui.Box().Style(style.Width(style.Px(32)), style.Height(style.Px(32))).Draw(func(p *myui.Painter, _ myui.Rect) {
			r.drawInstances(p, r.sortedFaces())
		})
	}, 32, 32)
	defer tt.Close()
	for _, scale := range []float32{1, 1.5, 2} {
		tt.SetScale(scale)
		tt.Frame()
		im := tt.Image()
		for _, sample := range []struct {
			x, y  float32
			green bool
		}{{6, 6, false}, {18, 12, true}, {13, 18, false}, {26, 17, true}} {
			red, green, _, _ := im.At(int(sample.x*scale), int(sample.y*scale)).RGBA()
			if (green > red) != sample.green || max(red, green) < 30000 || min(red, green) > 12000 {
				t.Errorf("scale %v sample %+v: red=%d green=%d", scale, sample, red, green)
			}
		}
	}
	f := projectedFace{Count: 4, Pts: [4]math3d.Vec2{{X: 0, Y: 0}, {X: 8, Y: 0}, {X: 2, Y: 2}, {X: 0, Y: 8}}}
	if _, _, ok := f.planes(2); ok {
		t.Fatal("concave face must use the path fill rule")
	}
}

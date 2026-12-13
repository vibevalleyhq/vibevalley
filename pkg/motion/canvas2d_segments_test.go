package motion

import (
	"math"
	"testing"

	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestIndependentSegmentsKeepSubpixelGeometry(t *testing.T) {
	p := &Project{}
	defer p.Close()
	pairs := DrawCmd{
		Op: "stroke", LineWidth: 0.375,
		Path:  &PathSpec{D: "M10.5 8L22.25 42 M65 20L20.5 35"},
		Paint: &PaintSpec{Kind: "color", Color: "#ff0000"},
	}
	lines := DrawCmd{Op: "lines", Lines: []LineSeg{
		{X0: 10, Y0: 5, X1: 10, Y1: 35, Width: 0.7, Color: "#ff0000"},
		{X0: 50, Y0: 15, X1: 15, Y1: 15, Width: 1.25, Color: "#ff0000"},
	}}
	want := []LineSeg{
		{X0: 10.5, Y0: 8, X1: 22.25, Y1: 42, Width: 0.375},
		{X0: 65, Y0: 20, X1: 20.5, Y1: 35, Width: 0.375},
		lines.Lines[0], lines.Lines[1],
	}
	for _, dpi := range []float32{1, 1.5, 2} {
		rec := ui.NewRecorder(func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(g *ui.Painter, _ ui.Rect) {
				p.paintMotionStroke(g, &pairs, 1, 0.5)
				p.paintCanvasLines(g, &lines, 1, 0.5)
			})
		}, ui.RecorderOptions{Width: 160, Height: 100, Scale: dpi})
		t.Cleanup(rec.Close)
		frame := rec.Frame(0, nil)
		if len(frame.Glyphs) != 0 {
			t.Fatalf("scale %g: independent segments recorded %d masks", dpi, len(frame.Glyphs))
		}
		i := 0
		for _, op := range frame.Ops {
			if !op.Transform.Set || op.Radii[0] == 0 {
				continue
			}
			if i >= len(want) {
				t.Fatal("unexpected extra segment")
			}
			r := op.Rect
			radius := r.H / 2
			x0, y0 := op.Transform.Point(r.X+radius, r.Y+radius)
			x1, y1 := op.Transform.Point(r.X+r.W-radius, r.Y+radius)
			width := float64(r.H) * math.Hypot(float64(op.Transform.C), float64(op.Transform.D))
			seg := want[i]
			near := func(got, expected float64) bool { return math.Abs(got-expected*float64(dpi)) < 0.001 }
			if radius != op.Radii[0] || !near(float64(x0), seg.X0) || !near(float64(y0), seg.Y0) ||
				!near(float64(x1), seg.X1) || !near(float64(y1), seg.Y1) || !near(width, seg.Width) {
				t.Fatalf("scale %g: segment %d = (%g,%g) to (%g,%g), width %g, want %+v in DIPs", dpi, i, x0, y0, x1, y1, width, seg)
			}
			i++
		}
		if i != len(want) {
			t.Fatalf("scale %g: drew %d segments, want %d", dpi, i, len(want))
		}
	}
}

func TestConnectedTranslucentStrokeKeepsSharedMask(t *testing.T) {
	p := &Project{}
	defer p.Close()
	cmd := DrawCmd{
		Op: "stroke", LineWidth: 2,
		Path:  &PathSpec{D: "M5 5L40 40L40 5L5 40"},
		Paint: &PaintSpec{Kind: "color", Color: "#ff0000"},
	}
	rec := ui.NewRecorder(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(g *ui.Painter, _ ui.Rect) {
			p.paintMotionStroke(g, &cmd, 1, 0.5)
		})
	}, ui.RecorderOptions{Width: 64, Height: 64})
	defer rec.Close()
	if n := len(rec.Frame(0, nil).Glyphs); n != 1 {
		t.Fatalf("crossing translucent path recorded %d masks, want one for all segments", n)
	}
}

func TestTranslucentLineCrossing(t *testing.T) {
	img, err := render.Still(render.Composition{
		Width: 192, Height: 192, FPS: 60, Frames: 1, Transparent: true, View: func(render.Frame) {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(g *ui.Painter, _ ui.Rect) {
				line := [][2]float32{{16, 16}, {176, 176}, {176, 16}, {16, 176}}
				if !paintRoundLine(g, line, 6, style.RGBA(255, 0, 0, 0.5)) {
					t.Error("large translucent polyline missed shader")
				}
			})
		},
	}, 0, render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, pt := range [][2]int{{16, 16}, {176, 176}, {96, 96}, {120, 120}} {
		c := img.RGBAAt(pt[0], pt[1])
		if c.A < 126 || c.A > 129 || c.R != c.A {
			t.Errorf("expected one translucent layer at %v, got %v", pt, c)
		}
	}
	if c := img.RGBAAt(80, 96); c.A != 0 {
		t.Errorf("unexpected coverage %v", c)
	}
}

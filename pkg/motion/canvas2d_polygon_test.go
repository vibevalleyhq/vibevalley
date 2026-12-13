package motion

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPolygonEdges(t *testing.T) {
	const sharp = "M0 0L200 20L0 40Z"
	for _, tc := range []struct {
		name, path string
		halfWidth  float32
		want       bool
	}{
		{"clockwise", "M0 0L64 0L64 64L0 64Z", 2, true},
		{"counterclockwise", "M0 0L0 64L64 64L64 0Z", 2, true},
		{"concave", "M0 0L64 0L32 24L64 64L0 64Z", 0, false},
		{"star", "M50 0L80 95L2 36L98 36L20 95Z", 0, false},
		{"two subpaths", "M0 0L64 0L64 64ZM4 4L20 4L20 20Z", 0, false},
		{"open", "M0 0L64 0L64 64", 0, false},
		{"sharp fill", sharp, 0, true},
		{"sharp miter", sharp, 2, false},
	} {
		var edges polygonPlanes
		if _, ok := polygonEdges(tc.path, 1, tc.halfWidth, 1, &edges); ok != tc.want {
			t.Errorf("%s accepted = %v, want %v", tc.name, ok, tc.want)
		}
	}
}

func TestPolygonPixels(t *testing.T) {
	p := &Project{}
	defer p.Close()
	solid := func(hex string) *PaintSpec { return &PaintSpec{Kind: "color", Color: hex} }
	fill := DrawCmd{Op: "fill", Path: &PathSpec{D: "M8 8L56 8L8 56Z"}, Paint: solid("#ff0000")}
	stroke := DrawCmd{Op: "stroke", Path: &PathSpec{D: "M72 8L72 56L120 56L120 8Z"}, Paint: solid("#00ff00"), LineWidth: 6, LineJoin: "miter"}
	layer := DrawCmd{
		Op: "cachedLayer", LayerKey: "blue", SW: 56, SH: 56, DX: 130, DY: 4, Alpha: 0.5,
		Children: []DrawCmd{{Op: "fill", Path: &PathSpec{Box: &[4]float64{0, 0, 56, 56}}, Paint: solid("#0000ff")}},
	}
	img, err := render.Still(render.Composition{
		Width: 192, Height: 64, Frames: 1, Transparent: true,
		View: func(render.Frame) {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(g *ui.Painter, _ ui.Rect) {
				if !paintConvexPolygon(g, &fill, 1, 0.5) || !paintConvexPolygon(g, &stroke, 1, 0.75) ||
					!p.paintPolygonLayer(g, "M136.25 12L136.25 56L184.25 56Z", &layer, 1, 0.5, ui.Identity) {
					t.Error("expected all three draws to use the polygon shader")
				}
			})
		},
	}, 0, render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(x, y int, want color.RGBA) {
		t.Helper()
		got := img.RGBAAt(x, y)
		near := func(a, b uint8) bool { return int(a)-int(b) >= -2 && int(a)-int(b) <= 2 }
		if !near(got.R, want.R) || !near(got.G, want.G) || !near(got.B, want.B) || !near(got.A, want.A) {
			t.Errorf("pixel (%d,%d) = %v, want %v", x, y, got, want)
		}
	}
	check(16, 16, color.RGBA{R: 128, A: 128})
	check(48, 48, color.RGBA{})
	check(72, 32, color.RGBA{G: 191, A: 191})
	check(96, 32, color.RGBA{})
	check(66, 32, color.RGBA{})
	check(146, 44, color.RGBA{B: 64, A: 64})
	check(136, 44, color.RGBA{B: 48, A: 48}) // 75% coverage at the fractional left edge.
	check(134, 44, color.RGBA{})
	check(176, 20, color.RGBA{})
}

func TestOutlinedGradientOrder(t *testing.T) {
	path := &PathSpec{D: "M12 12L84 12L84 84L12 84Z"}
	draws := []DrawCmd{
		{Op: "fill", Path: path, Paint: &PaintSpec{Kind: "linear", Y1: 1, Stops: []VectorGradStop{{0, "#ff0000"}, {1, "#0000ff"}}}},
		{Op: "stroke", Path: path, Paint: &PaintSpec{Kind: "color", Color: "#00ff00"}, LineWidth: 10},
		{Op: "stroke", Path: path, Paint: &PaintSpec{Kind: "color", Color: "#ffffff"}, LineWidth: 4, Alpha: 0.5},
	}
	img, err := render.Still(render.Composition{Width: 96, Height: 96, Frames: 1, Transparent: true, View: func(render.Frame) {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(g *ui.Painter, _ ui.Rect) {
			if n := paintOutlinedPolygon(g, draws, 1, 1, 1); n != 2 {
				t.Errorf("combined %d strokes, want 2", n)
			}
			dashed := draws[1]
			dashed.Dash = []float64{2, 2}
			if n := paintOutlinedPolygon(g, []DrawCmd{draws[0], dashed}, 1, 1, 1); n != 0 {
				t.Errorf("included dashed stroke")
			}
		})
	}}, 0, render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	top, bottom := img.RGBAAt(48, 22), img.RGBAAt(48, 74)
	if top.R < 205 || bottom.B < 205 || top.B > 50 || bottom.R > 50 {
		t.Errorf("unexpected gradient endpoints: %v / %v", top, bottom)
	}
	outer, inner := img.RGBAAt(9, 48), img.RGBAAt(12, 48)
	if outer.G != 255 || outer.R != 0 || inner.G != 255 || inner.R < 126 || inner.R > 129 || inner.B != inner.R {
		t.Errorf("unexpected stroke order: %v / %v", outer, inner)
	}
}

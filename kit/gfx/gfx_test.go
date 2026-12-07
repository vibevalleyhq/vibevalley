package gfx

import (
	"bytes"
	"image/png"
	"math"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/kit/geom"
	"vibevalley.dev/vibevalley/kit/gfx/geo3d"
	"vibevalley.dev/vibevalley/kit/gfx/marks"
	"vibevalley.dev/vibevalley/kit/gfx/style"
)

func TestDualBackendsPainterAndSVGPNG(t *testing.T) {
	box := geo3d.Box(2, 2, 2)
	view := geo3d.LookAt(geo3d.Vec3{X: 3, Y: 2, Z: 4}, geo3d.Vec3{X: 0, Y: 0, Z: 0}, geo3d.Vec3{X: 0, Y: 1, Z: 0})
	proj := geo3d.Perspective(math.Pi/3, 16.0/9.0, 0.1, 100.0)
	tris := geo3d.ProjectMesh(box, geo3d.RotateY(0.5), proj.Mul(view), geo3d.Vec3{X: 1, Y: 2, Z: 1}, 240, 135)
	c, _ := style.NamedColor("steelblue")

	// 1. SVG -> PNG export via oksvg + rasterx
	svgText := ProjectedMeshToSVG(tris, c, 240, 135)
	pngBytes, err := RenderSVGToPNG(svgText, 240, 135)
	if err != nil {
		t.Fatalf("RenderSVGToPNG: %v", err)
	}
	dec, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil || dec.Bounds().Dx() != 240 || dec.Bounds().Dy() != 135 {
		t.Fatalf("png decode failed: err=%v bounds=%v", err, dec.Bounds())
	}

	// 2. Direct mygo/ui Painter GPU/CPU draw
	roughSegs := marks.RoughRect(geom.NewRect2(10, 10, 100, 60), marks.DefaultRoughOptions(), marks.RoughRngFromID("gfx-test"))
	roughPath := CubicsToUIPath(roughSegs)
	svgOps := style.ParsePathData("M 10 80 L 110 80 L 60 120 Z")
	svgPath := PathOpsToUIPath(svgOps)

	tester := ui.NewTester(func() {
		ui.Box().Style(mygostyle.Width(240), mygostyle.Height(135)).Draw(func(p *ui.Painter, r ui.Rect) {
			PaintProjectedMesh(p, tris, c, r.X, r.Y)
			p.StrokePath(roughPath, 1.5, ToUIColor(style.ColorBlack))
			p.FillPath(svgPath, ToUIColor(c))
		})
	}, 240, 135)
	tester.Frame()
	if tester.Image() == nil {
		t.Fatalf("expected tester image")
	}
}

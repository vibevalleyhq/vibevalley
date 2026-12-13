package motion

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCurveRetention(t *testing.T) {
	for _, density := range []float32{1, 2} {
		project := &Project{}
		stroke := DrawCmd{Op: "stroke", Path: &PathSpec{D: strings.Repeat("M12 90Q60 4 108 90", 140)}, Paint: &PaintSpec{Kind: "color", Color: "#ff0033"}, LineWidth: 3}
		draw := func(useCache bool) []byte {
			t.Helper()
			img, err := render.Still(render.Composition{Width: int(120 * density), Height: int(120 * density), Scale: density, Frames: 1, Transparent: true, View: func(render.Frame) {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(g *ui.Painter, _ ui.Rect) {
					m := ui.Translation(0.5, 2)
					g.Transform(m, func() {
						if !useCache {
							project.paintMotionStroke(g, &stroke, 1, 0.5)
							return
						}
						if project.paintRepeatedCurve(g, &stroke, 1, 0.5, ui.Scaling(2, 1)) {
							t.Error("reused a scaled curve")
						}
						if !project.paintRepeatedCurve(g, &stroke, 1, 0.5, m) {
							t.Error("expected repeated curve")
						}
						if project.paintRepeatedCurve(g, &stroke, 1, 0.25, m) {
							t.Error("reused a curve after alpha change")
						}
					})
				})
			}}, 0, render.Options{})
			if err != nil {
				t.Fatal(err)
			}
			return img.Pix
		}
		ref := draw(false)
		path := project.loadCachedPath(stroke.Path.D)
		color, _ := motionPaintSolidColor(stroke.Paint)
		if project.repeatedCurve(curveStroke{path, color.StyleColor(0.5), 3, 1, density}) {
			t.Error("first sighting must not allocate a canvas")
		}
		got := draw(true)
		var signal, diff float64
		for i := 3; i < len(got); i += 4 {
			signal += float64(ref[i])
			diff += math.Abs(float64(got[i]) - float64(ref[i]))
		}
		if signal == 0 || diff > 0.08*signal {
			t.Errorf("scale %g: changed alpha coverage by %.1f%%", density, 100*diff/signal)
		}
		project.Close()
	}
}

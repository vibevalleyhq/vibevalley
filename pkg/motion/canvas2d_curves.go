package motion

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Translation does not change the coverage of a local stroke. Reuse a
// full-size surface for recurring complex curves, sharing the layer budget.
type curveStroke struct {
	path              *ui.Path
	color             style.Color
	width, scale, dpi float32
}

func (p *Project) repeatedCurve(key curveStroke) bool {
	p.shaderMu.Lock()
	defer p.shaderMu.Unlock()
	if p.closed.Load() {
		return false
	}
	if slices.Contains(p.recentCurves[:], key) {
		return true
	}
	copy(p.recentCurves[1:], p.recentCurves[:])
	p.recentCurves[0] = key
	return false
}

func (p *Project) paintRepeatedCurve(g *ui.Painter, cmd *drawCmd, scale float32, alpha float64, m ui.Matrix) bool {
	if cmd.Path == nil || len(cmd.Path.D) < 2048 || len(cmd.Path.D) > 256<<10 || !strings.ContainsAny(cmd.Path.D, "QqCc") || strings.ContainsAny(cmd.Path.D, "Aa") ||
		cmd.Paint == nil || cmd.Paint.Kind != "color" || cmd.Shadow != nil || len(cmd.Dash) > 0 || cmd.LineWidth <= 0 || cmd.LineCap != "" || cmd.LineJoin != "" || cmd.Blur != 0 || cmd.Blend != "" ||
		m.A != 1 || m.D != 1 || m.B != 0 || m.C != 0 {
		return false
	}
	col, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return false
	}
	path := p.loadCachedPath(cmd.Path.D)
	if path == nil {
		return false
	}
	dpi := g.Scale()
	z := scale * dpi
	b := path.Bounds()
	// Include the default miter limit, fringe pixels and fractional movement.
	pad := float64(z)*cmd.LineWidth*2 + 2
	x := math.Floor(float64(b.X*z) - pad)
	y := math.Floor(float64(b.Y*z) - pad)
	w := int(math.Ceil(float64((b.X+b.W)*z)+pad) - x)
	h := int(math.Ceil(float64((b.Y+b.H)*z)+pad) - y)
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || w*h*4 > 96<<20 {
		return false
	}
	key := layerCanvasKey{w: w, h: h, stroke: curveStroke{path, col.StyleColor(alpha), float32(cmd.LineWidth), scale, dpi}}
	cv := p.cachedLayerCanvas(key)
	if cv == nil {
		if !p.repeatedCurve(key.stroke) {
			return false
		}
		local := *path
		if dpi != 1 {
			// A Canvas has scale 1. Preserve the screen's rasterization grid
			// before applying the stage transform. Arc flags are not lengths.
			d := curveCoordinate.ReplaceAllStringFunc(cmd.Path.D, func(n string) string {
				x, _ := strconv.ParseFloat(n, 64)
				return " " + strconv.FormatFloat(x*float64(dpi), 'g', -1, 64) + " "
			})
			scaled, err := ui.ParsePath(d)
			if err != nil {
				return false
			}
			local = *scaled
		}
		local.Cap(ui.ButtCap).Join(ui.MiterJoin).Dash(0)
		cv = ui.NewCanvas(w, h)
		cv.Draw(g, func(cp *ui.Painter) {
			cp.Transform(ui.Scaling(scale, scale).Then(ui.Translation(-float32(x), -float32(y))), func() {
				cp.StrokePath(&local, key.stroke.width*dpi, key.stroke.color)
			})
		})
		p.retainLayerCanvas(key, cv)
	}
	g.ImageRegion(cv.Bitmap(), ui.Rect{}, ui.Rect{X: float32(x) / dpi, Y: float32(y) / dpi, W: float32(w) / dpi, H: float32(h) / dpi})
	return true
}

var curveCoordinate = regexp.MustCompile(`[+-]?(?:[0-9]+(?:[.][0-9]*)?|[.][0-9]+)(?:[eE][+-]?[0-9]+)?`)

package motion

import (
	"image"
	"math"
	"sync/atomic"

	"github.com/egoist/mygo/plugins/render"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var paintingActive atomic.Int32

// rasterizeDollyLayer renders an offscreen @dolly/graphics/draw Layer command list
// to an RGBA image. When called outside paintReactive (e.g. during RenderStill's
// pre-eval), it uses full-fidelity mygo GPU rendering (text, paths, clips, batches,
// images); if called inside paintReactive, it falls back to the lock-free CPU path
// so mygo/ui's non-reentrant mutex never deadlocks.
func rasterizeDollyLayer(absDir string, w, h int, cmds []DollyDrawCmd) (*image.RGBA, error) {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	if paintingActive.Load() == 0 {
		tmp := &Project{Dir: absDir}
		defer tmp.Close()
		comp := render.Composition{
			Width:       w,
			Height:      h,
			FPS:         60,
			Frames:      1,
			Transparent: true,
			View: func(_ render.Frame) {
				ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, _ ui.Rect) {
					tmp.execDollyCmdList(painter, cmds, 1.0, 1.0, ui.Identity)
				})
			},
		}
		if img, err := render.Still(comp, 0, render.Options{}); err == nil && img != nil {
			return img, nil
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cpuExecDollyCmds(img, cmds, 0, 0, 1, 1, 1)
	return img, nil
}

func cpuExecDollyCmds(img *image.RGBA, cmds []DollyDrawCmd, ox, oy, sx, sy, alpha float64) {
	for i := range cmds {
		c := &cmds[i]
		a := alpha
		if c.Alpha > 0 && c.Alpha < 1 {
			a *= c.Alpha
		}
		if a <= 0.002 {
			continue
		}
		switch c.Op {
		case "group":
			g := c.Group
			nx, ny, nsx, nsy, na := ox, oy, sx, sy, alpha
			if g != nil {
				nx += g.X * sx
				ny += g.Y * sy
				if g.HasScale {
					nsx *= g.ScaleX
					nsy *= g.ScaleY
				}
				if g.HasAlpha {
					na *= clamp01(g.Alpha)
				}
			}
			cpuExecDollyCmds(img, c.Children, nx, ny, nsx, nsy, na)
		case "fill":
			cpuFillDollyCmd(img, c, ox, oy, sx, sy, a)
		case "stroke":
			cpuStrokeDollyCmd(img, c, ox, oy, sx, sy, a)
		}
	}
}

func cpuBlendPixel(img *image.RGBA, x, y int, c RGBAf, a float64) {
	b := img.Bounds()
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return
	}
	sa := clamp01(c.A * a)
	if sa <= 0.002 {
		return
	}
	o := (y-b.Min.Y)*img.Stride + (x-b.Min.X)*4
	sr := clamp01(c.R) * sa
	sg := clamp01(c.G) * sa
	sb := clamp01(c.B) * sa
	dr := float64(img.Pix[o]) / 255.0
	dg := float64(img.Pix[o+1]) / 255.0
	db := float64(img.Pix[o+2]) / 255.0
	da := float64(img.Pix[o+3]) / 255.0
	inv := 1.0 - sa
	img.Pix[o] = uint8(math.Round(clamp01(sr+dr*inv) * 255))
	img.Pix[o+1] = uint8(math.Round(clamp01(sg+dg*inv) * 255))
	img.Pix[o+2] = uint8(math.Round(clamp01(sb+db*inv) * 255))
	img.Pix[o+3] = uint8(math.Round(clamp01(sa+da*inv) * 255))
}

func cpuEvalPaint(pt *DollyPaint, lx, ly float64) (RGBAf, bool) {
	if pt == nil {
		return RGBAf{}, false
	}
	if pt.Kind == "linear" && len(pt.Stops) >= 2 {
		dx, dy := pt.X1-pt.X0, pt.Y1-pt.Y0
		den := dx*dx + dy*dy
		u := 0.0
		if den > 1e-6 {
			u = clamp01(((lx-pt.X0)*dx + (ly-pt.Y0)*dy) / den)
		}
		return cpuSampleStops(pt.Stops, u), true
	}
	if pt.Kind == "radial" && len(pt.Stops) >= 2 {
		r := max(1e-4, pt.R1)
		u := clamp01(math.Hypot(lx-pt.X1, ly-pt.Y1) / r)
		return cpuSampleStops(pt.Stops, u), true
	}
	return dollyPaintSolidColor(pt)
}

func cpuSampleStops(stops []VectorGradStop, u float64) RGBAf {
	if len(stops) == 0 {
		return RGBAf{}
	}
	if u <= stops[0].Offset {
		c, _ := ParseColorCached(stops[0].Color)
		return c
	}
	for i := 1; i < len(stops); i++ {
		if u <= stops[i].Offset {
			c0, _ := ParseColorCached(stops[i-1].Color)
			c1, _ := ParseColorCached(stops[i].Color)
			span := max(1e-6, stops[i].Offset-stops[i-1].Offset)
			return lerpColor(c0, c1, (u-stops[i-1].Offset)/span)
		}
	}
	c, _ := ParseColorCached(stops[len(stops)-1].Color)
	return c
}

func cpuFillDollyCmd(img *image.RGBA, c *DollyDrawCmd, ox, oy, sx, sy, a float64) {
	if c.Path == nil || c.Paint == nil {
		return
	}
	b := img.Bounds()
	if c.Path.Box != nil || c.Path.RoundRect != nil {
		var rx, ry, rw, rh, rad float64
		if c.Path.Box != nil {
			rx, ry, rw, rh = c.Path.Box[0], c.Path.Box[1], c.Path.Box[2], c.Path.Box[3]
		} else {
			rx, ry, rw, rh, rad = c.Path.RoundRect[0], c.Path.RoundRect[1], c.Path.RoundRect[2], c.Path.RoundRect[3], c.Path.RoundRect[4]
		}
		x0 := max(b.Min.X, int(math.Floor(ox+rx*sx)))
		y0 := max(b.Min.Y, int(math.Floor(oy+ry*sy)))
		x1 := min(b.Max.X, int(math.Ceil(ox+(rx+rw)*sx)))
		y1 := min(b.Max.Y, int(math.Ceil(oy+(ry+rh)*sy)))
		rad = min(rad, min(rw, rh)*0.5)
		for py := y0; py < y1; py++ {
			ly := (float64(py) + 0.5 - oy) / max(1e-6, sy)
			for px := x0; px < x1; px++ {
				lx := (float64(px) + 0.5 - ox) / max(1e-6, sx)
				if rad > 0.5 {
					dx := max(0, max(rx+rad-lx, lx-(rx+rw-rad)))
					dy := max(0, max(ry+rad-ly, ly-(ry+rh-rad)))
					if dx*dx+dy*dy > rad*rad {
						continue
					}
				}
				if col, ok := cpuEvalPaint(c.Paint, lx, ly); ok {
					cpuBlendPixel(img, px, py, col, a)
				}
			}
		}
		return
	}
	if c.Path.Circle != nil {
		cx, cy, r := c.Path.Circle[0], c.Path.Circle[1], c.Path.Circle[2]
		x0 := max(b.Min.X, int(math.Floor(ox+(cx-r)*sx)))
		y0 := max(b.Min.Y, int(math.Floor(oy+(cy-r)*sy)))
		x1 := min(b.Max.X, int(math.Ceil(ox+(cx+r)*sx)))
		y1 := min(b.Max.Y, int(math.Ceil(oy+(cy+r)*sy)))
		for py := y0; py < y1; py++ {
			ly := (float64(py) + 0.5 - oy) / max(1e-6, sy)
			for px := x0; px < x1; px++ {
				lx := (float64(px) + 0.5 - ox) / max(1e-6, sx)
				if (lx-cx)*(lx-cx)+(ly-cy)*(ly-cy) <= r*r {
					if col, ok := cpuEvalPaint(c.Paint, lx, ly); ok {
						cpuBlendPixel(img, px, py, col, a)
					}
				}
			}
		}
	}
}

func cpuStrokeDollyCmd(img *image.RGBA, c *DollyDrawCmd, ox, oy, sx, sy, a float64) {
	if c.Path == nil || c.Paint == nil || c.Path.Box == nil {
		return
	}
	col, ok := dollyPaintSolidColor(c.Paint)
	if !ok {
		return
	}
	bx, by, bw, bh := c.Path.Box[0], c.Path.Box[1], c.Path.Box[2], c.Path.Box[3]
	lw := max(1.0, c.LineWidth)
	x0, y0 := int(math.Floor(ox+bx*sx)), int(math.Floor(oy+by*sy))
	x1, y1 := int(math.Ceil(ox+(bx+bw)*sx)), int(math.Ceil(oy+(by+bh)*sy))
	t := max(1, int(math.Round(lw*sx)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			if px < x0+t || px >= x1-t || py < y0+t || py >= y1-t {
				cpuBlendPixel(img, px, py, col, a)
			}
		}
	}
}

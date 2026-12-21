package motion

import (
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Recorders rasterize StrokePolyline into a mask even for a single segment.
// A batch of diagonal hatches can exhaust the atlas with mostly empty masks.
// Record the same round-ended rectangle that mygo uses in a GPU window.
func paintMotionSegment(p *ui.Painter, a, b [2]float32, width float32, color style.Color) {
	if p.Accelerated() {
		p.StrokePolyline([][2]float32{a, b}, width, color)
		return
	}
	dx, dy := b[0]-a[0], b[1]-a[1]
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if color.A == 0 || !(width > 0 && width <= math.MaxFloat32 && length <= math.MaxFloat32) {
		return
	}
	if length == 0 {
		p.StrokePolyline([][2]float32{a, b}, width, color)
		return
	}

	// Fill snaps each edge to whole device pixels before the transform.
	// Use an integral local radius and scale uniformly to the exact width.
	// Only the far endpoint rounds, by at most 1/2048 of a device pixel.
	dpi := p.Scale()
	r := float32(math.Ceil(float64(width*dpi)*512)) / dpi
	s := width / (2 * r)
	x, y := dx/length*s, dy/length*s
	p.Transform(ui.Matrix{A: x, B: y, C: -y, D: x, X: a[0], Y: a[1]}, func() {
		p.Fill(ui.Rect{X: -r, Y: -r, W: length/s + 2*r, H: 2 * r}, color, r)
	})
}

// A translucent polyline must cover its joins once. Draw the union of its
// round segments in one pass instead of rasterizing a stage-sized mask.
var roundLineShader = sync.OnceValues(func() (*shader.Shader, error) {
	return shader.Compile(`package main
var Points [9]vec2
var Color vec4
var Radius float

func Fragment(dst vec4, pos vec2) vec4 {
	dist2 := 1e20
	for i:=0; i<8;i++ {
		p := pos - Points[i]
		v := Points[i+1] - Points[i]
		t := clamp(dot(p,v) / max(dot(v,v),1e-10), 0, 1)
		q := p-t*v
		dist2 = min(dist2,dot(q,q))
	}
	a:=Color.a*clamp(0.5+(Radius-sqrt(dist2))*pixelScale(),0,1)
	return vec4(Color.rgb*a,a)
}
`)
})

func paintRoundLine(p *ui.Painter, pts [][2]float32, width float32, col style.Color) bool {
	if len(pts) < 3 || len(pts) > 9 || col.A == 255 || col.A == 0 {
		return false
	}
	x0, y0 := pts[0][0], pts[0][1]
	x1, y1 := x0, y0
	for _, pt := range pts[1:] {
		x0, y0 = min(x0, pt[0]), min(y0, pt[1])
		x1, y1 = max(x1, pt[0]), max(y1, pt[1])
	}
	dpi := p.Scale()
	// A NaN between disjoint subpaths also fails this test.
	if !(min(x1-x0, y1-y0)*dpi >= 128) {
		return false
	}
	sh, err := roundLineShader()
	if err != nil {
		return false
	}
	pad := width/2 + 1/dpi
	x0 = float32(math.Floor(float64((x0-pad)*dpi))) / dpi
	y0 = float32(math.Floor(float64((y0-pad)*dpi))) / dpi
	var data [18]float32
	for i := range 9 {
		v := pts[min(i, len(pts)-1)]
		data[2*i], data[2*i+1] = v[0]-x0, v[1]-y0
	}
	c, _ := p.EffectColor(col)
	v := sh.NewValues()
	v.Floats(sh.Uniform("Points"), data[:]...)
	v.Floats(sh.Uniform("Color"), c[:]...)
	v.Float(sh.Uniform("Radius"), width/2)
	sh.Draw(p, ui.Rect{X: x0, Y: y0, W: x1 + pad - x0, H: y1 + pad - y0}, shader.Options{Values: v})
	return true
}

func (p *Project) paintCanvasLines(painter *ui.Painter, cmd *DrawCmd, scale float32, alpha float64) {
	for _, seg := range cmd.Lines {
		if seg.Width <= 0 {
			continue
		}
		col, ok := ParseColorCached(seg.Color)
		if !ok {
			continue
		}
		paintMotionSegment(painter,
			[2]float32{float32(seg.X0) * scale, float32(seg.Y0) * scale},
			[2]float32{float32(seg.X1) * scale, float32(seg.Y1) * scale},
			max(float32(0.5), float32(seg.Width)*scale),
			col.StyleColor(alpha),
		)
	}
}

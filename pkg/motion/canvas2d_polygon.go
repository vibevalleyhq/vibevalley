package motion

import (
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Short, closed convex paths can be drawn as an intersection of half-planes.
// No mask atlas entries are needed as the path changes shape between frames.
const polygonEdgesSource = `package main

var Edges [64]vec3
var Count int

func distanceToEdge(p vec3) float {
	d := dot(Edges[0], p)
	for i := 1; i < 64; i++ {
		if i >= Count {break}
		d = max(d, dot(Edges[i], p))
	}
	return d
}
`

const polygonSource = polygonEdgesSource + `
var Color vec4
var HalfWidth float
var Layer vec3

func Fragment(dst vec4, pos vec2) vec4 {
	p := vec3(pos+Layer.xy, 1)
	d := distanceToEdge(p)
	if HalfWidth > 0 {
		d = abs(d) - HalfWidth
	}
	coverage := clamp(0.5 - d*pixelScale(), 0, 1)
	if Layer.z > 0 {
		return image0Sample(pos / rectSize() * image0Size()) * (Layer.z * coverage)
	}
	a := Color.a * coverage
	return vec4(Color.rgb * a, a)
}
`

var polygonShader = sync.OnceValues(func() (*shader.Shader, error) {
	return shader.Compile(polygonSource)
})

func paintConvexPolygon(p *ui.Painter, cmd *drawCmd, scale float32, alpha float64) bool {
	if cmd.Paint.Kind != "color" || cmd.Shadow != nil {
		return false
	}
	hw := float32(0)
	if cmd.Op == "stroke" {
		if len(cmd.Dash) > 0 || cmd.LineJoin != "" && cmd.LineJoin != "miter" || cmd.Miter != 0 {
			return false
		}
		hw = float32(cmd.LineWidth) * scale * 0.5
	}
	var edges polygonPlanes
	rect, ok := polygonEdges(cmd.Path.D, scale, hw, p.Scale(), &edges)
	if !ok {
		return false
	}
	c, ok := motionPaintSolidColor(cmd.Paint)
	if !ok {
		return false
	}
	sh, err := polygonShader()
	if err != nil {
		return false
	}
	color, _ := p.EffectColor(c.StyleColor(alpha))
	vals := sh.NewValues()
	edges.bind(sh, vals)
	vals.Floats(sh.Uniform("Color"), color[:]...)
	vals.Float(sh.Uniform("HalfWidth"), hw)
	sh.Draw(p, rect, shader.Options{Values: vals})
	return true
}

// Sample a single retained layer in the same pass as its mask. Grouping
// multiple children here would change the opacity where their edges overlap.
func (p *Project) paintPolygonLayer(g *ui.Painter, path string, cmd *drawCmd, scale float32, alpha float64, curM ui.Matrix) bool {
	if cmd.Op != "cachedLayer" || cmd.Blur > 0 || isSpecialBlend(cmd.Blend) {
		return false
	}
	var edges polygonPlanes
	density := g.Scale()
	rect, ok := polygonEdges(path, scale, 0, density, &edges)
	if !ok {
		return false
	}
	sh, err := polygonShader()
	if err != nil {
		return false
	}
	if cmd.Alpha > 0 && cmd.Alpha < 1 {
		alpha *= cmd.Alpha
	}
	if alpha <= 0.002 {
		return true
	}
	bm, dst := p.cachedLayerImage(g, cmd, scale, curM)
	if bm == nil {
		return true
	}
	snap := func(x float32) float32 { return float32(math.Floor(float64(x*density+0.5))) / density }
	vals := sh.NewValues()
	edges.bind(sh, vals)
	vals.Vec3(sh.Uniform("Layer"), snap(dst.X)-rect.X, snap(dst.Y)-rect.Y, float32(clamp01(alpha)))
	sh.Draw(g, dst, shader.Options{Values: vals, Images: [4]*ui.Bitmap{bm}})
	return true
}

type polygonPlanes struct {
	data  [64 * 3]float32
	count int
}

func (e *polygonPlanes) bind(sh *shader.Shader, vals *shader.Values) {
	vals.Int(sh.Uniform("Count"), int32(e.count))
	vals.Floats(sh.Uniform("Edges"), e.data[:e.count*3]...)
}

func polygonEdges(d string, scale, hw, density float32, out *polygonPlanes) (ui.Rect, bool) {
	edges := &out.data
	if len(d) < 8 || len(d) > 4096 || d[0] != 'M' || d[len(d)-1] != 'Z' || strings.Count(d, "M") != 1 || strings.Count(d, "Z") != 1 {
		return ui.Rect{}, false
	}
	pts, _, ok := parseMLPolylinePoints(d, scale)
	if !ok || len(pts) < 4 || len(pts) > len(edges)/3+1 {
		return ui.Rect{}, false
	}
	pts = pts[:len(pts)-1]
	x0, y0 := pts[0][0], pts[0][1]
	x1, y1 := x0, y0
	var area float32
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		area += a[0]*b[1] - b[0]*a[1]
		x0, y0 = min(x0, a[0]), min(y0, a[1])
		x1, y1 = max(x1, a[0]), max(y1, a[1])
	}
	if area == 0 || math.IsInf(float64(area), 0) || math.IsNaN(float64(area)) ||
		min(x1-x0, y1-y0)*density < 32 {
		return ui.Rect{}, false
	}
	// Match Shader.Draw's pixel-snapped origin, including fractional positions.
	padding := 4*hw + 1/density
	x0 = float32(math.Floor(float64((x0-padding)*density))) / density
	y0 = float32(math.Floor(float64((y0-padding)*density))) / density
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		nx, ny := b[1]-a[1], a[0]-b[0]
		length := float32(math.Hypot(float64(nx), float64(ny)))
		if length == 0 {
			return ui.Rect{}, false
		}
		if area < 0 {
			length = -length
		}
		nx, ny = nx/length, ny/length
		// A turn test alone also accepts self-intersecting stars.
		for _, v := range pts {
			if (v[0]-a[0])*nx+(v[1]-a[1])*ny > 1e-4 {
				return ui.Rect{}, false
			}
		}
		edges[i*3], edges[i*3+1], edges[i*3+2] = nx, ny, (x0-a[0])*nx+(y0-a[1])*ny
	}
	if hw > 0 {
		// Below this angle a 4x miter bevels. Keep MyGo's stroke in that case.
		for i := range pts {
			j := (i + 1) % len(pts)
			if edges[i*3]*edges[j*3]+edges[i*3+1]*edges[j*3+1] < -0.875 {
				return ui.Rect{}, false
			}
		}
	}
	out.count = len(pts)
	return ui.Rect{X: x0, Y: y0, W: x1 + padding - x0, H: y1 + padding - y0}, true
}

// Rasterize consecutive miter strokes and a two-stop gradient over the
// same contour together. Coverage of each stroke still blends in order.
const outlinedSource = polygonEdgesSource + `
var From vec4
var To vec4
var Ramp vec3
var Outer vec4
var Inner vec4
var Widths vec2

func over(color vec4, d float, background vec4) vec4 {
	a := color.a*clamp(0.5-d*pixelScale(),0,1)
	return vec4(color.rgb*a,a)+background*(1-a)
}

func Fragment(dst vec4, pos vec2) vec4 {
	p:=vec3(pos,1)
	d:=distanceToEdge(p)
	fill:=mix(From,To,clamp(dot(Ramp,p),0,1))
	result:=over(fill,d,vec4(0))
	result=over(Outer,abs(d)-Widths.x,result)
	return over(Inner,abs(d)-Widths.y,result)
}
`

var outlinedShader = sync.OnceValues(func() (*shader.Shader, error) { return shader.Compile(outlinedSource) })

func paintOutlinedPolygon(g *ui.Painter, cmds []drawCmd, scale float32, alpha, fillAlpha float64) int {
	first := &cmds[0]
	pt := first.Paint
	if first.Blur != 0 || first.Blend != "" || pt == nil || pt.Kind != "linear" || len(pt.Stops) != 2 || pt.Stops[0].Offset != 0 || pt.Stops[1].Offset != 1 || first.Shadow != nil {
		return 0
	}
	s := buildGradStops(pt.Stops, fillAlpha)
	if s[0].Color.A != s[1].Color.A {
		return 0
	}
	var inks [2][4]float32
	var widths [2]float32
	n := 0
	for ; n < 2 && n+1 < len(cmds); n++ {
		x := &cmds[n+1]
		if x.Op != "stroke" || x.Path == nil || x.Path.D != first.Path.D || x.Paint == nil || x.Paint.Kind != "color" || x.Shadow != nil || x.Blend != "" || x.Blur != 0 ||
			len(x.Dash) > 0 || x.LineWidth <= 0 || x.LineJoin != "" && x.LineJoin != "miter" || x.Miter != 0 {
			break
		}
		a := alpha
		if x.Alpha > 0 && x.Alpha < 1 {
			a *= x.Alpha
		}
		c, ok := motionPaintSolidColor(x.Paint)
		if !ok || a <= 0.002 {
			break
		}
		inks[n], _ = g.EffectColor(c.StyleColor(a))
		widths[n] = float32(x.LineWidth) * scale / 2
	}
	if n == 0 {
		return 0
	}
	var edges polygonPlanes
	r, ok := polygonEdges(first.Path.D, scale, max(widths[0], widths[1]), g.Scale(), &edges)
	if !ok {
		return 0
	}
	b, ok := pathSpecBounds(first.Path)
	if !ok {
		return 0
	}
	dx, dy := pt.X1-pt.X0, pt.Y1-pt.Y0
	span := (b[2]-b[0])*math.Abs(dx) + (b[3]-b[1])*math.Abs(dy)
	if span == 0 {
		return 0
	}
	u, v := float32(dx/span)/scale, float32(dy/span)/scale
	start := float32(0.5) + (r.X-float32(b[0]+b[2])*scale/2)*u + (r.Y-float32(b[1]+b[3])*scale/2)*v
	sh, err := outlinedShader()
	if err != nil {
		return 0
	}
	vals := sh.NewValues()
	from, _ := g.EffectColor(s[0].Color)
	to, _ := g.EffectColor(s[1].Color)
	edges.bind(sh, vals)
	vals.Floats(sh.Uniform("From"), from[:]...)
	vals.Floats(sh.Uniform("To"), to[:]...)
	vals.Floats(sh.Uniform("Outer"), inks[0][:]...)
	vals.Floats(sh.Uniform("Inner"), inks[1][:]...)
	vals.Floats(sh.Uniform("Widths"), widths[:]...)
	vals.Vec3(sh.Uniform("Ramp"), u, v, start)
	sh.Draw(g, r, shader.Options{Values: vals})
	return n
}

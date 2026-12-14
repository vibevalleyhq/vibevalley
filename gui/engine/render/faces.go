package render

import (
	"math"
	"slices"
	"sync"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// The GPU draws each convex face as the intersection of its edge half-planes.
// This keeps the thousands of projected meshes out of MyGo's path mask atlas.
// Four normalized lines and a straight-alpha color fit one instance exactly.
var faceShader = sync.OnceValue(func() *shader.Shader {
	return shader.MustCompile(`package main

func Fragment(dst vec4, pos vec2) vec4 {
	p := vec3(pos, 1)
	a := vec3(instanceData(0), instanceData(1), instanceData(2))
	b := vec3(instanceData(3), instanceData(4), instanceData(5))
	c := vec3(instanceData(6), instanceData(7), instanceData(8))
	d := vec3(instanceData(9), instanceData(10), instanceData(11))
	distance := max(max(dot(a,p), dot(b,p)), max(dot(c,p),dot(d,p)))
	alpha := instanceData(15) * clamp(0.5 - distance * pixelScale(), 0, 1)
	return vec4(vec3(instanceData(12), instanceData(13), instanceData(14))*alpha, alpha)
}`)
})

func (r *Renderer) drawInstances(p *myui.Painter, order []uint32) {
	sh := faceShader()
	in := &r.instances
	in.Stride = 16
	// Path fallbacks split large scenes into runs. Preallocate a run,
	// letting longer batches grow without introducing extra draws.
	n := min(len(order), 1024)
	in.Rects = slices.Grow(in.Rects, n)
	in.Data = slices.Grow(in.Data, n*in.Stride)
	flush := func() {
		if len(in.Rects) > 0 {
			sh.DrawInstances(p, *in, shader.Options{})
			in.Rects, in.Data = in.Rects[:0], in.Data[:0]
		}
	}
	for _, i := range order {
		f := &r.queue[i]
		box, edges, ok := f.planes(p.Scale())
		if !ok {
			// Edge-on, folded or concave polygons need the path fill rule.
			flush()
			r.drawPath(p, f)
			continue
		}
		color, _ := p.EffectColor(f.Color)
		in.Rects = append(in.Rects, box)
		in.Data = append(in.Data, edges[:]...)
		in.Data = append(in.Data, color[:]...)
		if len(in.Rects) == shader.MaxInstances {
			flush()
		}
	}
	flush()
}

func (f *projectedFace) planes(scale float32) (myui.Rect, [12]float32, bool) {
	var edges [12]float32
	points := f.Pts[:f.Count]
	lo, hi := points[0], points[0]
	for _, pt := range points[1:] {
		lo.X, hi.X = min(lo.X, pt.X), max(hi.X, pt.X)
		lo.Y, hi.Y = min(lo.Y, pt.Y), max(hi.Y, pt.Y)
	}
	// MyGo snaps instance rectangles to physical pixels. Anchor edge
	// equations there as well, including on fractional-density displays.
	x := (float32(math.Floor(float64(lo.X*scale))) - 1) / scale
	y := (float32(math.Floor(float64(lo.Y*scale))) - 1) / scale
	box := myui.Rect{X: x, Y: y, W: hi.X - x + 1/scale, H: hi.Y - y + 1/scale}
	pad := float32(0)
	if f.Stroke {
		pad = .22 / scale
	}
	turn := float32(0)
	for i, a := range points {
		b, c := points[(i+1)%len(points)], points[(i+2)%len(points)]
		nx, ny := b.Y-a.Y, a.X-b.X
		cross := (a.X-c.X)*nx + (a.Y-c.Y)*ny
		if i == 0 {
			turn = 1
			if cross < 0 {
				turn = -1
			}
		}
		if cross*turn <= 1e-5 {
			return box, edges, false
		}
		m := turn / float32(math.Sqrt(float64(nx*nx+ny*ny)))
		nx, ny = nx*m, ny*m
		edges[3*i], edges[3*i+1], edges[3*i+2] = nx, ny, (x-a.X)*nx+(y-a.Y)*ny-pad
	}
	if len(points) == 3 {
		edges[11] = -1
	}
	return box, edges, true
}

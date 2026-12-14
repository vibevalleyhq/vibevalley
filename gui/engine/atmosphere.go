package engine

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// The rain field is sampled directly from the simulation clock. Set the
// same clock twice and even the streaks over the two outer districts match.
func (s *Surface) paintRain(p *myui.Painter, bounds myui.Rect, t float32) {
	for i := range 188 {
		depth := float32(i%5) * .25
		period := 1.15 - .5*depth
		f := float64(t/period) + float64(i)*.618034
		fall := float32(f - math.Floor(f))
		x := bounds.X + bounds.W*(float32((i*79)%191)/191+.12*(.5-fall))
		y := bounds.Y + (bounds.H+26)*fall
		l := 7 + 15*depth
		p.Line(x, y, x-l*.19, y+l, .65+.55*depth, style.RGBA(211, 238, 254, .27+.38*depth))
	}
}

// A pair of swallows banks above the front quay. The long forked tail
// follows the tangent while the primaries flex behind the leading edge.
func (s *Surface) submitSwallows(t float32, ox, oy float32, mood render.Mood) {
	v, rgb := math3d.V3, math3d.HexRGB
	for i := range 2 {
		a := float64(t)*.46 + float64(i)*.26
		sn, cs := math.Sincos(a)
		x, z := float32(9+6*sn), float32(18.25+1.06*cs+.63*float64(i))
		h := float32(1.41 + .83*math.Sin(a*2+.2) + .4*float64(i))
		// A horizontal shadow keeps the birds connected to the water.
		shadow := v(x, riverLevel, z).Sub(mood.SunDir.Mul(h / mood.SunDir.Y))
		if shadow.Z > 17.48 {
			s.Renderer.SubmitQuadUp(shadow.Add(v(-.35, 0, 0)), shadow.Add(v(0, 0, .15)), shadow.Add(v(.35, 0, 0)), shadow.Add(v(0, 0, -.15)), rgb(0x123449), .24, 0, render.LayerWater, s.Camera, ox, oy, mood)
		}
		tr := math3d.Transform{Pos: v(x, h, z), Yaw: float32(math.Atan2(6*cs, -1.06*sn))}
		flap := float32(math.Sin(41*a) * max(0, math.Cos(3*a)))
		var faces [12]mesh.Face
		bird := mesh.Mesh{Faces: faces[:0], Bounds: math3d.EmptyAABB()}
		mesh.AddOctahedron(&bird, 0, 0, 0, .085, .083, .256, rgb(0x263451))
		for _, side := range [...]float32{-1, 1} {
			wing := v(side*.28, .112+flap*.13, .14)
			tip := v(side*(.57-.09*flap*flap), .12+flap*.34-.14*side*float32(sn), -.13)
			bird.AddQuadEx(v(0, 0, .13), wing, tip, v(side*.139, .02, -.06), rgb(0x26334e), 1, .24, true)
			bird.AddTriEx(v(0, 0, -.12), v(side*.156, .058, -.427), v(side*.079, 0, -.07), rgb(0x14223b), 1, .22, true)
		}
		s.Renderer.Submit(&bird, tr, render.LayerOverlay, s.Camera, ox, oy, mood)
	}
}

func (s *Surface) paintEvening(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	if s.valley != nil {
		// Broken trails begin beyond the edge of the dock, below the lamps.
		for _, tr := range moorings {
			bow := tr.Apply(math3d.V3(-.205, .69, .83))
			x, y, _ := s.Camera.Project(bow, ox, oy)
			y += scale * (bow.Y - riverLevel + .26)
			for j := range 12 {
				phase := float64(world.SimTime)*2.8 + float64(j)*2.11 + float64(bow.X)
				w := scale * float32(.26+.15*math.Sin(phase))
				dx := scale * float32(.14*math.Cos(phase*.5))
				alpha := mood.NightGlow * (.88 - .069*float32(j))
				p.Fill(myui.Rect{X: x + dx - w*.5, Y: y + scale*.092*float32(j), W: w, H: .043 * scale}, style.RGBA(255, 192, 76, alpha), 0)
			}
		}
	}
	if world.RainEnabled {
		return
	}
	for i := range 26 {
		a := float64(i) * 2.4
		t := float64(world.SimTime)
		center := math3d.V3(4.4, .83, 12.98)
		if i%2 == 1 {
			center = math3d.V3(11.9, .83, 12.26)
		}
		pt := center.Add(math3d.V3(float32(2.13*math.Sin(a+.45*t)), float32(.58*math.Sin(7*a+1.38*t)), float32(2.22*math.Cos(2.21*a+.67*t))))
		x, y, _ := s.Camera.Project(pt, ox, oy)
		r := scale * .044 * math3d.Clamp01(float32(.48+.72*math.Sin(5*a+2.6*t)))
		if r < .29 {
			continue
		}
		for j, alpha := range [...]float32{.09, .21, 1} {
			d := r * float32(5-2*j)
			p.Fill(myui.Rect{X: x - d, Y: y - d, W: 2 * d, H: 2 * d}, style.RGBA(255, 246, 121, alpha), d)
		}
	}
}

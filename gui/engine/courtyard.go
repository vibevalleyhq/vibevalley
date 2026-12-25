package engine

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

func bridgeHeight(x, z float32) float32 {
	if z < bridgeMinZ || z > bridgeMaxZ {
		return 0
	}
	return mesh.BridgeDeckHeight(x - 8)
}

// Project the lit faces of each rigid mesh onto the terrace. Give their
// contours one winding so the path union darkens the ground only once,
// even where roof tiles, walls and windows overlap. Rebuilt with the base.
func (s *Surface) castShadow(p *myui.Painter, path *myui.Path, m *mesh.Mesh, tr math3d.Transform, ox, oy float32, mood render.Mood) {
	path.Reset()
	sun := mood.SunDir
	ray := sun.Mul(1 / sun.Y)
	for i := range m.Faces {
		f := &m.Faces[i]
		dot := tr.ApplyNormal(f.Normal).Dot(sun)
		if dot <= 0 && !f.TwoSided {
			continue
		}
		var pts [4]math3d.Vec2
		for j := range f.Count {
			v := tr.Apply(f.V[j])
			q := v.Sub(ray.Mul(v.Y))
			q.X = math3d.Clamp(q.X, 0, worldSize)
			q.Z = math3d.Clamp(q.Z, 0, worldSize)
			q.Y = 0
			pts[j].X, pts[j].Y, _ = s.Camera.Project(q, ox, oy)
		}
		a, b, c := pts[0], pts[1], pts[2]
		area := (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
		if area > -1 && area < 1 {
			continue
		}
		path.MoveTo(a.X, a.Y)
		for j := uint8(1); j < f.Count; j++ {
			k := j
			if area < 0 {
				k = f.Count - j
			}
			path.LineTo(pts[k].X, pts[k].Y)
		}
		path.Close()
	}
	p.FillPath(path, style.RGBA(24, 40, 68, .27-.12*mood.NightGlow))
}

// Project compact ground silhouettes before drawing the raised geometry.
// These stay in the terrace cache and don't require an off-screen shadow map.
func (s *Surface) paintShadows(p *myui.Painter, w *World, ox, oy float32) {
	s.paintGroundDetail(p, w, ox, oy)
	var path myui.Path
	shadow := func(x, z, rx, rz, r, alpha float32) {
		path.Reset()
		for i, pt := range [8][2]float32{
			{-rx + r, -rz}, {rx - r, -rz}, {rx, -rz + r}, {rx, rz - r},
			{rx - r, rz}, {-rx + r, rz}, {-rx, rz - r}, {-rx, -rz + r},
		} {
			sx, sy, _ := s.Camera.Project(math3d.V3(x+pt[0], 0, z+pt[1]), ox, oy)
			if i == 0 {
				path.MoveTo(sx, sy)
			} else {
				path.LineTo(sx, sy)
			}
		}
		path.Close()
		p.FillPath(&path, style.RGBA(19, 33, 44, alpha))
	}
	for _, b := range w.Buildings {
		if b.Kind == "bridge" {
			continue
		}
		shadow(b.X, b.Z, b.HalfX+.04, b.HalfZ+.08, .15, .23)
	}
	for _, x := range []float32{.56, 12.71} {
		shadow(x+1.23, 15.55, 1.48, .17, .075, .23)
	}
	for _, d := range w.Decorations {
		if d.isLantern() {
			shadow(d.X-.1, d.Z-.06, .38, .28, .08, .22)
		}
	}
	shadow(9.53, pumpZ, .39, .412, .049, .32)
	shadow(.68, 12.3, .46, .36, .18, .29)
	shadow(.83, 8.36, .31, 2.12, .12, .23)
	if wellSite.vacant(w) {
		shadow(wellSite.x, wellSite.z, .89, .89, .46, .28)
	}
	if cartSite.vacant(w) {
		shadow(cartSite.x, cartSite.z, .88, .73, .18, .21)
	}
	shadow(4.6, 14, .51, .47, .24, .32)
	shadow(2.06, 12.89, .84, .4, .06, .28)
	shadow(1.08, 4.75, .68, .67, .39, .23)
}

var meadowSites = [...][2]float32{
	{.78, 5.6}, {1.6, 4.98}, {1.3, 6.47}, {.62, 11.46}, {1.08, 12.1},
	{1.79, 14.6}, {2.41, 14.74}, {3.96, 14.25}, {4.93, 14.64}, {5.84, 13.8},
	{5.47, 11.38}, {5.89, 10.82}, {4.48, 9.15}, {2.13, 9.33}, {2.23, 10.25},
	{5.43, 5.15}, {5.8, 5.33}, {9.79, 12.62}, {10.14, 13.07}, {10.1, 14.94},
	{11.29, 14.12}, {11.67, 14.39}, {14.45, 11.6}, {15.04, 10.27}, {14.8, 7.56}, {15.3, 3.43},
	{.51, 14.65}, {.74, 15.15}, {3.12, 15.31}, {3.63, 15.28}, {4.78, 14.97},
	{15.12, 14.71}, {15.46, 14.33}, {14.87, 15.27}, {14.86, 5.01}, {14.49, 5.22},
	{5.11, .73}, {5.58, .41}, {11.37, 12.18}, {11.9, 12.09}, {14.71, 12.12},
}

// Group the meadow into small drifts, leaving the paths and work areas open.
// These low plants are painted below the beds so adding plots covers them.
func buildMeadow() *mesh.Mesh {
	m := mesh.New("meadow")
	v, rgb := math3d.V3, math3d.HexRGB
	greens := [...]uint32{0x8EAC32, 0x709C27, 0xADC532, 0x618424}
	petals := [...]uint32{0xFFF2DC, 0xFFB82D, 0xFF9486}
	for i, c := range meadowSites {
		for j := range 4 {
			x := c[0] + .145*float32(j) - .217
			z := c[1] + .086*float32((i+j*3)%5-2)
			a := float32((i*7+j*5)%11) * .56
			h := .15 + .032*float32((i+j*3)%5)
			stem := v(x, .026, z)
			leaf := rgb(greens[(i+j)%len(greens)])
			for k := range 3 {
				yaw := a + float32(k)*2.4
				span := v(.047, 0, 0).RotateY(yaw)
				bend := stem.Add(v(0, .57*h, .056).RotateY(yaw))
				tip := stem.Add(v(.04, h, .17).RotateY(yaw))
				m.AddQuadEx(stem, bend.Sub(span), tip, bend.Add(span), leaf, 1, .3, true)
			}
			if i%3 != 1 && j != 1 {
				color := rgb(petals[(i/2)%len(petals)])
				mid := v(x, h+.057, z)
				stalk := v(.011, 0, -.011)
				m.AddQuadEx(stem.Sub(stalk), stem.Add(stalk), mid.Add(stalk), mid.Sub(stalk), leaf, 1, 0, true)
				for k := range 5 {
					angle := a + float32(k)*2*math.Pi/5
					tip := mid.Add(v(.115, .057, 0).RotateY(angle))
					w := v(0, 0, .055).RotateY(angle)
					shoulder := mid.Add(v(.074, .036, 0).RotateY(angle))
					m.AddQuadEx(mid, shoulder.Add(w), tip, shoulder.Sub(w), color, 1, .36, true)
				}
				mesh.AddPyramid(m, x, h+.076, z, .037, .037, .036, rgb(0xFD9921))
			}
		}
	}
	return m
}

// A mortised two-rail fence ties the front edge of the garden together.
func addFence(m *mesh.Mesh, x, z float32, spans int) {
	rgb := math3d.HexRGB
	wood, rail := rgb(0xAB6A37), rgb(0xCC8A51)
	for i := 0; i <= spans; i++ {
		px := x + float32(i)*.88
		mesh.AddBox(m, px-.08, 0, z-.08, px+.08, .55, z+.08, rail, wood)
		mesh.AddBox(m, px-.088, .45, z-.088, px+.088, .51, z+.088, rail, rgb(0x79472D))
		mesh.AddPyramid(m, px, .55, z, .08, .08, .075, rail)
		if i < spans {
			for _, h := range []float32{.14, .35} {
				mesh.AddBox(m, px+.07, h, z-.045, px+.81, h+.085, z+.045, rail.Mul(1.1), rail)
			}
		}
	}
}

func buildFixtures() *mesh.Mesh {
	m := mesh.New("fixtures")
	addFence(m, .56, 15.66, 3)
	addFence(m, 12.71, 15.66, 3)
	rgb := math3d.HexRGB
	copper, brass := rgb(0xC16B39), rgb(0xF0B671)
	box := func(x, y, z, w, h, d float32, c math3d.ColorRGB) {
		mesh.AddBox(m, x-w/2, y, z-d/2, x+w/2, y+h, z+d/2, c, c.Mul(.86))
	}
	for _, z := range []float32{pumpZ - .14, pumpZ + .14} {
		box(10.42, .145, z, 1.21, .112, .112, copper)
		for _, x := range []float32{9.92, 10.73} {
			box(x, .126, z, .097, .15, .15, brass)
		}
	}
	const mainX = (eastRackX + middleRackX) / 2
	for i := range 7 {
		z := 4.3 + float32(i)
		box(mainX, .05, z, .13, .12, 1, copper)
		box(mainX, .04, z+.45, .18, .16, .11, brass)
	}
	for _, z := range []float32{6, eastRow2, eastRow3} {
		box(mainX, .06, z, .51, .12, .12, copper)
		box(mainX, .04, z, .19, .17, .18, brass)
	}
	return m
}

// Small pools of light on the ground soften steps between separately lit tiles.
// Flatten the falloff by the same pitch as the projected horizontal plane.
func (s *Surface) paintLightPools(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	if mood.NightGlow < .3 {
		return
	}
	paint := func(px, pz, radius float32) {
		x, y, _ := s.Camera.Project(math3d.V3(px, 0, pz), ox, oy)
		r := s.Camera.TileScale * s.Camera.Zoom * radius
		p.Transform(myui.Matrix{A: 1, D: s.Camera.SinP / s.Camera.CosP, X: x, Y: y}, func() {
			p.FillRadialGradient(myui.Rect{X: -r, Y: -r, W: 2 * r, H: 2 * r}, myui.RadialGradient{
				Radius: r, Stops: []myui.GradientStop{
					{Color: style.RGBA(255, 224, 132, .54*mood.NightGlow)},
					{At: .46, Color: style.RGBA(255, 186, 79, .21*mood.NightGlow)},
					{At: 1, Color: style.RGBA(242, 140, 64, 0)},
				},
			}, 0)
		})
	}
	for _, d := range world.Decorations {
		if d.isLantern() {
			margin := min(d.X, d.Z, worldSize-d.X, worldSize-d.Z)
			paint(d.X, d.Z, min(2.25*d.Scale, margin*1.2))
		}
	}
	if cartSite.vacant(world) {
		paint(cartLamp().X, cartLamp().Z, 1.77)
	}
	paint(3.1, 4.1, 2.6)
}

// Give the bow light and cart lamp the same falloff as the stone lanterns.
func (s *Surface) paintLanternGlow(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	if mood.NightGlow < .3 {
		return
	}
	halo := func(at math3d.Vec3, radius float32) {
		x, y, _ := s.Camera.Project(at, ox, oy)
		r := s.Camera.TileScale * s.Camera.Zoom * radius
		p.FillRadialGradient(myui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, myui.RadialGradient{
			Radius: r, Stops: []myui.GradientStop{
				{Color: style.RGBA(255, 240, 156, .60*mood.NightGlow)},
				{At: .32, Color: style.RGBA(255, 193, 83, .3*mood.NightGlow)},
				{At: 1, Color: style.RGBA(255, 170, 56, 0)},
			},
		}, 0)
	}
	if s.valley != nil {
		for _, tr := range moorings {
			halo(tr.Apply(math3d.V3(-.205, .69, .83)), .72)
		}
		for _, pos := range bankLamps {
			halo(pos, .79)
		}
	}
	for _, d := range world.Decorations {
		if d.isLantern() {
			halo(math3d.V3(d.X, .9*d.Scale, d.Z), .81*d.Scale)
		}
		if d.floating() {
			halo(d.transform(world.Water.HeightAt(d.X, d.Z)).Apply(math3d.V3(-.205, .69, .83)), .68*d.Scale)
		}
	}
	for _, pos := range [...]math3d.Vec3{math3d.V3(2.392, 1.31, 4.24), math3d.V3(3.808, 1.31, 4.24), math3d.V3(13.96, 1.57, 3.75), math3d.V3(11.87, 1.56, 3.555)} {
		halo(pos, .61)
	}
	if cartSite.vacant(world) {
		halo(cartLamp(), .69)
	}
}

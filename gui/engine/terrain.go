package engine

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// Low-frequency color changes give each bank its own slopes of light.
// Keep the fine stone joints on the paths and the grass uninterrupted.
func (s *Surface) submitCourtyardGround(world *World, ox, oy float32, mood render.Mood) {
	rgb, v := math3d.HexRGB, math3d.V3
	for tx := range world.Size {
		if tx >= CanalMinX && tx < CanalMaxX {
			continue
		}
		for tz := range world.Size {
			x, z := float32(tx), float32(tz)
			t := float32(math.Sin(float64(.8*x+.46*z))*.13 + math.Cos(float64(.73*z-.42*x))*.24 + .45)
			t += float32((tx*11+tz*7+tx*tz)%9) * .019
			c := rgb(0x73A860).Mix(rgb(0xB9CF67), t)
			switch {
			case tx == CanalMinX-1 || tx == CanalMaxX:
				c = rgb(0x98A486)
			case tz <= 4 && ((tx > 0 && tx < 6) || (tx >= 10 && tx < 15)):
				c = rgb(0x9B9780)
			}
			s.Renderer.SubmitQuadUp(v(x, 0, z), v(x, 0, z+1), v(x+1, 0, z+1), v(x+1, 0, z), c, 1, 0, render.LayerGround, s.Camera, ox, oy, mood)
		}
	}
}

// Cut corners and a narrow bevel along the upper face catch the light
// without relying on outlines. The same profile is used for smaller pavers.
func flagstone(m *mesh.Mesh, x, z, rx, rz, y, chamfer, yaw float32, c math3d.ColorRGB) {
	v := math3d.V3
	sn, cs := math.Sincos(float64(yaw))
	point := func(px, pz, h float32) math3d.Vec3 {
		return v(x+px*float32(cs)+pz*float32(sn), h, z+pz*float32(cs)-px*float32(sn))
	}
	r := chamfer
	edge := [...]math3d.Vec3{point(-rx+r, -rz, y), point(-rx, -rz+r, y), point(-rx, rz-r, y), point(-rx+r, rz, y), point(rx-r, rz, y), point(rx, rz-r, y), point(rx, -rz+r, y), point(rx-r, -rz, y)}
	m.AddQuad(edge[0], edge[3], edge[4], edge[7], c)
	m.AddQuad(edge[0], edge[1], edge[2], edge[3], c)
	m.AddQuad(edge[7], edge[4], edge[5], edge[6], c)
	for i, a := range edge {
		b := edge[(i+1)%len(edge)]
		outer := func(p math3d.Vec3) math3d.Vec3 { return v(x+(p.X-x)*1.037, y*.69, z+(p.Z-z)*1.037) }
		u, w := outer(a), outer(b)
		m.AddQuad(a, u, w, b, c.Mul(1.07))
		m.AddQuad(u, v(u.X, -.008, u.Z), v(w.X, -.008, w.Z), w, c.Mul(.76))
	}
}

func buildPaving() *mesh.Mesh {
	m := mesh.New("quay")
	rgb := math3d.HexRGB
	for _, x := range []float32{6.78, 9.22} {
		for i := range WorldSize {
			z := float32(i)
			color := rgb(0xC0BCAC).Mul(1 - .034*float32(i%3))
			mesh.AddBox(m, x-.218, -.18, z+.01, x+.218, .066, z+.99, color, color.Mul(.76))
			mesh.AddBox(m, x-.208, .066, z+.019, x+.208, .09, z+.981, color.Mul(1.065), color)
			inner := x - .48
			if x > 8 {
				inner = x + .48
			}
			for j := range 2 {
				fz := z + .5*float32(j)
				tone := rgb(0xA3AE9F).Mul(1 - .05*float32((i+j)%3))
				mesh.AddBox(m, inner-.23, .002, fz+.012, inner+.23, .029, fz+.49, tone, tone.Mul(.79))
			}
		}
	}
	// Broken joints in the slate terraces under the study and workshop.
	for _, left := range []float32{1, 10} {
		for j := range 8 {
			z := .5 + .61*float32(j)
			for k := range 6 {
				x := float32(k) - float32(j%2)*.5
				a, b := max(0, x), min(x+1, float32(5))
				if a >= b {
					continue
				}
				c := rgb(0xD4CFBA).Mul(.92 + .021*float32((j*7+k*3)%6))
				mesh.AddBox(m, left+a+.012, 0, z+.01, left+b-.012, .036, z+.598, c, c.Mul(.84))
			}
		}
	}
	for i, c := range [...][2]float32{
		{3.13, 4.67}, {3.08, 5.32}, {3.24, 6.02}, {3.41, 6.73}, {3.54, 7.48},
		{2.7, 7.53}, {1.88, 7.6}, {4.38, 7.58}, {5.21, 7.76}, {5.99, 7.94},
		{9.88, 8.01}, {9.86, 7.28}, {9.86, 6.57}, {9.85, 5.87}, {9.85, 5.17},
		{3.67, 8.41}, {3.54, 9.25}, {3.48, 10.07}, {3.67, 10.86}, {4.27, 11.47}, {5.07, 11.79}, {5.79, 12.32},
	} {
		small := i >= 15
		rx, rz := float32(.362), float32(.303)
		if small {
			rx, rz = .302, .264
		}
		tone := rgb(0xC6C5B4).Mul(1 - .038*float32((i*13)%5))
		flagstone(m, c[0], c[1], rx, rz, .055+.009*float32(i%3), .06+.024*float32(i%4), .052*float32((i*7)%5-2), tone)
		if small || i < 5 {
			side := float32(1 - 2*(i%2))
			flagstone(m, c[0]+side*(rx+.126), c[1]+.11, .092, .14, .037, .044, .26*side, tone.Mul(.86))
		}
	}
	return m
}

// The two visible sides are masonry above a recessed metal service tray.
// All dimensions are in world units, including the open end of the canal.
func buildIslandPlinth() *mesh.Mesh {
	m := mesh.New("island_plinth")
	v, rgb := math3d.V3, math3d.HexRGB
	for side := range 2 {
		pt := func(t, y, depth float32) math3d.Vec3 {
			if side == 0 {
				return v(t, y, WorldSize+depth)
			}
			return v(WorldSize+depth, y, WorldSize-t)
		}
		panel := func(x0, x1, y0, y1, depth float32, c math3d.ColorRGB, light float32) {
			m.AddQuadEx(pt(x0, y0, depth), pt(x1, y0, depth), pt(x1, y1, depth), pt(x0, y1, depth), c, 1, light, false)
		}
		for i := range WorldSize {
			a := float32(i)
			shade := 1 - .035*float32((i*3+side)%4)
			panel(a, a+1, -1.05, -.59, 0, rgb(0x384051).Mul(shade), 0)
			panel(a, a+1, -1.05, -.958, .006, rgb(0x242C3B), 0)
			panel(a, a+1, -.733, -.596, .01, rgb(0x242C37), 0)
			if i%4 == 1 {
				for j := range 3 {
					x := a + .29 + .155*float32(j)
					panel(x, x+.095, -.865, -.795, .02, rgb(0x5CCBE2), .82)
				}
			}
			if side == 0 && i >= CanalMinX && i < CanalMaxX {
				panel(a, a+1, -.64, 0, .02, rgb(0x187083), .14)
				for j := range 4 {
					x := a + float32(j)*.25
					panel(x, x+.25, -.546, -.03, .026, rgb(0x308E98).Mul(.85+.06*float32((i+j)%4)), .14)
				}
				continue
			}
			// Split stones where their face meets a recessed mortar joint.
			for j := range 2 {
				x := a + float32(j)*.5
				h := .026 * float32((i*5+j*7+side)%4)
				panel(x, x+.5, -.614, -.34+h, 0, rgb(0x777F84).Mul(shade+.05*float32(j)), 0)
				panel(x, x+.5, -.343+h, -.117, 0, rgb(0x929697).Mul(shade-.058*float32(j)), 0)
			}
			if (side == 0 && (i == 6 || i == 9)) || (side == 1 && i > 10 && i < 15) {
				panel(a, a+1, -.14, 0, .012, rgb(0xADAE9E), 0)
			} else {
				panel(a, a+1, -.154, 0, .012, rgb(0x719443), 0)
				panel(a, a+1, -.054, 0, .018, rgb(0xADC958), 0)
				for j := range 3 {
					x := a + .12 + .31*float32(j)
					h := .021 * float32((i*19+j*7+side*2)%6)
					panel(x, x+.16, -.14-h, -.09, .016, rgb(0x779944), 0)
				}
			}
		}
	}
	return m
}

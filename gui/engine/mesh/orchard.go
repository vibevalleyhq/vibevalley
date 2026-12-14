package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// A forked kumquat trained into three staggered fans. Its root flare and
// lower branches remain visible in the gap beneath the front foliage.
func addKumquat(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	root := v(-.03, soilHeight, .05)
	rootShadow(m, root, .56)
	knee, fork := v(-.21, .67, .085), v(.019, 1.07, -.114)
	addBranch(m, root, knee, .147, .1)
	addBranch(m, knee, fork, .1, .069)
	for i := range 5 {
		angle := float32(i) * 1.2566
		foot := root.Add(v(.32, 0, 0).RotateY(angle))
		addBranch(m, foot, root.Lerp(knee, .35), .051, .041)
	}
	for i, p := range []math3d.Vec3{v(-.39, .34, -.36), v(.35, .34, .31), v(.15, .34, -.4)} {
		rootShadow(m, p, .26)
		for j := range 4 {
			leaf(m, p, float32(i)+1.57*float32(j), .278, .149, .085, .114, rgb(0x96C34A))
		}
	}
	for i, pad := range []struct {
		node, center math3d.Vec3
		radius       float32
		tone         uint32
	}{
		{knee, v(-.35, .928, .279), .374, 0x408947},
		{fork, v(.428, 1.14, -.174), .335, 0x5EAD46},
		{fork, v(-.235, 1.392, -.23), .405, 0x78BB46},
	} {
		center := pad.center
		addBranch(m, pad.node, center, .067, .04)
		green := rgb(pad.tone)
		// An uneven skirt and a lighter crown. Short pairs of leaves
		// silhouette the sunny edge without modeling the interior.
		rim := func(j int) math3d.Vec3 {
			r := pad.radius * (.89 + .16*float32(j%2))
			return v(r, 0, 0).RotateY(.33*float32(i) + float32(j)*math.Pi/4)
		}
		for j := range 8 {
			a, b := rim(j), rim(j+1)
			c, d := center.Add(a), center.Add(b)
			p := center.Add(a.Mul(.61)).Add(v(0, .16, 0))
			q := center.Add(b.Mul(.61)).Add(v(0, .16, 0))
			tone := green.Mul(.92 + .09*float32(j%3))
			m.AddTri(center.Add(v(-.043, .21, .012)), p, q, tone)
			m.AddQuad(c, d, q, p, tone.Mul(.83))
			m.AddTri(c, center.Add(v(0, -.139, 0)), d, tone.Mul(.55))
			if j%2 == 0 {
				leaf(m, p, .11+float32(j)*.79, .233, .079, .018, .087, tone.Mul(1.13))
			}
		}
		if bloom {
			for j := range 3 {
				angle := .17 - float32(j)*.93 + float32(i)*.15
				fruit := center.Add(v(pad.radius*.85, .09-.083*float32((j+i)%3), 0).RotateY(angle))
				addCitrus(m, fruit, .091+.018*float32((i+j)%3))
			}
		}
	}
}

func addCitrus(m *Mesh, p math3d.Vec3, radius float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	rim := func(i int) math3d.Vec3 {
		return v(radius, 0, 0).RotateY(float32(i) * 2 * math.Pi / 5)
	}
	top, base := p.Add(v(0, radius, 0)), p.Sub(v(0, radius, 0))
	for j := range 5 {
		a, b := rim(j), rim(j+1)
		c, d := p.Add(a), p.Add(b)
		e := top.Lerp(c, .36)
		f := top.Lerp(d, .36)
		m.AddTriEx(top, e, f, rgb(0xFFD758), 1, .55, false)
		m.AddQuadEx(c, d, f, e, rgb(0xFF8A1B), 1, .46, false)
		m.AddTriEx(c, base, d, rgb(0xEF4B1E), 1, .34, false)
	}
}

// Camellias interleave tall and low stems, broad outer leaves and lighter
// shoots. A central rosette holds the tea blossom above the foliage.
func addCamellias(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	for i, p := range [][3]float32{{-.302, .801, .305}, {.353, .916, -.31}, {-.31, 1.13, -.36}, {.354, .703, .369}} {
		root, crown := v(p[0], soilHeight, p[2]), v(p[0], p[1], p[2])
		rootShadow(m, root, .306)
		stalk(m, root.X, root.Z, root.Y, crown.Y, .028, rgb(0x578035))
		for j := range 8 {
			t := float32(j) / 8
			bud := root.Lerp(crown, t)
			yaw := .75*float32(i) + float32(j)*2.4
			color := rgb(0x16734C).Mix(rgb(0x9FD752), t)
			leaf(m, bud, yaw, .41-.155*t, .175, .064+.037*t, .153-.04*t, color)
		}
		if bloom {
			blossom(m, crown, .256+.019*float32(i%3), float32(i), rgb(0xF8DACC))
		}
	}
}

// Rounded petals cup a ring of pollen. The upper edge is lighter than
// the fold, keeping the flower legible against the leaves at dusk.
func blossom(m *Mesh, center math3d.Vec3, radius, angle float32, tint math3d.ColorRGB) {
	v, rgb := math3d.V3, math3d.HexRGB
	for j := range 5 {
		yaw := angle + float32(j)*2*math.Pi/5
		tip := center.Add(v(radius, radius*.52, 0).RotateY(yaw))
		mid := center.Lerp(tip, .69)
		across := v(0, 0, .39*radius).RotateY(yaw)
		rib := mid.Sub(v(0, radius*.18, 0))
		a, b := mid.Add(across), mid.Sub(across)
		m.AddTriEx(center, a, rib, tint.Mul(.93), 1, .59, true)
		m.AddTriEx(center, rib, b, tint, 1, .63, true)
		m.AddTriEx(rib, a, tip, tint.Mix(rgb(0xFFFADD), .59), 1, .56, true)
		m.AddTriEx(rib, tip, b, tint.Mix(rgb(0xFFFFFF), .77), 1, .69, true)
		a = center.Add(v(radius*.36, radius*.47, 0).RotateY(yaw))
		b = center.Add(v(radius*.36, radius*.47, 0).RotateY(yaw + 2*math.Pi/5))
		m.AddTriEx(center.Add(v(0, .62*radius, 0)), a, b, rgb(0xFFB01B), 1, .76, true)
		m.AddTriEx(center, b, a, rgb(0xEC800F), 1, .5, true)
	}
}

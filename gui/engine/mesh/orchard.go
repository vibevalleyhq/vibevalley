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
	// Leave open space round the root flare except for a front rosette.
	rosette := v(.35, soilHeight, .31)
	rootShadow(m, rosette, .26)
	for j := range 4 {
		leaf(m, rosette, 1+1.57*float32(j), .278, .149, .085, .114, rgb(0x96C34A))
	}
	for i, pad := range []struct {
		node, center math3d.Vec3
		radius       float32
		tone         uint32
	}{
		{knee, v(-.35, .928, .279), .374, 0x50932B},
		{fork, v(.428, 1.14, -.174), .335, 0x68A830},
		{fork, v(-.235, 1.392, -.23), .405, 0x8AC836},
	} {
		center := pad.center
		addBranch(m, pad.node, center, .067, .04)
		green := rgb(pad.tone)
		// An uneven skirt and a lighter crown. Short pairs of leaves
		// silhouette the sunny edge without modeling the interior.
		rim := func(j int) math3d.Vec3 {
			r := pad.radius * (.825 + .104*float32(j%2))
			return v(r, 0, 0).RotateY(.33*float32(i) + float32(j)*math.Pi/4)
		}
		for j := range 8 {
			a, b := rim(j), rim(j+1)
			c, d := center.Add(a), center.Add(b)
			p := center.Add(a.Mul(.61)).Add(v(0, .16, 0))
			q := center.Add(b.Mul(.61)).Add(v(0, .16, 0))
			tone := green.Mul(.84 + .11*float32(j%3))
			m.AddTri(center.Add(v(-.043, .21, .012)), p, q, tone)
			m.AddQuad(c, d, q, p, tone.Mul(.83))
			m.AddTri(c, center.Add(v(0, -.139, 0)), d, tone.Mul(.55))
			angle := .33*float32(i) + float32(j)*math.Pi/4
			if j%2 == 0 {
				leaf(m, center.Add(v(0, .199, 0)), angle+.21, .305, .118, .028, .114, tone.Mul(1.27))
			}
			// Cascade the outer leaves over the skirt towards the fruit.
			if j == 0 || j >= 5 {
				leaf(m, p, angle, .234, .032, -.127, .119, tone.Mul(1.14))
			}
		}
		if bloom {
			for j := range 3 {
				angle := .17 - float32(j)*.93 + float32(i)*.15
				fruit := center.Add(v(pad.radius*.939, .037-.06*float32((j+i)%3), 0).RotateY(angle))
				addCitrus(m, fruit, .098+.015*float32((i+j)%3))
			}
		}
	}
}

func addCitrus(m *Mesh, p math3d.Vec3, radius float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	rim := func(i int) math3d.Vec3 {
		return v(radius, 0, 0).RotateY(float32(i) * math.Pi / 3)
	}
	top, base := p.Add(v(0, radius, 0)), p.Sub(v(0, radius, 0))
	for j := range 6 {
		a, b := rim(j), rim(j+1)
		c, d := p.Add(a), p.Add(b)
		e := top.Add(a.Mul(.69)).Sub(v(0, radius*.263, 0))
		f := top.Add(b.Mul(.69)).Sub(v(0, radius*.263, 0))
		m.AddTriEx(top, e, f, rgb(0xFFB92B), 1, .55, false)
		m.AddQuadEx(c, d, f, e, rgb(0xFF8A1B), 1, .46, false)
		m.AddTriEx(c, base, d, rgb(0xF06617), 1, .44, false)
	}
	// A sun glint on the skin and a small green calyx on top.
	glint := p.Add(v(.76, .54, .4).Mul(radius))
	m.AddTriEx(glint.Add(v(-.14, .16, .04).Mul(radius)), glint.Add(v(-.06, -.12, .23).Mul(radius)), glint.Add(v(.12, -.08, -.11).Mul(radius)), rgb(0xFFF5BA), 1, .85, true)
	m.AddTriEx(top, top.Add(v(.063, .023, .042)), top.Add(v(.03, .018, -.042)), rgb(0x628628), 1, 0, true)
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

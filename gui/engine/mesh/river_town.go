package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

const (
	quayHeight float32 = .21
	towerX     float32 = 11.1
	towerZ     float32 = -3.5
)

// BuildRiverTown builds the east bank in world coordinates. The landing
// steps point down the canal, leaving a narrow passage for the boats.
func BuildRiverTown() *Mesh {
	m := New("river_town")
	riverQuay(m)
	riverPavilion(m)
	riverHouse(m, 7.81, -3.52, 1.05, .88, 1.46, true)
	riverHouse(m, 8.46, -5.61, .77, .74, 1.81, false)
	riverHouse(m, 13.85, -3.25, 1.01, .88, 1.39, true)
	riverTrees(m)
	return m
}

func riverQuay(m *Mesh) {
	rgb, v := math3d.HexRGB, math3d.V3
	stone, edge := rgb(0xCDC6AE), rgb(0x898E86)
	// Each row follows the bend in the bank. Short pavers let the painter
	// sort individual stones against the posts standing on them.
	rows := [...]struct{ left, right float32 }{
		{10.4, 12.1}, {8.15, 13.15}, {7.53, 14.23}, {6.65, 14.73},
		{6.11, 15.19}, {5.77, 15.55}, {5.77, 15.55}, {5.77, 15.55},
		{6.16, 15.55}, {6.16, 15.19}, {6.75, 15.19}, {9.38, 12.59},
	}
	for i, row := range rows {
		z := float32(i)*.52 - 7.43
		for j, a := 0, row.left; a < row.right; j++ {
			b := min(row.right, a+.76)
			if j == 0 && i%2 == 0 {
				b = a + .38
			}
			if row.right-b < .22 {
				b = row.right
			}
			c := stone.Mul(.90 + .026*float32((i*3+j*7+i*j)%6))
			// Shadow under the galleries, the two shop awnings and cypresses.
			switch {
			case a < 6.95 || z < -6.45 || (a > 13.1 && z < -4.95):
				c = rgb(0x80A562).Mul(.9 + .04*float32((i+j)%4))
			case (a > 9.15 && a < 12.2 && z > -5.37 && z < -2.55) ||
				(z > -4.98 && z < -2.14 && (a > 6.18 && a < 8.61 || a > 12.1 && a < 14.7)):
				c = c.Mul(.72)
			}
			m.AddQuad(v(a, quayHeight, z), v(a, quayHeight, z+.52), v(b, quayHeight, z+.52), v(b, quayHeight, z), c)
			if i+1 == len(rows) || a < rows[i+1].left || b > rows[i+1].right {
				t := edge.Mul(.89 + .04*float32(j%4))
				facade(m, a, -.22, b, .135, z+.52, t, 0)
				facade(m, a, .135, b, quayHeight, z+.52, c, 0)
			}
			a = b
		}
		x := row.right
		m.AddQuad(v(x, -.22, z), v(x, quayHeight, z), v(x, quayHeight, z+.52), v(x, -.22, z+.52), edge)
	}
	for i := range 4 {
		z := -1.19 + .167*float32(i)
		AddBox(m, 10.31, -.22, z, 11.89, .14-float32(i)*.078, z+.167, stone, edge)
	}

	// A timber unloading stage, pegged at each corner.
	timber := rgb(0xA56637)
	for i := range 8 {
		x := 7.18 + float32(i)*.25
		AddBox(m, x, .03, -1.72, x+.246, .126, -.77, timber.Mul(1.14+.13*float32(i%2)), timber.Mul(.67))
	}
	for _, x := range [...]float32{7.21, 9.15} {
		for _, z := range [...]float32{-1.57, -.81} {
			AddCylinder(m, x, -.21, z, .081, .073, .49, 6, timber.Mul(1.5), timber.Mul(.72))
		}
	}
	for i := range 3 {
		x := 7.4 + .29*float32(i)
		AddBox(m, x, .126, -1.39, x+.26, .41, -1.05, timber.Mul(1.42), timber)
		AddBox(m, x+.105, .127, -1.4, x+.146, .426, -1.041, rgb(0xFFD48D), rgb(0xDFB764))
	}
}

func riverPavilion(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	wood, ochre := rgb(0xA64325), rgb(0xF6B357)
	for level, r := range [...]float32{.95, .72, .525} {
		base := .305 + .976*float32(level)
		crown := base + .91
		if level == 0 {
			base = quayHeight
		} else {
			base += .234
		}
		for side := range 2 {
			// Wall plane and windows meet edge to edge at the jambs.
			fill := func(a, b, lo, hi float32, c math3d.ColorRGB, light float32) {
				if side == 0 {
					facade(m, towerX+a, lo, towerX+b, hi, towerZ+r, c, light)
					return
				}
				x := towerX + r
				m.AddQuadEx(v(x, lo, towerZ-a), v(x, lo, towerZ-b), v(x, hi, towerZ-b), v(x, hi, towerZ-a), c, 1, light, false)
			}
			n := 7 - level*2
			for j := range n {
				a := -r + 2*r*float32(j)/float32(n)
				b := -r + 2*r*float32(j+1)/float32(n)
				fill(a, b, base, base+.093, wood.Mul(.67), 0)
				fill(a, b, crown-.175, crown-.118, ochre, .27)
				fill(a, b, crown-.118, crown-.054, wood, .05)
				fill(a, a+.064, base+.093, crown-.175, wood, .12)
				fill(a+.064, b-.03, base+.093, crown-.175, rgb(0xFFD57E).Mul(1-.14*float32(j%2)), .78)
				fill(b-.03, b, base+.093, crown-.175, wood.Mul(.67), 0)
			}
		}
		riverEaves(m, r+.32, crown, level == 2)
	}
	for _, x := range [...]float32{9.86, 12.34} {
		paperLantern(m, x, 1.34, -2.21)
	}
	// Gilded lotus finial.
	AddCylinder(m, towerX, 3.65, towerZ, .153, .079, .134, 8, ochre, wood)
	AddOctahedron(m, towerX, 3.83, towerZ, .111, .104, .111, ochre)
	AddCylinder(m, towerX, 3.91, towerZ, .046, .01, .14, 6, ochre, ochre)
}

// Sweep the roof out from a narrow hip to four raised corners. A shallow
// middle course changes the pitch before the upward flare of the last tiles.
func riverEaves(m *Mesh, radius, y float32, top bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	tile, fascia := rgb(0x32536A), rgb(0x74341D)
	start, rise := radius-.60, float32(.305)
	if top {
		start, rise = .096, .555
	}
	for side := range 4 {
		point := func(t, u float32) math3d.Vec3 {
			turn := u * u * u * u * t * t
			r := start + (radius-start)*t + .065*turn
			h := y + rise*(1-t)*(1-.75*t) + .213*turn
			switch side {
			case 0:
				return v(towerX+r*u, h, towerZ+r)
			case 1:
				return v(towerX+r, h, towerZ-r*u)
			case 2:
				return v(towerX-r*u, h, towerZ-r)
			default:
				return v(towerX-r, h, towerZ+r*u)
			}
		}
		n := 8
		if side >= 2 {
			n = 4
		}
		for j := range n {
			u, w := 2*float32(j)/float32(n)-1, 2*float32(j+1)/float32(n)-1
			for k := range 3 {
				in, out := float32(k)/3, float32(k+1)/3
				c := tile.Mul(.86 + .13*float32(j%2) + .06*float32(k))
				m.AddQuad(point(in, u), point(out, u), point(out, w), point(in, w), c)
			}
			a, b := point(1, u), point(1, w)
			lip, beam := v(0, .063, 0), v(0, .124, 0)
			m.AddQuad(a.Sub(lip), b.Sub(lip), b, a, tile.Mul(.55))
			m.AddQuad(a.Sub(beam), b.Sub(beam), b.Sub(lip), a.Sub(lip), fascia)
		}
		// Bright hip tile follows the crease from crest to eave.
		for k := range 3 {
			a, b := point(float32(k)/3, 1), point(float32(k+1)/3, 1)
			u := v(0, .078, 0)
			m.AddQuadEx(a, b, b.Add(u), a.Add(u), tile.Mul(1.45), 1, .12, true)
		}
	}
	if top {
		AddBox(m, towerX-start, y+rise-.04, towerZ-start, towerX+start, y+rise+.03, towerZ+start, tile, tile)
	}
}

// riverHouse faces the port. A whitewashed gable, a timber-framed shop
// front and a striped cotton awning are built separately from the tiled roof.
func riverHouse(m *Mesh, x, z, rx, rz, eave float32, awning bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	plaster, timber := rgb(0xFFEDD1), rgb(0x704127)
	tile := rgb(0x48556B)
	front := z + rz
	for j := range 3 {
		a := x - rx + float32(j)*rx*2/3
		b := a + rx*2/3
		facade(m, a, quayHeight, b, .41, front, rgb(0x807B74), 0)
		facade(m, a, .41, a+.108, eave-.226, front, timber, 0)
		facade(m, a+.108, .41, b, .59, front, plaster, .07)
		facade(m, a+.108, .59, b, eave-.32, front, rgb(0xE7A76D), .56)
		facade(m, a+.108, eave-.32, b, eave-.226, front, plaster, .07)
	}
	facade(m, x+rx-.062, quayHeight, x+rx, eave, front+.033, timber, 0)
	// Set the lattice in a cut-out in the gable wall, aligned with the shop windows.
	const w, h = .84, .76
	const sill, lintel = .11 + .65*h, .11 + 1.555*h
	if awning {
		side := New("shop_return")
		lattice(side, -.02, 0)
		m.Merge(side, math3d.Transform{Pos: v(x+rx, .11, z), Scale: v(w, h, .72), Yaw: math.Pi / 2})
	}
	edges := [...]float32{z - rz, z - .42*w, z, z + .42*w, z + rz}
	for j, a := range edges[:4] {
		b := edges[j+1]
		wall := func(lo, hi float32, c math3d.ColorRGB) {
			m.AddQuad(v(x+rx, lo, a), v(x+rx, hi, a), v(x+rx, hi, b), v(x+rx, lo, b), c)
		}
		wall(quayHeight, .396, rgb(0x908377))
		wall(.396, sill, plaster)
		if !awning || j == 0 || j == 3 {
			wall(sill, lintel, plaster)
		}
		wall(lintel, eave, plaster)
	}
	// Blue-grey tiles turn up at the verges. Rounded ridge caps
	// overlap the thick verge boards at the two gables.
	const height = .49
	m.AddTri(v(x+rx, eave, front), v(x+rx, eave, z-rz), v(x+rx, eave+height, z), plaster)
	for _, sign := range [...]float32{-1, 1} {
		point := func(i int, t float32) math3d.Vec3 {
			up := float32(0)
			if i == 0 || i == 8 {
				up = .115 * t * t
			}
			return v(x+(rx+.164)*(float32(i)*.25-1), eave+height*(1-t)*(1-.48*t)+up, z+sign*(rz+.22)*t)
		}
		for i := range 8 {
			a, b := i, i+1
			if sign < 0 {
				a, b = b, a
			}
			c := tile.Mul(.91 + .14*float32(i%2))
			for k := range 3 {
				p, q := float32(k)/3, float32(k+1)/3
				m.AddQuad(point(a, p), point(a, q), point(b, q), point(b, p), c.Mul(1-.04*float32(k)))
			}
			u, w := point(a, 1), point(b, 1)
			lip := v(0, .092, 0)
			m.AddQuad(u.Sub(lip), w.Sub(lip), w, u, tile.Mul(.53))
		}
	}
	for i := range 4 {
		a := x - rx - .2 + float32(i)*(.5*rx+.1)
		AddBox(m, a, eave+.46, z-.061, a+.5*rx+.1, eave+.582, z+.061, tile.Mul(1.25), tile.Mul(.69))
	}
	if !awning {
		return
	}
	// Bolts of silk run down the counter face beneath the valance.
	for i, tone := range [...]uint32{0xBB5645, 0xFAB252, 0xFFE0A2, 0x388C82, 0x80BF9E} {
		a := x - .72 + float32(i)*.288
		b := a + .288
		facade(m, a, quayHeight, b, .56, front+.41, timber, 0)
		facade(m, a, .56, b, .63, front+.41, rgb(0xAB754D), 0)
		facade(m, a+.025, .343, b-.025, .63, front+.45, rgb(tone), .3)
		m.AddQuad(v(a+.025, .63, front+.16), v(a+.025, .63, front+.45), v(b-.025, .63, front+.45), v(b-.025, .63, front+.16), rgb(tone))
	}
	for i := range 7 {
		a := x - rx + .06 + float32(i)*(2*rx-.12)/7
		b := a + (2*rx-.12)/7
		c := rgb(0xD95C30)
		if i%2 == 1 {
			c = rgb(0xFFC277)
		}
		r, l := v(a, 1.096, front+.43), v(b, 1.096, front+.43)
		m.AddQuad(v(a, 1.18, front+.017), r, l, v(b, 1.18, front+.017), c)
		facade(m, a, .996, b, 1.096, front+.43, c, .24)
		m.AddTriEx(v(a, .996, front+.43), v((a+b)/2, .92, front+.43), v(b, .996, front+.43), c, 1, .24, false)
	}
	for _, a := range [...]float32{x - rx + .104, x + rx - .104} {
		AddBox(m, a-.029, quayHeight, front+.337, a+.029, 1.055, front+.396, timber, timber)
	}
}

func riverTrees(m *Mesh) {
	rgb := math3d.HexRGB
	wood := rgb(0x764C30)
	for i, tree := range [...][3]float32{{6.27, -3.06, 1.34}, {6.59, -4.62, 1.68}, {10.67, -6.48, 1.37}, {12.17, -5.81, 1.98}, {12.93, -5.36, 1.51}, {14.84, -4.92, 1.46}} {
		x, z, h := tree[0], tree[1], tree[2]
		AddCylinder(m, x, quayHeight, z, .083, .052, h*.45, 5, wood, wood)
		for k := range 3 {
			t := float32(k) * .208
			c := rgb(0x36705B).Mix(rgb(0x9BC250), .15+.30*float32(k)+.12*float32(i%2))
			AddOctahedron(m, x+t*.106, quayHeight+h*(.44+t), z, .478-.5*t, h*.293, .465-.54*t, c)
		}
	}
	for i, p := range [...][2]float32{{6.14, -2.44}, {6.44, -2.15}, {6.75, -2.26}, {9.4, -2.045}, {9.71, -2.1}, {12.67, -2.06}, {14.66, -1.89}, {14.88, -2.09}} {
		c := rgb(0x96B944)
		if i%2 == 1 {
			c = rgb(0x728A38)
		}
		AddOctahedron(m, p[0], .34, p[1], .291, .29, .256, c)
	}
}

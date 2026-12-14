package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

const (
	bridgeHalfSpan  = 1.8
	bridgeTreads    = 16
	bridgeHalfWidth = .9
	treadWidth      = 2 * bridgeHalfSpan / bridgeTreads
)

func bridgeCrown(x float32) float32 {
	return 1.09 * (1 - (x/bridgeHalfSpan)*(x/bridgeHalfSpan))
}

// BridgeDeckHeight returns the height of a tread at a local X coordinate.
func BridgeDeckHeight(x float32) float32 {
	if x <= -bridgeHalfSpan || x >= bridgeHalfSpan {
		return 0
	}
	step := min(int((x+bridgeHalfSpan)/treadWidth), bridgeTreads-1)
	return bridgeCrown((float32(step)+.5)*treadWidth - bridgeHalfSpan)
}

// bridgeVault lays the cut-stone ring on two concentric ellipses.
// The soffit and the faces use the same vertices at the canal opening.
func bridgeVault(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	ashlar, mortar, limestone := rgb(0xD3BDA6), rgb(0x7C695F), rgb(0xF5D9BD)
	const stones = 15 // one central keystone
	const z = bridgeHalfWidth
	joint := func(i int) (math3d.Vec3, math3d.Vec3) {
		s, c := math.Sincos(float64(i) * math.Pi / stones)
		return v(-1.11*float32(c), .91*float32(s)-.095, z), v(-1.34*float32(c), 1.132*float32(s)-.095, z)
	}
	for i := range stones {
		a, d := joint(i)
		b, c := joint(i + 1)
		back := v(0, 0, -2*z)
		m.AddQuad(a, a.Add(back), b.Add(back), b, mortar.Mul(1.18+.25*float32(i%2)))
		sill := func(p math3d.Vec3) math3d.Vec3 { return v(p.X, bridgeCrown(p.X)+.129, z) }
		m.AddQuad(d, c, sill(c), sill(d), ashlar.Mul(1.06+.12*float32(i%3)))
		// An eased edge on each voussoir catches the light above the
		// mortar. The keystone uses a lighter cut.
		tone := limestone.Mul(1.36 + .08*float32((i*3)%4))
		if i == stones/2 {
			tone = limestone.Mul(1.7)
		}
		e, f := a.Lerp(b, .055), d.Lerp(c, .055)
		p, q := a.Lerp(b, .10), d.Lerp(c, .10)
		m.AddQuad(a, e, f, d, mortar)
		m.AddQuad(e, p, q, f, limestone.Mul(2.1))
		m.AddQuad(p, b, c, q, tone)
	}
	// Splayed abutments fill the gap between the vault and the banks.
	for _, side := range []float32{-1, 1} {
		for i := range 3 {
			x := 1.34 + (bridgeHalfSpan-1.34)*float32(i)/3
			y := 1.34 + (bridgeHalfSpan-1.34)*float32(i+1)/3
			a, b := min(x*side, y*side), max(x*side, y*side)
			m.AddQuad(v(a, -.095, z), v(b, -.095, z), v(b, bridgeCrown(b)+.09, z), v(a, bridgeCrown(a)+.09, z), ashlar.Mul(1.27-.15*float32(i%2)))
		}
	}
}

func bridgeStair(m *Mesh, i int, a, b float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	limestone, riser := rgb(0xE1CCB9), rgb(0xAF9580)
	h := BridgeDeckHeight((a + b) * .5)
	below := BridgeDeckHeight(b + treadWidth*.5)
	// Offset the stone joints on adjacent treads. Leave the central
	// walking line uninterrupted, including on the split crown.
	shift := .102 * float32((i%2)*2-1)
	edge := float32(.745)
	if i == 0 || i == bridgeTreads-1 {
		edge = .888
	}
	edges := [...]float32{-edge, -.284 + shift, .284 + shift, edge}
	for j, z1 := range edges[1:] {
		z0 := edges[j]
		color := limestone.Mul(1 - .038*float32((i+j*2)%3))
		if j > 0 {
			m.AddQuad(v(a, h, z0), v(a, h, z0+.013), v(b, h, z0+.013), v(b, h, z0), riser)
			z0 += .013
		}
		m.AddQuad(v(a, h, z0), v(a, h, z1), v(b, h, z1), v(b, h, z0), color)
		if i >= bridgeTreads/2 {
			z0 = edges[j]
			lip := max(below, h-.024)
			if lip > below {
				m.AddQuad(v(b, below, z0), v(b, lip, z0), v(b, lip, z1), v(b, below, z1), riser.Mul(.85+.06*float32((i+j)%3)))
			}
			m.AddQuad(v(b, lip, z0), v(b, h, z0), v(b, h, z1), v(b, lip, z1), color)
		}
	}
}

// BuildStoneArchBridge spans the canal along X with a stepped walking
// line between the two carved balustrades.
func BuildStoneArchBridge() *Mesh {
	m := New("stone_arch_bridge")
	bridgeVault(m)
	for i := range bridgeTreads {
		a, b := float32(i)*treadWidth-bridgeHalfSpan, float32(i+1)*treadWidth-bridgeHalfSpan
		bridgeStair(m, i, a, b)
	}
	return m
}

// The parapets sort with the walkers. Keep the walking lanes clear and
// the far parapet behind the feet while the near wall hides the ankles.
func buildBridgeRails() *Mesh {
	m := New("bridge_rails")
	posts := [...]float32{-1.69, -.85, 0, .85, 1.69}
	for _, z := range []float32{-.81, .81} {
		for i, right := range posts[1:] {
			bridgePanel(m, posts[i]+.077, right-.077, z)
		}
		for _, x := range posts {
			bridgePost(m, x, z)
		}
	}
	// A six-petal stone rosette on the keystone, with a chamfered rim.
	y := bridgeCrown(0) - .03
	stone := math3d.HexRGB(0xE9D6C4)
	for i := range 12 {
		point := func(j int, radius, depth float32) math3d.Vec3 {
			s, c := math.Sincos(math.Pi * float64(j) / 6)
			return math3d.V3(.196*radius*float32(s), y+.126*radius*float32(c), bridgeHalfWidth+depth)
		}
		edge := func(j int) math3d.Vec3 { return point(j, .69-.43*float32(j%2), .087) }
		u, v := edge(i), edge(i+1)
		a, b := point(i, .84, .087), point(i+1, .84, .087)
		c, d := point(i, .19, .087), point(i+1, .19, .087)
		m.AddTri(d, c, point(i, 0, .096), math3d.HexRGB(0xFFA02C).Mul(1.9))
		m.AddQuad(v, u, c, d, stone.Mul(1.79))
		m.AddQuad(u, v, b, a, stone.Mul(.85))
		m.AddQuad(a, b, point(i+1, 1, .061), point(i, 1, .061), stone.Mul(1.34))
		m.AddQuad(point(i, 1, .061), point(i+1, 1, .061), point(i+1, 1, 0), point(i, 1, 0), stone.Mul(1.1))
	}
	return m
}

// The cross section follows the arch, with a recessed field
// between the sill and a chamfered handrail.
func bridgePanel(m *Mesh, left, right, z float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	stone := rgb(0xF0D4BB).Mul(1.42)
	trim := rgb(0xE3CCB9)
	hollow := rgb(0xE9C3A4).Mul(1.17)
	const n = 4
	for i := range n {
		a, b := left+(right-left)*float32(i)/n, left+(right-left)*float32(i+1)/n
		band := func(h0, d0, h1, d1 float32, tone math3d.ColorRGB) {
			p, q := bridgeCrown(a), bridgeCrown(b)
			m.AddQuad(v(a, p+h0, z+d0), v(b, q+h0, z+d0), v(b, q+h1, z+d1), v(a, p+h1, z+d1), tone)
		}
		band(-.036, .098, .06, .098, stone.Mul(.76))
		band(.06, .098, .155, .098, stone.Mul(1.05))
		band(.155, .098, .175, .054, trim)
		band(.175, .054, .445, .058, hollow)
		band(.445, .058, .445, .09, hollow)
		band(.445, .09, .51, .09, stone)
		band(.51, .09, .53, .065, trim)
		band(.53, .065, .53, -.09, trim)
		// Split each leaf along a raised midrib, facing outwards
		// on the left and right halves of the carved stone panel.
		sprig := func(t, h, d float32) math3d.Vec3 {
			x := a + (b-a)*t
			return v(x, bridgeCrown(x)+h, z+d)
		}
		low, high := float32(.19), float32(.347)
		if i == 1 || i == 2 {
			high = .414
		}
		if i < n/2 {
			low, high = high, low
		}
		u, w := sprig(.025, low, .094), sprig(.975, high, .094)
		m.AddTri(u, w, sprig(.5, (low+high)*.5+.060, .079), trim.Mul(1.44))
		m.AddTri(w, u, sprig(.5, (low+high)*.5-.060, .079), trim.Mul(1.79))
	}
}

func bridgePost(m *Mesh, x, z float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	h := bridgeCrown(x)
	stone, trim, gilt := rgb(0xD2BAA4), rgb(0xE9D0BD), rgb(0xFFA02C)
	block := func(r, low, high float32) {
		facade(m, x-r, h+low, x+r, h+high, z+r, stone.Mul(1.58), 0)
		m.AddQuad(v(x+r, h+low, z-r), v(x+r, h+high, z-r), v(x+r, h+high, z+r), v(x+r, h+low, z+r), stone)
		m.AddQuad(v(x-r, h+high, z-r), v(x-r, h+high, z+r), v(x+r, h+high, z+r), v(x+r, h+high, z-r), trim)
	}
	block(.107, -.104, .137)
	block(.084, .137, .57)
	facade(m, x-.051, h+.19, x+.051, h+.52, z+.09, stone.Mul(.85), 0)
	facade(m, x-.036, h+.21, x+.036, h+.504, z+.094, trim.Mul(1.48), 0)
	block(.116, .57, .65)
	// Brass ferrule, rounded stone petals and a gold tip.
	const petals = 6
	for i := range petals {
		point := func(j int, y, r float32) math3d.Vec3 {
			s, c := math.Sincos(2 * math.Pi * float64(j) / petals)
			return v(x+float32(c)*r, h+y, z+float32(s)*r)
		}
		p, q := point(i, .671, .091), point(i+1, .671, .091)
		a, b := point(i, .76, .098), point(i+1, .76, .098)
		tip := v(x, h+.89, z)
		c, d := point(i, .824, .05), point(i+1, .824, .05)
		m.AddQuadEx(point(i, .65, .085), p, q, point(i+1, .65, .085), gilt, 1, .33, false)
		m.AddQuad(p, a, b, q, trim)
		m.AddQuad(a, c, d, b, trim.Mul(1+.09*float32(i%2)))
		m.AddTriEx(c, tip, d, gilt, 1, .23, false)
	}
}

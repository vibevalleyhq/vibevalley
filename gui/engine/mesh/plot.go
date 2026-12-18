package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

const soilHeight = float32(0.34)

// BuildPlotServerBase builds a raised bed in a ventilated server chassis.
func BuildPlotServerBase() *Mesh {
	m := New("plot_server_base")
	v, rgb := math3d.V3, math3d.HexRGB
	iron, inset, steel := rgb(0x475061), rgb(0x0D1625), rgb(0xA2B0B2)
	// The rolled rim slopes down into the soil. Break it at the same
	// intervals as the bays so sorting keeps both lips in front of the tray.
	for side := range 4 {
		// Local Z points out of the rack. The fixed camera sees the front
		// and right panels and only the top edges of the other two sides.
		point := func(x, y, d float32) math3d.Vec3 {
			switch side {
			case 0:
				return v(x, y, d)
			case 1:
				return v(d, y, -x)
			case 2:
				return v(-x, y, -d)
			default:
				return v(-d, y, x)
			}
		}
		strip := func(x, half, y0, d0, y1, d1 float32, col math3d.ColorRGB, glow float32) {
			m.AddQuadEx(point(x-half, y0, d0), point(x+half, y0, d0), point(x+half, y1, d1), point(x-half, y1, d1), col, 1, glow, false)
		}
		for _, x := range [...]float32{-.48, 0, .48} {
			strip(x, .24, .315, .892, .369, .853, rgb(0x6E7A83), 0)
			strip(x, .24, .369, .853, .384, .84, rgb(0xCDD6CA), 0)
			strip(x, .24, .384, .84, .384, .748, iron, 0)
			// Short recessed light pipes inside the brass corner guards.
			if x != 0 {
				// Center the inlay on the rail so its higher face sorts last.
				strip(x, .19, .386, .824, .386, .764, inset, 0)
				strip(x, .166, .388, .813, .388, .775, rgb(0x35DACC), .85)
				strip(x, .147, .39, .801, .39, .787, rgb(0xB0FFF1), .77)
			}
			if side >= 2 {
				strip(x, .24, .384, .748, soilHeight-.045, .74, inset, 0)
				continue
			}
			strip(x, .24, 0, .838, .063, .838, inset, 0)
			strip(x, .24, .063, .87, .092, .883, iron, 0)
			// Segment the backplate so all indicator lamps sort in front of it.
			bay := func(mid, half float32) {
				strip(mid, half, .092, .883, .311, .883, rgb(0x303745), 0)
				strip(mid, half-.009, .122, .888, .286, .888, inset, 0)
			}
			strip(x, .24, .311, .883, .326, .892, inset, 0)
			switch {
			case x == 0 && side == 0:
				// Recessed pull bar with two return brackets.
				bay(0, .105)
				for _, dx := range [...]float32{-.1725, .1725} {
					bay(dx, .0675)
					AddBox(m, dx-.025, .158, .885, dx+.025, .254, .912, steel, iron)
				}
				strip(x, .17, .154, .915, .23, .915, rgb(0x206363), .19)
				strip(x, .126, .168, .916, .213, .916, rgb(0x57E4CD), .77)
				strip(x, .17, .23, .915, .252, .89, rgb(0xCFD6D5), 0)
			case side == 1 && x == 0:
				// Brass coolant port aligned with the cross-pipe.
				bay(-.18, .06)
				bay(.18, .06)
				for i := range 4 {
					strip(-.09+.06*float32(i), .03, .092, .882, .311, .882, inset, 0)
				}
				ring := func(i int, r, d float32) math3d.Vec3 {
					sn, cs := math.Sincos(float64(i) * math.Pi / 3)
					return point(r*float32(cs), .178+r*float32(sn), d)
				}
				for j := range 6 {
					m.AddQuad(ring(j, .11, .891), ring(j+1, .11, .891), ring(j+1, .071, .915), ring(j, .071, .915), rgb(0xE29A4A))
					m.AddTri(point(0, .178, .915), ring(j, .071, .915), ring(j+1, .071, .915), rgb(0x7D4425))
				}
			case side == 1 && x < 0:
				for i := range 3 {
					dx := x + .16*float32(i-1)
					bay(dx, .08)
					strip(dx, .055, .158, .912, .244, .912, rgb(0x25454C), 0)
					strip(dx, .062, .25, .912, .264, .904, steel, 0)
				}
			default:
				// Split the grille into cells so the angled fins keep a
				// visible dark gap when seen from above.
				for j := range 6 {
					dx := x + .08*(float32(j)-2.5)
					strip(dx, .040, .092, .883, .311, .883, inset, 0)
					strip(dx, .012, .13, .91, .28, .894, rgb(0x73808C), 0)
					strip(dx, .04, .195, .913, .208, .907, rgb(0x627582), 0)
				}
			}
		}
	}
	// Corner guards wrap around both sides and fold over the top rail.
	for _, x := range [...]float32{-.818, .818} {
		for _, z := range [...]float32{-.818, .818} {
			// A pair of brass studs secure the shoe underneath the cap.
			for _, axis := range [...]math3d.Vec3{v(1, 0, 0), v(0, 0, -1)} {
				n := v(-axis.Z, 0, axis.X)
				at := func(dx, y, r float32) math3d.Vec3 {
					return v(x, y, z).Add(axis.Mul(dx)).Add(n.Mul(r))
				}
				band := func(y0, y1, r float32, col math3d.ColorRGB) {
					m.AddQuad(at(-r, y0, r), at(r, y0, r), at(r, y1, r), at(-r, y1, r), col)
				}
				band(0, .21, .096, rgb(0x364355))
				band(.21, .23, .098, inset)
				m.AddQuadEx(at(-.023, .109, .099), at(0, .086, .099), at(.023, .109, .099), at(0, .132, .099), rgb(0xFDBC6C), 1, .41, false)
				m.AddQuadEx(at(-.101, .23, .101), at(.101, .23, .101), at(.101, .379, .101), at(-.101, .379, .101), rgb(0xEA803D), 1, .27, false)
			}
			const outer, inner = .101, .078
			a, b, c, d := v(x-outer, .379, z-outer), v(x-outer, .379, z+outer), v(x+outer, .379, z+outer), v(x+outer, .379, z-outer)
			p, q, r, s := v(x-inner, .402, z-inner), v(x-inner, .402, z+inner), v(x+inner, .402, z+inner), v(x+inner, .402, z-inner)
			trim := rgb(0xFFD181)
			m.AddQuad(a, b, q, p, trim)
			m.AddQuad(b, c, r, q, trim)
			m.AddQuad(c, d, s, r, trim)
			m.AddQuad(d, a, p, s, trim)
			m.AddQuad(p, q, r, s, rgb(0xEA913B))
			// Recessed washer and a bright slotted screw.
			bolt := func(y, radius float32, col math3d.ColorRGB) {
				m.AddQuad(v(x-radius, y, z), v(x, y, z+radius), v(x+radius, y, z), v(x, y, z-radius), col)
			}
			bolt(.406, .064, rgb(0x8E4019))
			bolt(.414, .045, rgb(0xFFE9AC))
			m.AddQuad(v(x-.025, .423, z-.006), v(x-.025, .423, z+.006), v(x+.025, .423, z+.006), v(x+.025, .423, z-.006), inset)
		}
	}
	return m
}

// Each raised seed row has a dark furrow either side of the crown.
// Keep the crown level with the planted roots and below the lotus pond.
func BuildPlotSoil(col math3d.ColorRGB) *Mesh {
	m := New("plot_soil")
	v := math3d.V3
	const step, half, low = .296, .085, soilHeight - .044
	for i := range 5 {
		x := float32(i-2) * step
		for j := range 4 {
			z := (float32(j) - 1.5) * .37
			k := (i*17 + j*11 + i*j*7) % 19
			earth := col.Mul(.62 + .021*float32(k))
			strip := func(x0, y0, x1, y1, shade float32) {
				m.AddQuad(v(x+x0, y0, z-.185), v(x+x0, y0, z+.185), v(x+x1, y1, z+.185), v(x+x1, y1, z-.185), earth.Mul(shade))
			}
			strip(-step/2, low, -half, soilHeight, .65)
			strip(-half, soilHeight, half, soilHeight, 1.06)
			strip(half, soilHeight, step/2, low, .77)
			// Clods and straw are low enough to stay submerged in flooded beds.
			at := v(x+.021*float32(k%4-1), soilHeight, z+.021*float32(k%6))
			r := .019 + .007*float32(k%4)
			peak := at.Add(v(.21*r, .019, 0))
			a, b := at.Add(v(-r, 0, r*.71)), at.Add(v(r, 0, r*.71))
			m.AddTri(a, b, peak, earth.Mul(1.35))
			m.AddTri(b, at.Add(v(r*.45, 0, -r)), peak, earth.Mul(1.81))
			speck := v(x+.038, soilHeight+.002, z-.017*float32(k%5))
			m.AddTri(speck.Add(v(-.03, 0, .003)), speck.Add(v(.024, .012, .02)), speck.Add(v(.019, 0, -.012)), col.Mul(1.43))
		}
	}
	return m
}

func addBedSurface(m *Mesh, y float32, col math3d.ColorRGB) {
	v := math3d.V3
	const step = .37
	for i := range 4 {
		for j := range 4 {
			x, z := step*float32(i-2), step*float32(j-2)
			c := col.Mul(.94 + .035*float32((i*3+j)%4))
			m.AddQuad(v(x, y, z), v(x, y, z+step), v(x+step, y, z+step), v(x+step, y, z), c)
		}
	}
}

// BuildCropMesh returns the static mesh cached for a crop stage and species.
func BuildCropMesh(stage, species string) *Mesh {
	m := New("crop_" + stage + "_" + species)
	v, rgb := math3d.V3, math3d.HexRGB
	switch stage {
	case "growing", "flowering":
		bloom := stage == "flowering"
		switch species {
		case "go":
			addBeanVines(m, bloom)
		case "python":
			addRice(m, bloom)
		case "js":
			addLotus(m, bloom)
		case "rust":
			addKumquat(m, bloom)
		default:
			addCamellias(m, bloom)
		}
	case "seeding":
		// A dormant seed tray stays visibly distinct from a queued sprout.
		for _, x := range []float32{-.34, .34} {
			for _, z := range []float32{-.37, 0, .37} {
				rootShadow(m, v(x, soilHeight, z), .185)
				AddPyramid(m, x, soilHeight+.003, z, .174, .14, .11, rgb(0x9E6746))
				AddOctahedron(m, x+.01, soilHeight+.09, z, .054, .06, .047, rgb(0xFFCF6D))
			}
		}
	case "sprout":
		for i, p := range [][2]float32{{-.34, -.36}, {.32, -.38}, {-.30, .32}, {.34, .36}} {
			x, z := p[0], p[1]
			rootShadow(m, v(x, soilHeight, z), .246)
			AddPyramid(m, x, soilHeight, z, .109, .11, .036, rgb(0x724B32))
			h := .212 + .027*float32(i%3)
			stalk(m, x, z, soilHeight, soilHeight+h, .015, rgb(0x819F26))
			root := v(x, soilHeight+h, z)
			angle := .34 + float32(i)*.49
			blade(m, root, angle+1.57, .232, .18, .142, .083, rgb(0xBCD946))
			blade(m, root, angle-1.57, .241, .146, .093, .082, rgb(0x8DC92E))
			blade(m, root, angle, .116, .184, .219, .041, rgb(0xCCE351))
		}
	case "waiting":
		// Tapered fissures reach from the parched ground towards each root.
		for i, p := range [][2]float32{{-.4, -.3}, {.30, -.33}, {-.26, .31}, {.39, .37}} {
			root := v(p[0], soilHeight, p[1])
			yaw := float32(i) * 1.57
			crack := rgb(0x80502F)
			mid := root.Mul(.42).Add(v(.12, 0, 0).RotateY(yaw))
			mid.Y = soilHeight + .006
			a, b := mid.Add(v(.032, 0, 0)), mid.Sub(v(.032, 0, 0))
			m.AddTriEx(a, b, root, crack, 1, 0, true)
			m.AddTriEx(b, a, v(0, soilHeight+.006, 0), crack, 1, 0, true)
			m.AddTriEx(a, mid.Add(v(0, 0, .054)), mid.Add(v(.22, 0, .13)), crack, 1, 0, true)
			rootShadow(m, root, .20)
			h := .27 + .053*float32((i*2)%3)
			stalk(m, root.X, root.Z, soilHeight, soilHeight+h, .029, rgb(0x92713E))
			for j := range 4 {
				y := .10 + .043*float32(j)
				leaf(m, root.Add(v(0, y, 0)), float32(j)*1.57+.41*float32(i), .285, h-y, .029-y, .103, rgb(0xE0A834).Mul(.71+.11*float32(j)))
			}
		}
		amber := rgb(0xFFA32A)
		AddBoxEx(m, -.065, 1, -.065, .065, 1.34, .065, amber, amber, 1, .75)
		AddOctahedron(m, 0, .858, 0, .093, .093, .093, amber)
	case "weedy":
		for i := range 9 {
			root := v(.38*float32(i%3-1), soilHeight, .38*float32(i/3-1))
			rootShadow(m, root, .234)
			for j := range 4 {
				yaw := float32(i)*.837 + float32(j)*1.57
				h := .36 + .123*float32((i+j)%4)
				leaf(m, root, yaw, .34, h*.47, h, .075, rgb(0x687634).Mul(.79+.14*float32(j)))
			}
			if i%2 == 0 {
				// Thorny purple brambles rise above the coarse grass.
				tip := root.Add(v(.099, .774+.065*float32(i%3), -.053))
				at := root
				for j := range 5 {
					end := root.Lerp(tip, .2*float32(j+1))
					end.X += .089 * float32(1-2*(j%2))
					w := v(.023, 0, -.023)
					m.AddQuadEx(at.Sub(w), at.Add(w), end.Add(w), end.Sub(w), rgb(0x794554), 1, .12, true)
					spur := end.Add(v(.138*float32(1-2*(j%2)), .095, 0))
					m.AddTriEx(at.Lerp(end, .48), end, spur, rgb(0xE58395), 1, .27, true)
					at = end
				}
			}
		}
	case "broken":
		// Burnt stalks split at the tips to reveal the glowing core.
		for i, p := range [][2]float32{{-.32, -.35}, {.32, .36}, {.36, -.32}, {-.33, .34}} {
			h := .435 + .109*float32(i%3)
			x, z := p[0], p[1]
			rootShadow(m, v(x, soilHeight, z), .278)
			AddCylinder(m, x, soilHeight, z, .09, .066, h, 5, rgb(0xEF592F), rgb(0x482B29))
			bud := v(x, soilHeight+h, z)
			for j := range 4 {
				yaw := .3*float32(i) + float32(j)*1.57
				leaf(m, bud.Sub(v(0, .123, 0)), yaw, .256, .07, -.256, .081, rgb(0x953F34))
				point := bud.Add(v(.117, .147+.096*float32(j%2), 0).RotateY(yaw))
				side := v(0, 0, .069).RotateY(yaw)
				m.AddTriEx(bud.Sub(side), bud.Add(side), point, rgb(0xFC4123), 1, .77, true)
			}
			AddBoxEx(m, x-.038, bud.Y, z-.038, x+.038, bud.Y+.126, z+.038, rgb(0xFFDEA2), rgb(0xFF9A30), 1, .88)
		}
	case "harvested":
		addSheaves(m)
	}
	return m
}

// Gather the cut stems at a narrow binding, with uneven seed heads
// above the tie and loose straw spreading out against the soil.
func addSheaves(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	for j, p := range [][2]float32{{-.32, -.31}, {.34, -.31}, {-.34, .34}, {.34, .35}} {
		x, z := p[0], p[1]
		rootShadow(m, v(x, soilHeight, z), .293)
		offset := .29 * float32(j)
		h := .92 + .069*float32((j+2)%3)
		// A knotted scarlet binding and two loose ribbon tails.
		knot := v(x+.09, .65, z+.09)
		for _, side := range []float32{-1, 1} {
			tail := knot.Add(v(.089+.098*side, -.184+.035*side, .089-.098*side))
			w := v(.03, 0, -.03)
			m.AddQuadEx(knot.Sub(w), knot.Add(w), tail.Add(w), tail.Sub(w), rgb(0xF1401F), 1, .28, true)
		}
		AddOctahedron(m, knot.X, knot.Y, knot.Z, .061, .056, .061, rgb(0xFF5F2D))
		axis := func(i int) math3d.Vec3 {
			return v(1, 0, 0).RotateY(offset + float32(i)*math.Pi/4)
		}
		for i := range 8 {
			a, b := axis(i), axis(i+1)
			at := func(d math3d.Vec3, y, r float32) math3d.Vec3 { return v(x, y, z).Add(d.Mul(r)) }
			tone := .82 + .086*float32((i*3)%4)
			gold := rgb(0xF6B942).Mul(tone)
			m.AddQuad(at(a, soilHeight, .247), at(b, soilHeight, .247), at(b, .609, .124), at(a, .609, .124), gold)
			m.AddQuad(at(a, .609, .124), at(b, .609, .124), at(b, .689, .124), at(a, .689, .124), rgb(0xCC512C))
			m.AddQuad(at(a, .689, .124), at(b, .689, .124), at(b, h-.085, .195), at(a, h-.085, .195), gold.Mul(1.14))
			tip := at(a.Lerp(b, .5), h+.049*float32((i+j)%4), .232)
			m.AddTriEx(at(a, h-.085, .195), at(b, h-.085, .195), tip, rgb(0xFFCF64).Mul(tone), 1, .29, true)
			m.AddTri(v(x, h-.012, z), at(a, h-.085, .195), at(b, h-.085, .195), rgb(0xFFD260).Mul(tone))
			if i%2 == 0 {
				m.AddTriEx(at(a, h-.054, .103), at(b, h-.054, .103), at(a, h+.159, .113), rgb(0xFFE297), 1, .36, true)
			}
		}
	}
}

// Slender stems use two adjoining faces, the camera-facing sides of a square cane.
func stalk(m *Mesh, x, z, y, top, r float32, color math3d.ColorRGB) {
	v := math3d.V3
	m.AddQuad(v(x-r, y, z+r), v(x+r, y, z+r), v(x+r, top, z+r), v(x-r, top, z+r), color)
	m.AddQuad(v(x+r, y, z-r), v(x+r, top, z-r), v(x+r, top, z+r), v(x+r, y, z+r), color)
}

// leaf folds a curved blade along its midrib. The underside remains visible
// when a leaf leans toward the viewer or the plant turns in the breeze.
func leaf(m *Mesh, root math3d.Vec3, yaw, reach, bend, height, width float32, col math3d.ColorRGB) {
	d := math3d.V3(1, 0, 0).RotateY(yaw)
	side := math3d.V3(-d.Z, 0, d.X).Mul(width)
	mid := root.Add(d.Mul(reach * .52))
	mid.Y += bend
	vein := mid
	vein.Y += width * .45
	tip := root.Add(d.Mul(reach))
	tip.Y += height
	a, b := mid.Add(side), mid.Sub(side)
	m.AddTriEx(root, a, vein, col, 1, 0, true)
	m.AddTriEx(root, vein, b, col, 1, 0, true)
	m.AddTriEx(vein, a, tip, col, 1, 0, true)
	m.AddTriEx(vein, tip, b, col, 1, 0, true)
}

// Young leaves arch away from the stem, then taper to a drooping tip.
// The paired facets on either side of the midrib catch alternating light.
func blade(m *Mesh, root math3d.Vec3, yaw, reach, rise, height, width float32, col math3d.ColorRGB) {
	v := math3d.V3
	d := v(reach, 0, 0).RotateY(yaw)
	w := v(0, 0, width).RotateY(yaw)
	stem := root.Add(d.Mul(.24)).Add(v(0, rise*.69, 0))
	crest := root.Add(d.Mul(.66)).Add(v(0, rise, 0))
	tip := root.Add(d).Add(v(0, height, 0))
	for _, side := range []float32{-1, 1} {
		a := stem.Add(w.Mul(side * .86)).Sub(v(0, .022, 0))
		b := crest.Add(w.Mul(side)).Sub(v(0, .023, 0))
		tone := col.Mul(.98 + .09*side)
		m.AddTriEx(root, stem, a, tone.Mul(.78), 1, .17, true)
		m.AddQuadEx(stem, crest, b, a, tone, 1, .24, true)
		m.AddTriEx(crest, tip, b, tone.Mul(1.12), 1, .32, true)
	}
}

func rootShadow(m *Mesh, root math3d.Vec3, radius float32) {
	v := math3d.V3
	x, z := root.X, root.Z
	y := root.Y + .004
	color := math3d.HexRGB(0x302015)
	r := radius * .52
	a, b := v(x-radius, y, z), v(x+radius, y, z)
	m.AddQuadEx(a, v(x-r, y, z+r), v(x+r, y, z+r), b, color, .32, 0, false)
	m.AddQuadEx(b, v(x+r, y, z-r), v(x-r, y, z-r), a, color, .32, 0, false)
}

// BuildBeanTrellis builds the shared rigid frame. Only the vines move in wind.
func BuildBeanTrellis() *Mesh {
	m := New("bean_trellis")
	v, rgb := math3d.V3, math3d.HexRGB
	cane, shadow := rgb(0xE1AC61), rgb(0xAF6F37)
	AddBox(m, -.71, 1.29, -.038, .71, 1.37, .038, cane, shadow)
	for _, x := range []float32{-.52, 0, .52} {
		AddBox(m, x-.048, 1.26, -.062, x+.048, 1.385, .062, rgb(0xF4CA81), rgb(0x98592E))
		for _, s := range []float32{-1, 1} {
			end, z := .54*s, -.05*s
			rootShadow(m, v(x, soilHeight, end), .15)
			m.AddQuad(v(x-.037, soilHeight, end+.032), v(x+.037, soilHeight, end+.032), v(x+.037, 1.39, z+.032), v(x-.037, 1.39, z+.032), cane)
			m.AddQuad(v(x+.037, soilHeight, end-.032), v(x+.037, 1.39, z-.032), v(x+.037, 1.39, z+.032), v(x+.037, soilHeight, end+.032), shadow)
		}
	}
	for _, z := range []float32{-.23, .23} {
		AddBox(m, -.63, .87, z-.023, .63, .92, z+.023, cane, shadow)
	}
	return m
}

func addBeanVines(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	for _, x := range []float32{-.52, 0, .52} {
		for _, s := range []float32{-1, 1} {
			end := .54 * s
			// The climbing stem wraps each pole. Leaves alternate on
			// the exposed nodes instead of forming identical rows.
			prev := v(x, soilHeight, end)
			for j := range 9 {
				h := soilHeight + .123*float32(j+1)
				angle := float32(j)*1.19 + x*2.3 + s
				node := v(x, h, s*(.54-(h-soilHeight)*.56)).Add(v(.084, 0, 0).RotateY(angle))
				w := v(.014, 0, -.014)
				if s > 0 || j >= 4 {
					m.AddQuadEx(prev.Sub(w), prev.Add(w), node.Add(w), node.Sub(w), rgb(0x659029), 1, .085, true)
				}
				prev = node
				if j%2 != 0 || s < 0 && j < 4 {
					continue
				}
				yaw := -1.57*s + .865*float32(j%4-1) + x*.26
				if s < 0 {
					d := v(.172, .114, 0).RotateY(yaw)
					w := v(0, 0, .123).RotateY(yaw)
					mid := node.Add(d)
					m.AddTriEx(node, mid.Add(w), mid.Sub(w), rgb(0x719B37), 1, 0, true)
					m.AddTriEx(mid.Add(w), node.Add(v(.258, .067, 0).RotateY(yaw)), mid.Sub(w), rgb(0x82B341), 1, 0, true)
				} else {
					leaf(m, node, yaw, .251, .16, .028, .136, rgb(0x469947).Mix(rgb(0xA6DA56), float32(j)*.12))
				}
			}
		}
	}
	// Hang pairs of curved pods off the front vines with a brighter
	// seam down their length. The tips bend back towards one another.
	for _, x := range []float32{-.256, .29} {
		branch := v(x, 1.12, .38)
		for _, dir := range []float32{-1, 1} {
			join := branch.Add(v(dir*.258, .066, -.273))
			w := v(.021, 0, 0)
			m.AddQuadEx(join.Sub(w), join.Add(w), branch.Add(w), branch.Sub(w), rgb(0x669630), 1, .06, true)
			leaf(m, branch, -1.57+dir*.88, .202, .128, .123, .112, rgb(0x5E993D))
		}
		if !bloom {
			continue
		}
		for j, bud := range []math3d.Vec3{branch.Add(v(.06, .06, .038)), branch.Add(v(-.081, -.023, .133))} {
			w := v(.016, 0, -.016)
			m.AddQuadEx(branch.Sub(w), branch.Add(w), bud.Add(w), bud.Sub(w), rgb(0x659029), 1, .08, true)
			blossom(m, bud, .211-.051*float32(j), x+.56*float32(j), rgb(0xBD76E5))
		}
		for _, s := range []float32{-1, 1} {
			base := branch
			joint := v(x+.088*s, .93, .536)
			tip := v(x+.053*s, .673+.076*s, .638)
			w := v(.047, 0, -.037)
			seam := joint.Add(v(.046, .016, .033))
			m.AddTriEx(base, joint.Sub(w), seam, rgb(0xD6DF45), 1, .13, true)
			m.AddTriEx(base, seam, joint.Add(w), rgb(0xABCA41), 1, .14, true)
			m.AddTriEx(joint.Sub(w), tip, seam, rgb(0xDDE64E), 1, .15, true)
			m.AddTriEx(seam, tip, joint.Add(w), rgb(0xADCB45), 1, .14, true)
		}
	}
}

func addRice(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	for i := range 9 {
		root := v(.367*float32(i%3-1), soilHeight, .404*float32(i/3-1))
		rootShadow(m, root, .23)
		for j := range 4 {
			yaw := .58*float32(i) + 1.571*float32(j)
			h := .434 + .106*float32((3*i+j)%4)
			d := v(.343, 0, 0).RotateY(yaw)
			a := root.Add(d.Mul(.196)).Add(v(0, h*.61, 0))
			b := root.Add(d.Mul(.63)).Add(v(0, h, 0))
			tip := root.Add(d).Add(v(0, h-.12-.054*float32(j%2), 0))
			s := v(-d.Z, 0, d.X).Mul(.205)
			c := rgb(0x579038).Mix(rgb(0xB8D92A), float32(j)*.29)
			if bloom {
				c = c.Mix(rgb(0xEFB524), .49)
			}
			m.AddTriEx(root, a.Add(s), a.Sub(s), c.Mul(.73), 1, .17, true)
			m.AddQuadEx(a.Sub(s), a.Add(s), b.Add(s), b.Sub(s), c, 1, .28, true)
			m.AddTriEx(b.Sub(s), b.Add(s), tip, c.Mul(1.13), 1, .34, true)
		}
		if !bloom {
			continue
		}
		// A bowed stalk carrying alternating pairs of ripe grains.
		s := float32(1 - 2*(i%2))
		d := v(.331*s, 0, -.215*s)
		head := root.Add(v(.015, .874+.102*float32((i+i/3)%3), .015))
		w := v(.018, 0, -.018)
		m.AddQuadEx(root.Sub(w), root.Add(w), head.Add(w), head.Sub(w), rgb(0xD2B42B), 1, .13, true)
		a := head
		for j := range 5 {
			t := float32(j+1) / 5
			b := head.Add(d.Mul(t))
			b.Y += t * (.378 - .618*t)
			mid := a.Lerp(b, .5)
			// Tilt the kernels down as the weight of the panicle increases.
			tip := mid.Add(v(.049*s, -.147-.067*t, .027*s))
			keel := mid.Lerp(tip, .5).Add(v(.013, 0, .013))
			w := v(.044, 0, -.034)
			m.AddTriEx(a, mid.Add(v(.018, .055, -.028)), b, rgb(0xF1A928), 1, .64, true)
			m.AddTriEx(a, b, mid.Lerp(tip, .3), rgb(0xFFE793), 1, .78, true)
			m.AddTriEx(mid, keel.Sub(w), tip, rgb(0xF69C19), 1, .69, true)
			m.AddTriEx(mid, tip, keel.Add(w), rgb(0xFFDD5B), 1, .76, true)
			a = b
		}
	}
}

func addLotus(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	addBedSurface(m, .365, rgb(0x247575))
	for _, p := range [][2]float32{{-.61, .015}, {-.16, -.55}, {.57, .058}, {.026, .55}} {
		center := v(p[0], .371, p[1])
		a, b := v(.084, 0, -.084), v(.021, 0, .021)
		m.AddQuadEx(center.Sub(a), center.Add(b), center.Add(a), center.Sub(b), rgb(0xB8F7E1), .57, .26, false)
	}
	for i, p := range [][2]float32{{-.39, -.29}, {-.36, .33}, {.34, -.32}, {.37, .38}, {.015, .05}} {
		root := v(p[0], .448+.081*float32(i%3), p[1])
		rootShadow(m, v(p[0], .365, p[1]), .309)
		stalk(m, p[0], p[1], .36, root.Y, .019, rgb(0x698627))
		// Leave the characteristic notch between the first and last facets.
		ang := .4*float32(i) - 1.65
		edge := func(k int) math3d.Vec3 {
			return root.Add(v(.318, .046+.027*float32(k%2), 0).RotateY(ang + .585*float32(k)))
		}
		for j := range 10 {
			col := rgb(0x229467).Mix(rgb(0x9DD250), .163*float32((j+i)%4)+.075*float32(i))
			a, b := edge(j), edge(j+1)
			m.AddTri(root, a, b, col)
			if j%2 == 0 {
				m.AddTri(root, a.Lerp(b, .08), a.Lerp(b, .155), rgb(0xA6CD54))
			}
		}
	}
	if !bloom {
		return
	}
	for i, p := range [][2]float32{{.015, .02}, {.335, -.472}} {
		h := 1.03 - .225*float32(i)
		stalk(m, p[0], p[1], .36, h, .02, rgb(0x91AD36))
		root := v(p[0], h, p[1])
		if i == 1 {
			top := root.Add(v(0, .322, 0))
			for j := range 6 {
				angle := float32(j) * math.Pi / 3
				a := root.Add(v(.115, .132, 0).RotateY(angle))
				b := root.Add(v(.115, .132, 0).RotateY(angle + math.Pi/3))
				m.AddTriEx(root, b, a, rgb(0xEA577A), 1, .42, false)
				m.AddTriEx(top, a, b, rgb(0xFFA7C3), 1, .5, false)
				leaf(m, root, angle, .132, .057, .135, .055, rgb(0x8CB450))
			}
			continue
		}
		// Overlapping tiers of cupped petals shading from blush to carmine.
		for j := range 8 {
			yaw := float32(j) * .7854
			for k := range 2 {
				angle := yaw + .393*float32(k)
				tip := root.Add(v(.386-.177*float32(k), .176+.078*float32(k), 0).RotateY(angle))
				fold := root.Lerp(tip, .62)
				fold.Y -= .04
				rib := fold.Add(v(0, .056, 0))
				w := v(0, 0, .126-.052*float32(k)).RotateY(angle)
				a, b := fold.Sub(w), fold.Add(w)
				m.AddTriEx(root, b, rib, rgb(0xFFE6D5), 1, .59, true)
				m.AddTriEx(root, rib, a, rgb(0xFFC4CF), 1, .55, true)
				m.AddTriEx(rib, b, tip, rgb(0xFF91B7), 1, .55, true)
				m.AddTriEx(rib, tip, a, rgb(0xF76198), 1, .48, true)
			}
		}
		// Radiant seed head and a ring of gold stamens.
		center := root.Add(v(0, .236, 0))
		for k := range 8 {
			angle := float32(k) * .7854
			a, b := v(.115, 0, 0).RotateY(angle), v(.115, 0, 0).RotateY(angle+.7854)
			m.AddTriEx(center, center.Add(a), center.Add(b), rgb(0xFFE986), 1, .9, false)
			m.AddQuadEx(center.Add(a), center.Add(b), root.Add(b.Mul(.68)), root.Add(a.Mul(.68)), rgb(0xFFAD21), 1, .62, false)
			base := center.Add(a.Mul(.78))
			w := v(.017, 0, -.014)
			m.AddTriEx(base.Sub(w), base.Add(w), base.Add(v(0, .046, 0)), rgb(0xD7822D), 1, .5, true)
		}
	}
}

// BuildTeaTerraces builds the stepped western bank in world coordinates.
// The five contours are shared by the four fields. Treads, banks and crop
// rows follow the same bends so that no soil shows through the flooded bed.
func BuildTeaTerraces() *Mesh {
	m := New("tea_terraces")
	type section struct {
		z float32
		x [5]float32
	}
	land := [...]section{
		{4.32, [5]float32{-5.21, -4.74, -4.1, -3.36, -2.91}},
		{4.88, [5]float32{-6.44, -5.39, -4.18, -2.56, -1.61}},
		{5.72, [5]float32{-7.05, -5.72, -4.21, -2.41, -.88}},
		{6.74, [5]float32{-7.21, -5.84, -4.17, -2.38, -.59}},
		{7.58, [5]float32{-7.14, -5.72, -4.05, -2.26, -.41}},
		{8.45, [5]float32{-7.41, -5.53, -3.94, -2.11, -.65}},
		{9.41, [5]float32{-7.78, -5.65, -3.99, -2.19, -.81}},
		{10.24, [5]float32{-7.94, -5.94, -4.24, -2.39, -.71}},
		{11.11, [5]float32{-7.71, -6.08, -4.39, -2.53, -.47}},
		{12.08, [5]float32{-7.33, -5.91, -4.23, -2.45, -.52}},
		{13.04, [5]float32{-6.81, -5.48, -3.89, -2.21, -.79}},
		{13.91, [5]float32{-6.45, -5.1, -3.55, -1.94, -.7}},
		{14.82, [5]float32{-5.38, -4.51, -3.23, -1.89, -1.28}},
		{15.37, [5]float32{-4.07, -3.53, -3.11, -2.73, -2.24}},
	}
	const water = -.16
	levels := [...]float32{1.19, .84, .48, .14, water}
	rgb, v := math3d.HexRGB, math3d.V3
	for j, a := range land[:len(land)-1] {
		b := land[j+1]
		for bed, y := range levels[:4] {
			field := terraceStrip{
				v(a.x[bed], y, a.z), v(b.x[bed], y, b.z),
				v(a.x[bed+1], y, a.z), v(b.x[bed+1], y, b.z),
			}
			if j == 6 {
				field.sluice(m, levels[bed+1])
				continue
			}
			tone := .92 + float32((j*3+bed*7)%5)*.022
			turf := rgb(0xAFC756).Mul(tone)
			switch {
			case bed == 3 && j >= 3 && j < 10:
				field.paddy(m, j)
			case bed == 2 && j >= 3 && j < 9:
				field.rows(m, j, true, j == 5 || j == 8)
			case bed == 1 && j >= 1 && j < 8, bed == 0 && j >= 2 && j < 11:
				field.rows(m, j, false, j == 5 || bed == 0 && j == 10 || bed == 1 && j == 7)
			default:
				ground := turf
				if bed == 2 && j > 0 && j < 12 {
					ground = rgb(0xDEBA75).Mul(tone)
				}
				// Short spans keep the painted ground behind the building's posts.
				field.ribbon(m, 0, 0, .44, 0, ground)
				field.ribbon(m, .44, 0, .87, 0, ground)
			}
			// Capped turf, a narrow stripe of exposed earth and coursed stones.
			field.ribbon(m, .87, 0, .9, .053, turf.Mul(.9))
			field.ribbon(m, .9, .053, 1, .053, turf.Mul(1.08))
			field.ribbon(m, 1, .053, 1, -.075, rgb(0x78983D).Mul(tone))
			field.ribbon(m, 1, -.075, 1, levels[bed+1]-y, rgb(0x967758).Mul(tone))
			// Close the banks down to the water line, including the sloping
			// sections around both ends that face the isometric camera.
			if bed == 0 {
				field.ribbon(m, 0, water-y, 0, 0, rgb(0x8B805E))
			}
			if j == 0 || j == len(land)-2 {
				l, r := field.left0, field.right0
				if j != 0 {
					l, r = field.right1, field.left1
				}
				m.AddQuad(l, r, v(r.X, water, r.Z), v(l.X, water, l.Z), rgb(0x907457))
			}
		}
	}
	teaHouse(m, v(-3.39, levels[2], 5.97))
	floweringPlum(m, v(-5.2, levels[1], 11.16), 1.06)
	floweringPlum(m, v(-1.6, levels[3], 5.99), .79)
	floweringPlum(m, v(-2.72, levels[2], 13.62), .82)
	teaBasket(m, v(-5.07, levels[1], 12.42))
	// Three risers lead from the footbridge landing to the drying yard.
	for i, top := range [...]float32{.204, .317, .428, .535} {
		x := -.955 - float32(i)*.30
		z := 13.5 - float32(i)*.065
		AddBox(m, x-.3, levels[3], z-.31, x, top, z+.31, rgb(0xE2CF9C), rgb(0xA99577))
	}
	addStrawStack(m, v(-3.68, levels[2], 12.37), .42)
	addStrawStack(m, v(-3.03, levels[2], 12.02), .32)
	return m
}

// A strip interpolates between two cross sections of one field. Successive
// ribbons share their edges, including the sides of raised rows of tea.
type terraceStrip struct {
	left0, left1, right0, right1 math3d.Vec3
}

func (s terraceStrip) ribbon(m *Mesh, from, y0, to, y1 float32, c math3d.ColorRGB) {
	a, b := s.left0.Lerp(s.right0, from), s.left1.Lerp(s.right1, from)
	d, e := s.left0.Lerp(s.right0, to), s.left1.Lerp(s.right1, to)
	a.Y += y0
	b.Y += y0
	d.Y += y1
	e.Y += y1
	m.AddQuad(a, b, e, d, c)
}

// A stone race splits the tea rows. Short sections of water step down
// between the beds and discharge at the same elevation as the outer canal.
func (s terraceStrip) sluice(m *Mesh, lower float32) {
	rgb, v := math3d.HexRGB, math3d.V3
	stone, water := rgb(0xB6AA85), rgb(0x62C5B9)
	for i := range 3 {
		x := float32(i) / 3
		end := float32(i+1) / 3
		bank := terraceStrip{
			s.left0.Lerp(s.right0, x), s.left0.Lerp(s.right0, end),
			s.left1.Lerp(s.right1, x), s.left1.Lerp(s.right1, end),
		}
		// The transverse section goes from -Z to +Z along a channel
		// running west to east. Reverse its endpoints for upward faces.
		bank.left0, bank.left1 = bank.left1, bank.left0
		bank.right0, bank.right1 = bank.right1, bank.right0
		shade := stone.Mul(.96 + .04*float32(i%2))
		bank.ribbon(m, 0, .05, .27, .05, shade)
		bank.ribbon(m, .27, .05, .27, 0, shade.Mul(.67))
		bank.ribbon(m, .27, 0, .73, 0, water.Mul(.9+.06*float32(i)))
		bank.ribbon(m, .73, 0, .73, .05, shade.Mul(.67))
		bank.ribbon(m, .73, .05, 1, .05, shade)
	}
	a, b := s.right0, s.right1
	l, r := a.Lerp(b, .27), a.Lerp(b, .73)
	wall := func(p, q math3d.Vec3, c math3d.ColorRGB) {
		m.AddQuad(p, q, v(q.X, lower, q.Z), v(p.X, lower, p.Z), c)
	}
	lip := v(0, .05, 0)
	wall(a.Add(lip), l.Add(lip), stone.Mul(.81))
	wall(l, r, water)
	wall(r.Add(lip), b.Add(lip), stone.Mul(.81))
	for i := range 3 {
		p := l.Lerp(r, .15+float32(i)*.34)
		wall(p.Add(v(.016, 0, 0)), p.Add(v(.016, 0, .034)), rgb(0xBEEFEA))
		AddOctahedron(m, p.X+.077, lower+.047, p.Z, .068, .045, .058, rgb(0xD0F6EB))
	}
}

func (s terraceStrip) rows(m *Mesh, j int, gold, end bool) {
	rgb := math3d.HexRGB
	n, height := 2, float32(.26)
	soil, crown, leaves := rgb(0x658340), rgb(0x97D05A), rgb(0x509546)
	if gold {
		n, height = 3, .19
		soil, crown, leaves = rgb(0xB48D3D), rgb(0xFFDE56), rgb(0xEFA832)
	}
	step := float32(.87) / float32(n)
	for k := range n {
		start := float32(k) * step
		tone := .9 + float32((j+2*k)%4)*.045
		s.ribbon(m, start, 0, start+.14*step, 0, soil)
		s.ribbon(m, start+.14*step, 0, start+.34*step, height, leaves.Mul(.72))
		s.ribbon(m, start+.34*step, height, start+.74*step, height, crown.Mul(tone))
		s.ribbon(m, start+.74*step, height, start+step, 0, leaves.Mul(tone))
		if end {
			up := math3d.V3(0, height, 0)
			at := func(f float32) math3d.Vec3 { return s.left1.Lerp(s.right1, start+f*step) }
			m.AddQuad(at(.14), at(1), at(.74).Add(up), at(.34).Add(up), leaves)
		}
		if !gold {
			// Stagger fresh shoots along each hedge, with their broad leaves
			// fanning away from the tips into the picking lane.
			for i := range 2 {
				a := start + (.45+.2*float32((j+i+k)%2))*step
				t := .25 + .4*float32(i) + .05*float32((j+2*k+i)%3)
				p := s.left0.Lerp(s.right0, a).Lerp(s.left1.Lerp(s.right1, a), t)
				p.Y += height
				teaShoot(m, p, .72+.16*float32((j+i+k*2)%4))
			}
		} else {
			for i := range 3 {
				pos := s.left0.Lerp(s.right0, start+.54*step).Lerp(s.left1.Lerp(s.right1, start+.54*step), float32(i)*.3+.18)
				pos.Y += height
				dir := float32((j+k+i)%3-1) * .065
				m.AddTriEx(pos.Add(math3d.V3(-.072, 0, 0)), pos.Add(math3d.V3(.072, 0, 0)), pos.Add(math3d.V3(dir, .13, .013)), rgb(0xFFF19A), 1, 0, true)
			}
		}
	}
}

func teaShoot(m *Mesh, p math3d.Vec3, scale float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	for _, side := range [...]float32{-1, 1} {
		tip := p.Add(v(.14*side, .14+.035*side, -.056*side).Mul(scale))
		mid := p.Lerp(tip, .53)
		edge := v(.008*side, .058, .044*side).Mul(scale)
		shade := rgb(0xD6E969)
		if side < 0 {
			shade = rgb(0x91CB54)
		}
		a, b := mid.Sub(edge), mid.Add(edge)
		if a.Sub(p).Cross(tip.Sub(p)).Y < 0 {
			a, b = b, a
		}
		m.AddQuadEx(p, a, tip, b, shade, 1, .17, true)
	}
}

func teaBasket(m *Mesh, p math3d.Vec3) {
	v, rgb := math3d.V3, math3d.HexRGB
	wood, straw := rgb(0x99602E), rgb(0xEBAC50)
	AddCylinder(m, p.X, p.Y+.012, p.Z, .32, .32, .003, 8, rgb(0x839339), rgb(0x839339))
	AddCylinder(m, p.X, p.Y, p.Z, .207, .304, .48, 8, wood, straw)
	for _, y := range [...]float32{.09, .415} {
		r := .229 + y*.195
		AddCylinder(m, p.X, p.Y+y, p.Z, r, r+.005, .044, 8, wood, wood)
	}
	for _, offset := range [...]math3d.Vec3{v(-.1, .49, .04), v(.096, .48, -.083), v(.097, .485, .089)} {
		at := p.Add(offset)
		AddOctahedron(m, at.X, at.Y, at.Z, .156, .11, .153, rgb(0x7DB339))
		teaShoot(m, at.Add(v(0, .057, 0)), .82)
	}
}

// Float a few bright dashes between the lines of newly planted seedlings.
func (s terraceStrip) paddy(m *Mesh, j int) {
	rgb, v := math3d.HexRGB, math3d.V3
	s.ribbon(m, 0, 0, .07, 0, rgb(0x478E74))
	for k := range 3 {
		x := .07 + .24*float32(k)
		tone := .94 + .029*float32((j+k)%4)
		s.ribbon(m, x, 0, x+.24, 0, rgb(0x65C5AD).Mul(tone))
		for i := range 2 {
			p := s.left0.Lerp(s.right0, x+.12).Lerp(s.left1.Lerp(s.right1, x+.12), .25+float32(i)*.5)
			for _, side := range []float32{-1, 1} {
				m.AddTriEx(p, p.Add(v(.047, 0, .013)), p.Add(v(.11*side, .16+.036*side, -.033*side)), rgb(0xB2D946), 1, 0, true)
			}
			if (i+j+k)%3 == 1 {
				d := p.Add(v(.057, .012, .095))
				m.AddQuad(d, d.Add(v(-.075, 0, .075)), d.Add(v(-.045, 0, .105)), d.Add(v(.03, 0, .03)), rgb(0xB9EFE0))
			}
		}
	}
	s.ribbon(m, .79, 0, .87, 0, rgb(0x8CCCA5))
}

func floweringPlum(m *Mesh, root math3d.Vec3, scale float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	point := func(x, y, z float32) math3d.Vec3 { return root.Add(v(x, y, z).Mul(scale)) }
	m.AddQuadEx(point(-.55, .012, -.21), point(-.16, .012, .45), point(.35, .012, .13), point(.12, .012, -.49), rgb(0x3B4738), .46, 0, false)
	knee, fork := point(-.12, .62, .02), point(.12, 1.1, -.06)
	addBranch(m, root, knee, .12*scale, .09*scale)
	addBranch(m, knee, fork, .097*scale, .065*scale)
	for i, b := range [...]struct {
		x, y, z, r float32
		shade      uint32
	}{
		{-.48, 1.34, .14, .53, 0xF28D9E},
		{.1, 1.46, -.51, .49, 0xF99EAA},
		{.52, 1.42, .02, .51, 0xF79797},
		{.08, 1.33, .46, .42, 0xFCACB2},
		{-.03, 1.88, 0, .63, 0xFFBBC0},
	} {
		c := point(b.x, b.y, b.z)
		start := fork
		if i == 0 {
			start = knee
		}
		addBranch(m, start, c, .049*scale, .033*scale)
		// Small asymmetrical crowns with a broken, sunlit upper rim.
		r := b.r * scale
		n := 7
		ring := func(j int) math3d.Vec3 {
			t := float32(j%n)*2*math.Pi/float32(n) + float32(i)*.52
			return v(r*(.85+.14*float32(j%n%2)), 0, 0).RotateY(t)
		}
		for j := range n {
			a, b0 := ring(j), ring(j+1)
			hi := v(0, .41*r, 0)
			u, w := c.Add(a.Mul(.65)).Add(hi), c.Add(b0.Mul(.65)).Add(hi)
			p, q := c.Add(a), c.Add(b0)
			col := rgb(b.shade).Mul(.94 + .04*float32((i+j)%4))
			m.AddTri(c.Add(v(.05*r, .7*r, -.15*r)), u, w, col)
			m.AddQuad(p, q, w, u, col.Mul(.97))
			m.AddTri(p, c.Add(v(0, -.61*r, 0)), q, col.Mul(.85))
		}
	}
	for _, o := range [...][2]float32{{.32, .2}, {.48, .04}, {.29, -.17}, {.38, .26}, {.03, .55}} {
		p := point(o[0], .027, o[1])
		m.AddTri(p, p.Add(v(0, 0, .073)), p.Add(v(.088, 0, .021)), rgb(0xFFA4B7))
	}
}

func addStrawStack(m *Mesh, p math3d.Vec3, r float32) {
	rgb := math3d.HexRGB
	straw := rgb(0xF3C158)
	AddCylinder(m, p.X, p.Y, p.Z, r, r*.78, r*1.32, 8, straw, straw.Mul(.93))
	AddCylinder(m, p.X, p.Y+r*.77, p.Z, r*.92, r*.91, .046, 8, rgb(0x876131), rgb(0x876131))
	AddCylinder(m, p.X, p.Y+r*1.32, p.Z, r*.94, r*.12, r*1.16, 8, straw, straw)
}

func teaHouse(m *Mesh, base math3d.Vec3) {
	v, rgb := math3d.V3, math3d.HexRGB
	wood, roof, wall := rgb(0x8E562E), rgb(0x39465A), rgb(0xFCE3AC)
	box := func(x, y, z, w, h, d float32, c math3d.ColorRGB) {
		p := base.Add(v(x, y, z))
		AddBox(m, p.X, p.Y, p.Z, p.X+w, p.Y+h, p.Z+d, c, c.Mul(.88))
	}
	box(-.71, 0, -.81, 1.43, .11, 1.71, rgb(0xC5A57D))
	point := func(x, y, z float32) math3d.Vec3 { return base.Add(v(x, y, z)) }
	// Keep the windows and framing in one facade plane so the painter
	// cannot sort a long wall over its own panes.
	side := func(z, w, y, h float32, c math3d.ColorRGB, glow float32) {
		m.AddQuadEx(point(.61, y, z), point(.61, y+h, z),
			point(.61, y+h, z+w), point(.61, y, z+w), c, 1, glow, false)
	}
	for i := range 2 {
		z := -.72 + float32(i)*.72
		side(z, .72, .11, .21, wall, 0)
		side(z, .72, .32, .05, wood, 0)
		for j := range 6 {
			at := z + .12*float32(j)
			side(at, .12, .81, .05, wood, 0)
			side(at, .12, .86, .10, wall, 0)
		}
		for j := range 3 {
			at := z + .24*float32(j)
			side(at, .06, .37, .44, wood, 0)
			side(at+.06, .18, .37, .44, rgb(0xFFBB58), .88)
		}
	}
	m.AddQuad(point(-.61, .11, .72), point(.61, .11, .72), point(.61, .96, .72), point(-.61, .96, .72), wall)
	for _, x := range []float32{-.61, .61} {
		box(x-.034, .1, .703, .068, .86, .05, wood)
	}
	box(-.42, .1, .73, .81, .78, .05, wood)
	box(-.36, .11, .767, .68, .71, .06, rgb(0x402F2D))
	box(-.03, .11, .82, .06, .71, .025, wood)
	// A continuous roof skin with just two end gables. Each slate course
	// shares edges with the eave and ridge, without internal timber caps.
	m.AddTri(point(-.836, 1.015, .94), point(.836, 1.015, .94), point(0, 1.51, .94), wall)
	m.AddTri(point(.836, 1.015, -.94), point(-.836, 1.015, -.94), point(0, 1.51, -.94), wall)
	m.AddQuad(point(-.836, .955, .94), point(.836, .955, .94), point(.836, 1.015, .94), point(-.836, 1.015, .94), roof.Mul(.81))
	m.AddTri(point(-.045, 1.484, .94), point(.045, 1.484, .94), point(0, 1.573, .94), roof)
	for i := range 8 {
		z := -.94 + float32(i)*.235
		slate := roof.Mul(.97 + .09*float32(i%2))
		panel := func(x0, y0, x1, y1 float32, c math3d.ColorRGB) {
			m.AddQuad(point(x0, y0, z), point(x0, y0, z+.235), point(x1, y1, z+.235), point(x1, y1, z), c)
		}
		panel(-.836, 1.015, -.045, 1.484, slate)
		panel(-.045, 1.484, 0, 1.573, roof)
		panel(0, 1.573, .045, 1.484, roof)
		panel(.045, 1.484, .47, 1.232, slate)
		panel(.47, 1.232, .836, 1.015, slate)
		panel(.836, 1.015, .836, .955, roof.Mul(.81))
	}
	p := base.Add(v(.56, .72, .93))
	box(.54, .93, .92, .04, .15, .03, wood)
	AddCylinder(m, p.X, p.Y, p.Z, .109, .114, .225, 6, wood, rgb(0xFF643D))
	box(.51, .61, .88, .10, .12, .10, rgb(0xF7BC52))
}

// CropWind holds one surface's scratch geometry, reused after each Submit.
// The shared crop templates and their bounds are never modified.
type CropWind struct {
	pose Mesh
}

// Bend sends a gust across adjacent beds. Height controls flexibility;
// position across the bed delays the motion of the trailing leaves. Adjacent
// faces deform identically at a shared vertex, even across material seams.
func (w *CropWind) Bend(crop *Mesh, t, x, z float32) *Mesh {
	phase := float64(1.76*t - .64*x + .47*z)
	s, c := math.Sincos(phase)
	gust := float32(.059*s + .017*math.Sin(2.39*phase+.7))
	curl := float32(.018 * c)
	const maxWind = .11 // .059 + .017 + .018 * 2 * plot half-width
	margin := math3d.V3(maxWind, 0, maxWind*.46)
	m := &w.pose
	m.Name = crop.Name
	m.Bounds.Min = crop.Bounds.Min.Sub(margin)
	m.Bounds.Max = crop.Bounds.Max.Add(margin)
	m.Faces = append(m.Faces[:0], crop.Faces...)
	for i := range m.Faces {
		f := &m.Faces[i]
		for j := range f.Count {
			p := &f.V[j]
			flex := math3d.Clamp01(p.Y - .39) // roots, soil shadows and pond stay anchored
			d := flex * (gust - (p.X-p.Z)*curl)
			p.X += d
			p.Z -= d * .46
		}
		f.Normal = f.V[1].Sub(f.V[0]).Cross(f.V[2].Sub(f.V[0])).Normalize()
	}
	return m
}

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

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
	iron, inset, steel := rgb(0x505969), rgb(0x0D1625), rgb(0x909EAA)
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
			strip(x, .24, .315, .892, .384, .84, steel, 0)
			strip(x, .24, .384, .84, .384, .748, iron, 0)
			if side >= 2 {
				strip(x, .24, .384, .748, soilHeight, .74, inset, 0)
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
				strip(x, .17, .174, .915, .23, .915, rgb(0x8995A1), 0)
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
					strip(dx, .055, .158, .912, .244, .912, rgb(0x52EFE9), 1)
				}
			default:
				bay(x, .24)
				// Each fin projects from the dark recess at a shallow angle.
				for j := range 3 {
					y := .126 + .055*float32(j)
					strip(x, .202, y, .913, y+.022, .89, rgb(0x5F6876), 0)
				}
			}
		}
	}
	// Corner guards wrap around both sides and fold over the top rail.
	for _, x := range [...]float32{-.818, .818} {
		for _, z := range [...]float32{-.818, .818} {
			AddBox(m, x-.088, 0, z-.088, x+.088, .305, z+.088, iron, rgb(0x333C4D))
			AddBox(m, x-.097, .147, z-.097, x+.097, .187, z+.097, steel, rgb(0x717A89))
			AddBox(m, x-.097, .267, z-.097, x+.097, .379, z+.097, rgb(0xDA913C), rgb(0xBE7037))
			const outer, inner = .097, .065
			a, b, c, d := v(x-outer, .379, z-outer), v(x-outer, .379, z+outer), v(x+outer, .379, z+outer), v(x+outer, .379, z-outer)
			p, q, r, s := v(x-inner, .421, z-inner), v(x-inner, .421, z+inner), v(x+inner, .421, z+inner), v(x+inner, .421, z-inner)
			trim := rgb(0xFFC664)
			m.AddQuad(a, b, q, p, trim)
			m.AddQuad(b, c, r, q, trim)
			m.AddQuad(c, d, s, r, trim)
			m.AddQuad(d, a, p, s, trim)
			m.AddQuad(p, q, r, s, rgb(0xFFE19C))
		}
	}
	return m
}

// BuildPlotSoil keeps the soil tiles small enough for roots to sort independently.
func BuildPlotSoil(col math3d.ColorRGB) *Mesh {
	m := New("plot_soil")
	addBedSurface(m, soilHeight, col)
	// Break up the bare ground with a few shallow, angular soil clumps.
	for i, p := range [][2]float32{{-.5, .018}, {-.386, -.05}, {-.07, -.49}, {.48, .54}, {.562, .49}, {.003, .1}, {.561, -.145}} {
		r := .046 + .017*float32(i%3)
		AddPyramid(m, p[0], soilHeight, p[1], r, r*.76, .029, col.Mul(1.137))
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
			addBeanTrellis(m, bloom)
		case "python":
			addRice(m, bloom)
		case "js":
			addLotus(m, bloom)
		default:
			addGreens(m, bloom, species == "rust")
		}
	case "seeding":
		for i, p := range [][2]float32{{-.38, -.36}, {.32, -.38}, {-.30, .32}, {.34, .36}} {
			x, z := p[0], p[1]
			rootShadow(m, v(x, soilHeight, z), .246)
			AddPyramid(m, x, soilHeight, z, .161, .152, .061, rgb(0x946744))
			h := .212 + .027*float32(i%3)
			stalk(m, x, z, soilHeight+.04, soilHeight+h, .013, rgb(0x729624))
			root := v(x, soilHeight+h, z)
			angle := .34 + float32(i)*.49
			leaf(m, root, angle+1.57, .203, .139, .173, .08, rgb(0xB3D948))
			leaf(m, root, angle-1.57, .236, .126, .086, .079, rgb(0x77B837))
			leaf(m, root, angle, .065, .109, .202, .044, rgb(0xCEDF63))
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
			for j := range 4 {
				leaf(m, root, float32(i+j)*1.57, .35, .25, .42+.11*float32((i+j)%4), .075, rgb(0x758633))
			}
		}
	case "broken":
		for _, p := range [][2]float32{{-.32, -.35}, {.32, .36}, {.36, -.32}, {-.33, .34}} {
			x, z := p[0], p[1]
			AddCylinder(m, x, soilHeight, z, .09, .035, .33, 4, rgb(0x764331), rgb(0x3B3432))
			for _, s := range []float32{-1, 1} {
				AddOctahedron(m, x+.08*s, .69, z, .095, .14, .19, rgb(0xF84432))
			}
			AddOctahedron(m, x, .69, z+.16, .095, .085, .095, rgb(0x251F27))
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
		h := .962 + .037*float32(j%3)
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

func addGreens(m *Mesh, bloom, rust bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	leafCol, flower := rgb(0x67A660), rgb(0xFAF3C9)
	if rust {
		leafCol, flower = rgb(0x93BF3E), rgb(0xFF7841)
	}
	for i, p := range [][2]float32{{-.37, -.34}, {.34, -.33}, {-.33, .36}, {.35, .35}} {
		root := v(p[0], soilHeight, p[1])
		rootShadow(m, root, .24)
		for j := range 6 {
			h := .29 + .124*float32(j%3)
			leaf(m, root, .54*float32(i)+float32(j)*2.4, .36, h*.88, h, .16, leafCol)
		}
		if bloom {
			AddOctahedron(m, root.X, .90, root.Z, .14, .15, .14, flower)
		}
	}
}

// Three A-frames support a ridge pole, crossbars and hanging bean pods.
func addBeanTrellis(m *Mesh, bloom bool) {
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
					leaf(m, node, yaw, .251, .16, .028, .136, rgb(0x91C941).Mul(.85+.028*float32(j)))
				}
			}
		}
	}
	for _, z := range []float32{-.23, .23} {
		AddBox(m, -.63, .87, z-.023, .63, .92, z+.023, cane, shadow)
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
		if bloom {
			AddOctahedron(m, x, 1.17, .38, .106, .09, .106, rgb(0xFFF1CB))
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
		root := v(.42*float32(i%3-1), soilHeight, .42*float32(i/3-1))
		rootShadow(m, root, .23)
		for j := range 4 {
			yaw := .58*float32(i) + 1.571*float32(j)
			h := .415 + .103*float32((3*i+j)%4)
			d := v(.32, h, 0).RotateY(yaw)
			mid := root.Add(d.Mul(.44))
			mid.Y += .17
			s := v(-d.Z, 0, d.X).Mul(.276)
			c := rgb(0xAEC132).Mul(.78 + .09*float32(j))
			m.AddTriEx(root, mid.Add(s), mid.Sub(s), c, 1, 0, true)
			m.AddTriEx(mid.Sub(s), mid.Add(s), root.Add(d), c, 1, 0, true)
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
		root := v(p[0], .443+.067*float32(i%3), p[1])
		stalk(m, p[0], p[1], .36, root.Y, .019, rgb(0x698627))
		// Leave the characteristic notch between the first and last facets.
		ang := .4*float32(i) - 1.65
		edge := func(k int) math3d.Vec3 {
			return root.Add(v(.318, .046+.027*float32(k%2), 0).RotateY(ang + .585*float32(k)))
		}
		for j := range 10 {
			col := rgb(0x51AA51).Mul(.89 + .12*float32((j+i)%3))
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
			AddOctahedron(m, p[0], h+.14, p[1], .111, .181, .111, rgb(0xFF879F))
			AddOctahedron(m, p[0], h+.034, p[1], .103, .088, .103, rgb(0x80AD2E))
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

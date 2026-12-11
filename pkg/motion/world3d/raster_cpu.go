package world3d

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

type rgbaF struct{ R, G, B, A float64 }

func clamp01(v float64) float64 { return max(0, min(1, v)) }

func lerpColor(a, b rgbaF, t float64) rgbaF {
	return rgbaF{
		R: a.R + (b.R-a.R)*t,
		G: a.G + (b.G-a.G)*t,
		B: a.B + (b.B-a.B)*t,
		A: a.A + (b.A-a.A)*t,
	}
}

func parseColor(s string) (rgbaF, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return rgbaF{}, false
	}
	h := s[1:]
	switch len(h) {
	case 3:
		r, err1 := strconv.ParseUint(h[0:1], 16, 8)
		g, err2 := strconv.ParseUint(h[1:2], 16, 8)
		b, err3 := strconv.ParseUint(h[2:3], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return rgbaF{}, false
		}
		return rgbaF{float64(r*17) / 255, float64(g*17) / 255, float64(b*17) / 255, 1}, true
	case 6, 8:
		r, err1 := strconv.ParseUint(h[0:2], 16, 8)
		g, err2 := strconv.ParseUint(h[2:4], 16, 8)
		b, err3 := strconv.ParseUint(h[4:6], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return rgbaF{}, false
		}
		a := 1.0
		if len(h) == 8 {
			if av, err := strconv.ParseUint(h[6:8], 16, 8); err == nil {
				a = float64(av) / 255
			}
		}
		return rgbaF{float64(r) / 255, float64(g) / 255, float64(b) / 255, a}, true
	default:
		return rgbaF{}, false
	}
}

type vec3f struct{ x, y, z float64 }

func (a vec3f) add(b vec3f) vec3f    { return vec3f{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec3f) sub(b vec3f) vec3f    { return vec3f{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a vec3f) mul(s float64) vec3f  { return vec3f{a.x * s, a.y * s, a.z * s} }
func (a vec3f) dot(b vec3f) float64  { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec3f) cross(b vec3f) vec3f  { return vec3f{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x} }
func (a vec3f) len() float64         { return math.Sqrt(a.x*a.x + a.y*a.y + a.z*a.z) }
func (a vec3f) norm() vec3f {
	l := a.len()
	if l < 1e-9 {
		return vec3f{0, 1, 0}
	}
	return vec3f{a.x / l, a.y / l, a.z / l}
}

type tri3D struct {
	a, b, c    vec3f
	na, nb, nc vec3f
}

func renderCPU(spec *SceneSpec, outW, outH int) *ui.Bitmap {
	w, h := outW, outH
	if w <= 0 || h <= 0 {
		w, h = spec.Width, spec.Height
	}
	if w <= 0 || h <= 0 {
		w, h = 640, 360
	}
	// Cap internal software raster resolution to 960px long edge for fast preview.
	if maxE := max(w, h); maxE > 960 {
		s := 960.0 / float64(maxE)
		w = max(2, int(math.Round(float64(w)*s)))
		h = max(2, int(math.Round(float64(h)*s)))
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	zbuf := make([]float32, w*h)
	for i := range zbuf {
		zbuf[i] = math.MaxFloat32
	}

	// Fill background or sky gradient
	bg, hasBG := parseColor(spec.Background)
	if !hasBG {
		bg = rgbaF{0.04, 0.05, 0.07, 1}
	}
	skyTop, hasSky := parseColor(spec.SkyTop)
	skyBot, _ := parseColor(spec.SkyBot)
	for y := range h {
		c := bg
		if hasSky {
			u := float64(y) / float64(max(1, h-1))
			c = lerpColor(skyTop, skyBot, u)
		}
		r := uint8(math.Round(clamp01(c.R) * 255))
		g := uint8(math.Round(clamp01(c.G) * 255))
		b := uint8(math.Round(clamp01(c.B) * 255))
		a := uint8(math.Round(clamp01(c.A) * 255))
		row := y * img.Stride
		for x := range w {
			o := row + x*4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r, g, b, a
		}
	}

	// Camera basis
	eye := vec3f{spec.CamPos[0], spec.CamPos[1], spec.CamPos[2]}
	tgt := vec3f{spec.CamTarget[0], spec.CamTarget[1], spec.CamTarget[2]}
	fwd := tgt.sub(eye).norm()
	up := vec3f{0, 1, 0}
	if math.Abs(fwd.dot(up)) > 0.99 {
		up = vec3f{0, 0, 1}
	}
	right := fwd.cross(up).norm()
	camUp := right.cross(fwd).norm()

	fov := spec.CamFOV
	if fov <= 0 {
		fov = 45
	}
	fScale := 1.0 / math.Tan((fov*math.Pi/180.0)*0.5)
	aspect := float64(w) / float64(max(1, h))
	halfW := float64(w) * 0.5
	halfH := float64(h) * 0.5

	project := func(p vec3f) (sx, sy, depth float64, ok bool) {
		rel := p.sub(eye)
		z := rel.dot(fwd)
		if z <= 0.05 {
			return 0, 0, z, false
		}
		x := rel.dot(right)
		y := rel.dot(camUp)
		ndcX := (x * fScale / aspect) / z
		ndcY := (y * fScale) / z
		return halfW + ndcX*halfW, halfH - ndcY*halfH, z, true
	}

	shade := func(worldPos, n vec3f, m *MeshSpec, base, emis rgbaF) (float64, float64, float64) {
		if m.Unlit {
			return base.R + emis.R, base.G + emis.G, base.B + emis.B
		}
		var lr, lg, lb float64
		if len(spec.Lights) == 0 {
			// Default studio three-point fill
			d := math.Max(0, n.dot(vec3f{0.5, 0.8, 0.4}.norm()))
			amb := 0.25
			lr = base.R * (amb + 0.85*d)
			lg = base.G * (amb + 0.85*d)
			lb = base.B * (amb + 0.85*d)
		} else {
			viewDir := eye.sub(worldPos).norm()
			shininess := 8.0 + (1.0-clamp01(m.Roughness))*48.0
			for _, lt := range spec.Lights {
				lc, ok := parseColor(lt.Color)
				if !ok {
					lc = rgbaF{1, 1, 1, 1}
				}
				inten := lt.Intensity
				if inten <= 0 {
					inten = 1
				}
				switch lt.Kind {
				case "hemisphere":
					gc, _ := parseColor(lt.Ground)
					u := n.y*0.5 + 0.5
					hc := lerpColor(gc, lc, u)
					lr += base.R * hc.R * inten * 0.6
					lg += base.G * hc.G * inten * 0.6
					lb += base.B * hc.B * inten * 0.6
				case "point":
					lvec := vec3f{lt.Pos[0], lt.Pos[1], lt.Pos[2]}.sub(worldPos)
					dist := lvec.len()
					ldir := lvec.norm()
					atten := 1.0 / (1.0 + 0.04*dist*dist)
					ndotl := math.Max(0, n.dot(ldir))
					halfV := ldir.add(viewDir).norm()
					specF := math.Pow(math.Max(0, n.dot(halfV)), shininess) * (0.2 + 0.6*m.Metalness)
					lr += (base.R*ndotl + specF) * lc.R * inten * atten
					lg += (base.G*ndotl + specF) * lc.G * inten * atten
					lb += (base.B*ndotl + specF) * lc.B * inten * atten
				default: // directional
					ldir := vec3f{lt.Pos[0], lt.Pos[1], lt.Pos[2]}.norm()
					ndotl := math.Max(0, n.dot(ldir))
					halfV := ldir.add(viewDir).norm()
					specF := math.Pow(math.Max(0, n.dot(halfV)), shininess) * (0.18 + 0.55*m.Metalness)
					lr += (base.R*ndotl + specF) * lc.R * inten
					lg += (base.G*ndotl + specF) * lc.G * inten
					lb += (base.B*ndotl + specF) * lc.B * inten
				}
			}
		}
		return clamp01(lr + emis.R), clamp01(lg + emis.G), clamp01(lb + emis.B)
	}

	for mi := range spec.Meshes {
		m := &spec.Meshes[mi]
		if m.Opacity <= 0.004 {
			continue
		}
		base, ok := parseColor(m.Color)
		if !ok {
			base = rgbaF{0.8, 0.8, 0.85, 1}
		}
		emis, _ := parseColor(m.Emissive)
		alpha := clamp01(m.Opacity * base.A)
		tris := buildMesh3DTris(m.GeoKind, m.GeoParams)

		sx, sy, sz := m.Scale[0], m.Scale[1], m.Scale[2]
		if sx == 0 && sy == 0 && sz == 0 {
			sx, sy, sz = 1, 1, 1
		}
		xformPt := func(p vec3f) vec3f {
			q := vec3f{p.x * sx, p.y * sy, p.z * sz}
			q = rotEulerXYZ(q, m.Rot[0], m.Rot[1], m.Rot[2])
			return vec3f{q.x + m.Pos[0], q.y + m.Pos[1], q.z + m.Pos[2]}
		}
		xformNorm := func(n vec3f) vec3f {
			return rotEulerXYZ(n, m.Rot[0], m.Rot[1], m.Rot[2]).norm()
		}

		for _, tr := range tris {
			wa, wb, wc := xformPt(tr.a), xformPt(tr.b), xformPt(tr.c)
			ax, ay, az, okA := project(wa)
			bx, by, bz, okB := project(wb)
			cx, cy, cz, okC := project(wc)
			if !okA || !okB || !okC {
				continue
			}
			area := (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
			if math.Abs(area) < 0.25 {
				continue
			}
			faceN := xformNorm(tr.na.add(tr.nb).add(tr.nc).norm())
			center := wa.add(wb).add(wc).mul(1.0 / 3.0)
			if faceN.dot(eye.sub(center)) < 0 {
				faceN = faceN.mul(-1)
			}
			cr, cg, cb := shade(center, faceN, m, base, emis)
			rU := uint8(math.Round(cr * 255))
			gU := uint8(math.Round(cg * 255))
			bU := uint8(math.Round(cb * 255))

			minX := max(0, int(math.Floor(min(ax, min(bx, cx)))))
			maxX := min(w-1, int(math.Ceil(max(ax, max(bx, cx)))))
			minY := max(0, int(math.Floor(min(ay, min(by, cy)))))
			maxY := min(h-1, int(math.Ceil(max(ay, max(by, cy)))))
			invArea := 1.0 / area
			for py := minY; py <= maxY; py++ {
				fy := float64(py) + 0.5
				row := py * img.Stride
				zrow := py * w
				for px := minX; px <= maxX; px++ {
					fx := float64(px) + 0.5
					w0 := ((bx-ax)*(fy-ay) - (by-ay)*(fx-ax)) * invArea
					w1 := ((cx-bx)*(fy-by) - (cy-by)*(fx-bx)) * invArea
					w2 := 1.0 - w0 - w1
					if w0 < -1e-4 || w1 < -1e-4 || w2 < -1e-4 {
						continue
					}
					z := float32(w2*az + w0*bz + w1*cz)
					zi := zrow + px
					if z >= zbuf[zi] {
						continue
					}
					zbuf[zi] = z
					o := row + px*4
					if alpha >= 0.995 {
						img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = rU, gU, bU, 255
					} else {
						inv := 1.0 - alpha
						img.Pix[o] = uint8(float64(rU)*alpha + float64(img.Pix[o])*inv)
						img.Pix[o+1] = uint8(float64(gU)*alpha + float64(img.Pix[o+1])*inv)
						img.Pix[o+2] = uint8(float64(bU)*alpha + float64(img.Pix[o+2])*inv)
						img.Pix[o+3] = 255
					}
				}
			}
		}
	}
	return ui.NewBitmap(img)
}

func rotEulerXYZ(p vec3f, rx, ry, rz float64) vec3f {
	if rx != 0 {
		c, s := math.Cos(rx), math.Sin(rx)
		p = vec3f{p.x, p.y*c - p.z*s, p.y*s + p.z*c}
	}
	if ry != 0 {
		c, s := math.Cos(ry), math.Sin(ry)
		p = vec3f{p.x*c + p.z*s, p.y, -p.x*s + p.z*c}
	}
	if rz != 0 {
		c, s := math.Cos(rz), math.Sin(rz)
		p = vec3f{p.x*c - p.y*s, p.x*s + p.y*c, p.z}
	}
	return p
}

func buildMesh3DTris(kind string, params [4]float64) []tri3D {
	switch kind {
	case "sphere":
		r := params[0]
		if r <= 0 {
			r = 1
		}
		return makeSphereTris(r, 14, 10)
	case "cylinder":
		rt, rb, h := params[0], params[1], params[2]
		if rt <= 0 && rb <= 0 {
			rt, rb = 1, 1
		}
		if h <= 0 {
			h = 1
		}
		return makeCylinderTris(rt, rb, h, 16)
	case "torus":
		r, tr := params[0], params[1]
		if r <= 0 {
			r = 1
		}
		if tr <= 0 {
			tr = 0.3
		}
		return makeTorusTris(r, tr, 18, 10)
	case "plane":
		w, h := params[0], params[1]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		hw, hh := w*0.5, h*0.5
		n := vec3f{0, 0, 1}
		a, b, c, d := vec3f{-hw, -hh, 0}, vec3f{hw, -hh, 0}, vec3f{hw, hh, 0}, vec3f{-hw, hh, 0}
		return []tri3D{{a, b, c, n, n, n}, {a, c, d, n, n, n}}
	case "circle":
		r := params[0]
		if r <= 0 {
			r = 1
		}
		const segs = 20
		n := vec3f{0, 0, 1}
		out := make([]tri3D, 0, segs)
		for i := range segs {
			a0 := 2 * math.Pi * float64(i) / segs
			a1 := 2 * math.Pi * float64(i+1) / segs
			out = append(out, tri3D{
				a: vec3f{}, b: vec3f{math.Cos(a0) * r, math.Sin(a0) * r, 0}, c: vec3f{math.Cos(a1) * r, math.Sin(a1) * r, 0},
				na: n, nb: n, nc: n,
			})
		}
		return out
	default: // box
		w, h, d := params[0], params[1], params[2]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		if d <= 0 {
			d = 1
		}
		return makeBoxTris(w, h, d)
	}
}

func makeBoxTris(w, h, d float64) []tri3D {
	hw, hh, hd := w*0.5, h*0.5, d*0.5
	faces := []struct {
		v [4]vec3f
		n vec3f
	}{
		{[4]vec3f{{-hw, -hh, hd}, {hw, -hh, hd}, {hw, hh, hd}, {-hw, hh, hd}}, vec3f{0, 0, 1}},
		{[4]vec3f{{hw, -hh, -hd}, {-hw, -hh, -hd}, {-hw, hh, -hd}, {hw, hh, -hd}}, vec3f{0, 0, -1}},
		{[4]vec3f{{-hw, hh, hd}, {hw, hh, hd}, {hw, hh, -hd}, {-hw, hh, -hd}}, vec3f{0, 1, 0}},
		{[4]vec3f{{-hw, -hh, -hd}, {hw, -hh, -hd}, {hw, -hh, hd}, {-hw, -hh, hd}}, vec3f{0, -1, 0}},
		{[4]vec3f{{hw, -hh, hd}, {hw, -hh, -hd}, {hw, hh, -hd}, {hw, hh, hd}}, vec3f{1, 0, 0}},
		{[4]vec3f{{-hw, -hh, -hd}, {-hw, -hh, hd}, {-hw, hh, hd}, {-hw, hh, -hd}}, vec3f{-1, 0, 0}},
	}
	out := make([]tri3D, 0, 12)
	for _, f := range faces {
		out = append(out,
			tri3D{f.v[0], f.v[1], f.v[2], f.n, f.n, f.n},
			tri3D{f.v[0], f.v[2], f.v[3], f.n, f.n, f.n},
		)
	}
	return out
}

func makeSphereTris(r float64, segU, segV int) []tri3D {
	pt := func(u, v int) vec3f {
		th := 2 * math.Pi * float64(u) / float64(segU)
		ph := math.Pi * float64(v) / float64(segV)
		return vec3f{math.Sin(ph) * math.Cos(th) * r, math.Cos(ph) * r, math.Sin(ph) * math.Sin(th) * r}
	}
	out := make([]tri3D, 0, segU*segV*2)
	for v := range segV {
		for u := range segU {
			a, b, c, d := pt(u, v), pt(u+1, v), pt(u+1, v+1), pt(u, v+1)
			na, nb, nc, nd := a.norm(), b.norm(), c.norm(), d.norm()
			out = append(out, tri3D{a, b, c, na, nb, nc}, tri3D{a, c, d, na, nc, nd})
		}
	}
	return out
}

func makeCylinderTris(rt, rb, h float64, segs int) []tri3D {
	hh := h * 0.5
	out := make([]tri3D, 0, segs*4)
	for i := range segs {
		a0 := 2 * math.Pi * float64(i) / float64(segs)
		a1 := 2 * math.Pi * float64(i+1) / float64(segs)
		c0, s0, c1, s1 := math.Cos(a0), math.Sin(a0), math.Cos(a1), math.Sin(a1)
		t0, t1 := vec3f{c0 * rt, hh, s0 * rt}, vec3f{c1 * rt, hh, s1 * rt}
		b0, b1 := vec3f{c0 * rb, -hh, s0 * rb}, vec3f{c1 * rb, -hh, s1 * rb}
		n0, n1 := vec3f{c0, 0, s0}, vec3f{c1, 0, s1}
		out = append(out, tri3D{b0, b1, t1, n0, n1, n1}, tri3D{b0, t1, t0, n0, n1, n0})
		nt, nb := vec3f{0, 1, 0}, vec3f{0, -1, 0}
		out = append(out, tri3D{vec3f{0, hh, 0}, t0, t1, nt, nt, nt}, tri3D{vec3f{0, -hh, 0}, b1, b0, nb, nb, nb})
	}
	return out
}

func makeTorusTris(r, tr float64, segU, segV int) []tri3D {
	pt := func(u, v int) (vec3f, vec3f) {
		a := 2 * math.Pi * float64(u) / float64(segU)
		b := 2 * math.Pi * float64(v) / float64(segV)
		ca, sa, cb, sb := math.Cos(a), math.Sin(a), math.Cos(b), math.Sin(b)
		rr := r + tr*cb
		p := vec3f{rr * ca, rr * sa, tr * sb}
		n := vec3f{cb * ca, cb * sa, sb}
		return p, n
	}
	out := make([]tri3D, 0, segU*segV*2)
	for u := range segU {
		for v := range segV {
			a, na := pt(u, v)
			b, nb := pt(u+1, v)
			c, nc := pt(u+1, v+1)
			d, nd := pt(u, v+1)
			out = append(out, tri3D{a, b, c, na, nb, nc}, tri3D{a, c, d, na, nc, nd})
		}
	}
	return out
}


//go:build darwin && !ios

package motion

import "math"

type s3dVec2 struct{ x, y float64 }

func s3dPolyArea(c []s3dVec2) float64 {
	if len(c) == 0 {
		return 0
	}
	a := 0.0
	p := len(c) - 1
	for q := range c {
		a += c[p].x*c[q].y - c[q].x*c[p].y
		p = q
	}
	return a * 0.5
}

func s3dEarcutSimple(pts []s3dVec2) []int {
	n := len(pts)
	if n < 3 {
		return nil
	}
	// Indices in CCW order for ear clipping (extrude contour is CW, so reverse copy for ear test).
	idx := make([]int, n)
	for i := range n {
		idx[i] = i
	}
	// Determine winding: extrude passes CW contour (area < 0).
	cw := s3dPolyArea(pts) < 0
	cross2 := func(a, b, c s3dVec2) float64 {
		return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
	}
	inTri := func(p, a, b, c s3dVec2) bool {
		c1 := cross2(a, b, p)
		c2 := cross2(b, c, p)
		c3 := cross2(c, a, p)
		if cw {
			return c1 <= 0 && c2 <= 0 && c3 <= 0
		}
		return c1 >= 0 && c2 >= 0 && c3 >= 0
	}
	out := make([]int, 0, (n-2)*3)
	guard := n * n
	for len(idx) > 3 && guard > 0 {
		guard--
		m := len(idx)
		clipped := false
		for i := range m {
			ia, ib, ic := idx[(i+m-1)%m], idx[i], idx[(i+1)%m]
			a, b, c := pts[ia], pts[ib], pts[ic]
			cr := cross2(a, b, c)
			if (cw && cr >= -1e-12) || (!cw && cr <= 1e-12) {
				continue
			}
			ok := true
			for j := range m {
				ij := idx[j]
				if ij == ia || ij == ib || ij == ic {
					continue
				}
				if inTri(pts[ij], a, b, c) {
					ok = false
					break
				}
			}
			if ok {
				if cw {
					out = append(out, ia, ic, ib)
				} else {
					out = append(out, ia, ib, ic)
				}
				idx = append(idx[:i], idx[i+1:]...)
				clipped = true
				break
			}
		}
		if !clipped {
			break
		}
	}
	if len(idx) == 3 {
		if cw {
			out = append(out, idx[0], idx[2], idx[1])
		} else {
			out = append(out, idx[0], idx[1], idx[2])
		}
	}
	return out
}

func s3dExtrude(rawPts []float64, depth, bThick, bSize float64, bSegs int, off [3]float64) s3dGeoData {
	nRaw := len(rawPts) / 2
	if nRaw < 3 {
		return s3dGeoData{}
	}
	verts := make([]s3dVec2, 0, nRaw)
	for i := range nRaw {
		p := s3dVec2{rawPts[i*2], rawPts[i*2+1]}
		if len(verts) == 0 || verts[len(verts)-1] != p {
			verts = append(verts, p)
		}
	}
	if s3dPolyArea(verts) >= 0 {
		for i, j := 0, len(verts)-1; i < j; i, j = i+1, j-1 {
			verts[i], verts[j] = verts[j], verts[i]
		}
	}
	// Merge overlapping points.
	for i := 1; len(verts) > 0 && i <= len(verts); {
		ci := i % len(verts)
		prev := verts[(ci+len(verts)-1)%len(verts)]
		cur := verts[ci]
		dx, dy := cur.x-prev.x, cur.y-prev.y
		s := max(math.Abs(cur.x), max(math.Abs(cur.y), max(math.Abs(prev.x), math.Abs(prev.y))))
		if dx*dx+dy*dy <= 1e-20*s*s {
			verts = append(verts[:ci], verts[ci+1:]...)
			continue
		}
		i++
	}
	vlen := len(verts)
	if vlen < 3 {
		return s3dGeoData{}
	}
	bevel := bSegs > 0 && bThick > 0
	if !bevel {
		bSegs, bThick, bSize = 0, 0, 0
	}
	bevelVec := func(p, prev, next s3dVec2) s3dVec2 {
		pvx, pvy := p.x-prev.x, p.y-prev.y
		nvx, nvy := next.x-p.x, next.y-p.y
		pvLenSq := pvx*pvx + pvy*pvy
		col := pvx*nvy - pvy*nvx
		var tx, ty, shrink float64
		if math.Abs(col) > 1e-12 {
			pvLen := math.Sqrt(pvLenSq)
			nvLen := math.Sqrt(nvx*nvx + nvy*nvy)
			psx, psy := prev.x-pvy/pvLen, prev.y+pvx/pvLen
			nsx, nsy := next.x-nvy/nvLen, next.y+nvx/nvLen
			sf := ((nsx-psx)*nvy - (nsy-psy)*nvx) / col
			tx, ty = psx+pvx*sf-p.x, psy+pvy*sf-p.y
			lsq := tx*tx + ty*ty
			if lsq <= 2 {
				return s3dVec2{tx, ty}
			}
			shrink = math.Sqrt(lsq * 0.5)
		} else {
			same := (pvx > 1e-12 && nvx > 1e-12) || (pvx < -1e-12 && nvx < -1e-12) || (math.Abs(pvx) <= 1e-12 && (pvy > 0) == (nvy > 0))
			if same {
				tx, ty, shrink = -pvy, pvx, math.Sqrt(pvLenSq)
			} else {
				tx, ty, shrink = pvx, pvy, math.Sqrt(pvLenSq*0.5)
			}
		}
		if shrink < 1e-12 {
			return s3dVec2{}
		}
		return s3dVec2{tx / shrink, ty / shrink}
	}
	moves := make([]s3dVec2, vlen)
	for i := range vlen {
		moves[i] = bevelVec(verts[i], verts[(i+vlen-1)%vlen], verts[(i+1)%vlen])
	}
	scaled := func(i int, s float64) s3dVec2 { return s3dVec2{verts[i].x + moves[i].x*s, verts[i].y + moves[i].y*s} }
	var ph []float64
	var faces []int
	if !bevel {
		faces = s3dEarcutSimple(verts)
	} else {
		contracted := make([]s3dVec2, 0, vlen)
		for b := 0; b < bSegs; b++ {
			t := float64(b) / float64(bSegs)
			z := bThick * math.Cos(t*math.Pi*0.5)
			bs := bSize * math.Sin(t*math.Pi*0.5)
			for i := range vlen {
				p := scaled(i, bs)
				ph = append(ph, p.x, p.y, -z)
				if b == 0 {
					contracted = append(contracted, p)
				}
			}
		}
		faces = s3dEarcutSimple(contracted)
	}
	for i := range vlen {
		p := verts[i]
		if bevel {
			p = scaled(i, bSize)
		}
		ph = append(ph, p.x, p.y, 0)
	}
	for i := range vlen {
		p := verts[i]
		if bevel {
			p = scaled(i, bSize)
		}
		ph = append(ph, p.x, p.y, depth)
	}
	for b := bSegs - 1; b >= 0; b-- {
		t := float64(b) / float64(bSegs)
		z := bThick * math.Cos(t*math.Pi*0.5)
		bs := bSize * math.Sin(t*math.Pi*0.5)
		for i := range vlen {
			p := scaled(i, bs)
			ph = append(ph, p.x, p.y, depth+z)
		}
	}
	var out []float64
	addV := func(index int) {
		s := index * 3
		out = append(out, ph[s], ph[s+1], ph[s+2])
	}
	for f := 0; f+2 < len(faces); f += 3 {
		addV(faces[f+2])
		addV(faces[f+1])
		addV(faces[f])
	}
	topOff := vlen * (1 + bSegs*2)
	for f := 0; f+2 < len(faces); f += 3 {
		addV(faces[f] + topOff)
		addV(faces[f+1] + topOff)
		addV(faces[f+2] + topOff)
	}
	for i := vlen - 1; i >= 0; i-- {
		j := i
		k := i - 1
		if k < 0 {
			k = vlen - 1
		}
		for s := 0; s < 1+bSegs*2; s++ {
			a, b, c, d := j+vlen*s, k+vlen*s, k+vlen*(s+1), j+vlen*(s+1)
			addV(a)
			addV(b)
			addV(d)
			addV(b)
			addV(c)
			addV(d)
		}
	}
	norms := make([]float64, len(out))
	for t := 0; t+8 < len(out); t += 9 {
		ax, ay, az := float64(float32(out[t])), float64(float32(out[t+1])), float64(float32(out[t+2]))
		bx, by, bz := float64(float32(out[t+3])), float64(float32(out[t+4])), float64(float32(out[t+5]))
		cx, cy, cz := float64(float32(out[t+6])), float64(float32(out[t+7])), float64(float32(out[t+8]))
		cb := vec3f{cx - bx, cy - by, cz - bz}
		ab := vec3f{ax - bx, ay - by, az - bz}
		cr := cb.cross(ab)
		if l := cr.len(); l > 0 {
			cr = cr.mul(1 / l)
		}
		for k := 0; k < 9; k += 3 {
			norms[t+k], norms[t+k+1], norms[t+k+2] = cr.x, cr.y, cr.z
		}
	}
	uvs := make([]float64, (len(out)/3)*2)
	g := s3dFromF64(out, norms, uvs, nil)
	g.translate(off[0], off[1], off[2])
	g.computeCenter()
	return g
}

func s3dBuildGeo(spec *DollyGeo3DSpec) s3dGeoData {
	if spec == nil {
		return s3dBox(1, 1, 1)
	}
	switch spec.Kind {
	case "plane":
		w, h := spec.Params[0], spec.Params[1]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		return s3dPlane(w, h)
	case "circle":
		r := spec.Params[0]
		if r <= 0 {
			r = 1
		}
		segs := int(spec.Params[1])
		if segs <= 0 {
			segs = 32
		}
		return s3dCircle(r, segs)
	case "cylinder":
		rt, rb, h := spec.Params[0], spec.Params[1], spec.Params[2]
		if h <= 0 {
			h = 1
		}
		segs := int(spec.Params[3])
		if segs <= 0 {
			segs = 32
		}
		return s3dCylinder(rt, rb, h, segs)
	case "sphere":
		r := spec.Params[0]
		if r <= 0 {
			r = 1
		}
		ws, hs := int(spec.Params[1]), int(spec.Params[2])
		if ws <= 0 {
			ws = 32
		}
		if hs <= 0 {
			hs = 16
		}
		return s3dSphere(r, ws, hs)
	case "torus":
		r, tr := spec.Params[0], spec.Params[1]
		if r <= 0 {
			r = 1
		}
		if tr <= 0 {
			tr = 0.4
		}
		rs, ts := int(spec.Params[2]), int(spec.Params[3])
		if rs <= 0 {
			rs = 12
		}
		if ts <= 0 {
			ts = 48
		}
		return s3dTorus(r, tr, rs, ts)
	case "tube":
		closed := spec.Params[0] > 0.5
		tSegs := int(spec.Params[1])
		rad := spec.Params[2]
		rSegs := int(spec.Params[3])
		if rad <= 0 {
			rad = 0.05
		}
		return s3dTube(spec.Points, closed, tSegs, rad, rSegs)
	case "extrude":
		return s3dExtrude(spec.Points, spec.Params[0], spec.Params[1], spec.Params[2], int(spec.Params[3]), spec.Offset)
	default:
		w, h, d := spec.Params[0], spec.Params[1], spec.Params[2]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		if d <= 0 {
			d = 1
		}
		return s3dBox(w, h, d)
	}
}

// --- Matrix math (column-major 4x4, matching Three.js & Dolly) ---

type s3dMat4 [16]float64

func s3dMat4Identity() s3dMat4 {
	return s3dMat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func s3dMat4Mul(a, b s3dMat4) s3dMat4 {
	var o s3dMat4
	for c := range 4 {
		for r := range 4 {
			o[c*4+r] = a[0*4+r]*b[c*4+0] + a[1*4+r]*b[c*4+1] + a[2*4+r]*b[c*4+2] + a[3*4+r]*b[c*4+3]
		}
	}
	return o
}

func s3dMat4Apply4(m s3dMat4, v [4]float64) [4]float64 {
	return [4]float64{
		m[0]*v[0] + m[4]*v[1] + m[8]*v[2] + m[12]*v[3],
		m[1]*v[0] + m[5]*v[1] + m[9]*v[2] + m[13]*v[3],
		m[2]*v[0] + m[6]*v[1] + m[10]*v[2] + m[14]*v[3],
		m[3]*v[0] + m[7]*v[1] + m[11]*v[2] + m[15]*v[3],
	}
}

func s3dMat4Det(m s3dMat4) float64 {
	n11, n12, n13, n14 := m[0], m[4], m[8], m[12]
	n21, n22, n23, n24 := m[1], m[5], m[9], m[13]
	n31, n32, n33, n34 := m[2], m[6], m[10], m[14]
	n41, n42, n43, n44 := m[3], m[7], m[11], m[15]
	t11 := n23*n34*n42 - n24*n33*n42 + n24*n32*n43 - n22*n34*n43 - n23*n32*n44 + n22*n33*n44
	t12 := n14*n33*n42 - n13*n34*n42 - n14*n32*n43 + n12*n34*n43 + n13*n32*n44 - n12*n33*n44
	t13 := n13*n24*n42 - n14*n23*n42 + n14*n22*n43 - n12*n24*n43 - n13*n22*n44 + n12*n23*n44
	t14 := n14*n23*n32 - n13*n24*n32 - n14*n22*n33 + n12*n24*n33 + n13*n22*n34 - n12*n23*n34
	return n11*t11 + n21*t12 + n31*t13 + n41*t14
}

func s3dMat4Invert(m s3dMat4) s3dMat4 {
	n11, n21, n31, n41 := m[0], m[1], m[2], m[3]
	n12, n22, n32, n42 := m[4], m[5], m[6], m[7]
	n13, n23, n33, n43 := m[8], m[9], m[10], m[11]
	n14, n24, n34, n44 := m[12], m[13], m[14], m[15]
	t11 := n23*n34*n42 - n24*n33*n42 + n24*n32*n43 - n22*n34*n43 - n23*n32*n44 + n22*n33*n44
	t12 := n14*n33*n42 - n13*n34*n42 - n14*n32*n43 + n12*n34*n43 + n13*n32*n44 - n12*n33*n44
	t13 := n13*n24*n42 - n14*n23*n42 + n14*n22*n43 - n12*n24*n43 - n13*n22*n44 + n12*n23*n44
	t14 := n14*n23*n32 - n13*n24*n32 - n14*n22*n33 + n12*n24*n33 + n13*n22*n34 - n12*n23*n34
	det := n11*t11 + n21*t12 + n31*t13 + n41*t14
	if math.Abs(det) < 1e-18 {
		return s3dMat4Identity()
	}
	id := 1.0 / det
	return s3dMat4{
		t11 * id,
		(n24*n33*n41 - n23*n34*n41 - n24*n31*n43 + n21*n34*n43 + n23*n31*n44 - n21*n33*n44) * id,
		(n22*n34*n41 - n24*n32*n41 + n24*n31*n42 - n21*n34*n42 - n22*n31*n44 + n21*n32*n44) * id,
		(n23*n32*n41 - n22*n33*n41 - n23*n31*n42 + n21*n33*n42 + n22*n31*n43 - n21*n32*n43) * id,
		t12 * id,
		(n13*n34*n41 - n14*n33*n41 + n14*n31*n43 - n11*n34*n43 - n13*n31*n44 + n11*n33*n44) * id,
		(n14*n32*n41 - n12*n34*n41 - n14*n31*n42 + n11*n34*n42 + n12*n31*n44 - n11*n32*n44) * id,
		(n12*n33*n41 - n13*n32*n41 + n13*n31*n42 - n11*n33*n42 - n12*n31*n43 + n11*n32*n43) * id,
		t13 * id,
		(n14*n23*n41 - n13*n24*n41 - n14*n21*n43 + n11*n24*n43 + n13*n21*n44 - n11*n23*n44) * id,
		(n12*n24*n41 - n14*n22*n41 + n14*n21*n42 - n11*n24*n42 - n12*n21*n44 + n11*n22*n44) * id,
		(n13*n22*n41 - n12*n23*n41 - n13*n21*n42 + n11*n23*n42 + n12*n21*n43 - n11*n22*n43) * id,
		t14 * id,
		(n13*n24*n31 - n14*n23*n31 + n14*n21*n33 - n11*n24*n33 - n13*n21*n34 + n11*n23*n34) * id,
		(n14*n22*n31 - n12*n24*n31 - n14*n21*n32 + n11*n24*n32 + n12*n21*n34 - n11*n22*n34) * id,
		(n12*n23*n31 - n13*n22*n31 + n13*n21*n32 - n11*n23*n32 - n12*n21*n33 + n11*n22*n33) * id,
	}
}

func s3dPerspective(fov, aspect, near, far float64) s3dMat4 {
	top := near * math.Tan(math.Pi/180*0.5*fov)
	height := 2 * top
	width := aspect * height
	left := -0.5 * width
	right := left + width
	bottom := top - height
	x := 2 * near / (right - left)
	y := 2 * near / (top - bottom)
	a := (right + left) / (right - left)
	b := (top + bottom) / (top - bottom)
	c := -(far + near) / (far - near)
	d := -2 * far * near / (far - near)
	return s3dMat4{x, 0, 0, 0, 0, y, 0, 0, a, b, c, -1, 0, 0, d, 0}
}

func s3dProjMetal(projGL s3dMat4) s3dMat4 {
	m := s3dMat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0.5, 0, 0, 0, 0.5, 1}
	return s3dMat4Mul(m, projGL)
}

func s3dMat4F32(m s3dMat4) [16]float32 {
	var o [16]float32
	for i := range 16 {
		o[i] = float32(m[i])
	}
	return o
}

func s3dNormalMatrix(mv s3dMat4) [16]float32 {
	c0 := vec3f{mv[0], mv[1], mv[2]}
	c1 := vec3f{mv[4], mv[5], mv[6]}
	c2 := vec3f{mv[8], mv[9], mv[10]}
	cof0 := c1.cross(c2)
	cof1 := c2.cross(c0)
	cof2 := c0.cross(c1)
	det := c0.dot(cof0)
	if math.Abs(det) < 1e-18 {
		return [16]float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	}
	inv := 1.0 / det
	return [16]float32{
		float32(cof0.x * inv), float32(cof0.y * inv), float32(cof0.z * inv), 0,
		float32(cof1.x * inv), float32(cof1.y * inv), float32(cof1.z * inv), 0,
		float32(cof2.x * inv), float32(cof2.y * inv), float32(cof2.z * inv), 0,
		0, 0, 0, 1,
	}
}

func s3dDirLightMatrix(lt *DollyLight3D) [16]float32 {
	d := vec3f{lt.Pos[0], lt.Pos[1], lt.Pos[2]}
	if d.len() > 1e-6 {
		d = d.norm()
	} else {
		d = vec3f{0, 1, 0}
	}
	near := max(0.01, lt.ShadowNear)
	far := max(near+0.1, lt.ShadowFar)
	ext := max(0.1, lt.ShadowExtent)
	mid := (near + far) * 0.5
	eye := d.mul(mid)
	up := vec3f{0, 1, 0}
	if math.Abs(d.y) > 0.99 {
		up = vec3f{0, 0, 1}
	}
	x := up.cross(d).norm()
	y := d.cross(x)
	view := s3dMat4{
		x.x, y.x, d.x, 0,
		x.y, y.y, d.y, 0,
		x.z, y.z, d.z, 0,
		-x.dot(eye), -y.dot(eye), -d.dot(eye), 1,
	}
	invE := 1.0 / ext
	invR := 1.0 / (far - near)
	proj := s3dMat4{
		invE, 0, 0, 0,
		0, invE, 0, 0,
		0, 0, -invR, 0,
		0, 0, -near * invR, 1,
	}
	return s3dMat4F32(s3dMat4Mul(proj, view))
}

// --- Metal uniform layouts (exact 16-byte aligned sizes matching Scene3D.metal) ---

type s3dFrameU struct {
	View         [16]float32
	Proj         [16]float32
	Lights       [4]float32
	Env          [4]float32
	Time         [4]float32
	ShadowMatrix [16]float32
	ShadowParams [4]float32
}

type s3dLightU struct {
	Color  [4]float32
	Vec    [4]float32
	Params [4]float32
	Ground [4]float32
}

type s3dDrawU struct {
	Model        [16]float32
	ModelView    [16]float32
	NormalMatrix [16]float32
	Flags        [4]float32
}

type s3dMaterialU struct {
	Color    [4]float32
	PBR      [4]float32
	Sheen    [4]float32
	Extra    [4]float32
	Features [4]float32
	Emissive [4]float32
	Maps     [4]float32
}

type s3dShadowDrawU struct {
	LightViewProj [16]float32
	Model         [16]float32
}

type s3dSkyU struct {
	Top       [4]float32
	Mid       [4]float32
	Bottom    [4]float32
	GlowDir   [4]float32
	GlowColor [4]float32
	Params    [4]float32
}

type s3dDustU struct {
	Color  [4]float32
	Params [4]float32
}

type s3dOutputGradeU struct {
	Output [4]float32
	A      [4]float32
	Tint   [4]float32
	Fade   [4]float32
	B      [4]float32
}

type s3dBloomBlurU struct {
	DirSize [4]float32
	Radius  [4]float32
	C0      [4]float32
	C1      [4]float32
	C2      [4]float32
}

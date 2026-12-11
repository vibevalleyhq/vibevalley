//go:build darwin && !ios

package world3d

import (
	"math"
)

// s3dGeoData holds Three.js r180 vertex buffers for Metal Scene3D.metal.
type s3dGeoData struct {
	pos    []float32
	norm   []float32
	uv     []float32
	idx    []uint32
	center [3]float64
}

func (g *s3dGeoData) computeCenter() {
	if len(g.pos) < 3 {
		return
	}
	minX, minY, minZ := math.MaxFloat64, math.MaxFloat64, math.MaxFloat64
	maxX, maxY, maxZ := -math.MaxFloat64, -math.MaxFloat64, -math.MaxFloat64
	for i := 0; i+2 < len(g.pos); i += 3 {
		x, y, z := float64(g.pos[i]), float64(g.pos[i+1]), float64(g.pos[i+2])
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
		if z < minZ {
			minZ = z
		}
		if z > maxZ {
			maxZ = z
		}
	}
	g.center = [3]float64{(minX + maxX) * 0.5, (minY + maxY) * 0.5, (minZ + maxZ) * 0.5}
}

func (g *s3dGeoData) translate(tx, ty, tz float64) {
	if tx == 0 && ty == 0 && tz == 0 {
		return
	}
	for i := 0; i+2 < len(g.pos); i += 3 {
		g.pos[i] = float32(float64(g.pos[i]) + tx)
		g.pos[i+1] = float32(float64(g.pos[i+1]) + ty)
		g.pos[i+2] = float32(float64(g.pos[i+2]) + tz)
	}
}

func s3dFromF64(p, n, uv []float64, idx []int) s3dGeoData {
	g := s3dGeoData{
		pos:  make([]float32, len(p)),
		norm: make([]float32, len(n)),
		uv:   make([]float32, len(uv)),
	}
	for i, v := range p {
		g.pos[i] = float32(v)
	}
	for i, v := range n {
		g.norm[i] = float32(v)
	}
	for i, v := range uv {
		g.uv[i] = float32(v)
	}
	if len(idx) > 0 {
		g.idx = make([]uint32, len(idx))
		for i, v := range idx {
			g.idx[i] = uint32(v)
		}
	}
	g.computeCenter()
	return g
}

func s3dSpriteQuad() s3dGeoData {
	g := s3dGeoData{
		pos:  []float32{-0.5, -0.5, 0, 0.5, -0.5, 0, 0.5, 0.5, 0, -0.5, 0.5, 0},
		norm: make([]float32, 12),
		uv:   []float32{0, 0, 1, 0, 1, 1, 0, 1},
		idx:  []uint32{0, 1, 2, 0, 2, 3},
	}
	return g
}

func s3dPlane(w, h float64) s3dGeoData {
	hw, hh := w*0.5, h*0.5
	var p, n, uv []float64
	for iy := 0; iy <= 1; iy++ {
		y := float64(iy)*h - hh
		for ix := 0; ix <= 1; ix++ {
			x := float64(ix)*w - hw
			p = append(p, x, -y, 0)
			n = append(n, 0, 0, 1)
			uv = append(uv, float64(ix), 1-float64(iy))
		}
	}
	return s3dFromF64(p, n, uv, []int{0, 2, 1, 2, 3, 1})
}

func s3dCircle(radius float64, segments int) s3dGeoData {
	if segments < 3 {
		segments = 3
	}
	p := []float64{0, 0, 0}
	n := []float64{0, 0, 1}
	uv := []float64{0.5, 0.5}
	idx := make([]int, 0, segments*3)
	for s := 0; s <= segments; s++ {
		a := float64(s) / float64(segments) * math.Pi * 2
		x, y := radius*math.Cos(a), radius*math.Sin(a)
		p = append(p, x, y, 0)
		n = append(n, 0, 0, 1)
		uv = append(uv, (x/radius+1)*0.5, (y/radius+1)*0.5)
	}
	for i := 1; i <= segments; i++ {
		idx = append(idx, i, i+1, 0)
	}
	return s3dFromF64(p, n, uv, idx)
}

func s3dBox(w, h, d float64) s3dGeoData {
	p := make([]float64, 0, 72)
	n := make([]float64, 0, 72)
	uv := make([]float64, 0, 48)
	idx := make([]int, 0, 36)
	face := func(u, v, ww int, udir, vdir, fw, fh, fd float64) {
		base := len(p) / 3
		for iy := 0; iy <= 1; iy++ {
			y := float64(iy)*fh - fh*0.5
			for ix := 0; ix <= 1; ix++ {
				x := float64(ix)*fw - fw*0.5
				var vec, nor [3]float64
				vec[u] = x * udir
				vec[v] = y * vdir
				vec[ww] = fd * 0.5
				if fd > 0 {
					nor[ww] = 1
				} else {
					nor[ww] = -1
				}
				p = append(p, vec[0], vec[1], vec[2])
				n = append(n, nor[0], nor[1], nor[2])
				uv = append(uv, float64(ix), 1-float64(iy))
			}
		}
		a, b, c, dd := base, base+2, base+3, base+1
		idx = append(idx, a, b, dd, b, c, dd)
	}
	face(2, 1, 0, -1, -1, d, h, w)
	face(2, 1, 0, 1, -1, d, h, -w)
	face(0, 2, 1, 1, 1, w, d, h)
	face(0, 2, 1, 1, -1, w, d, -h)
	face(0, 1, 2, 1, -1, w, h, d)
	face(0, 1, 2, -1, -1, w, h, -d)
	return s3dFromF64(p, n, uv, idx)
}

func s3dCylinder(rt, rb, h float64, segs int) s3dGeoData {
	if segs < 3 {
		segs = 3
	}
	var p, n, uv []float64
	var idx []int
	index := 0
	var rows [2][]int
	half := h * 0.5
	slope := (rb - rt) / h
	for y := 0; y <= 1; y++ {
		v := float64(y)
		rad := v*(rb-rt) + rt
		row := make([]int, 0, segs+1)
		for x := 0; x <= segs; x++ {
			u := float64(x) / float64(segs)
			th := u * math.Pi * 2
			s, c := math.Sin(th), math.Cos(th)
			p = append(p, rad*s, -v*h+half, rad*c)
			l := math.Sqrt(s*s + slope*slope + c*c)
			n = append(n, s/l, slope/l, c/l)
			uv = append(uv, u, 1-v)
			row = append(row, index)
			index++
		}
		rows[y] = row
	}
	for x := 0; x < segs; x++ {
		a, b, c, d := rows[0][x], rows[1][x], rows[1][x+1], rows[0][x+1]
		if rt > 0 {
			idx = append(idx, a, b, d)
		}
		if rb > 0 {
			idx = append(idx, b, c, d)
		}
	}
	capEnd := func(top bool) {
		cs := index
		rad := rb
		sign := -1.0
		if top {
			rad = rt
			sign = 1.0
		}
		for x := 1; x <= segs; x++ {
			p = append(p, 0, half*sign, 0)
			n = append(n, 0, sign, 0)
			uv = append(uv, 0.5, 0.5)
			index++
		}
		ce := index
		for x := 0; x <= segs; x++ {
			th := float64(x) / float64(segs) * math.Pi * 2
			c, s := math.Cos(th), math.Sin(th)
			p = append(p, rad*s, half*sign, rad*c)
			n = append(n, 0, sign, 0)
			uv = append(uv, c*0.5+0.5, s*0.5*sign+0.5)
			index++
		}
		for x := 0; x < segs; x++ {
			cc, ii := cs+x, ce+x
			if top {
				idx = append(idx, ii, ii+1, cc)
			} else {
				idx = append(idx, ii+1, ii, cc)
			}
		}
	}
	if rt > 0 {
		capEnd(true)
	}
	if rb > 0 {
		capEnd(false)
	}
	return s3dFromF64(p, n, uv, idx)
}

func s3dSphere(radius float64, ws, hs int) s3dGeoData {
	if ws < 3 {
		ws = 3
	}
	if hs < 2 {
		hs = 2
	}
	var p, n, uv []float64
	var idx []int
	grid := make([][]int, hs+1)
	index := 0
	for iy := 0; iy <= hs; iy++ {
		row := make([]int, ws+1)
		v := float64(iy) / float64(hs)
		uOff := 0.0
		if iy == 0 {
			uOff = 0.5 / float64(ws)
		} else if iy == hs {
			uOff = -0.5 / float64(ws)
		}
		for ix := 0; ix <= ws; ix++ {
			u := float64(ix) / float64(ws)
			x := -radius * math.Cos(u*math.Pi*2) * math.Sin(v*math.Pi)
			y := radius * math.Cos(v*math.Pi)
			z := radius * math.Sin(u*math.Pi*2) * math.Sin(v*math.Pi)
			p = append(p, x, y, z)
			l := math.Sqrt(x*x + y*y + z*z)
			if l > 0 {
				n = append(n, x/l, y/l, z/l)
			} else {
				n = append(n, 0, 0, 0)
			}
			uv = append(uv, u+uOff, 1-v)
			row[ix] = index
			index++
		}
		grid[iy] = row
	}
	for iy := 0; iy < hs; iy++ {
		for ix := 0; ix < ws; ix++ {
			a, b, c, d := grid[iy][ix+1], grid[iy][ix], grid[iy+1][ix], grid[iy+1][ix+1]
			if iy != 0 {
				idx = append(idx, a, b, d)
			}
			if iy != hs-1 {
				idx = append(idx, b, c, d)
			}
		}
	}
	return s3dFromF64(p, n, uv, idx)
}

func s3dTorus(radius, tube float64, rSegs, tSegs int) s3dGeoData {
	if rSegs < 3 {
		rSegs = 3
	}
	if tSegs < 3 {
		tSegs = 3
	}
	var p, n, uv []float64
	var idx []int
	for j := 0; j <= rSegs; j++ {
		for i := 0; i <= tSegs; i++ {
			u := float64(i) / float64(tSegs) * math.Pi * 2
			v := float64(j) / float64(rSegs) * math.Pi * 2
			x := (radius + tube*math.Cos(v)) * math.Cos(u)
			y := (radius + tube*math.Cos(v)) * math.Sin(u)
			z := tube * math.Sin(v)
			p = append(p, x, y, z)
			nx, ny, nz := x-radius*math.Cos(u), y-radius*math.Sin(u), z
			l := math.Sqrt(nx*nx + ny*ny + nz*nz)
			if l > 0 {
				n = append(n, nx/l, ny/l, nz/l)
			} else {
				n = append(n, 0, 0, 1)
			}
			uv = append(uv, float64(i)/float64(tSegs), float64(j)/float64(rSegs))
		}
	}
	for j := 1; j <= rSegs; j++ {
		for i := 1; i <= tSegs; i++ {
			a := (tSegs+1)*j + i - 1
			b := (tSegs+1)*(j-1) + i - 1
			c := (tSegs+1)*(j-1) + i
			d := (tSegs+1)*j + i
			idx = append(idx, a, b, d, b, c, d)
		}
	}
	return s3dFromF64(p, n, uv, idx)
}

func s3dRotAxis(v, axis vec3f, angle float64) vec3f {
	c, s := math.Cos(angle), math.Sin(angle)
	t := 1 - c
	x, y, z := axis.x, axis.y, axis.z
	tx, ty := t*x, t*y
	return vec3f{
		(tx*x+c)*v.x + (tx*y-s*z)*v.y + (tx*z+s*y)*v.z,
		(tx*y+s*z)*v.x + (ty*y+c)*v.y + (ty*z-s*x)*v.z,
		(tx*z-s*y)*v.x + (ty*z+s*x)*v.y + (t*z*z+c)*v.z,
	}
}

func s3dCatmullPoint(pts []vec3f, closed bool, t float64) vec3f {
	l := len(pts)
	span := l - 1
	if closed {
		span = l
	}
	p := float64(span) * t
	ip := int(math.Floor(p))
	w := p - float64(ip)
	if closed {
		if ip <= 0 {
			ip += (-ip/l + 1) * l
		}
	} else if w == 0 && ip == l-1 {
		ip = l - 2
		w = 1
	}
	var p0, p1, p2, p3 vec3f
	if closed || ip > 0 {
		p0 = pts[(ip-1+l)%l]
	} else {
		p0 = pts[0].sub(pts[1]).add(pts[0])
	}
	p1 = pts[ip%l]
	p2 = pts[(ip+1)%l]
	if closed || ip+2 < l {
		p3 = pts[(ip+2)%l]
	} else {
		p3 = pts[l-1].sub(pts[l-2]).add(pts[l-1])
	}
	sq := func(a, b vec3f) float64 {
		d := a.sub(b)
		return d.dot(d)
	}
	dt0 := math.Pow(sq(p0, p1), 0.25)
	dt1 := math.Pow(sq(p1, p2), 0.25)
	dt2 := math.Pow(sq(p2, p3), 0.25)
	if dt1 < 1e-4 {
		dt1 = 1
	}
	if dt0 < 1e-4 {
		dt0 = dt1
	}
	if dt2 < 1e-4 {
		dt2 = dt1
	}
	axis := func(x0, x1, x2, x3 float64) float64 {
		t1 := ((x1-x0)/dt0 - (x2-x0)/(dt0+dt1) + (x2-x1)/dt1) * dt1
		t2 := ((x2-x1)/dt1 - (x3-x1)/(dt1+dt2) + (x3-x2)/dt2) * dt1
		c0, c1 := x1, t1
		c2 := -3*x1 + 3*x2 - 2*t1 - t2
		c3 := 2*x1 - 2*x2 + t1 + t2
		return c0 + c1*w + c2*w*w + c3*w*w*w
	}
	return vec3f{axis(p0.x, p1.x, p2.x, p3.x), axis(p0.y, p1.y, p2.y, p3.y), axis(p0.z, p1.z, p2.z, p3.z)}
}

func s3dTube(rawPts []float64, closed bool, tSegs int, radius float64, rSegs int) s3dGeoData {
	nPts := len(rawPts) / 3
	if nPts < 2 {
		return s3dGeoData{}
	}
	if tSegs < 1 {
		tSegs = 64
	}
	if rSegs < 3 {
		rSegs = 8
	}
	pts := make([]vec3f, nPts)
	for i := range nPts {
		pts[i] = vec3f{rawPts[i*3], rawPts[i*3+1], rawPts[i*3+2]}
	}
	lengths := make([]float64, 201)
	last := s3dCatmullPoint(pts, closed, 0)
	sum := 0.0
	for k := 1; k <= 200; k++ {
		cur := s3dCatmullPoint(pts, closed, float64(k)/200.0)
		sum += cur.sub(last).len()
		lengths[k] = sum
		last = cur
	}
	uToT := func(u float64) float64 {
		target := u * lengths[200]
		lo, hi := 0, 200
		for lo <= hi {
			mid := lo + (hi-lo)/2
			diff := lengths[mid] - target
			if diff < 0 {
				lo = mid + 1
			} else if diff > 0 {
				hi = mid - 1
			} else {
				hi = mid
				break
			}
		}
		if hi < 0 {
			hi = 0
		}
		if lengths[hi] == target || hi >= 200 {
			return float64(hi) / 200.0
		}
		return (float64(hi) + (target-lengths[hi])/(lengths[hi+1]-lengths[hi])) / 200.0
	}
	pointAt := func(u float64) vec3f { return s3dCatmullPoint(pts, closed, uToT(u)) }
	tangentAt := func(u float64) vec3f {
		t := uToT(u)
		a := s3dCatmullPoint(pts, closed, max(0.0, t-0.0001))
		b := s3dCatmullPoint(pts, closed, min(1.0, t+0.0001))
		d := b.sub(a)
		if d.len() == 0 {
			return vec3f{1, 0, 0}
		}
		return d.norm()
	}
	tangents := make([]vec3f, tSegs+1)
	normals := make([]vec3f, tSegs+1)
	binormals := make([]vec3f, tSegs+1)
	for i := 0; i <= tSegs; i++ {
		tangents[i] = tangentAt(float64(i) / float64(tSegs))
	}
	var normal vec3f
	minVal := math.MaxFloat64
	if ax := math.Abs(tangents[0].x); ax <= minVal {
		minVal = ax
		normal = vec3f{1, 0, 0}
	}
	if ay := math.Abs(tangents[0].y); ay <= minVal {
		minVal = ay
		normal = vec3f{0, 1, 0}
	}
	if az := math.Abs(tangents[0].z); az <= minVal {
		normal = vec3f{0, 0, 1}
	}
	v0 := tangents[0].cross(normal).norm()
	normals[0] = tangents[0].cross(v0)
	binormals[0] = tangents[0].cross(normals[0])
	for i := 1; i <= tSegs; i++ {
		normals[i] = normals[i-1]
		vv := tangents[i-1].cross(tangents[i])
		if vv.len() > 1e-12 {
			vv = vv.norm()
			th := math.Acos(max(-1.0, min(1.0, tangents[i-1].dot(tangents[i]))))
			normals[i] = s3dRotAxis(normals[i], vv, th)
		}
		binormals[i] = tangents[i].cross(normals[i])
	}
	if closed {
		th := math.Acos(max(-1.0, min(1.0, normals[0].dot(normals[tSegs])))) / float64(tSegs)
		if tangents[0].dot(normals[0].cross(normals[tSegs])) > 0 {
			th = -th
		}
		for i := 1; i <= tSegs; i++ {
			normals[i] = s3dRotAxis(normals[i], tangents[i], th*float64(i))
			binormals[i] = tangents[i].cross(normals[i])
		}
	}
	var p, n, uv []float64
	var idx []int
	emitSeg := func(i int) {
		center := pointAt(float64(i) / float64(tSegs))
		N, B := normals[i], binormals[i]
		for j := 0; j <= rSegs; j++ {
			vv := float64(j) / float64(rSegs) * math.Pi * 2
			s, c := math.Sin(vv), -math.Cos(vv)
			nn := N.mul(c).add(B.mul(s))
			if l := nn.len(); l > 0 {
				nn = nn.mul(1 / l)
			}
			n = append(n, nn.x, nn.y, nn.z)
			p = append(p, center.x+radius*nn.x, center.y+radius*nn.y, center.z+radius*nn.z)
		}
	}
	for i := 0; i < tSegs; i++ {
		emitSeg(i)
	}
	if closed {
		emitSeg(0)
	} else {
		emitSeg(tSegs)
	}
	for i := 0; i <= tSegs; i++ {
		for j := 0; j <= rSegs; j++ {
			uv = append(uv, float64(i)/float64(tSegs), float64(j)/float64(rSegs))
		}
	}
	for j := 1; j <= tSegs; j++ {
		for i := 1; i <= rSegs; i++ {
			a := (rSegs+1)*(j-1) + (i - 1)
			b := (rSegs+1)*j + (i - 1)
			c := (rSegs+1)*j + i
			d := (rSegs+1)*(j-1) + i
			idx = append(idx, a, b, d, b, c, d)
		}
	}
	return s3dFromF64(p, n, uv, idx)
}


package marks

import "math"

func hatchRange(lo, size, spacing float64) (float64, float64) {
	return math.Floor(lo / spacing), math.Ceil((lo + size) / spacing)
}

// HatchCells computes grid cell stroke starts [px, py, ...] for box (x, y, w, h) at spacing.
func HatchCells(x, y, w, h, spacing, seed float64) []float64 {
	if !(spacing > 0 && isFinite(spacing)) {
		return nil
	}
	iy0, iy1 := hatchRange(y, h, spacing)
	ix0, ix1 := hatchRange(x, w, spacing)
	seed0 := JSSeedTerm(seed)
	seed1 := JSSeedTerm(seed + 1.0)
	var out []float64
	for iy := iy0; iy <= iy1; iy += 1.0 {
		iyTerm := JSInt32(iy) * 19349663
		for ix := ix0; ix <= ix1; ix += 1.0 {
			id := (JSInt32(ix) * 73856093) ^ iyTerm
			out = append(out, (ix+JSHashInt(id, seed0)*0.6)*spacing, (iy+JSHashInt(id, seed1)*0.6)*spacing)
		}
	}
	return out
}

// HatchPath emits formHatch strokes as device-space PathVerb commands transformed by m.
func HatchPath(x, y, w, h, spacing, length, seed, direction, tone float64, tones []float64, m [6]float64) []float64 {
	if !(spacing > 0 && isFinite(spacing)) {
		return nil
	}
	iy0, iy1 := hatchRange(y, h, spacing)
	ix0, ix1 := hatchRange(x, w, spacing)
	if !(iy0 <= iy1 && ix0 <= ix1) {
		return nil
	}
	ca := math.Cos(direction)
	sa := math.Sin(direction)
	seed0 := JSSeedTerm(seed)
	seed1 := JSSeedTerm(seed + 1.0)
	seed2 := JSSeedTerm(seed + 2.0)
	seed3 := JSSeedTerm(seed + 3.0)
	var out []float64
	has := false

	emitStroke := func(id int32, curIX, curIY float64) {
		px := (curIX + JSHashInt(id, seed0)*0.6) * spacing
		py := (curIY + JSHashInt(id, seed1)*0.6) * spacing
		sl := length * (0.65 + JSHashInt(id, seed3)*0.5)
		stepX := ca * sl / 4.0
		stepY := sa * sl / 4.0
		xx, yy := px, py
		x1, y1 := xx+stepX, yy+stepY
		x2, y2 := x1+stepX, y1+stepY
		x3, y3 := x2+stepX, y2+stepY
		x4, y4 := x3+stepX, y3+stepY
		if isFinite(xx) && isFinite(yy) && isFinite(x4) && isFinite(y4) {
			out = append(out,
				PathVerbMove, m[0]*xx+m[2]*yy+m[4], m[1]*xx+m[3]*yy+m[5],
				PathVerbLine, m[0]*x1+m[2]*y1+m[4], m[1]*x1+m[3]*y1+m[5],
				PathVerbLine, m[0]*x2+m[2]*y2+m[4], m[1]*x2+m[3]*y2+m[5],
				PathVerbLine, m[0]*x3+m[2]*y3+m[4], m[1]*x3+m[3]*y3+m[5],
				PathVerbLine, m[0]*x4+m[2]*y4+m[4], m[1]*x4+m[3]*y4+m[5],
			)
			has = true
		} else {
			if isFinite(xx) && isFinite(yy) {
				out = append(out, PathVerbMove, m[0]*xx+m[2]*yy+m[4], m[1]*xx+m[3]*yy+m[5])
				has = true
			}
			for i := 0; i < 4; i++ {
				xx += stepX
				yy += stepY
				if isFinite(xx) && isFinite(yy) {
					verb := PathVerbMove
					if has {
						verb = PathVerbLine
					}
					out = append(out, verb, m[0]*xx+m[2]*yy+m[4], m[1]*xx+m[3]*yy+m[5])
					has = true
				}
			}
		}
	}

	cell := 0
	clampedConstTone := JSMax(0.0, JSMin(1.0, tone))
	for iy := iy0; iy <= iy1; iy += 1.0 {
		iyTerm := JSInt32(iy) * 19349663
		for ix := ix0; ix <= ix1; ix += 1.0 {
			id := (JSInt32(ix) * 73856093) ^ iyTerm
			limit := clampedConstTone
			if tones != nil && cell < len(tones) {
				limit = JSMax(0.0, JSMin(1.0, tones[cell]))
			}
			cell++
			if JSHashInt(id, seed2) > limit {
				continue
			}
			emitStroke(id, ix, iy)
		}
	}
	return out
}

// HandHatchPath emits angled hand-drawn hatch strokes as PathVerb commands.
func HandHatchPath(bx, by, bw, bh, angle, gap, length, jitter, seed, flow, curve float64) []float64 {
	if !(gap > 0 && length > 0 &&
		isFinite(bx) && isFinite(by) && isFinite(bw) && isFinite(bh) &&
		isFinite(angle) && isFinite(jitter) && isFinite(seed) &&
		isFinite(flow) && isFinite(curve)) {
		return nil
	}
	r := NewMulberry32(seed)
	cx := bx + bw/2.0
	cy := by + bh/2.0
	rDiag := JSHypot(bw, bh) / 2.0
	ca := math.Cos(angle)
	sa := math.Sin(angle)
	seedTerm0 := JSSeedTerm(seed)
	seedTerm1 := JSSeedTerm(seed + 1.0)
	hasFlow := flow != 0.0
	hasCurve := curve != 0.0

	var out []float64
	for v := -rDiag; v <= rDiag; v += gap {
		for u := -rDiag; u <= rDiag; u += length * 1.7 {
			uu := u + (r.Next()-0.5)*jitter*2.0
			lLen := length * (0.5 + r.Next())
			x0 := cx + ca*uu - sa*v + (r.Next()-0.5)*jitter*0.6
			y0 := cy + sa*uu + ca*v + (r.Next()-0.5)*jitter*0.6
			a := angle
			if hasFlow {
				a += flow * (JSNoise1Fast(x0/240.0+7.0, seedTerm0) + JSNoise1Fast(y0/240.0+31.0, seedTerm1))
			}
			cb := math.Cos(a)
			sb := math.Sin(a)
			bend := curve * lLen * (r.Next() - 0.5) * 2.0
			out = append(out, PathVerbMove, x0, y0)
			if hasCurve {
				out = append(out, PathVerbQuad,
					x0+(cb*lLen)/2.0-sb*bend, y0+(sb*lLen)/2.0+cb*bend,
					x0+cb*lLen, y0+sb*lLen)
			} else {
				out = append(out, PathVerbLine, x0+cb*lLen, y0+sb*lLen)
			}
		}
	}
	return out
}

// GranulePathStride is the number of float64 values per granule path (move + 4 cubic quarters).
const GranulePathStride = 31

type granuleQuarter struct {
	c2, s2, u1, v1, u2, v2 float64
}

var granuleQuarters = func() [4]granuleQuarter {
	tau := 2.0 * math.Pi
	d := tau / 4.0
	k := (4.0 / 3.0) * math.Tan(d/4.0)
	var out [4]granuleQuarter
	t := 0.0
	for i := 0; i < 4; i++ {
		t2 := t + d
		c1, s1 := math.Cos(t), math.Sin(t)
		c2, s2 := math.Cos(t2), math.Sin(t2)
		out[i] = granuleQuarter{
			c2: c2, s2: s2,
			u1: c1 - k*s1, v1: s1 + k*c1,
			u2: c2 + k*s2, v2: s2 - k*c2,
		}
		t = t2
	}
	return out
}()

// GrainSpeck produces one grain speck rectangle (rx, ry, rw, rh).
func GrainSpeck(r *Mulberry32, x, y, w, h, size float64) (rx, ry, rw, rh float64) {
	return x + r.Next()*w, y + r.Next()*h, size * (0.4 + r.Next()), size * (0.4 + r.Next())
}

// GenerateGrainSpecks generates count grain specks as flat [rx, ry, rw, rh, ...].
func GenerateGrainSpecks(seed float64, count int, x, y, w, h, size float64) []float64 {
	if count <= 0 {
		return nil
	}
	out := make([]float64, 0, count*4)
	r := NewMulberry32(seed)
	for i := 0; i < count; i++ {
		rx, ry, rw, rh := GrainSpeck(&r, x, y, w, h, size)
		out = append(out, rx, ry, rw, rh)
	}
	return out
}

// GenerateGranules generates count wash granule cubic paths (GranulePathStride floats each).
func GenerateGranules(seed float64, count int, x, y, w, h float64) []float64 {
	if count <= 0 {
		return nil
	}
	out := make([]float64, count*GranulePathStride)
	r := NewMulberry32(seed)
	tau := 2.0 * math.Pi
	for i := 0; i < count; i++ {
		o := out[i*GranulePathStride : (i+1)*GranulePathStride]
		cx := x + r.Next()*w
		cy := y + r.Next()*h
		radius := 0.5 + r.Next()*2.5
		rx := radius * 1.3
		ry := radius
		rot := r.Next() * tau
		cr, sr := math.Cos(rot), math.Sin(rot)
		o[0] = PathVerbMove
		o[1] = cx + rx*cr
		o[2] = cy + rx*sr
		px := func(u, v float64) float64 { return cx + rx*u*cr - ry*v*sr }
		py := func(u, v float64) float64 { return cy + rx*u*sr + ry*v*cr }
		n := 3
		for _, q := range granuleQuarters {
			o[n] = PathVerbCubic
			o[n+1] = px(q.u1, q.v1)
			o[n+2] = py(q.u1, q.v1)
			o[n+3] = px(q.u2, q.v2)
			o[n+4] = py(q.u2, q.v2)
			o[n+5] = px(q.c2, q.s2)
			o[n+6] = py(q.c2, q.s2)
			n += 7
		}
	}
	return out
}

// SquiggleTextPath generates illegible handwriting rows of little arches as PathVerb commands.
func SquiggleTextPath(x, y, w, lines, seed, lineH, amp, gap float64) []float64 {
	if !(isFinite(x) && isFinite(y) && isFinite(w) && isFinite(lines) &&
		isFinite(seed) && isFinite(lineH) && isFinite(amp) && isFinite(gap)) {
		return nil
	}
	r := NewMulberry32(seed)
	var out []float64
	for l := 0.0; l < lines; l += 1.0 {
		px := x
		py := y + l*lineH
		endRatio := 0.9 + r.Next()*0.1
		if l == lines-1.0 {
			endRatio = 0.35 + r.Next()*0.5
		}
		end := x + w*endRatio
		for px < end {
			wl := 14.0 + r.Next()*40.0
			f := 0.6 + r.Next()*0.6
			out = append(out, PathVerbMove, px, py)
			for u := 2.0; u <= wl; u += 2.0 {
				r1 := r.Next()
				r2 := r.Next()
				arch := math.Abs(math.Sin(u*f+r1*0.3)) * amp * (0.5 + r2*0.8)
				out = append(out, PathVerbLine, px+u, py-arch)
			}
			nextPX := px + wl + amp*2.0*gap + r.Next()*8.0
			if !(nextPX > px) {
				break
			}
			px = nextPX
		}
	}
	return out
}

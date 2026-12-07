package marks

import "math"

var (
	glT = [8]float64{
		-0.9602898564975363, -0.7966664774136267, -0.525532409916329, -0.1834346424956498,
		0.1834346424956498, 0.525532409916329, 0.7966664774136267, 0.9602898564975363,
	}
	glW = [8]float64{
		0.1012285362903763, 0.2223810344533745, 0.3137066458778873, 0.362683783378362,
		0.362683783378362, 0.3137066458778873, 0.2223810344533745, 0.1012285362903763,
	}
)

const (
	lutSubdivs = 16
	pathOpsEps = 1e-12
)

type segKind uint8

const (
	segLine segKind = iota
	segQuad
	segCubic
)

type pathSeg struct {
	kind           segKind
	x0, y0         float64
	cx, cy         float64
	ax, ay, bx, by float64
	x1, y1         float64
	length         float64
	lut            [lutSubdivs + 1]float64
}

type contourSpan struct {
	start  int
	end    int
	length float64
	closed bool
}

func quadSpeed(x0, y0, cx, cy, x1, y1, t float64) float64 {
	u := 1.0 - t
	dx := 2.0*u*(cx-x0) + 2.0*t*(x1-cx)
	dy := 2.0*u*(cy-y0) + 2.0*t*(y1-cy)
	return JSHypot(dx, dy)
}

func cubicSpeed(x0, y0, ax, ay, bx, by, x1, y1, t float64) float64 {
	u := 1.0 - t
	dx := 3.0*u*u*(ax-x0) + 6.0*u*t*(bx-ax) + 3.0*t*t*(x1-bx)
	dy := 3.0*u*u*(ay-y0) + 6.0*u*t*(by-ay) + 3.0*t*t*(y1-by)
	return JSHypot(dx, dy)
}

func integrateQuad(x0, y0, cx, cy, x1, y1, t0, t1 float64) float64 {
	half := 0.5 * (t1 - t0)
	mid := 0.5 * (t0 + t1)
	sum := 0.0
	for i := 0; i < 8; i++ {
		sum += glW[i] * quadSpeed(x0, y0, cx, cy, x1, y1, mid+half*glT[i])
	}
	return half * sum
}

func integrateCubic(x0, y0, ax, ay, bx, by, x1, y1, t0, t1 float64) float64 {
	half := 0.5 * (t1 - t0)
	mid := 0.5 * (t0 + t1)
	sum := 0.0
	for i := 0; i < 8; i++ {
		sum += glW[i] * cubicSpeed(x0, y0, ax, ay, bx, by, x1, y1, mid+half*glT[i])
	}
	return half * sum
}

func makeQuadSeg(x0, y0, cx, cy, x1, y1 float64) pathSeg {
	var lut [lutSubdivs + 1]float64
	acc := 0.0
	for i := 1; i <= lutSubdivs; i++ {
		acc += integrateQuad(x0, y0, cx, cy, x1, y1, float64(i-1)/lutSubdivs, float64(i)/lutSubdivs)
		lut[i] = acc
	}
	return pathSeg{kind: segQuad, x0: x0, y0: y0, cx: cx, cy: cy, x1: x1, y1: y1, length: acc, lut: lut}
}

func makeCubicSeg(x0, y0, ax, ay, bx, by, x1, y1 float64) pathSeg {
	var lut [lutSubdivs + 1]float64
	acc := 0.0
	for i := 1; i <= lutSubdivs; i++ {
		acc += integrateCubic(x0, y0, ax, ay, bx, by, x1, y1, float64(i-1)/lutSubdivs, float64(i)/lutSubdivs)
		lut[i] = acc
	}
	return pathSeg{kind: segCubic, x0: x0, y0: y0, ax: ax, ay: ay, bx: bx, by: by, x1: x1, y1: y1, length: acc, lut: lut}
}

func extractContours(cmds []float64) ([]pathSeg, []contourSpan, float64, [2]float64, bool) {
	var segs []pathSeg
	var contours []contourSpan
	segStart := 0
	contourLen := 0.0
	totalLen := 0.0
	var x0, y0, sx, sy float64
	hasMove := false
	var firstPt [2]float64
	hasFirst := false

	finish := func(closed bool) {
		if len(segs) > segStart {
			contours = append(contours, contourSpan{start: segStart, end: len(segs), length: contourLen, closed: closed})
			totalLen += contourLen
			segStart = len(segs)
			contourLen = 0.0
		}
	}

	i := 0
	for i < len(cmds) {
		op := cmds[i]
		i++
		switch op {
		case PathVerbMove:
			if i+2 > len(cmds) {
				goto done
			}
			finish(false)
			x0, y0 = cmds[i], cmds[i+1]
			sx, sy = x0, y0
			i += 2
			hasMove = true
			if !hasFirst {
				firstPt = [2]float64{x0, y0}
				hasFirst = true
			}
		case PathVerbLine:
			if i+2 > len(cmds) {
				goto done
			}
			x1, y1 := cmds[i], cmds[i+1]
			i += 2
			if !hasMove {
				x0, y0, sx, sy = x1, y1, x1, y1
				hasMove = true
				if !hasFirst {
					firstPt = [2]float64{x0, y0}
					hasFirst = true
				}
			} else {
				l := JSHypot(x1-x0, y1-y0)
				if l > pathOpsEps {
					segs = append(segs, pathSeg{kind: segLine, x0: x0, y0: y0, x1: x1, y1: y1, length: l})
					contourLen += l
				}
				x0, y0 = x1, y1
			}
		case PathVerbQuad:
			if i+4 > len(cmds) {
				goto done
			}
			cx, cy, x1, y1 := cmds[i], cmds[i+1], cmds[i+2], cmds[i+3]
			i += 4
			if !hasMove {
				x0, y0, sx, sy = cx, cy, cx, cy
				hasMove = true
				if !hasFirst {
					firstPt = [2]float64{x0, y0}
					hasFirst = true
				}
			}
			seg := makeQuadSeg(x0, y0, cx, cy, x1, y1)
			if seg.length > pathOpsEps {
				segs = append(segs, seg)
				contourLen += seg.length
			}
			x0, y0 = x1, y1
		case PathVerbCubic:
			if i+6 > len(cmds) {
				goto done
			}
			ax, ay, bx, by, x1, y1 := cmds[i], cmds[i+1], cmds[i+2], cmds[i+3], cmds[i+4], cmds[i+5]
			i += 6
			if !hasMove {
				x0, y0, sx, sy = ax, ay, ax, ay
				hasMove = true
				if !hasFirst {
					firstPt = [2]float64{x0, y0}
					hasFirst = true
				}
			}
			seg := makeCubicSeg(x0, y0, ax, ay, bx, by, x1, y1)
			if seg.length > pathOpsEps {
				segs = append(segs, seg)
				contourLen += seg.length
			}
			x0, y0 = x1, y1
		case PathVerbClose:
			if hasMove {
				l := JSHypot(sx-x0, sy-y0)
				if l > pathOpsEps {
					segs = append(segs, pathSeg{kind: segLine, x0: x0, y0: y0, x1: sx, y1: sy, length: l})
					contourLen += l
				}
				x0, y0 = sx, sy
				finish(true)
			}
		default:
			goto done
		}
	}
done:
	finish(false)
	return segs, contours, totalLen, firstPt, hasFirst
}

func invertSegParam(seg *pathSeg, dist float64) float64 {
	if dist <= 0.0 {
		return 0.0
	}
	if dist >= seg.length {
		return 1.0
	}
	if seg.kind == segLine {
		return dist / seg.length
	}
	loIdx, hiIdx := 0, lutSubdivs
	for loIdx+1 < hiIdx {
		mid := (loIdx + hiIdx) >> 1
		if seg.lut[mid] <= dist {
			loIdx = mid
		} else {
			hiIdx = mid
		}
	}
	sLo, sHi := seg.lut[loIdx], seg.lut[loIdx+1]
	tStart := float64(loIdx) / lutSubdivs
	tEnd := float64(loIdx+1) / lutSubdivs
	lo, hi := tStart, tEnd
	t := 0.5 * (tStart + tEnd)
	if sHi > sLo {
		t = tStart + ((dist-sLo)/(sHi-sLo))*(tEnd-tStart)
	}
	for iter := 0; iter < 8; iter++ {
		var subArc, d float64
		if seg.kind == segQuad {
			subArc = sLo + integrateQuad(seg.x0, seg.y0, seg.cx, seg.cy, seg.x1, seg.y1, tStart, t)
			d = quadSpeed(seg.x0, seg.y0, seg.cx, seg.cy, seg.x1, seg.y1, t)
		} else {
			subArc = sLo + integrateCubic(seg.x0, seg.y0, seg.ax, seg.ay, seg.bx, seg.by, seg.x1, seg.y1, tStart, t)
			d = cubicSpeed(seg.x0, seg.y0, seg.ax, seg.ay, seg.bx, seg.by, seg.x1, seg.y1, t)
		}
		err := subArc - dist
		if math.Abs(err) <= 1e-10 {
			break
		}
		if err < 0.0 {
			lo = t
		} else {
			hi = t
		}
		next := 0.5 * (lo + hi)
		if d > pathOpsEps {
			cand := t - err/d
			if cand > lo && cand < hi {
				next = cand
			}
		}
		t = next
	}
	return t
}

func evalSegPoint(seg *pathSeg, t float64) (float64, float64) {
	u := 1.0 - t
	switch seg.kind {
	case segLine:
		return seg.x0 + (seg.x1-seg.x0)*t, seg.y0 + (seg.y1-seg.y0)*t
	case segQuad:
		return u*u*seg.x0 + 2.0*u*t*seg.cx + t*t*seg.x1, u*u*seg.y0 + 2.0*u*t*seg.cy + t*t*seg.y1
	default:
		return u*u*u*seg.x0 + 3.0*u*u*t*seg.ax + 3.0*u*t*t*seg.bx + t*t*t*seg.x1,
			u*u*u*seg.y0 + 3.0*u*u*t*seg.ay + 3.0*u*t*t*seg.by + t*t*t*seg.y1
	}
}

func evalSegDeriv(seg *pathSeg, t float64) (float64, float64) {
	u := 1.0 - t
	switch seg.kind {
	case segLine:
		return seg.x1 - seg.x0, seg.y1 - seg.y0
	case segQuad:
		return 2.0*u*(seg.cx-seg.x0) + 2.0*t*(seg.x1-seg.cx), 2.0*u*(seg.cy-seg.y0) + 2.0*t*(seg.y1-seg.cy)
	default:
		return 3.0*u*u*(seg.ax-seg.x0) + 6.0*u*t*(seg.bx-seg.ax) + 3.0*t*t*(seg.x1-seg.bx),
			3.0*u*u*(seg.ay-seg.y0) + 6.0*u*t*(seg.by-seg.ay) + 3.0*t*t*(seg.y1-seg.by)
	}
}

func evalSegTangent(seg *pathSeg, t float64) (float64, float64) {
	dx, dy := evalSegDeriv(seg, t)
	mag := JSHypot(dx, dy)
	if mag <= pathOpsEps {
		probe := JSMax(0.0, t-1e-4)
		if t < 0.5 {
			probe = JSMin(1.0, t+1e-4)
		}
		dx, dy = evalSegDeriv(seg, probe)
		mag = JSHypot(dx, dy)
	}
	if mag <= pathOpsEps {
		dx, dy = seg.x1-seg.x0, seg.y1-seg.y0
		mag = JSHypot(dx, dy)
	}
	if mag > pathOpsEps {
		return dx / mag, dy / mag
	}
	return 1.0, 0.0
}

func locateAtDist(segs []pathSeg, contours []contourSpan, dist float64) (*pathSeg, float64) {
	acc := 0.0
	last := &segs[0]
	for _, c := range contours {
		for i := c.start; i < c.end; i++ {
			seg := &segs[i]
			last = seg
			if acc+seg.length >= dist {
				return seg, JSMax(0.0, dist-acc)
			}
			acc += seg.length
		}
	}
	return last, last.length
}

func emitSubSeg(out []float64, seg *pathSeg, t0, t1 float64) []float64 {
	if t1 <= t0+pathOpsEps {
		return out
	}
	switch seg.kind {
	case segLine:
		return append(out, PathVerbLine, seg.x0+(seg.x1-seg.x0)*t1, seg.y0+(seg.y1-seg.y0)*t1)
	case segQuad:
		ax := seg.x0 + (seg.cx-seg.x0)*t1
		ay := seg.y0 + (seg.cy-seg.y0)*t1
		bx := seg.cx + (seg.x1-seg.cx)*t1
		by := seg.cy + (seg.y1-seg.cy)*t1
		ex := ax + (bx-ax)*t1
		ey := ay + (by-ay)*t1
		if t0 <= pathOpsEps {
			return append(out, PathVerbQuad, ax, ay, ex, ey)
		}
		u := t0 / t1
		return append(out, PathVerbQuad, ax+(ex-ax)*u, ay+(ey-ay)*u, ex, ey)
	default:
		p01x := seg.x0 + (seg.ax-seg.x0)*t1
		p01y := seg.y0 + (seg.ay-seg.y0)*t1
		p12x := seg.ax + (seg.bx-seg.ax)*t1
		p12y := seg.ay + (seg.by-seg.ay)*t1
		p23x := seg.bx + (seg.x1-seg.bx)*t1
		p23y := seg.by + (seg.y1-seg.by)*t1
		p012x := p01x + (p12x-p01x)*t1
		p012y := p01y + (p12y-p01y)*t1
		p123x := p12x + (p23x-p12x)*t1
		p123y := p12y + (p23y-p12y)*t1
		l3x := p012x + (p123x-p012x)*t1
		l3y := p012y + (p123y-p012y)*t1
		if t0 <= pathOpsEps {
			return append(out, PathVerbCubic, p01x, p01y, p012x, p012y, l3x, l3y)
		}
		u := t0 / t1
		q12x := p01x + (p012x-p01x)*u
		q12y := p01y + (p012y-p01y)*u
		q23x := p012x + (l3x-p012x)*u
		q23y := p012y + (l3y-p012y)*u
		q123x := q12x + (q23x-q12x)*u
		q123y := q12y + (q23y-q12y)*u
		return append(out, PathVerbCubic, q123x, q123y, q23x, q23y, l3x, l3y)
	}
}

// PathLength returns total arc length of PathVerb commands across all contours.
func PathLength(cmds []float64) float64 {
	_, _, totalLen, _, _ := extractContours(cmds)
	return totalLen
}

// PathPointAt returns (x, y) at arc-length fraction u in [0, 1].
func PathPointAt(cmds []float64, u float64) (float64, float64) {
	segs, contours, totalLen, firstPt, hasFirst := extractContours(cmds)
	if totalLen <= pathOpsEps {
		if hasFirst {
			return firstPt[0], firstPt[1]
		}
		return 0, 0
	}
	clamped := JSMax(0.0, JSMin(1.0, u))
	seg, localDist := locateAtDist(segs, contours, clamped*totalLen)
	return evalSegPoint(seg, invertSegParam(seg, localDist))
}

// PathTangentAt returns normalized unit tangent (tx, ty) at arc-length fraction u in [0, 1].
func PathTangentAt(cmds []float64, u float64) (float64, float64) {
	segs, contours, totalLen, _, _ := extractContours(cmds)
	if totalLen <= pathOpsEps {
		return 1.0, 0.0
	}
	clamped := JSMax(0.0, JSMin(1.0, u))
	seg, localDist := locateAtDist(segs, contours, clamped*totalLen)
	return evalSegTangent(seg, invertSegParam(seg, localDist))
}

// TrimPath extracts the arc-length sub-path of cmds between fractions start and end in [0, 1].
func TrimPath(cmds []float64, start, end float64) []float64 {
	s0 := JSMax(0.0, JSMin(1.0, start))
	s1 := JSMax(0.0, JSMin(1.0, end))
	if s1 <= s0 {
		return nil
	}
	segs, contours, totalLen, _, _ := extractContours(cmds)
	if totalLen <= pathOpsEps {
		return nil
	}
	dStart := s0 * totalLen
	dEnd := s1 * totalLen
	acc := 0.0
	var out []float64

	for _, c := range contours {
		cStart := acc
		cEnd := acc + c.length
		if cEnd <= dStart+pathOpsEps || cStart >= dEnd-pathOpsEps {
			acc = cEnd
			continue
		}
		whole := dStart <= cStart+pathOpsEps && dEnd >= cEnd-pathOpsEps
		started := false
		for i := c.start; i < c.end; i++ {
			seg := &segs[i]
			segStart := acc
			segEnd := acc + seg.length
			acc = segEnd
			if segEnd <= dStart+pathOpsEps || segStart >= dEnd-pathOpsEps {
				continue
			}
			t0 := invertSegParam(seg, JSMax(0.0, dStart-segStart))
			t1 := invertSegParam(seg, JSMin(seg.length, dEnd-segStart))
			if !started {
				mx, my := evalSegPoint(seg, t0)
				out = append(out, PathVerbMove, mx, my)
				started = true
			}
			out = emitSubSeg(out, seg, t0, t1)
		}
		if whole && c.closed && started {
			out = append(out, PathVerbClose)
		}
	}
	return out
}

func sampleContours(segs []pathSeg, contours []contourSpan, n int) ([][2]float64, []bool) {
	pts := make([][2]float64, 0, len(contours)*n)
	closed := make([]bool, 0, len(contours))
	for _, c := range contours {
		closed = append(closed, c.closed)
		denom := n - 1
		if c.closed {
			denom = n
		}
		cSegs := segs[c.start:c.end]
		for k := 0; k < n; k++ {
			target := 0.0
			if denom > 0 {
				target = (float64(k) / float64(denom)) * c.length
			}
			acc := 0.0
			seg := &cSegs[0]
			local := 0.0
			for j := range cSegs {
				seg = &cSegs[j]
				if acc+seg.length >= target || j == len(cSegs)-1 {
					local = JSMax(0.0, JSMin(seg.length, target-acc))
					break
				}
				acc += seg.length
			}
			px, py := evalSegPoint(seg, invertSegParam(seg, local))
			pts = append(pts, [2]float64{px, py})
		}
	}
	return pts, closed
}

func signedArea(pts [][2]float64) float64 {
	area := 0.0
	n := len(pts)
	for i := 0; i < n; i++ {
		a := pts[i]
		b := pts[(i+1)%n]
		area += a[0]*b[1] - b[0]*a[1]
	}
	return 0.5 * area
}

func centroidPts(pts [][2]float64) [2]float64 {
	if len(pts) == 0 {
		return [2]float64{}
	}
	sx, sy := 0.0, 0.0
	for _, p := range pts {
		sx += p[0]
		sy += p[1]
	}
	n := float64(len(pts))
	return [2]float64{sx / n, sy / n}
}

func alignContourB(ptsA, ptsB [][2]float64, closed bool) [][2]float64 {
	n := len(ptsA)
	out := make([][2]float64, 0, n)
	if closed {
		reversed := signedArea(ptsA)*signedArea(ptsB) < 0.0
		getB := func(idx int) [2]float64 {
			if reversed {
				return ptsB[n-1-idx]
			}
			return ptsB[idx]
		}
		bestShift := 0
		bestCost := math.Inf(1)
		for shift := 0; shift < n; shift++ {
			cost := 0.0
			for k, a := range ptsA {
				b := getB((k + shift) % n)
				dx, dy := a[0]-b[0], a[1]-b[1]
				cost += dx*dx + dy*dy
			}
			if cost < bestCost {
				bestCost = cost
				bestShift = shift
			}
		}
		for k := 0; k < n; k++ {
			out = append(out, getB((k+bestShift)%n))
		}
		return out
	}

	fwd, rev := 0.0, 0.0
	for k := 0; k < n; k++ {
		a := ptsA[k]
		bf := ptsB[k]
		br := ptsB[n-1-k]
		dxf, dyf := a[0]-bf[0], a[1]-bf[1]
		dxr, dyr := a[0]-br[0], a[1]-br[1]
		fwd += dxf*dxf + dyf*dyf
		rev += dxr*dxr + dyr*dyr
	}
	if rev < fwd {
		for k := 0; k < n; k++ {
			out = append(out, ptsB[n-1-k])
		}
		return out
	}
	return append(out, ptsB...)
}

// LerpPath smoothly morphs aCmds into bCmds at factor t using uniform arc-length resampling.
func LerpPath(aCmds, bCmds []float64, t float64, samples int) []float64 {
	if samples < 2 || !isFinite(t) {
		return nil
	}
	if t == 0.0 {
		out := make([]float64, len(aCmds))
		copy(out, aCmds)
		return out
	}
	if t == 1.0 {
		out := make([]float64, len(bCmds))
		copy(out, bCmds)
		return out
	}
	segsA, contA, _, _, _ := extractContours(aCmds)
	ptsA, closedA := sampleContours(segsA, contA, samples)

	segsB, contB, _, _, _ := extractContours(bCmds)
	ptsB, closedB := sampleContours(segsB, contB, samples)

	count := len(closedA)
	if len(closedB) > count {
		count = len(closedB)
	}
	if count == 0 {
		return nil
	}

	var out []float64
	for idx := 0; idx < count; idx++ {
		hasA := idx < len(closedA)
		hasB := idx < len(closedB)
		var closed bool
		var sliceA, rawB [][2]float64
		if hasA && hasB {
			closed = closedA[idx] || closedB[idx]
			sliceA = ptsA[idx*samples : (idx+1)*samples]
			rawB = ptsB[idx*samples : (idx+1)*samples]
		} else if hasA {
			closed = closedA[idx]
			sliceA = ptsA[idx*samples : (idx+1)*samples]
			c := centroidPts(sliceA)
			rawB = make([][2]float64, samples)
			for k := range rawB {
				rawB[k] = c
			}
		} else {
			closed = closedB[idx]
			rawB = ptsB[idx*samples : (idx+1)*samples]
			c := centroidPts(rawB)
			sliceA = make([][2]float64, samples)
			for k := range sliceA {
				sliceA[k] = c
			}
		}
		rotB := alignContourB(sliceA, rawB, closed)
		for k, pa := range sliceA {
			pb := rotB[k]
			verb := PathVerbLine
			if k == 0 {
				verb = PathVerbMove
			}
			out = append(out, verb, pa[0]+(pb[0]-pa[0])*t, pa[1]+(pb[1]-pa[1])*t)
		}
		if closed {
			out = append(out, PathVerbClose)
		}
	}
	return out
}

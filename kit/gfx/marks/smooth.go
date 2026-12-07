package marks

import "math"

// SmoothPts performs Catmull-Rom interpolation through n (x, y) pairs in flat slice pts,
// preserving sharp corners exceeding angle corner (radians).
func SmoothPts(pts []float64, n int, closed bool, step, corner float64, out [][2]float64) [][2]float64 {
	out = out[:0]
	if n <= 0 || len(pts) < 2*n || !(step > 0 && isFinite(step)) {
		return out
	}
	tau := math.Pi * 2.0
	if n < 2 {
		for i := 0; i < n; i++ {
			out = append(out, [2]float64{pts[2*i], pts[2*i+1]})
		}
		return out
	}
	getPt := func(i int) [2]float64 {
		var j int
		if closed {
			j = ((i % n) + n) % n
		} else {
			j = i
			if j < 0 {
				j = 0
			} else if j >= n {
				j = n - 1
			}
		}
		return [2]float64{pts[2*j], pts[2*j+1]}
	}
	sharp := make([]bool, n)
	for i := 0; i < n; i++ {
		if !closed && (i == 0 || i == n-1) {
			sharp[i] = true
			continue
		}
		a := getPt(i - 1)
		b := getPt(i)
		d := getPt(i + 1)
		t := math.Abs(math.Atan2(d[1]-b[1], d[0]-b[0]) - math.Atan2(b[1]-a[1], b[0]-a[0]))
		if t > math.Pi {
			t = tau - t
		}
		sharp[i] = t > corner
	}
	segs := n - 1
	if closed {
		segs = n
	}
	for i := 0; i < segs; i++ {
		p1 := getPt(i)
		p2 := getPt(i + 1)
		c1 := sharp[i%n]
		c2 := sharp[(i+1)%n]
		var p0, p3 [2]float64
		if c1 {
			p0 = [2]float64{2.0*p1[0] - p2[0], 2.0*p1[1] - p2[1]}
		} else {
			p0 = getPt(i - 1)
		}
		if c2 {
			p3 = [2]float64{2.0*p2[0] - p1[0], 2.0*p2[1] - p1[1]}
		} else {
			p3 = getPt(i + 2)
		}
		m := int(JSMax(1.0, JSRound(JSHypot(p2[0]-p1[0], p2[1]-p1[1])/step)))
		for k := 0; k < m; k++ {
			t := float64(k) / float64(m)
			t2 := t * t
			t3 := t2 * t
			x := 0.5 * (2.0*p1[0] + (p2[0]-p0[0])*t + (2.0*p0[0]-5.0*p1[0]+4.0*p2[0]-p3[0])*t2 + (3.0*p1[0]-p0[0]-3.0*p2[0]+p3[0])*t3)
			y := 0.5 * (2.0*p1[1] + (p2[1]-p0[1])*t + (2.0*p0[1]-5.0*p1[1]+4.0*p2[1]-p3[1])*t2 + (3.0*p1[1]-p0[1]-3.0*p2[1]+p3[1])*t3)
			out = append(out, [2]float64{x, y})
		}
	}
	if !closed {
		out = append(out, [2]float64{pts[2*(n-1)], pts[2*(n-1)+1]})
	}
	return out
}

// SmoothPtsFlat writes Catmull-Rom interpolated points as flat [x0, y0, x1, y1, ...].
func SmoothPtsFlat(pts []float64, n int, closed bool, step, corner float64) []float64 {
	q := SmoothPts(pts, n, closed, step, corner, nil)
	out := make([]float64, 0, len(q)*2)
	for _, p := range q {
		out = append(out, p[0], p[1])
	}
	return out
}

// CurvePath produces a PathVerb command stream for Catmull-Rom interpolation (step=3).
func CurvePath(pts []float64, n int, closed bool, corner float64) []float64 {
	q := SmoothPts(pts, n, closed, 3.0, corner, nil)
	if len(q) == 0 {
		return nil
	}
	out := make([]float64, 0, len(q)*3+1)
	for i, p := range q {
		verb := PathVerbLine
		if i == 0 {
			verb = PathVerbMove
		}
		out = append(out, verb, p[0], p[1])
	}
	if closed {
		out = append(out, PathVerbClose)
	}
	return out
}

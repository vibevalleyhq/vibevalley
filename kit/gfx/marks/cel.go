package marks

import "math"

// DollyCelMark is one emitted cel ink/pencil segment.
type DollyCelMark struct {
	X0, Y0, X1, Y1 float64
	LW             float64
	Alpha          float64
	R, G, B, A     float64
	SetStroke      bool
}

// DollyCelSummary summarizes final brush state after DrawCel.
type DollyCelSummary struct {
	FinalLW        float64
	FinalAlpha     float64
	FinalR         float64
	FinalG         float64
	FinalB         float64
	FinalA         float64
	FinalSetStroke bool
}

// CompileCelStroke resamples a stroke into uniform-arc-length 6-float records [x, y, tx, ty, u, w].
func CompileCelStroke(pts []float64, n int, closed bool, corner, width float64, keys []float64, nk int, out []float64) ([]float64, int) {
	q := SmoothPts(pts, n, closed, 1.2, corner, nil)
	if len(q) == 0 {
		return out, 0
	}
	if closed {
		q = append(q, q[0])
	}
	qCount := len(q)
	lengths := make([]float64, qCount)
	for i := 1; i < qCount; i++ {
		lengths[i] = lengths[i-1] + JSHypot(q[i][0]-q[i-1][0], q[i][1]-q[i-1][1])
	}
	totalLen := lengths[qCount-1]
	ns := int(JSMax(2.0, math.Ceil(totalLen/1.3)))
	base := len(out)
	out = append(out, make([]float64, (ns+1)*6)...)
	lo := 1
	maxLo := qCount - 1
	for i := 0; i <= ns; i++ {
		u := float64(i) / float64(ns)
		d := JSMax(0.0, JSMin(1.0, u)) * totalLen
		for lo < maxLo && lengths[lo] < d {
			lo++
		}
		a := q[lo-1]
		b := q[lo]
		seg := lengths[lo] - lengths[lo-1]
		t := 0.0
		if seg != 0.0 {
			t = (d - lengths[lo-1]) / seg
		}
		w := 1.0
		if nk > 0 && len(keys) >= 2*nk {
			if u <= keys[0] {
				w = keys[1]
			} else {
				w = keys[2*(nk-1)+1]
				for k := 1; k < nk; k++ {
					if u <= keys[2*k] {
						a0, a1 := keys[2*(k-1)], keys[2*(k-1)+1]
						b0, b1 := keys[2*k], keys[2*k+1]
						w = a1 + (b1-a1)*((u-a0)/(b0-a0))
						break
					}
				}
			}
		}
		tx, ty := 1.0, 0.0
		if seg != 0.0 {
			tx = (b[0] - a[0]) / seg
			ty = (b[1] - a[1]) / seg
		}
		r := out[base+i*6 : base+i*6+6]
		r[0] = a[0] + (b[0]-a[0])*t
		r[1] = a[1] + (b[1]-a[1])*t
		r[2] = tx
		r[3] = ty
		r[4] = u
		r[5] = width * w
	}
	return out, ns + 1
}

// CelStrokeInput describes one raw stroke for CompileCel.
type CelStrokeInput struct {
	Closed    bool
	Corner    float64
	Width     float64
	Seed      float64
	Opacity   float64
	ColorFlag int // 1 = explicit stroke RGBA, 0 = use draw color, -1 = inherit
	RGBA      [4]float64
	Pts       []float64 // flat [x, y, ...]
	Keys      []float64 // flat [u, weight, ...]
}

// CompileCel compiles structured cel strokes into the packed cel float stream for DrawCel.
func CompileCel(strokes []CelStrokeInput) []float64 {
	out := make([]float64, 0, 1+len(strokes)*64)
	out = append(out, float64(len(strokes)))
	for _, st := range strokes {
		headIdx := len(out)
		out = append(out, 0, st.Seed, st.Width, st.Opacity, float64(st.ColorFlag), st.RGBA[0], st.RGBA[1], st.RGBA[2], st.RGBA[3])
		var m int
		out, m = CompileCelStroke(st.Pts, len(st.Pts)/2, st.Closed, st.Corner, st.Width, st.Keys, len(st.Keys)/2, out)
		out[headIdx] = float64(m)
	}
	return out
}

// DrawCelOptions configures DrawCel execution.
type DrawCelOptions struct {
	Pencil    bool
	Opacity   float64
	ColorOK   bool
	Color     [4]float64
	InitLW    float64
	InitAlpha float64
	InitColor [4]float64
}

// DrawCel evaluates a compiled cel buffer under affine transform m[0..6].
func DrawCel(compiled []float64, opts DrawCelOptions, m [6]float64) ([]DollyCelMark, DollyCelSummary) {
	if len(compiled) == 0 {
		return nil, DollyCelSummary{
			FinalLW: opts.InitLW, FinalAlpha: opts.InitAlpha,
			FinalR: opts.InitColor[0], FinalG: opts.InitColor[1], FinalB: opts.InitColor[2], FinalA: opts.InitColor[3],
		}
	}
	inherited := opts.InitAlpha * opts.Opacity
	nStrokes := int(compiled[0])
	curLW := opts.InitLW
	curAlpha := opts.InitAlpha
	cr, cg, cb, ca := opts.InitColor[0], opts.InitColor[1], opts.InitColor[2], opts.InitColor[3]
	strokeSet := false

	var marks []DollyCelMark
	k := 1
	for s := 0; s < nStrokes && k+9 <= len(compiled); s++ {
		sampleCount := int(compiled[k])
		seed := compiled[k+1]
		seedTerm := JSSeedTerm(seed)
		width := compiled[k+2]
		sOpacity := compiled[k+3]
		flag := int(compiled[k+4])
		if flag == 1 {
			cr, cg, cb, ca = compiled[k+5], compiled[k+6], compiled[k+7], compiled[k+8]
			strokeSet = true
		} else if flag == 0 && opts.ColorOK {
			cr, cg, cb, ca = opts.Color[0], opts.Color[1], opts.Color[2], opts.Color[3]
			strokeSet = true
		}
		sStart := k + 9
		k += 9 + sampleCount*6
		if sampleCount < 2 || k > len(compiled) {
			continue
		}
		passes := 1
		if opts.Pencil {
			passes = 3
		}
		alphaBase := inherited * sOpacity
		for pass := 0; pass < passes; pass++ {
			spread := 0.0
			if opts.Pencil {
				spread = float64(pass-1) * width * 0.30
			}
			passOff := float64(pass * 11)
			point := func(off int) (float64, float64) {
				u := compiled[off+4]
				drift := (JSNoise1Fast(u*5.0+passOff, seedTerm)*0.20 + spread) * math.Sin(math.Pi*u)
				return compiled[off] - compiled[off+3]*drift, compiled[off+1] + compiled[off+2]*drift
			}
			lastIdx := -1
			var lastDX, lastDY float64
			lastFinite := false
			for i := 1; i < sampleCount; i++ {
				aOff := sStart + (i-1)*6
				bOff := sStart + i*6
				tooth := JSHashFast(float64(i*3+pass), seedTerm)
				if opts.Pencil && tooth < 0.08+0.10*(1.0-JSMin(1.0, compiled[bOff+5]/width)) {
					continue
				}
				pressure := JSMax(0.04, (compiled[aOff+5]+compiled[bOff+5])/2.0)
				lw := pressure
				if opts.Pencil {
					lw = JSMax(0.18, pressure*0.40)
				}
				if lw > 0.0 && isFinite(lw) {
					curLW = lw
				}
				alpha := alphaBase * 0.90
				if opts.Pencil {
					alpha = alphaBase * (0.34 + tooth*0.30)
				}
				if alpha >= 0.0 && alpha <= 1.0 {
					curAlpha = alpha
				}
				var x0Dev, y0Dev float64
				var p0Finite bool
				if lastIdx == i-1 {
					x0Dev, y0Dev, p0Finite = lastDX, lastDY, lastFinite
				} else {
					x0, y0 := point(aOff)
					p0Finite = isFinite(x0) && isFinite(y0)
					if p0Finite {
						x0Dev = m[0]*x0 + m[2]*y0 + m[4]
						y0Dev = m[1]*x0 + m[3]*y0 + m[5]
					}
				}
				x1, y1 := point(bOff)
				p1Finite := isFinite(x1) && isFinite(y1)
				var x1Dev, y1Dev float64
				if p1Finite {
					x1Dev = m[0]*x1 + m[2]*y1 + m[4]
					y1Dev = m[1]*x1 + m[3]*y1 + m[5]
				}
				lastIdx = i
				lastDX, lastDY, lastFinite = x1Dev, y1Dev, p1Finite
				if !(p0Finite && p1Finite) {
					continue
				}
				marks = append(marks, DollyCelMark{
					X0: x0Dev, Y0: y0Dev, X1: x1Dev, Y1: y1Dev,
					LW: curLW, Alpha: curAlpha,
					R: cr, G: cg, B: cb, A: ca,
					SetStroke: strokeSet,
				})
			}
		}
	}
	return marks, DollyCelSummary{
		FinalLW: curLW, FinalAlpha: curAlpha,
		FinalR: cr, FinalG: cg, FinalB: cb, FinalA: ca, FinalSetStroke: strokeSet,
	}
}

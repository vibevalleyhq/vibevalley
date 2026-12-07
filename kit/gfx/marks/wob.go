package marks

import "math"

// DollyWobMark represents one pressure-modulated hand-drawn line segment.
type DollyWobMark struct {
	X0, Y0, X1, Y1, LW float64
}

// WobParams specifies hand-drawn wandering line evaluation parameters.
type WobParams struct {
	Pressure  float64
	Amp       float64
	Seed      float64
	Close     bool
	Smooth    bool
	Step      float64
	Corner    float64
	Freq      float64
	LineWidth float64
	Pts       []float64 // flat [x0, y0, x1, y1, ...]
}

// WobResult holds the evaluated path commands (non-pressure) or marks (pressure).
type WobResult struct {
	FinalLW    float64
	IsPressure bool
	Cmds       []float64
	Marks      []DollyWobMark
}

// Wob evaluates core.js wob hand-drawn wandering line geometry under affine transform m[0..6].
func Wob(p WobParams, m [6]float64, initLW float64) WobResult {
	np := len(p.Pts) / 2
	if np < 2 {
		return WobResult{FinalLW: initLW}
	}
	tau := math.Pi * 2.0
	var q [][2]float64
	if p.Smooth {
		q = SmoothPts(p.Pts, np, p.Close, p.Step, p.Corner, nil)
	} else {
		q = make([][2]float64, np)
		for i := 0; i < np; i++ {
			q[i] = [2]float64{p.Pts[2*i], p.Pts[2*i+1]}
		}
	}
	n := len(q)
	if n == 0 {
		return WobResult{FinalLW: initLW}
	}
	s := make([]float64, n)
	for i := 1; i < n; i++ {
		s[i] = s[i-1] + JSHypot(q[i][0]-q[i-1][0], q[i][1]-q[i-1][1])
	}
	totalLen := s[n-1]
	if p.Close {
		totalLen += JSHypot(q[0][0]-q[n-1][0], q[0][1]-q[n-1][1])
	}
	rng := NewJSRng(p.Seed)
	ph := [4]float64{rng.Next() * tau, rng.Next() * tau, rng.Next() * tau, rng.Next() * 100.0}
	k1 := 0.0
	if p.Close {
		k1 = JSMax(2.0, JSRound(totalLen/140.0*p.Freq))
	}
	k2 := k1*2.0 + 1.0
	k3 := k2*2.0 + 1.0
	sc := p.Freq / 90.0
	seedTerm0 := JSSeedTerm(p.Seed)
	seedTerm7 := JSSeedTerm(p.Seed + 7.0)

	outPts := make([][2]float64, n)
	for i := 0; i < n; i++ {
		var a, b [2]float64
		if i > 0 {
			a = q[i-1]
		} else if p.Close {
			a = q[n-1]
		} else {
			a = q[0]
		}
		if i < n-1 {
			b = q[i+1]
		} else if p.Close {
			b = q[0]
		} else {
			b = q[n-1]
		}
		nx := a[1] - b[1]
		ny := b[0] - a[0]
		l0 := JSHypot(nx, ny)
		l := l0
		if l0 == 0.0 || math.IsNaN(l0) {
			l = 1.0
		}
		si := s[i]
		var d float64
		if p.Close {
			d = p.Amp * (0.42*math.Sin(k1*tau*si/totalLen+ph[0]) +
				0.26*math.Sin(k2*tau*si/totalLen+ph[1]) +
				0.14*math.Sin(k3*tau*si/totalLen+ph[2]))
		} else {
			d = p.Amp * (0.55*JSNoise1Fast(si*sc+ph[3], seedTerm0) +
				0.28*JSNoise1Fast(si*sc*2.6+ph[3]*3.0, seedTerm7))
		}
		outPts[i] = [2]float64{q[i][0] + nx/l*d, q[i][1] + ny/l*d}
	}

	dev := func(pt [2]float64) (float64, float64) {
		return m[0]*pt[0] + m[2]*pt[1] + m[4], m[1]*pt[0] + m[3]*pt[1] + m[5]
	}

	if p.Pressure == 0.0 || math.IsNaN(p.Pressure) {
		cmds := make([]float64, 0, 3*n+1)
		has := false
		for _, pt := range outPts {
			if isFinite(pt[0]) && isFinite(pt[1]) {
				dx, dy := dev(pt)
				verb := PathVerbMove
				if has {
					verb = PathVerbLine
				}
				cmds = append(cmds, verb, dx, dy)
				has = true
			}
		}
		if p.Close && has {
			cmds = append(cmds, PathVerbClose)
		}
		return WobResult{FinalLW: initLW, IsPressure: false, Cmds: cmds}
	}

	tl := JSMax(1.0, JSMin(totalLen*0.3, p.LineWidth*9.0))
	curLW := initLW
	wid := func(idx int) float64 {
		si := s[idx]
		e := 1.0
		if !p.Close {
			e = JSMin(JSMin(1.0, si/tl), (totalLen-si)/tl)
		}
		return JSMax(0.5,
			p.LineWidth*(1.0-p.Pressure*0.55*(1.0-math.Sin(e*math.Pi/2.0)))*
				(1.0+p.Pressure*0.22*math.Sin(si/55.0+ph[1])+p.Pressure*0.1*math.Sin(si/17.0+ph[2])))
	}
	prevWid := wid(0)
	prevFinite := isFinite(outPts[0][0]) && isFinite(outPts[0][1])
	var prevDevX, prevDevY float64
	if prevFinite {
		prevDevX, prevDevY = dev(outPts[0])
	}
	count := n
	if p.Close {
		count++
	}
	marks := make([]DollyWobMark, 0, count)
	for i := 1; i < count; i++ {
		idx := i
		if idx >= n {
			idx = 0
		}
		b := outPts[idx]
		bWid := wid(idx)
		lw := (prevWid + bWid) / 2.0
		if lw > 0.0 && isFinite(lw) {
			curLW = lw
		}
		bFinite := isFinite(b[0]) && isFinite(b[1])
		var bDevX, bDevY float64
		if bFinite {
			bDevX, bDevY = dev(b)
		}
		if prevFinite && bFinite {
			marks = append(marks, DollyWobMark{
				X0: prevDevX, Y0: prevDevY, X1: bDevX, Y1: bDevY, LW: curLW,
			})
		}
		prevWid = bWid
		prevFinite = bFinite
		prevDevX, prevDevY = bDevX, bDevY
	}
	return WobResult{FinalLW: curLW, IsPressure: true, Marks: marks}
}

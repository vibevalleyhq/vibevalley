package style

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

const (
	PathVerbMove  float64 = 1.0
	PathVerbLine  float64 = 2.0
	PathVerbQuad  float64 = 3.0
	PathVerbCubic float64 = 4.0
	PathVerbClose float64 = 5.0
)

// Numbers extracts floating-point numbers from an SVG list attribute.
func Numbers(s string) []float64 {
	var out []float64
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		if v, err := strconv.ParseFloat(cur.String(), 64); err == nil {
			out = append(out, v)
		}
		cur.Reset()
	}
	for _, ch := range s {
		txt := cur.String()
		if unicode.IsDigit(ch) || ch == '.' || ((ch == 'e' || ch == 'E') && len(txt) > 0) {
			if ch == '.' && strings.ContainsRune(txt, '.') && !strings.ContainsAny(txt, "eE") {
				flush()
			}
			cur.WriteRune(ch)
		} else if ch == '-' || ch == '+' {
			if strings.HasSuffix(txt, "e") || strings.HasSuffix(txt, "E") {
				cur.WriteRune(ch)
			} else {
				flush()
				cur.WriteRune(ch)
			}
		} else {
			flush()
		}
	}
	flush()
	return out
}

// ArcNumbers parses SVG arc command numbers (rx ry rot large sweep x y) reading flags as single chars.
func ArcNumbers(s string) []float64 {
	runes := []rune(s)
	i := 0
	skip := func() {
		for i < len(runes) && (runes[i] == ' ' || runes[i] == ',' || runes[i] == '\t' || runes[i] == '\n' || runes[i] == '\r') {
			i++
		}
	}
	readNum := func() (float64, bool) {
		skip()
		var t strings.Builder
		seenDot, seenE := false, false
		for i < len(runes) {
			c := runes[i]
			switch {
			case unicode.IsDigit(c):
				t.WriteRune(c)
			case c == '.' && !seenDot && !seenE:
				seenDot = true
				t.WriteRune(c)
			case (c == 'e' || c == 'E') && !seenE && t.Len() > 0:
				seenE = true
				t.WriteRune(c)
			case (c == '-' || c == '+') && (t.Len() == 0 || strings.HasSuffix(t.String(), "e") || strings.HasSuffix(t.String(), "E")):
				t.WriteRune(c)
			default:
				goto parse
			}
			i++
		}
	parse:
		v, err := strconv.ParseFloat(t.String(), 64)
		return v, err == nil
	}
	readFlag := func() (float64, bool) {
		skip()
		if i < len(runes) && (runes[i] == '0' || runes[i] == '1') {
			v := 0.0
			if runes[i] == '1' {
				v = 1.0
			}
			i++
			return v, true
		}
		return 0, false
	}
	var out []float64
	for {
		rx, ok1 := readNum()
		ry, ok2 := readNum()
		rot, ok3 := readNum()
		large, ok4 := readFlag()
		sweep, ok5 := readFlag()
		x, ok6 := readNum()
		y, ok7 := readNum()
		if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) {
			break
		}
		out = append(out, rx, ry, rot, large, sweep, x, y)
	}
	return out
}

// ParsePathData parses an SVG path `d` attribute into a compact PathVerb float64 stream.
func ParsePathData(d string) []float64 {
	var tokens []rune
	var values [][]float64
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 || len(tokens) == 0 {
			cur.Reset()
			return
		}
		last := tokens[len(tokens)-1]
		var parsed []float64
		if last == 'A' || last == 'a' {
			parsed = ArcNumbers(cur.String())
		} else {
			parsed = Numbers(cur.String())
		}
		values[len(values)-1] = append(values[len(values)-1], parsed...)
		cur.Reset()
	}
	for _, ch := range d {
		if strings.ContainsRune("MmLlHhVvCcSsQqTtAaZz", ch) {
			flush()
			tokens = append(tokens, ch)
			values = append(values, nil)
		} else if len(tokens) > 0 {
			cur.WriteRune(ch)
		}
	}
	flush()

	var out []float64
	var pos, start [2]float64
	var lastCtrl, lastQuad *[2]float64

	for ti, cmd := range tokens {
		v := values[ti]
		rel := cmd >= 'a' && cmd <= 'z'
		c := unicode.ToUpper(cmd)
		pt := func(x, y float64) [2]float64 {
			if rel {
				return [2]float64{pos[0] + x, pos[1] + y}
			}
			return [2]float64{x, y}
		}
		i := 0
		for {
			switch c {
			case 'M':
				if i+1 >= len(v) {
					i = len(v)
					break
				}
				pos = pt(v[i], v[i+1])
				if i == 0 {
					out = append(out, PathVerbMove, pos[0], pos[1])
					start = pos
				} else {
					out = append(out, PathVerbLine, pos[0], pos[1])
				}
				i += 2
				lastCtrl, lastQuad = nil, nil
			case 'L':
				if i+1 >= len(v) {
					i = len(v)
					break
				}
				pos = pt(v[i], v[i+1])
				out = append(out, PathVerbLine, pos[0], pos[1])
				i += 2
				lastCtrl, lastQuad = nil, nil
			case 'H':
				if i >= len(v) {
					i = len(v)
					break
				}
				if rel {
					pos[0] += v[i]
				} else {
					pos[0] = v[i]
				}
				out = append(out, PathVerbLine, pos[0], pos[1])
				i++
				lastCtrl, lastQuad = nil, nil
			case 'V':
				if i >= len(v) {
					i = len(v)
					break
				}
				if rel {
					pos[1] += v[i]
				} else {
					pos[1] = v[i]
				}
				out = append(out, PathVerbLine, pos[0], pos[1])
				i++
				lastCtrl, lastQuad = nil, nil
			case 'C':
				if i+5 >= len(v) {
					i = len(v)
					break
				}
				c1 := pt(v[i], v[i+1])
				c2 := pt(v[i+2], v[i+3])
				e := pt(v[i+4], v[i+5])
				out = append(out, PathVerbCubic, c1[0], c1[1], c2[0], c2[1], e[0], e[1])
				pos = e
				lc := c2
				lastCtrl, lastQuad = &lc, nil
				i += 6
			case 'S':
				if i+3 >= len(v) {
					i = len(v)
					break
				}
				c1 := pos
				if lastCtrl != nil {
					c1 = [2]float64{2*pos[0] - lastCtrl[0], 2*pos[1] - lastCtrl[1]}
				}
				c2 := pt(v[i], v[i+1])
				e := pt(v[i+2], v[i+3])
				out = append(out, PathVerbCubic, c1[0], c1[1], c2[0], c2[1], e[0], e[1])
				pos = e
				lc := c2
				lastCtrl, lastQuad = &lc, nil
				i += 4
			case 'Q':
				if i+3 >= len(v) {
					i = len(v)
					break
				}
				q := pt(v[i], v[i+1])
				e := pt(v[i+2], v[i+3])
				out = append(out, PathVerbQuad, q[0], q[1], e[0], e[1])
				pos = e
				lq := q
				lastQuad, lastCtrl = &lq, nil
				i += 4
			case 'T':
				if i+1 >= len(v) {
					i = len(v)
					break
				}
				q := pos
				if lastQuad != nil {
					q = [2]float64{2*pos[0] - lastQuad[0], 2*pos[1] - lastQuad[1]}
				}
				e := pt(v[i], v[i+1])
				out = append(out, PathVerbQuad, q[0], q[1], e[0], e[1])
				pos = e
				lq := q
				lastQuad, lastCtrl = &lq, nil
				i += 2
			case 'A':
				if i+6 >= len(v) {
					i = len(v)
					break
				}
				e := pt(v[i+5], v[i+6])
				out = arcToCubics(out, pos, e, v[i], v[i+1], v[i+2]*math.Pi/180.0, v[i+3] != 0, v[i+4] != 0)
				pos = e
				lastCtrl, lastQuad = nil, nil
				i += 7
			case 'Z':
				out = append(out, PathVerbClose)
				pos = start
				lastCtrl, lastQuad = nil, nil
				i = len(v)
			default:
				i = len(v)
			}
			if i >= len(v) || c == 'Z' {
				break
			}
		}
	}
	return out
}

func arcToCubics(out []float64, a, b [2]float64, rx0, ry0, phi float64, large, sweep bool) []float64 {
	rx := math.Abs(rx0)
	ry := math.Abs(ry0)
	if math.IsNaN(rx) || math.IsInf(rx, 0) || math.IsNaN(ry) || math.IsInf(ry, 0) || rx <= 0 || ry <= 0 || a == b {
		return append(out, PathVerbLine, b[0], b[1])
	}
	cp, sp := math.Cos(phi), math.Sin(phi)
	dx, dy := (a[0]-b[0])/2.0, (a[1]-b[1])/2.0
	x1 := cp*dx + sp*dy
	y1 := -sp*dx + cp*dy
	lam := (x1*x1)/(rx*rx) + (y1*y1)/(ry*ry)
	if lam > 1.0 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	den := rx*rx*y1*y1 + ry*ry*x1*x1
	k := math.Sqrt(math.Max(0.0, num/den))
	if large == sweep {
		k = -k
	}
	cx1 := k * rx * y1 / ry
	cy1 := -k * ry * x1 / rx
	cx := cp*cx1 - sp*cy1 + (a[0]+b[0])/2.0
	cy := sp*cx1 + cp*cy1 + (a[1]+b[1])/2.0

	ang := func(ux, uy, vx, vy float64) float64 {
		sign := 1.0
		if ux*vy-uy*vx < 0 {
			sign = -1.0
		}
		cosV := (ux*vx + uy*vy) / (math.Hypot(ux, uy) * math.Hypot(vx, vy))
		if cosV > 1 {
			cosV = 1
		} else if cosV < -1 {
			cosV = -1
		}
		return sign * math.Acos(cosV)
	}
	t1 := ang(1, 0, (x1-cx1)/rx, (y1-cy1)/ry)
	dt := ang((x1-cx1)/rx, (y1-cy1)/ry, (-x1-cx1)/rx, (-y1-cy1)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	segs := int(math.Ceil(math.Abs(dt) / (math.Pi / 2.0)))
	if segs < 1 {
		segs = 1
	}
	step := dt / float64(segs)
	kappa := 4.0 / 3.0 * math.Tan(step/4.0)
	point := func(t float64) [2]float64 {
		return [2]float64{
			cx + rx*math.Cos(t)*cp - ry*math.Sin(t)*sp,
			cy + rx*math.Cos(t)*sp + ry*math.Sin(t)*cp,
		}
	}
	deriv := func(t float64) [2]float64 {
		return [2]float64{
			-rx*math.Sin(t)*cp - ry*math.Cos(t)*sp,
			-rx*math.Sin(t)*sp + ry*math.Cos(t)*cp,
		}
	}
	t := t1
	for s := 0; s < segs; s++ {
		p0 := point(t)
		p1 := point(t + step)
		d0 := deriv(t)
		d1 := deriv(t + step)
		out = append(out, PathVerbCubic,
			p0[0]+kappa*d0[0], p0[1]+kappa*d0[1],
			p1[0]-kappa*d1[0], p1[1]-kappa*d1[1],
			p1[0], p1[1])
		t += step
	}
	return out
}

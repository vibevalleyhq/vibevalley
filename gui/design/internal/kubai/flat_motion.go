// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
//
// Package flat evaluates Kubai Icons Line and Duotone web motion definitions.
package kubai

import "math"

type layers map[string]pose
type spec map[string]any //ward:allow map-any upstream Kubai JSON motion schema
type pose map[string]float64

func (p spec) g(k string, d float64) float64 {
	if v, ok := p[k].(float64); ok {
		return v
	}
	return d
}

func (p pose) g(k string, d float64) float64 {
	if v, ok := p[k]; ok {
		return v
	}
	return d
}

func array(v any) []float64 {
	var r []float64
	switch a := v.(type) {
	case []any:
		for _, x := range a {
			r = append(r, x.(float64))
		}
	case float64:
		r = []float64{a}
	}
	return r
}

func clamp(x float64) float64 { return max(0, min(x, 1)) }
func out(x float64) float64   { return 1 - math.Pow(1-clamp(x), 3) }
func smooth(x float64) float64 {
	x = clamp(x)
	if x < .5 {
		return 4 * x * x * x
	}
	return 1 - (2-2*x)*(2-2*x)*(2-2*x)/2
}

// Preserve the web polynomial rounding. Fused operations can leave a
// tiny residual that changes which segments join on re-entry.
func bez(x, a, b, c float64) float64 {
	if x <= 0 || x >= 1 {
		return clamp(x)
	}
	C := 3 * a
	B := 3*(c-a) - C
	A := 1 - C - B
	cy := 3 * b
	by := float64(3*(1-b)) - cy
	ay := 1 - cy - by
	t := x
	for range 8 {
		e := ((A*t+B)*t+C)*t - x
		d := (3*A*t+2*B)*t + C
		if math.Abs(e) < 1e-5 || math.Abs(d) < 1e-6 {
			break
		}
		t -= e / d
	}
	return (float64((float64(ay*t)+by)*t) + cy) * t
}

// Join adjacent segments travelling in the same direction.
func track(from float64, v []float64, u float64, mode int) float64 {
	m := len(v)
	pts := append([]float64{from}, v...)
	k := min(float64(m)-1e-9, max(0, u*float64(m)))
	i := int(k)
	j := i + 1
	d := pts[j] - pts[i]
	for i > 0 && (pts[i]-pts[i-1])*d > 0 {
		i--
	}
	for j < m && (pts[j+1]-pts[j])*d > 0 {
		j++
	}
	t := (k - float64(i)) / float64(j-i)
	if m == 1 {
		t = u
	}
	w := smooth(t)
	if mode == 0 && i == 0 {
		w = out(t)
	} else if mode == 1 && j == m {
		w = bez(t, .34, 1.56, .64)
	} else if mode == 2 && j == m {
		w = bez(t, .33, 1, .68)
	}
	return pts[i] + float64((pts[j]-pts[i])*w)
}

var rest = pose{"x": 0, "y": 0, "r": 0, "s": 1, "sx": 1, "sy": 1, "a": 1, "w": 1}

// Duotone starts from the pose at the last hover change. Keep just that
// snapshot, regardless of how many times the pointer changes direction.
func (d *scene) duo(t float64, from layers, on bool) layers {
	l := layers{}
	for name, p := range d.Moves {
		v := pose{}
		if a := array(p["o"]); len(a) > 0 {
			v["ox"], v["oy"] = a[0], a[1]
		}
		r, _ := p["rest"].(map[string]any) //ward:allow map-any upstream Kubai JSON motion schema
		for k, h := range rest {
			home := spec(r).g(k, h)
			if p[k] == nil && r[k] == nil {
				continue
			}
			start := from[name].g(k, home)
			if on && p[k] != nil {
				v[k] = track(start, array(p[k]), clamp(t/d.span), 1)
			} else {
				v[k] = track(start, []float64{home}, clamp(t/360), 2)
			}
		}
		l[name] = v
	}
	return l
}

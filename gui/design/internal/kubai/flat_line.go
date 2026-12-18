// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
package kubai

import (
	"math"
	"slices"
)

var lineRest = pose{"x": 0, "y": 0, "r": 0, "s": 1, "sx": 1, "sy": 1, "gx": 1, "gy": 1, "a": 1}

const tau = 2 * math.Pi

func spring(t, h, z float64, kick bool) float64 {
	if t <= 0 {
		if kick {
			return 0
		}
		return 1
	}
	w := tau * h
	d := w * math.Sqrt(1-z*z)
	a := math.Exp(-z * w * t)
	if kick {
		p := math.Atan(d/(z*w)) / d
		return a * math.Sin(d*t) / (math.Exp(-z*w*p) * math.Sin(d*p))
	}
	return a * (math.Cos(d*t) + z*w/d*math.Sin(d*t))
}

type part struct {
	p      spec
	groups [][]string
	origin []float64
}

// Each effect runs on its own clock, even in the second cycle of a composite.
func lineMotion(def *scene, fill bool) motion {
	var parts []part
	var span float64
	loops := false
	for _, p := range def.Fx {
		typ := p["t"].(string)
		groups := [][]string{{"all"}}
		if a, ok := p["on"].([]any); ok {
			groups = nil
			var all []string
			for _, v := range a {
				var g []string
				if l, ok := v.([]any); ok {
					for _, x := range l {
						g = append(g, x.(string))
					}
				} else {
					g = []string{v.(string)}
				}
				groups = append(groups, g)
				all = append(all, g...)
			}
			if p["by"] != true && !slices.Contains([]string{"draw", "variable", "turn", "leaf", "scan"}, typ) {
				groups = [][]string{all}
			}
		}
		o := array(p["o"])
		parts = append(parts, part{p, groups, o})
		_, dur := effect(p, 0, 0, float64(len(groups)))
		span = max(span, dur)
		loops = loops || typ == "variable" || typ == "turn"
	}
	return motion{span, loops, func(t float64) layers {
		poses := map[string]pose{}
		for _, a := range parts {
			for j, g := range a.groups {
				q := pose{}
				if loops || t < span {
					q, _ = effect(a.p, t, float64(j), float64(len(a.groups)))
				}
				if w, ok := q["w"]; ok && fill {
					q = pose{"a": w, "s": .7 + .3*w}
				}
				for _, k := range g {
					v := poses[k]
					if v == nil {
						v = pose{}
						poses[k] = v
					}
					for field, z := range q {
						switch field {
						case "x", "y", "r":
							v[field] += z
						case "w", "clip", "clipY":
							v[field] = min(z, v.g(field, z))
						default:
							v[field] = v.g(field, 1) * z
						}
					}
					if len(a.origin) > 0 {
						v["ox"], v["oy"] = a.origin[0], a.origin[1]
					}
				}
			}
		}

		// A layer the web markup hides stays hidden unless an effect shows it.
		for _, k := range def.Ghost {
			if v := poses[k]; v == nil {
				poses[k] = pose{"a": 0}
			} else if _, ok := v["a"]; !ok {
				v["a"] = 0
			}
		}
		return poses
	}}
}

// Port of EFFECTS in packages/core/src/line-motion.js. Times are milliseconds.
func effect(p spec, t, i, n float64) (pose, float64) {
	v := pose{}
	g := p.g
	by := p["by"] == true
	delay := g("delay", 0)
	var dur float64
	switch p["t"] {
	case "bounce":
		dur = 720
		if by {
			dur += (n - 1) * g("stagger", 90)
			t -= i * g("stagger", 90)
		}
		u := t / 1000
		lift := spring(u-.07, 1.9, .45, true)
		pre := 0.
		if u > 0 && u < .07 {
			pre = math.Sin(math.Pi * u / .07)
		}
		if p["dir"] != "down" {
			lift = -max(lift, -.35)
		}
		v["y"] = g("amp", 1.6) * lift
		v["sy"] = 1 - .07*pre + .03*max(spring(u-.07, 3.8, .5, true), -.6)
		v["sx"] = 1 + .04*pre
	case "beat":
		dur = 760
		b := func(c float64) float64 { return math.Pow(math.Sin(math.Pi*clamp((t-c)/200)), 2) }
		v["s"] = 1 + g("amp", .12)*(b(0)+.7*b(240)) + .015*max(0, spring((t-420)/1000, 3, .5, true))
	case "wiggle":
		dur = 1000 + delay
		u := max(0, (t-delay)/1000)
		v["r"] = g("deg", 10) * math.Exp(-u*3.6) * clamp(u/.05) * math.Sin(tau*g("hz", 3)*u)
	case "shake":
		dur = g("ms", 520)
		u := t / dur
		v["x"] = g("x", .7) * math.Sin(tau*7*u) * math.Sin(math.Pi*clamp(u))
	case "rotate":
		deg := g("deg", 360)
		h, z := 1.9, .5
		dur = 820
		if math.Abs(deg) >= 180 {
			h, z, dur = 1.25, .62, 1050
		}
		v["r"] = deg * (1 - spring(t/1000, h, z, false))
		v["s"] = 1 - g("dip", 0)*clamp(t/50)*clamp((dur-t)/260)
	case "flip":
		dur = 820 * g("turns", 1)
		v["sx"] = math.Cos(tau * g("turns", 1) * smooth(t/dur))
	case "orbit":
		dur = 700 * g("turns", 1)
		q := tau * g("turns", 1) * smooth(t/dur)
		v["x"] = g("R", .9) * math.Sin(q)
		v["y"] = g("R", .9) * (math.Cos(q) - 1) * .9
	case "draw":
		dur = 420 + (n-1)*g("stagger", 150)
		v["w"] = out((t - i*g("stagger", 150)) / 380)
	case "variable":
		step := g("step", 160)
		dur = 580 + n*step
		q := math.Mod(t, dur)
		on := q - 120 - i*step
		lit := clamp(on / 120)
		if p["mode"] == "iterative" {
			if on >= step*1.5 {
				lit = 1 - clamp((on-step*1.5)/120)
			}
			lit = max(lit, clamp((q-dur+140)/120))
		}
		v["a"] = .25 + .75*lit
		if q < 120 {
			v["a"] = 1 - .75*q/120
		}
	case "from":
		dur = 760 + delay
		if by {
			dur += (n - 1) * g("stagger", 80)
			t -= i * g("stagger", 80)
		}
		u := (t - delay) / 1000
		k := spring(u, g("hz", 2.2), g("z", .55), false)
		for key, r := range lineRest {
			if p[key] != nil {
				v[key] = r + (g(key, r)-r)*k
			}
		}
		if p["a"] != nil {
			a := g("a", 1)
			v["a"] = a + (1-a)*out(u/.18)
		}
	case "keys":
		m := 1
		for _, key := range []string{"x", "y", "r", "s", "sx", "sy", "gx", "gy", "a"} {
			m = max(m, len(array(p[key])))
		}
		goTime := g("ms", 190+150*float64(m-1))
		dur = goTime + 420
		if by {
			t -= i * g("stagger", 70)
			if p["ms"] == nil {
				dur += 70
			}
		}
		for key, r := range lineRest {
			a := array(p[key])
			if len(a) == 0 {
				continue
			}
			if key == "a" && p["ghost"] == true {
				r = 0
			}
			last := a[len(a)-1]
			if t < goTime {
				v[key] = track(r, a, t/goTime, 0)
			} else if key == "a" {
				v[key] = last + (r-last)*out((t-goTime)/252)
			} else {
				v[key] = r + (last-r)*spring((t-goTime)/1000, 2.2, .55, false)
			}
		}
	case "turn":
		dur = g("ms", 1100)
		q := array(p["at"])[int(i)] + g("step", 0)*math.Mod(t, dur)/dur
		at := array(p["at"])[int(i)]
		v["gx"] = math.Sin(q*math.Pi/180) / math.Sin(at*math.Pi/180)
		edge := array(p["edge"])
		if len(edge) == 0 {
			edge = []float64{70, 90}
		}
		v["a"] = 1 - clamp((math.Abs(math.Mod(q+540, 360)-180)-edge[0])/(edge[1]-edge[0]))
	case "leaf":
		dur = g("ms", 560) + (n-1)*g("stagger", 200)
		u := (t - i*g("stagger", 200)) / g("ms", 560)
		v["a"] = 0
		if u > 0 && u < 1 {
			v["a"] = 1
			axis := "gx"
			if p["axis"] == "y" {
				axis = "gy"
			}
			v[axis] = math.Cos(math.Pi * smooth(u))
		}
	case "scan":
		S, H := g("ms", 460), g("hold", 200)
		dur = 2*S + H + 120
		axis, clip := "x", "clip"
		if p["axis"] == "y" {
			axis, clip = "y", "clipY"
		}
		a, b := g(axis+"0", 3), g(axis+"1", 21)
		pos := b + (a-b)*smooth(t/S)
		alpha := clamp(t/60) * (1 - clamp((t-S+90)/90))
		if t >= S+H {
			pos = a + (b-a)*smooth((t-S-H)/S)
			alpha = clamp((t-S-H)/90) * (1 - clamp((t-2*S-H)/120))
		}
		if i > 0 {
			v[clip] = pos
		} else {
			v[axis] = pos - 12
			v["a"] = alpha
		}
	default:
		panic(p["t"])
	}
	return v, dur
}

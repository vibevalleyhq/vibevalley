// Package dolly implements VibeValley's pure-Go 2D motion scene engine:
// 30 easing curves, damped harmonic springs, keyframe track timelines,
// 2D flex scene layout, sandboxed kit/js (goja) script evaluation,
// deterministic SVG/PNG poster rendering, and direct mygo/ui GPU painting.
package dolly

import "math"

// Easing selects one of Dolly's 30 canonical easing curves.
type Easing int32

const (
	EasingLinear       Easing = 0
	EasingInQuad       Easing = 1
	EasingOutQuad      Easing = 2
	EasingInOutQuad    Easing = 3
	EasingInCubic      Easing = 4
	EasingOutCubic     Easing = 5
	EasingInOutCubic   Easing = 6
	EasingInQuart      Easing = 7
	EasingOutQuart     Easing = 8
	EasingInOutQuart   Easing = 9
	EasingInQuint      Easing = 10
	EasingOutQuint     Easing = 11
	EasingInOutQuint   Easing = 12
	EasingInSine       Easing = 13
	EasingOutSine      Easing = 14
	EasingInOutSine    Easing = 15
	EasingInExpo       Easing = 16
	EasingOutExpo      Easing = 17
	EasingInOutExpo    Easing = 18
	EasingInCirc       Easing = 19
	EasingOutCirc      Easing = 20
	EasingInOutCirc    Easing = 21
	EasingInBack       Easing = 22
	EasingOutBack      Easing = 23
	EasingInOutBack    Easing = 24
	EasingInElastic    Easing = 25
	EasingOutElastic   Easing = 26
	EasingInOutElastic Easing = 27
	EasingOutBounce    Easing = 28
	EasingSmooth       Easing = 29
	EasingInBounce     Easing = 30
	EasingInOutBounce  Easing = 31
)

// AllEasings returns all 30 canonical Dolly easings plus bounce variants.
func AllEasings() []Easing {
	out := make([]Easing, 0, 32)
	for e := EasingLinear; e <= EasingInOutBounce; e++ {
		out = append(out, e)
	}
	return out
}

// EasingName returns the canonical camelCase script name for e.
func EasingName(e Easing) string {
	switch e {
	case EasingLinear:
		return "linear"
	case EasingInQuad:
		return "inQuad"
	case EasingOutQuad:
		return "outQuad"
	case EasingInOutQuad:
		return "inOutQuad"
	case EasingInCubic:
		return "inCubic"
	case EasingOutCubic:
		return "outCubic"
	case EasingInOutCubic:
		return "inOutCubic"
	case EasingInQuart:
		return "inQuart"
	case EasingOutQuart:
		return "outQuart"
	case EasingInOutQuart:
		return "inOutQuart"
	case EasingInQuint:
		return "inQuint"
	case EasingOutQuint:
		return "outQuint"
	case EasingInOutQuint:
		return "inOutQuint"
	case EasingInSine:
		return "inSine"
	case EasingOutSine:
		return "outSine"
	case EasingInOutSine:
		return "inOutSine"
	case EasingInExpo:
		return "inExpo"
	case EasingOutExpo:
		return "outExpo"
	case EasingInOutExpo:
		return "inOutExpo"
	case EasingInCirc:
		return "inCirc"
	case EasingOutCirc:
		return "outCirc"
	case EasingInOutCirc:
		return "inOutCirc"
	case EasingInBack:
		return "inBack"
	case EasingOutBack:
		return "outBack"
	case EasingInOutBack:
		return "inOutBack"
	case EasingInElastic:
		return "inElastic"
	case EasingOutElastic:
		return "outElastic"
	case EasingInOutElastic:
		return "inOutElastic"
	case EasingOutBounce:
		return "outBounce"
	case EasingSmooth:
		return "smooth"
	case EasingInBounce:
		return "inBounce"
	case EasingInOutBounce:
		return "inOutBounce"
	default:
		return "inOutCubic"
	}
}

// EasingByName resolves a script easing name to an Easing enum.
func EasingByName(name string) Easing {
	switch name {
	case "linear":
		return EasingLinear
	case "easeIn", "quadIn", "inQuad":
		return EasingInQuad
	case "easeOut", "quadOut", "outQuad":
		return EasingOutQuad
	case "easeInOut", "quadInOut", "inOutQuad":
		return EasingInOutQuad
	case "cubicIn", "inCubic":
		return EasingInCubic
	case "cubicOut", "outCubic":
		return EasingOutCubic
	case "cubicInOut", "inOutCubic", "easeInOutCubic":
		return EasingInOutCubic
	case "inQuart", "quartIn":
		return EasingInQuart
	case "outQuart", "quartOut":
		return EasingOutQuart
	case "inOutQuart", "quartInOut":
		return EasingInOutQuart
	case "inQuint", "quintIn":
		return EasingInQuint
	case "outQuint", "quintOut":
		return EasingOutQuint
	case "inOutQuint", "quintInOut":
		return EasingInOutQuint
	case "inSine", "sineIn":
		return EasingInSine
	case "outSine", "sineOut":
		return EasingOutSine
	case "sineInOut", "inOutSine":
		return EasingInOutSine
	case "inExpo", "expoIn":
		return EasingInExpo
	case "expoOut", "outExpo":
		return EasingOutExpo
	case "inOutExpo", "expoInOut":
		return EasingInOutExpo
	case "inCirc", "circIn":
		return EasingInCirc
	case "outCirc", "circOut":
		return EasingOutCirc
	case "inOutCirc", "circInOut":
		return EasingInOutCirc
	case "inBack":
		return EasingInBack
	case "outBack", "easeOutBack":
		return EasingOutBack
	case "inOutBack":
		return EasingInOutBack
	case "inElastic":
		return EasingInElastic
	case "outElastic":
		return EasingOutElastic
	case "inOutElastic":
		return EasingInOutElastic
	case "outBounce", "bounceOut":
		return EasingOutBounce
	case "inBounce", "bounceIn":
		return EasingInBounce
	case "inOutBounce", "bounceInOut":
		return EasingInOutBounce
	case "smooth":
		return EasingSmooth
	default:
		return EasingInOutCubic
	}
}

// Ease evaluates easing curve e at progress x in [0, 1].
func Ease(e Easing, x float64) float64 {
	const (
		c1 = 1.70158
		c2 = c1 * 1.525
		c3 = c1 + 1.0
		c4 = 2.0 * math.Pi / 3.0
		c5 = 2.0 * math.Pi / 4.5
	)
	switch e {
	case EasingLinear:
		return x
	case EasingInQuad:
		return x * x
	case EasingOutQuad:
		return 1.0 - (1.0-x)*(1.0-x)
	case EasingInOutQuad:
		if x < 0.5 {
			return 2.0 * x * x
		}
		return 1.0 - math.Pow(-2.0*x+2.0, 2.0)/2.0
	case EasingInCubic:
		return x * x * x
	case EasingOutCubic:
		return 1.0 - math.Pow(1.0-x, 3.0)
	case EasingInOutCubic:
		if x < 0.5 {
			return 4.0 * x * x * x
		}
		return 1.0 - math.Pow(-2.0*x+2.0, 3.0)/2.0
	case EasingInQuart:
		return x * x * x * x
	case EasingOutQuart:
		return 1.0 - math.Pow(1.0-x, 4.0)
	case EasingInOutQuart:
		if x < 0.5 {
			return 8.0 * x * x * x * x
		}
		return 1.0 - math.Pow(-2.0*x+2.0, 4.0)/2.0
	case EasingInQuint:
		return x * x * x * x * x
	case EasingOutQuint:
		return 1.0 - math.Pow(1.0-x, 5.0)
	case EasingInOutQuint:
		if x < 0.5 {
			return 16.0 * x * x * x * x * x
		}
		return 1.0 - math.Pow(-2.0*x+2.0, 5.0)/2.0
	case EasingInSine:
		return 1.0 - math.Cos(x*math.Pi/2.0)
	case EasingOutSine:
		return math.Sin(x * math.Pi / 2.0)
	case EasingInOutSine:
		return -(math.Cos(math.Pi*x) - 1.0) / 2.0
	case EasingInExpo:
		if x == 0.0 {
			return 0.0
		}
		return math.Pow(2.0, 10.0*x-10.0)
	case EasingOutExpo:
		if x == 1.0 {
			return 1.0
		}
		return 1.0 - math.Pow(2.0, -10.0*x)
	case EasingInOutExpo:
		if x == 0.0 || x == 1.0 {
			return x
		}
		if x < 0.5 {
			return math.Pow(2.0, 20.0*x-10.0) / 2.0
		}
		return (2.0 - math.Pow(2.0, -20.0*x+10.0)) / 2.0
	case EasingInCirc:
		return 1.0 - math.Sqrt(1.0-x*x)
	case EasingOutCirc:
		return math.Sqrt(1.0 - (x-1.0)*(x-1.0))
	case EasingInOutCirc:
		if x < 0.5 {
			return (1.0 - math.Sqrt(1.0-4.0*x*x)) / 2.0
		}
		return (math.Sqrt(1.0-math.Pow(-2.0*x+2.0, 2.0)) + 1.0) / 2.0
	case EasingInBack:
		return c3*x*x*x - c1*x*x
	case EasingOutBack:
		return 1.0 + c3*math.Pow(x-1.0, 3.0) + c1*math.Pow(x-1.0, 2.0)
	case EasingInOutBack:
		if x < 0.5 {
			return (math.Pow(2.0*x, 2.0) * ((c2+1.0)*2.0*x - c2)) / 2.0
		}
		return (math.Pow(2.0*x-2.0, 2.0)*((c2+1.0)*(x*2.0-2.0)+c2) + 2.0) / 2.0
	case EasingInElastic:
		if x == 0.0 || x == 1.0 {
			return x
		}
		return -math.Pow(2.0, 10.0*x-10.0) * math.Sin((x*10.0-10.75)*c4)
	case EasingOutElastic:
		if x == 0.0 || x == 1.0 {
			return x
		}
		return math.Pow(2.0, -10.0*x)*math.Sin((x*10.0-0.75)*c4) + 1.0
	case EasingInOutElastic:
		if x == 0.0 || x == 1.0 {
			return x
		}
		if x < 0.5 {
			return -(math.Pow(2.0, 20.0*x-10.0) * math.Sin((20.0*x-11.125)*c5)) / 2.0
		}
		return (math.Pow(2.0, -20.0*x+10.0)*math.Sin((20.0*x-11.125)*c5))/2.0 + 1.0
	case EasingOutBounce:
		switch {
		case x < 1.0/2.75:
			return 7.5625 * x * x
		case x < 2.0/2.75:
			d := x - 1.5/2.75
			return 7.5625*d*d + 0.75
		case x < 2.5/2.75:
			d := x - 2.25/2.75
			return 7.5625*d*d + 0.9375
		default:
			d := x - 2.625/2.75
			return 7.5625*d*d + 0.984375
		}
	case EasingSmooth:
		return x * x * x * (x*(x*6.0-15.0) + 10.0)
	case EasingInBounce:
		return 1.0 - Ease(EasingOutBounce, 1.0-x)
	case EasingInOutBounce:
		if x < 0.5 {
			return (1.0 - Ease(EasingOutBounce, 1.0-2.0*x)) / 2.0
		}
		return (1.0 + Ease(EasingOutBounce, 2.0*x-1.0)) / 2.0
	default:
		return x
	}
}

// BezierCurve defines a CSS-compatible cubic-bezier(x1, y1, x2, y2) timing function.
type BezierCurve struct {
	X1, Y1, X2, Y2 float64
}

// Eval evaluates the cubic Bezier curve at progress u in [0, 1].
func (b BezierCurve) Eval(u float64) float64 {
	return CubicBezier(b.X1, b.Y1, b.X2, b.Y2, u)
}

// CubicBezier solves a CSS/Dolly cubic-bezier(x1, y1, x2, y2) timing curve at progress u in [0, 1]
// using Newton-Raphson iteration with bisection fallback for guaranteed convergence.
func CubicBezier(x1, y1, x2, y2, u float64) float64 {
	if math.IsNaN(u) || math.IsInf(u, 0) || u <= 0 {
		return 0.0
	}
	if u >= 1.0 {
		return 1.0
	}
	if x1 == y1 && x2 == y2 {
		return u
	}
	sampleX := func(t float64) float64 {
		return ((1.0-3.0*x2+3.0*x1)*t+(3.0*x2-6.0*x1))*t*t + 3.0*x1*t
	}
	sampleY := func(t float64) float64 {
		return ((1.0-3.0*y2+3.0*y1)*t+(3.0*y2-6.0*y1))*t*t + 3.0*y1*t
	}
	slopeX := func(t float64) float64 {
		return (3.0*(1.0-3.0*x2+3.0*x1)*t+2.0*(3.0*x2-6.0*x1))*t + 3.0*x1
	}

	// Newton-Raphson first
	t := u
	for range 8 {
		errX := sampleX(t) - u
		if math.Abs(errX) < 1e-7 {
			return sampleY(t)
		}
		d := slopeX(t)
		if math.Abs(d) < 1e-7 {
			break
		}
		t -= errX / d
		if t < 0 || t > 1 {
			break
		}
	}
	// Guaranteed monotone bisection fallback
	lo, hi := 0.0, 1.0
	t = u
	for range 24 {
		x := sampleX(t)
		if math.Abs(x-u) < 1e-7 {
			break
		}
		if x < u {
			lo = t
		} else {
			hi = t
		}
		t = 0.5 * (lo + hi)
	}
	return sampleY(t)
}

// SpringResponse evaluates the closed-form 2nd-order unit step response from rest.
func SpringResponse(seconds, mass, stiffness, damping float64) float64 {
	if !(seconds > 0 && mass > 0 && stiffness > 0 && damping >= 0) {
		return 0.0
	}
	decay := damping / (2.0 * mass)
	omega2 := stiffness / mass
	disc := omega2 - decay*decay
	if disc > 0 {
		wd := math.Sqrt(disc)
		return 1.0 - math.Exp(-decay*seconds)*(math.Cos(wd*seconds)+(decay/wd)*math.Sin(wd*seconds))
	}
	if disc == 0 {
		return 1.0 - (1.0+decay*seconds)*math.Exp(-decay*seconds)
	}
	root := math.Sqrt(-disc)
	slow := -omega2 / (decay + root)
	fast := -decay - root
	return 1.0 - (fast*math.Exp(slow*seconds)-slow*math.Exp(fast*seconds))/(fast-slow)
}

// TrackKeyKind classifies a timeline keyframe segment.
type TrackKeyKind uint8

const (
	TrackKeySet TrackKeyKind = iota
	TrackKeyUnset
	TrackKeyTween
	TrackKeySpring
)

// TrackKeyMeta holds timing and interpolation metadata for one keyframe.
type TrackKeyMeta struct {
	Time      float64
	Kind      TrackKeyKind
	Duration  float64
	Easing    Easing
	Mass      float64
	Stiffness float64
	Damping   float64
}

// SettleTime returns the timestamp at which this keyframe finishes animating.
func (m TrackKeyMeta) SettleTime() float64 {
	if (m.Kind == TrackKeyTween || m.Kind == TrackKeySpring) && m.Duration > 0 {
		return m.Time + m.Duration
	}
	return m.Time
}

// EvalMode describes how a track segment resolves at a timestamp.
type EvalMode uint8

const (
	EvalCurrent EvalMode = iota
	EvalExactTo
	EvalBlend
)

// TrackQueryOutcome is returned by TrackTimeline.EvalAt / EvalSince.
type TrackQueryOutcome struct {
	Skip     bool
	KeyIndex int
	Mode     EvalMode
	Weight   float64
}

// TrackTimeline manages time-ordered keyframes and fast segment queries.
type TrackTimeline struct {
	keys       []TrackKeyMeta
	firstTime  float64
	settleTime float64
}

// Record inserts meta in stable time order.
func (tl *TrackTimeline) Record(meta TrackKeyMeta) int {
	n := len(tl.keys)
	if n == 0 || tl.keys[n-1].Time <= meta.Time {
		if n == 0 {
			tl.firstTime = meta.Time
		}
		tl.keys = append(tl.keys, meta)
		if s := meta.SettleTime(); s > tl.settleTime {
			tl.settleTime = s
		}
		return n
	}
	lo, hi := 0, n
	for lo < hi {
		mid := (lo + hi) >> 1
		if tl.keys[mid].Time <= meta.Time {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	tl.keys = append(tl.keys, TrackKeyMeta{})
	copy(tl.keys[lo+1:], tl.keys[lo:])
	tl.keys[lo] = meta
	if lo == 0 {
		tl.firstTime = meta.Time
	}
	tl.settleTime = tl.keys[len(tl.keys)-1].SettleTime()
	return lo
}

// LastKey returns the index of the last keyframe at or before t, or -1.
func (tl *TrackTimeline) LastKey(t float64) int {
	lo, hi := 0, len(tl.keys)
	for lo < hi {
		mid := (lo + hi) >> 1
		if tl.keys[mid].Time <= t {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo - 1
}

// EvalAt evaluates the timeline at timestamp t.
func (tl *TrackTimeline) EvalAt(t float64) TrackQueryOutcome {
	if len(tl.keys) == 0 || t < tl.firstTime {
		return TrackQueryOutcome{KeyIndex: -1, Mode: EvalCurrent}
	}
	idx := tl.LastKey(t)
	if idx < 0 {
		return TrackQueryOutcome{KeyIndex: -1, Mode: EvalCurrent}
	}
	meta := tl.keys[idx]
	switch meta.Kind {
	case TrackKeySet, TrackKeyUnset:
		return TrackQueryOutcome{KeyIndex: idx, Mode: EvalCurrent}
	case TrackKeyTween:
		if t >= meta.Time+meta.Duration || meta.Duration <= 0 {
			return TrackQueryOutcome{KeyIndex: idx, Mode: EvalExactTo, Weight: 1.0}
		}
		u := math.Max(0.0, math.Min(1.0, (t-meta.Time)/meta.Duration))
		if u >= 1.0 {
			return TrackQueryOutcome{KeyIndex: idx, Mode: EvalExactTo, Weight: 1.0}
		}
		return TrackQueryOutcome{KeyIndex: idx, Mode: EvalBlend, Weight: Ease(meta.Easing, u)}
	case TrackKeySpring:
		if t >= meta.Time+meta.Duration || meta.Duration <= 0 {
			return TrackQueryOutcome{KeyIndex: idx, Mode: EvalExactTo, Weight: 1.0}
		}
		dt := math.Max(0.0, t-meta.Time)
		return TrackQueryOutcome{KeyIndex: idx, Mode: EvalBlend, Weight: SpringResponse(dt, meta.Mass, meta.Stiffness, meta.Damping)}
	default:
		return TrackQueryOutcome{KeyIndex: idx, Mode: EvalCurrent}
	}
}

// EvalSince skips redundant evaluation if both t and since are outside the active interval.
func (tl *TrackTimeline) EvalSince(t, since float64, dirty bool) TrackQueryOutcome {
	if !dirty && len(tl.keys) > 0 {
		if t < tl.firstTime && since < tl.firstTime {
			return TrackQueryOutcome{Skip: true, KeyIndex: -1}
		}
		if t >= tl.settleTime && since >= tl.settleTime {
			return TrackQueryOutcome{Skip: true, KeyIndex: len(tl.keys) - 1, Mode: EvalExactTo, Weight: 1.0}
		}
	}
	return tl.EvalAt(t)
}

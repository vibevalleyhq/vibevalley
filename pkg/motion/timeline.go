package motion

import (
	"math"
	"sort"
	"strings"
)

// FloatSegment is one animated numeric interval [Start, End] on a node property.
type FloatSegment struct {
	Start, End float64
	From, To   float64
	HasFrom    bool
	Ease       string
	Spring     *SpringParams
}

// SpringParams configures damped harmonic spring evaluation.
type SpringParams struct {
	Stiffness float64
	Damping   float64
	Mass      float64
}

// ColorSegment is one animated RGBA color transition [Start, End].
type ColorSegment struct {
	Start, End float64
	From, To   RGBAf
	HasFrom    bool
	Ease       string
}

// StringEvent sets a discrete string property at AtSecs.
type StringEvent struct {
	AtSecs float64
	Value  string
}

// CodeMorphSegment transitions a Code node between two code/lang states over [Start, End].
type CodeMorphSegment struct {
	Start, End float64
	FromCode   string
	FromLang   string
	ToCode     string
	ToLang     string
	Ease       string
}

// CodeSelectSegment transitions a Code node's spotlight selection over [Start, End].
type CodeSelectSegment struct {
	Start, End float64
	Queries    []string // substrings or "line:N" / "lines:A-B"
	Clear      bool
	Ease       string
}

// Timeline stores all compiled animation tracks for a single Scene.
type Timeline struct {
	Floats     map[string][]FloatSegment      // key: nodeID + "." + prop
	Colors     map[string][]ColorSegment      // key: nodeID + "." + prop
	Strings    map[string][]StringEvent       // key: nodeID + "." + prop
	CodeMorphs map[string][]CodeMorphSegment  // key: nodeID
	CodeSelect map[string][]CodeSelectSegment // key: nodeID
	Duration   float64
}

func newTimeline() *Timeline {
	return &Timeline{
		Floats:     make(map[string][]FloatSegment),
		Colors:     make(map[string][]ColorSegment),
		Strings:    make(map[string][]StringEvent),
		CodeMorphs: make(map[string][]CodeMorphSegment),
		CodeSelect: make(map[string][]CodeSelectSegment),
	}
}

func (tl *Timeline) addFloat(nodeID, prop string, seg FloatSegment) {
	k := nodeID + "." + prop
	tl.Floats[k] = append(tl.Floats[k], seg)
	if seg.End > tl.Duration {
		tl.Duration = seg.End
	}
}

func (tl *Timeline) addColor(nodeID, prop string, seg ColorSegment) {
	k := nodeID + "." + prop
	tl.Colors[k] = append(tl.Colors[k], seg)
	if seg.End > tl.Duration {
		tl.Duration = seg.End
	}
}

func (tl *Timeline) addString(nodeID, prop string, ev StringEvent) {
	k := nodeID + "." + prop
	tl.Strings[k] = append(tl.Strings[k], ev)
	if ev.AtSecs > tl.Duration {
		tl.Duration = ev.AtSecs
	}
}

func (tl *Timeline) addCodeMorph(nodeID string, seg CodeMorphSegment) {
	tl.CodeMorphs[nodeID] = append(tl.CodeMorphs[nodeID], seg)
	if seg.End > tl.Duration {
		tl.Duration = seg.End
	}
}

func (tl *Timeline) addCodeSelect(nodeID string, seg CodeSelectSegment) {
	tl.CodeSelect[nodeID] = append(tl.CodeSelect[nodeID], seg)
	if seg.End > tl.Duration {
		tl.Duration = seg.End
	}
}

// Finalize sorts all segments chronologically and resolves chained `From` values so
// any timestamp t can be evaluated in O(1) without replaying prior frames.
func (tl *Timeline) Finalize(nodeByID map[string]*Node) {
	for k, segs := range tl.Floats {
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].Start < segs[j].Start })
		cur := initialFloatProp(nodeByID, k)
		for i := range segs {
			if !segs[i].HasFrom {
				segs[i].From = cur
			}
			cur = segs[i].To
		}
		tl.Floats[k] = segs
	}
	for k, segs := range tl.Colors {
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].Start < segs[j].Start })
		cur := initialColorProp(nodeByID, k)
		for i := range segs {
			if !segs[i].HasFrom {
				segs[i].From = cur
			}
			cur = segs[i].To
		}
		tl.Colors[k] = segs
	}
	for k, evs := range tl.Strings {
		sort.SliceStable(evs, func(i, j int) bool { return evs[i].AtSecs < evs[j].AtSecs })
		tl.Strings[k] = evs
	}
	for id, segs := range tl.CodeMorphs {
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].Start < segs[j].Start })
		curCode, curLang := "", ""
		if n := nodeByID[id]; n != nil {
			curCode, curLang = n.Props.Code, n.Props.Lang
		}
		for i := range segs {
			if segs[i].FromCode == "" {
				segs[i].FromCode = curCode
			}
			if segs[i].FromLang == "" {
				segs[i].FromLang = curLang
			}
			if segs[i].ToLang == "" {
				segs[i].ToLang = segs[i].FromLang
			}
			curCode, curLang = segs[i].ToCode, segs[i].ToLang
		}
		tl.CodeMorphs[id] = segs
	}
	for id, segs := range tl.CodeSelect {
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].Start < segs[j].Start })
		tl.CodeSelect[id] = segs
	}
}

func initialFloatProp(nodeByID map[string]*Node, key string) float64 {
	dot := strings.LastIndexByte(key, '.')
	if dot <= 0 {
		return 0
	}
	n := nodeByID[key[:dot]]
	if n == nil {
		return 0
	}
	prop := key[dot+1:]
	if strings.HasPrefix(prop, "u.") {
		return n.Props.Uniforms[prop[2:]]
	}
	switch prop {
	case "x":
		return n.Props.X
	case "y":
		return n.Props.Y
	case "width":
		return n.Props.Width
	case "height":
		return n.Props.Height
	case "opacity":
		if n.Props.HasOpacity {
			return n.Props.Opacity
		}
		return 1
	case "scale", "scaleX":
		if n.Props.ScaleX != 0 {
			return n.Props.ScaleX
		}
		return 1
	case "scaleY":
		if n.Props.ScaleY != 0 {
			return n.Props.ScaleY
		}
		return 1
	case "rotation":
		return n.Props.Rotation
	case "radius":
		return n.Props.Radius
	case "strokeWidth":
		return n.Props.StrokeWidth
	case "gap":
		return n.Props.Gap
	case "trimStart":
		return n.Props.TrimStart
	case "trimEnd":
		if n.Props.HasTrimEnd {
			return n.Props.TrimEnd
		}
		return 1
	case "dashOffset":
		return n.Props.DashOffset
	case "scrollY":
		return n.Props.ScrollY
	default:
		return 0
	}
}

func initialColorProp(nodeByID map[string]*Node, key string) RGBAf {
	dot := strings.LastIndexByte(key, '.')
	if dot <= 0 {
		return RGBAf{}
	}
	n := nodeByID[key[:dot]]
	if n == nil {
		return RGBAf{}
	}
	var raw string
	switch key[dot+1:] {
	case "fill":
		raw = n.Props.Fill
	case "stroke":
		raw = n.Props.Stroke
	case "color":
		raw = n.Props.Color
	}
	c, _ := ParseColor(raw)
	return c
}

// EvalFloat evaluates nodeID.prop at scene-local time t, returning base if no track exists.
func (tl *Timeline) EvalFloat(nodeID, prop string, t, base float64) float64 {
	if tl == nil {
		return base
	}
	segs := tl.Floats[nodeID+"."+prop]
	if len(segs) == 0 {
		return base
	}
	val := base
	for _, s := range segs {
		if t < s.Start {
			break
		}
		if s.End <= s.Start || t >= s.End {
			val = s.To
			continue
		}
		u := (t - s.Start) / (s.End - s.Start)
		if s.Spring != nil {
			val = s.From + (s.To-s.From)*evalSpringUnit(s.Spring, t-s.Start)
		} else {
			val = s.From + (s.To-s.From)*EvalEase(s.Ease, u)
		}
		return val
	}
	return val
}

// EvalColor evaluates nodeID.prop at scene-local time t.
func (tl *Timeline) EvalColor(nodeID, prop string, t float64, base RGBAf, hasBase bool) (RGBAf, bool) {
	if tl == nil {
		return base, hasBase
	}
	segs := tl.Colors[nodeID+"."+prop]
	if len(segs) == 0 {
		return base, hasBase
	}
	cur := base
	ok := hasBase
	for _, s := range segs {
		if t < s.Start {
			break
		}
		ok = true
		if s.End <= s.Start || t >= s.End {
			cur = s.To
			continue
		}
		u := EvalEase(s.Ease, (t-s.Start)/(s.End-s.Start))
		return lerpColor(s.From, s.To, u), true
	}
	return cur, ok
}

// EvalString evaluates a discrete string property at scene-local time t.
func (tl *Timeline) EvalString(nodeID, prop string, t float64, base string) string {
	if tl == nil {
		return base
	}
	evs := tl.Strings[nodeID+"."+prop]
	cur := base
	for _, ev := range evs {
		if t < ev.AtSecs {
			break
		}
		cur = ev.Value
	}
	return cur
}

// EvalEase evaluates named easing curves on u in [0, 1].
func EvalEase(name string, u float64) float64 {
	u = clamp01(u)
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "linear":
		return u
	case "inquad":
		return u * u
	case "outquad":
		return 1 - (1-u)*(1-u)
	case "inoutquad":
		if u < 0.5 {
			return 2 * u * u
		}
		return 1 - math.Pow(-2*u+2, 2)/2
	case "incubic":
		return u * u * u
	case "outcubic":
		return 1 - math.Pow(1-u, 3)
	case "", "inoutcubic":
		if u < 0.5 {
			return 4 * u * u * u
		}
		return 1 - math.Pow(-2*u+2, 3)/2
	case "outquart":
		return 1 - math.Pow(1-u, 4)
	case "inoutquart":
		if u < 0.5 {
			return 8 * u * u * u * u
		}
		return 1 - math.Pow(-2*u+2, 4)/2
	case "outexpo":
		if u >= 1 {
			return 1
		}
		return 1 - math.Pow(2, -10*u)
	case "outback":
		const c1 = 1.70158
		const c3 = c1 + 1
		return 1 + c3*math.Pow(u-1, 3) + c1*math.Pow(u-1, 2)
	default:
		if u < 0.5 {
			return 4 * u * u * u
		}
		return 1 - math.Pow(-2*u+2, 3)/2
	}
}

func evalSpringUnit(sp *SpringParams, dt float64) float64 {
	if dt <= 0 {
		return 0
	}
	k := sp.Stiffness
	if k <= 0 {
		k = 220
	}
	c := sp.Damping
	if c <= 0 {
		c = 22
	}
	m := sp.Mass
	if m <= 0 {
		m = 1
	}
	w0 := math.Sqrt(k / m)
	zeta := c / (2 * math.Sqrt(k*m))
	if zeta < 1.0 {
		wd := w0 * math.Sqrt(1-zeta*zeta)
		env := math.Exp(-zeta * w0 * dt)
		return 1 - env*(math.Cos(wd*dt)+(zeta*w0/wd)*math.Sin(wd*dt))
	}
	env := math.Exp(-w0 * dt)
	return 1 - env*(1+w0*dt)
}

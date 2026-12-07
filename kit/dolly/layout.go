package dolly

import (
	"math"
	"sort"
	"strings"
)

// UseTime clamps negative or non-finite timestamps to 0.0.
func UseTime(tSecs float64) float64 {
	if math.IsNaN(tSecs) || math.IsInf(tSecs, 0) || tSecs < 0 {
		return 0.0
	}
	return tSecs
}

// EvalEaseKind evaluates a poster EaseKind at u in [0, 1].
func EvalEaseKind(ease EaseKind, u float64) float64 {
	if math.IsNaN(u) || math.IsInf(u, 0) {
		u = 0
	}
	if u < 0 {
		u = 0
	} else if u > 1 {
		u = 1
	}
	switch ease {
	case EaseEaseInOutCubic:
		return Ease(EasingInOutCubic, u)
	case EaseEaseOutBack:
		return Ease(EasingOutBack, u)
	default:
		return u
	}
}

// EvalSpring analytically evaluates a damped harmonic spring curve at tSecs.
func EvalSpring(s *SpringConfig, tSecs float64) float64 {
	if s == nil {
		return 0
	}
	from := s.From
	if !isFinite(from) {
		from = 0
	}
	to := s.To
	if !isFinite(to) {
		to = from
	}
	t := UseTime(tSecs)
	delay := 0.0
	if s.Delay != nil && isFinite(*s.Delay) && *s.Delay > 0 {
		delay = *s.Delay
	}
	if t <= delay {
		return from
	}
	dt := t - delay
	m := s.Mass
	if !isFinite(m) || m <= 0 {
		m = 1.0
	}
	m = math.Max(m, 0.001)
	k := s.Stiffness
	if !isFinite(k) || k <= 0 {
		k = 180.0
	}
	k = math.Max(k, 0.001)
	c := s.Damping
	if !isFinite(c) || c < 0 {
		c = 18.0
	}
	x0 := from - to
	if math.Abs(x0) <= 1e-12 {
		return to
	}
	omega0 := math.Sqrt(k / m)
	zeta := math.Min(c/(2.0*math.Sqrt(k*m)), 1e6)
	var disp float64
	switch {
	case zeta < 1.0-1e-6:
		omegaD := omega0 * math.Sqrt(1.0-zeta*zeta)
		disp = math.Exp(-zeta*omega0*dt) * x0 * (math.Cos(omegaD*dt) + (zeta*omega0/omegaD)*math.Sin(omegaD*dt))
	case math.Abs(zeta-1.0) <= 1e-6:
		disp = math.Exp(-omega0*dt) * x0 * (1.0 + omega0*dt)
	default:
		sq := omega0 * math.Sqrt(zeta*zeta-1.0)
		r1 := -omega0*zeta + sq
		r2 := -omega0*zeta - sq
		denom := r2 - r1
		if math.Abs(denom) > 1e-12 {
			c1 := (r2 * x0) / denom
			c2 := (-r1 * x0) / denom
			disp = c1*math.Exp(r1*dt) + c2*math.Exp(r2*dt)
		}
	}
	out := to + disp
	if isFinite(out) {
		return out
	}
	return to
}

// EvalKeyframes evaluates a keyframe list deterministically at tSecs.
func EvalKeyframes(keyframes []Keyframe, tSecs float64) float64 {
	sorted := make([]Keyframe, 0, len(keyframes))
	for _, k := range keyframes {
		if isFinite(k.T) && isFinite(k.Value) {
			sorted = append(sorted, k)
		}
	}
	if len(sorted) == 0 {
		return 0.0
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].T < sorted[j].T })
	t := UseTime(tSecs)
	if t <= sorted[0].T {
		return sorted[0].Value
	}
	if t >= sorted[len(sorted)-1].T {
		return sorted[len(sorted)-1].Value
	}
	for i := 0; i+1 < len(sorted); i++ {
		a, b := sorted[i], sorted[i+1]
		if t >= a.T && t <= b.T {
			span := b.T - a.T
			if span <= 1e-12 {
				return b.Value
			}
			u := EvalEaseKind(a.Ease, (t-a.T)/span)
			return a.Value + (b.Value-a.Value)*u
		}
	}
	return sorted[len(sorted)-1].Value
}

// EvalAnimNumber evaluates an AnimNumber at tSecs.
func EvalAnimNumber(val *AnimNumber, tSecs float64) float64 {
	if val == nil {
		return 0
	}
	if val.Spring != nil {
		return EvalSpring(val.Spring, tSecs)
	}
	if len(val.Keyframes) > 0 {
		return EvalKeyframes(val.Keyframes, tSecs)
	}
	if val.Static != nil {
		return *val.Static
	}
	return 0
}

// ThemeColors resolves VibeValley semantic palette tokens for light/dark themes.
type ThemeColors struct {
	Dark    bool
	BG      string
	Ink     string
	Surface string
	Line    string
	Accent  string
}

func NewThemeColors(dark bool) ThemeColors {
	if dark {
		return ThemeColors{Dark: true, BG: "#191816", Ink: "#ECEBE8", Surface: "#22201D", Line: "#3E3A35", Accent: "#7FAE4F"}
	}
	return ThemeColors{Dark: false, BG: "#FCFCFB", Ink: "#1F1914", Surface: "#FAF4E6", Line: "#7C6447", Accent: "#4D7A2A"}
}

func (tc ThemeColors) ResolveCSSVar(raw string) string {
	if !strings.Contains(raw, "var(--vv-") {
		return raw
	}
	var pairs [][2]string
	if tc.Dark {
		pairs = [][2]string{
			{"var(--vv-page)", "#191816"},
			{"var(--vv-side)", "#151412"},
			{"var(--vv-surface)", "#22201D"},
			{"var(--vv-ink)", "#ECEBE8"},
			{"var(--vv-line)", "#675E54"},
			{"var(--vv-accent)", "#7FAE4F"},
			{"var(--vv-leaf)", "#8DBB5C"},
			{"var(--vv-wheat)", "#E5A93C"},
			{"var(--vv-berry)", "#E88272"},
			{"var(--vv-water)", "#6AA6DC"},
			{"var(--vv-ok-soft)", "#253819"},
			{"var(--vv-warn-soft)", "#382B16"},
			{"var(--vv-bad-soft)", "#3D211C"},
		}
	} else {
		pairs = [][2]string{
			{"var(--vv-page)", "#FCFCFB"},
			{"var(--vv-side)", "#F6F5F3"},
			{"var(--vv-surface)", "#FAF4E6"},
			{"var(--vv-ink)", "#1F1914"},
			{"var(--vv-line)", "#7C6447"},
			{"var(--vv-accent)", "#4D7A2A"},
			{"var(--vv-leaf)", "#74A046"},
			{"var(--vv-wheat)", "#E5A93C"},
			{"var(--vv-berry)", "#A83A2C"},
			{"var(--vv-water)", "#2C6AA3"},
			{"var(--vv-ok-soft)", "#E8F0DE"},
			{"var(--vv-warn-soft)", "#FBF0D9"},
			{"var(--vv-bad-soft)", "#F8E4E0"},
		}
	}
	out := raw
	for _, kv := range pairs {
		out = strings.ReplaceAll(out, kv[0], kv[1])
	}
	return out
}

// FlexBox is the resolved bounding box of a child inside a Dolly Layout container.
type FlexBox struct {
	X, Y, W, H float64
}

func resolveProp(tracks []DollyTrack, id, prop string, inline *AnimNumber, t, def float64) float64 {
	if id != "" {
		for i := range tracks {
			tr := &tracks[i]
			if tr.Target == id && tr.Property == prop {
				if tr.Spring != nil {
					return EvalSpring(tr.Spring, t)
				}
				if len(tr.Keyframes) > 0 {
					return EvalKeyframes(tr.Keyframes, t)
				}
			}
		}
	}
	if inline != nil {
		return EvalAnimNumber(inline, t)
	}
	return def
}

// MeasureNode estimates the intrinsic (width, height) of a DollyNode at time t.
func MeasureNode(node *DollyNode, tracks []DollyTrack, t float64) (float64, float64) {
	switch node.Kind {
	case "rect":
		w, h := 120.0, 64.0
		if node.Width != nil {
			w = *node.Width
		}
		if node.Height != nil {
			h = *node.Height
		}
		return w, h
	case "circle":
		radAnim := node.Radius
		if radAnim == nil {
			radAnim = node.R
		}
		r := math.Max(0, resolveProp(tracks, node.ID, "radius", radAnim, t, 24.0))
		return r * 2, r * 2
	case "line":
		x1 := resolveProp(tracks, node.ID, "x1", node.X1, t, 0)
		y1 := resolveProp(tracks, node.ID, "y1", node.Y1, t, 0)
		x2 := resolveProp(tracks, node.ID, "x2", node.X2, t, 120)
		y2 := resolveProp(tracks, node.ID, "y2", node.Y2, t, 0)
		return math.Max(1, math.Abs(x2-x1)), math.Max(1, math.Abs(y2-y1))
	case "txt":
		fs := resolveProp(tracks, node.ID, "fontSize", node.FontSize, t, 16)
		return math.Max(20, float64(len([]rune(node.Text)))*fs*0.6), fs * 1.4
	case "img":
		w, h := 120.0, 64.0
		if node.Width != nil {
			w = *node.Width
		}
		if node.Height != nil {
			h = *node.Height
		}
		return w, h
	case "layout":
		var w, h float64
		if node.Width != nil && node.Height != nil {
			return *node.Width, *node.Height
		}
		gap := 0.0
		if node.Gap != nil {
			gap = *node.Gap
		}
		padT, padR, padB, padL := 0.0, 0.0, 0.0, 0.0
		if node.Padding != nil {
			padT, padR, padB, padL = node.Padding.Top, node.Padding.Right, node.Padding.Bottom, node.Padding.Left
		}
		isCol := node.Direction == FlexColumn
		for i := range node.Children {
			cw, ch := MeasureNode(&node.Children[i], tracks, t)
			if isCol {
				if cw > w {
					w = cw
				}
				h += ch
				if i > 0 {
					h += gap
				}
			} else {
				w += cw
				if i > 0 {
					w += gap
				}
				if ch > h {
					h = ch
				}
			}
		}
		w += padL + padR
		h += padT + padB
		if node.Width != nil {
			w = *node.Width
		}
		if node.Height != nil {
			h = *node.Height
		}
		return w, h
	default:
		w, h := 0.0, 0.0
		if node.Width != nil {
			w = *node.Width
		}
		if node.Height != nil {
			h = *node.Height
		}
		return w, h
	}
}

// ComputeFlexChildren lays out children of a Dolly Layout node.
func ComputeFlexChildren(node *DollyNode, containerW, containerH float64, tracks []DollyTrack, t float64) []FlexBox {
	n := len(node.Children)
	if n == 0 {
		return nil
	}
	gap := 0.0
	if node.Gap != nil {
		gap = *node.Gap
	}
	padT, padR, padB, padL := 0.0, 0.0, 0.0, 0.0
	if node.Padding != nil {
		padT, padR, padB, padL = node.Padding.Top, node.Padding.Right, node.Padding.Bottom, node.Padding.Left
	}
	innerW := math.Max(0, containerW-padL-padR)
	innerH := math.Max(0, containerH-padT-padB)
	isCol := node.Direction == FlexColumn

	sizes := make([][2]float64, n)
	totalMain := 0.0
	for i := range node.Children {
		w, h := MeasureNode(&node.Children[i], tracks, t)
		sizes[i] = [2]float64{w, h}
		if isCol {
			totalMain += h
		} else {
			totalMain += w
		}
	}
	totalMain += gap * float64(n-1)
	availMain := innerW
	availCross := innerH
	if isCol {
		availMain = innerH
		availCross = innerW
	}
	free := math.Max(0, availMain-totalMain)

	cursor := 0.0
	stepGap := gap
	switch node.Justify {
	case JustifyCenter:
		cursor = free * 0.5
	case JustifyEnd:
		cursor = free
	case JustifySpaceBetween, "space-between":
		if n > 1 {
			stepGap = gap + free/float64(n-1)
		}
	case JustifySpaceAround, "space-around":
		pad := free / float64(n*2)
		cursor = pad
		stepGap = gap + pad*2
	}

	boxes := make([]FlexBox, n)
	for i, sz := range sizes {
		mainLen, crossLen := sz[0], sz[1]
		if isCol {
			mainLen, crossLen = sz[1], sz[0]
		}
		crossPos := 0.0
		switch FlexAlign(node.Align) {
		case AlignCenter:
			crossPos = (availCross - crossLen) * 0.5
		case AlignEnd:
			crossPos = availCross - crossLen
		case AlignStretch:
			crossLen = availCross
		}
		if isCol {
			boxes[i] = FlexBox{X: padL + crossPos, Y: padT + cursor, W: crossLen, H: mainLen}
		} else {
			boxes[i] = FlexBox{X: padL + cursor, Y: padT + crossPos, W: mainLen, H: crossLen}
		}
		cursor += mainLen + stepGap
	}
	return boxes
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

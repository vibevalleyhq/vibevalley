package style

import (
	"fmt"
	"math"
	"sort"
)

// StopSpec is a CSS gradient stop as written.
type StopSpec struct {
	Color    Color
	Position *Length
}

// RadialSizeKind classifies a radial gradient's ending shape size.
type RadialSizeKind uint8

const (
	RadialFarthestCorner RadialSizeKind = iota
	RadialFarthestSide
	RadialClosestCorner
	RadialClosestSide
	RadialExplicit
)

// RadialSize defines a radial gradient's size specification.
type RadialSize struct {
	Kind RadialSizeKind
	A    Length
	B    *Length
}

// GradientKind distinguishes linear vs radial gradients.
type GradientKind uint8

const (
	GradientLinear GradientKind = iota
	GradientRadial
)

// GradientSpec is a parsed CSS linear-gradient or radial-gradient.
type GradientSpec struct {
	Kind   GradientKind
	Angle  float64
	Circle bool
	Size   RadialSize
	Center [2]Length
	Stops  []StopSpec
}

// Stop is a resolved gradient stop in [0, 1].
type Stop struct {
	Offset float64
	Color  Color
}

// PaintKind distinguishes solid vs linear vs radial resolved paints.
type PaintKind uint8

const (
	PaintColor PaintKind = iota
	PaintLinear
	PaintRadial
)

// Paint is a solid or gradient paint resolved over a bounding box.
type Paint struct {
	Kind   PaintKind
	Color  Color
	Start  [2]float64
	End    [2]float64
	Center [2]float64
	Radius [2]float64
	Stops  []Stop
}

// Shadow is a CSS box-shadow or drop-shadow().
type Shadow struct {
	X, Y, Blur, Spread float64
	Color              Color
	Inset              bool
}

// ParseGradient parses a CSS linear-gradient(...) or radial-gradient(...) string.
func ParseGradient(text string) (GradientSpec, error) {
	r := ValueReader{Property: "background", Text: text}
	toks, err := r.Tokens()
	if err != nil {
		return GradientSpec{}, err
	}
	if len(toks) != 1 {
		return GradientSpec{}, r.Fail("expected a gradient")
	}
	return r.Gradient(toks[0])
}

// Gradient parses a gradient function token.
func (r ValueReader) Gradient(t Token) (GradientSpec, error) {
	if t.Kind != TokFunction {
		return GradientSpec{}, r.Fail("expected a gradient")
	}
	switch t.Text {
	case "linear-gradient":
		slice := t.Args
		angle := math.Pi // to bottom
		if len(slice) > 0 {
			first := slice[0]
			if len(first) == 1 && first[0].Kind == TokNumber {
				a, err := r.Angle(first[0])
				if err != nil {
					return GradientSpec{}, err
				}
				angle = a
				slice = slice[1:]
			} else if len(first) > 0 && first[0].Kind == TokIdent && first[0].Text == "to" {
				var sides []string
				for _, tok := range first[1:] {
					if tok.Kind == TokIdent {
						sides = append(sides, tok.Text)
					}
				}
				sort.Strings(sides)
				if len(sides) == 1 {
					switch sides[0] {
					case "top":
						angle = 0
					case "right":
						angle = math.Pi / 2
					case "bottom":
						angle = math.Pi
					case "left":
						angle = 3 * math.Pi / 2
					default:
						return GradientSpec{}, r.Fail("corner gradients are not supported")
					}
				} else {
					return GradientSpec{}, r.Fail("corner gradients are not supported")
				}
				slice = slice[1:]
			}
		}
		stops, err := r.stops(slice)
		if err != nil {
			return GradientSpec{}, err
		}
		return GradientSpec{Kind: GradientLinear, Angle: angle, Stops: stops}, nil

	case "radial-gradient":
		slice := t.Args
		circle := false
		size := RadialSize{Kind: RadialFarthestCorner}
		center := [2]Length{{Kind: LengthPercent, Value: 50}, {Kind: LengthPercent, Value: 50}}
		if len(slice) > 0 && len(slice[0]) > 0 && !isStopGroup(slice[0]) {
			rest := slice[0]
			var lengths []Length
			for len(rest) > 0 {
				tok := rest[0]
				if tok.Kind == TokIdent && tok.Text == "at" {
					break
				}
				if tok.Kind == TokIdent {
					switch tok.Text {
					case "circle":
						circle = true
					case "ellipse":
						circle = false
					case "farthest-corner":
						size = RadialSize{Kind: RadialFarthestCorner}
					case "farthest-side":
						size = RadialSize{Kind: RadialFarthestSide}
					case "closest-corner":
						size = RadialSize{Kind: RadialClosestCorner}
					case "closest-side":
						size = RadialSize{Kind: RadialClosestSide}
					default:
						l, err := r.Length(tok, false, true)
						if err != nil {
							return GradientSpec{}, err
						}
						lengths = append(lengths, l)
					}
				} else {
					l, err := r.Length(tok, false, true)
					if err != nil {
						return GradientSpec{}, err
					}
					lengths = append(lengths, l)
				}
				rest = rest[1:]
			}
			if len(lengths) > 0 {
				var b *Length
				if len(lengths) > 1 {
					v := lengths[1]
					b = &v
				}
				size = RadialSize{Kind: RadialExplicit, A: lengths[0], B: b}
			}
			if len(rest) > 0 && rest[0].Kind == TokIdent && rest[0].Text == "at" {
				pos, err := r.Position(rest[1:])
				if err != nil {
					return GradientSpec{}, err
				}
				center = pos
			}
			slice = slice[1:]
		}
		stops, err := r.stops(slice)
		if err != nil {
			return GradientSpec{}, err
		}
		return GradientSpec{Kind: GradientRadial, Circle: circle, Size: size, Center: center, Stops: stops}, nil
	default:
		return GradientSpec{}, r.Fail(fmt.Sprintf("%s() is not supported", t.Text))
	}
}

func (r ValueReader) stops(groups [][]Token) ([]StopSpec, error) {
	var out []StopSpec
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		c, err := r.Color(g[0])
		if err != nil {
			return nil, err
		}
		if len(g) == 1 {
			out = append(out, StopSpec{Color: c})
		}
		for _, tok := range g[1:] {
			l, err := r.Length(tok, false, true)
			if err != nil {
				return nil, err
			}
			lv := l
			out = append(out, StopSpec{Color: c, Position: &lv})
		}
	}
	if len(out) < 2 {
		return nil, r.Fail("a gradient needs two stops")
	}
	return out, nil
}

// Position parses a CSS 2D position (x y with left/right/top/bottom/center keywords).
func (r ValueReader) Position(tokens []Token) ([2]Length, error) {
	var x, y *Length
	setPct := func(v float64) *Length {
		l := Length{Kind: LengthPercent, Value: v}
		return &l
	}
	for _, t := range tokens {
		if t.Kind == TokIdent {
			switch t.Text {
			case "left":
				x = setPct(0)
				continue
			case "right":
				x = setPct(100)
				continue
			case "top":
				y = setPct(0)
				continue
			case "bottom":
				y = setPct(100)
				continue
			case "center":
				if x == nil {
					x = setPct(50)
				} else {
					y = setPct(50)
				}
				continue
			}
		}
		l, err := r.Length(t, false, true)
		if err != nil {
			return [2]Length{}, err
		}
		lv := l
		if x == nil {
			x = &lv
		} else {
			y = &lv
		}
	}
	rx := Length{Kind: LengthPercent, Value: 50}
	ry := Length{Kind: LengthPercent, Value: 50}
	if x != nil {
		rx = *x
	}
	if y != nil {
		ry = *y
	}
	return [2]Length{rx, ry}, nil
}

// Shadow parses one CSS shadow specification: [inset] x y [blur [spread]] color.
func (r ValueReader) Shadow(group []Token) (Shadow, error) {
	var lengths []float64
	color := ColorBlack
	inset := false
	for _, t := range group {
		if t.Kind == TokIdent && t.Text == "inset" {
			inset = true
		} else if t.Kind == TokNumber {
			l, err := r.Length(t, false, false)
			if err != nil || l.Kind != LengthPx {
				return Shadow{}, r.Fail("shadow lengths must be px")
			}
			lengths = append(lengths, l.Value)
		} else {
			c, err := r.Color(t)
			if err != nil {
				return Shadow{}, err
			}
			color = c
		}
	}
	if len(lengths) < 2 || len(lengths) > 4 {
		return Shadow{}, r.Fail("a shadow needs 2 to 4 lengths")
	}
	blur := 0.0
	if len(lengths) > 2 && lengths[2] > 0 {
		blur = lengths[2]
	}
	spread := 0.0
	if len(lengths) > 3 {
		spread = lengths[3]
	}
	return Shadow{X: lengths[0], Y: lengths[1], Blur: blur, Spread: spread, Color: color, Inset: inset}, nil
}

func isStopGroup(g []Token) bool {
	if len(g) == 0 {
		return false
	}
	switch g[0].Kind {
	case TokHash:
		return true
	case TokFunction:
		return g[0].Text == "rgb" || g[0].Text == "rgba" || g[0].Text == "hsl" || g[0].Text == "hsla"
	case TokIdent:
		_, ok := NamedColor(g[0].Text)
		return ok
	default:
		return false
	}
}

// Resolve resolves the gradient over a box of (width, height).
func (g GradientSpec) Resolve(width, height, fontSize float64) Paint {
	if g.Kind == GradientLinear {
		dx := math.Sin(g.Angle)
		dy := -math.Cos(g.Angle)
		length := math.Abs(width*dx) + math.Abs(height*dy)
		cx, cy := width/2.0, height/2.0
		return Paint{
			Kind:  PaintLinear,
			Start: [2]float64{cx - dx*length/2.0, cy - dy*length/2.0},
			End:   [2]float64{cx + dx*length/2.0, cy + dy*length/2.0},
			Stops: resolveStops(g.Stops, length, fontSize),
		}
	}
	wCopy, hCopy := width, height
	cx, _ := g.Center[0].Resolve(fontSize, &wCopy)
	cy, _ := g.Center[1].Resolve(fontSize, &hCopy)
	nearX := math.Min(math.Abs(cx), math.Abs(width-cx))
	farX := math.Max(math.Abs(cx), math.Abs(width-cx))
	nearY := math.Min(math.Abs(cy), math.Abs(height-cy))
	farY := math.Max(math.Abs(cy), math.Abs(height-cy))

	var rw, rh float64
	switch g.Size.Kind {
	case RadialExplicit:
		rw, _ = g.Size.A.Resolve(fontSize, &wCopy)
		if g.Circle || g.Size.B == nil {
			rh = rw
		} else {
			rh, _ = g.Size.B.Resolve(fontSize, &hCopy)
		}
	case RadialFarthestSide:
		if g.Circle {
			m := math.Max(farX, farY)
			rw, rh = m, m
		} else {
			rw, rh = farX, farY
		}
	case RadialClosestSide:
		if g.Circle {
			m := math.Min(nearX, nearY)
			rw, rh = m, m
		} else {
			rw, rh = nearX, nearY
		}
	default:
		x, y := nearX, nearY
		if g.Size.Kind == RadialFarthestCorner {
			x, y = farX, farY
		}
		if g.Circle {
			h := math.Hypot(x, y)
			rw, rh = h, h
		} else {
			s := math.Sqrt2
			rw, rh = x*s, y*s
		}
	}
	rw = math.Max(rw, 1e-3)
	rh = math.Max(rh, 1e-3)
	return Paint{
		Kind:   PaintRadial,
		Center: [2]float64{cx, cy},
		Radius: [2]float64{rw, rh},
		Stops:  resolveStops(g.Stops, rw, fontSize),
	}
}

func resolveStops(specs []StopSpec, length, fontSize float64) []Stop {
	if len(specs) == 0 {
		return nil
	}
	offsets := make([]*float64, len(specs))
	lenCopy := length
	for i, s := range specs {
		if s.Position != nil {
			if px, ok := s.Position.Resolve(fontSize, &lenCopy); ok {
				o := 0.0
				if length > 0 {
					o = px / length
				}
				offsets[i] = &o
			}
		}
	}
	if offsets[0] == nil {
		z := 0.0
		offsets[0] = &z
	}
	if offsets[len(offsets)-1] == nil {
		one := 1.0
		offsets[len(offsets)-1] = &one
	}
	last := *offsets[0]
	for i := range offsets {
		if offsets[i] != nil {
			if *offsets[i] > last {
				last = *offsets[i]
			}
			v := last
			offsets[i] = &v
		}
	}
	for i := 0; i < len(offsets); i++ {
		if offsets[i] == nil {
			a := i - 1
			b := i
			for b < len(offsets) && offsets[b] == nil {
				b++
			}
			oa := *offsets[a]
			ob := *offsets[b]
			for k := i; k < b; k++ {
				v := oa + (ob-oa)*float64(k-a)/float64(b-a)
				offsets[k] = &v
			}
			i = b
		}
	}
	resolved := make([]Stop, len(specs))
	for i, spec := range specs {
		resolved[i] = Stop{Offset: *offsets[i], Color: spec.Color}
	}
	return premultiplyStops(resolved)
}

func premultiplyStops(stops []Stop) []Stop {
	if len(stops) <= 1 {
		return stops
	}
	out := []Stop{stops[0]}
	for i := 0; i+1 < len(stops); i++ {
		a, b := stops[i], stops[i+1]
		if a.Color.A != b.Color.A && b.Offset > a.Offset {
			for k := 1; k < 8; k++ {
				u := float64(k) / 8.0
				alpha := a.Color.A + (b.Color.A-a.Color.A)*u
				ch := func(x, y float64) float64 {
					if alpha > 0 {
						return (x*a.Color.A + (y*b.Color.A-x*a.Color.A)*u) / alpha
					}
					return 0
				}
				out = append(out, Stop{
					Offset: a.Offset + (b.Offset-a.Offset)*u,
					Color:  Color{ch(a.Color.R, b.Color.R), ch(a.Color.G, b.Color.G), ch(a.Color.B, b.Color.B), alpha},
				})
			}
		}
		out = append(out, b)
	}
	for i := range out {
		if out[i].Color.A == 0 {
			var n Color
			if i > 0 {
				n = out[i-1].Color
			} else if i+1 < len(out) {
				n = out[i+1].Color
			}
			out[i].Color = Color{n.R, n.G, n.B, 0}
		}
	}
	return out
}

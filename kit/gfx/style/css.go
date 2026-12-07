package style

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Color represents an sRGB color with straight alpha in [0, 1].
type Color struct {
	R, G, B, A float64
}

var (
	ColorTransparent = Color{0, 0, 0, 0}
	ColorBlack       = Color{0, 0, 0, 1}
	ColorWhite       = Color{1, 1, 1, 1}
)

// WithAlpha multiplies alpha by k.
func (c Color) WithAlpha(k float64) Color {
	return Color{R: c.R, G: c.G, B: c.B, A: c.A * k}
}

// CSSText formats c as rgba(r, g, b, a).
func (c Color) CSSText() string {
	r := int(math.Round(c.R * 255.0))
	g := int(math.Round(c.G * 255.0))
	b := int(math.Round(c.B * 255.0))
	aq := math.Round(c.A*1000.0) / 1000.0
	if !math.IsNaN(aq) && !math.IsInf(aq, 0) && aq == math.Trunc(aq) {
		return fmt.Sprintf("rgba(%d, %d, %d, %.1f)", r, g, b, aq)
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %g)", r, g, b, aq)
}

// LengthKind discriminates CSS Length units.
type LengthKind uint8

const (
	LengthPx LengthKind = iota
	LengthPercent
	LengthEm
	LengthRem
	LengthAuto
)

// Length is a CSS length as written.
type Length struct {
	Kind  LengthKind
	Value float64
}

// Resolve resolves l into pixels given fontSize and optional percentage base.
func (l Length) Resolve(fontSize float64, base *float64) (float64, bool) {
	switch l.Kind {
	case LengthPx:
		return l.Value, true
	case LengthEm:
		return l.Value * fontSize, true
	case LengthRem:
		return l.Value * 16.0, true
	case LengthPercent:
		if base == nil {
			return 0, false
		}
		return *base * l.Value / 100.0, true
	default:
		return 0, false
	}
}

// StyleError represents a CSS property value parsing error.
type StyleError struct {
	Property string
	Value    string
	Reason   string
}

func (e *StyleError) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.Property, e.Value, e.Reason)
}

// TokenKind identifies a CSS value token.
type TokenKind uint8

const (
	TokIdent TokenKind = iota
	TokNumber
	TokPercent
	TokHash
	TokString
	TokFunction
	TokComma
	TokSlash
)

// Token is one tokenized CSS value element.
type Token struct {
	Kind TokenKind
	Text string
	Num  float64
	Unit string
	Args [][]Token
}

// ScanTokens splits a CSS value string into nested tokens.
func ScanTokens(text string) ([]Token, error) {
	s := &scanner{runes: []rune(text)}
	list, err := s.list(0)
	if err != nil {
		return nil, err
	}
	var out []Token
	for idx, g := range list {
		if idx > 0 {
			out = append(out, Token{Kind: TokComma})
		}
		out = append(out, g...)
	}
	return out, nil
}

type scanner struct {
	runes []rune
	i     int
}

func (s *scanner) list(until rune) ([][]Token, error) {
	groups := [][]Token{{}}
	for {
		s.skipSpace()
		if s.i >= len(s.runes) {
			if until != 0 {
				return nil, fmt.Errorf("missing )")
			}
			return groups, nil
		}
		c := s.runes[s.i]
		if until != 0 && c == until {
			s.i++
			return groups, nil
		}
		if c == ',' {
			s.i++
			groups = append(groups, nil)
			continue
		}
		var tok Token
		switch {
		case c == '/':
			s.i++
			tok = Token{Kind: TokSlash}
		case c == '#':
			s.i++
			h := s.take(func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
			tok = Token{Kind: TokHash, Text: h}
		case c == '"' || c == '\'':
			s.i++
			txt := s.take(func(r rune) bool { return r != c })
			if s.i < len(s.runes) {
				s.i++
			}
			tok = Token{Kind: TokString, Text: txt}
		case unicode.IsDigit(c) || c == '.' || ((c == '-' || c == '+') && s.peekDigitOrDot()):
			var err error
			tok, err = s.number()
			if err != nil {
				return nil, err
			}
		case unicode.IsLetter(c) || c == '-' || c == '_':
			name := s.take(func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' })
			if s.i < len(s.runes) && s.runes[s.i] == '(' {
				s.i++
				args, err := s.list(')')
				if err != nil {
					return nil, err
				}
				tok = Token{Kind: TokFunction, Text: strings.ToLower(name), Args: args}
			} else {
				tok = Token{Kind: TokIdent, Text: strings.ToLower(name)}
			}
		default:
			return nil, fmt.Errorf("unexpected %c", c)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], tok)
	}
}

func (s *scanner) peekDigitOrDot() bool {
	if s.i+1 >= len(s.runes) {
		return false
	}
	n := s.runes[s.i+1]
	return unicode.IsDigit(n) || n == '.'
}

func (s *scanner) skipSpace() {
	for s.i < len(s.runes) && unicode.IsSpace(s.runes[s.i]) {
		s.i++
	}
}

func (s *scanner) take(keep func(rune) bool) string {
	start := s.i
	for s.i < len(s.runes) && keep(s.runes[s.i]) {
		s.i++
	}
	return string(s.runes[start:s.i])
}

func (s *scanner) number() (Token, error) {
	start := s.i
	if s.runes[s.i] == '-' || s.runes[s.i] == '+' {
		s.i++
	}
	for s.i < len(s.runes) && (unicode.IsDigit(s.runes[s.i]) || s.runes[s.i] == '.') {
		s.i++
	}
	if s.i < len(s.runes) && (s.runes[s.i] == 'e' || s.runes[s.i] == 'E') && s.i+1 < len(s.runes) {
		n := s.runes[s.i+1]
		if unicode.IsDigit(n) || ((n == '-' || n == '+') && s.i+2 < len(s.runes) && unicode.IsDigit(s.runes[s.i+2])) {
			s.i += 2
			for s.i < len(s.runes) && unicode.IsDigit(s.runes[s.i]) {
				s.i++
			}
		}
	}
	v, err := strconv.ParseFloat(string(s.runes[start:s.i]), 64)
	if err != nil {
		return Token{}, fmt.Errorf("bad number")
	}
	if s.i < len(s.runes) && s.runes[s.i] == '%' {
		s.i++
		return Token{Kind: TokPercent, Num: v}, nil
	}
	unit := strings.ToLower(s.take(unicode.IsLetter))
	return Token{Kind: TokNumber, Num: v, Unit: unit}, nil
}

// ValueReader parses typed CSS property values with property-scoped StyleErrors.
type ValueReader struct {
	Property string
	Text     string
}

func (r ValueReader) Fail(reason string) error {
	return &StyleError{Property: r.Property, Value: r.Text, Reason: reason}
}

func (r ValueReader) Tokens() ([]Token, error) {
	toks, err := ScanTokens(r.Text)
	if err != nil {
		return nil, r.Fail(err.Error())
	}
	return toks, nil
}

func (r ValueReader) Length(t Token, allowAuto, allowPercent bool) (Length, error) {
	switch t.Kind {
	case TokNumber:
		switch t.Unit {
		case "px":
			return Length{Kind: LengthPx, Value: t.Num}, nil
		case "":
			if t.Num == 0.0 {
				return Length{Kind: LengthPx, Value: 0}, nil
			}
			return Length{}, r.Fail("unit  is not supported")
		case "em":
			return Length{Kind: LengthEm, Value: t.Num}, nil
		case "rem":
			return Length{Kind: LengthRem, Value: t.Num}, nil
		case "pt":
			return Length{Kind: LengthPx, Value: t.Num * 4.0 / 3.0}, nil
		default:
			return Length{}, r.Fail(fmt.Sprintf("unit %s is not supported", t.Unit))
		}
	case TokPercent:
		if allowPercent {
			return Length{Kind: LengthPercent, Value: t.Num}, nil
		}
	case TokIdent:
		if allowAuto && t.Text == "auto" {
			return Length{Kind: LengthAuto}, nil
		}
	}
	return Length{}, r.Fail("expected a length")
}

func (r ValueReader) Number(t Token) (float64, error) {
	if t.Kind == TokNumber && t.Unit == "" {
		return t.Num, nil
	}
	return 0, r.Fail("expected a number")
}

func (r ValueReader) Angle(t Token) (float64, error) {
	if t.Kind != TokNumber {
		return 0, r.Fail("expected an angle")
	}
	switch t.Unit {
	case "deg":
		return t.Num * math.Pi / 180.0, nil
	case "rad":
		return t.Num, nil
	case "turn":
		return t.Num * 2.0 * math.Pi, nil
	case "grad":
		return t.Num * math.Pi / 200.0, nil
	case "":
		if t.Num == 0 {
			return 0, nil
		}
		return 0, r.Fail("unit  is not an angle")
	default:
		return 0, r.Fail(fmt.Sprintf("unit %s is not an angle", t.Unit))
	}
}

func (r ValueReader) Color(t Token) (Color, error) {
	switch t.Kind {
	case TokHash:
		return r.hexColor(t.Text)
	case TokIdent:
		c, ok := NamedColor(t.Text)
		if !ok {
			return Color{}, r.Fail(fmt.Sprintf("unknown colour %s", t.Text))
		}
		return c, nil
	case TokFunction:
		if t.Text == "rgb" || t.Text == "rgba" || t.Text == "hsl" || t.Text == "hsla" {
			var parts []Token
			for _, g := range t.Args {
				for _, tok := range g {
					if tok.Kind != TokSlash {
						parts = append(parts, tok)
					}
				}
			}
			if len(parts) == 3 {
				parts = append(parts, Token{Kind: TokNumber, Num: 1.0})
			}
			if len(parts) != 4 {
				return Color{}, r.Fail(fmt.Sprintf("%s() needs 3 or 4 values", t.Text))
			}
			var alpha float64
			switch parts[3].Kind {
			case TokPercent:
				alpha = parts[3].Num / 100.0
			case TokNumber:
				if parts[3].Unit != "" {
					return Color{}, r.Fail("bad alpha")
				}
				alpha = parts[3].Num
			default:
				return Color{}, r.Fail("bad alpha")
			}
			if strings.HasPrefix(t.Text, "rgb") {
				var ch [3]float64
				for idx := 0; idx < 3; idx++ {
					switch parts[idx].Kind {
					case TokNumber:
						if parts[idx].Unit != "" {
							return Color{}, r.Fail("bad rgb() channel")
						}
						ch[idx] = parts[idx].Num / 255.0
					case TokPercent:
						ch[idx] = parts[idx].Num / 100.0
					default:
						return Color{}, r.Fail("bad rgb() channel")
					}
				}
				return Color{clamp01(ch[0]), clamp01(ch[1]), clamp01(ch[2]), clamp01(alpha)}, nil
			}
			var hue float64
			if parts[0].Kind == TokNumber && parts[0].Unit == "" {
				hue = parts[0].Num
			} else {
				a, err := r.Angle(parts[0])
				if err != nil {
					return Color{}, err
				}
				hue = a * 180.0 / math.Pi
			}
			if parts[1].Kind != TokPercent || parts[2].Kind != TokPercent {
				return Color{}, r.Fail("hsl() needs % saturation and lightness")
			}
			return hslToRGB(hue, parts[1].Num/100.0, parts[2].Num/100.0, clamp01(alpha)), nil
		}
	}
	return Color{}, r.Fail("expected a colour")
}

func (r ValueReader) hexColor(h string) (Color, error) {
	digits := make([]uint32, 0, len(h))
	for _, c := range h {
		var d uint32
		switch {
		case c >= '0' && c <= '9':
			d = uint32(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint32(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint32(c-'A') + 10
		default:
			return Color{}, r.Fail("bad hex colour")
		}
		digits = append(digits, d)
	}
	switch len(digits) {
	case 3, 4:
		a := 1.0
		if len(digits) == 4 {
			a = float64(digits[3]*17) / 255.0
		}
		return Color{float64(digits[0]*17) / 255.0, float64(digits[1]*17) / 255.0, float64(digits[2]*17) / 255.0, a}, nil
	case 6, 8:
		a := 1.0
		if len(digits) == 8 {
			a = float64(digits[6]*16+digits[7]) / 255.0
		}
		return Color{
			float64(digits[0]*16+digits[1]) / 255.0,
			float64(digits[2]*16+digits[3]) / 255.0,
			float64(digits[4]*16+digits[5]) / 255.0,
			a,
		}, nil
	default:
		return Color{}, r.Fail("bad hex colour")
	}
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func hslToRGB(h, s, l, a float64) Color {
	hue := math.Mod(math.Mod(h, 360.0)+360.0, 360.0) / 360.0
	var q float64
	if l < 0.5 {
		q = l * (1.0 + s)
	} else {
		q = l + s - l*s
	}
	p := 2.0*l - q
	ch := func(t0 float64) float64 {
		t := t0
		if t < 0 {
			t += 1.0
		} else if t > 1 {
			t -= 1.0
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6.0*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6.0
		default:
			return p
		}
	}
	return Color{ch(hue + 1.0/3.0), ch(hue), ch(hue - 1.0/3.0), a}
}

// ReadColor parses any CSS color string (hex, rgb/rgba, hsl/hsla, named, transparent).
func ReadColor(text string) (Color, error) {
	lowered := strings.ToLower(strings.TrimSpace(text))
	r := ValueReader{Property: "color", Text: lowered}
	toks, err := r.Tokens()
	if err != nil {
		return Color{}, err
	}
	if len(toks) != 1 {
		return Color{}, r.Fail("expected one colour")
	}
	return r.Color(toks[0])
}

// Font is a parsed CSS font shorthand.
type Font struct {
	Families string
	Size     float64
	Weight   int
	Italic   bool
}

// ParseFont parses the CSS font shorthand: [style] [weight] size[/line-height] families.
func ParseFont(text string) (Font, error) {
	trimmed := strings.TrimSpace(text)
	r := ValueReader{Property: "font", Text: trimmed}
	toks, err := r.Tokens()
	if err != nil {
		return Font{}, err
	}
	rest := toks
	italic := false
	weight := 400
	for len(rest) > 0 {
		t := rest[0]
		if t.Kind == TokNumber && t.Unit != "" {
			break
		}
		if t.Kind == TokIdent && t.Text == "normal" {
			// no-op
		} else if t.Kind == TokIdent && (t.Text == "italic" || t.Text == "oblique") {
			italic = true
		} else if t.Kind == TokIdent && t.Text == "bold" {
			weight = 700
		} else if t.Kind == TokNumber && t.Unit == "" {
			w := t.Num
			if w < 1 {
				w = 1
			} else if w > 1000 {
				w = 1000
			}
			weight = int(w)
		} else {
			return Font{}, r.Fail("expected a font weight")
		}
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return Font{}, r.Fail("expected a size")
	}
	lenVal, err := r.Length(rest[0], false, true)
	if err != nil {
		return Font{}, err
	}
	base := 16.0
	size, ok := lenVal.Resolve(16.0, &base)
	if !ok {
		return Font{}, r.Fail("expected a size in px")
	}
	rest = rest[1:]
	if len(rest) > 0 && rest[0].Kind == TokSlash {
		if len(rest) >= 2 {
			rest = rest[2:]
		} else {
			rest = nil
		}
	}
	if len(rest) == 0 {
		return Font{}, r.Fail("expected a font family after the size")
	}
	var pos = -1
	lowerTrimmed := strings.ToLower(trimmed)
	switch rest[0].Kind {
	case TokString:
		for _, q := range []string{`"`, `'`} {
			if p := strings.Index(lowerTrimmed, strings.ToLower(q+rest[0].Text+q)); p >= 0 {
				pos = p
				break
			}
		}
	case TokIdent:
		pos = strings.Index(lowerTrimmed, strings.ToLower(rest[0].Text))
	default:
		return Font{}, r.Fail("expected a font family after the size")
	}
	if pos < 0 {
		return Font{}, r.Fail("expected a font family after the size")
	}
	return Font{
		Families: trimmed[pos:],
		Size:     size,
		Weight:   weight,
		Italic:   italic,
	}, nil
}

// ColorFilterFunction identifies CSS color filter functions.
type ColorFilterFunction string

const (
	FilterBrightness ColorFilterFunction = "brightness"
	FilterContrast   ColorFilterFunction = "contrast"
	FilterSaturate   ColorFilterFunction = "saturate"
	FilterGrayscale  ColorFilterFunction = "grayscale"
	FilterSepia      ColorFilterFunction = "sepia"
	FilterInvert     ColorFilterFunction = "invert"
	FilterOpacity    ColorFilterFunction = "opacity"
)

// FilterStepKind identifies one step of a CSS filter list.
type FilterStepKind uint8

const (
	FilterStepBlur FilterStepKind = iota
	FilterStepColor
	FilterStepDropShadow
)

// FilterStep is one parsed CSS filter operation.
type FilterStep struct {
	Kind   FilterStepKind
	Blur   float64
	Matrix [20]float64
	Shadow Shadow
}

// ColorFilterMatrix computes the 4x5 color filter matrix for fn and amount.
func ColorFilterMatrix(fn ColorFilterFunction, amount float64) [20]float64 {
	a := amount
	rgb := func(m [9]float64, off float64) [20]float64 {
		return [20]float64{
			m[0], m[1], m[2], 0, off,
			m[3], m[4], m[5], 0, off,
			m[6], m[7], m[8], 0, off,
			0, 0, 0, 1, 0,
		}
	}
	switch fn {
	case FilterBrightness:
		return rgb([9]float64{a, 0, 0, 0, a, 0, 0, 0, a}, 0)
	case FilterContrast:
		return rgb([9]float64{a, 0, 0, 0, a, 0, 0, 0, a}, 0.5-0.5*a)
	case FilterSaturate:
		return rgb([9]float64{
			0.213 + 0.787*a, 0.715 - 0.715*a, 0.072 - 0.072*a,
			0.213 - 0.213*a, 0.715 + 0.285*a, 0.072 - 0.072*a,
			0.213 - 0.213*a, 0.715 - 0.715*a, 0.072 + 0.928*a,
		}, 0)
	case FilterGrayscale:
		g := 1.0 - math.Min(1.0, a)
		return rgb([9]float64{
			0.2126 + 0.7874*g, 0.7152 - 0.7152*g, 0.0722 - 0.0722*g,
			0.2126 - 0.2126*g, 0.7152 + 0.2848*g, 0.0722 - 0.0722*g,
			0.2126 - 0.2126*g, 0.7152 - 0.7152*g, 0.0722 + 0.9278*g,
		}, 0)
	case FilterSepia:
		s := 1.0 - math.Min(1.0, a)
		return rgb([9]float64{
			0.393 + 0.607*s, 0.769 - 0.769*s, 0.189 - 0.189*s,
			0.349 - 0.349*s, 0.686 + 0.314*s, 0.168 - 0.168*s,
			0.272 - 0.272*s, 0.534 - 0.534*s, 0.131 + 0.869*s,
		}, 0)
	case FilterInvert:
		inv := math.Min(1.0, a)
		return rgb([9]float64{1 - 2*inv, 0, 0, 0, 1 - 2*inv, 0, 0, 0, 1 - 2*inv}, inv)
	case FilterOpacity:
		return [20]float64{
			1, 0, 0, 0, 0,
			0, 1, 0, 0, 0,
			0, 0, 1, 0, 0,
			0, 0, 0, math.Min(1.0, a), 0,
		}
	default:
		return rgb([9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}, 0)
	}
}

// HueRotateMatrix computes the 4x5 color matrix for CSS hue-rotate(angleRad).
func HueRotateMatrix(angle float64) [20]float64 {
	c := math.Cos(angle)
	s := math.Sin(angle)
	return [20]float64{
		0.213 + c*0.787 - s*0.213, 0.715 - c*0.715 - s*0.715, 0.072 - c*0.072 + s*0.928, 0, 0,
		0.213 - c*0.213 + s*0.143, 0.715 + c*0.285 + s*0.140, 0.072 - c*0.072 - s*0.283, 0, 0,
		0.213 - c*0.213 - s*0.787, 0.715 - c*0.715 + s*0.715, 0.072 + c*0.928 + s*0.072, 0, 0,
		0, 0, 0, 1, 0,
	}
}

// ParseFilter parses a CSS filter list string.
func ParseFilter(text string) ([]FilterStep, error) {
	t := strings.TrimSpace(text)
	if t == "" || strings.EqualFold(t, "none") {
		return nil, nil
	}
	r := ValueReader{Property: "filter", Text: t}
	toks, err := r.Tokens()
	if err != nil {
		return nil, err
	}
	var out []FilterStep
	for _, tok := range toks {
		if tok.Kind != TokFunction {
			return nil, r.Fail("expected filter functions")
		}
		fn := ColorFilterFunction(tok.Text)
		switch fn {
		case FilterBrightness, FilterContrast, FilterSaturate, FilterGrayscale, FilterSepia, FilterInvert, FilterOpacity:
			amount := 1.0
			if len(tok.Args) > 0 && len(tok.Args[0]) > 0 {
				arg := tok.Args[0][0]
				if arg.Kind == TokPercent {
					amount = arg.Num / 100.0
				} else {
					amount, err = r.Number(arg)
					if err != nil {
						return nil, err
					}
				}
			}
			if !(amount >= 0) {
				return nil, r.Fail(fmt.Sprintf("%s() takes an amount of 0 or more", tok.Text))
			}
			out = append(out, FilterStep{Kind: FilterStepColor, Matrix: ColorFilterMatrix(fn, amount)})
		default:
			switch tok.Text {
			case "blur":
				if len(tok.Args) != 1 || len(tok.Args[0]) != 1 {
					return nil, r.Fail("blur() needs a length in px")
				}
				l, err := r.Length(tok.Args[0][0], false, false)
				if err != nil || l.Kind != LengthPx {
					return nil, r.Fail("blur() needs a length in px")
				}
				out = append(out, FilterStep{Kind: FilterStepBlur, Blur: l.Value})
			case "drop-shadow":
				var flat []Token
				for _, g := range tok.Args {
					flat = append(flat, g...)
				}
				sh, err := r.Shadow(flat)
				if err != nil {
					return nil, err
				}
				out = append(out, FilterStep{Kind: FilterStepDropShadow, Shadow: sh})
			case "hue-rotate":
				ang := 0.0
				if len(tok.Args) > 0 && len(tok.Args[0]) > 0 {
					ang, err = r.Angle(tok.Args[0][0])
					if err != nil {
						return nil, err
					}
				}
				out = append(out, FilterStep{Kind: FilterStepColor, Matrix: HueRotateMatrix(ang)})
			default:
				return nil, r.Fail(fmt.Sprintf("%s() is not supported", tok.Text))
			}
		}
	}
	return out, nil
}

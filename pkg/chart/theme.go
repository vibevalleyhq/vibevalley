package chart

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ThemePalette holds concrete colors matching VibeValley's warm workbench aesthetic.
type ThemePalette struct {
	Background        string
	Surface           string
	Text              string
	TextMuted         string
	TextFaint         string
	Axis              string
	Grid              string
	Border            string
	Annotation        string
	Negative          string
	Series            []string
	HeatmapSequential [5]string
	HeatmapDiverging  [5]string
	FontFamily        string
}

const defaultFontFamily = "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', 'Hiragino Sans GB', 'Noto Sans CJK SC', sans-serif"

// LightPalette returns VibeValley's warm light workbench palette.
func LightPalette() ThemePalette {
	return ThemePalette{
		Background: "#fcfcfb",
		Surface:    "#f6f5f3",
		Text:       "#1c1917",
		TextMuted:  "#5e5852",
		TextFaint:  "#716a64",
		Axis:       "#c5bfb7",
		Grid:       "#eae7e2",
		Border:     "#dedad4",
		Annotation: "#94531f",
		Negative:   "#a83a2c",
		Series: []string{
			"#4d7a2a", // leaf accent
			"#2c6aa3", // water
			"#d99226", // wheat
			"#b54534", // berry
			"#7b5b8c", // plum
			"#2d857a", // pond teal
			"#8f6239", // bark
			"#cf6d49", // terracotta
		},
		HeatmapSequential: [5]string{
			"#f6f4ee",
			"#d8e6c3",
			"#a4c678",
			"#6b9940",
			"#3b6125",
		},
		HeatmapDiverging: [5]string{
			"#a83a2c",
			"#df9a8d",
			"#f6f5f3",
			"#8cb6d9",
			"#2c6aa3",
		},
		FontFamily: defaultFontFamily,
	}
}

// DarkPalette returns VibeValley's warm dark workbench palette.
func DarkPalette() ThemePalette {
	return ThemePalette{
		Background: "#151413",
		Surface:    "#1b1a18",
		Text:       "#ecebe8",
		TextMuted:  "#a9a49e",
		TextFaint:  "#8b867f",
		Axis:       "#4b4742",
		Grid:       "#2a2825",
		Border:     "#34312d",
		Annotation: "#e0a062",
		Negative:   "#e47d6d",
		Series: []string{
			"#8dbb5c", // leaf
			"#6aa6dc", // water
			"#e5a93c", // wheat
			"#e47d6d", // berry
			"#b494c8", // plum
			"#5ec2b3", // teal
			"#c99b6d", // bark
			"#f09278", // coral
		},
		HeatmapSequential: [5]string{
			"#201f1d",
			"#2c3d23",
			"#496933",
			"#74a046",
			"#b4d685",
		},
		HeatmapDiverging: [5]string{
			"#e47d6d",
			"#8d473d",
			"#252320",
			"#3a6285",
			"#6aa6dc",
		},
		FontFamily: defaultFontFamily,
	}
}

// SeriesColor resolves the concrete hex series color for the given index and optional custom palette.
func (p *ThemePalette) SeriesColor(index int, customPalette []string) string {
	if len(customPalette) > 0 {
		raw := customPalette[index%len(customPalette)]
		if hex, ok := CanonicalHex(raw); ok {
			return hex
		}
		return raw
	}
	if len(p.Series) == 0 {
		return "#4d7a2a"
	}
	raw := p.Series[index%len(p.Series)]
	if hex, ok := CanonicalHex(raw); ok {
		return hex
	}
	return raw
}

// SequentialStops parses the 5-stop sequential heatmap palette.
func (p *ThemePalette) SequentialStops() [5]RGB {
	var stops [5]RGB
	for i, c := range p.HeatmapSequential {
		rgb, ok := ParseRGB(c)
		if !ok {
			rgb = NewRGB(0x74, 0xa0, 0x46)
		}
		stops[i] = rgb
	}
	return stops
}

// DivergingStops parses the 5-stop diverging heatmap palette.
func (p *ThemePalette) DivergingStops() [5]RGB {
	var stops [5]RGB
	for i, c := range p.HeatmapDiverging {
		rgb, ok := ParseRGB(c)
		if !ok {
			rgb = NewRGB(0x74, 0xa0, 0x46)
		}
		stops[i] = rgb
	}
	return stops
}

// ThemeMode controls whether emitted SVG uses concrete resolved hex colors
// or CSS custom properties with concrete fallbacks.
type ThemeMode struct {
	Palette      *ThemePalette
	CSSVariables bool
}

// ThemeLight returns a resolved light theme mode.
func ThemeLight() ThemeMode {
	p := LightPalette()
	return ThemeMode{Palette: &p}
}

// ThemeDark returns a resolved dark theme mode.
func ThemeDark() ThemeMode {
	p := DarkPalette()
	return ThemeMode{Palette: &p}
}

// ThemeResolved returns a resolved theme mode with a custom palette.
func ThemeResolved(palette ThemePalette) ThemeMode {
	p := palette
	return ThemeMode{Palette: &p}
}

// ThemeCSSVariables returns a theme mode that emits CSS variables with light fallbacks.
func ThemeCSSVariables() ThemeMode {
	return ThemeMode{CSSVariables: true}
}

// paintTokens are the internal resolved paint tokens used during SVG and Painter emission.
type paintTokens struct {
	background string
	surface    string
	text       string
	textMuted  string
	textFaint  string
	axis       string
	grid       string
	border     string
	annotation string
	negative   string
	fontFamily string
	palette    ThemePalette
	cssVars    bool
}

func paintTokensFromMode(mode ThemeMode) paintTokens {
	if mode.CSSVariables {
		fallback := LightPalette()
		return paintTokens{
			background: fmt.Sprintf("var(--vv-chart-bg, %s)", fallback.Background),
			surface:    fmt.Sprintf("var(--vv-chart-surface, %s)", fallback.Surface),
			text:       fmt.Sprintf("var(--vv-chart-text, %s)", fallback.Text),
			textMuted:  fmt.Sprintf("var(--vv-chart-text-muted, %s)", fallback.TextMuted),
			textFaint:  fmt.Sprintf("var(--vv-chart-text-faint, %s)", fallback.TextFaint),
			axis:       fmt.Sprintf("var(--vv-chart-axis, %s)", fallback.Axis),
			grid:       fmt.Sprintf("var(--vv-chart-grid, %s)", fallback.Grid),
			border:     fmt.Sprintf("var(--vv-chart-border, %s)", fallback.Border),
			annotation: fmt.Sprintf("var(--vv-chart-annotation, %s)", fallback.Annotation),
			negative:   fmt.Sprintf("var(--vv-chart-negative, %s)", fallback.Negative),
			fontFamily: fmt.Sprintf("var(--vv-chart-font, %s)", fallback.FontFamily),
			palette:    fallback,
			cssVars:    true,
		}
	}

	var p ThemePalette
	if mode.Palette != nil {
		p = *mode.Palette
	} else {
		p = LightPalette()
	}
	return paintTokens{
		background: canonicalOr(p.Background),
		surface:    canonicalOr(p.Surface),
		text:       canonicalOr(p.Text),
		textMuted:  canonicalOr(p.TextMuted),
		textFaint:  canonicalOr(p.TextFaint),
		axis:       canonicalOr(p.Axis),
		grid:       canonicalOr(p.Grid),
		border:     canonicalOr(p.Border),
		annotation: canonicalOr(p.Annotation),
		negative:   canonicalOr(p.Negative),
		fontFamily: p.FontFamily,
		palette:    p,
		cssVars:    false,
	}
}

func (t *paintTokens) seriesColor(index int, explicit *string, specPalette []string) string {
	if explicit != nil {
		return canonicalOr(*explicit)
	}
	concrete := t.palette.SeriesColor(index, specPalette)
	if t.cssVars && len(specPalette) == 0 {
		return fmt.Sprintf("var(--vv-chart-series-%d, %s)", (index%8)+1, concrete)
	}
	return concrete
}

func (t *paintTokens) concreteSeriesRGB(index int, explicit *string, specPalette []string) RGB {
	var raw string
	if explicit != nil {
		raw = *explicit
	} else {
		raw = t.palette.SeriesColor(index, specPalette)
	}
	if rgb, ok := ParseRGB(raw); ok {
		return rgb
	}
	return NewRGB(0x4d, 0x7a, 0x2a)
}

func canonicalOr(color string) string {
	if hex, ok := CanonicalHex(color); ok {
		return hex
	}
	return strings.TrimSpace(color)
}

// RGB represents a concrete sRGB color with 8-bit channels.
type RGB struct {
	R uint8
	G uint8
	B uint8
}

// NewRGB constructs an RGB color.
func NewRGB(r, g, b uint8) RGB {
	return RGB{R: r, G: g, B: b}
}

// ToHex formats the color as `#rrggbb`.
func (c RGB) ToHex() string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// RelativeLuminance returns WCAG 2.1 relative luminance in `[0.0, 1.0]`.
func (c RGB) RelativeLuminance() float64 {
	channel := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

// ContrastRatio returns WCAG 2.1 contrast ratio against another color (`1.0` to `21.0`).
func (c RGB) ContrastRatio(other RGB) float64 {
	l1 := c.RelativeLuminance()
	l2 := other.RelativeLuminance()
	hi, lo := l1, l2
	if l2 > l1 {
		hi, lo = l2, l1
	}
	return (hi + 0.05) / (lo + 0.05)
}

// ContrastInk picks whichever of darkInk or lightInk yields higher WCAG contrast on c.
func (c RGB) ContrastInk(darkInk, lightInk string) string {
	dark, ok := ParseRGB(darkInk)
	if !ok {
		dark = NewRGB(0x1c, 0x19, 0x17)
	}
	light, ok := ParseRGB(lightInk)
	if !ok {
		light = NewRGB(0xfc, 0xfc, 0xfb)
	}
	if c.ContrastRatio(dark) >= c.ContrastRatio(light) {
		return darkInk
	}
	return lightInk
}

// Lerp linearly interpolates between c and other for t in `[0.0, 1.0]`.
func (c RGB) Lerp(other RGB, t float64) RGB {
	t = clampFloat(t, 0.0, 1.0)
	mix := func(a, b uint8) uint8 {
		v := math.Round(float64(a) + (float64(b)-float64(a))*t)
		return uint8(clampFloat(v, 0.0, 255.0))
	}
	return NewRGB(mix(c.R, other.R), mix(c.G, other.G), mix(c.B, other.B))
}

// InterpolateRamp interpolates across an ordered multi-stop palette for t in `[0.0, 1.0]`.
func InterpolateRamp(stops []RGB, t float64) RGB {
	if len(stops) == 0 {
		return NewRGB(0x74, 0xa0, 0x46)
	}
	if len(stops) == 1 {
		return stops[0]
	}
	clamped := clampFloat(t, 0.0, 1.0)
	scaled := clamped * float64(len(stops)-1)
	idx := min(int(math.Floor(scaled)), len(stops)-2)
	localT := scaled - float64(idx)
	return stops[idx].Lerp(stops[idx+1], localT)
}

// ParseRGB parses `#rgb`, `#rrggbb`, `rgb(r, g, b)`, `rgba(r, g, b, a)`, or common SVG named colors.
func ParseRGB(input string) (RGB, bool) {
	s := strings.TrimSpace(input)
	if hex, ok := strings.CutPrefix(s, "#"); ok {
		switch len(hex) {
		case 3:
			r, okR := parseHexNibble(hex[0])
			g, okG := parseHexNibble(hex[1])
			b, okB := parseHexNibble(hex[2])
			if okR && okG && okB {
				return NewRGB(r*17, g*17, b*17), true
			}
			return RGB{}, false
		case 6:
			r, errR := strconv.ParseUint(hex[0:2], 16, 8)
			g, errG := strconv.ParseUint(hex[2:4], 16, 8)
			b, errB := strconv.ParseUint(hex[4:6], 16, 8)
			if errR == nil && errG == nil && errB == nil {
				return NewRGB(uint8(r), uint8(g), uint8(b)), true
			}
			return RGB{}, false
		default:
			return RGB{}, false
		}
	}

	lower := strings.ToLower(s)
	if inner, ok := strings.CutPrefix(lower, "rgb("); ok {
		if inner, ok = strings.CutSuffix(inner, ")"); ok {
			parts := strings.Split(inner, ",")
			if len(parts) == 3 {
				r, errR := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 8)
				g, errG := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 8)
				b, errB := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 8)
				if errR == nil && errG == nil && errB == nil {
					return NewRGB(uint8(r), uint8(g), uint8(b)), true
				}
			}
			return RGB{}, false
		}
	}

	if inner, ok := strings.CutPrefix(lower, "rgba("); ok {
		if inner, ok = strings.CutSuffix(inner, ")"); ok {
			parts := strings.Split(inner, ",")
			if len(parts) == 4 {
				r, errR := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 8)
				g, errG := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 8)
				b, errB := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 8)
				a, errA := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
				if errR == nil && errG == nil && errB == nil && errA == nil && isFinite(a) && a >= 0.0 && a <= 1.0 {
					return NewRGB(uint8(r), uint8(g), uint8(b)), true
				}
			}
			return RGB{}, false
		}
	}

	return namedColorRGB(lower)
}

// ValidateColor validates a user-supplied color string against a strict safe SVG color subset.
// Rejects CSS variables, `url(...)`, `color-mix(...)`, quotes, semicolons, and script payloads.
func ValidateColor(field, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return errInvalidColor(field, value, "color cannot be empty")
	}
	if len(trimmed) > 64 {
		return errInvalidColor(field, value, "color exceeds maximum length of 64 characters")
	}
	if _, ok := ParseRGB(trimmed); ok {
		return nil
	}
	return errInvalidColor(field, value, "expected #rgb, #rrggbb, rgb(r,g,b), rgba(r,g,b,a), or a standard SVG color name")
}

// CanonicalHex canonicalizes a validated color into `#rrggbb`.
func CanonicalHex(value string) (string, bool) {
	rgb, ok := ParseRGB(value)
	if !ok {
		return "", false
	}
	return rgb.ToHex(), true
}

func parseHexNibble(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func namedColorRGB(name string) (RGB, bool) {
	switch name {
	case "black":
		return NewRGB(0x00, 0x00, 0x00), true
	case "white":
		return NewRGB(0xff, 0xff, 0xff), true
	case "red":
		return NewRGB(0xff, 0x00, 0x00), true
	case "green":
		return NewRGB(0x00, 0x80, 0x00), true
	case "blue":
		return NewRGB(0x00, 0x00, 0xff), true
	case "yellow":
		return NewRGB(0xff, 0xff, 0x00), true
	case "orange":
		return NewRGB(0xff, 0xa5, 0x00), true
	case "purple":
		return NewRGB(0x80, 0x00, 0x80), true
	case "pink":
		return NewRGB(0xff, 0xc0, 0xcb), true
	case "cyan", "aqua":
		return NewRGB(0x00, 0xff, 0xff), true
	case "magenta", "fuchsia":
		return NewRGB(0xff, 0x00, 0xff), true
	case "gray", "grey":
		return NewRGB(0x80, 0x80, 0x80), true
	case "darkgray", "darkgrey":
		return NewRGB(0xa9, 0xa9, 0xa9), true
	case "lightgray", "lightgrey":
		return NewRGB(0xd3, 0xd3, 0xd3), true
	case "silver":
		return NewRGB(0xc0, 0xc0, 0xc0), true
	case "maroon":
		return NewRGB(0x80, 0x00, 0x00), true
	case "olive":
		return NewRGB(0x80, 0x80, 0x00), true
	case "lime":
		return NewRGB(0x00, 0xff, 0x00), true
	case "teal":
		return NewRGB(0x00, 0x80, 0x80), true
	case "navy":
		return NewRGB(0x00, 0x00, 0x80), true
	case "indigo":
		return NewRGB(0x4b, 0x00, 0x82), true
	case "violet":
		return NewRGB(0xee, 0x82, 0xee), true
	case "gold":
		return NewRGB(0xff, 0xd7, 0x00), true
	case "coral":
		return NewRGB(0xff, 0x7f, 0x50), true
	case "crimson":
		return NewRGB(0xdc, 0x14, 0x3c), true
	case "tomato":
		return NewRGB(0xff, 0x63, 0x47), true
	case "salmon":
		return NewRGB(0xfa, 0x80, 0x72), true
	case "brown":
		return NewRGB(0xa5, 0x2a, 0x2a), true
	case "chocolate":
		return NewRGB(0xd2, 0x69, 0x1e), true
	case "sienna":
		return NewRGB(0xa0, 0x52, 0x2d), true
	case "tan":
		return NewRGB(0xd2, 0xb4, 0x8c), true
	case "wheat":
		return NewRGB(0xf5, 0xde, 0xb3), true
	case "beige":
		return NewRGB(0xf5, 0xf5, 0xdc), true
	case "ivory":
		return NewRGB(0xff, 0xff, 0xf0), true
	case "khaki":
		return NewRGB(0xf0, 0xe6, 0x8c), true
	case "steelblue":
		return NewRGB(0x46, 0x82, 0xb4), true
	case "royalblue":
		return NewRGB(0x41, 0x69, 0xe1), true
	case "dodgerblue":
		return NewRGB(0x1e, 0x90, 0xff), true
	case "skyblue":
		return NewRGB(0x87, 0xce, 0xeb), true
	case "slateblue":
		return NewRGB(0x6a, 0x5a, 0xcd), true
	case "slategray", "slategrey":
		return NewRGB(0x70, 0x80, 0x90), true
	case "forestgreen":
		return NewRGB(0x22, 0x8b, 0x22), true
	case "seagreen":
		return NewRGB(0x2e, 0x8b, 0x57), true
	case "mediumseagreen":
		return NewRGB(0x3c, 0xb3, 0x71), true
	case "darkgreen":
		return NewRGB(0x00, 0x64, 0x00), true
	case "darkblue":
		return NewRGB(0x00, 0x00, 0x8b), true
	case "darkred":
		return NewRGB(0x8b, 0x00, 0x00), true
	case "darkorange":
		return NewRGB(0xff, 0x8c, 0x00), true
	case "turquoise":
		return NewRGB(0x40, 0xe0, 0xd0), true
	case "plum":
		return NewRGB(0xdd, 0xa0, 0xdd), true
	case "orchid":
		return NewRGB(0xda, 0x70, 0xd6), true
	case "amber":
		return NewRGB(0xff, 0xbf, 0x00), true
	default:
		return RGB{}, false
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// NumericScale is a computed numeric scale with Heckbert Nice-Number tick positions and formatted labels.
type NumericScale struct {
	DomainMin  float64
	DomainMax  float64
	Scale      AxisScale
	Ticks      []float64
	TickLabels []string
}

// BuildNumericScale builds a linear or logarithmic scale from observed data range and axis options.
func BuildNumericScale(dataMin, dataMax float64, axis *AxisSpec, includeZero bool, defaultFormat NumberFormat) NumericScale {
	if axis == nil {
		axis = &AxisSpec{}
	}
	format := axis.Format.effective()
	if format == FormatNumber {
		format = defaultFormat.effective()
	}
	targetTicks := 5
	if axis.TickCount != nil {
		targetTicks = *axis.TickCount
	}
	if targetTicks < 2 {
		targetTicks = 2
	}
	if targetTicks > 50 {
		targetTicks = 50
	}

	switch axis.Scale.effective() {
	case AxisScaleLog:
		return buildLogScale(dataMin, dataMax, axis, format)
	default:
		return buildLinearScale(dataMin, dataMax, axis, includeZero, format, targetTicks)
	}
}

// Normalize maps a domain value to `[0.0, 1.0]` along the scale (not clamped).
func (s *NumericScale) Normalize(value float64) float64 {
	const eps = 2.220446049250313e-16
	switch s.Scale.effective() {
	case AxisScaleLog:
		lo := math.Log10(math.Max(s.DomainMin, 1e-12))
		hi := math.Log10(math.Max(s.DomainMax, 1e-12))
		span := hi - lo
		if math.Abs(span) < eps {
			return 0.5
		}
		return (math.Log10(math.Max(value, 1e-12)) - lo) / span
	default:
		span := s.DomainMax - s.DomainMin
		if math.Abs(span) < eps {
			return 0.5
		}
		return (value - s.DomainMin) / span
	}
}

// Map maps a domain value onto `[rangeStart, rangeEnd]` in SVG coordinates.
func (s *NumericScale) Map(value, rangeStart, rangeEnd float64) float64 {
	t := s.Normalize(value)
	return rangeStart + (rangeEnd-rangeStart)*t
}

// NiceNumber implements Paul Heckbert's "Nice Numbers for Graph Labels" helper.
func NiceNumber(rng float64, round bool) float64 {
	if !isFinite(rng) || rng <= 0.0 {
		return 1.0
	}
	exponent := math.Floor(math.Log10(rng))
	pow10 := math.Pow(10.0, exponent)
	fraction := rng / pow10
	var niceFraction float64
	if round {
		switch {
		case fraction < 1.5:
			niceFraction = 1.0
		case fraction < 3.0:
			niceFraction = 2.0
		case fraction < 7.0:
			niceFraction = 5.0
		default:
			niceFraction = 10.0
		}
	} else {
		switch {
		case fraction <= 1.0:
			niceFraction = 1.0
		case fraction <= 2.0:
			niceFraction = 2.0
		case fraction <= 5.0:
			niceFraction = 5.0
		default:
			niceFraction = 10.0
		}
	}
	return niceFraction * pow10
}

func buildLinearScale(dataMin, dataMax float64, axis *AxisSpec, includeZero bool, format NumberFormat, targetTicks int) NumericScale {
	rawMin := dataMin
	if axis.Min != nil {
		rawMin = *axis.Min
	}
	rawMax := dataMax
	if axis.Max != nil {
		rawMax = *axis.Max
	}

	if includeZero {
		if axis.Min == nil && rawMin > 0.0 {
			rawMin = 0.0
		}
		if axis.Max == nil && rawMax < 0.0 {
			rawMax = 0.0
		}
	}

	if math.Abs(rawMax-rawMin) < 1e-12 {
		if math.Abs(rawMin) < 1e-12 {
			rawMin = 0.0
			rawMax = 1.0
		} else {
			pad := math.Max(math.Abs(rawMin)*0.2, 1.0)
			if axis.Min == nil {
				rawMin -= pad
			}
			if axis.Max == nil {
				rawMax += pad
			}
		}
	}

	rng := NiceNumber(rawMax-rawMin, false)
	denom := max(targetTicks-1, 1)
	step := NiceNumber(rng/float64(denom), true)

	var domainMin, domainMax float64
	if axis.Min != nil {
		domainMin = *axis.Min
	} else {
		domainMin = cleanFloat(math.Floor(rawMin/step)*step, step)
	}
	if axis.Max != nil {
		domainMax = *axis.Max
	} else {
		domainMax = cleanFloat(math.Ceil(rawMax/step)*step, step)
	}

	firstTick := domainMin
	if axis.Min != nil {
		firstTick = math.Ceil(domainMin/step) * step
	}

	var ticks []float64
	eps := step * 1e-6
	cur := firstTick
	for guard := 0; cur <= domainMax+eps && guard < 128; guard++ {
		cleaned := cleanFloat(cur, step)
		if cleaned >= domainMin-eps && cleaned <= domainMax+eps {
			ticks = append(ticks, cleaned)
		}
		cur += step
	}

	if len(ticks) == 0 {
		ticks = append(ticks, cleanFloat(domainMin, step), cleanFloat(domainMax, step))
	}

	labels := make([]string, len(ticks))
	for i, t := range ticks {
		labels[i] = FormatValue(t, format, axis.CurrencySymbol, axis.Decimals)
	}

	return NumericScale{
		DomainMin:  domainMin,
		DomainMax:  domainMax,
		Scale:      AxisScaleLinear,
		Ticks:      ticks,
		TickLabels: labels,
	}
}

func buildLogScale(dataMin, dataMax float64, axis *AxisSpec, format NumberFormat) NumericScale {
	rawMin := dataMin
	if axis.Min != nil {
		rawMin = *axis.Min
	}
	rawMin = math.Max(rawMin, 1e-9)

	rawMax := dataMax
	if axis.Max != nil {
		rawMax = *axis.Max
	}
	rawMax = math.Max(rawMax, rawMin*1.1)

	minExp := int(math.Floor(math.Log10(rawMin)))
	maxExp := int(math.Ceil(math.Log10(rawMax)))

	var domainMin, domainMax float64
	if axis.Min != nil {
		domainMin = *axis.Min
	} else {
		domainMin = math.Pow10(minExp)
	}
	if axis.Max != nil {
		domainMax = *axis.Max
	} else {
		exp := maxExp
		if exp <= minExp {
			exp = minExp + 1
		}
		domainMax = math.Pow10(exp)
	}

	decadeSpan := max(maxExp-minExp, 1)

	var ticks []float64
	if decadeSpan <= 2 {
		mults := [3]float64{1.0, 2.0, 5.0}
		for exp := minExp; exp <= maxExp; exp++ {
			base := math.Pow10(exp)
			for _, mult := range mults {
				v := cleanFloat(base*mult, base*0.1)
				if v >= domainMin*(1.0-1e-9) && v <= domainMax*(1.0+1e-9) {
					ticks = append(ticks, v)
				}
			}
		}
	} else {
		expStep := 1
		if decadeSpan > 10 {
			expStep = int(math.Ceil(float64(decadeSpan) / 6.0))
		}
		for exp := minExp; exp <= maxExp; exp += expStep {
			v := math.Pow10(exp)
			if v >= domainMin*(1.0-1e-9) && v <= domainMax*(1.0+1e-9) {
				ticks = append(ticks, v)
			}
		}
	}

	if len(ticks) == 0 {
		ticks = append(ticks, domainMin, domainMax)
	}

	labels := make([]string, len(ticks))
	for i, t := range ticks {
		labels[i] = FormatValue(t, format, axis.CurrencySymbol, axis.Decimals)
	}

	return NumericScale{
		DomainMin:  domainMin,
		DomainMax:  domainMax,
		Scale:      AxisScaleLog,
		Ticks:      ticks,
		TickLabels: labels,
	}
}

// cleanFloat cleans IEEE-754 rounding artifacts (e.g. `0.30000000000000004`, `-0.0`).
func cleanFloat(value, step float64) float64 {
	decimals := 6
	if step > 0.0 && isFinite(step) {
		d := clampFloat(-math.Floor(math.Log10(step)), 0.0, 8.0)
		decimals = int(d) + 2
	}
	factor := math.Pow10(decimals)
	rounded := math.Round(value*factor) / factor
	if math.Abs(rounded) < 1e-12 {
		return 0.0
	}
	return rounded
}

// FormatValue formats a numeric value according to NumberFormat.
func FormatValue(value float64, format NumberFormat, currencySymbol *string, decimals *uint8) string {
	v := value
	if math.Abs(v) < 1e-12 {
		v = 0.0
	}
	switch format.effective() {
	case FormatCompact:
		return formatCompact(v, decimals)
	case FormatPercent:
		return formatPercent(v, decimals)
	case FormatCurrency:
		sym := "$"
		if currencySymbol != nil {
			sym = *currencySymbol
		}
		sign := ""
		if v < 0.0 {
			sign = "-"
		}
		abs := math.Abs(v)
		var body string
		if abs >= 1_000.0 && decimals == nil {
			body = formatCompact(abs, nil)
		} else {
			body = formatPlainNumber(abs, decimals)
		}
		return sign + sym + body
	case FormatDuration:
		return formatDuration(v)
	default:
		return formatPlainNumber(v, decimals)
	}
}

func formatPlainNumber(value float64, decimals *uint8) string {
	if decimals != nil {
		return withThousandsSep(strconv.FormatFloat(value, 'f', int(*decimals), 64))
	}
	abs := math.Abs(value)
	if abs >= 1e9 || (abs > 0.0 && abs < 1e-4) {
		return formatRustSci2(value)
	}
	if math.Abs(value-math.Round(value)) < 1e-9 {
		return withThousandsSep(strconv.FormatInt(int64(math.Round(value)), 10))
	}
	var raw string
	switch {
	case abs >= 100.0:
		raw = strconv.FormatFloat(value, 'f', 1, 64)
	case abs >= 1.0:
		raw = strconv.FormatFloat(value, 'f', 2, 64)
	default:
		raw = strconv.FormatFloat(value, 'f', 4, 64)
	}
	return withThousandsSep(trimTrailingZeros(raw))
}

// formatRustSci2 formats like Rust `{value:.2e}` (e.g. `1.23e9`, `1.00e-5`).
func formatRustSci2(value float64) string {
	s := strconv.FormatFloat(value, 'e', 2, 64)
	// Go outputs `e+09` or `e-05`; Rust outputs `e9` or `e-5`.
	before, after, ok := strings.Cut(s, "e")
	if !ok {
		return s
	}
	mantissa := before
	expPart := after
	expVal, err := strconv.Atoi(expPart)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%se%d", mantissa, expVal)
}

func formatCompact(value float64, decimals *uint8) string {
	sign := ""
	if value < 0.0 {
		sign = "-"
	}
	abs := math.Abs(value)
	var scaled float64
	var suffix string
	switch {
	case abs >= 1e12:
		scaled, suffix = abs/1e12, "T"
	case abs >= 1e9:
		scaled, suffix = abs/1e9, "B"
	case abs >= 1e6:
		scaled, suffix = abs/1e6, "M"
	case abs >= 1e3:
		scaled, suffix = abs/1e3, "K"
	default:
		return formatPlainNumber(value, decimals)
	}

	var body string
	if decimals != nil {
		body = strconv.FormatFloat(scaled, 'f', int(*decimals), 64)
	} else if scaled >= 100.0 || math.Abs(scaled-math.Round(scaled)) < 1e-9 {
		body = strconv.FormatFloat(scaled, 'f', 0, 64)
	} else {
		body = trimTrailingZeros(strconv.FormatFloat(scaled, 'f', 1, 64))
	}
	return sign + body + suffix
}

func formatPercent(value float64, decimals *uint8) string {
	pct := value * 100.0
	var body string
	if decimals != nil {
		body = strconv.FormatFloat(pct, 'f', int(*decimals), 64)
	} else if math.Abs(pct-math.Round(pct)) < 1e-6 {
		body = strconv.FormatFloat(math.Round(pct), 'f', 0, 64)
	} else {
		body = trimTrailingZeros(strconv.FormatFloat(pct, 'f', 1, 64))
	}
	return body + "%"
}

func formatDuration(seconds float64) string {
	sign := ""
	if seconds < 0.0 {
		sign = "-"
	}
	abs := math.Abs(seconds)
	if abs < 1e-9 {
		return "0s"
	}
	if abs < 0.001 {
		us := abs * 1_000_000.0
		return sign + trimTrailingZeros(strconv.FormatFloat(us, 'f', 1, 64)) + "us"
	}
	if abs < 1.0 {
		ms := abs * 1_000.0
		return sign + trimTrailingZeros(strconv.FormatFloat(ms, 'f', 1, 64)) + "ms"
	}
	if abs < 60.0 {
		return sign + trimTrailingZeros(strconv.FormatFloat(abs, 'f', 1, 64)) + "s"
	}
	if abs < 3600.0 {
		mins := uint64(math.Floor(abs / 60.0))
		rem := uint64(math.Round(abs - float64(mins)*60.0))
		if rem == 0 {
			return fmt.Sprintf("%s%dm", sign, mins)
		}
		return fmt.Sprintf("%s%dm %ds", sign, mins, rem)
	}
	if abs < 86_400.0 {
		hours := abs / 3600.0
		if math.Abs(hours-math.Round(hours)) < 1e-6 {
			return fmt.Sprintf("%s%dh", sign, uint64(math.Round(hours)))
		}
		wholeH := uint64(math.Floor(hours))
		remM := uint64(math.Round((abs - float64(wholeH)*3600.0) / 60.0))
		if remM == 0 {
			return fmt.Sprintf("%s%dh", sign, wholeH)
		}
		return fmt.Sprintf("%s%dh %dm", sign, wholeH, remM)
	}
	days := abs / 86_400.0
	return sign + trimTrailingZeros(strconv.FormatFloat(days, 'f', 1, 64)) + "d"
}

func trimTrailingZeros(s string) string {
	if !strings.ContainsRune(s, '.') {
		return s
	}
	trimmed := strings.TrimRight(s, "0")
	trimmed = strings.TrimRight(trimmed, ".")
	if trimmed == "-0" || trimmed == "" {
		return "0"
	}
	return trimmed
}

func withThousandsSep(num string) string {
	sign := ""
	rest := num
	if after, ok := strings.CutPrefix(num, "-"); ok {
		sign = "-"
		rest = after
	}
	intPart, fracPart, hasFrac := strings.Cut(rest, ".")
	if len(intPart) <= 3 {
		return num
	}
	var out strings.Builder
	out.Grow(len(num) + len(intPart)/3)
	out.WriteString(sign)
	for i := 0; i < len(intPart); i++ {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteByte(intPart[i])
	}
	if hasFrac {
		out.WriteByte('.')
		out.WriteString(fracPart)
	}
	return out.String()
}

// NormRect is a normalized `[0.0, 1.0]` rectangle relative to the rendered chart viewport `(width, height)`.
type NormRect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// NormRectFromSVG converts a pixel-space Rect to a normalized NormRect.
func NormRectFromSVG(r Rect, width, height float64) NormRect {
	w := math.Max(width, 1.0)
	h := math.Max(height, 1.0)
	return NormRect{
		X:      clampFloat(r.X/w, 0.0, 1.0),
		Y:      clampFloat(r.Y/h, 0.0, 1.0),
		Width:  clampFloat(r.Width/w, 0.0, 1.0),
		Height: clampFloat(r.Height/h, 0.0, 1.0),
	}
}

// Contains reports whether normalized point `(nx, ny)` lies within r.
func (r NormRect) Contains(nx, ny float64) bool {
	return nx >= r.X && nx <= r.X+r.Width && ny >= r.Y && ny <= r.Y+r.Height
}

// ChartSeriesMeta preserves series metadata for interactive legends and tooltips.
type ChartSeriesMeta struct {
	Index int
	Name  string
	Color string
}

// ChartDatumHit is a single datum coordinate and formatted telemetry inside a vertical column.
type ChartDatumHit struct {
	SeriesIndex    int
	SeriesName     string
	Color          string
	Value          *float64
	FormattedValue string
	Delta          *float64
	FormattedDelta *string
	XNorm          float64
	YNorm          float64
	RectNorm       *NormRect
}

// ChartColumnHit groups all series values at one X category/coordinate for vertical crosshairs.
type ChartColumnHit struct {
	Index   int
	Label   string
	XNorm   float64
	BandX0  float64
	BandX1  float64
	Entries []ChartDatumHit
}

// PieSectorGeometry holds polar sector metadata for pie/donut slice hit testing.
type PieSectorGeometry struct {
	CXNorm     float64
	CYNorm     float64
	InnerRNorm float64
	OuterRNorm float64
	StartRad   float64
	EndRad     float64
	Percent    float64
}

// ChartPointHit is an individual 2D hit target (horizontal bars, scatter/bubble, pie/donut, heatmap, stats).
type ChartPointHit struct {
	SeriesIndex    int
	SeriesName     string
	Category       string
	Color          string
	Value          float64
	FormattedValue string
	Delta          *float64
	FormattedDelta *string
	XNorm          float64
	YNorm          float64
	RectNorm       *NormRect
	PieSector      *PieSectorGeometry
}

// ChartHoverTarget is the result of hit-testing a normalized `(nx, ny)` cursor position.
type ChartHoverTarget struct {
	Title          string
	CrosshairXNorm *float64
	Entries        []ChartDatumHit
}

// ChartHitMap holds structured hit-test geometry emitted alongside rendered chart output.
type ChartHitMap struct {
	Width      float64
	Height     float64
	Plot       NormRect
	Categories []string
	Series     []ChartSeriesMeta
	Columns    []ChartColumnHit
	Points     []ChartPointHit
}

// NewChartHitMap creates a ChartHitMap for the given viewport dimensions.
func NewChartHitMap(width, height float64) ChartHitMap {
	return ChartHitMap{
		Width:  math.Max(width, 1.0),
		Height: math.Max(height, 1.0),
	}
}

// SetPlot records the normalized plot bounding box.
func (m *ChartHitMap) SetPlot(plot Rect) {
	m.Plot = NormRectFromSVG(plot, m.Width, m.Height)
}

// PushSeries appends a series metadata entry.
func (m *ChartHitMap) PushSeries(index int, name, color string) {
	m.Series = append(m.Series, ChartSeriesMeta{
		Index: index,
		Name:  name,
		Color: color,
	})
}

// NormX normalizes an X pixel coordinate into `[0.0, 1.0]`.
func (m *ChartHitMap) NormX(x float64) float64 {
	return clampFloat(x/m.Width, 0.0, 1.0)
}

// NormY normalizes a Y pixel coordinate into `[0.0, 1.0]`.
func (m *ChartHitMap) NormY(y float64) float64 {
	return clampFloat(y/m.Height, 0.0, 1.0)
}

// NormRect converts pixel coordinates to a normalized NormRect.
func (m *ChartHitMap) NormRect(x, y, w, h float64) NormRect {
	return NormRectFromSVG(Rect{X: x, Y: y, Width: w, Height: h}, m.Width, m.Height)
}

// HitTest resolves the hovered column or point at normalized coordinates `(nx, ny)` in `[0.0, 1.0]`.
// hiddenSeries may be nil when no series are hidden.
func (m *ChartHitMap) HitTest(nx, ny float64, hiddenSeries map[int]struct{}) *ChartHoverTarget {
	if !isFinite(nx) || !isFinite(ny) || nx < 0.0 || nx > 1.0 || ny < 0.0 || ny > 1.0 {
		return nil
	}
	if m.Plot.Width > 0.0 && m.Plot.Height > 0.0 {
		const pad = 0.025
		if nx < m.Plot.X-pad || nx > m.Plot.X+m.Plot.Width+pad || ny < m.Plot.Y-pad || ny > m.Plot.Y+m.Plot.Height+pad {
			return nil
		}
	}

	isHidden := func(idx int) bool {
		if hiddenSeries == nil {
			return false
		}
		_, ok := hiddenSeries[idx]
		return ok
	}

	if len(m.Columns) > 0 {
		var col *ChartColumnHit
		for i := range m.Columns {
			c := &m.Columns[i]
			if nx >= c.BandX0 && nx <= c.BandX1 {
				col = c
				break
			}
		}
		if col == nil {
			bestDist := math.Inf(1)
			for i := range m.Columns {
				c := &m.Columns[i]
				d := math.Abs(c.XNorm - nx)
				if d < bestDist {
					bestDist = d
					col = c
				}
			}
		}
		if col == nil {
			return nil
		}
		var entries []ChartDatumHit
		for _, e := range col.Entries {
			if !isHidden(e.SeriesIndex) && e.Value != nil {
				entries = append(entries, e)
			}
		}
		if len(entries) == 0 {
			return nil
		}
		cx := col.XNorm
		return &ChartHoverTarget{
			Title:          col.Label,
			CrosshairXNorm: &cx,
			Entries:        entries,
		}
	}

	if len(m.Points) > 0 {
		for i := range m.Points {
			p := &m.Points[i]
			if !isHidden(p.SeriesIndex) && p.RectNorm != nil && p.RectNorm.Contains(nx, ny) {
				return pointToTarget(p, nil)
			}
		}

		for i := range m.Points {
			p := &m.Points[i]
			if !isHidden(p.SeriesIndex) && p.PieSector != nil && hitPieSector(p.PieSector, nx, ny, m.Width, m.Height) {
				return pointToTarget(p, nil)
			}
		}

		// Nearest scatter/bubble point in aspect-adjusted distance.
		aspect := m.Width / m.Height
		var best *ChartPointHit
		bestDist := math.Inf(1)
		for i := range m.Points {
			p := &m.Points[i]
			if isHidden(p.SeriesIndex) {
				continue
			}
			dx := (p.XNorm - nx) * aspect
			dy := p.YNorm - ny
			dist := math.Sqrt(dx*dx + dy*dy)
			if dist <= 0.085 && dist < bestDist {
				bestDist = dist
				best = p
			}
		}
		if best != nil {
			cx := best.XNorm
			return pointToTarget(best, &cx)
		}
	}

	return nil
}

func pointToTarget(pt *ChartPointHit, crosshairXNorm *float64) *ChartHoverTarget {
	val := pt.Value
	return &ChartHoverTarget{
		Title:          pt.Category,
		CrosshairXNorm: crosshairXNorm,
		Entries: []ChartDatumHit{
			{
				SeriesIndex:    pt.SeriesIndex,
				SeriesName:     pt.SeriesName,
				Color:          pt.Color,
				Value:          &val,
				FormattedValue: pt.FormattedValue,
				Delta:          pt.Delta,
				FormattedDelta: pt.FormattedDelta,
				XNorm:          pt.XNorm,
				YNorm:          pt.YNorm,
				RectNorm:       pt.RectNorm,
			},
		},
	}
}

func hitPieSector(sec *PieSectorGeometry, nx, ny, width, height float64) bool {
	minDim := math.Max(math.Min(width, height), 1.0)
	dx := (nx - sec.CXNorm) * (width / minDim)
	dy := (ny - sec.CYNorm) * (height / minDim)
	r := math.Hypot(dx, dy)
	if r < sec.InnerRNorm || r > sec.OuterRNorm {
		return false
	}
	const fracPi2 = math.Pi / 2.0
	const tau = 2.0 * math.Pi
	angle := math.Atan2(dy, dx)
	// Pie starts at -FRAC_PI_2 and sweeps clockwise through TAU.
	for angle < -fracPi2-1e-6 {
		angle += tau
	}
	for angle > sec.EndRad+1e-6 && angle-tau >= -fracPi2-1e-6 {
		angle -= tau
	}
	return angle >= sec.StartRad-1e-6 && angle <= sec.EndRad+1e-6
}

// formatValueAndDelta computes delta against the previous non-null value in the same series and formats both.
func formatValueAndDelta(val float64, prevVal *float64, fmtKind NumberFormat, axis *AxisSpec) (string, *float64, *string) {
	effFmt := axis.Format.effective()
	if effFmt == FormatNumber {
		effFmt = fmtKind.effective()
	}
	formattedValue := FormatValue(val, effFmt, axis.CurrencySymbol, axis.Decimals)
	if prevVal == nil {
		return formattedValue, nil, nil
	}
	d := val - *prevVal
	if !isFinite(d) {
		return formattedValue, nil, nil
	}
	sign := ""
	if d > 0.0 {
		sign = "+"
	}
	body := FormatValue(d, effFmt, axis.CurrencySymbol, axis.Decimals)
	formattedDelta := sign + body
	return formattedValue, &d, &formattedDelta
}

type columnBand struct {
	xNorm  float64
	bandX0 float64
	bandX1 float64
}

// buildColumnBands builds uniform column horizontal hit bands `[bandX0, bandX1]` inside plot.
func buildColumnBands(xCoords []float64, plot Rect, width float64) []columnBand {
	w := math.Max(width, 1.0)
	count := len(xCoords)
	if count == 0 {
		return nil
	}
	bands := make([]columnBand, count)
	for i := range count {
		x := xCoords[i]
		left := plot.X
		if i > 0 {
			left = (xCoords[i-1] + x) * 0.5
		}
		right := plot.Right()
		if i+1 < count {
			right = (x + xCoords[i+1]) * 0.5
		}
		bands[i] = columnBand{
			xNorm:  clampFloat(x/w, 0.0, 1.0),
			bandX0: clampFloat(left/w, 0.0, 1.0),
			bandX1: clampFloat(right/w, 0.0, 1.0),
		}
	}
	return bands
}

package chart

import (
	"fmt"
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

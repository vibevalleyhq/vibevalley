package canvas

import "math"

// PresetSwatch defines border, tinted fill, and label colors for a JSON Canvas preset color.
type PresetSwatch struct {
	Border      RGBA8
	Fill        RGBA8
	FillOpacity float64
	Label       RGBA8
}

// ThemePalette holds all colors used to render a JSON Canvas document.
type ThemePalette struct {
	Background       RGBA8
	DotColor         RGBA8
	CardFill         RGBA8
	CardBorder       RGBA8
	GroupFill        RGBA8
	GroupFillOpacity float64
	GroupBorder      RGBA8
	GroupLabelBg     RGBA8
	Text             RGBA8
	Muted            RGBA8
	Link             RGBA8
	Edge             RGBA8
	EdgeLabelBg      RGBA8
	Presets          [6]PresetSwatch
}

func makeSwatch(border uint32, fillOpacity float64, label uint32) PresetSwatch {
	color := RGBA8FromHexU32(border)
	return PresetSwatch{
		Border:      color,
		Fill:        color,
		FillOpacity: fillOpacity,
		Label:       RGBA8FromHexU32(label),
	}
}

// LightPalette returns the default light theme palette.
func LightPalette() ThemePalette {
	return ThemePalette{
		Background:       RGBA8FromHexU32(0xfafafa),
		DotColor:         RGBA8FromHexU32(0xdedee2),
		CardFill:         RGBA8FromHexU32(0xffffff),
		CardBorder:       RGBA8FromHexU32(0xd4d4d8),
		GroupFill:        RGBA8FromHexU32(0xf0f0f3),
		GroupFillOpacity: 0.65,
		GroupBorder:      RGBA8FromHexU32(0xc4c4cc),
		GroupLabelBg:     RGBA8FromHexU32(0xededf0),
		Text:             RGBA8FromHexU32(0x171717),
		Muted:            RGBA8FromHexU32(0x6b6b6b),
		Link:             RGBA8FromHexU32(0x0060e2),
		Edge:             RGBA8FromHexU32(0x71717a),
		EdgeLabelBg:      RGBA8FromHexU32(0xffffff),
		Presets: [6]PresetSwatch{
			makeSwatch(0xd9383a, 0.09, 0xa61f22),
			makeSwatch(0xe6730e, 0.10, 0xa84e00),
			makeSwatch(0xd4a017, 0.12, 0x8a6500),
			makeSwatch(0x1e8a4f, 0.09, 0x146338),
			makeSwatch(0x0b8576, 0.09, 0x075e54),
			makeSwatch(0x8a35d6, 0.09, 0x6421a3),
		},
	}
}

// DarkPalette returns the default dark theme palette.
func DarkPalette() ThemePalette {
	return ThemePalette{
		Background:       RGBA8FromHexU32(0x111113),
		DotColor:         RGBA8FromHexU32(0x27272b),
		CardFill:         RGBA8FromHexU32(0x1b1b1f),
		CardBorder:       RGBA8FromHexU32(0x323238),
		GroupFill:        RGBA8FromHexU32(0x18181c),
		GroupFillOpacity: 0.72,
		GroupBorder:      RGBA8FromHexU32(0x3a3a42),
		GroupLabelBg:     RGBA8FromHexU32(0x242429),
		Text:             RGBA8FromHexU32(0xededed),
		Muted:            RGBA8FromHexU32(0x94949c),
		Link:             RGBA8FromHexU32(0x6ea8fe),
		Edge:             RGBA8FromHexU32(0x8e8e98),
		EdgeLabelBg:      RGBA8FromHexU32(0x1b1b1f),
		Presets: [6]PresetSwatch{
			makeSwatch(0xff6b6b, 0.14, 0xffa496),
			makeSwatch(0xf28a2e, 0.14, 0xf7b06e),
			makeSwatch(0xe8c547, 0.14, 0xf2da7e),
			makeSwatch(0x41bd74, 0.14, 0x7ae0a3),
			makeSwatch(0x4fc3b4, 0.14, 0x85dfd3),
			makeSwatch(0xb48ef5, 0.15, 0xd5bcf9),
		},
	}
}

// Preset returns the PresetSwatch for color.
func (p *ThemePalette) Preset(color PresetColor) PresetSwatch {
	return p.Presets[color.Index()]
}

// ResolveColor resolves a CanvasColor to an RGBA8 stroke/accent color.
func (p *ThemePalette) ResolveColor(color *CanvasColor) RGBA8 {
	if color == nil {
		return p.CardBorder
	}
	if color.IsPreset {
		return p.Preset(color.Preset).Border
	}
	if rgba, ok := color.ToHexRGBA(); ok {
		return rgba
	}
	return p.CardBorder
}

type resolvedTint struct {
	Color   RGBA8
	Opacity float64
}

func (p *ThemePalette) resolveSwatch(color *CanvasColor, defaultBorder RGBA8) (border RGBA8, tint *resolvedTint, label RGBA8) {
	if color == nil {
		return defaultBorder, nil, p.Text
	}
	if color.IsPreset {
		s := p.Preset(color.Preset)
		return s.Border, &resolvedTint{Color: s.Fill, Opacity: s.FillOpacity}, s.Label
	}
	rgba, ok := color.ToHexRGBA()
	if !ok {
		rgba = defaultBorder
	}
	tintOpacity := math.Min(0.28, math.Max(0.04, 0.12*rgba.Opacity()))
	return rgba, &resolvedTint{Color: rgba, Opacity: tintOpacity}, rgba
}

// ThemeKind selects the built-in or custom canvas rendering theme.
type ThemeKind uint8

const (
	ThemeLight ThemeKind = iota
	ThemeDark
	ThemeCustom
)

// SvgTheme configures the palette used during SVG/PNG/Painter rendering.
type SvgTheme struct {
	Kind   ThemeKind
	Custom *ThemePalette
}

// Palette returns the resolved ThemePalette.
func (t SvgTheme) Palette() ThemePalette {
	switch t.Kind {
	case ThemeDark:
		return DarkPalette()
	case ThemeCustom:
		if t.Custom != nil {
			return *t.Custom
		}
		return LightPalette()
	default:
		return LightPalette()
	}
}

// EdgeStrokeStyle configures solid or dashed edge strokes.
type EdgeStrokeStyle struct {
	Dashed bool
	Dash   float64
	Gap    float64
}

// SolidStroke returns a solid EdgeStrokeStyle.
func SolidStroke() EdgeStrokeStyle {
	return EdgeStrokeStyle{}
}

// DashedStroke returns a dashed EdgeStrokeStyle with dash and gap lengths.
func DashedStroke(dash, gap float64) EdgeStrokeStyle {
	return EdgeStrokeStyle{Dashed: true, Dash: dash, Gap: gap}
}

// ExplicitSize overrides the intrinsic viewBox pixel dimensions.
type ExplicitSize struct {
	Width  uint32
	Height uint32
}

// SvgRenderOptions controls canvas SVG/PNG/Painter rendering.
type SvgRenderOptions struct {
	Theme           SvgTheme
	Padding         float64
	ShowGrid        bool
	GridSpacing     float64
	EdgeStroke      EdgeStrokeStyle
	DashedEdges     map[EdgeID]struct{}
	EdgeStrokeWidth float64
	CornerRadius    float64
	FontFamily      string
	FontSize        float64
	ArrowConfig     ArrowConfig
	ExplicitSize    *ExplicitSize
}

// DefaultRenderOptions returns light-mode SvgRenderOptions matching v-canvas defaults.
func DefaultRenderOptions() SvgRenderOptions {
	return SvgRenderOptions{
		Theme:           SvgTheme{Kind: ThemeLight},
		Padding:         40.0,
		ShowGrid:        true,
		GridSpacing:     20.0,
		EdgeStroke:      SolidStroke(),
		EdgeStrokeWidth: 2.0,
		CornerRadius:    8.0,
		FontFamily:      "-apple-system, BlinkMacSystemFont, Helvetica Neue, Arial, sans-serif",
		FontSize:        14.0,
		ArrowConfig:     DefaultArrowConfig(),
	}
}

// LightRenderOptions returns light-mode render options.
func LightRenderOptions() SvgRenderOptions {
	return DefaultRenderOptions()
}

// DarkRenderOptions returns dark-mode render options.
func DarkRenderOptions() SvgRenderOptions {
	opts := DefaultRenderOptions()
	opts.Theme = SvgTheme{Kind: ThemeDark}
	return opts
}

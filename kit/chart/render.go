package chart

import "strings"

// RenderOptions controls chart rendering (theme mode and pluggable text measurer).
type RenderOptions struct {
	Theme    ThemeMode
	Measurer TextMeasurer
}

// DefaultRenderOptions returns light-theme rendering options with DefaultTextMeasurer.
func DefaultRenderOptions() RenderOptions {
	return RenderOptions{
		Theme:    ThemeLight(),
		Measurer: DefaultTextMeasurer{},
	}
}

// LightRenderOptions returns light-theme rendering options.
func LightRenderOptions() RenderOptions {
	return DefaultRenderOptions()
}

// DarkRenderOptions returns dark-theme rendering options.
func DarkRenderOptions() RenderOptions {
	return RenderOptions{
		Theme:    ThemeDark(),
		Measurer: DefaultTextMeasurer{},
	}
}

// WithTheme returns a copy of RenderOptions using theme.
func (o RenderOptions) WithTheme(theme ThemeMode) RenderOptions {
	o.Theme = theme
	return o
}

// WithMeasurer returns a copy of RenderOptions using measurer.
func (o RenderOptions) WithMeasurer(measurer TextMeasurer) RenderOptions {
	o.Measurer = measurer
	return o
}

func resolveRenderOptions(opts *RenderOptions) RenderOptions {
	if opts == nil {
		return DefaultRenderOptions()
	}
	resolved := *opts
	if !resolved.Theme.CSSVariables && resolved.Theme.Palette == nil {
		resolved.Theme = ThemeLight()
	}
	if resolved.Measurer == nil {
		resolved.Measurer = DefaultTextMeasurer{}
	}
	return resolved
}

// RenderedChart is the output of rendering a chart specification into pure SVG plus hit-test geometry.
type RenderedChart struct {
	SVG    string
	Width  float64
	Height float64
	HitMap ChartHitMap
}

// Render validates and renders a typed ChartSpec to pure SVG and a ChartHitMap.
func Render(spec *ChartSpec, opts *RenderOptions) (*RenderedChart, error) {
	if err := ValidateSpec(spec); err != nil {
		return nil, err
	}
	ro := resolveRenderOptions(opts)
	width, height := spec.ResolvedDimensions()
	tokens := paintTokensFromMode(ro.Theme)
	svg := newSVGBuilder(width, height, spec.Title, tokens.fontFamily)
	if spec.Title != nil && strings.TrimSpace(*spec.Title) != "" {
		svg.titleElement(strings.TrimSpace(*spec.Title))
	}

	ctx := drawCtx{
		width:    width,
		height:   height,
		tokens:   &tokens,
		measurer: ro.Measurer,
	}
	hitMap := renderKind(spec, ctx, svg)

	return &RenderedChart{
		SVG:    svg.finish(),
		Width:  width,
		Height: height,
		HitMap: hitMap,
	}, nil
}

// RenderJSON parses JSON/JSONC input, validates it, and renders SVG + hit map.
func RenderJSON(input string, opts *RenderOptions) (*RenderedChart, error) {
	spec, err := ParseSpec(input)
	if err != nil {
		return nil, err
	}
	return Render(spec, opts)
}

// RenderSVG validates and renders a ChartSpec to a pure SVG string.
func RenderSVG(spec *ChartSpec, opts *RenderOptions) (string, error) {
	res, err := Render(spec, opts)
	if err != nil {
		return "", err
	}
	return res.SVG, nil
}

// RenderHitMap validates and computes the ChartHitMap for a ChartSpec without formatting SVG text.
func RenderHitMap(spec *ChartSpec, opts *RenderOptions) (ChartHitMap, error) {
	if err := ValidateSpec(spec); err != nil {
		return ChartHitMap{}, err
	}
	ro := resolveRenderOptions(opts)
	width, height := spec.ResolvedDimensions()
	tokens := paintTokensFromMode(ro.Theme)
	ctx := drawCtx{
		width:    width,
		height:   height,
		tokens:   &tokens,
		measurer: ro.Measurer,
	}
	return renderKind(spec, ctx, noopSink{}), nil
}

func renderKind(spec *ChartSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	switch spec.Kind.Type {
	case ChartTypeBar:
		return renderBar(spec, spec.Kind.Bar, ctx, sink)
	case ChartTypeLine:
		return renderLine(spec, spec.Kind.Line, ctx, sink)
	case ChartTypeArea:
		return renderArea(spec, spec.Kind.Area, ctx, sink)
	case ChartTypeScatter:
		return renderScatter(spec, spec.Kind.Scatter, false, ctx, sink)
	case ChartTypeBubble:
		return renderScatter(spec, spec.Kind.Bubble, true, ctx, sink)
	case ChartTypePie:
		return renderPie(spec, spec.Kind.Pie, false, ctx, sink)
	case ChartTypeDonut:
		return renderPie(spec, spec.Kind.Donut, true, ctx, sink)
	case ChartTypeCombo:
		return renderCombo(spec, spec.Kind.Combo, ctx, sink)
	case ChartTypeHeatmap:
		return renderHeatmap(spec, spec.Kind.Heatmap, ctx, sink)
	case ChartTypeBoxplot:
		return renderBoxplot(spec, spec.Kind.Boxplot, ctx, sink)
	case ChartTypeHistogram:
		return renderHistogram(spec, spec.Kind.Histogram, ctx, sink)
	case ChartTypeSparkline:
		return renderSparkline(spec, spec.Kind.Sparkline, ctx, sink)
	default:
		return NewChartHitMap(ctx.width, ctx.height)
	}
}

type noopSink struct{}

func (noopSink) openGroup(string)                                                 {}
func (noopSink) openGroupWithName(string, string)                                 {}
func (noopSink) closeGroup()                                                      {}
func (noopSink) titleElement(string)                                              {}
func (noopSink) rect(float64, float64, float64, float64, float64, bool, svgPaint) {}
func (noopSink) line(float64, float64, float64, float64, svgPaint)                {}
func (noopSink) circle(float64, float64, float64, svgPaint)                       {}
func (noopSink) path(string, svgPaint)                                            {}
func (noopSink) polygon([][2]float64, svgPaint)                                   {}
func (noopSink) text(float64, float64, string, textStyle)                         {}

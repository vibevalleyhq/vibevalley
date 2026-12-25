package chart

import "strings"

// DefaultRenderOptions returns light-theme rendering options with DefaultTextMeasurer.
func defaultRenderOptions() RenderOptions {
	return RenderOptions{
		Theme:    themeLight(),
		Measurer: defaultTextMeasurer{},
	}
}

// LightRenderOptions returns light-theme rendering options.
func lightRenderOptionsImpl() RenderOptions {
	return defaultRenderOptions()
}

// DarkRenderOptions returns dark-theme rendering options.
func darkRenderOptionsImpl() RenderOptions {
	return RenderOptions{
		Theme:    themeDark(),
		Measurer: defaultTextMeasurer{},
	}
}

// WithTheme returns a copy of RenderOptions using theme.
func (o RenderOptions) WithTheme(theme ThemeMode) RenderOptions {
	o.Theme = theme
	return o
}

func resolveRenderOptions(opts *RenderOptions) RenderOptions {
	if opts == nil {
		return defaultRenderOptions()
	}
	resolved := *opts
	if !resolved.Theme.CSSVariables && resolved.Theme.Palette == nil {
		resolved.Theme = themeLight()
	}
	if resolved.Measurer == nil {
		resolved.Measurer = defaultTextMeasurer{}
	}
	return resolved
}

// Render validates and renders a typed Spec to pure SVG and a HitMap.
func render(spec *Spec, opts *RenderOptions) (*RenderedChart, error) {
	if err := validateSpec(spec); err != nil {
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
func renderJSONImpl(input string, opts *RenderOptions) (*RenderedChart, error) {
	spec, err := ParseSpec(input)
	if err != nil {
		return nil, err
	}
	return render(spec, opts)
}

// RenderSVG validates and renders a Spec to a pure SVG string.
func renderSVG(spec *Spec, opts *RenderOptions) (string, error) {
	res, err := render(spec, opts)
	if err != nil {
		return "", err
	}
	return res.SVG, nil
}

// RenderHitMap validates and computes the HitMap for a Spec without formatting SVG text.
func renderHitMap(spec *Spec, opts *RenderOptions) (HitMap, error) {
	if err := validateSpec(spec); err != nil {
		return HitMap{}, err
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

func renderKind(spec *Spec, ctx drawCtx, sink drawSink) HitMap {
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
		return newChartHitMap(ctx.width, ctx.height)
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

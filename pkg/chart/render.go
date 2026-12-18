package chart

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/gfx"
)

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

// drawSink is the common vector drawing abstraction implemented by both the pure-Go
// SVG builder and the mygo/ui Painter / Scene backend.
type drawSink interface {
	openGroup(role string)
	openGroupWithName(role, name string)
	closeGroup()
	titleElement(title string)
	rect(x, y, width, height float64, rx float64, hasRx bool, paint svgPaint)
	line(x1, y1, x2, y2 float64, paint svgPaint)
	circle(cx, cy, r float64, paint svgPaint)
	path(d string, paint svgPaint)
	polygon(points [][2]float64, paint svgPaint)
	text(x, y float64, content string, style textStyle)
}

type svgPaint struct {
	fill             string
	hasFill          bool
	fillOpacity      float64
	hasFillOpacity   bool
	stroke           string
	hasStroke        bool
	strokeWidth      float64
	hasStrokeWidth   bool
	strokeOpacity    float64
	hasStrokeOpacity bool
	dashArray        string
	hasDashArray     bool
	roundCaps        bool
}

func paintFill(color string) svgPaint {
	return svgPaint{
		fill:    color,
		hasFill: true,
	}
}

func paintStroke(color string, width float64) svgPaint {
	return svgPaint{
		stroke:         color,
		hasStroke:      true,
		strokeWidth:    width,
		hasStrokeWidth: true,
	}
}

func (p svgPaint) withFillOpacity(opacity float64) svgPaint {
	p.fillOpacity = opacity
	p.hasFillOpacity = true
	return p
}

func (p svgPaint) withStroke(color string, width float64) svgPaint {
	p.stroke = color
	p.hasStroke = true
	p.strokeWidth = width
	p.hasStrokeWidth = true
	return p
}

func (p svgPaint) withStrokeOpacity(opacity float64) svgPaint {
	p.strokeOpacity = opacity
	p.hasStrokeOpacity = true
	return p
}

func (p svgPaint) withDash(dash string) svgPaint {
	if dash != "" {
		p.dashArray = dash
		p.hasDashArray = true
	}
	return p
}

func (p svgPaint) withRoundCaps() svgPaint {
	p.roundCaps = true
	return p
}

type textAnchor uint8

const (
	textAnchorStart textAnchor = iota
	textAnchorMiddle
	textAnchorEnd
)

func (a textAnchor) asStr() string {
	switch a {
	case textAnchorMiddle:
		return "middle"
	case textAnchorEnd:
		return "end"
	default:
		return "start"
	}
}

type dominantBaseline uint8

const (
	baselineAuto dominantBaseline = iota
	baselineCentral
	baselineHanging
)

func (b dominantBaseline) asStr() string {
	switch b {
	case baselineCentral:
		return "central"
	case baselineHanging:
		return "hanging"
	default:
		return "auto"
	}
}

type textStyle struct {
	fill      string
	fontSize  float64
	bold      bool
	anchor    textAnchor
	baseline  dominantBaseline
	rotateDeg float64
	hasRotate bool
}

func newTextStyle(fill string, fontSize float64) textStyle {
	return textStyle{
		fill:     fill,
		fontSize: fontSize,
		anchor:   textAnchorStart,
		baseline: baselineAuto,
	}
}

func (s textStyle) withBold(b bool) textStyle {
	s.bold = b
	return s
}

func (s textStyle) withAnchor(a textAnchor) textStyle {
	s.anchor = a
	return s
}

func (s textStyle) withBaseline(b dominantBaseline) textStyle {
	s.baseline = b
	return s
}

func (s textStyle) withRotate(deg float64) textStyle {
	s.rotateDeg = deg
	s.hasRotate = true
	return s
}

type barRoundEnd uint8

const (
	barRoundNone barRoundEnd = iota
	barRoundTop
	barRoundBottom
	barRoundRight
	barRoundLeft
)

// svgBuilder emits pure SVG with escaped attributes/text, stripped XML 1.0 illegal
// control characters, compact numbers, and zero <foreignObject>.
type svgBuilder struct {
	buf   strings.Builder
	depth int
}

func newSVGBuilder(width, height float64, ariaLabel *string, fontFamily string) *svgBuilder {
	b := &svgBuilder{depth: 1}
	b.buf.Grow(4096)
	w := fmtNum(width)
	h := fmtNum(height)
	b.buf.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `)
	b.buf.WriteString(w)
	b.buf.WriteByte(' ')
	b.buf.WriteString(h)
	b.buf.WriteString(`" width="`)
	b.buf.WriteString(w)
	b.buf.WriteString(`" height="`)
	b.buf.WriteString(h)
	b.buf.WriteString(`" role="img"`)
	if ariaLabel != nil && strings.TrimSpace(*ariaLabel) != "" {
		b.buf.WriteString(` aria-label="`)
		pushEscaped(&b.buf, *ariaLabel)
		b.buf.WriteByte('"')
	}
	b.buf.WriteString(` font-family="`)
	pushEscaped(&b.buf, fontFamily)
	b.buf.WriteString("\">\n")
	return b
}

func (b *svgBuilder) openGroup(role string) {
	b.indent()
	b.buf.WriteString(`<g data-role="`)
	pushEscaped(&b.buf, role)
	b.buf.WriteString("\">\n")
	b.depth++
}

func (b *svgBuilder) openGroupWithName(role, name string) {
	b.indent()
	b.buf.WriteString(`<g data-role="`)
	pushEscaped(&b.buf, role)
	b.buf.WriteString(`" data-series="`)
	pushEscaped(&b.buf, name)
	b.buf.WriteString("\">\n")
	b.depth++
}

func (b *svgBuilder) closeGroup() {
	if b.depth > 0 {
		b.depth--
	}
	b.indent()
	b.buf.WriteString("</g>\n")
}

func (b *svgBuilder) titleElement(title string) {
	b.indent()
	b.buf.WriteString("<title>")
	pushEscaped(&b.buf, title)
	b.buf.WriteString("</title>\n")
}

func (b *svgBuilder) rect(x, y, width, height float64, rx float64, hasRx bool, paint svgPaint) {
	if width < 0.0 || height < 0.0 {
		return
	}
	b.indent()
	fmt.Fprintf(&b.buf, `<rect x="%s" y="%s" width="%s" height="%s"`, fmtNum(x), fmtNum(y), fmtNum(width), fmtNum(height))
	if hasRx && rx > 0.0 {
		fmt.Fprintf(&b.buf, ` rx="%s"`, fmtNum(rx))
	}
	b.writePaint(paint)
	b.buf.WriteString("/>\n")
}

func (b *svgBuilder) line(x1, y1, x2, y2 float64, paint svgPaint) {
	b.indent()
	fmt.Fprintf(&b.buf, `<line x1="%s" y1="%s" x2="%s" y2="%s"`, fmtNum(x1), fmtNum(y1), fmtNum(x2), fmtNum(y2))
	b.writePaint(paint)
	b.buf.WriteString("/>\n")
}

func (b *svgBuilder) circle(cx, cy, r float64, paint svgPaint) {
	if r <= 0.0 {
		return
	}
	b.indent()
	fmt.Fprintf(&b.buf, `<circle cx="%s" cy="%s" r="%s"`, fmtNum(cx), fmtNum(cy), fmtNum(r))
	b.writePaint(paint)
	b.buf.WriteString("/>\n")
}

func (b *svgBuilder) path(d string, paint svgPaint) {
	if d == "" {
		return
	}
	b.indent()
	b.buf.WriteString(`<path d="`)
	pushEscaped(&b.buf, d)
	b.buf.WriteByte('"')
	b.writePaint(paint)
	if paint.roundCaps {
		b.buf.WriteString(` stroke-linecap="round" stroke-linejoin="round"`)
	}
	b.buf.WriteString("/>\n")
}

func (b *svgBuilder) polygon(points [][2]float64, paint svgPaint) {
	if len(points) < 3 {
		return
	}
	b.indent()
	b.buf.WriteString(`<polygon points="`)
	for i, pt := range points {
		if i > 0 {
			b.buf.WriteByte(' ')
		}
		b.buf.WriteString(fmtNum(pt[0]))
		b.buf.WriteByte(',')
		b.buf.WriteString(fmtNum(pt[1]))
	}
	b.buf.WriteByte('"')
	b.writePaint(paint)
	b.buf.WriteString("/>\n")
}

func (b *svgBuilder) text(x, y float64, content string, style textStyle) {
	if content == "" {
		return
	}
	b.indent()
	fmt.Fprintf(&b.buf, `<text x="%s" y="%s" fill="`, fmtNum(x), fmtNum(y))
	pushEscaped(&b.buf, style.fill)
	fmt.Fprintf(&b.buf, `" font-size="%s" text-anchor="%s"`, fmtNum(style.fontSize), style.anchor.asStr())
	if style.bold {
		b.buf.WriteString(` font-weight="600"`)
	}
	if style.baseline != baselineAuto {
		fmt.Fprintf(&b.buf, ` dominant-baseline="%s"`, style.baseline.asStr())
	}
	if style.hasRotate && math.Abs(style.rotateDeg) > 0.01 {
		fmt.Fprintf(&b.buf, ` transform="rotate(%s %s %s)"`, fmtNum(style.rotateDeg), fmtNum(x), fmtNum(y))
	}
	b.buf.WriteByte('>')
	pushEscaped(&b.buf, content)
	b.buf.WriteString("</text>\n")
}

func (b *svgBuilder) finish() string {
	b.buf.WriteString("</svg>\n")
	return b.buf.String()
}

func (b *svgBuilder) indent() {
	for i := 0; i < b.depth; i++ {
		b.buf.WriteString("  ")
	}
}

func (b *svgBuilder) writePaint(paint svgPaint) {
	if paint.hasFill {
		b.buf.WriteString(` fill="`)
		pushEscaped(&b.buf, paint.fill)
		b.buf.WriteByte('"')
	} else {
		b.buf.WriteString(` fill="none"`)
	}
	if paint.hasFillOpacity && math.Abs(paint.fillOpacity-1.0) > 1e-4 {
		fmt.Fprintf(&b.buf, ` fill-opacity="%s"`, fmtNum(clampFloat(paint.fillOpacity, 0.0, 1.0)))
	}
	if paint.hasStroke {
		b.buf.WriteString(` stroke="`)
		pushEscaped(&b.buf, paint.stroke)
		b.buf.WriteByte('"')
		if paint.hasStrokeWidth {
			fmt.Fprintf(&b.buf, ` stroke-width="%s"`, fmtNum(paint.strokeWidth))
		}
		if paint.hasStrokeOpacity && math.Abs(paint.strokeOpacity-1.0) > 1e-4 {
			fmt.Fprintf(&b.buf, ` stroke-opacity="%s"`, fmtNum(clampFloat(paint.strokeOpacity, 0.0, 1.0)))
		}
		if paint.hasDashArray {
			b.buf.WriteString(` stroke-dasharray="`)
			pushEscaped(&b.buf, paint.dashArray)
			b.buf.WriteByte('"')
		}
	}
}

// roundedBarPath builds a rectangle SVG path with rounded corners only on end.
func roundedBarPath(x, y, w, h, radius float64, end barRoundEnd) string {
	if w <= 0.0 || h <= 0.0 {
		return ""
	}
	var r float64
	switch end {
	case barRoundTop, barRoundBottom:
		r = math.Min(math.Min(math.Max(radius, 0.0), w/2.0), h)
	case barRoundLeft, barRoundRight:
		r = math.Min(math.Min(math.Max(radius, 0.0), h/2.0), w)
	default:
		r = 0.0
	}
	x0, y0, x1, y1 := x, y, x+w, y+h
	if r <= 0.05 || end == barRoundNone {
		return fmt.Sprintf("M%s %sH%sV%sH%sZ", fmtNum(x0), fmtNum(y0), fmtNum(x1), fmtNum(y1), fmtNum(x0))
	}

	switch end {
	case barRoundTop:
		return fmt.Sprintf("M%s %sL%s %sQ%s %s %s %sL%s %sQ%s %s %s %sL%s %sZ",
			fmtNum(x0), fmtNum(y1),
			fmtNum(x0), fmtNum(y0+r),
			fmtNum(x0), fmtNum(y0), fmtNum(x0+r), fmtNum(y0),
			fmtNum(x1-r), fmtNum(y0),
			fmtNum(x1), fmtNum(y0), fmtNum(x1), fmtNum(y0+r),
			fmtNum(x1), fmtNum(y1),
		)
	case barRoundBottom:
		return fmt.Sprintf("M%s %sL%s %sL%s %sQ%s %s %s %sL%s %sQ%s %s %s %sZ",
			fmtNum(x0), fmtNum(y0),
			fmtNum(x1), fmtNum(y0),
			fmtNum(x1), fmtNum(y1-r),
			fmtNum(x1), fmtNum(y1), fmtNum(x1-r), fmtNum(y1),
			fmtNum(x0+r), fmtNum(y1),
			fmtNum(x0), fmtNum(y1), fmtNum(x0), fmtNum(y1-r),
		)
	case barRoundRight:
		return fmt.Sprintf("M%s %sL%s %sQ%s %s %s %sL%s %sQ%s %s %s %sL%s %sZ",
			fmtNum(x0), fmtNum(y0),
			fmtNum(x1-r), fmtNum(y0),
			fmtNum(x1), fmtNum(y0), fmtNum(x1), fmtNum(y0+r),
			fmtNum(x1), fmtNum(y1-r),
			fmtNum(x1), fmtNum(y1), fmtNum(x1-r), fmtNum(y1),
			fmtNum(x0), fmtNum(y1),
		)
	case barRoundLeft:
		return fmt.Sprintf("M%s %sL%s %sQ%s %s %s %sL%s %sQ%s %s %s %sL%s %sZ",
			fmtNum(x1), fmtNum(y0),
			fmtNum(x0+r), fmtNum(y0),
			fmtNum(x0), fmtNum(y0), fmtNum(x0), fmtNum(y0+r),
			fmtNum(x0), fmtNum(y1-r),
			fmtNum(x0), fmtNum(y1), fmtNum(x0+r), fmtNum(y1),
			fmtNum(x1), fmtNum(y1),
		)
	default:
		return fmt.Sprintf("M%s %sH%sV%sH%sZ", fmtNum(x0), fmtNum(y0), fmtNum(x1), fmtNum(y1), fmtNum(x0))
	}
}

// fmtNum formats SVG coordinates compactly (up to 2 decimal places, never `-0`, `NaN`, or `inf`).
func fmtNum(v float64) string {
	if !isFinite(v) {
		return "0"
	}
	rounded := math.Round(v*100.0) / 100.0
	if math.Abs(rounded) < 1e-9 {
		return "0"
	}
	s := strconv.FormatFloat(rounded, 'f', 2, 64)
	trimmed := strings.TrimRight(s, "0")
	trimmed = strings.TrimRight(trimmed, ".")
	if trimmed == "-0" || trimmed == "" {
		return "0"
	}
	return trimmed
}

// pushEscaped escapes XML metacharacters and strips XML 1.0 illegal control characters.
func pushEscaped(out *strings.Builder, input string) {
	for _, r := range input {
		if r != '\t' && r != '\n' && r != '\r' && (r < 0x20 || r == 0x7F) {
			continue
		}
		switch r {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		case '\'':
			out.WriteString("&apos;")
		default:
			out.WriteRune(r)
		}
	}
}

// PNGOptions configures PNG rasterization of a chart.
type PNGOptions struct {
	// Render overrides the chart RenderOptions (theme, measurer).
	Render *RenderOptions
	// Scale multiplies pixel dimensions (e.g. 2.0 for retina output). Values <= 0 default to 1.0.
	Scale float64
	// Transparent leaves the background transparent instead of filling with the theme background color.
	Transparent bool
}

// RenderPNG validates, renders, and rasterizes a ChartSpec into PNG bytes using pure Go.
func RenderPNG(spec *ChartSpec, opts *RenderOptions) ([]byte, error) {
	return RenderPNGWithOptions(spec, &PNGOptions{Render: opts})
}

// RenderPNGWithOptions validates, renders, and rasterizes a ChartSpec into PNG bytes with full options.
func RenderPNGWithOptions(spec *ChartSpec, opts *PNGOptions) ([]byte, error) {
	var renderOpts RenderOptions
	scale := 1.0
	transparent := false
	if opts != nil {
		renderOpts = resolveRenderOptions(opts.Render)
		if opts.Scale > 0 && isFinite(opts.Scale) {
			scale = clampFloat(opts.Scale, 0.25, 4.0)
		}
		transparent = opts.Transparent
	} else {
		renderOpts = DefaultRenderOptions()
	}

	// oksvg requires concrete colors rather than CSS var(...) expressions.
	if renderOpts.Theme.CSSVariables {
		renderOpts.Theme = ThemeLight()
	}

	rendered, err := Render(spec, &renderOpts)
	if err != nil {
		return nil, err
	}

	var bg *color.RGBA
	if !transparent {
		tokens := paintTokensFromMode(renderOpts.Theme)
		if rgb, ok := ParseRGB(tokens.background); ok {
			c := color.RGBA{R: rgb.R, G: rgb.G, B: rgb.B, A: 255}
			bg = &c
		}
	}

	imgW := int(math.Max(math.Round(rendered.Width*scale), 1.0))
	imgH := int(math.Max(math.Round(rendered.Height*scale), 1.0))
	return rasterizeSVGToPNG(rendered.SVG, imgW, imgH, bg)
}

// RenderJSONPNG parses a JSON/JSONC chart specification and renders it to PNG bytes.
func RenderJSONPNG(input string, opts *RenderOptions) ([]byte, error) {
	spec, err := ParseSpec(input)
	if err != nil {
		return nil, err
	}
	return RenderPNG(spec, opts)
}

// RenderPNGFromSVG rasterizes an SVG document into PNG bytes of size width x height.
// Pass bg == nil for a transparent background.
func RenderPNGFromSVG(svg string, width, height int, bg *color.RGBA) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, errInvalidDimension("png", "width and height must be positive")
	}
	return rasterizeSVGToPNG(svg, width, height, bg)
}

func rasterizeSVGToPNG(svg string, width, height int, bg *color.RGBA) ([]byte, error) {
	var bgColor color.Color
	if bg != nil {
		bgColor = *bg
	}
	out, err := gfx.RenderSVGToPNGWithBg(svg, width, height, bgColor)
	if err != nil {
		return nil, errRender("rasterize SVG to PNG", err)
	}
	return out, nil
}

type drawOpKind uint8

const (
	opRect drawOpKind = iota + 1
	opLine
	opCircle
	opPath
	opPolygon
	opText
)

type drawOp struct {
	kind    drawOpKind
	x       float64
	y       float64
	w       float64
	h       float64
	r       float64
	hasRx   bool
	paint   svgPaint
	pathD   string
	points  [][2]float64
	content string
	textSt  textStyle
}

// Scene holds pre-laid-out vector draw commands and hit-test geometry for fast,
// repeated direct GPU rendering onto a mygo/ui *ui.Painter (e.g. across hover/animation frames).
type Scene struct {
	Width  float64
	Height float64
	HitMap ChartHitMap
	tokens paintTokens
	ops    []drawOp
	paths  []*ui.Path // lazily or eagerly parsed SVG paths indexed by op position
}

// OpCount returns the number of recorded vector draw operations in the scene.
func (s *Scene) OpCount() int {
	if s == nil {
		return 0
	}
	return len(s.ops)
}

type sceneRecorder struct {
	ops []drawOp
}

func (r *sceneRecorder) openGroup(string)                 {}
func (r *sceneRecorder) openGroupWithName(string, string) {}
func (r *sceneRecorder) closeGroup()                      {}
func (r *sceneRecorder) titleElement(string)              {}

func (r *sceneRecorder) rect(x, y, width, height, rx float64, hasRx bool, paint svgPaint) {
	if width < 0.0 || height < 0.0 {
		return
	}
	r.ops = append(r.ops, drawOp{
		kind:  opRect,
		x:     x,
		y:     y,
		w:     width,
		h:     height,
		r:     rx,
		hasRx: hasRx,
		paint: paint,
	})
}

func (r *sceneRecorder) line(x1, y1, x2, y2 float64, paint svgPaint) {
	r.ops = append(r.ops, drawOp{
		kind:  opLine,
		x:     x1,
		y:     y1,
		w:     x2,
		h:     y2,
		paint: paint,
	})
}

func (r *sceneRecorder) circle(cx, cy, radius float64, paint svgPaint) {
	if radius <= 0.0 {
		return
	}
	r.ops = append(r.ops, drawOp{
		kind:  opCircle,
		x:     cx,
		y:     cy,
		r:     radius,
		paint: paint,
	})
}

func (r *sceneRecorder) path(d string, paint svgPaint) {
	if d == "" {
		return
	}
	r.ops = append(r.ops, drawOp{
		kind:  opPath,
		pathD: d,
		paint: paint,
	})
}

func (r *sceneRecorder) polygon(points [][2]float64, paint svgPaint) {
	if len(points) < 3 {
		return
	}
	cp := make([][2]float64, len(points))
	copy(cp, points)
	r.ops = append(r.ops, drawOp{
		kind:   opPolygon,
		points: cp,
		paint:  paint,
	})
}

func (r *sceneRecorder) text(x, y float64, content string, style textStyle) {
	if content == "" {
		return
	}
	r.ops = append(r.ops, drawOp{
		kind:    opText,
		x:       x,
		y:       y,
		content: content,
		textSt:  style,
	})
}

// CompileScene validates and lays out a ChartSpec into a reusable vector Scene
// that can be painted directly onto a mygo/ui *ui.Painter without recomputing layout.
func CompileScene(spec *ChartSpec, opts *RenderOptions) (*Scene, error) {
	if err := ValidateSpec(spec); err != nil {
		return nil, err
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
	rec := &sceneRecorder{ops: make([]drawOp, 0, 64)}
	hitMap := renderKind(spec, ctx, rec)

	paths := make([]*ui.Path, len(rec.ops))
	for i := range rec.ops {
		op := &rec.ops[i]
		if op.kind == opPath {
			if p, err := ui.ParsePath(op.pathD); err == nil {
				applyPathStyle(p, op.paint)
				paths[i] = p
			}
		}
	}

	return &Scene{
		Width:  width,
		Height: height,
		HitMap: hitMap,
		tokens: tokens,
		ops:    rec.ops,
		paths:  paths,
	}, nil
}

// PainterTextMeasurer adapts a mygo/ui *ui.Painter to TextMeasurer for exact shaped metrics.
type PainterTextMeasurer struct {
	Painter *ui.Painter
}

// Measure measures text using Painter.ShapeText when non-nil, falling back to DefaultTextMeasurer.
func (m PainterTextMeasurer) Measure(text string, fontSize float64, bold bool) TextMetrics {
	if m.Painter == nil {
		return DefaultTextMeasurer{}.Measure(text, fontSize, bold)
	}
	weight := style.Weight(400)
	if bold {
		weight = style.Semibold
	}
	layout := m.Painter.ShapeText(text, style.Of(style.FontSize(float32(fontSize)), style.FontWeight(weight)), 0)
	if layout == nil {
		return DefaultTextMeasurer{}.Measure(text, fontSize, bold)
	}
	return TextMetrics{Width: float64(layout.Width), Height: float64(layout.Height)}
}

// PainterOptions controls how a ChartSpec or Scene is painted onto a *ui.Painter.
type PainterOptions struct {
	// Viewport positions and optionally scales/clips the chart inside the given DIP rect.
	// When Viewport.W > 0 && Viewport.H > 0 and Fit is true, the chart is uniformly scaled
	// and centered inside Viewport; otherwise it is translated to (Viewport.X, Viewport.Y)
	// and scaled by Scale (default 1.0).
	Viewport ui.Rect
	// Fit uniformly scales the chart to fit inside Viewport when Viewport has non-zero size.
	Fit bool
	// Scale applies a uniform scale factor when Fit is false (values <= 0 default to 1.0).
	Scale float32
	// Clip clips drawing to Viewport when Viewport has non-zero size.
	Clip bool
	// FillBackground paints the resolved theme background rectangle before drawing chart geometry.
	FillBackground bool
	// Hover optionally draws an interactive crosshair and active datum highlight overlay.
	Hover *ChartHoverTarget
	// Render configures theme and text measurement when using PaintSpec.
	Render *RenderOptions
}

// PaintSpec validates, compiles, and paints a ChartSpec directly onto a mygo/ui *ui.Painter,
// returning its ChartHitMap for interactive pointer hit testing.
func PaintSpec(p *ui.Painter, spec *ChartSpec, opts *PainterOptions) (ChartHitMap, error) {
	var renderOpts RenderOptions
	if opts != nil && opts.Render != nil {
		renderOpts = resolveRenderOptions(opts.Render)
	} else {
		renderOpts = DefaultRenderOptions()
		if p != nil {
			renderOpts.Measurer = PainterTextMeasurer{Painter: p}
		}
	}
	scene, err := CompileScene(spec, &renderOpts)
	if err != nil {
		return ChartHitMap{}, err
	}
	PaintScene(p, scene, opts)
	return scene.HitMap, nil
}

// PaintScene paints a compiled Scene onto a mygo/ui *ui.Painter with optional viewport,
// background fill, and hover/highlight overlays. A nil Painter or nil Scene is a safe no-op.
func PaintScene(p *ui.Painter, scene *Scene, opts *PainterOptions) {
	if p == nil || scene == nil {
		return
	}
	var po PainterOptions
	if opts != nil {
		po = *opts
	}

	drawBody := func() {
		if po.FillBackground {
			bgColor := parseUIColor(scene.tokens.background, 1.0)
			p.Fill(ui.Rect{X: 0, Y: 0, W: float32(scene.Width), H: float32(scene.Height)}, bgColor, 0)
		}
		for i := range scene.ops {
			paintDrawOp(p, &scene.ops[i], scene.paths[i])
		}
		if po.Hover != nil {
			paintHoverOverlay(p, scene, po.Hover)
		}
	}

	ox := po.Viewport.X
	oy := po.Viewport.Y
	scale := po.Scale
	if scale <= 0 {
		scale = 1.0
	}
	if po.Fit && po.Viewport.W > 0 && po.Viewport.H > 0 && scene.Width > 0 && scene.Height > 0 {
		sx := po.Viewport.W / float32(scene.Width)
		sy := po.Viewport.H / float32(scene.Height)
		scale = sx
		if sy < scale {
			scale = sy
		}
		ox = po.Viewport.X + (po.Viewport.W-float32(scene.Width)*scale)*0.5
		oy = po.Viewport.Y + (po.Viewport.H-float32(scene.Height)*scale)*0.5
	}

	runTransformed := func() {
		needsTransform := ox != 0 || oy != 0 || scale != 1.0
		if !needsTransform {
			drawBody()
			return
		}
		t := ui.Translation(ox, oy)
		if scale != 1.0 {
			t = ui.Scaling(scale, scale).Then(t)
		}
		p.Transform(t, drawBody)
	}

	if po.Clip && po.Viewport.W > 0 && po.Viewport.H > 0 {
		p.Clip(po.Viewport, 0, runTransformed)
	} else {
		runTransformed()
	}
}

func paintDrawOp(p *ui.Painter, op *drawOp, cachedPath *ui.Path) {
	switch op.kind {
	case opRect:
		r := ui.Rect{X: float32(op.x), Y: float32(op.y), W: float32(op.w), H: float32(op.h)}
		rad := float32(0)
		if op.hasRx && op.r > 0 {
			rad = float32(op.r)
		}
		if op.paint.hasFill {
			p.Fill(r, fillColorOf(op.paint), rad)
		}
		if op.paint.hasStroke {
			sw := strokeWidthOf(op.paint)
			sc := strokeColorOf(op.paint)
			if op.paint.hasDashArray {
				p.StrokeDashed(r, sc, rad, sw)
			} else {
				p.Border(r, sc, sw, rad)
			}
		}

	case opLine:
		if !op.paint.hasStroke {
			return
		}
		sw := strokeWidthOf(op.paint)
		sc := strokeColorOf(op.paint)
		if op.paint.hasDashArray {
			path := (&ui.Path{}).MoveTo(float32(op.x), float32(op.y)).LineTo(float32(op.w), float32(op.h))
			applyPathStyle(path, op.paint)
			p.StrokePath(path, sw, sc)
		} else {
			p.Line(float32(op.x), float32(op.y), float32(op.w), float32(op.h), sw, sc)
		}

	case opCircle:
		path := (&ui.Path{}).Circle(float32(op.x), float32(op.y), float32(op.r))
		if op.paint.hasFill {
			p.FillPath(path, fillColorOf(op.paint))
		}
		if op.paint.hasStroke {
			applyPathStyle(path, op.paint)
			p.StrokePath(path, strokeWidthOf(op.paint), strokeColorOf(op.paint))
		}

	case opPath:
		path := cachedPath
		if path == nil {
			var err error
			path, err = ui.ParsePath(op.pathD)
			if err != nil || path == nil {
				return
			}
			applyPathStyle(path, op.paint)
		}
		if op.paint.hasFill {
			p.FillPath(path, fillColorOf(op.paint))
		}
		if op.paint.hasStroke {
			p.StrokePath(path, strokeWidthOf(op.paint), strokeColorOf(op.paint))
		}

	case opPolygon:
		if len(op.points) < 3 {
			return
		}
		path := &ui.Path{}
		path.MoveTo(float32(op.points[0][0]), float32(op.points[0][1]))
		for _, pt := range op.points[1:] {
			path.LineTo(float32(pt[0]), float32(pt[1]))
		}
		path.Close()
		if op.paint.hasFill {
			p.FillPath(path, fillColorOf(op.paint))
		}
		if op.paint.hasStroke {
			applyPathStyle(path, op.paint)
			p.StrokePath(path, strokeWidthOf(op.paint), strokeColorOf(op.paint))
		}

	case opText:
		paintTextOp(p, op)
	}
}

func paintTextOp(p *ui.Painter, op *drawOp) {
	st := op.textSt
	weight := style.Weight(400)
	if st.bold {
		weight = style.Semibold
	}
	col := parseUIColor(st.fill, 1.0)
	attr := style.Of(style.FontSize(float32(st.fontSize)), style.FontWeight(weight))
	layout := p.ShapeText(op.content, attr, 0)
	var tw, th float32
	if layout != nil {
		tw, th = layout.Width, layout.Height
	}
	if th <= 0 {
		th = float32(st.fontSize * 1.25)
	}

	tx := float32(op.x)
	switch st.anchor {
	case textAnchorMiddle:
		tx -= tw * 0.5
	case textAnchorEnd:
		tx -= tw
	}

	ty := float32(op.y)
	switch st.baseline {
	case baselineCentral:
		ty -= th * 0.5
	case baselineHanging:
		// SVG hanging puts top of glyphs near y; mygo Text already takes top-left.
	default:
		// SVG alphabetic baseline sits ~0.82*lineHeight below top-left.
		ty -= th * 0.82
	}

	if st.hasRotate && math.Abs(st.rotateDeg) > 0.01 {
		p.Transform(ui.Rotation(float32(st.rotateDeg)).Around(float32(op.x), float32(op.y)), func() {
			p.Text(layout, tx, ty, col)
		})
	} else {
		p.Text(layout, tx, ty, col)
	}
}

func paintHoverOverlay(p *ui.Painter, scene *Scene, hover *ChartHoverTarget) {
	w := float32(scene.Width)
	h := float32(scene.Height)
	plot := scene.HitMap.Plot
	plotY0 := float32(plot.Y) * h
	plotY1 := float32(plot.Y+plot.Height) * h
	if plot.Height <= 0 {
		plotY0 = 0
		plotY1 = h
	}

	if hover.CrosshairXNorm != nil {
		cx := float32(*hover.CrosshairXNorm) * w
		lineColor := parseUIColor(scene.tokens.axis, 0.75)
		path := (&ui.Path{}).MoveTo(cx, plotY0).LineTo(cx, plotY1).Dash(0, 3, 3)
		p.StrokePath(path, 1.0, lineColor)
	}

	bgColor := parseUIColor(scene.tokens.background, 1.0)
	for _, entry := range hover.Entries {
		seriesColor := parseUIColor(entry.Color, 1.0)
		if entry.RectNorm != nil {
			nr := entry.RectNorm
			r := ui.Rect{
				X: float32(nr.X) * w,
				Y: float32(nr.Y) * h,
				W: float32(nr.Width) * w,
				H: float32(nr.Height) * h,
			}
			p.Fill(r, seriesColor.Alpha(0.14), 2)
			p.Border(r, seriesColor, 1.5, 2)
		}
		px := float32(entry.XNorm) * w
		py := float32(entry.YNorm) * h
		halo := (&ui.Path{}).Circle(px, py, 6.5)
		p.FillPath(halo, seriesColor.Alpha(0.22))
		dot := (&ui.Path{}).Circle(px, py, 4.0)
		p.FillPath(dot, seriesColor)
		p.StrokePath(dot, 1.5, bgColor)
	}
}

func applyPathStyle(path *ui.Path, paint svgPaint) {
	if paint.roundCaps {
		path.Cap(ui.RoundCap).Join(ui.RoundJoin)
	} else {
		path.Cap(ui.ButtCap).Join(ui.MiterJoin)
	}
	if paint.hasDashArray {
		if dashes := parseDashArray(paint.dashArray); len(dashes) > 0 {
			path.Dash(0, dashes...)
		}
	}
}

func fillColorOf(paint svgPaint) style.Color {
	op := 1.0
	if paint.hasFillOpacity {
		op = clampFloat(paint.fillOpacity, 0.0, 1.0)
	}
	return parseUIColor(paint.fill, op)
}

func strokeColorOf(paint svgPaint) style.Color {
	op := 1.0
	if paint.hasStrokeOpacity {
		op = clampFloat(paint.strokeOpacity, 0.0, 1.0)
	}
	return parseUIColor(paint.stroke, op)
}

func strokeWidthOf(paint svgPaint) float32 {
	if paint.hasStrokeWidth && paint.strokeWidth > 0 {
		return float32(paint.strokeWidth)
	}
	return 1.0
}

func parseUIColor(raw string, opacity float64) style.Color {
	s := strings.TrimSpace(raw)
	// Support CSS var(--name, #fallback) by extracting the fallback token.
	if strings.HasPrefix(s, "var(") && strings.HasSuffix(s, ")") {
		inner := s[4 : len(s)-1]
		if _, after, ok := strings.Cut(inner, ","); ok {
			s = strings.TrimSpace(after)
		}
	}
	rgb, ok := ParseRGB(s)
	if !ok {
		rgb = NewRGB(0x1c, 0x19, 0x17)
	}
	alpha := clampFloat(opacity, 0.0, 1.0)
	return style.RGBA(rgb.R, rgb.G, rgb.B, float32(alpha))
}

func parseDashArray(raw string) []float32 {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	if len(fields) == 0 {
		return nil
	}
	out := make([]float32, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseFloat(f, 32)
		if err == nil && v > 0 {
			out = append(out, float32(v))
		}
	}
	return out
}

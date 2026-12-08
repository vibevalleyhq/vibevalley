package chart

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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

package pele

import (
	"bytes"
	"errors"
	"fmt"
	"hash/maphash"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// DrawStyle captures resolved visual styling for vector primitives in the dual rendering IR.
type DrawStyle struct {
	Fill          string
	Stroke        string
	StrokeWidth   float64
	Opacity       float64
	FillOpacity   float64
	StrokeOpacity float64
	DashArray     []float64
	LineCap       string
	LineJoin      string
	FontSize      float64
	FontWeight    string
	FontStyle     string
	FontFamily    string
	TextAnchor    string
}

func DefaultDrawStyle() DrawStyle {
	return DrawStyle{
		Fill:          "#1f1f1f",
		Stroke:        "none",
		StrokeWidth:   1.0,
		Opacity:       1.0,
		FillOpacity:   1.0,
		StrokeOpacity: 1.0,
		FontSize:      14.0,
		TextAnchor:    "start",
	}
}

type DrawOpKind uint8

const (
	OpRect DrawOpKind = iota
	OpCircle
	OpEllipse
	OpLine
	OpPolygon
	OpPath
	OpText
	OpPushGroup
	OpPopGroup
)

// DrawOp is a strongly typed 2D vector drawing instruction in the Scene IR.
type DrawOp struct {
	Kind      DrawOpKind
	X, Y      float64
	W, H      float64
	RX, RY    float64
	X2, Y2    float64
	Points    [][2]float64
	Closed    bool
	PathData  string
	Text      string
	ClassName string
	DataID    string
	Style     DrawStyle
}

// RenderTarget is the dual rendering backend interface implemented by SceneRecorder, SVGTarget, and MyGoPainterTarget.
type RenderTarget interface {
	Begin(width, height float64, bg string)
	DrawRect(x, y, w, h, rx, ry float64, style DrawStyle)
	DrawCircle(cx, cy, r float64, style DrawStyle)
	DrawEllipse(cx, cy, rx, ry float64, style DrawStyle)
	DrawLine(x1, y1, x2, y2 float64, style DrawStyle)
	DrawPolygon(points [][2]float64, closed bool, style DrawStyle)
	DrawPath(d string, style DrawStyle)
	DrawText(x, y float64, text string, style DrawStyle)
	PushGroup(tx, ty float64, className, dataID string, style DrawStyle)
	PopGroup()
}

// Scene is a retained sequence of 2D vector primitives that can replay into any RenderTarget (SVG or mygo/ui Painter).
type Scene struct {
	Width  float64
	Height float64
	Bg     string
	Ops    []DrawOp
}

func (s *Scene) Replay(target RenderTarget) {
	if s == nil || target == nil {
		return
	}
	target.Begin(s.Width, s.Height, s.Bg)
	for _, op := range s.Ops {
		switch op.Kind {
		case OpRect:
			target.DrawRect(op.X, op.Y, op.W, op.H, op.RX, op.RY, op.Style)
		case OpCircle:
			target.DrawCircle(op.X, op.Y, op.RX, op.Style)
		case OpEllipse:
			target.DrawEllipse(op.X, op.Y, op.RX, op.RY, op.Style)
		case OpLine:
			target.DrawLine(op.X, op.Y, op.X2, op.Y2, op.Style)
		case OpPolygon:
			target.DrawPolygon(op.Points, op.Closed, op.Style)
		case OpPath:
			target.DrawPath(op.PathData, op.Style)
		case OpText:
			target.DrawText(op.X, op.Y, op.Text, op.Style)
		case OpPushGroup:
			target.PushGroup(op.X, op.Y, op.ClassName, op.DataID, op.Style)
		case OpPopGroup:
			target.PopGroup()
		}
	}
}

// SceneRecorder records RenderTarget calls into a reusable *Scene.
type SceneRecorder struct {
	Scene Scene
}

func NewSceneRecorder() *SceneRecorder {
	return &SceneRecorder{}
}

func (r *SceneRecorder) Begin(width, height float64, bg string) {
	r.Scene = Scene{Width: width, Height: height, Bg: bg}
}

func (r *SceneRecorder) DrawRect(x, y, w, h, rx, ry float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpRect, X: x, Y: y, W: w, H: h, RX: rx, RY: ry, Style: style})
}

func (r *SceneRecorder) DrawCircle(cx, cy, rVal float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpCircle, X: cx, Y: cy, RX: rVal, RY: rVal, Style: style})
}

func (r *SceneRecorder) DrawEllipse(cx, cy, rx, ry float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpEllipse, X: cx, Y: cy, RX: rx, RY: ry, Style: style})
}

func (r *SceneRecorder) DrawLine(x1, y1, x2, y2 float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpLine, X: x1, Y: y1, X2: x2, Y2: y2, Style: style})
}

func (r *SceneRecorder) DrawPolygon(points [][2]float64, closed bool, style DrawStyle) {
	cp := make([][2]float64, len(points))
	copy(cp, points)
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPolygon, Points: cp, Closed: closed, Style: style})
}

func (r *SceneRecorder) DrawPath(d string, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPath, PathData: d, Style: style})
}

func (r *SceneRecorder) DrawText(x, y float64, text string, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpText, X: x, Y: y, Text: text, Style: style})
}

func (r *SceneRecorder) PushGroup(tx, ty float64, className, dataID string, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPushGroup, X: tx, Y: ty, ClassName: className, DataID: dataID, Style: style})
}

func (r *SceneRecorder) PopGroup() {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPopGroup})
}

// SVGTarget renders a Scene directly into standalone SVG XML markup.
type SVGTarget struct {
	width  float64
	height float64
	bg     string
	buf    strings.Builder
}

func NewSVGTarget() *SVGTarget {
	return &SVGTarget{}
}

func (t *SVGTarget) Begin(width, height float64, bg string) {
	t.width = width
	t.height = height
	t.bg = bg
	t.buf.Reset()
	if bg != "" && bg != "none" && bg != "transparent" {
		fmt.Fprintf(&t.buf, `<rect x="0" y="0" width="%s" height="%s" fill="%s"/>`, Num(width), Num(height), Esc(bg))
	}
}

func svgStyleAttrs(s DrawStyle) string {
	var b strings.Builder
	if s.Fill != "" {
		fmt.Fprintf(&b, ` fill="%s"`, Esc(s.Fill))
	}
	if s.Stroke != "" && s.Stroke != "none" {
		fmt.Fprintf(&b, ` stroke="%s"`, Esc(s.Stroke))
		if s.StrokeWidth > 0 && math.Abs(s.StrokeWidth-1.0) > 1e-6 {
			fmt.Fprintf(&b, ` stroke-width="%s"`, Num(s.StrokeWidth))
		}
	}
	if len(s.DashArray) > 0 {
		parts := make([]string, len(s.DashArray))
		for i, v := range s.DashArray {
			parts[i] = Num(v)
		}
		fmt.Fprintf(&b, ` stroke-dasharray="%s"`, strings.Join(parts, ","))
	}
	if s.Opacity > 0 && s.Opacity < 1.0 {
		fmt.Fprintf(&b, ` opacity="%s"`, Num(s.Opacity))
	}
	if s.FillOpacity > 0 && s.FillOpacity < 1.0 {
		fmt.Fprintf(&b, ` fill-opacity="%s"`, Num(s.FillOpacity))
	}
	if s.StrokeOpacity > 0 && s.StrokeOpacity < 1.0 {
		fmt.Fprintf(&b, ` stroke-opacity="%s"`, Num(s.StrokeOpacity))
	}
	return b.String()
}

func (t *SVGTarget) DrawRect(x, y, w, h, rx, ry float64, style DrawStyle) {
	rxAttr := ""
	if rx > 0 {
		rxAttr = fmt.Sprintf(` rx="%s"`, Num(rx))
	}
	if ry > 0 && math.Abs(ry-rx) > 1e-6 {
		rxAttr += fmt.Sprintf(` ry="%s"`, Num(ry))
	}
	fmt.Fprintf(&t.buf, `<rect %s%s%s/>`, RectBox(x, y, w, h), rxAttr, svgStyleAttrs(style))
}

func (t *SVGTarget) DrawCircle(cx, cy, r float64, style DrawStyle) {
	fmt.Fprintf(&t.buf, `<circle %s%s/>`, CircleBox(cx, cy, r), svgStyleAttrs(style))
}

func (t *SVGTarget) DrawEllipse(cx, cy, rx, ry float64, style DrawStyle) {
	fmt.Fprintf(&t.buf, `<ellipse cx="%s" cy="%s" rx="%s" ry="%s"%s/>`, Num(cx), Num(cy), Num(rx), Num(ry), svgStyleAttrs(style))
}

func (t *SVGTarget) DrawLine(x1, y1, x2, y2 float64, style DrawStyle) {
	fmt.Fprintf(&t.buf, `<line x1="%s" y1="%s" x2="%s" y2="%s"%s/>`, Num(x1), Num(y1), Num(x2), Num(y2), svgStyleAttrs(style))
}

func (t *SVGTarget) DrawPolygon(points [][2]float64, closed bool, style DrawStyle) {
	var pts strings.Builder
	for i, p := range points {
		if i > 0 {
			pts.WriteByte(' ')
		}
		pts.WriteString(Num(p[0]))
		pts.WriteByte(',')
		pts.WriteString(Num(p[1]))
	}
	tag := "polyline"
	if closed {
		tag = "polygon"
	}
	fmt.Fprintf(&t.buf, `<%s points="%s"%s/>`, tag, pts.String(), svgStyleAttrs(style))
}

func (t *SVGTarget) DrawPath(d string, style DrawStyle) {
	fmt.Fprintf(&t.buf, `<path d="%s"%s/>`, Esc(d), svgStyleAttrs(style))
}

func (t *SVGTarget) DrawText(x, y float64, text string, style DrawStyle) {
	anchor := style.TextAnchor
	if anchor == "" {
		anchor = "start"
	}
	extra := ""
	if style.FontSize > 0 {
		extra += fmt.Sprintf(` font-size="%s"`, Num(style.FontSize))
	}
	if style.FontWeight != "" {
		extra += fmt.Sprintf(` font-weight="%s"`, Esc(style.FontWeight))
	}
	fmt.Fprintf(&t.buf, `<text x="%s" y="%s" text-anchor="%s"%s%s>%s</text>`,
		Num(x), Num(y), Esc(anchor), extra, svgStyleAttrs(style), Esc(text))
}

func (t *SVGTarget) PushGroup(tx, ty float64, className, dataID string, style DrawStyle) {
	var attrs strings.Builder
	if className != "" {
		fmt.Fprintf(&attrs, ` class="%s"`, Esc(className))
	}
	if dataID != "" {
		fmt.Fprintf(&attrs, ` data-id="%s"`, Esc(dataID))
	}
	if tx != 0 || ty != 0 {
		attrs.WriteString(" " + TranslateAttr(tx, ty))
	}
	attrs.WriteString(svgStyleAttrs(style))
	fmt.Fprintf(&t.buf, "<g%s>", attrs.String())
}

func (t *SVGTarget) PopGroup() {
	t.buf.WriteString("</g>")
}

func (t *SVGTarget) SVG() string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s">%s</svg>`,
		Num(t.width), Num(t.height), Num(t.width), Num(t.height), t.buf.String())
}

// ParseSceneFromSVG converts any Pele-rendered SVG document into a typed Scene IR
// so all 33 Mermaid diagrams can paint directly onto mygo/ui Painter or inspect geometry.
type sceneGroupFrame struct {
	style DrawStyle
}

type sceneSVGParser struct {
	svg   string
	rec   *SceneRecorder
	pal   ThemePalette
	stack []sceneGroupFrame
}

func (p *sceneSVGParser) curStyle() DrawStyle {
	return p.stack[len(p.stack)-1].style
}

func (p *sceneSVGParser) resolvePaint(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if strings.HasPrefix(val, "var(") {
		return resolveCSSVar(val, &p.pal)
	}
	if val == "currentColor" {
		return p.pal.Fg
	}
	return val
}

func parseCSSPxOrFloat(v string) (float64, bool) {
	v = strings.TrimSuffix(strings.TrimSpace(v), "px")
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}

func parseCSSRawFloat(v string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	return f, err == nil
}

func (p *sceneSVGParser) applyCSSStyleAttr(s DrawStyle, styleStr string) DrawStyle {
	if v, ok := ExtractCSSProp(styleStr, "fill"); ok {
		s.Fill = p.resolvePaint(v)
	}
	if v, ok := ExtractCSSProp(styleStr, "stroke"); ok {
		s.Stroke = p.resolvePaint(v)
	}
	if v, ok := ExtractCSSProp(styleStr, "stroke-width"); ok {
		if f, ok := parseCSSPxOrFloat(v); ok {
			s.StrokeWidth = f
		}
	}
	if v, ok := ExtractCSSProp(styleStr, "opacity"); ok {
		if f, ok := parseCSSRawFloat(v); ok {
			s.Opacity *= f
		}
	}
	if v, ok := ExtractCSSProp(styleStr, "fill-opacity"); ok {
		if f, ok := parseCSSRawFloat(v); ok {
			s.FillOpacity *= f
		}
	}
	if v, ok := ExtractCSSProp(styleStr, "stroke-opacity"); ok {
		if f, ok := parseCSSRawFloat(v); ok {
			s.StrokeOpacity *= f
		}
	}
	if v, ok := ExtractCSSProp(styleStr, "stroke-dasharray"); ok && strings.TrimSpace(v) != "none" {
		s.DashArray = parseNumberList(v)
	}
	if v, ok := ExtractCSSProp(styleStr, "font-size"); ok {
		if f, ok := parseCSSPxOrFloat(v); ok {
			s.FontSize = f
		}
	}
	return s
}

func (p *sceneSVGParser) applyTagStyle(parent DrawStyle, tag string) DrawStyle {
	s := parent
	if v := xmlAttrValue(tag, "fill"); v != "" {
		s.Fill = p.resolvePaint(v)
	}
	if v := xmlAttrValue(tag, "stroke"); v != "" {
		s.Stroke = p.resolvePaint(v)
	}
	if v, ok := xmlAttrFloat(tag, "stroke-width"); ok {
		s.StrokeWidth = v
	}
	if v, ok := xmlAttrFloat(tag, "opacity"); ok {
		s.Opacity *= v
	}
	if v, ok := xmlAttrFloat(tag, "fill-opacity"); ok {
		s.FillOpacity *= v
	}
	if v, ok := xmlAttrFloat(tag, "stroke-opacity"); ok {
		s.StrokeOpacity *= v
	}
	if v := xmlAttrValue(tag, "stroke-dasharray"); v != "" && v != "none" {
		s.DashArray = parseNumberList(v)
	}
	if v := xmlAttrValue(tag, "stroke-linecap"); v != "" {
		s.LineCap = v
	}
	if v := xmlAttrValue(tag, "stroke-linejoin"); v != "" {
		s.LineJoin = v
	}
	if v, ok := xmlAttrFloat(tag, "font-size"); ok {
		s.FontSize = v
	}
	if v := xmlAttrValue(tag, "font-weight"); v != "" {
		s.FontWeight = v
	}
	if v := xmlAttrValue(tag, "font-style"); v != "" {
		s.FontStyle = v
	}
	if v := xmlAttrValue(tag, "text-anchor"); v != "" {
		s.TextAnchor = v
	}
	if styleStr := xmlAttrValue(tag, "style"); styleStr != "" {
		s = p.applyCSSStyleAttr(s, styleStr)
	}
	return s
}

func (p *sceneSVGParser) handleGroupTag(tag string) {
	st := p.applyTagStyle(p.curStyle(), tag)
	tx, ty := parseSVGTranslate(xmlAttrValue(tag, "transform"))
	className := xmlAttrValue(tag, "class")
	dataID := xmlAttrValue(tag, "data-id")
	p.rec.PushGroup(tx, ty, className, dataID, st)
	if !strings.HasSuffix(tag, "/>") {
		p.stack = append(p.stack, sceneGroupFrame{style: st})
	} else {
		p.rec.PopGroup()
	}
}

func (p *sceneSVGParser) handleRectTag(tag string) {
	st := p.applyTagStyle(p.curStyle(), tag)
	x, _ := xmlAttrFloat(tag, "x")
	y, _ := xmlAttrFloat(tag, "y")
	w, _ := xmlAttrFloat(tag, "width")
	h, _ := xmlAttrFloat(tag, "height")
	rx, _ := xmlAttrFloat(tag, "rx")
	ry, okRY := xmlAttrFloat(tag, "ry")
	if !okRY {
		ry = rx
	}
	if rx == 0 && strings.Contains(xmlAttrValue(tag, "style"), "rx:") {
		rx = p.pal.Radius
		ry = p.pal.Radius
	}
	p.rec.DrawRect(x, y, w, h, rx, ry, st)
}

func (p *sceneSVGParser) handleShapeTag(tag string) bool {
	switch {
	case strings.HasPrefix(tag, "<rect "):
		p.handleRectTag(tag)
	case strings.HasPrefix(tag, "<circle "):
		st := p.applyTagStyle(p.curStyle(), tag)
		cx, _ := xmlAttrFloat(tag, "cx")
		cy, _ := xmlAttrFloat(tag, "cy")
		r, _ := xmlAttrFloat(tag, "r")
		p.rec.DrawCircle(cx, cy, r, st)
	case strings.HasPrefix(tag, "<ellipse "):
		st := p.applyTagStyle(p.curStyle(), tag)
		cx, _ := xmlAttrFloat(tag, "cx")
		cy, _ := xmlAttrFloat(tag, "cy")
		rx, _ := xmlAttrFloat(tag, "rx")
		ry, _ := xmlAttrFloat(tag, "ry")
		p.rec.DrawEllipse(cx, cy, rx, ry, st)
	case strings.HasPrefix(tag, "<line "):
		st := p.applyTagStyle(p.curStyle(), tag)
		x1, _ := xmlAttrFloat(tag, "x1")
		y1, _ := xmlAttrFloat(tag, "y1")
		x2, _ := xmlAttrFloat(tag, "x2")
		y2, _ := xmlAttrFloat(tag, "y2")
		p.rec.DrawLine(x1, y1, x2, y2, st)
	case strings.HasPrefix(tag, "<polygon ") || strings.HasPrefix(tag, "<polyline "):
		st := p.applyTagStyle(p.curStyle(), tag)
		closed := strings.HasPrefix(tag, "<polygon ")
		nums := parseNumberList(xmlAttrValue(tag, "points"))
		pts := make([][2]float64, 0, len(nums)/2)
		for i := 0; i+1 < len(nums); i += 2 {
			pts = append(pts, [2]float64{nums[i], nums[i+1]})
		}
		p.rec.DrawPolygon(pts, closed, st)
	case strings.HasPrefix(tag, "<path "):
		st := p.applyTagStyle(p.curStyle(), tag)
		if d := xmlAttrValue(tag, "d"); d != "" {
			p.rec.DrawPath(d, st)
		}
	default:
		return false
	}
	return true
}

func (p *sceneSVGParser) handleTextTag(tag string, pos int) int {
	closeRel := strings.Index(p.svg[pos:], "</text>")
	if closeRel < 0 {
		return pos
	}
	inner := p.svg[pos : pos+closeRel]
	pos = pos + closeRel + len("</text>")
	st := p.applyTagStyle(p.curStyle(), tag)
	tx, _ := xmlAttrFloat(tag, "x")
	ty, _ := xmlAttrFloat(tag, "y")
	if strings.Contains(inner, "<tspan") {
		parseTspansIntoScene(p.rec, inner, tx, ty, st, p.applyTagStyle)
	} else if content := xmlUnescape(inner); content != "" {
		p.rec.DrawText(tx, ty, content, st)
	}
	return pos
}

func (p *sceneSVGParser) handleTag(tag string, pos int) int {
	if strings.HasPrefix(tag, "</g>") {
		if len(p.stack) > 1 {
			p.stack = p.stack[:len(p.stack)-1]
			p.rec.PopGroup()
		}
		return pos
	}
	if strings.HasPrefix(tag, "<g") && (len(tag) > 2 && (tag[2] == ' ' || tag[2] == '>')) {
		p.handleGroupTag(tag)
		return pos
	}
	if strings.HasPrefix(tag, "<svg ") {
		st := p.applyTagStyle(p.curStyle(), tag)
		p.stack[len(p.stack)-1].style = st
		return pos
	}
	if p.handleShapeTag(tag) {
		return pos
	}
	if strings.HasPrefix(tag, "<text") && (len(tag) > 5 && (tag[5] == ' ' || tag[5] == '>')) {
		return p.handleTextTag(tag, pos)
	}
	return pos
}

func ParseSceneFromSVG(svg string, width, height float64, theme *SvgTheme) *Scene {
	if theme == nil {
		theme = NewSvgTheme(ThemeModeLight(), "", "")
	}
	pal := theme.Palette()
	rec := NewSceneRecorder()
	rec.Begin(width, height, pal.Bg)

	base := DefaultDrawStyle()
	base.Fill = pal.Fg
	base.Stroke = "none"
	base.FontSize = 14.0
	base.FontFamily = pal.FontFamily

	p := &sceneSVGParser{svg: svg, rec: rec, pal: pal, stack: []sceneGroupFrame{{style: base}}}
	pos := 0
	for pos < len(svg) {
		rel := strings.IndexByte(svg[pos:], '<')
		if rel < 0 {
			break
		}
		start := pos + rel
		endRel := strings.IndexByte(svg[start:], '>')
		if endRel < 0 {
			break
		}
		tag := svg[start : start+endRel+1]
		pos = p.handleTag(tag, start+endRel+1)
	}
	return &rec.Scene
}

func parseTspansIntoScene(rec *SceneRecorder, inner string, baseX, baseY float64, baseStyle DrawStyle, applyStyle func(DrawStyle, string) DrawStyle) {
	pos := 0
	curX, curY := baseX, baseY
	for pos < len(inner) {
		rel := strings.Index(inner[pos:], "<tspan")
		if rel < 0 {
			break
		}
		start := pos + rel
		endRel := strings.IndexByte(inner[start:], '>')
		if endRel < 0 {
			break
		}
		openTag := inner[start : start+endRel+1]
		contentStart := start + endRel + 1
		closeRel := strings.Index(inner[contentStart:], "</tspan>")
		if closeRel < 0 {
			break
		}
		text := xmlUnescape(inner[contentStart : contentStart+closeRel])
		pos = contentStart + closeRel + len("</tspan>")
		st := applyStyle(baseStyle, openTag)
		if x, ok := xmlAttrFloat(openTag, "x"); ok {
			curX = x
		}
		if y, ok := xmlAttrFloat(openTag, "y"); ok {
			curY = y
		}
		if text != "" {
			rec.DrawText(curX, curY, text, st)
		}
	}
}

func resolveCSSVar(val string, pal *ThemePalette) string {
	switch {
	case strings.Contains(val, "--_bg"), strings.Contains(val, "--pele-bg"):
		return pal.Bg
	case strings.Contains(val, "--_fg"), strings.Contains(val, "--pele-fg-on-light"):
		return pal.Fg
	case strings.Contains(val, "--pele-fg-on-dark"):
		return pal.FgOnDark
	case strings.Contains(val, "--_m"), strings.Contains(val, "--pele-muted"):
		return pal.Muted
	case strings.Contains(val, "--_l"), strings.Contains(val, "--pele-line"):
		return pal.Line
	case strings.Contains(val, "--_s"), strings.Contains(val, "--pele-surface"):
		return pal.Surface
	case strings.Contains(val, "--_a"), strings.Contains(val, "--pele-surface-alt"):
		return pal.SurfaceAlt
	case strings.Contains(val, "--_b"), strings.Contains(val, "--pele-border"):
		return pal.Border
	case strings.Contains(val, "--_c"), strings.Contains(val, "--pele-accent"):
		return pal.Accent
	case strings.Contains(val, "--pele-critical"):
		return pal.Critical
	default:
		if comma := strings.IndexByte(val, ','); comma >= 0 {
			if closeIdx := strings.LastIndexByte(val, ')'); closeIdx > comma {
				return strings.TrimSpace(val[comma+1 : closeIdx])
			}
		}
		return pal.Fg
	}
}

type peleSceneCacheKey struct {
	h1    uint64
	h2    uint64
	n     int
	w, h  float64
	theme *SvgTheme
}

var (
	peleSceneSeedA = maphash.MakeSeed()
	peleSceneSeedB = maphash.MakeSeed()
	peleSceneMu    sync.RWMutex
	peleSceneCache = make(map[peleSceneCacheKey]*Scene, 64)
)

// Scene builds or returns the cached retained vector Scene IR for a RenderResult.
func (r *RenderResult) Scene() *Scene {
	if r == nil {
		return &Scene{}
	}
	key := peleSceneCacheKey{
		h1:    maphash.String(peleSceneSeedA, r.SVG),
		h2:    maphash.String(peleSceneSeedB, r.SVG),
		n:     len(r.SVG),
		w:     r.Width,
		h:     r.Height,
		theme: r.Theme,
	}
	peleSceneMu.RLock()
	if sc, ok := peleSceneCache[key]; ok {
		peleSceneMu.RUnlock()
		return sc
	}
	peleSceneMu.RUnlock()

	sc := ParseSceneFromSVG(r.SVG, r.Width, r.Height, r.Theme)
	peleSceneMu.Lock()
	if len(peleSceneCache) >= 128 {
		clear(peleSceneCache)
	}
	peleSceneCache[key] = sc
	peleSceneMu.Unlock()
	return sc
}

var (
	pelePathMu    sync.RWMutex
	pelePathCache = make(map[string]*ui.Path, 256)
)

func cachedPeleUIPath(d string) (*ui.Path, bool) {
	pelePathMu.RLock()
	if p, ok := pelePathCache[d]; ok {
		pelePathMu.RUnlock()
		return p, p != nil
	}
	pelePathMu.RUnlock()

	parsed, err := ui.ParsePath(d)
	if err != nil {
		return nil, false
	}
	pelePathMu.Lock()
	if len(pelePathCache) >= 1024 {
		clear(pelePathCache)
	}
	pelePathCache[d] = parsed
	pelePathMu.Unlock()
	return parsed, true
}

// PaintOptions controls direct GPU rendering of a Pele diagram onto a mygo/ui *ui.Painter.
type PaintOptions struct {
	Scale          float64 // 0 => auto-fit to bounds
	OffsetX        float64
	OffsetY        float64
	HoverNodeID    string
	SelectedNodeID string
	HighlightColor string
	DimOpacity     float32
}

// MyGoPainterTarget implements RenderTarget by issuing native GPU draw calls to *ui.Painter.
type MyGoPainterTarget struct {
	painter *ui.Painter
	originX float64
	originY float64
	scale   float64
	txStack [][2]float64
	curTX   float64
	curTY   float64
}

func NewMyGoPainterTarget(p *ui.Painter, originX, originY, scale float64) *MyGoPainterTarget {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1.0
	}
	return &MyGoPainterTarget{
		painter: p,
		originX: originX,
		originY: originY,
		scale:   scale,
	}
}

func (t *MyGoPainterTarget) sx(x float64) float32 {
	return float32(t.originX + (x+t.curTX)*t.scale)
}

func (t *MyGoPainterTarget) sy(y float64) float32 {
	return float32(t.originY + (y+t.curTY)*t.scale)
}

func (t *MyGoPainterTarget) sd(v float64) float32 {
	return float32(v * t.scale)
}

func (t *MyGoPainterTarget) Begin(width, height float64, bg string) {
	if t.painter == nil {
		return
	}
	if c, ok := parseMyGoColor(bg, 1.0); ok && c.A > 0 {
		t.painter.Fill(ui.Rect{
			X: float32(t.originX),
			Y: float32(t.originY),
			W: t.sd(width),
			H: t.sd(height),
		}, c, 0)
	}
}

func (t *MyGoPainterTarget) DrawRect(x, y, w, h, rx, _ float64, ds DrawStyle) {
	if t.painter == nil || w <= 0 || h <= 0 {
		return
	}
	r := ui.Rect{X: t.sx(x), Y: t.sy(y), W: t.sd(w), H: t.sd(h)}
	rad := t.sd(rx)
	if fc, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity); ok && fc.A > 0 {
		t.painter.Fill(r, fc, rad)
	}
	if sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity); ok && sc.A > 0 {
		sw := t.sd(math.Max(ds.StrokeWidth, 1.0))
		if len(ds.DashArray) > 0 {
			t.painter.StrokeDashed(r, sc, rad, sw)
		} else {
			t.painter.Border(r, sc, sw, rad)
		}
	}
}

func (t *MyGoPainterTarget) DrawCircle(cx, cy, r float64, ds DrawStyle) {
	if t.painter == nil || r <= 0 {
		return
	}
	var p ui.Path
	p.Circle(t.sx(cx), t.sy(cy), t.sd(r))
	t.paintPath(&p, ds)
}

func (t *MyGoPainterTarget) DrawEllipse(cx, cy, rx, ry float64, ds DrawStyle) {
	if t.painter == nil || rx <= 0 || ry <= 0 {
		return
	}
	var p ui.Path
	const steps = 32
	for i := 0; i <= steps; i++ {
		ang := (2.0 * math.Pi * float64(i)) / steps
		px := t.sx(cx + rx*math.Cos(ang))
		py := t.sy(cy + ry*math.Sin(ang))
		if i == 0 {
			p.MoveTo(px, py)
		} else {
			p.LineTo(px, py)
		}
	}
	p.Close()
	t.paintPath(&p, ds)
}

func (t *MyGoPainterTarget) DrawLine(x1, y1, x2, y2 float64, ds DrawStyle) {
	if t.painter == nil {
		return
	}
	sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity)
	if !ok || sc.A == 0 {
		return
	}
	sw := t.sd(math.Max(ds.StrokeWidth, 1.0))
	if len(ds.DashArray) > 0 {
		var p ui.Path
		p.MoveTo(t.sx(x1), t.sy(y1))
		p.LineTo(t.sx(x2), t.sy(y2))
		dashes := make([]float32, len(ds.DashArray))
		for i, v := range ds.DashArray {
			dashes[i] = t.sd(v)
		}
		p.Dash(0, dashes...)
		t.painter.StrokePath(&p, sw, sc)
		return
	}
	if math.Abs(x1-x2) < 0.01 || math.Abs(y1-y2) < 0.01 {
		t.painter.Line(t.sx(x1), t.sy(y1), t.sx(x2), t.sy(y2), sw, sc)
		return
	}
	var seg [2][2]float32
	seg[0] = [2]float32{t.sx(x1), t.sy(y1)}
	seg[1] = [2]float32{t.sx(x2), t.sy(y2)}
	t.painter.StrokePolyline(seg[:], sw, sc)
}

func (t *MyGoPainterTarget) DrawPolygon(points [][2]float64, closed bool, ds DrawStyle) {
	if t.painter == nil || len(points) < 2 {
		return
	}
	var p ui.Path
	for i, pt := range points {
		if i == 0 {
			p.MoveTo(t.sx(pt[0]), t.sy(pt[1]))
		} else {
			p.LineTo(t.sx(pt[0]), t.sy(pt[1]))
		}
	}
	if closed {
		p.Close()
	}
	t.paintPath(&p, ds)
}

func (t *MyGoPainterTarget) DrawPath(d string, ds DrawStyle) {
	if t.painter == nil || d == "" {
		return
	}
	parsed, ok := cachedPeleUIPath(d)
	if !ok {
		return
	}
	if t.curTX == 0 && t.curTY == 0 && math.Abs(t.scale-1.0) < 1e-6 && t.originX == 0 && t.originY == 0 {
		t.paintPath(parsed, ds)
		return
	}
	ox := float32(t.originX + t.curTX*t.scale)
	oy := float32(t.originY + t.curTY*t.scale)
	sc := float32(t.scale)
	mat := ui.Matrix{A: sc, D: sc, X: ox, Y: oy}
	t.painter.Transform(mat, func() {
		t.paintPathRaw(parsed, ds)
	})
}

func (t *MyGoPainterTarget) paintPath(p *ui.Path, ds DrawStyle) {
	if fc, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity); ok && fc.A > 0 {
		t.painter.FillPath(p, fc)
	}
	if sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity); ok && sc.A > 0 {
		if len(ds.DashArray) > 0 {
			dashes := make([]float32, len(ds.DashArray))
			for i, v := range ds.DashArray {
				dashes[i] = t.sd(v)
			}
			p.Dash(0, dashes...)
		}
		t.painter.StrokePath(p, t.sd(math.Max(ds.StrokeWidth, 1.0)), sc)
	}
}

func (t *MyGoPainterTarget) paintPathRaw(p *ui.Path, ds DrawStyle) {
	if fc, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity); ok && fc.A > 0 {
		t.painter.FillPath(p, fc)
	}
	if sc, ok := parseMyGoColor(ds.Stroke, ds.Opacity*ds.StrokeOpacity); ok && sc.A > 0 {
		if len(ds.DashArray) > 0 {
			dashes := make([]float32, len(ds.DashArray))
			for i, v := range ds.DashArray {
				dashes[i] = float32(v)
			}
			p.Dash(0, dashes...)
		}
		t.painter.StrokePath(p, float32(math.Max(ds.StrokeWidth, 1.0)), sc)
	}
}

func (t *MyGoPainterTarget) DrawText(x, y float64, text string, ds DrawStyle) {
	if t.painter == nil || text == "" {
		return
	}
	c, ok := parseMyGoColor(ds.Fill, ds.Opacity*ds.FillOpacity)
	if !ok || c.A == 0 {
		return
	}
	fontSize := ds.FontSize
	if fontSize <= 0 {
		fontSize = 14.0
	}
	ts := TextStyleNone
	if ds.FontWeight == "bold" || ds.FontWeight == "600" || ds.FontWeight == "700" {
		ts |= TextStyleBold
	}
	if ds.FontStyle == "italic" {
		ts |= TextStyleItalic
	}
	drawX := x
	switch ds.TextAnchor {
	case "middle":
		w := DefaultMeasurer.Width(text, fontSize, ts)
		drawX = x - w/2.0
	case "end":
		w := DefaultMeasurer.Width(text, fontSize, ts)
		drawX = x - w
	}
	// SVG text y is baseline; ui.Painter.Text y is top-left.
	drawY := y - fontSize*0.82
	attr := style.FontSize(t.sd(fontSize))
	if ts.Contains(TextStyleBold) {
		attr = style.Of(attr, style.FontWeight(style.Bold))
	}
	shaped := t.painter.ShapeText(text, attr, 0)
	t.painter.Text(shaped, t.sx(drawX), t.sy(drawY), c)
}

func (t *MyGoPainterTarget) PushGroup(tx, ty float64, _, _ string, _ DrawStyle) {
	t.txStack = append(t.txStack, [2]float64{t.curTX, t.curTY})
	t.curTX += tx
	t.curTY += ty
}

func (t *MyGoPainterTarget) PopGroup() {
	if len(t.txStack) > 0 {
		prev := t.txStack[len(t.txStack)-1]
		t.txStack = t.txStack[:len(t.txStack)-1]
		t.curTX, t.curTY = prev[0], prev[1]
	}
}

// PaintScene renders a retained Scene directly onto a mygo/ui Painter within bounds.
func PaintScene(p *ui.Painter, scene *Scene, bounds ui.Rect, opts PaintOptions) {
	if p == nil || scene == nil {
		return
	}
	scale := opts.Scale
	if scale <= 0 {
		if scene.Width > 0 && scene.Height > 0 && bounds.W > 0 && bounds.H > 0 {
			scale = math.Min(float64(bounds.W)/scene.Width, float64(bounds.H)/scene.Height)
		} else {
			scale = 1.0
		}
	}
	ox := float64(bounds.X) + opts.OffsetX
	oy := float64(bounds.Y) + opts.OffsetY
	target := NewMyGoPainterTarget(p, ox, oy, scale)
	scene.Replay(target)
}

// Paint renders the diagram directly onto a mygo/ui GPU *ui.Painter, including optional hover/selection overlays.
func (r *RenderResult) Paint(p *ui.Painter, bounds ui.Rect, opts PaintOptions) {
	if r == nil || p == nil {
		return
	}
	scene := r.Scene()
	scale := opts.Scale
	if scale <= 0 {
		if r.Width > 0 && r.Height > 0 && bounds.W > 0 && bounds.H > 0 {
			scale = math.Min(float64(bounds.W)/r.Width, float64(bounds.H)/r.Height)
		} else {
			scale = 1.0
		}
	}
	PaintScene(p, scene, bounds, PaintOptions{
		Scale:   scale,
		OffsetX: opts.OffsetX,
		OffsetY: opts.OffsetY,
	})

	activeID := opts.SelectedNodeID
	if activeID == "" {
		activeID = opts.HoverNodeID
	}
	if activeID == "" {
		return
	}
	hlColorStr := opts.HighlightColor
	if hlColorStr == "" {
		if r.Theme != nil {
			hlColorStr = r.Theme.Accent()
		} else {
			hlColorStr = "#5b7bd5"
		}
	}
	hlColor, ok := parseMyGoColor(hlColorStr, 1.0)
	if !ok {
		hlColor = style.Hex("#5b7bd5")
	}
	ox := float64(bounds.X) + opts.OffsetX
	oy := float64(bounds.Y) + opts.OffsetY
	for _, node := range r.HitMap.Nodes {
		if node.ID == activeID {
			nr := ui.Rect{
				X: float32(ox + node.X*r.Width*scale),
				Y: float32(oy + node.Y*r.Height*scale),
				W: float32(node.W * r.Width * scale),
				H: float32(node.H * r.Height * scale),
			}
			p.Border(nr, hlColor, 2, 4)
		}
	}
	conn := r.HitMap.TransitiveConnected(activeID)
	for _, ei := range append(conn.UpstreamEdges, conn.DownstreamEdges...) {
		if ei < 0 || ei >= len(r.HitMap.Edges) {
			continue
		}
		edge := r.HitMap.Edges[ei]
		if len(edge.Points) < 2 {
			continue
		}
		pts := make([][2]float32, len(edge.Points))
		for i, pt := range edge.Points {
			pts[i] = [2]float32{
				float32(ox + pt[0]*r.Width*scale),
				float32(oy + pt[1]*r.Height*scale),
			}
		}
		p.StrokePolyline(pts, float32(math.Max(2.0, 2.0*scale)), hlColor.Alpha(0.85))
	}
}

func parseMyGoColor(raw string, opacity float64) (style.Color, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "none" || s == "transparent" {
		return style.Color{}, false
	}
	if opacity <= 0 {
		return style.Color{}, false
	}
	if opacity > 1 {
		opacity = 1
	}
	if r, g, b, ok := ParseHexRGB(s); ok {
		return style.RGBA(r, g, b, float32(opacity)), true
	}
	switch s {
	case "white":
		return style.RGBA(255, 255, 255, float32(opacity)), true
	case "black":
		return style.RGBA(0, 0, 0, float32(opacity)), true
	case "red":
		return style.RGBA(255, 0, 0, float32(opacity)), true
	case "green":
		return style.RGBA(0, 128, 0, float32(opacity)), true
	case "blue":
		return style.RGBA(0, 0, 255, float32(opacity)), true
	case "gray", "grey":
		return style.RGBA(128, 128, 128, float32(opacity)), true
	case "yellow":
		return style.RGBA(255, 255, 0, float32(opacity)), true
	case "orange":
		return style.RGBA(255, 165, 0, float32(opacity)), true
	case "purple":
		return style.RGBA(128, 0, 128, float32(opacity)), true
	case "cyan", "aqua":
		return style.RGBA(0, 255, 255, float32(opacity)), true
	case "pink":
		return style.RGBA(255, 192, 203, float32(opacity)), true
	}
	if strings.HasPrefix(s, "rgb(") || strings.HasPrefix(s, "rgba(") {
		open := strings.IndexByte(s, '(')
		closeIdx := strings.LastIndexByte(s, ')')
		if open >= 0 && closeIdx > open {
			args, ok := parseCSSFuncArgs(s[open+1:closeIdx], false)
			if ok && len(args) >= 3 {
				r := cssAmount(args[0], 255.0)
				g := cssAmount(args[1], 255.0)
				b := cssAmount(args[2], 255.0)
				a := 1.0
				if len(args) == 4 {
					a = cssAmount(args[3], 1.0)
				}
				if !math.IsNaN(r + g + b + a) {
					return style.RGBA(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)), float32(a*opacity)), true
				}
			}
		}
	}
	return style.RGBA(31, 31, 31, float32(opacity)), true
}

// RenderSVGToPNG rasterizes an SVG document to PNG bytes using oksvg & rasterx (pure Go, CGO_ENABLED=0).
func RenderSVGToPNG(svg string, width, height int, bg color.RGBA) ([]byte, error) {
	if width <= 0 {
		width = 1
	}
	if height <= 0 {
		height = 1
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if bg.A > 0 {
		draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	}

	cleaned := sanitizeSVGForOKSVG(svg)
	icon, err := oksvg.ReadIconStream(strings.NewReader(cleaned), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("pele png parse svg: %w", err)
	}
	icon.SetTarget(0, 0, float64(width), float64(height))
	scanner := rasterx.NewScannerGV(width, height, img, img.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	icon.Draw(dasher, 1.0)

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("pele png encode: %w", err)
	}
	return out.Bytes(), nil
}

// PNG rasterizes the RenderResult to PNG bytes at the given pixel scale (e.g. 1.0 or 2.0).
func (r *RenderResult) PNG(scale float64) ([]byte, error) {
	if r == nil {
		return nil, errors.New("pele png: nil RenderResult")
	}
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1.0
	}
	w := int(math.Ceil(math.Max(1.0, r.Width) * scale))
	h := int(math.Ceil(math.Max(1.0, r.Height) * scale))
	bg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	if r.Theme != nil {
		pal := r.Theme.Palette()
		if cr, cg, cb, ok := ParseHexRGB(pal.Bg); ok {
			bg = color.RGBA{R: cr, G: cg, B: cb, A: 255}
		}
	}
	return RenderSVGToPNG(r.SVG, w, h, bg)
}

// sanitizeSVGForOKSVG strips XML/CSS features oksvg cannot parse (e.g. CSS var(), color-mix(), nested <svg> icons).
func sanitizeSVGForOKSVG(svg string) string {
	// Resolve any remaining CSS custom properties for CssVariables mode.
	pal := LightPalette()
	if strings.Contains(svg, "var(--") {
		r := strings.NewReplacer(
			"var(--_bg)", pal.Bg,
			"var(--_fg)", pal.Fg,
			"var(--_m)", pal.Muted,
			"var(--_l)", pal.Line,
			"var(--_s)", pal.Surface,
			"var(--_a)", pal.SurfaceAlt,
			"var(--_b)", pal.Border,
			"var(--_c)", pal.Accent,
			` style="rx:var(--_r)"`, ` rx="4"`,
			"rx:var(--_r);", "",
		)
		svg = r.Replace(svg)
	}
	return svg
}

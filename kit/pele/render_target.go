package pele

import (
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"sync"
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
		t.buf.WriteString(fmt.Sprintf(`<rect x="0" y="0" width="%s" height="%s" fill="%s"/>`, Num(width), Num(height), Esc(bg)))
	}
}

func svgStyleAttrs(s DrawStyle) string {
	var b strings.Builder
	if s.Fill != "" {
		b.WriteString(fmt.Sprintf(` fill="%s"`, Esc(s.Fill)))
	}
	if s.Stroke != "" && s.Stroke != "none" {
		b.WriteString(fmt.Sprintf(` stroke="%s"`, Esc(s.Stroke)))
		if s.StrokeWidth > 0 && math.Abs(s.StrokeWidth-1.0) > 1e-6 {
			b.WriteString(fmt.Sprintf(` stroke-width="%s"`, Num(s.StrokeWidth)))
		}
	}
	if len(s.DashArray) > 0 {
		parts := make([]string, len(s.DashArray))
		for i, v := range s.DashArray {
			parts[i] = Num(v)
		}
		b.WriteString(fmt.Sprintf(` stroke-dasharray="%s"`, strings.Join(parts, ",")))
	}
	if s.Opacity > 0 && s.Opacity < 1.0 {
		b.WriteString(fmt.Sprintf(` opacity="%s"`, Num(s.Opacity)))
	}
	if s.FillOpacity > 0 && s.FillOpacity < 1.0 {
		b.WriteString(fmt.Sprintf(` fill-opacity="%s"`, Num(s.FillOpacity)))
	}
	if s.StrokeOpacity > 0 && s.StrokeOpacity < 1.0 {
		b.WriteString(fmt.Sprintf(` stroke-opacity="%s"`, Num(s.StrokeOpacity)))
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
	t.buf.WriteString(fmt.Sprintf(`<rect %s%s%s/>`, RectBox(x, y, w, h), rxAttr, svgStyleAttrs(style)))
}

func (t *SVGTarget) DrawCircle(cx, cy, r float64, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<circle %s%s/>`, CircleBox(cx, cy, r), svgStyleAttrs(style)))
}

func (t *SVGTarget) DrawEllipse(cx, cy, rx, ry float64, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<ellipse cx="%s" cy="%s" rx="%s" ry="%s"%s/>`, Num(cx), Num(cy), Num(rx), Num(ry), svgStyleAttrs(style)))
}

func (t *SVGTarget) DrawLine(x1, y1, x2, y2 float64, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s"%s/>`, Num(x1), Num(y1), Num(x2), Num(y2), svgStyleAttrs(style)))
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
	t.buf.WriteString(fmt.Sprintf(`<%s points="%s"%s/>`, tag, pts.String(), svgStyleAttrs(style)))
}

func (t *SVGTarget) DrawPath(d string, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<path d="%s"%s/>`, Esc(d), svgStyleAttrs(style)))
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
	t.buf.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="%s"%s%s>%s</text>`,
		Num(x), Num(y), Esc(anchor), extra, svgStyleAttrs(style), Esc(text)))
}

func (t *SVGTarget) PushGroup(tx, ty float64, className, dataID string, style DrawStyle) {
	var attrs strings.Builder
	if className != "" {
		attrs.WriteString(fmt.Sprintf(` class="%s"`, Esc(className)))
	}
	if dataID != "" {
		attrs.WriteString(fmt.Sprintf(` data-id="%s"`, Esc(dataID)))
	}
	if tx != 0 || ty != 0 {
		attrs.WriteString(" " + TranslateAttr(tx, ty))
	}
	attrs.WriteString(svgStyleAttrs(style))
	t.buf.WriteString(fmt.Sprintf("<g%s>", attrs.String()))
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

	type groupFrame struct {
		style DrawStyle
	}
	stack := []groupFrame{{style: base}}
	curStyle := func() DrawStyle { return stack[len(stack)-1].style }

	resolvePaint := func(val string) string {
		val = strings.TrimSpace(val)
		if val == "" {
			return ""
		}
		if strings.HasPrefix(val, "var(") {
			return resolveCSSVar(val, &pal)
		}
		if val == "currentColor" {
			return pal.Fg
		}
		return val
	}

	applyTagStyle := func(parent DrawStyle, tag string) DrawStyle {
		s := parent
		if v := xmlAttrValue(tag, "fill"); v != "" {
			s.Fill = resolvePaint(v)
		}
		if v := xmlAttrValue(tag, "stroke"); v != "" {
			s.Stroke = resolvePaint(v)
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
			if v, ok := ExtractCSSProp(styleStr, "fill"); ok {
				s.Fill = resolvePaint(v)
			}
			if v, ok := ExtractCSSProp(styleStr, "stroke"); ok {
				s.Stroke = resolvePaint(v)
			}
			if v, ok := ExtractCSSProp(styleStr, "stroke-width"); ok {
				v = strings.TrimSuffix(strings.TrimSpace(v), "px")
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					s.StrokeWidth = f
				}
			}
			if v, ok := ExtractCSSProp(styleStr, "opacity"); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					s.Opacity *= f
				}
			}
			if v, ok := ExtractCSSProp(styleStr, "fill-opacity"); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					s.FillOpacity *= f
				}
			}
			if v, ok := ExtractCSSProp(styleStr, "stroke-opacity"); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					s.StrokeOpacity *= f
				}
			}
			if v, ok := ExtractCSSProp(styleStr, "stroke-dasharray"); ok && strings.TrimSpace(v) != "none" {
				s.DashArray = parseNumberList(v)
			}
			if v, ok := ExtractCSSProp(styleStr, "font-size"); ok {
				v = strings.TrimSuffix(strings.TrimSpace(v), "px")
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					s.FontSize = f
				}
			}
		}
		return s
	}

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
		pos = start + endRel + 1

		if strings.HasPrefix(tag, "</g>") {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
				rec.PopGroup()
			}
			continue
		}
		if strings.HasPrefix(tag, "<g") && (len(tag) > 2 && (tag[2] == ' ' || tag[2] == '>')) {
			st := applyTagStyle(curStyle(), tag)
			tx, ty := parseSVGTranslate(xmlAttrValue(tag, "transform"))
			className := xmlAttrValue(tag, "class")
			dataID := xmlAttrValue(tag, "data-id")
			rec.PushGroup(tx, ty, className, dataID, st)
			if !strings.HasSuffix(tag, "/>") {
				stack = append(stack, groupFrame{style: st})
			} else {
				rec.PopGroup()
			}
			continue
		}
		if strings.HasPrefix(tag, "<svg ") {
			st := applyTagStyle(curStyle(), tag)
			stack[len(stack)-1].style = st
			continue
		}
		if strings.HasPrefix(tag, "<rect ") {
			st := applyTagStyle(curStyle(), tag)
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
				rx = pal.Radius
				ry = pal.Radius
			}
			rec.DrawRect(x, y, w, h, rx, ry, st)
			continue
		}
		if strings.HasPrefix(tag, "<circle ") {
			st := applyTagStyle(curStyle(), tag)
			cx, _ := xmlAttrFloat(tag, "cx")
			cy, _ := xmlAttrFloat(tag, "cy")
			r, _ := xmlAttrFloat(tag, "r")
			rec.DrawCircle(cx, cy, r, st)
			continue
		}
		if strings.HasPrefix(tag, "<ellipse ") {
			st := applyTagStyle(curStyle(), tag)
			cx, _ := xmlAttrFloat(tag, "cx")
			cy, _ := xmlAttrFloat(tag, "cy")
			rx, _ := xmlAttrFloat(tag, "rx")
			ry, _ := xmlAttrFloat(tag, "ry")
			rec.DrawEllipse(cx, cy, rx, ry, st)
			continue
		}
		if strings.HasPrefix(tag, "<line ") {
			st := applyTagStyle(curStyle(), tag)
			x1, _ := xmlAttrFloat(tag, "x1")
			y1, _ := xmlAttrFloat(tag, "y1")
			x2, _ := xmlAttrFloat(tag, "x2")
			y2, _ := xmlAttrFloat(tag, "y2")
			rec.DrawLine(x1, y1, x2, y2, st)
			continue
		}
		if strings.HasPrefix(tag, "<polygon ") || strings.HasPrefix(tag, "<polyline ") {
			st := applyTagStyle(curStyle(), tag)
			closed := strings.HasPrefix(tag, "<polygon ")
			nums := parseNumberList(xmlAttrValue(tag, "points"))
			pts := make([][2]float64, 0, len(nums)/2)
			for i := 0; i+1 < len(nums); i += 2 {
				pts = append(pts, [2]float64{nums[i], nums[i+1]})
			}
			rec.DrawPolygon(pts, closed, st)
			continue
		}
		if strings.HasPrefix(tag, "<path ") {
			st := applyTagStyle(curStyle(), tag)
			if d := xmlAttrValue(tag, "d"); d != "" {
				rec.DrawPath(d, st)
			}
			continue
		}
		if strings.HasPrefix(tag, "<text") && (len(tag) > 5 && (tag[5] == ' ' || tag[5] == '>')) {
			closeRel := strings.Index(svg[pos:], "</text>")
			if closeRel < 0 {
				continue
			}
			inner := svg[pos : pos+closeRel]
			pos = pos + closeRel + len("</text>")
			st := applyTagStyle(curStyle(), tag)
			tx, _ := xmlAttrFloat(tag, "x")
			ty, _ := xmlAttrFloat(tag, "y")
			if strings.Contains(inner, "<tspan") {
				parseTspansIntoScene(rec, inner, tx, ty, st, applyTagStyle)
			} else {
				content := xmlUnescape(inner)
				if content != "" {
					rec.DrawText(tx, ty, content, st)
				}
			}
		}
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

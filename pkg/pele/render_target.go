package pele

import (
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"sync"
)

func defaultDrawStyle() DrawStyle {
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
type sceneRecorder struct {
	Scene Scene
}

func newSceneRecorder() *sceneRecorder {
	return &sceneRecorder{}
}

func (r *sceneRecorder) Begin(width, height float64, bg string) {
	r.Scene = Scene{Width: width, Height: height, Bg: bg}
}

func (r *sceneRecorder) DrawRect(x, y, w, h, rx, ry float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpRect, X: x, Y: y, W: w, H: h, RX: rx, RY: ry, Style: style})
}

func (r *sceneRecorder) DrawCircle(cx, cy, rVal float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpCircle, X: cx, Y: cy, RX: rVal, RY: rVal, Style: style})
}

func (r *sceneRecorder) DrawEllipse(cx, cy, rx, ry float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpEllipse, X: cx, Y: cy, RX: rx, RY: ry, Style: style})
}

func (r *sceneRecorder) DrawLine(x1, y1, x2, y2 float64, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpLine, X: x1, Y: y1, X2: x2, Y2: y2, Style: style})
}

func (r *sceneRecorder) DrawPolygon(points [][2]float64, closed bool, style DrawStyle) {
	cp := make([][2]float64, len(points))
	copy(cp, points)
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPolygon, Points: cp, Closed: closed, Style: style})
}

func (r *sceneRecorder) DrawPath(d string, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPath, PathData: d, Style: style})
}

func (r *sceneRecorder) DrawText(x, y float64, text string, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpText, X: x, Y: y, Text: text, Style: style})
}

func (r *sceneRecorder) PushGroup(tx, ty float64, className, dataID string, style DrawStyle) {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPushGroup, X: tx, Y: ty, ClassName: className, DataID: dataID, Style: style})
}

func (r *sceneRecorder) PopGroup() {
	r.Scene.Ops = append(r.Scene.Ops, DrawOp{Kind: OpPopGroup})
}

// SVGTarget renders a Scene directly into standalone SVG XML markup.
type intSVGTarget struct {
	width  float64
	height float64
	bg     string
	buf    strings.Builder
}

func newSVGTarget() *intSVGTarget {
	return &intSVGTarget{}
}

func (t *intSVGTarget) Begin(width, height float64, bg string) {
	t.width = width
	t.height = height
	t.bg = bg
	t.buf.Reset()
	if bg != "" && bg != "none" && bg != "transparent" {
		t.buf.WriteString(fmt.Sprintf(`<rect x="0" y="0" width="%s" height="%s" fill="%s"/>`, intNum(width), intNum(height), intEsc(bg)))
	}
}

func svgStyleAttrs(s DrawStyle) string {
	var b strings.Builder
	if s.Fill != "" {
		b.WriteString(fmt.Sprintf(` fill="%s"`, intEsc(s.Fill)))
	}
	if s.Stroke != "" && s.Stroke != "none" {
		b.WriteString(fmt.Sprintf(` stroke="%s"`, intEsc(s.Stroke)))
		if s.StrokeWidth > 0 && math.Abs(s.StrokeWidth-1.0) > 1e-6 {
			b.WriteString(fmt.Sprintf(` stroke-width="%s"`, intNum(s.StrokeWidth)))
		}
	}
	if len(s.DashArray) > 0 {
		parts := make([]string, len(s.DashArray))
		for i, v := range s.DashArray {
			parts[i] = intNum(v)
		}
		b.WriteString(fmt.Sprintf(` stroke-dasharray="%s"`, strings.Join(parts, ",")))
	}
	if s.Opacity > 0 && s.Opacity < 1.0 {
		b.WriteString(fmt.Sprintf(` opacity="%s"`, intNum(s.Opacity)))
	}
	if s.FillOpacity > 0 && s.FillOpacity < 1.0 {
		b.WriteString(fmt.Sprintf(` fill-opacity="%s"`, intNum(s.FillOpacity)))
	}
	if s.StrokeOpacity > 0 && s.StrokeOpacity < 1.0 {
		b.WriteString(fmt.Sprintf(` stroke-opacity="%s"`, intNum(s.StrokeOpacity)))
	}
	return b.String()
}

func (t *intSVGTarget) DrawRect(x, y, w, h, rx, ry float64, style DrawStyle) {
	rxAttr := ""
	if rx > 0 {
		rxAttr = fmt.Sprintf(` rx="%s"`, intNum(rx))
	}
	if ry > 0 && math.Abs(ry-rx) > 1e-6 {
		rxAttr += fmt.Sprintf(` ry="%s"`, intNum(ry))
	}
	t.buf.WriteString(fmt.Sprintf(`<rect %s%s%s/>`, rectBox(x, y, w, h), rxAttr, svgStyleAttrs(style)))
}

func (t *intSVGTarget) DrawCircle(cx, cy, r float64, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<circle %s%s/>`, circleBox(cx, cy, r), svgStyleAttrs(style)))
}

func (t *intSVGTarget) DrawEllipse(cx, cy, rx, ry float64, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<ellipse cx="%s" cy="%s" rx="%s" ry="%s"%s/>`, intNum(cx), intNum(cy), intNum(rx), intNum(ry), svgStyleAttrs(style)))
}

func (t *intSVGTarget) DrawLine(x1, y1, x2, y2 float64, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s"%s/>`, intNum(x1), intNum(y1), intNum(x2), intNum(y2), svgStyleAttrs(style)))
}

func (t *intSVGTarget) DrawPolygon(points [][2]float64, closed bool, style DrawStyle) {
	var pts strings.Builder
	for i, p := range points {
		if i > 0 {
			pts.WriteByte(' ')
		}
		pts.WriteString(intNum(p[0]))
		pts.WriteByte(',')
		pts.WriteString(intNum(p[1]))
	}
	tag := "polyline"
	if closed {
		tag = "polygon"
	}
	t.buf.WriteString(fmt.Sprintf(`<%s points="%s"%s/>`, tag, pts.String(), svgStyleAttrs(style)))
}

func (t *intSVGTarget) DrawPath(d string, style DrawStyle) {
	t.buf.WriteString(fmt.Sprintf(`<path d="%s"%s/>`, intEsc(d), svgStyleAttrs(style)))
}

func (t *intSVGTarget) DrawText(x, y float64, text string, style DrawStyle) {
	anchor := style.TextAnchor
	if anchor == "" {
		anchor = "start"
	}
	extra := ""
	if style.FontSize > 0 {
		extra += fmt.Sprintf(` font-size="%s"`, intNum(style.FontSize))
	}
	if style.FontWeight != "" {
		extra += fmt.Sprintf(` font-weight="%s"`, intEsc(style.FontWeight))
	}
	t.buf.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="%s"%s%s>%s</text>`,
		intNum(x), intNum(y), intEsc(anchor), extra, svgStyleAttrs(style), intEsc(text)))
}

func (t *intSVGTarget) PushGroup(tx, ty float64, className, dataID string, style DrawStyle) {
	var attrs strings.Builder
	if className != "" {
		attrs.WriteString(fmt.Sprintf(` class="%s"`, intEsc(className)))
	}
	if dataID != "" {
		attrs.WriteString(fmt.Sprintf(` data-id="%s"`, intEsc(dataID)))
	}
	if tx != 0 || ty != 0 {
		attrs.WriteString(" " + translateAttr(tx, ty))
	}
	attrs.WriteString(svgStyleAttrs(style))
	t.buf.WriteString(fmt.Sprintf("<g%s>", attrs.String()))
}

func (t *intSVGTarget) PopGroup() {
	t.buf.WriteString("</g>")
}

func (t *intSVGTarget) SVG() string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s">%s</svg>`,
		intNum(t.width), intNum(t.height), intNum(t.width), intNum(t.height), t.buf.String())
}

// ParseSceneFromSVG converts any Pele-rendered SVG document into a typed Scene IR
// so all 33 Mermaid diagrams can paint directly onto mygo/ui Painter or inspect geometry.
func parseSceneFromSVG(svg string, width, height float64, theme *SvgTheme) *Scene {
	if theme == nil {
		theme = newSvgTheme(ThemeModeLight(), "", "")
	}
	pal := theme.Palette()
	rec := newSceneRecorder()
	rec.Begin(width, height, pal.Bg)

	base := defaultDrawStyle()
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
			if v, ok := extractCSSProp(styleStr, "fill"); ok {
				s.Fill = resolvePaint(v)
			}
			if v, ok := extractCSSProp(styleStr, "stroke"); ok {
				s.Stroke = resolvePaint(v)
			}
			if v, ok := extractCSSProp(styleStr, "stroke-width"); ok {
				v = strings.TrimSuffix(strings.TrimSpace(v), "px")
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					s.StrokeWidth = f
				}
			}
			if v, ok := extractCSSProp(styleStr, "opacity"); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					s.Opacity *= f
				}
			}
			if v, ok := extractCSSProp(styleStr, "fill-opacity"); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					s.FillOpacity *= f
				}
			}
			if v, ok := extractCSSProp(styleStr, "stroke-opacity"); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					s.StrokeOpacity *= f
				}
			}
			if v, ok := extractCSSProp(styleStr, "stroke-dasharray"); ok && strings.TrimSpace(v) != "none" {
				s.DashArray = parseNumberList(v)
			}
			if v, ok := extractCSSProp(styleStr, "font-size"); ok {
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

func parseTspansIntoScene(rec *sceneRecorder, inner string, baseX, baseY float64, baseStyle DrawStyle, applyStyle func(DrawStyle, string) DrawStyle) {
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

	sc := parseSceneFromSVG(r.SVG, r.Width, r.Height, r.Theme)
	peleSceneMu.Lock()
	if len(peleSceneCache) >= 128 {
		clear(peleSceneCache)
	}
	peleSceneCache[key] = sc
	peleSceneMu.Unlock()
	return sc
}

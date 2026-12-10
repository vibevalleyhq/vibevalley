package chart

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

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

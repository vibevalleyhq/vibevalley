package pele

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func IsInvalidXMLChar(c rune) bool {
	return c <= 0x08 || c == 0x0b || c == 0x0c || (c >= 0x0e && c <= 0x1f) || c == 0x7f || c == 0xfffe || c == 0xffff
}

func HasInvalidXMLChar(text string) bool {
	for _, c := range text {
		if IsInvalidXMLChar(c) {
			return true
		}
	}
	return false
}

// Esc escapes text for XML and strips invalid XML control characters.
func Esc(text string) string {
	needs := false
	for _, c := range text {
		if c == '&' || c == '<' || c == '>' || c == '"' || IsInvalidXMLChar(c) {
			needs = true
			break
		}
	}
	if !needs {
		return text
	}
	var out strings.Builder
	out.Grow(len(text) + 8)
	for _, ch := range text {
		switch ch {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		default:
			if !IsInvalidXMLChar(ch) {
				out.WriteRune(ch)
			}
		}
	}
	return out.String()
}

// EscText decodes Mermaid/HTML entities first, then XML-escapes for display text.
func EscText(text string) string {
	return Esc(DecodeEntities(text))
}

// Num formats coordinates rounded to two decimals matching Pele's num().
func Num(value float64) string {
	n := math.Round(value * 100.0)
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return "0"
	}
	if math.Abs(n) < 1e11 {
		neg := n < 0
		m := uint64(math.Abs(n))
		q := m / 100
		frac := m % 100
		sign := ""
		if neg {
			sign = "-"
		}
		if frac == 0 {
			return sign + strconv.FormatUint(q, 10)
		}
		if frac%10 == 0 {
			return fmt.Sprintf("%s%d.%d", sign, q, frac/10)
		}
		return fmt.Sprintf("%s%d.%02d", sign, q, frac)
	}
	return strconv.FormatFloat(n/100.0, 'g', -1, 64)
}

func SpanStyle(style TextStyle, theme *SvgTheme) string {
	var out strings.Builder
	if style.Contains(TextStyleBold) {
		out.WriteString(fmt.Sprintf(` font-weight="%s"`, theme.BoldWeight()))
	}
	if style.Contains(TextStyleItalic) {
		out.WriteString(` font-style="italic"`)
	}
	if style.Contains(TextStyleMono) {
		out.WriteString(fmt.Sprintf(` font-family="%s"`, theme.FontMono()))
	}
	if style.Contains(TextStyleUnderline) {
		out.WriteString(` text-decoration="underline"`)
	}
	if style.Contains(TextStyleSub) {
		out.WriteString(` baseline-shift="sub" font-size="smaller"`)
	} else if style.Contains(TextStyleSup) {
		out.WriteString(` baseline-shift="super" font-size="smaller"`)
	}
	return out.String()
}

func SharedStyle(label *Label) TextStyle {
	shared := TextStyleBold | TextStyleItalic | TextStyleMono
	any := false
	for _, line := range label.Lines {
		for _, span := range line {
			if span.Icon != "" || span.Text == "" {
				continue
			}
			shared &= span.Style
			any = true
		}
	}
	if any {
		return shared
	}
	return TextStyleNone
}

func TextStyleAttrs(attrs string, shared TextStyle, theme *SvgTheme) string {
	var out strings.Builder
	out.WriteString(attrs)
	if shared.Contains(TextStyleBold) && !strings.Contains(attrs, ` font-weight="`) {
		out.WriteString(fmt.Sprintf(` font-weight="%s"`, theme.BoldWeight()))
	}
	if shared.Contains(TextStyleItalic) && !strings.Contains(attrs, ` font-style="`) {
		out.WriteString(` font-style="italic"`)
	}
	if shared.Contains(TextStyleMono) && !strings.Contains(attrs, ` font-family="`) {
		out.WriteString(fmt.Sprintf(` font-family="%s"`, theme.FontMono()))
	}
	return out.String()
}

func extractSVGAttr(attrs, name string) (string, bool) {
	needle := " " + name + `="`
	idx := strings.Index(attrs, needle)
	if idx < 0 {
		return "", false
	}
	start := idx + len(needle)
	end := strings.IndexByte(attrs[start:], '"')
	if end < 0 {
		return "", false
	}
	return attrs[start : start+end], true
}

type mathLook struct {
	attrs  string
	halo   string
	isHalo bool
}

func computeMathLook(attrs string) mathLook {
	style, _ := extractSVGAttr(attrs, "style")
	fill, ok := ExtractCSSProp(style, "fill")
	if !ok {
		fill, _ = extractSVGAttr(attrs, "fill")
	}
	fill = strings.TrimSpace(fill)
	if fill == "none" {
		stroke, ok := extractSVGAttr(attrs, "stroke")
		if !ok {
			stroke = "none"
		}
		return mathLook{halo: stroke, isHalo: true}
	}
	op, _ := ExtractCSSProp(style, "opacity")
	op = strings.TrimSpace(op)
	var out strings.Builder
	if fill != "" {
		out.WriteString(fmt.Sprintf(` color="%s"`, fill))
	}
	if op != "" {
		out.WriteString(fmt.Sprintf(` opacity="%s"`, op))
	}
	return mathLook{attrs: out.String()}
}

// LabelSVG writes a measured label as pure SVG <text> / <tspan> centered on (cx, cy).
func LabelSVG(label *Label, cx, cy float64, attrs string, theme *SvgTheme, icons IconResolver) string {
	if label == nil || len(label.Lines) == 0 {
		return ""
	}
	lh := label.LineHeight
	shift := label.Size * 0.35
	top := cy - label.Height/2.0

	if len(label.Lines) == 1 && len(label.Lines[0]) == 1 {
		only := label.Lines[0][0]
		if only.Icon == "" && only.Math == nil && only.Style.IsEmpty() {
			return fmt.Sprintf(`<text%s x="%s" y="%s" text-anchor="middle">%s</text>`,
				attrs, Num(cx), Num(top+lh/2.0+shift), Esc(only.Text))
		}
	}

	shared := SharedStyle(label)
	var look *mathLook
	resolvedAttrs := TextStyleAttrs(attrs, shared, theme)
	var body, extra strings.Builder

	for i, line := range label.Lines {
		h := lh
		if len(label.Heights) > i {
			h = label.Heights[i]
		}
		mid := top + h/2.0
		y := mid + shift
		placed := false
		for _, s := range line {
			if s.Icon != "" || s.Math != nil {
				placed = true
				break
			}
		}
		if placed {
			x := cx - label.Widths[i]/2.0
			for _, span := range line {
				if span.Math != nil {
					boxAttrs := fmt.Sprintf(`x="%s" y="%s" width="%s" height="%s"`,
						Num(x), Num(mid-span.Math.Height/2.0), Num(span.Math.Width), Num(span.Math.Height))
					if look == nil {
						l := computeMathLook(attrs)
						look = &l
					}
					if look.isHalo {
						extra.WriteString(fmt.Sprintf(`<rect %s rx="2" fill="%s"/>`, boxAttrs, look.halo))
					} else {
						extra.WriteString(fmt.Sprintf(`<svg class="pele-math" %s overflow="visible"%s>%s</svg>`, boxAttrs, look.attrs, span.Math.SVG))
					}
				} else if span.Icon != "" {
					side := label.Size * 1.1
					inner := ""
					if icons != nil {
						inner = icons(span.Icon)
					}
					extra.WriteString(fmt.Sprintf(
						`<svg class="pele-icon" data-icon="%s" x="%s" y="%s" width="%s" height="%s" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
						EscText(span.Icon), Num(x), Num(mid-side/2.0), Num(side), Num(side), inner))
				} else if span.Text != "" {
					body.WriteString(fmt.Sprintf(`<tspan x="%s" y="%s" text-anchor="start"%s>%s</tspan>`,
						Num(x), Num(y), SpanStyle(span.Style & ^shared, theme), Esc(span.Text)))
				}
				x += span.Width
			}
		} else {
			for j, span := range line {
				pos := ""
				if j == 0 {
					pos = fmt.Sprintf(` x="%s" y="%s"`, Num(cx), Num(y))
				}
				body.WriteString(fmt.Sprintf("<tspan%s%s>%s</tspan>", pos, SpanStyle(span.Style & ^shared, theme), Esc(span.Text)))
			}
			if len(line) == 0 {
				body.WriteString(fmt.Sprintf(`<tspan x="%s" y="%s"> </tspan>`, Num(cx), Num(y)))
			}
		}
		top += h
	}
	return fmt.Sprintf(`<text%s text-anchor="middle" xml:space="preserve">%s</text>%s`, resolvedAttrs, body.String(), extra.String())
}

func PushGroup(out *strings.Builder, class, body string) {
	if body != "" {
		out.WriteString(fmt.Sprintf(`<g class="%s">%s</g>`, class, body))
	}
}

func RectBox(x, y, w, h float64) string {
	return fmt.Sprintf(`x="%s" y="%s" width="%s" height="%s"`, Num(x), Num(y), Num(w), Num(h))
}

func CircleBox(cx, cy, r float64) string {
	return fmt.Sprintf(`cx="%s" cy="%s" r="%s"`, Num(cx), Num(cy), Num(r))
}

func XYAttrs(x, y float64) string {
	return fmt.Sprintf(`x="%s" y="%s"`, Num(x), Num(y))
}

func TranslateAttr(x, y float64) string {
	return fmt.Sprintf(`transform="translate(%s,%s)"`, Num(x), Num(y))
}

type Accessible struct {
	AccTitle string
	AccDescr string
}

var svgWeights = [3][2]string{
	{"tw", "title"},
	{"hw", "heading"},
	{"w", "bold"},
}

func SVGDocument(
	diagramType string,
	width, height, fontSize float64,
	options *RenderOptions,
	responsive bool,
	theme *SvgTheme,
	palette *PaletteOverrides,
	acc Accessible,
	content string,
) string {
	prefix := "pele"
	if options != nil && options.IDPrefix != "" {
		prefix = Esc(options.IDPrefix)
	}
	var head, aria strings.Builder
	if acc.AccTitle != "" {
		head.WriteString(fmt.Sprintf(`<title id="%s-title">%s</title>`, prefix, EscText(acc.AccTitle)))
		aria.WriteString(fmt.Sprintf(` aria-labelledby="%s-title"`, prefix))
	}
	if acc.AccDescr != "" {
		head.WriteString(fmt.Sprintf(`<desc id="%s-desc">%s</desc>`, prefix, EscText(acc.AccDescr)))
		aria.WriteString(fmt.Sprintf(` aria-describedby="%s-desc"`, prefix))
	}

	wStr := Num(width)
	hStr := Num(height)
	fit := ""
	if responsive {
		fit = "max-width:100%;height:auto;"
	}

	if theme.IsResolved() {
		styleAttr := ""
		if fit != "" {
			styleAttr = fmt.Sprintf(` style="%s"`, fit)
		}
		return fmt.Sprintf(
			`<svg xmlns="http://www.w3.org/2000/svg" class="pele pele-%s" viewBox="0 0 %s %s" width="%s" height="%s"%s font-family="%s" font-size="%s" fill="%s" role="graphics-document document" aria-roledescription="%s"%s>%s%s</svg>`,
			diagramType, wStr, hStr, wStr, hStr, styleAttr,
			Esc(theme.FontFamily()), Num(fontSize), Esc(theme.Fg()),
			diagramType, aria.String(), head.String(), content,
		)
	}

	var weights strings.Builder
	if strings.Contains(content, "var(--_r)") {
		weights.WriteString(";--_r:" + RadiusVar)
	}
	for _, w := range svgWeights {
		if strings.Contains(content, "var(--_"+w[0]+")") {
			weights.WriteString(fmt.Sprintf(";--_%s:var(--pele-%s-weight,bold)", w[0], w[1]))
		}
	}
	palStyle := ""
	if palette != nil {
		palStyle = palette.Style
	}
	return fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" class="pele pele-%s" viewBox="0 0 %s %s" width="%s" height="%s" style="%s%s%s%s%s" fill="var(--_fg)" role="graphics-document document" aria-roledescription="%s"%s>%s%s</svg>`,
		diagramType, wStr, hStr, wStr, hStr,
		fit, RootStyleVars, weights.String(), Esc(theme.RootFontStyle(fontSize)), palStyle,
		diagramType, aria.String(), head.String(), content,
	)
}

func TitleLabel(title string, measurer TextMeasurer, size, maxWidth float64) Label {
	return LayoutLabel(title, false, measurer, size, maxWidth, TextStyleBold, nil, nil)
}

func TitleSVG(label *Label, x, y float64, theme *SvgTheme, icons IconResolver) string {
	attrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, theme.TitleWeight())
	return LabelSVG(label, x, y, attrs, theme, icons)
}

type Titled struct {
	Width   float64
	Height  float64
	Content string
}

func WithTitle(title string, measurer TextMeasurer, size, pad, width, height float64, content string, theme *SvgTheme) Titled {
	label := TitleLabel(title, measurer, size, 4000.0)
	if label.Height == 0 {
		return Titled{Width: width, Height: height, Content: content}
	}
	shift := label.Height + 12.0
	full := math.Max(width, math.Ceil(label.Width+2.0*pad))
	attrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, theme.TitleWeight())
	return Titled{
		Width:  full,
		Height: math.Ceil(height + shift),
		Content: fmt.Sprintf(`%s<g %s>%s</g>`,
			LabelSVG(&label, full/2.0, pad+label.Height/2.0, attrs, theme, nil),
			TranslateAttr((full-width)/2.0, shift),
			content,
		),
	}
}

type Crossings map[int64][]float64

func MarkCrossings(crossings Crossings, route []float64) {
	for k := 0; k+2 < len(route); k += 3 {
		key := int64(math.Round(route[k+1]))
		crossings[key] = append(crossings[key], route[k])
	}
}

func ClusterTitleX(c *layout.CNode, width float64, crossings Crossings, pad float64) float64 {
	if width == 0 {
		return c.X
	}
	top := c.Y - c.H/2.0
	left := c.X - c.W/2.0
	half := width / 2.0
	candidates := [3]float64{left + pad - 6.0 + half, c.X, left + c.W - pad + 6.0 - half}
	xs, ok := crossings[int64(math.Round(top))]
	if !ok {
		return candidates[0]
	}
	best := candidates[0]
	bestGap := -1.0
	for _, x := range candidates {
		gap := math.Inf(1)
		for _, cx := range xs {
			if cx > left && cx < left+c.W {
				d := math.Abs(cx-x) - half
				if d < gap {
					gap = d
				}
			}
		}
		if gap >= 6.0 {
			return x
		}
		if gap > bestGap+0.5 {
			bestGap = gap
			best = x
		}
	}
	return best
}

func TitleCrossed(c *layout.CNode, width, x float64, crossings Crossings) bool {
	if width <= 0 {
		return false
	}
	xs, ok := crossings[int64(math.Round(c.Y-c.H/2.0))]
	if !ok {
		return false
	}
	left := c.X - c.W/2.0
	for _, cx := range xs {
		if cx > left && cx < left+c.W && math.Abs(cx-x) < width/2.0+4.0 {
			return true
		}
	}
	return false
}

func StruckTitle(label *Label, x, y float64, attrs, id string, nodes []layout.CNode, index int, theme *SvgTheme, icons IconResolver) string {
	depth := 1
	p := nodes[index].Parent
	for p >= 0 && depth < 8 {
		depth++
		p = nodes[p].Parent
	}
	halo := theme.ClusterHalo(depth)
	outlineAttrs := fmt.Sprintf(` fill="none" stroke="%s" stroke-width="5" stroke-linejoin="round"`, halo)
	return fmt.Sprintf(`<g class="pele-cluster-title" data-id="%s">%s%s</g>`,
		id,
		LabelSVG(label, x, y, outlineAttrs, theme, icons),
		LabelSVG(label, x, y, attrs, theme, icons),
	)
}

func SignZero(v float64) float64 {
	if v > 0 {
		return 1.0
	}
	if v < 0 {
		return -1.0
	}
	return 0.0
}

func ClampPositiveOpt(value *float64, fallback float64) float64 {
	if value != nil && *value > 0 {
		return math.Min(*value, 2000.0)
	}
	return fallback
}

func HollowOn(markers, fillShape, bg string) string {
	color, ok := ExtractCSSProp(fillShape, "fill")
	color = strings.TrimSpace(color)
	if !ok || color == "" {
		return markers
	}
	return strings.ReplaceAll(markers, fmt.Sprintf(` fill="%s"`, bg), fmt.Sprintf(` fill="%s"`, color))
}

func GroupCNode(dir *layout.Dir, padX, padTop, padBottom, minW float64) layout.CNode {
	c := layout.NewCNode(0, 0, -1)
	c.IsGroup = true
	c.Dir = dir
	c.PadX = padX
	c.PadTop = padTop
	c.PadBottom = padBottom
	c.MinW = minW
	return c
}

func FlowDirOf(cnodes []layout.CNode, i int, rootDir layout.Dir) layout.Dir {
	var dir *layout.Dir
	p := cnodes[i].Parent
	for hops := 0; p >= 0 && dir == nil && hops < 10_000; hops++ {
		dir = cnodes[p].Dir
		p = cnodes[p].Parent
	}
	if dir != nil {
		return *dir
	}
	return rootDir
}

func FlowsSideways(cnodes []layout.CNode, i int, rootDir layout.Dir) bool {
	return !FlowDirOf(cnodes, i, rootDir).IsVertical()
}

func ExpandSelfLoop(c *layout.CNode, sideways bool, loopPad float64, label *Label) {
	if sideways {
		extra := 0.0
		if label.Height > 0 {
			extra = label.Height + 8.0
		}
		c.H += 2.0 * (loopPad + extra)
	} else {
		extra := 0.0
		if label.Width > 0 {
			extra = label.Width + 12.0
		}
		c.W += 2.0 * (loopPad + extra)
	}
}

type FramedLayout struct {
	Width  float64
	Height float64
	Pad    float64
	Title  Label
}

func (f *FramedLayout) TitleSVG(ctx *RenderContext) string {
	return TitleSVG(&f.Title, f.Width/2.0, f.Pad+f.Title.Height/2.0, ctx.Theme, ctx.Icons)
}

func FrameCompoundLayout(cnodes []layout.CNode, cedges []layout.CEdge, res layout.CompoundResult, titleText string, size, maxTitleW float64, ctx *RenderContext) FramedLayout {
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	title := TitleLabel(titleText, ctx.Measurer, size, maxTitleW)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	inner := math.Max(res.Width, title.Width)
	ox := pad + (inner-res.Width)/2.0
	oy := pad + titleHeight
	layout.ShiftLayout(cnodes, cedges, ox, oy)
	return FramedLayout{
		Width:  math.Ceil(inner + 2.0*pad),
		Height: math.Ceil(res.Height + titleHeight + 2.0*pad),
		Pad:    pad,
		Title:  title,
	}
}

func CollectCrossings(cnodes []layout.CNode, cedges []layout.CEdge) Crossings {
	crossings := make(Crossings)
	hasGroup := false
	for i := range cnodes {
		if cnodes[i].IsGroup {
			hasGroup = true
			break
		}
	}
	if hasGroup {
		for i := range cedges {
			MarkCrossings(crossings, cedges[i].Route)
		}
	}
	return crossings
}

func PushClusterFill(fills *[]Fill, c *layout.CNode, shapeStyle string) {
	if Paints(shapeStyle) {
		*fills = append(*fills, Fill{
			Bounds: [4]float64{c.X - c.W/2.0, c.Y - c.H/2.0, c.X + c.W/2.0, c.Y + c.H/2.0},
			Shape:  shapeStyle,
		})
	}
}

func StripDefaultClasses(cssClasses string) string {
	trimmed := strings.TrimPrefix(cssClasses, "default ")
	if trimmed == cssClasses {
		trimmed = strings.TrimPrefix(cssClasses, "default")
	}
	return ClassNames(trimmed)
}

func FilterFlowEdgeClasses(classes string) string {
	var kept []string
	for c := range strings.FieldsSeq(classes) {
		if c != "edge-thickness-normal" && c != "edge-pattern-solid" && c != "flowchart-link" {
			kept = append(kept, c)
		}
	}
	return ClassNames(strings.Join(kept, " "))
}

func ResolveEdgeStyle(compiled, inline []string) *ResolvedStyle {
	if len(inline) == 0 && len(compiled) == 0 {
		return nil
	}
	combined := make([]string, 0, len(compiled)+len(inline))
	combined = append(combined, compiled...)
	combined = append(combined, inline...)
	res := ResolveStyle(combined)
	return &res
}

type NodeInteraction struct {
	ID         string
	Label      string
	Classes    string
	Tooltip    string
	Link       string
	LinkTarget string
}

func WrapNodeInteractive(inner, text string, info NodeInteraction, links *[]LinkInfo, options *RenderOptions) string {
	isInternal := slices.Contains(strings.Fields(info.Classes), "internal-link")
	if isInternal && info.Label != "" && options.LinksEnabled() {
		name := DecodeEntities(info.Label)
		text = LinkedInternal(text, name, info.ID, links, options)
	}
	body := inner + text
	if info.Tooltip != "" {
		body = fmt.Sprintf("<title>%s</title>%s", EscText(info.Tooltip), body)
	}
	if info.Link != "" {
		targetAttr := ""
		if info.LinkTarget != "" {
			targetAttr = fmt.Sprintf(` target="%s"`, Esc(info.LinkTarget))
		}
		body = Linked(body, info.Link, info.ID, links, options, targetAttr)
	}
	return body
}

const (
	darkColorNames  = "black blue blueviolet brown crimson darkblue darkcyan darkgreen darkmagenta darkolivegreen darkorchid darkred darkslateblue darkslategray darkviolet dimgray firebrick forestgreen green indigo maroon mediumblue mediumslateblue mediumvioletred midnightblue navy olive purple rebeccapurple royalblue saddlebrown seagreen sienna slateblue steelblue teal"
	lightColorNames = "aliceblue antiquewhite aqua aquamarine azure beige bisque blanchedalmond burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk cyan darkgoldenrod darkgray darkkhaki darkorange darksalmon darkseagreen darkturquoise deeppink deepskyblue dodgerblue floralwhite fuchsia gainsboro ghostwhite gold goldenrod gray greenyellow honeydew hotpink indianred ivory khaki lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightpink lightsalmon lightseagreen lightskyblue lightslategray lightsteelblue lightyellow lime limegreen linen magenta mediumaquamarine mediumorchid mediumpurple mediumseagreen mediumspringgreen mediumturquoise mintcream mistyrose moccasin navajowhite oldlace olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum powderblue red rosybrown salmon sandybrown seashell silver skyblue slategray snow springgreen tan thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen"
)

var (
	colorSetsOnce sync.Once
	darkSetMap    map[string]struct{}
	lightSetMap   map[string]struct{}
)

func initColorSets() {
	colorSetsOnce.Do(func() {
		darkSetMap = make(map[string]struct{}, 48)
		for n := range strings.SplitSeq(darkColorNames, " ") {
			darkSetMap[n] = struct{}{}
		}
		lightSetMap = make(map[string]struct{}, 110)
		for n := range strings.SplitSeq(lightColorNames, " ") {
			lightSetMap[n] = struct{}{}
		}
	})
}

type InkTone uint8

const (
	InkNone InkTone = iota
	InkOnLight
	InkOnDark
)

func (t InkTone) Paint(theme *SvgTheme) string {
	switch t {
	case InkOnLight:
		return theme.OnLight()
	case InkOnDark:
		return theme.OnDark()
	default:
		return ""
	}
}

func linearizeChannel(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func srgbLuminance(r, g, b float64) float64 {
	return 0.2126*linearizeChannel(r) + 0.7152*linearizeChannel(g) + 0.0722*linearizeChannel(b)
}

func evenLuminance() float64 {
	fg := 31.0 / 255.0
	return math.Sqrt(1.05*(srgbLuminance(fg, fg, fg)+0.05)) - 0.05
}

func clamp01(n float64) float64 {
	if n < 0 {
		return 0
	}
	if n > 1 {
		return 1
	}
	return n
}

func parseCSSNumber(raw string) (float64, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "", false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	hasInt := false
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		hasInt = true
		i++
	}
	hasFrac := false
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			hasFrac = true
			i++
		}
		if i == fracStart {
			return 0, "", false
		}
	}
	if !hasInt && !hasFrac {
		return 0, "", false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == expStart {
			return 0, "", false
		}
	}
	numVal, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, "", false
	}
	unit := s[i:]
	if unit != "" && unit != "%" &&
		!strings.EqualFold(unit, "deg") &&
		!strings.EqualFold(unit, "grad") &&
		!strings.EqualFold(unit, "rad") &&
		!strings.EqualFold(unit, "turn") {
		return 0, "", false
	}
	return numVal, unit, true
}

func cssAmount(raw string, full float64) float64 {
	n, unit, ok := parseCSSNumber(raw)
	if !ok || (unit != "" && unit != "%") {
		return math.NaN()
	}
	if unit == "%" {
		return clamp01(n / 100.0)
	}
	return clamp01(n / full)
}

func cssHue(raw string) float64 {
	n, unit, ok := parseCSSNumber(raw)
	if !ok || unit == "%" {
		return math.NaN()
	}
	switch {
	case strings.EqualFold(unit, "turn"):
		return n * 360.0
	case strings.EqualFold(unit, "rad"):
		return (n * 180.0) / math.Pi
	case strings.EqualFold(unit, "grad"):
		return n * 0.9
	default:
		return n
	}
}

func parseCSSFuncArgs(body string, hsl bool) ([]string, bool) {
	legacy := strings.ContainsRune(body, ',')
	var main, alpha string
	hasAlpha := false
	if legacy {
		main = body
	} else {
		parts := strings.Split(body, "/")
		if len(parts) > 2 {
			return nil, false
		}
		main = parts[0]
		if len(parts) == 2 {
			alpha = parts[1]
			hasAlpha = true
		}
	}
	var list []string
	if legacy {
		for p := range strings.SplitSeq(strings.TrimSpace(main), ",") {
			list = append(list, strings.TrimSpace(p))
		}
		if len(list) < 3 || len(list) > 4 {
			return nil, false
		}
	} else {
		list = strings.Fields(main)
		if len(list) != 3 {
			return nil, false
		}
	}
	if hasAlpha {
		list = append(list, strings.TrimSpace(alpha))
	}
	if !legacy {
		for i := range list {
			if list[i] == "none" {
				list[i] = "0"
			}
		}
		return list, true
	}
	start := 0
	expected := 3
	if hsl {
		start = 1
		expected = 2
	}
	percent := 0
	for _, c := range list[start:3] {
		if strings.HasSuffix(c, "%") {
			percent++
		}
	}
	if percent == expected || (!hsl && percent == 0) {
		return list, true
	}
	return nil, false
}

func IsHexColor(value string) bool {
	digits, ok := strings.CutPrefix(value, "#")
	if !ok {
		return false
	}
	n := len(digits)
	if n != 3 && n != 4 && n != 6 && n != 8 {
		return false
	}
	for i := range n {
		if !IsHex(rune(digits[i])) {
			return false
		}
	}
	return true
}

// ParseHexRGB parses `#rgb` / `#rrggbb` into (r, g, b) bytes.
func ParseHexRGB(raw string) (uint8, uint8, uint8, bool) {
	value := strings.TrimSpace(raw)
	digits, ok := strings.CutPrefix(value, "#")
	if !ok {
		return 0, 0, 0, false
	}
	for i := 0; i < len(digits); i++ {
		if !IsHex(rune(digits[i])) {
			return 0, 0, 0, false
		}
	}
	switch len(digits) {
	case 3, 4:
		r, _ := strconv.ParseUint(digits[0:1], 16, 8)
		g, _ := strconv.ParseUint(digits[1:2], 16, 8)
		b, _ := strconv.ParseUint(digits[2:3], 16, 8)
		return uint8(r) * 17, uint8(g) * 17, uint8(b) * 17, true
	case 6, 8:
		r, _ := strconv.ParseUint(digits[0:2], 16, 8)
		g, _ := strconv.ParseUint(digits[2:4], 16, 8)
		b, _ := strconv.ParseUint(digits[4:6], 16, 8)
		return uint8(r), uint8(g), uint8(b), true
	default:
		return 0, 0, 0, false
	}
}

func PlainColor(raw string) bool {
	initColorSets()
	value := strings.ToLower(strings.TrimSpace(raw))
	name := strings.ReplaceAll(value, "grey", "gray")
	if IsHexColor(value) || value == "transparent" || value == "currentcolor" {
		return true
	}
	if _, ok := darkSetMap[name]; ok {
		return true
	}
	_, ok := lightSetMap[name]
	return ok
}

func colorLumAlpha(raw string) (float64, float64, bool) {
	initColorSets()
	value := strings.ToLower(strings.TrimSpace(raw))
	name := strings.ReplaceAll(value, "grey", "gray")
	if _, ok := darkSetMap[name]; ok {
		return 0.0, 1.0, true
	}
	if _, ok := lightSetMap[name]; ok {
		return 1.0, 1.0, true
	}
	if IsHexColor(value) {
		hex := value[1:]
		digits := hex
		if len(hex) < 6 {
			var b strings.Builder
			for i := 0; i < len(hex); i++ {
				b.WriteByte(hex[i])
				b.WriteByte(hex[i])
			}
			digits = b.String()
		}
		ch := func(i int) float64 {
			v, _ := strconv.ParseUint(digits[2*i:2*i+2], 16, 8)
			return float64(v) / 255.0
		}
		alpha := 1.0
		if len(digits) == 8 {
			alpha = ch(3)
		}
		return srgbLuminance(ch(0), ch(1), ch(2)), alpha, true
	}
	open := strings.IndexByte(value, '(')
	if open < 0 || !strings.HasSuffix(value, ")") {
		return 0, 0, false
	}
	fnName := value[:open]
	body := value[open+1 : len(value)-1]
	if strings.ContainsAny(body, "()") {
		return 0, 0, false
	}
	var hsl bool
	switch fnName {
	case "rgb", "rgba":
		hsl = false
	case "hsl", "hsla":
		hsl = true
	default:
		return 0, 0, false
	}
	list, ok := parseCSSFuncArgs(body, hsl)
	if !ok {
		return 0, 0, false
	}
	alpha := 1.0
	if len(list) == 4 {
		alpha = cssAmount(list[3], 1.0)
	}
	if math.IsNaN(alpha) {
		return 0, 0, false
	}
	var rgb [3]float64
	if !hsl {
		r := cssAmount(list[0], 255.0)
		g := cssAmount(list[1], 255.0)
		b := cssAmount(list[2], 255.0)
		if math.IsNaN(r) || math.IsNaN(g) || math.IsNaN(b) {
			return 0, 0, false
		}
		rgb = [3]float64{r, g, b}
	} else {
		hDeg := cssHue(list[0])
		s := cssAmount(list[1], 100.0)
		l := cssAmount(list[2], 100.0)
		if math.IsNaN(hDeg) || math.IsNaN(s) || math.IsNaN(l) {
			return 0, 0, false
		}
		h := math.Mod(math.Mod(hDeg, 360.0)+360.0, 360.0) / 30.0
		a := s * math.Min(l, 1.0-l)
		ch := func(k float64) float64 {
			t := math.Mod(k+h, 12.0)
			v := math.Min(t-3.0, 9.0-t)
			if v < -1.0 {
				v = -1.0
			} else if v > 1.0 {
				v = 1.0
			}
			return l - a*v
		}
		rgb = [3]float64{ch(0.0), ch(8.0), ch(4.0)}
	}
	lum := srgbLuminance(rgb[0], rgb[1], rgb[2])
	if math.IsNaN(lum + alpha) {
		return 0, 0, false
	}
	return lum, alpha, true
}

func ExtractCSSProp(style, prop string) (string, bool) {
	needle := prop + ":"
	search := 0
	for {
		rel := strings.Index(style[search:], needle)
		if rel < 0 {
			return "", false
		}
		pos := search + rel
		boundary := pos == 0 || style[pos-1] == '"' || style[pos-1] == ';' || style[pos-1] == ' '
		if boundary {
			valStart := pos + len(needle)
			valEnd := len(style)
			if r := strings.IndexAny(style[valStart:], ";\""); r >= 0 {
				valEnd = valStart + r
			}
			return style[valStart:valEnd], true
		}
		search = pos + 1
	}
}

func styleOpacity(shape string) float64 {
	product := 1.0
	for _, prop := range []string{"fill-opacity", "opacity"} {
		needle := prop + ":"
		search := 0
		for {
			rel := strings.Index(shape[search:], needle)
			if rel < 0 {
				break
			}
			pos := search + rel
			boundary := pos == 0 || shape[pos-1] == '"' || shape[pos-1] == ';'
			if boundary {
				valStart := pos + len(needle)
				valEnd := len(shape)
				if r := strings.IndexAny(shape[valStart:], ";\""); r >= 0 {
					valEnd = valStart + r
				}
				product *= cssAmount(strings.TrimSpace(shape[valStart:valEnd]), 1.0)
			}
			search = pos + 1
		}
	}
	return product
}

func InkToneFor(shape, text string) InkTone {
	fill, ok := ExtractCSSProp(shape, "fill")
	if !ok {
		return InkNone
	}
	if _, hasTextFill := ExtractCSSProp(text, "fill"); hasTextFill {
		return InkNone
	}
	lum, alpha, ok := colorLumAlpha(fill)
	if !ok {
		return InkNone
	}
	eff := alpha * styleOpacity(shape)
	if math.IsNaN(eff) || eff < 0.5 {
		return InkNone
	}
	if lum > evenLuminance() {
		return InkOnLight
	}
	return InkOnDark
}

func Ink(shape, text string, theme *SvgTheme) (string, bool) {
	tone := InkToneFor(shape, text)
	if tone == InkNone {
		return "", false
	}
	return tone.Paint(theme), true
}

func Paints(shape string) bool {
	fill, ok := ExtractCSSProp(shape, "fill")
	if !ok {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(fill))
	if lower == "" || lower == "none" || lower == "transparent" {
		return false
	}
	scale := styleOpacity(shape)
	if math.IsNaN(scale) {
		scale = 1.0
	}
	alpha := 1.0
	if _, a, ok := colorLumAlpha(lower); ok {
		alpha = a
	}
	return alpha*scale > 0.0
}

func InkFill(shape, text string, theme *SvgTheme, fallback string) string {
	color, ok := Ink(shape, text, theme)
	if !ok {
		color = fallback
	}
	if color == "" {
		return ""
	}
	return fmt.Sprintf(` fill="%s"`, color)
}

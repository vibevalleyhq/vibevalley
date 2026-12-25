package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func isInvalidXMLChar(c rune) bool {
	return c <= 0x08 || c == 0x0b || c == 0x0c || (c >= 0x0e && c <= 0x1f) || c == 0x7f || c == 0xfffe || c == 0xffff
}

func hasInvalidXMLChar(text string) bool {
	for _, c := range text {
		if isInvalidXMLChar(c) {
			return true
		}
	}
	return false
}

// Esc escapes text for XML and strips invalid XML control characters.
func intEsc(text string) string {
	needs := false
	for _, c := range text {
		if c == '&' || c == '<' || c == '>' || c == '"' || isInvalidXMLChar(c) {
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
			if !isInvalidXMLChar(ch) {
				out.WriteRune(ch)
			}
		}
	}
	return out.String()
}

// EscText decodes Mermaid/HTML entities first, then XML-escapes for display text.
func escText(text string) string {
	return intEsc(decodeEntities(text))
}

// Num formats coordinates rounded to two decimals matching Pele's num().
func intNum(value float64) string {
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

func spanStyle(style TextStyle, theme *SvgTheme) string {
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

func sharedStyle(label *intLabel) TextStyle {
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

func textStyleAttrs(attrs string, shared TextStyle, theme *SvgTheme) string {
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
	fill, ok := extractCSSProp(style, "fill")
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
	op, _ := extractCSSProp(style, "opacity")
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
func labelSVG(label *intLabel, cx, cy float64, attrs string, theme *SvgTheme, icons IconResolver) string {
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
				attrs, intNum(cx), intNum(top+lh/2.0+shift), intEsc(only.Text))
		}
	}

	shared := sharedStyle(label)
	var look *mathLook
	resolvedAttrs := textStyleAttrs(attrs, shared, theme)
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
						intNum(x), intNum(mid-span.Math.Height/2.0), intNum(span.Math.Width), intNum(span.Math.Height))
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
						escText(span.Icon), intNum(x), intNum(mid-side/2.0), intNum(side), intNum(side), inner))
				} else if span.Text != "" {
					body.WriteString(fmt.Sprintf(`<tspan x="%s" y="%s" text-anchor="start"%s>%s</tspan>`,
						intNum(x), intNum(y), spanStyle(span.Style & ^shared, theme), intEsc(span.Text)))
				}
				x += span.Width
			}
		} else {
			for j, span := range line {
				pos := ""
				if j == 0 {
					pos = fmt.Sprintf(` x="%s" y="%s"`, intNum(cx), intNum(y))
				}
				body.WriteString(fmt.Sprintf("<tspan%s%s>%s</tspan>", pos, spanStyle(span.Style & ^shared, theme), intEsc(span.Text)))
			}
			if len(line) == 0 {
				body.WriteString(fmt.Sprintf(`<tspan x="%s" y="%s"> </tspan>`, intNum(cx), intNum(y)))
			}
		}
		top += h
	}
	return fmt.Sprintf(`<text%s text-anchor="middle" xml:space="preserve">%s</text>%s`, resolvedAttrs, body.String(), extra.String())
}

func pushGroup(out *strings.Builder, class, body string) {
	if body != "" {
		out.WriteString(fmt.Sprintf(`<g class="%s">%s</g>`, class, body))
	}
}

func rectBox(x, y, w, h float64) string {
	return fmt.Sprintf(`x="%s" y="%s" width="%s" height="%s"`, intNum(x), intNum(y), intNum(w), intNum(h))
}

func circleBox(cx, cy, r float64) string {
	return fmt.Sprintf(`cx="%s" cy="%s" r="%s"`, intNum(cx), intNum(cy), intNum(r))
}

func xyAttrs(x, y float64) string {
	return fmt.Sprintf(`x="%s" y="%s"`, intNum(x), intNum(y))
}

func translateAttr(x, y float64) string {
	return fmt.Sprintf(`transform="translate(%s,%s)"`, intNum(x), intNum(y))
}

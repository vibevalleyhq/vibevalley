package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func tokenizePath(d string) []float64 {
	var out []float64
	at := -1
	for i := 0; i < len(d); {
		c := d[i]
		if c >= 'A' && c <= 'Z' && c != 'E' {
			at = len(out) + 1
			out = append(out, float64(c), 0.0)
			i++
		} else if c == '-' || c == '.' || (c >= '0' && c <= '9') {
			start := i
			if c == '-' {
				i++
			}
			dot := false
			for i < len(d) {
				k := d[i]
				if k >= '0' && k <= '9' {
					i++
				} else if k == '.' && !dot {
					dot = true
					i++
				} else {
					break
				}
			}
			if i < len(d) && (d[i] == 'e' || d[i] == 'E') {
				i++
				if i < len(d) && (d[i] == '+' || d[i] == '-') {
					i++
				}
				for i < len(d) && d[i] >= '0' && d[i] <= '9' {
					i++
				}
			}
			if at >= 0 {
				if v, err := strconv.ParseFloat(d[start:i], 64); err == nil {
					out = append(out, v)
					out[at]++
				}
			}
		} else {
			i++
		}
	}
	return out
}

func sampleArc(out *[]float64, x1, y1, rx, ry, large, sweep, x2, y2 float64) {
	hx := (x1 - x2) / 2.0
	hy := (y1 - y2) / 2.0
	if rx == 0 || ry == 0 || (hx == 0 && hy == 0) {
		*out = append(*out, x2, y2)
		return
	}
	scale := math.Max(1.0, math.Sqrt((hx*hx)/(rx*rx)+(hy*hy)/(ry*ry)))
	rx *= scale
	ry *= scale
	numK := rx*rx*ry*ry - rx*rx*hy*hy - ry*ry*hx*hx
	denK := rx*rx*hy*hy + ry*ry*hx*hx
	sign := 1.0
	if large == sweep {
		sign = -1.0
	}
	k := sign * math.Sqrt(math.Max(0, numK/denK))
	cx := (k*rx*hy)/ry + (x1+x2)/2.0
	cy := (-k*ry*hx)/rx + (y1+y2)/2.0
	from := math.Atan2((y1-cy)/ry, (x1-cx)/rx)
	turn := math.Atan2((y2-cy)/ry, (x2-cx)/rx) - from
	if sweep != 0 && turn < 0 {
		turn += 2.0 * math.Pi
	} else if sweep == 0 && turn > 0 {
		turn -= 2.0 * math.Pi
	}
	for i := 1; i <= 8; i++ {
		ang := from + (turn*float64(i))/8.0
		*out = append(*out, cx+rx*math.Cos(ang), cy+ry*math.Sin(ang))
	}
}

func sampleTokens(tokens []float64) []float64 {
	var out []float64
	x, y := 0.0, 0.0
	for i := 0; i+1 < len(tokens); {
		cmd := byte(tokens[i])
		count := int(tokens[i+1])
		s := i + 2
		e := min(s+count, len(tokens))
		i = e
		switch cmd {
		case 'H', 'V':
			for _, val := range tokens[s:e] {
				if cmd == 'H' {
					x = val
				} else {
					y = val
				}
				out = append(out, x, y)
			}
		case 'C', 'Q':
			cubic := cmd == 'C'
			step := 4
			if cubic {
				step = 6
			}
			for k := s; k+step <= e; k += step {
				x1, y1 := tokens[k], tokens[k+1]
				x2, y2 := tokens[k+2], tokens[k+3]
				x3, y3 := x2, y2
				if cubic {
					x3, y3 = tokens[k+4], tokens[k+5]
				}
				for stepI := 1; stepI <= 8; stepI++ {
					t := float64(stepI) * 0.125
					ax := x + (x1-x)*t
					ay := y + (y1-y)*t
					bx := x1 + (x2-x1)*t
					by := y1 + (y2-y1)*t
					if cubic {
						cx := x2 + (x3-x2)*t
						cy := y2 + (y3-y2)*t
						ax += (bx - ax) * t
						ay += (by - ay) * t
						bx += (cx - bx) * t
						by += (cy - by) * t
					}
					out = append(out, ax+(bx-ax)*t, ay+(by-ay)*t)
				}
				x, y = x3, y3
			}
		case 'A':
			for k := s; k+7 <= e; k += 7 {
				sampleArc(&out, x, y, tokens[k], tokens[k+1], tokens[k+3], tokens[k+4], tokens[k+5], tokens[k+6])
				x, y = tokens[k+5], tokens[k+6]
			}
		default:
			for k := s; k+2 <= e; k += 2 {
				if cmd == 'M' && k == s && len(out) > 0 {
					out = append(out, math.NaN(), math.NaN())
				}
				x, y = tokens[k], tokens[k+1]
				out = append(out, x, y)
			}
		}
	}
	return out
}

func segClipsRect(x, y, dx, dy, l, t, r, b float64) bool {
	lo, hi := 0.0, 1.0
	sides := [4][2]float64{{-dx, x - l}, {dx, r - x}, {-dy, y - t}, {dy, b - y}}
	for _, s := range sides {
		p, q := s[0], s[1]
		if p == 0 {
			if q < 0 {
				hi = -1.0
			}
		} else if p < 0 {
			if v := q / p; v > lo {
				lo = v
			}
		} else {
			if v := q / p; v < hi {
				hi = v
			}
		}
	}
	return lo < hi
}

func pointsEnterRect(points []float64, l, t, r, b float64) bool {
	for k := 0; k+3 < len(points); k += 2 {
		x, y, x2, y2 := points[k], points[k+1], points[k+2], points[k+3]
		if (x < l && x2 < l) || (x > r && x2 > r) || (y < t && y2 < t) || (y > b && y2 > b) {
			continue
		}
		if segClipsRect(x, y, x2-x, y2-y, l, t, r, b) {
			return true
		}
	}
	return false
}

type intFill struct {
	Bounds [4]float64
	Shape  string
}

type fillRelationKind uint8

const (
	fillOutside fillRelationKind = iota
	fillCrossesBorder
	fillInside
)

type fillRelation struct {
	Kind fillRelationKind
	Fill *intFill
}

func fillUnder(d string, tips []float64, fills []intFill, tokens []float64) fillRelation {
	if len(fills) == 0 {
		return fillRelation{Kind: fillOutside}
	}
	var pts []float64
	if tokens != nil {
		pts = sampleTokens(tokens)
	} else {
		pts = sampleTokens(tokenizePath(d))
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	update := func(arr []float64) {
		for i := 0; i+1 < len(arr); i += 2 {
			x, y := arr[i], arr[i+1]
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	update(pts)
	update(tips)

	var holder *intFill
	least := math.Inf(1)
	for i := range fills {
		fill := &fills[i]
		l, t, r, b := fill.Bounds[0], fill.Bounds[1], fill.Bounds[2], fill.Bounds[3]
		if maxX < l+0.5 || minX > r-0.5 || maxY < t+0.5 || minY > b-0.5 {
			continue
		}
		touched := pointsEnterRect(pts, l+0.5, t+0.5, r-0.5, b-0.5)
		if !touched {
			for k := 0; k+1 < len(tips); k += 2 {
				tx, ty := tips[k], tips[k+1]
				if tx > l+0.5 && tx < r-0.5 && ty > t+0.5 && ty < b-0.5 {
					touched = true
					break
				}
			}
		}
		if !touched {
			continue
		}
		if minX < l || maxX > r || minY < t || maxY > b {
			return fillRelation{Kind: fillCrossesBorder}
		}
		area := (r - l) * (b - t)
		if area < least {
			least = area
			holder = fill
		}
	}
	if holder != nil {
		return fillRelation{Kind: fillInside, Fill: holder}
	}
	return fillRelation{Kind: fillOutside}
}

type overFillKind uint8

const (
	overFillNone overFillKind = iota
	overFillCasing
	overFillInk
)

type overFill struct {
	Kind  overFillKind
	Color string
}

func overFills(d string, tips []float64, fills []intFill, line string, tokens []float64, theme *SvgTheme) overFill {
	rel := fillUnder(d, tips, fills, tokens)
	switch rel.Kind {
	case fillOutside:
		return overFill{Kind: overFillNone}
	case fillCrossesBorder:
		return overFill{Kind: overFillCasing}
	case fillInside:
		if _, ok := extractCSSProp(line, "stroke"); ok {
			return overFill{Kind: overFillCasing}
		}
		if color, ok := intInk(rel.Fill.Shape, "", theme); ok {
			return overFill{Kind: overFillInk, Color: color}
		}
		return overFill{Kind: overFillCasing}
	}
	return overFill{Kind: overFillNone}
}

func casing(d, markers, line string, thick bool) string {
	decl := func(prop string) (string, bool) {
		if strings.Contains(line, prop) {
			if v, ok := extractCSSProp(line, prop); ok {
				return strings.TrimSpace(v), true
			}
		}
		return "", false
	}
	if stroke, ok := decl("stroke"); ok && (stroke == "none" || stroke == "transparent") {
		return ""
	}
	width, hasWidth := decl("stroke-width")
	if thick {
		width = "2.5"
		hasWidth = true
	}
	attrs := ""
	var style strings.Builder
	if hasWidth {
		stripped := strings.TrimSuffix(width, "px")
		valid := stripped != ""
		for i := 0; i < len(stripped); i++ {
			if (stripped[i] < '0' || stripped[i] > '9') && stripped[i] != '.' {
				valid = false
				break
			}
		}
		if valid {
			if parsed, err := strconv.ParseFloat(stripped, 64); err == nil {
				if math.Abs(parsed-1.0) > 1e-12 {
					attrs = fmt.Sprintf(` stroke-width="%s"`, intNum(parsed+edgeCase))
				}
			} else {
				style.WriteString(fmt.Sprintf("stroke-width:calc(%s + %spx);", width, intNum(edgeCase)))
			}
		} else {
			style.WriteString(fmt.Sprintf("stroke-width:calc(%s + %spx);", width, intNum(edgeCase)))
		}
	}
	for _, prop := range []string{"opacity", "stroke-opacity"} {
		if val, ok := decl(prop); ok {
			style.WriteString(prop + ":" + val + ";")
		}
	}
	body := fmt.Sprintf(`<path d="%s"/>%s`, d, strings.ReplaceAll(markers, ` class="pele-marker"`, ""))
	if attrs != "" || style.Len() > 0 {
		st := ""
		if style.Len() > 0 {
			st = fmt.Sprintf(` style="%s"`, style.String())
		}
		return fmt.Sprintf("<g%s%s>%s</g>", attrs, st, body)
	}
	return body
}

func edgeCasing(path *edgePath, startType, endType, line string, thick bool, theme *SvgTheme) string {
	bg := theme.Bg()
	markers := marker(startType, path.SX, path.SY, path.SDX, path.SDY, bg, bg) +
		marker(endType, path.EX, path.EY, path.EDX, path.EDY, bg, bg)
	return casing(path.D, markers, line, thick)
}

func casingsSVG(casings string, theme *SvgTheme) string {
	if casings == "" {
		return ""
	}
	return fmt.Sprintf(`<g class="pele-casings" fill="none" stroke="%s" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round" pointer-events="none">%s</g>`,
		theme.Bg(), intNum(1.0+edgeCase), casings)
}

func edgeLabelSVG(id string, label *intLabel, x, y float64, attrs string, theme *SvgTheme, icons IconResolver) string {
	w := label.Width + 8.0
	h := label.Height
	return fmt.Sprintf(`<g class="pele-edge-label" data-id="%s"><rect %s rx="3" fill="%s"/>%s</g>`,
		escText(id), rectBox(x-w/2.0, y-h/2.0, w, h), theme.Bg(), labelSVG(label, x, y, attrs, theme, icons))
}

func appendEdgeLayers(content *strings.Builder, casings, edges, struckTitles, labels string, edgeSize *float64, theme *SvgTheme) {
	content.WriteString(casingsSVG(casings, theme))
	if edges != "" {
		content.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke="%s" stroke-linecap="round">%s</g>`, theme.Line(), edges))
	}
	if struckTitles != "" {
		content.WriteString(fmt.Sprintf(`<g class="pele-cluster-titles">%s</g>`, struckTitles))
	}
	if labels != "" {
		if edgeSize != nil {
			content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels" font-size="%s">%s</g>`, intNum(*edgeSize), labels))
		} else {
			content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels">%s</g>`, labels))
		}
	}
}

func resolveEdgePaint(path *edgePath, endpoints []float64, fills []intFill, lineStyle, strokeOpt, startType, endType string, thick bool, theme *SvgTheme, casings *strings.Builder) (string, string) {
	over := overFills(path.D, endpoints, fills, lineStyle, path.Tokens, theme)
	defaultStroke := theme.Line()
	if strokeOpt != "" {
		defaultStroke = intEsc(strokeOpt)
	}
	switch over.Kind {
	case overFillInk:
		return over.Color, fmt.Sprintf(` stroke="%s"`, over.Color)
	case overFillCasing:
		casings.WriteString(edgeCasing(path, startType, endType, lineStyle, thick, theme))
		return defaultStroke, ""
	default:
		return defaultStroke, ""
	}
}

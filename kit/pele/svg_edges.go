package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/kit/pele/layout"
)

const (
	EdgeArrow  = 8.0
	edgeCorner = 12.0
	edgeHandle = 0.62
	EdgeLead   = 6.0
	edgeCase   = 4.0
)

type EdgePath struct {
	D      string
	Tokens []float64
	SX, SY float64
	SDX    float64
	SDY    float64
	EX, EY float64
	EDX    float64
	EDY    float64
}

type SideReach struct {
	reach map[int]float64
}

func (s *SideReach) Add(node int, side int32, markerType string) {
	if side < 0 {
		return
	}
	trim := MarkerTrim(markerType)
	if trim > 0 {
		if s.reach == nil {
			s.reach = make(map[int]float64)
		}
		key := node*4 + int(side)
		wanted := trim + EdgeLead
		if wanted > s.reach[key] {
			s.reach[key] = wanted
		}
	}
}

func (s *SideReach) Of(node int, side int32) float64 {
	if side < 0 || s.reach == nil {
		return 0
	}
	return s.reach[node*4+int(side)]
}

func MarkerTrim(markerType string) float64 {
	switch markerType {
	case "arrow_point":
		return EdgeArrow - 1.0
	case "arrow_circle":
		return EdgeArrow
	case "arrow_cross":
		return 4.0
	default:
		return 0.0
	}
}

func writtenVal(v float64) float64 {
	n := math.Round(v * 100.0)
	if n == 0 {
		return 0
	}
	return n / 100.0
}

func signOrOne(v float64) float64 {
	if v < 0 {
		return -1.0
	}
	return 1.0
}

func RoutePath(route []float64, curve string, startTrim, endTrim float64, startReachOpt, endReachOpt *float64) EdgePath {
	if len(route) < 6 {
		return EdgePath{}
	}
	startReach := 0.0
	if startReachOpt != nil {
		startReach = *startReachOpt
	} else if startTrim > 0 {
		startReach = startTrim + EdgeLead
	}
	endReach := 0.0
	if endReachOpt != nil {
		endReach = *endReachOpt
	} else if endTrim > 0 {
		endReach = endTrim + EdgeLead
	}
	linear := curve == "linear"
	stepped := curve == "step" || curve == "stepBefore" || curve == "stepAfter"
	var xs, ys, axes []float64
	near := func(ax, ay, bx, by float64) bool {
		return math.Abs(ax-bx) < 0.01 && math.Abs(ay-by) < 0.01
	}

	for idx := 0; idx+2 < len(route); idx += 3 {
		x, y, axis := route[idx], route[idx+1], route[idx+2]
		if stepped && len(xs) > 0 {
			last := len(xs) - 1
			if math.Abs(x-xs[last]) >= 0.01 && math.Abs(y-ys[last]) >= 0.01 {
				px, py := xs[last], ys[last]
				my := (py + y) / 2.0
				mx := (px + x) / 2.0
				if curve == "stepBefore" {
					my = py
					mx = px
				} else if curve == "stepAfter" {
					my = y
					mx = x
				}
				var turns [4]float64
				if axis == 0 {
					turns = [4]float64{px, my, x, my}
				} else {
					turns = [4]float64{mx, py, mx, y}
				}
				for k := 0; k < 4; k += 2 {
					if near(turns[k], turns[k+1], px, py) || near(turns[k], turns[k+1], x, y) {
						continue
					}
					xs = append(xs, turns[k])
					ys = append(ys, turns[k+1])
					axes = append(axes, axis)
				}
			}
		}
		xs = append(xs, x)
		ys = append(ys, y)
		axes = append(axes, axis)
	}

	last := len(xs) - 1
	aligned := func(i int) bool {
		return math.Abs(xs[i]-xs[i-1]) < 0.01 || math.Abs(ys[i]-ys[i-1]) < 0.01
	}
	straight := func(i int) bool {
		return linear || aligned(i)
	}
	unit := func(i, j int, axis float64) (float64, float64) {
		m := i
		if j > m {
			m = j
		}
		if !straight(m) {
			if axis == 0 {
				return 0, signOrOne(ys[j] - ys[i])
			}
			return signOrOne(xs[j] - xs[i]), 0
		}
		dx := xs[j] - xs[i]
		dy := ys[j] - ys[i]
		l := math.Hypot(dx, dy)
		if l == 0 {
			l = 1.0
		}
		return dx / l, dy / l
	}

	sdx, sdy := unit(0, 1, axes[1])
	edx, edy := unit(last-1, last, axes[last])
	sx, sy := xs[0], ys[0]
	ex, ey := xs[last], ys[last]
	xs[0] += sdx * startTrim
	ys[0] += sdy * startTrim
	xs[last] -= edx * endTrim
	ys[last] -= edy * endTrim

	segLen := func(i int) float64 {
		return math.Abs(xs[i]-xs[i-1]) + math.Abs(ys[i]-ys[i-1])
	}
	turns := func(i int) bool {
		return !linear && i > 0 && i < last && aligned(i) && aligned(i+1) &&
			segLen(i) >= 0.01 && segLen(i+1) >= 0.01 &&
			(math.Abs(xs[i]-xs[i-1]) < 0.01) != (math.Abs(xs[i+1]-xs[i]) < 0.01)
	}
	along := func(i int, ux, uy float64) float64 {
		return math.Abs(xs[i]-xs[i-1])*math.Abs(ux) + math.Abs(ys[i]-ys[i-1])*math.Abs(uy)
	}
	lead := func(reach, trim, run float64) float64 {
		room := math.Min(math.Max(reach-EdgeLead-trim, 0), run/4.0)
		return room + math.Min(reach-trim-room, (run-room)/4.0)
	}

	arrives := 0.0
	if endReach > endTrim && (!straight(last) || turns(last-1)) {
		arrives = lead(endReach, endTrim, along(last, edx, edy))
	}
	leaves := 0.0
	if startReach > startTrim && (!straight(1) || turns(1)) {
		leaves = lead(startReach, startTrim, along(1, sdx, sdy))
	}
	if arrives >= 1.0 {
		nx := xs[last] - edx*arrives
		ny := ys[last] - edy*arrives
		ax := axes[last]
		xs = append(xs[:last], append([]float64{nx}, xs[last:]...)...)
		ys = append(ys[:last], append([]float64{ny}, ys[last:]...)...)
		axes = append(axes[:last], append([]float64{ax}, axes[last:]...)...)
		last++
	}
	if leaves >= 1.0 {
		nx := xs[0] + sdx*leaves
		ny := ys[0] + sdy*leaves
		ax := axes[1]
		xs = append(xs[:1], append([]float64{nx}, xs[1:]...)...)
		ys = append(ys[:1], append([]float64{ny}, ys[1:]...)...)
		axes = append(axes[:1], append([]float64{ax}, axes[1:]...)...)
		last++
	}

	var tokens []float64
	tok := func(v float64) string {
		tokens = append(tokens, writtenVal(v))
		return Num(v)
	}
	tokens = append(tokens, 77.0, 2.0)
	var d strings.Builder
	d.WriteString("M")
	d.WriteString(tok(xs[0]))
	d.WriteByte(',')
	d.WriteString(tok(ys[0]))
	atX, atY := xs[0], ys[0]

	lineTo := func(x, y float64) {
		if near(x, y, atX, atY) {
			return
		}
		tokens = append(tokens, 76.0, 2.0)
		d.WriteByte('L')
		d.WriteString(tok(x))
		d.WriteByte(',')
		d.WriteString(tok(y))
		atX, atY = x, y
	}

	for i := 1; i <= last; i++ {
		x, y := xs[i], ys[i]
		if !straight(i) {
			down := axes[i] == 0
			var alongD, crossD float64
			if down {
				alongD = y - atY
				crossD = x - atX
			} else {
				alongD = x - atX
				crossD = y - atY
			}
			k := math.Abs(alongD) * layout.Ease(crossD, alongD)
			ux, uy := 0.0, 0.0
			if down {
				uy = SignZero(alongD) * k
			} else {
				ux = SignZero(alongD) * k
			}
			tokens = append(tokens, 67.0, 6.0)
			d.WriteString(fmt.Sprintf("C%s,%s %s,%s %s,%s",
				tok(atX+ux), tok(atY+uy), tok(x-ux), tok(y-uy), tok(x), tok(y)))
			atX, atY = x, y
			continue
		}
		if !turns(i) {
			if i < last && aligned(i) && aligned(i+1) && (x-xs[i-1])*(xs[i+1]-x)+(y-ys[i-1])*(ys[i+1]-y) > 0 {
				continue
			}
			lineTo(x, y)
			continue
		}
		before := segLen(i)
		if turns(i - 1) {
			before /= 2.0
		}
		after := segLen(i + 1)
		if turns(i + 1) {
			after /= 2.0
		}
		if stepped {
			c := math.Min(edgeCorner, math.Min(before, after))
			before = c
			after = c
		}
		ux, uy := unit(i-1, i, axes[i])
		vx, vy := unit(i, i+1, axes[i+1])
		lineTo(x-ux*before, y-uy*before)
		atX = x + vx*after
		atY = y + vy*after
		if stepped {
			tokens = append(tokens, 81.0, 4.0)
			d.WriteString(fmt.Sprintf("Q%s,%s %s,%s", tok(x), tok(y), tok(atX), tok(atY)))
		} else {
			tokens = append(tokens, 67.0, 6.0)
			d.WriteString(fmt.Sprintf("C%s,%s %s,%s %s,%s",
				tok(x-ux*before*(1.0-edgeHandle)),
				tok(y-uy*before*(1.0-edgeHandle)),
				tok(x+vx*after*(1.0-edgeHandle)),
				tok(y+vy*after*(1.0-edgeHandle)),
				tok(atX), tok(atY)))
		}
	}

	return EdgePath{
		D:      d.String(),
		Tokens: tokens,
		SX:     sx, SY: sy,
		SDX: -sdx, SDY: -sdy,
		EX: ex, EY: ey,
		EDX: edx, EDY: edy,
	}
}

func Marker(markerType string, x, y, dx, dy float64, color, stroke string) string {
	nx := -dy
	ny := dx
	switch markerType {
	case "arrow_point":
		bx := x - dx*EdgeArrow
		by := y - dy*EdgeArrow
		half := EdgeArrow * 0.42
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`,
			Num(x), Num(y), Num(bx+nx*half), Num(by+ny*half), Num(bx-nx*half), Num(by-ny*half), color, stroke)
	case "arrow_circle":
		return fmt.Sprintf(`<circle class="pele-marker" cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s"/>`,
			Num(x-dx*4.0), Num(y-dy*4.0), color, stroke)
	case "arrow_cross":
		cx := x - dx*4.0
		cy := y - dy*4.0
		a := 3.5
		ux := (dx + nx) * a
		uy := (dy + ny) * a
		vx := (dx - nx) * a
		vy := (dy - ny) * a
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sM%s,%sL%s,%s"/>`,
			Num(cx-ux), Num(cy-uy), Num(cx+ux), Num(cy+uy),
			Num(cx-vx), Num(cy-vy), Num(cx+vx), Num(cy+vy))
	default:
		return ""
	}
}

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
		e := s + count
		if e > len(tokens) {
			e = len(tokens)
		}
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

type Fill struct {
	Bounds [4]float64
	Shape  string
}

type FillRelationKind uint8

const (
	FillOutside FillRelationKind = iota
	FillCrossesBorder
	FillInside
)

type FillRelation struct {
	Kind FillRelationKind
	Fill *Fill
}

func FillUnder(d string, tips []float64, fills []Fill, tokens []float64) FillRelation {
	if len(fills) == 0 {
		return FillRelation{Kind: FillOutside}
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

	var holder *Fill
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
			return FillRelation{Kind: FillCrossesBorder}
		}
		area := (r - l) * (b - t)
		if area < least {
			least = area
			holder = fill
		}
	}
	if holder != nil {
		return FillRelation{Kind: FillInside, Fill: holder}
	}
	return FillRelation{Kind: FillOutside}
}

type OverFillKind uint8

const (
	OverFillNone OverFillKind = iota
	OverFillCasing
	OverFillInk
)

type OverFill struct {
	Kind  OverFillKind
	Color string
}

func OverFills(d string, tips []float64, fills []Fill, line string, tokens []float64, theme *SvgTheme) OverFill {
	rel := FillUnder(d, tips, fills, tokens)
	switch rel.Kind {
	case FillOutside:
		return OverFill{Kind: OverFillNone}
	case FillCrossesBorder:
		return OverFill{Kind: OverFillCasing}
	case FillInside:
		if _, ok := ExtractCSSProp(line, "stroke"); ok {
			return OverFill{Kind: OverFillCasing}
		}
		if color, ok := Ink(rel.Fill.Shape, "", theme); ok {
			return OverFill{Kind: OverFillInk, Color: color}
		}
		return OverFill{Kind: OverFillCasing}
	}
	return OverFill{Kind: OverFillNone}
}

func Casing(d, markers, line string, thick bool) string {
	decl := func(prop string) (string, bool) {
		if strings.Contains(line, prop) {
			if v, ok := ExtractCSSProp(line, prop); ok {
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
					attrs = fmt.Sprintf(` stroke-width="%s"`, Num(parsed+edgeCase))
				}
			} else {
				style.WriteString(fmt.Sprintf("stroke-width:calc(%s + %spx);", width, Num(edgeCase)))
			}
		} else {
			style.WriteString(fmt.Sprintf("stroke-width:calc(%s + %spx);", width, Num(edgeCase)))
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

func EdgeCasing(path *EdgePath, startType, endType, line string, thick bool, theme *SvgTheme) string {
	bg := theme.Bg()
	markers := Marker(startType, path.SX, path.SY, path.SDX, path.SDY, bg, bg) +
		Marker(endType, path.EX, path.EY, path.EDX, path.EDY, bg, bg)
	return Casing(path.D, markers, line, thick)
}

func CasingsSVG(casings string, theme *SvgTheme) string {
	if casings == "" {
		return ""
	}
	return fmt.Sprintf(`<g class="pele-casings" fill="none" stroke="%s" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round" pointer-events="none">%s</g>`,
		theme.Bg(), Num(1.0+edgeCase), casings)
}

func EdgeLabelSVG(id string, label *Label, x, y float64, attrs string, theme *SvgTheme, icons IconResolver) string {
	w := label.Width + 8.0
	h := label.Height
	return fmt.Sprintf(`<g class="pele-edge-label" data-id="%s"><rect %s rx="3" fill="%s"/>%s</g>`,
		EscText(id), RectBox(x-w/2.0, y-h/2.0, w, h), theme.Bg(), LabelSVG(label, x, y, attrs, theme, icons))
}

func LoopPath(cx, cy, w, h float64, k int, sideways bool, base, trim, labelW, labelH float64, labelX, labelY *float64) EdgePath {
	half := h / 2.0
	if sideways {
		half = w / 2.0
	}
	spread := math.Min(half-4.0, 8.0+float64(k)*6.0)
	reach := base + float64(k)*8.0
	l := math.Hypot(reach, spread)
	if l == 0 {
		l = 1.0
	}
	at := func(out, along float64) string {
		if sideways {
			return fmt.Sprintf("%s,%s", Num(cx+along), Num(cy+h/2.0+out))
		}
		return fmt.Sprintf("%s,%s", Num(cx+w/2.0+out), Num(cy+along))
	}
	tx := (reach / l) * trim
	ty := (spread / l) * trim
	if sideways {
		*labelX = cx
		*labelY = cy + h/2.0 + reach + 4.0 + labelH/2.0
	} else {
		*labelX = cx + w/2.0 + reach + 4.0 + labelW/2.0
		*labelY = cy
	}
	ep := EdgePath{
		D: fmt.Sprintf("M%sC%s %s %s", at(0, -spread), at(reach, -spread*2.0), at(reach, spread*2.0), at(tx, spread+ty)),
	}
	if sideways {
		ep.SX, ep.SY = cx-spread, cy+h/2.0
		ep.SDX, ep.SDY = 0, -1
		ep.EX, ep.EY = cx+spread, cy+h/2.0
		ep.EDX, ep.EDY = -spread/l, -reach/l
	} else {
		ep.SX, ep.SY = cx+w/2.0, cy-spread
		ep.SDX, ep.SDY = -1, 0
		ep.EX, ep.EY = cx+w/2.0, cy+spread
		ep.EDX, ep.EDY = -reach/l, -spread/l
	}
	return ep
}

func AppendEdgeLayers(content *strings.Builder, casings, edges, struckTitles, labels string, edgeSize *float64, theme *SvgTheme) {
	content.WriteString(CasingsSVG(casings, theme))
	if edges != "" {
		content.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke="%s" stroke-linecap="round">%s</g>`, theme.Line(), edges))
	}
	if struckTitles != "" {
		content.WriteString(fmt.Sprintf(`<g class="pele-cluster-titles">%s</g>`, struckTitles))
	}
	if labels != "" {
		if edgeSize != nil {
			content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels" font-size="%s">%s</g>`, Num(*edgeSize), labels))
		} else {
			content.WriteString(fmt.Sprintf(`<g class="pele-edge-labels">%s</g>`, labels))
		}
	}
}

func ResolveEdgePaint(path *EdgePath, endpoints []float64, fills []Fill, lineStyle, strokeOpt, startType, endType string, thick bool, theme *SvgTheme, casings *strings.Builder) (string, string) {
	over := OverFills(path.D, endpoints, fills, lineStyle, path.Tokens, theme)
	defaultStroke := theme.Line()
	if strokeOpt != "" {
		defaultStroke = Esc(strokeOpt)
	}
	switch over.Kind {
	case OverFillInk:
		return over.Color, fmt.Sprintf(` stroke="%s"`, over.Color)
	case OverFillCasing:
		casings.WriteString(EdgeCasing(path, startType, endType, lineStyle, thick, theme))
		return defaultStroke, ""
	default:
		return defaultStroke, ""
	}
}

type routeEndEntry struct {
	ei     int
	at     int
	toward float64
}

func SpreadRouteEnds(cnodes []layout.CNode, cedges []layout.CEdge, nodeSize func(int) (float64, float64), endMargin, endStep float64) {
	sides := make(map[int][]routeEndEntry)
	for ei := range cedges {
		edge := &cedges[ei]
		route := edge.Route
		if edge.Src == edge.Dst || len(route) < 6 {
			continue
		}
		for _, at := range [2]int{0, len(route) - 3} {
			node := edge.Dst
			if at == 0 {
				node = edge.Src
			}
			c := &cnodes[node]
			dx := route[at] - c.X
			dy := route[at+1] - c.Y
			next := at - 3
			if at == 0 {
				next = 3
			}
			side := -1
			if math.Abs(math.Abs(dy)-c.H/2.0) < 0.5 {
				if dy < 0 {
					side = 0
				} else {
					side = 2
				}
			} else if math.Abs(math.Abs(dx)-c.W/2.0) < 0.5 {
				if dx < 0 {
					side = 3
				} else {
					side = 1
				}
			} else {
				continue
			}
			toward := route[next+1]
			if side%2 == 0 {
				toward = route[next]
			}
			key := node*4 + side
			sides[key] = append(sides[key], routeEndEntry{ei, at, toward})
		}
	}
	keys := make([]int, 0, len(sides))
	for k := range sides {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, key := range keys {
		list := sides[key]
		if len(list) < 2 {
			continue
		}
		node := key >> 2
		vertical := key%2 == 1
		w, h := nodeSize(node)
		dim := w
		if vertical {
			dim = h
		}
		span := dim - 2.0*endMargin
		step := math.Max(0, math.Min(endStep, span/float64(len(list)-1)))
		sort.Slice(list, func(i, j int) bool {
			return list[i].toward < list[j].toward
		})
		for j, entry := range list {
			offset := (float64(j) - float64(len(list)-1)/2.0) * step
			if vertical {
				cedges[entry.ei].Route[entry.at+1] = cnodes[node].Y + offset
			} else {
				cedges[entry.ei].Route[entry.at] = cnodes[node].X + offset
			}
		}
	}
}

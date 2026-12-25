package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

const (
	edgeArrow  = 8.0
	edgeCorner = 12.0
	edgeHandle = 0.62
	edgeLead   = 6.0
	edgeCase   = 4.0
)

type edgePath struct {
	D      string
	Tokens []float64
	SX, SY float64
	SDX    float64
	SDY    float64
	EX, EY float64
	EDX    float64
	EDY    float64
}

type sideReach struct {
	reach map[int]float64
}

func (s *sideReach) Add(node int, side int32, markerType string) {
	if side < 0 {
		return
	}
	trim := markerTrim(markerType)
	if trim > 0 {
		if s.reach == nil {
			s.reach = make(map[int]float64)
		}
		key := node*4 + int(side)
		wanted := trim + edgeLead
		if wanted > s.reach[key] {
			s.reach[key] = wanted
		}
	}
}

func (s *sideReach) Of(node int, side int32) float64 {
	if side < 0 || s.reach == nil {
		return 0
	}
	return s.reach[node*4+int(side)]
}

func markerTrim(markerType string) float64 {
	switch markerType {
	case "arrow_point":
		return edgeArrow - 1.0
	case "arrow_circle":
		return edgeArrow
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

func routePath(route []float64, curve string, startTrim, endTrim float64, startReachOpt, endReachOpt *float64) edgePath {
	if len(route) < 6 {
		return edgePath{}
	}
	startReach := 0.0
	if startReachOpt != nil {
		startReach = *startReachOpt
	} else if startTrim > 0 {
		startReach = startTrim + edgeLead
	}
	endReach := 0.0
	if endReachOpt != nil {
		endReach = *endReachOpt
	} else if endTrim > 0 {
		endReach = endTrim + edgeLead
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
		m := max(j, i)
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
		room := math.Min(math.Max(reach-edgeLead-trim, 0), run/4.0)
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
		return intNum(v)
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
				uy = signZero(alongD) * k
			} else {
				ux = signZero(alongD) * k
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

	return edgePath{
		D:      d.String(),
		Tokens: tokens,
		SX:     sx, SY: sy,
		SDX: -sdx, SDY: -sdy,
		EX: ex, EY: ey,
		EDX: edx, EDY: edy,
	}
}

func marker(markerType string, x, y, dx, dy float64, color, stroke string) string {
	nx := -dy
	ny := dx
	switch markerType {
	case "arrow_point":
		bx := x - dx*edgeArrow
		by := y - dy*edgeArrow
		half := edgeArrow * 0.42
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`,
			intNum(x), intNum(y), intNum(bx+nx*half), intNum(by+ny*half), intNum(bx-nx*half), intNum(by-ny*half), color, stroke)
	case "arrow_circle":
		return fmt.Sprintf(`<circle class="pele-marker" cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s"/>`,
			intNum(x-dx*4.0), intNum(y-dy*4.0), color, stroke)
	case "arrow_cross":
		cx := x - dx*4.0
		cy := y - dy*4.0
		a := 3.5
		ux := (dx + nx) * a
		uy := (dy + ny) * a
		vx := (dx - nx) * a
		vy := (dy - ny) * a
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sM%s,%sL%s,%s"/>`,
			intNum(cx-ux), intNum(cy-uy), intNum(cx+ux), intNum(cy+uy),
			intNum(cx-vx), intNum(cy-vy), intNum(cx+vx), intNum(cy+vy))
	default:
		return ""
	}
}

func loopPath(cx, cy, w, h float64, k int, sideways bool, base, trim, labelW, labelH float64, labelX, labelY *float64) edgePath {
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
			return fmt.Sprintf("%s,%s", intNum(cx+along), intNum(cy+h/2.0+out))
		}
		return fmt.Sprintf("%s,%s", intNum(cx+w/2.0+out), intNum(cy+along))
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
	ep := edgePath{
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

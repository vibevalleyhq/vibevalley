// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
package kubai

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A cut is one shape of a mask, for toolkits that draw clip paths but not
// masks (NSGo). The library's masks are a white cover with black shapes cut
// out of it and, at times, white shapes drawn back in after them. The masked
// content is drawn first inside one clip path for each piece of each black
// shape: the piece in a cover far larger than the icon, under the even-odd
// rule, so the content shows everywhere but the piece; nested clips
// intersect, which leaves out the union of the pieces. Then inside one clip
// path of every white shape, which shows the content only there. A cut that
// fades is a mask's grey: faint copies show through it.
type cut struct {
	// C is the chain of groups the shape sits in, outermost first: "k:" a
	// moving layer, "t:" a fixed transform, "a:" a fixed opacity.
	C []string `json:"c"`
	// W marks a shape drawn back in.
	W bool `json:"w"`
	// F holds filled shapes, each cut on its own.
	F []string `json:"f"`
	// S holds a stroke's subpaths as flattened points (x0, y0, x1, y1, ...),
	// Z whether each is closed, H half the stroke width and R round caps.
	S [][]float64 `json:"s"`
	Z []bool      `json:"z"`
	H float64     `json:"h"`
	R bool        `json:"r"`
	// HW is, for a stroke whose width follows the icon's stroke width s, a and b of its half width a·s + b, in place of H.
	HW [2]float64 `json:"hw"`
	// L is the stroke's whole length when it is drawn on: each subpath shows
	// its first w·L, as the web's dashes do.
	L float64 `json:"l"`
	// B is the layer that bends the stroke's points.
	B string `json:"b"`
}

var cutSlot = regexp.MustCompile(`@([MWPE])\{(\d+)\}`)
var dashSlot = regexp.MustCompile(`@d\{([^;}]*);([^}]*)\}`)

// dashes gives each drawn path its dashes in its own length.
func dashes(svg string, l layers) string {
	return dashSlot.ReplaceAllStringFunc(svg, func(slot string) string {
		m := dashSlot.FindStringSubmatch(slot)
		total, _ := strconv.ParseFloat(m[2], 64)
		for k := range strings.SplitSeq(m[1], "|") {
			w, ok := l[k]["w"]
			if !ok {
				continue
			}
			on := total + 1
			if w < 1 {
				on = clamp(w) * total
			}
			return fmt.Sprintf(` stroke-dasharray="%s %s"`, num(on), num(total+1))
		}
		return ""
	})
}

// clips replaces the slots around masked content with clipped groups and
// returns the clip paths they use.
func (s *scene) clips(svg string, l layers, origin, width float64) (string, string) {
	var defs strings.Builder
	open := map[string][]int{}
	faint := map[string][]fade{}
	id := 0
	clip := func(paths []string) int {
		fmt.Fprintf(&defs, `<clipPath id="kc%d">%s</clipPath>`, id, strings.Join(paths, ""))
		id++
		return id - 1
	}
	out := cutSlot.ReplaceAllStringFunc(svg, func(slot string) string {
		m := cutSlot.FindStringSubmatch(slot)
		if m[1] == "E" {
			q := open[m[2]]
			open[m[2]] = q[1:]
			return strings.Repeat("</g>", q[0])
		}
		n, _ := strconv.Atoi(m[2])
		if m[1] == "W" {
			var paths []string
			for _, c := range s.Cuts[n] {
				if !c.W {
					continue
				}
				if t, w, box, alpha := c.pose(l, origin); alpha >= .5 {
					for _, d := range c.pieces(l, w, box, width) {
						paths = append(paths, fmt.Sprintf(`<path d="%s" transform="%s"/>`, d, t))
					}
				}
			}
			open[m[2]] = append(open[m[2]], 1)
			if len(paths) == 0 {
				return `<g display="none">`
			}
			return fmt.Sprintf(`<g clip-path="url(#kc%d)">`, clip(paths))
		}
		if m[1] == "P" {
			open[m[2]] = append(open[m[2]], 1)
			if len(faint[m[2]]) == 0 {
				return `<g display="none">`
			}
			q := faint[m[2]][0]
			faint[m[2]] = faint[m[2]][1:]
			return fmt.Sprintf(`<g clip-path="url(#kc%d)" opacity="%s">`, clip(q.paths), num(1-q.alpha))
		}
		var b strings.Builder
		var fading []fade
		count := 0
		for _, c := range s.Cuts[n] {
			if c.W {
				continue
			}
			t, w, box, alpha := c.pose(l, origin)
			if alpha < .01 {
				continue
			}
			inv, ok := t.invert()
			if !ok {
				continue // a cut squeezed flat cuts nothing
			}
			pieces := c.pieces(l, w, box, width)
			if alpha < .99 {
				// A fading cut: a copy drawn after shows the content
				// through it, as faint as the cut is strong.
				f := fade{alpha: alpha}
				for _, d := range pieces {
					f.paths = append(f.paths, fmt.Sprintf(`<path d="%s" transform="%s"/>`, d, t))
				}
				fading = append(fading, f)
			}
			// The cover is drawn under the cut's own transform: undo it, so
			// the cover stays far larger than the icon however the cut moves.
			var cover strings.Builder
			for i, p := range []pt{{-99, -99}, {123, -99}, {123, 123}, {-99, 123}} {
				cover.WriteString("ML"[min(i, 1):min(i, 1)+1] + inv.apply(p).str())
			}
			for _, d := range pieces {
				fmt.Fprintf(&b, `<g clip-path="url(#kc%d)">`, clip([]string{fmt.Sprintf(`<path d="%sZ %s" clip-rule="evenodd" transform="%s"/>`, cover.String(), d, t)}))
				count++
			}
		}
		open[m[2]] = append(open[m[2]], count)
		faint[m[2]] = groupFades(fading)
		return b.String()
	})
	return out, defs.String()
}

type fade struct {
	paths []string
	alpha float64
}

// fadeCopies is how many faint copies the generator makes of content under
// cuts that fade.
const fadeCopies = 3

// groupFades puts fading cuts in at most fadeCopies groups of like opacity,
// split where their opacities lie furthest apart.
func groupFades(fs []fade) []fade {
	slices.SortFunc(fs, func(a, b fade) int { return cmp.Compare(a.alpha, b.alpha) })
	var cuts []int
	for i := 1; i < len(fs); i++ {
		cuts = append(cuts, i)
	}
	slices.SortFunc(cuts, func(a, b int) int {
		return cmp.Compare(fs[b].alpha-fs[b-1].alpha, fs[a].alpha-fs[a-1].alpha)
	})
	cuts = cuts[:min(len(cuts), fadeCopies-1)]
	slices.Sort(cuts)
	var out []fade
	start := 0
	for _, end := range append(cuts, len(fs)) {
		if end == start {
			continue
		}
		g := fade{}
		for _, f := range fs[start:end] {
			g.paths = append(g.paths, f.paths...)
			g.alpha += f.alpha / float64(end-start)
		}
		out = append(out, g)
		start = end
	}
	return out
}

// pose reads the cut's groups: the transform they make, how much of a drawn
// stroke shows (-1: all of it), the scan box that clips it, if any, and its
// opacity.
func (c *cut) pose(l layers, origin float64) (affine, float64, *[2]float64, float64) {
	t := identity
	w, alpha := -1., 1.
	var box *[2]float64
	for _, item := range c.C {
		kind, value := item[:2], item[2:]
		switch kind {
		case "t:":
			t = t.mul(parseTransform(value))
		case "a:":
			a, _ := strconv.ParseFloat(value, 64)
			alpha *= clamp(a)
		case "k:":
			v := l[value]
			if v == nil {
				continue
			}
			if a, ok := v["a"]; ok {
				alpha *= clamp(a)
			}
			if x, ok := v["w"]; ok {
				w = x
			}
			_, cx := v["clip"]
			_, cy := v["clipY"]
			if cx || cy {
				box = &[2]float64{v.g("clip", 30), v.g("clipY", 30)}
			}
			x, y := v.g("ox", origin), v.g("oy", origin)
			scale := v.g("s", 1)
			t = t.mul(translate(x+v["x"], y+v["y"])).mul(rotate(v["r"])).mul(affine{scale * v.g("sx", 1), 0, 0, scale * v.g("sy", 1), 0, 0}).mul(translate(-x, -y))
		}
	}
	if c.L > 0 && w >= 0 && w < .01 && c.F == nil {
		alpha = 0
	}
	return t, w, box, alpha
}

// pieces outlines the cut's shapes, after bending, drawing and scanning.
func (c *cut) pieces(l layers, w float64, box *[2]float64, width float64) []string {
	if len(c.S) == 0 {
		return c.F
	}
	h := c.H
	if c.HW != [2]float64{} {
		h = c.HW[0]*width + c.HW[1]
	}
	var out []string
	filled := false
	var bx, by, ox, oy float64 = 1, 1, 12, 12
	if v := l[c.B]; c.B != "" && v != nil {
		bx, by, ox, oy = v.g("gx", 1), v.g("gy", 1), v.g("ox", 12), v.g("oy", 12)
	}
	for i, flat := range c.S {
		pts := make([]pt, 0, len(flat)/2)
		for j := 0; j+1 < len(flat); j += 2 {
			p := pt{ox + (flat[j]-ox)*bx, oy + (flat[j+1]-oy)*by}
			if len(pts) == 0 || !pts[len(pts)-1].eq(p) {
				pts = append(pts, p)
			}
		}
		closed := c.Z[i]
		if c.L > 0 && w >= 0 && w < 1 {
			pts = head(pts, w*c.L)
			closed = false
		}
		polys := outline(pts, closed, h, c.R)
		if closed && c.F != nil && len(c.S) == 1 {
			// A filled and stroked convex shape of one outline is the shape
			// grown by h all round: one simple polygon, however tightly it
			// bends. (Of several outlines, one may be a hole in another.)
			if grown := grow(pts, h); grown != nil {
				polys = [][][]pt{{grown}}
				filled = true
			}
		}
		for _, poly := range polys {
			var b strings.Builder
			for _, loop := range poly {
				if box != nil {
					loop = clipBox(loop, box[0], box[1])
				}
				if len(loop) < 3 {
					continue
				}
				for k, p := range loop {
					b.WriteString("ML"[min(k, 1):min(k, 1)+1] + p.str())
				}
				b.WriteString("Z")
			}
			if b.Len() > 0 {
				out = append(out, b.String())
			}
		}
	}
	if !filled {
		out = append(out, c.F...)
	}
	return out
}

// grow is a convex closed polyline grown by h, its corners round, or nil if
// the polyline is not convex.
func grow(pts []pt, h float64) []pt {
	if len(pts) > 2 && pts[0].eq(pts[len(pts)-1]) {
		pts = pts[:len(pts)-1]
	}
	n := len(pts)
	if n < 3 {
		return nil
	}
	sign := 0.
	for i := range n {
		c := pts[(i+1)%n].sub(pts[i]).cross(pts[(i+2)%n].sub(pts[(i+1)%n]))
		if math.Abs(c) < 1e-9 {
			continue
		}
		if sign == 0 {
			sign = math.Copysign(1, c)
		} else if sign*c < 0 {
			return nil
		}
	}
	if sign == 0 {
		return nil
	}
	// left() points out of a shape whose turns are positive (clockwise on
	// screen, where y grows down).
	out := func(d pt) pt { return d.unit().left().mul(sign * h) }
	var poly []pt
	for i := range n {
		a, b := pts[i].sub(pts[(i-1+n)%n]), pts[(i+1)%n].sub(pts[i])
		na, nb := out(a), out(b)
		th := math.Abs(turn(a, b))
		steps := int(math.Ceil(th / (math.Pi / 12)))
		for k := 0; k <= steps; k++ {
			f := float64(k) / float64(max(steps, 1))
			q := na.mul(1 - f).add(nb.mul(f))
			poly = append(poly, pts[i].add(q.mul(h/q.len())))
		}
	}
	return poly
}

// clipBox keeps the part of a polygon in the scan box, from (-6, -6) to
// (x, y), as the web's scan clip path does (Sutherland–Hodgman).
func clipBox(poly []pt, x, y float64) []pt {
	edges := []func(p pt) float64{
		func(p pt) float64 { return p.x + 6 },
		func(p pt) float64 { return p.y + 6 },
		func(p pt) float64 { return x - p.x },
		func(p pt) float64 { return y - p.y },
	}
	for _, inside := range edges {
		var next []pt
		for i := range poly {
			a, b := poly[(i+len(poly)-1)%len(poly)], poly[i]
			da, db := inside(a), inside(b)
			if (da >= 0) != (db >= 0) {
				next = append(next, a.add(b.sub(a).mul(da/(da-db))))
			}
			if db >= 0 {
				next = append(next, b)
			}
		}
		poly = next
		if len(poly) == 0 {
			break
		}
	}
	return poly
}

// head is the first n units of a polyline.
func head(pts []pt, n float64) []pt {
	out := []pt{pts[0]}
	for i := 1; i < len(pts); i++ {
		seg := pts[i].sub(pts[i-1]).len()
		if seg >= n {
			if n > 1e-9 {
				out = append(out, pts[i-1].add(pts[i].sub(pts[i-1]).mul(n/seg)))
			}
			return out
		}
		n -= seg
		out = append(out, pts[i])
	}
	return out
}

// outline is a stroke of half width h along a polyline with round joins, as
// polygons whose union is the stroke, each one or two loops: a closed smooth
// stroke is a ring, its inner loop running the other way round; otherwise
// the polyline is split where it turns sharply or bends tighter than h, and
// each run between is a band with ends round at the joins and as the caps
// say at the ends. Each polygon is simple, so that the even-odd rule cuts
// all of it.
func outline(pts []pt, closed bool, h float64, round bool) [][][]pt {
	if closed && len(pts) > 2 && pts[0].eq(pts[len(pts)-1]) {
		pts = pts[:len(pts)-1]
	}
	n := len(pts)
	if n == 1 || (n == 2 && pts[0].eq(pts[1])) {
		if !round {
			return nil
		}
		var dot []pt
		for i := range 24 {
			a := float64(i) * math.Pi / 12
			dot = append(dot, pts[0].add(pt{h * math.Cos(a), h * math.Sin(a)}))
		}
		return [][][]pt{{dot}}
	}
	seg := func(i int) pt { return pts[(i+1)%n].sub(pts[i]) }
	if closed && n > 2 {
		all := true
		for i := range n {
			all = all && gentle(seg((i-1+n)%n), seg(i), h)
		}
		if all {
			var outer, inner []pt
			for i := range n {
				off := miter(seg((i-1+n)%n), seg(i), h)
				outer = append(outer, pts[i].add(off))
				inner = append([]pt{pts[i].sub(off)}, inner...)
			}
			return [][][]pt{{outer, inner}}
		}
		pts = append(pts, pts[0])
	}
	// A run also ends once it has turned a quarter of the way round, so its
	// two sides never meet, as they would round a whole loop.
	var out [][][]pt
	start, turned := 0, 0.
	last := len(pts) - 1
	for i := 1; i <= last; i++ {
		if i < last {
			a, b := pts[i].sub(pts[i-1]), pts[i+1].sub(pts[i])
			th := math.Abs(turn(a, b))
			if gentle(a, b, h) && turned+th <= math.Pi/2 {
				turned += th
				continue
			}
		}
		out = append(out, [][]pt{band(pts[start:i+1], h, round || start > 0 || closed, round || i < last || closed)})
		start, turned = i, 0
	}
	return out
}

// gentle says whether a run may go on from segment a into segment b: it
// turns gently, and the inner edge of each segment stays longer than the
// turn takes from it.
func gentle(a, b pt, h float64) bool {
	th := math.Abs(turn(a, b))
	if th > 35*math.Pi/180 {
		return false
	}
	need := h * math.Tan(th/2)
	return a.len() >= 2*need && b.len() >= 2*need
}

// miter is the offset of a vertex between segments a and b, on the left for
// h > 0.
func miter(a, b pt, h float64) pt {
	na, nb := a.unit().left(), b.unit().left()
	m := na.add(nb)
	if m.len() < 1e-9 {
		return na.mul(h)
	}
	m = m.unit()
	return m.mul(h / m.dot(na))
}

// band outlines one smooth run of a polyline.
func band(pts []pt, h float64, roundStart, roundEnd bool) []pt {
	n := len(pts)
	dir := func(i int) pt { return pts[i+1].sub(pts[i]) }
	var left, right []pt
	for i := range n {
		var off pt
		switch i {
		case 0:
			off = dir(0).unit().left().mul(h)
		case n - 1:
			off = dir(n - 2).unit().left().mul(h)
		default:
			off = miter(dir(i-1), dir(i), h)
		}
		left = append(left, pts[i].add(off))
		right = append(right, pts[i].sub(off))
	}
	// Half a circle about c from c+from to c-from, round the end.
	half := func(c, from, end pt) []pt {
		var arc []pt
		for i := 1; i < 12; i++ {
			a := float64(i) * math.Pi / 12
			arc = append(arc, c.add(from.mul(math.Cos(a))).add(end.mul(math.Sin(a))))
		}
		return arc
	}
	poly := append([]pt(nil), left...)
	if roundEnd {
		poly = append(poly, half(pts[n-1], left[n-1].sub(pts[n-1]), dir(n-2).unit().mul(h))...)
	}
	for i := n - 1; i >= 0; i-- {
		poly = append(poly, right[i])
	}
	if roundStart {
		poly = append(poly, half(pts[0], right[0].sub(pts[0]), dir(0).unit().mul(-h))...)
	}
	return poly
}

type pt struct{ x, y float64 }

func (a pt) sub(b pt) pt        { return pt{a.x - b.x, a.y - b.y} }
func (a pt) add(b pt) pt        { return pt{a.x + b.x, a.y + b.y} }
func (a pt) mul(k float64) pt   { return pt{a.x * k, a.y * k} }
func (a pt) len() float64       { return math.Hypot(a.x, a.y) }
func (a pt) unit() pt           { return a.mul(1 / a.len()) }
func (a pt) left() pt           { return pt{a.y, -a.x} }
func (a pt) cross(b pt) float64 { return a.x*b.y - a.y*b.x }
func (a pt) dot(b pt) float64   { return a.x*b.x + a.y*b.y }
func (a pt) str() string        { return num(a.x) + " " + num(a.y) }
func (a pt) eq(b pt) bool       { return math.Abs(a.x-b.x) < 1e-6 && math.Abs(a.y-b.y) < 1e-6 }
func turn(a, b pt) float64      { return math.Atan2(a.cross(b), a.dot(b)) }

// affine is an SVG matrix(a b c d e f).
type affine [6]float64

var identity = affine{1, 0, 0, 1, 0, 0}

func translate(x, y float64) affine { return affine{1, 0, 0, 1, x, y} }
func rotate(deg float64) affine {
	s, c := math.Sincos(deg * math.Pi / 180)
	return affine{c, s, -s, c, 0, 0}
}
func (m affine) mul(n affine) affine {
	return affine{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}
func (m affine) apply(p pt) pt { return pt{m[0]*p.x + m[2]*p.y + m[4], m[1]*p.x + m[3]*p.y + m[5]} }
func (m affine) invert() (affine, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if math.Abs(det) < 1e-9 {
		return m, false
	}
	return affine{m[3] / det, -m[1] / det, -m[2] / det, m[0] / det, (m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det}, true
}
func (m affine) String() string {
	return fmt.Sprintf("matrix(%s %s %s %s %s %s)", num(m[0]), num(m[1]), num(m[2]), num(m[3]), num(m[4]), num(m[5]))
}

var transformItem = regexp.MustCompile(`(\w+)\s*\(([^)]*)\)`)

// parseTransform reads an SVG transform list.
func parseTransform(s string) affine {
	t := identity
	for _, m := range transformItem.FindAllStringSubmatch(s, -1) {
		var v []float64
		for _, x := range strings.FieldsFunc(m[2], func(r rune) bool { return r == ' ' || r == ',' }) {
			f, err := strconv.ParseFloat(x, 64)
			if err != nil {
				panic(err)
			}
			v = append(v, f)
		}
		at := func(i int, d float64) float64 {
			if i < len(v) {
				return v[i]
			}
			return d
		}
		switch m[1] {
		case "translate":
			t = t.mul(translate(at(0, 0), at(1, 0)))
		case "scale":
			t = t.mul(affine{at(0, 1), 0, 0, at(1, at(0, 1)), 0, 0})
		case "rotate":
			t = t.mul(translate(at(1, 0), at(2, 0))).mul(rotate(at(0, 0))).mul(translate(-at(1, 0), -at(2, 0)))
		case "matrix":
			t = t.mul(affine{at(0, 1), at(1, 0), at(2, 0), at(3, 1), at(4, 0), at(5, 0)})
		case "skewX":
			t = t.mul(affine{1, 0, math.Tan(at(0, 0) * math.Pi / 180), 1, 0, 0})
		case "skewY":
			t = t.mul(affine{1, math.Tan(at(0, 0) * math.Pi / 180), 0, 1, 0, 0})
		default:
			panic("transform " + m[1])
		}
	}
	return t
}

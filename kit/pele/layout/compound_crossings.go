package layout

import (
	"cmp"
	"math"
	"slices"
)

const (
	fanClear     = 24.0
	curvePieces  = 3
	cornerPieces = 2
	stepPieces   = 3 // max(3, curvePieces, cornerPieces + 1)
	cornerHandle = 0.62
	maxInsert    = 128
)

// RouteStyle specifies how edge routes are geometrically interpreted when counting crossings.
type RouteStyle uint8

const (
	RouteStyleCurved RouteStyle = iota
	RouteStyleStepped
	RouteStyleLinear

	RouteStyleSmooth   = RouteStyleCurved
	RouteStyleOrtho    = RouteStyleStepped
	RouteStyleStraight = RouteStyleLinear
)

// StyleOf selects the RouteStyle implied by LayeredOptions.
func StyleOf(opt LayeredOptions) RouteStyle {
	if opt.Tracks {
		return RouteStyleStepped
	}
	if opt.Straight {
		return RouteStyleLinear
	}
	return RouteStyleCurved
}

// RouteCrossings counts pairwise geometric crossings among routed edges under the given style.
func RouteCrossings(nodes []CNode, edges []CEdge, style RouteStyle) int {
	size := 0
	for i := range edges {
		e := &edges[i]
		if e.Src != e.Dst && len(e.Route) > 3 {
			size += (len(e.Route)/3 - 1) * stepPieces
		}
	}
	ax := make([]float64, size)
	ay := make([]float64, size)
	bx := make([]float64, size)
	by := make([]float64, size)
	low := make([]float64, size)
	high := make([]float64, size)
	owner := make([]int, size)
	ends := make([]uint8, size)
	count := 0
	top := math.Inf(1)
	bottom := math.Inf(-1)
	fromX := math.NaN()
	fromY := math.NaN()
	toX := math.NaN()
	toY := math.NaN()

	add := func(ei int, part uint8, x0, y0, x1, y1 float64) {
		if count > 0 {
			p := count - 1
			on := x0 == toX && y0 == toY && ((y1 == y0 && fromY == y0) || (x1 == x0 && fromX == x0))
			if on && owner[p] == ei && ends[p] == part && (x0-fromX)*(x1-x0)+(y0-fromY)*(y1-y0) > 0.0 {
				count--
				x0 = fromX
				y0 = fromY
			}
		}
		fromX = x0
		fromY = y0
		toX = x1
		toY = y1
		ends[count] = part
		ax[count] = min(x0, x1)
		bx[count] = max(x0, x1)
		if x0 <= x1 {
			ay[count] = y0
			by[count] = y1
		} else {
			ay[count] = y1
			by[count] = y0
		}
		low[count] = min(y0, y1)
		high[count] = max(y0, y1)
		if low[count] < top {
			top = low[count]
		}
		if high[count] > bottom {
			bottom = high[count]
		}
		owner[count] = ei
		count++
	}

	for ei := range edges {
		e := &edges[ei]
		if e.Src == e.Dst || len(e.Route) < 6 {
			continue
		}
		r := e.Route
		aligned := func(k int) bool {
			return math.Abs(r[k]-r[k-3]) < 0.01 || math.Abs(r[k+1]-r[k-2]) < 0.01
		}
		segLen := func(k int) float64 {
			return math.Abs(r[k]-r[k-3]) + math.Abs(r[k+1]-r[k-2])
		}
		turns := func(k int) bool {
			return style == RouteStyleCurved &&
				k > 0 &&
				k < len(r)-3 &&
				aligned(k) &&
				aligned(k+3) &&
				segLen(k) >= 0.01 &&
				segLen(k+3) >= 0.01 &&
				(math.Abs(r[k]-r[k-3]) < 0.01) != (math.Abs(r[k+3]-r[k]) < 0.01)
		}
		atX := r[0]
		atY := r[1]
		for k := 3; k < len(r); k += 3 {
			var part uint8
			if k == 3 {
				part |= 1
			}
			if k == len(r)-3 {
				part |= 2
			}
			x0 := atX
			y0 := atY
			x1 := r[k]
			y1 := r[k+1]
			atX = x1
			atY = y1
			if aligned(k) || style == RouteStyleLinear {
				if !turns(k) {
					add(ei, part, x0, y0, x1, y1)
					continue
				}
				lk := segLen(k)
				lnext := segLen(k + 3)
				before := lk
				if k >= 6 && turns(k-3) {
					before = lk / 2.0
				}
				after := lnext
				if turns(k + 3) {
					after = lnext / 2.0
				}
				ux := (x1 - r[k-3]) / lk
				uy := (y1 - r[k-2]) / lk
				vx := (r[k+3] - x1) / lnext
				vy := (r[k+4] - y1) / lnext
				sx := x1 - ux*before
				sy := y1 - uy*before
				add(ei, part, x0, y0, sx, sy)
				c1x := x1 - ux*before*(1.0-cornerHandle)
				c1y := y1 - uy*before*(1.0-cornerHandle)
				c2x := x1 + vx*after*(1.0-cornerHandle)
				c2y := y1 + vy*after*(1.0-cornerHandle)
				atX = x1 + vx*after
				atY = y1 + vy*after
				turn := part
				if k+3 == len(r)-3 {
					turn |= 2
				}
				px := sx
				py := sy
				for i := 1; i <= cornerPieces; i++ {
					t := float64(i) / float64(cornerPieces)
					u := 1.0 - t
					x := u*u*u*sx + 3.0*u*u*t*c1x + 3.0*u*t*t*c2x + t*t*t*atX
					y := u*u*u*sy + 3.0*u*u*t*c1y + 3.0*u*t*t*c2y + t*t*t*atY
					add(ei, turn, px, py, x, y)
					px = x
					py = y
				}
				continue
			}
			if style == RouteStyleStepped {
				down := r[k+2] == 0.0
				var mx, my float64
				if down {
					mx = x0
					my = (y0 + y1) / 2.0
				} else {
					mx = (x0 + x1) / 2.0
					my = y0
				}
				add(ei, part, x0, y0, mx, my)
				if down {
					add(ei, part, mx, my, x1, my)
					add(ei, part, x1, my, x1, y1)
				} else {
					add(ei, part, mx, my, mx, y1)
					add(ei, part, mx, y1, x1, y1)
				}
				continue
			}
			down := r[k+2] == 0.0
			var c float64
			if down {
				c = Ease(x1-x0, y1-y0)
			} else {
				c = Ease(y1-y0, x1-x0)
			}
			px := x0
			py := y0
			for i := 1; i <= curvePieces; i++ {
				t := float64(i) / float64(curvePieces)
				u := 1.0 - t
				across := t * t * (3.0 - 2.0*t)
				along := 3.0*c*t*u*u + 3.0*(1.0-c)*t*t*u + t*t*t
				var x, y float64
				if down {
					x = x0 + (x1-x0)*across
					y = y0 + (y1-y0)*along
				} else {
					x = x0 + (x1-x0)*along
					y = y0 + (y1-y0)*across
				}
				add(ei, part, px, py, x, y)
				px = x
				py = y
			}
		}
	}

	if count < 2 {
		return 0
	}

	bands := 1
	scale := 0.0
	if bottom > top {
		bands = max(int(math.Round(math.Sqrt(float64(count)))), 1)
		scale = float64(bands) / (bottom - top)
	}
	bandOf := func(y float64) int {
		raw := math.Floor((y - top) * scale)
		if raw <= 0.0 {
			return 0
		}
		return min(int(raw), bands-1)
	}
	first := make([]int, count)
	bandStart := make([]int, bands+1)
	for p := 0; p < count; p++ {
		first[p] = bandOf(low[p])
		last := bandOf(high[p])
		for b := first[p]; b <= last; b++ {
			bandStart[b+1]++
		}
	}
	for b := 0; b < bands; b++ {
		bandStart[b+1] += bandStart[b]
	}
	fill := make([]int, bands)
	copy(fill, bandStart[:bands])
	inBand := make([]int, bandStart[bands])
	for p := 0; p < count; p++ {
		last := bandOf(high[p])
		for b := first[p]; b <= last; b++ {
			inBand[fill[b]] = p
			fill[b]++
		}
	}

	runs := make([]float64, len(edges)*8)
	inLinePts := func(r []float64, a, b, c int) bool {
		return (math.Abs(r[a]-r[b]) < inLine && math.Abs(r[a]-r[c]) < inLine) ||
			(math.Abs(r[a+1]-r[b+1]) < inLine && math.Abs(r[a+1]-r[c+1]) < inLine)
	}
	for ei := range edges {
		r := edges[ei].Route
		if len(r) < 6 {
			continue
		}
		k := 3
		for k+3 < len(r) && inLinePts(r, 0, k, k+3) {
			k += 3
		}
		last := len(r) - 3
		j := last - 3
		for j >= 3 && inLinePts(r, last, j, j-3) {
			j -= 3
		}
		o := ei * 8
		runs[o] = r[0]
		runs[o+1] = r[1]
		runs[o+2] = r[k]
		runs[o+3] = r[k+1]
		runs[o+4] = r[j]
		runs[o+5] = r[j+1]
		runs[o+6] = r[last]
		runs[o+7] = r[last+1]
	}
	onRun := func(ei int, end uint8, x, y float64) bool {
		o := ei * 8
		if end != 1 {
			o += 4
		}
		x0 := runs[o]
		y0 := runs[o+1]
		dx := runs[o+2] - x0
		dy := runs[o+3] - y0
		lenSq := dx*dx + dy*dy
		t := 0.0
		if lenSq > 0.0 {
			t = clampFloat(((x-x0)*dx+(y-y0)*dy)/lenSq, 0.0, 1.0)
		}
		return math.Hypot(x-x0-t*dx, y-y0-t*dy) < inLine
	}

	total := 0
	for band := 0; band < bands; band++ {
		bStart := bandStart[band]
		bEnd := bandStart[band+1]
		if bEnd-bStart > maxInsert {
			slices.SortStableFunc(inBand[bStart:bEnd], func(p, q int) int {
				if c := totalCmp(ax[p], ax[q]); c != 0 {
					return c
				}
				return cmp.Compare(p, q)
			})
		} else {
			for i := bStart + 1; i < bEnd; i++ {
				p := inBand[i]
				j := i
				for j > bStart && ax[inBand[j-1]] > ax[p] {
					inBand[j] = inBand[j-1]
					j--
				}
				inBand[j] = p
			}
		}
		for s := bStart; s < bEnd; s++ {
			p := inBand[s]
			dx := bx[p] - ax[p]
			dy := by[p] - ay[p]
			here := first[p] == band
			for _, q := range inBand[s+1 : bEnd] {
				if ax[q] > bx[p] {
					break
				}
				if high[q] < low[p] || low[q] > high[p] || owner[p] == owner[q] || (!here && first[q] != band) {
					continue
				}
				d1 := dx*(ay[q]-ay[p]) - dy*(ax[q]-ax[p])
				d2 := dx*(by[q]-ay[p]) - dy*(bx[q]-ax[p])
				if (d1 > 0.0) == (d2 > 0.0) {
					continue
				}
				ex := bx[q] - ax[q]
				ey := by[q] - ay[q]
				d3 := ex*(ay[p]-ay[q]) - ey*(ax[p]-ax[q])
				d4 := ex*(by[p]-ay[q]) - ey*(bx[p]-ax[q])
				if (d3 > 0.0) == (d4 > 0.0) {
					continue
				}
				ep := &edges[owner[p]]
				eq := &edges[owner[q]]
				at := d3 / (d3 - d4)
				x := ax[p] + at*dx
				y := ay[p] + at*dy
				fan := func(v int, pe, qe uint8) bool {
					return ((ends[p]&pe) != 0 && (ends[q]&qe) != 0) ||
						(math.Abs(x-nodes[v].X) < nodes[v].W/2.0+fanClear && math.Abs(y-nodes[v].Y) < nodes[v].H/2.0+fanClear) ||
						(onRun(owner[p], pe, x, y) && onRun(owner[q], qe, x, y))
				}
				if ep.Src == eq.Src && fan(ep.Src, 1, 1) {
					continue
				}
				if ep.Src == eq.Dst && fan(ep.Src, 1, 2) {
					continue
				}
				if ep.Dst == eq.Src && fan(ep.Dst, 2, 1) {
					continue
				}
				if ep.Dst == eq.Dst && fan(ep.Dst, 2, 2) {
					continue
				}
				total++
			}
		}
	}
	return total
}

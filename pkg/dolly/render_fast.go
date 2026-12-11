package dolly

import (
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/gfx/style"
)

type dollyBezierKey struct {
	p0, p1, p2, p3 Point2D
}

var (
	dollyBezierCacheMu sync.RWMutex
	dollyBezierCache   = make(map[dollyBezierKey]*ui.Path, 32)
)

func cachedDollyBezierPath(p0, p1, p2, p3 Point2D) *ui.Path {
	key := dollyBezierKey{p0: p0, p1: p1, p2: p2, p3: p3}
	dollyBezierCacheMu.RLock()
	if p, ok := dollyBezierCache[key]; ok {
		dollyBezierCacheMu.RUnlock()
		return p
	}
	dollyBezierCacheMu.RUnlock()

	p := &ui.Path{}
	p.MoveTo(float32(p0.X), float32(p0.Y))
	p.CubeTo(float32(p1.X), float32(p1.Y), float32(p2.X), float32(p2.Y), float32(p3.X), float32(p3.Y))
	dollyBezierCacheMu.Lock()
	if len(dollyBezierCache) >= 256 {
		clear(dollyBezierCache)
	}
	dollyBezierCache[key] = p
	dollyBezierCacheMu.Unlock()
	return p
}

type rgbaLutEntry struct {
	r, g, b, a uint8
	pr, pg, pb uint8 // premultiplied r*a/255, g*a/255, b*a/255
}

func parseGradientStopRGBA(s DollyGradientStop) (r, g, b, a float64) {
	col, err := style.ReadColor(s.Color)
	if err != nil {
		return 128, 128, 128, 1
	}
	op := col.A
	if s.Opacity != nil {
		op *= max(0.0, min(1.0, *s.Opacity))
	}
	return col.R * 255, col.G * 255, col.B * 255, op
}

func buildGradientLUT1024(stops []DollyGradientStop) [1024]rgbaLutEntry {
	var lut [1024]rgbaLutEntry
	n := len(stops)
	if n == 0 {
		return lut
	}
	type parsedStop struct {
		off        float64
		r, g, b, a float64
	}
	var stackStops [16]parsedStop
	ps := stackStops[:0]
	if n > len(stackStops) {
		ps = make([]parsedStop, 0, n)
	}
	for _, s := range stops {
		r, g, b, a := parseGradientStopRGBA(s)
		ps = append(ps, parsedStop{off: s.Offset, r: r, g: g, b: b, a: a})
	}
	pack := func(r, g, b, a float64) rgbaLutEntry {
		cr := clampU8(r)
		cg := clampU8(g)
		cb := clampU8(b)
		ca := clampU8(a * 255.0)
		return rgbaLutEntry{
			r:  cr,
			g:  cg,
			b:  cb,
			a:  ca,
			pr: clampU8(r * a),
			pg: clampU8(g * a),
			pb: clampU8(b * a),
		}
	}
	if n == 1 {
		e := pack(ps[0].r, ps[0].g, ps[0].b, ps[0].a)
		for i := range lut {
			lut[i] = e
		}
		return lut
	}
	seg := 0
	for i := range 1024 {
		t := float64(i) / 1023.0
		if t <= ps[0].off {
			lut[i] = pack(ps[0].r, ps[0].g, ps[0].b, ps[0].a)
			continue
		}
		last := ps[n-1]
		if t >= last.off {
			lut[i] = pack(last.r, last.g, last.b, last.a)
			continue
		}
		for seg+1 < n-1 && t > ps[seg+1].off {
			seg++
		}
		s0, s1 := ps[seg], ps[seg+1]
		span := s1.off - s0.off
		u := 0.0
		if span > 1e-9 {
			u = (t - s0.off) / span
		}
		lut[i] = pack(
			s0.r+(s1.r-s0.r)*u,
			s0.g+(s1.g-s0.g)*u,
			s0.b+(s1.b-s0.b)*u,
			s0.a+(s1.a-s0.a)*u,
		)
	}
	return lut
}

// ApplyRoundedClipRGBA masks img in-place to a rounded rectangle using smooth SDF anti-aliasing.
// Interior cross pixels (coverage == 1.0) are skipped in O(1); only the four r x r corner squares
// evaluate smooth SDF math, and exterior spans are zeroed with clear().
func ApplyRoundedClipRGBA(img *image.RGBA, x, y, w, h, radius float64) {
	if img == nil || w <= 0 || h <= 0 {
		return
	}
	b := img.Bounds()
	if b.Empty() {
		return
	}
	r := max(0.0, min(radius, min(w, h)*0.5))
	cx := x + w*0.5
	cy := y + h*0.5
	hx := w*0.5 - r
	hy := h*0.5 - r

	// Visible pixel range where dist <= 0.5 (outermost possible non-zero coverage).
	yMin := max(b.Min.Y, int(math.Floor(y-0.5)))
	yMax := min(b.Max.Y, int(math.Ceil(y+h+0.5)))
	xMin := max(b.Min.X, int(math.Floor(x-0.5)))
	xMax := min(b.Max.X, int(math.Ceil(x+w+0.5)))

	// Clear rows completely above or below the rounded rect.
	for py := b.Min.Y; py < min(yMin, b.Max.Y); py++ {
		off := img.PixOffset(b.Min.X, py)
		clear(img.Pix[off : off+b.Dx()*4])
	}
	for py := max(yMax, b.Min.Y); py < b.Max.Y; py++ {
		off := img.PixOffset(b.Min.X, py)
		clear(img.Pix[off : off+b.Dx()*4])
	}
	if yMin >= yMax {
		return
	}

	// Inner vertical and horizontal bounds where SDF is strictly <= -0.5 (coverage == 1.0).
	yInnerTop := max(yMin, int(math.Ceil(y+r+0.5)))
	yInnerBot := min(yMax, int(math.Floor(y+h-r-0.5)))
	xInnerLeft := max(xMin, int(math.Ceil(x+r+0.5)))
	xInnerRight := min(xMax, int(math.Floor(x+w-r-0.5)))

	// Edge rows if x/y are fractional (within 1px of rect edges).
	xEdgeLeftEnd := min(xMax, max(xMin, int(math.Ceil(x+0.5))))
	xEdgeRightStart := max(xMin, min(xMax, int(math.Floor(x+w-0.5))))

	applyPixel := func(px, py int, qy float64) {
		qx := math.Abs(float64(px)+0.5-cx) - hx
		dist := math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - r
		if dist > 0.5 {
			off := img.PixOffset(px, py)
			img.Pix[off], img.Pix[off+1], img.Pix[off+2], img.Pix[off+3] = 0, 0, 0, 0
		} else if dist > -0.5 {
			cov := 0.5 - dist
			off := img.PixOffset(px, py)
			img.Pix[off] = clampU8(float64(img.Pix[off]) * cov)
			img.Pix[off+1] = clampU8(float64(img.Pix[off+1]) * cov)
			img.Pix[off+2] = clampU8(float64(img.Pix[off+2]) * cov)
			img.Pix[off+3] = clampU8(float64(img.Pix[off+3]) * cov)
		}
	}

	for py := yMin; py < yMax; py++ {
		if xMin > b.Min.X {
			off := img.PixOffset(b.Min.X, py)
			clear(img.Pix[off : off+(xMin-b.Min.X)*4])
		}
		if xMax < b.Max.X {
			off := img.PixOffset(xMax, py)
			clear(img.Pix[off : off+(b.Max.X-xMax)*4])
		}
		if xMin >= xMax {
			continue
		}
		qy := math.Abs(float64(py)+0.5-cy) - hy
		if py >= yInnerTop && py < yInnerBot {
			// Middle band: only fractional left/right 1px edges can have partial coverage.
			for px := xMin; px < xEdgeLeftEnd; px++ {
				applyPixel(px, py, qy)
			}
			for px := max(xEdgeLeftEnd, xEdgeRightStart); px < xMax; px++ {
				applyPixel(px, py, qy)
			}
			continue
		}
		// Top or bottom corner bands: only left & right corner squares need SDF when inside y edge.
		yInInterior := float64(py)+0.5 >= y+0.5 && float64(py)+0.5 <= y+h-0.5
		if yInInterior && xInnerLeft < xInnerRight {
			for px := xMin; px < xInnerLeft; px++ {
				applyPixel(px, py, qy)
			}
			for px := xInnerRight; px < xMax; px++ {
				applyPixel(px, py, qy)
			}
		} else {
			for px := xMin; px < xMax; px++ {
				applyPixel(px, py, qy)
			}
		}
	}
}

type shadowScratch struct {
	a []uint32
	b []uint32
}

var shadowScratchPool = sync.Pool{
	New: func() any { return &shadowScratch{} },
}

// ApplyDropShadowRGBA composites a blurred colored drop shadow of src onto dst at offset (dx, dy).
// Uses tight non-zero alpha bounding-box cropping and pooled O(W*H) sliding-window separable box blur.
func ApplyDropShadowRGBA(dst, src *image.RGBA, dx, dy, blur int, col color.NRGBA) {
	if dst == nil || src == nil || col.A == 0 {
		return
	}
	sb := src.Bounds()
	db := dst.Bounds()
	if sb.Empty() || db.Empty() {
		return
	}
	rad := max(0, min(24, blur))

	// 1. Find tight non-zero alpha bounding box in src.
	minX, minY := sb.Max.X, sb.Max.Y
	maxX, maxY := sb.Min.X-1, sb.Min.Y-1
	for y := sb.Min.Y; y < sb.Max.Y; y++ {
		row := src.Pix[src.PixOffset(sb.Min.X, y) : src.PixOffset(sb.Min.X, y)+sb.Dx()*4]
		for i := 3; i < len(row); i += 4 {
			if row[i] != 0 {
				x := sb.Min.X + (i >> 2)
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
	}
	if maxX < minX {
		return
	}

	// Expand by blur radius within src bounds.
	cMinX := max(sb.Min.X, minX-rad)
	cMinY := max(sb.Min.Y, minY-rad)
	cMaxX := min(sb.Max.X, maxX+rad+1)
	cMaxY := min(sb.Max.Y, maxY+rad+1)
	w, h := cMaxX-cMinX, cMaxY-cMinY
	if w <= 0 || h <= 0 {
		return
	}

	n := w * h
	sc := shadowScratchPool.Get().(*shadowScratch)
	if cap(sc.a) < n {
		sc.a = make([]uint32, n)
	} else {
		sc.a = sc.a[:n]
	}
	if cap(sc.b) < n {
		sc.b = make([]uint32, n)
	} else {
		sc.b = sc.b[:n]
	}
	defer shadowScratchPool.Put(sc)

	alpha := sc.a
	tmp := sc.b
	for y := range h {
		srcRow := src.Pix[src.PixOffset(cMinX, cMinY+y):]
		dstRow := alpha[y*w : y*w+w]
		for x := range w {
			dstRow[x] = uint32(srcRow[x*4+3])
		}
	}

	if rad > 0 {
		win := uint32(2*rad + 1)
		halfWin := win >> 1
		// Horizontal O(1) sliding window per pixel.
		for y := range h {
			sRow := alpha[y*w : y*w+w]
			dRow := tmp[y*w : y*w+w]
			var sum uint32
			for k := -rad; k <= rad; k++ {
				sx := max(0, min(w-1, k))
				sum += sRow[sx]
			}
			dRow[0] = (sum + halfWin) / win
			for x := 1; x < w; x++ {
				outIdx := max(0, x-1-rad)
				inIdx := min(w-1, x+rad)
				sum = sum - sRow[outIdx] + sRow[inIdx]
				dRow[x] = (sum + halfWin) / win
			}
		}
		// Vertical O(1) sliding window per pixel.
		for x := range w {
			var sum uint32
			for k := -rad; k <= rad; k++ {
				sy := max(0, min(h-1, k))
				sum += tmp[sy*w+x]
			}
			alpha[x] = (sum + halfWin) / win
			for y := 1; y < h; y++ {
				outIdx := max(0, y-1-rad)
				inIdx := min(h-1, y+rad)
				sum = sum - tmp[outIdx*w+x] + tmp[inIdx*w+x]
				alpha[y*w+x] = (sum + halfWin) / win
			}
		}
	}

	colR := uint32(col.R)
	colG := uint32(col.G)
	colB := uint32(col.B)
	colA := uint32(col.A)

	for y := range h {
		ty := cMinY + y + dy
		if ty < db.Min.Y || ty >= db.Max.Y {
			continue
		}
		aRow := alpha[y*w : y*w+w]
		x0 := max(0, db.Min.X-(cMinX+dx))
		x1 := min(w, db.Max.X-(cMinX+dx))
		if x0 >= x1 {
			continue
		}
		dstOff := dst.PixOffset(cMinX+x0+dx, ty)
		for x := x0; x < x1; x++ {
			sa := (aRow[x]*colA + 127) / 255
			if sa == 0 {
				dstOff += 4
				continue
			}
			inv := 255 - sa
			dst.Pix[dstOff] = uint8((colR*sa + uint32(dst.Pix[dstOff])*inv + 127) / 255)
			dst.Pix[dstOff+1] = uint8((colG*sa + uint32(dst.Pix[dstOff+1])*inv + 127) / 255)
			dst.Pix[dstOff+2] = uint8((colB*sa + uint32(dst.Pix[dstOff+2])*inv + 127) / 255)
			dst.Pix[dstOff+3] = uint8(sa + (uint32(dst.Pix[dstOff+3])*inv+127)/255)
			dstOff += 4
		}
	}
}

// FillLinearGradientRGBA fills rect in img with a smooth linear gradient across stops.
func FillLinearGradientRGBA(img *image.RGBA, rect image.Rectangle, x1, y1, x2, y2 float64, stops []DollyGradientStop) {
	if img == nil || len(stops) == 0 {
		return
	}
	r := rect.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	lut := buildGradientLUT1024(stops)
	dx, dy := x2-x1, y2-y1
	denom := dx*dx + dy*dy
	if denom < 1e-9 {
		denom = 1
	}
	invDenom := 1.0 / denom
	invW := 1.0 / max(1.0, float64(r.Dx()))
	invH := 1.0 / max(1.0, float64(r.Dy()))
	dtdx := (dx * invW) * invDenom
	baseNx := 0.5*invW - x1
	w := r.Dx()

	for py := r.Min.Y; py < r.Max.Y; py++ {
		ny := (float64(py-r.Min.Y)+0.5)*invH - y1
		t := (baseNx*dx + ny*dy) * invDenom
		off := img.PixOffset(r.Min.X, py)
		pix := img.Pix[off : off+w*4]
		for i := 0; i < w*4; i += 4 {
			idx := int(t*1023.0 + 0.5)
			if idx < 0 {
				idx = 0
			} else if idx > 1023 {
				idx = 1023
			}
			e := lut[idx]
			if e.a == 255 {
				pix[i] = e.r
				pix[i+1] = e.g
				pix[i+2] = e.b
				pix[i+3] = 255
			} else if e.a > 0 {
				inv := uint32(255 - e.a)
				pix[i] = uint8(min(255, uint32(e.pr)+(uint32(pix[i])*inv+127)/255))
				pix[i+1] = uint8(min(255, uint32(e.pg)+(uint32(pix[i+1])*inv+127)/255))
				pix[i+2] = uint8(min(255, uint32(e.pb)+(uint32(pix[i+2])*inv+127)/255))
				pix[i+3] = uint8(min(255, uint32(e.a)+(uint32(pix[i+3])*inv+127)/255))
			}
			t += dtdx
		}
	}
}

// FillRadialGradientRGBA fills rect in img with a smooth radial gradient across stops.
func FillRadialGradientRGBA(img *image.RGBA, rect image.Rectangle, cx, cy, rad float64, stops []DollyGradientStop) {
	if img == nil || len(stops) == 0 {
		return
	}
	r := rect.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	if rad <= 1e-6 {
		rad = 0.5
	}
	lut := buildGradientLUT1024(stops)
	invRad := 1023.0 / rad
	invW := 1.0 / max(1.0, float64(r.Dx()))
	invH := 1.0 / max(1.0, float64(r.Dy()))
	w := r.Dx()

	for py := r.Min.Y; py < r.Max.Y; py++ {
		dy := (float64(py-r.Min.Y)+0.5)*invH - cy
		dy2 := dy * dy
		off := img.PixOffset(r.Min.X, py)
		pix := img.Pix[off : off+w*4]
		dx := 0.5*invW - cx
		for i := 0; i < w*4; i += 4 {
			idx := int(math.Sqrt(dx*dx+dy2)*invRad + 0.5)
			if idx < 0 {
				idx = 0
			} else if idx > 1023 {
				idx = 1023
			}
			e := lut[idx]
			if e.a == 255 {
				pix[i] = e.r
				pix[i+1] = e.g
				pix[i+2] = e.b
				pix[i+3] = 255
			} else if e.a > 0 {
				inv := uint32(255 - e.a)
				pix[i] = uint8(min(255, uint32(e.pr)+(uint32(pix[i])*inv+127)/255))
				pix[i+1] = uint8(min(255, uint32(e.pg)+(uint32(pix[i+1])*inv+127)/255))
				pix[i+2] = uint8(min(255, uint32(e.pb)+(uint32(pix[i+2])*inv+127)/255))
				pix[i+3] = uint8(min(255, uint32(e.a)+(uint32(pix[i+3])*inv+127)/255))
			}
			dx += invW
		}
	}
}

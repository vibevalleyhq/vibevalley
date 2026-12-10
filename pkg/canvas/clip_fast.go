package canvas

// clipSegmentRect clips the 2D line segment (x0,y0)-(x1,y1) against the axis-aligned
// rectangle [minX, minY, maxX, maxY] using the Liang-Barsky algorithm.
// Returns (cx0, cy0, cx1, cy1, true) when any portion of the segment intersects the rect.
func clipSegmentRect(x0, y0, x1, y1, minX, minY, maxX, maxY float32) (cx0, cy0, cx1, cy1 float32, ok bool) {
	dx := x1 - x0
	dy := y1 - y0
	t0 := float32(0)
	t1 := float32(1)

	clip := func(p, q float32) bool {
		if p == 0 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}

	if !clip(-dx, x0-minX) || !clip(dx, maxX-x0) || !clip(-dy, y0-minY) || !clip(dy, maxY-y0) {
		return 0, 0, 0, 0, false
	}
	return x0 + t0*dx, y0 + t0*dy, x0 + t1*dx, y0 + t1*dy, true
}

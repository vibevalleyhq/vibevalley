package canvas

import (
	"math"
	"strings"
)

// Default spatial layout constants used by headless auto-placement on BoardDoc.
const (
	AutoOriginX       = 80.0
	AutoOriginY       = 120.0
	AutoFrameGap      = 60.0
	AutoItemGap       = 24.0
	AutoFramePad      = 28.0
	AutoFrameHeaderH  = 52.0
	AutoMaxRowWidth   = 2600.0
	AutoDefaultFrameW = 640.0
	AutoDefaultFrameH = 420.0
	AutoStickyW       = 220.0
	AutoStickyH       = 148.0
	AutoNodeW         = 200.0
	AutoNodeH         = 84.0
	AutoFlowColGap    = 72.0
	AutoFlowRowGap    = 48.0
	AutoImageW        = 320.0
	AutoImageH        = 240.0
)

// Round1 rounds v to one decimal place for deterministic layout coordinates.
func Round1(v float64) float64 { return math.Round(v*10.0) / 10.0 }

// ScanNonOverlapping scans row-by-row starting at cur until a non-overlapping Rect2 is found.
func ScanNonOverlapping(cur Rect2, obstacles []Rect2, margin, startX, maxRowRight float64) (Rect2, bool) {
	for range 200 {
		var hit *Rect2
		for i := range obstacles {
			if cur.IntersectsWithMargin(obstacles[i], margin) {
				hit = &obstacles[i]
				break
			}
		}
		if hit == nil {
			return cur, true
		}
		nextX := Round1(hit.Right() + margin)
		if nextX+cur.W <= maxRowRight {
			cur.X = nextX
		} else {
			cur.X = startX
			cur.Y = Round1(hit.Bottom() + margin)
		}
	}
	return cur, false
}

// ResolveNonOverlapping shifts candidate until it does not intersect any obstacle within margin.
func ResolveNonOverlapping(candidate Rect2, obstacles []Rect2, margin, maxRowRight float64) Rect2 {
	if placed, ok := ScanNonOverlapping(candidate, obstacles, margin, AutoOriginX, maxRowRight); ok {
		return placed
	}
	maxBottom := AutoOriginY
	for _, r := range obstacles {
		if r.Bottom() > maxBottom {
			maxBottom = r.Bottom()
		}
	}
	return Rect2{X: AutoOriginX, Y: Round1(maxBottom + margin), W: candidate.W, H: candidate.H}
}

// FindFrameRect chooses a non-overlapping Rect2 for a new container frame on doc.
// placement may be "below", "rightOf", or "" / "auto".
func FindFrameRect(doc *BoardDoc, w, h float64, placement string, nearElementID *string) Rect2 {
	top := doc.TopLevelRects()
	obstacles := make([]Rect2, len(top))
	for i, t := range top {
		obstacles[i] = t.Rect
	}
	if len(obstacles) == 0 {
		return Rect2{X: AutoOriginX, Y: AutoOriginY, W: w, H: h}
	}
	var anchor *Rect2
	if nearElementID != nil && strings.TrimSpace(*nearElementID) != "" {
		if r, ok := doc.ElementRect(strings.TrimSpace(*nearElementID)); ok {
			anchor = &r
		}
	}

	var candidate Rect2
	switch placement {
	case "below":
		if anchor != nil {
			candidate = Rect2{X: anchor.X, Y: Round1(anchor.Bottom() + AutoFrameGap), W: w, H: h}
		} else {
			minX := math.Inf(1)
			maxBottom := AutoOriginY
			for _, r := range obstacles {
				if r.X < minX {
					minX = r.X
				}
				if r.Bottom() > maxBottom {
					maxBottom = r.Bottom()
				}
			}
			if minX < AutoOriginX || math.IsInf(minX, 1) {
				minX = AutoOriginX
			}
			candidate = Rect2{X: minX, Y: Round1(maxBottom + AutoFrameGap), W: w, H: h}
		}
	case "rightOf":
		if anchor != nil {
			candidate = Rect2{X: Round1(anchor.Right() + AutoFrameGap), Y: anchor.Y, W: w, H: h}
		} else {
			rightmost := obstacles[0]
			for _, r := range obstacles[1:] {
				if r.Right() > rightmost.Right() {
					rightmost = r
				}
			}
			candidate = Rect2{X: Round1(rightmost.Right() + AutoFrameGap), Y: rightmost.Y, W: w, H: h}
		}
	default:
		if anchor != nil {
			candidate = Rect2{X: Round1(anchor.Right() + AutoFrameGap), Y: anchor.Y, W: w, H: h}
		} else {
			var frames []Rect2
			for _, t := range top {
				if t.IsContainer {
					frames = append(frames, t.Rect)
				}
			}
			if len(frames) == 0 {
				maxBottom := AutoOriginY
				for _, r := range obstacles {
					if r.Bottom() > maxBottom {
						maxBottom = r.Bottom()
					}
				}
				candidate = Rect2{X: AutoOriginX, Y: Round1(maxBottom + 36.0), W: w, H: h}
			} else {
				lastRowY := frames[0].Y
				for _, r := range frames[1:] {
					if r.Y > lastRowY {
						lastRowY = r.Y
					}
				}
				rowRight := AutoOriginX
				rowBottom := AutoOriginY
				for _, r := range frames {
					if math.Abs(r.Y-lastRowY) <= 120.0 {
						if r.Right() > rowRight {
							rowRight = r.Right()
						}
						if r.Bottom() > rowBottom {
							rowBottom = r.Bottom()
						}
					}
				}
				nextX := Round1(rowRight + AutoFrameGap)
				if nextX+w <= AutoMaxRowWidth {
					y := lastRowY
					if y < AutoOriginY {
						y = AutoOriginY
					}
					candidate = Rect2{X: nextX, Y: y, W: w, H: h}
				} else {
					candidate = Rect2{X: AutoOriginX, Y: Round1(rowBottom + AutoFrameGap), W: w, H: h}
				}
			}
		}
	}
	return ResolveNonOverlapping(candidate, obstacles, AutoFrameGap, AutoMaxRowWidth)
}

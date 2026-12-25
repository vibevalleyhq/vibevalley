package canvas

import (
	"math"
	"strings"
)

// Round1 rounds v to one decimal place for deterministic layout coordinates.
func round1Impl(v float64) float64 { return math.Round(v*10.0) / 10.0 }

// ScanNonOverlapping scans row-by-row starting at cur until a non-overlapping Rect2 is found.
func scanNonOverlappingImpl(cur Rect2, obstacles []Rect2, margin, startX, maxRowRight float64) (Rect2, bool) {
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
func resolveNonOverlappingImpl(candidate Rect2, obstacles []Rect2, margin, maxRowRight float64) Rect2 {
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
func findFrameRectImpl(doc *BoardDoc, w, h float64, placement string, nearElementID *string) Rect2 {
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
		candidate = belowFrameCandidate(anchor, obstacles, w, h)
	case "rightOf":
		candidate = rightOfFrameCandidate(anchor, obstacles, w, h)
	default:
		if anchor != nil {
			candidate = Rect2{X: Round1(anchor.Right() + autoFrameGap), Y: anchor.Y, W: w, H: h}
		} else {
			var frames []Rect2
			for _, t := range top {
				if t.IsContainer {
					frames = append(frames, t.Rect)
				}
			}
			candidate = autoRowFrameCandidate(frames, obstacles, w, h)
		}
	}
	return ResolveNonOverlapping(candidate, obstacles, autoFrameGap, AutoMaxRowWidth)
}

func belowFrameCandidate(anchor *Rect2, obstacles []Rect2, w, h float64) Rect2 {
	if anchor != nil {
		return Rect2{X: anchor.X, Y: Round1(anchor.Bottom() + autoFrameGap), W: w, H: h}
	}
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
	return Rect2{X: minX, Y: Round1(maxBottom + autoFrameGap), W: w, H: h}
}

func rightOfFrameCandidate(anchor *Rect2, obstacles []Rect2, w, h float64) Rect2 {
	if anchor != nil {
		return Rect2{X: Round1(anchor.Right() + autoFrameGap), Y: anchor.Y, W: w, H: h}
	}
	rightmost := obstacles[0]
	for _, r := range obstacles[1:] {
		if r.Right() > rightmost.Right() {
			rightmost = r
		}
	}
	return Rect2{X: Round1(rightmost.Right() + autoFrameGap), Y: rightmost.Y, W: w, H: h}
}

func autoRowFrameCandidate(frames, obstacles []Rect2, w, h float64) Rect2 {
	if len(frames) == 0 {
		maxBottom := AutoOriginY
		for _, r := range obstacles {
			if r.Bottom() > maxBottom {
				maxBottom = r.Bottom()
			}
		}
		return Rect2{X: AutoOriginX, Y: Round1(maxBottom + 36.0), W: w, H: h}
	}
	lastRowY := frames[0].Y
	for _, r := range frames[1:] {
		if r.Y > lastRowY {
			lastRowY = r.Y
		}
	}
	rowRight := AutoOriginX
	rowBottom := AutoOriginY
	for _, r := range frames {
		if math.Abs(r.Y-lastRowY) > 120.0 {
			continue
		}
		if r.Right() > rowRight {
			rowRight = r.Right()
		}
		if r.Bottom() > rowBottom {
			rowBottom = r.Bottom()
		}
	}
	nextX := Round1(rowRight + autoFrameGap)
	if nextX+w <= AutoMaxRowWidth {
		return Rect2{X: nextX, Y: max(lastRowY, AutoOriginY), W: w, H: h}
	}
	return Rect2{X: AutoOriginX, Y: Round1(rowBottom + autoFrameGap), W: w, H: h}
}

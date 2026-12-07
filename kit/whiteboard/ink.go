package whiteboard

import "math"

// SimplifyStrokePoints applies Ramer-Douglas-Peucker simplification to ink stroke points.
func SimplifyStrokePoints(points []StrokePoint, tolerance float64) []StrokePoint {
	if len(points) <= 2 {
		return append([]StrokePoint(nil), points...)
	}
	first := points[0]
	last := points[len(points)-1]
	tolSq := tolerance * tolerance
	maxDistSq := 0.0
	splitIdx := 0

	for i := 1; i < len(points)-1; i++ {
		dSq := DistSqPointSegment(points[i].Point2(), first.Point2(), last.Point2())
		if dSq > maxDistSq {
			maxDistSq = dSq
			splitIdx = i
		}
	}

	if maxDistSq > tolSq && splitIdx > 0 {
		left := SimplifyStrokePoints(points[:splitIdx+1], tolerance)
		right := SimplifyStrokePoints(points[splitIdx:], tolerance)
		if len(left) > 0 {
			left = left[:len(left)-1]
		}
		return append(left, right...)
	}
	return []StrokePoint{first, last}
}

// BuildInkOutline generates a closed smooth contour polygon whose local half-width
// varies with pen pressure, stroke velocity, and endpoint taper.
func BuildInkOutline(points []StrokePoint, baseWidth float32, mode InkMode) []Point2 {
	if len(points) == 0 {
		return nil
	}
	size := math.Max(float64(baseWidth), 1.0)
	if len(points) == 1 {
		c := points[0].Point2()
		r := size * 0.5
		out := make([]Point2, 8)
		for i := 0; i < 8; i++ {
			a := float64(i) * (2.0 * math.Pi) / 8.0
			out[i] = Point2{X: c.X + math.Cos(a)*r, Y: c.Y + math.Sin(a)*r}
		}
		return out
	}

	count := len(points)
	leftPts := make([]Point2, 0, count+2)
	rightPts := make([]Point2, 0, count+2)

	denom := count - 1
	if denom < 1 {
		denom = 1
	}

	for i := 0; i < count; i++ {
		p := points[i]
		prevIdx := i - 1
		if prevIdx < 0 {
			prevIdx = 0
		}
		nextIdx := i + 1
		if nextIdx >= count {
			nextIdx = count - 1
		}
		prev := points[prevIdx]
		next := points[nextIdx]

		tx := next.X - prev.X
		ty := next.Y - prev.Y
		tLen := math.Max(math.Sqrt(tx*tx+ty*ty), 1e-6)
		nx := -ty / tLen
		ny := tx / tLen

		segLen := p.Point2().Distance(prev.Point2())
		progress := float64(i) / float64(denom)

		taper := 1.0
		pressureFactor := 1.0
		if mode != InkHighlighter {
			startTaper := math.Min(progress*7.0, 1.0)
			endTaper := math.Min((1.0-progress)*7.0, 1.0)
			taper = math.Max(math.Min(startTaper, endTaper), 0.35)

			speedThinning := (1.0-math.Min(segLen/48.0, 0.45))*0.5 + 0.5
			pressure := float64(p.Pressure)
			if !isFinite(pressure) {
				pressure = 0.5
			} else {
				pressure = clampF64(pressure, 0.1, 1.0)
			}
			pressureFactor = (0.55 + pressure*0.85) * speedThinning
		}

		halfW := (size * 0.5) * pressureFactor * taper
		leftPts = append(leftPts, Point2{X: p.X + nx*halfW, Y: p.Y + ny*halfW})
		rightPts = append(rightPts, Point2{X: p.X - nx*halfW, Y: p.Y - ny*halfW})
	}

	polygon := make([]Point2, 0, len(leftPts)+len(rightPts))
	polygon = append(polygon, leftPts...)
	for i := len(rightPts) - 1; i >= 0; i-- {
		polygon = append(polygon, rightPts[i])
	}
	return polygon
}

// StrokesHitByEraser returns IDs of unlocked PathElement strokes touched by eraserPath within radius.
func StrokesHitByEraser(doc *BoardDoc, eraserPath []Point2, radius float64) []ElementID {
	if len(eraserPath) == 0 {
		return nil
	}
	var hit []ElementID
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.Locked {
			continue
		}
		pathEl, ok := el.Kind.(*PathElement)
		if !ok {
			continue
		}
		pts := make([]Point2, len(pathEl.Points))
		for j, p := range pathEl.Points {
			pts[j] = p.Point2()
		}
		tol := radius + float64(pathEl.StrokeWidth)*0.5
		for _, ep := range eraserPath {
			if DistanceToPolyline(pts, ep) <= tol {
				hit = append(hit, el.ID)
				break
			}
		}
	}
	return hit
}

package canvas

import "math"

// PositionOn returns the world-space position of h on rect r.
func (h ResizeHandle8) PositionOn(r Rect2) Point2 {
	switch h {
	case HandleNw:
		return Point2{X: r.X, Y: r.Y}
	case HandleN:
		return Point2{X: r.X + r.W*0.5, Y: r.Y}
	case HandleNe:
		return Point2{X: r.Right(), Y: r.Y}
	case HandleE:
		return Point2{X: r.Right(), Y: r.Y + r.H*0.5}
	case HandleSe:
		return Point2{X: r.Right(), Y: r.Bottom()}
	case HandleS:
		return Point2{X: r.X + r.W*0.5, Y: r.Bottom()}
	case HandleSw:
		return Point2{X: r.X, Y: r.Bottom()}
	case HandleW:
		return Point2{X: r.X, Y: r.Y + r.H*0.5}
	default:
		return Point2{X: r.X, Y: r.Y}
	}
}

// HitTargetKind identifies what the pointer hit on the canvas.
type hitTargetKind uint8

const (
	hitBackground hitTargetKind = iota
	hitRotateHandle
	hitResizeHandle
	hitAnchorPort
	hitArrowEndpoint
	hitArrowBend
	hitTimelineControl
	hitTimelineMilestone
	hitContainerHeader
	hitElement
)

// HitTarget describes the highest-priority interactive target under a world point.
type hitTarget struct {
	Kind    hitTargetKind
	ID      ElementID
	Handle  ResizeHandle8
	Side    AnchorSide
	IsStart bool
	Index   int
}

// HitConfig tunes pointer hit-test tolerances in screen pixels.
type hitConfig struct {
	Zoom              float64
	HandleRadiusPx    float64
	RotateOffsetPx    float64
	PortRadiusPx      float64
	PortOffsetPx      float64
	StrokeTolerancePx float64
	ShowPorts         bool
}

// DefaultHitConfig returns standard hit-testing tolerances at zoom 1.0.
func defaultHitConfig() hitConfig {
	return hitConfig{
		Zoom:              1.0,
		HandleRadiusPx:    7.0,
		RotateOffsetPx:    26.0,
		PortRadiusPx:      8.5,
		PortOffsetPx:      14.0,
		StrokeTolerancePx: 8.0,
		ShowPorts:         true,
	}
}

// RotateHandlePos returns the world-space position of an element's top rotation handle.
func rotateHandlePosImpl(rect Rect2, rotationDeg, worldOffset float64) Point2 {
	topMid := Point2{X: rect.X + rect.W*0.5, Y: rect.Y - worldOffset}
	return RotatePoint(topMid, rect.Center(), rotationDeg)
}

// AnchorPortPos returns the outward-offset world position of an anchor connection port.
func anchorPortPosImpl(rect Rect2, side AnchorSide, worldOutwardOffset float64) Point2 {
	return anchorPoint(rect, side).Offset(side.Normal().Scale(worldOutwardOffset))
}

// ContainerHeaderRect returns the clickable header band above/at the top of a container.
func containerHeaderRect(rect Rect2) Rect2 {
	return Rect2{X: rect.X, Y: rect.Y - 26.0, W: math.Min(rect.W, 280.0), H: 44.0}
}

// HitTest resolves the top-most interactive target at worldPt.
func hitTest(doc *BoardDoc, lookup map[ElementID]Rect2, selection []ElementID, hovered *ElementID, worldPt Point2, cfg hitConfig) hitTarget {
	zoom := math.Max(cfg.Zoom, 0.1)
	handleRSq := math.Pow(cfg.HandleRadiusPx/zoom, 2)
	portRSq := math.Pow(cfg.PortRadiusPx/zoom, 2)
	portOffset := cfg.PortOffsetPx / zoom
	rotateOffset := cfg.RotateOffsetPx / zoom
	strokeTol := cfg.StrokeTolerancePx / zoom

	// 1. Handles of single selected unlocked element.
	if len(selection) == 1 {
		if target, ok := hitSelectedHandle(doc, lookup, selection[0], worldPt, handleRSq, rotateOffset); ok {
			return target
		}
	}

	// 2. Connection anchor ports on selected or hovered shapes/cards.
	if cfg.ShowPorts {
		if target, ok := hitAnchorPorts(doc, lookup, selection, hovered, worldPt, portOffset, portRSq); ok {
			return target
		}
	}

	// 3. Non-container elements in reverse z-order.
	if target, ok := hitBodyElements(doc, lookup, worldPt, strokeTol); ok {
		return target
	}

	// 4. Container headers and border edges (hollow interior falls through to Background).
	borderTol := math.Max(8.0/zoom, 4.0)
	for i := len(doc.Elements) - 1; i >= 0; i-- {
		el := &doc.Elements[i]
		if !el.IsContainer() {
			continue
		}
		rect, ok := lookup[el.ID]
		if !ok {
			continue
		}
		if containerHeaderRect(rect).ContainsPoint(worldPt) {
			return hitTarget{Kind: hitContainerHeader, ID: el.ID}
		}
		nearBorder := rect.Expand(borderTol*0.5).ContainsPoint(worldPt) && !rect.Expand(-borderTol).ContainsPoint(worldPt)
		if nearBorder {
			return hitTarget{Kind: hitElement, ID: el.ID}
		}
	}

	return hitTarget{Kind: hitBackground}
}

func hitSelectedHandle(doc *BoardDoc, lookup map[ElementID]Rect2, id ElementID, worldPt Point2, handleRSq, rotateOffset float64) (hitTarget, bool) {
	el := doc.Element(id)
	if el == nil || el.Locked {
		return hitTarget{}, false
	}
	switch k := el.Kind.(type) {
	case *ArrowElement:
		geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup)
		if !ok {
			return hitTarget{}, false
		}
		if geom.Start.DistanceSq(worldPt) <= handleRSq*1.4 {
			return hitTarget{Kind: hitArrowEndpoint, ID: el.ID, IsStart: true}, true
		}
		if geom.End.DistanceSq(worldPt) <= handleRSq*1.4 {
			return hitTarget{Kind: hitArrowEndpoint, ID: el.ID, IsStart: false}, true
		}
		for idx, bend := range k.Bends {
			if bend.DistanceSq(worldPt) <= handleRSq*1.3 {
				return hitTarget{Kind: hitArrowBend, ID: el.ID, Index: idx}, true
			}
		}
	case *TimelineElement:
		if idx, ok := hitTimelineMilestoneIdx(k, worldPt, math.Max(handleRSq*2.0, 169.0)); ok {
			return hitTarget{Kind: hitTimelineMilestone, ID: el.ID, Index: idx}, true
		}
		for idx, p := range k.Points {
			if p.DistanceSq(worldPt) <= handleRSq*1.4 {
				return hitTarget{Kind: hitTimelineControl, ID: el.ID, Index: idx}, true
			}
		}
	default:
		rect, ok := lookup[el.ID]
		if !ok {
			return hitTarget{}, false
		}
		if !el.IsContainer() && RotateHandlePos(rect, el.RotationDeg, rotateOffset).DistanceSq(worldPt) <= handleRSq*1.3 {
			return hitTarget{Kind: hitRotateHandle, ID: el.ID}, true
		}
		localPt := unrotatePoint(worldPt, rect.Center(), el.RotationDeg)
		bestFound, bestDSq := false, math.Inf(1)
		var bestHandle ResizeHandle8
		for _, h := range AllResizeHandles {
			dSq := h.PositionOn(rect).DistanceSq(localPt)
			if dSq <= handleRSq && (!bestFound || dSq < bestDSq) {
				bestFound, bestHandle, bestDSq = true, h, dSq
			}
		}
		if bestFound {
			return hitTarget{Kind: hitResizeHandle, ID: el.ID, Handle: bestHandle}, true
		}
	}
	return hitTarget{}, false
}

func hitTimelineMilestoneIdx(k *TimelineElement, worldPt Point2, maxDistSq float64) (int, bool) {
	for idx, m := range k.Milestones {
		var pt Point2
		if m.Pos != nil {
			pt = *m.Pos
		} else {
			t := float64(idx+1) / float64(len(k.Milestones)+1)
			if m.T != nil {
				t = *m.T
			}
			pt = SamplePolyline(k.Points, t)
		}
		if pt.DistanceSq(worldPt) <= maxDistSq {
			return idx, true
		}
	}
	return 0, false
}

func hitAnchorPorts(doc *BoardDoc, lookup map[ElementID]Rect2, selection []ElementID, hovered *ElementID, worldPt Point2, portOffset, portRSq float64) (hitTarget, bool) {
	cands := make([]ElementID, 0, len(selection)+1)
	cands = append(cands, selection...)
	if hovered != nil {
		cands = append(cands, *hovered)
	}
	for _, candID := range cands {
		el := doc.Element(candID)
		if el == nil || !CanHostAnchorPort(el.Kind) {
			continue
		}
		rect, ok := lookup[el.ID]
		if !ok {
			continue
		}
		localPt := unrotatePoint(worldPt, rect.Center(), el.RotationDeg)
		for _, side := range AllAnchorSides {
			if AnchorPortPos(rect, side, portOffset).DistanceSq(localPt) <= portRSq {
				return hitTarget{Kind: hitAnchorPort, ID: el.ID, Side: side}, true
			}
		}
	}
	return hitTarget{}, false
}

func hitBodyElements(doc *BoardDoc, lookup map[ElementID]Rect2, worldPt Point2, strokeTol float64) (hitTarget, bool) {
	for i := len(doc.Elements) - 1; i >= 0; i-- {
		el := &doc.Elements[i]
		if el.IsContainer() {
			continue
		}
		switch k := el.Kind.(type) {
		case *ArrowElement:
			if geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup); ok && geom.DistanceToPoint(worldPt) <= math.Max(strokeTol, float64(k.StrokeWidth)*0.5+3.0) {
				return hitTarget{Kind: hitElement, ID: el.ID}, true
			}
		case *PathElement:
			pts := make([]Point2, len(k.Points))
			for j, p := range k.Points {
				pts[j] = p.Point2()
			}
			if distanceToPolyline(pts, worldPt) <= math.Max(strokeTol, float64(k.StrokeWidth)*0.75+2.0) {
				return hitTarget{Kind: hitElement, ID: el.ID}, true
			}
		case *TimelineElement:
			if len(k.Points) < 2 {
				continue
			}
			if idx, ok := hitTimelineMilestoneIdx(k, worldPt, 18.0*18.0); ok {
				return hitTarget{Kind: hitTimelineMilestone, ID: el.ID, Index: idx}, true
			}
			dense := make([]Point2, 41)
			for s := range 41 {
				dense[s] = SamplePolyline(k.Points, float64(s)/40.0)
			}
			if distanceToPolyline(dense, worldPt) <= strokeTol+6.0 {
				return hitTarget{Kind: hitElement, ID: el.ID}, true
			}
		default:
			if rect, ok := lookup[el.ID]; ok && rect.ContainsPoint(unrotatePoint(worldPt, rect.Center(), el.RotationDeg)) {
				return hitTarget{Kind: hitElement, ID: el.ID}, true
			}
		}
	}
	return hitTarget{}, false
}

// CanHostAnchorPort reports whether elements of kind expose N/E/S/W anchor ports.
func canHostAnchorPortImpl(kind ElementKind) bool {
	switch kind.(type) {
	case *ShapeElement, *TextElement, *ContainerElement, *TableElement, *ImageElement:
		return true
	default:
		return false
	}
}

// SnapAnchorEndpoint snaps worldPt to the nearest anchor port within worldRadius, or inside an element.
func snapAnchorEndpoint(doc *BoardDoc, lookup map[ElementID]Rect2, worldPt Point2, excludeID *ElementID, worldRadius float64) (AnchorSnapTarget, bool) {
	rSq := worldRadius * worldRadius
	bestFound := false
	var best AnchorSnapTarget
	bestDSq := math.Inf(1)

	for i := len(doc.Elements) - 1; i >= 0; i-- {
		el := &doc.Elements[i]
		if (excludeID != nil && el.ID == *excludeID) || !CanHostAnchorPort(el.Kind) {
			continue
		}
		rect, ok := lookup[el.ID]
		if !ok {
			continue
		}
		localPt := unrotatePoint(worldPt, rect.Center(), el.RotationDeg)
		for _, side := range AllAnchorSides {
			pLocal := anchorPoint(rect, side)
			pWorld := RotatePoint(pLocal, rect.Center(), el.RotationDeg)
			dSq := pLocal.DistanceSq(localPt)
			if dSq <= rSq && (!bestFound || dSq < bestDSq) {
				bestFound = true
				best = AnchorSnapTarget{ID: el.ID, Side: side, Point: pWorld}
				bestDSq = dSq
			}
		}
		if rect.ContainsPoint(localPt) && !bestFound {
			bestSide := AnchorE
			sideDist := math.Inf(1)
			for _, side := range AllAnchorSides {
				d := anchorPoint(rect, side).DistanceSq(localPt)
				if d < sideDist {
					sideDist = d
					bestSide = side
				}
			}
			pWorld := RotatePoint(anchorPoint(rect, bestSide), rect.Center(), el.RotationDeg)
			return AnchorSnapTarget{ID: el.ID, Side: bestSide, Point: pWorld}, true
		}
	}
	return best, bestFound
}

// MarqueeMode selects directional marquee containment vs intersection behavior.
type marqueeMode uint8

const (
	marqueeContained marqueeMode = iota
	marqueeIntersects
)

// MarqueeSelect selects non-container elements using L->R containment or R->L intersection.
func marqueeSelect(doc *BoardDoc, spatial *SpatialIndex, lookup map[ElementID]Rect2, start, end Point2) []ElementID {
	boxRect := Rect2FromCorners(start, end)
	mode := marqueeContained
	if end.X < start.X {
		mode = marqueeIntersects
	}
	candidates := spatial.QueryRect(boxRect)
	var selected []ElementID
	for _, idx := range candidates {
		if idx < 0 || idx >= len(doc.Elements) {
			continue
		}
		el := &doc.Elements[idx]
		if el.IsContainer() {
			continue
		}
		var rect Rect2
		var hits bool
		if mode == marqueeContained {
			rect = el.BBox(lookup)
			hits = boxRect.ContainsRect(rect)
		} else {
			rect = el.VisualBBox(lookup)
			hits = boxRect.Intersects(rect)
		}
		if hits {
			selected = append(selected, el.ID)
		}
	}
	return selected
}

// ContainerAtPoint returns the topmost non-excluded container containing pt.
func containerAtPoint(doc *BoardDoc, lookup map[ElementID]Rect2, pt Point2, exclude map[ElementID]struct{}) (ElementID, bool) {
	for i := len(doc.Elements) - 1; i >= 0; i-- {
		el := &doc.Elements[i]
		if !el.IsContainer() {
			continue
		}
		if _, skip := exclude[el.ID]; skip {
			continue
		}
		if r, ok := lookup[el.ID]; ok && r.ContainsPoint(pt) {
			return el.ID, true
		}
	}
	return "", false
}

// ExpandWithChildren appends direct children of any container listed in ids.
func expandWithChildren(doc *BoardDoc, ids []ElementID) []ElementID {
	set := make(map[ElementID]struct{}, len(ids))
	out := make([]ElementID, 0, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
		out = append(out, id)
	}
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.ParentID == nil {
			continue
		}
		if _, hasParent := set[*el.ParentID]; hasParent {
			if _, exists := set[el.ID]; !exists {
				set[el.ID] = struct{}{}
				out = append(out, el.ID)
			}
		}
	}
	return out
}

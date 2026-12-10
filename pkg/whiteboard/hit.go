package whiteboard

import "math"

// ResizeHandle8 identifies the 8 standard box resize handles.
type ResizeHandle8 uint8

const (
	HandleNw ResizeHandle8 = iota
	HandleN
	HandleNe
	HandleE
	HandleSe
	HandleS
	HandleSw
	HandleW
)

// AllResizeHandles lists all 8 resize handles in clockwise order from NW.
var AllResizeHandles = [8]ResizeHandle8{
	HandleNw, HandleN, HandleNe, HandleE, HandleSe, HandleS, HandleSw, HandleW,
}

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

// Opposite returns the diagonally or axially opposite handle.
func (h ResizeHandle8) Opposite() ResizeHandle8 {
	switch h {
	case HandleNw:
		return HandleSe
	case HandleN:
		return HandleS
	case HandleNe:
		return HandleSw
	case HandleE:
		return HandleW
	case HandleSe:
		return HandleNw
	case HandleS:
		return HandleN
	case HandleSw:
		return HandleNe
	case HandleW:
		return HandleE
	default:
		return HandleSe
	}
}

// OppositeAnchor returns the position of the opposite handle on r.
func (h ResizeHandle8) OppositeAnchor(r Rect2) Point2 {
	return h.Opposite().PositionOn(r)
}

// HitTargetKind identifies what the pointer hit on the canvas.
type HitTargetKind uint8

const (
	HitBackground HitTargetKind = iota
	HitRotateHandle
	HitResizeHandle
	HitAnchorPort
	HitArrowEndpoint
	HitArrowBend
	HitTimelineControl
	HitTimelineMilestone
	HitContainerHeader
	HitElement
)

// HitTarget describes the highest-priority interactive target under a world point.
type HitTarget struct {
	Kind    HitTargetKind
	ID      ElementID
	Handle  ResizeHandle8
	Side    AnchorSide
	IsStart bool
	Index   int
}

// HitConfig tunes pointer hit-test tolerances in screen pixels.
type HitConfig struct {
	Zoom              float64
	HandleRadiusPx    float64
	RotateOffsetPx    float64
	PortRadiusPx      float64
	PortOffsetPx      float64
	StrokeTolerancePx float64
	ShowPorts         bool
}

// DefaultHitConfig returns standard hit-testing tolerances at zoom 1.0.
func DefaultHitConfig() HitConfig {
	return HitConfig{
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
func RotateHandlePos(rect Rect2, rotationDeg, worldOffset float64) Point2 {
	topMid := Point2{X: rect.X + rect.W*0.5, Y: rect.Y - worldOffset}
	return RotatePoint(topMid, rect.Center(), rotationDeg)
}

// AnchorPortPos returns the outward-offset world position of an anchor connection port.
func AnchorPortPos(rect Rect2, side AnchorSide, worldOutwardOffset float64) Point2 {
	return AnchorPoint(rect, side).Offset(side.Normal().Scale(worldOutwardOffset))
}

// ContainerHeaderRect returns the clickable header band above/at the top of a container.
func ContainerHeaderRect(rect Rect2) Rect2 {
	return Rect2{X: rect.X, Y: rect.Y - 26.0, W: math.Min(rect.W, 280.0), H: 44.0}
}

// HitTest resolves the top-most interactive target at worldPt.
func HitTest(doc *BoardDoc, lookup map[ElementID]Rect2, selection []ElementID, hovered *ElementID, worldPt Point2, cfg HitConfig) HitTarget {
	zoom := math.Max(cfg.Zoom, 0.1)
	handleRSq := math.Pow(cfg.HandleRadiusPx/zoom, 2)
	portRSq := math.Pow(cfg.PortRadiusPx/zoom, 2)
	portOffset := cfg.PortOffsetPx / zoom
	rotateOffset := cfg.RotateOffsetPx / zoom
	strokeTol := cfg.StrokeTolerancePx / zoom

	// 1. Handles of single selected unlocked element.
	if len(selection) == 1 {
		if el := doc.Element(selection[0]); el != nil && !el.Locked {
			switch k := el.Kind.(type) {
			case *ArrowElement:
				if geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup); ok {
					if geom.Start.DistanceSq(worldPt) <= handleRSq*1.4 {
						return HitTarget{Kind: HitArrowEndpoint, ID: el.ID, IsStart: true}
					}
					if geom.End.DistanceSq(worldPt) <= handleRSq*1.4 {
						return HitTarget{Kind: HitArrowEndpoint, ID: el.ID, IsStart: false}
					}
					for idx, bend := range k.Bends {
						if bend.DistanceSq(worldPt) <= handleRSq*1.3 {
							return HitTarget{Kind: HitArrowBend, ID: el.ID, Index: idx}
						}
					}
				}
			case *TimelineElement:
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
					if pt.DistanceSq(worldPt) <= math.Max(handleRSq*2.0, 169.0) {
						return HitTarget{Kind: HitTimelineMilestone, ID: el.ID, Index: idx}
					}
				}
				for idx, p := range k.Points {
					if p.DistanceSq(worldPt) <= handleRSq*1.4 {
						return HitTarget{Kind: HitTimelineControl, ID: el.ID, Index: idx}
					}
				}
			default:
				if rect, ok := lookup[el.ID]; ok {
					if !el.IsContainer() {
						rotPos := RotateHandlePos(rect, el.RotationDeg, rotateOffset)
						if rotPos.DistanceSq(worldPt) <= handleRSq*1.3 {
							return HitTarget{Kind: HitRotateHandle, ID: el.ID}
						}
					}
					localPt := UnrotatePoint(worldPt, rect.Center(), el.RotationDeg)
					bestFound := false
					var bestHandle ResizeHandle8
					bestDSq := math.Inf(1)
					for _, h := range AllResizeHandles {
						dSq := h.PositionOn(rect).DistanceSq(localPt)
						if dSq <= handleRSq && (!bestFound || dSq < bestDSq) {
							bestFound = true
							bestHandle = h
							bestDSq = dSq
						}
					}
					if bestFound {
						return HitTarget{Kind: HitResizeHandle, ID: el.ID, Handle: bestHandle}
					}
				}
			}
		}
	}

	// 2. Connection anchor ports on selected or hovered shapes/cards.
	if cfg.ShowPorts {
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
			localPt := UnrotatePoint(worldPt, rect.Center(), el.RotationDeg)
			for _, side := range AllAnchorSides {
				if AnchorPortPos(rect, side, portOffset).DistanceSq(localPt) <= portRSq {
					return HitTarget{Kind: HitAnchorPort, ID: el.ID, Side: side}
				}
			}
		}
	}

	// 3. Non-container elements in reverse z-order.
	for i := len(doc.Elements) - 1; i >= 0; i-- {
		el := &doc.Elements[i]
		if el.IsContainer() {
			continue
		}
		switch k := el.Kind.(type) {
		case *ArrowElement:
			if geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup); ok {
				tol := math.Max(strokeTol, float64(k.StrokeWidth)*0.5+3.0)
				if geom.DistanceToPoint(worldPt) <= tol {
					return HitTarget{Kind: HitElement, ID: el.ID}
				}
			}
		case *PathElement:
			pts := make([]Point2, len(k.Points))
			for j, p := range k.Points {
				pts[j] = p.Point2()
			}
			tol := math.Max(strokeTol, float64(k.StrokeWidth)*0.75+2.0)
			if DistanceToPolyline(pts, worldPt) <= tol {
				return HitTarget{Kind: HitElement, ID: el.ID}
			}
		case *TimelineElement:
			if len(k.Points) >= 2 {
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
					if pt.DistanceSq(worldPt) <= 18.0*18.0 {
						return HitTarget{Kind: HitTimelineMilestone, ID: el.ID, Index: idx}
					}
				}
				dense := make([]Point2, 41)
				for s := 0; s <= 40; s++ {
					dense[s] = SamplePolyline(k.Points, float64(s)/40.0)
				}
				if DistanceToPolyline(dense, worldPt) <= strokeTol+6.0 {
					return HitTarget{Kind: HitElement, ID: el.ID}
				}
			}
		default:
			if rect, ok := lookup[el.ID]; ok {
				localPt := UnrotatePoint(worldPt, rect.Center(), el.RotationDeg)
				if rect.ContainsPoint(localPt) {
					return HitTarget{Kind: HitElement, ID: el.ID}
				}
			}
		}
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
		if ContainerHeaderRect(rect).ContainsPoint(worldPt) {
			return HitTarget{Kind: HitContainerHeader, ID: el.ID}
		}
		nearBorder := rect.Expand(borderTol*0.5).ContainsPoint(worldPt) && !rect.Expand(-borderTol).ContainsPoint(worldPt)
		if nearBorder {
			return HitTarget{Kind: HitElement, ID: el.ID}
		}
	}

	return HitTarget{Kind: HitBackground}
}

// CanHostAnchorPort reports whether elements of kind expose N/E/S/W anchor ports.
func CanHostAnchorPort(kind ElementKind) bool {
	switch kind.(type) {
	case *ShapeElement, *TextElement, *ContainerElement, *TableElement, *ImageElement:
		return true
	default:
		return false
	}
}

// AnchorSnapTarget holds a snapped element anchor port and its world coordinate.
type AnchorSnapTarget struct {
	ID    ElementID
	Side  AnchorSide
	Point Point2
}

// SnapAnchorEndpoint snaps worldPt to the nearest anchor port within worldRadius, or inside an element.
func SnapAnchorEndpoint(doc *BoardDoc, lookup map[ElementID]Rect2, worldPt Point2, excludeID *ElementID, worldRadius float64) (AnchorSnapTarget, bool) {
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
		localPt := UnrotatePoint(worldPt, rect.Center(), el.RotationDeg)
		for _, side := range AllAnchorSides {
			pLocal := AnchorPoint(rect, side)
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
				d := AnchorPoint(rect, side).DistanceSq(localPt)
				if d < sideDist {
					sideDist = d
					bestSide = side
				}
			}
			pWorld := RotatePoint(AnchorPoint(rect, bestSide), rect.Center(), el.RotationDeg)
			return AnchorSnapTarget{ID: el.ID, Side: bestSide, Point: pWorld}, true
		}
	}
	return best, bestFound
}

// MarqueeMode selects directional marquee containment vs intersection behavior.
type MarqueeMode uint8

const (
	MarqueeContained MarqueeMode = iota
	MarqueeIntersects
)

// MarqueeSelect selects non-container elements using L->R containment or R->L intersection.
func MarqueeSelect(doc *BoardDoc, spatial *SpatialIndex, lookup map[ElementID]Rect2, start, end Point2) []ElementID {
	boxRect := Rect2FromCorners(start, end)
	mode := MarqueeContained
	if end.X < start.X {
		mode = MarqueeIntersects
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
		if mode == MarqueeContained {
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
func ContainerAtPoint(doc *BoardDoc, lookup map[ElementID]Rect2, pt Point2, exclude map[ElementID]struct{}) (ElementID, bool) {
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
func ExpandWithChildren(doc *BoardDoc, ids []ElementID) []ElementID {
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

// PointNearPolylineSegment returns the first segment index within tol of pt.
func PointNearPolylineSegment(points []Point2, pt Point2, tol float64) (int, bool) {
	tolSq := tol * tol
	for i := 0; i+1 < len(points); i++ {
		if DistSqPointSegment(pt, points[i], points[i+1]) <= tolSq {
			return i, true
		}
	}
	return 0, false
}

package canvas

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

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
	handleR := cfg.HandleRadiusPx / zoom
	handleRSq := handleR * handleR
	portR := cfg.PortRadiusPx / zoom
	portRSq := portR * portR
	strokeTol := cfg.StrokeTolerancePx / zoom

	if target, ok := hitSelectedHandles(doc, lookup, selection, worldPt, handleRSq, cfg.RotateOffsetPx/zoom); ok {
		return target
	}
	if cfg.ShowPorts {
		if target, ok := hitAnchorPorts(doc, selection, hovered, lookup, worldPt, cfg.PortOffsetPx/zoom, portRSq); ok {
			return target
		}
	}
	if target, ok := hitNonContainerElements(doc, lookup, worldPt, strokeTol); ok {
		return target
	}
	if target, ok := hitContainerChrome(doc, lookup, worldPt, math.Max(8.0/zoom, 4.0)); ok {
		return target
	}
	return HitTarget{Kind: HitBackground}
}

func hitSelectedHandles(doc *BoardDoc, lookup map[ElementID]Rect2, selection []ElementID, worldPt Point2, handleRSq, rotateOffset float64) (HitTarget, bool) {
	if len(selection) != 1 {
		return HitTarget{}, false
	}
	el := doc.Element(selection[0])
	if el == nil || el.Locked {
		return HitTarget{}, false
	}
	switch k := el.Kind.(type) {
	case *ArrowElement:
		return hitArrowHandles(el.ID, k, lookup, worldPt, handleRSq)
	case *TimelineElement:
		return hitTimelineHandles(el.ID, k, worldPt, handleRSq)
	default:
		return hitShapeHandles(el, lookup, worldPt, handleRSq, rotateOffset)
	}
}

func hitArrowHandles(id ElementID, k *ArrowElement, lookup map[ElementID]Rect2, worldPt Point2, handleRSq float64) (HitTarget, bool) {
	geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup)
	if !ok {
		return HitTarget{}, false
	}
	if geom.Start.DistanceSq(worldPt) <= handleRSq*1.4 {
		return HitTarget{Kind: HitArrowEndpoint, ID: id, IsStart: true}, true
	}
	if geom.End.DistanceSq(worldPt) <= handleRSq*1.4 {
		return HitTarget{Kind: HitArrowEndpoint, ID: id, IsStart: false}, true
	}
	for idx, bend := range k.Bends {
		if bend.DistanceSq(worldPt) <= handleRSq*1.3 {
			return HitTarget{Kind: HitArrowBend, ID: id, Index: idx}, true
		}
	}
	return HitTarget{}, false
}

func timelineMilestonePoint(k *TimelineElement, idx int) Point2 {
	m := k.Milestones[idx]
	if m.Pos != nil {
		return *m.Pos
	}
	t := float64(idx+1) / float64(len(k.Milestones)+1)
	if m.T != nil {
		t = *m.T
	}
	return SamplePolyline(k.Points, t)
}

func hitTimelineHandles(id ElementID, k *TimelineElement, worldPt Point2, handleRSq float64) (HitTarget, bool) {
	msq := math.Max(handleRSq*2.0, 169.0)
	for idx := range k.Milestones {
		if timelineMilestonePoint(k, idx).DistanceSq(worldPt) <= msq {
			return HitTarget{Kind: HitTimelineMilestone, ID: id, Index: idx}, true
		}
	}
	for idx, p := range k.Points {
		if p.DistanceSq(worldPt) <= handleRSq*1.4 {
			return HitTarget{Kind: HitTimelineControl, ID: id, Index: idx}, true
		}
	}
	return HitTarget{}, false
}

func hitShapeHandles(el *ElementRecord, lookup map[ElementID]Rect2, worldPt Point2, handleRSq, rotateOffset float64) (HitTarget, bool) {
	rect, ok := lookup[el.ID]
	if !ok {
		return HitTarget{}, false
	}
	if !el.IsContainer() {
		rotPos := RotateHandlePos(rect, el.RotationDeg, rotateOffset)
		if rotPos.DistanceSq(worldPt) <= handleRSq*1.3 {
			return HitTarget{Kind: HitRotateHandle, ID: el.ID}, true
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
		return HitTarget{Kind: HitResizeHandle, ID: el.ID, Handle: bestHandle}, true
	}
	return HitTarget{}, false
}

func hitAnchorPorts(doc *BoardDoc, selection []ElementID, hovered *ElementID, lookup map[ElementID]Rect2, worldPt Point2, portOffset, portRSq float64) (HitTarget, bool) {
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
				return HitTarget{Kind: HitAnchorPort, ID: el.ID, Side: side}, true
			}
		}
	}
	return HitTarget{}, false
}

func hitNonContainerElements(doc *BoardDoc, lookup map[ElementID]Rect2, worldPt Point2, strokeTol float64) (HitTarget, bool) {
	for i := len(doc.Elements) - 1; i >= 0; i-- {
		el := &doc.Elements[i]
		if el.IsContainer() {
			continue
		}
		if hitNonContainerElement(el, lookup, worldPt, strokeTol) {
			return HitTarget{Kind: HitElement, ID: el.ID}, true
		}
		if target, ok := hitTimelineBody(el, worldPt, strokeTol); ok {
			return target, true
		}
	}
	return HitTarget{}, false
}

func hitNonContainerElement(el *ElementRecord, lookup map[ElementID]Rect2, worldPt Point2, strokeTol float64) bool {
	switch k := el.Kind.(type) {
	case *ArrowElement:
		geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup)
		return ok && geom.DistanceToPoint(worldPt) <= math.Max(strokeTol, float64(k.StrokeWidth)*0.5+3.0)
	case *PathElement:
		pts := make([]Point2, len(k.Points))
		for j, p := range k.Points {
			pts[j] = p.Point2()
		}
		tol := math.Max(strokeTol, float64(k.StrokeWidth)*0.75+2.0)
		return DistanceToPolyline(pts, worldPt) <= tol
	case *TimelineElement:
		return false
	default:
		rect, ok := lookup[el.ID]
		return ok && rect.ContainsPoint(UnrotatePoint(worldPt, rect.Center(), el.RotationDeg))
	}
}

func hitTimelineBody(el *ElementRecord, worldPt Point2, strokeTol float64) (HitTarget, bool) {
	k, isTimeline := el.Kind.(*TimelineElement)
	if !isTimeline || len(k.Points) < 2 {
		return HitTarget{}, false
	}
	for idx := range k.Milestones {
		if timelineMilestonePoint(k, idx).DistanceSq(worldPt) <= 18.0*18.0 {
			return HitTarget{Kind: HitTimelineMilestone, ID: el.ID, Index: idx}, true
		}
	}
	dense := make([]Point2, 41)
	for s := 0; s <= 40; s++ {
		dense[s] = SamplePolyline(k.Points, float64(s)/40.0)
	}
	if DistanceToPolyline(dense, worldPt) <= strokeTol+6.0 {
		return HitTarget{Kind: HitElement, ID: el.ID}, true
	}
	return HitTarget{}, false
}

func hitContainerChrome(doc *BoardDoc, lookup map[ElementID]Rect2, worldPt Point2, borderTol float64) (HitTarget, bool) {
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
			return HitTarget{Kind: HitContainerHeader, ID: el.ID}, true
		}
		if rect.Expand(borderTol*0.5).ContainsPoint(worldPt) && !rect.Expand(-borderTol).ContainsPoint(worldPt) {
			return HitTarget{Kind: HitElement, ID: el.ID}, true
		}
	}
	return HitTarget{}, false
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

// SnapAxis identifies the X (vertical line) or Y (horizontal line) alignment axis.
type SnapAxis uint8

const (
	SnapAxisX SnapAxis = iota
	SnapAxisY
)

// SnapGuideKind differentiates alignment lines from equal-spacing measurement guides.
type SnapGuideKind uint8

const (
	SnapGuideAlign SnapGuideKind = iota
	SnapGuideSpacing
)

// SnapGuide describes a visual snapping guide drawn during move/resize drags.
type SnapGuide struct {
	Kind       SnapGuideKind
	Axis       SnapAxis
	Coord      float64 // Align: snapped coordinate; Spacing: unused
	SpanMin    float64 // Align: min cross coordinate
	SpanMax    float64 // Align: max cross coordinate
	CrossCoord float64 // Spacing: cross axis coordinate
	Start      float64 // Spacing: gap start
	End        float64 // Spacing: gap end
	Gap        float64 // Spacing: rounded gap distance
}

// SnapConfig configures object and grid snapping behavior.
type SnapConfig struct {
	SnapToGrid     bool
	GridStep       float64
	SnapToObjects  bool
	ThresholdWorld float64
}

// DefaultSnapConfig returns the default snapping configuration.
func DefaultSnapConfig() SnapConfig {
	return SnapConfig{
		SnapToGrid:     false,
		GridStep:       24.0,
		SnapToObjects:  true,
		ThresholdWorld: 7.0,
	}
}

// SnapScalar rounds v to the nearest multiple of step.
func SnapScalar(v, step float64) float64 {
	if step <= 0 || !isFinite(v) {
		return v
	}
	return math.Round(v/step) * step
}

// ComputeMoveSnap computes a snap offset and visual guides for dragging movingIDs to proposedRect.
func ComputeMoveSnap(doc *BoardDoc, lookup map[ElementID]Rect2, movingIDs []ElementID, proposedRect Rect2, cfg SnapConfig) (Vec2, []SnapGuide) {
	moving := make(map[ElementID]struct{}, len(movingIDs))
	for _, id := range movingIDs {
		moving[id] = struct{}{}
	}
	dx, dy := 0.0, 0.0
	var guides []SnapGuide

	if cfg.SnapToObjects {
		type bestAlign struct {
			found   bool
			delta   float64
			coord   float64
			spanMin float64
			spanMax float64
		}
		var bestX, bestY bestAlign

		propXs := [3]float64{proposedRect.X, proposedRect.Center().X, proposedRect.Right()}
		propYs := [3]float64{proposedRect.Y, proposedRect.Center().Y, proposedRect.Bottom()}

		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, isMoving := moving[el.ID]; isMoving || el.IsArrow() {
				continue
			}
			other, ok := lookup[el.ID]
			if !ok {
				continue
			}
			otherXs := [3]float64{other.X, other.Center().X, other.Right()}
			otherYs := [3]float64{other.Y, other.Center().Y, other.Bottom()}

			for _, px := range propXs {
				for _, ox := range otherXs {
					delta := ox - px
					if math.Abs(delta) <= cfg.ThresholdWorld && (!bestX.found || math.Abs(delta) < math.Abs(bestX.delta)) {
						bestX = bestAlign{
							found:   true,
							delta:   delta,
							coord:   ox,
							spanMin: math.Min(proposedRect.Y, other.Y) - 16.0,
							spanMax: math.Max(proposedRect.Bottom(), other.Bottom()) + 16.0,
						}
					}
				}
			}
			for _, py := range propYs {
				for _, oy := range otherYs {
					delta := oy - py
					if math.Abs(delta) <= cfg.ThresholdWorld && (!bestY.found || math.Abs(delta) < math.Abs(bestY.delta)) {
						bestY = bestAlign{
							found:   true,
							delta:   delta,
							coord:   oy,
							spanMin: math.Min(proposedRect.X, other.X) - 16.0,
							spanMax: math.Max(proposedRect.Right(), other.Right()) + 16.0,
						}
					}
				}
			}
		}

		if bestX.found {
			dx = bestX.delta
			guides = append(guides, SnapGuide{
				Kind:    SnapGuideAlign,
				Axis:    SnapAxisX,
				Coord:   bestX.coord,
				SpanMin: bestX.spanMin,
				SpanMax: bestX.spanMax,
			})
		}
		if bestY.found {
			dy = bestY.delta
			guides = append(guides, SnapGuide{
				Kind:    SnapGuideAlign,
				Axis:    SnapAxisY,
				Coord:   bestY.coord,
				SpanMin: bestY.spanMin,
				SpanMax: bestY.spanMax,
			})
		}

		snappedRect := Rect2{X: proposedRect.X + dx, Y: proposedRect.Y + dy, W: proposedRect.W, H: proposedRect.H}
		detectSpacingGuides(doc, lookup, moving, snappedRect, &guides)
	}

	if cfg.SnapToGrid {
		if dx == 0 {
			dx = SnapScalar(proposedRect.X, cfg.GridStep) - proposedRect.X
		}
		if dy == 0 {
			dy = SnapScalar(proposedRect.Y, cfg.GridStep) - proposedRect.Y
		}
	}

	return Vec2{X: dx, Y: dy}, guides
}

func detectSpacingGuides(doc *BoardDoc, lookup map[ElementID]Rect2, moving map[ElementID]struct{}, snapped Rect2, guides *[]SnapGuide) {
	var horizOthers []Rect2
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if _, isMoving := moving[el.ID]; isMoving || el.IsArrow() || el.IsContainer() {
			continue
		}
		r, ok := lookup[el.ID]
		if !ok {
			continue
		}
		if r.Bottom() >= snapped.Y-20.0 && r.Y <= snapped.Bottom()+20.0 {
			horizOthers = append(horizOthers, r)
		}
	}
	slices.SortFunc(horizOthers, func(a, b Rect2) int { return cmp.Compare(a.X, b.X) })

	leftIdx := -1
	for i, horizOther := range slices.Backward(horizOthers) {
		if horizOther.Right() <= snapped.X+1.0 {
			leftIdx = i
			break
		}
	}
	rightIdx := -1
	for i := 0; i < len(horizOthers); i++ {
		if horizOthers[i].X >= snapped.Right()-1.0 {
			rightIdx = i
			break
		}
	}

	if leftIdx >= 0 && rightIdx >= 0 {
		l := horizOthers[leftIdx]
		r := horizOthers[rightIdx]
		gapL := snapped.X - l.Right()
		gapR := r.X - snapped.Right()
		if gapL >= 4.0 && math.Abs(gapL-gapR) <= 4.0 {
			cy := snapped.Center().Y
			*guides = append(*guides,
				SnapGuide{Kind: SnapGuideSpacing, Axis: SnapAxisX, CrossCoord: cy, Start: l.Right(), End: snapped.X, Gap: math.Round(gapL)},
				SnapGuide{Kind: SnapGuideSpacing, Axis: SnapAxisX, CrossCoord: cy, Start: snapped.Right(), End: r.X, Gap: math.Round(gapR)},
			)
			return
		}
	}

	if leftIdx >= 1 {
		l2 := horizOthers[leftIdx-1]
		l1 := horizOthers[leftIdx]
		gapPrev := l1.X - l2.Right()
		gapCur := snapped.X - l1.Right()
		if gapPrev >= 4.0 && math.Abs(gapPrev-gapCur) <= 4.0 {
			cy := snapped.Center().Y
			*guides = append(*guides,
				SnapGuide{Kind: SnapGuideSpacing, Axis: SnapAxisX, CrossCoord: cy, Start: l2.Right(), End: l1.X, Gap: math.Round(gapPrev)},
				SnapGuide{Kind: SnapGuideSpacing, Axis: SnapAxisX, CrossCoord: cy, Start: l1.Right(), End: snapped.X, Gap: math.Round(gapCur)},
			)
			return
		}
	}

	if rightIdx >= 0 && rightIdx+1 < len(horizOthers) {
		r1 := horizOthers[rightIdx]
		r2 := horizOthers[rightIdx+1]
		gapCur := r1.X - snapped.Right()
		gapNext := r2.X - r1.Right()
		if gapNext >= 4.0 && math.Abs(gapCur-gapNext) <= 4.0 {
			cy := snapped.Center().Y
			*guides = append(*guides,
				SnapGuide{Kind: SnapGuideSpacing, Axis: SnapAxisX, CrossCoord: cy, Start: snapped.Right(), End: r1.X, Gap: math.Round(gapCur)},
				SnapGuide{Kind: SnapGuideSpacing, Axis: SnapAxisX, CrossCoord: cy, Start: r1.Right(), End: r2.X, Gap: math.Round(gapNext)},
			)
		}
	}
}

// ComputeResizeSnap snaps the moving edge(s) of a resize operation against other objects or the grid.
func ComputeResizeSnap(doc *BoardDoc, lookup map[ElementID]Rect2, id ElementID, handle ResizeHandle8, proposed Rect2, cfg SnapConfig) (Rect2, []SnapGuide) {
	var guides []SnapGuide
	touchesLeft := handle == HandleNw || handle == HandleW || handle == HandleSw
	touchesRight := handle == HandleNe || handle == HandleE || handle == HandleSe
	touchesTop := handle == HandleNw || handle == HandleN || handle == HandleNe
	touchesBottom := handle == HandleSw || handle == HandleS || handle == HandleSe

	if cfg.SnapToObjects {
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if el.ID == id || el.IsArrow() {
				continue
			}
			other, ok := lookup[el.ID]
			if !ok {
				continue
			}
			if touchesLeft {
				for _, ox := range [2]float64{other.X, other.Right()} {
					if math.Abs(ox-proposed.X) <= cfg.ThresholdWorld {
						newW := math.Max(proposed.Right()-ox, 24.0)
						proposed.X = proposed.Right() - newW
						proposed.W = newW
						guides = append(guides, SnapGuide{
							Kind:    SnapGuideAlign,
							Axis:    SnapAxisX,
							Coord:   ox,
							SpanMin: math.Min(proposed.Y, other.Y),
							SpanMax: math.Max(proposed.Bottom(), other.Bottom()),
						})
						break
					}
				}
			} else if touchesRight {
				for _, ox := range [2]float64{other.X, other.Right()} {
					if math.Abs(ox-proposed.Right()) <= cfg.ThresholdWorld {
						proposed.W = math.Max(ox-proposed.X, 24.0)
						guides = append(guides, SnapGuide{
							Kind:    SnapGuideAlign,
							Axis:    SnapAxisX,
							Coord:   ox,
							SpanMin: math.Min(proposed.Y, other.Y),
							SpanMax: math.Max(proposed.Bottom(), other.Bottom()),
						})
						break
					}
				}
			}
			if touchesTop {
				for _, oy := range [2]float64{other.Y, other.Bottom()} {
					if math.Abs(oy-proposed.Y) <= cfg.ThresholdWorld {
						newH := math.Max(proposed.Bottom()-oy, 24.0)
						proposed.Y = proposed.Bottom() - newH
						proposed.H = newH
						guides = append(guides, SnapGuide{
							Kind:    SnapGuideAlign,
							Axis:    SnapAxisY,
							Coord:   oy,
							SpanMin: math.Min(proposed.X, other.X),
							SpanMax: math.Max(proposed.Right(), other.Right()),
						})
						break
					}
				}
			} else if touchesBottom {
				for _, oy := range [2]float64{other.Y, other.Bottom()} {
					if math.Abs(oy-proposed.Bottom()) <= cfg.ThresholdWorld {
						proposed.H = math.Max(oy-proposed.Y, 24.0)
						guides = append(guides, SnapGuide{
							Kind:    SnapGuideAlign,
							Axis:    SnapAxisY,
							Coord:   oy,
							SpanMin: math.Min(proposed.X, other.X),
							SpanMax: math.Max(proposed.Right(), other.Right()),
						})
						break
					}
				}
			}
		}
	}

	if cfg.SnapToGrid {
		if touchesRight {
			proposed.W = math.Max(SnapScalar(proposed.Right(), cfg.GridStep)-proposed.X, 24.0)
		}
		if touchesBottom {
			proposed.H = math.Max(SnapScalar(proposed.Bottom(), cfg.GridStep)-proposed.Y, 24.0)
		}
	}

	return proposed, guides
}

// AlignOp identifies a multi-selection alignment operation.
type AlignOp uint8

const (
	AlignLeft AlignOp = iota
	AlignCenterH
	AlignRight
	AlignTop
	AlignCenterV
	AlignBottom
)

// DistributeAxis identifies horizontal or vertical equal-gap distribution.
type DistributeAxis uint8

const (
	DistributeHorizontal DistributeAxis = iota
	DistributeVertical
)

// MoveDelta pairs an element ID with a world-space translation delta.
type MoveDelta struct {
	ID    ElementID
	Delta Vec2
}

// ComputeAlignDeltas computes per-element deltas to align unlocked elements in ids.
func ComputeAlignDeltas(doc *BoardDoc, ids []ElementID, op AlignOp) []MoveDelta {
	if len(ids) < 2 {
		return nil
	}
	lookup := doc.RectLookup()
	type item struct {
		id   ElementID
		rect Rect2
	}
	rects := make([]item, 0, len(ids))
	for _, id := range ids {
		el := doc.Element(id)
		if el == nil || el.Locked {
			continue
		}
		if r, ok := lookup[el.ID]; ok {
			rects = append(rects, item{id: el.ID, rect: r})
		}
	}
	if len(rects) < 2 {
		return nil
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxR, maxB := math.Inf(-1), math.Inf(-1)
	for _, it := range rects {
		minX = math.Min(minX, it.rect.X)
		maxR = math.Max(maxR, it.rect.Right())
		minY = math.Min(minY, it.rect.Y)
		maxB = math.Max(maxB, it.rect.Bottom())
	}
	midX := (minX + maxR) * 0.5
	midY := (minY + maxB) * 0.5

	out := make([]MoveDelta, len(rects))
	for i, it := range rects {
		var d Vec2
		switch op {
		case AlignLeft:
			d = Vec2{X: minX - it.rect.X}
		case AlignCenterH:
			d = Vec2{X: midX - it.rect.Center().X}
		case AlignRight:
			d = Vec2{X: maxR - it.rect.Right()}
		case AlignTop:
			d = Vec2{Y: minY - it.rect.Y}
		case AlignCenterV:
			d = Vec2{Y: midY - it.rect.Center().Y}
		case AlignBottom:
			d = Vec2{Y: maxB - it.rect.Bottom()}
		}
		out[i] = MoveDelta{ID: it.id, Delta: d}
	}
	return out
}

// ComputeDistributeDeltas computes per-element deltas to evenly space 3+ unlocked elements.
func ComputeDistributeDeltas(doc *BoardDoc, ids []ElementID, axis DistributeAxis) []MoveDelta {
	if len(ids) < 3 {
		return nil
	}
	lookup := doc.RectLookup()
	type item struct {
		id   ElementID
		rect Rect2
	}
	items := make([]item, 0, len(ids))
	for _, id := range ids {
		el := doc.Element(id)
		if el == nil || el.Locked {
			continue
		}
		if r, ok := lookup[el.ID]; ok {
			items = append(items, item{id: el.ID, rect: r})
		}
	}
	if len(items) < 3 {
		return nil
	}

	out := make([]MoveDelta, len(items))
	if axis == DistributeHorizontal {
		slices.SortFunc(items, func(a, b item) int { return cmp.Compare(a.rect.X, b.rect.X) })
		startX := items[0].rect.X
		endRight := items[len(items)-1].rect.Right()
		totalW := 0.0
		for _, it := range items {
			totalW += it.rect.W
		}
		gap := ((endRight - startX) - totalW) / float64(len(items)-1)
		cursor := startX
		for i, it := range items {
			out[i] = MoveDelta{ID: it.id, Delta: Vec2{X: cursor - it.rect.X}}
			cursor += it.rect.W + gap
		}
		return out
	}

	slices.SortFunc(items, func(a, b item) int { return cmp.Compare(a.rect.Y, b.rect.Y) })
	startY := items[0].rect.Y
	endBottom := items[len(items)-1].rect.Bottom()
	totalH := 0.0
	for _, it := range items {
		totalH += it.rect.H
	}
	gap := ((endBottom - startY) - totalH) / float64(len(items)-1)
	cursor := startY
	for i, it := range items {
		out[i] = MoveDelta{ID: it.id, Delta: Vec2{Y: cursor - it.rect.Y}}
		cursor += it.rect.H + gap
	}
	return out
}

// ComputeTidyGridDeltas arranges 2+ unlocked non-arrow elements into a neat grid.
func ComputeTidyGridDeltas(doc *BoardDoc, ids []ElementID, gap float64) []MoveDelta {
	if len(ids) < 2 {
		return nil
	}
	lookup := doc.RectLookup()
	type item struct {
		id   ElementID
		rect Rect2
	}
	items := make([]item, 0, len(ids))
	for _, id := range ids {
		el := doc.Element(id)
		if el == nil || el.Locked || el.IsArrow() {
			continue
		}
		if r, ok := lookup[el.ID]; ok {
			items = append(items, item{id: el.ID, rect: r})
		}
	}
	if len(items) < 2 {
		return nil
	}

	slices.SortFunc(items, func(a, b item) int {
		return cmp.Or(cmp.Compare(a.rect.Y, b.rect.Y), cmp.Compare(a.rect.X, b.rect.X))
	})
	cols := int(math.Max(math.Ceil(math.Sqrt(float64(len(items)))), 1.0))
	originX, originY := math.Inf(1), math.Inf(1)
	cellW, cellH := 0.0, 0.0
	for _, it := range items {
		originX = math.Min(originX, it.rect.X)
		originY = math.Min(originY, it.rect.Y)
		cellW = math.Max(cellW, it.rect.W)
		cellH = math.Max(cellH, it.rect.H)
	}

	out := make([]MoveDelta, len(items))
	for idx, it := range items {
		col := idx % cols
		row := idx / cols
		targetX := originX + float64(col)*(cellW+gap)
		targetY := originY + float64(row)*(cellH+gap)
		out[idx] = MoveDelta{ID: it.id, Delta: Vec2{X: targetX - it.rect.X, Y: targetY - it.rect.Y}}
	}
	return out
}

// NudgeStep returns 10.0 when shift is held, or 1.0 otherwise.
func NudgeStep(shift bool) float64 {
	if shift {
		return 10.0
	}
	return 1.0
}

// RoundPoint rounds both coordinates of pt to the nearest integer.
func RoundPoint(pt Point2) Point2 {
	return Point2{X: math.Round(pt.X), Y: math.Round(pt.Y)}
}

const (
	spatialCellSize           = 256.0
	spatialMaxCellsPerElement = int64(1024)
	spatialMaxQueryCells      = int64(4096)
)

type gridCellKey struct {
	x int32
	y int32
}

// SpatialIndex accelerates viewport culling and point/rectangle queries over BoardDoc elements.
type SpatialIndex struct {
	cells    map[gridCellKey][]int
	overflow []int
	rects    []Rect2
}

// BuildSpatialIndex constructs a uniform-grid SpatialIndex for doc.
func BuildSpatialIndex(doc *BoardDoc) SpatialIndex {
	lookup := doc.RectLookup()
	cells := make(map[gridCellKey][]int)
	var overflow []int
	rects := make([]Rect2, 0, len(doc.Elements))
	for idx := range doc.Elements {
		r := doc.Elements[idx].VisualBBox(lookup)
		rects = append(rects, r)
		gx0, gy0, gx1, gy1, ok := boundedCellRange(r, spatialMaxCellsPerElement)
		if !ok {
			if rectIsFinite(r) {
				overflow = append(overflow, idx)
			}
			continue
		}
		for gx := gx0; gx <= gx1; gx++ {
			for gy := gy0; gy <= gy1; gy++ {
				key := gridCellKey{x: gx, y: gy}
				cells[key] = append(cells[key], idx)
			}
		}
	}
	return SpatialIndex{
		cells:    cells,
		overflow: overflow,
		rects:    rects,
	}
}

// RectOf returns the cached visual bounding box for element index idx.
func (s *SpatialIndex) RectOf(idx int) (Rect2, bool) {
	if idx < 0 || idx >= len(s.rects) {
		return ZeroRect, false
	}
	return s.rects[idx], true
}

// QueryRect returns sorted element indices whose visual bbox intersects worldRect.
func (s *SpatialIndex) QueryRect(worldRect Rect2) []int {
	if !rectIsFinite(worldRect) {
		return nil
	}
	gx0, gy0, gx1, gy1, ok := boundedCellRange(worldRect, spatialMaxQueryCells)
	if !ok {
		var out []int
		for idx, r := range s.rects {
			if r.Intersects(worldRect) {
				out = append(out, idx)
			}
		}
		return out
	}
	seen := make(map[int]struct{})
	for _, idx := range s.overflow {
		if idx >= 0 && idx < len(s.rects) && s.rects[idx].Intersects(worldRect) {
			seen[idx] = struct{}{}
		}
	}
	for gx := gx0; gx <= gx1; gx++ {
		for gy := gy0; gy <= gy1; gy++ {
			for _, idx := range s.cells[gridCellKey{x: gx, y: gy}] {
				if idx >= 0 && idx < len(s.rects) && s.rects[idx].Intersects(worldRect) {
					seen[idx] = struct{}{}
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(seen))
}

// QueryPoint returns sorted element indices intersecting the square of half-size radius around pt.
func (s *SpatialIndex) QueryPoint(pt Point2, radius float64) []int {
	return s.QueryRect(Rect2{X: pt.X - radius, Y: pt.Y - radius, W: radius * 2.0, H: radius * 2.0})
}

// VisibleElementIDs returns element IDs overlapping worldRect expanded by margin.
func (s *SpatialIndex) VisibleElementIDs(doc *BoardDoc, worldRect Rect2, margin float64) []ElementID {
	idxs := s.QueryRect(worldRect.Expand(margin))
	if len(idxs) == 0 {
		return nil
	}
	out := make([]ElementID, 0, len(idxs))
	for _, idx := range idxs {
		if idx >= 0 && idx < len(doc.Elements) {
			out = append(out, doc.Elements[idx].ID)
		}
	}
	return out
}

func rectIsFinite(r Rect2) bool {
	return isFinite(r.X) && isFinite(r.Y) && isFinite(r.W) && isFinite(r.H) && isFinite(r.Right()) && isFinite(r.Bottom())
}

func boundedCellRange(rect Rect2, maxCells int64) (gx0, gy0, gx1, gy1 int32, ok bool) {
	if !rectIsFinite(rect) {
		return 0, 0, 0, 0, false
	}
	fx0 := math.Floor(rect.X / spatialCellSize)
	fy0 := math.Floor(rect.Y / spatialCellSize)
	fx1 := math.Floor(rect.Right() / spatialCellSize)
	fy1 := math.Floor(rect.Bottom() / spatialCellSize)
	if fx0 < math.MinInt32 || fx1 > math.MaxInt32 || fy0 < math.MinInt32 || fy1 > math.MaxInt32 {
		return 0, 0, 0, 0, false
	}
	gx0 = int32(fx0)
	gy0 = int32(fy0)
	gx1 = int32(fx1)
	gy1 = int32(fy1)
	w := int64(gx1) - int64(gx0) + 1
	h := int64(gy1) - int64(gy0) + 1
	if w <= 0 || h <= 0 || w > maxCells/h {
		return 0, 0, 0, 0, false
	}
	return gx0, gy0, gx1, gy1, true
}

const (
	MinZoom = 0.1
	MaxZoom = 4.0
)

// Camera maps between screen pixels and infinite whiteboard world coordinates.
type Camera struct {
	PanX float64 `json:"panX"`
	PanY float64 `json:"panY"`
	Zoom float64 `json:"zoom"`
}

// DefaultCamera returns the default whiteboard camera clearing the top-left HUD band.
func DefaultCamera() Camera {
	return Camera{
		PanX: 36.0,
		PanY: 64.0,
		Zoom: 1.0,
	}
}

// ScreenToWorld converts screen coordinates to world coordinates.
func (c Camera) ScreenToWorld(pt Point2) Point2 {
	z := clampF64(c.Zoom, MinZoom, MaxZoom)
	return Point2{
		X: (pt.X - c.PanX) / z,
		Y: (pt.Y - c.PanY) / z,
	}
}

// WorldToScreen converts world coordinates to screen coordinates.
func (c Camera) WorldToScreen(pt Point2) Point2 {
	z := clampF64(c.Zoom, MinZoom, MaxZoom)
	return Point2{
		X: pt.X*z + c.PanX,
		Y: pt.Y*z + c.PanY,
	}
}

// ZoomAt multiplies zoom by factor while keeping screenPt fixed in world space.
func (c *Camera) ZoomAt(screenPt Point2, factor float64) {
	if !isFinite(factor) || factor <= 0 {
		return
	}
	worldBefore := c.ScreenToWorld(screenPt)
	c.Zoom = clampF64(c.Zoom*factor, MinZoom, MaxZoom)
	c.PanX = screenPt.X - worldBefore.X*c.Zoom
	c.PanY = screenPt.Y - worldBefore.Y*c.Zoom
}

// SetZoomCentered sets zoom to nextZoom anchored at the viewport center.
func (c *Camera) SetZoomCentered(viewportW, viewportH, nextZoom float64) {
	center := Point2{X: viewportW * 0.5, Y: viewportH * 0.5}
	factor := clampF64(nextZoom, MinZoom, MaxZoom) / math.Max(c.Zoom, MinZoom)
	c.ZoomAt(center, factor)
}

// VisibleWorldRect returns the world-space rectangle visible in a viewport of size (viewportW, viewportH).
func (c Camera) VisibleWorldRect(viewportW, viewportH float64) Rect2 {
	tl := c.ScreenToWorld(ZeroPoint)
	br := c.ScreenToWorld(Point2{X: math.Max(viewportW, 1.0), Y: math.Max(viewportH, 1.0)})
	return Rect2FromCorners(tl, br)
}

// FitBounds adjusts pan and zoom to center bounds inside the viewport with padding.
func (c *Camera) FitBounds(bounds Rect2, viewportW, viewportH, padding, maxZoom float64) {
	vw := math.Max(viewportW, 64.0)
	vh := math.Max(viewportH, 64.0)
	bw := math.Max(bounds.W, 40.0)
	bh := math.Max(bounds.H, 40.0)
	zx := math.Max(vw-padding*2.0, 40.0) / bw
	zy := math.Max(vh-padding*2.0, 40.0) / bh
	c.Zoom = clampF64(math.Min(math.Min(zx, zy), maxZoom), MinZoom, MaxZoom)
	center := bounds.Center()
	c.PanX = vw*0.5 - center.X*c.Zoom
	c.PanY = vh*0.5 - center.Y*c.Zoom
}

// CubicSegment is a 2D cubic Bezier curve segment.
type CubicSegment struct {
	P0 Point2
	C1 Point2
	C2 Point2
	P3 Point2
}

// Eval evaluates the cubic Bezier at t in [0, 1].
func (s CubicSegment) Eval(t float64) Point2 {
	t = clampF64(t, 0, 1)
	u := 1.0 - t
	uu := u * u
	tt := t * t
	uuu := uu * u
	ttt := tt * t
	return Point2{
		X: uuu*s.P0.X + 3.0*uu*t*s.C1.X + 3.0*u*tt*s.C2.X + ttt*s.P3.X,
		Y: uuu*s.P0.Y + 3.0*uu*t*s.C1.Y + 3.0*u*tt*s.C2.Y + ttt*s.P3.Y,
	}
}

// Tangent returns the first derivative vector at t in [0, 1].
func (s CubicSegment) Tangent(t float64) Vec2 {
	t = clampF64(t, 0, 1)
	u := 1.0 - t
	dx := 3.0*u*u*(s.C1.X-s.P0.X) + 6.0*u*t*(s.C2.X-s.C1.X) + 3.0*t*t*(s.P3.X-s.C2.X)
	dy := 3.0*u*u*(s.C1.Y-s.P0.Y) + 6.0*u*t*(s.C2.Y-s.C1.Y) + 3.0*t*t*(s.P3.Y-s.C2.Y)
	return Vec2{X: dx, Y: dy}
}

// Sample evaluates steps+1 points along the segment (minimum 4 steps).
func (s CubicSegment) Sample(steps int) []Point2 {
	count := max(steps, 4)
	out := make([]Point2, count+1)
	for i := 0; i <= count; i++ {
		out[i] = s.Eval(float64(i) / float64(count))
	}
	return out
}

// ApproxLength estimates the arc length of the cubic segment via 12-chord summation.
func (s CubicSegment) ApproxLength() float64 {
	pts := s.Sample(12)
	total := 0.0
	for i := 0; i+1 < len(pts); i++ {
		total += pts[i].Distance(pts[i+1])
	}
	return total
}

// SplitPrefix performs exact de Casteljau prefix subdivision for parameter t in [0, 1].
func (s CubicSegment) SplitPrefix(t float64) CubicSegment {
	t = clampF64(t, 0, 1)
	lerp := func(a, b Point2) Point2 {
		return Point2{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
	}
	p01 := lerp(s.P0, s.C1)
	p12 := lerp(s.C1, s.C2)
	p23 := lerp(s.C2, s.P3)
	p012 := lerp(p01, p12)
	p123 := lerp(p12, p23)
	p0123 := lerp(p012, p123)
	return CubicSegment{P0: s.P0, C1: p01, C2: p012, P3: p0123}
}

// CatmullRomCubics converts control points into a chain of Catmull-Rom cubic Bezier segments.
func CatmullRomCubics(points []Point2, tension float64) []CubicSegment {
	if len(points) < 2 {
		return nil
	}
	if len(points) == 2 {
		a, b := points[0], points[1]
		return []CubicSegment{{
			P0: a,
			C1: Point2{X: a.X + (b.X-a.X)/3.0, Y: a.Y + (b.Y-a.Y)/3.0},
			C2: Point2{X: a.X + (b.X-a.X)*2.0/3.0, Y: a.Y + (b.Y-a.Y)*2.0/3.0},
			P3: b,
		}}
	}
	factor := tension / 3.0
	segs := make([]CubicSegment, 0, len(points)-1)
	for i := 0; i < len(points)-1; i++ {
		i0 := max(i-1, 0)
		i3 := i + 2
		if i3 >= len(points) {
			i3 = len(points) - 1
		}
		p0 := points[i0]
		p1 := points[i]
		p2 := points[i+1]
		p3 := points[i3]
		c1 := Point2{X: p1.X + (p2.X-p0.X)*factor*0.5, Y: p1.Y + (p2.Y-p0.Y)*factor*0.5}
		c2 := Point2{X: p2.X - (p3.X-p1.X)*factor*0.5, Y: p2.Y - (p3.Y-p1.Y)*factor*0.5}
		segs = append(segs, CubicSegment{P0: p1, C1: c1, C2: c2, P3: p2})
	}
	return segs
}

// CubicsToSVGPath formats cubic segments as an SVG path "d" attribute.
func CubicsToSVGPath(segments []CubicSegment) string {
	if len(segments) == 0 {
		return ""
	}
	var b strings.Builder
	first := segments[0]
	fmt.Fprintf(&b, "M %g %g", math.Round(first.P0.X), math.Round(first.P0.Y))
	for _, seg := range segments {
		fmt.Fprintf(&b, " C %g %g %g %g %g %g",
			math.Round(seg.C1.X), math.Round(seg.C1.Y),
			math.Round(seg.C2.X), math.Round(seg.C2.Y),
			math.Round(seg.P3.X), math.Round(seg.P3.Y))
	}
	return b.String()
}

// SamplePolyline samples a Catmull-Rom spline (3+ pts) or polyline along normalized arc length t in [0, 1].
func SamplePolyline(points []Point2, t float64) Point2 {
	if len(points) == 0 {
		return ZeroPoint
	}
	if len(points) == 1 {
		return points[0]
	}
	var dense []Point2
	if len(points) >= 3 {
		segs := CatmullRomCubics(points, 0.5)
		dense = make([]Point2, 0, len(segs)*16+1)
		for i, seg := range segs {
			pts := seg.Sample(16)
			if i == 0 {
				dense = append(dense, pts...)
			} else {
				dense = append(dense, pts[1:]...)
			}
		}
	} else {
		dense = points
	}
	clamped := clampF64(t, 0, 1)
	lengths := make([]float64, len(dense)-1)
	total := 0.0
	for i := 0; i+1 < len(dense); i++ {
		l := dense[i].Distance(dense[i+1])
		lengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return dense[0]
	}
	target := clamped * total
	acc := 0.0
	for idx, l := range lengths {
		if acc+l >= target || idx == len(lengths)-1 {
			a, b := dense[idx], dense[idx+1]
			localT := 0.0
			if l > 1e-9 {
				localT = (target - acc) / l
			}
			return Point2{X: a.X + (b.X-a.X)*localT, Y: a.Y + (b.Y-a.Y)*localT}
		}
		acc += l
	}
	return dense[len(dense)-1]
}

// TrimPolyline progressively trims a polyline to normalized arc-length fraction t in [0, 1].

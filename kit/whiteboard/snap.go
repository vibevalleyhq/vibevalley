package whiteboard

import (
	"math"
	"slices"
	"sort"
)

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
	sort.Slice(horizOthers, func(i, j int) bool { return horizOthers[i].X < horizOthers[j].X })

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
		sort.Slice(items, func(i, j int) bool { return items[i].rect.X < items[j].rect.X })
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

	sort.Slice(items, func(i, j int) bool { return items[i].rect.Y < items[j].rect.Y })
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

	sort.Slice(items, func(i, j int) bool {
		if items[i].rect.Y != items[j].rect.Y {
			return items[i].rect.Y < items[j].rect.Y
		}
		return items[i].rect.X < items[j].rect.X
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

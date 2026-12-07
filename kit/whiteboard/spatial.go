package whiteboard

import (
	"math"
	"sort"
)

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
	out := make([]int, 0, len(seen))
	for idx := range seen {
		out = append(out, idx)
	}
	sort.Ints(out)
	return out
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

package canvas

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

func (el *ElementRecord) Translate(dx, dy float64) {
	switch k := el.Kind.(type) {
	case *TextElement:
		k.X += dx
		k.Y += dy
	case *ShapeElement:
		k.X += dx
		k.Y += dy
	case *ContainerElement:
		k.X += dx
		k.Y += dy
	case *StickerElement:
		k.X += dx
		k.Y += dy
	case *SVGElement:
		k.X += dx
		k.Y += dy
	case *ImageElement:
		k.X += dx
		k.Y += dy
	case *TableElement:
		k.X += dx
		k.Y += dy
	case *ClaimElement:
		k.X += dx
		k.Y += dy
	case *HTMLEmbedElement:
		k.X += dx
		k.Y += dy
	case *TimelineElement:
		k.X += dx
		k.Y += dy
		for i := range k.Points {
			k.Points[i].X += dx
			k.Points[i].Y += dy
		}
		for i := range k.Milestones {
			if k.Milestones[i].Pos != nil {
				k.Milestones[i].Pos.X += dx
				k.Milestones[i].Pos.Y += dy
			}
		}
	case *PathElement:
		for i := range k.Points {
			k.Points[i].X += dx
			k.Points[i].Y += dy
		}
	case *ArrowElement:
		if !k.From.Bound {
			k.From.Point.X += dx
			k.From.Point.Y += dy
		}
		if !k.To.Bound {
			k.To.Point.X += dx
			k.To.Point.Y += dy
		}
		for i := range k.Bends {
			k.Bends[i].X += dx
			k.Bends[i].Y += dy
		}
	}
}

// Rect returns the explicit rectangular bounds of el if it has one and all values are finite.
func (el *ElementRecord) Rect() (Rect2, bool) {
	var x, y, w, h float64
	switch k := el.Kind.(type) {
	case *TextElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ShapeElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ContainerElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *TimelineElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *StickerElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *SVGElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ImageElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *TableElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ClaimElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *HTMLEmbedElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	default:
		return ZeroRect, false
	}
	if isFinite(x) && isFinite(y) && isFinite(w) && isFinite(h) {
		return Rect2{X: x, Y: y, W: w, H: h}, true
	}
	return ZeroRect, false
}

func resolveEndpointPoint(ep ArrowEndpoint, lookup map[ElementID]Rect2) (Point2, bool) {
	if !ep.Bound {
		return ep.Point, true
	}
	r, ok := lookup[ep.ID]
	if !ok {
		return ZeroPoint, false
	}
	side := AnchorE
	if ep.Side != nil {
		side = *ep.Side
	}
	return AnchorPoint(r, side), true
}

// BoardViewport is the saved viewport pan and zoom stored in board.json.
type BoardViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// Viewport is an alias for BoardViewport.
type Viewport = BoardViewport

// DefaultBoardViewport returns the default viewport (0, 0, zoom 1).
func DefaultBoardViewport() BoardViewport {
	return BoardViewport{X: 0, Y: 0, Zoom: 1}
}

// BoardDoc is the complete in-memory whiteboard document IR.
type BoardDoc struct {
	Version   int64         `json:"version"`
	Theme     *string       `json:"theme,omitempty"`
	Viewport  BoardViewport `json:"viewport"`
	Meta      BoardMeta     `json:"meta"`
	Elements  []ElementRecord
	Presences []Presence
	Seq       int64       `json:"seq"`
	Extra     ExtraFields `json:"-"`
}

// DefaultBoardDoc constructs an empty BoardDoc with canonical defaults.
func DefaultBoardDoc() BoardDoc {
	theme := "warm"
	return BoardDoc{
		Version:  CanvasSchemaVersion,
		Theme:    &theme,
		Viewport: DefaultBoardViewport(),
		Meta: BoardMeta{
			Grid: GridArchitectural,
		},
	}
}

// NewBoardDoc creates a new empty board with the given title.
func NewBoardDoc(title string) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta.Title = title
	return doc
}

// Clone returns a deep copy of BoardDoc.
func (d *BoardDoc) Clone() BoardDoc {
	out := BoardDoc{
		Version:  d.Version,
		Theme:    cloneStrPtr(d.Theme),
		Viewport: d.Viewport,
		Meta:     d.Meta.Clone(),
		Seq:      d.Seq,
		Extra:    d.Extra.Clone(),
	}
	if d.Elements != nil {
		out.Elements = make([]ElementRecord, len(d.Elements))
		for i := range d.Elements {
			out.Elements[i] = d.Elements[i].Clone()
		}
	}
	if d.Presences != nil {
		out.Presences = make([]Presence, len(d.Presences))
		for i := range d.Presences {
			out.Presences[i] = d.Presences[i].Clone()
		}
	}
	return out
}

// RectLookup builds a map of non-arrow element bounding boxes for arrow routing and hit testing.
func (d *BoardDoc) RectLookup() map[ElementID]Rect2 {
	m := make(map[ElementID]Rect2, len(d.Elements))
	for i := range d.Elements {
		el := &d.Elements[i]
		if !el.IsArrow() {
			m[el.ID] = el.BBox(m)
		}
	}
	return m
}

// Element returns a pointer to the element with id, or nil if absent.
func (d *BoardDoc) Element(id ElementID) *ElementRecord {
	for i := range d.Elements {
		if d.Elements[i].ID == id {
			return &d.Elements[i]
		}
	}
	return nil
}

// ElementStr returns a pointer to the element with string id, or nil if absent.
func (d *BoardDoc) ElementStr(id string) *ElementRecord {
	return d.Element(ElementID(id))
}

// ContainsID reports whether an element with id exists on the board.
func (d *BoardDoc) ContainsID(id string) bool {
	return d.Element(ElementID(id)) != nil
}

// UpsertElement inserts el or replaces an existing element with the same ID.
func (d *BoardDoc) UpsertElement(el ElementRecord) {
	for i := range d.Elements {
		if d.Elements[i].ID == el.ID {
			d.Elements[i] = el
			return
		}
	}
	d.Elements = append(d.Elements, el)
}

// RemoveElement deletes and returns the element with id, if present.
func (d *BoardDoc) RemoveElement(id string) (ElementRecord, bool) {
	eid := ElementID(id)
	for i := range d.Elements {
		if d.Elements[i].ID == eid {
			removed := d.Elements[i]
			d.Elements = append(d.Elements[:i], d.Elements[i+1:]...)
			return removed, true
		}
	}
	return ElementRecord{}, false
}

// ElementRect returns the explicit rect of the named element.
func (d *BoardDoc) ElementRect(id string) (Rect2, bool) {
	el := d.Element(ElementID(id))
	if el == nil {
		return ZeroRect, false
	}
	return el.Rect()
}

// TopLevelRectEntry describes a top-level element rect for layout consumers.
type TopLevelRectEntry struct {
	ID          string
	IsContainer bool
	Rect        Rect2
}

// TopLevelRects returns all containers and unparented rectangular elements.
func (d *BoardDoc) TopLevelRects() []TopLevelRectEntry {
	var out []TopLevelRectEntry
	for i := range d.Elements {
		el := &d.Elements[i]
		isCont := el.IsContainer()
		if el.ParentID != nil && !isCont {
			continue
		}
		if r, ok := el.Rect(); ok {
			out = append(out, TopLevelRectEntry{
				ID:          string(el.ID),
				IsContainer: isCont,
				Rect:        r,
			})
		}
	}
	return out
}

// ChildRects returns the rects of elements parented to frameID.
func (d *BoardDoc) ChildRects(frameID string) []Rect2 {
	fid := ElementID(frameID)
	var out []Rect2
	for i := range d.Elements {
		el := &d.Elements[i]
		if el.ParentID != nil && *el.ParentID == fid {
			if r, ok := el.Rect(); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// ContainerCount returns the number of ContainerElement items on the board.
func (d *BoardDoc) ContainerCount() int {
	n := 0
	for i := range d.Elements {
		if d.Elements[i].IsContainer() {
			n++
		}
	}
	return n
}

// MatchElementIDs returns element IDs whose id, title, body, uri, sticker, or extra.name matches query.
func (d *BoardDoc) MatchElementIDs(query string) []string {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil
	}
	var out []string
	for i := range d.Elements {
		el := &d.Elements[i]
		if strings.Contains(strings.ToLower(string(el.ID)), needle) ||
			strings.Contains(strings.ToLower(el.DisplayTitle()), needle) {
			out = append(out, string(el.ID))
			continue
		}
		extraHit := false
		switch k := el.Kind.(type) {
		case *ShapeElement:
			extraHit = strings.Contains(strings.ToLower(k.Body), needle)
		case *ImageElement:
			extraHit = strings.Contains(strings.ToLower(k.URI), needle)
		case *StickerElement:
			extraHit = strings.Contains(strings.ToLower(k.Sticker), needle)
		}
		if !extraHit && el.Extra != nil {
			if rawName, ok := el.Extra["name"]; ok {
				var nameStr string
				if json.Unmarshal(rawName, &nameStr) == nil && strings.Contains(strings.ToLower(nameStr), needle) {
					extraHit = true
				}
			}
		}
		if extraHit {
			out = append(out, string(el.ID))
		}
	}
	return out
}

// SortByZ sorts elements stably by (z, id).
func (d *BoardDoc) SortByZ() {
	sort.Slice(d.Elements, func(i, j int) bool {
		if d.Elements[i].Z != d.Elements[j].Z {
			return d.Elements[i].Z < d.Elements[j].Z
		}
		return d.Elements[i].ID < d.Elements[j].ID
	})
}

// NextZ returns max(z) + 1 across elements (or 1 when empty).
func (d *BoardDoc) NextZ() int32 {
	var maxZ int32
	for i := range d.Elements {
		if d.Elements[i].Z > maxZ {
			maxZ = d.Elements[i].Z
		}
	}
	return maxZ + 1
}

// ContentBounds returns the union of visual bounding boxes of all non-empty elements.
func (d *BoardDoc) ContentBounds() (Rect2, bool) {
	if len(d.Elements) == 0 {
		return ZeroRect, false
	}
	lookup := d.RectLookup()
	var acc Rect2
	found := false
	for i := range d.Elements {
		r := d.Elements[i].VisualBBox(lookup)
		if r.W <= 0 && r.H <= 0 {
			continue
		}
		if !found {
			acc = r
			found = true
		} else {
			acc = acc.Union(r)
		}
	}
	return acc, found
}

// Small pointer/float helpers shared across the package.

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

//go:fix inline
func strPtr(s string) *string { return new(s) }

//go:fix inline
func f64Ptr(v float64) *float64 { return new(v) }

//go:fix inline
func f32Ptr(v float32) *float32 { return new(v) }

//go:fix inline
func boolPtr(v bool) *bool { return new(v) }

//go:fix inline
func i32Ptr(v int32) *int32 { return new(v) }

//go:fix inline
func i64Ptr(v int64) *int64 { return new(v) }

//go:fix inline
func fillPtr(f WbFill) *WbFill { return new(f) }

//go:fix inline
func sidePtr(s AnchorSide) *AnchorSide { return new(s) }

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIDPtr(p *ElementID) *ElementID {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneF32Ptr(p *float32) *float32 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneF64Ptr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneFillPtr(p *WbFill) *WbFill {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func strPtrEqual(a, b *string) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return a == nil || *a == *b
}

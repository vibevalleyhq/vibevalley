package canvas

import (
	"encoding/json"
	"math"
	"slices"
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
	return LiveAnchorPoint(ep, lookup)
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

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStrPtr(p *string) *string      { return clonePtr(p) }
func cloneIDPtr(p *ElementID) *ElementID { return clonePtr(p) }
func cloneF32Ptr(p *float32) *float32    { return clonePtr(p) }
func cloneF64Ptr(p *float64) *float64    { return clonePtr(p) }
func cloneFillPtr(p *WbFill) *WbFill     { return clonePtr(p) }

func strPtrEqual(a, b *string) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return a == nil || *a == *b
}

type StrokePoint struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Pressure float32 `json:"pressure"`
}

// NewStrokePoint constructs a StrokePoint.
func NewStrokePoint(x, y float64, pressure float32) StrokePoint {
	return StrokePoint{X: x, Y: y, Pressure: pressure}
}

// Point2 converts p to a 2D point.
func (p StrokePoint) Point2() Point2 { return Point2{X: p.X, Y: p.Y} }

// InkMode selects pen vs translucent highlighter stroke rendering.
type InkMode string

const (
	InkPen         InkMode = "pen"
	InkHighlighter InkMode = "highlighter"
)

// ElementKind is the sealed union interface implemented by all 12 element variants.
type ElementKind interface {
	elementKindMarker()
	KindName() string
	Clone() ElementKind
}

// TextElement represents title, subtitle, callout, or body text.
type TextElement struct {
	X         float64     `json:"x"`
	Y         float64     `json:"y"`
	W         float64     `json:"w"`
	H         float64     `json:"h"`
	Variant   TextVariant `json:"variant"`
	Label     string      `json:"label"`
	Highlight *string     `json:"highlight,omitempty"`
	Icon      *string     `json:"icon,omitempty"`
	Align     TextAlign   `json:"align"`
	FontSize  *float32    `json:"fontSize,omitempty"`
	Fill      *WbFill     `json:"fill,omitempty"`
	Color     *string     `json:"color,omitempty"`
}

func (*TextElement) elementKindMarker() {}
func (*TextElement) KindName() string   { return "text" }
func (t *TextElement) Clone() ElementKind {
	cp := *t
	cp.Highlight = cloneStrPtr(t.Highlight)
	cp.Icon = cloneStrPtr(t.Icon)
	cp.FontSize = cloneF32Ptr(t.FontSize)
	cp.Fill = cloneFillPtr(t.Fill)
	cp.Color = cloneStrPtr(t.Color)
	return &cp
}

// ShapeElement represents cards, stickies, rectangles, pills, diamonds, ellipses, triangles, and cylinders.
type ShapeElement struct {
	X            float64     `json:"x"`
	Y            float64     `json:"y"`
	W            float64     `json:"w"`
	H            float64     `json:"h"`
	Shape        ShapeKind   `json:"shape"`
	Title        string      `json:"title"`
	Body         string      `json:"body"`
	Fill         WbFill      `json:"fill"`
	Stroke       *string     `json:"stroke,omitempty"`
	StrokeStyle  StrokeStyle `json:"strokeStyle"`
	Category     *string     `json:"category,omitempty"`
	CornerRadius *float32    `json:"cornerRadius,omitempty"`
	Sticker      *string     `json:"sticker,omitempty"`
	StickerSVG   *string     `json:"stickerSvg,omitempty"`
	Badge        *string     `json:"badge,omitempty"`
	Align        TextAlign   `json:"align"`
}

func (*ShapeElement) elementKindMarker() {}
func (*ShapeElement) KindName() string   { return "shape" }
func (s *ShapeElement) Clone() ElementKind {
	cp := *s
	cp.Stroke = cloneStrPtr(s.Stroke)
	cp.CornerRadius = cloneF32Ptr(s.CornerRadius)
	cp.Sticker = cloneStrPtr(s.Sticker)
	cp.StickerSVG = cloneStrPtr(s.StickerSVG)
	cp.Badge = cloneStrPtr(s.Badge)
	return &cp
}

// ContainerElement represents a collapsible grouping frame/section.
type ContainerElement struct {
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
	Title     string  `json:"title"`
	Fill      WbFill  `json:"fill"`
	Stroke    *string `json:"stroke,omitempty"`
	Collapsed bool    `json:"collapsed"`
}

func (*ContainerElement) elementKindMarker() {}
func (*ContainerElement) KindName() string   { return "container" }
func (c *ContainerElement) Clone() ElementKind {
	cp := *c
	cp.Stroke = cloneStrPtr(c.Stroke)
	return &cp
}

// TimelineElement represents a curved gradient ribbon with milestones.
type TimelineElement struct {
	X          float64             `json:"x"`
	Y          float64             `json:"y"`
	W          float64             `json:"w"`
	H          float64             `json:"h"`
	Fill       WbFill              `json:"fill"`
	Points     []Point2            `json:"points"`
	Milestones []TimelineMilestone `json:"milestones"`
}

func (*TimelineElement) elementKindMarker() {}
func (*TimelineElement) KindName() string   { return "timeline" }
func (t *TimelineElement) Clone() ElementKind {
	cp := *t
	if t.Points != nil {
		cp.Points = append([]Point2(nil), t.Points...)
	}
	if t.Milestones != nil {
		cp.Milestones = make([]TimelineMilestone, len(t.Milestones))
		for i, m := range t.Milestones {
			cp.Milestones[i] = m.Clone()
		}
	}
	return &cp
}

// ArrowElement represents a connector between two bound or free endpoints.
type ArrowElement struct {
	From        ArrowEndpoint `json:"from"`
	To          ArrowEndpoint `json:"to"`
	Bends       []Point2      `json:"bends,omitempty"`
	Curve       ArrowCurve    `json:"curve"`
	Style       StrokeStyle   `json:"style"`
	StartHead   ArrowHead     `json:"startHead"`
	EndHead     ArrowHead     `json:"endHead"`
	Stroke      *string       `json:"stroke,omitempty"`
	StrokeWidth float32       `json:"strokeWidth"`
	Label       *string       `json:"label,omitempty"`
}

func (*ArrowElement) elementKindMarker() {}
func (*ArrowElement) KindName() string   { return "arrow" }
func (a *ArrowElement) Clone() ElementKind {
	cp := *a
	cp.From = a.From.Clone()
	cp.To = a.To.Clone()
	if a.Bends != nil {
		cp.Bends = append([]Point2(nil), a.Bends...)
	}
	cp.Stroke = cloneStrPtr(a.Stroke)
	cp.Label = cloneStrPtr(a.Label)
	return &cp
}

// PathElement represents a freehand pressure-sensitive ink stroke.
type PathElement struct {
	Points      []StrokePoint `json:"points"`
	Stroke      string        `json:"stroke"`
	StrokeWidth float32       `json:"strokeWidth"`
	Mode        InkMode       `json:"mode"`
}

func (*PathElement) elementKindMarker() {}
func (*PathElement) KindName() string   { return "path" }
func (p *PathElement) Clone() ElementKind {
	cp := *p
	if p.Points != nil {
		cp.Points = append([]StrokePoint(nil), p.Points...)
	}
	return &cp
}

// StickerElement represents a standalone vector sticker.
type StickerElement struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Sticker string  `json:"sticker"`
	SVG     *string `json:"svg,omitempty"`
	Label   *string `json:"label,omitempty"`
}

func (*StickerElement) elementKindMarker() {}
func (*StickerElement) KindName() string   { return "sticker" }
func (s *StickerElement) Clone() ElementKind {
	cp := *s
	cp.SVG = cloneStrPtr(s.SVG)
	cp.Label = cloneStrPtr(s.Label)
	return &cp
}

// SVGElement represents an inline custom SVG graphic.
type SVGElement struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	SVG   string  `json:"svg"`
	Label *string `json:"label,omitempty"`
}

func (*SVGElement) elementKindMarker() {}
func (*SVGElement) KindName() string   { return "svg" }
func (s *SVGElement) Clone() ElementKind {
	cp := *s
	cp.Label = cloneStrPtr(s.Label)
	return &cp
}

// ImageElement represents an attached or external image card.
type ImageElement struct {
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	W            float64 `json:"w"`
	H            float64 `json:"h"`
	AttachmentID *string `json:"attachmentId,omitempty"`
	URI          string  `json:"uri"`
	Alt          *string `json:"alt,omitempty"`
	Crop         *Rect2  `json:"crop,omitempty"`
}

func (*ImageElement) elementKindMarker() {}
func (*ImageElement) KindName() string   { return "image" }
func (im *ImageElement) Clone() ElementKind {
	cp := *im
	cp.AttachmentID = cloneStrPtr(im.AttachmentID)
	cp.Alt = cloneStrPtr(im.Alt)
	if im.Crop != nil {
		r := *im.Crop
		cp.Crop = &r
	}
	return &cp
}

// TableElement represents a structured tabular grid on the board.
type TableElement struct {
	X       float64    `json:"x"`
	Y       float64    `json:"y"`
	W       float64    `json:"w"`
	H       float64    `json:"h"`
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Fill    WbFill     `json:"fill"`
}

func (*TableElement) elementKindMarker() {}
func (*TableElement) KindName() string   { return "table" }
func (t *TableElement) Clone() ElementKind {
	cp := *t
	if t.Headers != nil {
		cp.Headers = append([]string(nil), t.Headers...)
	}
	if t.Rows != nil {
		cp.Rows = make([][]string, len(t.Rows))
		for i, row := range t.Rows {
			cp.Rows[i] = append([]string(nil), row...)
		}
	}
	return &cp
}

// ClaimElement marks a collaborator/agent active editing claim region.
type ClaimElement struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Label   string  `json:"label"`
	AgentID *string `json:"agentId,omitempty"`
	Status  *string `json:"status,omitempty"`
}

func (*ClaimElement) elementKindMarker() {}
func (*ClaimElement) KindName() string   { return "claim" }
func (c *ClaimElement) Clone() ElementKind {
	cp := *c
	cp.AgentID = cloneStrPtr(c.AgentID)
	cp.Status = cloneStrPtr(c.Status)
	return &cp
}

// HTMLEmbedElement represents an embedded HTML snippet card.
type HTMLEmbedElement struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	HTML  string  `json:"html"`
	Title *string `json:"title,omitempty"`
}

func (*HTMLEmbedElement) elementKindMarker() {}
func (*HTMLEmbedElement) KindName() string   { return "html" }
func (h *HTMLEmbedElement) Clone() ElementKind {
	cp := *h
	cp.Title = cloneStrPtr(h.Title)
	return &cp
}

// ElementRecord is a versioned, positioned element on a BoardDoc.
type ElementRecord struct {
	ID          ElementID   `json:"id"`
	Rev         int64       `json:"rev"`
	Z           int32       `json:"z"`
	Locked      bool        `json:"locked"`
	GroupID     *string     `json:"groupId,omitempty"`
	ParentID    *ElementID  `json:"parentId,omitempty"`
	RotationDeg float64     `json:"rotation"`
	Opacity     float32     `json:"opacity"`
	Kind        ElementKind `json:"-"`
	Extra       ExtraFields `json:"-"`
}

// NewElementRecord constructs an ElementRecord with default metadata.
func NewElementRecord(id ElementID, kind ElementKind) ElementRecord {
	return ElementRecord{
		ID:      id,
		Opacity: 1.0,
		Kind:    kind,
	}
}

// Clone returns a deep copy of ElementRecord.
func (el ElementRecord) Clone() ElementRecord {
	out := el
	out.GroupID = cloneStrPtr(el.GroupID)
	out.ParentID = cloneIDPtr(el.ParentID)
	if el.Kind != nil {
		out.Kind = el.Kind.Clone()
	}
	out.Extra = el.Extra.Clone()
	return out
}

// IsContainer reports whether el is a ContainerElement.
func (el *ElementRecord) IsContainer() bool {
	_, ok := el.Kind.(*ContainerElement)
	return ok
}

// IsArrow reports whether el is an ArrowElement.
func (el *ElementRecord) IsArrow() bool {
	_, ok := el.Kind.(*ArrowElement)
	return ok
}

// PrimaryLabel returns the display label used for accessibility and summaries.
func (el *ElementRecord) PrimaryLabel() string {
	switch k := el.Kind.(type) {
	case *TextElement:
		return k.Label
	case *ShapeElement:
		if k.Title != "" {
			return k.Title
		}
		return k.Body
	case *ContainerElement:
		return k.Title
	case *TimelineElement:
		if len(k.Milestones) > 0 {
			return k.Milestones[0].Label
		}
		return "Timeline"
	case *ArrowElement:
		if k.Label != nil {
			return *k.Label
		}
		return ""
	case *PathElement:
		return "Ink stroke"
	case *StickerElement:
		if k.Label != nil {
			return *k.Label
		}
		return k.Sticker
	case *SVGElement:
		if k.Label != nil {
			return *k.Label
		}
		return "SVG"
	case *ImageElement:
		if k.Alt != nil {
			return *k.Alt
		}
		return k.URI
	case *TableElement:
		if len(k.Headers) > 0 {
			return k.Headers[0]
		}
		return "Table"
	case *ClaimElement:
		return k.Label
	case *HTMLEmbedElement:
		if k.Title != nil {
			return *k.Title
		}
		return "Embed"
	default:
		return ""
	}
}

// DisplayTitle returns the trimmed human title or falls back to the element ID.
func (el *ElementRecord) DisplayTitle() string {
	var cand string
	switch k := el.Kind.(type) {
	case *ContainerElement:
		cand = k.Title
	case *ShapeElement:
		cand = k.Title
	case *TextElement:
		cand = k.Label
	case *ArrowElement:
		if k.Label != nil {
			cand = *k.Label
		}
	case *ImageElement:
		if k.Alt != nil {
			cand = *k.Alt
		}
	case *StickerElement:
		if k.Label != nil {
			cand = *k.Label
		}
	case *SVGElement:
		if k.Label != nil {
			cand = *k.Label
		}
	case *ClaimElement:
		cand = k.Label
	case *HTMLEmbedElement:
		if k.Title != nil {
			cand = *k.Title
		}
	case *TimelineElement:
		if len(k.Milestones) > 0 {
			cand = k.Milestones[0].Label
		}
	case *TableElement:
		if len(k.Headers) > 0 {
			cand = k.Headers[0]
		}
	case *PathElement:
		cand = ""
	}
	trimmed := strings.TrimSpace(cand)
	if trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(string(el.ID))
}

// BBox returns the axis-aligned unrotated bounding box of el.
func (el *ElementRecord) BBox(lookup map[ElementID]Rect2) Rect2 {
	switch k := el.Kind.(type) {
	case *TextElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ShapeElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ContainerElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *StickerElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *SVGElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ImageElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *TableElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ClaimElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *HTMLEmbedElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *TimelineElement:
		if len(k.Points) >= 2 {
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)
			for _, p := range k.Points {
				minX = math.Min(minX, p.X-36)
				minY = math.Min(minY, p.Y-24)
				maxX = math.Max(maxX, p.X+36)
				maxY = math.Max(maxY, p.Y+44)
			}
			return Rect2{X: minX, Y: minY, W: math.Max(maxX-minX, 40), H: math.Max(maxY-minY, 32)}
		}
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 80), H: math.Max(k.H, 32)}
	case *PathElement:
		if len(k.Points) == 0 {
			return ZeroRect
		}
		pad := math.Max(float64(k.StrokeWidth), 2.0)
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, p := range k.Points {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
		return Rect2{X: minX - pad, Y: minY - pad, W: (maxX - minX) + pad*2, H: (maxY - minY) + pad*2}
	case *ArrowElement:
		pts := make([]Point2, 0, len(k.Bends)+2)
		if p, ok := resolveEndpointPoint(k.From, lookup); ok {
			pts = append(pts, p)
		}
		pts = append(pts, k.Bends...)
		if p, ok := resolveEndpointPoint(k.To, lookup); ok {
			pts = append(pts, p)
		}
		if len(pts) == 0 {
			return ZeroRect
		}
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, p := range pts {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
		return Rect2{X: minX - 16, Y: minY - 16, W: math.Max(maxX-minX, 1) + 32, H: math.Max(maxY-minY, 1) + 32}
	default:
		return ZeroRect
	}
}

// VisualBBox returns the bounding box including overhanging stickers and rotation.
func (el *ElementRecord) VisualBBox(lookup map[ElementID]Rect2) Rect2 {
	rect := el.BBox(lookup)
	if sh, ok := el.Kind.(*ShapeElement); ok && (sh.Sticker != nil || sh.StickerSVG != nil) {
		rect = Rect2{X: rect.X, Y: rect.Y - 32, W: rect.W, H: rect.H + 32}
	}
	if math.Abs(el.RotationDeg) > 1e-4 && !el.IsArrow() {
		rect = RotatedBBox(rect, el.RotationDeg)
	}
	return rect
}

// SetBounds updates the element bounds, returning true if supported.
func (el *ElementRecord) SetBounds(rect Rect2) bool {
	w := math.Max(rect.W, 12.0)
	h := math.Max(rect.H, 12.0)
	switch k := el.Kind.(type) {
	case *TextElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ShapeElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ContainerElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *StickerElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *SVGElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ImageElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *TableElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ClaimElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *HTMLEmbedElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *TimelineElement:
		var old Rect2
		if len(k.Points) >= 2 {
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)
			for _, p := range k.Points {
				minX = math.Min(minX, p.X)
				minY = math.Min(minY, p.Y)
				maxX = math.Max(maxX, p.X)
				maxY = math.Max(maxY, p.Y)
			}
			old = Rect2{X: minX, Y: minY, W: math.Max(maxX-minX, 1), H: math.Max(maxY-minY, 1)}
		} else {
			old = Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 1), H: math.Max(k.H, 1)}
		}
		for i := range k.Points {
			k.Points[i].X = rect.X + ((k.Points[i].X-old.X)/old.W)*w
			k.Points[i].Y = rect.Y + ((k.Points[i].Y-old.Y)/old.H)*h
		}
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *PathElement:
		if len(k.Points) == 0 {
			return false
		}
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, p := range k.Points {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
		ow := math.Max(maxX-minX, 1.0)
		oh := math.Max(maxY-minY, 1.0)
		for i := range k.Points {
			k.Points[i].X = rect.X + ((k.Points[i].X-minX)/ow)*w
			k.Points[i].Y = rect.Y + ((k.Points[i].Y-minY)/oh)*h
		}
		return true
	case *ArrowElement:
		return false
	default:
		return false
	}
}

// Translate shifts el by (dx, dy) in world coordinates.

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
		for i := range 8 {
			a := float64(i) * (2.0 * math.Pi) / 8.0
			out[i] = Point2{X: c.X + math.Cos(a)*r, Y: c.Y + math.Sin(a)*r}
		}
		return out
	}

	count := len(points)
	leftPts := make([]Point2, 0, count+2)
	rightPts := make([]Point2, 0, count+2)

	denom := max(count-1, 1)

	for i := range count {
		p := points[i]
		prevIdx := max(i-1, 0)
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
	for _, rightPt := range slices.Backward(rightPts) {
		polygon = append(polygon, rightPt)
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

package canvas

import (
	"math"
	"strings"
)

// NewStrokePoint constructs a StrokePoint.
func newStrokePoint(x, y float64, pressure float32) StrokePoint {
	return StrokePoint{X: x, Y: y, Pressure: pressure}
}

// Point2 converts p to a 2D point.
func (p StrokePoint) Point2() Point2 { return Point2{X: p.X, Y: p.Y} }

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

func (*ContainerElement) elementKindMarker() {}
func (*ContainerElement) KindName() string   { return "container" }
func (c *ContainerElement) Clone() ElementKind {
	cp := *c
	cp.Stroke = cloneStrPtr(c.Stroke)
	return &cp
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

func (*PathElement) elementKindMarker() {}
func (*PathElement) KindName() string   { return "path" }
func (p *PathElement) Clone() ElementKind {
	cp := *p
	if p.Points != nil {
		cp.Points = append([]StrokePoint(nil), p.Points...)
	}
	return &cp
}

func (*StickerElement) elementKindMarker() {}
func (*StickerElement) KindName() string   { return "sticker" }
func (s *StickerElement) Clone() ElementKind {
	cp := *s
	cp.SVG = cloneStrPtr(s.SVG)
	cp.Label = cloneStrPtr(s.Label)
	return &cp
}

func (*SVGElement) elementKindMarker() {}
func (*SVGElement) KindName() string   { return "svg" }
func (s *SVGElement) Clone() ElementKind {
	cp := *s
	cp.Label = cloneStrPtr(s.Label)
	return &cp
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

func (*ClaimElement) elementKindMarker() {}
func (*ClaimElement) KindName() string   { return "claim" }
func (c *ClaimElement) Clone() ElementKind {
	cp := *c
	cp.AgentID = cloneStrPtr(c.AgentID)
	cp.Status = cloneStrPtr(c.Status)
	return &cp
}

func (*HTMLEmbedElement) elementKindMarker() {}
func (*HTMLEmbedElement) KindName() string   { return "html" }
func (h *HTMLEmbedElement) Clone() ElementKind {
	cp := *h
	cp.Title = cloneStrPtr(h.Title)
	return &cp
}

// NewElementRecord constructs an ElementRecord with default metadata.
func newElementRecordImpl(id ElementID, kind ElementKind) ElementRecord {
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
			return zeroRect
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
			return zeroRect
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
		return zeroRect
	}
}

// VisualBBox returns the bounding box including overhanging stickers and rotation.
func (el *ElementRecord) VisualBBox(lookup map[ElementID]Rect2) Rect2 {
	rect := el.BBox(lookup)
	if sh, ok := el.Kind.(*ShapeElement); ok && (sh.Sticker != nil || sh.StickerSVG != nil) {
		rect = Rect2{X: rect.X, Y: rect.Y - 32, W: rect.W, H: rect.H + 32}
	}
	if math.Abs(el.RotationDeg) > 1e-4 && !el.IsArrow() {
		rect = rotatedBBox(rect, el.RotationDeg)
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

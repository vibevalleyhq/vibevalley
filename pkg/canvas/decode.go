package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// DecodeBoardEntries decodes a list of store entries into a sorted BoardDoc.
func DecodeBoardEntries(entries []WhiteboardEntry, seq int64) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Seq = seq

	for i := range entries {
		entry := &entries[i]
		if entry.Value == nil {
			continue
		}
		raw := *entry.Value
		switch {
		case entry.Path == "board/meta":
			if meta, err := DecodeMeta(raw); err == nil {
				doc.Meta = meta
			}
		case strings.HasPrefix(entry.Path, "elements/"):
			pathID := strings.TrimPrefix(entry.Path, "elements/")
			if el, err := DecodeElement(pathID, entry.Rev, raw); err == nil {
				if el.Z == 0 {
					el.Z = int32(len(doc.Elements) + 1)
				}
				doc.Elements = append(doc.Elements, el)
			}
		case strings.HasPrefix(entry.Path, "presence/"):
			pathID := strings.TrimPrefix(entry.Path, "presence/")
			if p, err := DecodePresence(pathID, entry.Rev, raw); err == nil {
				doc.Presences = append(doc.Presences, p)
			}
		}
	}
	doc.SortByZ()
	return doc
}

// DecodeMeta parses board/meta JSON into BoardMeta.
func DecodeMeta(raw string) (BoardMeta, error) {
	var wire wireMeta
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return BoardMeta{}, &CodecError{Kind: "json", Msg: err.Error()}
	}
	grid := GridStyleFromRaw(wire.Grid)
	title := ""
	if wire.Title != nil {
		title = *wire.Title
	}
	return BoardMeta{
		Title:      title,
		Grid:       grid,
		Background: wire.Background,
	}, nil
}

func sanitizeViewport(raw *PresenceViewport) *PresenceViewport {
	if raw == nil {
		return nil
	}
	if !isFinite(raw.X) || !isFinite(raw.Y) || !isFinite(raw.W) || !isFinite(raw.H) || raw.W <= 1.0 || raw.H <= 1.0 {
		return nil
	}
	var zoom *float64
	if raw.Zoom != nil && isFinite(*raw.Zoom) && *raw.Zoom > 0 {
		v := *raw.Zoom
		zoom = &v
	}
	return &PresenceViewport{
		X:    raw.X,
		Y:    raw.Y,
		W:    raw.W,
		H:    raw.H,
		Zoom: zoom,
	}
}

func isValidHexColor(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "#") {
		return false
	}
	hex := trimmed[1:]
	if len(hex) != 3 && len(hex) != 6 && len(hex) != 8 {
		return false
	}
	for i := 0; i < len(hex); i++ {
		c := hex[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func presenceFromWire(fallbackID string, rev int64, wire WirePresence, defaultX, defaultY float64) (Presence, bool) {
	id := fallbackID
	if wire.ID != nil && strings.TrimSpace(*wire.ID) != "" {
		id = *wire.ID
	}
	if strings.TrimSpace(id) == "" {
		return Presence{}, false
	}
	name := id
	if wire.Name != nil && strings.TrimSpace(*wire.Name) != "" {
		name = *wire.Name
	}
	kind := PresenceKindCursor
	if wire.Kind != nil {
		kind = PresenceKindFromWire(*wire.Kind)
	}
	var rawX, rawY, rawW, rawH *float64
	if wire.X != nil && isFinite(*wire.X) {
		v := *wire.X
		rawX = &v
	}
	if wire.Y != nil && isFinite(*wire.Y) {
		v := *wire.Y
		rawY = &v
	}
	if wire.W != nil && isFinite(*wire.W) && *wire.W > 1.0 {
		v := *wire.W
		rawW = &v
	}
	if wire.H != nil && isFinite(*wire.H) && *wire.H > 1.0 {
		v := *wire.H
		rawH = &v
	}

	viewport := sanitizeViewport(wire.Viewport)
	if kind == PresenceKindViewport && viewport == nil && rawX != nil && rawY != nil && rawW != nil && rawH != nil {
		viewport = &PresenceViewport{X: *rawX, Y: *rawY, W: *rawW, H: *rawH}
	}

	var x, y float64
	if rawX != nil && rawY != nil {
		x, y = *rawX, *rawY
	} else if viewport != nil {
		c := viewport.Center()
		x, y = c.X, c.Y
		if rawX != nil {
			x = *rawX
		}
		if rawY != nil {
			y = *rawY
		}
	} else {
		x, y = defaultX, defaultY
		if rawX != nil {
			x = *rawX
		}
		if rawY != nil {
			y = *rawY
		}
	}

	hasCursor := (rawX != nil && rawY != nil) || (kind != PresenceKindViewport && viewport == nil)
	var customColor *string
	colorRaw := "coral"
	if wire.Color != nil {
		colorRaw = *wire.Color
		if isValidHexColor(*wire.Color) {
			c := strings.TrimSpace(*wire.Color)
			customColor = &c
		}
	}
	color := PresenceColorFromWire(colorRaw)

	var status *string
	if wire.Status != nil {
		if trimmed := strings.TrimSpace(*wire.Status); trimmed != "" {
			status = &trimmed
		}
	}
	selIDs := make([]ElementID, len(wire.SelectedIDs))
	for i, s := range wire.SelectedIDs {
		selIDs[i] = ElementID(s)
	}

	return Presence{
		ID:          id,
		Name:        name,
		Color:       color,
		CustomColor: customColor,
		Kind:        kind,
		X:           x,
		Y:           y,
		W:           rawW,
		H:           rawH,
		Status:      status,
		SelectedIDs: selIDs,
		Viewport:    viewport,
		UpdatedAt:   wire.UpdatedAt,
		HasCursor:   hasCursor,
		HideLabel:   wire.HideLabel,
		Rev:         rev,
	}, true
}

// DecodePresence decodes a single presence JSON string.
func DecodePresence(fallbackID string, rev int64, raw string) (Presence, error) {
	var wire WirePresence
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return Presence{}, &CodecError{Kind: "json", Msg: err.Error()}
	}
	p, ok := presenceFromWire(fallbackID, rev, wire, 0.0, 0.0)
	if !ok {
		return Presence{}, &CodecError{Kind: "missing_id", Msg: fallbackID}
	}
	return p, nil
}

// DecodePresencesWire normalizes and deduplicates live collaborator presences by ID (keeping newer UpdatedAt).
func DecodePresencesWire(items []WirePresence) []Presence {
	out := make([]Presence, 0, len(items))
	for _, wire := range items {
		p, ok := presenceFromWire("", 0, wire, 120.0, 120.0)
		if !ok {
			continue
		}
		replaced := false
		for i := range out {
			if out[i].ID == p.ID {
				incomingNewer := true
				if out[i].UpdatedAt != nil && p.UpdatedAt != nil {
					incomingNewer = *p.UpdatedAt >= *out[i].UpdatedAt
				}
				if incomingNewer {
					out[i] = p
				}
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, p)
		}
	}
	return out
}

// DecodePresencesJSON decodes a JSON array of live collaborator presences, deduplicating by ID.
func DecodePresencesJSON(raw string) []Presence {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var items []WirePresence
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	return DecodePresencesWire(items)
}

// MergeLivePresences merges live presence updates into doc.Presences, preserving SelectedIDs if omitted.
func MergeLivePresences(doc *BoardDoc, live []Presence) {
	for _, p := range live {
		merged := false
		for i := range doc.Presences {
			if doc.Presences[i].ID == p.ID {
				if len(p.SelectedIDs) == 0 && len(doc.Presences[i].SelectedIDs) > 0 {
					p.SelectedIDs = append([]ElementID(nil), doc.Presences[i].SelectedIDs...)
				}
				doc.Presences[i] = p
				merged = true
				break
			}
		}
		if !merged {
			doc.Presences = append(doc.Presences, p)
		}
	}
}

// DecodeElement decodes a JSON string into an ElementRecord.
func DecodeElement(fallbackID string, rev int64, raw string) (ElementRecord, error) {
	return DecodeElementRaw(fallbackID, rev, json.RawMessage(raw))
}

// DecodeElementRaw decodes raw JSON bytes into an ElementRecord, preserving unknown extra fields.
func DecodeElementRaw(fallbackID string, rev int64, raw json.RawMessage) (ElementRecord, error) {
	var wire wireElement
	if err := json.Unmarshal(raw, &wire); err != nil {
		return ElementRecord{}, &CodecError{Kind: "json", Msg: err.Error()}
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err == nil {
		var extra ExtraFields
		for k, v := range rawMap {
			if _, known := knownWireElementKeys[k]; !known {
				if extra == nil {
					extra = make(ExtraFields)
				}
				tv := bytes.TrimSpace(v)
				cp := make(json.RawMessage, len(tv))
				copy(cp, tv)
				extra[k] = cp
			}
		}
		wire.Extra = extra
	}
	return decodeWireElement(fallbackID, rev, &wire)
}

func firstNonNilStr(vals ...*string) string {
	for _, v := range vals {
		if v != nil {
			return *v
		}
	}
	return ""
}

func firstNonNilStrPtr(vals ...*string) *string {
	for _, v := range vals {
		if v != nil {
			cp := *v
			return &cp
		}
	}
	return nil
}

func f64Or(p *float64, fallback float64) float64 {
	if p != nil {
		return *p
	}
	return fallback
}

func f32Or(p *float32, fallback float32) float32 {
	if p != nil {
		return *p
	}
	return fallback
}

func decodeWireElement(fallbackID string, rev int64, wire *wireElement) (ElementRecord, error) {
	idStr := fallbackID
	if wire.ID != nil && *wire.ID != "" {
		idStr = *wire.ID
	}
	if idStr == "" {
		return ElementRecord{}, &CodecError{Kind: "missing_id", Msg: fallbackID}
	}

	align := ParseAlign(wire.Align)
	fill := FillDefault
	if wire.Fill != nil {
		fill = WbFillFromWire(*wire.Fill)
	}
	x := f64Or(wire.X, 80.0)
	y := f64Or(wire.Y, 80.0)
	w := f64Or(wire.W, 188.0)
	h := f64Or(wire.H, 92.0)
	rawStyle := wire.Style
	if rawStyle == nil {
		rawStyle = wire.StrokeStyle
	}
	strokeStyle := ParseStrokeStyle(rawStyle)
	typeKey := strings.ToLower(strings.TrimSpace(wire.KindName))

	var kind ElementKind
	switch typeKey {
	case "text", "callout":
		variant := ParseTextVariant(wire.Variant)
		if typeKey == "callout" {
			variant = TextCallout
		}
		defW := 420.0
		if variant == TextCallout {
			defW = 240.0
		}
		textAlign := TextAlignLeft
		if wire.Align != nil {
			textAlign = ParseAlign(wire.Align)
		}
		var optFill *WbFill
		if wire.Fill != nil {
			f := WbFillFromWire(*wire.Fill)
			optFill = &f
		}
		kind = &TextElement{
			X:         x,
			Y:         y,
			W:         f64Or(wire.W, defW),
			H:         f64Or(wire.H, 44.0),
			Variant:   variant,
			Label:     firstNonNilStr(wire.Label, wire.Text, wire.Title),
			Highlight: cloneStrPtr(wire.Highlight),
			Icon:      cloneStrPtr(wire.Icon),
			Align:     textAlign,
			FontSize:  cloneF32Ptr(wire.FontSize),
			Fill:      optFill,
			Color:     cloneStrPtr(wire.Color),
		}
	case "container", "frame", "group":
		cFill := FillSide
		if wire.Fill != nil {
			cFill = WbFillFromWire(*wire.Fill)
		}
		collapsed := wire.Collapsed != nil && *wire.Collapsed
		kind = &ContainerElement{
			X:         x,
			Y:         y,
			W:         f64Or(wire.W, 460.0),
			H:         f64Or(wire.H, 300.0),
			Title:     firstNonNilStr(wire.Title, wire.Label, wire.Text),
			Fill:      cFill,
			Stroke:    cloneStrPtr(wire.Stroke),
			Collapsed: collapsed,
		}
	case "timeline":
		tFill := FillPeach
		if wire.Fill != nil {
			tFill = WbFillFromWire(*wire.Fill)
		}
		pts := make([]Point2, len(wire.Points))
		for i, p := range wire.Points {
			pts[i] = Point2{X: p.X, Y: p.Y}
		}
		ms := make([]TimelineMilestone, len(wire.Milestones))
		for i, m := range wire.Milestones {
			mk := MilestoneMajor
			if m.Kind != nil && *m.Kind == "minor" {
				mk = MilestoneMinor
			}
			var pos *Point2
			if m.X != nil && m.Y != nil {
				pos = &Point2{X: *m.X, Y: *m.Y}
			}
			ms[i] = TimelineMilestone{
				T:       cloneF64Ptr(m.T),
				Pos:     pos,
				Label:   m.Label,
				Kind:    mk,
				Tone:    cloneStrPtr(m.Tone),
				Caption: cloneStrPtr(m.Caption),
			}
		}
		kind = &TimelineElement{
			X:          x,
			Y:          y,
			W:          f64Or(wire.W, 760.0),
			H:          f64Or(wire.H, 92.0),
			Fill:       tFill,
			Points:     pts,
			Milestones: ms,
		}
	case "arrow", "connector", "edge":
		from, ok := decodeWireEndpoint(wire.From)
		if !ok {
			from = FreeEndpoint(Point2{X: x, Y: y})
		}
		to, ok := decodeWireEndpoint(wire.To)
		if !ok {
			to = FreeEndpoint(Point2{X: x + 140.0, Y: y})
		}
		endHeadRaw := wire.EndHead
		if endHeadRaw == nil {
			endHeadRaw = wire.Head
		}
		endHead := parseArrowHead(endHeadRaw, ArrowHeadArrow)
		startHead := parseArrowHead(wire.StartHead, ArrowHeadNone)
		var bends []Point2
		if len(wire.Bends) > 0 {
			bends = make([]Point2, len(wire.Bends))
			for i, p := range wire.Bends {
				bends[i] = Point2{X: p.X, Y: p.Y}
			}
		}
		kind = &ArrowElement{
			From:        from,
			To:          to,
			Bends:       bends,
			Curve:       ParseArrowCurve(wire.Curve),
			Style:       strokeStyle,
			StartHead:   startHead,
			EndHead:     endHead,
			Stroke:      cloneStrPtr(wire.Stroke),
			StrokeWidth: f32Or(wire.StrokeWidth, 1.75),
			Label:       firstNonNilStrPtr(wire.Label, wire.Text),
		}
	case "path":
		pts := make([]StrokePoint, len(wire.Points))
		for i, p := range wire.Points {
			pts[i] = StrokePoint{X: p.X, Y: p.Y, Pressure: f32Or(p.Pressure, 0.5)}
		}
		stroke := "#a83a2c"
		if wire.Stroke != nil {
			stroke = *wire.Stroke
		}
		mode := InkPen
		if wire.Mode != nil && *wire.Mode == "highlighter" {
			mode = InkHighlighter
		}
		kind = &PathElement{
			Points:      pts,
			Stroke:      stroke,
			StrokeWidth: f32Or(wire.StrokeWidth, 3.0),
			Mode:        mode,
		}
	case "sticker":
		sticker := "sparkles"
		if wire.Sticker != nil {
			sticker = *wire.Sticker
		}
		kind = &StickerElement{
			X:       x,
			Y:       y,
			W:       f64Or(wire.W, 72.0),
			H:       f64Or(wire.H, 72.0),
			Sticker: sticker,
			SVG:     cloneStrPtr(wire.SVG),
			Label:   firstNonNilStrPtr(wire.Label, wire.Title),
		}
	case "svg":
		svg := ""
		if wire.SVG != nil {
			svg = *wire.SVG
		}
		kind = &SVGElement{
			X:     x,
			Y:     y,
			W:     f64Or(wire.W, 120.0),
			H:     f64Or(wire.H, 90.0),
			SVG:   svg,
			Label: firstNonNilStrPtr(wire.Label, wire.Title),
		}
	case "image":
		uri := ""
		if wire.URI != nil {
			uri = *wire.URI
		}
		var crop *Rect2
		if wire.Crop != nil {
			c := *wire.Crop
			crop = &c
		}
		kind = &ImageElement{
			X:            x,
			Y:            y,
			W:            f64Or(wire.W, 240.0),
			H:            f64Or(wire.H, 180.0),
			AttachmentID: cloneStrPtr(wire.AttachmentID),
			URI:          uri,
			Alt:          firstNonNilStrPtr(wire.Alt, wire.Label),
			Crop:         crop,
		}
	case "table":
		kind = &TableElement{
			X:       x,
			Y:       y,
			W:       f64Or(wire.W, 360.0),
			H:       f64Or(wire.H, 160.0),
			Headers: wire.Headers,
			Rows:    wire.Rows,
			Fill:    fill,
		}
	case "claim":
		lbl := firstNonNilStr(wire.Label, wire.Title)
		if lbl == "" && wire.Label == nil && wire.Title == nil {
			lbl = "Editing"
		}
		kind = &ClaimElement{
			X:       x,
			Y:       y,
			W:       f64Or(wire.W, 220.0),
			H:       f64Or(wire.H, 120.0),
			Label:   lbl,
			AgentID: cloneStrPtr(wire.AgentID),
			Status:  cloneStrPtr(wire.Status),
		}
	case "html":
		html := ""
		if wire.HTML != nil {
			html = *wire.HTML
		}
		kind = &HTMLEmbedElement{
			X:     x,
			Y:     y,
			W:     f64Or(wire.W, 280.0),
			H:     f64Or(wire.H, 180.0),
			HTML:  html,
			Title: firstNonNilStrPtr(wire.Title, wire.Label),
		}
	default:
		shapeName := "card"
		if wire.Shape != nil {
			shapeName = *wire.Shape
		} else {
			switch typeKey {
			case "sticky", "card", "rect", "rounded", "diamond", "ellipse", "pill", "triangle", "cylinder":
				shapeName = typeKey
			}
		}
		shape := ParseShapeKind(shapeName)
		title := firstNonNilStr(wire.Title, wire.Label, wire.Text)
		body := firstNonNilStr(wire.Body, wire.Subtitle)
		resolvedFill := fill
		if wire.Fill == nil && (shape == ShapeCard || shape == ShapeSticky) {
			resolvedFill = FillSun
		}
		kind = &ShapeElement{
			X:            x,
			Y:            y,
			W:            w,
			H:            h,
			Shape:        shape,
			Title:        title,
			Body:         body,
			Fill:         resolvedFill,
			Stroke:       cloneStrPtr(wire.Stroke),
			StrokeStyle:  strokeStyle,
			Category:     cloneStrPtr(wire.Category),
			CornerRadius: cloneF32Ptr(wire.CornerRadius),
			Sticker:      cloneStrPtr(wire.Sticker),
			StickerSVG:   cloneStrPtr(wire.StickerSVG),
			Badge:        cloneStrPtr(wire.Badge),
			Align:        align,
		}
	}

	var z int32
	if wire.Z != nil {
		z = *wire.Z
	}
	locked := wire.Locked != nil && *wire.Locked
	var parentID *ElementID
	if wire.ParentID != nil && *wire.ParentID != "" {
		pid := ElementID(*wire.ParentID)
		parentID = &pid
	}
	rot := 0.0
	if wire.Rotation != nil {
		rot = *wire.Rotation
	}
	opacity := float32(1.0)
	if wire.Opacity != nil {
		opacity = clampF32(*wire.Opacity, 0.05, 1.0)
	}

	return ElementRecord{
		ID:          ElementID(idStr),
		Rev:         rev,
		Z:           z,
		Locked:      locked,
		GroupID:     cloneStrPtr(wire.GroupID),
		ParentID:    parentID,
		RotationDeg: rot,
		Opacity:     opacity,
		Kind:        kind,
		Extra:       wire.Extra,
	}, nil
}

// EncodeElementRaw encodes el to its canonical compacted wire JSON bytes.
func EncodeElementRaw(el *ElementRecord) json.RawMessage {
	wire := wireElement{
		ID:      new(string(el.ID)),
		GroupID: cloneStrPtr(el.GroupID),
		Extra:   el.Extra,
	}
	if el.Z != 0 {
		wire.Z = new(el.Z)
	}
	if el.Locked {
		wire.Locked = new(true)
	}
	if el.ParentID != nil {
		wire.ParentID = new(string(*el.ParentID))
	}
	if math.Abs(el.RotationDeg) > 1e-4 {
		wire.Rotation = new(el.RotationDeg)
	}
	if math.Abs(float64(el.Opacity-1.0)) > 1e-3 {
		wire.Opacity = new(el.Opacity)
	}

	switch k := el.Kind.(type) {
	case *TextElement:
		wire.KindName = "text"
		wire.Variant = new(string(k.Variant))
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.Label = new(k.Label)
		wire.Highlight = cloneStrPtr(k.Highlight)
		wire.Icon = cloneStrPtr(k.Icon)
		wire.Align = new(string(k.Align))
		wire.FontSize = cloneF32Ptr(k.FontSize)
		if k.Fill != nil {
			wire.Fill = new(k.Fill.String())
		}
		wire.Color = cloneStrPtr(k.Color)
	case *ShapeElement:
		wire.KindName = "shape"
		wire.Shape = new(string(k.Shape))
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		if k.Title != "" {
			wire.Title = new(k.Title)
		}
		if k.Body != "" {
			wire.Body = new(k.Body)
		}
		wire.Fill = new(k.Fill.String())
		wire.Stroke = cloneStrPtr(k.Stroke)
		if k.StrokeStyle != "" && k.StrokeStyle != StrokeSolid {
			wire.Style = new(string(k.StrokeStyle))
		}
		wire.Category = cloneStrPtr(k.Category)
		wire.CornerRadius = cloneF32Ptr(k.CornerRadius)
		wire.Sticker = cloneStrPtr(k.Sticker)
		wire.StickerSVG = cloneStrPtr(k.StickerSVG)
		wire.Badge = cloneStrPtr(k.Badge)
		if k.Align != "" && k.Align != TextAlignCenter {
			wire.Align = new(string(k.Align))
		}
	case *ContainerElement:
		wire.KindName = "container"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.Title = new(k.Title)
		wire.Fill = new(k.Fill.String())
		wire.Stroke = cloneStrPtr(k.Stroke)
		if k.Collapsed {
			wire.Collapsed = new(true)
		}
	case *TimelineElement:
		wire.KindName = "timeline"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.Fill = new(k.Fill.String())
		pts := make([]wirePoint, len(k.Points))
		for i, p := range k.Points {
			pts[i] = wirePoint{X: p.X, Y: p.Y}
		}
		wire.Points = pts
		ms := make([]wireMilestone, len(k.Milestones))
		for i, m := range k.Milestones {
			kindStr := "major"
			if m.Kind == MilestoneMinor {
				kindStr = "minor"
			}
			wm := wireMilestone{
				T:       cloneF64Ptr(m.T),
				Label:   m.Label,
				Kind:    new(kindStr),
				Tone:    cloneStrPtr(m.Tone),
				Caption: cloneStrPtr(m.Caption),
			}
			if m.Pos != nil {
				wm.X = new(m.Pos.X)
				wm.Y = new(m.Pos.Y)
			}
			ms[i] = wm
		}
		wire.Milestones = ms
	case *ArrowElement:
		wire.KindName = "arrow"
		wire.From = encodeWireEndpoint(k.From)
		wire.To = encodeWireEndpoint(k.To)
		if len(k.Bends) > 0 {
			bends := make([]wirePoint, len(k.Bends))
			for i, p := range k.Bends {
				bends[i] = wirePoint{X: p.X, Y: p.Y}
			}
			wire.Bends = bends
		}
		curve := k.Curve
		if curve == "" {
			curve = ArrowSmooth
		}
		wire.Curve = new(string(curve))
		if k.Style != "" && k.Style != StrokeSolid {
			wire.Style = new(string(k.Style))
		}
		if k.StartHead != "" && k.StartHead != ArrowHeadNone {
			wire.StartHead = new(string(k.StartHead))
		}
		endHead := k.EndHead
		if endHead == "" {
			endHead = ArrowHeadArrow
		}
		wire.Head = new(string(endHead))
		wire.Stroke = cloneStrPtr(k.Stroke)
		if math.Abs(float64(k.StrokeWidth-1.75)) > 1e-2 {
			wire.StrokeWidth = new(k.StrokeWidth)
		}
		wire.Label = cloneStrPtr(k.Label)
	case *PathElement:
		wire.KindName = "path"
		pts := make([]wirePoint, len(k.Points))
		for i, p := range k.Points {
			pts[i] = wirePoint{X: p.X, Y: p.Y, Pressure: new(p.Pressure)}
		}
		wire.Points = pts
		wire.Stroke = new(k.Stroke)
		wire.StrokeWidth = new(k.StrokeWidth)
		if k.Mode == InkHighlighter {
			wire.Mode = new("highlighter")
		}
	case *StickerElement:
		wire.KindName = "sticker"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.Sticker = new(k.Sticker)
		wire.SVG = cloneStrPtr(k.SVG)
		wire.Label = cloneStrPtr(k.Label)
	case *SVGElement:
		wire.KindName = "svg"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.SVG = new(k.SVG)
		wire.Label = cloneStrPtr(k.Label)
	case *ImageElement:
		wire.KindName = "image"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.AttachmentID = cloneStrPtr(k.AttachmentID)
		wire.URI = new(k.URI)
		wire.Alt = cloneStrPtr(k.Alt)
		if k.Crop != nil {
			r := *k.Crop
			wire.Crop = &r
		}
	case *TableElement:
		wire.KindName = "table"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		if k.Headers == nil {
			wire.Headers = []string{}
		} else {
			wire.Headers = k.Headers
		}
		if k.Rows == nil {
			wire.Rows = [][]string{}
		} else {
			wire.Rows = k.Rows
		}
		wire.Fill = new(k.Fill.String())
	case *ClaimElement:
		wire.KindName = "claim"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.Label = new(k.Label)
		wire.AgentID = cloneStrPtr(k.AgentID)
		wire.Status = cloneStrPtr(k.Status)
	case *HTMLEmbedElement:
		wire.KindName = "html"
		wire.X = new(k.X)
		wire.Y = new(k.Y)
		wire.W = new(k.W)
		wire.H = new(k.H)
		wire.HTML = new(k.HTML)
		wire.Title = cloneStrPtr(k.Title)
	}

	baseBytes, err := json.Marshal(wire)
	if err != nil {
		return json.RawMessage("{}")
	}
	if len(el.Extra) == 0 {
		return compactJSONRaw(baseBytes)
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(baseBytes, &merged); err != nil {
		return compactJSONRaw(baseBytes)
	}
	for k, v := range el.Extra {
		if _, exists := merged[k]; !exists {
			tv := bytes.TrimSpace(v)
			if !bytes.Equal(tv, []byte("null")) {
				merged[k] = tv
			}
		}
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return compactJSONRaw(baseBytes)
	}
	return compactJSONRaw(out)
}

// EncodeElementJSON encodes el to a compacted canonical wire JSON string.
func EncodeElementJSON(el *ElementRecord) string {
	raw := EncodeElementRaw(el)
	if len(raw) == 0 {
		return "{}"
	}
	return string(raw)
}

// MarshalJSON serializes ElementRecord using the canonical wire format.
func (el ElementRecord) MarshalJSON() ([]byte, error) {
	return EncodeElementRaw(&el), nil
}

// UnmarshalJSON deserializes ElementRecord from the canonical wire format.
func (el *ElementRecord) UnmarshalJSON(data []byte) error {
	decoded, err := DecodeElementRaw("", 0, data)
	if err != nil {
		return err
	}
	*el = decoded
	return nil
}

// EncodeElementWrite creates a Set write input for el.
func EncodeElementWrite(el *ElementRecord, includeIfRev bool) WhiteboardWriteInput {
	kind := EntryKindJson
	val := EncodeElementJSON(el)
	var ifRev *int64
	if includeIfRev && el.Rev > 0 {
		ifRev = new(el.Rev)
	}
	return WhiteboardWriteInput{
		Op:    EntryOpSet,
		Path:  "elements/" + string(el.ID),
		Kind:  &kind,
		Value: &val,
		IfRev: ifRev,
	}
}

// EncodeElementPatch creates an RFC 7396 merge Patch write input between before and after.
func EncodeElementPatch(before, after *ElementRecord, includeIfRev bool) WhiteboardWriteInput {
	prev := EncodeElementRaw(before)
	next := EncodeElementRaw(after)
	diff := jsonMergeDiff(prev, next)
	kind := EntryKindJson
	val := string(diff)
	var ifRev *int64
	if includeIfRev && before.Rev > 0 {
		ifRev = new(before.Rev)
	}
	return WhiteboardWriteInput{
		Op:    EntryOpPatch,
		Path:  "elements/" + string(after.ID),
		Kind:  &kind,
		Value: &val,
		IfRev: ifRev,
	}
}

// EncodeElementDelete creates a Delete write input for id.
func EncodeElementDelete(id ElementID, rev int64, includeIfRev bool) WhiteboardWriteInput {
	var ifRev *int64
	if includeIfRev && rev > 0 {
		ifRev = new(rev)
	}
	return WhiteboardWriteInput{
		Op:    EntryOpDelete,
		Path:  "elements/" + string(id),
		IfRev: ifRev,
	}
}

// EncodeMetaWrite creates a Set write input for board/meta.
func EncodeMetaWrite(meta *BoardMeta) WhiteboardWriteInput {
	gridRaw, _ := json.Marshal(GridStyleStr(meta.Grid))
	wire := wireMeta{
		Title:      new(meta.Title),
		Grid:       gridRaw,
		Background: cloneStrPtr(meta.Background),
	}
	b, err := json.Marshal(wire)
	val := "{}"
	if err == nil {
		val = string(compactJSONRaw(b))
	}
	kind := EntryKindJson
	return WhiteboardWriteInput{
		Op:    EntryOpSet,
		Path:  "board/meta",
		Kind:  &kind,
		Value: &val,
	}
}

// EncodePresenceWrite creates a Set write input for presence/<id>.
func EncodePresenceWrite(presence *Presence) WhiteboardWriteInput {
	colorStr := presence.Color.String()
	if presence.CustomColor != nil {
		colorStr = *presence.CustomColor
	}
	var kindStr *string
	if presence.Kind != "" && presence.Kind != PresenceKindCursor {
		kindStr = new(presence.Kind.String())
	}
	selIDs := make([]string, len(presence.SelectedIDs))
	for i, id := range presence.SelectedIDs {
		selIDs[i] = string(id)
	}
	wire := WirePresence{
		ID:          new(presence.ID),
		Name:        new(presence.Name),
		Color:       new(colorStr),
		Kind:        kindStr,
		X:           new(presence.X),
		Y:           new(presence.Y),
		W:           cloneF64Ptr(presence.W),
		H:           cloneF64Ptr(presence.H),
		Status:      cloneStrPtr(presence.Status),
		SelectedIDs: selIDs,
		Viewport:    presence.Viewport,
		UpdatedAt:   presence.UpdatedAt,
		HideLabel:   presence.HideLabel,
	}
	b, err := json.Marshal(wire)
	val := "{}"
	if err == nil {
		val = string(compactJSONRaw(b))
	}
	kind := EntryKindJson
	return WhiteboardWriteInput{
		Op:    EntryOpSet,
		Path:  "presence/" + presence.ID,
		Kind:  &kind,
		Value: &val,
	}
}

// ValidationIssueKind classifies a JSON Canvas semantic validation error.
type ValidationIssueKind string

const (
	IssueEmptyNodeID              ValidationIssueKind = "empty_node_id"
	IssueDuplicateNodeID          ValidationIssueKind = "duplicate_node_id"
	IssueNonPositiveNodeDimension ValidationIssueKind = "non_positive_node_dimensions"
	IssueInvalidNodeColor         ValidationIssueKind = "invalid_node_color"
	IssueEmptyFilePath            ValidationIssueKind = "empty_file_path"
	IssueInvalidFileSubpath       ValidationIssueKind = "invalid_file_subpath"
	IssueInvalidLinkURL           ValidationIssueKind = "invalid_link_url"
	IssueEmptyGroupBackground     ValidationIssueKind = "empty_group_background"
	IssueEmptyEdgeID              ValidationIssueKind = "empty_edge_id"
	IssueDuplicateEdgeID          ValidationIssueKind = "duplicate_edge_id"
	IssueDanglingEdgeSource       ValidationIssueKind = "dangling_edge_source"
	IssueDanglingEdgeTarget       ValidationIssueKind = "dangling_edge_target"
	IssueInvalidEdgeColor         ValidationIssueKind = "invalid_edge_color"
)

// ValidationIssue describes a single specification violation in a Canvas document.
type ValidationIssue struct {
	Kind           ValidationIssueKind
	Index          int
	FirstIndex     int
	DuplicateIndex int
	NodeID         NodeID
	EdgeID         EdgeID
	MissingNode    NodeID
	Width          int64
	Height         int64
	Value          string
}

// Error formats the validation issue as a human-readable message.
func (i ValidationIssue) Error() string {
	switch i.Kind {
	case IssueEmptyNodeID:
		return fmt.Sprintf("node at index %d has an empty id", i.Index)
	case IssueDuplicateNodeID:
		return fmt.Sprintf("duplicate node id %q at index %d (first seen at %d)", i.NodeID, i.DuplicateIndex, i.FirstIndex)
	case IssueNonPositiveNodeDimension:
		return fmt.Sprintf("node %q has non-positive dimensions (%dx%d)", i.NodeID, i.Width, i.Height)
	case IssueInvalidNodeColor:
		return fmt.Sprintf("node %q has invalid color %q", i.NodeID, i.Value)
	case IssueEmptyFilePath:
		return fmt.Sprintf("file node %q has an empty file path", i.NodeID)
	case IssueInvalidFileSubpath:
		return fmt.Sprintf("file node %q has invalid subpath %q: must start with '#' followed by a heading or block target", i.NodeID, i.Value)
	case IssueInvalidLinkURL:
		return fmt.Sprintf("link node %q has invalid url %q", i.NodeID, i.Value)
	case IssueEmptyGroupBackground:
		return fmt.Sprintf("group node %q has an empty background path", i.NodeID)
	case IssueEmptyEdgeID:
		return fmt.Sprintf("edge at index %d has an empty id", i.Index)
	case IssueDuplicateEdgeID:
		return fmt.Sprintf("duplicate edge id %q at index %d (first seen at %d)", i.EdgeID, i.DuplicateIndex, i.FirstIndex)
	case IssueDanglingEdgeSource:
		return fmt.Sprintf("edge %q references missing fromNode %q", i.EdgeID, i.MissingNode)
	case IssueDanglingEdgeTarget:
		return fmt.Sprintf("edge %q references missing toNode %q", i.EdgeID, i.MissingNode)
	case IssueInvalidEdgeColor:
		return fmt.Sprintf("edge %q has invalid color %q", i.EdgeID, i.Value)
	default:
		return fmt.Sprintf("unknown validation issue (%s)", i.Kind)
	}
}

// ValidationReport collects all validation issues discovered in a Canvas document.
type ValidationReport struct {
	Issues []ValidationIssue
}

// IsEmpty reports whether there are zero validation issues.
func (r *ValidationReport) IsEmpty() bool {
	return r == nil || len(r.Issues) == 0
}

// Len returns the number of validation issues.
func (r *ValidationReport) Len() int {
	if r == nil {
		return 0
	}
	return len(r.Issues)
}

// Error joins all validation issues into a single error message.
func (r *ValidationReport) Error() string {
	if r == nil || len(r.Issues) == 0 {
		return ""
	}
	var b strings.Builder
	for i, issue := range r.Issues {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(issue.Error())
	}
	return b.String()
}

// IsValidSubpath reports whether subpath starts with '#' and has a non-empty target.
func IsValidSubpath(subpath string) bool {
	return strings.HasPrefix(subpath, "#") && len(subpath) > 1
}

// IsValidURL validates RFC 3986 URI scheme syntax (scheme:rest with no ASCII whitespace or control chars).
func IsValidURL(raw string) bool {
	if raw == "" {
		return false
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b <= 0x20 || b == 0x7f {
			return false
		}
	}
	scheme, rest, ok := strings.Cut(raw, ":")
	if !ok || scheme == "" || rest == "" {
		return false
	}
	first := scheme[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		b := scheme[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if !isAlphaNum && b != '+' && b != '-' && b != '.' {
			return false
		}
	}
	if afterSlashes, hasSlashes := strings.CutPrefix(rest, "//"); hasSlashes {
		return afterSlashes != ""
	}
	return true
}

// ValidateNode appends any semantic issues on node to out.
func ValidateNode(node *Node, index int, out *[]ValidationIssue) {
	if node.ID().IsEmpty() {
		*out = append(*out, ValidationIssue{Kind: IssueEmptyNodeID, Index: index})
	}
	if !node.Bounds().IsPositive() {
		*out = append(*out, ValidationIssue{
			Kind:   IssueNonPositiveNodeDimension,
			NodeID: node.ID(),
			Width:  node.Width(),
			Height: node.Height(),
		})
	}
	if c := node.Color(); c != nil && !c.IsValid() {
		*out = append(*out, ValidationIssue{
			Kind:   IssueInvalidNodeColor,
			NodeID: node.ID(),
			Value:  c.String(),
		})
	}
	switch node.Type {
	case NodeTypeFile:
		if f := node.AsFile(); f != nil {
			if f.File == "" {
				*out = append(*out, ValidationIssue{Kind: IssueEmptyFilePath, NodeID: f.ID})
			}
			if f.Subpath != nil && !IsValidSubpath(*f.Subpath) {
				*out = append(*out, ValidationIssue{
					Kind:   IssueInvalidFileSubpath,
					NodeID: f.ID,
					Value:  *f.Subpath,
				})
			}
		}
	case NodeTypeLink:
		if l := node.AsLink(); l != nil {
			if !IsValidURL(l.URL) {
				*out = append(*out, ValidationIssue{
					Kind:   IssueInvalidLinkURL,
					NodeID: l.ID,
					Value:  l.URL,
				})
			}
		}
	case NodeTypeGroup:
		if g := node.AsGroup(); g != nil {
			if g.Background != nil && *g.Background == "" {
				*out = append(*out, ValidationIssue{Kind: IssueEmptyGroupBackground, NodeID: g.ID})
			}
		}
	}
}

// ValidateEdge appends any semantic issues on edge to out.
func ValidateEdge(edge *Edge, index int, nodeIDs map[NodeID]struct{}, out *[]ValidationIssue) {
	if edge.ID.IsEmpty() {
		*out = append(*out, ValidationIssue{Kind: IssueEmptyEdgeID, Index: index})
	}
	if _, ok := nodeIDs[edge.FromNode]; !ok {
		*out = append(*out, ValidationIssue{
			Kind:        IssueDanglingEdgeSource,
			EdgeID:      edge.ID,
			MissingNode: edge.FromNode,
		})
	}
	if _, ok := nodeIDs[edge.ToNode]; !ok {
		*out = append(*out, ValidationIssue{
			Kind:        IssueDanglingEdgeTarget,
			EdgeID:      edge.ID,
			MissingNode: edge.ToNode,
		})
	}
	if edge.Color != nil && !edge.Color.IsValid() {
		*out = append(*out, ValidationIssue{
			Kind:   IssueInvalidEdgeColor,
			EdgeID: edge.ID,
			Value:  edge.Color.String(),
		})
	}
}

// Validate checks all nodes and edges in canvas and returns *ValidationReport on failure.
func Validate(canvas *Canvas) error {
	if canvas == nil {
		return nil
	}
	var issues []ValidationIssue
	seenNodes := make(map[NodeID]int, len(canvas.Nodes))

	for i := range canvas.Nodes {
		node := &canvas.Nodes[i]
		ValidateNode(node, i, &issues)
		id := node.ID()
		if !id.IsEmpty() {
			if first, dup := seenNodes[id]; dup {
				issues = append(issues, ValidationIssue{
					Kind:           IssueDuplicateNodeID,
					NodeID:         id,
					FirstIndex:     first,
					DuplicateIndex: i,
				})
			} else {
				seenNodes[id] = i
			}
		}
	}

	nodeIDs := make(map[NodeID]struct{}, len(seenNodes))
	for id := range seenNodes {
		nodeIDs[id] = struct{}{}
	}

	seenEdges := make(map[EdgeID]int, len(canvas.Edges))
	for i := range canvas.Edges {
		edge := &canvas.Edges[i]
		ValidateEdge(edge, i, nodeIDs, &issues)
		if !edge.ID.IsEmpty() {
			if first, dup := seenEdges[edge.ID]; dup {
				issues = append(issues, ValidationIssue{
					Kind:           IssueDuplicateEdgeID,
					EdgeID:         edge.ID,
					FirstIndex:     first,
					DuplicateIndex: i,
				})
			} else {
				seenEdges[edge.ID] = i
			}
		}
	}

	if len(issues) == 0 {
		return nil
	}
	return &ValidationReport{Issues: issues}
}

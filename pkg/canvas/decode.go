package canvas

import (
	"bytes"
	"encoding/json"
	"strings"
)

// DecodeBoardEntries decodes a list of store entries into a sorted BoardDoc.
func decodeBoardEntries(entries []WhiteboardEntry, seq int64) BoardDoc {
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
			if meta, err := decodeMeta(raw); err == nil {
				doc.Meta = meta
			}
		case strings.HasPrefix(entry.Path, "elements/"):
			pathID := strings.TrimPrefix(entry.Path, "elements/")
			if el, err := decodeElement(pathID, entry.Rev, raw); err == nil {
				if el.Z == 0 {
					el.Z = int32(len(doc.Elements) + 1)
				}
				doc.Elements = append(doc.Elements, el)
			}
		case strings.HasPrefix(entry.Path, "presence/"):
			pathID := strings.TrimPrefix(entry.Path, "presence/")
			if p, err := decodePresence(pathID, entry.Rev, raw); err == nil {
				doc.Presences = append(doc.Presences, p)
			}
		}
	}
	doc.SortByZ()
	return doc
}

// DecodeMeta parses board/meta JSON into BoardMeta.
func decodeMeta(raw string) (BoardMeta, error) {
	var wire wireMeta
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return BoardMeta{}, &codecError{Kind: "json", Msg: err.Error()}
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

func presenceFromWire(fallbackID string, rev int64, wire wirePresence, defaultX, defaultY float64) (Presence, bool) {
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
		kind = presenceKindFromWire(*wire.Kind)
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
	color := presenceColorFromWire(colorRaw)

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
func decodePresence(fallbackID string, rev int64, raw string) (Presence, error) {
	var wire wirePresence
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return Presence{}, &codecError{Kind: "json", Msg: err.Error()}
	}
	p, ok := presenceFromWire(fallbackID, rev, wire, 0.0, 0.0)
	if !ok {
		return Presence{}, &codecError{Kind: "missing_id", Msg: fallbackID}
	}
	return p, nil
}

// DecodePresencesWire normalizes and deduplicates live collaborator presences by ID (keeping newer UpdatedAt).
func decodePresencesWire(items []wirePresence) []Presence {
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
func decodePresencesJSON(raw string) []Presence {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var items []wirePresence
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	return decodePresencesWire(items)
}

// MergeLivePresences merges live presence updates into doc.Presences, preserving SelectedIDs if omitted.
func mergeLivePresences(doc *BoardDoc, live []Presence) {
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
func decodeElement(fallbackID string, rev int64, raw string) (ElementRecord, error) {
	return DecodeElementRaw(fallbackID, rev, json.RawMessage(raw))
}

// DecodeElementRaw decodes raw JSON bytes into an ElementRecord, preserving unknown extra fields.
func decodeElementRawImpl(fallbackID string, rev int64, raw json.RawMessage) (ElementRecord, error) {
	var wire wireElement
	if err := json.Unmarshal(raw, &wire); err != nil {
		return ElementRecord{}, &codecError{Kind: "json", Msg: err.Error()}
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
		return ElementRecord{}, &codecError{Kind: "missing_id", Msg: fallbackID}
	}

	align := parseAlign(wire.Align)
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
	strokeStyle := parseStrokeStyle(rawStyle)
	typeKey := strings.ToLower(strings.TrimSpace(wire.KindName))

	var kind ElementKind
	switch typeKey {
	case "text", "callout":
		variant := parseTextVariant(wire.Variant)
		if typeKey == "callout" {
			variant = TextCallout
		}
		defW := 420.0
		if variant == TextCallout {
			defW = 240.0
		}
		textAlign := TextAlignLeft
		if wire.Align != nil {
			textAlign = parseAlign(wire.Align)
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
			Curve:       parseArrowCurve(wire.Curve),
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

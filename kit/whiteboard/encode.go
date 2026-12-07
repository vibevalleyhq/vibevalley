package whiteboard

import (
	"bytes"
	"encoding/json"
	"math"
)

// EncodeElementRaw encodes el to its canonical compacted wire JSON bytes.
func EncodeElementRaw(el *ElementRecord) json.RawMessage {
	wire := wireElement{
		ID:      strPtr(string(el.ID)),
		GroupID: cloneStrPtr(el.GroupID),
		Extra:   el.Extra,
	}
	if el.Z != 0 {
		wire.Z = i32Ptr(el.Z)
	}
	if el.Locked {
		wire.Locked = boolPtr(true)
	}
	if el.ParentID != nil {
		wire.ParentID = strPtr(string(*el.ParentID))
	}
	if math.Abs(el.RotationDeg) > 1e-4 {
		wire.Rotation = f64Ptr(el.RotationDeg)
	}
	if math.Abs(float64(el.Opacity-1.0)) > 1e-3 {
		wire.Opacity = f32Ptr(el.Opacity)
	}

	switch k := el.Kind.(type) {
	case *TextElement:
		wire.KindName = "text"
		wire.Variant = strPtr(string(k.Variant))
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.Label = strPtr(k.Label)
		wire.Highlight = cloneStrPtr(k.Highlight)
		wire.Icon = cloneStrPtr(k.Icon)
		wire.Align = strPtr(string(k.Align))
		wire.FontSize = cloneF32Ptr(k.FontSize)
		if k.Fill != nil {
			wire.Fill = strPtr(k.Fill.String())
		}
		wire.Color = cloneStrPtr(k.Color)
	case *ShapeElement:
		wire.KindName = "shape"
		wire.Shape = strPtr(string(k.Shape))
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		if k.Title != "" {
			wire.Title = strPtr(k.Title)
		}
		if k.Body != "" {
			wire.Body = strPtr(k.Body)
		}
		wire.Fill = strPtr(k.Fill.String())
		wire.Stroke = cloneStrPtr(k.Stroke)
		if k.StrokeStyle != "" && k.StrokeStyle != StrokeSolid {
			wire.Style = strPtr(string(k.StrokeStyle))
		}
		wire.CornerRadius = cloneF32Ptr(k.CornerRadius)
		wire.Sticker = cloneStrPtr(k.Sticker)
		wire.StickerSVG = cloneStrPtr(k.StickerSVG)
		wire.Badge = cloneStrPtr(k.Badge)
		if k.Align != "" && k.Align != TextAlignCenter {
			wire.Align = strPtr(string(k.Align))
		}
	case *ContainerElement:
		wire.KindName = "container"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.Title = strPtr(k.Title)
		wire.Fill = strPtr(k.Fill.String())
		wire.Stroke = cloneStrPtr(k.Stroke)
		if k.Collapsed {
			wire.Collapsed = boolPtr(true)
		}
	case *TimelineElement:
		wire.KindName = "timeline"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.Fill = strPtr(k.Fill.String())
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
				Kind:    strPtr(kindStr),
				Tone:    cloneStrPtr(m.Tone),
				Caption: cloneStrPtr(m.Caption),
			}
			if m.Pos != nil {
				wm.X = f64Ptr(m.Pos.X)
				wm.Y = f64Ptr(m.Pos.Y)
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
		wire.Curve = strPtr(string(curve))
		if k.Style != "" && k.Style != StrokeSolid {
			wire.Style = strPtr(string(k.Style))
		}
		if k.StartHead != "" && k.StartHead != ArrowHeadNone {
			wire.StartHead = strPtr(string(k.StartHead))
		}
		endHead := k.EndHead
		if endHead == "" {
			endHead = ArrowHeadArrow
		}
		wire.Head = strPtr(string(endHead))
		wire.Stroke = cloneStrPtr(k.Stroke)
		if math.Abs(float64(k.StrokeWidth-1.75)) > 1e-2 {
			wire.StrokeWidth = f32Ptr(k.StrokeWidth)
		}
		wire.Label = cloneStrPtr(k.Label)
	case *PathElement:
		wire.KindName = "path"
		pts := make([]wirePoint, len(k.Points))
		for i, p := range k.Points {
			pts[i] = wirePoint{X: p.X, Y: p.Y, Pressure: f32Ptr(p.Pressure)}
		}
		wire.Points = pts
		wire.Stroke = strPtr(k.Stroke)
		wire.StrokeWidth = f32Ptr(k.StrokeWidth)
		if k.Mode == InkHighlighter {
			wire.Mode = strPtr("highlighter")
		}
	case *StickerElement:
		wire.KindName = "sticker"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.Sticker = strPtr(k.Sticker)
		wire.SVG = cloneStrPtr(k.SVG)
		wire.Label = cloneStrPtr(k.Label)
	case *SVGElement:
		wire.KindName = "svg"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.SVG = strPtr(k.SVG)
		wire.Label = cloneStrPtr(k.Label)
	case *ImageElement:
		wire.KindName = "image"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.AttachmentID = cloneStrPtr(k.AttachmentID)
		wire.URI = strPtr(k.URI)
		wire.Alt = cloneStrPtr(k.Alt)
		if k.Crop != nil {
			r := *k.Crop
			wire.Crop = &r
		}
	case *TableElement:
		wire.KindName = "table"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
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
		wire.Fill = strPtr(k.Fill.String())
	case *ClaimElement:
		wire.KindName = "claim"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.Label = strPtr(k.Label)
		wire.AgentID = cloneStrPtr(k.AgentID)
		wire.Status = cloneStrPtr(k.Status)
	case *HTMLEmbedElement:
		wire.KindName = "html"
		wire.X = f64Ptr(k.X)
		wire.Y = f64Ptr(k.Y)
		wire.W = f64Ptr(k.W)
		wire.H = f64Ptr(k.H)
		wire.HTML = strPtr(k.HTML)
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
		ifRev = i64Ptr(el.Rev)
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
		ifRev = i64Ptr(before.Rev)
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
		ifRev = i64Ptr(rev)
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
		Title:      strPtr(meta.Title),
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
		kindStr = strPtr(presence.Kind.String())
	}
	selIDs := make([]string, len(presence.SelectedIDs))
	for i, id := range presence.SelectedIDs {
		selIDs[i] = string(id)
	}
	wire := WirePresence{
		ID:          strPtr(presence.ID),
		Name:        strPtr(presence.Name),
		Color:       strPtr(colorStr),
		Kind:        kindStr,
		X:           f64Ptr(presence.X),
		Y:           f64Ptr(presence.Y),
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

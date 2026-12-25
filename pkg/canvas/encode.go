package canvas

import (
	"bytes"
	"encoding/json"
	"math"
)

// EncodeElementRaw encodes el to its canonical compacted wire JSON bytes.
func encodeElementRawImpl(el *ElementRecord) json.RawMessage {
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
func encodeElementJSON(el *ElementRecord) string {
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
func encodeElementWrite(el *ElementRecord, includeIfRev bool) WhiteboardWriteInput {
	kind := EntryKindJson
	val := encodeElementJSON(el)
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
func encodeElementPatch(before, after *ElementRecord, includeIfRev bool) WhiteboardWriteInput {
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
func encodeElementDelete(id ElementID, rev int64, includeIfRev bool) WhiteboardWriteInput {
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
func encodeMetaWrite(meta *BoardMeta) WhiteboardWriteInput {
	gridRaw, _ := json.Marshal(gridStyleStr(meta.Grid))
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
func encodePresenceWrite(presence *Presence) WhiteboardWriteInput {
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
	wire := wirePresence{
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

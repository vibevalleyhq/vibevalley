package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// WhiteboardEntryKind classifies a store entry payload.
type WhiteboardEntryKind string

const (
	EntryKindText  WhiteboardEntryKind = "text"
	EntryKindJson  WhiteboardEntryKind = "json"
	EntryKindAsset WhiteboardEntryKind = "asset"
)

// WhiteboardEntryOp identifies the write mutation applied to a store path.
type WhiteboardEntryOp string

const (
	EntryOpSet    WhiteboardEntryOp = "set"
	EntryOpPatch  WhiteboardEntryOp = "patch"
	EntryOpDelete WhiteboardEntryOp = "delete"
	EntryOpCopy   WhiteboardEntryOp = "copy"
)

// WhiteboardEntry is a single versioned CRDT/store entry on a whiteboard note.
type WhiteboardEntry struct {
	NoteID       string              `json:"noteId"`
	Path         string              `json:"path"`
	Kind         WhiteboardEntryKind `json:"kind"`
	Mime         string              `json:"mime"`
	Size         int64               `json:"size"`
	Rev          int64               `json:"rev"`
	UpdatedBy    string              `json:"updatedBy"`
	Updated      int64               `json:"updated"`
	Value        *string             `json:"value,omitempty"`
	AttachmentID *string             `json:"attachmentId,omitempty"`
}

// UnmarshalJSON supports canonical noteId as well as legacy artifactId and artifact_id aliases.
func (e *WhiteboardEntry) UnmarshalJSON(data []byte) error {
	type alias struct {
		NoteID       string              `json:"noteId"`
		ArtifactID   string              `json:"artifactId"`
		ArtifactIDSn string              `json:"artifact_id"`
		Path         string              `json:"path"`
		Kind         WhiteboardEntryKind `json:"kind"`
		Mime         string              `json:"mime"`
		Size         int64               `json:"size"`
		Rev          int64               `json:"rev"`
		UpdatedBy    string              `json:"updatedBy"`
		Updated      int64               `json:"updated"`
		Value        *string             `json:"value,omitempty"`
		AttachmentID *string             `json:"attachmentId,omitempty"`
	}
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	noteID := a.NoteID
	if noteID == "" {
		noteID = a.ArtifactID
	}
	if noteID == "" {
		noteID = a.ArtifactIDSn
	}
	*e = WhiteboardEntry{
		NoteID:       noteID,
		Path:         a.Path,
		Kind:         a.Kind,
		Mime:         a.Mime,
		Size:         a.Size,
		Rev:          a.Rev,
		UpdatedBy:    a.UpdatedBy,
		Updated:      a.Updated,
		Value:        a.Value,
		AttachmentID: a.AttachmentID,
	}
	return nil
}

// WhiteboardWriteInput is a single batch write instruction emitted by whiteboard operations.
type WhiteboardWriteInput struct {
	Op    WhiteboardEntryOp    `json:"op"`
	Path  string               `json:"path"`
	Kind  *WhiteboardEntryKind `json:"kind,omitempty"`
	Value *string              `json:"value,omitempty"`
	From  *string              `json:"from,omitempty"`
	Mime  *string              `json:"mime,omitempty"`
	IfRev *int64               `json:"ifRev,omitempty"`
}

// CodecError reports wire JSON decoding errors or missing IDs.
type CodecError struct {
	Kind string // "json" or "missing_id"
	Msg  string
}

func (e *CodecError) Error() string {
	if e.Kind == "missing_id" {
		return fmt.Sprintf("missing element id at path %s", e.Msg)
	}
	return fmt.Sprintf("json error: %s", e.Msg)
}

// WirePresence is the wire JSON schema for live collaborator presences.
type WirePresence struct {
	ID          *string           `json:"id,omitempty"`
	Name        *string           `json:"name,omitempty"`
	Color       *string           `json:"color,omitempty"`
	Kind        *string           `json:"kind,omitempty"`
	X           *float64          `json:"x,omitempty"`
	Y           *float64          `json:"y,omitempty"`
	W           *float64          `json:"w,omitempty"`
	H           *float64          `json:"h,omitempty"`
	Status      *string           `json:"status,omitempty"`
	SelectedIDs []string          `json:"selectedIds,omitempty"`
	Viewport    *PresenceViewport `json:"viewport,omitempty"`
	UpdatedAt   *int64            `json:"updatedAt,omitempty"`
	HideLabel   bool              `json:"hideLabel,omitempty"`
}

type wireMeta struct {
	Title      *string         `json:"title,omitempty"`
	Grid       json.RawMessage `json:"grid,omitempty"`
	Background *string         `json:"background,omitempty"`
}

type wireEndpoint struct {
	IsBound bool
	ID      string
	Side    *string
	X       float64
	Y       float64
}

func (w *wireEndpoint) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var id string
		if err := json.Unmarshal(trimmed, &id); err != nil {
			return err
		}
		w.IsBound = true
		w.ID = id
		return nil
	}
	var obj struct {
		ID   *string  `json:"id"`
		Side *string  `json:"side"`
		X    *float64 `json:"x"`
		Y    *float64 `json:"y"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	if obj.ID != nil {
		w.IsBound = true
		w.ID = *obj.ID
		w.Side = obj.Side
		return nil
	}
	if obj.X != nil && obj.Y != nil {
		w.IsBound = false
		w.X = *obj.X
		w.Y = *obj.Y
		return nil
	}
	return fmt.Errorf("invalid wire endpoint: %s", string(trimmed))
}

func (w wireEndpoint) MarshalJSON() ([]byte, error) {
	if w.IsBound {
		type boundWire struct {
			ID   string  `json:"id"`
			Side *string `json:"side,omitempty"`
		}
		return json.Marshal(boundWire{ID: w.ID, Side: w.Side})
	}
	type freeWire struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	return json.Marshal(freeWire{X: w.X, Y: w.Y})
}

type wireMilestone struct {
	T       *float64 `json:"t,omitempty"`
	X       *float64 `json:"x,omitempty"`
	Y       *float64 `json:"y,omitempty"`
	Label   string   `json:"label"`
	Kind    *string  `json:"kind,omitempty"`
	Tone    *string  `json:"tone,omitempty"`
	Caption *string  `json:"caption,omitempty"`
}

type wirePoint struct {
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Pressure *float32 `json:"pressure,omitempty"`
}

type wireElement struct {
	ID           *string         `json:"id,omitempty"`
	KindName     string          `json:"type"`
	Shape        *string         `json:"shape,omitempty"`
	Variant      *string         `json:"variant,omitempty"`
	X            *float64        `json:"x,omitempty"`
	Y            *float64        `json:"y,omitempty"`
	W            *float64        `json:"w,omitempty"`
	H            *float64        `json:"h,omitempty"`
	Z            *int32          `json:"z,omitempty"`
	Locked       *bool           `json:"locked,omitempty"`
	GroupID      *string         `json:"groupId,omitempty"`
	ParentID     *string         `json:"parentId,omitempty"`
	Rotation     *float64        `json:"rotation,omitempty"`
	Opacity      *float32        `json:"opacity,omitempty"`
	Label        *string         `json:"label,omitempty"`
	Text         *string         `json:"text,omitempty"`
	Title        *string         `json:"title,omitempty"`
	Body         *string         `json:"body,omitempty"`
	Subtitle     *string         `json:"subtitle,omitempty"`
	Highlight    *string         `json:"highlight,omitempty"`
	Icon         *string         `json:"icon,omitempty"`
	Badge        *string         `json:"badge,omitempty"`
	Align        *string         `json:"align,omitempty"`
	FontSize     *float32        `json:"fontSize,omitempty"`
	Fill         *string         `json:"fill,omitempty"`
	Color        *string         `json:"color,omitempty"`
	Stroke       *string         `json:"stroke,omitempty"`
	StrokeWidth  *float32        `json:"strokeWidth,omitempty"`
	CornerRadius *float32        `json:"cornerRadius,omitempty"`
	Sticker      *string         `json:"sticker,omitempty"`
	StickerSVG   *string         `json:"stickerSvg,omitempty"`
	SVG          *string         `json:"svg,omitempty"`
	HTML         *string         `json:"html,omitempty"`
	AttachmentID *string         `json:"attachmentId,omitempty"`
	URI          *string         `json:"uri,omitempty"`
	Alt          *string         `json:"alt,omitempty"`
	Crop         *Rect2          `json:"crop,omitempty"`
	Collapsed    *bool           `json:"collapsed,omitempty"`
	Curve        *string         `json:"curve,omitempty"`
	Style        *string         `json:"style,omitempty"`
	StrokeStyle  *string         `json:"strokeStyle,omitempty"`
	Category     *string         `json:"category,omitempty"`
	Head         *string         `json:"head,omitempty"`
	StartHead    *string         `json:"startHead,omitempty"`
	EndHead      *string         `json:"endHead,omitempty"`
	From         *wireEndpoint   `json:"from,omitempty"`
	To           *wireEndpoint   `json:"to,omitempty"`
	Bends        []wirePoint     `json:"bends,omitempty"`
	Points       []wirePoint     `json:"points,omitempty"`
	Milestones   []wireMilestone `json:"milestones,omitempty"`
	Headers      []string        `json:"headers,omitempty"`
	Rows         [][]string      `json:"rows,omitempty"`
	Mode         *string         `json:"mode,omitempty"`
	AgentID      *string         `json:"agentId,omitempty"`
	Status       *string         `json:"status,omitempty"`
	Extra        ExtraFields     `json:"-"`
}

var knownWireElementKeys = map[string]struct{}{
	"id": {}, "type": {}, "shape": {}, "variant": {},
	"x": {}, "y": {}, "w": {}, "h": {}, "z": {},
	"locked": {}, "groupId": {}, "parentId": {}, "rotation": {}, "opacity": {},
	"label": {}, "text": {}, "title": {}, "body": {}, "subtitle": {},
	"highlight": {}, "icon": {}, "badge": {}, "align": {}, "fontSize": {},
	"fill": {}, "color": {}, "stroke": {}, "strokeWidth": {}, "cornerRadius": {},
	"sticker": {}, "stickerSvg": {}, "svg": {}, "html": {},
	"attachmentId": {}, "uri": {}, "alt": {}, "crop": {}, "collapsed": {},
	"curve": {}, "style": {}, "strokeStyle": {}, "category": {}, "head": {}, "startHead": {}, "endHead": {},
	"from": {}, "to": {}, "bends": {}, "points": {}, "milestones": {},
	"headers": {}, "rows": {}, "mode": {}, "agentId": {}, "status": {},
}

func decodeWireEndpoint(ep *wireEndpoint) (ArrowEndpoint, bool) {
	if ep == nil {
		return ArrowEndpoint{}, false
	}
	if ep.IsBound {
		id := strings.TrimSpace(ep.ID)
		if id == "" {
			return ArrowEndpoint{}, false
		}
		var side *AnchorSide
		if ep.Side != nil {
			if s, ok := ParseAnchorSide(*ep.Side); ok {
				side = &s
			}
		}
		return BoundEndpoint(ElementID(id), side), true
	}
	return FreeEndpoint(Point2{X: ep.X, Y: ep.Y}), true
}

func encodeWireEndpoint(ep ArrowEndpoint) *wireEndpoint {
	if ep.Bound {
		var side *string
		if ep.Side != nil {
			s := string(*ep.Side)
			side = &s
		}
		return &wireEndpoint{IsBound: true, ID: string(ep.ID), Side: side}
	}
	return &wireEndpoint{IsBound: false, X: ep.Point.X, Y: ep.Point.Y}
}

// ParseAlign parses wire text alignment (defaults to Center).
func ParseAlign(raw *string) TextAlign {
	if raw == nil {
		return TextAlignCenter
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "left":
		return TextAlignLeft
	case "right":
		return TextAlignRight
	default:
		return TextAlignCenter
	}
}

// ParseTextVariant parses wire text variant (defaults to Body).
func ParseTextVariant(raw *string) TextVariant {
	if raw == nil {
		return TextBody
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "title":
		return TextTitle
	case "subtitle":
		return TextSubtitle
	case "callout":
		return TextCallout
	default:
		return TextBody
	}
}

// ParseShapeKind parses a wire shape kind name (defaults to Card).
func ParseShapeKind(raw string) ShapeKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "card":
		return ShapeCard
	case "sticky":
		return ShapeSticky
	case "rect":
		return ShapeRect
	case "rounded":
		return ShapeRounded
	case "diamond":
		return ShapeDiamond
	case "ellipse", "circle":
		return ShapeEllipse
	case "pill":
		return ShapePill
	case "triangle":
		return ShapeTriangle
	case "cylinder":
		return ShapeCylinder
	default:
		return ShapeCard
	}
}

// ParseStrokeStyle parses a wire stroke style (defaults to Solid).
func ParseStrokeStyle(raw *string) StrokeStyle {
	if raw == nil {
		return StrokeSolid
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "dashed":
		return StrokeDashed
	case "dotted":
		return StrokeDotted
	default:
		return StrokeSolid
	}
}

// ParseArrowCurve parses a wire arrow curve (defaults to Smooth).
func ParseArrowCurve(raw *string) ArrowCurve {
	if raw == nil {
		return ArrowSmooth
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "orthogonal", "ortho":
		return ArrowOrthogonal
	case "straight":
		return ArrowStraight
	default:
		return ArrowSmooth
	}
}

func parseArrowHead(raw *string, fallback ArrowHead) ArrowHead {
	if raw == nil {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "none":
		return ArrowHeadNone
	case "diamond":
		return ArrowHeadDiamond
	case "dot":
		return ArrowHeadDot
	case "arrow":
		return ArrowHeadArrow
	default:
		return fallback
	}
}

// compactJSONObject recursively strips null-valued keys from JSON objects using json.RawMessage.
func compactJSONRaw(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw
	}
	switch trimmed[0] {
	case '{':
		var m map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return trimmed
		}
		cleaned := make(map[string]json.RawMessage, len(m))
		for k, v := range m {
			tv := bytes.TrimSpace(v)
			if bytes.Equal(tv, []byte("null")) {
				continue
			}
			cleaned[k] = compactJSONRaw(tv)
		}
		b, err := json.Marshal(cleaned)
		if err != nil {
			return trimmed
		}
		return b
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return trimmed
		}
		for i := range arr {
			arr[i] = compactJSONRaw(arr[i])
		}
		b, err := json.Marshal(arr)
		if err != nil {
			return trimmed
		}
		return b
	default:
		var buf bytes.Buffer
		if err := json.Compact(&buf, trimmed); err == nil {
			return buf.Bytes()
		}
		return trimmed
	}
}

// jsonMergeDiff computes an RFC 7396 JSON Merge Patch between before and after objects.
func jsonMergeDiff(before, after json.RawMessage) json.RawMessage {
	tb := bytes.TrimSpace(before)
	ta := bytes.TrimSpace(after)
	if len(tb) == 0 || tb[0] != '{' || len(ta) == 0 || ta[0] != '{' {
		return ta
	}
	var prevMap, nextMap map[string]json.RawMessage
	if err := json.Unmarshal(tb, &prevMap); err != nil {
		return ta
	}
	if err := json.Unmarshal(ta, &nextMap); err != nil {
		return ta
	}
	patch := make(map[string]json.RawMessage)
	for k := range prevMap {
		if _, ok := nextMap[k]; !ok {
			patch[k] = json.RawMessage("null")
		}
	}
	for k, nextV := range nextMap {
		nt := bytes.TrimSpace(nextV)
		prevV, existed := prevMap[k]
		if existed {
			pt := bytes.TrimSpace(prevV)
			if jsonRawEqual(pt, nt) {
				continue
			}
			if len(pt) > 0 && pt[0] == '{' && len(nt) > 0 && nt[0] == '{' {
				patch[k] = jsonMergeDiff(pt, nt)
				continue
			}
		}
		patch[k] = nt
	}
	b, err := json.Marshal(patch)
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}

func jsonRawEqual(a, b json.RawMessage) bool {
	ca := compactJSONRaw(a)
	cb := compactJSONRaw(b)
	return bytes.Equal(ca, cb)
}

func sortedMapKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

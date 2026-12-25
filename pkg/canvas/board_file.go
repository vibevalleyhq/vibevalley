package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// BoardCodecError represents strict parse/serialize errors for structure/board.json.
type boardCodecError struct {
	Kind string // "invalid_json", "root_not_object", "serialize"
	Err  error
}

func (e *boardCodecError) Error() string {
	switch e.Kind {
	case "root_not_object":
		return "board JSON root must be an object"
	case "serialize":
		return fmt.Sprintf("serialize board JSON: %v", e.Err)
	default:
		return fmt.Sprintf("invalid board JSON: %v", e.Err)
	}
}

func (e *boardCodecError) Unwrap() error { return e.Err }

type orderedElementEntry struct {
	id  string
	raw json.RawMessage
}

type boardFileParsed struct {
	version    *int64
	grid       json.RawMessage
	theme      *string
	background *string
	viewport   json.RawMessage
	elements   []orderedElementEntry
	extra      ExtraFields
}

// parseOrderedElements decodes a JSON object preserving file key order and ignoring non-object values.
func parseOrderedElements(raw json.RawMessage) []orderedElementEntry {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil
	}
	var out []orderedElementEntry
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			break
		}
		key, ok := keyTok.(string)
		if !ok {
			break
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			break
		}
		tv := bytes.TrimSpace(val)
		if len(tv) > 0 && tv[0] == '{' {
			out = append(out, orderedElementEntry{id: key, raw: tv})
		}
	}
	return out
}

func decodeBoardFileStruct(raw string) (boardFileParsed, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return boardFileParsed{}, nil
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &rawMap); err != nil {
		// Distinguish non-object valid JSON from invalid JSON.
		var probe json.RawMessage
		if err2 := json.Unmarshal([]byte(trimmed), &probe); err2 == nil {
			return boardFileParsed{}, &boardCodecError{Kind: "root_not_object"}
		}
		return boardFileParsed{}, &boardCodecError{Kind: "invalid_json", Err: err}
	}
	if rawMap == nil {
		return boardFileParsed{}, &boardCodecError{Kind: "root_not_object"}
	}

	var out boardFileParsed
	for k, v := range rawMap {
		tv := bytes.TrimSpace(v)
		switch k {
		case "version":
			var ver int64
			if json.Unmarshal(tv, &ver) == nil {
				out.version = &ver
			}
		case "grid":
			out.grid = tv
		case "theme":
			var s string
			if json.Unmarshal(tv, &s) == nil {
				out.theme = &s
			}
		case "background":
			var s string
			if json.Unmarshal(tv, &s) == nil {
				out.background = &s
			}
		case "viewport":
			out.viewport = tv
		case "elements":
			out.elements = parseOrderedElements(tv)
		default:
			if out.extra == nil {
				out.extra = make(ExtraFields)
			}
			out.extra[k] = tv
		}
	}
	return out, nil
}

// GridStyleFromRaw decodes a JSON boolean or string into a GridStyle.
func gridStyleFromRawImpl(raw json.RawMessage) GridStyle {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return GridArchitectural
	}
	var b bool
	if json.Unmarshal(trimmed, &b) == nil {
		if !b {
			return GridNone
		}
		return GridArchitectural
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "dots", "dot":
			return GridDots
		case "none", "off", "false":
			return GridNone
		default:
			return GridArchitectural
		}
	}
	return GridArchitectural
}

// GridStyleStr returns the canonical wire name for grid.
func gridStyleStr(grid GridStyle) string {
	switch grid {
	case GridDots:
		return "dots"
	case GridNone:
		return "none"
	default:
		return "architectural"
	}
}

// ViewportFromRaw decodes a JSON viewport object with defaults (0, 0, 1).
func viewportFromRawImpl(raw json.RawMessage) BoardViewport {
	vp := defaultBoardViewport()
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return vp
	}
	var obj struct {
		X    *float64 `json:"x"`
		Y    *float64 `json:"y"`
		Zoom *float64 `json:"zoom"`
	}
	if json.Unmarshal(trimmed, &obj) != nil {
		return vp
	}
	if obj.X != nil {
		vp.X = *obj.X
	}
	if obj.Y != nil {
		vp.Y = *obj.Y
	}
	if obj.Zoom != nil && *obj.Zoom > 0 {
		vp.Zoom = *obj.Zoom
	}
	return vp
}

func boardFileToDoc(file boardFileParsed, title string, seq int64, normalizeZ bool) BoardDoc {
	doc := DefaultBoardDoc()
	if file.version != nil {
		doc.Version = *file.version
	}
	if file.theme != nil {
		doc.Theme = file.theme
	}
	doc.Viewport = ViewportFromRaw(file.viewport)
	doc.Seq = seq
	doc.Extra = file.extra
	doc.Meta.Title = title
	doc.Meta.Grid = GridStyleFromRaw(file.grid)
	doc.Meta.Background = file.background

	for _, item := range file.elements {
		if el, err := DecodeElementRaw(item.id, seq, item.raw); err == nil {
			if normalizeZ && el.Z == 0 {
				el.Z = int32(len(doc.Elements) + 1)
			}
			doc.Elements = append(doc.Elements, el)
		}
	}
	if normalizeZ {
		doc.SortByZ()
	}
	return doc
}

// ParseBoardJSON strictly parses structure/board.json into a BoardDoc.
func parseBoardJSONImpl(raw string) (BoardDoc, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultBoardDoc(), nil
	}
	file, err := decodeBoardFileStruct(trimmed)
	if err != nil {
		return BoardDoc{}, err
	}
	return boardFileToDoc(file, "", 0, false), nil
}

// DecodeBoardJSON tolerantly decodes structure/board.json into a sorted BoardDoc.
func decodeBoardJSON(raw, title string, seq int64) BoardDoc {
	file, err := decodeBoardFileStruct(raw)
	if err != nil {
		file = boardFileParsed{}
	}
	return boardFileToDoc(file, title, seq, true)
}

// EncodeBoardJSON serializes doc to canonical pretty-printed structure/board.json with trailing newline.
func encodeBoardJSONImpl(doc *BoardDoc) (string, error) {
	root := make(map[string]json.RawMessage)
	maps.Copy(root, doc.Extra)
	verB, _ := json.Marshal(doc.Version)
	root["version"] = verB
	gridB, _ := json.Marshal(gridStyleStr(doc.Meta.Grid))
	root["grid"] = gridB
	if doc.Theme != nil {
		b, _ := json.Marshal(*doc.Theme)
		root["theme"] = b
	}
	if doc.Meta.Background != nil {
		b, _ := json.Marshal(*doc.Meta.Background)
		root["background"] = b
	}
	vpB, _ := json.Marshal(doc.Viewport)
	root["viewport"] = vpB

	// Preserve doc.Elements ordering inside the elements JSON object.
	var elBuf bytes.Buffer
	elBuf.WriteByte('{')
	for i := range doc.Elements {
		if i > 0 {
			elBuf.WriteByte(',')
		}
		keyB, _ := json.Marshal(string(doc.Elements[i].ID))
		elBuf.Write(keyB)
		elBuf.WriteByte(':')
		elBuf.Write(EncodeElementRaw(&doc.Elements[i]))
	}
	elBuf.WriteByte('}')
	root["elements"] = elBuf.Bytes()

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", &boardCodecError{Kind: "serialize", Err: err}
	}
	return string(out) + "\n", nil
}

// EncodeBoardMetaRaw builds the canonical board/meta JSON object stored in CRDT entries.
func encodeBoardMetaRawImpl(doc *BoardDoc) json.RawMessage {
	type metaPayload struct {
		Grid       string        `json:"grid"`
		Theme      *string       `json:"theme,omitempty"`
		Background *string       `json:"background,omitempty"`
		Viewport   BoardViewport `json:"viewport"`
	}
	b, err := json.Marshal(metaPayload{
		Grid:       gridStyleStr(doc.Meta.Grid),
		Theme:      doc.Theme,
		Background: doc.Meta.Background,
		Viewport:   doc.Viewport,
	})
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}

func makeJSONEntry(path, value string, seq int64) WhiteboardEntry {
	val := value
	return WhiteboardEntry{
		NoteID:    "",
		Path:      path,
		Kind:      EntryKindJson,
		Mime:      "application/json",
		Size:      int64(len(value)),
		Rev:       seq,
		UpdatedBy: "user",
		Updated:   0,
		Value:     &val,
	}
}

// BoardFileEntries converts a raw structure/board.json into one board/meta entry followed
// by one elements/<id> entry per valid object element in file order.
func boardFileEntries(raw, title string, seq int64) []WhiteboardEntry {
	file, err := decodeBoardFileStruct(raw)
	if err != nil {
		file = boardFileParsed{}
	}
	gridRaw := json.RawMessage(`"architectural"`)
	if len(file.grid) > 0 {
		var b bool
		var s string
		if json.Unmarshal(file.grid, &b) == nil || json.Unmarshal(file.grid, &s) == nil {
			gridRaw = file.grid
		}
	}
	vp := ViewportFromRaw(file.viewport)
	type metaEntryPayload struct {
		Title    string          `json:"title"`
		Grid     json.RawMessage `json:"grid"`
		Viewport BoardViewport   `json:"viewport"`
	}
	metaB, _ := json.Marshal(metaEntryPayload{
		Title:    title,
		Grid:     gridRaw,
		Viewport: vp,
	})
	entries := make([]WhiteboardEntry, 0, len(file.elements)+1)
	entries = append(entries, makeJSONEntry("board/meta", string(metaB), seq))
	for _, item := range file.elements {
		var compact bytes.Buffer
		if json.Compact(&compact, item.raw) == nil {
			entries = append(entries, makeJSONEntry("elements/"+item.id, compact.String(), seq))
		} else {
			entries = append(entries, makeJSONEntry("elements/"+item.id, string(item.raw), seq))
		}
	}
	return entries
}

package canvas

import (
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"
)

// ExportBounds computes the padded world bounding box enclosing all elements, container titles, and presences.
func exportBoundsImpl(doc *BoardDoc) Rect2 {
	raw, ok := doc.ContentBounds()
	if !ok {
		raw = Rect2{X: 0, Y: 0, W: 960, H: 540}
	}
	out := raw.Expand(48.0)
	for i := range doc.Elements {
		if cont, ok := doc.Elements[i].Kind.(*ContainerElement); ok && strings.TrimSpace(cont.Title) != "" {
			out = out.Union(Rect2{X: cont.X - 12.0, Y: cont.Y - 34.0, W: cont.W + 24.0, H: cont.H + 46.0})
		}
	}
	for i := range doc.Presences {
		p := &doc.Presences[i]
		if r, ok := p.RegionRect(); ok {
			out = out.Union(r.Expand(18.0))
		}
		if !p.HasCursor {
			continue
		}
		statusMsg := ""
		if p.Status != nil {
			statusMsg = strings.TrimSpace(*p.Status)
		}
		var pillW float64
		if statusMsg != "" && utf8.RuneCountInString(statusMsg) > 14 {
			pillW = clampF64(MeasureTextSpan(statusMsg, 12.5, false)+56.0, 160.0, 580.0)
		} else if statusMsg != "" {
			pillW = math.Max(MeasureTextSpan(p.Name+" · "+statusMsg, 11.5, true)+28.0, 70.0)
		} else {
			pillW = math.Max(MeasureTextSpan(p.Name, 11.5, true)+28.0, 70.0)
		}
		pr := Rect2{X: p.X - 16.0, Y: p.Y - 16.0, W: pillW + 36.0, H: 62.0}
		out = out.Union(pr)
	}
	return Rect2{
		X: math.Floor(out.X),
		Y: math.Floor(out.Y),
		W: math.Ceil(math.Max(out.W, 320.0)),
		H: math.Ceil(math.Max(out.H, 240.0)),
	}
}

// ExportJSON exports doc to a pretty-printed JSON payload matching v-whiteboard's export_json.
func exportJSONImpl(doc *BoardDoc) (string, error) {
	elements := make([]json.RawMessage, 0, len(doc.Elements))
	for i := range doc.Elements {
		raw := EncodeElementRaw(&doc.Elements[i])
		if len(raw) > 0 {
			elements = append(elements, raw)
		}
	}
	presences := doc.Presences
	if presences == nil {
		presences = []Presence{}
	}
	type exportPayload struct {
		Meta      BoardMeta         `json:"meta"`
		Elements  []json.RawMessage `json:"elements"`
		Presences []Presence        `json:"presences"`
		Seq       int64             `json:"seq"`
	}
	b, err := json.MarshalIndent(exportPayload{
		Meta:      doc.Meta,
		Elements:  elements,
		Presences: presences,
		Seq:       doc.Seq,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

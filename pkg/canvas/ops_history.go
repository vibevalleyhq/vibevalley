package canvas

import (
	"math"
	"strings"
)

func ApplyHistoryStep(doc *BoardDoc, entry *HistoryEntry, isUndo, includeIfRev bool) []WhiteboardWriteInput {
	var writes []WhiteboardWriteInput
	for i := range entry.ElementDeltas {
		d := &entry.ElementDeltas[i]
		target := d.After
		if isUndo {
			target = d.Before
		}
		var currentRev int64
		if existing := doc.Element(d.ID); existing != nil {
			currentRev = existing.Rev
		}
		if target != nil {
			restored := target.Clone()
			restored.Rev = currentRev
			writes = append(writes, EncodeElementWrite(&restored, includeIfRev))
			retainElements(doc, func(e *ElementRecord) bool { return e.ID != d.ID })
			doc.Elements = append(doc.Elements, restored)
		} else {
			retainElements(doc, func(e *ElementRecord) bool { return e.ID != d.ID })
			writes = append(writes, EncodeElementDelete(d.ID, currentRev, includeIfRev))
		}
	}
	if entry.MetaChange != nil {
		m := entry.MetaChange.After
		if isUndo {
			m = entry.MetaChange.Before
		}
		doc.Meta = m.Clone()
		writes = append(writes, EncodeMetaWrite(&doc.Meta))
	}
	doc.SortByZ()
	return writes
}

// ApplyRemoteEntries merges remote store updates and deletes into doc, returning deleted element IDs.
func ApplyRemoteEntries(doc *BoardDoc, updated []WhiteboardEntry, deletedPaths []string, nextSeq int64) []ElementID {
	if nextSeq > doc.Seq {
		doc.Seq = nextSeq
	}
	var removedIDs []ElementID
	for _, path := range deletedPaths {
		if after, ok := strings.CutPrefix(path, "elements/"); ok {
			eid := ElementID(after)
			retainElements(doc, func(e *ElementRecord) bool { return e.ID != eid })
			removedIDs = append(removedIDs, eid)
		} else if after, ok := strings.CutPrefix(path, "presence/"); ok {
			pid := after
			retainPresences(doc, func(p *Presence) bool { return p.ID != pid })
		}
	}
	for i := range updated {
		entry := &updated[i]
		if entry.Value == nil {
			continue
		}
		raw := *entry.Value
		switch {
		case entry.Path == "board/meta":
			if m, err := DecodeMeta(raw); err == nil {
				doc.Meta = m
			}
		case strings.HasPrefix(entry.Path, "elements/"):
			id := strings.TrimPrefix(entry.Path, "elements/")
			if el, err := DecodeElement(id, entry.Rev, raw); err == nil {
				if el.Z == 0 {
					if old := doc.Element(el.ID); old != nil {
						el.Z = old.Z
					} else {
						el.Z = doc.NextZ()
					}
				}
				retainElements(doc, func(e *ElementRecord) bool { return e.ID != el.ID })
				doc.Elements = append(doc.Elements, el)
			}
		case strings.HasPrefix(entry.Path, "presence/"):
			pid := strings.TrimPrefix(entry.Path, "presence/")
			if p, err := DecodePresence(pid, entry.Rev, raw); err == nil {
				retainPresences(doc, func(existing *Presence) bool { return existing.ID != p.ID })
				doc.Presences = append(doc.Presences, p)
			}
		}
	}
	doc.SortByZ()
	return removedIDs
}

// MakeStickyOrShape constructs a standard card, sticky note, or geometric shape record.
func MakeStickyOrShape(id string, x, y float64, shape ShapeKind, title, body string, fill WbFill) ElementRecord {
	h := 88.0
	if shape == ShapeSticky || shape == ShapeCard {
		h = 112.0
	}
	return NewElementRecord(ElementID(id), &ShapeElement{
		X:           x,
		Y:           y,
		W:           184.0,
		H:           h,
		Shape:       shape,
		Title:       title,
		Body:        body,
		Fill:        fill,
		StrokeStyle: StrokeSolid,
		Align:       TextAlignCenter,
	})
}

func retainElements(doc *BoardDoc, keep func(*ElementRecord) bool) {
	dst := doc.Elements[:0]
	for i := range doc.Elements {
		if keep(&doc.Elements[i]) {
			dst = append(dst, doc.Elements[i])
		}
	}
	doc.Elements = dst
}

func retainPresences(doc *BoardDoc, keep func(*Presence) bool) {
	dst := doc.Presences[:0]
	for i := range doc.Presences {
		if keep(&doc.Presences[i]) {
			dst = append(dst, doc.Presences[i])
		}
	}
	doc.Presences = dst
}

func idSet(ids []ElementID) map[ElementID]struct{} {
	m := make(map[ElementID]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	return m
}

func remEuclid(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += math.Abs(b)
	}
	return r
}

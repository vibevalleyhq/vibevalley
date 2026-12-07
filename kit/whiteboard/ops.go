package whiteboard

import (
	"fmt"
	"math"
	"strings"
)

// DefaultHistoryLimit is the default maximum undo stack depth.
const DefaultHistoryLimit = 200

// ZOrderDir controls z-ordering mutations.
type ZOrderDir uint8

const (
	ZOrderFront ZOrderDir = iota
	ZOrderBack
	ZOrderForward
	ZOrderBackward
)

// BoardCommandKind identifies the mutation carried by a BoardCommand.
type BoardCommandKind uint8

const (
	CmdCreateElements BoardCommandKind = iota + 1
	CmdDeleteElements
	CmdMoveElements
	CmdSetBounds
	CmdSetRotation
	CmdUpdateElement
	CmdReorderZOrder
	CmdGroupSelection
	CmdUngroupSelection
	CmdSetLocked
	CmdWrapInContainer
	CmdDuplicateSelection
	CmdApplyDoc
	CmdUpdateMeta
)

// RotationChange pairs an element ID with a target rotation in degrees.
type RotationChange struct {
	ID  ElementID
	Deg float64
}

// BoardCommand represents a high-level undoable board mutation.
type BoardCommand struct {
	Kind                     BoardCommandKind
	Elements                 []ElementRecord
	IDs                      []ElementID
	Deltas                   []MoveDelta
	IncludeContainerChildren bool
	ID                       ElementID
	Rect                     Rect2
	Rotations                []RotationChange
	Updated                  *ElementRecord
	Dir                      ZOrderDir
	Locked                   bool
	Title                    string
	Doc                      *BoardDoc
	Meta                     BoardMeta
}

// ElementDelta captures before/after state of a single element for undo/redo.
type ElementDelta struct {
	ID     ElementID
	Before *ElementRecord
	After  *ElementRecord
}

// MetaChange captures before/after BoardMeta for undo/redo.
type MetaChange struct {
	Before BoardMeta
	After  BoardMeta
}

// HistoryEntry is one atomic undo/redo step.
type HistoryEntry struct {
	Label         string
	CoalesceKey   *string
	ElementDeltas []ElementDelta
	MetaChange    *MetaChange
}

// UndoHistory maintains a bounded undo/redo stack with gesture coalescing.
type UndoHistory struct {
	limit int
	undo  []HistoryEntry
	redo  []HistoryEntry
}

// NewUndoHistory creates an UndoHistory with capacity max(limit, 1).
func NewUndoHistory(limit int) UndoHistory {
	if limit < 1 {
		limit = 1
	}
	return UndoHistory{
		limit: limit,
		undo:  make([]HistoryEntry, 0, limit),
	}
}

// DefaultUndoHistory creates an UndoHistory with DefaultHistoryLimit.
func DefaultUndoHistory() UndoHistory {
	return NewUndoHistory(DefaultHistoryLimit)
}

func (h *UndoHistory) CanUndo() bool { return len(h.undo) > 0 }
func (h *UndoHistory) CanRedo() bool { return len(h.redo) > 0 }
func (h *UndoHistory) UndoLen() int  { return len(h.undo) }
func (h *UndoHistory) RedoLen() int  { return len(h.redo) }

// Push records entry onto the undo stack, coalescing matching keys and clearing redo.
func (h *UndoHistory) Push(entry HistoryEntry) {
	if len(entry.ElementDeltas) == 0 && entry.MetaChange == nil {
		return
	}
	if h.limit < 1 {
		h.limit = DefaultHistoryLimit
	}
	h.redo = h.redo[:0]
	if entry.CoalesceKey != nil && len(h.undo) > 0 {
		back := &h.undo[len(h.undo)-1]
		if back.CoalesceKey != nil && *back.CoalesceKey == *entry.CoalesceKey && sameDeltaIDs(back.ElementDeltas, entry.ElementDeltas) {
			for i := range entry.ElementDeltas {
				dNew := &entry.ElementDeltas[i]
				for j := range back.ElementDeltas {
					if back.ElementDeltas[j].ID == dNew.ID {
						if dNew.After != nil {
							cp := dNew.After.Clone()
							back.ElementDeltas[j].After = &cp
						} else {
							back.ElementDeltas[j].After = nil
						}
						break
					}
				}
			}
			return
		}
	}
	if len(h.undo) >= h.limit {
		copy(h.undo, h.undo[1:])
		h.undo = h.undo[:len(h.undo)-1]
	}
	h.undo = append(h.undo, entry)
}

// PopUndo pops the top undo entry and pushes it onto redo.
func (h *UndoHistory) PopUndo() (HistoryEntry, bool) {
	if len(h.undo) == 0 {
		return HistoryEntry{}, false
	}
	entry := h.undo[len(h.undo)-1]
	h.undo = h.undo[:len(h.undo)-1]
	h.redo = append(h.redo, entry)
	return entry, true
}

// PopRedo pops the top redo entry and pushes it back onto undo.
func (h *UndoHistory) PopRedo() (HistoryEntry, bool) {
	if len(h.redo) == 0 {
		return HistoryEntry{}, false
	}
	entry := h.redo[len(h.redo)-1]
	h.redo = h.redo[:len(h.redo)-1]
	h.undo = append(h.undo, entry)
	return entry, true
}

func sameDeltaIDs(a, b []ElementDelta) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		found := false
		for j := range b {
			if b[j].ID == a[i].ID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// ApplyResult carries store writes and optional updated selection produced by ApplyCommand.
type ApplyResult struct {
	Writes      []WhiteboardWriteInput
	SelectedIDs *[]ElementID
}

// ApplyCommand executes cmd against doc, optionally pushes an undo entry, and returns store writes.
func ApplyCommand(doc *BoardDoc, history *UndoHistory, cmd BoardCommand, coalesceKey *string, includeIfRev bool) ApplyResult {
	var deltas []ElementDelta
	var writes []WhiteboardWriteInput
	var metaChange *MetaChange
	var selectedIDs *[]ElementID
	label := ""

	switch cmd.Kind {
	case CmdCreateElements:
		label = "Create"
		createdIDs := make([]ElementID, 0, len(cmd.Elements))
		nextZ := doc.NextZ()
		lookup := doc.RectLookup()
		for _, item := range cmd.Elements {
			el := item.Clone()
			if el.Z == 0 {
				el.Z = nextZ
				nextZ++
			}
			if el.ParentID == nil && !el.IsContainer() && !el.IsArrow() {
				center := el.BBox(lookup).Center()
				if cid, ok := ContainerAtPoint(doc, lookup, center, nil); ok {
					el.ParentID = &cid
				}
			}
			createdIDs = append(createdIDs, el.ID)
			writes = append(writes, EncodeElementWrite(&el, false))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: nil, After: &after})
			retainElements(doc, func(e *ElementRecord) bool { return e.ID != el.ID })
			doc.Elements = append(doc.Elements, el)
		}
		doc.SortByZ()
		selectedIDs = &createdIDs

	case CmdDeleteElements:
		label = "Delete"
		targetSet := make(map[ElementID]struct{}, len(cmd.IDs))
		for _, id := range cmd.IDs {
			targetSet[id] = struct{}{}
		}
		// Cascade-delete unlocked arrows bound to any deleted element.
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if el.Locked {
				continue
			}
			if _, exists := targetSet[el.ID]; exists {
				continue
			}
			if arr, ok := el.Kind.(*ArrowElement); ok {
				_, fromDel := targetSet[arr.From.ID]
				_, toDel := targetSet[arr.To.ID]
				if (arr.From.Bound && fromDel) || (arr.To.Bound && toDel) {
					targetSet[el.ID] = struct{}{}
				}
			}
		}
		deletedSet := make(map[ElementID]struct{})
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, targeted := targetSet[el.ID]; targeted && !el.Locked {
				before := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: nil})
				writes = append(writes, EncodeElementDelete(el.ID, el.Rev, includeIfRev))
				deletedSet[el.ID] = struct{}{}
			}
		}
		retainElements(doc, func(e *ElementRecord) bool {
			_, del := deletedSet[e.ID]
			return !del
		})
		empty := []ElementID{}
		selectedIDs = &empty

	case CmdMoveElements:
		label = "Move"
		perID := make(map[ElementID]Vec2, len(cmd.Deltas))
		roots := make([]ElementID, 0, len(cmd.Deltas))
		for _, md := range cmd.Deltas {
			if _, exists := perID[md.ID]; !exists {
				roots = append(roots, md.ID)
			}
			perID[md.ID] = md.Delta
		}
		if cmd.IncludeContainerChildren {
			expanded := ExpandWithChildren(doc, roots)
			for _, cid := range expanded {
				if _, exists := perID[cid]; exists {
					continue
				}
				if el := doc.Element(cid); el != nil && el.ParentID != nil {
					if d, ok := perID[*el.ParentID]; ok {
						perID[cid] = d
					}
				}
			}
		}
		baseLookup := doc.RectLookup()
		type contBox struct {
			id   ElementID
			rect Rect2
		}
		var staticContainers []contBox
		for i := range doc.Elements {
			c := &doc.Elements[i]
			if _, moving := perID[c.ID]; c.IsContainer() && !moving {
				if r, ok := baseLookup[c.ID]; ok {
					staticContainers = append(staticContainers, contBox{id: c.ID, rect: r})
				}
			}
		}
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if el.Locked {
				continue
			}
			delta, moving := perID[el.ID]
			if !moving {
				continue
			}
			before := el.Clone()
			el.Translate(delta.X, delta.Y)
			parentMoving := false
			if el.ParentID != nil {
				_, parentMoving = perID[*el.ParentID]
			}
			if !el.IsContainer() && !el.IsArrow() && !parentMoving {
				r := el.BBox(baseLookup)
				newCenter := Point2{X: r.Center().X + delta.X, Y: r.Center().Y + delta.Y}
				el.ParentID = nil
				for j := len(staticContainers) - 1; j >= 0; j-- {
					if staticContainers[j].rect.ContainsPoint(newCenter) {
						cid := staticContainers[j].id
						el.ParentID = &cid
						break
					}
				}
			}
			writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
		}

	case CmdSetBounds:
		label = "Resize"
		if el := doc.Element(cmd.ID); el != nil && !el.Locked {
			before := el.Clone()
			if el.SetBounds(cmd.Rect) {
				writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: cmd.ID, Before: &before, After: &after})
			}
		}

	case CmdSetRotation:
		label = "Rotate"
		for _, ch := range cmd.Rotations {
			if el := doc.Element(ch.ID); el != nil && !el.Locked {
				before := el.Clone()
				el.RotationDeg = remEuclid(ch.Deg, 360.0)
				writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: ch.ID, Before: &before, After: &after})
			}
		}

	case CmdUpdateElement:
		label = "Update"
		if cmd.Updated != nil {
			if el := doc.Element(cmd.Updated.ID); el != nil {
				before := el.Clone()
				updated := cmd.Updated.Clone()
				updated.Rev = before.Rev
				writes = append(writes, EncodeElementPatch(&before, &updated, includeIfRev))
				*el = updated.Clone()
				deltas = append(deltas, ElementDelta{ID: updated.ID, Before: &before, After: &updated})
			}
		}

	case CmdReorderZOrder:
		label = "Reorder"
		set := idSet(cmd.IDs)
		minZ, maxZ := int32(1), int32(1)
		if len(doc.Elements) > 0 {
			minZ, maxZ = doc.Elements[0].Z, doc.Elements[0].Z
			for i := 1; i < len(doc.Elements); i++ {
				if doc.Elements[i].Z < minZ {
					minZ = doc.Elements[i].Z
				}
				if doc.Elements[i].Z > maxZ {
					maxZ = doc.Elements[i].Z
				}
			}
		}
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, ok := set[el.ID]; !ok {
				continue
			}
			before := el.Clone()
			switch cmd.Dir {
			case ZOrderFront:
				el.Z = maxZ + 1
			case ZOrderBack:
				el.Z = minZ - 1
			case ZOrderForward:
				el.Z += 2
			case ZOrderBackward:
				el.Z -= 2
			}
			writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
		}
		doc.SortByZ()

	case CmdGroupSelection:
		label = "Group"
		if len(cmd.IDs) >= 2 {
			gid := fmt.Sprintf("grp-%d", doc.NextZ())
			set := idSet(cmd.IDs)
			for i := range doc.Elements {
				el := &doc.Elements[i]
				if _, ok := set[el.ID]; !ok {
					continue
				}
				before := el.Clone()
				g := gid
				el.GroupID = &g
				writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
			}
		}

	case CmdUngroupSelection:
		label = "Ungroup"
		set := idSet(cmd.IDs)
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, ok := set[el.ID]; ok && el.GroupID != nil {
				before := el.Clone()
				el.GroupID = nil
				writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
			}
		}

	case CmdSetLocked:
		if cmd.Locked {
			label = "Lock"
		} else {
			label = "Unlock"
		}
		set := idSet(cmd.IDs)
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, ok := set[el.ID]; ok && el.Locked != cmd.Locked {
				before := el.Clone()
				el.Locked = cmd.Locked
				writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
			}
		}

	case CmdWrapInContainer:
		label = "Wrap container"
		lookup := doc.RectLookup()
		var rects []Rect2
		for _, id := range cmd.IDs {
			if r, ok := lookup[id]; ok {
				rects = append(rects, r)
			}
		}
		if len(rects) > 0 {
			union := rects[0]
			for _, r := range rects[1:] {
				union = union.Union(r)
			}
			union = union.Expand(36.0)
			n := doc.NextZ()
			if n < 1 {
				n = 1
			}
			var cid ElementID
			for {
				cand := ElementID(fmt.Sprintf("zone-%d", n))
				if doc.Element(cand) == nil {
					cid = cand
					break
				}
				n++
			}
			container := NewElementRecord(cid, &ContainerElement{
				X:         union.X,
				Y:         union.Y - 16.0,
				W:         math.Max(union.W, 240.0),
				H:         union.H + 16.0,
				Title:     cmd.Title,
				Fill:      FillSide,
				Collapsed: false,
			})
			minZ := int32(1)
			if len(doc.Elements) > 0 {
				minZ = doc.Elements[0].Z
				for i := 1; i < len(doc.Elements); i++ {
					if doc.Elements[i].Z < minZ {
						minZ = doc.Elements[i].Z
					}
				}
			}
			container.Z = minZ - 1
			writes = append(writes, EncodeElementWrite(&container, false))
			afterCont := container.Clone()
			deltas = append(deltas, ElementDelta{ID: cid, Before: nil, After: &afterCont})
			doc.Elements = append(doc.Elements, container)

			set := idSet(cmd.IDs)
			for i := range doc.Elements {
				el := &doc.Elements[i]
				if _, ok := set[el.ID]; ok && !el.IsContainer() {
					before := el.Clone()
					p := cid
					el.ParentID = &p
					writes = append(writes, EncodeElementPatch(&before, el, includeIfRev))
					after := el.Clone()
					deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
				}
			}
			doc.SortByZ()
			sel := []ElementID{cid}
			selectedIDs = &sel
		}

	case CmdDuplicateSelection:
		label = "Duplicate"
		set := idSet(cmd.IDs)
		idMap := make(map[ElementID]ElementID, len(cmd.IDs))
		usedNew := make(map[ElementID]struct{}, len(cmd.IDs))
		nextZ := doc.NextZ()
		copySeq := nextZ
		if copySeq < 1 {
			copySeq = 1
		}
		for _, oldID := range cmd.IDs {
			var cand ElementID
			for {
				cand = ElementID(fmt.Sprintf("%s-copy-%d", oldID, copySeq))
				copySeq++
				if doc.Element(cand) == nil {
					if _, taken := usedNew[cand]; !taken {
						break
					}
				}
			}
			idMap[oldID] = cand
			usedNew[cand] = struct{}{}
		}
		var copies []ElementRecord
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, ok := set[el.ID]; !ok {
				continue
			}
			cloned := el.Clone()
			if nid, ok := idMap[el.ID]; ok {
				cloned.ID = nid
			}
			cloned.Rev = 0
			cloned.Z = nextZ
			nextZ++
			if cloned.ParentID != nil {
				if newParent, ok := idMap[*cloned.ParentID]; ok {
					p := newParent
					cloned.ParentID = &p
				}
			}
			cloned.Translate(28.0, 28.0)
			if arr, ok := cloned.Kind.(*ArrowElement); ok {
				if arr.From.Bound {
					if mapped, ok := idMap[arr.From.ID]; ok {
						arr.From.ID = mapped
					}
				}
				if arr.To.Bound {
					if mapped, ok := idMap[arr.To.ID]; ok {
						arr.To.ID = mapped
					}
				}
			}
			copies = append(copies, cloned)
		}
		newSel := make([]ElementID, 0, len(copies))
		for _, c := range copies {
			newSel = append(newSel, c.ID)
			writes = append(writes, EncodeElementWrite(&c, false))
			after := c.Clone()
			deltas = append(deltas, ElementDelta{ID: c.ID, Before: nil, After: &after})
			doc.Elements = append(doc.Elements, c)
		}
		doc.SortByZ()
		selectedIDs = &newSel

	case CmdApplyDoc:
		label = "Template"
		if cmd.Doc != nil {
			nextDoc := cmd.Doc.Clone()
			nextIDs := make(map[ElementID]struct{}, len(nextDoc.Elements))
			for i := range nextDoc.Elements {
				nextIDs[nextDoc.Elements[i].ID] = struct{}{}
			}
			for i := range doc.Elements {
				prev := &doc.Elements[i]
				if _, kept := nextIDs[prev.ID]; !kept {
					writes = append(writes, EncodeElementDelete(prev.ID, prev.Rev, includeIfRev))
					before := prev.Clone()
					deltas = append(deltas, ElementDelta{ID: prev.ID, Before: &before, After: nil})
				}
			}
			for i := range nextDoc.Elements {
				nextEl := &nextDoc.Elements[i]
				var before *ElementRecord
				if old := doc.Element(nextEl.ID); old != nil {
					cp := old.Clone()
					before = &cp
				}
				writes = append(writes, EncodeElementWrite(nextEl, false))
				after := nextEl.Clone()
				deltas = append(deltas, ElementDelta{ID: nextEl.ID, Before: before, After: &after})
			}
			if !doc.Meta.Equal(nextDoc.Meta) {
				metaChange = &MetaChange{Before: doc.Meta.Clone(), After: nextDoc.Meta.Clone()}
				writes = append(writes, EncodeMetaWrite(&nextDoc.Meta))
			}
			doc.Meta = nextDoc.Meta
			doc.Elements = nextDoc.Elements
			doc.SortByZ()
			empty := []ElementID{}
			selectedIDs = &empty
		}

	case CmdUpdateMeta:
		label = "Board meta"
		if !doc.Meta.Equal(cmd.Meta) {
			metaChange = &MetaChange{Before: doc.Meta.Clone(), After: cmd.Meta.Clone()}
			doc.Meta = cmd.Meta.Clone()
			writes = append(writes, EncodeMetaWrite(&doc.Meta))
		}
	}

	if history != nil {
		history.Push(HistoryEntry{
			Label:         label,
			CoalesceKey:   cloneStrPtr(coalesceKey),
			ElementDeltas: deltas,
			MetaChange:    metaChange,
		})
	}

	return ApplyResult{Writes: writes, SelectedIDs: selectedIDs}
}

// ApplyHistoryStep replays an undo or redo HistoryEntry against doc using live element revs.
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
		if strings.HasPrefix(path, "elements/") {
			eid := ElementID(strings.TrimPrefix(path, "elements/"))
			retainElements(doc, func(e *ElementRecord) bool { return e.ID != eid })
			removedIDs = append(removedIDs, eid)
		} else if strings.HasPrefix(path, "presence/") {
			pid := strings.TrimPrefix(path, "presence/")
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

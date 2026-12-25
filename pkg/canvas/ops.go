package canvas

import (
	"fmt"
	"math"
	"slices"
)

// DefaultHistoryLimit is the default maximum undo stack depth.
const defaultHistoryLimit = 200

// BoardCommandKind identifies the mutation carried by a BoardCommand.
type boardCommandKind uint8

const (
	cmdCreateElements boardCommandKind = iota + 1
	cmdDeleteElements
	cmdMoveElements
	cmdSetBounds
	cmdSetRotation
	cmdUpdateElement
	cmdReorderZOrder
	cmdGroupSelection
	cmdUngroupSelection
	cmdSetLocked
	cmdWrapInContainer
	cmdDuplicateSelection
	cmdApplyDoc
	cmdUpdateMeta
)

// RotationChange pairs an element ID with a target rotation in degrees.
type rotationChange struct {
	ID  ElementID
	Deg float64
}

// BoardCommand represents a high-level undoable board mutation.
type boardCommand struct {
	Kind                     boardCommandKind
	Elements                 []ElementRecord
	IDs                      []ElementID
	Deltas                   []moveDelta
	IncludeContainerChildren bool
	ID                       ElementID
	Rect                     Rect2
	Rotations                []rotationChange
	Updated                  *ElementRecord
	Dir                      ZOrderDir
	Locked                   bool
	Title                    string
	Doc                      *BoardDoc
	Meta                     BoardMeta
}

// NewUndoHistory creates an UndoHistory with capacity max(limit, 1).
func newUndoHistory(limit int) UndoHistory {
	if limit < 1 {
		limit = 1
	}
	return UndoHistory{
		limit: limit,
		undo:  make([]HistoryEntry, 0, limit),
	}
}

// DefaultUndoHistory creates an UndoHistory with DefaultHistoryLimit.
func defaultUndoHistory() UndoHistory {
	return newUndoHistory(defaultHistoryLimit)
}

func (h *UndoHistory) CanUndo() bool { return len(h.undo) > 0 }
func (h *UndoHistory) CanRedo() bool { return len(h.redo) > 0 }

// Push records entry onto the undo stack, coalescing matching keys and clearing redo.
func (h *UndoHistory) Push(entry HistoryEntry) {
	if len(entry.ElementDeltas) == 0 && entry.MetaChange == nil {
		return
	}
	if h.limit < 1 {
		h.limit = defaultHistoryLimit
	}
	h.redo = h.redo[:0]
	if entry.CoalesceKey != nil && len(h.undo) > 0 && coalesceHistoryEntry(&h.undo[len(h.undo)-1], entry) {
		return
	}
	if len(h.undo) >= h.limit {
		copy(h.undo, h.undo[1:])
		h.undo = h.undo[:len(h.undo)-1]
	}
	h.undo = append(h.undo, entry)
}

func coalesceHistoryEntry(back *HistoryEntry, entry HistoryEntry) bool {
	if back.CoalesceKey == nil || *back.CoalesceKey != *entry.CoalesceKey || !sameDeltaIDs(back.ElementDeltas, entry.ElementDeltas) {
		return false
	}
	for i := range entry.ElementDeltas {
		dNew := &entry.ElementDeltas[i]
		for j := range back.ElementDeltas {
			if back.ElementDeltas[j].ID != dNew.ID {
				continue
			}
			if dNew.After != nil {
				cp := dNew.After.Clone()
				back.ElementDeltas[j].After = &cp
			} else {
				back.ElementDeltas[j].After = nil
			}
			break
		}
	}
	return true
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
type applyResult struct {
	Writes      []WhiteboardWriteInput
	SelectedIDs *[]ElementID
}

// ApplyCommand executes cmd against doc, optionally pushes an undo entry, and returns store writes.
func applyCommand(doc *BoardDoc, history *UndoHistory, cmd boardCommand, coalesceKey *string, includeIfRev bool) applyResult {
	var deltas []ElementDelta
	var writes []WhiteboardWriteInput
	var metaChange *MetaChange
	var selectedIDs *[]ElementID
	label := ""

	switch cmd.Kind {
	case cmdCreateElements:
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
				if cid, ok := containerAtPoint(doc, lookup, center, nil); ok {
					el.ParentID = &cid
				}
			}
			createdIDs = append(createdIDs, el.ID)
			writes = append(writes, encodeElementWrite(&el, false))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: nil, After: &after})
			retainElements(doc, func(e *ElementRecord) bool { return e.ID != el.ID })
			doc.Elements = append(doc.Elements, el)
		}
		doc.SortByZ()
		selectedIDs = &createdIDs

	case cmdDeleteElements:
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
				writes = append(writes, encodeElementDelete(el.ID, el.Rev, includeIfRev))
				deletedSet[el.ID] = struct{}{}
			}
		}
		retainElements(doc, func(e *ElementRecord) bool {
			_, del := deletedSet[e.ID]
			return !del
		})
		empty := []ElementID{}
		selectedIDs = &empty

	case cmdMoveElements:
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
			expanded := expandWithChildren(doc, roots)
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
				for _, staticContainer := range slices.Backward(staticContainers) {
					if staticContainer.rect.ContainsPoint(newCenter) {
						cid := staticContainer.id
						el.ParentID = &cid
						break
					}
				}
			}
			writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
		}

	case cmdSetBounds:
		label = "Resize"
		if el := doc.Element(cmd.ID); el != nil && !el.Locked {
			before := el.Clone()
			if el.SetBounds(cmd.Rect) {
				writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: cmd.ID, Before: &before, After: &after})
			}
		}

	case cmdSetRotation:
		label = "Rotate"
		for _, ch := range cmd.Rotations {
			if el := doc.Element(ch.ID); el != nil && !el.Locked {
				before := el.Clone()
				el.RotationDeg = remEuclid(ch.Deg, 360.0)
				writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: ch.ID, Before: &before, After: &after})
			}
		}

	case cmdUpdateElement:
		label = "Update"
		if cmd.Updated != nil {
			if el := doc.Element(cmd.Updated.ID); el != nil {
				before := el.Clone()
				updated := cmd.Updated.Clone()
				updated.Rev = before.Rev
				writes = append(writes, encodeElementPatch(&before, &updated, includeIfRev))
				*el = updated.Clone()
				deltas = append(deltas, ElementDelta{ID: updated.ID, Before: &before, After: &updated})
			}
		}

	case cmdReorderZOrder:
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
			writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
		}
		doc.SortByZ()

	case cmdGroupSelection:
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
				writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
			}
		}

	case cmdUngroupSelection:
		label = "Ungroup"
		set := idSet(cmd.IDs)
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if _, ok := set[el.ID]; ok && el.GroupID != nil {
				before := el.Clone()
				el.GroupID = nil
				writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
			}
		}

	case cmdSetLocked:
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
				writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
				after := el.Clone()
				deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
			}
		}

	case cmdWrapInContainer:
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
			n := max(doc.NextZ(), 1)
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
			writes = append(writes, encodeElementWrite(&container, false))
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
					writes = append(writes, encodeElementPatch(&before, el, includeIfRev))
					after := el.Clone()
					deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
				}
			}
			doc.SortByZ()
			sel := []ElementID{cid}
			selectedIDs = &sel
		}

	case cmdDuplicateSelection:
		label = "Duplicate"
		set := idSet(cmd.IDs)
		idMap := make(map[ElementID]ElementID, len(cmd.IDs))
		usedNew := make(map[ElementID]struct{}, len(cmd.IDs))
		nextZ := doc.NextZ()
		copySeq := max(nextZ, 1)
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
			writes = append(writes, encodeElementWrite(&c, false))
			after := c.Clone()
			deltas = append(deltas, ElementDelta{ID: c.ID, Before: nil, After: &after})
			doc.Elements = append(doc.Elements, c)
		}
		doc.SortByZ()
		selectedIDs = &newSel

	case cmdApplyDoc:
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
					writes = append(writes, encodeElementDelete(prev.ID, prev.Rev, includeIfRev))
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
				writes = append(writes, encodeElementWrite(nextEl, false))
				after := nextEl.Clone()
				deltas = append(deltas, ElementDelta{ID: nextEl.ID, Before: before, After: &after})
			}
			if !doc.Meta.Equal(nextDoc.Meta) {
				metaChange = &MetaChange{Before: doc.Meta.Clone(), After: nextDoc.Meta.Clone()}
				writes = append(writes, encodeMetaWrite(&nextDoc.Meta))
			}
			doc.Meta = nextDoc.Meta
			doc.Elements = nextDoc.Elements
			doc.SortByZ()
			empty := []ElementID{}
			selectedIDs = &empty
		}

	case cmdUpdateMeta:
		label = "Board meta"
		if !doc.Meta.Equal(cmd.Meta) {
			metaChange = &MetaChange{Before: doc.Meta.Clone(), After: cmd.Meta.Clone()}
			doc.Meta = cmd.Meta.Clone()
			writes = append(writes, encodeMetaWrite(&doc.Meta))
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

	return applyResult{Writes: writes, SelectedIDs: selectedIDs}
}

// ApplyHistoryStep replays an undo or redo HistoryEntry against doc using live element revs.

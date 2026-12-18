package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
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
type commandEffect struct {
	label       string
	deltas      []ElementDelta
	writes      []WhiteboardWriteInput
	selectedIDs *[]ElementID
	metaChange  *MetaChange
}

func (e *commandEffect) patchElement(el *ElementRecord, before ElementRecord, includeIfRev bool) {
	e.writes = append(e.writes, EncodeElementPatch(&before, el, includeIfRev))
	after := el.Clone()
	e.deltas = append(e.deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
}

func ApplyCommand(doc *BoardDoc, history *UndoHistory, cmd BoardCommand, coalesceKey *string, includeIfRev bool) ApplyResult {
	var eff commandEffect
	switch cmd.Kind {
	case CmdCreateElements:
		eff = applyCreateElements(doc, cmd)
	case CmdDeleteElements:
		eff = applyDeleteElements(doc, cmd, includeIfRev)
	case CmdMoveElements:
		eff = applyMoveElements(doc, cmd, includeIfRev)
	case CmdSetBounds:
		eff = applySetBounds(doc, cmd, includeIfRev)
	case CmdSetRotation:
		eff = applySetRotation(doc, cmd, includeIfRev)
	case CmdUpdateElement:
		eff = applyUpdateElement(doc, cmd, includeIfRev)
	case CmdReorderZOrder:
		eff = applyReorderZOrder(doc, cmd, includeIfRev)
	case CmdGroupSelection:
		eff = applyGroupSelection(doc, cmd, includeIfRev)
	case CmdUngroupSelection:
		eff = applyUngroupSelection(doc, cmd, includeIfRev)
	case CmdSetLocked:
		eff = applySetLocked(doc, cmd, includeIfRev)
	case CmdWrapInContainer:
		eff = applyWrapInContainer(doc, cmd, includeIfRev)
	case CmdDuplicateSelection:
		eff = applyDuplicateSelection(doc, cmd)
	case CmdApplyDoc:
		eff = applyTemplateDoc(doc, cmd, includeIfRev)
	case CmdUpdateMeta:
		eff = applyUpdateMeta(doc, cmd)
	}

	if history != nil {
		history.Push(HistoryEntry{
			Label:         eff.label,
			CoalesceKey:   cloneStrPtr(coalesceKey),
			ElementDeltas: eff.deltas,
			MetaChange:    eff.metaChange,
		})
	}
	return ApplyResult{Writes: eff.writes, SelectedIDs: eff.selectedIDs}
}

func applyCreateElements(doc *BoardDoc, cmd BoardCommand) commandEffect {
	eff := commandEffect{label: "Create"}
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
		eff.writes = append(eff.writes, EncodeElementWrite(&el, false))
		after := el.Clone()
		eff.deltas = append(eff.deltas, ElementDelta{ID: el.ID, Before: nil, After: &after})
		retainElements(doc, func(e *ElementRecord) bool { return e.ID != el.ID })
		doc.Elements = append(doc.Elements, el)
	}
	doc.SortByZ()
	eff.selectedIDs = &createdIDs
	return eff
}

func applyDeleteElements(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Delete"}
	targetSet := idSet(cmd.IDs)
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
			eff.deltas = append(eff.deltas, ElementDelta{ID: el.ID, Before: &before, After: nil})
			eff.writes = append(eff.writes, EncodeElementDelete(el.ID, el.Rev, includeIfRev))
			deletedSet[el.ID] = struct{}{}
		}
	}
	retainElements(doc, func(e *ElementRecord) bool {
		_, del := deletedSet[e.ID]
		return !del
	})
	empty := []ElementID{}
	eff.selectedIDs = &empty
	return eff
}

type containerBox struct {
	id   ElementID
	rect Rect2
}

func moveDeltaMap(doc *BoardDoc, cmd BoardCommand) map[ElementID]Vec2 {
	perID := make(map[ElementID]Vec2, len(cmd.Deltas))
	roots := make([]ElementID, 0, len(cmd.Deltas))
	for _, md := range cmd.Deltas {
		if _, exists := perID[md.ID]; !exists {
			roots = append(roots, md.ID)
		}
		perID[md.ID] = md.Delta
	}
	if !cmd.IncludeContainerChildren {
		return perID
	}
	for _, cid := range ExpandWithChildren(doc, roots) {
		if _, exists := perID[cid]; exists {
			continue
		}
		if el := doc.Element(cid); el != nil && el.ParentID != nil {
			if d, ok := perID[*el.ParentID]; ok {
				perID[cid] = d
			}
		}
	}
	return perID
}

func staticContainerBoxes(doc *BoardDoc, perID map[ElementID]Vec2, lookup map[ElementID]Rect2) []containerBox {
	var boxes []containerBox
	for i := range doc.Elements {
		c := &doc.Elements[i]
		if _, moving := perID[c.ID]; c.IsContainer() && !moving {
			if r, ok := lookup[c.ID]; ok {
				boxes = append(boxes, containerBox{id: c.ID, rect: r})
			}
		}
	}
	return boxes
}

func reparentMovedElement(el *ElementRecord, perID map[ElementID]Vec2, boxes []containerBox, delta Vec2, lookup map[ElementID]Rect2) {
	parentMoving := false
	if el.ParentID != nil {
		_, parentMoving = perID[*el.ParentID]
	}
	if el.IsContainer() || el.IsArrow() || parentMoving {
		return
	}
	r := el.BBox(lookup)
	newCenter := Point2{X: r.Center().X + delta.X, Y: r.Center().Y + delta.Y}
	el.ParentID = nil
	for _, box := range slices.Backward(boxes) {
		if box.rect.ContainsPoint(newCenter) {
			cid := box.id
			el.ParentID = &cid
			break
		}
	}
}

func applyMoveElements(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Move"}
	perID := moveDeltaMap(doc, cmd)
	baseLookup := doc.RectLookup()
	boxes := staticContainerBoxes(doc, perID, baseLookup)
	for i := range doc.Elements {
		el := &doc.Elements[i]
		delta, moving := perID[el.ID]
		if el.Locked || !moving {
			continue
		}
		before := el.Clone()
		el.Translate(delta.X, delta.Y)
		reparentMovedElement(el, perID, boxes, delta, baseLookup)
		eff.patchElement(el, before, includeIfRev)
	}
	return eff
}

func applySetBounds(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Resize"}
	if el := doc.Element(cmd.ID); el != nil && !el.Locked {
		before := el.Clone()
		if el.SetBounds(cmd.Rect) {
			eff.patchElement(el, before, includeIfRev)
		}
	}
	return eff
}

func applySetRotation(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Rotate"}
	for _, ch := range cmd.Rotations {
		if el := doc.Element(ch.ID); el != nil && !el.Locked {
			before := el.Clone()
			el.RotationDeg = remEuclid(ch.Deg, 360.0)
			eff.patchElement(el, before, includeIfRev)
		}
	}
	return eff
}

func applyUpdateElement(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Update"}
	if cmd.Updated == nil {
		return eff
	}
	if el := doc.Element(cmd.Updated.ID); el != nil {
		before := el.Clone()
		updated := cmd.Updated.Clone()
		updated.Rev = before.Rev
		eff.writes = append(eff.writes, EncodeElementPatch(&before, &updated, includeIfRev))
		*el = updated.Clone()
		eff.deltas = append(eff.deltas, ElementDelta{ID: updated.ID, Before: &before, After: &updated})
	}
	return eff
}

func zBounds(doc *BoardDoc) (minZ, maxZ int32) {
	minZ, maxZ = 1, 1
	if len(doc.Elements) == 0 {
		return minZ, maxZ
	}
	minZ, maxZ = doc.Elements[0].Z, doc.Elements[0].Z
	for i := 1; i < len(doc.Elements); i++ {
		z := doc.Elements[i].Z
		minZ = min(minZ, z)
		maxZ = max(maxZ, z)
	}
	return minZ, maxZ
}

func reorderedZ(dir ZOrderDir, z, minZ, maxZ int32) int32 {
	switch dir {
	case ZOrderFront:
		return maxZ + 1
	case ZOrderBack:
		return minZ - 1
	case ZOrderForward:
		return z + 2
	case ZOrderBackward:
		return z - 2
	}
	return z
}

func applyReorderZOrder(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Reorder"}
	set := idSet(cmd.IDs)
	minZ, maxZ := zBounds(doc)
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if _, ok := set[el.ID]; !ok {
			continue
		}
		before := el.Clone()
		el.Z = reorderedZ(cmd.Dir, el.Z, minZ, maxZ)
		eff.patchElement(el, before, includeIfRev)
	}
	doc.SortByZ()
	return eff
}

func applyGroupSelection(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Group"}
	if len(cmd.IDs) < 2 {
		return eff
	}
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
		eff.patchElement(el, before, includeIfRev)
	}
	return eff
}

func applyUngroupSelection(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Ungroup"}
	set := idSet(cmd.IDs)
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if _, ok := set[el.ID]; ok && el.GroupID != nil {
			before := el.Clone()
			el.GroupID = nil
			eff.patchElement(el, before, includeIfRev)
		}
	}
	return eff
}

func applySetLocked(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	label := "Unlock"
	if cmd.Locked {
		label = "Lock"
	}
	eff := commandEffect{label: label}
	set := idSet(cmd.IDs)
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if _, ok := set[el.ID]; ok && el.Locked != cmd.Locked {
			before := el.Clone()
			el.Locked = cmd.Locked
			eff.patchElement(el, before, includeIfRev)
		}
	}
	return eff
}

func uniqueContainerID(doc *BoardDoc) ElementID {
	for n := max(doc.NextZ(), 1); ; n++ {
		cand := ElementID(fmt.Sprintf("zone-%d", n))
		if doc.Element(cand) == nil {
			return cand
		}
	}
}

func applyWrapInContainer(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Wrap container"}
	lookup := doc.RectLookup()
	var rects []Rect2
	for _, id := range cmd.IDs {
		if r, ok := lookup[id]; ok {
			rects = append(rects, r)
		}
	}
	if len(rects) == 0 {
		return eff
	}
	union := rects[0]
	for _, r := range rects[1:] {
		union = union.Union(r)
	}
	union = union.Expand(36.0)
	cid := uniqueContainerID(doc)
	minZ, _ := zBounds(doc)
	container := NewElementRecord(cid, &ContainerElement{
		X:         union.X,
		Y:         union.Y - 16.0,
		W:         math.Max(union.W, 240.0),
		H:         union.H + 16.0,
		Title:     cmd.Title,
		Fill:      FillSide,
		Collapsed: false,
	})
	container.Z = minZ - 1
	eff.writes = append(eff.writes, EncodeElementWrite(&container, false))
	afterCont := container.Clone()
	eff.deltas = append(eff.deltas, ElementDelta{ID: cid, Before: nil, After: &afterCont})
	doc.Elements = append(doc.Elements, container)

	set := idSet(cmd.IDs)
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if _, ok := set[el.ID]; ok && !el.IsContainer() {
			before := el.Clone()
			p := cid
			el.ParentID = &p
			eff.patchElement(el, before, includeIfRev)
		}
	}
	doc.SortByZ()
	sel := []ElementID{cid}
	eff.selectedIDs = &sel
	return eff
}

func allocateDuplicateIDs(doc *BoardDoc, ids []ElementID, firstSeq int32) map[ElementID]ElementID {
	idMap := make(map[ElementID]ElementID, len(ids))
	usedNew := make(map[ElementID]struct{}, len(ids))
	copySeq := max(firstSeq, 1)
	for _, oldID := range ids {
		for {
			cand := ElementID(fmt.Sprintf("%s-copy-%d", oldID, copySeq))
			copySeq++
			if _, taken := usedNew[cand]; taken || doc.Element(cand) != nil {
				continue
			}
			idMap[oldID] = cand
			usedNew[cand] = struct{}{}
			break
		}
	}
	return idMap
}

func remapArrowEndpoints(cloned *ElementRecord, idMap map[ElementID]ElementID) {
	arr, ok := cloned.Kind.(*ArrowElement)
	if !ok {
		return
	}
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

func applyDuplicateSelection(doc *BoardDoc, cmd BoardCommand) commandEffect {
	eff := commandEffect{label: "Duplicate"}
	set := idSet(cmd.IDs)
	nextZ := doc.NextZ()
	idMap := allocateDuplicateIDs(doc, cmd.IDs, nextZ)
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
		remapArrowEndpoints(&cloned, idMap)
		copies = append(copies, cloned)
	}
	newSel := make([]ElementID, 0, len(copies))
	for i := range copies {
		c := &copies[i]
		newSel = append(newSel, c.ID)
		eff.writes = append(eff.writes, EncodeElementWrite(c, false))
		after := c.Clone()
		eff.deltas = append(eff.deltas, ElementDelta{ID: c.ID, Before: nil, After: &after})
		doc.Elements = append(doc.Elements, *c)
	}
	doc.SortByZ()
	eff.selectedIDs = &newSel
	return eff
}

func applyTemplateDoc(doc *BoardDoc, cmd BoardCommand, includeIfRev bool) commandEffect {
	eff := commandEffect{label: "Template"}
	if cmd.Doc == nil {
		return eff
	}
	nextDoc := cmd.Doc.Clone()
	nextIDs := make(map[ElementID]struct{}, len(nextDoc.Elements))
	for i := range nextDoc.Elements {
		nextIDs[nextDoc.Elements[i].ID] = struct{}{}
	}
	for i := range doc.Elements {
		prev := &doc.Elements[i]
		if _, kept := nextIDs[prev.ID]; !kept {
			eff.writes = append(eff.writes, EncodeElementDelete(prev.ID, prev.Rev, includeIfRev))
			before := prev.Clone()
			eff.deltas = append(eff.deltas, ElementDelta{ID: prev.ID, Before: &before, After: nil})
		}
	}
	for i := range nextDoc.Elements {
		nextEl := &nextDoc.Elements[i]
		var before *ElementRecord
		if old := doc.Element(nextEl.ID); old != nil {
			cp := old.Clone()
			before = &cp
		}
		eff.writes = append(eff.writes, EncodeElementWrite(nextEl, false))
		after := nextEl.Clone()
		eff.deltas = append(eff.deltas, ElementDelta{ID: nextEl.ID, Before: before, After: &after})
	}
	if !doc.Meta.Equal(nextDoc.Meta) {
		eff.metaChange = &MetaChange{Before: doc.Meta.Clone(), After: nextDoc.Meta.Clone()}
		eff.writes = append(eff.writes, EncodeMetaWrite(&nextDoc.Meta))
	}
	doc.Meta = nextDoc.Meta
	doc.Elements = nextDoc.Elements
	doc.SortByZ()
	empty := []ElementID{}
	eff.selectedIDs = &empty
	return eff
}

func applyUpdateMeta(doc *BoardDoc, cmd BoardCommand) commandEffect {
	eff := commandEffect{label: "Board meta"}
	if !doc.Meta.Equal(cmd.Meta) {
		eff.metaChange = &MetaChange{Before: doc.Meta.Clone(), After: cmd.Meta.Clone()}
		doc.Meta = cmd.Meta.Clone()
		eff.writes = append(eff.writes, EncodeMetaWrite(&doc.Meta))
	}
	return eff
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

// PresenceColor identifies one of the 6 collaborator palette accents.
type PresenceColor string

const (
	PresenceCoral    PresenceColor = "coral"
	PresenceTeal     PresenceColor = "teal"
	PresenceBlue     PresenceColor = "blue"
	PresenceLeaf     PresenceColor = "leaf"
	PresenceWheat    PresenceColor = "wheat"
	PresenceLavender PresenceColor = "lavender"
)

// AllPresenceColors lists all 6 collaborator palette colors.
var AllPresenceColors = [6]PresenceColor{
	PresenceCoral,
	PresenceTeal,
	PresenceBlue,
	PresenceLeaf,
	PresenceWheat,
	PresenceLavender,
}

// PresenceColorFromWire normalizes a wire presence color name.
func PresenceColorFromWire(raw string) PresenceColor {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "teal":
		return PresenceTeal
	case "blue", "water":
		return PresenceBlue
	case "leaf", "green":
		return PresenceLeaf
	case "wheat", "amber", "sun":
		return PresenceWheat
	case "lavender", "purple", "accent":
		return PresenceLavender
	default:
		return PresenceCoral
	}
}

// String returns the wire name for c.
func (c PresenceColor) String() string {
	if c == "" {
		return string(PresenceCoral)
	}
	return string(c)
}

// PresenceColorForActorID deterministically assigns one of 6 high-contrast
// collaborator palette colors from an actor/agent ID using FNV-1a 64-bit.
func PresenceColorForActorID(actorID string) PresenceColor {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(actorID); i++ {
		h ^= uint64(actorID[i])
		h *= 1099511628211
	}
	return AllPresenceColors[int(h%uint64(len(AllPresenceColors)))]
}

// PresenceKind classifies how a collaborator presence is rendered.
type PresenceKind string

const (
	PresenceKindCursor      PresenceKind = "cursor"
	PresenceKindBlockCursor PresenceKind = "block_cursor"
	PresenceKindSelection   PresenceKind = "selection"
	PresenceKindHighlight   PresenceKind = "highlight"
	PresenceKindClaim       PresenceKind = "claim"
	PresenceKindViewport    PresenceKind = "viewport"
)

// PresenceKindFromWire normalizes a wire presence kind.
func PresenceKindFromWire(raw string) PresenceKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "block_cursor", "blockcursor":
		return PresenceKindBlockCursor
	case "selection":
		return PresenceKindSelection
	case "highlight":
		return PresenceKindHighlight
	case "claim":
		return PresenceKindClaim
	case "viewport":
		return PresenceKindViewport
	default:
		return PresenceKindCursor
	}
}

// String returns the canonical wire string for k.
func (k PresenceKind) String() string {
	if k == "" {
		return string(PresenceKindCursor)
	}
	return string(k)
}

// PresenceViewport describes a remote collaborator's visible world viewport.
type PresenceViewport struct {
	X    float64  `json:"x"`
	Y    float64  `json:"y"`
	W    float64  `json:"w"`
	H    float64  `json:"h"`
	Zoom *float64 `json:"zoom,omitempty"`
}

// Clone returns a deep copy of PresenceViewport.
func (v PresenceViewport) Clone() PresenceViewport {
	out := v
	out.Zoom = cloneF64Ptr(v.Zoom)
	return out
}

// Rect returns the finite positive rectangle for v, or false if invalid.
func (v PresenceViewport) Rect() (Rect2, bool) {
	if isFinite(v.X) && isFinite(v.Y) && isFinite(v.W) && isFinite(v.H) && v.W > 1.0 && v.H > 1.0 {
		return Rect2{X: v.X, Y: v.Y, W: v.W, H: v.H}, true
	}
	return ZeroRect, false
}

// Center returns the midpoint of the viewport.
func (v PresenceViewport) Center() Point2 {
	return Point2{X: v.X + v.W*0.5, Y: v.Y + v.H*0.5}
}

// Presence represents a live collaborator cursor, selection, highlight, claim, or viewport.
type Presence struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Color       PresenceColor     `json:"color"`
	CustomColor *string           `json:"custom_color,omitempty"`
	Kind        PresenceKind      `json:"kind"`
	X           float64           `json:"x"`
	Y           float64           `json:"y"`
	W           *float64          `json:"w,omitempty"`
	H           *float64          `json:"h,omitempty"`
	Status      *string           `json:"status,omitempty"`
	SelectedIDs []ElementID       `json:"selected_ids"`
	Viewport    *PresenceViewport `json:"viewport,omitempty"`
	UpdatedAt   *int64            `json:"updated_at,omitempty"`
	HasCursor   bool              `json:"has_cursor"`
	HideLabel   bool              `json:"hide_label"`
	Rev         int64             `json:"rev"`
}

// DefaultPresence constructs a Presence with canonical defaults (HasCursor = true, Coral, Cursor).
func DefaultPresence() Presence {
	return Presence{
		Color:     PresenceCoral,
		Kind:      PresenceKindCursor,
		HasCursor: true,
	}
}

// Clone returns a deep copy of Presence.
func (p Presence) Clone() Presence {
	out := p
	out.CustomColor = cloneStrPtr(p.CustomColor)
	out.W = cloneF64Ptr(p.W)
	out.H = cloneF64Ptr(p.H)
	out.Status = cloneStrPtr(p.Status)
	if p.SelectedIDs != nil {
		out.SelectedIDs = append([]ElementID(nil), p.SelectedIDs...)
	}
	if p.Viewport != nil {
		vp := p.Viewport.Clone()
		out.Viewport = &vp
	}
	if p.UpdatedAt != nil {
		v := *p.UpdatedAt
		out.UpdatedAt = &v
	}
	return out
}

// RegionRect returns the explicit highlight/selection/claim rectangle if present and valid.
func (p *Presence) RegionRect() (Rect2, bool) {
	if p.W == nil || p.H == nil {
		return ZeroRect, false
	}
	w, h := *p.W, *p.H
	if !isFinite(w) || w <= 1.0 || !isFinite(h) || h <= 1.0 {
		return ZeroRect, false
	}
	if !isFinite(p.X) || !isFinite(p.Y) || p.Kind == PresenceKindViewport {
		return ZeroRect, false
	}
	return Rect2{X: p.X, Y: p.Y, W: w, H: h}, true
}

// FocusPoint returns the world-space center of attention for p.
func (p *Presence) FocusPoint() Point2 {
	if p.Viewport != nil {
		if r, ok := p.Viewport.Rect(); ok {
			return r.Center()
		}
	}
	if r, ok := p.RegionRect(); ok {
		return r.Center()
	}
	return Point2{X: p.X, Y: p.Y}
}

// CanvasGuidance tracks collaborative camera guidance: following an actor,
// focusing an element or world region, and highlighting target elements.
type CanvasGuidance struct {
	FollowActorID  *string     `json:"followActorId,omitempty"`
	FocusRect      *Rect2      `json:"focusRect,omitempty"`
	FocusElementID *ElementID  `json:"focusElementId,omitempty"`
	HighlightIDs   []ElementID `json:"highlightIds,omitempty"`
	Banner         string      `json:"banner,omitempty"`
}

// Follow sets the guidance state to follow actorID (empty string clears follow).
func (g *CanvasGuidance) Follow(actorID string) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		g.FollowActorID = nil
		return
	}
	g.FollowActorID = &actorID
}

// ClearFollow disables actor following.
func (g *CanvasGuidance) ClearFollow() {
	g.FollowActorID = nil
}

// FocusElement targets a specific element and highlights it.
func (g *CanvasGuidance) FocusElement(id ElementID, banner string) {
	g.FocusElementID = &id
	g.FocusRect = nil
	g.HighlightIDs = []ElementID{id}
	g.Banner = banner
}

// FocusRegion targets an arbitrary world rectangle.
func (g *CanvasGuidance) FocusRegion(rect Rect2, banner string) {
	r := rect
	g.FocusRect = &r
	g.FocusElementID = nil
	g.Banner = banner
}

// SetHighlights sets the highlighted element IDs for guidance overlays.
func (g *CanvasGuidance) SetHighlights(ids ...ElementID) {
	if len(ids) == 0 {
		g.HighlightIDs = nil
		return
	}
	g.HighlightIDs = append([]ElementID(nil), ids...)
}

// Clear resets all guidance targets.
func (g *CanvasGuidance) Clear() {
	g.FollowActorID = nil
	g.FocusRect = nil
	g.FocusElementID = nil
	g.HighlightIDs = nil
	g.Banner = ""
}

// ResolveCamera computes the target camera for the current guidance state, if any.
func (g *CanvasGuidance) ResolveCamera(ctrl *WhiteboardController) (Camera, bool) {
	if ctrl == nil {
		return Camera{}, false
	}
	if g.FollowActorID != nil {
		actor := *g.FollowActorID
		for i := range ctrl.Doc.Presences {
			p := &ctrl.Doc.Presences[i]
			if p.ID == actor || p.Name == actor {
				return ctrl.ComputeFollowCamera(p), true
			}
		}
	}
	if g.FocusElementID != nil {
		if r, ok := ctrl.Lookup[*g.FocusElementID]; ok {
			cam := ctrl.Camera
			cam.FitBounds(r, ctrl.ViewportW, ctrl.ViewportH, 72.0, 1.8)
			return cam, true
		}
	}
	if g.FocusRect != nil {
		cam := ctrl.Camera
		cam.FitBounds(*g.FocusRect, ctrl.ViewportW, ctrl.ViewportH, 48.0, 1.8)
		return cam, true
	}
	return Camera{}, false
}

// ApplyGuidance applies g to ctrl, updating follow actor or smoothly panning to focus.
func (g *CanvasGuidance) ApplyGuidance(ctrl *WhiteboardController, animate bool) []ControllerEffect {
	if ctrl == nil {
		return nil
	}
	if g.FollowActorID != nil {
		return ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: cloneStrPtr(g.FollowActorID)})
	}
	if target, ok := g.ResolveCamera(ctrl); ok {
		return ctrl.PanCameraTo(target, animate)
	}
	return nil
}

// BoardCodecError represents strict parse/serialize errors for structure/board.json.
type BoardCodecError struct {
	Kind string // "invalid_json", "root_not_object", "serialize"
	Err  error
}

func (e *BoardCodecError) Error() string {
	switch e.Kind {
	case "root_not_object":
		return "board JSON root must be an object"
	case "serialize":
		return fmt.Sprintf("serialize board JSON: %v", e.Err)
	default:
		return fmt.Sprintf("invalid board JSON: %v", e.Err)
	}
}

func (e *BoardCodecError) Unwrap() error { return e.Err }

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
			return boardFileParsed{}, &BoardCodecError{Kind: "root_not_object"}
		}
		return boardFileParsed{}, &BoardCodecError{Kind: "invalid_json", Err: err}
	}
	if rawMap == nil {
		return boardFileParsed{}, &BoardCodecError{Kind: "root_not_object"}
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
func GridStyleFromRaw(raw json.RawMessage) GridStyle {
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
func GridStyleStr(grid GridStyle) string {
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
func ViewportFromRaw(raw json.RawMessage) BoardViewport {
	vp := DefaultBoardViewport()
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
func ParseBoardJSON(raw string) (BoardDoc, error) {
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
func DecodeBoardJSON(raw, title string, seq int64) BoardDoc {
	file, err := decodeBoardFileStruct(raw)
	if err != nil {
		file = boardFileParsed{}
	}
	return boardFileToDoc(file, title, seq, true)
}

// EncodeBoardJSON serializes doc to canonical pretty-printed structure/board.json with trailing newline.
func EncodeBoardJSON(doc *BoardDoc) (string, error) {
	root := make(map[string]json.RawMessage)
	maps.Copy(root, doc.Extra)
	verB, _ := json.Marshal(doc.Version)
	root["version"] = verB
	gridB, _ := json.Marshal(GridStyleStr(doc.Meta.Grid))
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
		return "", &BoardCodecError{Kind: "serialize", Err: err}
	}
	return string(out) + "\n", nil
}

// EncodeBoardMetaRaw builds the canonical board/meta JSON object stored in CRDT entries.
func EncodeBoardMetaRaw(doc *BoardDoc) json.RawMessage {
	type metaPayload struct {
		Grid       string        `json:"grid"`
		Theme      *string       `json:"theme,omitempty"`
		Background *string       `json:"background,omitempty"`
		Viewport   BoardViewport `json:"viewport"`
	}
	b, err := json.Marshal(metaPayload{
		Grid:       GridStyleStr(doc.Meta.Grid),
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
func BoardFileEntries(raw, title string, seq int64) []WhiteboardEntry {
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

package crdt

import (
	"encoding/json"
	"maps"
	"slices"
	"sort"
)

// TreeNode is the deterministic projection of one live node in "tree".
type TreeNode struct {
	TreeID   string           `json:"treeId"`
	ID       string           `json:"id"`
	ParentID *string          `json:"parentId,omitempty"`
	OrderKey string           `json:"orderKey"`
	Kind     *string          `json:"kind,omitempty"`
	Attrs    map[string]Value `json:"attrs"`
}

// BlockNodeSnapshot is the deterministic projection of a block/outline node.
type BlockNodeSnapshot struct {
	ID        string           `json:"id"`
	ParentID  *string          `json:"parentId,omitempty"`
	OrderKey  string           `json:"orderKey"`
	BlockType string           `json:"blockType"`
	Text      string           `json:"text"`
	Attrs     map[string]Value `json:"attrs"`
}

// StoreEntrySnapshot is the deterministic projection of one structured store entry.
type StoreEntrySnapshot struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	MIME    string `json:"mime"`
	Content string `json:"content"`
}

// DocSnapshot is the complete deterministic projection of a Doc at any frontier.
type DocSnapshot struct {
	Texts        map[string]string    `json:"texts"`
	Tree         []TreeNode           `json:"tree"`
	Blocks       []BlockNodeSnapshot  `json:"blocks"`
	Entries      map[string]Value     `json:"entries"`
	StoreEntries []StoreEntrySnapshot `json:"storeEntries"`
}

// Equal reports deep structural equality between two DocSnapshots.
func (s DocSnapshot) Equal(other DocSnapshot) bool {
	return maps.Equal(s.Texts, other.Texts) &&
		maps.EqualFunc(s.Entries, other.Entries, Value.Equal) &&
		slices.Equal(s.StoreEntries, other.StoreEntries) &&
		slices.EqualFunc(s.Tree, other.Tree, treeNodeEqual) &&
		slices.EqualFunc(s.Blocks, other.Blocks, blockNodeEqual)
}

func ptrStrEqual(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func treeNodeEqual(a, b TreeNode) bool {
	return a.TreeID == b.TreeID &&
		a.ID == b.ID &&
		ptrStrEqual(a.ParentID, b.ParentID) &&
		a.OrderKey == b.OrderKey &&
		ptrStrEqual(a.Kind, b.Kind) &&
		maps.EqualFunc(a.Attrs, b.Attrs, Value.Equal)
}

func blockNodeEqual(a, b BlockNodeSnapshot) bool {
	return a.ID == b.ID &&
		ptrStrEqual(a.ParentID, b.ParentID) &&
		a.OrderKey == b.OrderKey &&
		a.BlockType == b.BlockType &&
		a.Text == b.Text &&
		maps.EqualFunc(a.Attrs, b.Attrs, Value.Equal)
}

// ---- Tree operations -------------------------------------------------------

func treeMetaPath(tid OpID) []string {
	return []string{treeMetaRoot, tid.String()}
}

func treeAttrsPath(tid OpID) []string {
	return []string{treeMetaRoot, tid.String(), "attrs"}
}

func findTreeIDLocked(d *Doc, logicalID string) (OpID, bool) {
	for _, tid := range d.tree.LiveNodes() {
		if v, ok := d.maps.GetKey(treeMetaPath(tid), "id"); ok {
			if s, isStr := v.AsString(); isStr && s == logicalID {
				return tid, true
			}
		}
	}
	return OpID{}, false
}

// TreeFindID resolves a logical node ID to its live OpID (TreeID).
func (d *Doc) TreeFindID(logicalID string) (OpID, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return findTreeIDLocked(d, logicalID)
}

func resolveParentLocked(d *Doc, parentLogicalID *string) (TreeParent, error) {
	if parentLogicalID == nil {
		return RootParent(), nil
	}
	pid, ok := findTreeIDLocked(d, *parentLogicalID)
	if !ok {
		return TreeParent{}, newErr(ErrNotFound, "tree parent node %q not found", *parentLogicalID)
	}
	return NodeParent(pid), nil
}

func (d *Doc) emitTreeMoveLocked(target OpID, parent TreeParent, orderKey string) {
	id, lam := d.allocOp(1)
	op := TreeMoveOp{
		Stamp:    LamportStamp{Lamport: lam, ID: id},
		Target:   target,
		Parent:   parent,
		OrderKey: orderKey,
	}
	d.tree.Apply(op)
	d.recordLocalOp(Op{Kind: OpTreeMove, ID: id, Lamport: lam, Len: 1, TreeMove: &op})
}

func (d *Doc) treeCreateRawLocked(parent TreeParent, index *int) (OpID, error) {
	kids := d.tree.Children(parent)
	pos := len(kids)
	if index != nil {
		pos = min(max(*index, 0), len(kids))
	}
	orderKey, err := d.tree.ComputeOrderKey(parent, pos, nil)
	if err != nil {
		return OpID{}, err
	}
	id, lam := d.allocOp(1)
	op := TreeMoveOp{
		Stamp:    LamportStamp{Lamport: lam, ID: id},
		Target:   id,
		Parent:   parent,
		OrderKey: orderKey,
	}
	d.tree.Apply(op)
	d.recordLocalOp(Op{Kind: OpTreeMove, ID: id, Lamport: lam, Len: 1, TreeMove: &op})
	return id, nil
}

// TreeCreateRaw creates a tree node under parent at optional index.
func (d *Doc) TreeCreateRaw(parent TreeParent, index *int) (OpID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.treeCreateRawLocked(parent, index)
}

// TreeCreate creates a new tree node with logicalID under parentLogicalID (or root).
func (d *Doc) TreeCreate(logicalID string, parentLogicalID *string, index *int, kind *string) (OpID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return treeCreateLocked(d, logicalID, parentLogicalID, index, kind)
}

func treeCreateLocked(d *Doc, logicalID string, parentLogicalID *string, index *int, kind *string) (OpID, error) {
	parent, err := resolveParentLocked(d, parentLogicalID)
	if err != nil {
		return OpID{}, err
	}
	tid, err := d.treeCreateRawLocked(parent, index)
	if err != nil {
		return OpID{}, err
	}
	d.mapSetLocked(treeMetaPath(tid), "id", StringValue(logicalID))
	if kind != nil {
		d.mapSetLocked(treeMetaPath(tid), "kind", StringValue(*kind))
	}
	return tid, nil
}

// TreeMove moves logicalID under newParentLogicalID (or root) at optional index.
func (d *Doc) TreeMove(logicalID string, newParentLogicalID *string, index *int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return treeMoveLocked(d, logicalID, newParentLogicalID, index)
}

func treeMoveLocked(d *Doc, logicalID string, newParentLogicalID *string, index *int) error {
	target, ok := findTreeIDLocked(d, logicalID)
	if !ok {
		return newErr(ErrNotFound, "tree node %q not found", logicalID)
	}
	parent, err := resolveParentLocked(d, newParentLogicalID)
	if err != nil {
		return err
	}
	if d.tree.WouldCycle(target, parent) {
		return newErr(ErrCycle, "cannot move node %q under its own descendant", logicalID)
	}
	kids := d.tree.Children(parent)
	pos := len(kids)
	if index != nil {
		pos = *index
	}
	return d.treeMoveToLocked(target, parent, pos)
}

// TreeMoveTo moves target under parent at child index pos.
func (d *Doc) TreeMoveTo(target OpID, parent TreeParent, pos int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.treeMoveToLocked(target, parent, pos)
}

func (d *Doc) treeMoveToLocked(target OpID, parent TreeParent, pos int) error {
	if !d.tree.Exists(target) || d.tree.IsDeleted(target) {
		return newErr(ErrNotFound, "tree node %s not found", target.String())
	}
	if d.tree.WouldCycle(target, parent) {
		return newErr(ErrCycle, "cannot move node %s into its own subtree", target.String())
	}
	orderKey, err := d.tree.ComputeOrderKey(parent, pos, &target)
	if err != nil {
		return err
	}
	d.emitTreeMoveLocked(target, parent, orderKey)
	return nil
}

// TreeMoveAfter moves target immediately after sibling `after` under `after`'s parent.
func (d *Doc) TreeMoveAfter(target, after OpID) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if target == after {
		return nil
	}
	parent, ok := d.tree.Parent(after)
	if !ok {
		return newErr(ErrNotFound, "sibling node %s not found", after.String())
	}
	kids := d.tree.Children(parent)
	filtered := make([]OpID, 0, len(kids))
	for _, k := range kids {
		if k != target {
			filtered = append(filtered, k)
		}
	}
	pos := len(filtered)
	for i, k := range filtered {
		if k == after {
			pos = i + 1
			break
		}
	}
	return d.treeMoveToLocked(target, parent, pos)
}

// TreeDelete moves target to the virtual TRASH parent.
func (d *Doc) TreeDelete(target OpID) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.tree.Exists(target) || d.tree.IsDeleted(target) {
		return nil
	}
	d.emitTreeMoveLocked(target, TrashParent(), InitialOrderKey())
	return nil
}

// TreeDeleteByLogicalID deletes the live node matching logicalID if present.
func (d *Doc) TreeDeleteByLogicalID(logicalID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	tid, ok := findTreeIDLocked(d, logicalID)
	if !ok {
		return nil
	}
	d.emitTreeMoveLocked(tid, TrashParent(), InitialOrderKey())
	return nil
}

func (d *Doc) TreeChildren(parent TreeParent) []OpID {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.tree.Children(parent)
}

func (d *Doc) TreeParentOf(target OpID) (TreeParent, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.tree.Parent(target)
}

func (d *Doc) TreeIsDeleted(target OpID) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.tree.IsDeleted(target)
}

func (d *Doc) TreeLiveNodes() []OpID {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.tree.LiveNodes()
}

func (d *Doc) TreeMetaGet(target OpID) (map[string]Value, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.maps.GetMap(treeMetaPath(target))
}

func (d *Doc) TreeMetaSet(target OpID, key string, val Value) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mapSetLocked(treeMetaPath(target), key, val)
	return nil
}

func (d *Doc) TreeMetaDelete(target OpID, key string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mapDeleteLocked(treeMetaPath(target), key)
	return nil
}

func (d *Doc) TreeMetaPatchAttrs(target OpID, patch Value) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.applyJSONObjectPatchLocked(treeAttrsPath(target), patch)
}

func (d *Doc) TreeMetaSyncAttrsExact(target OpID, obj map[string]Value) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mapEnsureMapLocked(treeMetaPath(target), "attrs")
	d.syncMapObjectExactLocked(treeAttrsPath(target), obj)
	return nil
}

// UpsertBlock upserts a block/outline node (hierarchy in "tree" + text in "texts").
func (d *Doc) UpsertBlock(blockID string, parentID *string, index *int, blockType, text string, attrs *Value) (OpID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var tid OpID
	if existing, ok := findTreeIDLocked(d, blockID); ok {
		if parentID != nil || index != nil {
			if err := treeMoveLocked(d, blockID, parentID, index); err != nil {
				return OpID{}, err
			}
		}
		tid = existing
	} else {
		kind := "block"
		var err error
		tid, err = treeCreateLocked(d, blockID, parentID, index, &kind)
		if err != nil {
			return OpID{}, err
		}
	}
	d.mapSetLocked(treeMetaPath(tid), "blockType", StringValue(blockType))
	if attrs != nil {
		d.mapEnsureMapLocked(treeMetaPath(tid), "attrs")
		if err := d.applyJSONObjectPatchLocked(treeAttrsPath(tid), *attrs); err != nil {
			return OpID{}, err
		}
	}
	if err := d.textUpdateDiffLocked(blockID, text); err != nil {
		return OpID{}, err
	}
	return tid, nil
}

// ---- Entries & EntryMeta (nested LWWMap) operations ------------------------

func (d *Doc) mapSetLocked(path []string, key string, val Value) {
	id, lam := d.allocOp(1)
	mo := MapOp{
		Stamp: LamportStamp{Lamport: lam, ID: id},
		Path:  append([]string(nil), path...),
		Key:   key,
		Kind:  MapOpSet,
		Val:   val.Clone(),
	}
	d.maps.Apply(mo)
	d.recordLocalOp(Op{Kind: OpMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
}

func (d *Doc) mapDeleteLocked(path []string, key string) {
	id, lam := d.allocOp(1)
	mo := MapOp{
		Stamp: LamportStamp{Lamport: lam, ID: id},
		Path:  append([]string(nil), path...),
		Key:   key,
		Kind:  MapOpDelete,
	}
	d.maps.Apply(mo)
	d.recordLocalOp(Op{Kind: OpMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
}

func (d *Doc) mapEnsureMapLocked(path []string, key string) {
	id, lam := d.allocOp(1)
	mo := MapOp{
		Stamp: LamportStamp{Lamport: lam, ID: id},
		Path:  append([]string(nil), path...),
		Key:   key,
		Kind:  MapOpEnsureMap,
	}
	d.maps.Apply(mo)
	d.recordLocalOp(Op{Kind: OpMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
}

func (d *Doc) applyJSONObjectPatchLocked(path []string, patch Value) error {
	if patch.Kind != KindMap {
		return newErr(ErrEncoding, "expected JSON object patch")
	}
	keys := make([]string, 0, len(patch.Map))
	for k := range patch.Map {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := patch.Map[k]
		switch v.Kind {
		case KindNull:
			d.mapDeleteLocked(path, k)
		case KindMap:
			d.mapEnsureMapLocked(path, k)
			if err := d.applyJSONObjectPatchLocked(joinPath(path, k), v); err != nil {
				return err
			}
		default:
			d.mapSetLocked(path, k, v)
		}
	}
	return nil
}

func (d *Doc) syncMapObjectExactLocked(path []string, obj map[string]Value) {
	existing, _ := d.maps.GetMap(path)
	if len(existing) > 0 {
		exKeys := make([]string, 0, len(existing))
		for k := range existing {
			exKeys = append(exKeys, k)
		}
		sort.Strings(exKeys)
		for _, k := range exKeys {
			if _, keep := obj[k]; !keep {
				d.mapDeleteLocked(path, k)
			}
		}
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := obj[k]
		switch v.Kind {
		case KindNull:
			d.mapDeleteLocked(path, k)
		case KindMap:
			d.mapEnsureMapLocked(path, k)
			d.syncMapObjectExactLocked(joinPath(path, k), v.Map)
		default:
			if prev, ok := existing[k]; ok && prev.Equal(v) {
				continue
			}
			d.mapSetLocked(path, k, v)
		}
	}
}

// EntrySetMeta records kind & mime in "entry_meta", skipping writes when unchanged.
func (d *Doc) EntrySetMeta(path, kind, mime string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.entrySetMetaLocked(path, kind, mime)
}

func (d *Doc) entrySetMetaLocked(path, kind, mime string) error {
	metaPath := []string{entryMetaRoot, path}
	cur, ok := d.maps.GetMap(metaPath)
	if !ok {
		d.mapEnsureMapLocked([]string{entryMetaRoot}, path)
	}
	if prev, ok := cur["kind"]; !ok || prev.Kind != KindString || prev.Str != kind {
		d.mapSetLocked(metaPath, "kind", StringValue(kind))
	}
	if prev, ok := cur["mime"]; !ok || prev.Kind != KindString || prev.Str != mime {
		d.mapSetLocked(metaPath, "mime", StringValue(mime))
	}
	return nil
}

// EntryPatchJSON applies an RFC 7396 property-level patch to entries[path].
func (d *Doc) EntryPatchJSON(path string, patch Value) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if patch.Kind != KindMap {
		return newErr(ErrEncoding, "expected JSON object patch")
	}
	d.mapEnsureMapLocked([]string{entriesRoot}, path)
	if err := d.applyJSONObjectPatchLocked([]string{entriesRoot, path}, patch); err != nil {
		return err
	}
	return d.entrySetMetaLocked(path, "json", "application/json")
}

// EntryPutText writes a text store entry into "texts" via minimal character diff.
func (d *Doc) EntryPutText(path, mime, content string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.textUpdateDiffLocked(path, content); err != nil {
		return err
	}
	return d.entrySetMetaLocked(path, "text", mime)
}

// EntryDelete deletes path from entries, texts, and entry_meta.
func (d *Doc) EntryDelete(path string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mapDeleteLocked([]string{entriesRoot}, path)
	if err := d.textContainerDeleteLocked(path); err != nil {
		return err
	}
	d.mapDeleteLocked([]string{entryMetaRoot}, path)
	return nil
}

// EntryGetJSON returns the current JSON Value for entries[path].
func (d *Doc) EntryGetJSON(path string) (Value, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.maps.GetKey([]string{entriesRoot}, path)
}

// ---- Deterministic Projection ----------------------------------------------

// ProjectSnapshot projects the full current state of the Doc deterministically.
func (d *Doc) ProjectSnapshot() DocSnapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.projectSnapshotLocked()
}

func (d *Doc) projectSnapshotLocked() DocSnapshot {
	texts := make(map[string]string)
	if aliveTexts, ok := d.maps.GetMap([]string{textsIndexRoot}); ok {
		for k := range aliveTexts {
			if t := d.texts[k]; t != nil {
				texts[k] = t.String()
			} else {
				texts[k] = ""
			}
		}
	}

	entries, ok := d.maps.GetMap([]string{entriesRoot})
	if !ok {
		entries = make(map[string]Value)
	}

	type metaPair struct {
		kind string
		mime string
	}
	metaPaths := make([]string, 0)
	metaMap := make(map[string]metaPair)
	if em, ok := d.maps.GetMap([]string{entryMetaRoot}); ok {
		for p, v := range em {
			if v.Kind == KindMap {
				kind := "text"
				if kv, ok := v.Map["kind"]; ok && kv.Kind == KindString {
					kind = kv.Str
				}
				mime := "text/plain"
				if mv, ok := v.Map["mime"]; ok && mv.Kind == KindString {
					mime = mv.Str
				}
				metaMap[p] = metaPair{kind: kind, mime: mime}
				metaPaths = append(metaPaths, p)
			}
		}
	}
	sort.Strings(metaPaths)
	storeEntries := make([]StoreEntrySnapshot, 0, len(metaPaths))
	for _, p := range metaPaths {
		mp := metaMap[p]
		var content string
		if mp.kind == "json" {
			if v, ok := entries[p]; ok {
				if b, err := json.Marshal(v); err == nil {
					content = string(b)
				} else {
					content = "{}"
				}
			} else {
				content = "{}"
			}
		} else {
			content = texts[p]
		}
		storeEntries = append(storeEntries, StoreEntrySnapshot{
			Path:    p,
			Kind:    mp.kind,
			MIME:    mp.mime,
			Content: content,
		})
	}

	// Project tree in deterministic pre-order traversal.
	liveNodes := d.tree.LiveNodes()
	tidToLogical := make(map[OpID]string, len(liveNodes))
	metaCache := make(map[OpID]map[string]Value, len(liveNodes))
	for _, tid := range liveNodes {
		m, _ := d.maps.GetMap(treeMetaPath(tid))
		logical := tid.String()
		if idv, ok := m["id"]; ok && idv.Kind == KindString && idv.Str != "" {
			logical = idv.Str
		}
		tidToLogical[tid] = logical
		metaCache[tid] = m
	}

	var treeNodes []TreeNode
	var blocks []BlockNodeSnapshot
	visited := make(map[OpID]struct{}, len(liveNodes))
	collectTreePreorderLocked(d, RootParent(), nil, tidToLogical, metaCache, texts, visited, &treeNodes, &blocks)

	return DocSnapshot{
		Texts:        texts,
		Tree:         treeNodes,
		Blocks:       blocks,
		Entries:      entries,
		StoreEntries: storeEntries,
	}
}

func collectTreePreorderLocked(
	d *Doc,
	parent TreeParent,
	parentLogical *string,
	tidToLogical map[OpID]string,
	metaCache map[OpID]map[string]Value,
	texts map[string]string,
	visited map[OpID]struct{},
	outNodes *[]TreeNode,
	outBlocks *[]BlockNodeSnapshot,
) {
	children := d.tree.Children(parent)
	for _, tid := range children {
		if _, seen := visited[tid]; seen || d.tree.IsDeleted(tid) {
			continue
		}
		visited[tid] = struct{}{}

		logical := tidToLogical[tid]
		if logical == "" {
			logical = tid.String()
		}
		orderKey, _ := d.tree.FractionalIndex(tid)
		m := metaCache[tid]

		var kind *string
		if kv, ok := m["kind"]; ok && kv.Kind == KindString {
			s := kv.Str
			kind = &s
		}
		var blockType *string
		if bv, ok := m["blockType"]; ok && bv.Kind == KindString {
			s := bv.Str
			blockType = &s
		}
		attrs := make(map[string]Value)
		if av, ok := m["attrs"]; ok && av.Kind == KindMap {
			for k, v := range av.Map {
				attrs[k] = v.Clone()
			}
		}

		var parentCopy *string
		if parentLogical != nil {
			p := *parentLogical
			parentCopy = &p
		}

		*outNodes = append(*outNodes, TreeNode{
			TreeID:   tid.String(),
			ID:       logical,
			ParentID: parentCopy,
			OrderKey: orderKey,
			Kind:     kind,
			Attrs:    attrs,
		})

		if blockType != nil {
			attrsCopy := make(map[string]Value, len(attrs))
			for k, v := range attrs {
				attrsCopy[k] = v.Clone()
			}
			var bpCopy *string
			if parentLogical != nil {
				p := *parentLogical
				bpCopy = &p
			}
			*outBlocks = append(*outBlocks, BlockNodeSnapshot{
				ID:        logical,
				ParentID:  bpCopy,
				OrderKey:  orderKey,
				BlockType: *blockType,
				Text:      texts[logical],
				Attrs:     attrsCopy,
			})
		}

		curLogical := logical
		collectTreePreorderLocked(d, NodeParent(tid), &curLogical, tidToLogical, metaCache, texts, visited, outNodes, outBlocks)
	}
}


package crdt

import "slices"

// TreeParentKind discriminates the parent of a MoveTree node.
type TreeParentKind uint8

const (
	TreeParentRoot  TreeParentKind = 0
	TreeParentTrash TreeParentKind = 1
	TreeParentNode  TreeParentKind = 2
)

// TreeParent identifies the parent of a node in MoveTree.
type TreeParent struct {
	Kind TreeParentKind
	Node OpID // valid only when Kind == TreeParentNode
}

func RootParent() TreeParent        { return TreeParent{Kind: TreeParentRoot} }
func TrashParent() TreeParent       { return TreeParent{Kind: TreeParentTrash} }
func NodeParent(id OpID) TreeParent { return TreeParent{Kind: TreeParentNode, Node: id} }

func (p TreeParent) Equal(other TreeParent) bool {
	if p.Kind != other.Kind {
		return false
	}
	if p.Kind == TreeParentNode {
		return p.Node == other.Node
	}
	return true
}

// TreeMoveOp is a Kleppmann (2021) movable tree operation (covers create, move,
// reorder, and delete-to-trash uniformly).
type TreeMoveOp struct {
	Stamp    LamportStamp
	Target   OpID
	Parent   TreeParent
	OrderKey string
}

type treeNodeState struct {
	parent   TreeParent
	orderKey string
}

type treeLogEntry struct {
	op        TreeMoveOp
	oldExists bool
	oldParent TreeParent
	oldKey    string
	applied   bool
}

// MoveTree implements Kleppmann et al. (2021) cycle-free movable tree CRDT with
// jitter-free base62 fractional indexing.
type MoveTree struct {
	nodes map[OpID]treeNodeState
	log   []treeLogEntry // strictly sorted ascending by op.Stamp
	seen  map[OpID]struct{}
}

// NewMoveTree creates an empty MoveTree.
func NewMoveTree() *MoveTree {
	return &MoveTree{
		nodes: make(map[OpID]treeNodeState),
		seen:  make(map[OpID]struct{}),
	}
}

// Apply integrates a TreeMoveOp via Kleppmann's Undo-Do-Redo algorithm,
// guaranteeing acyclicity and strong eventual consistency under arbitrary reorder.
func (mt *MoveTree) Apply(op TreeMoveOp) {
	if _, dup := mt.seen[op.Stamp.ID]; dup {
		return
	}
	mt.seen[op.Stamp.ID] = struct{}{}

	idx, _ := slices.BinarySearchFunc(mt.log, op.Stamp, func(e treeLogEntry, target LamportStamp) int {
		return e.op.Stamp.Compare(target)
	})

	// 1. Undo all log entries after idx in reverse order.
	for i := len(mt.log) - 1; i >= idx; i-- {
		mt.undoEntry(&mt.log[i])
	}

	// 2. Do op.
	entry := mt.doOp(op)
	mt.log = slices.Insert(mt.log, idx, entry)

	// 3. Redo all subsequent entries in forward order.
	for i := idx + 1; i < len(mt.log); i++ {
		mt.log[i] = mt.doOp(mt.log[i].op)
	}
}

func (mt *MoveTree) undoEntry(e *treeLogEntry) {
	if !e.applied {
		return
	}
	if e.oldExists {
		mt.nodes[e.op.Target] = treeNodeState{
			parent:   e.oldParent,
			orderKey: e.oldKey,
		}
	} else {
		delete(mt.nodes, e.op.Target)
	}
}

func (mt *MoveTree) doOp(op TreeMoveOp) treeLogEntry {
	old, oldExists := mt.nodes[op.Target]
	if mt.wouldCycle(op.Target, op.Parent) {
		return treeLogEntry{
			op:        op,
			oldExists: oldExists,
			oldParent: old.parent,
			oldKey:    old.orderKey,
			applied:   false,
		}
	}
	mt.nodes[op.Target] = treeNodeState{
		parent:   op.Parent,
		orderKey: op.OrderKey,
	}
	return treeLogEntry{
		op:        op,
		oldExists: oldExists,
		oldParent: old.parent,
		oldKey:    old.orderKey,
		applied:   true,
	}
}

// wouldCycle reports whether setting target's parent to newParent creates a cycle.
func (mt *MoveTree) wouldCycle(target OpID, newParent TreeParent) bool {
	if newParent.Kind != TreeParentNode {
		return false
	}
	cur := newParent.Node
	steps := 0
	limit := len(mt.nodes) + 2
	for steps < limit {
		if cur == target {
			return true
		}
		st, ok := mt.nodes[cur]
		if !ok || st.parent.Kind != TreeParentNode {
			return false
		}
		cur = st.parent.Node
		steps++
	}
	return true
}

// WouldCycle checks whether moving target under newParent would create a cycle
// in the current live state.
func (mt *MoveTree) WouldCycle(target OpID, newParent TreeParent) bool {
	return mt.wouldCycle(target, newParent)
}

// Exists reports whether target exists in the tree (live or trashed).
func (mt *MoveTree) Exists(target OpID) bool {
	_, ok := mt.nodes[target]
	return ok
}

// IsDeleted reports whether target is missing, trashed, or under a trashed ancestor.
func (mt *MoveTree) IsDeleted(target OpID) bool {
	cur := target
	steps := 0
	limit := len(mt.nodes) + 2
	for steps < limit {
		st, ok := mt.nodes[cur]
		if !ok {
			return true
		}
		switch st.parent.Kind {
		case TreeParentTrash:
			return true
		case TreeParentRoot:
			return false
		case TreeParentNode:
			cur = st.parent.Node
		}
		steps++
	}
	return true
}

// Parent returns the current parent of target (if present and not deleted).
func (mt *MoveTree) Parent(target OpID) (TreeParent, bool) {
	st, ok := mt.nodes[target]
	if !ok || mt.IsDeleted(target) {
		return TreeParent{}, false
	}
	return st.parent, true
}

// FractionalIndex returns the current base62 order_key of target.
func (mt *MoveTree) FractionalIndex(target OpID) (string, bool) {
	st, ok := mt.nodes[target]
	if !ok || mt.IsDeleted(target) {
		return "", false
	}
	return st.orderKey, true
}

// Children returns all live direct children of parent sorted deterministically
// by (OrderKey, TreeID.Peer, TreeID.Counter).
func (mt *MoveTree) Children(parent TreeParent) []OpID {
	if parent.Kind == TreeParentTrash {
		return nil
	}
	if parent.Kind == TreeParentNode && mt.IsDeleted(parent.Node) {
		return nil
	}
	type childRec struct {
		id  OpID
		key string
	}
	var kids []childRec
	for id, st := range mt.nodes {
		if st.parent.Equal(parent) {
			kids = append(kids, childRec{id: id, key: st.orderKey})
		}
	}
	slices.SortFunc(kids, func(a, b childRec) int {
		if a.key < b.key {
			return -1
		}
		if a.key > b.key {
			return 1
		}
		return a.id.Compare(b.id)
	})
	out := make([]OpID, len(kids))
	for i, k := range kids {
		out[i] = k.id
	}
	return out
}

// LiveNodes returns all live node IDs in deterministic OpID order.
func (mt *MoveTree) LiveNodes() []OpID {
	out := make([]OpID, 0, len(mt.nodes))
	for id := range mt.nodes {
		if !mt.IsDeleted(id) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, func(a, b OpID) int { return a.Compare(b) })
	return out
}

// ComputeOrderKey computes a deterministic fractional index to place a node
// at child index `idx` under `parent` (excluding `exclude` if non-nil).
// Returns the new order key, plus optional rebalance moves if concurrent peers
// previously produced identical order keys at the insertion boundary.
func (mt *MoveTree) ComputeOrderKey(parent TreeParent, idx int, exclude *OpID) (string, error) {
	kids := mt.Children(parent)
	filtered := make([]OpID, 0, len(kids))
	for _, k := range kids {
		if exclude != nil && k == *exclude {
			continue
		}
		filtered = append(filtered, k)
	}
	if idx < 0 {
		idx = 0
	}
	if idx > len(filtered) {
		idx = len(filtered)
	}
	var leftKey, rightKey string
	if idx > 0 {
		leftKey = mt.nodes[filtered[idx-1]].orderKey
	}
	if idx < len(filtered) {
		rightKey = mt.nodes[filtered[idx]].orderKey
	}
	// If concurrent inserts generated identical order keys at the boundary,
	// extend leftKey slightly so OrderKeyBetween still yields a valid key.
	if leftKey != "" && rightKey != "" && leftKey == rightKey {
		return OrderKeyBetween(leftKey, "")
	}
	return OrderKeyBetween(leftKey, rightKey)
}

// shallowTreeNode captures one node's materialized state for shallow snapshots.
type shallowTreeNode struct {
	id       OpID
	stamp    LamportStamp
	parent   TreeParent
	orderKey string
}

// exportShallowNodes exports the latest applied move per node in stamp order.
func (mt *MoveTree) exportShallowNodes() []shallowTreeNode {
	latest := make(map[OpID]LamportStamp, len(mt.nodes))
	for _, e := range mt.log {
		if e.applied {
			latest[e.op.Target] = e.op.Stamp
		}
	}
	out := make([]shallowTreeNode, 0, len(mt.nodes))
	for id, st := range mt.nodes {
		stamp := latest[id]
		if stamp.ID == (OpID{}) {
			stamp = LamportStamp{Lamport: 1, ID: id}
		}
		out = append(out, shallowTreeNode{
			id:       id,
			stamp:    stamp,
			parent:   st.parent,
			orderKey: st.orderKey,
		})
	}
	slices.SortFunc(out, func(a, b shallowTreeNode) int {
		return a.stamp.Compare(b.stamp)
	})
	return out
}

func (mt *MoveTree) importShallowNodes(nodes []shallowTreeNode) {
	for _, n := range nodes {
		mt.Apply(TreeMoveOp{
			Stamp:    n.stamp,
			Target:   n.id,
			Parent:   n.parent,
			OrderKey: n.orderKey,
		})
	}
}

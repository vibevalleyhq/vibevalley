package crdt

import (
	"cmp"
	"slices"
	"sort"
	"strings"
)

// ---- History, Checkout, Fork, Restore --------------------------------------

// History returns all committed changes in deterministic (Lamport, Peer, Counter) order.
func (d *Doc) History() ([]HistoryEntry, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.historyLocked(), nil
}

func (d *Doc) historyLocked() []HistoryEntry {
	entries := make([]HistoryEntry, 0, len(d.allChanges))
	for _, ch := range d.allChanges {
		if ch.Len == 0 {
			continue
		}
		var metaCopy *CommitMeta
		if ch.Meta != nil {
			m := ch.Meta.Clone()
			metaCopy = &m
		}
		entries = append(entries, HistoryEntry{
			ID:              ch.ID,
			Lamport:         ch.Lamport,
			Timestamp:       ch.Timestamp,
			BeforeFrontiers: ch.Deps.Clone(),
			AfterFrontiers:  NewFrontiers(ch.endID()),
			Meta:            metaCopy,
		})
	}
	slices.SortFunc(entries, func(a, b HistoryEntry) int {
		return cmp.Or(cmp.Compare(a.Lamport, b.Lamport), a.ID.Compare(b.ID))
	})
	return entries
}

// LatestCommitMeta returns the decoded CommitMeta of the newest commit if present.
func (d *Doc) LatestCommitMeta() *CommitMeta {
	d.mu.RLock()
	defer d.mu.RUnlock()
	entries := d.historyLocked()
	for _, entrie := range slices.Backward(entries) {
		if entrie.Meta != nil {
			m := entrie.Meta.Clone()
			return &m
		}
	}
	return nil
}

func (d *Doc) findChangeContainingLocked(id OpID) *Change {
	list := d.changesByPeer[id.Peer]
	if len(list) == 0 {
		return nil
	}
	lo, hi := 0, len(list)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if list[mid].ID.Counter <= id.Counter {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	idx := lo - 1
	if idx < 0 {
		return nil
	}
	ch := list[idx]
	if id.Counter < ch.endCounter() {
		return ch
	}
	return nil
}

// causalClosureLocked computes the exact VersionVector and ordered changes
// causally preceding (and including) frontiers.
func (d *Doc) causalClosureLocked(frontiers Frontiers) (VersionVector, []*Change, error) {
	if frontiers.IsEmpty() {
		if d.shallow != nil && !d.shallow.vv.IsEmpty() {
			return VersionVector{}, nil, newErr(ErrShallowHistory, "cannot checkout empty frontier on shallow document")
		}
		return NewVersionVector(), nil, nil
	}

	targetVV := NewVersionVector()
	visited := make(map[OpID]struct{})
	queue := append([]OpID(nil), frontiers.ids...)

	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if d.shallow != nil && d.shallow.vv.Includes(id) {
			targetVV.Merge(d.shallow.vv)
			continue
		}
		ch := d.findChangeContainingLocked(id)
		if ch == nil {
			return VersionVector{}, nil, newErr(ErrNotFound, "frontier op %s not found in oplog", id.String())
		}
		targetVV.Extend(id, 1)
		if _, seen := visited[ch.ID]; seen {
			continue
		}
		visited[ch.ID] = struct{}{}
		for _, dep := range ch.Deps.ids {
			queue = append(queue, dep)
		}
		// Also include earlier changes from the same peer (implicit peer chain).
		if ch.ID.Counter > 0 {
			prevID := OpID{Peer: ch.ID.Peer, Counter: ch.ID.Counter - 1}
			queue = append(queue, prevID)
		}
	}

	if d.shallow != nil {
		for _, p := range d.shallow.vv.Peers() {
			if targetVV.Get(p) < d.shallow.vv.Get(p) {
				return VersionVector{}, nil, newErr(ErrShallowHistory, "frontier predates shallow snapshot baseline")
			}
		}
	}

	selected := make([]*Change, 0, len(visited))
	for _, ch := range d.allChanges {
		limit := targetVV.Get(ch.ID.Peer)
		if ch.ID.Counter < limit {
			if ch.endCounter() <= limit {
				selected = append(selected, ch)
			} else {
				// Slice change to counters < limit.
				selected = append(selected, sliceChange(ch, limit))
			}
		}
	}
	// Sort topologically by (Lamport, Peer, Counter).
	slices.SortFunc(selected, func(a, b *Change) int {
		return cmp.Or(cmp.Compare(a.Lamport, b.Lamport), a.ID.Compare(b.ID))
	})
	return targetVV, selected, nil
}

func sliceChange(ch *Change, maxCounter Counter) *Change {
	cp := ch.clone()
	cp.Ops = nil
	for _, op := range ch.Ops {
		if op.ID.Counter >= maxCounter {
			break
		}
		if op.Kind == OpTextInsert && op.ID.Counter+Counter(op.Len) > maxCounter {
			keep := int(maxCounter - op.ID.Counter)
			opCopy := cloneOp(op)
			opCopy.RunesLenTruncate(keep)
			cp.Ops = append(cp.Ops, opCopy)
			break
		}
		cp.Ops = append(cp.Ops, cloneOp(op))
	}
	cp.Len = uint32(maxCounter - ch.ID.Counter)
	return cp
}

func (op *Op) RunesLenTruncate(keep int) {
	if op.TextInsert != nil && keep < len(op.TextInsert.Runes) {
		op.TextInsert.Runes = op.TextInsert.Runes[:keep]
		op.Len = uint32(keep)
	}
}

func (d *Doc) forkAtLocked(frontiers Frontiers) (*Doc, error) {
	_, selected, err := d.causalClosureLocked(frontiers)
	if err != nil {
		return nil, err
	}
	forked := newDocWithPeer(randomPeerID())
	if d.shallow != nil {
		forked.applyShallowStateLocked(d.shallow.clone())
	}
	for _, ch := range selected {
		forked.integrateChangeLocked(ch.clone())
	}
	return forked, nil
}

// CheckoutSnapshot returns a read-only deterministic projection at historical
// frontiers without mutating the live document.
func (d *Doc) CheckoutSnapshot(frontiers Frontiers) (DocSnapshot, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	forked, err := d.forkAtLocked(frontiers)
	if err != nil {
		return DocSnapshot{}, err
	}
	return forked.projectSnapshotLocked(), nil
}

// ForkAt returns an independent Doc rooted at frontiers.
func (d *Doc) ForkAt(frontiers Frontiers) (*Doc, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.forkAtLocked(frontiers)
}

// RestoreTo reverts the live document to match the state at target frontiers
// by emitting forward compensating operations and committing with meta.
func (d *Doc) RestoreTo(target Frontiers, meta CommitMeta) (Frontiers, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	targetDoc, err := d.forkAtLocked(target)
	if err != nil {
		return Frontiers{}, err
	}
	targetSnap := targetDoc.projectSnapshotLocked()
	curSnap := d.projectSnapshotLocked()

	// 1. Reconcile texts.
	for k := range curSnap.Texts {
		if _, ok := targetSnap.Texts[k]; !ok {
			if err := d.textContainerDeleteLocked(k); err != nil {
				return Frontiers{}, err
			}
		}
	}
	targetTextKeys := make([]string, 0, len(targetSnap.Texts))
	for k := range targetSnap.Texts {
		targetTextKeys = append(targetTextKeys, k)
	}
	sort.Strings(targetTextKeys)
	for _, k := range targetTextKeys {
		if err := d.textUpdateDiffLocked(k, targetSnap.Texts[k]); err != nil {
			return Frontiers{}, err
		}
	}

	// 2. Reconcile entries & entry_meta.
	d.syncMapObjectExactLocked([]string{entriesRoot}, targetSnap.Entries)
	targetMeta := make(map[string]Value, len(targetSnap.StoreEntries))
	for _, se := range targetSnap.StoreEntries {
		targetMeta[se.Path] = MapValue(map[string]Value{
			"kind": StringValue(se.Kind),
			"mime": StringValue(se.MIME),
		})
	}
	d.syncMapObjectExactLocked([]string{entryMetaRoot}, targetMeta)

	// 3. Reconcile tree nodes.
	targetTreeLive := make(map[OpID]struct{})
	for _, tid := range targetDoc.tree.LiveNodes() {
		targetTreeLive[tid] = struct{}{}
	}
	for _, tid := range d.tree.LiveNodes() {
		if _, keep := targetTreeLive[tid]; !keep {
			d.emitTreeMoveLocked(tid, TrashParent(), InitialOrderKey())
		}
	}
	for _, tid := range targetDoc.tree.LiveNodes() {
		p, _ := targetDoc.tree.Parent(tid)
		okKey, _ := targetDoc.tree.FractionalIndex(tid)
		curP, curOk := d.tree.Parent(tid)
		curKey, _ := d.tree.FractionalIndex(tid)
		if !curOk || !curP.Equal(p) || curKey != okKey {
			d.emitTreeMoveLocked(tid, p, okKey)
		}
		if tMeta, ok := targetDoc.maps.GetMap(treeMetaPath(tid)); ok {
			d.syncMapObjectExactLocked(treeMetaPath(tid), tMeta)
		}
	}

	return d.commitLocked(meta), nil
}

// ---- Selective Origin Undo & Local UndoManager -----------------------------

// UndoOrigin selectively undoes all commits whose CommitMeta.Origin equals
// targetOrigin (since the last undo of targetOrigin), generating compensating
// operations that preserve concurrent human and other-agent edits.
// Returns the number of target commits reverted (0 if none or already undone).
func (d *Doc) UndoOrigin(targetOrigin string, undoMeta CommitMeta) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	undoMarker := "undo:" + targetOrigin
	var lastUndoLamport uint64
	hasLastUndo := false
	for _, ch := range d.allChanges {
		if ch.Meta != nil && ch.Meta.Origin == undoMarker {
			if !hasLastUndo || ch.Lamport > lastUndoLamport {
				lastUndoLamport = ch.Lamport
				hasLastUndo = true
			}
		}
	}

	var targets []*Change
	for _, ch := range d.allChanges {
		if ch.Len == 0 || ch.Meta == nil || ch.Meta.Origin != targetOrigin {
			continue
		}
		if hasLastUndo && ch.Lamport <= lastUndoLamport {
			continue
		}
		targets = append(targets, ch)
	}
	if len(targets) == 0 {
		return 0, nil
	}

	slices.SortFunc(targets, func(a, b *Change) int {
		if a.Lamport < b.Lamport {
			return -1
		}
		if a.Lamport > b.Lamport {
			return 1
		}
		return a.ID.Compare(b.ID)
	})

	return d.revertChangesLocked(targets, undoMeta), nil
}

// revertChangesLocked generates compensating operations for the given target
// changes without clobbering concurrent/later edits from other changes.
// Returns the count of target changes that produced at least one compensating op.
func (d *Doc) revertChangesLocked(targets []*Change, meta CommitMeta) int {
	targetOpSet := make(map[OpID]struct{})
	for _, ch := range targets {
		for _, op := range ch.Ops {
			targetOpSet[op.ID] = struct{}{}
		}
	}

	reverted := 0
	// Track which (path, key) or tree target we've already compensated so
	// multi-commit undos (e.g., color: gray -> red -> crimson) revert cleanly
	// to the pre-target state ("gray") while counting each commit that touched it.
	compensatedMapKeys := make(map[mapEntryKey]bool)
	compensatedTreeNodes := make(map[OpID]bool)

	// Process newest target change first so text deletions/restores and LWW checks
	// observe the exact winning state.
	for _, ch := range slices.Backward(targets) {

		hadEffect := false

		for _, op := range slices.Backward(ch.Ops) {

			switch op.Kind {
			case OpTextInsert:
				ti := op.TextInsert
				t := d.texts[ti.Key]
				if t == nil {
					continue
				}
				liveRanges := t.LiveOpRanges(ti.ID, uint32(len(ti.Runes)))
				for _, lr := range liveRanges {
					delOp := TextDeleteOp{Key: ti.Key, Target: lr.Target, Len: lr.Len}
					t.ApplyDelete(delOp)
					id, lam := d.allocOp(1)
					d.recordLocalOp(Op{Kind: OpTextDelete, ID: id, Lamport: lam, Len: 1, TextDelete: &delOp})
					hadEffect = true
				}

			case OpTextDelete:
				td := op.TextDelete
				t := d.texts[td.Key]
				if t == nil {
					continue
				}
				visPos, runes, ok := t.DeletedRunesAt(td.Target, td.Len)
				if !ok || len(runes) == 0 {
					continue
				}
				// Do not revive characters that were created by the same undone target set.
				if _, selfCreated := targetOpSet[td.Target]; selfCreated {
					continue
				}
				if err := d.textInsertLocked(td.Key, visPos, string(runes)); err == nil {
					hadEffect = true
				}

			case OpMap:
				mo := op.MapOp
				mk := mapEntryKey{path: encodeMapPath(mo.Path), key: mo.Key}
				winner, hasWinner := d.maps.CurrentWinner(mo.Path, mo.Key)
				if !hasWinner {
					continue
				}
				// Only revert if the current winner belongs to the target changes being undone!
				// If another human or session overwrote this key later, leave it untouched.
				if _, winnerInTarget := targetOpSet[winner.Stamp.ID]; !winnerInTarget {
					continue
				}
				if compensatedMapKeys[mk] {
					// Earlier target commit also modified this same key; count commit as reverted.
					hadEffect = true
					continue
				}
				compensatedMapKeys[mk] = true
				hist := d.maps.History(mo.Path, mo.Key)
				var prev *MapOp
				for _, p := range slices.Backward(hist) {
					if _, inTarget := targetOpSet[p.Stamp.ID]; !inTarget && p.Stamp.Compare(winner.Stamp) < 0 {

						prev = &p
						break
					}
				}
				if prev == nil || prev.Kind == MapOpDelete {
					d.mapDeleteLocked(mo.Path, mo.Key)
				} else if prev.Kind == MapOpEnsureMap {
					d.mapEnsureMapLocked(mo.Path, mo.Key)
				} else {
					d.mapSetLocked(mo.Path, mo.Key, prev.Val)
				}
				hadEffect = true

			case OpTreeMove:
				tm := op.TreeMove
				// Find the latest applied move for tm.Target.
				var latestApplied *TreeMoveOp
				for _, v := range slices.Backward(d.tree.log) {
					if v.applied && v.op.Target == tm.Target {
						o := v.op
						latestApplied = &o
						break
					}
				}
				if latestApplied == nil {
					continue
				}
				if _, winnerInTarget := targetOpSet[latestApplied.Stamp.ID]; !winnerInTarget {
					continue
				}
				if compensatedTreeNodes[tm.Target] {
					hadEffect = true
					continue
				}
				compensatedTreeNodes[tm.Target] = true
				// Find latest applied move for tm.Target outside targetOpSet.
				var prevMove *TreeMoveOp
				for _, entry := range slices.Backward(d.tree.log) {

					if entry.op.Target != tm.Target || !entry.applied {
						continue
					}
					if _, inTarget := targetOpSet[entry.op.Stamp.ID]; !inTarget && entry.op.Stamp.Compare(latestApplied.Stamp) < 0 {
						o := entry.op
						prevMove = &o
						break
					}
				}
				if prevMove == nil {
					// Node was created by target -> delete to TRASH.
					d.emitTreeMoveLocked(tm.Target, TrashParent(), InitialOrderKey())
				} else {
					parent := prevMove.Parent
					if parent.Kind == TreeParentNode && (d.tree.IsDeleted(parent.Node) || d.tree.WouldCycle(tm.Target, parent)) {
						parent = RootParent()
					}
					d.emitTreeMoveLocked(tm.Target, parent, prevMove.OrderKey)
				}
				hadEffect = true
			}
		}

		if hadEffect {
			reverted++
		}
	}

	if reverted > 0 {
		d.commitLocked(meta)
	}
	return reverted
}

// UndoManager provides local, origin-isolated undo/redo for a single peer,
// excluding remote/agent origins matching excludeOriginPrefixes.
type UndoManager struct {
	doc                   *Doc
	excludeOriginPrefixes []string
	undoStack             []*Change
	redoStack             []*Change
	applying              bool
}

// NewUndoManager attaches an origin-isolated UndoManager to doc.
func (d *Doc) NewUndoManager(excludeOriginPrefixes []string) *UndoManager {
	d.mu.Lock()
	defer d.mu.Unlock()
	um := &UndoManager{
		doc:                   d,
		excludeOriginPrefixes: append([]string(nil), excludeOriginPrefixes...),
	}
	d.undoManagers = append(d.undoManagers, um)
	return um
}

func (um *UndoManager) onLocalCommitLocked(ch *Change) {
	if um.applying || ch.Len == 0 {
		return
	}
	origin := ""
	if ch.Meta != nil {
		origin = ch.Meta.Origin
	}
	for _, prefix := range um.excludeOriginPrefixes {
		if strings.HasPrefix(origin, prefix) {
			return
		}
	}
	um.undoStack = append(um.undoStack, ch)
	um.redoStack = nil
}

// CanUndo reports whether there is a local commit available to undo.
func (um *UndoManager) CanUndo() bool {
	um.doc.mu.RLock()
	defer um.doc.mu.RUnlock()
	return len(um.undoStack) > 0
}

// CanRedo reports whether there is an undone local commit available to redo.
func (um *UndoManager) CanRedo() bool {
	um.doc.mu.RLock()
	defer um.doc.mu.RUnlock()
	return len(um.redoStack) > 0
}

// Undo reverts the most recent local commit without disturbing concurrent remote/agent edits.
func (um *UndoManager) Undo() (bool, error) {
	return um.stepStack(&um.undoStack, &um.redoStack, "undo:local"), nil
}

// Redo re-applies the most recently undone local commit.
func (um *UndoManager) Redo() (bool, error) {
	return um.stepStack(&um.redoStack, &um.undoStack, "redo:local"), nil
}

func (um *UndoManager) stepStack(from, to *[]*Change, origin string) bool {
	um.doc.mu.Lock()
	defer um.doc.mu.Unlock()
	if len(*from) == 0 {
		return false
	}
	target := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]

	um.applying = true
	defer func() { um.applying = false }()

	beforeLen := len(um.doc.allChanges)
	if um.doc.revertChangesLocked([]*Change{target}, CommitMeta{Origin: origin}) == 0 {
		return false
	}
	if len(um.doc.allChanges) > beforeLen {
		*to = append(*to, um.doc.allChanges[len(um.doc.allChanges)-1])
	}
	return true
}


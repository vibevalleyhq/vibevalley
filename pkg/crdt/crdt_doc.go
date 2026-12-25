package crdt

import (
	"crypto/rand"
	"encoding/binary"
	"slices"
	"sort"
)

const (
	textsIndexRoot = "__texts__"
	entriesRoot    = "entries"
	entryMetaRoot  = "entry_meta"
	treeMetaRoot   = "__tree_meta__"
)

// OpKind identifies the concrete operation type inside an OpLog Change.
type opKind uint8

const (
	opTextInsert opKind = 1
	opTextDelete opKind = 2
	opTreeMove   opKind = 3
	opMap        opKind = 4
)

// Op is one atomic operation stored in a Change.
type intOp struct {
	Kind       opKind
	ID         OpID
	Lamport    uint64
	Len        uint32 // 1 for non-text ops; len(Runes) for OpTextInsert; 1 for OpTextDelete
	TextInsert *textInsertOp
	TextDelete *textDeleteOp
	TreeMove   *treeMoveOp
	MapOp      *intMapOp
}

// Change is an immutable committed batch of operations authored by one PeerID.
type intChange struct {
	ID        OpID   // start OpID (Peer, startCounter)
	Lamport   uint64 // start Lamport
	Len       uint32 // total counter span consumed by Ops
	Timestamp int64
	Deps      Frontiers
	Meta      *CommitMeta
	Ops       []intOp
}

func (c *intChange) endID() OpID {
	if c.Len == 0 {
		return c.ID
	}
	return OpID{Peer: c.ID.Peer, Counter: c.ID.Counter + Counter(c.Len-1)}
}

func (c *intChange) endCounter() Counter {
	return c.ID.Counter + Counter(c.Len)
}

func (c *intChange) clone() *intChange {
	cp := &intChange{
		ID:        c.ID,
		Lamport:   c.Lamport,
		Len:       c.Len,
		Timestamp: c.Timestamp,
		Deps:      c.Deps.Clone(),
		Ops:       make([]intOp, len(c.Ops)),
	}
	if c.Meta != nil {
		m := c.Meta.Clone()
		cp.Meta = &m
	}
	for i, op := range c.Ops {
		cp.Ops[i] = cloneOp(op)
	}
	return cp
}

func cloneOp(op intOp) intOp {
	cp := op
	if op.TextInsert != nil {
		ti := *op.TextInsert
		ti.Runes = append([]rune(nil), ti.Runes...)
		cp.TextInsert = &ti
	}
	if op.TextDelete != nil {
		td := *op.TextDelete
		cp.TextDelete = &td
	}
	if op.TreeMove != nil {
		tm := *op.TreeMove
		cp.TreeMove = &tm
	}
	if op.MapOp != nil {
		mo := cloneMapOp(*op.MapOp)
		cp.MapOp = &mo
	}
	return cp
}

// shallowState holds compacted base state for shallow snapshots.
type shallowState struct {
	vv        VersionVector
	frontiers Frontiers
	lamport   uint64
	texts     map[string][]shallowTextSpan
	treeNodes []shallowTreeNode
	mapOps    []intMapOp
}

func (st *shallowState) clone() *shallowState {
	if st == nil {
		return nil
	}
	cp := &shallowState{
		vv:        st.vv.Clone(),
		frontiers: st.frontiers.Clone(),
		lamport:   st.lamport,
		texts:     make(map[string][]shallowTextSpan, len(st.texts)),
		treeNodes: append([]shallowTreeNode(nil), st.treeNodes...),
		mapOps:    make([]intMapOp, len(st.mapOps)),
	}
	for k, spans := range st.texts {
		spCopy := make([]shallowTextSpan, len(spans))
		for i, sp := range spans {
			sp.runes = append([]rune(nil), sp.runes...)
			spCopy[i] = sp
		}
		cp.texts[k] = spCopy
	}
	for i, mo := range st.mapOps {
		cp.mapOps[i] = cloneMapOp(mo)
	}
	return cp
}

func randomPeerID() PeerID {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		v := binary.LittleEndian.Uint64(buf[:])
		if v != 0 {
			return PeerID(v)
		}
	}
	return 1
}

// NewDoc creates a new empty Doc with a random non-zero PeerID.
func newDocImpl() *Doc {
	return newDocWithPeer(randomPeerID())
}

// NewDocWithPeer creates a new empty Doc with the given PeerID.
func intNewDocWithPeer(peerID PeerID) (*Doc, error) {
	return newDocWithPeer(peerID), nil
}

func newDocWithPeer(peerID PeerID) *Doc {
	return &Doc{
		peerID:        peerID,
		vv:            NewVersionVector(),
		changesByPeer: make(map[PeerID][]*intChange),
		texts:         make(map[string]*textCRDT),
		tree:          newMoveTree(),
		maps:          newLWWMapStore(),
	}
}

// DocFromSnapshot creates a Doc initialized from exported binary snapshot or update bytes.
func docFromSnapshotImpl(bytes []byte) (*Doc, error) {
	return docFromSnapshotWithPeer(bytes, randomPeerID())
}

// DocFromSnapshotWithPeer creates a Doc with peerID initialized from snapshot/update bytes.
func docFromSnapshotWithPeer(bytes []byte, peerID PeerID) (*Doc, error) {
	d := newDocWithPeer(peerID)
	if len(bytes) > 0 {
		if err := d.ImportBytes(bytes); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// Frontiers returns the current committed causal frontiers (or including pending ops if committed).
func (d *Doc) Frontiers() Frontiers {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.frontiers.Clone()
}

// VersionVector returns the current VersionVector.
func (d *Doc) VersionVector() VersionVector {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.vv.Clone()
}

// IsShallow reports whether this document was compacted to a shallow snapshot.
func (d *Doc) IsShallow() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.shallow != nil
}

func (d *Doc) allocOp(length uint32) (OpID, uint64) {
	if !d.hasPending {
		d.hasPending = true
		d.pendingStartCtr = d.nextCounter
		d.pendingStartLam = d.lamport + 1
		d.pendingDeps = d.frontiers.Clone()
	}
	id := OpID{Peer: d.peerID, Counter: d.nextCounter}
	d.nextCounter += Counter(length)
	d.lamport++
	lam := d.lamport
	if length > 1 {
		d.lamport += uint64(length - 1)
	}
	return id, lam
}

func (d *Doc) recordLocalOp(op intOp) {
	d.pendingOps = append(d.pendingOps, op)
}

// Commit seals all pending local operations into an immutable Change with CommitMeta.
func (d *Doc) Commit(meta CommitMeta) (Frontiers, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.commitLocked(meta), nil
}

func (d *Doc) commitLocked(meta CommitMeta) Frontiers {
	if !d.hasPending || len(d.pendingOps) == 0 {
		d.hasPending = false
		d.pendingOps = nil
		return d.frontiers.Clone()
	}
	totalLen := uint32(d.nextCounter - d.pendingStartCtr)
	mCopy := meta.Clone()
	ch := &intChange{
		ID:        OpID{Peer: d.peerID, Counter: d.pendingStartCtr},
		Lamport:   d.pendingStartLam,
		Len:       totalLen,
		Timestamp: normalizeTimestamp(meta.At),
		Deps:      d.pendingDeps.Clone(),
		Meta:      &mCopy,
		Ops:       d.pendingOps,
	}
	d.hasPending = false
	d.pendingOps = nil
	d.pendingDeps = Frontiers{}

	d.appendChangeLocked(ch)
	for _, um := range d.undoManagers {
		um.onLocalCommitLocked(ch)
	}
	return d.frontiers.Clone()
}

func normalizeTimestamp(at int64) int64 {
	if at > 10_000_000_000 {
		return at / 1_000
	}
	return at
}

func (d *Doc) appendChangeLocked(ch *intChange) {
	list := d.changesByPeer[ch.ID.Peer]
	idx, _ := slices.BinarySearchFunc(list, ch.ID.Counter, func(elem *intChange, target Counter) int {
		if elem.ID.Counter < target {
			return -1
		}
		if elem.ID.Counter > target {
			return 1
		}
		return 0
	})
	d.changesByPeer[ch.ID.Peer] = slices.Insert(list, idx, ch)
	d.allChanges = append(d.allChanges, ch)

	d.vv.Extend(ch.ID, ch.Len)
	if ch.ID.Peer == d.peerID && ch.endCounter() > d.nextCounter {
		d.nextCounter = ch.endCounter()
	}
	endLam := ch.Lamport + uint64(ch.Len) - 1
	if ch.Len > 0 && endLam > d.lamport {
		d.lamport = endLam
	}

	// Update frontiers: remove any existing frontier tip covered by ch.Deps, then add ch.endID().
	depSet := make(map[OpID]struct{}, len(ch.Deps.ids))
	for _, dep := range ch.Deps.ids {
		depSet[dep] = struct{}{}
	}
	nextTips := make([]OpID, 0, len(d.frontiers.ids)+1)
	for _, tip := range d.frontiers.ids {
		if _, covered := depSet[tip]; !covered {
			nextTips = append(nextTips, tip)
		}
	}
	if ch.Len > 0 {
		nextTips = append(nextTips, ch.endID())
	}
	d.frontiers = newFrontiers(nextTips...)
}

func (d *Doc) ensureTextLocked(key string) *textCRDT {
	t := d.texts[key]
	if t == nil {
		t = newTextCRDT()
		d.texts[key] = t
	}
	return t
}

func (d *Doc) isTextAliveLocked(key string) bool {
	_, ok := d.maps.GetKey([]string{textsIndexRoot}, key)
	return ok
}

func (d *Doc) touchTextAliveLocked(key string) {
	if d.isTextAliveLocked(key) {
		return
	}
	id, lam := d.allocOp(1)
	mo := intMapOp{
		Stamp: lamportStamp{Lamport: lam, ID: id},
		Path:  []string{textsIndexRoot},
		Key:   key,
		Kind:  mapOpEnsureMap,
	}
	d.maps.Apply(mo)
	d.recordLocalOp(intOp{Kind: opMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
}

// ---- Text operations -------------------------------------------------------

// TextGet returns the current visible text for key, or ("", false) if absent.
func (d *Doc) TextGet(key string) (string, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if !d.isTextAliveLocked(key) {
		return "", false
	}
	t := d.texts[key]
	if t == nil {
		return "", true
	}
	return t.String(), true
}

// TextInsert inserts UTF-8 text at Unicode rune index pos (clamped to length).
func (d *Doc) TextInsert(key string, pos int, text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textInsertLocked(key, pos, text)
}

func (d *Doc) textInsertLocked(key string, pos int, text string) error {
	d.touchTextAliveLocked(key)
	t := d.ensureTextLocked(key)
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	id, lam := d.allocOp(uint32(len(runes)))
	op, ok := t.PrepareInsert(key, id, pos, text)
	if !ok {
		return nil
	}
	t.ApplyInsert(op)
	d.recordLocalOp(intOp{
		Kind:       opTextInsert,
		ID:         id,
		Lamport:    lam,
		Len:        uint32(len(runes)),
		TextInsert: &op,
	})
	return nil
}

// TextDelete deletes length Unicode runes starting at pos.
func (d *Doc) TextDelete(key string, pos, length int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textDeleteLocked(key, pos, length)
}

func (d *Doc) textDeleteLocked(key string, pos, length int) error {
	d.touchTextAliveLocked(key)
	t := d.ensureTextLocked(key)
	ops := t.PrepareDelete(key, pos, length)
	for _, delOp := range ops {
		opCopy := delOp
		t.ApplyDelete(opCopy)
		id, lam := d.allocOp(1)
		d.recordLocalOp(intOp{
			Kind:       opTextDelete,
			ID:         id,
			Lamport:    lam,
			Len:        1,
			TextDelete: &opCopy,
		})
	}
	return nil
}

// TextSplice deletes deleteLen runes at pos and inserts text at pos.
func (d *Doc) TextSplice(key string, pos, deleteLen int, insert string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textSpliceLocked(key, pos, deleteLen, insert)
}

func (d *Doc) textSpliceLocked(key string, pos, deleteLen int, insert string) error {
	d.touchTextAliveLocked(key)
	t := d.ensureTextLocked(key)
	total := t.LenUnicode()
	start := min(max(pos, 0), total)
	del := min(max(deleteLen, 0), total-start)
	if del > 0 {
		if err := d.textDeleteLocked(key, start, del); err != nil {
			return err
		}
	}
	if insert != "" {
		if err := d.textInsertLocked(key, start, insert); err != nil {
			return err
		}
	}
	return nil
}

// TextUpdateDiff updates key's text to newText via minimal character splice,
// preserving concurrent edits elsewhere in the text container.
func (d *Doc) TextUpdateDiff(key, newText string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textUpdateDiffLocked(key, newText)
}

func (d *Doc) textUpdateDiffLocked(key, newText string) error {
	d.touchTextAliveLocked(key)
	t := d.ensureTextLocked(key)
	oldText := t.String()
	if oldText == newText {
		return nil
	}
	start, delLen, insert := computeMinimalRuneDiff(oldText, newText)
	return d.textSpliceLocked(key, start, delLen, insert)
}

func (d *Doc) textContainerDeleteLocked(key string) error {
	if t := d.texts[key]; t != nil && t.LenUnicode() > 0 {
		if err := d.textDeleteLocked(key, 0, t.LenUnicode()); err != nil {
			return err
		}
	}
	if !d.isTextAliveLocked(key) {
		return nil
	}
	id, lam := d.allocOp(1)
	mo := intMapOp{
		Stamp: lamportStamp{Lamport: lam, ID: id},
		Path:  []string{textsIndexRoot},
		Key:   key,
		Kind:  mapOpDelete,
	}
	d.maps.Apply(mo)
	d.recordLocalOp(intOp{Kind: opMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
	return nil
}

// ---- Persistent Cursor anchors ---------------------------------------------

// AnchorTextRange anchors Unicode rune range [start, end) on textKey using
// persistent Cursors that survive upstream insertions and deletions.
func (d *Doc) AnchorTextRange(textKey string, start, end int) (TextRangeAnchor, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.ensureTextLocked(textKey)
	length := t.LenUnicode()
	cs := min(max(start, 0), length)
	ce := min(max(end, cs), length)

	startSide := sideMiddle
	if cs >= length {
		startSide = sideRight
	}
	startCur := t.GetCursor(textKey, cs, startSide)

	var endCur cursor
	if ce > cs && ce == length {
		endCur = t.GetCursor(textKey, ce-1, sideRight)
	} else {
		endSide := sideLeft
		if ce >= length {
			endSide = sideRight
		}
		endCur = t.GetCursor(textKey, ce, endSide)
	}

	return TextRangeAnchor{
		TextKey:     textKey,
		StartCursor: startCur.EncodeBase64(),
		EndCursor:   endCur.EncodeBase64(),
	}, nil
}

// ResolveTextRange resolves anchor to current Unicode rune offsets [Start, End).
func (d *Doc) ResolveTextRange(anchor TextRangeAnchor) (ResolvedRange, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.resolveTextRangeLocked(anchor)
}

func (d *Doc) resolveTextRangeLocked(anchor TextRangeAnchor) (ResolvedRange, error) {
	startCur, err := decodeCursorBase64(anchor.StartCursor)
	if err != nil {
		return ResolvedRange{}, err
	}
	endCur, err := decodeCursorBase64(anchor.EndCursor)
	if err != nil {
		return ResolvedRange{}, err
	}
	t := d.texts[anchor.TextKey]
	if t == nil {
		t = newTextCRDT()
	}
	startRes, err := t.ResolveCursor(startCur)
	if err != nil {
		return ResolvedRange{}, err
	}
	endRes, err := t.ResolveCursor(endCur)
	if err != nil {
		return ResolvedRange{}, err
	}
	length := t.LenUnicode()
	start := min(startRes.Pos, length)
	rawEnd := endRes.Pos
	if endCur.HasID && endCur.Side == sideRight && endRes.Update == nil {
		rawEnd++
	}
	end := min(max(rawEnd, start), length)
	updatedStart := anchor.StartCursor
	if startRes.Update != nil {
		updatedStart = startRes.Update.EncodeBase64()
	}
	updatedEnd := anchor.EndCursor
	if endRes.Update != nil {
		updatedEnd = endRes.Update.EncodeBase64()
	}
	return ResolvedRange{
		Start:       start,
		End:         end,
		StartCursor: updatedStart,
		EndCursor:   updatedEnd,
	}, nil
}

// ApplyAnchoredReplacement resolves anchor and splices replacement in place.
func (d *Doc) ApplyAnchoredReplacement(anchor TextRangeAnchor, replacement string) (ResolvedRange, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	resolved, err := d.resolveTextRangeLocked(anchor)
	if err != nil {
		return ResolvedRange{}, err
	}
	if err := d.textSpliceLocked(anchor.TextKey, resolved.Start, resolved.End-resolved.Start, replacement); err != nil {
		return ResolvedRange{}, err
	}
	return resolved, nil
}

// ---- Remote integration ----------------------------------------------------

func (d *Doc) applyShallowStateLocked(st *shallowState) {
	if d.shallow == nil {
		d.shallow = st.clone()
	} else {
		d.shallow.vv.Merge(st.vv)
		if st.lamport > d.shallow.lamport {
			d.shallow.lamport = st.lamport
		}
	}
	d.vv.Merge(st.vv)
	if st.lamport > d.lamport {
		d.lamport = st.lamport
	}
	if d.frontiers.IsEmpty() {
		d.frontiers = st.frontiers.Clone()
	} else if !st.frontiers.IsEmpty() {
		combined := append(d.frontiers.IDs(), st.frontiers.IDs()...)
		d.frontiers = newFrontiers(combined...)
	}
	// Integrate shallow texts, tree nodes, and map ops idempotently.
	textKeys := make([]string, 0, len(st.texts))
	for k := range st.texts {
		textKeys = append(textKeys, k)
	}
	sort.Strings(textKeys)
	for _, k := range textKeys {
		t := d.ensureTextLocked(k)
		t.importShallowSpans(st.texts[k])
	}
	d.tree.importShallowNodes(st.treeNodes)
	for _, mo := range st.mapOps {
		d.maps.Apply(mo)
	}
}

func (d *Doc) canIntegrateChangeLocked(ch *intChange) bool {
	// Previous counter from same peer must already be integrated (unless shallow covers it).
	if ch.ID.Counter > 0 && d.vv.Get(ch.ID.Peer) < ch.ID.Counter {
		return false
	}
	for _, dep := range ch.Deps.ids {
		if !d.vv.Includes(dep) {
			return false
		}
	}
	return true
}

func (d *Doc) integrateChangeLocked(ch *intChange) bool {
	if ch.Len == 0 {
		return false
	}
	curPeerCtr := d.vv.Get(ch.ID.Peer)
	if ch.endCounter() <= curPeerCtr {
		return false // already fully integrated
	}
	// Trim any already-integrated prefix if partial overlap occurred.
	if ch.ID.Counter < curPeerCtr {
		// Rare case: filter ops >= curPeerCtr.
		var remaining []intOp
		for _, op := range ch.Ops {
			if op.ID.Counter+Counter(op.Len) <= curPeerCtr {
				continue
			}
			remaining = append(remaining, cloneOp(op))
		}
		if len(remaining) == 0 {
			return false
		}
		ch = ch.clone()
		ch.Ops = remaining
		ch.ID.Counter = curPeerCtr
		ch.Len = uint32(ch.endCounter() - curPeerCtr)
	}

	for _, op := range ch.Ops {
		switch op.Kind {
		case opTextInsert:
			ti := op.TextInsert
			t := d.ensureTextLocked(ti.Key)
			t.ApplyInsert(*ti)
		case opTextDelete:
			td := op.TextDelete
			t := d.ensureTextLocked(td.Key)
			t.ApplyDelete(*td)
		case opTreeMove:
			d.tree.Apply(*op.TreeMove)
		case opMap:
			d.maps.Apply(*op.MapOp)
		}
	}
	d.appendChangeLocked(ch)
	return true
}

func (d *Doc) drainPendingRemoteLocked() bool {
	changed := false
	for {
		progressed := false
		remaining := d.pendingRemote[:0]
		for _, ch := range d.pendingRemote {
			if d.vv.Get(ch.ID.Peer) >= ch.endCounter() {
				continue // already integrated
			}
			if d.canIntegrateChangeLocked(ch) {
				if d.integrateChangeLocked(ch) {
					changed = true
				}
				progressed = true
			} else {
				remaining = append(remaining, ch)
			}
		}
		d.pendingRemote = remaining
		if !progressed {
			break
		}
	}
	return changed
}

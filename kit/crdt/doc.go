package crdt

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync"
)

const (
	textsIndexRoot = "__texts__"
	entriesRoot    = "entries"
	entryMetaRoot  = "entry_meta"
	treeMetaRoot   = "__tree_meta__"
)

// OpKind identifies the concrete operation type inside an OpLog Change.
type OpKind uint8

const (
	OpTextInsert OpKind = 1
	OpTextDelete OpKind = 2
	OpTreeMove   OpKind = 3
	OpMap        OpKind = 4
)

// Op is one atomic operation stored in a Change.
type Op struct {
	Kind       OpKind
	ID         OpID
	Lamport    uint64
	Len        uint32 // 1 for non-text ops; len(Runes) for OpTextInsert; 1 for OpTextDelete
	TextInsert *TextInsertOp
	TextDelete *TextDeleteOp
	TreeMove   *TreeMoveOp
	MapOp      *MapOp
}

// Change is an immutable committed batch of operations authored by one PeerID.
type Change struct {
	ID        OpID   // start OpID (Peer, startCounter)
	Lamport   uint64 // start Lamport
	Len       uint32 // total counter span consumed by Ops
	Timestamp int64
	Deps      Frontiers
	Meta      *CommitMeta
	Ops       []Op
}

func (c *Change) endID() OpID {
	if c.Len == 0 {
		return c.ID
	}
	return OpID{Peer: c.ID.Peer, Counter: c.ID.Counter + Counter(c.Len-1)}
}

func (c *Change) endCounter() Counter {
	return c.ID.Counter + Counter(c.Len)
}

func (c *Change) clone() *Change {
	cp := &Change{
		ID:        c.ID,
		Lamport:   c.Lamport,
		Len:       c.Len,
		Timestamp: c.Timestamp,
		Deps:      c.Deps.Clone(),
		Ops:       make([]Op, len(c.Ops)),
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

func cloneOp(op Op) Op {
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
	if len(s.Texts) != len(other.Texts) {
		return false
	}
	for k, v := range s.Texts {
		if ov, ok := other.Texts[k]; !ok || ov != v {
			return false
		}
	}
	if len(s.Entries) != len(other.Entries) {
		return false
	}
	for k, v := range s.Entries {
		if ov, ok := other.Entries[k]; !ok || !v.Equal(ov) {
			return false
		}
	}
	if !slices.Equal(s.StoreEntries, other.StoreEntries) {
		return false
	}
	if len(s.Tree) != len(other.Tree) {
		return false
	}
	for i := range s.Tree {
		if !treeNodeEqual(s.Tree[i], other.Tree[i]) {
			return false
		}
	}
	if len(s.Blocks) != len(other.Blocks) {
		return false
	}
	for i := range s.Blocks {
		if !blockNodeEqual(s.Blocks[i], other.Blocks[i]) {
			return false
		}
	}
	return true
}

func ptrStrEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func valueMapEqual(a, b map[string]Value) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		ov, ok := b[k]
		if !ok || !v.Equal(ov) {
			return false
		}
	}
	return true
}

func treeNodeEqual(a, b TreeNode) bool {
	return a.TreeID == b.TreeID &&
		a.ID == b.ID &&
		ptrStrEqual(a.ParentID, b.ParentID) &&
		a.OrderKey == b.OrderKey &&
		ptrStrEqual(a.Kind, b.Kind) &&
		valueMapEqual(a.Attrs, b.Attrs)
}

func blockNodeEqual(a, b BlockNodeSnapshot) bool {
	return a.ID == b.ID &&
		ptrStrEqual(a.ParentID, b.ParentID) &&
		a.OrderKey == b.OrderKey &&
		a.BlockType == b.BlockType &&
		a.Text == b.Text &&
		valueMapEqual(a.Attrs, b.Attrs)
}

// shallowState holds compacted base state for shallow snapshots.
type shallowState struct {
	vv        VersionVector
	frontiers Frontiers
	lamport   uint64
	texts     map[string][]shallowTextSpan
	treeNodes []shallowTreeNode
	mapOps    []MapOp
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
		mapOps:    make([]MapOp, len(st.mapOps)),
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

// Doc is a pure-Go, thread-safe 4-container collaborative CRDT document:
//   - "texts": FugueMax sequence CRDT per key + persistent Cursor anchors
//   - "tree": Kleppmann (2021) cycle-free movable tree + base62 fractional indexing
//   - "entries" & "entry_meta": nested LWW-Element-Map
//   - Causal OpLog with CommitMeta, historical checkout, shallow compaction, and
//     selective UndoOrigin.
type Doc struct {
	mu sync.RWMutex

	peerID      PeerID
	nextCounter Counter
	lamport     uint64

	vv        VersionVector
	frontiers Frontiers

	// OpLog indexed by peer (sorted ascending by ID.Counter).
	changesByPeer map[PeerID][]*Change
	allChanges    []*Change
	// Out-of-order remote changes buffered until causal dependencies arrive.
	pendingRemote []*Change

	// Uncommitted local operations accumulated since last Commit.
	pendingOps      []Op
	pendingStartCtr Counter
	pendingStartLam uint64
	pendingDeps     Frontiers
	hasPending      bool

	// Shallow compacted baseline (nil for full-history docs).
	shallow *shallowState

	// Materialized containers.
	texts map[string]*TextCRDT
	tree  *MoveTree
	maps  *LWWMapStore

	// Attached local UndoManagers notified on local Commit.
	undoManagers []*UndoManager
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
func NewDoc() *Doc {
	return newDocWithPeer(randomPeerID())
}

// NewDocWithPeer creates a new empty Doc with the given PeerID.
func NewDocWithPeer(peerID PeerID) (*Doc, error) {
	return newDocWithPeer(peerID), nil
}

func newDocWithPeer(peerID PeerID) *Doc {
	return &Doc{
		peerID:        peerID,
		vv:            NewVersionVector(),
		changesByPeer: make(map[PeerID][]*Change),
		texts:         make(map[string]*TextCRDT),
		tree:          NewMoveTree(),
		maps:          NewLWWMapStore(),
	}
}

// DocFromSnapshot creates a Doc initialized from exported binary snapshot or update bytes.
func DocFromSnapshot(bytes []byte) (*Doc, error) {
	return DocFromSnapshotWithPeer(bytes, randomPeerID())
}

// DocFromSnapshotWithPeer creates a Doc with peerID initialized from snapshot/update bytes.
func DocFromSnapshotWithPeer(bytes []byte, peerID PeerID) (*Doc, error) {
	d := newDocWithPeer(peerID)
	if len(bytes) > 0 {
		if err := d.ImportBytes(bytes); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// PeerID returns this replica's PeerID.
func (d *Doc) PeerID() PeerID {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.peerID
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

// ShallowSinceVV returns the baseline VersionVector for shallow docs (empty if full).
func (d *Doc) ShallowSinceVV() VersionVector {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.shallow == nil {
		return NewVersionVector()
	}
	return d.shallow.vv.Clone()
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

func (d *Doc) recordLocalOp(op Op) {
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
	ch := &Change{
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

func (d *Doc) appendChangeLocked(ch *Change) {
	list := d.changesByPeer[ch.ID.Peer]
	idx, _ := slices.BinarySearchFunc(list, ch.ID.Counter, func(elem *Change, target Counter) int {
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
	d.frontiers = NewFrontiers(nextTips...)
}

func (d *Doc) ensureTextLocked(key string) *TextCRDT {
	t := d.texts[key]
	if t == nil {
		t = NewTextCRDT()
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
	mo := MapOp{
		Stamp: LamportStamp{Lamport: lam, ID: id},
		Path:  []string{textsIndexRoot},
		Key:   key,
		Kind:  MapOpEnsureMap,
	}
	d.maps.Apply(mo)
	d.recordLocalOp(Op{Kind: OpMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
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
	d.recordLocalOp(Op{
		Kind:       OpTextInsert,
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
		d.recordLocalOp(Op{
			Kind:       OpTextDelete,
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
	start := pos
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	del := deleteLen
	if del < 0 {
		del = 0
	}
	if del > total-start {
		del = total - start
	}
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

// TextContainerDelete removes key from the "texts" container.
func (d *Doc) TextContainerDelete(key string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textContainerDeleteLocked(key)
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
	mo := MapOp{
		Stamp: LamportStamp{Lamport: lam, ID: id},
		Path:  []string{textsIndexRoot},
		Key:   key,
		Kind:  MapOpDelete,
	}
	d.maps.Apply(mo)
	d.recordLocalOp(Op{Kind: OpMap, ID: id, Lamport: lam, Len: 1, MapOp: &mo})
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
	cs := start
	if cs < 0 {
		cs = 0
	}
	if cs > length {
		cs = length
	}
	ce := end
	if ce < cs {
		ce = cs
	}
	if ce > length {
		ce = length
	}

	startSide := SideMiddle
	if cs >= length {
		startSide = SideRight
	}
	startCur := t.GetCursor(textKey, cs, startSide)

	var endCur Cursor
	if ce > cs && ce == length {
		endCur = t.GetCursor(textKey, ce-1, SideRight)
	} else {
		endSide := SideLeft
		if ce >= length {
			endSide = SideRight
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
	startCur, err := DecodeCursorBase64(anchor.StartCursor)
	if err != nil {
		return ResolvedRange{}, err
	}
	endCur, err := DecodeCursorBase64(anchor.EndCursor)
	if err != nil {
		return ResolvedRange{}, err
	}
	t := d.texts[anchor.TextKey]
	if t == nil {
		t = NewTextCRDT()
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
	start := startRes.Pos
	if start > length {
		start = length
	}
	rawEnd := endRes.Pos
	if endCur.HasID && endCur.Side == SideRight && endRes.Update == nil {
		rawEnd++
	}
	end := rawEnd
	if end < start {
		end = start
	}
	if end > length {
		end = length
	}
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

// ---- Tree operations -------------------------------------------------------

func treeMetaPath(tid OpID) []string {
	return []string{treeMetaRoot, tid.String()}
}

func treeAttrsPath(tid OpID) []string {
	return []string{treeMetaRoot, tid.String(), "attrs"}
}

func (d *Doc) findTreeIDLocked(logicalID string) (OpID, bool) {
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
	return d.findTreeIDLocked(logicalID)
}

func (d *Doc) resolveParentLocked(parentLogicalID *string) (TreeParent, error) {
	if parentLogicalID == nil {
		return RootParent(), nil
	}
	pid, ok := d.findTreeIDLocked(*parentLogicalID)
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
		pos = *index
		if pos < 0 {
			pos = 0
		}
		if pos > len(kids) {
			pos = len(kids)
		}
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
	return d.treeCreateLocked(logicalID, parentLogicalID, index, kind)
}

func (d *Doc) treeCreateLocked(logicalID string, parentLogicalID *string, index *int, kind *string) (OpID, error) {
	parent, err := d.resolveParentLocked(parentLogicalID)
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
	return d.treeMoveLocked(logicalID, newParentLogicalID, index)
}

func (d *Doc) treeMoveLocked(logicalID string, newParentLogicalID *string, index *int) error {
	target, ok := d.findTreeIDLocked(logicalID)
	if !ok {
		return newErr(ErrNotFound, "tree node %q not found", logicalID)
	}
	parent, err := d.resolveParentLocked(newParentLogicalID)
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
	tid, ok := d.findTreeIDLocked(logicalID)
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
	if existing, ok := d.findTreeIDLocked(blockID); ok {
		if parentID != nil || index != nil {
			if err := d.treeMoveLocked(blockID, parentID, index); err != nil {
				return OpID{}, err
			}
		}
		tid = existing
	} else {
		kind := "block"
		var err error
		tid, err = d.treeCreateLocked(blockID, parentID, index, &kind)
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
	d.collectTreePreorderLocked(RootParent(), nil, tidToLogical, metaCache, texts, visited, &treeNodes, &blocks)

	return DocSnapshot{
		Texts:        texts,
		Tree:         treeNodes,
		Blocks:       blocks,
		Entries:      entries,
		StoreEntries: storeEntries,
	}
}

func (d *Doc) collectTreePreorderLocked(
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
		d.collectTreePreorderLocked(NodeParent(tid), &curLogical, tidToLogical, metaCache, texts, visited, outNodes, outBlocks)
	}
}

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
		if a.Lamport < b.Lamport {
			return -1
		}
		if a.Lamport > b.Lamport {
			return 1
		}
		return a.ID.Compare(b.ID)
	})
	return entries
}

// LatestCommitMeta returns the decoded CommitMeta of the newest commit if present.
func (d *Doc) LatestCommitMeta() *CommitMeta {
	d.mu.RLock()
	defer d.mu.RUnlock()
	entries := d.historyLocked()
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Meta != nil {
			m := entries[i].Meta.Clone()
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
		if a.Lamport < b.Lamport {
			return -1
		}
		if a.Lamport > b.Lamport {
			return 1
		}
		return a.ID.Compare(b.ID)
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
	for i := len(targets) - 1; i >= 0; i-- {
		ch := targets[i]
		hadEffect := false

		for j := len(ch.Ops) - 1; j >= 0; j-- {
			op := ch.Ops[j]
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
				for k := len(hist) - 1; k >= 0; k-- {
					if _, inTarget := targetOpSet[hist[k].Stamp.ID]; !inTarget && hist[k].Stamp.Compare(winner.Stamp) < 0 {
						p := hist[k]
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
				for k := len(d.tree.log) - 1; k >= 0; k-- {
					if d.tree.log[k].applied && d.tree.log[k].op.Target == tm.Target {
						o := d.tree.log[k].op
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
				for k := len(d.tree.log) - 1; k >= 0; k-- {
					entry := d.tree.log[k]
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
// Pending compensating ops are left ready for the caller's Commit (or committed if needed).
func (um *UndoManager) Undo() (bool, error) {
	um.doc.mu.Lock()
	defer um.doc.mu.Unlock()
	if len(um.undoStack) == 0 {
		return false, nil
	}
	target := um.undoStack[len(um.undoStack)-1]
	um.undoStack = um.undoStack[:len(um.undoStack)-1]

	um.applying = true
	defer func() { um.applying = false }()

	beforeLen := len(um.doc.allChanges)
	reverted := um.doc.revertChangesLocked([]*Change{target}, CommitMeta{Origin: "undo:local"})
	if reverted == 0 {
		return false, nil
	}
	// Record the inverse change so Redo can revert the undo!
	if len(um.doc.allChanges) > beforeLen {
		undoChange := um.doc.allChanges[len(um.doc.allChanges)-1]
		um.redoStack = append(um.redoStack, undoChange)
	}
	return true, nil
}

// Redo re-applies the most recently undone local commit.
func (um *UndoManager) Redo() (bool, error) {
	um.doc.mu.Lock()
	defer um.doc.mu.Unlock()
	if len(um.redoStack) == 0 {
		return false, nil
	}
	undoChange := um.redoStack[len(um.redoStack)-1]
	um.redoStack = um.redoStack[:len(um.redoStack)-1]

	um.applying = true
	defer func() { um.applying = false }()

	beforeLen := len(um.doc.allChanges)
	reverted := um.doc.revertChangesLocked([]*Change{undoChange}, CommitMeta{Origin: "redo:local"})
	if reverted == 0 {
		return false, nil
	}
	if len(um.doc.allChanges) > beforeLen {
		redoChange := um.doc.allChanges[len(um.doc.allChanges)-1]
		um.undoStack = append(um.undoStack, redoChange)
	}
	return true, nil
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
		d.frontiers = NewFrontiers(combined...)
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

func (d *Doc) canIntegrateChangeLocked(ch *Change) bool {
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

func (d *Doc) integrateChangeLocked(ch *Change) bool {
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
		var remaining []Op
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
		case OpTextInsert:
			ti := op.TextInsert
			t := d.ensureTextLocked(ti.Key)
			t.ApplyInsert(*ti)
		case OpTextDelete:
			td := op.TextDelete
			t := d.ensureTextLocked(td.Key)
			t.ApplyDelete(*td)
		case OpTreeMove:
			d.tree.Apply(*op.TreeMove)
		case OpMap:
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

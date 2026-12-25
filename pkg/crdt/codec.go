package crdt

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"sort"
)

var crdtMagic = [4]byte{'V', 'V', 'C', 'R'}

const (
	crdtWireVersion byte = 1

	wireKindSnapshot byte = 1
	wireKindUpdates  byte = 2
	wireKindShallow  byte = 3
)

// ExportSnapshot exports the full binary snapshot (state + history).
func (d *Doc) ExportSnapshot() ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.exportSnapshotLocked()
}

func (d *Doc) exportSnapshotLocked() ([]byte, error) {
	if d.shallow != nil {
		return encodePayload(wireKindShallow, d.shallow, d.allChanges)
	}
	return encodePayload(wireKindSnapshot, nil, d.allChanges)
}

// ExportUpdatesSince exports incremental binary updates since from VersionVector.
func (d *Doc) ExportUpdatesSince(from VersionVector) ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.shallow != nil {
		for _, p := range d.shallow.vv.Peers() {
			if from.Get(p) < d.shallow.vv.Get(p) {
				return nil, newErr(errShallowHistory, "requested updates predate shallow baseline")
			}
		}
	}
	var delta []*intChange
	for _, ch := range d.allChanges {
		if ch.endCounter() > from.Get(ch.ID.Peer) {
			delta = append(delta, ch)
		}
	}
	if len(delta) == 0 {
		return nil, nil
	}
	return encodePayload(wireKindUpdates, nil, delta)
}

// ExportSyncSince exports an incremental update since from (or full snapshot
// when from is nil or predates a shallow snapshot baseline).
func (d *Doc) ExportSyncSince(from *VersionVector) (SyncExport, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	makeResult := func(b []byte, isSnap bool) SyncExport {
		return SyncExport{
			Bytes:         b,
			IsSnapshot:    isSnap,
			VersionVector: d.vv.Clone(),
			Frontiers:     d.frontiers.Clone(),
		}
	}

	if from == nil {
		b, err := d.exportSnapshotLocked()
		if err != nil {
			return SyncExport{}, err
		}
		return makeResult(b, true), nil
	}

	if d.shallow != nil {
		for _, p := range d.shallow.vv.Peers() {
			if from.Get(p) < d.shallow.vv.Get(p) {
				b, err := d.exportSnapshotLocked()
				if err != nil {
					return SyncExport{}, err
				}
				return makeResult(b, true), nil
			}
		}
	}

	var delta []*intChange
	for _, ch := range d.allChanges {
		if ch.endCounter() > from.Get(ch.ID.Peer) {
			delta = append(delta, ch)
		}
	}
	if len(delta) == 0 {
		return makeResult(nil, false), nil
	}
	b, err := encodePayload(wireKindUpdates, nil, delta)
	if err != nil {
		return SyncExport{}, err
	}
	return makeResult(b, false), nil
}

// CompactShallowSnapshot compacts history into a shallow snapshot at the
// current frontiers whose projected state is identical to the full document.
func (d *Doc) CompactShallowSnapshot() ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.frontiers.IsEmpty() {
		return d.exportSnapshotLocked()
	}
	st := &shallowState{
		vv:        d.vv.Clone(),
		frontiers: d.frontiers.Clone(),
		lamport:   d.lamport,
		texts:     make(map[string][]shallowTextSpan, len(d.texts)),
		treeNodes: d.tree.exportShallowNodes(),
		mapOps:    d.maps.exportShallowOps(),
	}
	for k, t := range d.texts {
		if spans := t.exportShallowSpans(); len(spans) > 0 {
			st.texts[k] = spans
		}
	}
	return encodePayload(wireKindShallow, st, nil)
}

// ImportBytes imports binary snapshot, shallow snapshot, or incremental update bytes.
func (d *Doc) ImportBytes(data []byte) error {
	_, err := d.ImportBytesWithStatus(data)
	return err
}

// ImportBytesWithStatus imports binary bytes and reports whether the document's
// VersionVector advanced with newly integrated operations.
func (d *Doc) ImportBytesWithStatus(data []byte) (bool, error) {
	if len(data) == 0 {
		return false, nil
	}
	kind, st, changes, err := decodePayload(data)
	if err != nil {
		return false, err
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	beforeVV := d.vv.Clone()

	if kind == wireKindShallow && st != nil {
		d.applyShallowStateLocked(st)
	}

	// Sort incoming changes by (Lamport, Peer, Counter) for optimal causal integration.
	slices.SortFunc(changes, func(a, b *intChange) int {
		if a.Lamport < b.Lamport {
			return -1
		}
		if a.Lamport > b.Lamport {
			return 1
		}
		return a.ID.Compare(b.ID)
	})

	for _, ch := range changes {
		if d.vv.Get(ch.ID.Peer) >= ch.endCounter() {
			continue
		}
		if d.canIntegrateChangeLocked(ch) {
			d.integrateChangeLocked(ch)
		} else {
			d.pendingRemote = append(d.pendingRemote, ch)
		}
	}
	d.drainPendingRemoteLocked()

	return !d.vv.Equal(beforeVV), nil
}

// ---- Binary wire encoder/decoder -------------------------------------------

type binWriter struct {
	buf bytes.Buffer
}

func (w *binWriter) u8(v byte) {
	w.buf.WriteByte(v)
}

func (w *binWriter) uvarint(v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	w.buf.Write(tmp[:n])
}

func (w *binWriter) varint(v int64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutVarint(tmp[:], v)
	w.buf.Write(tmp[:n])
}

func (w *binWriter) bytes(b []byte) {
	w.uvarint(uint64(len(b)))
	w.buf.Write(b)
}

func (w *binWriter) str(s string) {
	w.uvarint(uint64(len(s)))
	w.buf.WriteString(s)
}

func (w *binWriter) opID(id OpID) {
	w.uvarint(uint64(id.Peer))
	w.uvarint(uint64(id.Counter))
}

func (w *binWriter) stamp(st lamportStamp) {
	w.uvarint(st.Lamport)
	w.opID(st.ID)
}

func (w *binWriter) value(v Value) {
	w.u8(byte(v.Kind))
	switch v.Kind {
	case KindNull:
	case KindBool:
		if v.Bool {
			w.u8(1)
		} else {
			w.u8(0)
		}
	case KindInt64:
		w.varint(v.Int64)
	case KindFloat64:
		var tmp [8]byte
		binary.LittleEndian.PutUint64(tmp[:], math.Float64bits(v.Float64))
		w.buf.Write(tmp[:])
	case KindString:
		w.str(v.Str)
	case KindBytes:
		w.bytes(v.Bytes)
	case KindList:
		w.uvarint(uint64(len(v.List)))
		for _, item := range v.List {
			w.value(item)
		}
	case KindMap:
		keys := make([]string, 0, len(v.Map))
		for k := range v.Map {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		w.uvarint(uint64(len(keys)))
		for _, k := range keys {
			w.str(k)
			w.value(v.Map[k])
		}
	}
}

func (w *binWriter) treeParent(p TreeParent) {
	w.u8(byte(p.Kind))
	if p.Kind == TreeParentNode {
		w.opID(p.Node)
	}
}

func (w *binWriter) mapOp(mo intMapOp) {
	w.stamp(mo.Stamp)
	w.uvarint(uint64(len(mo.Path)))
	for _, seg := range mo.Path {
		w.str(seg)
	}
	w.str(mo.Key)
	w.u8(byte(mo.Kind))
	if mo.Kind == mapOpSet {
		w.value(mo.Val)
	}
}

func (w *binWriter) change(ch *intChange) error {
	w.opID(ch.ID)
	w.uvarint(ch.Lamport)
	w.uvarint(uint64(ch.Len))
	w.varint(ch.Timestamp)
	w.bytes(ch.Deps.Encode())
	if ch.Meta != nil {
		mb, err := json.Marshal(ch.Meta)
		if err != nil {
			return err
		}
		w.u8(1)
		w.bytes(mb)
	} else {
		w.u8(0)
	}
	w.uvarint(uint64(len(ch.Ops)))
	for _, op := range ch.Ops {
		w.u8(byte(op.Kind))
		w.opID(op.ID)
		w.uvarint(op.Lamport)
		w.uvarint(uint64(op.Len))
		switch op.Kind {
		case opTextInsert:
			ti := op.TextInsert
			w.str(ti.Key)
			w.str(string(ti.Runes))
			var flags byte
			if ti.HasParent {
				flags |= 1
			}
			if ti.Side == childSideRight {
				flags |= 2
			}
			if ti.HasRightOrg {
				flags |= 4
			}
			w.u8(flags)
			if ti.HasParent {
				w.opID(ti.Parent)
			}
			if ti.HasRightOrg {
				w.opID(ti.RightOrigin)
			}
		case opTextDelete:
			td := op.TextDelete
			w.str(td.Key)
			w.opID(td.Target)
			w.uvarint(uint64(td.Len))
		case opTreeMove:
			tm := op.TreeMove
			w.stamp(tm.Stamp)
			w.opID(tm.Target)
			w.treeParent(tm.Parent)
			w.str(tm.OrderKey)
		case opMap:
			w.mapOp(*op.MapOp)
		}
	}
	return nil
}

func encodePayload(kind byte, st *shallowState, changes []*intChange) ([]byte, error) {
	var w binWriter
	w.buf.Write(crdtMagic[:])
	w.u8(crdtWireVersion)
	w.u8(kind)

	if kind == wireKindShallow && st != nil {
		w.u8(1)
		w.bytes(st.vv.Encode())
		w.bytes(st.frontiers.Encode())
		w.uvarint(st.lamport)

		textKeys := make([]string, 0, len(st.texts))
		for k := range st.texts {
			textKeys = append(textKeys, k)
		}
		sort.Strings(textKeys)
		w.uvarint(uint64(len(textKeys)))
		for _, k := range textKeys {
			w.str(k)
			spans := st.texts[k]
			w.uvarint(uint64(len(spans)))
			for _, sp := range spans {
				w.opID(sp.id)
				w.str(string(sp.runes))
				var flags byte
				if sp.deleted {
					flags |= 1
				}
				if sp.hasParent {
					flags |= 2
				}
				if sp.side == childSideRight {
					flags |= 4
				}
				if sp.hasRightOrg {
					flags |= 8
				}
				w.u8(flags)
				if sp.hasParent {
					w.opID(sp.parent)
				}
				if sp.hasRightOrg {
					w.opID(sp.rightOrigin)
				}
			}
		}

		w.uvarint(uint64(len(st.treeNodes)))
		for _, tn := range st.treeNodes {
			w.opID(tn.id)
			w.stamp(tn.stamp)
			w.treeParent(tn.parent)
			w.str(tn.orderKey)
		}

		w.uvarint(uint64(len(st.mapOps)))
		for _, mo := range st.mapOps {
			w.mapOp(mo)
		}
	} else {
		w.u8(0)
	}

	w.uvarint(uint64(len(changes)))
	for _, ch := range changes {
		if err := w.change(ch); err != nil {
			return nil, err
		}
	}
	return w.buf.Bytes(), nil
}

type binReader struct {
	data []byte
	pos  int
	err  error
}

func (r *binReader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = newErr(errEncoding, format, args...)
	}
}

func (r *binReader) u8() byte {
	if r.err != nil {
		return 0
	}
	if r.pos >= len(r.data) {
		r.fail("unexpected EOF reading byte")
		return 0
	}
	b := r.data[r.pos]
	r.pos++
	return b
}

func (r *binReader) uvarint() uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.data[r.pos:])
	if n <= 0 {
		r.fail("invalid uvarint")
		return 0
	}
	r.pos += n
	return v
}

func (r *binReader) varint() int64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Varint(r.data[r.pos:])
	if n <= 0 {
		r.fail("invalid varint")
		return 0
	}
	r.pos += n
	return v
}

func (r *binReader) count(limit uint64, label string) int {
	n := r.uvarint()
	if r.err != nil {
		return 0
	}
	if n > limit || n > uint64(len(r.data)-r.pos) {
		r.fail("%s count too large", label)
		return 0
	}
	return int(n)
}

func (r *binReader) bytes() []byte {
	n := r.uvarint()
	if r.err != nil {
		return nil
	}
	if n > uint64(len(r.data)-r.pos) {
		r.fail("truncated byte slice")
		return nil
	}
	out := make([]byte, n)
	copy(out, r.data[r.pos:r.pos+int(n)])
	r.pos += int(n)
	return out
}

func (r *binReader) str() string {
	n := r.uvarint()
	if r.err != nil {
		return ""
	}
	if n > uint64(len(r.data)-r.pos) {
		r.fail("truncated string")
		return ""
	}
	s := string(r.data[r.pos : r.pos+int(n)])
	r.pos += int(n)
	return s
}

func (r *binReader) opID() OpID {
	p := r.uvarint()
	c := r.uvarint()
	return OpID{Peer: PeerID(p), Counter: Counter(c)}
}

func (r *binReader) stamp() lamportStamp {
	lam := r.uvarint()
	id := r.opID()
	return lamportStamp{Lamport: lam, ID: id}
}

func (r *binReader) value(depth int) Value {
	if r.err != nil {
		return nullValue()
	}
	if depth > 64 {
		r.fail("value nesting too deep")
		return nullValue()
	}
	k := r.u8()
	if r.err != nil {
		return nullValue()
	}
	switch ValueKind(k) {
	case KindNull:
		return nullValue()
	case KindBool:
		return BoolValue(r.u8() != 0)
	case KindInt64:
		return intValue(r.varint())
	case KindFloat64:
		if r.pos+8 > len(r.data) {
			r.fail("truncated float64")
			return nullValue()
		}
		bits := binary.LittleEndian.Uint64(r.data[r.pos : r.pos+8])
		r.pos += 8
		return floatValue(math.Float64frombits(bits))
	case KindString:
		return StringValue(r.str())
	case KindBytes:
		return Value{Kind: KindBytes, Bytes: r.bytes()}
	case KindList:
		n := r.count(1_000_000, "list")
		items := make([]Value, n)
		for i := range n {
			items[i] = r.value(depth + 1)
		}
		return Value{Kind: KindList, List: items}
	case KindMap:
		n := r.count(1_000_000, "map")
		m := make(map[string]Value, n)
		for range n {
			key := r.str()
			m[key] = r.value(depth + 1)
		}
		return Value{Kind: KindMap, Map: m}
	default:
		r.fail("unknown value kind %d", k)
		return nullValue()
	}
}

func (r *binReader) treeParent() TreeParent {
	k := r.u8()
	if r.err != nil {
		return TreeParent{}
	}
	p := TreeParent{Kind: TreeParentKind(k)}
	if p.Kind == TreeParentNode {
		p.Node = r.opID()
	} else if p.Kind != TreeParentRoot && p.Kind != TreeParentTrash {
		r.fail("unknown tree parent kind %d", k)
	}
	return p
}

func (r *binReader) mapOp() intMapOp {
	st := r.stamp()
	plen := r.count(256, "map path")
	path := make([]string, plen)
	for i := range plen {
		path[i] = r.str()
	}
	key := r.str()
	k := r.u8()
	if r.err != nil {
		return intMapOp{}
	}
	mo := intMapOp{Stamp: st, Path: path, Key: key, Kind: mapOpKind(k)}
	if mo.Kind == mapOpSet {
		mo.Val = r.value(0)
	} else if mo.Kind != mapOpDelete && mo.Kind != mapOpEnsureMap {
		r.fail("unknown map op kind %d", k)
	}
	return mo
}

func (r *binReader) change() *intChange {
	id := r.opID()
	lam := r.uvarint()
	chLen := r.uvarint()
	ts := r.varint()
	depBytes := r.bytes()
	if r.err != nil {
		return nil
	}
	deps, err := decodeFrontiers(depBytes)
	if err != nil {
		r.err = err
		return nil
	}
	var meta *CommitMeta
	if r.u8() != 0 {
		mb := r.bytes()
		if r.err != nil {
			return nil
		}
		var cm CommitMeta
		if err := json.Unmarshal(mb, &cm); err != nil {
			r.fail("decode commit meta: %v", err)
			return nil
		}
		meta = &cm
	}
	opCount := r.count(1_000_000, "change op")
	ops := make([]intOp, opCount)
	for i := range opCount {
		k := r.u8()
		oid := r.opID()
		olam := r.uvarint()
		olen := r.uvarint()
		if r.err != nil {
			return nil
		}
		op := intOp{Kind: opKind(k), ID: oid, Lamport: olam, Len: uint32(olen)}
		switch op.Kind {
		case opTextInsert:
			key := r.str()
			txt := r.str()
			flags := r.u8()
			ti := &textInsertOp{
				Key:         key,
				ID:          oid,
				Runes:       []rune(txt),
				HasParent:   flags&1 != 0,
				Side:        childSideLeft,
				HasRightOrg: flags&4 != 0,
			}
			if flags&2 != 0 {
				ti.Side = childSideRight
			}
			if ti.HasParent {
				ti.Parent = r.opID()
			}
			if ti.HasRightOrg {
				ti.RightOrigin = r.opID()
			}
			op.TextInsert = ti
		case opTextDelete:
			op.TextDelete = &textDeleteOp{Key: r.str(), Target: r.opID(), Len: uint32(r.uvarint())}
		case opTreeMove:
			op.TreeMove = &treeMoveOp{Stamp: r.stamp(), Target: r.opID(), Parent: r.treeParent(), OrderKey: r.str()}
		case opMap:
			mo := r.mapOp()
			op.MapOp = &mo
		default:
			r.fail("unknown op kind %d", k)
			return nil
		}
		if r.err != nil {
			return nil
		}
		ops[i] = op
	}
	return &intChange{
		ID:        id,
		Lamport:   lam,
		Len:       uint32(chLen),
		Timestamp: ts,
		Deps:      deps,
		Meta:      meta,
		Ops:       ops,
	}
}

func (r *binReader) shallowState() *shallowState {
	vvBytes := r.bytes()
	fBytes := r.bytes()
	lam := r.uvarint()
	if r.err != nil {
		return nil
	}
	vv, err := decodeVersionVector(vvBytes)
	if err != nil {
		r.err = err
		return nil
	}
	frontiers, err := decodeFrontiers(fBytes)
	if err != nil {
		r.err = err
		return nil
	}
	tCount := r.count(1_000_000, "shallow text")
	texts := make(map[string][]shallowTextSpan, tCount)
	for range tCount {
		key := r.str()
		sCount := r.count(1_000_000, "shallow span")
		spans := make([]shallowTextSpan, sCount)
		for j := range sCount {
			spID := r.opID()
			txt := r.str()
			flags := r.u8()
			sp := shallowTextSpan{
				id:          spID,
				runes:       []rune(txt),
				deleted:     flags&1 != 0,
				hasParent:   flags&2 != 0,
				side:        childSideLeft,
				hasRightOrg: flags&8 != 0,
			}
			if flags&4 != 0 {
				sp.side = childSideRight
			}
			if sp.hasParent {
				sp.parent = r.opID()
			}
			if sp.hasRightOrg {
				sp.rightOrigin = r.opID()
			}
			spans[j] = sp
		}
		if r.err != nil {
			return nil
		}
		texts[key] = spans
	}
	tnCount := r.count(1_000_000, "shallow tree node")
	treeNodes := make([]shallowTreeNode, tnCount)
	for i := range tnCount {
		treeNodes[i] = shallowTreeNode{id: r.opID(), stamp: r.stamp(), parent: r.treeParent(), orderKey: r.str()}
	}
	moCount := r.count(1_000_000, "shallow map op")
	mapOps := make([]intMapOp, moCount)
	for i := range moCount {
		mapOps[i] = r.mapOp()
	}
	if r.err != nil {
		return nil
	}
	return &shallowState{vv: vv, frontiers: frontiers, lamport: lam, texts: texts, treeNodes: treeNodes, mapOps: mapOps}
}

func decodePayload(data []byte) (byte, *shallowState, []*intChange, error) {
	if len(data) < 7 || !bytes.Equal(data[:4], crdtMagic[:]) {
		return 0, nil, nil, newErr(errEncoding, "invalid crdt payload magic")
	}
	if data[4] != crdtWireVersion {
		return 0, nil, nil, newErr(errEncoding, "unsupported crdt wire version %d", data[4])
	}
	kind := data[5]
	if kind != wireKindSnapshot && kind != wireKindUpdates && kind != wireKindShallow {
		return 0, nil, nil, newErr(errEncoding, "unknown crdt wire kind %d", kind)
	}
	r := &binReader{data: data, pos: 6}

	var st *shallowState
	if r.u8() != 0 {
		st = r.shallowState()
	}
	chCount := r.count(1_000_000, "change")
	changes := make([]*intChange, chCount)
	for i := range chCount {
		changes[i] = r.change()
	}
	if r.err != nil {
		return 0, nil, nil, r.err
	}
	if r.pos != len(data) {
		return 0, nil, nil, newErr(errEncoding, "trailing bytes in crdt payload")
	}
	return kind, st, changes, nil
}

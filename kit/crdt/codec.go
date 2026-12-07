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
				return nil, newErr(ErrShallowHistory, "requested updates predate shallow baseline")
			}
		}
	}
	var delta []*Change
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

	var delta []*Change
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
	slices.SortFunc(changes, func(a, b *Change) int {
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

func (w *binWriter) stamp(st LamportStamp) {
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

func (w *binWriter) mapOp(mo MapOp) {
	w.stamp(mo.Stamp)
	w.uvarint(uint64(len(mo.Path)))
	for _, seg := range mo.Path {
		w.str(seg)
	}
	w.str(mo.Key)
	w.u8(byte(mo.Kind))
	if mo.Kind == MapOpSet {
		w.value(mo.Val)
	}
}

func (w *binWriter) change(ch *Change) error {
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
		case OpTextInsert:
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
		case OpTextDelete:
			td := op.TextDelete
			w.str(td.Key)
			w.opID(td.Target)
			w.uvarint(uint64(td.Len))
		case OpTreeMove:
			tm := op.TreeMove
			w.stamp(tm.Stamp)
			w.opID(tm.Target)
			w.treeParent(tm.Parent)
			w.str(tm.OrderKey)
		case OpMap:
			w.mapOp(*op.MapOp)
		}
	}
	return nil
}

func encodePayload(kind byte, st *shallowState, changes []*Change) ([]byte, error) {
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
}

func (r *binReader) u8() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, newErr(ErrEncoding, "unexpected EOF reading byte")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *binReader) uvarint() (uint64, error) {
	v, n := binary.Uvarint(r.data[r.pos:])
	if n <= 0 {
		return 0, newErr(ErrEncoding, "invalid uvarint")
	}
	r.pos += n
	return v, nil
}

func (r *binReader) varint() (int64, error) {
	v, n := binary.Varint(r.data[r.pos:])
	if n <= 0 {
		return 0, newErr(ErrEncoding, "invalid varint")
	}
	r.pos += n
	return v, nil
}

func (r *binReader) bytes() ([]byte, error) {
	length, err := r.uvarint()
	if err != nil {
		return nil, err
	}
	if length > uint64(len(r.data)-r.pos) {
		return nil, newErr(ErrEncoding, "truncated byte slice")
	}
	out := make([]byte, length)
	copy(out, r.data[r.pos:r.pos+int(length)])
	r.pos += int(length)
	return out, nil
}

func (r *binReader) str() (string, error) {
	length, err := r.uvarint()
	if err != nil {
		return "", err
	}
	if length > uint64(len(r.data)-r.pos) {
		return "", newErr(ErrEncoding, "truncated string")
	}
	s := string(r.data[r.pos : r.pos+int(length)])
	r.pos += int(length)
	return s, nil
}

func (r *binReader) opID() (OpID, error) {
	p, err := r.uvarint()
	if err != nil {
		return OpID{}, err
	}
	c, err := r.uvarint()
	if err != nil {
		return OpID{}, err
	}
	return OpID{Peer: PeerID(p), Counter: Counter(c)}, nil
}

func (r *binReader) stamp() (LamportStamp, error) {
	lam, err := r.uvarint()
	if err != nil {
		return LamportStamp{}, err
	}
	id, err := r.opID()
	if err != nil {
		return LamportStamp{}, err
	}
	return LamportStamp{Lamport: lam, ID: id}, nil
}

func (r *binReader) value(depth int) (Value, error) {
	if depth > 64 {
		return NullValue(), newErr(ErrEncoding, "value nesting too deep")
	}
	k, err := r.u8()
	if err != nil {
		return NullValue(), err
	}
	switch ValueKind(k) {
	case KindNull:
		return NullValue(), nil
	case KindBool:
		b, err := r.u8()
		if err != nil {
			return NullValue(), err
		}
		return BoolValue(b != 0), nil
	case KindInt64:
		v, err := r.varint()
		if err != nil {
			return NullValue(), err
		}
		return IntValue(v), nil
	case KindFloat64:
		if r.pos+8 > len(r.data) {
			return NullValue(), newErr(ErrEncoding, "truncated float64")
		}
		bits := binary.LittleEndian.Uint64(r.data[r.pos : r.pos+8])
		r.pos += 8
		return FloatValue(math.Float64frombits(bits)), nil
	case KindString:
		s, err := r.str()
		if err != nil {
			return NullValue(), err
		}
		return StringValue(s), nil
	case KindBytes:
		b, err := r.bytes()
		if err != nil {
			return NullValue(), err
		}
		return Value{Kind: KindBytes, Bytes: b}, nil
	case KindList:
		n, err := r.uvarint()
		if err != nil {
			return NullValue(), err
		}
		if n > 1_000_000 {
			return NullValue(), newErr(ErrEncoding, "list too large")
		}
		items := make([]Value, n)
		for i := uint64(0); i < n; i++ {
			items[i], err = r.value(depth + 1)
			if err != nil {
				return NullValue(), err
			}
		}
		return Value{Kind: KindList, List: items}, nil
	case KindMap:
		n, err := r.uvarint()
		if err != nil {
			return NullValue(), err
		}
		if n > 1_000_000 {
			return NullValue(), newErr(ErrEncoding, "map too large")
		}
		m := make(map[string]Value, n)
		for i := uint64(0); i < n; i++ {
			key, err := r.str()
			if err != nil {
				return NullValue(), err
			}
			val, err := r.value(depth + 1)
			if err != nil {
				return NullValue(), err
			}
			m[key] = val
		}
		return Value{Kind: KindMap, Map: m}, nil
	default:
		return NullValue(), newErr(ErrEncoding, "unknown value kind %d", k)
	}
}

func (r *binReader) treeParent() (TreeParent, error) {
	k, err := r.u8()
	if err != nil {
		return TreeParent{}, err
	}
	p := TreeParent{Kind: TreeParentKind(k)}
	if p.Kind == TreeParentNode {
		p.Node, err = r.opID()
		if err != nil {
			return TreeParent{}, err
		}
	} else if p.Kind != TreeParentRoot && p.Kind != TreeParentTrash {
		return TreeParent{}, newErr(ErrEncoding, "unknown tree parent kind %d", k)
	}
	return p, nil
}

func (r *binReader) mapOp() (MapOp, error) {
	st, err := r.stamp()
	if err != nil {
		return MapOp{}, err
	}
	plen, err := r.uvarint()
	if err != nil {
		return MapOp{}, err
	}
	if plen > 256 {
		return MapOp{}, newErr(ErrEncoding, "map path too deep")
	}
	path := make([]string, plen)
	for i := uint64(0); i < plen; i++ {
		path[i], err = r.str()
		if err != nil {
			return MapOp{}, err
		}
	}
	key, err := r.str()
	if err != nil {
		return MapOp{}, err
	}
	k, err := r.u8()
	if err != nil {
		return MapOp{}, err
	}
	mo := MapOp{Stamp: st, Path: path, Key: key, Kind: MapOpKind(k)}
	if mo.Kind == MapOpSet {
		mo.Val, err = r.value(0)
		if err != nil {
			return MapOp{}, err
		}
	} else if mo.Kind != MapOpDelete && mo.Kind != MapOpEnsureMap {
		return MapOp{}, newErr(ErrEncoding, "unknown map op kind %d", k)
	}
	return mo, nil
}

func (r *binReader) change() (*Change, error) {
	id, err := r.opID()
	if err != nil {
		return nil, err
	}
	lam, err := r.uvarint()
	if err != nil {
		return nil, err
	}
	chLen, err := r.uvarint()
	if err != nil {
		return nil, err
	}
	ts, err := r.varint()
	if err != nil {
		return nil, err
	}
	depBytes, err := r.bytes()
	if err != nil {
		return nil, err
	}
	deps, err := DecodeFrontiers(depBytes)
	if err != nil {
		return nil, err
	}
	hasMeta, err := r.u8()
	if err != nil {
		return nil, err
	}
	var meta *CommitMeta
	if hasMeta != 0 {
		mb, err := r.bytes()
		if err != nil {
			return nil, err
		}
		var cm CommitMeta
		if err := json.Unmarshal(mb, &cm); err != nil {
			return nil, newErr(ErrEncoding, "decode commit meta: %v", err)
		}
		meta = &cm
	}
	opCount, err := r.uvarint()
	if err != nil {
		return nil, err
	}
	if opCount > 1_000_000 {
		return nil, newErr(ErrEncoding, "change op count too large")
	}
	ops := make([]Op, opCount)
	for i := uint64(0); i < opCount; i++ {
		k, err := r.u8()
		if err != nil {
			return nil, err
		}
		oid, err := r.opID()
		if err != nil {
			return nil, err
		}
		olam, err := r.uvarint()
		if err != nil {
			return nil, err
		}
		olen, err := r.uvarint()
		if err != nil {
			return nil, err
		}
		op := Op{Kind: OpKind(k), ID: oid, Lamport: olam, Len: uint32(olen)}
		switch op.Kind {
		case OpTextInsert:
			key, err := r.str()
			if err != nil {
				return nil, err
			}
			txt, err := r.str()
			if err != nil {
				return nil, err
			}
			flags, err := r.u8()
			if err != nil {
				return nil, err
			}
			ti := &TextInsertOp{
				Key:         key,
				ID:          oid,
				Runes:       []rune(txt),
				HasParent:   flags&1 != 0,
				HasRightOrg: flags&4 != 0,
			}
			if flags&2 != 0 {
				ti.Side = childSideRight
			} else {
				ti.Side = childSideLeft
			}
			if ti.HasParent {
				ti.Parent, err = r.opID()
				if err != nil {
					return nil, err
				}
			}
			if ti.HasRightOrg {
				ti.RightOrigin, err = r.opID()
				if err != nil {
					return nil, err
				}
			}
			op.TextInsert = ti
		case OpTextDelete:
			key, err := r.str()
			if err != nil {
				return nil, err
			}
			target, err := r.opID()
			if err != nil {
				return nil, err
			}
			dlen, err := r.uvarint()
			if err != nil {
				return nil, err
			}
			op.TextDelete = &TextDeleteOp{Key: key, Target: target, Len: uint32(dlen)}
		case OpTreeMove:
			st, err := r.stamp()
			if err != nil {
				return nil, err
			}
			target, err := r.opID()
			if err != nil {
				return nil, err
			}
			parent, err := r.treeParent()
			if err != nil {
				return nil, err
			}
			okey, err := r.str()
			if err != nil {
				return nil, err
			}
			op.TreeMove = &TreeMoveOp{Stamp: st, Target: target, Parent: parent, OrderKey: okey}
		case OpMap:
			mo, err := r.mapOp()
			if err != nil {
				return nil, err
			}
			op.MapOp = &mo
		default:
			return nil, newErr(ErrEncoding, "unknown op kind %d", k)
		}
		ops[i] = op
	}
	return &Change{
		ID:        id,
		Lamport:   lam,
		Len:       uint32(chLen),
		Timestamp: ts,
		Deps:      deps,
		Meta:      meta,
		Ops:       ops,
	}, nil
}

func decodePayload(data []byte) (byte, *shallowState, []*Change, error) {
	if len(data) < 7 || !bytes.Equal(data[:4], crdtMagic[:]) {
		return 0, nil, nil, newErr(ErrEncoding, "invalid crdt payload magic")
	}
	if data[4] != crdtWireVersion {
		return 0, nil, nil, newErr(ErrEncoding, "unsupported crdt wire version %d", data[4])
	}
	kind := data[5]
	if kind != wireKindSnapshot && kind != wireKindUpdates && kind != wireKindShallow {
		return 0, nil, nil, newErr(ErrEncoding, "unknown crdt wire kind %d", kind)
	}
	r := &binReader{data: data, pos: 6}

	hasShallow, err := r.u8()
	if err != nil {
		return 0, nil, nil, err
	}
	var st *shallowState
	if hasShallow != 0 {
		vvBytes, err := r.bytes()
		if err != nil {
			return 0, nil, nil, err
		}
		vv, err := DecodeVersionVector(vvBytes)
		if err != nil {
			return 0, nil, nil, err
		}
		fBytes, err := r.bytes()
		if err != nil {
			return 0, nil, nil, err
		}
		frontiers, err := DecodeFrontiers(fBytes)
		if err != nil {
			return 0, nil, nil, err
		}
		lam, err := r.uvarint()
		if err != nil {
			return 0, nil, nil, err
		}
		tCount, err := r.uvarint()
		if err != nil {
			return 0, nil, nil, err
		}
		texts := make(map[string][]shallowTextSpan, tCount)
		for i := uint64(0); i < tCount; i++ {
			key, err := r.str()
			if err != nil {
				return 0, nil, nil, err
			}
			sCount, err := r.uvarint()
			if err != nil {
				return 0, nil, nil, err
			}
			spans := make([]shallowTextSpan, sCount)
			for j := uint64(0); j < sCount; j++ {
				spID, err := r.opID()
				if err != nil {
					return 0, nil, nil, err
				}
				txt, err := r.str()
				if err != nil {
					return 0, nil, nil, err
				}
				flags, err := r.u8()
				if err != nil {
					return 0, nil, nil, err
				}
				sp := shallowTextSpan{
					id:          spID,
					runes:       []rune(txt),
					deleted:     flags&1 != 0,
					hasParent:   flags&2 != 0,
					hasRightOrg: flags&8 != 0,
				}
				if flags&4 != 0 {
					sp.side = childSideRight
				} else {
					sp.side = childSideLeft
				}
				if sp.hasParent {
					sp.parent, err = r.opID()
					if err != nil {
						return 0, nil, nil, err
					}
				}
				if sp.hasRightOrg {
					sp.rightOrigin, err = r.opID()
					if err != nil {
						return 0, nil, nil, err
					}
				}
				spans[j] = sp
			}
			texts[key] = spans
		}

		tnCount, err := r.uvarint()
		if err != nil {
			return 0, nil, nil, err
		}
		treeNodes := make([]shallowTreeNode, tnCount)
		for i := uint64(0); i < tnCount; i++ {
			id, err := r.opID()
			if err != nil {
				return 0, nil, nil, err
			}
			stamp, err := r.stamp()
			if err != nil {
				return 0, nil, nil, err
			}
			parent, err := r.treeParent()
			if err != nil {
				return 0, nil, nil, err
			}
			okey, err := r.str()
			if err != nil {
				return 0, nil, nil, err
			}
			treeNodes[i] = shallowTreeNode{id: id, stamp: stamp, parent: parent, orderKey: okey}
		}

		moCount, err := r.uvarint()
		if err != nil {
			return 0, nil, nil, err
		}
		mapOps := make([]MapOp, moCount)
		for i := uint64(0); i < moCount; i++ {
			mapOps[i], err = r.mapOp()
			if err != nil {
				return 0, nil, nil, err
			}
		}

		st = &shallowState{
			vv:        vv,
			frontiers: frontiers,
			lamport:   lam,
			texts:     texts,
			treeNodes: treeNodes,
			mapOps:    mapOps,
		}
	}

	chCount, err := r.uvarint()
	if err != nil {
		return 0, nil, nil, err
	}
	if chCount > 1_000_000 {
		return 0, nil, nil, newErr(ErrEncoding, "change count too large")
	}
	changes := make([]*Change, chCount)
	for i := uint64(0); i < chCount; i++ {
		changes[i], err = r.change()
		if err != nil {
			return 0, nil, nil, err
		}
	}
	if r.pos != len(data) {
		return 0, nil, nil, newErr(ErrEncoding, "trailing bytes in crdt payload")
	}
	return kind, st, changes, nil
}

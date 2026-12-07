package crdt

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// PeerID uniquely identifies a replica in the collaborative document.
type PeerID uint64

// Counter is a per-peer monotonically increasing operation counter.
type Counter uint32

// OpID uniquely identifies a single operation (or character in an RLE span).
type OpID struct {
	Peer    PeerID
	Counter Counter
}

// Compare defines a strict total order on OpIDs: Peer ascending, then Counter ascending.
func (id OpID) Compare(other OpID) int {
	if id.Peer < other.Peer {
		return -1
	}
	if id.Peer > other.Peer {
		return 1
	}
	if id.Counter < other.Counter {
		return -1
	}
	if id.Counter > other.Counter {
		return 1
	}
	return 0
}

func (id OpID) String() string {
	return fmt.Sprintf("%d@%d", id.Counter, id.Peer)
}

// LamportStamp is a globally unique total-order timestamp for LWW and MoveTree ops.
type LamportStamp struct {
	Lamport uint64
	ID      OpID
}

// Compare defines a strict total order: Lamport ascending, then Peer, then Counter.
func (s LamportStamp) Compare(other LamportStamp) int {
	if s.Lamport < other.Lamport {
		return -1
	}
	if s.Lamport > other.Lamport {
		return 1
	}
	return s.ID.Compare(other.ID)
}

// VersionVector maps each PeerID to the exclusive upper bound counter (i.e.
// counters [0, vv[peer]) have been observed). Stored compactly and serialized
// with delta/RLE varint encoding.
type VersionVector struct {
	entries map[PeerID]Counter
}

// NewVersionVector returns an empty VersionVector.
func NewVersionVector() VersionVector {
	return VersionVector{entries: make(map[PeerID]Counter)}
}

// Clone returns a deep copy of vv.
func (vv VersionVector) Clone() VersionVector {
	cp := make(map[PeerID]Counter, len(vv.entries))
	for p, c := range vv.entries {
		if c > 0 {
			cp[p] = c
		}
	}
	return VersionVector{entries: cp}
}

// Len returns the number of peers with non-zero counters.
func (vv VersionVector) Len() int {
	n := 0
	for _, c := range vv.entries {
		if c > 0 {
			n++
		}
	}
	return n
}

// IsEmpty reports whether no operations are recorded.
func (vv VersionVector) IsEmpty() bool {
	return vv.Len() == 0
}

// Get returns the exclusive counter upper bound for peer (0 if unseen).
func (vv VersionVector) Get(peer PeerID) Counter {
	if vv.entries == nil {
		return 0
	}
	return vv.entries[peer]
}

// Set sets the counter upper bound for peer.
func (vv *VersionVector) Set(peer PeerID, counter Counter) {
	if vv.entries == nil {
		vv.entries = make(map[PeerID]Counter)
	}
	if counter == 0 {
		delete(vv.entries, peer)
		return
	}
	vv.entries[peer] = counter
}

// Extend advances vv[id.Peer] to at least id.Counter + length.
func (vv *VersionVector) Extend(id OpID, length uint32) {
	end := id.Counter + Counter(length)
	if end > vv.Get(id.Peer) {
		vv.Set(id.Peer, end)
	}
}

// Includes reports whether id is already covered by vv.
func (vv VersionVector) Includes(id OpID) bool {
	return id.Counter < vv.Get(id.Peer)
}

// Merge takes the point-wise maximum of vv and other.
func (vv *VersionVector) Merge(other VersionVector) {
	for p, c := range other.entries {
		if c > vv.Get(p) {
			vv.Set(p, c)
		}
	}
}

// Equal reports whether vv and other represent identical causal sets.
func (vv VersionVector) Equal(other VersionVector) bool {
	if vv.Len() != other.Len() {
		return false
	}
	for p, c := range vv.entries {
		if c == 0 {
			continue
		}
		if other.Get(p) != c {
			return false
		}
	}
	return true
}

// Peers returns all peers with non-zero counters in ascending sorted order.
func (vv VersionVector) Peers() []PeerID {
	peers := make([]PeerID, 0, len(vv.entries))
	for p, c := range vv.entries {
		if c > 0 {
			peers = append(peers, p)
		}
	}
	slices.Sort(peers)
	return peers
}

// Encode serializes vv into a compact binary representation using sorted
// peer-delta + RLE counter encoding.
func (vv VersionVector) Encode() []byte {
	peers := vv.Peers()
	out := make([]byte, 0, 2+len(peers)*8)
	out = append(out, 'V', '1')
	out = binary.AppendUvarint(out, uint64(len(peers)))
	var prevPeer uint64
	i := 0
	for i < len(peers) {
		c := vv.entries[peers[i]]
		// RLE consecutive peers with identical counter values.
		runLen := 1
		for i+runLen < len(peers) && vv.entries[peers[i+runLen]] == c {
			runLen++
		}
		// Encode run header: (runLen << 1) | (1 if runLen > 1 else 0)
		if runLen > 1 {
			out = binary.AppendUvarint(out, (uint64(runLen)<<1)|1)
			out = binary.AppendUvarint(out, uint64(c))
			for j := 0; j < runLen; j++ {
				delta := uint64(peers[i+j]) - prevPeer
				prevPeer = uint64(peers[i+j])
				out = binary.AppendUvarint(out, delta)
			}
		} else {
			out = binary.AppendUvarint(out, 0)
			delta := uint64(peers[i]) - prevPeer
			prevPeer = uint64(peers[i])
			out = binary.AppendUvarint(out, delta)
			out = binary.AppendUvarint(out, uint64(c))
		}
		i += runLen
	}
	return out
}

// DecodeVersionVector decodes bytes produced by VersionVector.Encode.
func DecodeVersionVector(data []byte) (VersionVector, error) {
	if len(data) < 3 || data[0] != 'V' || data[1] != '1' {
		return VersionVector{}, newErr(ErrEncoding, "invalid version vector header")
	}
	pos := 2
	total, n := binary.Uvarint(data[pos:])
	if n <= 0 {
		return VersionVector{}, newErr(ErrEncoding, "invalid version vector count")
	}
	pos += n
	if total > 1_000_000 {
		return VersionVector{}, newErr(ErrEncoding, "version vector peer count too large")
	}
	vv := VersionVector{entries: make(map[PeerID]Counter, total)}
	var prevPeer uint64
	var decoded uint64
	for decoded < total {
		tag, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return VersionVector{}, newErr(ErrEncoding, "truncated version vector tag")
		}
		pos += n
		if tag&1 == 1 {
			runLen := tag >> 1
			if runLen == 0 || decoded+runLen > total {
				return VersionVector{}, newErr(ErrEncoding, "invalid version vector RLE run length")
			}
			c, n := binary.Uvarint(data[pos:])
			if n <= 0 {
				return VersionVector{}, newErr(ErrEncoding, "truncated version vector RLE counter")
			}
			pos += n
			for j := uint64(0); j < runLen; j++ {
				delta, n := binary.Uvarint(data[pos:])
				if n <= 0 {
					return VersionVector{}, newErr(ErrEncoding, "truncated version vector peer delta")
				}
				pos += n
				prevPeer += delta
				vv.Set(PeerID(prevPeer), Counter(c))
			}
			decoded += runLen
		} else {
			delta, n := binary.Uvarint(data[pos:])
			if n <= 0 {
				return VersionVector{}, newErr(ErrEncoding, "truncated version vector peer")
			}
			pos += n
			c, n := binary.Uvarint(data[pos:])
			if n <= 0 {
				return VersionVector{}, newErr(ErrEncoding, "truncated version vector counter")
			}
			pos += n
			prevPeer += delta
			vv.Set(PeerID(prevPeer), Counter(c))
			decoded++
		}
	}
	if pos != len(data) {
		return VersionVector{}, newErr(ErrEncoding, "trailing bytes in version vector")
	}
	return vv, nil
}

// EncodeVersionVector encodes vv into standard base64 for wire/SQLite transport.
func EncodeVersionVector(vv VersionVector) string {
	return base64.StdEncoding.EncodeToString(vv.Encode())
}

// DecodeVersionVectorBase64 decodes base64-encoded VersionVector.
func DecodeVersionVectorBase64(encoded string) (VersionVector, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return VersionVector{}, newErr(ErrEncoding, "decode version vector base64: %v", err)
	}
	return DecodeVersionVector(raw)
}

// Frontiers represents the minimal set of causal tip OpIDs identifying a point
// in document history, canonically sorted by OpID.
type Frontiers struct {
	ids []OpID
}

// NewFrontiers creates a canonically sorted, deduplicated Frontiers.
func NewFrontiers(ids ...OpID) Frontiers {
	if len(ids) == 0 {
		return Frontiers{}
	}
	cp := append([]OpID(nil), ids...)
	slices.SortFunc(cp, func(a, b OpID) int { return a.Compare(b) })
	cp = slices.Compact(cp)
	return Frontiers{ids: cp}
}

// Clone returns a copy of f.
func (f Frontiers) Clone() Frontiers {
	if len(f.ids) == 0 {
		return Frontiers{}
	}
	return Frontiers{ids: append([]OpID(nil), f.ids...)}
}

// IDs returns a copy of the frontier tip OpIDs.
func (f Frontiers) IDs() []OpID {
	if len(f.ids) == 0 {
		return nil
	}
	return append([]OpID(nil), f.ids...)
}

// IsEmpty reports whether f contains no tips (empty document state).
func (f Frontiers) IsEmpty() bool {
	return len(f.ids) == 0
}

// Equal reports whether f and other contain the exact same tip OpIDs.
func (f Frontiers) Equal(other Frontiers) bool {
	return slices.Equal(f.ids, other.ids)
}

// Encode serializes f into a compact deterministic binary representation.
func (f Frontiers) Encode() []byte {
	out := make([]byte, 0, 2+len(f.ids)*8)
	out = append(out, 'F', '1')
	out = binary.AppendUvarint(out, uint64(len(f.ids)))
	var prevPeer uint64
	for _, id := range f.ids {
		delta := uint64(id.Peer) - prevPeer
		prevPeer = uint64(id.Peer)
		out = binary.AppendUvarint(out, delta)
		out = binary.AppendUvarint(out, uint64(id.Counter))
	}
	return out
}

// DecodeFrontiers decodes bytes produced by Frontiers.Encode.
func DecodeFrontiers(data []byte) (Frontiers, error) {
	if len(data) < 3 || data[0] != 'F' || data[1] != '1' {
		return Frontiers{}, newErr(ErrEncoding, "invalid frontiers header")
	}
	pos := 2
	count, n := binary.Uvarint(data[pos:])
	if n <= 0 {
		return Frontiers{}, newErr(ErrEncoding, "invalid frontiers count")
	}
	pos += n
	if count > 100_000 {
		return Frontiers{}, newErr(ErrEncoding, "frontiers count too large")
	}
	ids := make([]OpID, 0, count)
	var prevPeer uint64
	for i := uint64(0); i < count; i++ {
		delta, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return Frontiers{}, newErr(ErrEncoding, "truncated frontier peer")
		}
		pos += n
		c, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return Frontiers{}, newErr(ErrEncoding, "truncated frontier counter")
		}
		pos += n
		prevPeer += delta
		ids = append(ids, OpID{Peer: PeerID(prevPeer), Counter: Counter(c)})
	}
	if pos != len(data) {
		return Frontiers{}, newErr(ErrEncoding, "trailing bytes in frontiers")
	}
	return NewFrontiers(ids...), nil
}

// EncodeFrontiers encodes Frontiers into standard base64 for wire/SQLite transport.
func EncodeFrontiers(f Frontiers) string {
	return base64.StdEncoding.EncodeToString(f.Encode())
}

// DecodeFrontiersBase64 decodes base64-encoded Frontiers.
func DecodeFrontiersBase64(encoded string) (Frontiers, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return Frontiers{}, newErr(ErrEncoding, "decode frontiers base64: %v", err)
	}
	return DecodeFrontiers(raw)
}

// CommitMeta stores persisted attribution metadata for each commit batch.
type CommitMeta struct {
	Author    string  `json:"author"`
	Agent     *string `json:"agent,omitempty"`
	SessionID *string `json:"sessionId,omitempty"`
	Turn      *uint32 `json:"turn,omitempty"`
	Origin    string  `json:"origin"`
	Summary   *string `json:"summary,omitempty"`
	At        int64   `json:"at"`
}

// Clone returns a deep copy of CommitMeta.
func (m CommitMeta) Clone() CommitMeta {
	cp := m
	if m.Agent != nil {
		v := *m.Agent
		cp.Agent = &v
	}
	if m.SessionID != nil {
		v := *m.SessionID
		cp.SessionID = &v
	}
	if m.Turn != nil {
		v := *m.Turn
		cp.Turn = &v
	}
	if m.Summary != nil {
		v := *m.Summary
		cp.Summary = &v
	}
	return cp
}

// UserCommitMeta creates CommitMeta for a human edit ("user").
func UserCommitMeta(author string, summary *string, at int64) CommitMeta {
	return CommitMeta{
		Author:  author,
		Origin:  "user",
		Summary: summary,
		At:      at,
	}
}

// SessionCommitMeta creates CommitMeta for an agent turn ("session:<sid>:turn:<n>").
func SessionCommitMeta(author, agent, sessionID string, turn uint32, summary *string, at int64) CommitMeta {
	a := agent
	s := sessionID
	t := turn
	return CommitMeta{
		Author:    author,
		Agent:     &a,
		SessionID: &s,
		Turn:      &t,
		Origin:    fmt.Sprintf("session:%s:turn:%d", sessionID, turn),
		Summary:   summary,
		At:        at,
	}
}

// UndoCommitMeta creates CommitMeta for a selective origin undo ("undo:<targetOrigin>").
func UndoCommitMeta(author, targetOrigin string, summary *string, at int64) CommitMeta {
	return CommitMeta{
		Author:  author,
		Origin:  "undo:" + targetOrigin,
		Summary: summary,
		At:      at,
	}
}

// HistoryEntry describes one commit in the document's causal history.
type HistoryEntry struct {
	ID              OpID
	Lamport         uint64
	Timestamp       int64
	BeforeFrontiers Frontiers
	AfterFrontiers  Frontiers
	Meta            *CommitMeta
}

// SyncExport is the result of ExportSyncSince.
type SyncExport struct {
	Bytes         []byte
	IsSnapshot    bool
	VersionVector VersionVector
	Frontiers     Frontiers
}

package crdt

import (
	"sync"
)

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
	changesByPeer map[PeerID][]*intChange
	allChanges    []*intChange
	// Out-of-order remote changes buffered until causal dependencies arrive.
	pendingRemote []*intChange

	// Uncommitted local operations accumulated since last Commit.
	pendingOps      []intOp
	pendingStartCtr Counter
	pendingStartLam uint64
	pendingDeps     Frontiers
	hasPending      bool

	// Shallow compacted baseline (nil for full-history docs).
	shallow *shallowState

	// Materialized containers.
	texts map[string]*textCRDT
	tree  *moveTree
	maps  *lwwMapStore

	// Attached local UndoHistorys notified on local Commit.
	undoManagers []*UndoHistory
}

// TextRangeAnchor holds base64-encoded persistent start/end Cursors on a text key.
type TextRangeAnchor struct {
	TextKey     string `json:"textKey"`
	StartCursor string `json:"startCursor"`
	EndCursor   string `json:"endCursor"`
}

// ResolvedRange holds resolved Unicode rune offsets [Start, End) and refreshed cursors.
type ResolvedRange struct {
	Start       int    `json:"start"`
	End         int    `json:"end"`
	StartCursor string `json:"startCursor"`
	EndCursor   string `json:"endCursor"`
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

// UndoHistory provides local, origin-isolated undo/redo for a single peer,
// excluding remote/agent origins matching excludeOriginPrefixes.
type UndoHistory struct {
	doc                   *Doc
	excludeOriginPrefixes []string
	undoStack             []*intChange
	redoStack             []*intChange
	applying              bool
}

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

// ValueKind discriminates the concrete payload stored in a crdt.Value.
type ValueKind uint8

const (
	KindNull ValueKind = iota
	KindBool
	KindInt64
	KindFloat64
	KindString
	KindBytes
	KindList
	KindMap
)

// Value is a strongly typed, deterministic JSON-compatible value stored inside
// LWWMap containers and DocSnapshot projections (avoiding weak map[string]any).
type Value struct {
	Kind    ValueKind
	Bool    bool
	Int64   int64
	Float64 float64
	Str     string
	Bytes   []byte
	List    []Value
	Map     map[string]Value
}

// PeerID uniquely identifies a replica in the collaborative document.
type PeerID uint64

// Counter is a per-peer monotonically increasing operation counter.
type Counter uint32

// OpID uniquely identifies a single operation (or character in an RLE span).
type OpID struct {
	Peer    PeerID
	Counter Counter
}

// VersionVector maps each PeerID to the exclusive upper bound counter (i.e.
// counters [0, vv[peer]) have been observed). Stored compactly and serialized
// with delta/RLE varint encoding.
type VersionVector struct {
	entries map[PeerID]Counter
}

// Frontiers represents the minimal set of causal tip OpIDs identifying a point
// in document history, canonically sorted by OpID.
type Frontiers struct {
	ids []OpID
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

// NewDoc creates a new empty Doc with a random non-zero PeerID.
func NewDoc() *Doc {
	return newDocImpl()
}

// DocFromSnapshot creates a Doc initialized from exported binary snapshot or update bytes.
func DocFromSnapshot(bytes []byte) (*Doc, error) {
	return docFromSnapshotImpl(bytes)
}

func RootParent() TreeParent {
	return rootParentImpl()
}

func NodeParent(id OpID) TreeParent {
	return nodeParentImpl(id)
}

func BoolValue(b bool) Value {
	return boolValueImpl(b)
}

func StringValue(s string) Value {
	return stringValueImpl(s)
}

func MapValue(m map[string]Value) Value {
	return mapValueImpl(m)
}

// NewVersionVector returns an empty VersionVector.
func NewVersionVector() VersionVector {
	return newVersionVectorImpl()
}

// EncodeVersionVector encodes vv into standard base64 for wire/SQLite transport.
func EncodeVersionVector(vv VersionVector) string {
	return encodeVersionVectorImpl(vv)
}

// DecodeVersionVectorBase64 decodes base64-encoded VersionVector.
func DecodeVersionVectorBase64(encoded string) (VersionVector, error) {
	return decodeVersionVectorBase64Impl(encoded)
}

// EncodeFrontiers encodes Frontiers into standard base64 for wire/SQLite transport.
func EncodeFrontiers(f Frontiers) string {
	return encodeFrontiersImpl(f)
}

// DecodeFrontiersBase64 decodes base64-encoded Frontiers.
func DecodeFrontiersBase64(encoded string) (Frontiers, error) {
	return decodeFrontiersBase64Impl(encoded)
}

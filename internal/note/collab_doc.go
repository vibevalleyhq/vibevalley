package note

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

// CollabDoc wraps kit/crdt.Doc with Note-specific 1:1 DocBlock projections,
// structure/doc.json <-> CRDT synchronization, DocMutationOp execution, and
// seamless cold-boot seeding from existing on-disk Rust note directories.
type CollabDoc struct {
	doc *crdt.Doc
}

// NewCollabDoc creates a new empty CollabDoc with a random PeerID.
func NewCollabDoc() *CollabDoc {
	return &CollabDoc{doc: crdt.NewDoc()}
}

// NewCollabDocWithPeer creates a new empty CollabDoc with a deterministic PeerID.
func NewCollabDocWithPeer(peerID crdt.PeerID) (*CollabDoc, error) {
	d, err := crdt.NewDocWithPeer(peerID)
	if err != nil {
		return nil, err
	}
	return &CollabDoc{doc: d}, nil
}

// CollabDocFromSnapshot hydrates a CollabDoc from binary snapshot bytes.
func CollabDocFromSnapshot(bytes []byte) (*CollabDoc, error) {
	d, err := crdt.DocFromSnapshot(bytes)
	if err != nil {
		return nil, err
	}
	return &CollabDoc{doc: d}, nil
}

// Raw returns the underlying *crdt.Doc.
func (c *CollabDoc) Raw() *crdt.Doc { return c.doc }

// PeerID returns the peer ID of this replica.
func (c *CollabDoc) PeerID() crdt.PeerID { return c.doc.PeerID() }

// VersionVector returns the current VersionVector.
func (c *CollabDoc) VersionVector() crdt.VersionVector { return c.doc.VersionVector() }

// Frontiers returns the current Frontiers.
func (c *CollabDoc) Frontiers() crdt.Frontiers { return c.doc.Frontiers() }

// Commit flushes pending operations with CommitMeta.
func (c *CollabDoc) Commit(meta crdt.CommitMeta) error {
	_, err := c.doc.Commit(meta)
	return err
}

// ExportSnapshot exports the full binary CRDT snapshot.
func (c *CollabDoc) ExportSnapshot() ([]byte, error) { return c.doc.ExportSnapshot() }

// ExportUpdatesSince exports incremental binary updates since from.
func (c *CollabDoc) ExportUpdatesSince(from crdt.VersionVector) ([]byte, error) {
	return c.doc.ExportUpdatesSince(from)
}

// ExportSyncSince exports an incremental update or falls back to a snapshot.
func (c *CollabDoc) ExportSyncSince(from *crdt.VersionVector) (crdt.SyncExport, error) {
	return c.doc.ExportSyncSince(from)
}

// CompactShallowSnapshot compacts history into a shallow snapshot at the current frontiers.
func (c *CollabDoc) CompactShallowSnapshot() ([]byte, error) {
	return c.doc.CompactShallowSnapshot()
}

// ImportBytes merges binary snapshot or update bytes into this document.
func (c *CollabDoc) ImportBytes(data []byte) error {
	_, err := c.doc.ImportBytesWithStatus(data)
	return err
}

// ImportBytesWithStatus merges binary snapshot or update bytes and returns whether state changed.
func (c *CollabDoc) ImportBytesWithStatus(data []byte) (bool, error) {
	return c.doc.ImportBytesWithStatus(data)
}

// ProjectSnapshot materializes the current CRDT state.
func (c *CollabDoc) ProjectSnapshot() crdt.DocSnapshot { return c.doc.ProjectSnapshot() }

// CheckoutSnapshot materializes the historical CRDT state at target Frontiers.
func (c *CollabDoc) CheckoutSnapshot(target crdt.Frontiers) (crdt.DocSnapshot, error) {
	return c.doc.CheckoutSnapshot(target)
}

// ForkAt creates a standalone forked CollabDoc at target Frontiers.
func (c *CollabDoc) ForkAt(target crdt.Frontiers) (*CollabDoc, error) {
	d, err := c.doc.ForkAt(target)
	if err != nil {
		return nil, err
	}
	return &CollabDoc{doc: d}, nil
}

// RestoreTo restores the document to target Frontiers as a forward commit.
func (c *CollabDoc) RestoreTo(target crdt.Frontiers, meta crdt.CommitMeta) error {
	_, err := c.doc.RestoreTo(target, meta)
	return err
}

// History returns commit metadata entries (newest-first, bounded by limit when > 0).
func (c *CollabDoc) History(limit int) []crdt.HistoryEntry {
	entries, err := c.doc.History()
	if err != nil || len(entries) == 0 {
		return nil
	}
	// Reverse to newest-first.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	return entries
}

// UndoOrigin generates compensating CRDT ops that undo commits matching targetOrigin
// without clobbering concurrent edits from other origins.
func (c *CollabDoc) UndoOrigin(targetOrigin string, meta crdt.CommitMeta) (bool, error) {
	reverted, err := c.doc.UndoOrigin(targetOrigin, meta)
	return reverted > 0, err
}

// UpsertStoreEntry writes a structured file entry into the CRDT entries/entry_meta containers.
func (c *CollabDoc) UpsertStoreEntry(path, kind, mime, content string) error {
	if err := c.doc.EntryPutText(path, mime, content); err != nil {
		return err
	}
	if kind != "" && kind != "text" {
		return c.doc.EntrySetMeta(path, kind, mime)
	}
	return nil
}

// DeleteStoreEntry deletes a structured file entry from the CRDT containers.
func (c *CollabDoc) DeleteStoreEntry(path string) error {
	return c.doc.EntryDelete(path)
}

// SyncDocBlocks reconciles the CRDT "tree" + "texts" containers with a complete DocBlock slice.
// Preserves existing TreeIDs by logical block ID so concurrent edits on sibling blocks merge cleanly.
func (c *CollabDoc) SyncDocBlocks(blocks []protocol.DocBlock) error {
	liveByLogical := make(map[string]crdt.OpID)
	for _, tid := range c.doc.TreeLiveNodes() {
		meta, ok := c.doc.TreeMetaGet(tid)
		if !ok {
			continue
		}
		if idVal, ok := meta["id"]; ok {
			if logicalID, ok := idVal.AsString(); ok && logicalID != "" {
				liveByLogical[logicalID] = tid
			}
		}
	}

	seen := make(map[string]struct{}, len(blocks))
	var walk func(items []protocol.DocBlock, parent crdt.TreeParent) error
	walk = func(items []protocol.DocBlock, parent crdt.TreeParent) error {
		for idx, block := range items {
			seen[block.ID] = struct{}{}
			tid, exists := liveByLogical[block.ID]
			if !exists {
				pos := idx
				var err error
				tid, err = c.doc.TreeCreateRaw(parent, &pos)
				if err != nil {
					return err
				}
				liveByLogical[block.ID] = tid
			} else {
				curParent, ok := c.doc.TreeParentOf(tid)
				needMove := !ok || curParent != parent
				if !needMove {
					kids := c.doc.TreeChildren(parent)
					if idx >= len(kids) || kids[idx] != tid {
						needMove = true
					}
				}
				if needMove {
					if err := c.doc.TreeMoveTo(tid, parent, idx); err != nil {
						return err
					}
				}
			}

			if err := c.writeBlockPayload(tid, block); err != nil {
				return err
			}
			if block.Children != nil && len(*block.Children) > 0 {
				if err := walk(*block.Children, crdt.NodeParent(tid)); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := walk(blocks, crdt.RootParent()); err != nil {
		return err
	}

	// Delete blocks no longer present in the target tree.
	for logicalID, tid := range liveByLogical {
		if _, keep := seen[logicalID]; !keep {
			if err := c.doc.TreeDelete(tid); err != nil {
				return err
			}
		}
	}
	return nil
}

// ExportDocBlocks reconstructs the typed hierarchical []protocol.DocBlock from the current CRDT state.
func (c *CollabDoc) ExportDocBlocks() []protocol.DocBlock {
	return DocBlocksFromSnapshot(c.doc.ProjectSnapshot())
}

// DocBlocksFromSnapshot reconstructs []protocol.DocBlock deterministically from any historical DocSnapshot.
func DocBlocksFromSnapshot(snap crdt.DocSnapshot) []protocol.DocBlock {
	if len(snap.Blocks) == 0 {
		return []protocol.DocBlock{}
	}
	childrenByParent := make(map[string][]crdt.BlockNodeSnapshot)
	var roots []crdt.BlockNodeSnapshot
	for _, b := range snap.Blocks {
		if b.ParentID == nil || *b.ParentID == "" {
			roots = append(roots, b)
		} else {
			childrenByParent[*b.ParentID] = append(childrenByParent[*b.ParentID], b)
		}
	}

	var build func(list []crdt.BlockNodeSnapshot) []protocol.DocBlock
	build = func(list []crdt.BlockNodeSnapshot) []protocol.DocBlock {
		out := make([]protocol.DocBlock, 0, len(list))
		for _, node := range list {
			blk, ok := blockFromSnapshotNode(node)
			if !ok {
				continue
			}
			if kids := childrenByParent[node.ID]; len(kids) > 0 {
				builtKids := build(kids)
				if len(builtKids) > 0 {
					blk.Children = &builtKids
				}
			}
			out = append(out, blk)
		}
		return out
	}
	return build(roots)
}

// ApplyDocOps applies granular DocMutationOps directly onto the CRDT "tree" and "texts" containers.
func (c *CollabDoc) ApplyDocOps(ops []protocol.DocMutationOp) error {
	for _, op := range ops {
		switch op.Op {
		case protocol.DocMutationOpInsertBlock:
			if op.InsertBlock == nil {
				return invalidInputErr("insertBlock op missing payload", nil)
			}
			if err := c.applyInsertBlock(*op.InsertBlock); err != nil {
				return err
			}
		case protocol.DocMutationOpUpdateBlock:
			if op.UpdateBlock == nil {
				return invalidInputErr("updateBlock op missing payload", nil)
			}
			if err := c.applyUpdateBlock(op.UpdateBlock.Block); err != nil {
				return err
			}
		case protocol.DocMutationOpMoveBlock:
			if op.MoveBlock == nil {
				return invalidInputErr("moveBlock op missing payload", nil)
			}
			if err := c.applyMoveBlock(*op.MoveBlock); err != nil {
				return err
			}
		case protocol.DocMutationOpDeleteBlock:
			if op.DeleteBlock == nil {
				return invalidInputErr("deleteBlock op missing payload", nil)
			}
			if err := c.doc.TreeDeleteByLogicalID(op.DeleteBlock.BlockId); err != nil {
				return err
			}
		case protocol.DocMutationOpTextDiff:
			if op.TextDiff == nil {
				return invalidInputErr("textDiff op missing payload", nil)
			}
			td := op.TextDiff
			if _, ok := c.doc.TreeFindID(td.BlockId); !ok {
				return noteNotFoundErr(fmt.Sprintf("block `%s` not found", td.BlockId))
			}
			if err := c.doc.TextSplice(td.BlockId, int(td.Offset), int(td.DeleteCount), td.Insert); err != nil {
				return invalidInputErr(fmt.Sprintf("textDiff on block `%s` failed", td.BlockId), err)
			}
		default:
			return invalidInputErr(fmt.Sprintf("unknown doc mutation op %q", op.Op), nil)
		}
	}
	return nil
}

func (c *CollabDoc) resolveInsertParent(parentID *string) (crdt.TreeParent, error) {
	if parentID == nil || strings.TrimSpace(*parentID) == "" {
		return crdt.RootParent(), nil
	}
	pid, ok := c.doc.TreeFindID(*parentID)
	if !ok {
		return crdt.TreeParent{}, noteNotFoundErr(fmt.Sprintf("parent block `%s` not found", *parentID))
	}
	return crdt.NodeParent(pid), nil
}

func (c *CollabDoc) applyInsertBlock(ins protocol.DocMutationInsertBlock) error {
	parent, err := c.resolveInsertParent(ins.ParentId)
	if err != nil {
		return err
	}
	if _, exists := c.doc.TreeFindID(ins.Block.ID); exists {
		return c.applyUpdateBlock(ins.Block)
	}

	var tid crdt.OpID
	if ins.AfterBlockId != nil && strings.TrimSpace(*ins.AfterBlockId) != "" {
		afterID, ok := c.doc.TreeFindID(*ins.AfterBlockId)
		if !ok {
			return noteNotFoundErr(fmt.Sprintf("afterBlockId `%s` not found", *ins.AfterBlockId))
		}
		tid, err = c.doc.TreeCreateRaw(parent, nil)
		if err != nil {
			return err
		}
		if err := c.doc.TreeMoveAfter(tid, afterID); err != nil {
			return err
		}
	} else {
		tid, err = c.doc.TreeCreateRaw(parent, nil)
		if err != nil {
			return err
		}
	}

	if err := c.writeBlockPayload(tid, ins.Block); err != nil {
		return err
	}
	if ins.Block.Children != nil && len(*ins.Block.Children) > 0 {
		if err := c.insertBlockChildren(tid, *ins.Block.Children); err != nil {
			return err
		}
	}
	return nil
}

func (c *CollabDoc) insertBlockChildren(parentTID crdt.OpID, children []protocol.DocBlock) error {
	parent := crdt.NodeParent(parentTID)
	for _, child := range children {
		tid, err := c.doc.TreeCreateRaw(parent, nil)
		if err != nil {
			return err
		}
		if err := c.writeBlockPayload(tid, child); err != nil {
			return err
		}
		if child.Children != nil && len(*child.Children) > 0 {
			if err := c.insertBlockChildren(tid, *child.Children); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *CollabDoc) applyUpdateBlock(block protocol.DocBlock) error {
	tid, ok := c.doc.TreeFindID(block.ID)
	if !ok {
		return noteNotFoundErr(fmt.Sprintf("block `%s` not found", block.ID))
	}
	return c.writeBlockPayload(tid, block)
}

func (c *CollabDoc) applyMoveBlock(mv protocol.DocMutationMoveBlock) error {
	tid, ok := c.doc.TreeFindID(mv.BlockId)
	if !ok {
		return noteNotFoundErr(fmt.Sprintf("block `%s` not found", mv.BlockId))
	}
	if mv.AfterBlockId != nil && strings.TrimSpace(*mv.AfterBlockId) != "" {
		afterID, ok := c.doc.TreeFindID(*mv.AfterBlockId)
		if !ok {
			return noteNotFoundErr(fmt.Sprintf("afterBlockId `%s` not found", *mv.AfterBlockId))
		}
		return c.doc.TreeMoveAfter(tid, afterID)
	}
	parent, err := c.resolveInsertParent(mv.ParentId)
	if err != nil {
		return err
	}
	return c.doc.TreeMoveTo(tid, parent, 0)
}

func (c *CollabDoc) writeBlockPayload(tid crdt.OpID, block protocol.DocBlock) error {
	if err := c.doc.TreeMetaSet(tid, "id", crdt.StringValue(block.ID)); err != nil {
		return err
	}
	if err := c.doc.TreeMetaSet(tid, "kind", crdt.StringValue("block")); err != nil {
		return err
	}
	if err := c.doc.TreeMetaSet(tid, "blockType", crdt.StringValue(string(block.Kind.Type))); err != nil {
		return err
	}

	kindBytes, err := json.Marshal(block.Kind)
	if err != nil {
		return internalErr("marshal block kind", err)
	}
	var kindVal crdt.Value
	if err := json.Unmarshal(kindBytes, &kindVal); err != nil {
		return internalErr("decode block kind to crdt.Value", err)
	}
	attrs := make(map[string]crdt.Value)
	if kindVal.Kind == crdt.KindMap {
		primaryKey, hasPrimary := block.Kind.PrimaryTextKey()
		for k, v := range kindVal.Map {
			if k == "type" {
				continue
			}
			if hasPrimary && k == primaryKey {
				continue
			}
			attrs[k] = v
		}
	}
	if block.Collapsed != nil {
		attrs["collapsed"] = crdt.BoolValue(*block.Collapsed)
	}
	if err := c.doc.TreeMetaSyncAttrsExact(tid, attrs); err != nil {
		return err
	}

	if primaryText, ok := block.Kind.PrimaryText(); ok {
		if err := c.doc.TextUpdateDiff(block.ID, primaryText); err != nil {
			return err
		}
	}
	return nil
}

func blockFromSnapshotNode(node crdt.BlockNodeSnapshot) (protocol.DocBlock, bool) {
	if node.ID == "" || node.BlockType == "" {
		return protocol.DocBlock{}, false
	}
	obj := make(map[string]crdt.Value, len(node.Attrs)+3)
	obj["type"] = crdt.StringValue(node.BlockType)
	var collapsed *bool
	for k, v := range node.Attrs {
		if k == "collapsed" && v.Kind == crdt.KindBool {
			b := v.Bool
			collapsed = &b
			continue
		}
		obj[k] = v
	}
	if primaryKey, ok := protocol.PrimaryTextKeyForType(node.BlockType); ok {
		obj[primaryKey] = crdt.StringValue(node.Text)
	}
	rawKind, err := crdt.MapValue(obj).MarshalJSON()
	if err != nil {
		return protocol.DocBlock{}, false
	}
	var kind protocol.BlockKind
	if err := json.Unmarshal(rawKind, &kind); err != nil {
		return protocol.DocBlock{}, false
	}
	return protocol.DocBlock{
		ID:        node.ID,
		Kind:      kind,
		Collapsed: collapsed,
	}, true
}

// SeedCollabDocFromFiles cold-boots a CollabDoc from an existing on-disk Rust/Go note directory
// (manifest.json + structure/* files). Used seamlessly when SQLite lacks a VVCR v1 snapshot or
// holds a legacy Rust Loro binary blob that cannot be decoded by kit/crdt.
func SeedCollabDocFromFiles(
	noteType protocol.NoteType,
	files map[string][]byte,
	author string,
	nowMS int64,
) (*CollabDoc, error) {
	cd := NewCollabDoc()

	// Sort paths deterministically for reproducible seeding.
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	docSeeded := false
	for _, p := range paths {
		if p == ManifestFile || strings.HasPrefix(p, ".") {
			continue
		}
		mime := InferMIME(p)
		if !IsTextFile(mime, p) {
			continue
		}
		raw := string(files[p])
		if noteType == protocol.NoteTypeDoc && p == "structure/doc.json" {
			var doc struct {
				Blocks []protocol.DocBlock `json:"blocks"`
			}
			if err := json.Unmarshal([]byte(raw), &doc); err == nil {
				if err := cd.SyncDocBlocks(doc.Blocks); err != nil {
					return nil, err
				}
				docSeeded = true
			}
		}
		kind := "text"
		if strings.HasSuffix(strings.ToLower(p), ".json") {
			kind = "json"
		}
		if err := cd.UpsertStoreEntry(p, kind, mime, raw); err != nil {
			return nil, err
		}
	}

	if noteType == protocol.NoteTypeDoc && !docSeeded {
		if mdBytes, ok := files["structure/note.md"]; ok {
			blocks := MarkdownToBlocks(string(mdBytes))
			if len(blocks) == 0 {
				blocks = []protocol.DocBlock{{
					ID:   "b1",
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: string(mdBytes)}},
				}}
			}
			_ = cd.SyncDocBlocks(blocks)
		}
	}

	if author == "" {
		author = "system"
	}
	summary := "cold-boot seed from directory"
	meta := crdt.CommitMeta{
		Author:  author,
		Origin:  "bootstrap",
		Summary: &summary,
		At:      nowMS,
	}
	if err := cd.Commit(meta); err != nil {
		return nil, err
	}
	return cd, nil
}

const (
	// DefaultCollabCacheCapacity is the default number of hot CollabDoc rooms kept resident in LRU.
	DefaultCollabCacheCapacity = 12
	// DefaultFlushAfterEdits is the default dirty edit count before a room becomes due for flush.
	DefaultFlushAfterEdits uint64 = 32
	// DefaultCompactAfterEdits is the default cumulative edit count before shallow compaction.
	DefaultCompactAfterEdits uint64 = 256
	// DefaultMaxDirtyAgeMS is the default max age (ms) a dirty room stays unflushed.
	DefaultMaxDirtyAgeMS int64 = 5_000
)

// CollabCacheConfig configures CollabRoomCache.
type CollabCacheConfig struct {
	Capacity          int
	FlushAfterEdits   uint64
	CompactAfterEdits uint64
	MaxDirtyAgeMS     int64
}

// DefaultCollabCacheConfig returns the canonical default tuning parameters.
func DefaultCollabCacheConfig() CollabCacheConfig {
	return CollabCacheConfig{
		Capacity:          DefaultCollabCacheCapacity,
		FlushAfterEdits:   DefaultFlushAfterEdits,
		CompactAfterEdits: DefaultCompactAfterEdits,
		MaxDirtyAgeMS:     DefaultMaxDirtyAgeMS,
	}
}

// FlushMode selects the export strategy used by CollabRoomCache.PrepareFlush.
type FlushMode int

const (
	// FlushModeIncremental exports only incremental CRDT updates since the last flushed VersionVector,
	// falling back to a full snapshot if no baseline exists or the doc is shallow behind it.
	FlushModeIncremental FlushMode = iota
	// FlushModeFullOrCompact exports a full snapshot (or shallow-compacted snapshot once CompactAfterEdits is hit).
	FlushModeFullOrCompact
	// FlushModeCompact forces shallow compaction at the document's current frontiers.
	FlushModeCompact
)

// FlushPayload holds snapshot/delta bytes prepared for persistence without holding cache locks.
type FlushPayload struct {
	NoteID            string
	Frontiers         crdt.Frontiers
	VersionVector     crdt.VersionVector
	IncrementalUpdate []byte
	Snapshot          []byte
	Compacted         bool
	DirtyEdits        uint64
}

// RoomDirtyState summarizes dirty/compaction thresholds returned by MarkDirty.
type RoomDirtyState struct {
	DirtyEdits        uint64
	EditsSinceCompact uint64
	ShouldFlush       bool
	ShouldCompact     bool
}

// CollabCacheStats combines LRU stats with dirty-flush and compaction metrics.
type CollabCacheStats struct {
	LRU               cache.CacheStats
	DirtyRooms        int
	EvictedDirtyRooms int
	TotalFlushes      uint64
	TotalCompactions  uint64
}

// FileSyncDelta is the minimal set of file writes/deletes required to sync projected note files to disk.
type FileSyncDelta struct {
	Upsert           map[string][]byte
	Delete           []string
	SkippedUnchanged int
}

// ComputeFileSyncDelta computes the exact subset of files that changed or were removed between
// previous and next, skipping byte-identical files to avoid redundant write + fsync I/O.
func ComputeFileSyncDelta(previous, next map[string][]byte) FileSyncDelta {
	delta := FileSyncDelta{
		Upsert: make(map[string][]byte),
	}
	for path, nextBytes := range next {
		if oldBytes, ok := previous[path]; ok && bytes.Equal(oldBytes, nextBytes) {
			delta.SkippedUnchanged++
			continue
		}
		delta.Upsert[path] = append([]byte(nil), nextBytes...)
	}
	for path := range previous {
		if _, exists := next[path]; !exists {
			delta.Delete = append(delta.Delete, path)
		}
	}
	sort.Strings(delta.Delete)
	return delta
}

type roomMeta struct {
	lastFlushedVV        crdt.VersionVector
	hasPersistedSnapshot bool
	dirty                bool
	dirtySinceMS         *int64
	dirtyEdits           uint64
	editsSinceCompact    uint64
	lastAccessedMS       int64
	lastFlushedMS        *int64
}

type hotRoom struct {
	doc  *CollabDoc
	mu   sync.Mutex
	meta roomMeta
}

func newCleanRoom(doc *CollabDoc, nowMS int64) *hotRoom {
	vv := doc.VersionVector()
	flushed := nowMS
	return &hotRoom{
		doc: doc,
		meta: roomMeta{
			lastFlushedVV:        vv,
			hasPersistedSnapshot: true,
			dirty:                false,
			lastAccessedMS:       nowMS,
			lastFlushedMS:        &flushed,
		},
	}
}

func newDirtyRoom(doc *CollabDoc, nowMS int64) *hotRoom {
	since := nowMS
	return &hotRoom{
		doc: doc,
		meta: roomMeta{
			lastFlushedVV:        crdt.NewVersionVector(),
			hasPersistedSnapshot: false,
			dirty:                true,
			dirtySinceMS:         &since,
			dirtyEdits:           1,
			editsSinceCompact:    1,
			lastAccessedMS:       nowMS,
		},
	}
}

// CollabRoomCache is a bounded hot CollabDoc LRU cache with crash-safe two-phase dirty-flush tracking.
// Dirty rooms are pinned until MarkFlushed confirms durable persistence so LRU eviction never drops edits.
type CollabRoomCache struct {
	config           CollabCacheConfig
	mu               sync.Mutex
	lru              *cache.LRU[string, *hotRoom]
	dirty            map[string]*hotRoom
	totalFlushes     uint64
	totalCompactions uint64
}

// NewCollabRoomCache creates a bounded CollabRoomCache with config.
func NewCollabRoomCache(config CollabCacheConfig) *CollabRoomCache {
	if config.Capacity < 1 {
		config.Capacity = DefaultCollabCacheCapacity
	}
	return &CollabRoomCache{
		config: config,
		lru:    cache.NewLRU[string, *hotRoom](config.Capacity),
		dirty:  make(map[string]*hotRoom),
	}
}

// Config returns the active cache configuration.
func (c *CollabRoomCache) Config() CollabCacheConfig { return c.config }

// Get returns a hot CollabDoc handle, promoting it to MRU.
func (c *CollabRoomCache) Get(noteID string, nowMS int64) (*CollabDoc, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if room, ok := c.lru.Get(noteID); ok {
		room.mu.Lock()
		room.meta.lastAccessedMS = nowMS
		room.mu.Unlock()
		return room.doc, true
	}
	if room, ok := c.dirty[noteID]; ok {
		room.mu.Lock()
		room.meta.lastAccessedMS = nowMS
		room.mu.Unlock()
		c.lru.Insert(noteID, room)
		return room.doc, true
	}
	return nil, false
}

// Peek performs a non-promoting lookup for diagnostics or read-only inspection.
func (c *CollabRoomCache) Peek(noteID string) (*CollabDoc, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if room, ok := c.lru.Peek(noteID); ok {
		return room.doc, true
	}
	if room, ok := c.dirty[noteID]; ok {
		return room.doc, true
	}
	return nil, false
}

// Insert inserts a clean (already persisted) CollabDoc into the hot LRU cache.
func (c *CollabRoomCache) Insert(noteID string, doc *CollabDoc, nowMS int64) *CollabDoc {
	room := newCleanRoom(doc, nowMS)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.dirty, noteID)
	c.lru.Insert(noteID, room)
	return room.doc
}

// InsertDirty inserts a newly bootstrapped or mutated CollabDoc that still requires persistence.
func (c *CollabRoomCache) InsertDirty(noteID string, doc *CollabDoc, nowMS int64) *CollabDoc {
	room := newDirtyRoom(doc, nowMS)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dirty[noteID] = room
	c.lru.Insert(noteID, room)
	return room.doc
}

// GetOrLoad returns a cached CollabDoc or loads one via load (returning doc, bootstrapped, err).
func (c *CollabRoomCache) GetOrLoad(
	noteID string,
	nowMS int64,
	load func() (*CollabDoc, bool, error),
) (*CollabDoc, bool, error) {
	if doc, ok := c.Get(noteID, nowMS); ok {
		return doc, false, nil
	}
	doc, bootstrapped, err := load()
	if err != nil {
		return nil, false, err
	}
	if bootstrapped {
		return c.InsertDirty(noteID, doc, nowMS), true, nil
	}
	return c.Insert(noteID, doc, nowMS), false, nil
}

// MarkDirty records that a cached room was mutated in memory and pins it for flushing.
func (c *CollabRoomCache) MarkDirty(noteID string, nowMS int64) (RoomDirtyState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	room, ok := c.lru.Get(noteID)
	if !ok {
		room, ok = c.dirty[noteID]
		if !ok {
			return RoomDirtyState{}, false
		}
	}
	room.mu.Lock()
	room.meta.dirty = true
	if room.meta.dirtySinceMS == nil {
		since := nowMS
		room.meta.dirtySinceMS = &since
	}
	room.meta.dirtyEdits++
	room.meta.editsSinceCompact++
	room.meta.lastAccessedMS = nowMS
	state := RoomDirtyState{
		DirtyEdits:        room.meta.dirtyEdits,
		EditsSinceCompact: room.meta.editsSinceCompact,
		ShouldFlush:       c.config.FlushAfterEdits > 0 && room.meta.dirtyEdits >= c.config.FlushAfterEdits,
		ShouldCompact:     c.config.CompactAfterEdits > 0 && room.meta.editsSinceCompact >= c.config.CompactAfterEdits,
	}
	room.mu.Unlock()
	c.dirty[noteID] = room
	return state, true
}

// IsDirty reports whether noteID currently has unflushed changes.
func (c *CollabRoomCache) IsDirty(noteID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.dirty[noteID]
	return ok
}

// DirtyRoomsDue returns sorted note IDs that are due for persistence.
func (c *CollabRoomCache) DirtyRoomsDue(nowMS int64) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	var due []string
	maxAge := max(c.config.MaxDirtyAgeMS, 0)
	for noteID, room := range c.dirty {
		_, inLRU := c.lru.Peek(noteID)
		evicted := !inLRU
		room.mu.Lock()
		editDue := c.config.FlushAfterEdits > 0 && room.meta.dirtyEdits >= c.config.FlushAfterEdits
		ageDue := room.meta.dirtySinceMS != nil && (nowMS-*room.meta.dirtySinceMS) >= maxAge
		room.mu.Unlock()
		if evicted || editDue || ageDue {
			due = append(due, noteID)
		}
	}
	sort.Strings(due)
	return due
}

// AllDirtyRooms returns all dirty note IDs in deterministic sorted order.
func (c *CollabRoomCache) AllDirtyRooms() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make([]string, 0, len(c.dirty))
	for id := range c.dirty {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// PrepareFlush (Phase 1) exports incremental update and/or snapshot bytes for a dirty room
// without clearing its dirty flag or holding the cache mutex during export.
func (c *CollabRoomCache) PrepareFlush(noteID string, mode FlushMode) (*FlushPayload, error) {
	c.mu.Lock()
	room, ok := c.dirty[noteID]
	c.mu.Unlock()
	if !ok {
		return nil, nil
	}

	room.mu.Lock()
	if !room.meta.dirty {
		room.mu.Unlock()
		return nil, nil
	}
	lastFlushedVV := room.meta.lastFlushedVV.Clone()
	hasPersistedSnapshot := room.meta.hasPersistedSnapshot
	dirtyEdits := room.meta.dirtyEdits
	editsSinceCompact := room.meta.editsSinceCompact
	room.mu.Unlock()

	vv := room.doc.VersionVector()
	frontiers := room.doc.Frontiers()

	var incrementalUpdate []byte
	var fallbackSnapshot []byte
	if hasPersistedSnapshot {
		syncExp, err := room.doc.ExportSyncSince(&lastFlushedVV)
		if err != nil {
			return nil, err
		}
		if syncExp.IsSnapshot {
			fallbackSnapshot = syncExp.Bytes
		} else {
			incrementalUpdate = syncExp.Bytes
		}
	}

	autoCompact := c.config.CompactAfterEdits > 0 && editsSinceCompact >= c.config.CompactAfterEdits
	var snapshot []byte
	compacted := false
	switch mode {
	case FlushModeCompact:
		var err error
		snapshot, err = room.doc.CompactShallowSnapshot()
		if err != nil {
			return nil, err
		}
		compacted = true
	case FlushModeFullOrCompact:
		var err error
		if autoCompact {
			snapshot, err = room.doc.CompactShallowSnapshot()
			compacted = true
		} else {
			snapshot, err = room.doc.ExportSnapshot()
		}
		if err != nil {
			return nil, err
		}
	case FlushModeIncremental:
		if len(fallbackSnapshot) > 0 {
			snapshot = fallbackSnapshot
		} else if !hasPersistedSnapshot {
			var err error
			snapshot, err = room.doc.ExportSnapshot()
			if err != nil {
				return nil, err
			}
		}
	}

	return &FlushPayload{
		NoteID:            noteID,
		Frontiers:         frontiers,
		VersionVector:     vv,
		IncrementalUpdate: incrementalUpdate,
		Snapshot:          snapshot,
		Compacted:         compacted,
		DirtyEdits:        dirtyEdits,
	}, nil
}

// MarkFlushed (Phase 2) marks flushedVV as durably written. Returns true when clean & unpinned.
func (c *CollabRoomCache) MarkFlushed(noteID string, flushedVV crdt.VersionVector, compacted bool, nowMS int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	room, ok := c.dirty[noteID]
	if !ok {
		room, ok = c.lru.Peek(noteID)
		if !ok {
			return false
		}
	}
	currentVV := room.doc.VersionVector()
	room.mu.Lock()
	room.meta.lastFlushedVV = flushedVV.Clone()
	room.meta.hasPersistedSnapshot = true
	flushed := nowMS
	room.meta.lastFlushedMS = &flushed
	if compacted {
		room.meta.editsSinceCompact = 0
	}
	nowClean := currentVV.Equal(flushedVV)
	if nowClean {
		room.meta.dirty = false
		room.meta.dirtyEdits = 0
		room.meta.dirtySinceMS = nil
	} else {
		room.meta.dirty = true
		if room.meta.dirtyEdits < 1 {
			room.meta.dirtyEdits = 1
		}
		since := nowMS
		room.meta.dirtySinceMS = &since
	}
	room.mu.Unlock()

	c.totalFlushes++
	if compacted {
		c.totalCompactions++
	}
	if nowClean {
		delete(c.dirty, noteID)
	}
	return nowClean
}

// MarkFlushedAndShrink marks a shallow-compacted flush durable AND swaps the resident CollabDoc
// to the compacted shallow snapshot when no concurrent edits landed after flushedVV.
func (c *CollabRoomCache) MarkFlushedAndShrink(
	noteID string,
	flushedVV crdt.VersionVector,
	compactedSnapshot []byte,
	nowMS int64,
) (bool, error) {
	compactedDoc, err := CollabDocFromSnapshot(compactedSnapshot)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	room, ok := c.dirty[noteID]
	if !ok {
		room, ok = c.lru.Peek(noteID)
		if !ok {
			return false, nil
		}
	}
	currentVV := room.doc.VersionVector()
	c.totalFlushes++
	c.totalCompactions++

	if currentVV.Equal(flushedVV) {
		delete(c.dirty, noteID)
		if _, inLRU := c.lru.Peek(noteID); inLRU {
			c.lru.Insert(noteID, newCleanRoom(compactedDoc, nowMS))
		}
		return true, nil
	}

	room.mu.Lock()
	room.meta.lastFlushedVV = flushedVV.Clone()
	room.meta.hasPersistedSnapshot = true
	flushed := nowMS
	room.meta.lastFlushedMS = &flushed
	room.meta.editsSinceCompact = 0
	room.meta.dirty = true
	if room.meta.dirtyEdits < 1 {
		room.meta.dirtyEdits = 1
	}
	since := nowMS
	room.meta.dirtySinceMS = &since
	room.mu.Unlock()
	return false, nil
}

// Invalidate removes noteID from both the hot LRU and dirty tracking.
func (c *CollabRoomCache) Invalidate(noteID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, remLRU := c.lru.Remove(noteID)
	_, remDirty := c.dirty[noteID]
	delete(c.dirty, noteID)
	return remLRU || remDirty
}

// Clear drops all hot and dirty rooms from memory.
func (c *CollabRoomCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lru.Clear()
	clear(c.dirty)
}

// Stats returns current LRU and dirty-flush metrics.
func (c *CollabRoomCache) Stats() CollabCacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	evictedDirty := 0
	for id := range c.dirty {
		if _, inLRU := c.lru.Peek(id); !inLRU {
			evictedDirty++
		}
	}
	return CollabCacheStats{
		LRU:               c.lru.Stats(),
		DirtyRooms:        len(c.dirty),
		EvictedDirtyRooms: evictedDirty,
		TotalFlushes:      c.totalFlushes,
		TotalCompactions:  c.totalCompactions,
	}
}

// DefaultPresenceTTLMS is the default presence inactivity TTL in milliseconds (30 seconds).
const DefaultPresenceTTLMS int64 = 30_000

var presenceMagic = [4]byte{'V', 'V', 'P', 'R'}

const presenceWireVersion byte = 1

type presenceRecord struct {
	timestampMS int64
	deleted     bool
	payload     []byte // JSON-encoded protocol.NotePresence when !deleted
}

// PresenceHub is a pure in-memory real-time presence store with configurable TTL eviction
// (default 30s), monotonic per-key timestamp bumping, and binary incremental encode/apply sync.
// Never writes to SQLite and never bumps note.seq.
type PresenceHub struct {
	mu      sync.Mutex
	clock   core.Clock
	ttlMS   int64
	records map[string]presenceRecord
}

// NewPresenceHub creates a PresenceHub with ttlMS (clamped to >= 1ms) and optional clock.
func NewPresenceHub(ttlMS int64, clock core.Clock) *PresenceHub {
	if ttlMS < 1 {
		ttlMS = 1
	}
	if clock == nil {
		clock = core.DefaultClock()
	}
	return &PresenceHub{
		clock:   clock,
		ttlMS:   ttlMS,
		records: make(map[string]presenceRecord),
	}
}

// NewDefaultPresenceHub creates a PresenceHub with the default 30s TTL and optional clock.
func NewDefaultPresenceHub(clock core.Clock) *PresenceHub {
	return NewPresenceHub(DefaultPresenceTTLMS, clock)
}

// TTLMS returns the configured inactivity TTL in milliseconds.
func (h *PresenceHub) TTLMS() int64 {
	return h.ttlMS
}

// Upsert inserts or updates a participant's presence (including CanvasGuidance) and returns
// the incremental binary payload to broadcast to peers.
func (h *PresenceHub) Upsert(payload protocol.NotePresence) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, internalErr("encode presence payload", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.clock.NowMS()
	ts := now
	if prev, ok := h.records[payload.ID]; ok && ts <= prev.timestampMS {
		ts = prev.timestampMS + 1
	}
	rec := presenceRecord{
		timestampMS: ts,
		deleted:     false,
		payload:     encoded,
	}
	h.records[payload.ID] = rec
	return encodePresenceRecords([]namedPresenceRecord{{key: payload.ID, rec: rec}}), nil
}

// Remove deletes a participant's presence and returns the encoded tombstone update.
func (h *PresenceHub) Remove(id string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.clock.NowMS()
	ts := now
	if prev, ok := h.records[id]; ok && ts <= prev.timestampMS {
		ts = prev.timestampMS + 1
	}
	rec := presenceRecord{
		timestampMS: ts,
		deleted:     true,
	}
	h.records[id] = rec
	return encodePresenceRecords([]namedPresenceRecord{{key: id, rec: rec}})
}

// EncodeKey encodes the latest state for a single participant (empty if missing or expired).
func (h *PresenceHub) EncodeKey(id string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	rec, ok := h.records[id]
	if !ok {
		return nil
	}
	return encodePresenceRecords([]namedPresenceRecord{{key: id, rec: rec}})
}

// EncodeAll evicts expired entries and encodes all active participants.
func (h *PresenceHub) EncodeAll() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	if len(h.records) == 0 {
		return nil
	}
	items := make([]namedPresenceRecord, 0, len(h.records))
	for k, rec := range h.records {
		if !rec.deleted {
			items = append(items, namedPresenceRecord{key: k, rec: rec})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].key < items[j].key })
	if len(items) == 0 {
		return nil
	}
	return encodePresenceRecords(items)
}

// Apply merges a binary delta produced by Upsert, Remove, or EncodeAll using per-key LWW timestamps.
func (h *PresenceHub) Apply(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	items, err := decodePresenceRecords(data)
	if err != nil {
		return invalidInputErr("decode presence update", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.clock.NowMS()
	for _, item := range items {
		if now-item.rec.timestampMS > h.ttlMS {
			continue
		}
		if prev, ok := h.records[item.key]; ok && item.rec.timestampMS <= prev.timestampMS {
			continue
		}
		h.records[item.key] = item.rec
	}
	return nil
}

// EvictExpired evicts entries past the configured wall-clock TTL and returns removed peer IDs.
func (h *PresenceHub) EvictExpired() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.evictExpiredLocked(h.clock.NowMS())
}

// EvictStale evicts entries past wall-clock TTL AND entries whose payload UpdatedAt is older
// than nowMS - ttlMS (deterministic clock-driven eviction).
func (h *PresenceHub) EvictStale(nowMS int64) []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	evictedSet := make(map[string]struct{})
	for _, id := range h.evictExpiredLocked(nowMS) {
		evictedSet[id] = struct{}{}
	}
	for id, rec := range h.records {
		if rec.deleted {
			continue
		}
		var p protocol.NotePresence
		expired := json.Unmarshal(rec.payload, &p) != nil || (p.UpdatedAt > 0 && nowMS-p.UpdatedAt > h.ttlMS)
		if expired {
			ts := nowMS
			if ts <= rec.timestampMS {
				ts = rec.timestampMS + 1
			}
			h.records[id] = presenceRecord{timestampMS: ts, deleted: true}
			evictedSet[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(evictedSet))
	for id := range evictedSet {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (h *PresenceHub) evictExpiredLocked(nowMS int64) []string {
	var evicted []string
	for id, rec := range h.records {
		if nowMS-rec.timestampMS > h.ttlMS {
			if !rec.deleted {
				evicted = append(evicted, id)
			}
			delete(h.records, id)
		}
	}
	sort.Strings(evicted)
	return evicted
}

// Get returns the active presence for id, or (zero, false) if absent, deleted, or expired.
func (h *PresenceHub) Get(id string) (protocol.NotePresence, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	rec, ok := h.records[id]
	if !ok || rec.deleted {
		return protocol.NotePresence{}, false
	}
	var p protocol.NotePresence
	if err := json.Unmarshal(rec.payload, &p); err != nil {
		return protocol.NotePresence{}, false
	}
	return p, true
}

// Snapshot returns all active non-expired presence payloads sorted deterministically by ID.
func (h *PresenceHub) Snapshot() []protocol.NotePresence {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	out := make([]protocol.NotePresence, 0, len(h.records))
	for _, rec := range h.records {
		if rec.deleted {
			continue
		}
		var p protocol.NotePresence
		if json.Unmarshal(rec.payload, &p) == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Len returns the number of active non-expired participants.
func (h *PresenceHub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.evictExpiredLocked(h.clock.NowMS())
	count := 0
	for _, rec := range h.records {
		if !rec.deleted {
			count++
		}
	}
	return count
}

// IsEmpty reports whether there are zero active participants.
func (h *PresenceHub) IsEmpty() bool {
	return h.Len() == 0
}

type namedPresenceRecord struct {
	key string
	rec presenceRecord
}

func encodePresenceRecords(items []namedPresenceRecord) []byte {
	var buf bytes.Buffer
	buf.Write(presenceMagic[:])
	buf.WriteByte(presenceWireVersion)
	writeUvarint(&buf, uint64(len(items)))
	for _, item := range items {
		writeUvarint(&buf, uint64(len(item.key)))
		buf.WriteString(item.key)
		writeVarint(&buf, item.rec.timestampMS)
		if item.rec.deleted {
			buf.WriteByte(1)
		} else {
			buf.WriteByte(0)
			writeUvarint(&buf, uint64(len(item.rec.payload)))
			buf.Write(item.rec.payload)
		}
	}
	return buf.Bytes()
}

func decodePresenceRecords(data []byte) ([]namedPresenceRecord, error) {
	if len(data) < 5 || !bytes.Equal(data[:4], presenceMagic[:]) {
		return nil, errors.New("invalid presence frame magic")
	}
	if data[4] != presenceWireVersion {
		return nil, fmt.Errorf("unsupported presence wire version %d", data[4])
	}
	r := bytes.NewReader(data[5:])
	count, err := binary.ReadUvarint(r)
	if err != nil {
		return nil, fmt.Errorf("read record count: %w", err)
	}
	if count > 100_000 {
		return nil, fmt.Errorf("presence record count %d exceeds limit", count)
	}
	items := make([]namedPresenceRecord, 0, count)
	for range count {
		keyLen, err := binary.ReadUvarint(r)
		if err != nil || keyLen > uint64(r.Len()) {
			return nil, fmt.Errorf("read key len: %w", err)
		}
		keyBuf := make([]byte, keyLen)
		if _, err := r.Read(keyBuf); err != nil {
			return nil, fmt.Errorf("read key: %w", err)
		}
		ts, err := binary.ReadVarint(r)
		if err != nil {
			return nil, fmt.Errorf("read timestamp: %w", err)
		}
		flag, err := r.ReadByte()
		if err != nil {
			return nil, fmt.Errorf("read deleted flag: %w", err)
		}
		rec := presenceRecord{timestampMS: ts, deleted: flag != 0}
		if !rec.deleted {
			pLen, err := binary.ReadUvarint(r)
			if err != nil || pLen > uint64(r.Len()) {
				return nil, fmt.Errorf("read payload len: %w", err)
			}
			pBuf := make([]byte, pLen)
			if _, err := r.Read(pBuf); err != nil {
				return nil, fmt.Errorf("read payload: %w", err)
			}
			rec.payload = pBuf
		}
		items = append(items, namedPresenceRecord{key: string(keyBuf), rec: rec})
	}
	return items, nil
}

func writeUvarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	buf.Write(tmp[:n])
}

func writeVarint(buf *bytes.Buffer, v int64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutVarint(tmp[:], v)
	buf.Write(tmp[:n])
}

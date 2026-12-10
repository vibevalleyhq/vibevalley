package note

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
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

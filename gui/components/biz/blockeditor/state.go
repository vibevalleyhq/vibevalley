package blockeditor

import (
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// BlockItem is a pure, UI-agnostic document block model for L1 state tests.
type BlockItem struct {
	ID        string
	Kind      protocol.BlockKindType
	Text      string
	Checked   bool
	Collapsed bool
}

// SlashCommandGroup classifies commands in the grouped slash command palette.
type SlashCommandGroup string

const (
	SlashGroupBasic     SlashCommandGroup = "basic"
	SlashGroupLists     SlashCommandGroup = "lists"
	SlashGroupStructure SlashCommandGroup = "structure"
	SlashGroupVisual    SlashCommandGroup = "visual"
	SlashGroupEmbeds    SlashCommandGroup = "embeds"
	SlashGroupAI        SlashCommandGroup = "ai"
)

// SlashCommand describes one insertable or turn-into block command in the slash menu.
type SlashCommand struct {
	ID           string
	Label        string
	Subtitle     string
	Group        SlashCommandGroup
	Kind         protocol.BlockKindType
	HeadingLevel uint8
	Keywords     []string
	IsAI         bool
}

// EditorState holds pure block-list editing state decoupled from Notes RPC and CRDT IO.
type EditorState struct {
	Blocks        []BlockItem
	ActiveBlockID string
	SlashMenuOpen bool
	SlashQuery    string
}

// InsertAfter inserts item immediately after afterID (or appends if afterID is empty/missing).
func (e *EditorState) InsertAfter(afterID string, item BlockItem) {
	if afterID != "" {
		for i := range e.Blocks {
			if e.Blocks[i].ID == afterID {
				next := make([]BlockItem, 0, len(e.Blocks)+1)
				next = append(next, e.Blocks[:i+1]...)
				next = append(next, item)
				next = append(next, e.Blocks[i+1:]...)
				e.Blocks = next
				e.ActiveBlockID = item.ID
				return
			}
		}
	}
	e.Blocks = append(e.Blocks, item)
	e.ActiveBlockID = item.ID
}

// Delete removes blockID from Blocks.
func (e *EditorState) Delete(blockID string) bool {
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			e.Blocks = append(e.Blocks[:i], e.Blocks[i+1:]...)
			if e.ActiveBlockID == blockID {
				if i > 0 {
					e.ActiveBlockID = e.Blocks[i-1].ID
				} else if len(e.Blocks) > 0 {
					e.ActiveBlockID = e.Blocks[0].ID
				} else {
					e.ActiveBlockID = ""
				}
			}
			return true
		}
	}
	return false
}

// Move shifts blockID up (delta < 0) or down (delta > 0) by one position.
func (e *EditorState) Move(blockID string, delta int) bool {
	if delta == 0 {
		return false
	}
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			target := i + delta
			if target < 0 || target >= len(e.Blocks) {
				return false
			}
			e.Blocks[i], e.Blocks[target] = e.Blocks[target], e.Blocks[i]
			return true
		}
	}
	return false
}

// UpdateText updates the text of blockID.
func (e *EditorState) UpdateText(blockID, text string) bool {
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			e.Blocks[i].Text = text
			return true
		}
	}
	return false
}

// FilterSlashCommands filters commands case-insensitively with Pinyin fuzzy matching across
// ID, Label, Subtitle, Group, and Keywords.
func FilterSlashCommands(items []SlashCommand, query string) []SlashCommand {
	q := strings.TrimSpace(query)
	if q == "" {
		return items
	}
	matcher := rich.NewPinyinMatcher()
	out := make([]SlashCommand, 0, len(items))
	for _, it := range items {
		candidates := make([]string, 0, 4+len(it.Keywords))
		candidates = append(candidates, it.ID, it.Label, it.Subtitle, string(it.Kind))
		candidates = append(candidates, it.Keywords...)
		if matcher.MatchAny(candidates, q) {
			out = append(out, it)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Pure tree, column, selection, and Markdown wrappers around internal/note
// ---------------------------------------------------------------------------

// IndentBlock indents blockID under its preceding list/toggle sibling.
func IndentBlock(blocks []protocol.DocBlock, blockID string) ([]protocol.DocBlock, bool) {
	return note.IndentBlock(blocks, blockID)
}

// OutdentBlock lifts blockID out of its current parent container.
func OutdentBlock(blocks []protocol.DocBlock, blockID string) ([]protocol.DocBlock, bool) {
	return note.OutdentBlock(blocks, blockID)
}

// SplitListItem splits a list item block into two sibling items with focus target.
func SplitListItem(blocks []protocol.DocBlock, blockID, beforeText, afterText string, newID *string) (*note.BlocksWithFocus, bool) {
	return note.SplitListItem(blocks, blockID, beforeText, afterText, newID)
}

// WrapBlocksInColumns wraps targetID and draggedID side-by-side in a columns block.
func WrapBlocksInColumns(blocks []protocol.DocBlock, draggedID, targetID string, leftSide bool) []protocol.DocBlock {
	kind := note.BlockDropTargetColumnRight
	if leftSide {
		kind = note.BlockDropTargetColumnLeft
	}
	return note.MoveBlockToDropTarget(blocks, draggedID, note.BlockDropTarget{
		Kind:     kind,
		TargetID: targetID,
	})
}

// MoveBlockIntoColumns moves draggedID into an existing column container block.
func MoveBlockIntoColumns(blocks []protocol.DocBlock, draggedID, columnBlockID string) []protocol.DocBlock {
	return note.MoveBlockToDropTarget(blocks, draggedID, note.BlockDropTarget{
		Kind:     note.BlockDropTargetIntoColumn,
		TargetID: columnBlockID,
	})
}

// PruneEmptyColumnsContainers removes empty columns/column wrappers and unwraps single-column containers.
func PruneEmptyColumnsContainers(blocks []protocol.DocBlock) []protocol.DocBlock {
	return note.PruneEmptyColumnsContainers(blocks)
}

// ApplyDropEdge applies a 4-edge (or into-column) drag-drop operation and prunes empty columns.
func ApplyDropEdge(blocks []protocol.DocBlock, draggedID, targetID string, edge DropEdge) []protocol.DocBlock {
	if draggedID == "" || targetID == "" || draggedID == targetID {
		return blocks
	}
	var targetKind note.BlockDropTargetKind
	switch edge {
	case DropEdgeTop:
		targetKind = note.BlockDropTargetBefore
	case DropEdgeBottom:
		targetKind = note.BlockDropTargetAfter
	case DropEdgeLeft:
		targetKind = note.BlockDropTargetColumnLeft
	case DropEdgeRight:
		targetKind = note.BlockDropTargetColumnRight
	case DropEdgeInto:
		targetKind = note.BlockDropTargetIntoColumn
	default:
		return blocks
	}
	moved := note.MoveBlockToDropTarget(blocks, draggedID, note.BlockDropTarget{
		Kind:     targetKind,
		TargetID: targetID,
	})
	return note.PruneEmptyColumnsContainers(moved)
}

// TitleEchoBlockID returns the ID of the leading H1 block if it duplicates docTitle.
func TitleEchoBlockID(docTitle string, blocks []protocol.DocBlock) string {
	id := note.DocTitleEchoBlockID(docTitle, blocks)
	if id == nil {
		return ""
	}
	return *id
}

// BlocksToMarkdown serializes a slice of DocBlocks into Markdown.
func BlocksToMarkdown(blocks []protocol.DocBlock) string {
	doc := note.DocDocument{Version: 1, Blocks: blocks}
	return note.DocToMarkdown(&doc)
}

// TryApplyInputRule tests whether text triggers a Markdown input rule (e.g. "# ", "- ", "[] ", "> ", "```", "---").
func TryApplyInputRule(text, blockID string, onEnter bool) (note.InputRuleResult, bool) {
	return note.MatchMarkdownInputRule(text, blockID, onEnter)
}

// FlattenBlockIDs returns all block IDs in document pre-order.
func FlattenBlockIDs(blocks []protocol.DocBlock) []string {
	var out []string
	var walk func(list []protocol.DocBlock)
	walk = func(list []protocol.DocBlock) {
		for i := range list {
			out = append(out, list[i].ID)
			if list[i].Children != nil {
				walk(*list[i].Children)
			}
		}
	}
	walk(blocks)
	return out
}

// ToggleBlockSelection returns a new selection map with blockID toggled.
func ToggleBlockSelection(sel map[string]bool, blockID string) map[string]bool {
	next := make(map[string]bool, len(sel)+1)
	for k, v := range sel {
		if v {
			next[k] = true
		}
	}
	if next[blockID] {
		delete(next, blockID)
	} else if blockID != "" {
		next[blockID] = true
	}
	return next
}

// SelectBlockRange returns a selection map covering every block between anchorID and targetID inclusive.
func SelectBlockRange(blocks []protocol.DocBlock, anchorID, targetID string) map[string]bool {
	ids := FlattenBlockIDs(blocks)
	a := slices.Index(ids, anchorID)
	b := slices.Index(ids, targetID)
	if a < 0 && b < 0 {
		return map[string]bool{}
	}
	if a < 0 {
		return map[string]bool{targetID: true}
	}
	if b < 0 {
		return map[string]bool{anchorID: true}
	}
	if a > b {
		a, b = b, a
	}
	out := make(map[string]bool, b-a+1)
	for i := a; i <= b; i++ {
		out[ids[i]] = true
	}
	return out
}

// SelectAllBlockIDs returns a selection map containing every block ID in the tree.
func SelectAllBlockIDs(blocks []protocol.DocBlock) map[string]bool {
	ids := FlattenBlockIDs(blocks)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// CollectSelectedBlocks extracts top-level selected blocks in document order for batch operations.
func CollectSelectedBlocks(blocks []protocol.DocBlock, sel map[string]bool) []protocol.DocBlock {
	if len(sel) == 0 {
		return nil
	}
	var out []protocol.DocBlock
	var walk func(list []protocol.DocBlock)
	walk = func(list []protocol.DocBlock) {
		for i := range list {
			if sel[list[i].ID] {
				out = append(out, list[i])
				continue
			}
			if list[i].Children != nil {
				walk(*list[i].Children)
			}
		}
	}
	walk(blocks)
	return out
}

// TableSortState holds active sort column & direction for a table block.
type TableSortState struct {
	Column     int
	Descending bool
}

// NextTableSortState cycles sort state on column header click: unsorted -> asc -> desc -> unsorted.
func NextTableSortState(cur TableSortState, col int) TableSortState {
	if cur.Column != col {
		return TableSortState{Column: col, Descending: false}
	}
	if !cur.Descending {
		return TableSortState{Column: col, Descending: true}
	}
	return TableSortState{Column: -1, Descending: false}
}

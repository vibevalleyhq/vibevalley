package note

import (
	"fmt"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

var nextBlockSeq atomic.Uint64

// NextBlockID generates a unique process-local block ID with the given prefix.
func nextBlockIDImpl(prefix string) string {
	n := nextBlockSeq.Add(1)
	return fmt.Sprintf("%s_%d", prefix, n)
}

// UTF16ToByte converts a UTF-16 code-unit offset (clamped to s) into a valid UTF-8 byte boundary.
func uTF16ToByteImpl(s string, utf16Offset int) int {
	if utf16Offset <= 0 {
		return 0
	}
	acc := 0
	for byteIdx, r := range s {
		if acc >= utf16Offset {
			return byteIdx
		}
		acc += utf16.RuneLen(r)
	}
	return len(s)
}

// ByteToUTF16 converts a UTF-8 byte index in s into its UTF-16 code-unit offset.
func byteToUTF16Impl(s string, byteIdx int) int {
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(s) {
		byteIdx = len(s)
	}
	// Back up to rune boundary if byteIdx lands mid-rune.
	for byteIdx > 0 && byteIdx < len(s) && !utf8.RuneStart(s[byteIdx]) {
		byteIdx--
	}
	acc := 0
	for _, r := range s[:byteIdx] {
		acc += utf16.RuneLen(r)
	}
	return acc
}

// MakeColumn constructs a Column DocBlock with widthRatio 1.0 and either the provided children
// or a single empty Prose block.
func makeColumnImpl(id *string, children []protocol.DocBlock) protocol.DocBlock {
	var childBlocks []protocol.DocBlock
	if len(children) > 0 {
		childBlocks = deepCloneDocBlocks(children)
	} else {
		childBlocks = []protocol.DocBlock{{
			ID: NextBlockID("b"),
			Kind: protocol.BlockKind{
				Type:  protocol.BlockKindTypeProse,
				Prose: &protocol.BlockText{Text: ""},
			},
		}}
	}
	colID := NextBlockID("col")
	if id != nil && *id != "" {
		colID = *id
	}
	ratio := protocol.JsNumber(1.0)
	return protocol.DocBlock{
		ID: colID,
		Kind: protocol.BlockKind{
			Type:   protocol.BlockKindTypeColumn,
			Column: &protocol.BlockColumn{WidthRatio: &ratio},
		},
		Children: &childBlocks,
	}
}

// IsListItem reports whether block is a bulleted, numbered, or todo list item.
func isListItem(block *protocol.DocBlock) bool {
	if block == nil {
		return false
	}
	return isListItemKind(block.Kind)
}

func canHoldIndentedChild(block *protocol.DocBlock) bool {
	if block == nil {
		return false
	}
	return block.Kind.Type != protocol.BlockKindTypeColumns && block.Kind.Type != protocol.BlockKindTypeColumn
}

func textBlockKind(block *protocol.DocBlock) textBlock {
	if block == nil {
		return textBlockOther
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		return textBlockProse
	case protocol.BlockKindTypeHeading:
		return textBlockHeading
	case protocol.BlockKindTypeTodo:
		return textBlockTodo
	case protocol.BlockKindTypeQuote:
		return textBlockQuote
	case protocol.BlockKindTypeBulleted:
		return textBlockBulleted
	case protocol.BlockKindTypeNumbered:
		return textBlockNumbered
	default:
		return textBlockOther
	}
}

func textHolderText(block *protocol.DocBlock) (string, bool) {
	if block == nil {
		return "", false
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			return block.Kind.Prose.Text, true
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			return block.Kind.Heading.Text, true
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			return block.Kind.Todo.Text, true
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			return block.Kind.Quote.Text, true
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			return block.Kind.Bulleted.Text, true
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			return block.Kind.Numbered.Text, true
		}
	}
	return "", false
}

func setTextHolderText(block *protocol.DocBlock, newText string) {
	if block == nil {
		return
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			block.Kind.Prose.Text = newText
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			block.Kind.Heading.Text = newText
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			block.Kind.Todo.Text = newText
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			block.Kind.Quote.Text = newText
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			block.Kind.Bulleted.Text = newText
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			block.Kind.Numbered.Text = newText
		}
	}
}

// CloneBlockWithFreshIDs deep-clones a block tree assigning fresh unique IDs to every node.
func cloneBlockWithFreshIDsImpl(block protocol.DocBlock) protocol.DocBlock {
	cloned := deepCloneDocBlock(block)
	cloned.ID = NextBlockID("b")
	if block.Children != nil {
		kids := make([]protocol.DocBlock, len(*block.Children))
		for i, ch := range *block.Children {
			kids[i] = CloneBlockWithFreshIDs(ch)
		}
		cloned.Children = &kids
	}
	return cloned
}

// InsertBlockAfter inserts newBlock immediately after afterID (or appends at root if nil/not found).
func insertBlockAfterImpl(blocks []protocol.DocBlock, afterID *string, newBlock protocol.DocBlock) []protocol.DocBlock {
	if afterID == nil {
		out := deepCloneDocBlocks(blocks)
		return append(out, deepCloneDocBlock(newBlock))
	}
	out, inserted := insertBlockAfterRec(blocks, *afterID, newBlock)
	if !inserted {
		out = append(out, deepCloneDocBlock(newBlock))
	}
	return out
}

func insertBlockAfterRec(blocks []protocol.DocBlock, afterID string, newBlock protocol.DocBlock) ([]protocol.DocBlock, bool) {
	inserted := false
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	for _, b := range blocks {
		next := deepCloneDocBlock(b)
		if !inserted && b.Children != nil && len(*b.Children) > 0 {
			childOut, childInserted := insertBlockAfterRec(*b.Children, afterID, newBlock)
			if childInserted {
				inserted = true
				next.Children = &childOut
			}
		}
		out = append(out, next)
		if !inserted && b.ID == afterID {
			out = append(out, deepCloneDocBlock(newBlock))
			inserted = true
		}
	}
	return out, inserted
}

// InsertBlockBefore inserts newBlock immediately before beforeID (or prepends at root if nil/not found).
func insertBlockBeforeImpl(blocks []protocol.DocBlock, beforeID *string, newBlock protocol.DocBlock) []protocol.DocBlock {
	if beforeID == nil {
		out := make([]protocol.DocBlock, 0, len(blocks)+1)
		out = append(out, deepCloneDocBlock(newBlock))
		out = append(out, deepCloneDocBlocks(blocks)...)
		return out
	}
	out, inserted := insertBlockBeforeRec(blocks, *beforeID, newBlock)
	if inserted {
		return out
	}
	prefixed := make([]protocol.DocBlock, 0, len(out)+1)
	prefixed = append(prefixed, deepCloneDocBlock(newBlock))
	prefixed = append(prefixed, out...)
	return prefixed
}

func insertBlockBeforeRec(blocks []protocol.DocBlock, beforeID string, newBlock protocol.DocBlock) ([]protocol.DocBlock, bool) {
	inserted := false
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	for _, b := range blocks {
		if !inserted && b.ID == beforeID {
			out = append(out, deepCloneDocBlock(newBlock))
			inserted = true
		}
		next := deepCloneDocBlock(b)
		if !inserted && b.Children != nil && len(*b.Children) > 0 {
			childOut, childInserted := insertBlockBeforeRec(*b.Children, beforeID, newBlock)
			if childInserted {
				inserted = true
				next.Children = &childOut
			}
		}
		out = append(out, next)
	}
	return out, inserted
}

// FindBlock searches a block tree by ID and returns a pointer to the matching DocBlock.
func findBlockImpl(blocks []protocol.DocBlock, id string) *protocol.DocBlock {
	for i := range blocks {
		if blocks[i].ID == id {
			return &blocks[i]
		}
		if blocks[i].Children != nil {
			if found := FindBlock(*blocks[i].Children, id); found != nil {
				return found
			}
		}
	}
	return nil
}

// FindParent searches a block tree for id and returns its immediate parent block (or nil at root / not found).
func findParent(blocks []protocol.DocBlock, id string, parent *protocol.DocBlock) *protocol.DocBlock {
	for i := range blocks {
		if blocks[i].ID == id {
			return parent
		}
		if blocks[i].Children != nil {
			if found := findParent(*blocks[i].Children, id, &blocks[i]); found != nil {
				return found
			}
		}
	}
	return nil
}

// ReplaceBlockByID replaces the block matching id via updater across the tree.
func replaceBlockByIDImpl(blocks []protocol.DocBlock, id string, updater func(*protocol.DocBlock) protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, len(blocks))
	for i := range blocks {
		if blocks[i].ID == id {
			out[i] = updater(&blocks[i])
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := ReplaceBlockByID(*next.Children, id, updater)
			next.Children = &kids
		}
		out[i] = next
	}
	return out
}

// DeleteBlockByID removes the block matching id from the tree.
func deleteBlockByIDImpl(blocks []protocol.DocBlock, id string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		if blocks[i].ID == id {
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := DeleteBlockByID(*next.Children, id)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// MoveBlockByID swaps the block matching id one position up or down within its sibling list.
func moveBlockByIDImpl(blocks []protocol.DocBlock, id string, up bool) []protocol.DocBlock {
	for idx := range blocks {
		if blocks[idx].ID == id {
			var target int
			if up {
				if idx == 0 {
					return deepCloneDocBlocks(blocks)
				}
				target = idx - 1
			} else {
				if idx+1 >= len(blocks) {
					return deepCloneDocBlocks(blocks)
				}
				target = idx + 1
			}
			next := deepCloneDocBlocks(blocks)
			next[idx], next[target] = next[target], next[idx]
			return next
		}
	}
	out := make([]protocol.DocBlock, len(blocks))
	for i := range blocks {
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := MoveBlockByID(*next.Children, id, up)
			next.Children = &kids
		}
		out[i] = next
	}
	return out
}

// DuplicateBlockByID inserts a deep clone (with fresh IDs) immediately after the block matching id.
func duplicateBlockByID(blocks []protocol.DocBlock, id string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	for i := range blocks {
		if blocks[i].ID == id {
			out = append(out, deepCloneDocBlock(blocks[i]))
			out = append(out, CloneBlockWithFreshIDs(blocks[i]))
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := duplicateBlockByID(*next.Children, id)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// FindAndRemoveBlock removes targetID from the tree and returns both the remaining tree and the removed block.
func findAndRemoveBlock(blocks []protocol.DocBlock, targetID string) findRemoved {
	var removed *protocol.DocBlock
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		if blocks[i].ID == targetID {
			cp := deepCloneDocBlock(blocks[i])
			removed = &cp
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if removed == nil && next.Children != nil {
			childRes := findAndRemoveBlock(*next.Children, targetID)
			if childRes.Removed != nil {
				removed = childRes.Removed
				kids := childRes.Blocks
				next.Children = &kids
			}
		}
		out = append(out, next)
	}
	return findRemoved{Blocks: out, Removed: removed}
}

// PruneEmptyColumnsContainers removes any Columns container whose Column children are all empty.
func pruneEmptyColumnsContainersImpl(blocks []protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		if b.Kind.Type == protocol.BlockKindTypeColumns && columnsContainerEmpty(b) {
			continue
		}
		next := deepCloneDocBlock(*b)
		if next.Children != nil {
			kids := PruneEmptyColumnsContainers(*next.Children)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

func columnsContainerEmpty(b *protocol.DocBlock) bool {
	if b.Children == nil {
		return true
	}
	for _, c := range *b.Children {
		if c.Kind.Type == protocol.BlockKindTypeColumn && c.Children != nil && len(*c.Children) > 0 {
			return false
		}
	}
	return true
}

// IndentBlock (Tab): id becomes the last child of the sibling right before it (expanding it if folded).
func indentBlockImpl(blocks []protocol.DocBlock, id string) ([]protocol.DocBlock, bool) {
	parent := findParent(blocks, id, nil)
	siblings := blocks
	if parent != nil && parent.Children != nil {
		siblings = *parent.Children
	}
	idx := -1
	for i := range siblings {
		if siblings[i].ID == id {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return nil, false
	}
	prev := &siblings[idx-1]
	moved := deepCloneDocBlock(siblings[idx])
	if moved.Kind.Type == protocol.BlockKindTypeColumn || !canHoldIndentedChild(prev) {
		return nil, false
	}
	prevID := prev.ID
	without := DeleteBlockByID(blocks, id)
	updated := ReplaceBlockByID(without, prevID, func(p *protocol.DocBlock) protocol.DocBlock {
		next := deepCloneDocBlock(*p)
		next.Collapsed = nil
		var ch []protocol.DocBlock
		if next.Children != nil {
			ch = append(ch, *next.Children...)
		}
		ch = append(ch, deepCloneDocBlock(moved))
		next.Children = &ch
		return next
	})
	return updated, true
}

// OutdentBlock (Shift-Tab): id leaves its parent and lands immediately after it.
func outdentBlockImpl(blocks []protocol.DocBlock, id string) ([]protocol.DocBlock, bool) {
	parent := findParent(blocks, id, nil)
	if parent == nil {
		return nil, false
	}
	if parent.Kind.Type == protocol.BlockKindTypeColumn || parent.Kind.Type == protocol.BlockKindTypeColumns {
		return nil, false
	}
	parentID := parent.ID
	found := FindBlock(blocks, id)
	if found == nil {
		return nil, false
	}
	moved := deepCloneDocBlock(*found)
	without := DeleteBlockByID(blocks, id)
	return InsertBlockAfter(without, &parentID, moved), true
}

// SplitListItem handles Enter in a list item (bulleted, numbered, todo).
func splitListItemImpl(blocks []protocol.DocBlock, id, beforeText, afterText string, newID *string) (*BlocksWithFocus, bool) {
	found := FindBlock(blocks, id)
	if found == nil || !isListItem(found) {
		return nil, false
	}
	item := deepCloneDocBlock(*found)
	parent := findParent(blocks, id, nil)
	action := listItemEnter(beforeText == "" && afterText == "", parent != nil && isListItem(parent))
	if action == listEnterOutdent {
		if outdented, ok := OutdentBlock(blocks, id); ok {
			return &BlocksWithFocus{
				Blocks: outdented,
				Focus: BlockFocus{
					BlockID: id,
					Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
				},
			}, true
		}
	}
	if action != listEnterSplit {
		prose := protocol.DocBlock{
			ID:       id,
			Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
			Children: item.Children,
		}
		return &BlocksWithFocus{
			Blocks: ReplaceBlockByID(blocks, id, func(_ *protocol.DocBlock) protocol.DocBlock {
				return deepCloneDocBlock(prose)
			}),
			Focus: BlockFocus{
				BlockID: id,
				Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
			},
		}, true
	}
	kept := ReplaceBlockByID(blocks, id, func(b *protocol.DocBlock) protocol.DocBlock {
		updated := deepCloneDocBlock(*b)
		if isListItem(&updated) {
			setTextHolderText(&updated, beforeText)
		}
		return updated
	})
	nextID := NextBlockID("b")
	if newID != nil && *newID != "" {
		nextID = *newID
	}
	var nextKind protocol.BlockKind
	switch item.Kind.Type {
	case protocol.BlockKindTypeTodo:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: afterText}}
	case protocol.BlockKindTypeNumbered:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: afterText}}
	default:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: afterText}}
	}
	next := protocol.DocBlock{
		ID:   nextID,
		Kind: nextKind,
	}
	return &BlocksWithFocus{
		Blocks: InsertBlockAfter(kept, &id, next),
		Focus: BlockFocus{
			BlockID: nextID,
			Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
		},
	}, true
}

package note

import (
	"bytes"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type indexedBlockLoc struct {
	block        *protocol.DocBlock
	parentID     *string
	afterBlockID *string
}

func indexBlocksForDiff(blocks []protocol.DocBlock) (map[string]indexedBlockLoc, []string) {
	m := make(map[string]indexedBlockLoc, len(blocks))
	var order []string
	var walk func(list []protocol.DocBlock, parentID *string)
	walk = func(list []protocol.DocBlock, parentID *string) {
		var prevID *string
		for i := range list {
			b := &list[i]
			m[b.ID] = indexedBlockLoc{
				block:        b,
				parentID:     cloneStringPtr(parentID),
				afterBlockID: cloneStringPtr(prevID),
			}
			order = append(order, b.ID)
			id := b.ID
			prevID = &id
			if b.Children != nil {
				walk(*b.Children, &id)
			}
		}
	}
	walk(blocks, nil)
	return m, order
}

func stripChildrenForCompare(block protocol.DocBlock) protocol.DocBlock {
	cp := deepCloneDocBlock(block)
	cp.Children = nil
	return cp
}

// WithPrimaryText returns a detached copy, preserving children and block metadata.
func withPrimaryTextImpl(block protocol.DocBlock, text string) protocol.DocBlock {
	cp := deepCloneDocBlock(block)
	if slot := cp.Kind.PrimaryTextPtr(); slot != nil {
		*slot = text
	}
	return cp
}

func docBlocksEqualJSON(a, b protocol.DocBlock) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}

func optStringEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func computeUnicodeTextDiff(blockID, prevText, nextText string) *protocol.DocMutationOp {
	if prevText == nextText {
		return nil
	}
	prevRunes := []rune(prevText)
	nextRunes := []rune(nextText)
	prefix := 0
	for prefix < len(prevRunes) && prefix < len(nextRunes) && prevRunes[prefix] == nextRunes[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(prevRunes)-prefix &&
		suffix < len(nextRunes)-prefix &&
		prevRunes[len(prevRunes)-1-suffix] == nextRunes[len(nextRunes)-1-suffix] {
		suffix++
	}
	deleteCount := uint32(len(prevRunes) - prefix - suffix)
	insert := string(nextRunes[prefix : len(nextRunes)-suffix])
	return &protocol.DocMutationOp{
		Op: protocol.DocMutationOpTextDiff,
		TextDiff: &protocol.DocMutationTextDiff{
			BlockId:     blockID,
			Offset:      uint32(prefix),
			DeleteCount: deleteCount,
			Insert:      insert,
		},
	}
}

// ComputeDocMutationOps computes minimal DocMutationOps turning prevBlocks into nextBlocks.
func computeDocMutationOpsImpl(prevBlocks, nextBlocks []protocol.DocBlock) []protocol.DocMutationOp {
	prevMap, prevOrder := indexBlocksForDiff(prevBlocks)
	nextMap, nextOrder := indexBlocksForDiff(nextBlocks)
	ops := make([]protocol.DocMutationOp, 0)

	for _, prevID := range prevOrder {
		if _, exists := nextMap[prevID]; !exists {
			loc := prevMap[prevID]
			if loc.parentID == nil {
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpDeleteBlock,
					DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: prevID},
				})
			} else if _, parentStillExists := nextMap[*loc.parentID]; parentStillExists {
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpDeleteBlock,
					DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: prevID},
				})
			}
		}
	}

	for _, nextID := range nextOrder {
		nextLoc := nextMap[nextID]
		prevLoc, existed := prevMap[nextID]
		if !existed {
			if nextLoc.parentID != nil {
				if _, parentExisted := prevMap[*nextLoc.parentID]; !parentExisted {
					continue
				}
			}
			ops = append(ops, protocol.DocMutationOp{
				Op: protocol.DocMutationOpInsertBlock,
				InsertBlock: &protocol.DocMutationInsertBlock{
					Block:        deepCloneDocBlock(*nextLoc.block),
					ParentId:     cloneStringPtr(nextLoc.parentID),
					AfterBlockId: cloneStringPtr(nextLoc.afterBlockID),
				},
			})
			continue
		}

		if !optStringEqual(prevLoc.parentID, nextLoc.parentID) || !optStringEqual(prevLoc.afterBlockID, nextLoc.afterBlockID) {
			ops = append(ops, protocol.DocMutationOp{
				Op: protocol.DocMutationOpMoveBlock,
				MoveBlock: &protocol.DocMutationMoveBlock{
					BlockId:      nextID,
					ParentId:     cloneStringPtr(nextLoc.parentID),
					AfterBlockId: cloneStringPtr(nextLoc.afterBlockID),
				},
			})
		}

		prevStripped := stripChildrenForCompare(*prevLoc.block)
		nextStripped := stripChildrenForCompare(*nextLoc.block)
		if !docBlocksEqualJSON(prevStripped, nextStripped) {
			sameTag := prevLoc.block.Kind.Type == nextLoc.block.Kind.Type
			prevT, prevHasText := prevLoc.block.Kind.PrimaryText()
			nextT, nextHasText := nextLoc.block.Kind.PrimaryText()
			if sameTag && prevHasText && nextHasText &&
				docBlocksEqualJSON(
					stripChildrenForCompare(WithPrimaryText(*prevLoc.block, "")),
					stripChildrenForCompare(WithPrimaryText(*nextLoc.block, "")),
				) {
				if diff := computeUnicodeTextDiff(nextID, prevT, nextT); diff != nil {
					ops = append(ops, *diff)
				}
			} else {
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpUpdateBlock,
					UpdateBlock: &protocol.DocMutationUpdateBlock{Block: deepCloneDocBlock(*nextLoc.block)},
				})
			}
		}
	}

	return ops
}

// ApplyDocMutationOps applies a sequence of DocMutationOps to blocks.
func applyDocMutationOpsImpl(blocks []protocol.DocBlock, ops []protocol.DocMutationOp) []protocol.DocBlock {
	cur := deepCloneDocBlocks(blocks)
	for _, op := range ops {
		switch op.Op {
		case protocol.DocMutationOpInsertBlock:
			if op.InsertBlock == nil {
				continue
			}
			ins := op.InsertBlock
			cleaned := findAndRemoveBlock(cur, ins.Block.ID).Blocks
			if ins.ParentId != nil {
				cur = ReplaceBlockByID(cleaned, *ins.ParentId, func(parent *protocol.DocBlock) protocol.DocBlock {
					return insertChildIntoParent(parent, ins.Block, ins.AfterBlockId)
				})
			} else if ins.AfterBlockId != nil {
				cur = InsertBlockAfter(cleaned, ins.AfterBlockId, ins.Block)
			} else {
				prefixed := make([]protocol.DocBlock, 0, len(cleaned)+1)
				prefixed = append(prefixed, deepCloneDocBlock(ins.Block))
				prefixed = append(prefixed, cleaned...)
				cur = prefixed
			}

		case protocol.DocMutationOpUpdateBlock:
			if op.UpdateBlock == nil {
				continue
			}
			upd := op.UpdateBlock.Block
			cur = ReplaceBlockByID(cur, upd.ID, func(_ *protocol.DocBlock) protocol.DocBlock {
				return deepCloneDocBlock(upd)
			})

		case protocol.DocMutationOpMoveBlock:
			if op.MoveBlock == nil {
				continue
			}
			mv := op.MoveBlock
			removed := findAndRemoveBlock(cur, mv.BlockId)
			if removed.Removed != nil {
				cur = ApplyDocMutationOps(removed.Blocks, []protocol.DocMutationOp{{
					Op: protocol.DocMutationOpInsertBlock,
					InsertBlock: &protocol.DocMutationInsertBlock{
						Block:        *removed.Removed,
						ParentId:     cloneStringPtr(mv.ParentId),
						AfterBlockId: cloneStringPtr(mv.AfterBlockId),
					},
				}})
			}

		case protocol.DocMutationOpDeleteBlock:
			if op.DeleteBlock == nil {
				continue
			}
			cur = DeleteBlockByID(cur, op.DeleteBlock.BlockId)

		case protocol.DocMutationOpTextDiff:
			if op.TextDiff == nil {
				continue
			}
			td := op.TextDiff
			cur = ReplaceBlockByID(cur, td.BlockId, func(b *protocol.DocBlock) protocol.DocBlock {
				curText, ok := b.Kind.PrimaryText()
				if !ok {
					return deepCloneDocBlock(*b)
				}
				runes := []rune(curText)
				start := min(int(td.Offset), len(runes))
				end := min(start+int(td.DeleteCount), len(runes))
				var sb strings.Builder
				sb.Grow(len(curText) + len(td.Insert))
				sb.WriteString(string(runes[:start]))
				sb.WriteString(td.Insert)
				sb.WriteString(string(runes[end:]))
				return WithPrimaryText(*b, sb.String())
			})
		}
	}
	return cur
}

// FilterSlashCommandIndices filters slash command candidate field slices using matcher(field, loweredQuery),
// returning matching 0-based indices.
func filterSlashCommandIndices(candidates [][]string, query string, matcher func(field, query string) bool) []uint32 {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		out := make([]uint32, len(candidates))
		for i := range candidates {
			out[i] = uint32(i)
		}
		return out
	}
	var out []uint32
	for i, fields := range candidates {
		for _, field := range fields {
			if field != "" && matcher(field, q) {
				out = append(out, uint32(i))
				break
			}
		}
	}
	return out
}

func insertChildIntoParent(parent *protocol.DocBlock, blk protocol.DocBlock, afterID *string) protocol.DocBlock {
	updated := deepCloneDocBlock(*parent)
	var children []protocol.DocBlock
	if updated.Children != nil {
		children = append(children, *updated.Children...)
	}
	if afterID == nil {
		rebuilt := make([]protocol.DocBlock, 0, len(children)+1)
		rebuilt = append(rebuilt, deepCloneDocBlock(blk))
		rebuilt = append(rebuilt, children...)
		updated.Children = &rebuilt
		return updated
	}
	pos := -1
	for i := range children {
		if children[i].ID == *afterID {
			pos = i
			break
		}
	}
	if pos < 0 {
		children = append(children, deepCloneDocBlock(blk))
		updated.Children = &children
		return updated
	}
	rebuilt := make([]protocol.DocBlock, 0, len(children)+1)
	rebuilt = append(rebuilt, children[:pos+1]...)
	rebuilt = append(rebuilt, deepCloneDocBlock(blk))
	rebuilt = append(rebuilt, children[pos+1:]...)
	updated.Children = &rebuilt
	return updated
}

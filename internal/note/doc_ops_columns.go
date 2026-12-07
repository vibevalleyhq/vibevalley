package note

import (
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func columnsOf(block *protocol.DocBlock) []protocol.DocBlock {
	if block == nil || block.Children == nil {
		return nil
	}
	var cols []protocol.DocBlock
	for _, c := range *block.Children {
		if c.Kind.Type == protocol.BlockKindTypeColumn {
			cols = append(cols, deepCloneDocBlock(c))
		}
	}
	return cols
}

func withColumns(block *protocol.DocBlock, cols []protocol.DocBlock) protocol.DocBlock {
	next := deepCloneDocBlock(*block)
	cp := deepCloneDocBlocks(cols)
	next.Children = &cp
	return next
}

func setColumnRatio(column protocol.DocBlock, ratio *float64) protocol.DocBlock {
	next := deepCloneDocBlock(column)
	if next.Kind.Type == protocol.BlockKindTypeColumn {
		if next.Kind.Column == nil {
			next.Kind.Column = &protocol.BlockColumn{}
		}
		if ratio != nil {
			v := protocol.JsNumber(*ratio)
			next.Kind.Column.WidthRatio = &v
		} else {
			next.Kind.Column.WidthRatio = nil
		}
	}
	return next
}

// SetColumnsCount adjusts a Columns container to have between 2 and 4 columns, merging overflow
// children into the last retained column when shrinking.
func SetColumnsCount(block *protocol.DocBlock, count int) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	target := count
	if target < 2 {
		target = 2
	} else if target > 4 {
		target = 4
	}
	cols := columnsOf(block)
	for len(cols) < target {
		cols = append(cols, MakeColumn(nil, nil))
	}
	if len(cols) > target {
		trimmed := deepCloneDocBlocks(cols[:target])
		var overflow []protocol.DocBlock
		for _, c := range cols[target:] {
			if c.Children != nil {
				overflow = append(overflow, deepCloneDocBlocks(*c.Children)...)
			}
		}
		if len(overflow) > 0 && len(trimmed) > 0 {
			last := &trimmed[len(trimmed)-1]
			var ch []protocol.DocBlock
			if last.Children != nil {
				ch = append(ch, *last.Children...)
			}
			ch = append(ch, overflow...)
			last.Children = &ch
		}
		return withColumns(block, trimmed)
	}
	return withColumns(block, cols)
}

// InsertColumnAt inserts a new Column into block at index (no-op when already at 4 columns).
func InsertColumnAt(block *protocol.DocBlock, index int) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	if len(cols) >= 4 {
		return deepCloneDocBlock(*block)
	}
	pos := index
	if pos < 0 {
		pos = 0
	} else if pos > len(cols) {
		pos = len(cols)
	}
	nextCols := make([]protocol.DocBlock, 0, len(cols)+1)
	nextCols = append(nextCols, cols[:pos]...)
	nextCols = append(nextCols, MakeColumn(nil, nil))
	nextCols = append(nextCols, cols[pos:]...)
	return withColumns(block, nextCols)
}

// RemoveColumnAt removes colIndex from columnsBlockID; dissolves the Columns container when <= 2 columns remain.
func RemoveColumnAt(blocks []protocol.DocBlock, columnsBlockID string, colIndex int) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		if b.ID == columnsBlockID && b.Kind.Type == protocol.BlockKindTypeColumns {
			cols := columnsOf(b)
			if colIndex < 0 || colIndex >= len(cols) {
				out = append(out, deepCloneDocBlock(*b))
				continue
			}
			if len(cols) <= 2 {
				for _, c := range cols {
					if c.Children != nil {
						out = append(out, deepCloneDocBlocks(*c.Children)...)
					}
				}
				continue
			}
			var removed []protocol.DocBlock
			if cols[colIndex].Children != nil {
				removed = deepCloneDocBlocks(*cols[colIndex].Children)
			}
			nextCols := make([]protocol.DocBlock, 0, len(cols)-1)
			for idx, c := range cols {
				if idx != colIndex {
					nextCols = append(nextCols, c)
				}
			}
			mergeIdx := colIndex
			if mergeIdx >= len(nextCols) {
				mergeIdx = len(nextCols) - 1
			}
			if len(removed) > 0 && mergeIdx >= 0 && mergeIdx < len(nextCols) {
				target := &nextCols[mergeIdx]
				var ch []protocol.DocBlock
				if target.Children != nil {
					ch = append(ch, *target.Children...)
				}
				ch = append(ch, removed...)
				target.Children = &ch
			}
			out = append(out, withColumns(b, nextCols))
			continue
		}
		next := deepCloneDocBlock(*b)
		if next.Children != nil {
			kids := RemoveColumnAt(*next.Children, columnsBlockID, colIndex)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// SetColumnsRatioPreset assigns explicit width ratios from ratios (defaulting to 1.0) across columns.
func SetColumnsRatioPreset(block *protocol.DocBlock, ratios []float64) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	nextCols := make([]protocol.DocBlock, len(cols))
	for i, c := range cols {
		r := 1.0
		if i < len(ratios) {
			r = ratios[i]
		}
		nextCols[i] = setColumnRatio(c, &r)
	}
	return withColumns(block, nextCols)
}

// ResetColumnsRatio clears explicit widthRatio overrides on every column in block.
func ResetColumnsRatio(block *protocol.DocBlock) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	nextCols := make([]protocol.DocBlock, len(cols))
	for i, c := range cols {
		nextCols[i] = setColumnRatio(c, nil)
	}
	return withColumns(block, nextCols)
}

// UpdateColumnWidthRatios updates positive finite ratios (rounded to 2 decimal places) on block's columns.
func UpdateColumnWidthRatios(block *protocol.DocBlock, ratios []float64) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	nextCols := make([]protocol.DocBlock, len(cols))
	for i, c := range cols {
		if i < len(ratios) && !math.IsNaN(ratios[i]) && !math.IsInf(ratios[i], 0) && ratios[i] > 0 {
			r := math.Round(ratios[i]*100.0) / 100.0
			nextCols[i] = setColumnRatio(c, &r)
		} else {
			nextCols[i] = c
		}
	}
	return withColumns(block, nextCols)
}

// UnstackColumnsByID dissolves a Columns block into its flattened children in place.
func UnstackColumnsByID(blocks []protocol.DocBlock, columnsBlockID string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		if b.ID == columnsBlockID && b.Kind.Type == protocol.BlockKindTypeColumns {
			for _, c := range columnsOf(b) {
				if c.Children != nil {
					out = append(out, deepCloneDocBlocks(*c.Children)...)
				}
			}
			continue
		}
		next := deepCloneDocBlock(*b)
		if next.Children != nil {
			kids := UnstackColumnsByID(*next.Children, columnsBlockID)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

func isDescendantBlock(container *protocol.DocBlock, targetID string) bool {
	if container == nil || container.Children == nil {
		return false
	}
	return FindBlock(*container.Children, targetID) != nil
}

// MoveBlockToDropTarget moves draggedID onto target, synthesizing 2-column layouts on ColumnLeft/ColumnRight
// and preventing nested Columns containers.
func MoveBlockToDropTarget(blocks []protocol.DocBlock, draggedID string, target BlockDropTarget) []protocol.DocBlock {
	draggedRef := FindBlock(blocks, draggedID)
	if draggedRef == nil {
		return deepCloneDocBlocks(blocks)
	}
	dragged := deepCloneDocBlock(*draggedRef)

	switch target.Kind {
	case BlockDropTargetBefore, BlockDropTargetAfter:
		if draggedID == target.TargetID || isDescendantBlock(&dragged, target.TargetID) {
			return deepCloneDocBlocks(blocks)
		}
		res := FindAndRemoveBlock(blocks, draggedID)
		if res.Removed == nil {
			return deepCloneDocBlocks(blocks)
		}
		var inserted []protocol.DocBlock
		if target.Kind == BlockDropTargetBefore {
			inserted = InsertBlockBefore(res.Blocks, &target.TargetID, *res.Removed)
		} else {
			inserted = InsertBlockAfter(res.Blocks, &target.TargetID, *res.Removed)
		}
		return PruneEmptyColumnsContainers(inserted)

	case BlockDropTargetIntoColumn:
		if dragged.Kind.Type == protocol.BlockKindTypeColumns || dragged.Kind.Type == protocol.BlockKindTypeColumn {
			return deepCloneDocBlocks(blocks)
		}
		res := FindAndRemoveBlock(blocks, draggedID)
		if res.Removed == nil {
			return deepCloneDocBlocks(blocks)
		}
		moved := *res.Removed
		updated := ReplaceBlockByID(res.Blocks, target.TargetID, func(col *protocol.DocBlock) protocol.DocBlock {
			if col.Kind.Type != protocol.BlockKindTypeColumn {
				return deepCloneDocBlock(*col)
			}
			next := deepCloneDocBlock(*col)
			var ch []protocol.DocBlock
			if next.Children != nil {
				ch = append(ch, *next.Children...)
			}
			ch = append(ch, deepCloneDocBlock(moved))
			next.Children = &ch
			return next
		})
		return PruneEmptyColumnsContainers(updated)

	case BlockDropTargetColumnLeft, BlockDropTargetColumnRight:
		if dragged.Kind.Type == protocol.BlockKindTypeColumns || dragged.Kind.Type == protocol.BlockKindTypeColumn || draggedID == target.TargetID {
			return deepCloneDocBlocks(blocks)
		}
		targetBlock := FindBlock(blocks, target.TargetID)
		if targetBlock == nil || targetBlock.Kind.Type == protocol.BlockKindTypeColumns || targetBlock.Kind.Type == protocol.BlockKindTypeColumn {
			return deepCloneDocBlocks(blocks)
		}
		isLeft := target.Kind == BlockDropTargetColumnLeft
		hostCol := FindParent(blocks, target.TargetID, nil)
		if hostCol != nil && hostCol.Kind.Type != protocol.BlockKindTypeColumn {
			hostCol = nil
		}
		var hostCols *protocol.DocBlock
		if hostCol != nil {
			p := FindParent(blocks, hostCol.ID, nil)
			if p != nil && p.Kind.Type == protocol.BlockKindTypeColumns {
				hostCols = p
			}
		}
		if hostCol != nil && hostCols != nil {
			cols := columnsOf(hostCols)
			if len(cols) >= 4 {
				return deepCloneDocBlocks(blocks)
			}
			targetColIdx := 0
			for idx, c := range cols {
				if c.ID == hostCol.ID {
					targetColIdx = idx
					break
				}
			}
			insertColIdx := targetColIdx + 1
			if isLeft {
				insertColIdx = targetColIdx
			}
			colsID := hostCols.ID
			res := FindAndRemoveBlock(blocks, draggedID)
			if res.Removed == nil {
				return deepCloneDocBlocks(blocks)
			}
			moved := *res.Removed
			updated := ReplaceBlockByID(res.Blocks, colsID, func(cb *protocol.DocBlock) protocol.DocBlock {
				if cb.Kind.Type != protocol.BlockKindTypeColumns {
					return deepCloneDocBlock(*cb)
				}
				nextCols := columnsOf(cb)
				pos := insertColIdx
				if pos > len(nextCols) {
					pos = len(nextCols)
				}
				colID := NextBlockID("col")
				newCol := MakeColumn(&colID, []protocol.DocBlock{deepCloneDocBlock(moved)})
				rebuilt := make([]protocol.DocBlock, 0, len(nextCols)+1)
				rebuilt = append(rebuilt, nextCols[:pos]...)
				rebuilt = append(rebuilt, newCol)
				rebuilt = append(rebuilt, nextCols[pos:]...)
				return withColumns(cb, rebuilt)
			})
			return PruneEmptyColumnsContainers(updated)
		}

		res := FindAndRemoveBlock(blocks, draggedID)
		if res.Removed == nil {
			return deepCloneDocBlocks(blocks)
		}
		moved := *res.Removed
		synthesized := ReplaceBlockByID(res.Blocks, target.TargetID, func(tb *protocol.DocBlock) protocol.DocBlock {
			var left, right protocol.DocBlock
			if isLeft {
				left, right = deepCloneDocBlock(moved), deepCloneDocBlock(*tb)
			} else {
				left, right = deepCloneDocBlock(*tb), deepCloneDocBlock(moved)
			}
			leftColID := NextBlockID("col")
			rightColID := NextBlockID("col")
			cols := []protocol.DocBlock{
				MakeColumn(&leftColID, []protocol.DocBlock{left}),
				MakeColumn(&rightColID, []protocol.DocBlock{right}),
			}
			return protocol.DocBlock{
				ID:       NextBlockID("cols"),
				Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
				Children: &cols,
			}
		})
		return PruneEmptyColumnsContainers(synthesized)
	}
	return deepCloneDocBlocks(blocks)
}

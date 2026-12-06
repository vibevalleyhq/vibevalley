//! Multi-column layout and block drag-drop target transforms for Block Docs.

use vibevalley_protocol::{BlockKind, DocBlock, JsNumber};

use super::{
    find_and_remove_block, find_block, find_parent, insert_block_after, insert_block_before, make_column, next_block_id, prune_empty_columns_containers,
    replace_block_by_id,
};

/// Drag-drop destination for a dragged doc block.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum BlockDropTarget {
    Before(String),
    After(String),
    ColumnLeft(String),
    ColumnRight(String),
    IntoColumn(String),
}

fn columns_of(block: &DocBlock) -> Vec<DocBlock> {
    block
        .children
        .as_deref()
        .unwrap_or(&[])
        .iter()
        .filter(|c| matches!(c.kind, BlockKind::Column { .. }))
        .cloned()
        .collect()
}

fn with_columns(block: &DocBlock, cols: Vec<DocBlock>) -> DocBlock {
    let mut next = block.clone();
    next.children = Some(cols);
    next
}

fn set_column_ratio(column: &DocBlock, ratio: Option<f64>) -> DocBlock {
    let mut next = column.clone();
    if let BlockKind::Column { width_ratio } = &mut next.kind {
        *width_ratio = ratio.map(JsNumber::from);
    }
    next
}

pub fn set_columns_count(block: &DocBlock, count: usize) -> DocBlock {
    let target = count.clamp(2, 4);
    let mut cols = columns_of(block);
    while cols.len() < target {
        cols.push(make_column(None, None));
    }
    if cols.len() > target {
        let mut trimmed = cols[..target].to_vec();
        let overflow: Vec<DocBlock> = cols[target..].iter().flat_map(|c| c.children.clone().unwrap_or_default()).collect();
        if !overflow.is_empty()
            && let Some(last) = trimmed.last_mut()
        {
            let mut ch = last.children.take().unwrap_or_default();
            ch.extend(overflow);
            last.children = Some(ch);
        }
        return with_columns(block, trimmed);
    }
    with_columns(block, cols)
}

pub fn insert_column_at(block: &DocBlock, index: usize) -> DocBlock {
    let mut cols = columns_of(block);
    if cols.len() >= 4 {
        return block.clone();
    }
    let pos = index.min(cols.len());
    cols.insert(pos, make_column(None, None));
    with_columns(block, cols)
}

pub fn remove_column_at(blocks: &[DocBlock], columns_block_id: &str, col_index: usize) -> Vec<DocBlock> {
    let mut out = Vec::with_capacity(blocks.len());
    for b in blocks {
        if b.id == columns_block_id && matches!(b.kind, BlockKind::Columns) {
            let cols = columns_of(b);
            if col_index >= cols.len() {
                out.push(b.clone());
                continue;
            }
            if cols.len() <= 2 {
                out.extend(cols.into_iter().flat_map(|c| c.children.unwrap_or_default()));
                continue;
            }
            let removed = cols[col_index].children.clone().unwrap_or_default();
            let mut next_cols: Vec<DocBlock> = cols.into_iter().enumerate().filter(|(i, _)| *i != col_index).map(|(_, c)| c).collect();
            let merge_idx = col_index.min(next_cols.len() - 1);
            if !removed.is_empty()
                && let Some(target) = next_cols.get_mut(merge_idx)
            {
                let mut ch = target.children.take().unwrap_or_default();
                ch.extend(removed);
                target.children = Some(ch);
            }
            out.push(with_columns(b, next_cols));
            continue;
        }
        let mut next = b.clone();
        if let Some(children) = &next.children {
            next.children = Some(remove_column_at(children, columns_block_id, col_index));
        }
        out.push(next);
    }
    out
}

pub fn set_columns_ratio_preset(block: &DocBlock, ratios: &[f64]) -> DocBlock {
    let cols = columns_of(block)
        .into_iter()
        .enumerate()
        .map(|(i, c)| set_column_ratio(&c, Some(ratios.get(i).copied().unwrap_or(1.0))))
        .collect();
    with_columns(block, cols)
}

pub fn reset_columns_ratio(block: &DocBlock) -> DocBlock {
    let cols = columns_of(block).into_iter().map(|c| set_column_ratio(&c, None)).collect();
    with_columns(block, cols)
}

pub fn update_column_width_ratios(block: &DocBlock, ratios: &[f64]) -> DocBlock {
    let cols = columns_of(block)
        .into_iter()
        .enumerate()
        .map(|(i, c)| match ratios.get(i).copied() {
            Some(r) if r.is_finite() && r > 0.0 => set_column_ratio(&c, Some((r * 100.0).round() / 100.0)),
            _ => c,
        })
        .collect();
    with_columns(block, cols)
}

pub fn unstack_columns_by_id(blocks: &[DocBlock], columns_block_id: &str) -> Vec<DocBlock> {
    let mut out = Vec::with_capacity(blocks.len());
    for b in blocks {
        if b.id == columns_block_id && matches!(b.kind, BlockKind::Columns) {
            out.extend(columns_of(b).into_iter().flat_map(|c| c.children.unwrap_or_default()));
            continue;
        }
        let mut next = b.clone();
        if let Some(children) = &next.children {
            next.children = Some(unstack_columns_by_id(children, columns_block_id));
        }
        out.push(next);
    }
    out
}

fn is_descendant(container: &DocBlock, target_id: &str) -> bool {
    container.children.as_deref().is_some_and(|ch| find_block(ch, target_id).is_some())
}

/// Moves `dragged_id` onto `target`, creating 2-column layouts on `ColumnLeft`/`ColumnRight` and preventing nested `Columns`.
pub fn move_block_to_drop_target(blocks: &[DocBlock], dragged_id: &str, target: &BlockDropTarget) -> Vec<DocBlock> {
    let Some(dragged) = find_block(blocks, dragged_id).cloned() else {
        return blocks.to_vec();
    };

    match target {
        BlockDropTarget::Before(target_id) | BlockDropTarget::After(target_id) => {
            if dragged_id == target_id || is_descendant(&dragged, target_id) {
                return blocks.to_vec();
            }
            let res = find_and_remove_block(blocks, dragged_id);
            let Some(moved) = res.removed else {
                return blocks.to_vec();
            };
            let inserted = if matches!(target, BlockDropTarget::Before(_)) {
                insert_block_before(&res.blocks, Some(target_id), moved)
            } else {
                insert_block_after(&res.blocks, Some(target_id), moved)
            };
            prune_empty_columns_containers(&inserted)
        }
        BlockDropTarget::IntoColumn(column_id) => {
            if matches!(dragged.kind, BlockKind::Columns | BlockKind::Column { .. }) {
                return blocks.to_vec();
            }
            let res = find_and_remove_block(blocks, dragged_id);
            let Some(moved) = res.removed else {
                return blocks.to_vec();
            };
            let updated = replace_block_by_id(&res.blocks, column_id, &mut |col| {
                if matches!(col.kind, BlockKind::Column { .. }) {
                    let mut next = col.clone();
                    let mut ch = next.children.unwrap_or_default();
                    ch.push(moved.clone());
                    next.children = Some(ch);
                    next
                } else {
                    col.clone()
                }
            });
            prune_empty_columns_containers(&updated)
        }
        BlockDropTarget::ColumnLeft(target_id) | BlockDropTarget::ColumnRight(target_id) => {
            if matches!(dragged.kind, BlockKind::Columns | BlockKind::Column { .. }) || dragged_id == target_id {
                return blocks.to_vec();
            }
            let Some(target_block) = find_block(blocks, target_id) else {
                return blocks.to_vec();
            };
            if matches!(target_block.kind, BlockKind::Columns | BlockKind::Column { .. }) {
                return blocks.to_vec();
            }
            let is_left = matches!(target, BlockDropTarget::ColumnLeft(_));
            let host_col = find_parent(blocks, target_id, None).filter(|p| matches!(p.kind, BlockKind::Column { .. }));
            let host_cols = host_col
                .and_then(|c| find_parent(blocks, &c.id, None))
                .filter(|p| matches!(p.kind, BlockKind::Columns));
            if let (Some(col), Some(cols_block)) = (host_col, host_cols) {
                let cols = columns_of(cols_block);
                if cols.len() >= 4 {
                    return blocks.to_vec();
                }
                let target_col_idx = cols.iter().position(|c| c.id == col.id).unwrap_or(0);
                let insert_col_idx = if is_left { target_col_idx } else { target_col_idx + 1 };
                let cols_id = cols_block.id.clone();
                let res = find_and_remove_block(blocks, dragged_id);
                let Some(moved) = res.removed else {
                    return blocks.to_vec();
                };
                let updated = replace_block_by_id(&res.blocks, &cols_id, &mut |cb| {
                    if !matches!(cb.kind, BlockKind::Columns) {
                        return cb.clone();
                    }
                    let mut next_cols = columns_of(cb);
                    let pos = insert_col_idx.min(next_cols.len());
                    next_cols.insert(pos, make_column(Some(next_block_id("col")), Some(vec![moved.clone()])));
                    with_columns(cb, next_cols)
                });
                return prune_empty_columns_containers(&updated);
            }

            let res = find_and_remove_block(blocks, dragged_id);
            let Some(moved) = res.removed else {
                return blocks.to_vec();
            };
            let synthesized = replace_block_by_id(&res.blocks, target_id, &mut |tb| {
                let (left, right) = if is_left { (moved.clone(), tb.clone()) } else { (tb.clone(), moved.clone()) };
                DocBlock {
                    id: next_block_id("cols"),
                    kind: BlockKind::Columns,
                    collapsed: None,
                    children: Some(vec![
                        make_column(Some(next_block_id("col")), Some(vec![left])),
                        make_column(Some(next_block_id("col")), Some(vec![right])),
                    ]),
                }
            });
            prune_empty_columns_containers(&synthesized)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn prose(id: &str, text: &str) -> DocBlock {
        DocBlock {
            id: id.into(),
            kind: BlockKind::Prose { text: text.into() },
            collapsed: None,
            children: None,
        }
    }

    #[test]
    fn column_drop_synthesizes_two_column_row_and_dissolves_on_remove() {
        let blocks = vec![prose("a", "Left"), prose("b", "Right")];
        let cols = move_block_to_drop_target(&blocks, "a", &BlockDropTarget::ColumnLeft("b".into()));
        assert_eq!(cols.len(), 1);
        assert!(matches!(cols[0].kind, BlockKind::Columns));
        assert_eq!(columns_of(&cols[0]).len(), 2);

        let dissolved = remove_column_at(&cols, &cols[0].id, 0);
        assert_eq!(dissolved.len(), 2);
        assert_eq!(dissolved[0].id, "a");
        assert_eq!(dissolved[1].id, "b");
    }
}

//! CRDT mutation op diffing/application and slash-command matching for Block Docs.

use std::collections::HashMap;

use vibevalley_protocol::{DocBlock, DocMutationOp};

use super::{delete_block_by_id, find_and_remove_block, insert_block_after, replace_block_by_id};

struct IndexedLoc<'a> {
    block: &'a DocBlock,
    parent_id: Option<String>,
    after_block_id: Option<String>,
}

fn index_blocks(blocks: &[DocBlock]) -> (HashMap<String, IndexedLoc<'_>>, Vec<String>) {
    let mut map = HashMap::new();
    let mut order = Vec::new();
    fn walk<'a>(list: &'a [DocBlock], parent_id: Option<&str>, map: &mut HashMap<String, IndexedLoc<'a>>, order: &mut Vec<String>) {
        let mut prev_id: Option<String> = None;
        for b in list {
            map.insert(
                b.id.clone(),
                IndexedLoc {
                    block: b,
                    parent_id: parent_id.map(str::to_owned),
                    after_block_id: prev_id.clone(),
                },
            );
            order.push(b.id.clone());
            prev_id = Some(b.id.clone());
            if let Some(children) = &b.children {
                walk(children, Some(&b.id), map, order);
            }
        }
    }
    walk(blocks, None, &mut map, &mut order);
    (map, order)
}

fn strip_children_for_compare(block: &DocBlock) -> DocBlock {
    let mut copy = block.clone();
    copy.children = None;
    copy
}

fn with_primary_text(block: &DocBlock, text: &str) -> DocBlock {
    let mut copy = block.clone();
    if let Some(slot) = copy.kind.primary_text_mut() {
        *slot = text.to_owned();
    }
    copy
}

fn compute_unicode_text_diff(block_id: &str, prev_text: &str, next_text: &str) -> Option<DocMutationOp> {
    if prev_text == next_text {
        return None;
    }
    let prev_chars: Vec<char> = prev_text.chars().collect();
    let next_chars: Vec<char> = next_text.chars().collect();
    let mut prefix = 0usize;
    while prefix < prev_chars.len() && prefix < next_chars.len() && prev_chars[prefix] == next_chars[prefix] {
        prefix += 1;
    }
    let mut suffix = 0usize;
    while suffix < prev_chars.len() - prefix
        && suffix < next_chars.len() - prefix
        && prev_chars[prev_chars.len() - 1 - suffix] == next_chars[next_chars.len() - 1 - suffix]
    {
        suffix += 1;
    }
    let delete_count = (prev_chars.len() - prefix - suffix) as u32;
    let insert: String = next_chars[prefix..next_chars.len() - suffix].iter().collect();
    Some(DocMutationOp::TextDiff {
        block_id: block_id.to_owned(),
        offset: prefix as u32,
        delete_count,
        insert,
    })
}

/// Computes minimal `DocMutationOp`s turning `prev_blocks` into `next_blocks`.
pub fn compute_doc_mutation_ops(prev_blocks: &[DocBlock], next_blocks: &[DocBlock]) -> Vec<DocMutationOp> {
    let (prev_map, prev_order) = index_blocks(prev_blocks);
    let (next_map, next_order) = index_blocks(next_blocks);
    let mut ops = Vec::new();

    for prev_id in &prev_order {
        if !next_map.contains_key(prev_id) {
            let loc = &prev_map[prev_id];
            if loc.parent_id.as_ref().is_none_or(|pid| next_map.contains_key(pid)) {
                ops.push(DocMutationOp::DeleteBlock { block_id: prev_id.clone() });
            }
        }
    }

    for next_id in &next_order {
        let next_loc = &next_map[next_id];
        let Some(prev_loc) = prev_map.get(next_id) else {
            if next_loc.parent_id.as_ref().is_some_and(|pid| !prev_map.contains_key(pid)) {
                continue;
            }
            ops.push(DocMutationOp::InsertBlock {
                block: next_loc.block.clone(),
                parent_id: next_loc.parent_id.clone(),
                after_block_id: next_loc.after_block_id.clone(),
            });
            continue;
        };

        if prev_loc.parent_id != next_loc.parent_id || prev_loc.after_block_id != next_loc.after_block_id {
            ops.push(DocMutationOp::MoveBlock {
                block_id: next_id.clone(),
                parent_id: next_loc.parent_id.clone(),
                after_block_id: next_loc.after_block_id.clone(),
            });
        }

        let prev_stripped = strip_children_for_compare(prev_loc.block);
        let next_stripped = strip_children_for_compare(next_loc.block);
        if prev_stripped != next_stripped {
            let same_tag = std::mem::discriminant(&prev_loc.block.kind) == std::mem::discriminant(&next_loc.block.kind);
            if same_tag
                && let (Some(prev_t), Some(next_t)) = (prev_loc.block.kind.primary_text(), next_loc.block.kind.primary_text())
                && strip_children_for_compare(&with_primary_text(prev_loc.block, "")) == strip_children_for_compare(&with_primary_text(next_loc.block, ""))
            {
                if let Some(diff) = compute_unicode_text_diff(next_id, prev_t, next_t) {
                    ops.push(diff);
                }
            } else {
                ops.push(DocMutationOp::UpdateBlock { block: next_loc.block.clone() });
            }
        }
    }

    ops
}

/// Applies a sequence of `DocMutationOp`s to `blocks` (used by local undo/redo and previews).
pub fn apply_doc_mutation_ops(blocks: &[DocBlock], ops: &[DocMutationOp]) -> Vec<DocBlock> {
    let mut cur = blocks.to_vec();
    for op in ops {
        match op {
            DocMutationOp::InsertBlock {
                block,
                parent_id,
                after_block_id,
            } => {
                let cleaned = find_and_remove_block(&cur, &block.id).blocks;
                if let Some(pid) = parent_id {
                    cur = replace_block_by_id(&cleaned, pid, &mut |parent| {
                        let mut updated = parent.clone();
                        let mut children = updated.children.unwrap_or_default();
                        if let Some(after) = after_block_id {
                            let pos = children.iter().position(|b| b.id == *after);
                            match pos {
                                Some(idx) => children.insert(idx + 1, block.clone()),
                                None => children.push(block.clone()),
                            }
                        } else {
                            children.insert(0, block.clone());
                        }
                        updated.children = Some(children);
                        updated
                    });
                } else if let Some(after) = after_block_id {
                    cur = insert_block_after(&cleaned, Some(after), block.clone());
                } else {
                    let mut prefixed = Vec::with_capacity(cleaned.len() + 1);
                    prefixed.push(block.clone());
                    prefixed.extend(cleaned);
                    cur = prefixed;
                }
            }
            DocMutationOp::UpdateBlock { block } => {
                cur = replace_block_by_id(&cur, &block.id, &mut |_| block.clone());
            }
            DocMutationOp::MoveBlock {
                block_id,
                parent_id,
                after_block_id,
            } => {
                let removed = find_and_remove_block(&cur, block_id);
                if let Some(moved) = removed.removed {
                    cur = apply_doc_mutation_ops(
                        &removed.blocks,
                        &[DocMutationOp::InsertBlock {
                            block: moved,
                            parent_id: parent_id.clone(),
                            after_block_id: after_block_id.clone(),
                        }],
                    );
                }
            }
            DocMutationOp::DeleteBlock { block_id } => {
                cur = delete_block_by_id(&cur, block_id);
            }
            DocMutationOp::TextDiff {
                block_id,
                offset,
                delete_count,
                insert,
            } => {
                cur = replace_block_by_id(&cur, block_id, &mut |b| {
                    let Some(cur_text) = b.kind.primary_text() else {
                        return b.clone();
                    };
                    let chars: Vec<char> = cur_text.chars().collect();
                    let start = (*offset as usize).min(chars.len());
                    let end = (start + *delete_count as usize).min(chars.len());
                    let mut updated = String::with_capacity(cur_text.len() + insert.len());
                    updated.extend(&chars[..start]);
                    updated.push_str(insert);
                    updated.extend(&chars[end..]);
                    with_primary_text(b, &updated)
                });
            }
        }
    }
    cur
}

/// Filters slash command entries by case-insensitive substring or pinyin match, returning matching indices.
pub fn filter_slash_command_indices(candidates: &[Vec<String>], query: &str, matcher: impl Fn(&str, &str) -> bool) -> Vec<u32> {
    let q = query.trim().to_lowercase();
    if q.is_empty() {
        return (0..candidates.len() as u32).collect();
    }
    candidates
        .iter()
        .enumerate()
        .filter(|(_, fields)| fields.iter().any(|field| !field.is_empty() && matcher(field, &q)))
        .map(|(i, _)| i as u32)
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use vibevalley_protocol::BlockKind;

    fn prose(id: &str, text: &str) -> DocBlock {
        DocBlock {
            id: id.into(),
            kind: BlockKind::Prose { text: text.into() },
            collapsed: None,
            children: None,
        }
    }

    #[test]
    fn mutation_ops_roundtrip_text_diff_and_structural_moves() {
        let prev = vec![prose("a", "Hello world"), prose("b", "Keep")];
        let next = vec![prose("b", "Keep"), prose("a", "Hello Rust world"), prose("c", "New")];
        let ops = compute_doc_mutation_ops(&prev, &next);
        assert!(ops.iter().any(|o| matches!(o, DocMutationOp::TextDiff { block_id, .. } if block_id == "a")));
        assert_eq!(apply_doc_mutation_ops(&prev, &ops), next);

        let undo_ops = compute_doc_mutation_ops(&next, &prev);
        assert_eq!(apply_doc_mutation_ops(&next, &undo_ops), prev);
    }
}

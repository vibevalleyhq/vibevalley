//! Block tree primitives, cloning, insertion, search, indent/outdent, and list splitting.

use std::sync::atomic::{AtomicU64, Ordering};

use vibevalley_protocol::{BlockKind, DocBlock, JsNumber};

use crate::edit_rules::{ListEnter, TextBlock, list_item_enter};

static NEXT_BLOCK_SEQ: AtomicU64 = AtomicU64::new(1);

/// Generates a unique process-local block ID with the given prefix.
pub fn next_block_id(prefix: &str) -> String {
    let n = NEXT_BLOCK_SEQ.fetch_add(1, Ordering::Relaxed);
    format!("{prefix}_{n}")
}

/// Converts a UTF-16 code-unit offset (clamped to `s`) into a valid UTF-8 byte boundary.
pub fn utf16_to_byte(s: &str, utf16_offset: usize) -> usize {
    let mut acc = 0usize;
    for (byte_idx, ch) in s.char_indices() {
        if acc >= utf16_offset {
            return byte_idx;
        }
        acc += ch.len_utf16();
    }
    s.len()
}

/// Converts a UTF-8 byte index in `s` into its UTF-16 code-unit offset.
pub fn byte_to_utf16(s: &str, byte_idx: usize) -> usize {
    let clamped = byte_idx.min(s.len());
    s[..clamped].encode_utf16().count()
}

/// Focus target returned by block split/merge mutations.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum FocusCaret {
    Start,
    End,
    Offset(u32),
}

/// Focus target identifying which block and caret position to focus after a tree edit.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BlockFocus {
    pub block_id: String,
    pub caret: Option<FocusCaret>,
}

/// Result of a tree mutation that produces both updated blocks and a focus target.
#[derive(Debug, Clone, PartialEq)]
pub struct BlocksWithFocus {
    pub blocks: Vec<DocBlock>,
    pub focus: BlockFocus,
}

/// Result of `find_and_remove_block`.
#[derive(Debug, Clone, PartialEq)]
pub struct FindRemoved {
    pub blocks: Vec<DocBlock>,
    pub removed: Option<DocBlock>,
}

/// One Table-of-Contents entry extracted from doc headings.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TocEntry {
    pub block_id: String,
    pub level: u8,
    pub text: String,
}

/// Aggregate block/word/slide counts for a doc.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct DocStats {
    pub block_count: u32,
    pub word_count: u32,
    pub slide_count: u32,
}

/// Result of `detect_slash_trigger` (UTF-16 `trigger_index`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SlashTrigger {
    pub query: String,
    pub trigger_index: u32,
}

/// Result of `replace_block_with_many`.
#[derive(Debug, Clone, PartialEq)]
pub struct ReplaceManyResult {
    pub blocks: Vec<DocBlock>,
    pub focus_block_id: Option<String>,
}

pub fn make_column(id: Option<String>, children: Option<Vec<DocBlock>>) -> DocBlock {
    let child_blocks = match children {
        Some(c) if !c.is_empty() => c,
        _ => vec![DocBlock {
            id: next_block_id("b"),
            kind: BlockKind::Prose { text: String::new() },
            collapsed: None,
            children: None,
        }],
    };
    DocBlock {
        id: id.unwrap_or_else(|| next_block_id("col")),
        kind: BlockKind::Column {
            width_ratio: Some(JsNumber::from(1.0)),
        },
        collapsed: None,
        children: Some(child_blocks),
    }
}

pub fn is_list_item(block: &DocBlock) -> bool {
    matches!(block.kind, BlockKind::Bulleted { .. } | BlockKind::Numbered { .. } | BlockKind::Todo { .. })
}

pub(super) fn can_hold_indented_child(block: &DocBlock) -> bool {
    !matches!(block.kind, BlockKind::Columns | BlockKind::Column { .. })
}

pub(super) fn text_block_kind(block: &DocBlock) -> TextBlock {
    match block.kind {
        BlockKind::Prose { .. } => TextBlock::Prose,
        BlockKind::Heading { .. } => TextBlock::Heading,
        BlockKind::Todo { .. } => TextBlock::Todo,
        BlockKind::Quote { .. } => TextBlock::Quote,
        BlockKind::Bulleted { .. } => TextBlock::Bulleted,
        BlockKind::Numbered { .. } => TextBlock::Numbered,
        _ => TextBlock::Other,
    }
}

pub(super) fn text_holder_text(block: &DocBlock) -> Option<&str> {
    match &block.kind {
        BlockKind::Prose { text }
        | BlockKind::Heading { text, .. }
        | BlockKind::Todo { text, .. }
        | BlockKind::Quote { text, .. }
        | BlockKind::Bulleted { text }
        | BlockKind::Numbered { text } => Some(text.as_str()),
        _ => None,
    }
}

pub(super) fn set_text_holder_text(block: &mut DocBlock, new_text: String) {
    match &mut block.kind {
        BlockKind::Prose { text }
        | BlockKind::Heading { text, .. }
        | BlockKind::Todo { text, .. }
        | BlockKind::Quote { text, .. }
        | BlockKind::Bulleted { text }
        | BlockKind::Numbered { text } => *text = new_text,
        _ => {}
    }
}

/// Deep-clones a block tree assigning fresh unique IDs to every node.
pub fn clone_block_with_fresh_ids(block: &DocBlock) -> DocBlock {
    let mut cloned = block.clone();
    cloned.id = next_block_id("b");
    if let Some(children) = &block.children {
        cloned.children = Some(children.iter().map(clone_block_with_fresh_ids).collect());
    }
    cloned
}

/// Inserts `new_block` immediately after `after_id` (or appends at root if absent/not found).
pub fn insert_block_after(blocks: &[DocBlock], after_id: Option<&str>, new_block: DocBlock) -> Vec<DocBlock> {
    let Some(target) = after_id else {
        let mut out = blocks.to_vec();
        out.push(new_block);
        return out;
    };
    let (mut out, inserted) = insert_block_after_rec(blocks, target, &new_block);
    if !inserted {
        out.push(new_block);
    }
    out
}

fn insert_block_after_rec(blocks: &[DocBlock], after_id: &str, new_block: &DocBlock) -> (Vec<DocBlock>, bool) {
    let mut inserted = false;
    let mut out = Vec::with_capacity(blocks.len() + 1);
    for b in blocks {
        let mut next = b.clone();
        if !inserted
            && let Some(children) = &b.children
            && !children.is_empty()
        {
            let (child_out, child_inserted) = insert_block_after_rec(children, after_id, new_block);
            if child_inserted {
                inserted = true;
                next.children = Some(child_out);
            }
        }
        out.push(next);
        if !inserted && b.id == after_id {
            out.push(new_block.clone());
            inserted = true;
        }
    }
    (out, inserted)
}

/// Inserts `new_block` immediately before `before_id` (or prepends at root if absent/not found).
pub fn insert_block_before(blocks: &[DocBlock], before_id: Option<&str>, new_block: DocBlock) -> Vec<DocBlock> {
    let Some(target) = before_id else {
        let mut out = Vec::with_capacity(blocks.len() + 1);
        out.push(new_block);
        out.extend(blocks.iter().cloned());
        return out;
    };
    let (out, inserted) = insert_block_before_rec(blocks, target, &new_block);
    if inserted {
        out
    } else {
        let mut prefixed = Vec::with_capacity(out.len() + 1);
        prefixed.push(new_block);
        prefixed.extend(out);
        prefixed
    }
}

fn insert_block_before_rec(blocks: &[DocBlock], before_id: &str, new_block: &DocBlock) -> (Vec<DocBlock>, bool) {
    let mut inserted = false;
    let mut out = Vec::with_capacity(blocks.len() + 1);
    for b in blocks {
        if !inserted && b.id == before_id {
            out.push(new_block.clone());
            inserted = true;
        }
        let mut next = b.clone();
        if !inserted
            && let Some(children) = &b.children
            && !children.is_empty()
        {
            let (child_out, child_inserted) = insert_block_before_rec(children, before_id, new_block);
            if child_inserted {
                inserted = true;
                next.children = Some(child_out);
            }
        }
        out.push(next);
    }
    (out, inserted)
}

pub fn find_block<'a>(blocks: &'a [DocBlock], id: &str) -> Option<&'a DocBlock> {
    for b in blocks {
        if b.id == id {
            return Some(b);
        }
        if let Some(children) = &b.children
            && let Some(found) = find_block(children, id)
        {
            return Some(found);
        }
    }
    None
}

pub fn find_parent<'a>(blocks: &'a [DocBlock], id: &str, parent: Option<&'a DocBlock>) -> Option<&'a DocBlock> {
    for b in blocks {
        if b.id == id {
            return parent;
        }
        if let Some(children) = &b.children
            && let Some(found) = find_parent(children, id, Some(b))
        {
            return Some(found);
        }
    }
    None
}

pub fn replace_block_by_id<F>(blocks: &[DocBlock], id: &str, updater: &mut F) -> Vec<DocBlock>
where
    F: FnMut(&DocBlock) -> DocBlock,
{
    blocks
        .iter()
        .map(|b| {
            if b.id == id {
                return updater(b);
            }
            let mut next = b.clone();
            if let Some(children) = &next.children {
                next.children = Some(replace_block_by_id(children, id, updater));
            }
            next
        })
        .collect()
}

pub fn delete_block_by_id(blocks: &[DocBlock], id: &str) -> Vec<DocBlock> {
    let mut out = Vec::with_capacity(blocks.len());
    for b in blocks {
        if b.id == id {
            continue;
        }
        let mut next = b.clone();
        if let Some(children) = &next.children {
            next.children = Some(delete_block_by_id(children, id));
        }
        out.push(next);
    }
    out
}

pub fn move_block_by_id(blocks: &[DocBlock], id: &str, up: bool) -> Vec<DocBlock> {
    if let Some(idx) = blocks.iter().position(|b| b.id == id) {
        let target = if up {
            if idx == 0 {
                return blocks.to_vec();
            }
            idx - 1
        } else {
            if idx + 1 >= blocks.len() {
                return blocks.to_vec();
            }
            idx + 1
        };
        let mut next = blocks.to_vec();
        next.swap(idx, target);
        return next;
    }
    blocks
        .iter()
        .map(|b| {
            let mut next = b.clone();
            if let Some(children) = &next.children {
                next.children = Some(move_block_by_id(children, id, up));
            }
            next
        })
        .collect()
}

pub fn duplicate_block_by_id(blocks: &[DocBlock], id: &str) -> Vec<DocBlock> {
    let mut out = Vec::with_capacity(blocks.len() + 1);
    for b in blocks {
        if b.id == id {
            out.push(b.clone());
            out.push(clone_block_with_fresh_ids(b));
            continue;
        }
        let mut next = b.clone();
        if let Some(children) = &next.children {
            next.children = Some(duplicate_block_by_id(children, id));
        }
        out.push(next);
    }
    out
}

pub fn find_and_remove_block(blocks: &[DocBlock], target_id: &str) -> FindRemoved {
    let mut removed = None;
    let mut out = Vec::with_capacity(blocks.len());
    for b in blocks {
        if b.id == target_id {
            removed = Some(b.clone());
            continue;
        }
        let mut next = b.clone();
        if removed.is_none()
            && let Some(children) = &next.children
        {
            let child_res = find_and_remove_block(children, target_id);
            if child_res.removed.is_some() {
                removed = child_res.removed;
                next.children = Some(child_res.blocks);
            }
        }
        out.push(next);
    }
    FindRemoved { blocks: out, removed }
}

pub fn prune_empty_columns_containers(blocks: &[DocBlock]) -> Vec<DocBlock> {
    let mut out = Vec::with_capacity(blocks.len());
    for b in blocks {
        if matches!(b.kind, BlockKind::Columns) {
            let all_empty = b
                .children
                .as_deref()
                .unwrap_or(&[])
                .iter()
                .filter(|c| matches!(c.kind, BlockKind::Column { .. }))
                .all(|col| col.children.as_deref().unwrap_or(&[]).is_empty());
            if all_empty {
                continue;
            }
        }
        let mut next = b.clone();
        if let Some(children) = &next.children {
            next.children = Some(prune_empty_columns_containers(children));
        }
        out.push(next);
    }
    out
}

/// Tab: `id` becomes the last child of the sibling right before it (expanding it if folded).
pub fn indent_block(blocks: &[DocBlock], id: &str) -> Option<Vec<DocBlock>> {
    let parent = find_parent(blocks, id, None);
    let siblings = parent.and_then(|p| p.children.as_deref()).unwrap_or(blocks);
    let idx = siblings.iter().position(|b| b.id == id)?;
    if idx == 0 {
        return None;
    }
    let prev = &siblings[idx - 1];
    let moved = siblings[idx].clone();
    if matches!(moved.kind, BlockKind::Column { .. }) || !can_hold_indented_child(prev) {
        return None;
    }
    let prev_id = prev.id.clone();
    let without = delete_block_by_id(blocks, id);
    Some(replace_block_by_id(&without, &prev_id, &mut |p| {
        let mut updated = p.clone();
        updated.collapsed = None;
        let mut ch = updated.children.unwrap_or_default();
        ch.push(moved.clone());
        updated.children = Some(ch);
        updated
    }))
}

/// Shift-Tab: `id` leaves its parent and lands right after it.
pub fn outdent_block(blocks: &[DocBlock], id: &str) -> Option<Vec<DocBlock>> {
    let parent = find_parent(blocks, id, None)?;
    if matches!(parent.kind, BlockKind::Column { .. } | BlockKind::Columns) {
        return None;
    }
    let parent_id = parent.id.clone();
    let moved = find_block(blocks, id)?.clone();
    let without = delete_block_by_id(blocks, id);
    Some(insert_block_after(&without, Some(&parent_id), moved))
}

/// Enter in a list item (`bulleted`, `numbered`, `todo`).
pub fn split_list_item(blocks: &[DocBlock], id: &str, before_text: &str, after_text: &str, new_id: Option<&str>) -> Option<BlocksWithFocus> {
    let item = find_block(blocks, id)?.clone();
    if !is_list_item(&item) {
        return None;
    }
    let parent = find_parent(blocks, id, None);
    let action = list_item_enter(before_text.is_empty() && after_text.is_empty(), parent.is_some_and(is_list_item));
    if action == ListEnter::Outdent
        && let Some(outdented) = outdent_block(blocks, id)
    {
        return Some(BlocksWithFocus {
            blocks: outdented,
            focus: BlockFocus {
                block_id: id.to_owned(),
                caret: Some(FocusCaret::Offset(0)),
            },
        });
    }
    if action != ListEnter::Split {
        let prose = DocBlock {
            id: id.to_owned(),
            kind: BlockKind::Prose { text: String::new() },
            collapsed: None,
            children: item.children,
        };
        return Some(BlocksWithFocus {
            blocks: replace_block_by_id(blocks, id, &mut |_| prose.clone()),
            focus: BlockFocus {
                block_id: id.to_owned(),
                caret: Some(FocusCaret::Offset(0)),
            },
        });
    }
    let kept = replace_block_by_id(blocks, id, &mut |b| {
        let mut updated = b.clone();
        if is_list_item(&updated) {
            set_text_holder_text(&mut updated, before_text.to_owned());
        }
        updated
    });
    let next_id = new_id.map(str::to_owned).unwrap_or_else(|| next_block_id("b"));
    let next_kind = match item.kind {
        BlockKind::Todo { .. } => BlockKind::Todo {
            checked: false,
            text: after_text.to_owned(),
        },
        BlockKind::Numbered { .. } => BlockKind::Numbered { text: after_text.to_owned() },
        _ => BlockKind::Bulleted { text: after_text.to_owned() },
    };
    let next = DocBlock {
        id: next_id.clone(),
        kind: next_kind,
        collapsed: None,
        children: None,
    };
    Some(BlocksWithFocus {
        blocks: insert_block_after(&kept, Some(id), next),
        focus: BlockFocus {
            block_id: next_id,
            caret: Some(FocusCaret::Offset(0)),
        },
    })
}

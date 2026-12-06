//! Pure-Rust Block Doc tree operations, Markdown input rules, table projections,
//! column layout transforms, CRDT mutation diffing, and slash-command matching.

pub mod columns;
pub mod mutations;
pub mod table;

use std::sync::atomic::{AtomicU64, Ordering};

use vibevalley_protocol::{BlockKind, CalloutTone, DocBlock, JsNumber};

use crate::edit_rules::{BackspaceAtStart, ListEnter, TextBlock, backspace_at_start, list_item_enter};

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

fn can_hold_indented_child(block: &DocBlock) -> bool {
    !matches!(block.kind, BlockKind::Columns | BlockKind::Column { .. })
}

fn text_block_kind(block: &DocBlock) -> TextBlock {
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

fn text_holder_text(block: &DocBlock) -> Option<&str> {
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

fn set_text_holder_text(block: &mut DocBlock, new_text: String) {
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

/// Splits a text block at UTF-16 selection `[sel_start, sel_end]`.
pub fn split_block_at_selection(blocks: &[DocBlock], block_id: &str, sel_start: usize, sel_end: usize, new_id: Option<&str>) -> Option<BlocksWithFocus> {
    let nid = new_id.map(str::to_owned).unwrap_or_else(|| next_block_id("b"));
    let (next_blocks, focus) = split_blocks_in_list(blocks, block_id, sel_start, sel_end, &nid);
    focus.map(|focus| BlocksWithFocus { blocks: next_blocks, focus })
}

fn split_blocks_in_list(blocks: &[DocBlock], block_id: &str, sel_start: usize, sel_end: usize, new_id: &str) -> (Vec<DocBlock>, Option<BlockFocus>) {
    let mut out = Vec::with_capacity(blocks.len() + 1);
    let mut focus = None;
    for b in blocks {
        if focus.is_none() && b.id == block_id {
            let splittable = matches!(
                b.kind,
                BlockKind::Prose { .. } | BlockKind::Heading { .. } | BlockKind::Todo { .. } | BlockKind::Bulleted { .. } | BlockKind::Numbered { .. }
            );
            if splittable && let Some(raw_text) = text_holder_text(b) {
                let utf16_len = raw_text.encode_utf16().count();
                let s = sel_start.min(sel_end).min(utf16_len);
                let e = sel_start.max(sel_end).min(utf16_len);
                let s_byte = utf16_to_byte(raw_text, s);
                let e_byte = utf16_to_byte(raw_text, e);
                let before = raw_text[..s_byte].to_owned();
                let after = raw_text[e_byte..].to_owned();

                if is_list_item(b) && raw_text.is_empty() {
                    out.push(DocBlock {
                        id: b.id.clone(),
                        kind: BlockKind::Prose { text: String::new() },
                        collapsed: None,
                        children: b.children.clone(),
                    });
                    focus = Some(BlockFocus {
                        block_id: b.id.clone(),
                        caret: Some(FocusCaret::Offset(0)),
                    });
                    continue;
                }
                if let BlockKind::Heading { level, .. } = b.kind {
                    if s == 0 && !raw_text.is_empty() {
                        out.push(DocBlock {
                            id: b.id.clone(),
                            kind: BlockKind::Prose { text: String::new() },
                            collapsed: None,
                            children: None,
                        });
                        let mut moved = b.clone();
                        moved.id = new_id.to_owned();
                        moved.kind = BlockKind::Heading { level, text: after };
                        out.push(moved);
                    } else {
                        let mut kept = b.clone();
                        kept.kind = BlockKind::Heading { level, text: before };
                        out.push(kept);
                        out.push(DocBlock {
                            id: new_id.to_owned(),
                            kind: BlockKind::Prose { text: after },
                            collapsed: None,
                            children: None,
                        });
                    }
                    focus = Some(BlockFocus {
                        block_id: new_id.to_owned(),
                        caret: Some(FocusCaret::Offset(0)),
                    });
                    continue;
                }
                let mut kept = b.clone();
                set_text_holder_text(&mut kept, before);
                out.push(kept);
                let next_kind = match b.kind {
                    BlockKind::Todo { .. } => BlockKind::Todo { checked: false, text: after },
                    BlockKind::Bulleted { .. } => BlockKind::Bulleted { text: after },
                    BlockKind::Numbered { .. } => BlockKind::Numbered { text: after },
                    _ => BlockKind::Prose { text: after },
                };
                out.push(DocBlock {
                    id: new_id.to_owned(),
                    kind: next_kind,
                    collapsed: None,
                    children: None,
                });
                focus = Some(BlockFocus {
                    block_id: new_id.to_owned(),
                    caret: Some(FocusCaret::Offset(0)),
                });
                continue;
            }
        }
        let mut next = b.clone();
        if focus.is_none()
            && let Some(children) = &next.children
            && !children.is_empty()
        {
            let (child_out, child_focus) = split_blocks_in_list(children, block_id, sel_start, sel_end, new_id);
            if child_focus.is_some() {
                focus = child_focus;
                next.children = Some(child_out);
            }
        }
        out.push(next);
    }
    (out, focus)
}

/// Backspace at start of `block_id`, following `crate::edit_rules::backspace_at_start`.
pub fn merge_block_backward(blocks: &[DocBlock], block_id: &str) -> Option<BlocksWithFocus> {
    let (next_blocks, focus) = merge_backward_in_list(blocks, block_id);
    focus.map(|focus| BlocksWithFocus { blocks: next_blocks, focus })
}

fn merge_backward_in_list(blocks: &[DocBlock], block_id: &str) -> (Vec<DocBlock>, Option<BlockFocus>) {
    if let Some(idx) = blocks.iter().position(|b| b.id == block_id) {
        let cur = &blocks[idx];
        let prev = if idx > 0 { Some(&blocks[idx - 1]) } else { None };
        let cur_text = text_holder_text(cur).unwrap_or("");
        match backspace_at_start(text_block_kind(cur), prev.map(text_block_kind), cur_text.is_empty()) {
            BackspaceAtStart::BecomeParagraph => {
                let mut next = blocks.to_vec();
                next[idx] = DocBlock {
                    id: cur.id.clone(),
                    kind: BlockKind::Prose { text: cur_text.to_owned() },
                    collapsed: None,
                    children: cur.children.clone(),
                };
                return (
                    next,
                    Some(BlockFocus {
                        block_id: cur.id.clone(),
                        caret: Some(FocusCaret::Offset(0)),
                    }),
                );
            }
            BackspaceAtStart::JoinPrevious => {
                if let Some(prev_block) = prev
                    && let Some(prev_text) = text_holder_text(prev_block)
                {
                    let join_offset = prev_text.encode_utf16().count() as u32;
                    let mut merged_prev = prev_block.clone();
                    set_text_holder_text(&mut merged_prev, format!("{prev_text}{cur_text}"));
                    if let Some(cur_children) = &cur.children
                        && !cur_children.is_empty()
                    {
                        let mut ch = merged_prev.children.unwrap_or_default();
                        ch.extend(cur_children.iter().cloned());
                        merged_prev.children = Some(ch);
                    }
                    let mut out = Vec::with_capacity(blocks.len() - 1);
                    out.extend(blocks[..idx - 1].iter().cloned());
                    out.push(merged_prev);
                    out.extend(blocks[idx + 1..].iter().cloned());
                    return (
                        out,
                        Some(BlockFocus {
                            block_id: prev_block.id.clone(),
                            caret: Some(FocusCaret::Offset(join_offset)),
                        }),
                    );
                }
            }
            BackspaceAtStart::RemoveEmpty => {
                if let Some(prev_block) = prev {
                    let mut out = Vec::with_capacity(blocks.len() - 1);
                    out.extend(blocks[..idx].iter().cloned());
                    out.extend(blocks[idx + 1..].iter().cloned());
                    return (
                        out,
                        Some(BlockFocus {
                            block_id: prev_block.id.clone(),
                            caret: Some(FocusCaret::End),
                        }),
                    );
                }
            }
            BackspaceAtStart::Nothing => {}
        }
        return (blocks.to_vec(), None);
    }

    let mut focus = None;
    let out = blocks
        .iter()
        .map(|b| {
            let mut next = b.clone();
            if focus.is_none()
                && let Some(children) = &next.children
                && !children.is_empty()
            {
                let (child_out, child_focus) = merge_backward_in_list(children, block_id);
                if child_focus.is_some() {
                    focus = child_focus;
                    next.children = Some(child_out);
                }
            }
            next
        })
        .collect();
    (out, focus)
}

/// Replaces `target_id` with one or more blocks while preserving optional `before_text` / `after_text`.
pub fn replace_block_with_many(blocks: &[DocBlock], target_id: &str, inserted: &[DocBlock], before_text: &str, after_text: &str) -> ReplaceManyResult {
    if inserted.is_empty() {
        return ReplaceManyResult {
            blocks: blocks.to_vec(),
            focus_block_id: Some(target_id.to_owned()),
        };
    }
    let mut focus_block_id = None;
    let (list, _) = replace_many_walk(blocks, target_id, inserted, before_text, after_text, &mut focus_block_id);
    ReplaceManyResult { blocks: list, focus_block_id }
}

fn replace_many_walk(
    list: &[DocBlock],
    target_id: &str,
    inserted: &[DocBlock],
    before_text: &str,
    after_text: &str,
    focus_block_id: &mut Option<String>,
) -> (Vec<DocBlock>, bool) {
    let mut out = Vec::with_capacity(list.len() + inserted.len());
    let mut done = false;
    for b in list {
        if !done && b.id == target_id {
            let mut rep = Vec::with_capacity(inserted.len() + 2);
            if !before_text.is_empty() {
                let kind = match b.kind {
                    BlockKind::Heading { level, .. } => BlockKind::Heading {
                        level,
                        text: before_text.to_owned(),
                    },
                    _ => BlockKind::Prose { text: before_text.to_owned() },
                };
                rep.push(DocBlock {
                    id: b.id.clone(),
                    kind,
                    collapsed: None,
                    children: None,
                });
                rep.extend(inserted.iter().cloned());
            } else {
                let mut first = inserted[0].clone();
                first.id = b.id.clone();
                rep.push(first);
                rep.extend(inserted[1..].iter().cloned());
            }
            if !after_text.is_empty() {
                let tail_id = next_block_id("b");
                rep.push(DocBlock {
                    id: tail_id.clone(),
                    kind: BlockKind::Prose { text: after_text.to_owned() },
                    collapsed: None,
                    children: None,
                });
                *focus_block_id = Some(tail_id);
            } else {
                *focus_block_id = rep.last().map(|x| x.id.clone());
            }
            out.extend(rep);
            done = true;
            continue;
        }
        let mut next = b.clone();
        if !done && let Some(children) = &next.children {
            let (child_list, child_done) = replace_many_walk(children, target_id, inserted, before_text, after_text, focus_block_id);
            if child_done {
                done = true;
                next.children = Some(child_list);
            }
        }
        out.push(next);
    }
    (out, done)
}

fn walk_blocks_ref(blocks: &[DocBlock], f: &mut impl FnMut(&DocBlock)) {
    for b in blocks {
        f(b);
        if let Some(children) = &b.children {
            walk_blocks_ref(children, f);
        }
    }
}

pub fn extract_toc_entries(blocks: &[DocBlock], max_level: u8) -> Vec<TocEntry> {
    let clamped = max_level.clamp(1, 6);
    let mut out = Vec::new();
    walk_blocks_ref(blocks, &mut |b| {
        if let BlockKind::Heading { level, text } = &b.kind
            && *level <= clamped
        {
            let trimmed = text.trim();
            if !trimmed.is_empty() {
                out.push(TocEntry {
                    block_id: b.id.clone(),
                    level: *level,
                    text: trimmed.to_owned(),
                });
            }
        }
    });
    out
}

fn count_words(text: Option<&str>) -> u32 {
    text.map(|t| t.split_whitespace().count() as u32).unwrap_or(0)
}

pub fn compute_doc_stats(blocks: &[DocBlock]) -> DocStats {
    let mut block_count = 0u32;
    let mut word_count = 0u32;
    let mut page_breaks = 0u32;
    walk_blocks_ref(blocks, &mut |b| {
        block_count += 1;
        match &b.kind {
            BlockKind::Prose { text }
            | BlockKind::Heading { text, .. }
            | BlockKind::Bulleted { text }
            | BlockKind::Numbered { text }
            | BlockKind::Todo { text, .. } => word_count += count_words(Some(text)),
            BlockKind::Quote { text, attribution } => {
                word_count += count_words(Some(text)) + count_words(attribution.as_deref());
            }
            BlockKind::Toggle { title } => word_count += count_words(Some(title)),
            BlockKind::Callout { title, text, .. } => {
                word_count += count_words(title.as_deref()) + count_words(Some(text));
            }
            BlockKind::Code { code, .. } => word_count += count_words(Some(code)),
            BlockKind::Table { headers, rows, .. } => {
                for h in headers {
                    word_count += count_words(Some(h));
                }
                for row in rows {
                    for cell in row {
                        word_count += count_words(Some(cell));
                    }
                }
            }
            BlockKind::Bookmark { title, description, .. } => {
                word_count += count_words(title.as_deref()) + count_words(description.as_deref());
            }
            BlockKind::Math { expression, .. } => word_count += count_words(Some(expression)),
            BlockKind::SvgArtifact { title, .. } | BlockKind::MotionScene { title, .. } | BlockKind::Widget { title, .. } => {
                word_count += count_words(title.as_deref());
            }
            BlockKind::Embed { meta, caption, .. } => {
                word_count += count_words(meta.as_ref().and_then(|m| m.title.as_deref()))
                    + count_words(meta.as_ref().and_then(|m| m.description.as_deref()))
                    + count_words(caption.as_deref());
            }
            BlockKind::PageBreak { .. } => page_breaks += 1,
            _ => {}
        }
    });
    DocStats {
        block_count,
        word_count,
        slide_count: page_breaks + 1,
    }
}

pub fn compute_slide_indices(blocks: &[DocBlock]) -> Vec<(String, u32)> {
    let mut out = Vec::new();
    let mut slide = 1u32;
    walk_blocks_ref(blocks, &mut |b| {
        if matches!(b.kind, BlockKind::PageBreak { .. }) {
            slide += 1;
            out.push((b.id.clone(), slide));
        }
    });
    out
}

pub fn neighbor_block_id(blocks: &[DocBlock], current_id: &str, prev: bool) -> Option<String> {
    let mut flat = Vec::new();
    walk_blocks_ref(blocks, &mut |b| flat.push(b.id.clone()));
    let idx = flat.iter().position(|id| id == current_id)?;
    if prev {
        idx.checked_sub(1).and_then(|i| flat.get(i)).cloned()
    } else {
        flat.get(idx + 1).cloned()
    }
}

pub fn extract_block_text(block: &DocBlock) -> String {
    match &block.kind {
        BlockKind::Prose { text }
        | BlockKind::Heading { text, .. }
        | BlockKind::Bulleted { text }
        | BlockKind::Numbered { text }
        | BlockKind::Todo { text, .. }
        | BlockKind::Quote { text, .. }
        | BlockKind::Callout { text, .. } => text.clone(),
        BlockKind::Toggle { title } => title.clone(),
        BlockKind::Code { code, .. } => code.clone(),
        BlockKind::Math { expression, .. } => expression.clone(),
        BlockKind::SvgArtifact { title, .. }
        | BlockKind::PageBreak { title, .. }
        | BlockKind::Chart { title, .. }
        | BlockKind::Compare { title, .. }
        | BlockKind::Preview { title, .. } => title.clone().unwrap_or_default(),
        BlockKind::Embed { meta, url, .. } => meta
            .as_ref()
            .and_then(|m| m.title.as_deref())
            .filter(|t| !t.is_empty())
            .unwrap_or(url)
            .to_owned(),
        BlockKind::MotionScene { title, source, .. } => title.clone().unwrap_or_else(|| source.clone()),
        BlockKind::Widget { title, widget_id, .. } => title.clone().unwrap_or_else(|| widget_id.clone()),
        BlockKind::Diagram { source, .. } => source.clone(),
        BlockKind::Bookmark { title, url, .. } => title.as_deref().filter(|t| !t.is_empty()).unwrap_or(url).to_owned(),
        BlockKind::Table { headers, .. } => headers.join(" | "),
        BlockKind::Kpi { items } => items.iter().map(|i| format!("{}: {}", i.label, i.value)).collect::<Vec<_>>().join(", "),
        BlockKind::Media { caption, .. } => caption.clone().unwrap_or_default(),
        BlockKind::Divider
        | BlockKind::Toc { .. }
        | BlockKind::Columns
        | BlockKind::Column { .. }
        | BlockKind::BaseEmbed { .. }
        | BlockKind::IssueCard { .. }
        | BlockKind::IssueList { .. } => String::new(),
    }
}

/// Converts a block into a target wire `type` (`prose`, `heading`, `bulleted`, `numbered`, `todo`, `quote`, `toggle`, `callout`, `code`, `math`, `diagram`).
/// Returns `None` for block types that should construct a fresh default block (e.g., `table`, `media`, `chart`).
pub fn turn_block_into(block: &DocBlock, target_type: &str, heading_level: Option<u8>) -> Option<DocBlock> {
    let text = extract_block_text(block);
    let children = block.children.as_ref().filter(|c| !c.is_empty()).cloned();
    let single_line = || text.replace('\n', " ");
    let id = block.id.clone();
    let kind = match target_type {
        "prose" => BlockKind::Prose { text },
        "heading" => {
            let level = heading_level.unwrap_or(match block.kind {
                BlockKind::Heading { level, .. } => level,
                _ => 1,
            });
            BlockKind::Heading { level, text: single_line() }
        }
        "bulleted" => BlockKind::Bulleted { text: single_line() },
        "numbered" => BlockKind::Numbered { text: single_line() },
        "todo" => BlockKind::Todo {
            checked: matches!(block.kind, BlockKind::Todo { checked: true, .. }),
            text: single_line(),
        },
        "quote" => BlockKind::Quote {
            text,
            attribution: match &block.kind {
                BlockKind::Quote { attribution, .. } => attribution.clone(),
                _ => None,
            },
        },
        "toggle" => {
            if matches!(block.kind, BlockKind::Toggle { .. }) {
                return Some(block.clone());
            }
            let mut lines = text.split('\n');
            let first = lines.next().unwrap_or("").trim_end_matches('\r').to_owned();
            let rest: Vec<&str> = lines.map(|l| l.trim_end_matches('\r')).collect();
            let body = rest.join("\n");
            let mut merged_children = Vec::new();
            if !body.is_empty() {
                merged_children.push(DocBlock {
                    id: next_block_id("b"),
                    kind: BlockKind::Prose { text: body },
                    collapsed: None,
                    children: None,
                });
            }
            if let Some(existing) = children {
                merged_children.extend(existing);
            }
            return Some(DocBlock {
                id,
                kind: BlockKind::Toggle { title: first },
                collapsed: Some(block.collapsed.unwrap_or(false)),
                children: Some(merged_children),
            });
        }
        "callout" => BlockKind::Callout {
            tone: match block.kind {
                BlockKind::Callout { tone, .. } => tone,
                _ => CalloutTone::Info,
            },
            title: None,
            text,
        },
        "code" => BlockKind::Code {
            language: Some(match &block.kind {
                BlockKind::Code { language: Some(l), .. } => l.clone(),
                _ => "plaintext".to_owned(),
            }),
            code: text,
        },
        "math" => BlockKind::Math {
            expression: text,
            display: Some(true),
        },
        "diagram" => BlockKind::Diagram {
            title: None,
            source: if text.is_empty() { "flowchart LR\n  A --> B".to_owned() } else { text },
        },
        _ => return None,
    };
    Some(DocBlock {
        id,
        kind,
        collapsed: None,
        children,
    })
}

/// Matches Notion-style Markdown prefix shortcuts in a `prose` block.
/// Returns `Some(block)` for standard blocks, or `Err(special_default_type)` when the caller should construct a default rich block (`svgArtifact`, `motionScene`, `embed`).
pub fn match_markdown_input_rule(text: &str, block_id: &str, on_enter: bool) -> Option<Result<DocBlock, &'static str>> {
    let make = |kind: BlockKind| {
        Some(Ok(DocBlock {
            id: block_id.to_owned(),
            kind,
            collapsed: None,
            children: None,
        }))
    };
    if let Some(rest) = strip_prefix_space(text, "###") {
        return make(BlockKind::Heading {
            level: 3,
            text: rest.to_owned(),
        });
    }
    if let Some(rest) = strip_prefix_space(text, "##") {
        return make(BlockKind::Heading {
            level: 2,
            text: rest.to_owned(),
        });
    }
    if let Some(rest) = strip_prefix_space(text, "#") {
        return make(BlockKind::Heading {
            level: 1,
            text: rest.to_owned(),
        });
    }
    if let Some(rest) = strip_todo_checked(text) {
        return make(BlockKind::Todo {
            checked: true,
            text: rest.to_owned(),
        });
    }
    if let Some(rest) = strip_todo_unchecked(text) {
        return make(BlockKind::Todo {
            checked: false,
            text: rest.to_owned(),
        });
    }
    if let Some(rest) = strip_prefix_space(text, "-").or_else(|| strip_prefix_space(text, "*")) {
        return make(BlockKind::Bulleted { text: rest.to_owned() });
    }
    if let Some(rest) = strip_prefix_space(text, "1.") {
        return make(BlockKind::Numbered { text: rest.to_owned() });
    }
    if let Some(rest) = strip_prefix_space(text, ">") {
        return make(BlockKind::Quote {
            text: rest.to_owned(),
            attribution: None,
        });
    }
    if text == "---" || text == "***" {
        return make(BlockKind::Divider);
    }
    if text == "$$" || text == "$$ " {
        return make(BlockKind::Math {
            expression: String::new(),
            display: Some(true),
        });
    }
    let fence_lang = if text == "```" {
        Some("")
    } else if on_enter {
        let trimmed = text.trim();
        trimmed.strip_prefix("```").filter(|lang| is_fence_lang(lang))
    } else {
        text.strip_prefix("```").and_then(|rest| {
            let (lang, tail) = rest.split_once(|c: char| c.is_whitespace())?;
            (tail.is_empty() && is_fence_lang(lang)).then_some(lang)
        })
    };
    if let Some(lang) = fence_lang {
        let lower = lang.trim().to_ascii_lowercase();
        if lower == "mermaid" {
            return make(BlockKind::Diagram {
                title: None,
                source: "flowchart LR\n  A --> B".to_owned(),
            });
        }
        if lower == "svg-artifact" || lower == "svgartifact" {
            return Some(Err("svgArtifact"));
        }
        if lower == "dolly" {
            return Some(Err("motionScene"));
        }
        if lower == "embed" {
            return Some(Err("embed"));
        }
        return make(BlockKind::Code {
            language: Some(if lang.trim().is_empty() {
                "plaintext".to_owned()
            } else {
                lang.trim().to_owned()
            }),
            code: String::new(),
        });
    }
    None
}

fn strip_prefix_space<'a>(text: &'a str, prefix: &str) -> Option<&'a str> {
    let after = text.strip_prefix(prefix)?;
    let mut chars = after.chars();
    let first = chars.next()?;
    if !first.is_whitespace() || first == '\n' || first == '\r' {
        return None;
    }
    let rest = chars.as_str();
    (!rest.contains('\n') && !rest.contains('\r')).then_some(rest)
}

fn strip_todo_checked(text: &str) -> Option<&str> {
    let after = text.strip_prefix('-')?;
    let mut chars = after.chars();
    if !chars.next().is_some_and(|c| c.is_whitespace() && c != '\n' && c != '\r') {
        return None;
    }
    let rem = chars.as_str();
    let after_box = rem.strip_prefix("[x]").or_else(|| rem.strip_prefix("[X]"))?;
    let mut box_chars = after_box.chars();
    if !box_chars.next().is_some_and(|c| c.is_whitespace() && c != '\n' && c != '\r') {
        return None;
    }
    let rest = box_chars.as_str();
    (!rest.contains('\n') && !rest.contains('\r')).then_some(rest)
}

fn strip_todo_unchecked(text: &str) -> Option<&str> {
    let rem = if let Some(after) = text.strip_prefix('-') {
        let mut chars = after.chars();
        if !chars.next().is_some_and(|c| c.is_whitespace() && c != '\n' && c != '\r') {
            return None;
        }
        chars.as_str()
    } else {
        text
    };
    let after_box = rem.strip_prefix("[]").or_else(|| {
        let r = rem.strip_prefix('[')?;
        let mut c = r.chars();
        if !c.next().is_some_and(|ch| ch.is_whitespace() && ch != '\n' && ch != '\r') {
            return None;
        }
        c.as_str().strip_prefix(']')
    })?;
    let mut box_chars = after_box.chars();
    if !box_chars.next().is_some_and(|c| c.is_whitespace() && c != '\n' && c != '\r') {
        return None;
    }
    let rest = box_chars.as_str();
    (!rest.contains('\n') && !rest.contains('\r')).then_some(rest)
}

fn is_fence_lang(s: &str) -> bool {
    s.chars().all(|c| c.is_ascii_alphanumeric() || c == '_' || c == '-')
}

/// Detects an active `/query` slash trigger before UTF-16 `caret_offset` (or end of text).
pub fn detect_slash_trigger(text: &str, caret_offset: Option<usize>) -> Option<SlashTrigger> {
    let head = match caret_offset {
        Some(off) => &text[..utf16_to_byte(text, off)],
        None => text,
    };
    let slash_byte = head.rfind('/')?;
    let after_slash = &head[slash_byte + 1..];
    if after_slash.chars().any(|c| c.is_whitespace() || c == '/') {
        return None;
    }
    if slash_byte > 0 {
        let prev_char = head[..slash_byte].chars().next_back()?;
        if !prev_char.is_whitespace() {
            return None;
        }
    }
    Some(SlashTrigger {
        query: after_slash.to_owned(),
        trigger_index: byte_to_utf16(text, slash_byte) as u32,
    })
}

/// Strips the `/query` trigger spanning UTF-16 `[trigger_index, end_index)` from `text`.
pub fn strip_slash_trigger(text: &str, trigger_index: usize, end_index: Option<usize>) -> String {
    let start_byte = utf16_to_byte(text, trigger_index);
    let before = &text[..start_byte];
    let utf16_len = text.encode_utf16().count();
    let Some(end_utf16) = end_index.filter(|&e| e < utf16_len) else {
        return before.trim_end().to_owned();
    };
    let end_byte = utf16_to_byte(text, end_utf16.max(trigger_index));
    let after = &text[end_byte..];
    if after.is_empty() {
        return before.trim_end().to_owned();
    }
    if before.ends_with(' ') && after.starts_with(' ') {
        return format!("{}{}", &before[..before.len() - 1], after);
    }
    format!("{before}{after}").trim().to_owned()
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
    fn indent_outdent_and_split_merge_preserve_tree_invariants() {
        let blocks = vec![prose("b1", "Alpha"), prose("b2", "Beta")];
        let indented = indent_block(&blocks, "b2").expect("indent b2 under b1");
        assert_eq!(indented.len(), 1);
        assert_eq!(indented[0].children.as_ref().unwrap()[0].id, "b2");

        let outdented = outdent_block(&indented, "b2").expect("outdent b2");
        assert_eq!(outdented.len(), 2);
        assert_eq!(outdented[1].id, "b2");

        let split = split_block_at_selection(&outdented, "b1", 2, 2, Some("b3")).expect("split b1");
        assert_eq!(split.blocks.len(), 3);
        assert_eq!(extract_block_text(&split.blocks[0]), "Al");
        assert_eq!(extract_block_text(&split.blocks[1]), "pha");
        assert_eq!(split.focus.block_id, "b3");

        let merged = merge_block_backward(&split.blocks, "b3").expect("merge b3 back into b1");
        assert_eq!(merged.blocks.len(), 2);
        assert_eq!(extract_block_text(&merged.blocks[0]), "Alpha");
        assert_eq!(merged.focus.block_id, "b1");
        assert_eq!(merged.focus.caret, Some(FocusCaret::Offset(2)));
    }

    #[test]
    fn markdown_rules_and_slash_triggers_handle_utf16_and_cjk() {
        let h2 = match_markdown_input_rule("## 标题", "b1", false).unwrap().unwrap();
        assert!(matches!(h2.kind, BlockKind::Heading { level: 2, ref text } if text == "标题"));
        let trig = detect_slash_trigger("你好 /biaoti", None).unwrap();
        assert_eq!(trig.query, "biaoti");
        assert_eq!(trig.trigger_index, 3);
        assert_eq!(strip_slash_trigger("你好 /biaoti 世界", 3, Some(10)), "你好 世界");
    }
}

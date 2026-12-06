//! Block split/merge, multi-block replacement, TOC/stats/slide projection, and block conversion.

use vibevalley_protocol::{BlockKind, CalloutTone, DocBlock};

use crate::edit_rules::{BackspaceAtStart, backspace_at_start};

use super::tree::{
    BlockFocus, BlocksWithFocus, DocStats, FocusCaret, ReplaceManyResult, TocEntry, is_list_item, next_block_id, set_text_holder_text, text_block_kind,
    text_holder_text, utf16_to_byte,
};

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

//! Markdown prefix input rules and `/slash` trigger detection/stripping.

use vibevalley_protocol::{BlockKind, DocBlock};

#[cfg(test)]
use super::edit::{extract_block_text, merge_block_backward, split_block_at_selection};
#[cfg(test)]
use super::tree::{FocusCaret, indent_block, outdent_block};
use super::tree::{SlashTrigger, byte_to_utf16, utf16_to_byte};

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

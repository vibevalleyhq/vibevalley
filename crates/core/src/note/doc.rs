//! Structured Block Doc kernel (`#38`, `#39`):
//! - [`DocDocument`] stored in `structure/doc.json`
//! - Markdown <-> [`DocBlock`] lossless-friendly conversion
//! - Link extraction (`extract_doc_links`) spanning embeds and wikilinks
//! - View projection (`project_doc_view`) for `/notes` and `vv_doc_*` MCP tools

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use vibevalley_protocol::{
    BlockKind, ColumnAlign, CompareImage, CompareSpec, DocBlock, DocMutationOp, DocView, EntityKind, Issue, IssueFilter, IssueStatus, JsNumber, MediaKind,
    NoteLinkRef, RelationKind,
};

use crate::compare::parse_compare_spec;
use crate::note::annotation::{doc_annotation_summary, extract_annotation_links};
use crate::note::links::{dedup_links, extract_markdown_links};

/// Current `structure/doc.json` schema version.
pub const DOC_SCHEMA_VERSION: u32 = 1;

/// On-disk JSON shape of `structure/doc.json`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DocDocument {
    pub version: u32,
    pub blocks: Vec<DocBlock>,
}

impl Default for DocDocument {
    fn default() -> Self {
        Self {
            version: DOC_SCHEMA_VERSION,
            blocks: Vec::new(),
        }
    }
}

pub fn parse_doc_document(raw: &str) -> Result<DocDocument, String> {
    let mut doc: DocDocument = serde_json::from_str(raw).map_err(|e| format!("invalid doc.json: {e}"))?;
    if doc.version == 0 {
        doc.version = DOC_SCHEMA_VERSION;
    }
    Ok(doc)
}

pub fn serialize_doc_document(doc: &DocDocument) -> Result<String, String> {
    let mut out = serde_json::to_string_pretty(doc).map_err(|e| e.to_string())?;
    out.push('\n');
    Ok(out)
}

/// Parses a Markdown pipe row (`| a | b |`) into trimmed cells: `\|` is a literal pipe, a pipe inside a closed
/// backtick span does not split, and `<br>` is a line break inside the cell.
fn parse_pipe_row(line: &str) -> Option<Vec<String>> {
    let trimmed = line.trim();
    if !trimmed.contains('|') {
        return None;
    }
    let inner = trimmed.strip_prefix('|').unwrap_or(trimmed);
    let inner = if inner.ends_with('|') && !inner.ends_with("\\|") {
        &inner[..inner.len() - 1]
    } else {
        inner
    };
    let chars: Vec<char> = inner.chars().collect();
    let mut cells = Vec::new();
    let mut cur = String::new();
    let mut in_backticks = false;
    let mut i = 0;
    while i < chars.len() {
        let ch = chars[i];
        if ch == '\\' && chars.get(i + 1) == Some(&'|') {
            cur.push('|');
            i += 2;
            continue;
        }
        if ch == '`' {
            if in_backticks {
                in_backticks = false;
            } else if chars[i + 1..].contains(&'`') {
                in_backticks = true;
            }
            cur.push(ch);
        } else if ch == '|' && !in_backticks {
            cells.push(table_cell_text(&cur));
            cur.clear();
        } else {
            cur.push(ch);
        }
        i += 1;
    }
    cells.push(table_cell_text(&cur));
    Some(cells)
}

fn table_cell_text(raw: &str) -> String {
    static BR: std::sync::LazyLock<regex::Regex> = std::sync::LazyLock::new(|| regex::Regex::new(r"(?i)<br\s*/?>").expect("valid br regex"));
    BR.replace_all(raw.trim(), "\n").into_owned()
}

/// A cell as Markdown table text: line breaks become `<br>` and bare pipes are escaped, so [`parse_pipe_row`] reads it back.
fn format_table_cell(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    let mut prev = '\0';
    for ch in raw.replace("\r\n", "\n").chars() {
        match ch {
            '\n' => out.push_str("<br>"),
            '|' if prev != '\\' => out.push_str("\\|"),
            _ => out.push(ch),
        }
        prev = ch;
    }
    out
}

/// Parses a Markdown table separator row (`| :--- | :---: | ---: |`).
/// The column alignments a separator row spells, `None` per column with no colon.
fn parse_table_separator(line: &str, col_count: usize) -> Option<Vec<Option<ColumnAlign>>> {
    let cells = parse_pipe_row(line)?;
    if cells.len() != col_count {
        return None;
    }
    let mut aligns = Vec::with_capacity(cells.len());
    for cell in cells {
        let c = cell.trim();
        let dashes = c.trim_start_matches(':').trim_end_matches(':');
        if dashes.len() < 3 || !dashes.chars().all(|ch| ch == '-') {
            return None;
        }
        aligns.push(match (c.starts_with(':'), c.ends_with(':')) {
            (true, true) => Some(ColumnAlign::Center),
            (true, false) => Some(ColumnAlign::Left),
            (false, true) => Some(ColumnAlign::Right),
            (false, false) => None,
        });
    }
    Some(aligns)
}

/// Extracts `src` from a Markdown image destination `dest` or `<dest> "title"`.
fn extract_image_dest(inner: &str) -> Option<String> {
    let trimmed = inner.trim();
    if trimmed.is_empty() {
        return None;
    }
    if let Some(after_open) = trimmed.strip_prefix('<') {
        let close = after_open.find('>')?;
        let dest = after_open[..close].trim();
        return (!dest.is_empty()).then(|| dest.to_owned());
    }
    let dest = trimmed.split_whitespace().next()?;
    (!dest.is_empty()).then(|| dest.to_owned())
}

/// Parses a standalone Markdown image line `![alt](src)` into `(media_kind, src, caption)`.
fn parse_standalone_markdown_image(trimmed: &str) -> Option<(MediaKind, String, Option<String>)> {
    if !trimmed.starts_with("![") || trimmed.starts_with("![[") {
        return None;
    }
    let bytes = trimmed.as_bytes();
    let mut alt_end = None;
    let mut idx = 2usize;
    while idx < bytes.len() {
        if bytes[idx] == b'\\' && idx + 1 < bytes.len() {
            idx += 2;
            continue;
        }
        if bytes[idx] == b'[' {
            return None;
        }
        if bytes[idx] == b']' {
            alt_end = Some(idx);
            break;
        }
        idx += 1;
    }
    let alt_end = alt_end?;
    if bytes.get(alt_end + 1) != Some(&b'(') {
        return None;
    }
    let mut depth = 1usize;
    let mut quote: Option<u8> = None;
    let mut close_paren = None;
    let mut pos = alt_end + 2;
    while pos < bytes.len() {
        let b = bytes[pos];
        if b == b'\\' && pos + 1 < bytes.len() {
            pos += 2;
            continue;
        }
        if let Some(q) = quote {
            if b == q {
                quote = None;
            }
            pos += 1;
            continue;
        }
        if b == b'"' || b == b'\'' {
            quote = Some(b);
            pos += 1;
            continue;
        }
        if b == b'(' {
            depth += 1;
        } else if b == b')' {
            depth -= 1;
            if depth == 0 {
                close_paren = Some(pos);
                break;
            }
        }
        pos += 1;
    }
    let close_paren = close_paren?;
    if !trimmed[close_paren + 1..].trim().is_empty() {
        return None;
    }
    let src = extract_image_dest(&trimmed[alt_end + 2..close_paren])?;
    let raw_alt = trimmed[2..alt_end].trim();
    let (media_kind, caption_raw) = if let Some(stem) = raw_alt.strip_suffix(" (audio)") {
        (MediaKind::Audio, stem.trim())
    } else if let Some(stem) = raw_alt.strip_suffix(" (video)") {
        (MediaKind::Video, stem.trim())
    } else if let Some(stem) = raw_alt.strip_suffix(" (image)") {
        (MediaKind::Image, stem.trim())
    } else {
        (MediaKind::Image, raw_alt)
    };
    let caption = if caption_raw.is_empty() || (media_kind != MediaKind::Image && caption_raw == "media") {
        None
    } else {
        Some(caption_raw.to_owned())
    };
    Some((media_kind, src, caption))
}

fn compare_image_src(img: &CompareImage) -> String {
    if let Some(url) = img.url.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        url.to_owned()
    } else if let Some(att) = img.attachment.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        format!("/api/v1/attachment/{att}")
    } else {
        String::new()
    }
}

fn compare_spec_to_block_kind(spec: CompareSpec) -> BlockKind {
    let before_label = spec
        .before
        .as_ref()
        .and_then(|b| b.label.as_deref())
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("Before")
        .to_owned();
    let after_label = spec
        .after
        .as_ref()
        .and_then(|a| a.label.as_deref())
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("After")
        .to_owned();
    let before_asset = spec.before.as_ref().map(compare_image_src).unwrap_or_default();
    let after_asset = spec
        .after
        .as_ref()
        .or(if spec.before.is_none() { spec.image.as_ref() } else { None })
        .map(compare_image_src)
        .unwrap_or_default();
    BlockKind::Compare {
        title: spec.title.filter(|s| !s.trim().is_empty()),
        before_label,
        after_label,
        before_asset,
        after_asset,
        annotations: None,
    }
}

fn parse_compare_comment(trimmed: &str) -> Option<BlockKind> {
    let inner = trimmed.strip_prefix("<!-- compare:")?.strip_suffix("-->")?.trim();
    if inner.starts_with('{')
        && let Some(spec) = parse_compare_spec(inner)
    {
        return Some(compare_spec_to_block_kind(spec));
    }
    if let Some((raw_title, labels)) = inner.rsplit_once('(')
        && let Some(labels_inner) = labels.strip_suffix(')')
        && let Some((before_raw, after_raw)) = labels_inner.split_once(" vs ")
    {
        let title_trimmed = raw_title.trim();
        return Some(BlockKind::Compare {
            title: (!title_trimmed.is_empty() && title_trimmed != "diff").then(|| title_trimmed.to_owned()),
            before_label: before_raw.trim().to_owned(),
            after_label: after_raw.trim().to_owned(),
            before_asset: String::new(),
            after_asset: String::new(),
            annotations: None,
        });
    }
    Some(BlockKind::Compare {
        title: (!inner.is_empty() && inner != "diff").then(|| inner.to_owned()),
        before_label: "Before".to_owned(),
        after_label: "After".to_owned(),
        before_asset: String::new(),
        after_asset: String::new(),
        annotations: None,
    })
}

fn parse_column_width_ratio(header: &str) -> Option<JsNumber> {
    let rest = header.trim().strip_prefix("::: column")?.trim();
    let cleaned = rest.trim_start_matches('{').trim_end_matches('}').trim();
    for token in cleaned.split_whitespace() {
        if let Some(raw_val) = token.strip_prefix("width=") {
            let unquoted = raw_val.trim_matches('"').trim_matches('\'');
            if let Ok(parsed) = unquoted.parse::<f64>()
                && parsed.is_finite()
                && parsed > 0.0
            {
                return Some(JsNumber(parsed));
            }
        }
    }
    None
}

fn format_column_width_ratio(ratio: JsNumber) -> String {
    let v = ratio.get();
    if v.fract().abs() < 1e-6 {
        format!("{}", v.round() as i64)
    } else {
        format!("{v}")
    }
}

/// Issues an `issueList` block shows when it names no limit.
pub const ISSUE_LIST_DEFAULT_LIMIT: u32 = 10;

/// The issues an `issueList` block shows: its repo, status and tag narrow them, open ones only unless it names a
/// closed status, at most its limit.
pub fn issue_list_issues(all: &[Issue], repo: Option<&str>, status: Option<IssueStatus>, tag: Option<&str>, limit: Option<u32>) -> Vec<Issue> {
    let present = |v: Option<&str>| v.map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned);
    let filter = IssueFilter {
        status,
        repo: present(repo),
        tag: present(tag),
        limit: Some(i64::from(limit.filter(|n| *n > 0).unwrap_or(ISSUE_LIST_DEFAULT_LIMIT))),
        ..IssueFilter::default()
    };
    crate::status::pick_issues(all, &filter, 0)
}

/// The lines of a `::: column` body up to its closing `:::`, skipping fenced code and nested directives; returns the
/// body and the index after the closing line.
fn take_fenced_body<'a>(lines: &[&'a str], mut i: usize) -> (Vec<&'a str>, usize) {
    let mut body = Vec::new();
    let mut in_fence = false;
    let mut nested_depth = 0usize;
    while i < lines.len() {
        let cur = lines[i];
        let cur_trimmed = cur.trim();
        if cur_trimmed.starts_with("```") {
            in_fence = !in_fence;
        }
        if !in_fence {
            if cur_trimmed.starts_with("::: ") {
                nested_depth += 1;
            } else if cur_trimmed == ":::" {
                if nested_depth == 0 {
                    return (body, i + 1);
                }
                nested_depth -= 1;
            }
        }
        body.push(cur);
        i += 1;
    }
    (body, i)
}

/// Reads one Markdown list line (`- a`, `* a`, `1. a`, `2) a`, `- [ ] a`, `- [x] a`) as its indent width and item.
fn parse_list_line(line: &str) -> Option<(usize, BlockKind)> {
    let indent: usize = line
        .chars()
        .take_while(|c| *c == ' ' || *c == '\t')
        .map(|c| if c == '\t' { 4 } else { 1 })
        .sum();
    let trimmed = line.trim();
    if let Some(rest) = trimmed.strip_prefix("- [x] ").or_else(|| trimmed.strip_prefix("- [X] ")) {
        return Some((
            indent,
            BlockKind::Todo {
                checked: true,
                text: rest.trim().to_owned(),
            },
        ));
    }
    if let Some(rest) = trimmed.strip_prefix("- [ ] ") {
        return Some((
            indent,
            BlockKind::Todo {
                checked: false,
                text: rest.trim().to_owned(),
            },
        ));
    }
    if let Some(rest) = trimmed.strip_prefix("- ").or_else(|| trimmed.strip_prefix("* ")) {
        return Some((indent, BlockKind::Bulleted { text: rest.trim().to_owned() }));
    }
    let digits = trimmed.bytes().take_while(u8::is_ascii_digit).count();
    if (1..=9).contains(&digits)
        && let Some(rest) = trimmed[digits..].strip_prefix(". ").or_else(|| trimmed[digits..].strip_prefix(") "))
    {
        return Some((indent, BlockKind::Numbered { text: rest.trim().to_owned() }));
    }
    None
}

/// Turns list items read in line order into a tree: an item indented deeper than the item before it becomes a child.
fn nest_list_items(items: Vec<(usize, DocBlock)>) -> Vec<DocBlock> {
    let mut out: Vec<(DocBlock, Vec<(usize, DocBlock)>)> = Vec::new();
    let mut base: Option<usize> = None;
    for (indent, block) in items {
        match (base, out.last_mut()) {
            (Some(b), Some((_, nested))) if indent > b => nested.push((indent, block)),
            _ => {
                base = Some(base.map_or(indent, |b| b.min(indent)));
                out.push((block, Vec::new()));
            }
        }
    }
    out.into_iter()
        .map(|(mut block, nested)| {
            if !nested.is_empty() {
                block.children = Some(nest_list_items(nested));
            }
            block
        })
        .collect()
}

/// Whether `kind` is one item of a Markdown list (bulleted, numbered or todo).
fn is_list_item(kind: &BlockKind) -> bool {
    matches!(kind, BlockKind::Bulleted { .. } | BlockKind::Numbered { .. } | BlockKind::Todo { .. })
}

/// The number each sibling shows: a `numbered` block counts on from the `numbered` block right before it, starting
/// at 1; every other block is 0 and breaks the count.
pub fn list_ordinals<I: IntoIterator<Item = bool>>(numbered: I) -> Vec<u32> {
    let mut run = 0u32;
    numbered
        .into_iter()
        .map(|is_numbered| {
            run = if is_numbered { run + 1 } else { 0 };
            run
        })
        .collect()
}

/// [`list_ordinals`] for one sibling list of blocks.
pub fn block_list_ordinals(siblings: &[DocBlock]) -> Vec<u32> {
    list_ordinals(siblings.iter().map(|b| matches!(b.kind, BlockKind::Numbered { .. })))
}

/// Converts Markdown lines into a flat sequence of [`DocBlock`]s.
pub fn markdown_to_blocks(md: &str) -> Vec<DocBlock> {
    let mut idx = 1usize;
    let lines: Vec<&str> = md.lines().collect();
    parse_markdown_lines(&lines, &mut idx)
}

fn parse_markdown_lines(lines: &[&str], idx: &mut usize) -> Vec<DocBlock> {
    let mut blocks = Vec::new();
    let next_id = |counter: &mut usize| -> String {
        let id = format!("b{}", *counter);
        *counter += 1;
        id
    };

    let mut i = 0;
    while i < lines.len() {
        let line = lines[i];
        let trimmed = line.trim();
        if trimmed.is_empty() {
            i += 1;
            continue;
        }
        if trimmed == "::: columns" || trimmed.starts_with("::: columns ") {
            i += 1;
            let columns_id = next_id(idx);
            let mut columns = Vec::new();
            while i < lines.len() {
                let col_line = lines[i].trim();
                if col_line.is_empty() {
                    i += 1;
                    continue;
                }
                if col_line == ":::" {
                    i += 1;
                    break;
                }
                if col_line == "::: column" || col_line.starts_with("::: column ") || col_line.starts_with("::: column{") {
                    let width_ratio = parse_column_width_ratio(col_line);
                    let column_id = next_id(idx);
                    i += 1;
                    let (col_lines, next) = take_fenced_body(lines, i);
                    i = next;
                    let col_blocks = parse_markdown_lines(&col_lines, idx);
                    columns.push(DocBlock {
                        id: column_id,
                        kind: BlockKind::Column { width_ratio },
                        collapsed: None,
                        children: (!col_blocks.is_empty()).then_some(col_blocks),
                    });
                    continue;
                }
                i += 1;
            }
            if !columns.is_empty() {
                blocks.push(DocBlock {
                    id: columns_id,
                    kind: BlockKind::Columns,
                    collapsed: None,
                    children: Some(columns),
                });
            }
            continue;
        }
        if let Some(title) = trimmed.strip_prefix("<details") {
            let open = title.trim_start().starts_with("open");
            i += 1;
            let mut summary = String::new();
            let mut body = Vec::new();
            let mut depth = 0usize;
            let mut in_fence = false;
            while i < lines.len() {
                let cur = lines[i];
                let t = cur.trim();
                i += 1;
                if t.starts_with("```") {
                    in_fence = !in_fence;
                }
                if !in_fence {
                    if t.starts_with("<details") {
                        depth += 1;
                    } else if t == "</details>" {
                        if depth == 0 {
                            break;
                        }
                        depth -= 1;
                    } else if depth == 0
                        && summary.is_empty()
                        && body.is_empty()
                        && let Some(inner) = t.strip_prefix("<summary>").and_then(|r| r.strip_suffix("</summary>"))
                    {
                        summary = inner.trim().to_owned();
                        continue;
                    }
                }
                body.push(cur);
            }
            let toggle_id = next_id(idx);
            let children = parse_markdown_lines(&body, idx);
            blocks.push(DocBlock {
                id: toggle_id,
                kind: BlockKind::Toggle { title: summary },
                collapsed: (!open).then_some(true),
                children: (!children.is_empty()).then_some(children),
            });
            continue;
        }
        if trimmed == "---" || trimmed == "***" {
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Divider,
                collapsed: None,
                children: None,
            });
            i += 1;
            continue;
        }
        if let Some(rest_after_open) = trimmed.strip_prefix("$$") {
            let expression = if let Some(inline) = rest_after_open.strip_suffix("$$")
                && !rest_after_open.is_empty()
            {
                i += 1;
                inline.trim().to_owned()
            } else {
                i += 1;
                let mut expr_lines = Vec::new();
                while i < lines.len() && !lines[i].trim().starts_with("$$") {
                    expr_lines.push(lines[i]);
                    i += 1;
                }
                if i < lines.len() {
                    i += 1;
                }
                expr_lines.join("\n").trim().to_owned()
            };
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Math {
                    expression,
                    display: Some(true),
                },
                collapsed: None,
                children: None,
            });
            continue;
        }
        if let Some(fence_lang) = trimmed.strip_prefix("```") {
            let lang = Some(fence_lang.trim()).filter(|s| !s.is_empty()).map(str::to_owned);
            i += 1;
            let mut code_lines = Vec::new();
            while i < lines.len() && !lines[i].trim_start().starts_with("```") {
                code_lines.push(lines[i]);
                i += 1;
            }
            if i < lines.len() {
                i += 1;
            }
            let code = code_lines.join("\n");
            if lang.as_deref().is_some_and(|l| l.eq_ignore_ascii_case("compare"))
                && let Some(spec) = parse_compare_spec(&code)
            {
                blocks.push(DocBlock {
                    id: next_id(idx),
                    kind: compare_spec_to_block_kind(spec),
                    collapsed: None,
                    children: None,
                });
                continue;
            }
            if let Some(raw_lang) = lang.as_deref() {
                let mut parts = raw_lang.splitn(2, char::is_whitespace);
                let head = parts.next().unwrap_or("");
                if head.eq_ignore_ascii_case("svg-artifact") || head.eq_ignore_ascii_case("svgartifact") {
                    let title = parts.next().map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned);
                    if let Ok(parsed) = serde_json::from_str::<DocBlock>(&code)
                        && matches!(parsed.kind, BlockKind::SvgArtifact { .. })
                    {
                        blocks.push(DocBlock {
                            id: next_id(idx),
                            kind: parsed.kind,
                            collapsed: None,
                            children: None,
                        });
                    } else {
                        blocks.push(DocBlock {
                            id: next_id(idx),
                            kind: BlockKind::SvgArtifact {
                                title,
                                svg_markup: code,
                                steps: None,
                                annotations: None,
                                widget_spec: None,
                            },
                            collapsed: None,
                            children: None,
                        });
                    }
                    continue;
                }
                if head.eq_ignore_ascii_case("embed") {
                    if let Ok(parsed) = serde_json::from_str::<DocBlock>(&code)
                        && matches!(parsed.kind, BlockKind::Embed { .. })
                    {
                        blocks.push(DocBlock {
                            id: next_id(idx),
                            kind: parsed.kind,
                            collapsed: None,
                            children: None,
                        });
                    } else {
                        let url = code.lines().map(str::trim).find(|l| !l.is_empty()).unwrap_or("").to_owned();
                        let meta = super::embed::parse_embed_url(&url).ok();
                        blocks.push(DocBlock {
                            id: next_id(idx),
                            kind: BlockKind::Embed {
                                url,
                                mode: None,
                                meta,
                                caption: None,
                            },
                            collapsed: None,
                            children: None,
                        });
                    }
                    continue;
                }
                if head.eq_ignore_ascii_case("dolly") || head.eq_ignore_ascii_case("motion-scene") {
                    let title = parts.next().map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned);
                    blocks.push(DocBlock {
                        id: next_id(idx),
                        kind: BlockKind::MotionScene {
                            title,
                            source: code,
                            duration_secs: None,
                            poster_time_secs: None,
                            height: None,
                            autoplay: None,
                            loop_playback: None,
                        },
                        collapsed: None,
                        children: None,
                    });
                    continue;
                }
            }
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Code { language: lang, code },
                collapsed: None,
                children: None,
            });
            continue;
        }
        if trimmed.starts_with("<!-- compare:")
            && let Some(compare_kind) = parse_compare_comment(trimmed)
        {
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: compare_kind,
                collapsed: None,
                children: None,
            });
            i += 1;
            continue;
        }
        if let Some((media_kind, src, caption)) = parse_standalone_markdown_image(trimmed) {
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Media {
                    media_kind,
                    src,
                    caption,
                    annotations: None,
                },
                collapsed: None,
                children: None,
            });
            i += 1;
            continue;
        }
        if let Some(headers) = parse_pipe_row(trimmed)
            && i + 1 < lines.len()
            && let Some(aligns) = parse_table_separator(lines[i + 1], headers.len())
        {
            i += 2;
            let mut rows = Vec::new();
            while i < lines.len()
                && !lines[i].trim().is_empty()
                && let Some(mut row) = parse_pipe_row(lines[i])
            {
                row.resize(headers.len(), String::new());
                row.truncate(headers.len());
                rows.push(row);
                i += 1;
            }
            let alignments = aligns
                .iter()
                .any(Option::is_some)
                .then(|| aligns.iter().map(|a| a.unwrap_or(ColumnAlign::Left)).collect());
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Table {
                    headers,
                    rows,
                    alignments,
                    column_widths: None,
                    row_heights: None,
                },
                collapsed: None,
                children: None,
            });
            continue;
        }
        if trimmed.starts_with("> ") || trimmed == ">" {
            let mut quote_lines = Vec::new();
            while i < lines.len() {
                let t = lines[i].trim();
                if let Some(rest) = t.strip_prefix("> ") {
                    quote_lines.push(rest.trim_end().to_owned());
                    i += 1;
                } else if t == ">" {
                    quote_lines.push(String::new());
                    i += 1;
                } else {
                    break;
                }
            }
            let attribution = quote_lines
                .last()
                .and_then(|last| last.strip_prefix("— ").or_else(|| last.strip_prefix("-- ")))
                .map(|s| s.trim().to_owned())
                .filter(|s| !s.is_empty());
            if attribution.is_some() {
                quote_lines.pop();
            }
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Quote {
                    text: quote_lines.join("\n"),
                    attribution,
                },
                collapsed: None,
                children: None,
            });
            continue;
        }
        let hash_count = trimmed.bytes().take_while(|&b| b == b'#').count();
        if (1..=3).contains(&hash_count) && trimmed.as_bytes().get(hash_count) == Some(&b' ') {
            blocks.push(DocBlock {
                id: next_id(idx),
                kind: BlockKind::Heading {
                    level: hash_count as u8,
                    text: trimmed[hash_count + 1..].trim().to_owned(),
                },
                collapsed: None,
                children: None,
            });
            i += 1;
            continue;
        }
        if parse_list_line(line).is_some() {
            let mut items = Vec::new();
            while i < lines.len() {
                if let Some((indent, kind)) = parse_list_line(lines[i]) {
                    items.push((
                        indent,
                        DocBlock {
                            id: next_id(idx),
                            kind,
                            collapsed: None,
                            children: None,
                        },
                    ));
                    i += 1;
                    continue;
                }
                // A blank line inside a list keeps the run going when another item follows it.
                let next_item = lines[i..].iter().position(|l| !l.trim().is_empty());
                if lines[i].trim().is_empty() && next_item.is_some_and(|off| parse_list_line(lines[i + off]).is_some()) {
                    i += next_item.unwrap_or(0);
                    continue;
                }
                break;
            }
            blocks.extend(nest_list_items(items));
            continue;
        }

        let mut para = vec![line.trim_end()];
        i += 1;
        while i < lines.len() {
            let t = lines[i].trim();
            if t.is_empty()
                || t.starts_with('#')
                || t.starts_with("```")
                || t.starts_with("$$")
                || t == "::: columns"
                || t.starts_with("::: columns ")
                || t.starts_with("> ")
                || t == ">"
                || parse_list_line(lines[i]).is_some()
                || t.starts_with("<details")
                || t == "---"
                || t == "***"
                || parse_standalone_markdown_image(t).is_some()
                || (t.starts_with("<!-- compare:") && parse_compare_comment(t).is_some())
                || (parse_pipe_row(t).is_some()
                    && i + 1 < lines.len()
                    && parse_pipe_row(t).is_some_and(|h| parse_table_separator(lines[i + 1], h.len()).is_some()))
            {
                break;
            }
            para.push(lines[i].trim_end());
            i += 1;
        }
        blocks.push(DocBlock {
            id: next_id(idx),
            kind: BlockKind::Prose { text: para.join("\n") },
            collapsed: None,
            children: None,
        });
    }
    blocks
}

/// Indents every non-empty line of `text` by `pad` spaces.
fn indent_lines(text: &str, pad: usize) -> String {
    let prefix = " ".repeat(pad);
    text.lines()
        .map(|l| if l.is_empty() { String::new() } else { format!("{prefix}{l}") })
        .collect::<Vec<_>>()
        .join("\n")
}

/// One list item and its nested children as Markdown lines; children indent under the item's marker.
fn list_item_markdown(block: &DocBlock, ordinal: u32) -> String {
    let (marker, text) = match &block.kind {
        BlockKind::Bulleted { text } => ("- ".to_owned(), text),
        BlockKind::Numbered { text } => (format!("{}. ", ordinal.max(1)), text),
        BlockKind::Todo { checked, text } => (if *checked { "- [x] " } else { "- [ ] " }.to_owned(), text),
        _ => return String::new(),
    };
    let mut out = format!("{marker}{text}");
    if let Some(children) = block.children.as_deref().filter(|c| !c.is_empty()) {
        let pad = if matches!(block.kind, BlockKind::Numbered { .. }) { marker.len() } else { 2 };
        out.push('\n');
        out.push_str(&indent_lines(&blocks_to_markdown(children), pad));
    }
    out
}

/// A rendered Markdown part and whether it is a list item, which joins its list neighbours with a single newline.
struct MarkdownPart {
    list_item: bool,
    text: String,
}

fn push_block_markdown(block: &DocBlock, ordinal: u32, out: &mut Vec<MarkdownPart>) {
    if is_list_item(&block.kind) {
        out.push(MarkdownPart {
            list_item: true,
            text: list_item_markdown(block, ordinal),
        });
        return;
    }
    let mut parts = Vec::new();
    let mut children_inline = false;
    push_block_body_markdown(block, &mut parts, &mut children_inline);
    out.extend(parts.into_iter().map(|text| MarkdownPart { list_item: false, text }));
    if !children_inline && let Some(children) = &block.children {
        let ordinals = block_list_ordinals(children);
        for (child, n) in children.iter().zip(ordinals) {
            push_block_markdown(child, n, out);
        }
    }
}

/// Writes a non-list block's own Markdown; sets `children_inline` when that Markdown already holds its children.
fn push_block_body_markdown(block: &DocBlock, out: &mut Vec<String>, children_inline: &mut bool) {
    let children = block.children.as_deref().unwrap_or(&[]);
    match &block.kind {
        BlockKind::Prose { text } => {
            if !text.trim().is_empty() {
                out.push(text.clone());
            }
        }
        BlockKind::Heading { level, text } => {
            let hashes = "#".repeat(usize::from((*level).clamp(1, 6)));
            out.push(format!("{hashes} {text}"));
        }
        BlockKind::Bulleted { .. } | BlockKind::Numbered { .. } | BlockKind::Todo { .. } => {}
        BlockKind::Callout { title, text, .. } => {
            if let Some(t) = title {
                out.push(format!("> **{t}**\n> {text}"));
            } else {
                out.push(format!("> {text}"));
            }
        }
        BlockKind::Code { language, code } => {
            let lang = language.as_deref().unwrap_or("");
            out.push(format!("```{lang}\n{code}\n```"));
        }
        BlockKind::Divider | BlockKind::PageBreak { .. } => out.push("---".to_owned()),
        BlockKind::BaseEmbed { note_id, .. } => out.push(format!("![[note:{note_id}]]")),
        BlockKind::IssueCard { issue_id } => out.push(format!("![[issue:{issue_id}]]")),
        BlockKind::IssueList { repo, .. } => {
            let label = repo.as_deref().unwrap_or("all");
            out.push(format!("<!-- issue-list:{label} -->"));
        }
        BlockKind::Kpi { items } => {
            let lines: Vec<String> = items.iter().map(|it| format!("- **{}**: {}", it.label, it.value)).collect();
            out.push(lines.join("\n"));
        }
        BlockKind::Diagram { source, .. } => out.push(format!("```mermaid\n{source}\n```")),
        BlockKind::Chart { title, .. } => {
            out.push(format!("<!-- chart:{} -->", title.as_deref().unwrap_or("chart")));
        }
        BlockKind::Compare {
            title,
            before_label,
            after_label,
            before_asset,
            after_asset,
            ..
        } => {
            if !before_asset.trim().is_empty() || !after_asset.trim().is_empty() {
                let spec = serde_json::json!({
                    "title": title,
                    "before": { "url": before_asset, "label": before_label },
                    "after": { "url": after_asset, "label": after_label },
                });
                out.push(format!("```compare\n{}\n```", serde_json::to_string_pretty(&spec).unwrap_or_default()));
            } else {
                out.push(format!(
                    "<!-- compare:{} ({before_label} vs {after_label}) -->",
                    title.as_deref().unwrap_or("diff")
                ));
            }
        }
        BlockKind::Media {
            media_kind,
            src,
            caption,
            annotations,
        } => {
            let mut md = if *media_kind == MediaKind::Image {
                format!("![{}]({src})", caption.as_deref().unwrap_or(""))
            } else {
                format!("![{} ({})]({src})", caption.as_deref().unwrap_or("media"), media_kind.as_str())
            };
            if let Some(anns) = annotations
                && !anns.is_empty()
            {
                for ann in anns {
                    md.push_str(&format!(
                        "\n- [#{} {} · {}] {}",
                        ann.number,
                        ann.severity.as_str(),
                        ann.status.as_str(),
                        ann.title
                    ));
                }
            }
            out.push(md);
        }
        BlockKind::Preview { title, entry, .. } => {
            out.push(format!("<!-- preview:{} ({entry}) -->", title.as_deref().unwrap_or("preview")));
        }
        BlockKind::Columns => {
            *children_inline = true;
            let mut lines = vec!["::: columns".to_owned()];
            for col in children {
                let width_ratio = match col.kind {
                    BlockKind::Column { width_ratio } => width_ratio,
                    _ => None,
                };
                lines.push(match width_ratio {
                    Some(ratio) => format!("::: column width={}", format_column_width_ratio(ratio)),
                    None => "::: column".to_owned(),
                });
                let inner = match col.kind {
                    BlockKind::Column { .. } => blocks_to_markdown(col.children.as_deref().unwrap_or(&[])),
                    _ => blocks_to_markdown(std::slice::from_ref(col)),
                };
                if !inner.is_empty() {
                    lines.push(inner);
                }
                lines.push(":::".to_owned());
            }
            lines.push(":::".to_owned());
            out.push(lines.join("\n"));
        }
        BlockKind::Column { .. } => {}
        BlockKind::Quote { text, attribution } => {
            let mut lines: Vec<String> = text.lines().map(|l| format!("> {l}")).collect();
            if lines.is_empty() {
                lines.push(">".to_owned());
            }
            if let Some(attr) = attribution.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                lines.push(format!("> — {attr}"));
            }
            out.push(lines.join("\n"));
        }
        BlockKind::Toggle { title } => {
            *children_inline = true;
            let open = if block.collapsed == Some(true) { "<details>" } else { "<details open>" };
            let body = blocks_to_markdown(children);
            if body.is_empty() {
                out.push(format!("{open}\n<summary>{title}</summary>\n</details>"));
            } else {
                out.push(format!("{open}\n<summary>{title}</summary>\n\n{body}\n</details>"));
            }
        }
        BlockKind::Table { headers, rows, alignments, .. } => {
            if !headers.is_empty() {
                let cells = |row: &[String]| {
                    (0..headers.len())
                        .map(|idx| format_table_cell(row.get(idx).map(String::as_str).unwrap_or("")))
                        .collect::<Vec<_>>()
                        .join(" | ")
                };
                let mut table_lines = vec![format!("| {} |", cells(headers))];
                let sep: Vec<&str> = (0..headers.len())
                    .map(|idx| match alignments.as_ref().and_then(|a| a.get(idx)) {
                        Some(ColumnAlign::Left) => ":---",
                        Some(ColumnAlign::Center) => ":---:",
                        Some(ColumnAlign::Right) => "---:",
                        None => "---",
                    })
                    .collect();
                table_lines.push(format!("| {} |", sep.join(" | ")));
                for row in rows {
                    table_lines.push(format!("| {} |", cells(row)));
                }
                out.push(table_lines.join("\n"));
            }
        }
        BlockKind::Bookmark { url, title, description } => {
            let label = title.as_deref().filter(|s| !s.is_empty()).unwrap_or(url);
            match description.as_deref().filter(|s| !s.is_empty()) {
                Some(desc) => out.push(format!("[{label}]({url}) — {desc}")),
                None => out.push(format!("[{label}]({url})")),
            }
        }
        BlockKind::Toc { .. } => out.push("<!-- toc -->".to_owned()),
        BlockKind::Math { expression, display } => {
            if display.unwrap_or(true) {
                out.push(format!("$$\n{expression}\n$$"));
            } else {
                out.push(format!("${expression}$"));
            }
        }
        BlockKind::SvgArtifact {
            title,
            svg_markup,
            steps,
            annotations,
            widget_spec,
        } => {
            if steps.is_some() || annotations.is_some() || widget_spec.is_some() {
                let raw = serde_json::to_string_pretty(block).unwrap_or_else(|_| svg_markup.clone());
                out.push(format!("```svg-artifact\n{raw}\n```"));
            } else if let Some(t) = title.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                out.push(format!("```svg-artifact {t}\n{svg_markup}\n```"));
            } else {
                out.push(format!("```svg-artifact\n{svg_markup}\n```"));
            }
        }
        BlockKind::Embed { .. } => {
            let raw = serde_json::to_string_pretty(block).unwrap_or_default();
            out.push(format!("```embed\n{raw}\n```"));
        }
        BlockKind::MotionScene { title, source, .. } => {
            if let Some(t) = title.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                out.push(format!("```dolly {t}\n{source}\n```"));
            } else {
                out.push(format!("```dolly\n{source}\n```"));
            }
        }
        BlockKind::Widget { .. } => {
            let raw = serde_json::to_string_pretty(block).unwrap_or_default();
            out.push(format!("```widget\n{raw}\n```"));
        }
    }
}

/// Renders structured [`DocBlock`]s into readable Markdown (used for AI export / link extraction). Adjacent list
/// items form one tight list and nest by indent; toggles and columns hold their children; other blocks' children
/// follow them.
pub fn blocks_to_markdown(blocks: &[DocBlock]) -> String {
    let mut parts = Vec::new();
    for (block, n) in blocks.iter().zip(block_list_ordinals(blocks)) {
        push_block_markdown(block, n, &mut parts);
    }
    let mut out = String::new();
    let mut prev_list = false;
    for part in parts.into_iter().filter(|p| !p.text.is_empty()) {
        if !out.is_empty() {
            out.push_str(if prev_list && part.list_item { "\n" } else { "\n\n" });
        }
        out.push_str(&part.text);
        prev_list = part.list_item;
    }
    out
}

/// Visits every [`DocBlock`] in pre-order, parents before their `children`.
pub fn visit_blocks<F>(blocks: &[DocBlock], f: &mut F)
where
    F: FnMut(&DocBlock),
{
    for block in blocks {
        f(block);
        if let Some(children) = &block.children {
            visit_blocks(children, f);
        }
    }
}

/// Visits every [`DocBlock`] mutably in pre-order, parents before their `children`.
pub fn visit_blocks_mut<F>(blocks: &mut [DocBlock], f: &mut F)
where
    F: FnMut(&mut DocBlock),
{
    for block in blocks {
        f(block);
        if let Some(children) = &mut block.children {
            visit_blocks_mut(children, f);
        }
    }
}

fn collect_block_links(block: &DocBlock, out: &mut Vec<NoteLinkRef>) {
    match &block.kind {
        BlockKind::BaseEmbed { note_id, .. } => out.push(NoteLinkRef {
            kind: EntityKind::Note,
            id: note_id.clone(),
            relation: RelationKind::Embed,
            title: None,
        }),
        BlockKind::IssueCard { issue_id } => out.push(NoteLinkRef {
            kind: EntityKind::Issue,
            id: issue_id.clone(),
            relation: RelationKind::Embed,
            title: None,
        }),
        BlockKind::Prose { text }
        | BlockKind::Heading { text, .. }
        | BlockKind::Bulleted { text }
        | BlockKind::Numbered { text }
        | BlockKind::Todo { text, .. }
        | BlockKind::Quote { text, .. }
        | BlockKind::Toggle { title: text } => {
            out.extend(extract_markdown_links(text));
        }
        BlockKind::Callout { title, text, .. } => {
            if let Some(title_text) = title {
                out.extend(extract_markdown_links(title_text));
            }
            out.extend(extract_markdown_links(text));
        }
        BlockKind::Table { headers, rows, .. } => {
            for h in headers {
                out.extend(extract_markdown_links(h));
            }
            for row in rows {
                for cell in row {
                    out.extend(extract_markdown_links(cell));
                }
            }
        }
        BlockKind::Media { annotations, .. } | BlockKind::Compare { annotations, .. } => {
            if let Some(anns) = annotations {
                out.extend(extract_annotation_links(anns));
            }
        }
        BlockKind::SvgArtifact { annotations, .. } => {
            if let Some(anns) = annotations {
                for ann in anns {
                    out.extend(extract_markdown_links(&ann.detail));
                    if let Some(link) = &ann.link {
                        out.extend(extract_markdown_links(link));
                    }
                }
            }
        }
        BlockKind::Columns
        | BlockKind::Column { .. }
        | BlockKind::Code { .. }
        | BlockKind::Kpi { .. }
        | BlockKind::Chart { .. }
        | BlockKind::Diagram { .. }
        | BlockKind::Preview { .. }
        | BlockKind::IssueList { .. }
        | BlockKind::PageBreak { .. }
        | BlockKind::Bookmark { .. }
        | BlockKind::Embed { .. }
        | BlockKind::Toc { .. }
        | BlockKind::Math { .. }
        | BlockKind::MotionScene { .. }
        | BlockKind::Widget { .. }
        | BlockKind::Divider => {}
    }
}

/// Extracts deduplicated outgoing note/issue links from structured doc blocks.
pub fn extract_doc_links(blocks: &[DocBlock]) -> Vec<NoteLinkRef> {
    let mut raw = Vec::new();
    visit_blocks(blocks, &mut |block| collect_block_links(block, &mut raw));
    dedup_links(raw)
}

fn insert_block_rec(blocks: &mut Vec<DocBlock>, block: &DocBlock, after_id: &str) -> bool {
    for idx in 0..blocks.len() {
        if blocks[idx].id == after_id {
            blocks.insert(idx + 1, block.clone());
            return true;
        }
        if let Some(children) = &mut blocks[idx].children
            && insert_block_rec(children, block, after_id)
        {
            return true;
        }
    }
    false
}

fn remove_block_rec(blocks: &mut Vec<DocBlock>, target_id: &str) -> Option<DocBlock> {
    if let Some(pos) = blocks.iter().position(|b| b.id == target_id) {
        return Some(blocks.remove(pos));
    }
    for block in blocks.iter_mut() {
        if let Some(children) = &mut block.children
            && let Some(found) = remove_block_rec(children, target_id)
        {
            return Some(found);
        }
    }
    None
}

/// Inserts `block` as a child of `parent_id` (or at the top level) right after `after_block_id`, or first when
/// `after_block_id` is none; false when the parent is missing.
fn insert_at_target(blocks: &mut Vec<DocBlock>, block: DocBlock, parent_id: Option<&str>, after_block_id: Option<&str>) -> bool {
    let Some(pid) = parent_id else {
        match after_block_id {
            Some(aid) => {
                if let Some(pos) = blocks.iter().position(|b| b.id == aid) {
                    blocks.insert(pos + 1, block);
                } else if !insert_block_rec(blocks, &block, aid) {
                    blocks.push(block);
                }
            }
            None => blocks.insert(0, block),
        }
        return true;
    };
    let mut block = Some(block);
    let mut inserted = false;
    visit_blocks_mut(blocks, &mut |cur| {
        if inserted || cur.id != pid {
            return;
        }
        let Some(block) = block.take() else { return };
        let children = cur.children.get_or_insert_with(Vec::new);
        match after_block_id.map(|aid| children.iter().position(|b| b.id == aid)) {
            Some(Some(pos)) => children.insert(pos + 1, block),
            Some(None) => children.push(block),
            None => children.insert(0, block),
        }
        inserted = true;
    });
    inserted
}

/// Applies granular [`DocMutationOp`]s onto `blocks` in place.
pub fn apply_doc_ops_to_blocks(blocks: &mut Vec<DocBlock>, ops: &[DocMutationOp]) -> Result<(), String> {
    for op in ops {
        match op {
            DocMutationOp::InsertBlock {
                block,
                parent_id,
                after_block_id,
            } => {
                let _ = remove_block_rec(blocks, &block.id);
                if !insert_at_target(blocks, block.clone(), parent_id.as_deref(), after_block_id.as_deref()) {
                    return Err(format!("target parent `{}` not found", parent_id.as_deref().unwrap_or("")));
                }
            }
            DocMutationOp::UpdateBlock { block } => {
                let mut updated = false;
                visit_blocks_mut(blocks, &mut |cur| {
                    if !updated && cur.id == block.id {
                        *cur = block.clone();
                        updated = true;
                    }
                });
                if !updated {
                    return Err(format!("block `{}` not found for update", block.id));
                }
            }
            DocMutationOp::MoveBlock {
                block_id,
                parent_id,
                after_block_id,
            } => {
                let Some(moved) = remove_block_rec(blocks, block_id) else {
                    return Err(format!("block `{block_id}` not found for move"));
                };
                if !insert_at_target(blocks, moved, parent_id.as_deref(), after_block_id.as_deref()) {
                    return Err(format!("target parent `{}` not found", parent_id.as_deref().unwrap_or("")));
                }
            }
            DocMutationOp::DeleteBlock { block_id } => {
                let _ = remove_block_rec(blocks, block_id);
            }
            DocMutationOp::TextDiff {
                block_id,
                offset,
                delete_count,
                insert,
            } => {
                let mut found = false;
                visit_blocks_mut(blocks, &mut |cur| {
                    if !found
                        && cur.id == *block_id
                        && let Some(text) = cur.kind.primary_text_mut()
                    {
                        let char_len = text.chars().count();
                        let start_ch = (*offset as usize).min(char_len);
                        let end_ch = (start_ch + (*delete_count as usize)).min(char_len);
                        let start_byte = text.char_indices().nth(start_ch).map_or(text.len(), |(b, _)| b);
                        let end_byte = text.char_indices().nth(end_ch).map_or(text.len(), |(b, _)| b);
                        text.replace_range(start_byte..end_byte, insert);
                        found = true;
                    }
                });
                if !found {
                    return Err(format!("text block `{block_id}` not found for textDiff"));
                }
            }
        }
    }
    Ok(())
}

/// Appends `block` after `after_block_id` when found, or at the end of `doc.blocks`.
pub fn append_block(doc: &mut DocDocument, mut block: DocBlock, after_block_id: Option<&str>) {
    let mut existing = std::collections::HashSet::new();
    visit_blocks(&doc.blocks, &mut |b| {
        existing.insert(b.id.clone());
    });
    if block.id.trim().is_empty() || existing.contains(&block.id) {
        let base = if block.id.trim().is_empty() { "b" } else { block.id.trim() }.to_owned();
        let mut seq = 2usize;
        while existing.contains(&format!("{base}_{seq}")) {
            seq += 1;
        }
        block.id = format!("{base}_{seq}");
    }
    if let Some(target_id) = after_block_id
        && insert_block_rec(&mut doc.blocks, &block, target_id)
    {
        return;
    }
    doc.blocks.push(block);
}

fn count_single_block_words(block: &DocBlock) -> (u32, u32) {
    let mut words = 0u32;
    let mut breaks = 0u32;
    match &block.kind {
        BlockKind::Prose { text }
        | BlockKind::Heading { text, .. }
        | BlockKind::Bulleted { text }
        | BlockKind::Numbered { text }
        | BlockKind::Todo { text, .. }
        | BlockKind::Toggle { title: text } => {
            words += text.split_whitespace().count() as u32;
        }
        BlockKind::Quote { text, attribution } => {
            words += text.split_whitespace().count() as u32;
            if let Some(attr) = attribution {
                words += attr.split_whitespace().count() as u32;
            }
        }
        BlockKind::Table { headers, rows, .. } => {
            for h in headers {
                words += h.split_whitespace().count() as u32;
            }
            for row in rows {
                for cell in row {
                    words += cell.split_whitespace().count() as u32;
                }
            }
        }
        BlockKind::Bookmark { title, description, .. } => {
            if let Some(t) = title {
                words += t.split_whitespace().count() as u32;
            }
            if let Some(d) = description {
                words += d.split_whitespace().count() as u32;
            }
        }
        BlockKind::Math { expression, .. } => {
            words += expression.split_whitespace().count() as u32;
        }
        BlockKind::Callout { title, text, .. } => {
            words += text.split_whitespace().count() as u32;
            if let Some(t) = title {
                words += t.split_whitespace().count() as u32;
            }
        }
        BlockKind::Code { code, .. } => {
            words += code.split_whitespace().count() as u32;
        }
        BlockKind::PageBreak { .. } => {
            breaks += 1;
        }
        BlockKind::SvgArtifact { title, annotations, .. } => {
            if let Some(t) = title {
                words += t.split_whitespace().count() as u32;
            }
            if let Some(anns) = annotations {
                for ann in anns {
                    words += ann.title.split_whitespace().count() as u32;
                    words += ann.detail.split_whitespace().count() as u32;
                }
            }
        }
        BlockKind::Embed { meta, caption, .. } => {
            if let Some(m) = meta {
                if let Some(t) = &m.title {
                    words += t.split_whitespace().count() as u32;
                }
                if let Some(d) = &m.description {
                    words += d.split_whitespace().count() as u32;
                }
            }
            if let Some(c) = caption {
                words += c.split_whitespace().count() as u32;
            }
        }
        BlockKind::MotionScene { title, .. } | BlockKind::Widget { title, .. } => {
            if let Some(t) = title {
                words += t.split_whitespace().count() as u32;
            }
        }
        BlockKind::Columns
        | BlockKind::Column { .. }
        | BlockKind::Kpi { .. }
        | BlockKind::Chart { .. }
        | BlockKind::Diagram { .. }
        | BlockKind::Compare { .. }
        | BlockKind::Media { .. }
        | BlockKind::Preview { .. }
        | BlockKind::BaseEmbed { .. }
        | BlockKind::IssueCard { .. }
        | BlockKind::IssueList { .. }
        | BlockKind::Toc { .. }
        | BlockKind::Divider => {}
    }
    (words, breaks)
}

fn count_words(blocks: &[DocBlock]) -> (u32, u32) {
    let mut words = 0u32;
    let mut breaks = 0u32;
    visit_blocks(blocks, &mut |block| {
        let (w, b) = count_single_block_words(block);
        words += w;
        breaks += b;
    });
    (words, breaks)
}

/// Projects a note directory's `structure/doc.json` into [`DocView`].
pub fn project_doc_view(note_id: &str, title: &str, files: &BTreeMap<String, Vec<u8>>) -> DocView {
    let blocks = if let Some(bytes) = files.get("structure/doc.json")
        && let Ok(raw) = std::str::from_utf8(bytes)
        && let Ok(doc) = parse_doc_document(raw)
    {
        doc.blocks
    } else {
        Vec::new()
    };

    let (word_count, page_breaks) = count_words(&blocks);
    let extracted_links = extract_doc_links(&blocks);
    let annotation_summary = doc_annotation_summary(&blocks);
    let title_echo_block_id = title_echo_block_id(title, &blocks);

    DocView {
        note_id: note_id.to_owned(),
        title: title.to_owned(),
        blocks,
        slide_count: page_breaks + 1,
        word_count,
        extracted_links,
        annotation_summary,
        title_echo_block_id,
    }
}

/// How alike two titles must read (common characters over their mean length) for the H1 to count as a repeat.
const TITLE_ECHO_LIKENESS: f64 = 0.8;

/// The doc's first block when it is an H1 that repeats `title` (same words, give or take punctuation and a few
/// characters): the title already says it, so the page folds it.
pub fn title_echo_block_id(title: &str, blocks: &[DocBlock]) -> Option<String> {
    let first = blocks.first()?;
    let BlockKind::Heading { level: 1, text } = &first.kind else {
        return None;
    };
    let squash = |s: &str| -> Vec<char> { s.chars().filter(|c| c.is_alphanumeric()).flat_map(char::to_lowercase).collect() };
    let (a, b) = (squash(title), squash(&crate::rules::plain_text(text)));
    if a.is_empty() || b.is_empty() {
        return None;
    }
    let likeness = 2.0 * common_subsequence_len(&a, &b) as f64 / (a.len() + b.len()) as f64;
    (likeness >= TITLE_ECHO_LIKENESS).then(|| first.id.clone())
}

fn common_subsequence_len(a: &[char], b: &[char]) -> usize {
    let mut row = vec![0usize; b.len() + 1];
    for &ca in a {
        let mut diag = 0;
        for (j, &cb) in b.iter().enumerate() {
            let above = row[j + 1];
            row[j + 1] = if ca == cb { diag + 1 } else { above.max(row[j]) };
            diag = above;
        }
    }
    row[b.len()]
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::CalloutTone;

    use super::*;

    #[test]
    fn an_opening_h1_that_repeats_the_title_is_marked_as_its_echo() {
        let h1 = |text: &str| DocBlock {
            id: "h".to_owned(),
            kind: BlockKind::Heading {
                level: 1,
                text: text.to_owned(),
            },
            collapsed: None,
            children: None,
        };
        let title = "研发与人事协同总纲：网关高可用与 Q4 入职";
        assert_eq!(
            title_echo_block_id(title, &[h1("研发与人事协同总纲：网关高可用改造与 Q4 入职规范")]).as_deref(),
            Some("h")
        );
        assert_eq!(title_echo_block_id("Release plan", &[h1("**Release** plan")]).as_deref(), Some("h"));
        assert_eq!(title_echo_block_id(title, &[h1("本周目标")]), None);
        assert_eq!(title_echo_block_id("", &[h1("Anything")]), None);
    }

    #[test]
    fn markdown_roundtrip_and_doc_view_projection() {
        let md = "# Roadmap\n\nShip [[note:n2]] and ![[issue:i5]].\n\n- [x] Proto\n- [ ] UI\n\n```rust\nfn main() {}\n```\n";
        let blocks = markdown_to_blocks(md);
        assert_eq!(blocks.len(), 5);
        let doc = DocDocument { version: 1, blocks };
        let json = serialize_doc_document(&doc).unwrap();
        let mut files = BTreeMap::new();
        files.insert("structure/doc.json".to_owned(), json.into_bytes());

        let view = project_doc_view("n1", "Roadmap", &files);
        assert_eq!(view.slide_count, 1);
        assert!(view.word_count >= 9);
        assert_eq!(view.extracted_links.len(), 2);
        assert_eq!(view.extracted_links[0].kind, EntityKind::Note);
        assert_eq!(view.extracted_links[1].relation, RelationKind::Embed);
    }

    #[test]
    fn table_cells_keep_escaped_pipes_code_spans_and_line_breaks_through_a_roundtrip() {
        let md = [
            "| **Step** | `Pipe \\| Code` | **Details** |",
            "| :--- | :---: | ---: |",
            "| **1. Smoke** | `a | b` | line one<br>line two |",
        ]
        .join("\n");
        let blocks = markdown_to_blocks(&md);
        assert_eq!(blocks.len(), 1);
        let BlockKind::Table { headers, rows, alignments, .. } = &blocks[0].kind else {
            panic!("expected a table, got {:?}", blocks[0].kind);
        };
        assert_eq!(headers, &["**Step**", "`Pipe | Code`", "**Details**"]);
        assert_eq!(alignments.as_deref(), Some(&[ColumnAlign::Left, ColumnAlign::Center, ColumnAlign::Right][..]));
        assert_eq!(rows[0], ["**1. Smoke**", "`a | b`", "line one\nline two"]);

        let again = markdown_to_blocks(&blocks_to_markdown(&blocks));
        assert_eq!(again[0].kind, blocks[0].kind);
    }

    #[test]
    fn issue_list_block_narrows_by_repo_status_and_tag_and_hides_closed_issues_by_default() {
        let mk = |id: &str, n: i64, repo: &str, status: vibevalley_protocol::IssueStatus, tags: &[&str]| {
            let mut issue = Issue::new(id, n, id, n);
            issue.repo = Some(repo.to_owned());
            issue.status = status;
            issue.tags = tags.iter().map(|t| (*t).to_owned()).collect();
            issue
        };
        use vibevalley_protocol::IssueStatus::{Backlog, Done};
        let all = vec![
            mk("i1", 1, "r1", Backlog, &["ui"]),
            mk("i2", 2, "r1", Done, &["ui"]),
            mk("i3", 3, "r2", Backlog, &[]),
        ];
        let ids = |v: Vec<Issue>| v.into_iter().map(|i| i.id).collect::<Vec<_>>();

        assert_eq!(ids(issue_list_issues(&all, Some("r1"), None, Some("ui"), None)), ["i1"]);
        assert_eq!(ids(issue_list_issues(&all, None, Some(Done), None, None)), ["i2"]);
        assert_eq!(ids(issue_list_issues(&all, None, None, None, Some(1))), ["i1"]);
    }

    #[test]
    fn append_block_inserts_after_target_and_extracts_base_embed() {
        let mut doc = DocDocument {
            version: 1,
            blocks: vec![
                DocBlock {
                    id: "b1".to_owned(),
                    kind: BlockKind::Heading {
                        level: 1,
                        text: "Spec".to_owned(),
                    },
                    collapsed: None,
                    children: None,
                },
                DocBlock {
                    id: "b2".to_owned(),
                    kind: BlockKind::PageBreak {
                        title: Some("Slide 2".to_owned()),
                        speaker_notes: None,
                    },
                    collapsed: None,
                    children: None,
                },
            ],
        };
        append_block(
            &mut doc,
            DocBlock {
                id: "b_embed".to_owned(),
                kind: BlockKind::BaseEmbed {
                    note_id: "base-1".to_owned(),
                    sheet_id: Some("sheet1".to_owned()),
                    view_id: None,
                },
                collapsed: None,
                children: None,
            },
            Some("b1"),
        );
        assert_eq!(doc.blocks[1].id, "b_embed");
        let links = extract_doc_links(&doc.blocks);
        assert_eq!(links.len(), 1);
        assert_eq!(links[0].id, "base-1");
        assert_eq!(links[0].relation, RelationKind::Embed);
    }

    #[test]
    fn quote_table_math_toggle_bookmark_toc_roundtrip_and_links() {
        let md = "> Clarity beats cleverness [[note:n9]]\n> — Design Guild\n\n| Name | Link |\n| :--- | ---: |\n| Alpha | [[issue:i7]] |\n\n$$\nE = mc^2\n$$\n";
        let mut blocks = markdown_to_blocks(md);
        assert_eq!(blocks.len(), 3);
        assert!(
            matches!(&blocks[0].kind, BlockKind::Quote { text, attribution } if text.contains("Clarity") && attribution.as_deref() == Some("Design Guild"))
        );
        assert!(
            matches!(&blocks[1].kind, BlockKind::Table { headers, rows, alignments, .. } if headers == &["Name", "Link"] && rows.len() == 1 && alignments.as_deref() == Some(&[ColumnAlign::Left, ColumnAlign::Right][..]))
        );
        assert!(matches!(&blocks[2].kind, BlockKind::Math { expression, display } if expression == "E = mc^2" && *display == Some(true)));

        blocks.push(DocBlock {
            id: "b_toggle".to_owned(),
            kind: BlockKind::Toggle {
                title: "Details [[note:n10]]".to_owned(),
            },
            collapsed: Some(true),
            children: Some(vec![DocBlock {
                id: "b_toggle_body".to_owned(),
                kind: BlockKind::Prose {
                    text: "Hidden body".to_owned(),
                },
                collapsed: None,
                children: None,
            }]),
        });
        blocks.push(DocBlock {
            id: "b_bm".to_owned(),
            kind: BlockKind::Bookmark {
                url: "https://vibevalley.dev".to_owned(),
                title: Some("VibeValley".to_owned()),
                description: Some("Home".to_owned()),
            },
            collapsed: None,
            children: None,
        });
        blocks.push(DocBlock {
            id: "b_toc".to_owned(),
            kind: BlockKind::Toc { max_level: Some(3) },
            collapsed: None,
            children: None,
        });
        blocks.push(DocBlock {
            id: "b_callout".to_owned(),
            kind: BlockKind::Callout {
                tone: CalloutTone::Info,
                title: Some("See [[note:n11]]".to_owned()),
                text: "Follow up on #12".to_owned(),
            },
            collapsed: None,
            children: None,
        });

        let rendered = blocks_to_markdown(&blocks);
        assert!(rendered.contains("> — Design Guild"));
        assert!(rendered.contains("| :--- | ---: |"));
        assert!(rendered.contains("$$\nE = mc^2\n$$"));
        assert!(rendered.contains("<details>\n<summary>Details [[note:n10]]</summary>"));
        assert!(rendered.contains("[VibeValley](https://vibevalley.dev) — Home"));
        assert!(rendered.contains("<!-- toc -->"));
        assert!(rendered.contains("> **See [[note:n11]]**\n> Follow up on #12"));

        let links = extract_doc_links(&blocks);
        assert_eq!(links.len(), 5);
        assert!(links.iter().any(|l| l.kind == EntityKind::Note && l.id == "n11"));
        assert!(links.iter().any(|l| l.kind == EntityKind::Issue && l.id == "12"));
        let (words, _) = count_words(&blocks);
        assert!(words >= 12);
    }

    #[test]
    fn media_compare_annotations_and_table_column_widths_project_cleanly() {
        use vibevalley_protocol::{JsNumber, MediaAnnotation, MediaAnnotationKind, MediaAnnotationRect, MediaAnnotationSeverity, MediaAnnotationStatus};

        let doc = DocDocument {
            version: 1,
            blocks: vec![
                DocBlock {
                    id: "b_img".to_owned(),
                    kind: BlockKind::Media {
                        media_kind: MediaKind::Image,
                        src: "asset/audit.png".to_owned(),
                        caption: Some("Audit capture".to_owned()),
                        annotations: Some(vec![MediaAnnotation {
                            id: "a1".to_owned(),
                            number: 1,
                            kind: Some(MediaAnnotationKind::Rect),
                            rect: MediaAnnotationRect {
                                x: JsNumber(0.15),
                                y: JsNumber(0.25),
                                w: JsNumber(0.2),
                                h: JsNumber(0.1),
                            },
                            to: None,
                            side: None,
                            severity: MediaAnnotationSeverity::P1,
                            title: "Spacing drift".to_owned(),
                            body: Some("Tracks [[note:n_spec]]".to_owned()),
                            status: MediaAnnotationStatus::Open,
                            issue_id: Some("i144".to_owned()),
                            base_row_id: Some("r1".to_owned()),
                            author: Some("user".to_owned()),
                            created_at: Some(1),
                            updated_at: Some(1),
                        }]),
                    },
                    collapsed: None,
                    children: None,
                },
                DocBlock {
                    id: "b_tbl".to_owned(),
                    kind: BlockKind::Table {
                        headers: vec!["Area".to_owned(), "Status".to_owned()],
                        rows: vec![vec!["Header".to_owned(), "Open".to_owned()]],
                        alignments: Some(vec![ColumnAlign::Left, ColumnAlign::Center]),
                        column_widths: Some(vec![240, 120]),
                        row_heights: Some(vec![34, 48]),
                    },
                    collapsed: None,
                    children: None,
                },
            ],
        };

        let json = serialize_doc_document(&doc).unwrap();
        let parsed = parse_doc_document(&json).unwrap();
        assert_eq!(parsed, doc);

        let mut files = BTreeMap::new();
        files.insert("structure/doc.json".to_owned(), json.into_bytes());
        let view = project_doc_view("n1", "Audit", &files);
        let summary = view.annotation_summary.expect("summary present");
        assert_eq!(summary.total, 1);
        assert_eq!(summary.open, 1);
        assert_eq!(summary.p1, 1);
        assert_eq!(summary.linked_rows, 1);
        assert_eq!(summary.linked_issues, 1);
        assert!(view.extracted_links.iter().any(|l| l.kind == EntityKind::Issue && l.id == "i144"));
        assert!(view.extracted_links.iter().any(|l| l.kind == EntityKind::Note && l.id == "n_spec"));
    }

    #[test]
    fn standalone_markdown_images_and_compare_blocks_roundtrip_cleanly() {
        let md = "Intro text\n![Before capture](/api/v1/attachment/att_1)\n![](asset/hero.png \"Hero\")\n\n![[note:n_embed]]\n\n```compare\n{\"title\":\"Card Spacing\",\"before\":{\"url\":\"asset/before.png\",\"label\":\"Before\"},\"after\":{\"attachment\":\"att_after\",\"label\":\"After\"}}\n```\n\n<!-- compare:Header Audit (Old vs New) -->\n";
        let blocks = markdown_to_blocks(md);
        assert_eq!(blocks.len(), 6);
        assert!(matches!(&blocks[0].kind, BlockKind::Prose { text } if text == "Intro text"));
        assert!(matches!(
            &blocks[1].kind,
            BlockKind::Media { media_kind, src, caption, .. }
                if *media_kind == MediaKind::Image && src == "/api/v1/attachment/att_1" && caption.as_deref() == Some("Before capture")
        ));
        assert!(matches!(
            &blocks[2].kind,
            BlockKind::Media { media_kind, src, caption, .. }
                if *media_kind == MediaKind::Image && src == "asset/hero.png" && caption.is_none()
        ));
        assert!(matches!(&blocks[3].kind, BlockKind::Prose { text } if text == "![[note:n_embed]]"));
        assert!(matches!(
            &blocks[4].kind,
            BlockKind::Compare { title, before_label, after_label, before_asset, after_asset, .. }
                if title.as_deref() == Some("Card Spacing")
                    && before_label == "Before"
                    && after_label == "After"
                    && before_asset == "asset/before.png"
                    && after_asset == "/api/v1/attachment/att_after"
        ));
        assert!(matches!(
            &blocks[5].kind,
            BlockKind::Compare { title, before_label, after_label, before_asset, after_asset, .. }
                if title.as_deref() == Some("Header Audit")
                    && before_label == "Old"
                    && after_label == "New"
                    && before_asset.is_empty()
                    && after_asset.is_empty()
        ));

        let exported = blocks_to_markdown(&blocks[1..3]);
        assert_eq!(exported, "![Before capture](/api/v1/attachment/att_1)\n\n![](asset/hero.png)");
        let re_parsed = markdown_to_blocks(&exported);
        assert_eq!(re_parsed.len(), 2);
        assert_eq!(re_parsed[0].kind, blocks[1].kind);
        assert_eq!(re_parsed[1].kind, blocks[2].kind);

        let compare_exported = blocks_to_markdown(&blocks[4..5]);
        let compare_reparsed = markdown_to_blocks(&compare_exported);
        assert_eq!(compare_reparsed.len(), 1);
        assert_eq!(compare_reparsed[0].kind, blocks[4].kind);
    }

    #[test]
    fn svg_artifact_embed_and_dolly_blocks_roundtrip_markdown_cleanly() {
        let md = "```svg-artifact Gateway Stage\n<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 120 40\"><rect data-node=\"gw\" width=\"80\" height=\"30\"/></svg>\n```\n\n```embed\nhttps://www.bilibili.com/video/BV1xx411c7mD\n```\n\n```dolly Flow Motion\n{\"version\":1,\"duration\":2.0,\"root\":{\"kind\":\"node\"}}\n```";
        let blocks = markdown_to_blocks(md);
        assert_eq!(blocks.len(), 3);
        assert!(matches!(&blocks[0].kind, BlockKind::SvgArtifact { title: Some(t), .. } if t == "Gateway Stage"));
        assert!(matches!(&blocks[1].kind, BlockKind::Embed { url, .. } if url.contains("BV1xx411c7mD")));
        assert!(matches!(&blocks[2].kind, BlockKind::MotionScene { title: Some(t), .. } if t == "Flow Motion"));
        let exported = blocks_to_markdown(&blocks);
        let reparsed = markdown_to_blocks(&exported);
        assert_eq!(reparsed.len(), 3);
        assert_eq!(reparsed[0].kind, blocks[0].kind);
        assert_eq!(reparsed[1].kind, blocks[1].kind);
        assert_eq!(reparsed[2].kind, blocks[2].kind);
    }

    fn blk(id: &str, kind: BlockKind, children: Vec<DocBlock>) -> DocBlock {
        DocBlock {
            id: id.to_owned(),
            kind,
            collapsed: None,
            children: (!children.is_empty()).then_some(children),
        }
    }

    fn prose(id: &str, text: &str) -> DocBlock {
        blk(id, BlockKind::Prose { text: text.to_owned() }, Vec::new())
    }

    fn two_columns() -> DocBlock {
        blk(
            "cols1",
            BlockKind::Columns,
            vec![
                blk(
                    "col_a",
                    BlockKind::Column {
                        width_ratio: Some(JsNumber(1.0)),
                    },
                    vec![prose("c1_b1", "Left")],
                ),
                blk(
                    "col_b",
                    BlockKind::Column {
                        width_ratio: Some(JsNumber(2.5)),
                    },
                    vec![prose("c2_b1", "Right")],
                ),
            ],
        )
    }

    /// The kinds of a block tree with ids dropped, so a Markdown round trip (which renumbers ids) compares equal.
    fn shape(blocks: &[DocBlock]) -> Vec<(BlockKind, Vec<(BlockKind, usize)>)> {
        blocks
            .iter()
            .map(|b| {
                let kids = b.children.as_deref().unwrap_or(&[]);
                (
                    b.kind.clone(),
                    kids.iter().map(|k| (k.kind.clone(), k.children.as_ref().map_or(0, Vec::len))).collect(),
                )
            })
            .collect()
    }

    #[test]
    fn append_block_hits_inside_columns_and_visit_blocks_traverses_all() {
        let mut toggle = blk("tg1", BlockKind::Toggle { title: "T".to_owned() }, vec![prose("tg_c1", "Child")]);
        toggle.collapsed = Some(false);
        let mut doc = DocDocument {
            version: 1,
            blocks: vec![two_columns(), toggle],
        };

        append_block(&mut doc, prose("c2_b2", "Inserted in col 2"), Some("c2_b1"));

        let right = &doc.blocks[0].children.as_ref().unwrap()[1];
        let right_kids = right.children.as_ref().unwrap();
        assert_eq!(right_kids.len(), 2);
        assert_eq!(right_kids[1].id, "c2_b2");

        let mut visited_ids = Vec::new();
        visit_blocks(&doc.blocks, &mut |b| visited_ids.push(b.id.clone()));
        assert_eq!(visited_ids, vec!["cols1", "col_a", "c1_b1", "col_b", "c2_b1", "c2_b2", "tg1", "tg_c1"]);

        visit_blocks_mut(&mut doc.blocks, &mut |b| {
            if b.id == "tg_c1"
                && let BlockKind::Prose { text } = &mut b.kind
            {
                text.push('!');
            }
        });
        assert_eq!(doc.blocks[1].children.as_ref().unwrap()[0].kind, BlockKind::Prose { text: "Child!".to_owned() });
    }

    #[test]
    fn columns_container_directive_roundtrips_markdown_losslessly() {
        let mut blocks = vec![two_columns()];
        blocks[0].children.as_mut().unwrap()[1].children.as_mut().unwrap().push(blk(
            "col2_c",
            BlockKind::Code {
                language: Some("rust".to_owned()),
                code: "let x = \":::\";".to_owned(),
            },
            Vec::new(),
        ));

        let md = blocks_to_markdown(&blocks);
        assert!(md.contains("::: columns"));
        assert!(md.contains("::: column width=1"));
        assert!(md.contains("::: column width=2.5"));

        let reparsed = markdown_to_blocks(&md);
        assert_eq!(shape(&reparsed), shape(&blocks));
        let right = &reparsed[0].children.as_ref().unwrap()[1];
        assert_eq!(
            right.children.as_ref().unwrap()[1].kind,
            blocks[0].children.as_ref().unwrap()[1].children.as_ref().unwrap()[1].kind
        );
    }

    #[test]
    fn regression_nested_markdown_lists_parse_into_children_and_roundtrip() {
        let md = "- a\n  - b\n    - c\n- d\n\n1. one\n   1. inner\n2. two\n\n- [ ] task\n  - [x] sub task";
        let blocks = markdown_to_blocks(md);
        let kinds: Vec<_> = blocks.iter().map(|b| b.kind.clone()).collect();
        assert_eq!(
            kinds,
            vec![
                BlockKind::Bulleted { text: "a".to_owned() },
                BlockKind::Bulleted { text: "d".to_owned() },
                BlockKind::Numbered { text: "one".to_owned() },
                BlockKind::Numbered { text: "two".to_owned() },
                BlockKind::Todo {
                    checked: false,
                    text: "task".to_owned()
                },
            ]
        );
        let b = &blocks[0].children.as_ref().unwrap()[0];
        assert_eq!(b.kind, BlockKind::Bulleted { text: "b".to_owned() });
        assert_eq!(b.children.as_ref().unwrap()[0].kind, BlockKind::Bulleted { text: "c".to_owned() });
        assert_eq!(blocks[2].children.as_ref().unwrap()[0].kind, BlockKind::Numbered { text: "inner".to_owned() });
        assert_eq!(
            blocks[4].children.as_ref().unwrap()[0].kind,
            BlockKind::Todo {
                checked: true,
                text: "sub task".to_owned()
            }
        );

        let exported = blocks_to_markdown(&blocks);
        assert_eq!(exported, "- a\n  - b\n    - c\n- d\n1. one\n   1. inner\n2. two\n- [ ] task\n  - [x] sub task");
        let again = markdown_to_blocks(&exported);
        assert_eq!(shape(&again), shape(&blocks));
        assert_eq!(
            again[0].children.as_ref().unwrap()[0].children.as_ref().unwrap()[0].kind,
            BlockKind::Bulleted { text: "c".to_owned() }
        );
    }

    #[test]
    fn regression_toggle_markdown_keeps_title_children_and_collapsed() {
        let mut toggle = blk(
            "t",
            BlockKind::Toggle { title: "More".to_owned() },
            vec![prose("p", "Body"), blk("l", BlockKind::Bulleted { text: "item".to_owned() }, Vec::new())],
        );
        toggle.collapsed = Some(true);
        let md = blocks_to_markdown(std::slice::from_ref(&toggle));
        assert_eq!(md, "<details>\n<summary>More</summary>\n\nBody\n\n- item\n</details>");
        let back = markdown_to_blocks(&md);
        assert_eq!(back.len(), 1);
        assert_eq!(back[0].kind, toggle.kind);
        assert_eq!(back[0].collapsed, Some(true));
        assert_eq!(shape(&back), shape(std::slice::from_ref(&toggle)));
    }

    #[test]
    fn regression_numbered_ordinals_count_adjacent_numbered_siblings() {
        let n = |id: &str| blk(id, BlockKind::Numbered { text: id.to_owned() }, Vec::new());
        let siblings = vec![n("a"), n("b"), prose("p", "break"), n("c"), n("d"), n("e")];
        assert_eq!(block_list_ordinals(&siblings), vec![1, 2, 0, 1, 2, 3]);
    }

    #[test]
    fn regression_apply_ops_moves_one_list_item_under_another() {
        let item = |id: &str| blk(id, BlockKind::Bulleted { text: id.to_owned() }, Vec::new());
        let mut blocks = vec![item("a"), item("b"), item("c")];
        apply_doc_ops_to_blocks(
            &mut blocks,
            &[DocMutationOp::MoveBlock {
                block_id: "c".to_owned(),
                parent_id: Some("a".to_owned()),
                after_block_id: None,
            }],
        )
        .unwrap();
        assert_eq!(blocks.iter().map(|b| b.id.as_str()).collect::<Vec<_>>(), ["a", "b"]);
        assert_eq!(blocks[0].children.as_ref().unwrap()[0].id, "c");

        apply_doc_ops_to_blocks(
            &mut blocks,
            &[DocMutationOp::MoveBlock {
                block_id: "c".to_owned(),
                parent_id: None,
                after_block_id: Some("b".to_owned()),
            }],
        )
        .unwrap();
        assert_eq!(blocks.iter().map(|b| b.id.as_str()).collect::<Vec<_>>(), ["a", "b", "c"]);
        assert!(blocks[0].children.as_ref().is_none_or(Vec::is_empty));
    }

    #[test]
    fn primary_text_key_by_type_matches_the_key_by_kind() {
        let kinds = [
            BlockKind::Prose { text: String::new() },
            BlockKind::Heading { level: 1, text: String::new() },
            BlockKind::Bulleted { text: String::new() },
            BlockKind::Numbered { text: String::new() },
            BlockKind::Todo {
                checked: false,
                text: String::new(),
            },
            BlockKind::Quote {
                text: String::new(),
                attribution: None,
            },
            BlockKind::Callout {
                tone: CalloutTone::Info,
                title: None,
                text: String::new(),
            },
            BlockKind::Toggle { title: String::new() },
            BlockKind::Code {
                language: None,
                code: String::new(),
            },
            BlockKind::Math {
                expression: String::new(),
                display: None,
            },
            BlockKind::Diagram {
                title: None,
                source: String::new(),
            },
            BlockKind::Columns,
            BlockKind::Column { width_ratio: None },
            BlockKind::Divider,
        ];
        for kind in kinds {
            let ty = serde_json::to_value(&kind).unwrap()["type"].as_str().unwrap().to_owned();
            assert_eq!(BlockKind::primary_text_key_for_type(&ty), kind.primary_text_key(), "{ty}");
        }
    }
}

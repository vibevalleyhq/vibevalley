//! Pure-Rust structured inline Markdown span parser and serializer (#333 Phase 1).
//!
//! Replaces ad-hoc TypeScript regular expressions with a single-pass tokenizer and
//! CommonMark-style flanking delimiter stack so nested/unclosed emphasis, inline code,
//! Markdown links, wikilinks (`[[note:...]]`, `![[issue:...]]`, `[[#42]]`), and `#123`
//! issue references never split mid-token or corrupt surrounding markup.

use nsh_core::prelude::{JsObject, SharedString};
use serde::{Deserialize, Serialize};

/// Styling or link mark applied to an [`InlineSpan`].
///
/// Variant order defines canonical mark nesting from outermost to innermost
/// (`Link` → `Bold` → `Strike` → `Italic` → `Code`).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "camelCase")]
pub enum InlineMark {
    Link { href: String },
    Bold,
    Strike,
    Italic,
    Code,
}

/// Entity kind referenced by an inline wikilink or `#123` issue mention.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum InlineRefKind {
    Note,
    Issue,
    IssueNumber,
    Channel,
    Project,
}

/// Structured reference payload for an inline wikilink or `#123` issue token.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct InlineRef {
    pub kind: InlineRefKind,
    pub id: String,
    pub label: String,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub embed: bool,
    pub raw: String,
}

impl InlineRef {
    /// Formats the canonical Markdown representation of this reference.
    pub fn to_markdown(&self) -> String {
        if !self.raw.is_empty() {
            return self.raw.clone();
        }
        if self.kind == InlineRefKind::IssueNumber {
            return format!("#{}", self.id.trim_start_matches('#'));
        }
        let prefix = if self.embed { "!" } else { "" };
        let kind_str = match self.kind {
            InlineRefKind::Note => "note",
            InlineRefKind::Issue => "issue",
            InlineRefKind::Channel => "channel",
            InlineRefKind::Project => "project",
            InlineRefKind::IssueNumber => unreachable!(),
        };
        let default_label = if self.kind == InlineRefKind::Issue {
            format!("#{}", self.id)
        } else {
            self.id.clone()
        };
        let label = self.label.trim();
        if !label.is_empty() && label != default_label {
            format!("{prefix}[[{kind_str}:{}|{label}]]", self.id)
        } else {
            format!("{prefix}[[{kind_str}:{}]]", self.id)
        }
    }
}

/// One atomic span produced from inline Markdown text.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum InlineSpan {
    Text {
        text: String,
        #[serde(default, skip_serializing_if = "Vec::is_empty")]
        marks: Vec<InlineMark>,
    },
    Ref {
        #[serde(rename = "ref")]
        target: InlineRef,
        #[serde(default, skip_serializing_if = "Vec::is_empty")]
        marks: Vec<InlineMark>,
    },
    HardBreak,
}

/// One formatting or link mark on a [`VvInlineSpan`] returned across `"vibevalley/rich"`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvInlineMark {
    /// Mark kind (`"bold"`, `"italic"`, `"strike"`, `"code"`, or `"link"`).
    pub kind: SharedString,
    /// Link destination URL when `kind == "link"`.
    pub href: Option<SharedString>,
}

/// Entity reference payload carried by a [`VvInlineSpan`] when `kind == "ref"`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvInlineRef {
    /// Entity reference kind (`"note"`, `"issue"`, `"issueNumber"`, `"channel"`, or `"project"`).
    pub kind: SharedString,
    /// Target identifier or numeric issue string.
    pub id: SharedString,
    /// Display label or explicit alias.
    pub label: SharedString,
    /// Whether the reference was written as an embed (`![[...]]`).
    pub embed: bool,
    /// Original Markdown source token (`[[note:...]]`, `#42`, etc.).
    pub raw: SharedString,
}

/// One structured inline Markdown span exported by [`crate::VvCore::parse_inline_spans`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvInlineSpan {
    /// Span kind (`"text"`, `"ref"`, or `"hardBreak"`).
    pub kind: SharedString,
    /// Literal text content when `kind == "text"`.
    pub text: Option<SharedString>,
    /// Entity reference payload when `kind == "ref"`.
    pub target: Option<VvInlineRef>,
    /// Canonical sorted marks applied to this span (`link`, `bold`, `strike`, `italic`, `code`).
    pub marks: Vec<VvInlineMark>,
}

impl From<InlineMark> for VvInlineMark {
    fn from(mark: InlineMark) -> Self {
        match mark {
            InlineMark::Link { href } => Self {
                kind: SharedString::from("link"),
                href: Some(SharedString::from(href)),
            },
            InlineMark::Bold => Self {
                kind: SharedString::from("bold"),
                href: None,
            },
            InlineMark::Strike => Self {
                kind: SharedString::from("strike"),
                href: None,
            },
            InlineMark::Italic => Self {
                kind: SharedString::from("italic"),
                href: None,
            },
            InlineMark::Code => Self {
                kind: SharedString::from("code"),
                href: None,
            },
        }
    }
}

impl From<InlineRef> for VvInlineRef {
    fn from(target: InlineRef) -> Self {
        let kind = match target.kind {
            InlineRefKind::Note => "note",
            InlineRefKind::Issue => "issue",
            InlineRefKind::IssueNumber => "issueNumber",
            InlineRefKind::Channel => "channel",
            InlineRefKind::Project => "project",
        };
        Self {
            kind: SharedString::from(kind),
            id: SharedString::from(target.id),
            label: SharedString::from(target.label),
            embed: target.embed,
            raw: SharedString::from(target.raw),
        }
    }
}

impl From<InlineSpan> for VvInlineSpan {
    fn from(span: InlineSpan) -> Self {
        match span {
            InlineSpan::Text { text, marks } => Self {
                kind: SharedString::from("text"),
                text: Some(SharedString::from(text)),
                target: None,
                marks: marks.into_iter().map(VvInlineMark::from).collect(),
            },
            InlineSpan::Ref { target, marks } => Self {
                kind: SharedString::from("ref"),
                text: None,
                target: Some(VvInlineRef::from(target)),
                marks: marks.into_iter().map(VvInlineMark::from).collect(),
            },
            InlineSpan::HardBreak => Self {
                kind: SharedString::from("hardBreak"),
                text: None,
                target: None,
                marks: Vec::new(),
            },
        }
    }
}

/// Parses inline Markdown into [`VvInlineSpan`] JS-bridge objects for `"vibevalley/rich"`.
pub fn parse_inline_spans_js(input: &str) -> Vec<VvInlineSpan> {
    parse_inline_spans(input).into_iter().map(VvInlineSpan::from).collect()
}

/// Returns whether a `#<digits>` token at the end of `before` sits on a valid issue boundary.
///
/// Accepts start-of-line (when `allow_at_start`), whitespace, common ASCII/CJK opening and
/// separating punctuation, or a `/` immediately following another `#<digits>` (for `#166/#169`),
/// while rejecting URL fragments like `https://x.dev/#99` and words directly preceding `#1`.
pub fn is_valid_hash_issue_boundary(before: &str, allow_at_start: bool) -> bool {
    let trimmed = strip_trailing_delimiter_openers(before);
    let Some(prev) = trimmed.chars().next_back() else {
        return allow_at_start;
    };
    if prev == '/' {
        return ends_with_hash_digits_slash(trimmed);
    }
    prev.is_whitespace() || is_hash_boundary_punct(prev)
}

/// Parses inline Markdown into flat, structured [`InlineSpan`] runs.
///
/// Handles nested and unclosed `*`/`**`/`***` emphasis, `~~` strikethrough, single- and
/// multi-backtick inline code, Markdown `[label](url)` links (including formatted labels and
/// balanced URL parentheses), wikilinks (`[[note:...]]`, `![[issue:...]]`, `[[#42]]`,
/// `[[channel:...]]`, `[[project:...]]`), standalone `#123` issue references, and `\n` breaks.
pub fn parse_inline_spans(input: &str) -> Vec<InlineSpan> {
    if input.is_empty() {
        return Vec::new();
    }
    let normalized;
    let src = if input.contains('\r') {
        normalized = input.replace("\r\n", "\n").replace('\r', "\n");
        normalized.as_str()
    } else {
        input
    };

    let mut out = Vec::new();
    for (idx, line) in src.split('\n').enumerate() {
        if idx > 0 {
            out.push(InlineSpan::HardBreak);
        }
        if !line.is_empty() {
            parse_line_into(line, true, true, &mut out);
        }
    }
    out
}

/// Extracts the rendered plain-text string from structured spans (using each ref's `label`).
pub fn spans_plain_text(spans: &[InlineSpan]) -> String {
    let mut out = String::new();
    for span in spans {
        match span {
            InlineSpan::Text { text, .. } => out.push_str(text),
            InlineSpan::Ref { target, .. } => out.push_str(&target.label),
            InlineSpan::HardBreak => out.push('\n'),
        }
    }
    out
}

/// Serializes structured spans back to canonical inline Markdown.
pub fn spans_to_markdown(spans: &[InlineSpan]) -> String {
    if spans.is_empty() {
        return String::new();
    }
    let mut out = String::new();
    let mut open_marks: Vec<InlineMark> = Vec::new();

    for span in spans {
        match span {
            InlineSpan::HardBreak => {
                close_marks_to(&mut out, &mut open_marks, 0);
                out.push('\n');
            }
            InlineSpan::Ref { target, marks } => {
                let target_marks = canonical_marks(marks);
                apply_marks(&mut out, &mut open_marks, &target_marks);
                out.push_str(&target.to_markdown());
            }
            InlineSpan::Text { text, marks } => {
                if text.is_empty() {
                    continue;
                }
                let target_marks = canonical_marks(marks);
                if target_marks.iter().any(|m| matches!(m, InlineMark::Code)) {
                    let non_code: Vec<InlineMark> = target_marks.into_iter().filter(|m| !matches!(m, InlineMark::Code)).collect();
                    apply_marks(&mut out, &mut open_marks, &non_code);
                    write_code_span(&mut out, text);
                } else {
                    apply_marks(&mut out, &mut open_marks, &target_marks);
                    out.push_str(text);
                }
            }
        }
    }

    close_marks_to(&mut out, &mut open_marks, 0);
    out
}

fn is_hash_boundary_punct(ch: char) -> bool {
    matches!(
        ch,
        '(' | '[' | ',' | ':' | ';' | '，' | '。' | '、' | '；' | '：' | '！' | '？' | '（' | '【' | '「' | '『' | '《'
    )
}

fn is_inline_punctuation(ch: char) -> bool {
    ch.is_ascii_punctuation()
        || matches!(
            ch,
            '，' | '。'
                | '、'
                | '；'
                | '：'
                | '！'
                | '？'
                | '（'
                | '）'
                | '【'
                | '】'
                | '「'
                | '」'
                | '『'
                | '』'
                | '《'
                | '》'
                | '〈'
                | '〉'
                | '—'
                | '…'
                | '·'
                | '“'
                | '”'
                | '‘'
                | '’'
                | '～'
                | '￥'
        )
}

fn is_escapable_punct(byte: u8) -> bool {
    matches!(byte, b'\\' | b'*' | b'_' | b'`' | b'~' | b'[' | b']' | b'(' | b')' | b'#' | b'!')
}

fn strip_trailing_delimiter_openers(s: &str) -> &str {
    s.trim_end_matches(['*', '~'])
}

fn ends_with_hash_digits_slash(s: &str) -> bool {
    let Some(before_slash) = s.strip_suffix('/') else {
        return false;
    };
    let trimmed_digits = before_slash.trim_end_matches(|c: char| c.is_ascii_digit());
    trimmed_digits.len() < before_slash.len() && trimmed_digits.ends_with('#')
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum DelimChar {
    Star,
    Tilde,
}

impl DelimChar {
    fn as_char(self) -> char {
        match self {
            Self::Star => '*',
            Self::Tilde => '~',
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum NeighborClass {
    Whitespace,
    Punctuation,
    Word,
}

impl NeighborClass {
    fn from_char(ch: Option<char>) -> Self {
        match ch {
            None => Self::Whitespace,
            Some(c) if c.is_whitespace() => Self::Whitespace,
            Some(c) if is_inline_punctuation(c) => Self::Punctuation,
            Some(_) => Self::Word,
        }
    }
}

#[derive(Debug, Clone)]
enum Node {
    Text(String),
    Code(String),
    Ref(InlineRef),
    Marked { mark: InlineMark, children: Vec<Node> },
    Delim(DelimToken),
}

#[derive(Debug, Clone)]
struct DelimToken {
    kind: DelimChar,
    orig_len: usize,
    remaining: usize,
    can_open: bool,
    can_close: bool,
}

fn parse_line_into(line: &str, allow_links_and_refs: bool, is_line_start: bool, out: &mut Vec<InlineSpan>) {
    let nodes = tokenize_line(line, allow_links_and_refs, is_line_start);
    let resolved = resolve_delimiters(nodes);
    let mut marks = Vec::new();
    flatten_nodes(&resolved, &mut marks, out);
}

fn tokenize_line(line: &str, allow_links_and_refs: bool, is_line_start: bool) -> Vec<Node> {
    let bytes = line.as_bytes();
    let mut nodes: Vec<Node> = Vec::new();
    let mut delim_indices: Vec<(usize, usize, usize)> = Vec::new();
    let mut i = 0;

    while i < bytes.len() {
        let rest = &line[i..];

        // 1. Backslash escape of Markdown punctuation.
        if bytes[i] == b'\\' && i + 1 < bytes.len() && is_escapable_punct(bytes[i + 1]) {
            push_text_node(&mut nodes, &line[i + 1..i + 2]);
            i += 2;
            continue;
        }

        // 2. Inline code span (`...` or ``...``).
        if bytes[i] == b'`' {
            let tick_len = count_byte_run(bytes, i, b'`');
            if let Some((content, end_idx)) = find_closing_code_span(line, i, tick_len) {
                nodes.push(Node::Code(content));
                i = end_idx;
            } else {
                push_text_node(&mut nodes, &line[i..i + tick_len]);
                i += tick_len;
            }
            continue;
        }

        // 3. Wikilink / embed (`[[...]]` or `![[...]]`).
        if allow_links_and_refs && (rest.starts_with("![[") || rest.starts_with("[[")) {
            let embed = rest.starts_with("![[");
            let open_len = if embed { 3 } else { 2 };
            if let Some((parsed_ref, consumed)) = try_parse_wikilink(rest, embed, open_len) {
                match parsed_ref {
                    Some(target) => nodes.push(Node::Ref(target)),
                    None => push_text_node(&mut nodes, &rest[..consumed]),
                }
                i += consumed;
                continue;
            }
        }

        // 4. Markdown link (`[label](href)`), never colliding with `[[...]]`.
        if allow_links_and_refs
            && bytes[i] == b'['
            && !rest.starts_with("[[")
            && (i == 0 || bytes[i - 1] != b'[')
            && let Some((label, href, consumed)) = try_parse_markdown_link(rest)
        {
            let child_nodes = resolve_delimiters(tokenize_line(label, false, false));
            nodes.push(Node::Marked {
                mark: InlineMark::Link { href: href.to_owned() },
                children: child_nodes,
            });
            i += consumed;
            continue;
        }

        // 5. Standalone `#<digits>` issue reference.
        if allow_links_and_refs
            && bytes[i] == b'#'
            && is_valid_hash_issue_boundary(&line[..i], is_line_start)
            && let Some((digits, consumed)) = try_parse_hash_issue(rest)
        {
            nodes.push(Node::Ref(InlineRef {
                kind: InlineRefKind::IssueNumber,
                id: digits.to_owned(),
                label: format!("#{digits}"),
                embed: false,
                raw: format!("#{digits}"),
            }));
            i += consumed;
            continue;
        }

        // 6. Emphasis (`*+`) and strikethrough (`~~`) delimiter runs.
        if bytes[i] == b'*' {
            let run_len = count_byte_run(bytes, i, b'*');
            let node_idx = nodes.len();
            nodes.push(Node::Delim(DelimToken {
                kind: DelimChar::Star,
                orig_len: run_len,
                remaining: run_len,
                can_open: false,
                can_close: false,
            }));
            delim_indices.push((node_idx, i, i + run_len));
            i += run_len;
            continue;
        }

        if bytes[i] == b'~' {
            let run_len = count_byte_run(bytes, i, b'~');
            if run_len == 2 {
                let node_idx = nodes.len();
                nodes.push(Node::Delim(DelimToken {
                    kind: DelimChar::Tilde,
                    orig_len: 2,
                    remaining: 2,
                    can_open: false,
                    can_close: false,
                }));
                delim_indices.push((node_idx, i, i + 2));
            } else {
                push_text_node(&mut nodes, &line[i..i + run_len]);
            }
            i += run_len;
            continue;
        }

        // Plain character (UTF-8 safe).
        let ch_len = rest.chars().next().map_or(1, char::len_utf8);
        push_text_node(&mut nodes, &line[i..i + ch_len]);
        i += ch_len;
    }

    // Classify left/right flanking using both raw neighbors and adjacent atomic inline nodes
    // (code spans, links, refs act as word-like content so `**` around `` `code` `` or `[[note:1]]` works even next to CJK text).
    for (node_idx, start_byte, end_byte) in delim_indices {
        let prev_class = neighbor_before(&nodes, node_idx, line, start_byte);
        let next_class = neighbor_after(&nodes, node_idx, line, end_byte);
        let left_flanking = next_class != NeighborClass::Whitespace
            && (next_class != NeighborClass::Punctuation || prev_class == NeighborClass::Whitespace || prev_class == NeighborClass::Punctuation);
        let right_flanking = prev_class != NeighborClass::Whitespace
            && (prev_class != NeighborClass::Punctuation || next_class == NeighborClass::Whitespace || next_class == NeighborClass::Punctuation);
        if let Some(Node::Delim(tok)) = nodes.get_mut(node_idx) {
            tok.can_open = left_flanking;
            tok.can_close = right_flanking;
        }
    }

    nodes
}

fn neighbor_before(nodes: &[Node], node_idx: usize, line: &str, start_byte: usize) -> NeighborClass {
    if node_idx > 0 {
        match &nodes[node_idx - 1] {
            Node::Code(_) | Node::Ref(_) | Node::Marked { .. } => return NeighborClass::Word,
            Node::Text(_) | Node::Delim(_) => {}
        }
    }
    NeighborClass::from_char(line[..start_byte].chars().next_back())
}

fn neighbor_after(nodes: &[Node], node_idx: usize, line: &str, end_byte: usize) -> NeighborClass {
    if let Some(next_node) = nodes.get(node_idx + 1) {
        match next_node {
            Node::Code(_) | Node::Ref(_) | Node::Marked { .. } => return NeighborClass::Word,
            Node::Text(_) | Node::Delim(_) => {}
        }
    }
    NeighborClass::from_char(line[end_byte..].chars().next())
}

fn push_text_node(nodes: &mut Vec<Node>, text: &str) {
    if text.is_empty() {
        return;
    }
    if let Some(Node::Text(existing)) = nodes.last_mut() {
        existing.push_str(text);
    } else {
        nodes.push(Node::Text(text.to_owned()));
    }
}

fn count_byte_run(bytes: &[u8], start: usize, target: u8) -> usize {
    let mut len = 0;
    while start + len < bytes.len() && bytes[start + len] == target {
        len += 1;
    }
    len
}

fn find_closing_code_span(line: &str, open_start: usize, tick_len: usize) -> Option<(String, usize)> {
    let bytes = line.as_bytes();
    let content_start = open_start + tick_len;
    let mut j = content_start;
    while j < bytes.len() {
        if bytes[j] == b'`' {
            let run = count_byte_run(bytes, j, b'`');
            if run == tick_len {
                let raw_inner = &line[content_start..j];
                if raw_inner.is_empty() {
                    return None;
                }
                let content = if raw_inner.len() >= 2 && raw_inner.starts_with(' ') && raw_inner.ends_with(' ') && raw_inner.bytes().any(|b| b != b' ') {
                    &raw_inner[1..raw_inner.len() - 1]
                } else {
                    raw_inner
                };
                return Some((content.to_owned(), j + tick_len));
            }
            j += run;
            continue;
        }
        j += 1;
    }
    None
}

fn try_parse_wikilink(rest: &str, embed: bool, open_len: usize) -> Option<(Option<InlineRef>, usize)> {
    let after_open = &rest[open_len..];
    let close_rel = after_open.find("]]")?;
    let inner = &after_open[..close_rel];
    if inner.is_empty() || inner.contains("[[") || inner.contains('\n') {
        return None;
    }
    let consumed = open_len + close_rel + 2;
    let raw = &rest[..consumed];
    let (target_raw, alias) = match inner.split_once('|') {
        Some((left, right)) => (left.trim(), right.trim()),
        None => (inner.trim(), ""),
    };

    let parsed = if let Some(id) = target_raw.strip_prefix("note:").map(str::trim).filter(|s| !s.is_empty()) {
        Some(InlineRef {
            kind: InlineRefKind::Note,
            id: id.to_owned(),
            label: if alias.is_empty() { id.to_owned() } else { alias.to_owned() },
            embed,
            raw: raw.to_owned(),
        })
    } else if let Some(id) = target_raw
        .strip_prefix("issue:")
        .map(str::trim)
        .map(|s| s.trim_start_matches('#'))
        .filter(|s| !s.is_empty())
    {
        Some(InlineRef {
            kind: InlineRefKind::Issue,
            id: id.to_owned(),
            label: if alias.is_empty() { format!("#{id}") } else { alias.to_owned() },
            embed,
            raw: raw.to_owned(),
        })
    } else if let Some(digits) = target_raw.strip_prefix('#').filter(|s| !s.is_empty() && s.bytes().all(|b| b.is_ascii_digit())) {
        Some(InlineRef {
            kind: InlineRefKind::IssueNumber,
            id: digits.to_owned(),
            label: if alias.is_empty() { format!("#{digits}") } else { alias.to_owned() },
            embed,
            raw: raw.to_owned(),
        })
    } else if let Some(id) = target_raw.strip_prefix("channel:").map(str::trim).filter(|s| !s.is_empty()) {
        Some(InlineRef {
            kind: InlineRefKind::Channel,
            id: id.to_owned(),
            label: if alias.is_empty() { id.to_owned() } else { alias.to_owned() },
            embed,
            raw: raw.to_owned(),
        })
    } else {
        target_raw
            .strip_prefix("project:")
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(|id| InlineRef {
                kind: InlineRefKind::Project,
                id: id.to_owned(),
                label: if alias.is_empty() { id.to_owned() } else { alias.to_owned() },
                embed,
                raw: raw.to_owned(),
            })
    };

    Some((parsed, consumed))
}

fn try_parse_markdown_link(rest: &str) -> Option<(&str, &str, usize)> {
    let bytes = rest.as_bytes();
    if bytes.first() != Some(&b'[') {
        return None;
    }

    // Find matching `]` for the label, skipping inline code spans and escaped brackets.
    let mut i = 1;
    let mut bracket_depth: usize = 0;
    let mut label_end = None;
    while i < bytes.len() {
        if bytes[i] == b'\\' && i + 1 < bytes.len() && is_escapable_punct(bytes[i + 1]) {
            i += 2;
            continue;
        }
        if bytes[i] == b'`' {
            let ticks = count_byte_run(bytes, i, b'`');
            if let Some((_, code_end)) = find_closing_code_span(rest, i, ticks) {
                i = code_end;
                continue;
            }
            i += ticks;
            continue;
        }
        if bytes[i] == b'[' {
            bracket_depth += 1;
        } else if bytes[i] == b']' {
            if bracket_depth == 0 {
                label_end = Some(i);
                break;
            }
            bracket_depth -= 1;
        }
        i += 1;
    }

    let close_bracket = label_end?;
    let label = &rest[1..close_bracket];
    if label.is_empty() || bytes.get(close_bracket + 1) != Some(&b'(') {
        return None;
    }

    // Parse destination inside `(...)`, supporting balanced parens and rejecting whitespace.
    let href_start = close_bracket + 2;
    let mut j = href_start;
    let mut paren_depth: usize = 0;
    let mut href_end = None;
    while j < bytes.len() {
        let b = bytes[j];
        if b.is_ascii_whitespace() {
            return None;
        }
        if b == b'(' {
            paren_depth += 1;
        } else if b == b')' {
            if paren_depth == 0 {
                href_end = Some(j);
                break;
            }
            paren_depth -= 1;
        }
        j += 1;
    }

    let close_paren = href_end?;
    let href = &rest[href_start..close_paren];
    if href.is_empty() {
        return None;
    }
    Some((label, href, close_paren + 1))
}

fn try_parse_hash_issue(rest: &str) -> Option<(&str, usize)> {
    let bytes = rest.as_bytes();
    if bytes.first() != Some(&b'#') {
        return None;
    }
    let mut j = 1;
    while j < bytes.len() && bytes[j].is_ascii_digit() {
        j += 1;
    }
    if j == 1 {
        return None;
    }
    if j < bytes.len() && (bytes[j].is_ascii_alphanumeric() || bytes[j] == b'_') {
        return None;
    }
    Some((&rest[1..j], j))
}

/// Resolves matching `*` and `~~` delimiter runs using a CommonMark-style stack,
/// converting unmatched delimiters back into literal text without splitting mid-token.
fn resolve_delimiters(mut nodes: Vec<Node>) -> Vec<Node> {
    let mut closer_idx = 0;
    while closer_idx < nodes.len() {
        let closer_info = match &nodes[closer_idx] {
            Node::Delim(tok) if tok.can_close && tok.remaining > 0 => Some((tok.kind, tok.orig_len, tok.remaining, tok.can_open)),
            _ => None,
        };
        let Some((kind, closer_orig, closer_rem, closer_can_open)) = closer_info else {
            closer_idx += 1;
            continue;
        };

        let mut matched_opener: Option<usize> = None;
        for opener_idx in (0..closer_idx).rev() {
            let Node::Delim(opener) = &nodes[opener_idx] else {
                continue;
            };
            if opener.kind != kind || !opener.can_open || opener.remaining == 0 {
                continue;
            }
            // CommonMark §6.2 Rule 9/10 (multiple-of-3 rule for intraword open+close runs).
            if kind == DelimChar::Star
                && (opener.can_close || closer_can_open)
                && (opener.orig_len + closer_orig).is_multiple_of(3)
                && (!opener.orig_len.is_multiple_of(3) || !closer_orig.is_multiple_of(3))
            {
                continue;
            }
            if kind == DelimChar::Tilde && (opener.remaining < 2 || closer_rem < 2) {
                continue;
            }
            matched_opener = Some(opener_idx);
            break;
        }

        let Some(opener_idx) = matched_opener else {
            closer_idx += 1;
            continue;
        };

        let use_count = match kind {
            DelimChar::Tilde => 2,
            DelimChar::Star => {
                let opener_rem = match &nodes[opener_idx] {
                    Node::Delim(tok) => tok.remaining,
                    _ => 0,
                };
                if opener_rem >= 2 && closer_rem >= 2 { 2 } else { 1 }
            }
        };

        let mark = match (kind, use_count) {
            (DelimChar::Tilde, _) => InlineMark::Strike,
            (DelimChar::Star, 2) => InlineMark::Bold,
            (DelimChar::Star, _) => InlineMark::Italic,
        };

        // Decrement opener and closer remaining counts.
        if let Node::Delim(opener) = &mut nodes[opener_idx] {
            opener.remaining -= use_count;
        }
        if let Node::Delim(closer) = &mut nodes[closer_idx] {
            closer.remaining -= use_count;
        }

        // Convert any unclosed intervening delimiters inside `(opener_idx, closer_idx)` to literal text.
        let inner_nodes: Vec<Node> = nodes.drain(opener_idx + 1..closer_idx).filter_map(materialize_delim_as_text).collect();
        // `closer_idx` has shifted to `opener_idx + 1` after draining.
        let shifted_closer = opener_idx + 1;

        let wrapped = Node::Marked { mark, children: inner_nodes };
        nodes.insert(shifted_closer, wrapped);
        let new_closer_idx = shifted_closer + 1;

        let remove_closer = matches!(&nodes[new_closer_idx], Node::Delim(tok) if tok.remaining == 0);
        if remove_closer {
            nodes.remove(new_closer_idx);
        }

        let remove_opener = matches!(&nodes[opener_idx], Node::Delim(tok) if tok.remaining == 0);
        if remove_opener {
            nodes.remove(opener_idx);
            closer_idx = new_closer_idx - 1;
        } else {
            closer_idx = new_closer_idx;
        }
    }

    nodes.into_iter().filter_map(materialize_delim_as_text).collect()
}

fn materialize_delim_as_text(node: Node) -> Option<Node> {
    match node {
        Node::Delim(tok) => {
            if tok.remaining == 0 {
                None
            } else {
                Some(Node::Text(std::iter::repeat_n(tok.kind.as_char(), tok.remaining).collect()))
            }
        }
        other => Some(other),
    }
}

fn flatten_nodes(nodes: &[Node], active_marks: &mut Vec<InlineMark>, out: &mut Vec<InlineSpan>) {
    for node in nodes {
        match node {
            Node::Text(text) => {
                if !text.is_empty() {
                    let marks = canonical_marks(active_marks);
                    push_text_span(out, text, marks);
                }
            }
            Node::Code(code) => {
                if !code.is_empty() {
                    active_marks.push(InlineMark::Code);
                    let marks = canonical_marks(active_marks);
                    active_marks.pop();
                    push_text_span(out, code, marks);
                }
            }
            Node::Ref(target) => {
                let marks = canonical_marks(active_marks);
                out.push(InlineSpan::Ref { target: target.clone(), marks });
            }
            Node::Marked { mark, children } => {
                active_marks.push(mark.clone());
                flatten_nodes(children, active_marks, out);
                active_marks.pop();
            }
            Node::Delim(tok) => {
                if tok.remaining > 0 {
                    let literal: String = std::iter::repeat_n(tok.kind.as_char(), tok.remaining).collect();
                    let marks = canonical_marks(active_marks);
                    push_text_span(out, &literal, marks);
                }
            }
        }
    }
}

fn push_text_span(out: &mut Vec<InlineSpan>, text: &str, marks: Vec<InlineMark>) {
    if text.is_empty() {
        return;
    }
    if let Some(InlineSpan::Text {
        text: prev_text,
        marks: prev_marks,
    }) = out.last_mut()
        && *prev_marks == marks
    {
        prev_text.push_str(text);
        return;
    }
    out.push(InlineSpan::Text { text: text.to_owned(), marks });
}

fn canonical_marks(marks: &[InlineMark]) -> Vec<InlineMark> {
    if marks.is_empty() {
        return Vec::new();
    }
    let mut out = marks.to_vec();
    out.sort();
    out.dedup();
    out
}

fn open_delimiter(mark: &InlineMark) -> &'static str {
    match mark {
        InlineMark::Link { .. } => "[",
        InlineMark::Bold => "**",
        InlineMark::Strike => "~~",
        InlineMark::Italic => "*",
        InlineMark::Code => "`",
    }
}

fn close_delimiter(out: &mut String, mark: &InlineMark) {
    match mark {
        InlineMark::Link { href } => {
            out.push_str("](");
            out.push_str(href);
            out.push(')');
        }
        InlineMark::Bold => out.push_str("**"),
        InlineMark::Strike => out.push_str("~~"),
        InlineMark::Italic => out.push('*'),
        InlineMark::Code => out.push('`'),
    }
}

fn close_marks_to(out: &mut String, open_marks: &mut Vec<InlineMark>, keep: usize) {
    while open_marks.len() > keep {
        if let Some(top) = open_marks.pop() {
            close_delimiter(out, &top);
        }
    }
}

fn apply_marks(out: &mut String, open_marks: &mut Vec<InlineMark>, target: &[InlineMark]) {
    let mut prefix = 0;
    while prefix < open_marks.len() && prefix < target.len() && open_marks[prefix] == target[prefix] {
        prefix += 1;
    }
    close_marks_to(out, open_marks, prefix);
    for mark in &target[prefix..] {
        out.push_str(open_delimiter(mark));
        open_marks.push(mark.clone());
    }
}

fn write_code_span(out: &mut String, code: &str) {
    let mut max_run = 0;
    let mut cur = 0;
    for b in code.bytes() {
        if b == b'`' {
            cur += 1;
            max_run = max_run.max(cur);
        } else {
            cur = 0;
        }
    }
    let fence_len = max_run + 1;
    let needs_pad = code.starts_with('`') || code.ends_with('`') || (fence_len > 1 && code.starts_with(' ') && code.ends_with(' '));
    for _ in 0..fence_len {
        out.push('`');
    }
    if needs_pad {
        out.push(' ');
    }
    out.push_str(code);
    if needs_pad {
        out.push(' ');
    }
    for _ in 0..fence_len {
        out.push('`');
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn text(s: &str, marks: Vec<InlineMark>) -> InlineSpan {
        InlineSpan::Text { text: s.to_owned(), marks }
    }

    fn plain(s: &str) -> InlineSpan {
        text(s, vec![])
    }

    fn ref_span(kind: InlineRefKind, id: &str, label: &str, embed: bool, raw: &str, marks: Vec<InlineMark>) -> InlineSpan {
        InlineSpan::Ref {
            target: InlineRef {
                kind,
                id: id.to_owned(),
                label: label.to_owned(),
                embed,
                raw: raw.to_owned(),
            },
            marks,
        }
    }

    #[test]
    fn handles_empty_plain_and_hard_breaks() {
        assert_eq!(parse_inline_spans(""), vec![]);
        assert_eq!(parse_inline_spans("Hello VibeValley"), vec![plain("Hello VibeValley")]);
        assert_eq!(
            parse_inline_spans("a\n\nb"),
            vec![plain("a"), InlineSpan::HardBreak, InlineSpan::HardBreak, plain("b")]
        );
        assert_eq!(
            parse_inline_spans("line1\r\nline2"),
            vec![plain("line1"), InlineSpan::HardBreak, plain("line2")]
        );
    }

    #[test]
    fn issue_333_unclosed_bold_with_nested_italic_and_bold() {
        // Exact regression case from #333:
        // Leading `**` is unclosed and must stay literal while `*斜体里有 **粗体** 嵌套*` parses cleanly.
        let src = "**未闭合的粗体、*斜体里有 **粗体** 嵌套*";
        let spans = parse_inline_spans(src);
        assert_eq!(
            spans,
            vec![
                plain("**未闭合的粗体、"),
                text("斜体里有 ", vec![InlineMark::Italic]),
                text("粗体", vec![InlineMark::Bold, InlineMark::Italic]),
                text(" 嵌套", vec![InlineMark::Italic]),
            ]
        );
        assert_eq!(spans_plain_text(&spans), "**未闭合的粗体、斜体里有 粗体 嵌套");
    }

    #[test]
    fn nested_bold_italic_triple_and_strike_combinations() {
        assert_eq!(
            parse_inline_spans("**bold *nested italic* end**"),
            vec![
                text("bold ", vec![InlineMark::Bold]),
                text("nested italic", vec![InlineMark::Bold, InlineMark::Italic]),
                text(" end", vec![InlineMark::Bold]),
            ]
        );

        assert_eq!(
            parse_inline_spans("*italic **nested bold** end*"),
            vec![
                text("italic ", vec![InlineMark::Italic]),
                text("nested bold", vec![InlineMark::Bold, InlineMark::Italic]),
                text(" end", vec![InlineMark::Italic]),
            ]
        );

        assert_eq!(
            parse_inline_spans("***bold and italic***"),
            vec![text("bold and italic", vec![InlineMark::Bold, InlineMark::Italic])]
        );

        assert_eq!(
            parse_inline_spans("***bold** and italic*"),
            vec![
                text("bold", vec![InlineMark::Bold, InlineMark::Italic]),
                text(" and italic", vec![InlineMark::Italic]),
            ]
        );

        assert_eq!(
            parse_inline_spans("***italic* and bold**"),
            vec![
                text("italic", vec![InlineMark::Bold, InlineMark::Italic]),
                text(" and bold", vec![InlineMark::Bold]),
            ]
        );

        assert_eq!(
            parse_inline_spans("~~strike **bold** and *em*~~"),
            vec![
                text("strike ", vec![InlineMark::Strike]),
                text("bold", vec![InlineMark::Bold, InlineMark::Strike]),
                text(" and ", vec![InlineMark::Strike]),
                text("em", vec![InlineMark::Strike, InlineMark::Italic]),
            ]
        );

        // Single tilde stays literal (e.g. `~5ms` or `10~20MB`).
        assert_eq!(parse_inline_spans("takes ~5ms (10~20MB)"), vec![plain("takes ~5ms (10~20MB)")]);
    }

    #[test]
    fn inline_code_protects_inner_syntax_and_nests_inside_marks() {
        let src = "Use `[[note:id|title]]`, `#99`, and `**not bold**` inside **code**.";
        let spans = parse_inline_spans(src);
        assert_eq!(
            spans,
            vec![
                plain("Use "),
                text("[[note:id|title]]", vec![InlineMark::Code]),
                plain(", "),
                text("#99", vec![InlineMark::Code]),
                plain(", and "),
                text("**not bold**", vec![InlineMark::Code]),
                plain(" inside "),
                text("code", vec![InlineMark::Bold]),
                plain("."),
            ]
        );

        // Inline code inside bold (with CJK punctuation right after closing `**`).
        let bold_code = "**机器 1 条命令退出码 `0`**：`build`";
        assert_eq!(
            parse_inline_spans(bold_code),
            vec![
                text("机器 1 条命令退出码 ", vec![InlineMark::Bold]),
                text("0", vec![InlineMark::Bold, InlineMark::Code]),
                plain("："),
                text("build", vec![InlineMark::Code]),
            ]
        );

        // Multi-backtick code span containing literal single backtick.
        assert_eq!(
            parse_inline_spans("Run ``a ` b`` now"),
            vec![plain("Run "), text("a ` b", vec![InlineMark::Code]), plain(" now")]
        );

        // Unclosed backtick run stays intact as literal text.
        assert_eq!(parse_inline_spans("unclosed `` ticks"), vec![plain("unclosed `` ticks")]);
    }

    #[test]
    fn markdown_links_support_nested_formatting_and_balanced_parens() {
        assert_eq!(
            parse_inline_spans("Read [**bold** `api`](https://vibevalley.dev/docs#top) today"),
            vec![
                plain("Read "),
                text(
                    "bold",
                    vec![
                        InlineMark::Link {
                            href: "https://vibevalley.dev/docs#top".to_owned()
                        },
                        InlineMark::Bold
                    ]
                ),
                text(
                    " ",
                    vec![InlineMark::Link {
                        href: "https://vibevalley.dev/docs#top".to_owned()
                    }]
                ),
                text(
                    "api",
                    vec![
                        InlineMark::Link {
                            href: "https://vibevalley.dev/docs#top".to_owned()
                        },
                        InlineMark::Code
                    ]
                ),
                plain(" today"),
            ]
        );

        assert_eq!(
            parse_inline_spans("[Rust](https://en.wikipedia.org/wiki/Rust_(programming_language))"),
            vec![text(
                "Rust",
                vec![InlineMark::Link {
                    href: "https://en.wikipedia.org/wiki/Rust_(programming_language)".to_owned()
                }]
            )]
        );
    }

    #[test]
    fn wikilinks_and_hash_issue_refs_respect_boundaries_without_splitting_tokens() {
        let src = "Open [[note:n1|Spec]], ![[issue:i2|Bug]], [[#42]], （#54）, #166/#169, #172、#173, 中文后紧跟#1, and https://x.dev/#99.";
        let spans = parse_inline_spans(src);
        let refs: Vec<&InlineRef> = spans
            .iter()
            .filter_map(|s| match s {
                InlineSpan::Ref { target, .. } => Some(target),
                _ => None,
            })
            .collect();

        assert_eq!(
            refs,
            vec![
                &InlineRef {
                    kind: InlineRefKind::Note,
                    id: "n1".to_owned(),
                    label: "Spec".to_owned(),
                    embed: false,
                    raw: "[[note:n1|Spec]]".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::Issue,
                    id: "i2".to_owned(),
                    label: "Bug".to_owned(),
                    embed: true,
                    raw: "![[issue:i2|Bug]]".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::IssueNumber,
                    id: "42".to_owned(),
                    label: "#42".to_owned(),
                    embed: false,
                    raw: "[[#42]]".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::IssueNumber,
                    id: "54".to_owned(),
                    label: "#54".to_owned(),
                    embed: false,
                    raw: "#54".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::IssueNumber,
                    id: "166".to_owned(),
                    label: "#166".to_owned(),
                    embed: false,
                    raw: "#166".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::IssueNumber,
                    id: "169".to_owned(),
                    label: "#169".to_owned(),
                    embed: false,
                    raw: "#169".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::IssueNumber,
                    id: "172".to_owned(),
                    label: "#172".to_owned(),
                    embed: false,
                    raw: "#172".to_owned(),
                },
                &InlineRef {
                    kind: InlineRefKind::IssueNumber,
                    id: "173".to_owned(),
                    label: "#173".to_owned(),
                    embed: false,
                    raw: "#173".to_owned(),
                },
            ]
        );
        assert_eq!(spans_to_markdown(&spans), src);
    }

    #[test]
    fn refs_preserve_outer_marks_and_unrecognized_wikilinks_stay_intact() {
        assert_eq!(
            parse_inline_spans("请看**[[note:n1|Spec]]**详情与 **#123**"),
            vec![
                plain("请看"),
                ref_span(InlineRefKind::Note, "n1", "Spec", false, "[[note:n1|Spec]]", vec![InlineMark::Bold]),
                plain("详情与 "),
                ref_span(InlineRefKind::IssueNumber, "123", "#123", false, "#123", vec![InlineMark::Bold]),
            ]
        );

        assert_eq!(
            parse_inline_spans("Keep [[unknown:foo]] and [[channel:general|Main]] and [[project:vv]]"),
            vec![
                plain("Keep [[unknown:foo]] and "),
                ref_span(InlineRefKind::Channel, "general", "Main", false, "[[channel:general|Main]]", vec![]),
                plain(" and "),
                ref_span(InlineRefKind::Project, "vv", "vv", false, "[[project:vv]]", vec![]),
            ]
        );
    }

    #[test]
    fn round_trips_canonical_markdown_and_serde_json() {
        let samples = [
            "统一 **Block Doc** 与 `bg-page` 及 ~~旧版~~ 和 *斜体*",
            "**bold *nested italic* end**",
            "Read [design doc](https://vibevalley.dev/docs#top) before shipping",
            "Keep **[[note:n1|Spec]]** bold",
            "Run ``a ` b`` now",
            "Line 1\nLine 2\n\nLine 4",
        ];
        for sample in samples {
            let spans = parse_inline_spans(sample);
            assert_eq!(spans_to_markdown(&spans), sample, "round-trip failed for: {sample}");
            let json = serde_json::to_string(&spans).expect("serialize spans");
            let decoded: Vec<InlineSpan> = serde_json::from_str(&json).expect("deserialize spans");
            assert_eq!(decoded, spans);
        }
    }

    #[test]
    fn backslash_escapes_prevent_spurious_formatting() {
        assert_eq!(parse_inline_spans(r"\*literal\* and \`not code\`"), vec![plain("*literal* and `not code`")]);
        // Non-punctuation backslashes remain untouched.
        assert_eq!(parse_inline_spans(r"C:\Users\demo"), vec![plain(r"C:\Users\demo")]);
    }

    #[test]
    fn crossing_delimiters_intraword_rule_of_three_and_malformed_links_never_split_mid_token() {
        // Crossing different delimiters: inner unclosed `~~` stays literal inside bold, trailing `~~` stays literal.
        assert_eq!(parse_inline_spans("**a ~~b** c~~"), vec![text("a ~~b", vec![InlineMark::Bold]), plain(" c~~")]);

        // CommonMark delimiter splitting: `**a *b**` matches `*b*`, then `*a *b**`, leaving leading `*` literal.
        assert_eq!(parse_inline_spans("**a *b**"), vec![plain("*"), text("a b", vec![InlineMark::Italic])]);

        // CommonMark rule of 3: intraword `**` (len 2) cannot close `*` (len 1) because (1 + 2) % 3 == 0.
        assert_eq!(parse_inline_spans("a*b**c*"), vec![plain("a"), text("b**c", vec![InlineMark::Italic])]);

        // Bold wrapping a markdown link and malformed / empty links remaining literal.
        assert_eq!(
            parse_inline_spans("**[link](https://a.dev)** [unclosed](https://b.dev [empty]()"),
            vec![
                text(
                    "link",
                    vec![
                        InlineMark::Link {
                            href: "https://a.dev".to_owned()
                        },
                        InlineMark::Bold
                    ]
                ),
                plain(" [unclosed](https://b.dev [empty]()"),
            ]
        );

        // Multi-byte emoji + CJK + ref serialization without raw fallback.
        assert_eq!(
            parse_inline_spans("🚀 **发布** [[note:n7|架构]] (#333)"),
            vec![
                plain("🚀 "),
                text("发布", vec![InlineMark::Bold]),
                plain(" "),
                ref_span(InlineRefKind::Note, "n7", "架构", false, "[[note:n7|架构]]", vec![]),
                plain(" ("),
                ref_span(InlineRefKind::IssueNumber, "333", "#333", false, "#333", vec![]),
                plain(")"),
            ]
        );

        let synthetic = InlineRef {
            kind: InlineRefKind::Note,
            id: "n7".to_owned(),
            label: "Architecture".to_owned(),
            embed: false,
            raw: String::new(),
        };
        assert_eq!(synthetic.to_markdown(), "[[note:n7|Architecture]]");
    }
}

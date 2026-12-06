//! True `O(n)` incremental streaming Markdown engine (`StreamDocEngine`) and lightweight
//! partial-JSON repairer for progressive rich-block rendering (`kpi`, `callout`, `chart`, `canvas`).
//!
//! Instead of re-parsing the entire accumulated Markdown string on every streamed token (`O(n^2)`),
//! `StreamDocEngine` freezes completed top-level blocks into an append-only `Vec<Block>` and only
//! parses the tiny active trailing block. When the tail is an unclosed fenced code block
//! (`mermaid`, `rust`, `chart`, `genui`, etc.), `markdown-rs` is bypassed completely until the
//! closing fence arrives, emitting a stable [`TrailingOpenFence`] that feeds a persistent
//! component slot without remounting.

use std::sync::Arc;

use nsh_base::text_view::{Block, CustomNode, Document, MarkdownExtension, Parser};

use crate::markdown_base::{vv_base_markdown_extensions, vv_markdown_extensions, vv_markdown_options};

/// Synthetic custom-node name inserted at the tail of a [`Document`] while a fenced block is still open.
pub(crate) const LIVE_FENCE_NODE_NAME: &str = "vv_live_fence";

/// Metadata for a fenced block whose opening fence arrived at `fence_start` and is currently open.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TrailingOpenFence {
    /// Byte offset of the opening fence in the full Markdown source (stable key for this block).
    pub fence_start: usize,
    /// Normalized fence info language (first whitespace-delimited token, lowercase), if any.
    pub language: Option<String>,
    /// Current body text inside the open fence (excluding opening line and any partial closer).
    pub body: String,
}

/// Output of one incremental [`StreamDocEngine::update`] tick.
#[derive(Debug, Clone)]
pub struct StreamDocUpdate {
    /// Shared [`Document`] snapshot ready to hand to `nsh_base::text_view().document(...)`.
    pub document: Arc<Document>,
    /// `false` when the block structure did not change (e.g., streaming inside an already-open live fence).
    pub document_changed: bool,
    /// Trailing unclosed fence (if the active tail is currently inside an open fenced block).
    pub open_fence: Option<TrailingOpenFence>,
    /// Number of bytes parsed by `markdown-rs` during this tick (for telemetry & perf guards).
    pub bytes_parsed: usize,
}

#[derive(Debug, Clone)]
struct ActiveFenceCursor {
    fence_char: u8,
    fence_len: usize,
    fence_start: usize,
    body_start: usize,
    /// Byte offset inside the full normalized source where the last complete `\n` inside this fence ended.
    scan_pos: usize,
    language: Option<String>,
}

/// Incremental `O(n)` streaming Markdown engine that freezes completed prefix blocks and tracks
/// open trailing fences in `O(delta)` time with zero AST cloning while inside a live fence.
pub struct StreamDocEngine {
    mentions: bool,
    allow_genui: bool,
    extensions: Vec<MarkdownExtension>,
    /// Exact copy of `source[..committed_end]` used to verify append-only continuity.
    committed_prefix: String,
    /// Immutable top-level blocks produced from `committed_prefix`.
    frozen_blocks: Vec<Block>,
    /// Active open fence cursor for `O(delta)` line scanning without re-scanning from fence start.
    active_fence: Option<ActiveFenceCursor>,
    last_source_len: usize,
    last_source_tail: [u8; 32],
    last_source_tail_len: usize,
    last_streaming: bool,
    last_doc: Arc<Document>,
    last_open_fence: Option<TrailingOpenFence>,
    /// Set when any line declares a Markdown link reference definition or footnote definition,
    /// triggering one final full-document parse on `streaming = false` for exact reference resolution.
    has_deferred_refs: bool,
    /// Cumulative bytes parsed by `markdown-rs` across the lifetime of this engine instance.
    total_bytes_parsed: usize,
}

impl StreamDocEngine {
    pub fn new(mentions: bool, allow_genui: bool) -> Self {
        let extensions = if allow_genui {
            vv_markdown_extensions(mentions)
        } else {
            vv_base_markdown_extensions(mentions)
        };
        Self {
            mentions,
            allow_genui,
            extensions,
            committed_prefix: String::new(),
            frozen_blocks: Vec::new(),
            active_fence: None,
            last_source_len: 0,
            last_source_tail: [0u8; 32],
            last_source_tail_len: 0,
            last_streaming: false,
            last_doc: Arc::new(Document::default()),
            last_open_fence: None,
            has_deferred_refs: false,
            total_bytes_parsed: 0,
        }
    }

    pub fn total_bytes_parsed(&self) -> usize {
        self.total_bytes_parsed
    }

    pub fn frozen_block_count(&self) -> usize {
        self.frozen_blocks.len()
    }

    pub fn reset(&mut self) {
        self.committed_prefix.clear();
        self.frozen_blocks.clear();
        self.active_fence = None;
        self.last_source_len = 0;
        self.last_source_tail_len = 0;
        self.last_streaming = false;
        self.last_doc = Arc::new(Document::default());
        self.last_open_fence = None;
        self.has_deferred_refs = false;
    }

    fn record_source_fingerprint(&mut self, source: &str, streaming: bool) {
        self.last_source_len = source.len();
        let bytes = source.as_bytes();
        let take = bytes.len().min(32);
        self.last_source_tail[..take].copy_from_slice(&bytes[bytes.len() - take..]);
        self.last_source_tail_len = take;
        self.last_streaming = streaming;
    }

    fn matches_last_source(&self, source: &str, streaming: bool) -> bool {
        if streaming != self.last_streaming || source.len() != self.last_source_len {
            return false;
        }
        let bytes = source.as_bytes();
        let take = bytes.len().min(32);
        take == self.last_source_tail_len && bytes[bytes.len() - take..] == self.last_source_tail[..take] && source.starts_with(&self.committed_prefix)
    }

    /// Reconfigures mention / GenUI flags, resetting frozen state only if the configuration changed.
    pub fn configure(&mut self, mentions: bool, allow_genui: bool) {
        if self.mentions != mentions || self.allow_genui != allow_genui {
            self.mentions = mentions;
            self.allow_genui = allow_genui;
            self.extensions = if allow_genui {
                vv_markdown_extensions(mentions)
            } else {
                vv_base_markdown_extensions(mentions)
            };
            self.reset();
        }
    }

    fn parse_chunk(&mut self, slice: &str, streaming: bool) -> Document {
        if slice.trim().is_empty() {
            return Document::default();
        }
        self.total_bytes_parsed += slice.len();
        Parser::new()
            .options(vv_markdown_options(streaming))
            .extensions(self.extensions.clone())
            .markdown(slice)
    }

    /// Updates the incremental document with the latest accumulated Markdown `source`.
    ///
    /// When `use_live_fence_slot` is true and `streaming` is true, an unclosed trailing fenced block
    /// is represented by a stable `LIVE_FENCE_NODE_NAME` marker block (whose attributes depend only
    /// on `(fence_start, language)`, not on the growing body) so `TextView` never remounts the
    /// active component while tokens stream into the fence. Subsequent chunks inside that same open
    /// fence run in `O(delta)` with zero `Document` or `Vec<Block>` clones.
    pub fn update(&mut self, source: &str, streaming: bool, use_live_fence_slot: bool) -> StreamDocUpdate {
        if self.matches_last_source(source, streaming) {
            return StreamDocUpdate {
                document: Arc::clone(&self.last_doc),
                document_changed: false,
                open_fence: self.last_open_fence.clone(),
                bytes_parsed: 0,
            };
        }

        let before_bytes = self.total_bytes_parsed;

        // Normalize CRLF only when present.
        let normalized_owned;
        let text: &str = if source.contains('\r') {
            normalized_owned = source.replace("\r\n", "\n").replace('\r', "\n");
            &normalized_owned
        } else {
            source
        };

        // Non-streaming or final completion: guarantee 100% AST equivalence with full parse.
        if !streaming {
            self.active_fence = None;
            let doc = if !self.committed_prefix.is_empty() && !self.has_deferred_refs && text.starts_with(&self.committed_prefix) {
                let tail = &text[self.committed_prefix.len()..];
                if contains_deferred_ref_def(tail) {
                    self.has_deferred_refs = true;
                    self.parse_chunk(text, false)
                } else {
                    let tail_doc = self.parse_chunk(tail, false);
                    let mut blocks = self.frozen_blocks.clone();
                    blocks.extend(tail_doc.blocks);
                    let mut doc = Document::new(blocks);
                    doc.footnotes = tail_doc.footnotes;
                    doc
                }
            } else {
                self.parse_chunk(text, false)
            };

            self.committed_prefix.clear();
            self.committed_prefix.push_str(text);
            self.frozen_blocks.clone_from(&doc.blocks);
            let doc_arc = Arc::new(doc);
            self.last_doc = Arc::clone(&doc_arc);
            self.last_open_fence = None;
            self.record_source_fingerprint(source, false);
            return StreamDocUpdate {
                document: doc_arc,
                document_changed: true,
                open_fence: None,
                bytes_parsed: self.total_bytes_parsed - before_bytes,
            };
        }

        // Fast O(delta) path when appending inside an already-open live fence slot:
        // scan ONLY newly arrived bytes past `cursor.scan_pos` with zero AST cloning!
        if use_live_fence_slot
            && let Some(mut cursor) = self.active_fence.take()
            && text.len() >= cursor.scan_pos
            && text.starts_with(&self.committed_prefix)
        {
            let mut pos = cursor.scan_pos;
            let mut closed = false;
            while pos < text.len() {
                match text[pos..].find('\n') {
                    Some(rel_nl) => {
                        let line = &text[pos..pos + rel_nl];
                        if is_closing_fence(line, cursor.fence_char, cursor.fence_len) {
                            closed = true;
                            break;
                        }
                        pos += rel_nl + 1;
                    }
                    None => {
                        let line = &text[pos..];
                        let body_end = if is_partial_closing_fence(line, cursor.fence_char, cursor.fence_len) {
                            pos
                        } else {
                            text.len()
                        };
                        cursor.scan_pos = pos;
                        let fence = TrailingOpenFence {
                            fence_start: cursor.fence_start,
                            language: cursor.language.clone(),
                            body: text[cursor.body_start.min(body_end)..body_end].to_owned(),
                        };
                        self.active_fence = Some(cursor);
                        self.last_open_fence = Some(fence.clone());
                        self.record_source_fingerprint(source, true);
                        return StreamDocUpdate {
                            document: Arc::clone(&self.last_doc),
                            document_changed: false,
                            open_fence: Some(fence),
                            bytes_parsed: 0,
                        };
                    }
                }
            }
            if !closed {
                cursor.scan_pos = pos;
                let fence = TrailingOpenFence {
                    fence_start: cursor.fence_start,
                    language: cursor.language.clone(),
                    body: text[cursor.body_start.min(text.len())..].to_owned(),
                };
                self.active_fence = Some(cursor);
                self.last_open_fence = Some(fence.clone());
                self.record_source_fingerprint(source, true);
                return StreamDocUpdate {
                    document: Arc::clone(&self.last_doc),
                    document_changed: false,
                    open_fence: Some(fence),
                    bytes_parsed: 0,
                };
            }
            // Fence closed! Fall through to normal boundary commit path.
        }

        // Streaming mode: verify append-only continuity against committed prefix.
        if !text.starts_with(&self.committed_prefix) {
            self.committed_prefix.clear();
            self.frozen_blocks.clear();
            self.active_fence = None;
            self.has_deferred_refs = false;
        }

        let start = self.committed_prefix.len();
        let rem = &text[start..];
        let scan = scan_safe_boundary(rem, start);

        // Freeze newly completed prefix segment (parsed ONCE, never again).
        if scan.commit_rel > 0 {
            let newly_committed = &rem[..scan.commit_rel];
            if contains_deferred_ref_def(newly_committed) {
                self.has_deferred_refs = true;
            }
            let chunk_doc = self.parse_chunk(newly_committed, false);
            self.frozen_blocks.extend(chunk_doc.blocks);
            self.committed_prefix.push_str(newly_committed);
        }

        let tail_start = self.committed_prefix.len();
        let mut blocks = self.frozen_blocks.clone();
        let mut footnotes = Vec::new();
        let mut open_fence = None;

        if let Some((fence, cursor)) = scan.open_fence {
            if use_live_fence_slot {
                let mut node = CustomNode::new(LIVE_FENCE_NODE_NAME).with_attribute("slot", fence.fence_start.to_string());
                if let Some(lang) = &fence.language {
                    node = node.with_attribute("lang", lang.clone());
                }
                blocks.push(Block::Custom(node));
                self.active_fence = Some(cursor);
                open_fence = Some(fence);
            } else {
                let tail_doc = self.parse_chunk(&text[tail_start..], true);
                blocks.extend(tail_doc.blocks);
                footnotes = tail_doc.footnotes;
                self.active_fence = None;
                open_fence = Some(fence);
            }
        } else {
            self.active_fence = None;
            let tail = &text[tail_start..];
            if !tail.trim().is_empty() {
                let tail_doc = self.parse_chunk(tail, true);
                blocks.extend(tail_doc.blocks);
                footnotes = tail_doc.footnotes;
            }
        }

        let mut doc = Document::new(blocks);
        doc.footnotes = footnotes;
        let doc_arc = Arc::new(doc);
        self.last_doc = Arc::clone(&doc_arc);
        self.last_open_fence = open_fence.clone();
        self.record_source_fingerprint(source, true);

        StreamDocUpdate {
            document: doc_arc,
            document_changed: true,
            open_fence,
            bytes_parsed: self.total_bytes_parsed - before_bytes,
        }
    }
}

struct BoundaryScan {
    /// Relative byte offset inside `rem` up to which content is safely complete and freezeable.
    commit_rel: usize,
    /// Present when `rem` ends inside an unclosed top-level fenced code block.
    open_fence: Option<(TrailingOpenFence, ActiveFenceCursor)>,
}

/// Scans `rem` (which starts at absolute offset `base_offset`) to find the furthest safe
/// top-level block commit boundary and detect any trailing unclosed fenced block.
fn scan_safe_boundary(rem: &str, base_offset: usize) -> BoundaryScan {
    let mut commit_rel = 0usize;
    let mut pos = 0usize;
    let mut in_fence: Option<(u8, usize, usize, usize, Option<String>)> = None; // (ch, len, fence_start_rel, body_start_rel, lang)
    let mut in_math = false;
    let mut in_block = false;
    let mut pending_blank_end: Option<usize> = None;

    while pos < rem.len() {
        let rel_nl = rem[pos..].find('\n');
        let (line_end, next_pos, has_nl) = match rel_nl {
            Some(nl) => (pos + nl, pos + nl + 1, true),
            None => (rem.len(), rem.len(), false),
        };
        let line = &rem[pos..line_end];

        if let Some((fch, flen, fstart, body_start, ref lang)) = in_fence {
            if has_nl && is_closing_fence(line, fch, flen) {
                in_fence = None;
                in_block = false;
                pending_blank_end = None;
                commit_rel = next_pos;
            } else if !has_nl {
                // Reached EOF inside an unclosed fence.
                let body_end = if is_partial_closing_fence(line, fch, flen) { pos } else { rem.len() };
                let body = rem[body_start.min(body_end)..body_end].to_owned();
                let cursor = ActiveFenceCursor {
                    fence_char: fch,
                    fence_len: flen,
                    fence_start: base_offset + fstart,
                    body_start: base_offset + body_start,
                    scan_pos: base_offset + pos,
                    language: lang.clone(),
                };
                return BoundaryScan {
                    commit_rel: commit_rel.max(fstart),
                    open_fence: Some((
                        TrailingOpenFence {
                            fence_start: base_offset + fstart,
                            language: lang.clone(),
                            body,
                        },
                        cursor,
                    )),
                };
            }
            pos = next_pos;
            continue;
        }

        if in_math {
            if has_nl && line.trim() == "$$" {
                in_math = false;
                in_block = false;
                pending_blank_end = None;
                commit_rel = next_pos;
            }
            pos = next_pos;
            continue;
        }

        // Check blank line.
        if line.trim().is_empty() {
            if has_nl && in_block {
                pending_blank_end = Some(next_pos);
            } else if has_nl && !in_block {
                // Leading blank lines between blocks can advance commit_rel safely.
                commit_rel = next_pos;
            }
            pos = next_pos;
            continue;
        }

        // Check opening display math `$$`.
        if has_nl && line.trim() == "$$" {
            if let Some(blank_end) = pending_blank_end.take() {
                commit_rel = blank_end;
            } else if in_block {
                commit_rel = pos;
            }
            in_math = true;
            in_block = true;
            pos = next_pos;
            continue;
        }

        // Check opening fenced code block (0-3 leading spaces + >=3 backticks or tildes).
        if let Some((fch, flen, lang)) = parse_opening_fence(line) {
            if !has_nl {
                // Opening fence line itself is still being typed; hold it in tail without creating an open fence yet.
                if let Some(blank_end) = pending_blank_end.take() {
                    commit_rel = blank_end;
                }
                break;
            }
            if let Some(blank_end) = pending_blank_end.take() {
                commit_rel = blank_end;
            } else if in_block {
                commit_rel = pos;
            }
            in_fence = Some((fch, flen, pos, next_pos, lang));
            in_block = true;
            pos = next_pos;
            continue;
        }

        // A blank line followed by a non-continuation top-level line commits everything before the blank line.
        if let Some(blank_end) = pending_blank_end.take() {
            if !could_continue_previous_block(line) {
                commit_rel = blank_end;
            }
        } else if in_block && has_nl && is_atx_heading(line) {
            // ATX heading cleanly terminates a preceding paragraph/table/blockquote/list.
            commit_rel = pos;
        }

        in_block = true;
        pos = next_pos;
    }

    // If loop finished on `\n` while inside an open fence (e.g. ` ```mermaid\n `).
    if let Some((fch, flen, fstart, body_start, lang)) = in_fence {
        let body = rem[body_start.min(rem.len())..].to_owned();
        let cursor = ActiveFenceCursor {
            fence_char: fch,
            fence_len: flen,
            fence_start: base_offset + fstart,
            body_start: base_offset + body_start,
            scan_pos: base_offset + rem.len(),
            language: lang.clone(),
        };
        return BoundaryScan {
            commit_rel: commit_rel.max(fstart),
            open_fence: Some((
                TrailingOpenFence {
                    fence_start: base_offset + fstart,
                    language: lang,
                    body,
                },
                cursor,
            )),
        };
    }

    BoundaryScan { commit_rel, open_fence: None }
}

fn leading_spaces(line: &str) -> (usize, &str) {
    let bytes = line.as_bytes();
    let mut n = 0usize;
    while n < bytes.len() && bytes[n] == b' ' {
        n += 1;
    }
    (n, &line[n..])
}

fn parse_opening_fence(line: &str) -> Option<(u8, usize, Option<String>)> {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 {
        return None;
    }
    let first = *rest.as_bytes().first()?;
    if first != b'`' && first != b'~' {
        return None;
    }
    let len = rest.bytes().take_while(|&b| b == first).count();
    if len < 3 {
        return None;
    }
    let info = rest[len..].trim();
    // Per CommonMark, backtick info strings cannot contain backticks.
    if first == b'`' && info.contains('`') {
        return None;
    }
    let lang = info.split_ascii_whitespace().next().filter(|s| !s.is_empty()).map(|s| s.to_ascii_lowercase());
    Some((first, len, lang))
}

fn is_closing_fence(line: &str, ch: u8, min_len: usize) -> bool {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 {
        return false;
    }
    let count = rest.bytes().take_while(|&b| b == ch).count();
    count >= min_len && rest[count..].trim().is_empty()
}

fn is_partial_closing_fence(line: &str, ch: u8, min_len: usize) -> bool {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 || rest.is_empty() {
        return false;
    }
    let count = rest.bytes().take_while(|&b| b == ch).count();
    count > 0 && count <= min_len && rest[count..].is_empty()
}

fn is_atx_heading(line: &str) -> bool {
    let (indent, rest) = leading_spaces(line);
    if indent > 3 {
        return false;
    }
    let hashes = rest.bytes().take_while(|&b| b == b'#').count();
    (1..=6).contains(&hashes) && rest.as_bytes().get(hashes).is_none_or(|b| *b == b' ' || *b == b'\t')
}

fn could_continue_previous_block(line: &str) -> bool {
    let bytes = line.as_bytes();
    if bytes.is_empty() {
        return true;
    }
    // Indented continuation of a list item or indented code block.
    if bytes[0] == b' ' || bytes[0] == b'\t' {
        return true;
    }
    // List markers (`- `, `* `, `+ `, `1. `, `1) `), blockquotes (`>`), table rows (`|`), setext underlines (`===`/`---`).
    if matches!(bytes[0], b'-' | b'*' | b'+' | b'>' | b'|' | b'=') {
        return true;
    }
    // Ordered list marker `digits.` or `digits)`
    let digits = bytes.iter().take_while(|b| b.is_ascii_digit()).count();
    if digits > 0 && bytes.get(digits).is_some_and(|b| *b == b'.' || *b == b')') {
        return true;
    }
    // Reference link or footnote definition.
    if bytes[0] == b'[' {
        return true;
    }
    false
}

fn contains_deferred_ref_def(slice: &str) -> bool {
    for line in slice.lines() {
        let (indent, rest) = leading_spaces(line);
        if indent <= 3
            && rest.starts_with('[')
            && let Some(close) = rest.find("]:")
            && close > 1
        {
            return true;
        }
    }
    false
}

/// Best-effort partial-JSON repairer for streaming `kpi`, `callout`, `chart`, and `canvas` blocks.
///
/// Closes open string quotes, strips incomplete trailing keys/commas/colons, and balances open
/// `{` / `[` delimiters so `serde_json::from_str` can progressively render valid partial values.
pub fn repair_partial_json(raw: &str) -> Option<String> {
    let trimmed = raw.trim_start();
    if trimmed.is_empty() || (!trimmed.starts_with('{') && !trimmed.starts_with('[')) {
        return None;
    }

    // Fast path: already valid JSON.
    if serde_json::from_str::<serde_json::Value>(trimmed).is_ok() {
        return Some(trimmed.to_owned());
    }

    let mut out = String::with_capacity(trimmed.len() + 16);
    let mut stack: Vec<u8> = Vec::new();
    let mut in_string = false;
    let mut escaped = false;

    for ch in trimmed.chars() {
        out.push(ch);
        if in_string {
            if escaped {
                escaped = false;
            } else if ch == '\\' {
                escaped = true;
            } else if ch == '"' {
                in_string = false;
            }
        } else {
            match ch {
                '"' => in_string = true,
                '{' => stack.push(b'}'),
                '[' => stack.push(b']'),
                '}' | ']' if stack.last() == Some(&(ch as u8)) => {
                    stack.pop();
                }
                _ => {}
            }
        }
    }

    if in_string {
        if escaped {
            out.pop();
        }
        out.push('"');
    }

    // Repeatedly trim dangling tokens at the tail (`:`, `,`, trailing partial literal/key without value).
    for _ in 0..8 {
        let candidate = close_json_stack(&out, &stack);
        if serde_json::from_str::<serde_json::Value>(&candidate).is_ok() {
            return Some(candidate);
        }
        if !trim_incomplete_json_tail(&mut out, &mut stack) {
            break;
        }
    }

    let final_candidate = close_json_stack(&out, &stack);
    serde_json::from_str::<serde_json::Value>(&final_candidate).ok().map(|_| final_candidate)
}

fn close_json_stack(prefix: &str, stack: &[u8]) -> String {
    let mut s = prefix.trim_end().to_owned();
    while s.ends_with(',') {
        s.pop();
        s = s.trim_end().to_owned();
    }
    for &close in stack.iter().rev() {
        s.push(close as char);
    }
    s
}

fn trim_incomplete_json_tail(buf: &mut String, stack: &mut Vec<u8>) -> bool {
    let trimmed_len = buf.trim_end().len();
    buf.truncate(trimmed_len);
    if buf.is_empty() {
        return false;
    }

    // Drop trailing comma or colon.
    if buf.ends_with(',') || buf.ends_with(':') {
        buf.pop();
        return true;
    }

    // Drop a dangling `"key"` directly inside an object (after `{` or `,`) that has no `: value`.
    if stack.last() == Some(&b'}')
        && buf.ends_with('"')
        && let Some(open_q) = find_matching_quote_backwards(buf)
    {
        let before = buf[..open_q].trim_end();
        if before.ends_with('{') || before.ends_with(',') {
            buf.truncate(before.len());
            if buf.ends_with(',') {
                buf.pop();
            }
            return true;
        }
    }

    // Drop a partial bare token (`tr`, `fal`, `nu`, `12.`, `-`) or lone opener `{`/`[`.
    let last = buf.as_bytes()[buf.len() - 1];
    if last == b'{' && stack.last() == Some(&b'}') {
        buf.pop();
        stack.pop();
        return true;
    }
    if last == b'[' && stack.last() == Some(&b']') {
        buf.pop();
        stack.pop();
        return true;
    }
    if last.is_ascii_alphanumeric() || matches!(last, b'-' | b'+' | b'.') {
        while let Some(b) = buf.as_bytes().last().copied() {
            if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'+' | b'.') {
                buf.pop();
            } else {
                break;
            }
        }
        return true;
    }
    false
}

fn find_matching_quote_backwards(s: &str) -> Option<usize> {
    let bytes = s.as_bytes();
    if bytes.len() < 2 || bytes[bytes.len() - 1] != b'"' {
        return None;
    }
    let mut i = bytes.len() - 1;
    while i > 0 {
        i -= 1;
        if bytes[i] == b'"' {
            let mut backslashes = 0usize;
            let mut j = i;
            while j > 0 && bytes[j - 1] == b'\\' {
                backslashes += 1;
                j -= 1;
            }
            if backslashes.is_multiple_of(2) {
                return Some(i);
            }
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::markdown_base::parse_vv_markdown;

    #[test]
    fn stream_doc_engine_achieves_linear_bytes_and_exact_final_equivalence() {
        let doc_text = r#"# Streaming Test

Intro paragraph with **bold** and #42.

```mermaid
flowchart LR
  A[Start] --> B[End]
```

Second paragraph after closed mermaid fence.

```rust
fn main() {
    println!("hello");
}
```

- Item 1
- Item 2

Final paragraph.
"#;

        let mut engine = StreamDocEngine::new(true, true);
        let mut saw_frozen_mermaid_while_streaming = false;
        let mut saw_live_fence_slot = false;

        let mut pos = 0usize;
        while pos < doc_text.len() {
            let mut next = (pos + 17).min(doc_text.len());
            while next < doc_text.len() && !doc_text.is_char_boundary(next) {
                next += 1;
            }
            let upd = engine.update(&doc_text[..next], true, true);
            if upd.open_fence.is_some() {
                saw_live_fence_slot = true;
            }
            // Once we've streamed past the mermaid closing fence, it must already be frozen as a real Custom(mermaid) block!
            if next > doc_text.find("Second paragraph").unwrap()
                && upd
                    .document
                    .blocks
                    .iter()
                    .any(|b| matches!(b, Block::Custom(c) if c.name == crate::markdown_base::CustomNodeKind::Mermaid.as_name()))
            {
                saw_frozen_mermaid_while_streaming = true;
            }
            pos = next;
        }

        let final_upd = engine.update(doc_text, false, true);
        let reference = parse_vv_markdown(doc_text, true, false);
        assert_eq!(final_upd.document.blocks, reference.blocks, "final blocks must equal full parse");
        assert_eq!(final_upd.document.footnotes, reference.footnotes);
        assert!(saw_live_fence_slot, "must emit live fence slot while streaming open fences");
        assert!(saw_frozen_mermaid_while_streaming, "closed mermaid fence must freeze before message ends");
        assert!(
            engine.total_bytes_parsed() < doc_text.len() * 6,
            "expected near-linear parsed bytes, got {} vs doc len {}",
            engine.total_bytes_parsed(),
            doc_text.len()
        );
    }

    #[test]
    fn stream_doc_engine_preserves_reference_links_at_final_flush() {
        let doc_text = "See [VibeValley][vv] for details.\n\nMiddle paragraph.\n\n[vv]: https://vibevalley.dev\n";
        let mut engine = StreamDocEngine::new(true, true);
        let _ = engine.update(&doc_text[..40], true, true);
        let final_upd = engine.update(doc_text, false, true);
        let reference = parse_vv_markdown(doc_text, true, false);
        assert_eq!(final_upd.document.blocks, reference.blocks);
    }

    #[test]
    fn repair_partial_json_progressively_recovers_kpi_and_chart_prefixes() {
        let kpi = r#"{"items":[{"label":"Latency","value":"12ms","tone":"leaf"},{"label":"Cache","val"#;
        let repaired = repair_partial_json(kpi).expect("repaired kpi");
        let parsed: serde_json::Value = serde_json::from_str(&repaired).expect("valid json");
        assert_eq!(parsed["items"][0]["label"], "Latency");
        assert_eq!(parsed["items"][1]["label"], "Cache");

        let chart = r#"{"type":"bar","title":"Cost","labels":["Parse","Code"],"series":[{"name":"Before","data":[1800, 24"#;
        let repaired_chart = repair_partial_json(chart).expect("repaired chart");
        let parsed_chart: serde_json::Value = serde_json::from_str(&repaired_chart).expect("valid chart json");
        assert_eq!(parsed_chart["type"], "bar");
        assert_eq!(parsed_chart["series"][0]["data"][0], 1800);
    }
}

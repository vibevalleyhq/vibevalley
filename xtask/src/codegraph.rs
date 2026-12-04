//! Shared Rust/TS source scanning, single-pass `CodeGraph` indexing,
//! `#[cfg(test)]` exclusion, path/module classification, and Tarjan SCC graph algorithms.

use std::collections::{BTreeMap, BTreeSet, VecDeque};
use std::fs;
use std::io::Write as _;
use std::path::Path;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SourceFile {
    /// POSIX path relative to repository root, e.g. `crates/server/src/lib.rs`.
    pub path: String,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CodeSite {
    pub file: String,
    pub line: usize,
    pub snippet: String,
}

pub struct StrippedRust {
    pub code: String,
    pub excluded_submodules: Vec<String>,
}

pub struct LineIndex {
    lines: Vec<String>,
    starts: Vec<usize>,
}

impl LineIndex {
    pub fn new(source: &str) -> Self {
        let lines = source.split('\n').map(str::to_owned).collect();
        let mut starts = vec![0];
        for (i, &b) in source.as_bytes().iter().enumerate() {
            if b == b'\n' {
                starts.push(i + 1);
            }
        }
        Self { lines, starts }
    }

    pub fn line_at(&self, byte_offset: usize) -> usize {
        self.starts.partition_point(|&start| start <= byte_offset).max(1)
    }

    pub fn snippet_at(&self, line: usize) -> &str {
        self.lines.get(line.saturating_sub(1)).map_or("", |s| s.trim())
    }

    pub fn lines(&self) -> &[String] {
        &self.lines
    }
}

pub fn round2(value: f64) -> f64 {
    (value * 100.0).round() / 100.0
}

pub fn compute_instability(fan_in: usize, fan_out: usize) -> f64 {
    let total = fan_in + fan_out;
    if total == 0 { 0.0 } else { round2(fan_out as f64 / total as f64) }
}

pub fn write_stdout_line(text: &str) -> Result<(), String> {
    let mut out = std::io::stdout().lock();
    if let Err(err) = writeln!(out, "{text}")
        && err.kind() != std::io::ErrorKind::BrokenPipe
    {
        return Err(format!("failed to write stdout: {err}"));
    }
    Ok(())
}

pub fn parse_positive_usize(raw: &str) -> Option<usize> {
    raw.parse::<usize>().ok().filter(|&n| n > 0)
}

pub fn is_ident_start(b: u8) -> bool {
    b.is_ascii_alphabetic() || b == b'_'
}

pub fn is_ident_char(b: u8) -> bool {
    is_ident_start(b) || b.is_ascii_digit()
}

pub fn is_snake_case_module_name(name: &str) -> bool {
    let bytes = name.as_bytes();
    let Some(&first) = bytes.first() else {
        return false;
    };
    first.is_ascii_lowercase() && bytes[1..].iter().all(|&b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'_')
}

pub fn skip_ws_bytes(bytes: &[u8], mut idx: usize) -> usize {
    while idx < bytes.len() && bytes[idx].is_ascii_whitespace() {
        idx += 1;
    }
    idx
}

pub fn blank_range(out: &mut Vec<u8>, source: &[u8], from: usize, to: usize) {
    let end = to.min(source.len());
    for &b in &source[from..end] {
        out.push(if b == b'\n' { b'\n' } else { b' ' });
    }
}

fn blank_in_place(buf: &mut [u8], from: usize, to: usize) {
    let end = to.min(buf.len());
    for b in &mut buf[from..end] {
        if *b != b'\n' {
            *b = b' ';
        }
    }
}

pub fn next_char_len(bytes: &[u8], idx: usize) -> usize {
    if idx >= bytes.len() {
        return 0;
    }
    let first = bytes[idx];
    if first < 0x80 {
        1
    } else if first & 0b1110_0000 == 0b1100_0000 {
        2.min(bytes.len() - idx)
    } else if first & 0b1111_0000 == 0b1110_0000 {
        3.min(bytes.len() - idx)
    } else {
        4.min(bytes.len() - idx)
    }
}

// ---------------------------------------------------------------------------
// Low-level Rust comment & literal scanning primitives (single source of truth)
// ---------------------------------------------------------------------------

pub fn scan_rust_comment_end(bytes: &[u8], start: usize) -> Option<usize> {
    let len = bytes.len();
    let next = bytes.get(start + 1).copied();
    if bytes[start] == b'/' && next == Some(b'/') {
        let mut i = start + 2;
        while i < len && bytes[i] != b'\n' {
            i += 1;
        }
        return Some(i);
    }
    if bytes[start] == b'/' && next == Some(b'*') {
        let mut i = start + 2;
        let mut depth = 1usize;
        while i < len && depth > 0 {
            if bytes[i] == b'/' && bytes.get(i + 1) == Some(&b'*') {
                depth += 1;
                i += 2;
            } else if bytes[i] == b'*' && bytes.get(i + 1) == Some(&b'/') {
                depth -= 1;
                i += 2;
            } else {
                i += next_char_len(bytes, i);
            }
        }
        return Some(i);
    }
    None
}

/// Scans a Rust raw string (`r"..."`, `r#"..."#`, `br#"..."#`, `cr#"..."#`).
/// Returns `(content_start, content_end, token_end)` if `start` begins a raw string literal.
pub fn scan_rust_raw_string(bytes: &[u8], start: usize, allow_c_prefix: bool) -> Option<(usize, usize, usize)> {
    let len = bytes.len();
    let ch = bytes[start];
    let next = bytes.get(start + 1).copied();
    let prev_is_ident = start > 0 && is_ident_char(bytes[start - 1]);
    if prev_is_ident {
        return None;
    }
    let prefix_len = if ch == b'r' && (next == Some(b'"') || next == Some(b'#')) {
        1
    } else if (ch == b'b' || (allow_c_prefix && ch == b'c')) && next == Some(b'r') {
        2
    } else {
        return None;
    };
    let mut cursor = start + prefix_len;
    let mut hashes = 0usize;
    while cursor < len && bytes[cursor] == b'#' {
        hashes += 1;
        cursor += 1;
    }
    if bytes.get(cursor) != Some(&b'"') {
        return None;
    }
    let content_start = cursor + 1;
    cursor = content_start;
    while cursor < len {
        if bytes[cursor] == b'"' {
            let mut matched = 0usize;
            while matched < hashes && bytes.get(cursor + 1 + matched) == Some(&b'#') {
                matched += 1;
            }
            if matched == hashes {
                return Some((content_start, cursor, cursor + 1 + hashes));
            }
        }
        cursor += next_char_len(bytes, cursor);
    }
    Some((content_start, len, len))
}

/// Scans a Rust quoted string (`"..."`, `b"..."`, `c"..."`).
/// Returns `(content_start, content_end, token_end)` if `start` begins a quoted string literal.
pub fn scan_rust_quoted_string(bytes: &[u8], start: usize, allow_c_prefix: bool) -> Option<(usize, usize, usize)> {
    let len = bytes.len();
    let ch = bytes[start];
    let next = bytes.get(start + 1).copied();
    let prev_is_ident = start > 0 && is_ident_char(bytes[start - 1]);
    let content_start = if ch == b'"' {
        start + 1
    } else if !prev_is_ident && (ch == b'b' || (allow_c_prefix && ch == b'c')) && next == Some(b'"') {
        start + 2
    } else {
        return None;
    };
    let mut i = content_start;
    while i < len {
        if bytes[i] == b'\\' {
            i += 1;
            i += next_char_len(bytes, i);
            continue;
        }
        if bytes[i] == b'"' {
            return Some((content_start, i, i + 1));
        }
        i += next_char_len(bytes, i);
    }
    Some((content_start, len, len))
}

/// Scans a Rust char/byte-char literal (`'a'`, `'\n'`, `b'x'`), distinguishing it from lifetimes (`'a`).
pub fn scan_rust_char_literal_end(source: &str, bytes: &[u8], start: usize) -> Option<usize> {
    let len = bytes.len();
    let ch = bytes[start];
    let next = bytes.get(start + 1).copied();
    let prev_is_ident = start > 0 && is_ident_char(bytes[start - 1]);
    let quote_pos = if ch == b'\'' {
        start
    } else if !prev_is_ident && ch == b'b' && next == Some(b'\'') {
        start + 1
    } else {
        return None;
    };
    let after_quote = bytes.get(quote_pos + 1).copied()?;
    if after_quote == b'\\' {
        let mut cursor = quote_pos + 2;
        while cursor < len && bytes[cursor] != b'\n' {
            if bytes[cursor] == b'\\' {
                cursor += 1;
                cursor += next_char_len(bytes, cursor);
                continue;
            }
            if bytes[cursor] == b'\'' {
                return Some(cursor + 1);
            }
            cursor += next_char_len(bytes, cursor);
        }
        return Some(cursor);
    }
    if after_quote != b'\''
        && after_quote != b'\n'
        && let Some(scalar) = source[quote_pos + 1..].chars().next()
    {
        let close_pos = quote_pos + 1 + scalar.len_utf8();
        if bytes.get(close_pos) == Some(&b'\'') {
            return Some(close_pos + 1);
        }
    }
    None
}

fn strip_rust_impl(source: &str, blank_literals: bool) -> String {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::with_capacity(len);
    let mut i = 0usize;

    while i < len {
        if let Some(end) = scan_rust_comment_end(bytes, i) {
            blank_range(&mut out, bytes, i, end);
            i = end;
            continue;
        }
        if let Some((_, _, end)) = scan_rust_raw_string(bytes, i, true) {
            if blank_literals {
                blank_range(&mut out, bytes, i, end);
            } else {
                out.extend_from_slice(&bytes[i..end]);
            }
            i = end;
            continue;
        }
        if let Some((_, _, end)) = scan_rust_quoted_string(bytes, i, true) {
            if blank_literals {
                blank_range(&mut out, bytes, i, end);
            } else {
                out.extend_from_slice(&bytes[i..end]);
            }
            i = end;
            continue;
        }
        if blank_literals && let Some(end) = scan_rust_char_literal_end(source, bytes, i) {
            blank_range(&mut out, bytes, i, end);
            i = end;
            continue;
        }
        let step = next_char_len(bytes, i);
        out.extend_from_slice(&bytes[i..i + step]);
        i += step;
    }

    String::from_utf8(out).expect("Rust stripper preserves valid UTF-8")
}

/// Replaces Rust comments and string/char literals with spaces while preserving newlines
/// and byte offsets so 1-based line numbers stay exact.
pub fn strip_rust_comments_and_literals(source: &str) -> String {
    strip_rust_impl(source, true)
}

/// Strips Rust `//` and nested `/* ... */` comments while preserving string/char literals and 1-based line offsets.
pub fn strip_rust_comments_keep_strings(source: &str) -> String {
    strip_rust_impl(source, false)
}

/// Strips Rust comments and `#[cfg(test)]` regions while keeping string literals and exact byte offsets.
pub fn strip_rust_comments_keep_strings_non_test(raw: &str, file_path: &str) -> String {
    let no_comments = strip_rust_comments_keep_strings(raw);
    let no_lit = strip_rust_comments_and_literals(raw);
    let no_cfg = strip_cfg_test_and_collect_excluded(raw, &no_lit, file_path).code;
    let mut out = no_comments.into_bytes();
    let nl = no_lit.as_bytes();
    let nc = no_cfg.as_bytes();
    let mut i = 0usize;
    while i < nl.len().min(nc.len()) {
        if nl[i] != nc[i] {
            while i < nc.len() && nc[i].is_ascii_whitespace() {
                if i < out.len() && out[i] != b'\n' {
                    out[i] = b' ';
                }
                i += 1;
            }
        } else {
            i += 1;
        }
    }
    String::from_utf8(out).expect("comment/test stripper preserves UTF-8")
}

/// Scans non-comment Rust string literals (`"..."`, `r#"..."#`, `b"..."`, `br#"..."#`) and returns `(byte_offset, inner_slice)`.
pub fn scan_rust_string_literals_with_offsets(source: &str) -> Vec<(usize, &str)> {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::new();
    let mut i = 0usize;

    while i < len {
        if let Some(end) = scan_rust_comment_end(bytes, i) {
            i = end;
            continue;
        }
        if let Some(end) = scan_rust_char_literal_end(source, bytes, i) {
            i = end;
            continue;
        }
        if let Some((cs, ce, end)) = scan_rust_raw_string(bytes, i, false) {
            if end <= len && ce < end {
                out.push((i, &source[cs..ce]));
            }
            i = end;
            continue;
        }
        if let Some((cs, ce, end)) = scan_rust_quoted_string(bytes, i, false) {
            if end <= len && ce < end {
                out.push((i, &source[cs..ce]));
            }
            i = end;
            continue;
        }
        i += next_char_len(bytes, i);
    }

    out
}

/// Strips `//` and `/* */` comments from TS/JS while keeping exact byte offsets, newlines, string literals, and template literals.
pub fn strip_ts_comments_keep_strings(source: &str) -> String {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::with_capacity(len);
    let mut i = 0usize;
    let mut template_brace_depths: Vec<usize> = Vec::new();
    let mut brace_depth = 0usize;

    while i < len {
        let b = bytes[i];
        let next = bytes.get(i + 1).copied();

        if b == b'/' && next == Some(b'/') {
            let start = i;
            i += 2;
            while i < len && bytes[i] != b'\n' {
                i += next_char_len(bytes, i);
            }
            blank_range(&mut out, bytes, start, i);
            continue;
        }
        if b == b'/' && next == Some(b'*') {
            let start = i;
            i += 2;
            while i < len {
                if bytes[i] == b'*' && bytes.get(i + 1) == Some(&b'/') {
                    i += 2;
                    break;
                }
                i += next_char_len(bytes, i);
            }
            blank_range(&mut out, bytes, start, i);
            continue;
        }
        if b == b'\'' || b == b'"' {
            let quote = b;
            let start = i;
            i += 1;
            while i < len {
                if bytes[i] == b'\\' {
                    i += 1;
                    i += next_char_len(bytes, i);
                    continue;
                }
                if bytes[i] == quote {
                    i += 1;
                    break;
                }
                if bytes[i] == b'\n' {
                    break;
                }
                i += next_char_len(bytes, i);
            }
            out.extend_from_slice(&bytes[start..i]);
            continue;
        }
        if b == b'`' {
            out.push(b);
            i += 1;
            scan_ts_template_body(bytes, &mut i, &mut out, &mut template_brace_depths, brace_depth);
            continue;
        }
        if b == b'{' {
            brace_depth += 1;
            out.push(b);
            i += 1;
            continue;
        }
        if b == b'}' {
            if template_brace_depths.last().copied() == Some(brace_depth) {
                template_brace_depths.pop();
                out.push(b);
                i += 1;
                scan_ts_template_body(bytes, &mut i, &mut out, &mut template_brace_depths, brace_depth);
                continue;
            }
            brace_depth = brace_depth.saturating_sub(1);
            out.push(b);
            i += 1;
            continue;
        }
        if b == b'/' && looks_like_ts_regex_start(&out) {
            let start = i;
            i += 1;
            let mut in_class = false;
            while i < len {
                let c = bytes[i];
                if c == b'\\' {
                    i += 1;
                    i += next_char_len(bytes, i);
                    continue;
                }
                if c == b'\n' {
                    break;
                }
                if c == b'[' {
                    in_class = true;
                } else if c == b']' {
                    in_class = false;
                } else if c == b'/' && !in_class {
                    i += 1;
                    while i < len && bytes[i].is_ascii_alphabetic() {
                        i += 1;
                    }
                    break;
                }
                i += next_char_len(bytes, i);
            }
            out.extend_from_slice(&bytes[start..i]);
            continue;
        }
        let step = next_char_len(bytes, i);
        out.extend_from_slice(&bytes[i..i + step]);
        i += step;
    }

    String::from_utf8(out).expect("TS comment stripper preserves valid UTF-8")
}

fn scan_ts_template_body(bytes: &[u8], i: &mut usize, out: &mut Vec<u8>, template_brace_depths: &mut Vec<usize>, brace_depth: usize) {
    let len = bytes.len();
    while *i < len {
        let c = bytes[*i];
        if c == b'\\' {
            let start = *i;
            let end = (*i + 1 + next_char_len(bytes, *i + 1)).min(len);
            out.extend_from_slice(&bytes[start..end]);
            *i = end;
            continue;
        }
        if c == b'`' {
            out.push(b'`');
            *i += 1;
            return;
        }
        if c == b'$' && bytes.get(*i + 1) == Some(&b'{') {
            out.push(b'$');
            out.push(b'{');
            *i += 2;
            template_brace_depths.push(brace_depth);
            return;
        }
        let step = next_char_len(bytes, *i);
        out.extend_from_slice(&bytes[*i..*i + step]);
        *i += step;
    }
}

fn looks_like_ts_regex_start(preceding: &[u8]) -> bool {
    let mut idx = preceding.len();
    while idx > 0 && preceding[idx - 1].is_ascii_whitespace() {
        idx -= 1;
    }
    if idx == 0 {
        return true;
    }
    let prev = preceding[idx - 1];
    matches!(
        prev,
        b'(' | b'[' | b'{' | b',' | b';' | b':' | b'=' | b'!' | b'&' | b'|' | b'?' | b'~' | b'^' | b'+' | b'-' | b'*' | b'/'
    ) || preceding[..idx].ends_with(b"return")
        || preceding[..idx].ends_with(b"case")
        || preceding[..idx].ends_with(b"throw")
}

// ---------------------------------------------------------------------------
// Rust tokenization, `use` / path refs, visibility, and pub symbol extraction
// ---------------------------------------------------------------------------

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RustTokenKind {
    Ident,
    Punct,
}

#[derive(Debug, Clone)]
pub struct RustToken {
    pub kind: RustTokenKind,
    pub text: String,
    pub offset: usize,
}

#[derive(Debug, Clone)]
pub struct RustPathRef {
    pub segments: Vec<String>,
    pub offset: usize,
    pub inline_mods: Vec<String>,
}

#[derive(Debug, Clone)]
pub struct SpanToken {
    pub start: usize,
    pub end: usize,
    pub text: String,
}

pub fn tokenize_rust(code: &str) -> Vec<RustToken> {
    let bytes = code.as_bytes();
    let len = bytes.len();
    let mut tokens = Vec::new();
    let mut i = 0usize;

    while i < len {
        let b = bytes[i];
        if matches!(b, b' ' | b'\t' | b'\r' | b'\n') {
            i += 1;
            continue;
        }
        if b == b'r' && bytes.get(i + 1) == Some(&b'#') && bytes.get(i + 2).copied().is_some_and(is_ident_start) {
            let start = i;
            i += 2;
            while i < len && is_ident_char(bytes[i]) {
                i += 1;
            }
            tokens.push(RustToken {
                kind: RustTokenKind::Ident,
                text: code[start + 2..i].to_owned(),
                offset: start,
            });
            continue;
        }
        if is_ident_start(b) {
            let start = i;
            i += 1;
            while i < len && is_ident_char(bytes[i]) {
                i += 1;
            }
            tokens.push(RustToken {
                kind: RustTokenKind::Ident,
                text: code[start..i].to_owned(),
                offset: start,
            });
            continue;
        }
        if let Some(pair) = bytes.get(i + 1).map(|&next| [b, next])
            && matches!(&pair, b"::" | b"=>" | b"->" | b"&&" | b"||")
        {
            tokens.push(RustToken {
                kind: RustTokenKind::Punct,
                text: std::str::from_utf8(&pair).expect("ASCII pair").to_owned(),
                offset: i,
            });
            i += 2;
            continue;
        }
        let ch = code[i..].chars().next().expect("valid UTF-8 at token boundary");
        tokens.push(RustToken {
            kind: RustTokenKind::Punct,
            text: ch.to_string(),
            offset: i,
        });
        i += ch.len_utf8();
    }

    tokens
}

/// Tokenizes stripped Rust source into identifiers, numeric literals, and punctuation with byte spans.
pub fn tokenize_rust_spans(stripped: &str) -> Vec<SpanToken> {
    let bytes = stripped.as_bytes();
    let len = bytes.len();
    let mut tokens = Vec::new();
    let mut i = 0usize;
    while i < len {
        let b = bytes[i];
        if b.is_ascii_whitespace() {
            i += 1;
            continue;
        }
        if is_ident_start(b) {
            let start = i;
            i += 1;
            while i < len && is_ident_char(bytes[i]) {
                i += 1;
            }
            tokens.push(SpanToken {
                start,
                end: i,
                text: stripped[start..i].to_owned(),
            });
            continue;
        }
        if b.is_ascii_digit() {
            let start = i;
            i += 1;
            while i < len && (bytes[i].is_ascii_alphanumeric() || bytes[i] == b'_') {
                i += 1;
            }
            tokens.push(SpanToken {
                start,
                end: i,
                text: stripped[start..i].to_owned(),
            });
            continue;
        }
        if let Some(pair) = bytes.get(i + 1).map(|&next| [b, next])
            && matches!(&pair, b"::" | b"->" | b"=>")
        {
            tokens.push(SpanToken {
                start: i,
                end: i + 2,
                text: std::str::from_utf8(&pair).expect("ASCII pair").to_owned(),
            });
            i += 2;
            continue;
        }
        let ch = stripped[i..].chars().next().expect("valid utf-8");
        let end = i + ch.len_utf8();
        tokens.push(SpanToken {
            start: i,
            end,
            text: ch.to_string(),
        });
        i = end;
    }
    tokens
}

fn parse_use_tree(
    tokens: &[RustToken],
    start_index: usize,
    prefix: &[String],
    inline_mods: &[String],
    use_keyword_offset: Option<usize>,
    out: &mut Vec<RustPathRef>,
) -> usize {
    let mut i = start_index;
    let mut segments = prefix.to_vec();
    let mut first_offset: Option<usize> = None;

    if tokens.get(i).is_some_and(|t| t.text == "::") {
        i += 1;
    }

    while i < tokens.len() {
        let tok = &tokens[i];
        if tok.text == "{" {
            i += 1;
            while i < tokens.len() && tokens[i].text != "}" {
                i = parse_use_tree(tokens, i, &segments, inline_mods, use_keyword_offset, out);
                if tokens.get(i).is_some_and(|t| t.text == ",") {
                    i += 1;
                }
            }
            if tokens.get(i).is_some_and(|t| t.text == "}") {
                i += 1;
            }
            return i;
        }
        if tok.text == "*" {
            let mut star_segs = segments;
            star_segs.push("*".to_owned());
            out.push(RustPathRef {
                segments: star_segs,
                offset: use_keyword_offset.map_or_else(|| first_offset.unwrap_or(tok.offset), |_| tok.offset),
                inline_mods: inline_mods.to_vec(),
            });
            return i + 1;
        }
        if tok.kind == RustTokenKind::Ident {
            first_offset.get_or_insert(tok.offset);
            if tok.text != "self" || segments.is_empty() {
                segments.push(tok.text.clone());
            }
            let ref_offset = match use_keyword_offset {
                Some(kw_off) if segments.len() > 1 => kw_off,
                Some(_) => tok.offset,
                None => first_offset.unwrap_or(tok.offset),
            };
            i += 1;
            if tokens.get(i).is_some_and(|t| t.text == "::") {
                i += 1;
                continue;
            }
            if tokens.get(i).is_some_and(|t| t.kind == RustTokenKind::Ident && t.text == "as") {
                i += 2;
            }
            if !segments.is_empty() {
                out.push(RustPathRef {
                    segments,
                    offset: ref_offset,
                    inline_mods: inline_mods.to_vec(),
                });
            }
            return i;
        }
        break;
    }

    i
}

fn is_use_statement_position(tokens: &[RustToken], index: usize) -> bool {
    let Some(prev) = index.checked_sub(1).and_then(|k| tokens.get(k)) else {
        return true;
    };
    if matches!(prev.text.as_str(), ";" | "{" | "}" | "]") {
        return true;
    }
    if prev.kind == RustTokenKind::Ident && prev.text == "pub" {
        return true;
    }
    if prev.text == ")" {
        let mut depth = 0usize;
        for k in (0..index).rev() {
            if tokens[k].text == ")" {
                depth += 1;
            } else if tokens[k].text == "(" {
                depth -= 1;
                if depth == 0 {
                    return k > 0 && tokens[k - 1].kind == RustTokenKind::Ident && tokens[k - 1].text == "pub";
                }
            }
        }
    }
    false
}

/// Extracts `use` paths and inline qualified `crate::` / `super::` / `self::` (plus optional `extra_crate_root`) references.
pub fn extract_rust_path_refs(tokens: &[RustToken], extra_crate_root: Option<&str>, prefer_use_keyword_offset: bool) -> Vec<RustPathRef> {
    let mut refs = Vec::new();
    let mut brace_stack: Vec<Option<String>> = Vec::new();
    let active_inline_mods = |stack: &[Option<String>]| -> Vec<String> { stack.iter().filter_map(|m| m.clone()).collect() };

    let mut i = 0usize;
    while i < tokens.len() {
        let tok = &tokens[i];
        if tok.kind == RustTokenKind::Ident
            && tok.text == "mod"
            && tokens.get(i + 1).is_some_and(|t| t.kind == RustTokenKind::Ident)
            && tokens.get(i + 2).is_some_and(|t| t.text == "{")
        {
            brace_stack.push(Some(tokens[i + 1].text.clone()));
            i += 3;
            continue;
        }
        if tok.text == "{" {
            brace_stack.push(None);
            i += 1;
            continue;
        }
        if tok.text == "}" {
            brace_stack.pop();
            i += 1;
            continue;
        }
        if tok.kind == RustTokenKind::Ident && tok.text == "use" && tokens.get(i + 1).is_none_or(|t| t.text != "<") && is_use_statement_position(tokens, i) {
            let mods = active_inline_mods(&brace_stack);
            let kw_off = prefer_use_keyword_offset.then_some(tok.offset);
            i = parse_use_tree(tokens, i + 1, &[], &mods, kw_off, &mut refs);
            while i < tokens.len() && tokens[i].text != ";" {
                i += 1;
            }
            if tokens.get(i).is_some_and(|t| t.text == ";") {
                i += 1;
            }
            continue;
        }

        let start_offset = tok.offset;
        let mut cursor = i;
        if tokens.get(cursor).is_some_and(|t| t.text == "::") {
            cursor += 1;
        }
        if let Some(head) = tokens.get(cursor)
            && head.kind == RustTokenKind::Ident
            && (matches!(head.text.as_str(), "crate" | "super" | "self") || extra_crate_root == Some(head.text.as_str()))
            && tokens.get(cursor + 1).is_some_and(|t| t.text == "::")
        {
            let mut segments = vec![head.text.clone()];
            cursor += 1;
            while tokens.get(cursor).is_some_and(|t| t.text == "::") && tokens.get(cursor + 1).is_some_and(|t| t.kind == RustTokenKind::Ident) {
                segments.push(tokens[cursor + 1].text.clone());
                cursor += 2;
            }
            refs.push(RustPathRef {
                segments,
                offset: start_offset,
                inline_mods: active_inline_mods(&brace_stack),
            });
            i = cursor;
            continue;
        }
        i += 1;
    }

    refs
}

/// Skips balanced `open`/`close` token delimiters starting at `open_idx`, returning the index after the matching `close`.
pub fn skip_balanced_tokens(tokens: &[RustToken], open_idx: usize, open: &str, close: &str) -> usize {
    if tokens.get(open_idx).is_none_or(|t| t.text != open) {
        return open_idx;
    }
    let mut depth = 0usize;
    let mut i = open_idx;
    while i < tokens.len() {
        if tokens[i].text == open {
            depth += 1;
        } else if tokens[i].text == close {
            depth = depth.saturating_sub(1);
            if depth == 0 {
                return i + 1;
            }
        }
        i += 1;
    }
    tokens.len()
}

pub fn skip_angle_tokens(tokens: &[RustToken], open_idx: usize) -> usize {
    skip_balanced_tokens(tokens, open_idx, "<", ">")
}

pub fn skip_visibility_parens(tokens: &[RustToken], idx: usize) -> usize {
    skip_balanced_tokens(tokens, idx, "(", ")")
}

pub fn is_pub_or_pub_crate_visibility(tokens: &[RustToken], pub_idx: usize) -> Option<usize> {
    if tokens.get(pub_idx + 1).is_some_and(|t| t.text == "(") {
        if tokens.get(pub_idx + 2).is_some_and(|t| t.kind == RustTokenKind::Ident && t.text == "crate")
            && tokens.get(pub_idx + 3).is_some_and(|t| t.text == ")")
        {
            return Some(pub_idx + 4);
        }
        return None;
    }
    Some(pub_idx + 1)
}

pub fn skip_turbofish(tokens: &[RustToken], idx: usize) -> usize {
    if tokens.get(idx).is_some_and(|t| t.text == "::") && tokens.get(idx + 1).is_some_and(|t| t.text == "<") {
        skip_angle_tokens(tokens, idx + 1)
    } else {
        idx
    }
}

pub fn skip_fn_qualifiers(tokens: &[RustToken], mut idx: usize) -> usize {
    while let Some(tok) = tokens.get(idx) {
        if tok.kind == RustTokenKind::Ident && matches!(tok.text.as_str(), "async" | "const" | "unsafe" | "default") {
            idx += 1;
            continue;
        }
        if tok.kind == RustTokenKind::Ident && tok.text == "extern" {
            idx += 1;
            if tokens.get(idx).is_some_and(|t| t.kind == RustTokenKind::Ident && t.text == "C") {
                idx += 1;
            }
            continue;
        }
        break;
    }
    idx
}

/// Counts external `pub` / `pub(crate)` structs, enums, traits, and fns in stripped non-test Rust tokens.
pub fn count_pub_symbols(tokens: &[RustToken]) -> usize {
    let mut count = 0usize;
    let mut i = 0usize;

    while i < tokens.len() {
        if tokens[i].kind == RustTokenKind::Ident
            && tokens[i].text == "pub"
            && let Some(cursor) = is_pub_or_pub_crate_visibility(tokens, i)
        {
            let cursor = skip_fn_qualifiers(tokens, cursor);
            if tokens
                .get(cursor)
                .is_some_and(|t| t.kind == RustTokenKind::Ident && matches!(t.text.as_str(), "struct" | "enum" | "trait" | "fn"))
                && tokens.get(cursor + 1).is_some_and(|t| t.kind == RustTokenKind::Ident)
            {
                count += 1;
                i = cursor + 2;
                continue;
            }
        }
        i += 1;
    }

    count
}

/// Extracts `(1-based line, table_name)` pairs from `sql_table! { ... ("name") ... }` macros in non-test code.
pub fn extract_sql_table_names(raw: &str, non_test_code: &str, index: &LineIndex) -> Vec<(usize, String)> {
    let mut found = Vec::new();
    let mut offset = 0usize;
    while let Some(rel_idx) = non_test_code[offset..].find("sql_table!") {
        let start = offset + rel_idx;
        offset = start + "sql_table!".len();
        let after_macro = strip_rust_comments_keep_strings(raw.get(offset..).unwrap_or(""));
        let trimmed = after_macro.trim_start();
        if let Some(body) = trimmed.strip_prefix('{').or_else(|| trimmed.strip_prefix('('))
            && let Some(paren_open) = body.find('(')
            && let Some(paren_close) = body[paren_open + 1..].find(')')
        {
            let inner = body[paren_open + 1..paren_open + 1 + paren_close].trim();
            if let Some(after_quote) = inner.strip_prefix('"')
                && let Some(end_quote) = after_quote.find('"')
            {
                found.push((index.line_at(start), after_quote[..end_quote].to_owned()));
            }
        }
    }
    found
}

/// Finds the matching `close` byte for `open` at `open_pos`, ignoring delimiters inside quotes.
pub fn find_matching_delim_bytes(text: &str, open_pos: usize, open: u8, close: u8) -> Option<usize> {
    let bytes = text.as_bytes();
    if bytes.get(open_pos) != Some(&open) {
        return None;
    }
    let mut depth = 0usize;
    let mut i = open_pos;
    while i < bytes.len() {
        let b = bytes[i];
        if b == b'"' || b == b'`' || (b == b'\'' && is_single_char_or_ts_quote(bytes, i)) {
            i = skip_quoted_literal_bytes(bytes, i, b);
            continue;
        }
        if b == open {
            depth += 1;
        } else if b == close {
            depth -= 1;
            if depth == 0 {
                return Some(i);
            }
        }
        i += 1;
    }
    None
}

fn is_single_char_or_ts_quote(bytes: &[u8], pos: usize) -> bool {
    let next = bytes.get(pos + 1).copied();
    if next == Some(b'\\') {
        return true;
    }
    let mut j = pos + 1;
    while j < bytes.len() && bytes[j] != b'\n' && bytes[j] != b'\'' {
        if bytes[j] == b'\\' {
            j += 2;
            continue;
        }
        j += 1;
    }
    j < bytes.len() && bytes[j] == b'\'' && !(j - pos > 2 && bytes[pos + 1..j].iter().all(|&c| is_ident_char(c)))
}

pub fn skip_quoted_literal_bytes(bytes: &[u8], start: usize, quote: u8) -> usize {
    let mut i = start + 1;
    while i < bytes.len() {
        if bytes[i] == b'\\' {
            i = (i + 2).min(bytes.len());
            continue;
        }
        if bytes[i] == quote {
            return i + 1;
        }
        i += 1;
    }
    bytes.len()
}

// ---------------------------------------------------------------------------
// `#[cfg(test)]` exclusion & path normalization
// ---------------------------------------------------------------------------

fn split_top_level_commas(expr: &str) -> Vec<&str> {
    let mut parts = Vec::new();
    let mut depth = 0usize;
    let mut start = 0usize;
    for (i, ch) in expr.char_indices() {
        match ch {
            '(' => depth += 1,
            ')' => depth = depth.saturating_sub(1),
            ',' if depth == 0 => {
                parts.push(expr[start..i].trim());
                start = i + 1;
            }
            _ => {}
        }
    }
    let tail = expr[start..].trim();
    if !tail.is_empty() {
        parts.push(tail);
    }
    parts
}

/// True only when a `cfg(...)` predicate guarantees compilation is restricted to `#[cfg(test)]`.
pub fn is_cfg_test_predicate(raw: &str) -> bool {
    let expr = raw.trim();
    if expr == "test" {
        return true;
    }
    let Some(open) = expr.find('(') else {
        return false;
    };
    if !expr.ends_with(')') {
        return false;
    }
    let op = expr[..open].trim();
    let inner = &expr[open + 1..expr.len() - 1];
    if op == "not" {
        return false;
    }
    let parts = split_top_level_commas(inner);
    if parts.is_empty() {
        return false;
    }
    match op {
        "all" => parts.into_iter().any(is_cfg_test_predicate),
        "any" => parts.into_iter().all(is_cfg_test_predicate),
        _ => false,
    }
}

fn find_matching_bracket(bytes: &[u8], open_index: usize) -> usize {
    let mut depth = 0usize;
    for (i, &b) in bytes.iter().enumerate().skip(open_index) {
        if b == b'[' {
            depth += 1;
        } else if b == b']' {
            depth = depth.saturating_sub(1);
            if depth == 0 {
                return i;
            }
        }
    }
    bytes.len().saturating_sub(1)
}

pub fn normalize_posix_path(path: &str) -> String {
    let replaced = path.replace('\\', "/");
    let is_abs = replaced.starts_with('/');
    let mut stack: Vec<&str> = Vec::new();
    for seg in replaced.split('/') {
        match seg {
            "" | "." => {}
            ".." => {
                if stack.last().is_some_and(|&s| s != "..") {
                    stack.pop();
                } else if !is_abs {
                    stack.push("..");
                }
            }
            other => stack.push(other),
        }
    }
    if is_abs { format!("/{}", stack.join("/")) } else { stack.join("/") }
}

fn posix_dirname(path: &str) -> &str {
    match path.rfind('/') {
        Some(0) => "/",
        Some(idx) => &path[..idx],
        None => ".",
    }
}

fn posix_basename(path: &str) -> &str {
    match path.rfind('/') {
        Some(idx) => &path[idx + 1..],
        None => path,
    }
}

fn posix_join(dir: &str, child: &str) -> String {
    if dir.is_empty() || dir == "." {
        child.to_owned()
    } else if dir.ends_with('/') {
        format!("{dir}{child}")
    } else {
        format!("{dir}/{child}")
    }
}

fn resolve_external_submodule_targets(file_path: &str, mod_name: &str, explicit_path: Option<&str>) -> Vec<String> {
    let dir = posix_dirname(file_path);
    if let Some(explicit) = explicit_path {
        return vec![normalize_posix_path(&posix_join(dir, explicit))];
    }
    let base = posix_basename(file_path);
    if base == "mod.rs" || base == "lib.rs" || base == "main.rs" {
        return vec![
            normalize_posix_path(&posix_join(dir, &format!("{mod_name}.rs"))),
            normalize_posix_path(&posix_join(dir, mod_name)),
        ];
    }
    let stem = base.strip_suffix(".rs").unwrap_or(base);
    vec![
        normalize_posix_path(&posix_join(dir, &format!("{stem}/{mod_name}.rs"))),
        normalize_posix_path(&posix_join(dir, &format!("{stem}/{mod_name}"))),
        normalize_posix_path(&posix_join(dir, &format!("{mod_name}.rs"))),
    ]
}

fn parse_cfg_inner(attr_content: &str) -> Option<&str> {
    let trimmed = attr_content.trim();
    let rest = trimmed.strip_prefix("cfg")?.trim_start();
    rest.strip_prefix('(')?.strip_suffix(')')
}

fn parse_path_attr(raw_attr: &str) -> Option<&str> {
    let trimmed = raw_attr.trim();
    let rest = trimmed.strip_prefix("path")?.trim_start();
    let rest = rest.strip_prefix('=')?.trim_start();
    let inner = rest.strip_prefix('"')?.strip_suffix('"')?;
    (!inner.contains('"')).then_some(inner)
}

fn parse_external_mod_decl(tail: &str) -> Option<&str> {
    let mut rest = tail;
    if let Some(after_pub) = rest.strip_prefix("pub") {
        let trimmed = after_pub.trim_start();
        if trimmed.starts_with('(') {
            let bytes = trimmed.as_bytes();
            let mut depth = 0usize;
            let mut close = None;
            for (idx, &b) in bytes.iter().enumerate() {
                if b == b'(' {
                    depth += 1;
                } else if b == b')' {
                    depth -= 1;
                    if depth == 0 {
                        close = Some(idx);
                        break;
                    }
                }
            }
            let close_idx = close?;
            rest = trimmed[close_idx + 1..].trim_start();
        } else if trimmed.len() < after_pub.len() {
            rest = trimmed;
        }
    }

    let after_mod = rest.strip_prefix("mod")?;
    let trimmed = after_mod.trim_start();
    if trimmed.len() == after_mod.len() {
        return None;
    }
    let bytes = trimmed.as_bytes();
    let first = *bytes.first()?;
    if !is_ident_start(first) {
        return None;
    }
    let mut end = 1usize;
    while end < bytes.len() && is_ident_char(bytes[end]) {
        end += 1;
    }
    let ident = &trimmed[..end];
    let after_ident = trimmed[end..].trim_start();
    after_ident.starts_with(';').then_some(ident)
}

/// Strips `#[cfg(test)]` items (and `#![cfg(test)]` files) while collecting any external
/// `#[cfg(test)] mod ...;` file/dir targets.
pub fn strip_cfg_test_and_collect_excluded(raw: &str, stripped: &str, file_path: &str) -> StrippedRust {
    let mut excluded_submodules = Vec::new();
    let mut buf = stripped.as_bytes().to_vec();
    let bytes = stripped.as_bytes();
    let len = bytes.len();

    let mut i = 0usize;
    while i < len {
        if bytes[i] != b'#' {
            i += 1;
            continue;
        }
        let is_inner = bytes.get(i + 1) == Some(&b'!');
        let bracket_pos = if is_inner { i + 2 } else { i + 1 };
        if bytes.get(bracket_pos) != Some(&b'[') {
            i += 1;
            continue;
        }
        let close_bracket = find_matching_bracket(bytes, bracket_pos);
        let attr_content = stripped[bracket_pos + 1..close_bracket].trim();
        let Some(cfg_inner) = parse_cfg_inner(attr_content) else {
            i = close_bracket + 1;
            continue;
        };
        if !is_cfg_test_predicate(cfg_inner) {
            i = close_bracket + 1;
            continue;
        }

        if is_inner {
            blank_in_place(&mut buf, 0, len);
            let code = String::from_utf8(buf).expect("cfg(test) stripper preserves valid UTF-8");
            return StrippedRust { code, excluded_submodules };
        }

        let mut cursor = close_bracket + 1;
        let mut explicit_path: Option<&str> = None;

        while cursor < len {
            cursor = skip_ws_bytes(bytes, cursor);
            if bytes.get(cursor) == Some(&b'#') && bytes.get(cursor + 1) == Some(&b'[') {
                let next_close = find_matching_bracket(bytes, cursor + 1);
                let raw_attr = &raw[cursor + 2..next_close];
                if let Some(p) = parse_path_attr(raw_attr) {
                    explicit_path = Some(p);
                }
                cursor = next_close + 1;
                continue;
            }
            break;
        }

        let tail = &stripped[cursor..];
        if let Some(mod_name) = parse_external_mod_decl(tail) {
            excluded_submodules.extend(resolve_external_submodule_targets(file_path, mod_name, explicit_path));
        }

        let mut brace_depth = 0usize;
        let mut paren_depth = 0usize;
        let mut bracket_depth = 0usize;
        let mut end = cursor;
        while end < len {
            match bytes[end] {
                b'(' => paren_depth += 1,
                b')' => paren_depth = paren_depth.saturating_sub(1),
                b'[' => bracket_depth += 1,
                b']' => bracket_depth = bracket_depth.saturating_sub(1),
                b'{' => brace_depth += 1,
                b'}' => {
                    if brace_depth > 0 {
                        brace_depth -= 1;
                        if brace_depth == 0 && paren_depth == 0 && bracket_depth == 0 {
                            end += 1;
                            break;
                        }
                    }
                }
                b';' if brace_depth == 0 && paren_depth == 0 && bracket_depth == 0 => {
                    end += 1;
                    break;
                }
                _ => {}
            }
            end += 1;
        }

        blank_in_place(&mut buf, i, end);
        i = end;
    }

    let code = String::from_utf8(buf).expect("cfg(test) stripper preserves valid UTF-8");
    StrippedRust { code, excluded_submodules }
}

/// Strips comments, string/char literals, and `#[cfg(test)]` items while keeping 1-based line numbers intact.
pub fn strip_rust_non_code(source: &str, file_path: &str) -> String {
    let no_comments = strip_rust_comments_and_literals(source);
    strip_cfg_test_and_collect_excluded(source, &no_comments, file_path).code
}

pub fn collect_cfg_test_submodules(file_path: &str, raw: &str, stripped: &str) -> Vec<String> {
    strip_cfg_test_and_collect_excluded(raw, stripped, file_path).excluded_submodules
}

pub fn is_excluded_by_cfg_test(file_path: &str, excluded_targets: &BTreeSet<String>) -> bool {
    excluded_targets
        .iter()
        .any(|target| file_path == target || (file_path.starts_with(target.as_str()) && file_path.as_bytes().get(target.len()) == Some(&b'/')))
}

pub fn count_non_test_code_lines(non_test_code: &str) -> usize {
    non_test_code.split('\n').filter(|line| !line.trim().is_empty()).count()
}

// ---------------------------------------------------------------------------
// Workspace file walker & crate/module path classifiers
// ---------------------------------------------------------------------------

pub fn walk_matching_files(root: &Path, subdirs: &[&str], predicate: impl Fn(&str) -> bool) -> Result<Vec<SourceFile>, String> {
    let mut paths = BTreeSet::new();
    for subdir in subdirs {
        let dir = root.join(subdir);
        if !dir.exists() {
            continue;
        }
        walk_dir_recursive(root, &dir, &predicate, &mut paths)?;
    }

    let mut files = Vec::with_capacity(paths.len());
    for rel in paths {
        let full = root.join(&rel);
        let text = fs::read_to_string(&full).map_err(|err| format!("failed to read {}: {err}", full.display()))?;
        files.push(SourceFile { path: rel, text });
    }
    Ok(files)
}

pub fn walk_rust_files(root: &Path, subdirs: &[&str]) -> Result<Vec<SourceFile>, String> {
    walk_matching_files(root, subdirs, |rel| rel.ends_with(".rs"))
}

fn walk_dir_recursive(root: &Path, dir: &Path, predicate: &impl Fn(&str) -> bool, out: &mut BTreeSet<String>) -> Result<(), String> {
    let entries = fs::read_dir(dir).map_err(|err| format!("failed to read directory {}: {err}", dir.display()))?;
    for entry in entries {
        let entry = entry.map_err(|err| format!("failed to read dir entry in {}: {err}", dir.display()))?;
        let path = entry.path();
        let file_name = entry.file_name();
        let name = file_name.to_string_lossy();
        if name == "target" || name == "node_modules" || name == ".git" {
            continue;
        }
        let file_type = entry.file_type().map_err(|err| format!("failed to stat {}: {err}", path.display()))?;
        if file_type.is_dir() {
            walk_dir_recursive(root, &path, predicate, out)?;
        } else if file_type.is_file() {
            let rel = path
                .strip_prefix(root)
                .map_err(|err| format!("failed to relativize {}: {err}", path.display()))?
                .to_string_lossy()
                .replace('\\', "/");
            if predicate(&rel) {
                out.insert(rel);
            }
        }
    }
    Ok(())
}

/// Classifies a workspace source file into its crate `src` root (e.g. `"crates/server/src"`, `"apps/mac/src"`).
pub fn classify_crate(path: &str) -> Option<&str> {
    let idx = path.find("/src/")?;
    Some(&path[..idx + 4])
}

pub fn is_test_path(path: &str) -> bool {
    path.contains("/tests/")
        || path.starts_with("tests/")
        || path.ends_with("_test.rs")
        || path.ends_with("_tests.rs")
        || path.ends_with("/tests.rs")
        || path.contains("/__tests__/")
        || path.ends_with(".test.ts")
        || path.ends_with(".test.tsx")
        || path.ends_with(".spec.ts")
        || path.ends_with(".spec.tsx")
}

pub fn is_audited_rust_path(path: &str) -> bool {
    path.ends_with(".rs")
        && matches!(
            classify_crate(path),
            Some("crates/server/src" | "crates/agent/oar/src" | "crates/agent/brain/src" | "crates/agent/machine/src" | "apps/mac/src")
        )
}

pub fn crate_src_rel<'a>(file_path: &'a str, src_prefix: &str) -> Option<&'a str> {
    file_path.strip_prefix(src_prefix)?.strip_prefix('/')
}

pub fn top_level_module_of_rel(rel: &str) -> Option<String> {
    let stem = rel.strip_suffix(".rs")?;
    let first = stem.split('/').next()?;
    (!first.is_empty()).then(|| first.to_owned())
}

pub fn file_module_path(rel: &str) -> Option<Vec<String>> {
    let stem = rel.strip_suffix(".rs")?;
    if stem == "lib" || stem == "main" {
        return Some(Vec::new());
    }
    let mut parts: Vec<String> = stem.split('/').map(str::to_owned).collect();
    if parts.last().is_some_and(|p| p == "mod") {
        parts.pop();
    }
    Some(parts)
}

pub fn server_rel_path(file_path: &str) -> Option<&str> {
    file_path.strip_prefix("crates/server/src/")
}

pub fn top_level_module_of_server_file(file_path: &str) -> Option<String> {
    top_level_module_of_rel(server_rel_path(file_path)?)
}

pub fn server_file_module_path(file_path: &str) -> Option<Vec<String>> {
    file_module_path(server_rel_path(file_path)?)
}

pub fn resolve_crate_relative_segments(path_ref: &RustPathRef, file_mod_path: &[String]) -> Option<Vec<String>> {
    let segs = &path_ref.segments;
    if segs.first().is_some_and(|s| s == "crate") {
        return Some(segs[1..].to_vec());
    }
    if segs.first().is_some_and(|s| s == "super") {
        let mut base = file_mod_path.to_vec();
        base.extend(path_ref.inline_mods.iter().cloned());
        let mut idx = 0usize;
        while segs.get(idx).is_some_and(|s| s == "super") {
            base.pop()?;
            idx += 1;
        }
        base.extend(segs[idx..].iter().cloned());
        return Some(base);
    }
    None
}

// ---------------------------------------------------------------------------
// Single-pass CodeGraph prepass over Rust files
// ---------------------------------------------------------------------------

pub struct IndexedRustFile {
    pub file: SourceFile,
    pub non_test_code: String,
    pub index: LineIndex,
}

impl IndexedRustFile {
    pub fn non_test_loc(&self) -> usize {
        count_non_test_code_lines(&self.non_test_code)
    }
}

pub struct CodeGraph {
    pub files: Vec<IndexedRustFile>,
}

impl CodeGraph {
    /// Single-pass Rust index: normalizes & sorts paths, strips comments/literals,
    /// extracts `#[cfg(test)]` exclusions, and retains non-excluded Rust files with precomputed `LineIndex`.
    pub fn from_sources(sources: &[SourceFile], include_path: impl Fn(&str) -> bool) -> Self {
        let mut excluded_targets = BTreeSet::new();
        let mut pending: Vec<(SourceFile, String)> = Vec::new();

        for file in sources {
            let path = normalize_posix_path(&file.path);
            if !include_path(&path) {
                continue;
            }
            let stripped = strip_rust_comments_and_literals(&file.text);
            let res = strip_cfg_test_and_collect_excluded(&file.text, &stripped, &path);
            for target in res.excluded_submodules {
                excluded_targets.insert(target);
            }
            pending.push((SourceFile { path, text: file.text.clone() }, res.code));
        }

        pending.sort_by(|a, b| a.0.path.cmp(&b.0.path));

        let files = pending
            .into_iter()
            .filter(|(file, _)| !is_excluded_by_cfg_test(&file.path, &excluded_targets))
            .map(|(file, non_test_code)| {
                let index = LineIndex::new(&file.text);
                IndexedRustFile { file, non_test_code, index }
            })
            .collect();

        Self { files }
    }

    pub fn collect_line_sites(&self, path_pred: impl Fn(&str) -> bool, line_pred: impl Fn(&str) -> bool) -> Vec<CodeSite> {
        let mut sites = Vec::new();
        for item in &self.files {
            if !path_pred(&item.file.path) {
                continue;
            }
            for (line_idx, line) in item.non_test_code.lines().enumerate() {
                if line_pred(line) {
                    let line_no = line_idx + 1;
                    sites.push(CodeSite {
                        file: item.file.path.clone(),
                        line: line_no,
                        snippet: item.index.snippet_at(line_no).to_owned(),
                    });
                }
            }
        }
        sites
    }
}

// ---------------------------------------------------------------------------
// Graph & cycle algorithms (Tarjan SCC + shortest cycle extraction)
// ---------------------------------------------------------------------------

/// Runs Tarjan's strongly connected components algorithm over `nodes` and `adj`,
/// returning all SCCs (including singletons) in reverse topological order.
pub fn tarjan_all_sccs(nodes: &BTreeSet<String>, adj: &BTreeMap<String, BTreeSet<String>>) -> Vec<Vec<String>> {
    struct State<'a> {
        adj: &'a BTreeMap<String, BTreeSet<String>>,
        index: usize,
        stack: Vec<String>,
        on_stack: BTreeSet<String>,
        indices: BTreeMap<String, usize>,
        lowlink: BTreeMap<String, usize>,
        sccs: Vec<Vec<String>>,
    }

    impl State<'_> {
        fn strongconnect(&mut self, v: &str) {
            let idx = self.index;
            self.index += 1;
            self.indices.insert(v.to_owned(), idx);
            self.lowlink.insert(v.to_owned(), idx);
            self.stack.push(v.to_owned());
            self.on_stack.insert(v.to_owned());

            if let Some(neighbors) = self.adj.get(v) {
                for w in neighbors {
                    if !self.indices.contains_key(w) {
                        self.strongconnect(w);
                        let lw = self.lowlink[w];
                        let lv = self.lowlink.get_mut(v).expect("v present");
                        if lw < *lv {
                            *lv = lw;
                        }
                    } else if self.on_stack.contains(w) {
                        let iw = self.indices[w];
                        let lv = self.lowlink.get_mut(v).expect("v present");
                        if iw < *lv {
                            *lv = iw;
                        }
                    }
                }
            }

            if self.lowlink[v] == self.indices[v] {
                let mut component = Vec::new();
                while let Some(w) = self.stack.pop() {
                    self.on_stack.remove(&w);
                    let done = w == v;
                    component.push(w);
                    if done {
                        break;
                    }
                }
                component.sort();
                self.sccs.push(component);
            }
        }
    }

    let mut state = State {
        adj,
        index: 0,
        stack: Vec::new(),
        on_stack: BTreeSet::new(),
        indices: BTreeMap::new(),
        lowlink: BTreeMap::new(),
        sccs: Vec::new(),
    };

    for node in nodes {
        if !state.indices.contains_key(node) {
            state.strongconnect(node);
        }
    }

    state.sccs
}

/// Runs Tarjan's strongly connected components algorithm on a directed graph,
/// returning all SCCs with size > 1 sorted deterministically.
pub fn tarjan_scc(adj: &BTreeMap<String, BTreeSet<String>>) -> Vec<Vec<String>> {
    let mut nodes: BTreeSet<String> = BTreeSet::new();
    for (u, neighbors) in adj {
        nodes.insert(u.clone());
        for v in neighbors {
            nodes.insert(v.clone());
        }
    }
    let mut sccs: Vec<Vec<String>> = tarjan_all_sccs(&nodes, adj).into_iter().filter(|c| c.len() > 1).collect();
    sccs.sort();
    sccs
}

pub fn canonicalize_cycle(cycle: &[String]) -> Vec<String> {
    if cycle.is_empty() {
        return Vec::new();
    }
    let min_idx = cycle.iter().enumerate().min_by(|(_, a), (_, b)| a.cmp(b)).map_or(0, |(i, _)| i);
    let mut rotated = Vec::with_capacity(cycle.len());
    rotated.extend_from_slice(&cycle[min_idx..]);
    rotated.extend_from_slice(&cycle[..min_idx]);
    rotated
}

/// Extracts canonical shortest directed cycles within an SCC using BFS.
pub fn extract_cycles_from_scc(scc: &[String], adj: &BTreeMap<String, BTreeSet<String>>) -> Vec<Vec<String>> {
    let in_scc: BTreeSet<&str> = scc.iter().map(String::as_str).collect();
    let mut seen: BTreeSet<Vec<String>> = BTreeSet::new();
    let mut cycles: Vec<Vec<String>> = Vec::new();

    for start in scc {
        let mut queue: VecDeque<Vec<String>> = VecDeque::new();
        let mut visited: BTreeSet<String> = BTreeSet::new();

        if let Some(neighbors) = adj.get(start) {
            for next in neighbors {
                if in_scc.contains(next.as_str()) {
                    queue.push_back(vec![start.clone(), next.clone()]);
                    visited.insert(next.clone());
                }
            }
        }

        while let Some(path) = queue.pop_front() {
            let last = path.last().expect("path non-empty");
            let Some(neighbors) = adj.get(last) else {
                continue;
            };
            for next in neighbors {
                if !in_scc.contains(next.as_str()) {
                    continue;
                }
                if next == start {
                    let canonical = canonicalize_cycle(&path);
                    if seen.insert(canonical.clone()) {
                        cycles.push(canonical);
                    }
                    break;
                }
                if !visited.contains(next) {
                    visited.insert(next.clone());
                    let mut next_path = path.clone();
                    next_path.push(next.clone());
                    queue.push_back(next_path);
                }
            }
        }
    }

    cycles.sort();
    cycles
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn strips_comments_literals_and_cfg_test_preserving_lines() {
        let source = [
            "use crate::Hub;",
            "// use crate::modules::work::issue::Board;",
            "/* outer /* inner use crate::modules::collab::channel::Chat; */ use crate::modules::team::tool::Farm; */",
            r#"const S: &str = "use crate::modules::work::session::Sessions;";"#,
            r##"const R: &str = r#"use crate::modules::collab::voice::Voice;"#;"##,
            r#"const CH: char = '"';"#,
            "#[cfg(test)]",
            "mod tests {",
            "    use crate::modules::work::issue::Board;",
            "    #[allow(dead_code)]",
            "    fn helper() { let _ = crate::modules::collab::voice::Voice::new(); }",
            "}",
            "#[cfg(not(test))]",
            "use crate::modules::infra::setting::Setting;",
        ]
        .join("\n");

        let stripped = strip_rust_non_code(&source, "<memory>.rs");
        assert_eq!(stripped.split('\n').count(), source.split('\n').count());
        assert!(!stripped.contains("Board"));
        assert!(!stripped.contains("Chat"));
        assert!(!stripped.contains("Farm"));
        assert!(!stripped.contains("Sessions"));
        assert!(!stripped.contains("Voice"));
        assert!(stripped.contains("crate::modules::infra::setting::Setting"));
    }

    #[test]
    fn preserves_lifetimes_while_stripping_unicode_char_literals() {
        let source = "fn f<'a>(x: &'a str) -> char { let c = '中'; c }\n";
        let stripped = strip_rust_comments_and_literals(source);
        assert!(stripped.contains("<'a>"));
        assert!(stripped.contains("&'a str"));
        assert!(!stripped.contains('中'));
    }

    #[test]
    fn tarjan_scc_and_cycle_extraction_finds_deterministic_cycles() {
        let mut adj: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
        adj.insert("a".into(), BTreeSet::from(["b".into()]));
        adj.insert("b".into(), BTreeSet::from(["c".into()]));
        adj.insert("c".into(), BTreeSet::from(["a".into()]));
        adj.insert("d".into(), BTreeSet::from(["a".into()]));
        let sccs = tarjan_scc(&adj);
        assert_eq!(sccs, vec![vec!["a", "b", "c"]]);
        let cycles = extract_cycles_from_scc(&sccs[0], &adj);
        assert_eq!(cycles, vec![vec!["a", "b", "c"]]);
    }
}

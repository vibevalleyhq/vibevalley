//! Shared Rust source scanning utilities: comment/literal stripping,
//! `#[cfg(test)]` exclusion, line indexing, and workspace file collection.

use std::collections::BTreeSet;
use std::fs;
use std::path::Path;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SourceFile {
    /// POSIX path relative to repository root, e.g. `crates/server/src/lib.rs`.
    pub path: String,
    pub text: String,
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
        let two = bytes.get(i + 1).map(|&next| [b, next]);
        if let Some(pair) = two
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
    if index == 0 {
        return true;
    }
    let Some(prev) = tokens.get(index - 1) else {
        return true;
    };
    if matches!(prev.text.as_str(), ";" | "{" | "}" | "]") {
        return true;
    }
    if prev.kind == RustTokenKind::Ident && prev.text == "pub" {
        return true;
    }
    if prev.text == ")" {
        // Handle `pub(crate) use ...`, `pub(super) use ...`, `pub(in ...) use ...`.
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

/// Replaces Rust comments and string/char literals with spaces while preserving newlines
/// and byte offsets so 1-based line numbers stay exact.
pub fn strip_rust_comments_and_literals(source: &str) -> String {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::with_capacity(len);
    let mut i = 0;

    while i < len {
        let ch = bytes[i];
        let next = bytes.get(i + 1).copied();

        if ch == b'/' && next == Some(b'/') {
            let start = i;
            i += 2;
            while i < len && bytes[i] != b'\n' {
                i += 1;
            }
            blank_range(&mut out, bytes, start, i);
            continue;
        }

        if ch == b'/' && next == Some(b'*') {
            let start = i;
            i += 2;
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
            blank_range(&mut out, bytes, start, i);
            continue;
        }

        let prev_is_ident = i > 0 && is_ident_char(bytes[i - 1]);

        if !prev_is_ident && ((ch == b'r' && (next == Some(b'"') || next == Some(b'#'))) || ((ch == b'b' || ch == b'c') && next == Some(b'r'))) {
            let start = i;
            let mut cursor = if ch == b'r' { i + 1 } else { i + 2 };
            let mut hashes = 0usize;
            while cursor < len && bytes[cursor] == b'#' {
                hashes += 1;
                cursor += 1;
            }
            if bytes.get(cursor) == Some(&b'"') {
                cursor += 1;
                while cursor < len {
                    if bytes[cursor] == b'"' {
                        let mut matched = 0usize;
                        while matched < hashes && bytes.get(cursor + 1 + matched) == Some(&b'#') {
                            matched += 1;
                        }
                        if matched == hashes {
                            cursor += 1 + hashes;
                            break;
                        }
                    }
                    cursor += next_char_len(bytes, cursor);
                }
                blank_range(&mut out, bytes, start, cursor);
                i = cursor;
                continue;
            }
        }

        if ch == b'"' || (!prev_is_ident && (ch == b'b' || ch == b'c') && next == Some(b'"')) {
            let start = i;
            i = if ch == b'"' { i + 1 } else { i + 2 };
            while i < len {
                if bytes[i] == b'\\' {
                    i += 1;
                    i += next_char_len(bytes, i);
                    continue;
                }
                if bytes[i] == b'"' {
                    i += 1;
                    break;
                }
                i += next_char_len(bytes, i);
            }
            blank_range(&mut out, bytes, start, i);
            continue;
        }

        if ch == b'\'' || (!prev_is_ident && ch == b'b' && next == Some(b'\'')) {
            let start = i;
            let quote_pos = if ch == b'\'' { i } else { i + 1 };
            let after_quote = bytes.get(quote_pos + 1).copied();
            if after_quote == Some(b'\\') {
                let mut cursor = quote_pos + 2;
                while cursor < len && bytes[cursor] != b'\n' {
                    if bytes[cursor] == b'\\' {
                        cursor += 1;
                        cursor += next_char_len(bytes, cursor);
                        continue;
                    }
                    if bytes[cursor] == b'\'' {
                        cursor += 1;
                        break;
                    }
                    cursor += next_char_len(bytes, cursor);
                }
                blank_range(&mut out, bytes, start, cursor);
                i = cursor;
                continue;
            }
            if let Some(after) = after_quote
                && after != b'\''
                && after != b'\n'
                && let Some(scalar) = source[quote_pos + 1..].chars().next()
            {
                let close_pos = quote_pos + 1 + scalar.len_utf8();
                if bytes.get(close_pos) == Some(&b'\'') {
                    let end = close_pos + 1;
                    blank_range(&mut out, bytes, start, end);
                    i = end;
                    continue;
                }
            }
        }

        let step = next_char_len(bytes, i);
        out.extend_from_slice(&bytes[i..i + step]);
        i += step;
    }

    String::from_utf8(out).expect("comment/literal stripper preserves valid UTF-8")
}

#[derive(Debug, Clone)]
pub struct SpanToken {
    pub start: usize,
    pub end: usize,
    pub text: String,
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

/// Strips Rust `//` and nested `/* ... */` comments while preserving string/char literals and 1-based line offsets.
pub fn strip_rust_comments_keep_strings(source: &str) -> String {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::with_capacity(len);
    let mut i = 0usize;

    while i < len {
        let ch = bytes[i];
        let next = bytes.get(i + 1).copied();

        if ch == b'/' && next == Some(b'/') {
            while i < len && bytes[i] != b'\n' {
                out.push(b' ');
                i += 1;
            }
            continue;
        }
        if ch == b'/' && next == Some(b'*') {
            out.extend_from_slice(b"  ");
            i += 2;
            let mut depth = 1usize;
            while i < len && depth > 0 {
                if bytes[i] == b'/' && bytes.get(i + 1) == Some(&b'*') {
                    out.extend_from_slice(b"  ");
                    depth += 1;
                    i += 2;
                } else if bytes[i] == b'*' && bytes.get(i + 1) == Some(&b'/') {
                    out.extend_from_slice(b"  ");
                    depth -= 1;
                    i += 2;
                } else {
                    out.push(if bytes[i] == b'\n' { b'\n' } else { b' ' });
                    i += 1;
                }
            }
            continue;
        }

        let prev_is_ident = i > 0 && is_ident_char(bytes[i - 1]);
        if !prev_is_ident && ((ch == b'r' && (next == Some(b'"') || next == Some(b'#'))) || ((ch == b'b' || ch == b'c') && next == Some(b'r'))) {
            let start = i;
            let mut cursor = if ch == b'r' { i + 1 } else { i + 2 };
            let mut hashes = 0usize;
            while cursor < len && bytes[cursor] == b'#' {
                hashes += 1;
                cursor += 1;
            }
            if bytes.get(cursor) == Some(&b'"') {
                cursor += 1;
                while cursor < len {
                    if bytes[cursor] == b'"' {
                        let mut matched = 0usize;
                        while matched < hashes && bytes.get(cursor + 1 + matched) == Some(&b'#') {
                            matched += 1;
                        }
                        if matched == hashes {
                            cursor += 1 + hashes;
                            break;
                        }
                    }
                    cursor += next_char_len(bytes, cursor);
                }
                out.extend_from_slice(&bytes[start..cursor]);
                i = cursor;
                continue;
            }
        }

        if ch == b'"' || (!prev_is_ident && (ch == b'b' || ch == b'c') && next == Some(b'"')) {
            let start = i;
            i = if ch == b'"' { i + 1 } else { i + 2 };
            while i < len {
                if bytes[i] == b'\\' {
                    i += 1;
                    i += next_char_len(bytes, i);
                    continue;
                }
                if bytes[i] == b'"' {
                    i += 1;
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

    String::from_utf8(out).expect("Rust comment stripper preserves UTF-8")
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

/// Scans non-comment Rust string literals (`"..."`, `r#"..."#`, `b"..."`, `br#"..."#`) and returns `(byte_offset, inner_slice)`.
pub fn scan_rust_string_literals_with_offsets(source: &str) -> Vec<(usize, &str)> {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::new();
    let mut i = 0usize;

    while i < len {
        let ch = bytes[i];
        let next = bytes.get(i + 1).copied();

        if ch == b'/' && next == Some(b'/') {
            i += 2;
            while i < len && bytes[i] != b'\n' {
                i += 1;
            }
            continue;
        }
        if ch == b'/' && next == Some(b'*') {
            i += 2;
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
            continue;
        }
        if ch == b'\'' {
            if next == Some(b'\\') {
                i += 2;
                while i < len && bytes[i] != b'\'' && bytes[i] != b'\n' {
                    i += 1;
                }
                if i < len && bytes[i] == b'\'' {
                    i += 1;
                }
                continue;
            }
            if bytes.get(i + 2) == Some(&b'\'') {
                i += 3;
                continue;
            }
            i += 1;
            continue;
        }
        let prev_is_ident = i > 0 && is_ident_char(bytes[i - 1]);
        if !prev_is_ident && ((ch == b'r' && (next == Some(b'"') || next == Some(b'#'))) || (ch == b'b' && next == Some(b'r'))) {
            let prefix_len = if ch == b'b' { 2 } else { 1 };
            let mut j = i + prefix_len;
            while j < len && bytes[j] == b'#' {
                j += 1;
            }
            if j < len && bytes[j] == b'"' {
                let hashes = j - (i + prefix_len);
                let content_start = j + 1;
                let mut k = content_start;
                while k < len {
                    if bytes[k] == b'"' {
                        let mut h = 0usize;
                        while h < hashes && bytes.get(k + 1 + h) == Some(&b'#') {
                            h += 1;
                        }
                        if h == hashes {
                            out.push((i, &source[content_start..k]));
                            i = k + 1 + hashes;
                            break;
                        }
                    }
                    k += 1;
                }
                if k >= len {
                    break;
                }
                continue;
            }
        }
        if ch == b'"' || (!prev_is_ident && ch == b'b' && next == Some(b'"')) {
            let start = i;
            let content_start = if ch == b'b' { i + 2 } else { i + 1 };
            let mut j = content_start;
            while j < len {
                if bytes[j] == b'\\' {
                    j = (j + 2).min(len);
                    continue;
                }
                if bytes[j] == b'"' {
                    out.push((start, &source[content_start..j]));
                    j += 1;
                    break;
                }
                j += 1;
            }
            i = j;
            continue;
        }
        i += next_char_len(bytes, i);
    }

    out
}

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
            while cursor < len && bytes[cursor].is_ascii_whitespace() {
                cursor += 1;
            }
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
}

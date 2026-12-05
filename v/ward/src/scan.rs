//! High-speed multi-core lexical & structural primitives: glob matching, Rust/TS/TOML comment
//! and `#[cfg(test)]` stripping, zero-alloc `LineIndex`, Rust `use`/path extraction, `.rmeta`
//! `pub_sig` surface hashing, and Tarjan SCC cycle extraction.

use std::collections::{BTreeMap, BTreeSet, VecDeque};
use std::hash::{Hash, Hasher};

use quote::ToTokens;
use syn::visit::Visit;
use syn::visit_mut::{self, VisitMut};

/// Bounded `std::thread::scope` parallel map preserving deterministic input order.
#[allow(clippy::disallowed_methods, reason = "bounded std::thread::scope worker pool inside CLI analysis engine")]
pub fn par_map<T: Sync, R: Send>(items: &[T], min_chunk: usize, f: impl Fn(&T) -> R + Sync) -> Vec<R> {
    if items.len() <= min_chunk {
        return items.iter().map(f).collect();
    }
    let workers = std::thread::available_parallelism().map_or(4, usize::from).min(12);
    let chunk_size = items.len().div_ceil(workers).max(min_chunk);
    std::thread::scope(|s| {
        let handles: Vec<_> = items
            .chunks(chunk_size)
            .map(|chunk| {
                let f_ref = &f;
                s.spawn(move || chunk.iter().map(f_ref).collect::<Vec<R>>())
            })
            .collect();
        let mut out = Vec::with_capacity(items.len());
        for h in handles {
            out.extend(h.join().expect("ward worker panicked"));
        }
        out
    })
}

pub fn normalize_rel_path(path: &str) -> String {
    let replaced = path.replace('\\', "/");
    let mut stack: Vec<&str> = Vec::new();
    for seg in replaced.split('/') {
        match seg {
            "" | "." => {}
            ".." => {
                if stack.last().is_some_and(|&s| s != "..") {
                    stack.pop();
                } else {
                    stack.push("..");
                }
            }
            other => stack.push(other),
        }
    }
    stack.join("/")
}

/// Matches a POSIX relative path against a glob pattern supporting `*`, `**`, and `{a,b}`.
pub fn glob_matches(pattern: &str, path: &str) -> bool {
    if let Some((open, rest)) = pattern.split_once('{')
        && let Some((alts, close)) = rest.split_once('}')
    {
        return alts.split(',').any(|alt| glob_matches(&format!("{open}{alt}{close}"), path));
    }
    let pat_segs: Vec<&str> = pattern.trim_matches('/').split('/').filter(|s| !s.is_empty()).collect();
    let path_segs: Vec<&str> = path.trim_matches('/').split('/').filter(|s| !s.is_empty()).collect();
    match_segments(&pat_segs, &path_segs)
}

pub fn any_glob_matches(patterns: &[String], path: &str) -> bool {
    patterns.iter().any(|p| glob_matches(p, path))
}

fn match_segments(pat: &[&str], path: &[&str]) -> bool {
    if pat.is_empty() {
        return path.is_empty();
    }
    if pat[0] == "**" {
        if match_segments(&pat[1..], path) {
            return true;
        }
        return !path.is_empty() && match_segments(pat, &path[1..]);
    }
    if path.is_empty() {
        return false;
    }
    match_segment(pat[0], path[0]) && match_segments(&pat[1..], &path[1..])
}

fn match_segment(pat: &str, text: &str) -> bool {
    if pat == "*" {
        return true;
    }
    if !pat.contains('*') {
        return pat == text;
    }
    let parts: Vec<&str> = pat.split('*').collect();
    let mut pos = 0usize;
    for (idx, part) in parts.iter().enumerate() {
        if part.is_empty() {
            continue;
        }
        if idx == 0 {
            if !text.starts_with(part) {
                return false;
            }
            pos = part.len();
        } else if idx == parts.len() - 1 {
            return text[pos..].ends_with(part);
        } else if let Some(rel) = text[pos..].find(part) {
            pos += rel + part.len();
        } else {
            return false;
        }
    }
    true
}

pub fn is_ident_start(b: u8) -> bool {
    b.is_ascii_alphabetic() || b == b'_'
}

pub fn is_ident_char(b: u8) -> bool {
    is_ident_start(b) || b.is_ascii_digit()
}

pub fn is_test_file_path(path: &str) -> bool {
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

pub struct LineIndex<'a> {
    source: &'a str,
    starts: Vec<usize>,
}

impl<'a> LineIndex<'a> {
    pub fn new(source: &'a str) -> Self {
        let mut starts = Vec::with_capacity(source.len() / 36 + 2);
        starts.push(0);
        for (i, &b) in source.as_bytes().iter().enumerate() {
            if b == b'\n' {
                starts.push(i + 1);
            }
        }
        Self { source, starts }
    }

    pub fn line_at(&self, byte_offset: usize) -> usize {
        self.starts.partition_point(|&start| start <= byte_offset).max(1)
    }

    pub fn snippet_at(&self, line: usize) -> &'a str {
        let Some(idx) = line.checked_sub(1) else {
            return "";
        };
        let Some(&start) = self.starts.get(idx) else {
            return "";
        };
        let end = self.starts.get(idx + 1).map_or(self.source.len(), |&next| next.saturating_sub(1));
        self.source.get(start..end).map_or("", str::trim)
    }

    pub fn line_count(&self) -> usize {
        self.starts.len()
    }
}

fn next_char_len(bytes: &[u8], idx: usize) -> usize {
    let Some(&first) = bytes.get(idx) else {
        return 0;
    };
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

fn blank_range(out: &mut Vec<u8>, source: &[u8], from: usize, to: usize) {
    for &b in &source[from..to.min(source.len())] {
        out.push(if b == b'\n' { b'\n' } else { b' ' });
    }
}

pub fn blank_in_place(buf: &mut [u8], from: usize, to: usize) {
    let end = to.min(buf.len());
    for b in &mut buf[from..end] {
        if *b != b'\n' {
            *b = b' ';
        }
    }
}

fn scan_rust_comment_end(bytes: &[u8], start: usize) -> Option<usize> {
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

fn scan_rust_raw_string(bytes: &[u8], start: usize) -> Option<(usize, usize, usize)> {
    let len = bytes.len();
    if start > 0 && is_ident_char(bytes[start - 1]) {
        return None;
    }
    let ch = bytes[start];
    let next = bytes.get(start + 1).copied();
    let prefix_len = if ch == b'r' && (next == Some(b'"') || next == Some(b'#')) {
        1
    } else if (ch == b'b' || ch == b'c') && next == Some(b'r') {
        2
    } else {
        return None;
    };
    let mut cur = start + prefix_len;
    let mut hashes = 0usize;
    while cur < len && bytes[cur] == b'#' {
        hashes += 1;
        cur += 1;
    }
    if bytes.get(cur) != Some(&b'"') {
        return None;
    }
    let content_start = cur + 1;
    cur = content_start;
    while cur < len {
        if bytes[cur] == b'"' {
            let mut m = 0usize;
            while m < hashes && bytes.get(cur + 1 + m) == Some(&b'#') {
                m += 1;
            }
            if m == hashes {
                return Some((content_start, cur, cur + 1 + hashes));
            }
        }
        cur += next_char_len(bytes, cur);
    }
    Some((content_start, len, len))
}

fn scan_rust_char_literal_end(bytes: &[u8], start: usize) -> Option<usize> {
    if bytes.get(start) != Some(&b'\'') {
        return None;
    }
    if bytes.get(start + 1) == Some(&b'\\') {
        let mut cur = start + 2;
        while cur < bytes.len() && bytes[cur] != b'\n' {
            if bytes[cur] == b'\'' {
                return Some(cur + 1);
            }
            cur += 1;
        }
        return None;
    }
    let step = next_char_len(bytes, start + 1);
    if step > 0 && bytes.get(start + 1 + step) == Some(&b'\'') {
        return Some(start + 1 + step + 1);
    }
    None
}

/// Strips Rust comments and string/char literals while preserving exact byte offsets and line numbers.
pub fn strip_rust_comments_and_literals(source: &str) -> String {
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
        if let Some((_, _, end)) = scan_rust_raw_string(bytes, i) {
            blank_range(&mut out, bytes, i, end);
            i = end;
            continue;
        }
        if bytes[i] == b'"' || ((bytes[i] == b'b' || bytes[i] == b'c') && bytes.get(i + 1) == Some(&b'"')) {
            let start = i;
            i += if bytes[i] == b'"' { 1 } else { 2 };
            while i < len {
                if bytes[i] == b'\\' {
                    i = (i + 1 + next_char_len(bytes, i + 1)).min(len);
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
        if let Some(end) = scan_rust_char_literal_end(bytes, i) {
            blank_range(&mut out, bytes, i, end);
            i = end;
            continue;
        }
        let step = next_char_len(bytes, i);
        out.extend_from_slice(&bytes[i..i + step]);
        i += step;
    }
    String::from_utf8(out).expect("valid UTF-8")
}

/// Strips Rust comments while preserving string literals and offsets.
pub fn strip_rust_comments_keep_strings(source: &str) -> String {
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
        if let Some((_, _, end)) = scan_rust_raw_string(bytes, i) {
            out.extend_from_slice(&bytes[i..end]);
            i = end;
            continue;
        }
        if bytes[i] == b'"' || ((bytes[i] == b'b' || bytes[i] == b'c') && bytes.get(i + 1) == Some(&b'"')) {
            let start = i;
            i += if bytes[i] == b'"' { 1 } else { 2 };
            while i < len {
                if bytes[i] == b'\\' {
                    i = (i + 1 + next_char_len(bytes, i + 1)).min(len);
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
        if let Some(end) = scan_rust_char_literal_end(bytes, i) {
            out.extend_from_slice(&bytes[i..end]);
            i = end;
            continue;
        }
        let step = next_char_len(bytes, i);
        out.extend_from_slice(&bytes[i..i + step]);
        i += step;
    }
    String::from_utf8(out).expect("valid UTF-8")
}

/// Strips TypeScript `//` and `/* ... */` comments while preserving strings, template literals, and byte offsets.
pub fn strip_ts_comments_keep_strings(source: &str) -> String {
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
        let b = bytes[i];
        if b == b'"' || b == b'\'' || b == b'`' {
            let quote = b;
            out.push(b);
            i += 1;
            while i < len {
                if bytes[i] == b'\\' {
                    let end = (i + 1 + next_char_len(bytes, i + 1)).min(len);
                    out.extend_from_slice(&bytes[i..end]);
                    i = end;
                    continue;
                }
                let step = next_char_len(bytes, i);
                let cur = bytes[i];
                out.extend_from_slice(&bytes[i..i + step]);
                i += step;
                if cur == quote || (quote != b'`' && cur == b'\n') {
                    break;
                }
            }
            continue;
        }
        let step = next_char_len(bytes, i);
        out.extend_from_slice(&bytes[i..i + step]);
        i += step;
    }
    String::from_utf8(out).expect("valid UTF-8")
}

fn is_cfg_test_predicate(raw: &str) -> bool {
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
    if op == "not" {
        return false;
    }
    let inner = &expr[open + 1..expr.len() - 1];
    let mut parts = Vec::new();
    let mut depth = 0usize;
    let mut start = 0usize;
    for (idx, ch) in inner.char_indices() {
        match ch {
            '(' => depth += 1,
            ')' => depth = depth.saturating_sub(1),
            ',' if depth == 0 => {
                parts.push(inner[start..idx].trim());
                start = idx + 1;
            }
            _ => {}
        }
    }
    let tail = inner[start..].trim();
    if !tail.is_empty() {
        parts.push(tail);
    }
    match op {
        "all" => !parts.is_empty() && parts.into_iter().any(is_cfg_test_predicate),
        "any" => !parts.is_empty() && parts.into_iter().all(is_cfg_test_predicate),
        _ => false,
    }
}

fn find_matching_bracket(bytes: &[u8], open_idx: usize) -> usize {
    let mut depth = 0usize;
    for (i, &b) in bytes.iter().enumerate().skip(open_idx) {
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

fn resolve_submodule_targets(file_path: &str, mod_name: &str, explicit_path: Option<&str>) -> Vec<String> {
    let dir = file_path.rfind('/').map_or("", |i| &file_path[..i]);
    let base = file_path.rfind('/').map_or(file_path, |i| &file_path[i + 1..]);
    let join = |d: &str, c: &str| {
        if d.is_empty() {
            normalize_rel_path(c)
        } else {
            normalize_rel_path(&format!("{d}/{c}"))
        }
    };
    if let Some(exp) = explicit_path {
        return vec![join(dir, exp)];
    }
    if matches!(base, "mod.rs" | "lib.rs" | "main.rs") {
        return vec![join(dir, &format!("{mod_name}.rs")), join(dir, mod_name)];
    }
    let stem = base.strip_suffix(".rs").unwrap_or(base);
    vec![
        join(dir, &format!("{stem}/{mod_name}.rs")),
        join(dir, &format!("{stem}/{mod_name}")),
        join(dir, &format!("{mod_name}.rs")),
    ]
}

fn parse_external_mod_decl(tail: &str) -> Option<&str> {
    let mut rest = tail;
    if let Some(after_pub) = rest.strip_prefix("pub") {
        let t = after_pub.trim_start();
        if t.starts_with('(') {
            let close = find_matching_paren(t.as_bytes(), 0)?;
            rest = t[close + 1..].trim_start();
        } else if t.len() < after_pub.len() {
            rest = t;
        }
    }
    let after_mod = rest.strip_prefix("mod")?;
    let t = after_mod.trim_start();
    if t.len() == after_mod.len() || !t.as_bytes().first().copied().is_some_and(is_ident_start) {
        return None;
    }
    let end = t.bytes().take_while(|&b| is_ident_char(b)).count();
    t[end..].trim_start().starts_with(';').then_some(&t[..end])
}

fn find_matching_paren(bytes: &[u8], open: usize) -> Option<usize> {
    let mut d = 0usize;
    for (i, &b) in bytes.iter().enumerate().skip(open) {
        if b == b'(' {
            d += 1;
        } else if b == b')' {
            d -= 1;
            if d == 0 {
                return Some(i);
            }
        }
    }
    None
}

/// Strips `#[cfg(test)]` items from `no_comments`, returning `(prod_code, blank_ranges, excluded_submodules)`.
pub fn strip_cfg_test(raw: &str, no_comments: &str, file_path: &str) -> (String, Vec<(u32, u32)>, Vec<String>) {
    let mut excluded = Vec::new();
    let mut ranges = Vec::new();
    let mut buf = no_comments.as_bytes().to_vec();
    let bytes = no_comments.as_bytes();
    let len = bytes.len();
    let mut i = 0usize;

    while i < len {
        if bytes[i] != b'#' {
            i += 1;
            continue;
        }
        let is_inner = bytes.get(i + 1) == Some(&b'!');
        let bpos = if is_inner { i + 2 } else { i + 1 };
        if bytes.get(bpos) != Some(&b'[') {
            i += 1;
            continue;
        }
        let close = find_matching_bracket(bytes, bpos);
        let attr = no_comments[bpos + 1..close].trim();
        let cfg_ok = attr
            .strip_prefix("cfg")
            .and_then(|r| r.trim_start().strip_prefix('('))
            .and_then(|r| r.strip_suffix(')'))
            .is_some_and(is_cfg_test_predicate);
        if !cfg_ok {
            i = close + 1;
            continue;
        }
        if is_inner {
            blank_in_place(&mut buf, 0, len);
            ranges.push((0, len as u32));
            return (String::from_utf8(buf).expect("valid UTF-8"), ranges, excluded);
        }

        let mut cur = close + 1;
        let mut explicit_path: Option<&str> = None;
        while cur < len {
            while cur < len && bytes[cur].is_ascii_whitespace() {
                cur += 1;
            }
            if bytes.get(cur) == Some(&b'#') && bytes.get(cur + 1) == Some(&b'[') {
                let nc = find_matching_bracket(bytes, cur + 1);
                let raw_attr = raw.get(cur + 2..nc).unwrap_or("").trim();
                if let Some(p) = raw_attr
                    .strip_prefix("path")
                    .and_then(|r| r.trim_start().strip_prefix('='))
                    .and_then(|r| r.trim_start().strip_prefix('"'))
                    .and_then(|r| r.strip_suffix('"'))
                {
                    explicit_path = Some(p);
                }
                cur = nc + 1;
                continue;
            }
            break;
        }

        if let Some(mod_name) = parse_external_mod_decl(&no_comments[cur..]) {
            excluded.extend(resolve_submodule_targets(file_path, mod_name, explicit_path));
        }

        let mut brace = 0usize;
        let mut paren = 0usize;
        let mut bracket = 0usize;
        let mut end = cur;
        while end < len {
            match bytes[end] {
                b'(' => paren += 1,
                b')' => paren = paren.saturating_sub(1),
                b'[' => bracket += 1,
                b']' => bracket = bracket.saturating_sub(1),
                b'{' => brace += 1,
                b'}' if brace > 0 => {
                    brace -= 1;
                    if brace == 0 && paren == 0 && bracket == 0 {
                        end += 1;
                        break;
                    }
                }
                b';' if brace == 0 && paren == 0 && bracket == 0 => {
                    end += 1;
                    break;
                }
                _ => {}
            }
            end += 1;
        }
        blank_in_place(&mut buf, i, end);
        ranges.push((i as u32, end as u32));
        i = end;
    }

    (String::from_utf8(buf).expect("valid UTF-8"), ranges, excluded)
}

pub fn is_excluded_by_cfg_test(path: &str, excluded: &BTreeSet<String>) -> bool {
    excluded
        .iter()
        .any(|t| path == t || (path.starts_with(t.as_str()) && path.as_bytes().get(t.len()) == Some(&b'/')))
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum TokKind {
    Ident,
    Punct,
}

#[derive(Debug, Clone)]
pub struct Tok {
    pub kind: TokKind,
    pub text: String,
    pub offset: usize,
}

#[derive(Debug, Clone)]
pub struct PathRef {
    pub segments: Vec<String>,
    pub offset: usize,
    pub inline_mods: Vec<String>,
}

pub fn tokenize_code(code: &str) -> Vec<Tok> {
    let bytes = code.as_bytes();
    let len = bytes.len();
    let mut out = Vec::with_capacity(len / 5);
    let mut i = 0usize;
    while i < len {
        let b = bytes[i];
        if b.is_ascii_whitespace() {
            i += 1;
            continue;
        }
        if b == b'r' && bytes.get(i + 1) == Some(&b'#') && bytes.get(i + 2).copied().is_some_and(is_ident_start) {
            let start = i;
            i += 2;
            while i < len && is_ident_char(bytes[i]) {
                i += 1;
            }
            out.push(Tok {
                kind: TokKind::Ident,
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
            out.push(Tok {
                kind: TokKind::Ident,
                text: code[start..i].to_owned(),
                offset: start,
            });
            continue;
        }
        if b.is_ascii_digit() {
            i += 1;
            while i < len && (bytes[i].is_ascii_alphanumeric() || bytes[i] == b'_') {
                i += 1;
            }
            continue;
        }
        if b == b':' && bytes.get(i + 1) == Some(&b':') {
            out.push(Tok {
                kind: TokKind::Punct,
                text: "::".to_owned(),
                offset: i,
            });
            i += 2;
            continue;
        }
        if b == b'-' && bytes.get(i + 1) == Some(&b'>') {
            out.push(Tok {
                kind: TokKind::Punct,
                text: "->".to_owned(),
                offset: i,
            });
            i += 2;
            continue;
        }
        let step = next_char_len(bytes, i);
        out.push(Tok {
            kind: TokKind::Punct,
            text: code[i..i + step].to_owned(),
            offset: i,
        });
        i += step;
    }
    out
}

fn parse_use_tree(tokens: &[Tok], start: usize, prefix: &[String], inline_mods: &[String], out: &mut Vec<PathRef>) -> usize {
    let mut i = start;
    let mut segs = prefix.to_vec();
    let mut first_off: Option<usize> = None;
    if tokens.get(i).is_some_and(|t| t.text == "::") {
        i += 1;
    }
    while i < tokens.len() {
        let tok = &tokens[i];
        if tok.text == "{" {
            i += 1;
            while i < tokens.len() && tokens[i].text != "}" {
                i = parse_use_tree(tokens, i, &segs, inline_mods, out);
                if tokens.get(i).is_some_and(|t| t.text == ",") {
                    i += 1;
                }
            }
            return if tokens.get(i).is_some_and(|t| t.text == "}") { i + 1 } else { i };
        }
        if tok.text == "*" {
            segs.push("*".to_owned());
            out.push(PathRef {
                segments: segs,
                offset: first_off.unwrap_or(tok.offset),
                inline_mods: inline_mods.to_vec(),
            });
            return i + 1;
        }
        if tok.kind == TokKind::Ident {
            first_off.get_or_insert(tok.offset);
            if tok.text != "self" || segs.is_empty() {
                segs.push(tok.text.clone());
            }
            i += 1;
            if tokens.get(i).is_some_and(|t| t.text == "::") {
                i += 1;
                continue;
            }
            if tokens.get(i).is_some_and(|t| t.kind == TokKind::Ident && t.text == "as") {
                i += 2;
            }
            if !segs.is_empty() {
                out.push(PathRef {
                    segments: segs,
                    offset: first_off.unwrap_or(tok.offset),
                    inline_mods: inline_mods.to_vec(),
                });
            }
            return i;
        }
        break;
    }
    i
}

pub fn extract_rust_path_refs(tokens: &[Tok], extra_root: Option<&str>) -> Vec<PathRef> {
    let mut refs = Vec::new();
    let mut stack: Vec<Option<String>> = Vec::new();
    let mods_of = |s: &[Option<String>]| -> Vec<String> { s.iter().filter_map(Clone::clone).collect() };
    let mut i = 0usize;
    while i < tokens.len() {
        let tok = &tokens[i];
        if tok.kind == TokKind::Ident
            && tok.text == "mod"
            && tokens.get(i + 1).is_some_and(|t| t.kind == TokKind::Ident)
            && tokens.get(i + 2).is_some_and(|t| t.text == "{")
        {
            stack.push(Some(tokens[i + 1].text.clone()));
            i += 3;
            continue;
        }
        if tok.text == "{" {
            stack.push(None);
            i += 1;
            continue;
        }
        if tok.text == "}" {
            stack.pop();
            i += 1;
            continue;
        }
        if tok.kind == TokKind::Ident && tok.text == "use" && tokens.get(i + 1).is_none_or(|t| t.text != "<") {
            let mods = mods_of(&stack);
            i = parse_use_tree(tokens, i + 1, &[], &mods, &mut refs);
            while i < tokens.len() && tokens[i].text != ";" {
                i += 1;
            }
            if tokens.get(i).is_some_and(|t| t.text == ";") {
                i += 1;
            }
            continue;
        }
        let start_off = tok.offset;
        let mut cur = i;
        if tokens.get(cur).is_some_and(|t| t.text == "::") {
            cur += 1;
        }
        if let Some(head) = tokens.get(cur)
            && head.kind == TokKind::Ident
            && (matches!(head.text.as_str(), "crate" | "super" | "self") || extra_root == Some(head.text.as_str()))
            && tokens.get(cur + 1).is_some_and(|t| t.text == "::")
        {
            let mut segs = vec![head.text.clone()];
            cur += 1;
            while tokens.get(cur).is_some_and(|t| t.text == "::") && tokens.get(cur + 1).is_some_and(|t| t.kind == TokKind::Ident) {
                segs.push(tokens[cur + 1].text.clone());
                cur += 2;
            }
            refs.push(PathRef {
                segments: segs,
                offset: start_off,
                inline_mods: mods_of(&stack),
            });
            i = cur;
            continue;
        }
        i += 1;
    }
    refs
}

/// Tarjan's SCC algorithm returning all strongly connected components of size > 1.
pub fn tarjan_scc(adj: &BTreeMap<String, BTreeSet<String>>) -> Vec<Vec<String>> {
    struct State<'a> {
        adj: &'a BTreeMap<String, BTreeSet<String>>,
        idx: usize,
        stack: Vec<String>,
        on_stack: BTreeSet<String>,
        indices: BTreeMap<String, usize>,
        low: BTreeMap<String, usize>,
        sccs: Vec<Vec<String>>,
    }
    impl State<'_> {
        fn visit(&mut self, v: &str) {
            let i = self.idx;
            self.idx += 1;
            self.indices.insert(v.to_owned(), i);
            self.low.insert(v.to_owned(), i);
            self.stack.push(v.to_owned());
            self.on_stack.insert(v.to_owned());
            if let Some(ns) = self.adj.get(v) {
                for w in ns {
                    if !self.indices.contains_key(w) {
                        self.visit(w);
                        let lw = self.low[w];
                        let lv = self.low.get_mut(v).unwrap();
                        *lv = (*lv).min(lw);
                    } else if self.on_stack.contains(w) {
                        let iw = self.indices[w];
                        let lv = self.low.get_mut(v).unwrap();
                        *lv = (*lv).min(iw);
                    }
                }
            }
            if self.low[v] == self.indices[v] {
                let mut comp = Vec::new();
                while let Some(w) = self.stack.pop() {
                    self.on_stack.remove(&w);
                    let done = w == v;
                    comp.push(w);
                    if done {
                        break;
                    }
                }
                if comp.len() > 1 {
                    comp.sort();
                    self.sccs.push(comp);
                }
            }
        }
    }
    let mut nodes = BTreeSet::new();
    for (u, ns) in adj {
        nodes.insert(u.clone());
        nodes.extend(ns.iter().cloned());
    }
    let mut st = State {
        adj,
        idx: 0,
        stack: Vec::new(),
        on_stack: BTreeSet::new(),
        indices: BTreeMap::new(),
        low: BTreeMap::new(),
        sccs: Vec::new(),
    };
    for n in &nodes {
        if !st.indices.contains_key(n) {
            st.visit(n);
        }
    }
    st.sccs.sort();
    st.sccs
}

pub fn shortest_cycles_in_scc(scc: &[String], adj: &BTreeMap<String, BTreeSet<String>>) -> Vec<Vec<String>> {
    let in_scc: BTreeSet<&str> = scc.iter().map(String::as_str).collect();
    let mut seen = BTreeSet::new();
    let mut out = Vec::new();
    for start in scc {
        let mut q = VecDeque::new();
        let mut visited = BTreeSet::new();
        if let Some(ns) = adj.get(start) {
            for next in ns {
                if in_scc.contains(next.as_str()) {
                    q.push_back(vec![start.clone(), next.clone()]);
                    visited.insert(next.clone());
                }
            }
        }
        while let Some(path) = q.pop_front() {
            let last = path.last().unwrap();
            let Some(ns) = adj.get(last) else { continue };
            for next in ns {
                if !in_scc.contains(next.as_str()) {
                    continue;
                }
                if next == start {
                    let min_i = path.iter().enumerate().min_by(|a, b| a.1.cmp(b.1)).map_or(0, |(i, _)| i);
                    let mut rot = path[min_i..].to_vec();
                    rot.extend_from_slice(&path[..min_i]);
                    if seen.insert(rot.clone()) {
                        out.push(rot);
                    }
                    break;
                }
                if visited.insert(next.clone()) {
                    let mut np = path.clone();
                    np.push(next.clone());
                    q.push_back(np);
                }
            }
        }
    }
    out.sort();
    out
}

/// Sound `.rmeta` public-surface hash for incremental `clippy` reverse-dependent cutoff.
pub fn rust_rmeta_surface_hash(source: &str) -> Option<u64> {
    struct ImplDet(bool);
    impl<'ast> Visit<'ast> for ImplDet {
        fn visit_type(&mut self, ty: &'ast syn::Type) {
            if matches!(ty, syn::Type::ImplTrait(_)) {
                self.0 = true;
            } else {
                syn::visit::visit_type(self, ty);
            }
        }
    }
    fn has_cfg_test(attrs: &[syn::Attribute]) -> bool {
        attrs.iter().any(|a| {
            a.path().segments.last().is_some_and(|s| s.ident == "test")
                || (a.path().is_ident("cfg") && a.meta.require_list().is_ok_and(|l| l.tokens.to_string().replace(' ', "") == "test"))
        })
    }
    fn can_erase(sig: &syn::Signature, block: &syn::Block) -> bool {
        if sig.constness.is_some() || sig.asyncness.is_some() || block.stmts.iter().any(|s| matches!(s, syn::Stmt::Item(_))) {
            return false;
        }
        if let syn::ReturnType::Type(_, ty) = &sig.output {
            let mut d = ImplDet(false);
            d.visit_type(ty);
            if d.0 {
                return false;
            }
        }
        true
    }
    struct Norm;
    impl VisitMut for Norm {
        fn visit_file_mut(&mut self, f: &mut syn::File) {
            if has_cfg_test(&f.attrs) {
                f.items.clear();
                return;
            }
            f.items.retain(|it| !item_cfg_test(it));
            visit_mut::visit_file_mut(self, f);
        }
        fn visit_item_mod_mut(&mut self, m: &mut syn::ItemMod) {
            if let Some((_, items)) = &mut m.content {
                items.retain(|it| !item_cfg_test(it));
            }
            visit_mut::visit_item_mod_mut(self, m);
        }
        fn visit_item_fn_mut(&mut self, n: &mut syn::ItemFn) {
            if can_erase(&n.sig, &n.block) {
                n.block.stmts.clear();
            } else {
                visit_mut::visit_item_fn_mut(self, n);
            }
        }
        fn visit_impl_item_fn_mut(&mut self, n: &mut syn::ImplItemFn) {
            if can_erase(&n.sig, &n.block) {
                n.block.stmts.clear();
            } else {
                visit_mut::visit_impl_item_fn_mut(self, n);
            }
        }
    }
    fn item_cfg_test(it: &syn::Item) -> bool {
        let attrs = match it {
            syn::Item::Fn(i) => &i.attrs,
            syn::Item::Mod(i) => &i.attrs,
            syn::Item::Struct(i) => &i.attrs,
            syn::Item::Enum(i) => &i.attrs,
            syn::Item::Const(i) => &i.attrs,
            syn::Item::Impl(i) => &i.attrs,
            syn::Item::Use(i) => &i.attrs,
            _ => return false,
        };
        has_cfg_test(attrs)
    }
    let mut ast = syn::parse_file(source).ok()?;
    Norm.visit_file_mut(&mut ast);
    let mut h = std::collections::hash_map::DefaultHasher::new();
    ast.into_token_stream().to_string().hash(&mut h);
    Some(h.finish())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn glob_and_tarjan_and_rmeta_surface_hash_behave_deterministically() {
        assert!(glob_matches("crates/*/src/**/*.rs", "crates/server/src/issue/mod.rs"));
        assert!(glob_matches("apps/{mac,mobile}/**/*.tsx", "apps/mac/ui/app/App.tsx"));
        assert!(!glob_matches("crates/*/src/**/*.rs", "v/core/src/lib.rs"));

        let mut adj: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
        adj.insert("a".to_owned(), BTreeSet::from(["b".to_owned()]));
        adj.insert("b".to_owned(), BTreeSet::from(["c".to_owned()]));
        adj.insert("c".to_owned(), BTreeSet::from(["a".to_owned()]));
        let sccs = tarjan_scc(&adj);
        assert_eq!(sccs.len(), 1);
        let cycles = shortest_cycles_in_scc(&sccs[0], &adj);
        assert_eq!(cycles, vec![vec!["a".to_owned(), "b".to_owned(), "c".to_owned()]]);

        let before = "pub fn compute(x: i32) -> i32 { let y = x + 1; y * 2 }\n#[cfg(test)] mod tests { #[test] fn t() { assert_eq!(1, 1); } }";
        let after_private_edit = "pub fn compute(x: i32) -> i32 { let z = x + 99; z - 97 }\n#[cfg(test)] mod tests { #[test] fn t() { assert_eq!(2, 2); } }";
        let after_sig_change = "pub fn compute(x: i64) -> i64 { x }";
        assert_eq!(rust_rmeta_surface_hash(before), rust_rmeta_surface_hash(after_private_edit));
        assert_ne!(rust_rmeta_surface_hash(before), rust_rmeta_surface_hash(after_sig_change));
    }
}

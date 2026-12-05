use crate::detect::DiagramType;
use crate::error::{PeleError, SourceMap, syntax_error};

// Shared Langium / Chevrotain token value extractors & linear-time scanners.

fn collapse_single(text: &str) -> String {
    let trimmed = text.trim();
    let mut out = String::with_capacity(trimmed.len());
    let mut in_space = false;
    for ch in trimmed.chars() {
        if ch == ' ' || ch == '\t' {
            if !in_space {
                out.push(' ');
                in_space = true;
            }
        } else {
            in_space = false;
            out.push(ch);
        }
    }
    out
}

pub fn title_value(text: &str) -> String {
    if let Some(idx) = text.find("title") {
        collapse_single(&text[idx + 5..])
    } else {
        String::new()
    }
}

pub fn acc_title_value(text: &str) -> String {
    if let Some(idx) = text.find("accTitle") {
        let rest = &text[idx + 8..];
        if let Some(colon) = rest.find(':') {
            return collapse_single(&rest[colon + 1..]);
        }
    }
    String::new()
}

pub fn acc_descr_value(text: &str) -> String {
    let Some(idx) = text.find("accDescr") else {
        return String::new();
    };
    let rest = &text[idx + 8..];
    let bytes = rest.as_bytes();
    let mut p = 0;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if bytes.get(p) == Some(&b':') {
        return collapse_single(&rest[p + 1..]);
    }
    if let Some(open) = rest.find('{')
        && let Some(close) = rest[open + 1..].find('}')
    {
        let inner = &rest[open + 1..open + 1 + close];
        let mut lines: Vec<String> = Vec::new();
        for line in inner.split(['\n', '\r']) {
            let trimmed = line.trim();
            if !trimmed.is_empty() {
                lines.push(collapse_single(trimmed));
            }
        }
        return lines.join("\n");
    }
    String::new()
}

pub fn string_value(text: &str) -> String {
    if text.len() < 2 {
        return String::new();
    }
    let inner = &text[1..text.len() - 1];
    if !inner.contains('\\') {
        return inner.to_string();
    }
    let mut out = String::with_capacity(inner.len());
    let mut chars = inner.chars();
    while let Some(c) = chars.next() {
        if c == '\\' {
            if let Some(next) = chars.next() {
                match next {
                    'b' => out.push('\u{0008}'),
                    'f' => out.push('\u{000C}'),
                    'n' => out.push('\n'),
                    'r' => out.push('\r'),
                    't' => out.push('\t'),
                    'v' => out.push('\u{000B}'),
                    '0' => out.push('\0'),
                    other => out.push(other),
                }
            }
        } else {
            out.push(c);
        }
    }
    out
}

pub fn scan_keyword(src: &str, at: usize, word: &str) -> Option<usize> {
    if !src[at..].starts_with(word) {
        return None;
    }
    let end = at + word.len();
    let rest = &src[end..];
    if rest.is_empty() || rest.starts_with("%%") || rest.chars().next().is_some_and(char::is_whitespace) {
        Some(end)
    } else {
        None
    }
}

pub fn scan_whitespace(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let mut p = at;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    (p > at).then_some(p)
}

pub fn scan_newline(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    if bytes.get(at) == Some(&b'\r') && bytes.get(at + 1) == Some(&b'\n') {
        Some(at + 2)
    } else if bytes.get(at) == Some(&b'\n') {
        Some(at + 1)
    } else {
        None
    }
}

pub fn scan_single_line_comment(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let mut p = at;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if bytes.get(p) == Some(&b'%') && bytes.get(p + 1) == Some(&b'%') {
        p += 2;
        while p < bytes.len() && !matches!(bytes[p], b'\n' | b'\r') {
            p += 1;
        }
        Some(p)
    } else {
        None
    }
}

pub fn scan_string(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let quote = *bytes.get(at)?;
    if quote != b'"' && quote != b'\'' {
        return None;
    }
    let mut p = at + 1;
    while p < bytes.len() {
        let b = bytes[p];
        if b == quote {
            return Some(p + 1);
        }
        if b == b'\\' {
            // In JS regex `\\.`, `.` does not match `\n` or `\r`.
            let next = *bytes.get(p + 1)?;
            if next == b'\n' || next == b'\r' {
                return None;
            }
            let ch = src[p + 1..].chars().next()?;
            p += 1 + ch.len_utf8();
        } else {
            p += 1;
        }
    }
    None
}

pub fn scan_acc_title(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let mut p = at;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if !src[p..].starts_with("accTitle") {
        return None;
    }
    p += 8;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if bytes.get(p) != Some(&b':') {
        return None;
    }
    p += 1;
    while p < bytes.len() && !matches!(bytes[p], b'\n' | b'\r') {
        if bytes[p] == b'%' && bytes.get(p + 1) == Some(&b'%') {
            break;
        }
        p += 1;
    }
    Some(p)
}

pub fn scan_acc_descr(src: &str, at: usize, unclosed_brace: &mut bool) -> Option<usize> {
    let bytes = src.as_bytes();
    let mut p = at;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if !src[p..].starts_with("accDescr") {
        return None;
    }
    p += 8;
    let mut q = p;
    while q < bytes.len() && matches!(bytes[q], b' ' | b'\t') {
        q += 1;
    }
    if bytes.get(q) == Some(&b':') {
        q += 1;
        while q < bytes.len() && !matches!(bytes[q], b'\n' | b'\r') {
            if bytes[q] == b'%' && bytes.get(q + 1) == Some(&b'%') {
                break;
            }
            q += 1;
        }
        return Some(q);
    }
    let mut ws = p;
    while ws < src.len() {
        let ch = src[ws..].chars().next().unwrap();
        if ch.is_whitespace() {
            ws += ch.len_utf8();
        } else {
            break;
        }
    }
    if bytes.get(ws) == Some(&b'{') {
        if *unclosed_brace {
            return None;
        }
        if let Some(rel) = src[ws + 1..].find('}') {
            return Some(ws + 1 + rel + 1);
        }
        *unclosed_brace = true;
    }
    None
}

pub fn scan_title(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let mut p = at;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if !src[p..].starts_with("title") {
        return None;
    }
    p += 5;
    if matches!(bytes.get(p), Some(b' ' | b'\t')) {
        p += 1;
        while p < bytes.len() && !matches!(bytes[p], b'\n' | b'\r') {
            if bytes[p] == b'%' && bytes.get(p + 1) == Some(&b'%') {
                break;
            }
            p += 1;
        }
    }
    Some(p)
}

pub fn scan_yaml_block(src: &str, at: usize, dead: &mut bool) -> Option<usize> {
    if *dead || !src[at..].starts_with("---") {
        return None;
    }
    let bytes = src.as_bytes();
    let mut p = at + 3;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    let nl_end = scan_newline(src, p)?;
    let mut cur = nl_end;
    while cur < bytes.len() {
        if src[cur..].starts_with("---") {
            let after = cur + 3;
            if let Some(e) = scan_newline(src, after) {
                return Some(e);
            }
            if after == bytes.len() || src[after..].chars().next().is_some_and(char::is_whitespace) {
                return Some(after);
            }
        }
        match src[cur..].find('\n') {
            Some(rel) => cur += rel + 1,
            None => break,
        }
    }
    *dead = true;
    None
}

pub fn scan_directive(src: &str, at: usize, dead: &mut bool) -> Option<usize> {
    if *dead {
        return None;
    }
    let bytes = src.as_bytes();
    let mut p = at;
    while p < bytes.len() && matches!(bytes[p], b' ' | b'\t') {
        p += 1;
    }
    if !src[p..].starts_with("%%{") {
        return None;
    }
    if let Some(rel) = src[p + 3..].find("}%%") {
        let after = p + 3 + rel + 3;
        if let Some(e) = scan_newline(src, after) {
            return Some(e);
        }
        if after == bytes.len() || src[after..].chars().next().is_some_and(char::is_whitespace) {
            return Some(after);
        }
    }
    *dead = true;
    None
}

pub fn scan_hidden(src: &str, at: usize, dead_yaml: &mut bool, dead_dir: &mut bool) -> Option<usize> {
    let b = *src.as_bytes().get(at)?;
    if matches!(b, b'\t' | b' ') {
        if let Some(end) = scan_directive(src, at, dead_dir) {
            return Some(end);
        }
        if let Some(end) = scan_single_line_comment(src, at) {
            return Some(end);
        }
        if let Some(end) = scan_whitespace(src, at) {
            return Some(end);
        }
    } else if b == b'-' {
        if let Some(end) = scan_yaml_block(src, at, dead_yaml) {
            return Some(end);
        }
    } else if b == b'%' {
        if let Some(end) = scan_directive(src, at, dead_dir) {
            return Some(end);
        }
        if let Some(end) = scan_single_line_comment(src, at) {
            return Some(end);
        }
    }
    None
}

/// Token stream emitted by Chevrotain-style lexers.
pub struct TokenStream<'a, K: Copy + Eq> {
    pub kinds: Vec<Option<K>>,
    pub starts: Vec<usize>,
    pub ends: Vec<usize>,
    pub src: &'a str,
}

pub struct TokenReader<'a, K: Copy + Eq> {
    pub i: usize,
    pub tokens: TokenStream<'a, K>,
    pub diagram: DiagramType,
    pub origin: Option<&'a SourceMap<'a>>,
    pub name_of: fn(K) -> &'static str,
}

impl<'a, K: Copy + Eq> TokenReader<'a, K> {
    pub fn new(tokens: TokenStream<'a, K>, diagram: DiagramType, origin: Option<&'a SourceMap<'a>>, name_of: fn(K) -> &'static str) -> Self {
        Self {
            i: 0,
            tokens,
            diagram,
            origin,
            name_of,
        }
    }

    pub fn kind(&self) -> Option<K> {
        self.tokens.kinds[self.i]
    }

    pub fn text_at(&self, index: usize) -> &'a str {
        &self.tokens.src[self.tokens.starts[index]..self.tokens.ends[index]]
    }

    pub fn text(&self) -> &'a str {
        self.text_at(self.i)
    }

    pub fn take(&mut self) -> &'a str {
        let s = self.text_at(self.i);
        self.i += 1;
        s
    }

    pub fn accept(&mut self, kind: K) -> bool {
        if self.tokens.kinds[self.i] != Some(kind) {
            return false;
        }
        self.i += 1;
        true
    }

    pub fn expect(&mut self, kind: K) -> Result<&'a str, PeleError> {
        if self.tokens.kinds[self.i] != Some(kind) {
            return Err(self.fail(&format!("token of type '{}'", (self.name_of)(kind))));
        }
        Ok(self.take())
    }

    pub fn fail(&self, expected: &str) -> PeleError {
        let found = match self.kind() {
            None => "end of input".to_string(),
            Some(_) => format!("`{}`", self.text()),
        };
        let mut at = self.tokens.starts[self.i];
        if self.kind().is_none() {
            let mut k = self.i;
            while k > 0 && self.text_at(k - 1).trim().is_empty() {
                k -= 1;
            }
            if k > 0 {
                at = self.tokens.ends[k - 1];
            }
        }
        syntax_error(
            self.diagram,
            self.tokens.src,
            at,
            &format!("Expecting {expected} but found {found}."),
            false,
            self.origin,
        )
    }
}

pub struct TokenBuilder<'a, K: Copy + Eq> {
    pub kinds: Vec<Option<K>>,
    pub starts: Vec<usize>,
    pub ends: Vec<usize>,
    pub src: &'a str,
}

impl<'a, K: Copy + Eq> TokenBuilder<'a, K> {
    pub fn new(src: &'a str) -> Self {
        Self {
            kinds: Vec::new(),
            starts: Vec::new(),
            ends: Vec::new(),
            src,
        }
    }

    #[inline]
    pub fn push(&mut self, kind: K, start: usize, end: usize) {
        self.kinds.push(Some(kind));
        self.starts.push(start);
        self.ends.push(end);
    }

    #[inline]
    pub fn try_push(&mut self, kind: K, end: Option<usize>, p: &mut usize) -> bool {
        if let Some(end) = end {
            self.push(kind, *p, end);
            *p = end;
            true
        } else {
            false
        }
    }

    pub fn finish(mut self) -> TokenStream<'a, K> {
        let n = self.src.len();
        self.kinds.push(None);
        self.starts.push(n);
        self.ends.push(n);
        TokenStream {
            kinds: self.kinds,
            starts: self.starts,
            ends: self.ends,
            src: self.src,
        }
    }
}

#[inline]
pub fn next_char(src: &str, p: usize) -> Option<(char, usize)> {
    let ch = src[p..].chars().next()?;
    Some((ch, ch.len_utf8()))
}

#[inline]
pub fn is_space_at(src: &str, p: usize) -> bool {
    let bytes = src.as_bytes();
    if p >= bytes.len() {
        return false;
    }
    let b = bytes[p];
    if b < 128 {
        matches!(b, b' ' | b'\t' | b'\n' | b'\r' | 0x0b | 0x0c)
    } else {
        next_char(src, p).is_some_and(|(ch, _)| crate::util::chars::is_space_char(ch))
    }
}

pub fn skip_spaces(src: &str, mut p: usize) -> usize {
    let bytes = src.as_bytes();
    let n = bytes.len();
    while p < n {
        let b = bytes[p];
        if b < 128 {
            if matches!(b, b' ' | b'\t' | b'\n' | b'\r' | 0x0b | 0x0c) {
                p += 1;
            } else {
                break;
            }
        } else if let Some((ch, len)) = next_char(src, p)
            && crate::util::chars::is_space_char(ch)
        {
            p += len;
        } else {
            break;
        }
    }
    p
}

pub fn skip_hspaces(src: &str, mut p: usize) -> usize {
    let bytes = src.as_bytes();
    let n = bytes.len();
    while p < n {
        let b = bytes[p];
        if b < 128 {
            if matches!(b, b' ' | b'\t' | 0x0b | 0x0c) {
                p += 1;
            } else {
                break;
            }
        } else if let Some((ch, len)) = next_char(src, p)
            && crate::util::chars::is_space_char(ch)
            && ch != '\n'
            && ch != '\r'
        {
            p += len;
        } else {
            break;
        }
    }
    p
}

pub fn find_line_end(src: &str, mut p: usize) -> usize {
    let bytes = src.as_bytes();
    let n = bytes.len();
    while p < n {
        let b = bytes[p];
        if b == b'\n' || b == b'\r' {
            break;
        }
        if b >= 128 {
            if let Some((ch, len)) = next_char(src, p) {
                if ch == '\u{2028}' || ch == '\u{2029}' {
                    break;
                }
                p += len;
                continue;
            }
            break;
        }
        p += 1;
    }
    p
}

pub fn match_acc_header(src: &str, p: usize, kw: &str, delim: u8) -> Option<usize> {
    if !src[p..].starts_with(kw) {
        return None;
    }
    let q = skip_spaces(src, p + kw.len());
    if src.as_bytes().get(q) != Some(&delim) {
        return None;
    }
    Some(skip_spaces(src, q + 1))
}

pub fn match_kw_space(src: &str, p: usize, kw: &str) -> Option<usize> {
    if !src[p..].starts_with(kw) {
        return None;
    }
    let after = p + kw.len();
    let end = skip_spaces(src, after);
    (end > after).then_some(end)
}

pub fn match_nodir(src: &str, p: usize) -> Option<usize> {
    let end = skip_spaces(src, p);
    let last_nl = src[p..end].rfind('\n')?;
    Some(p + last_nl + 1)
}

pub fn match_dir(src: &str, p: usize) -> Option<usize> {
    let q = skip_spaces(src, p);
    let bytes = src.as_bytes();
    for code in ["LR", "RL", "TB", "BT", "TD", "BR"] {
        if src[q..].starts_with(code) {
            let after = q + 2;
            let next_word = bytes.get(after).is_some_and(|&b| crate::util::chars::is_word(b as u32));
            if !next_word {
                return Some(after);
            }
        }
    }
    if matches!(bytes.get(q), Some(b'<' | b'>' | b'^')) {
        return Some(q + 1);
    }
    if bytes.get(q) == Some(&b'v') {
        let after = q + 1;
        let next_word = bytes.get(after).is_some_and(|&b| crate::util::chars::is_word(b as u32));
        if !next_word {
            return Some(after);
        }
    }
    None
}

pub fn match_empty_call(src: &str, p: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    if bytes.get(p) != Some(&b'(') {
        return None;
    }
    let q = skip_spaces(src, p + 1);
    if bytes.get(q) == Some(&b')') { Some(q + 1) } else { None }
}

pub fn replace_nl_spaces(s: &str) -> String {
    if !s.contains('\n') {
        return s.to_string();
    }
    let mut out = String::with_capacity(s.len());
    let mut i = 0;
    while i < s.len() {
        if s.as_bytes()[i] == b'\n' {
            out.push_str("<br/>");
            i = skip_spaces(s, i + 1);
        } else {
            let (ch, len) = next_char(s, i).unwrap();
            out.push(ch);
            i += len;
        }
    }
    out
}

pub fn scan_id_hyphen(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    if !crate::util::chars::is_word(*bytes.get(at)? as u32) {
        return None;
    }
    let mut p = at + 1;
    let mut last_word = p;
    while p < bytes.len() && (crate::util::chars::is_word(bytes[p] as u32) || bytes[p] == b'-') {
        if crate::util::chars::is_word(bytes[p] as u32) {
            last_word = p + 1;
        }
        p += 1;
    }
    Some(last_word)
}

macro_rules! define_tok_enum {
    ($vis:vis enum $name:ident, $fn_name:ident { $($variant:ident => $label:literal),* $(,)? }) => {
        #[derive(Debug, Clone, Copy, PartialEq, Eq)]
        $vis enum $name {
            $($variant,)*
        }

        fn $fn_name(k: $name) -> &'static str {
            match k {
                $($name::$variant => $label,)*
            }
        }
    };
}
pub(crate) use define_tok_enum;

macro_rules! define_named_token {
    ($(#[$meta:meta])* $vis:vis enum $name:ident { $($variant:ident $(= $disc:expr)? => $label:literal),* $(,)? }) => {
        #[derive(Debug, Clone, Copy, PartialEq, Eq)]
        $(#[$meta])*
        $vis enum $name {
            $($variant $(= $disc)?,)*
        }

        impl $name {
            pub const fn name(self) -> &'static str {
                match self {
                    $(Self::$variant => $label,)*
                }
            }
        }
    };
}
pub(crate) use define_named_token;

/// Owned token stream (`types`, `texts`, `starts`) shared by Jison-style diagram lexers.
#[derive(Debug, Clone)]
pub struct OwnedTokens<T> {
    pub types: Vec<T>,
    pub texts: Vec<String>,
    pub starts: Vec<usize>,
}

impl<T> Default for OwnedTokens<T> {
    fn default() -> Self {
        Self::new()
    }
}

impl<T> OwnedTokens<T> {
    pub fn new() -> Self {
        Self {
            types: Vec::new(),
            texts: Vec::new(),
            starts: Vec::new(),
        }
    }

    pub fn push(&mut self, kind: T, text: &str, start: usize) {
        self.types.push(kind);
        self.texts.push(text.to_string());
        self.starts.push(start);
    }

    pub fn push_owned(&mut self, kind: T, text: String, start: usize) {
        self.types.push(kind);
        self.texts.push(text);
        self.starts.push(start);
    }
}

/// Matches JS `text.replace(/^\s+/, '')` used by Mermaid's `setAccTitle`.
pub fn trim_acc_title(text: &str) -> String {
    text.trim_start_matches(crate::util::chars::is_space_char).to_string()
}

/// Matches JS `text.replace(/\n\s+/g, '\n')` used by Mermaid's `setAccDescription`.
pub fn collapse_newline_ws(text: &str) -> String {
    if !text.contains('\n') {
        return text.to_string();
    }
    let mut out = String::with_capacity(text.len());
    let mut chars = text.chars().peekable();
    while let Some(ch) = chars.next() {
        out.push(ch);
        if ch == '\n' {
            while chars.peek().is_some_and(|&c| crate::util::chars::is_space_char(c)) {
                chars.next();
            }
        }
    }
    out
}

#[derive(Default)]
pub struct HiddenScanner {
    pub unclosed_descr: bool,
    pub dead_yaml: bool,
    pub dead_dir: bool,
}

impl HiddenScanner {
    pub fn try_acc<K: Copy + Eq>(&mut self, tb: &mut TokenBuilder<'_, K>, src: &str, p: &mut usize, acc_descr: K, acc_title: K) -> bool {
        if matches!(src.as_bytes()[*p], b'\t' | b' ' | b'a') {
            if tb.try_push(acc_descr, scan_acc_descr(src, *p, &mut self.unclosed_descr), p) {
                return true;
            }
            if tb.try_push(acc_title, scan_acc_title(src, *p), p) {
                return true;
            }
        }
        false
    }

    pub fn try_acc_and_title<K: Copy + Eq>(&mut self, tb: &mut TokenBuilder<'_, K>, src: &str, p: &mut usize, toks: (K, K, K)) -> bool {
        if self.try_acc(tb, src, p, toks.0, toks.1) {
            return true;
        }
        matches!(src.as_bytes()[*p], b'\t' | b' ' | b't') && tb.try_push(toks.2, scan_title(src, *p), p)
    }

    pub fn try_hidden(&mut self, src: &str, p: &mut usize) -> bool {
        if let Some(end) = scan_hidden(src, *p, &mut self.dead_yaml, &mut self.dead_dir) {
            *p = end;
            true
        } else {
            false
        }
    }
}

pub fn normalize_acc_description(text: &str) -> String {
    collapse_newline_ws(text).trim().to_string()
}

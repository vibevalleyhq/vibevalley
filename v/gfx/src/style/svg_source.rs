use std::f64::consts::PI;
use std::fmt;

use crate::style::css::trim_swift_whitespaces;
use crate::style::svg::numbers;

/// Errors returned when parsing SVG XML/documents or serializing SVG JSON.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum SvgError {
    /// Raw input bytes were not valid UTF-8.
    InvalidUtf8(std::str::Utf8Error),
    /// Malformed XML syntax at 1-based `line`.
    Xml { line: usize, reason: String },
    /// Root XML element was not `<svg>`.
    UnexpectedRoot { tag: String },
    /// Encountered a NaN or infinite coordinate when serializing SVG JSON.
    NonFiniteNumber,
}

impl fmt::Display for SvgError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidUtf8(_) => f.write_str("svg: not an SVG document (line 1): invalid UTF-8"),
            Self::Xml { line, reason } => write!(f, "svg: not an SVG document (line {line}): {reason}"),
            Self::UnexpectedRoot { tag } => write!(f, "svg: the document's root is <{tag}>, not <svg>"),
            Self::NonFiniteNumber => f.write_str("svg: non-finite number in JSON"),
        }
    }
}

impl std::error::Error for SvgError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::InvalidUtf8(err) => Some(err),
            Self::Xml { .. } | Self::UnexpectedRoot { .. } | Self::NonFiniteNumber => None,
        }
    }
}

impl From<std::str::Utf8Error> for SvgError {
    fn from(err: std::str::Utf8Error) -> Self {
        Self::InvalidUtf8(err)
    }
}

/// SVG presentation properties read by Dolly's SVG document parser.
pub const SVG_PRESENTATION_PROPERTIES: &[&str] = &[
    "fill",
    "fill-opacity",
    "fill-rule",
    "stroke",
    "stroke-opacity",
    "stroke-width",
    "stroke-linecap",
    "stroke-linejoin",
    "stroke-miterlimit",
    "stroke-dasharray",
    "stroke-dashoffset",
    "opacity",
    "color",
    "display",
    "visibility",
    "font-size",
    "font-family",
    "font-weight",
    "text-anchor",
    "clip-path",
    "clip-rule",
    "stop-color",
    "stop-opacity",
    "offset",
];

#[inline]
fn concat_affine(lhs: [f64; 6], rhs: [f64; 6]) -> [f64; 6] {
    [
        lhs[0] * rhs[0] + lhs[1] * rhs[2],
        lhs[0] * rhs[1] + lhs[1] * rhs[3],
        lhs[2] * rhs[0] + lhs[3] * rhs[2],
        lhs[2] * rhs[1] + lhs[3] * rhs[3],
        lhs[4] * rhs[0] + lhs[5] * rhs[2] + rhs[4],
        lhs[4] * rhs[1] + lhs[5] * rhs[3] + rhs[5],
    ]
}

/// Parses an SVG transform list (`matrix`, `translate`, `scale`, `rotate`, `skewX`, `skewY`)
/// into `[a, b, c, d, tx, ty]`.
pub fn parse_transform(text: &str) -> [f64; 6] {
    let mut m = [1.0, 0.0, 0.0, 1.0, 0.0, 0.0];
    let mut rest = text;
    while let Some(open) = rest.find('(') {
        let Some(rel_close) = rest[open..].find(')') else {
            break;
        };
        let close = open + rel_close;
        let name = rest[..open].trim_matches([' ', ',', '\t', '\n']);
        let v = numbers(&rest[open + 1..close]);
        rest = &rest[close + 1..];
        let t = match name {
            "matrix" if v.len() == 6 => [v[0], v[1], v[2], v[3], v[4], v[5]],
            "translate" if !v.is_empty() => [1.0, 0.0, 0.0, 1.0, v[0], if v.len() > 1 { v[1] } else { 0.0 }],
            "scale" if !v.is_empty() => [v[0], 0.0, 0.0, if v.len() > 1 { v[1] } else { v[0] }, 0.0, 0.0],
            "rotate" if !v.is_empty() => {
                let a = v[0] * PI / 180.0;
                let c = a.cos();
                let s = a.sin();
                let rot = [c, s, -s, c, 0.0, 0.0];
                if v.len() == 3 {
                    let pre = [1.0, 0.0, 0.0, 1.0, -v[1], -v[2]];
                    let post = [1.0, 0.0, 0.0, 1.0, v[1], v[2]];
                    concat_affine(concat_affine(pre, rot), post)
                } else {
                    rot
                }
            }
            "skewX" if !v.is_empty() => [1.0, 0.0, (v[0] * PI / 180.0).tan(), 1.0, 0.0, 0.0],
            "skewY" if !v.is_empty() => [1.0, (v[0] * PI / 180.0).tan(), 0.0, 1.0, 0.0, 0.0],
            _ => continue,
        };
        m = concat_affine(t, m);
    }
    m
}

// ---- XML reader ----

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RawSvgNode {
    pub name: String,
    pub attributes: Vec<(String, String)>,
    pub children: Vec<RawSvgNode>,
    pub text: String,
}

struct OpenElement {
    raw_name: String,
    node: RawSvgNode,
}

struct XmlReader<'a> {
    src: &'a str,
    bytes: &'a [u8],
    pos: usize,
    line: usize,
}

impl<'a> XmlReader<'a> {
    fn new(src: &'a str) -> Self {
        let mut pos = 0;
        if src.starts_with('\u{FEFF}') {
            pos = '\u{FEFF}'.len_utf8();
        }
        Self {
            src,
            bytes: src.as_bytes(),
            pos,
            line: 1,
        }
    }

    fn err(&self, reason: impl Into<String>) -> SvgError {
        SvgError::Xml {
            line: self.line,
            reason: reason.into(),
        }
    }

    fn err_at(&self, line: usize, reason: impl Into<String>) -> SvgError {
        SvgError::Xml { line, reason: reason.into() }
    }

    fn eof(&self) -> bool {
        self.pos >= self.bytes.len()
    }

    fn starts_with(&self, pat: &str) -> bool {
        self.src[self.pos..].starts_with(pat)
    }

    fn advance_bytes(&mut self, count: usize) {
        let end = (self.pos + count).min(self.bytes.len());
        let slice = &self.bytes[self.pos..end];
        let mut i = 0;
        while i < slice.len() {
            if slice[i] == b'\r' {
                self.line += 1;
                if i + 1 < slice.len() && slice[i + 1] == b'\n' {
                    i += 2;
                    continue;
                }
            } else if slice[i] == b'\n' {
                self.line += 1;
            }
            i += 1;
        }
        self.pos = end;
    }

    fn peek_char(&self) -> Option<char> {
        self.src[self.pos..].chars().next()
    }

    fn next_char(&mut self) -> Option<char> {
        let c = self.peek_char()?;
        if c == '\r' {
            self.line += 1;
            self.pos += 1;
            if self.pos < self.bytes.len() && self.bytes[self.pos] == b'\n' {
                self.pos += 1;
            }
            return Some('\n');
        }
        if c == '\n' {
            self.line += 1;
        }
        self.pos += c.len_utf8();
        Some(c)
    }

    fn skip_ws(&mut self) {
        while let Some(c) = self.peek_char() {
            if c.is_ascii_whitespace() {
                self.next_char();
            } else {
                break;
            }
        }
    }

    fn read_name(&mut self) -> Result<String, SvgError> {
        let start = self.pos;
        while let Some(c) = self.peek_char() {
            if c.is_ascii_whitespace() || matches!(c, '>' | '/' | '=' | '<') {
                break;
            }
            self.next_char();
        }
        if self.pos == start {
            return Err(self.err("expected name"));
        }
        Ok(self.src[start..self.pos].to_string())
    }

    fn decode_entities(&self, raw: &str) -> Result<String, SvgError> {
        if !raw.contains('&') {
            return Ok(normalize_newlines(raw));
        }
        let mut out = String::with_capacity(raw.len());
        let mut rest = raw;
        while let Some(amp) = rest.find('&') {
            out.push_str(&normalize_newlines(&rest[..amp]));
            let after = &rest[amp + 1..];
            let Some(semi) = after.find(';') else {
                return Err(self.err("unterminated entity reference"));
            };
            let entity = &after[..semi];
            match entity {
                "amp" => out.push('&'),
                "lt" => out.push('<'),
                "gt" => out.push('>'),
                "quot" => out.push('"'),
                "apos" => out.push('\''),
                _ if entity.starts_with("#x") || entity.starts_with("#X") => {
                    let code = u32::from_str_radix(&entity[2..], 16).map_err(|_| self.err("invalid hex character reference"))?;
                    if code == 0 {
                        return Err(self.err("null character reference"));
                    }
                    let ch = char::from_u32(code).ok_or_else(|| self.err("invalid Unicode character reference"))?;
                    out.push(ch);
                }
                _ if entity.starts_with('#') => {
                    let code = entity[1..].parse::<u32>().map_err(|_| self.err("invalid decimal character reference"))?;
                    if code == 0 {
                        return Err(self.err("null character reference"));
                    }
                    let ch = char::from_u32(code).ok_or_else(|| self.err("invalid Unicode character reference"))?;
                    out.push(ch);
                }
                _ => return Err(self.err(format!("unknown entity &{entity};"))),
            }
            rest = &after[semi + 1..];
        }
        out.push_str(&normalize_newlines(rest));
        Ok(out)
    }

    fn skip_comment(&mut self) -> Result<(), SvgError> {
        let start_line = self.line;
        self.advance_bytes(4); // <!--
        let Some(end) = self.src[self.pos..].find("-->") else {
            return Err(self.err_at(start_line, "unclosed comment"));
        };
        self.advance_bytes(end + 3);
        Ok(())
    }

    fn skip_pi(&mut self) -> Result<(), SvgError> {
        let start_line = self.line;
        self.advance_bytes(2); // <?
        let Some(end) = self.src[self.pos..].find("?>") else {
            return Err(self.err_at(start_line, "unclosed processing instruction"));
        };
        self.advance_bytes(end + 2);
        Ok(())
    }

    fn skip_doctype(&mut self) -> Result<(), SvgError> {
        let start_line = self.line;
        self.advance_bytes(9); // <!DOCTYPE
        let mut bracket_depth = 0usize;
        while !self.eof() {
            let Some(c) = self.next_char() else {
                break;
            };
            match c {
                '"' | '\'' => {
                    let quote = c;
                    let mut closed = false;
                    while let Some(qc) = self.next_char() {
                        if qc == quote {
                            closed = true;
                            break;
                        }
                    }
                    if !closed {
                        return Err(self.err_at(start_line, "unclosed DOCTYPE string"));
                    }
                }
                '[' => bracket_depth += 1,
                ']' if bracket_depth > 0 => bracket_depth -= 1,
                '>' if bracket_depth == 0 => return Ok(()),
                _ => {}
            }
        }
        Err(self.err_at(start_line, "unclosed DOCTYPE"))
    }

    fn parse(&mut self) -> Result<RawSvgNode, SvgError> {
        let mut stack: Vec<OpenElement> = Vec::new();
        let mut top: Option<RawSvgNode> = None;

        while !self.eof() {
            if self.starts_with("<") {
                if self.starts_with("<!--") {
                    self.skip_comment()?;
                } else if self.starts_with("<?") {
                    self.skip_pi()?;
                } else if self.starts_with("<![CDATA[") {
                    if stack.is_empty() {
                        return Err(self.err("CDATA outside root element"));
                    }
                    let start_line = self.line;
                    self.advance_bytes(9);
                    let Some(end) = self.src[self.pos..].find("]]>") else {
                        return Err(self.err_at(start_line, "unclosed CDATA section"));
                    };
                    let text = normalize_newlines(&self.src[self.pos..self.pos + end]);
                    self.advance_bytes(end + 3);
                    stack.last_mut().unwrap().node.text.push_str(&text);
                } else if self.starts_with("<!DOCTYPE") || self.starts_with("<!doctype") {
                    self.skip_doctype()?;
                } else if self.starts_with("</") {
                    self.advance_bytes(2);
                    let end_name = self.read_name()?;
                    self.skip_ws();
                    if self.next_char() != Some('>') {
                        return Err(self.err("expected '>' in closing tag"));
                    }
                    let Some(open) = stack.pop() else {
                        return Err(self.err(format!("unexpected closing tag </{end_name}>")));
                    };
                    if open.raw_name != end_name {
                        return Err(self.err(format!("mismatched closing tag </{end_name}> for <{}>", open.raw_name)));
                    }
                    if let Some(parent) = stack.last_mut() {
                        parent.node.children.push(open.node);
                    } else {
                        top = Some(open.node);
                    }
                } else {
                    if top.is_some() && stack.is_empty() {
                        return Err(self.err("extra content at end of document"));
                    }
                    self.advance_bytes(1); // '<'
                    let raw_name = self.read_name()?;
                    let name = raw_name.strip_prefix("svg:").unwrap_or(&raw_name).to_string();
                    let mut attrs: Vec<(String, String)> = Vec::new();
                    let self_closing;
                    loop {
                        self.skip_ws();
                        if self.starts_with("/>") {
                            self.advance_bytes(2);
                            self_closing = true;
                            break;
                        }
                        if self.starts_with(">") {
                            self.advance_bytes(1);
                            self_closing = false;
                            break;
                        }
                        if self.eof() {
                            return Err(self.err("unclosed start tag"));
                        }
                        let attr_name = self.read_name()?;
                        self.skip_ws();
                        if self.next_char() != Some('=') {
                            return Err(self.err("expected '=' after attribute name"));
                        }
                        self.skip_ws();
                        let Some(quote) = self.next_char() else {
                            return Err(self.err("expected attribute value"));
                        };
                        if quote != '"' && quote != '\'' {
                            return Err(self.err("expected quoted attribute value"));
                        }
                        let val_start = self.pos;
                        let mut found_quote = false;
                        while let Some(c) = self.peek_char() {
                            if c == quote {
                                let raw_val = &self.src[val_start..self.pos];
                                let decoded = self.decode_entities(raw_val)?;
                                if let Some(existing) = attrs.iter_mut().find(|(k, _)| k == &attr_name) {
                                    existing.1 = decoded;
                                } else {
                                    attrs.push((attr_name, decoded));
                                }
                                self.next_char();
                                found_quote = true;
                                break;
                            }
                            self.next_char();
                        }
                        if !found_quote {
                            return Err(self.err("unterminated attribute value"));
                        }
                    }
                    let node = RawSvgNode {
                        name,
                        attributes: attrs,
                        children: Vec::new(),
                        text: String::new(),
                    };
                    if self_closing {
                        if let Some(parent) = stack.last_mut() {
                            parent.node.children.push(node);
                        } else {
                            top = Some(node);
                        }
                    } else {
                        stack.push(OpenElement { raw_name, node });
                    }
                }
            } else {
                let text_start = self.pos;
                while !self.eof() && !self.starts_with("<") {
                    self.next_char();
                }
                let raw_text = &self.src[text_start..self.pos];
                let decoded = self.decode_entities(raw_text)?;
                if let Some(cur) = stack.last_mut() {
                    cur.node.text.push_str(&decoded);
                } else if !decoded.trim().is_empty() {
                    return Err(self.err("character data outside root element"));
                }
            }
        }
        if let Some(unclosed) = stack.last() {
            return Err(self.err(format!("unclosed element <{}>", unclosed.raw_name)));
        }
        top.ok_or_else(|| self.err("no <svg> element"))
    }
}

fn normalize_newlines(s: &str) -> String {
    if !s.contains('\r') {
        return s.to_string();
    }
    let mut out = String::with_capacity(s.len());
    let mut chars = s.chars().peekable();
    while let Some(c) = chars.next() {
        if c == '\r' {
            if chars.peek() == Some(&'\n') {
                chars.next();
            }
            out.push('\n');
        } else {
            out.push(c);
        }
    }
    out
}

/// Reads raw XML bytes into a `RawSvgNode` tree, stripping `svg:` prefixes from element names.
pub fn parse_svg_xml(data: &[u8]) -> Result<RawSvgNode, SvgError> {
    let text = std::str::from_utf8(data)?;
    let mut reader = XmlReader::new(text);
    reader.parse()
}

// ---- CSS style sheet rules ----

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CssRule {
    pub tag: Option<String>,
    pub id: Option<String>,
    pub classes: Vec<String>,
    pub declarations: Vec<(String, String)>,
    pub specificity: i32,
}

impl CssRule {
    pub fn compute_specificity(tag: Option<&str>, id: Option<&str>, classes: &[String]) -> i32 {
        (if id.is_some() { 100 } else { 0 }) + (classes.len() as i32) * 10 + (if tag.is_some() { 1 } else { 0 })
    }

    pub fn matches(&self, node_name: &str, node_id: Option<&str>, node_class: Option<&str>) -> bool {
        if let Some(tag) = &self.tag
            && tag != "*"
            && tag != node_name
        {
            return false;
        }
        if let Some(id) = &self.id
            && Some(id.as_str()) != node_id
        {
            return false;
        }
        if self.classes.is_empty() {
            return true;
        }
        let class_str = node_class.unwrap_or("");
        let own: Vec<&str> = class_str.split_whitespace().collect();
        self.classes.iter().all(|c| own.contains(&c.as_str()))
    }

    pub fn declarations(text: &str) -> Vec<(String, String)> {
        let mut out = Vec::new();
        for d in text.split(';') {
            let Some(colon) = d.find(':') else {
                continue;
            };
            let k = d[..colon].trim().to_lowercase();
            if k.is_empty() {
                continue;
            }
            let mut v = d[colon + 1..].trim();
            if let Some(stripped) = v.strip_suffix("!important") {
                v = trim_swift_whitespaces(stripped);
            }
            out.push((k, v.to_string()));
        }
        out
    }

    pub fn parse(sheet: &str) -> Vec<Self> {
        let mut text = sheet.to_string();
        while let Some(a) = text.find("/*") {
            let Some(rel_b) = text[a + 2..].find("*/") else {
                break;
            };
            let b = a + 2 + rel_b + 2;
            text.replace_range(a..b, "");
        }
        while let Some(at) = text.find('@') {
            let Some(rel_open) = text[at..].find('{') else {
                let end = text[at..].find(';').map(|semi| at + semi + 1).unwrap_or(text.len());
                text.replace_range(at..end, "");
                continue;
            };
            let open = at + rel_open;
            let mut depth = 0i32;
            let mut end = text.len();
            for (rel_i, ch) in text[open..].char_indices() {
                if ch == '{' {
                    depth += 1;
                } else if ch == '}' {
                    depth -= 1;
                    if depth == 0 {
                        end = open + rel_i + 1;
                        break;
                    }
                }
            }
            text.replace_range(at..end, "");
        }

        let mut out = Vec::new();
        let mut rest = text.as_str();
        while let Some(open) = rest.find('{') {
            let Some(rel_close) = rest[open..].find('}') else {
                break;
            };
            let close = open + rel_close;
            let selectors = rest[..open].split(',');
            let decls = Self::declarations(&rest[open + 1..close]);
            rest = &rest[close + 1..];
            for s in selectors {
                let sel = s.trim();
                if sel.is_empty() || sel.chars().any(|c| matches!(c, ' ' | '>' | '+' | '~' | ':' | '[')) {
                    continue;
                }
                let mut tag: Option<String> = None;
                let mut id: Option<String> = None;
                let mut classes: Vec<String> = Vec::new();
                let mut cur = String::new();
                let mut mode = 't';
                let push = |cur: &mut String, mode: char, tag: &mut Option<String>, id: &mut Option<String>, classes: &mut Vec<String>| {
                    if !cur.is_empty() {
                        match mode {
                            '#' => *id = Some(std::mem::take(cur)),
                            '.' => classes.push(std::mem::take(cur)),
                            _ => *tag = Some(std::mem::take(cur)),
                        }
                    } else {
                        cur.clear();
                    }
                };
                for ch in sel.chars() {
                    if ch == '.' || ch == '#' {
                        push(&mut cur, mode, &mut tag, &mut id, &mut classes);
                        mode = ch;
                    } else {
                        cur.push(ch);
                    }
                }
                push(&mut cur, mode, &mut tag, &mut id, &mut classes);
                let specificity = Self::compute_specificity(tag.as_deref(), id.as_deref(), &classes);
                out.push(Self {
                    tag,
                    id,
                    classes,
                    declarations: decls.clone(),
                    specificity,
                });
            }
        }
        out
    }
}

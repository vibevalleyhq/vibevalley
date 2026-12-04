//! Pure-Rust O(N) Markdown attachment image extractor and segmenter.
//!
//! Splits Markdown text around inline attachment images (`![alt](/api/v1/attachment/<id>)` and
//! `<img src="/api/v1/attachment/<id>">`) while respecting fenced code blocks, inline code spans,
//! backslash escapes, and quoted HTML attributes.

use nsh_core::prelude::{JsObject, SharedString};

const ATTACHMENT_PREFIX: &str = "/api/v1/attachment/";

/// One extracted inline attachment image returned by [`crate::VvCore::split_attachment_images`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMarkdownAttachmentImage {
    /// Attachment ID decoded from `/api/v1/attachment/<id>`.
    pub id: SharedString,
    /// Trimmed, unescaped alt text.
    pub alt: SharedString,
    /// Original URL token from the Markdown or HTML image tag.
    pub raw_url: SharedString,
}

/// One segment produced by [`crate::VvCore::split_attachment_images`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMarkdownSegment {
    /// Segment kind (`"markdown"` or `"images"`).
    pub kind: SharedString,
    /// Markdown text when `kind == "markdown"`.
    pub text: Option<SharedString>,
    /// Consecutive attachment images when `kind == "images"`.
    pub items: Vec<VvMarkdownAttachmentImage>,
}

impl VvMarkdownSegment {
    fn markdown(text: impl Into<SharedString>) -> Self {
        Self {
            kind: SharedString::from("markdown"),
            text: Some(text.into()),
            items: Vec::new(),
        }
    }

    fn images(items: Vec<VvMarkdownAttachmentImage>) -> Self {
        Self {
            kind: SharedString::from("images"),
            text: None,
            items,
        }
    }
}

fn contains_attachment_prefix(haystack: &str) -> bool {
    let h = haystack.as_bytes();
    let n = ATTACHMENT_PREFIX.as_bytes();
    if h.len() < n.len() {
        return false;
    }
    h.windows(n.len()).any(|w| w.eq_ignore_ascii_case(n))
}

fn percent_decode(raw: &str) -> Option<String> {
    let bytes = raw.as_bytes();
    if !bytes.contains(&b'%') {
        return Some(raw.to_owned());
    }
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' {
            if i + 2 >= bytes.len() {
                return None;
            }
            let hi = hex_val(bytes[i + 1])?;
            let lo = hex_val(bytes[i + 2])?;
            out.push((hi << 4) | lo);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8(out).ok()
}

fn hex_val(b: u8) -> Option<u8> {
    match b {
        b'0'..=b'9' => Some(b - b'0'),
        b'a'..=b'f' => Some(b - b'a' + 10),
        b'A'..=b'F' => Some(b - b'A' + 10),
        _ => None,
    }
}

/// Extracts a VibeValley attachment ID from `/api/v1/attachment/<id>` or
/// `http(s)://<host>/api/v1/attachment/<id>`.
pub fn extract_attachment_id(raw_url: &str) -> Option<String> {
    let mut trimmed = raw_url.trim();
    if trimmed.starts_with('<') && trimmed.ends_with('>') && trimmed.len() >= 2 {
        trimmed = trimmed[1..trimmed.len() - 1].trim();
    }
    let rest = if let Some(after_scheme) = strip_http_scheme(trimmed) {
        let slash = after_scheme.find('/')?;
        let authority = &after_scheme[..slash];
        if authority.is_empty() || authority.contains(['?', '#', ' ', '\t']) {
            return None;
        }
        &after_scheme[slash..]
    } else {
        trimmed
    };
    if rest.len() <= ATTACHMENT_PREFIX.len() || !rest.as_bytes()[..ATTACHMENT_PREFIX.len()].eq_ignore_ascii_case(ATTACHMENT_PREFIX.as_bytes()) {
        return None;
    }
    let after = &rest[ATTACHMENT_PREFIX.len()..];
    let id_end = after
        .find(|c: char| c == '/' || c == '?' || c == '#' || c.is_whitespace())
        .unwrap_or(after.len());
    let raw_id = &after[..id_end];
    if raw_id.is_empty() {
        return None;
    }
    let trailing = &after[id_end..];
    if !trailing.is_empty() {
        let first = trailing.as_bytes()[0];
        if (first != b'?' && first != b'#') || trailing.chars().any(char::is_whitespace) {
            return None;
        }
    }
    match percent_decode(raw_id) {
        Some(decoded) => {
            let t = decoded.trim();
            if t.is_empty() { None } else { Some(t.to_owned()) }
        }
        None => Some(raw_id.to_owned()),
    }
}

fn strip_http_scheme(s: &str) -> Option<&str> {
    if s.len() >= 8 && s.as_bytes()[..8].eq_ignore_ascii_case(b"https://") {
        Some(&s[8..])
    } else if s.len() >= 7 && s.as_bytes()[..7].eq_ignore_ascii_case(b"http://") {
        Some(&s[7..])
    } else {
        None
    }
}

fn fence_open(line: &str) -> Option<(u8, usize)> {
    let bytes = line.as_bytes();
    let mut i = 0;
    while i < bytes.len() && i < 3 && (bytes[i] == b' ' || bytes[i] == b'\t') {
        i += 1;
    }
    if i >= bytes.len() {
        return None;
    }
    let ch = bytes[i];
    if ch != b'`' && ch != b'~' {
        return None;
    }
    let start = i;
    while i < bytes.len() && bytes[i] == ch {
        i += 1;
    }
    let len = i - start;
    if len >= 3 { Some((ch, len)) } else { None }
}

fn is_closing_fence(line: &str, marker_char: u8, min_len: usize) -> bool {
    let bytes = line.as_bytes();
    let mut i = 0;
    while i < bytes.len() && i < 3 && (bytes[i] == b' ' || bytes[i] == b'\t') {
        i += 1;
    }
    let mut end = bytes.len();
    while end > i && (bytes[end - 1] == b' ' || bytes[end - 1] == b'\t') {
        end -= 1;
    }
    end - i >= min_len && bytes[i..end].iter().all(|&b| b == marker_char)
}

fn is_escaped(bytes: &[u8], index: usize) -> bool {
    let mut backslashes = 0usize;
    let mut i = index;
    while i > 0 && bytes[i - 1] == b'\\' {
        backslashes += 1;
        i -= 1;
    }
    backslashes % 2 == 1
}

fn find_inline_code_end(bytes: &[u8], start: usize) -> Option<usize> {
    let mut tick_len = 0usize;
    while start + tick_len < bytes.len() && bytes[start + tick_len] == b'`' {
        tick_len += 1;
    }
    if tick_len == 0 {
        return None;
    }
    let mut pos = start + tick_len;
    while pos < bytes.len() {
        if bytes[pos] == b'`' {
            let mut run = 0usize;
            while pos + run < bytes.len() && bytes[pos + run] == b'`' {
                run += 1;
            }
            if run == tick_len {
                return Some(pos + run);
            }
            pos += run;
            continue;
        }
        pos += 1;
    }
    None
}

fn extract_image_dest(inner: &str) -> Option<&str> {
    let trimmed = inner.trim();
    if trimmed.is_empty() {
        return None;
    }
    if let Some(rest) = trimmed.strip_prefix('<') {
        let close = rest.find('>')?;
        let dest = rest[..close].trim();
        return if dest.is_empty() { None } else { Some(dest) };
    }
    trimmed.split_whitespace().next()
}

fn unescape_alt(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    let mut chars = raw.chars().peekable();
    while let Some(c) = chars.next() {
        if c == '\\'
            && let Some(&next) = chars.peek()
            && matches!(next, '\\' | '[' | ']' | '(' | ')' | '!' | '*' | '_' | '`')
        {
            out.push(next);
            chars.next();
            continue;
        }
        out.push(c);
    }
    out.trim().to_owned()
}

struct ParsedImage {
    end: usize,
    alt: String,
    raw_url: String,
    attachment_id: String,
}

fn parse_markdown_image_at(line: &str, start: usize) -> Option<ParsedImage> {
    let bytes = line.as_bytes();
    if start + 1 >= bytes.len() || bytes[start] != b'!' || bytes[start + 1] != b'[' || is_escaped(bytes, start) {
        return None;
    }
    let mut alt_end = None;
    let mut i = start + 2;
    while i < bytes.len() {
        if bytes[i] == b'\\' && i + 1 < bytes.len() {
            i += 2;
            continue;
        }
        if bytes[i] == b'[' {
            return None;
        }
        if bytes[i] == b']' {
            alt_end = Some(i);
            break;
        }
        i += 1;
    }
    let alt_end = alt_end?;
    if alt_end + 1 >= bytes.len() || bytes[alt_end + 1] != b'(' {
        return None;
    }

    let mut depth = 1usize;
    let mut quote: Option<u8> = None;
    let mut close_paren = None;
    let mut j = alt_end + 2;
    while j < bytes.len() {
        let b = bytes[j];
        if b == b'\\' && j + 1 < bytes.len() {
            j += 2;
            continue;
        }
        if let Some(q) = quote {
            if b == q {
                quote = None;
            }
            j += 1;
            continue;
        }
        if b == b'"' || b == b'\'' {
            quote = Some(b);
            j += 1;
            continue;
        }
        if b == b'(' {
            depth += 1;
        } else if b == b')' {
            depth -= 1;
            if depth == 0 {
                close_paren = Some(j);
                break;
            }
        }
        j += 1;
    }
    let close_paren = close_paren?;

    let raw_url = extract_image_dest(&line[alt_end + 2..close_paren])?;
    let attachment_id = extract_attachment_id(raw_url)?;
    let alt = unescape_alt(&line[start + 2..alt_end]);
    Some(ParsedImage {
        end: close_paren + 1,
        alt,
        raw_url: raw_url.to_owned(),
        attachment_id,
    })
}

fn parse_html_attr<'a>(attrs: &'a str, target_name: &str) -> Option<&'a str> {
    let bytes = attrs.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        while i < bytes.len() && (bytes[i].is_ascii_whitespace() || bytes[i] == b'/') {
            i += 1;
        }
        let name_start = i;
        while i < bytes.len() && !bytes[i].is_ascii_whitespace() && bytes[i] != b'=' && bytes[i] != b'>' && bytes[i] != b'/' {
            i += 1;
        }
        let name = &attrs[name_start..i];
        while i < bytes.len() && bytes[i].is_ascii_whitespace() {
            i += 1;
        }
        if i < bytes.len() && bytes[i] == b'=' {
            i += 1;
            while i < bytes.len() && bytes[i].is_ascii_whitespace() {
                i += 1;
            }
            let val = if i < bytes.len() && (bytes[i] == b'"' || bytes[i] == b'\'') {
                let q = bytes[i];
                i += 1;
                let vstart = i;
                while i < bytes.len() && bytes[i] != q {
                    i += 1;
                }
                let v = &attrs[vstart..i];
                if i < bytes.len() {
                    i += 1;
                }
                v
            } else {
                let vstart = i;
                while i < bytes.len() && !bytes[i].is_ascii_whitespace() && bytes[i] != b'>' {
                    i += 1;
                }
                &attrs[vstart..i]
            };
            if name.eq_ignore_ascii_case(target_name) {
                return Some(val);
            }
        }
    }
    None
}

fn parse_html_attachment_image_at(line: &str, start: usize) -> Option<ParsedImage> {
    let bytes = line.as_bytes();
    if start + 4 >= bytes.len() || bytes[start] != b'<' || !bytes[start + 1..start + 4].eq_ignore_ascii_case(b"img") {
        return None;
    }
    let after_name = bytes[start + 4];
    if !after_name.is_ascii_whitespace() && after_name != b'/' && after_name != b'>' {
        return None;
    }
    // Scan to the closing `>` while respecting quoted attribute values (fixes `alt="a > b"`).
    let mut quote: Option<u8> = None;
    let mut close = None;
    let mut i = start + 4;
    while i < bytes.len() {
        let b = bytes[i];
        if let Some(q) = quote {
            if b == q {
                quote = None;
            }
        } else if b == b'"' || b == b'\'' {
            quote = Some(b);
        } else if b == b'>' {
            close = Some(i);
            break;
        }
        i += 1;
    }
    let close = close?;
    let attrs = &line[start + 4..close];
    let raw_url = parse_html_attr(attrs, "src")?;
    let attachment_id = extract_attachment_id(raw_url)?;
    let alt = parse_html_attr(attrs, "alt").unwrap_or("").trim().to_owned();
    Some(ParsedImage {
        end: close + 1,
        alt,
        raw_url: raw_url.to_owned(),
        attachment_id,
    })
}

enum InlinePiece<'a> {
    Text(&'a str),
    Image(VvMarkdownAttachmentImage),
}

fn split_line_attachment_images(line: &str) -> Vec<InlinePiece<'_>> {
    let bytes = line.as_bytes();
    let mut pieces = Vec::new();
    let mut cursor = 0usize;
    let mut chunk_start = 0usize;

    while cursor < bytes.len() {
        let b = bytes[cursor];
        if b == b'`' && !is_escaped(bytes, cursor) {
            if let Some(end) = find_inline_code_end(bytes, cursor) {
                cursor = end;
                continue;
            }
            while cursor < bytes.len() && bytes[cursor] == b'`' {
                cursor += 1;
            }
            continue;
        }
        if b == b'!'
            && cursor + 1 < bytes.len()
            && bytes[cursor + 1] == b'['
            && let Some(parsed) = parse_markdown_image_at(line, cursor)
        {
            if cursor > chunk_start {
                pieces.push(InlinePiece::Text(&line[chunk_start..cursor]));
            }
            pieces.push(InlinePiece::Image(VvMarkdownAttachmentImage {
                id: parsed.attachment_id.into(),
                alt: parsed.alt.into(),
                raw_url: parsed.raw_url.into(),
            }));
            cursor = parsed.end;
            chunk_start = cursor;
            continue;
        }
        if b == b'<'
            && let Some(parsed) = parse_html_attachment_image_at(line, cursor)
        {
            if cursor > chunk_start {
                pieces.push(InlinePiece::Text(&line[chunk_start..cursor]));
            }
            pieces.push(InlinePiece::Image(VvMarkdownAttachmentImage {
                id: parsed.attachment_id.into(),
                alt: parsed.alt.into(),
                raw_url: parsed.raw_url.into(),
            }));
            cursor = parsed.end;
            chunk_start = cursor;
            continue;
        }
        cursor += 1;
    }
    if bytes.len() > chunk_start {
        pieces.push(InlinePiece::Text(&line[chunk_start..]));
    }
    pieces
}

fn trim_blank_outer_lines(text: &str) -> &str {
    let mut start = 0usize;
    while let Some(nl) = text[start..].find('\n') {
        if text[start..start + nl].bytes().all(|b| b == b' ' || b == b'\t') {
            start += nl + 1;
        } else {
            break;
        }
    }
    let mut end = text.len();
    while let Some(nl) = text[start..end].rfind('\n') {
        let after = start + nl + 1;
        if text[after..end].bytes().all(|b| b == b' ' || b == b'\t') {
            end = start + nl;
        } else {
            break;
        }
    }
    &text[start..end]
}

fn append_markdown_text(out: &mut Vec<VvMarkdownSegment>, text: &str) {
    let normalized = trim_blank_outer_lines(text);
    if normalized.trim().is_empty() {
        return;
    }
    if let Some(last) = out.last_mut()
        && last.kind.as_ref() == "markdown"
        && let Some(prev) = last.text.as_ref()
    {
        let mut combined = String::with_capacity(prev.len() + 1 + normalized.len());
        combined.push_str(prev.as_ref());
        combined.push('\n');
        combined.push_str(normalized);
        last.text = Some(combined.into());
    } else {
        out.push(VvMarkdownSegment::markdown(normalized.to_owned()));
    }
}

/// Splits Markdown text into alternating `"markdown"` and `"images"` segments for inline
/// `/api/v1/attachment/<id>` images outside fenced and inline code blocks.
pub fn split_attachment_images(text: &str) -> Vec<VvMarkdownSegment> {
    if text.is_empty() {
        return Vec::new();
    }
    if !contains_attachment_prefix(text) {
        return vec![VvMarkdownSegment::markdown(text.to_owned())];
    }

    let mut out: Vec<VvMarkdownSegment> = Vec::new();
    let mut md_lines: Vec<String> = Vec::new();
    let mut fence: Option<(u8, usize)> = None;

    let flush_md = |out: &mut Vec<VvMarkdownSegment>, md_lines: &mut Vec<String>| {
        if md_lines.is_empty() {
            return;
        }
        append_markdown_text(out, &md_lines.join("\n"));
        md_lines.clear();
    };

    let push_image = |out: &mut Vec<VvMarkdownSegment>, img: VvMarkdownAttachmentImage| {
        if let Some(last) = out.last_mut()
            && last.kind.as_ref() == "images"
        {
            last.items.push(img);
        } else {
            out.push(VvMarkdownSegment::images(vec![img]));
        }
    };

    for raw_line in text.split('\n') {
        let line = raw_line.strip_suffix('\r').unwrap_or(raw_line);
        if let Some((fchar, flen)) = fence {
            md_lines.push(line.to_owned());
            if is_closing_fence(line, fchar, flen) {
                fence = None;
            }
            continue;
        }
        if let Some(open) = fence_open(line) {
            fence = Some(open);
            md_lines.push(line.to_owned());
            continue;
        }

        if !contains_attachment_prefix(line) {
            md_lines.push(line.to_owned());
            continue;
        }

        let pieces = split_line_attachment_images(line);
        if !pieces.iter().any(|p| matches!(p, InlinePiece::Image(_))) {
            md_lines.push(line.to_owned());
            continue;
        }

        let mut line_buf = String::new();
        for piece in pieces {
            match piece {
                InlinePiece::Text(t) => line_buf.push_str(t),
                InlinePiece::Image(img) => {
                    if !line_buf.trim().is_empty() {
                        md_lines.push(line_buf.trim_end().to_owned());
                    }
                    flush_md(&mut out, &mut md_lines);
                    line_buf.clear();
                    push_image(&mut out, img);
                }
            }
        }
        if !line_buf.trim().is_empty() {
            md_lines.push(line_buf.trim_start().to_owned());
        }
    }

    flush_md(&mut out, &mut md_lines);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn extracts_relative_remote_encoded_and_query_attachment_ids() {
        assert_eq!(extract_attachment_id("/api/v1/attachment/att-1").as_deref(), Some("att-1"));
        assert_eq!(
            extract_attachment_id("http://127.0.0.1:8790/api/v1/attachment/att-2?v=1#top").as_deref(),
            Some("att-2")
        );
        assert_eq!(
            extract_attachment_id("<https://example.com/api/v1/attachment/att%203>").as_deref(),
            Some("att 3")
        );
        assert_eq!(extract_attachment_id("https://example.com/other/att-1"), None);
        assert_eq!(extract_attachment_id("/api/v1/attachment/"), None);
        assert_eq!(extract_attachment_id("/api/v1/attachment/att-1/extra"), None);
    }

    #[test]
    fn splits_markdown_and_html_images_while_ignoring_code_blocks() {
        let md = [
            "Intro",
            "![Relative](/api/v1/attachment/att-rel-1)",
            "![Remote](http://127.0.0.1:8790/api/v1/attachment/att-http-2)",
            "Example `![inline](/api/v1/attachment/att-code-inline)` stays code.",
            "```md",
            "![fenced](/api/v1/attachment/att-code-fenced)",
            "```",
            "After",
        ]
        .join("\n");

        let segs = split_attachment_images(&md);
        let ids: Vec<&str> = segs
            .iter()
            .filter(|s| s.kind.as_ref() == "images")
            .flat_map(|s| s.items.iter().map(|i| i.id.as_ref()))
            .collect();
        assert_eq!(ids, vec!["att-rel-1", "att-http-2"]);
        assert_eq!(segs.len(), 3);
        assert_eq!(segs[0].kind.as_ref(), "markdown");
        assert_eq!(segs[1].kind.as_ref(), "images");
        assert_eq!(segs[2].kind.as_ref(), "markdown");
    }

    #[test]
    fn regression_md_c1_escaped_backtick_does_not_swallow_image() {
        let md = r"Escaped \` ![Shot](/api/v1/attachment/att-esc-1) \` end";
        let segs = split_attachment_images(md);
        let ids: Vec<&str> = segs
            .iter()
            .filter(|s| s.kind.as_ref() == "images")
            .flat_map(|s| s.items.iter().map(|i| i.id.as_ref()))
            .collect();
        assert_eq!(ids, vec!["att-esc-1"]);
    }

    #[test]
    fn regression_md_c2_html_img_with_gt_in_quoted_attr() {
        let md = r#"<img alt="a > b" src="/api/v1/attachment/att-html-1" />"#;
        let segs = split_attachment_images(md);
        assert_eq!(segs.len(), 1);
        assert_eq!(segs[0].kind.as_ref(), "images");
        assert_eq!(segs[0].items.len(), 1);
        assert_eq!(segs[0].items[0].id.as_ref(), "att-html-1");
        assert_eq!(segs[0].items[0].alt.as_ref(), "a > b");
    }

    #[test]
    fn handles_unicode_and_unclosed_delimiters_without_panicking() {
        let tricky = "中文 ![未闭合(/api/v1/attachment/a1 `unclosed <img src=\"/api/v1/attachment/a2";
        let segs = split_attachment_images(tricky);
        assert_eq!(segs.len(), 1);
        assert_eq!(segs[0].kind.as_ref(), "markdown");
    }
}

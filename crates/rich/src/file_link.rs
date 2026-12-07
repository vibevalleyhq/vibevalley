//! Rich hover preview cards for `file://` links inside [`crate::VvMarkdown`].
//!
//! Handles both explicit Markdown links (`[shot.png](file:///path/to/shot.png)`) via an AST rewrite
//! pass in [`rewrite_document_file_links`] and bare `file:///...` URLs via [`PATTERN_FILE_URL`].
//! Disk inspection (header-only image dimension probe or bounded text snippet) runs lazily on the
//! first hover so rendering long chat histories performs zero eager filesystem I/O.

use std::collections::BTreeMap;
use std::fs::{self, File};
use std::io::Read;
use std::path::{Path, PathBuf};

use nsh_base::text_view::{Block, CustomNode, Document, Inline};
use nsh_base::{TooltipEvent, tooltip};
use nsh_core::BoxShadow;
use nsh_core::element::ImageSrc;
use nsh_core::keymap::Modifiers;
use nsh_core::prelude::*;
use percent_encoding::percent_decode_str;

use crate::markdown_base::{CustomNodeKind, read_local_image_dimensions};
use v_component::theme::{AdaptiveUi, CODE_FONT_MONO, UiPalette};

/// Pattern matching bare `file://...` URLs outside Markdown links and code spans.
pub const PATTERN_FILE_URL: &str = r#"file://[^\s<>"'`]+"#;

const MAX_PREVIEW_W: f32 = 288.0;
const MAX_PREVIEW_H: f32 = 184.0;
const MIN_PREVIEW_W: f32 = 72.0;
const MIN_PREVIEW_H: f32 = 72.0;
const MAX_SNIPPET_READ_BYTES: u64 = 65_536;
const MAX_SNIPPET_LINES: usize = 8;
const MAX_SNIPPET_CHARS_PER_LINE: usize = 68;
const MAX_DIR_ENTRIES_COUNT: usize = 100;

/// Broad media/content category for a local `file://` link.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FilePreviewKind {
    Image,
    Code,
    Audio,
    Video,
    Document,
    Other,
}

impl FilePreviewKind {
    pub fn from_extension(ext: &str) -> Self {
        match ext.to_ascii_lowercase().as_str() {
            "png" | "jpg" | "jpeg" | "webp" | "gif" | "bmp" | "ico" | "avif" | "tif" | "tiff" => Self::Image,
            "rs" | "ts" | "tsx" | "js" | "jsx" | "mjs" | "cjs" | "py" | "go" | "swift" | "c" | "h" | "cc" | "cpp" | "hpp" | "java" | "kt" | "rb" | "sh"
            | "bash" | "zsh" | "fish" | "sql" | "css" | "scss" | "html" | "htm" | "xml" | "svg" | "json" | "jsonc" | "jsonl" | "toml" | "yaml" | "yml"
            | "md" | "mdx" | "txt" | "log" | "diff" | "patch" | "just" | "wgsl" | "glsl" | "ini" | "cfg" | "conf" | "env" => Self::Code,
            "mp3" | "wav" | "m4a" | "ogg" | "flac" | "aac" | "aiff" => Self::Audio,
            "mp4" | "mov" | "webm" | "mkv" | "avi" | "m4v" => Self::Video,
            "pdf" => Self::Document,
            _ => Self::Other,
        }
    }

    pub const fn badge_label(self) -> &'static str {
        match self {
            Self::Image => "IMG",
            Self::Code => "CODE",
            Self::Audio => "AUDIO",
            Self::Video => "VIDEO",
            Self::Document => "PDF",
            Self::Other => "FILE",
        }
    }
}

/// Decoded local `file://` URL with optional line anchor (`:42`, `#L10-L20`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ParsedFileUrl {
    pub raw_url: String,
    pub path: PathBuf,
    pub line_start: Option<u32>,
    pub line_end: Option<u32>,
    pub kind: FilePreviewKind,
}

impl ParsedFileUrl {
    pub fn file_name(&self) -> String {
        self.path
            .file_name()
            .and_then(|n| n.to_str())
            .filter(|s| !s.is_empty())
            .map(str::to_owned)
            .unwrap_or_else(|| self.path.to_string_lossy().into_owned())
    }

    pub fn line_badge(&self) -> Option<String> {
        match (self.line_start, self.line_end) {
            (Some(s), Some(e)) if e > s => Some(format!("L{s}–{e}")),
            (Some(s), _) => Some(format!("L{s}")),
            (None, _) => None,
        }
    }

    pub fn short_dir(&self) -> String {
        let Some(parent) = self.path.parent() else {
            return String::new();
        };
        let full = parent.to_string_lossy();
        let shortened = if let Some(home) = std::env::var_os("HOME").and_then(|h| h.into_string().ok())
            && !home.is_empty()
            && let Some(rest) = full.strip_prefix(&home)
        {
            if rest.is_empty() { "~".to_owned() } else { format!("~{rest}") }
        } else {
            full.into_owned()
        };
        truncate_middle(&shortened, 46)
    }

    pub fn default_inline_label(&self) -> String {
        let name = self.file_name();
        match self.line_badge() {
            Some(lines) => format!("{name} ({lines})"),
            None => name,
        }
    }
}

/// Result of lazily inspecting a local path when hovered.
#[derive(Debug, Clone, PartialEq)]
pub enum FileHoverSnapshot {
    Image { uri: String, natural: Option<(f32, f32)>, bytes: u64 },
    TextSnippet { lines: Vec<(u32, String, bool)>, bytes: u64, ext: String },
    Directory { entries: usize, capped: bool },
    File { bytes: u64, kind: FilePreviewKind, ext: String },
    Missing,
}

/// Splits trailing sentence punctuation off a bare `file://...` URL match.
pub fn split_trailing_url_punct(raw: &str) -> (&str, &str) {
    let mut end = raw.len();
    while end > "file://".len() {
        let Some(ch) = raw[..end].chars().next_back() else {
            break;
        };
        let is_trailing = matches!(
            ch,
            '.' | ',' | ';' | ':' | '!' | '?' | ')' | ']' | '}' | '。' | '，' | '；' | '！' | '？' | '）' | '》' | '」'
        );
        if !is_trailing {
            break;
        }
        // Keep balanced closing parens/brackets when the URL itself contains the opening one.
        if (ch == ')' && raw[..end].matches('(').count() >= raw[..end].matches(')').count())
            || (ch == ']' && raw[..end].matches('[').count() >= raw[..end].matches(']').count())
        {
            break;
        }
        end -= ch.len_utf8();
    }
    (&raw[..end], &raw[end..])
}

/// Parses a `file:///path/to/file.png` (or `file://localhost/...` with `:line` / `#L10-L20`).
pub fn parse_file_url(url: &str) -> Option<ParsedFileUrl> {
    let trimmed = url.trim();
    if trimmed.len() <= "file://".len() || !trimmed[..7].eq_ignore_ascii_case("file://") {
        return None;
    }
    let after_scheme = &trimmed["file://".len()..];
    let after_host = if after_scheme.len() >= "localhost/".len() && after_scheme[..10].eq_ignore_ascii_case("localhost/") {
        &after_scheme["localhost".len()..]
    } else {
        after_scheme
    };

    // Strip query params if any, then parse `#L...` fragment or `:line[:col]` suffix.
    let (before_frag, frag) = match after_host.split_once('#') {
        Some((p, f)) => (p, Some(f)),
        None => (after_host, None),
    };
    let before_query = before_frag.split_once('?').map_or(before_frag, |(p, _)| p);

    let (raw_path, mut line_start, mut line_end) = strip_colon_line_suffix(before_query);
    if let Some(fragment) = frag
        && let Some((ls, le)) = parse_hash_line_range(fragment)
    {
        line_start = Some(ls);
        line_end = le;
    }

    let decoded = percent_decode_str(raw_path).decode_utf8_lossy().into_owned();
    let path = PathBuf::from(&decoded);
    if !path.is_absolute() {
        return None;
    }

    let ext = path.extension().and_then(|e| e.to_str()).unwrap_or("");
    let kind = FilePreviewKind::from_extension(ext);

    Some(ParsedFileUrl {
        raw_url: trimmed.to_owned(),
        path,
        line_start,
        line_end,
        kind,
    })
}

fn parse_hash_line_range(frag: &str) -> Option<(u32, Option<u32>)> {
    let f = frag.trim();
    let rest = f.strip_prefix('L').or_else(|| f.strip_prefix('l'))?;
    if let Some((a, b)) = rest.split_once('-') {
        let start = parse_leading_u32(a)?;
        let b_clean = b.strip_prefix('L').or_else(|| b.strip_prefix('l')).unwrap_or(b);
        let end = parse_leading_u32(b_clean);
        Some((start, end.filter(|&e| e >= start)))
    } else {
        let start = parse_leading_u32(rest)?;
        Some((start, None))
    }
}

fn parse_leading_u32(s: &str) -> Option<u32> {
    let digits: String = s.chars().take_while(|c| c.is_ascii_digit()).collect();
    if digits.is_empty() { None } else { digits.parse::<u32>().ok() }
}

fn strip_colon_line_suffix(raw: &str) -> (&str, Option<u32>, Option<u32>) {
    let Some((prefix, last)) = raw.rsplit_once(':') else {
        return (raw, None, None);
    };
    let Ok(n1) = last.parse::<u32>() else {
        return (raw, None, None);
    };
    if n1 == 0 {
        return (raw, None, None);
    }
    if let Some((prefix2, prev)) = prefix.rsplit_once(':')
        && let Ok(n0) = prev.parse::<u32>()
        && n0 > 0
    {
        return (prefix2, Some(n0), None);
    }
    (prefix, Some(n1), None)
}

/// Walks a parsed `nsh_base` Markdown [`Document`] and rewrites `Inline::Link` nodes pointing to
/// local `file://` URLs (without embedded images) into [`CustomNodeKind::FileLink`] nodes so
/// [`crate::VvMarkdown`] attaches rich hover preview cards while keeping click behavior intact.
pub fn rewrite_document_file_links(doc: &mut Document) {
    rewrite_blocks(&mut doc.blocks);
    for footnote in &mut doc.footnotes {
        rewrite_blocks(&mut footnote.children);
    }
}

fn rewrite_blocks(blocks: &mut [Block]) {
    for block in blocks {
        match block {
            Block::Paragraph { content } | Block::Heading { content, .. } => rewrite_inlines(content),
            Block::Blockquote { children, .. } => rewrite_blocks(children),
            Block::List { items, .. } => {
                for item in items {
                    rewrite_blocks(&mut item.children);
                }
            }
            Block::Table(table) => {
                for cell in &mut table.head {
                    rewrite_inlines(&mut cell.content);
                }
                for row in &mut table.rows {
                    for cell in row {
                        rewrite_inlines(&mut cell.content);
                    }
                }
            }
            Block::Details { summary, children, .. } => {
                rewrite_inlines(summary);
                rewrite_blocks(children);
            }
            Block::Custom(node) => {
                rewrite_blocks(&mut node.children);
                rewrite_inlines(&mut node.content);
            }
            Block::CodeBlock(_) | Block::Math { .. } | Block::Rule | _ => {}
        }
    }
}

fn rewrite_inlines(inlines: &mut [Inline]) {
    for inline in inlines {
        match inline {
            Inline::Link { url, title, content } => {
                if !inlines_contain_image(content) && parse_file_url(url).is_some() {
                    let label = extract_inline_plain_text(content);
                    let mut attrs = BTreeMap::new();
                    attrs.insert("url".to_owned(), url.clone());
                    if let Some(t) = title.as_ref().filter(|t| !t.trim().is_empty()) {
                        attrs.insert("title".to_owned(), t.clone());
                    }
                    let mut node = CustomNode::new(CustomNodeKind::FileLink.as_name());
                    node.text = label;
                    node.attributes = attrs;
                    *inline = Inline::Custom(node);
                } else {
                    rewrite_inlines(content);
                }
            }
            Inline::Strong { content }
            | Inline::Emphasis { content }
            | Inline::Strikethrough { content }
            | Inline::Underline { content }
            | Inline::Highlight { content, .. }
            | Inline::TextStyle { content, .. }
            | Inline::Superscript { content }
            | Inline::Small { content }
            | Inline::Subscript { content } => rewrite_inlines(content),
            Inline::Custom(node) => {
                rewrite_blocks(&mut node.children);
                rewrite_inlines(&mut node.content);
            }
            _ => {}
        }
    }
}

fn inlines_contain_image(inlines: &[Inline]) -> bool {
    inlines.iter().any(|inline| match inline {
        Inline::Image(_) => true,
        Inline::Strong { content }
        | Inline::Emphasis { content }
        | Inline::Strikethrough { content }
        | Inline::Underline { content }
        | Inline::Highlight { content, .. }
        | Inline::TextStyle { content, .. }
        | Inline::Superscript { content }
        | Inline::Small { content }
        | Inline::Subscript { content }
        | Inline::Link { content, .. } => inlines_contain_image(content),
        _ => false,
    })
}

fn extract_inline_plain_text(inlines: &[Inline]) -> String {
    let mut out = String::new();
    for inline in inlines {
        match inline {
            Inline::Text { text } | Inline::Keyboard { text } => out.push_str(text),
            Inline::Code { code } => out.push_str(code),
            Inline::Strong { content }
            | Inline::Emphasis { content }
            | Inline::Strikethrough { content }
            | Inline::Underline { content }
            | Inline::Highlight { content, .. }
            | Inline::TextStyle { content, .. }
            | Inline::Superscript { content }
            | Inline::Small { content }
            | Inline::Subscript { content }
            | Inline::Link { content, .. } => out.push_str(&extract_inline_plain_text(content)),
            Inline::Custom(node) => {
                if !node.text.is_empty() {
                    out.push_str(&node.text);
                } else {
                    out.push_str(&extract_inline_plain_text(&node.content));
                }
            }
            _ => {}
        }
    }
    out
}

/// Lazily inspects the local target of `parsed` for hover preview rendering.
pub fn inspect_file_preview(parsed: &ParsedFileUrl) -> FileHoverSnapshot {
    let Ok(meta) = fs::metadata(&parsed.path) else {
        return FileHoverSnapshot::Missing;
    };

    if meta.is_dir() {
        let mut entries = 0usize;
        let mut capped = false;
        if let Ok(rd) = fs::read_dir(&parsed.path) {
            for entry in rd.flatten() {
                let _ = entry;
                entries += 1;
                if entries >= MAX_DIR_ENTRIES_COUNT {
                    capped = true;
                    break;
                }
            }
        }
        return FileHoverSnapshot::Directory { entries, capped };
    }

    let bytes = meta.len();
    let ext = parsed.path.extension().and_then(|e| e.to_str()).unwrap_or("").to_ascii_lowercase();

    match parsed.kind {
        FilePreviewKind::Image => {
            let natural = read_local_image_dimensions(&parsed.path);
            let uri = parsed.path.to_string_lossy().into_owned();
            FileHoverSnapshot::Image { uri, natural, bytes }
        }
        FilePreviewKind::Code => match read_text_snippet(&parsed.path, parsed.line_start, parsed.line_end) {
            Some(lines) if !lines.is_empty() => FileHoverSnapshot::TextSnippet { lines, bytes, ext },
            _ => FileHoverSnapshot::File { bytes, kind: parsed.kind, ext },
        },
        kind => FileHoverSnapshot::File { bytes, kind, ext },
    }
}

fn read_text_snippet(path: &Path, line_start: Option<u32>, line_end: Option<u32>) -> Option<Vec<(u32, String, bool)>> {
    let file = File::open(path).ok()?;
    let mut buf = Vec::new();
    file.take(MAX_SNIPPET_READ_BYTES).read_to_end(&mut buf).ok()?;
    if buf.contains(&0) {
        return None;
    }
    let text = std::str::from_utf8(&buf).ok()?;
    let all_lines: Vec<&str> = text.lines().collect();
    if all_lines.is_empty() {
        return None;
    }

    let target_start = line_start.unwrap_or(1).max(1) as usize;
    let target_end = line_end.unwrap_or(line_start.unwrap_or(0)) as usize;
    let start_idx = if line_start.is_some() {
        target_start.saturating_sub(2).min(all_lines.len().saturating_sub(1))
    } else {
        0
    };
    let end_idx = (start_idx + MAX_SNIPPET_LINES).min(all_lines.len());

    let mut out = Vec::with_capacity(end_idx.saturating_sub(start_idx));
    for (offset, raw_line) in all_lines[start_idx..end_idx].iter().enumerate() {
        let line_no = (start_idx + offset + 1) as u32;
        let highlighted = line_start.is_some() && (line_no as usize) >= target_start && (line_no as usize) <= target_end.max(target_start);
        out.push((line_no, truncate_line(raw_line, MAX_SNIPPET_CHARS_PER_LINE), highlighted));
    }
    Some(out)
}

/// Computes preview box `(width, height)` in points fitting within the hover card without upscaling.
pub fn clamp_preview_size(natural: Option<(f32, f32)>) -> (f32, f32) {
    let Some((nw, nh)) = natural.filter(|&(w, h)| w > 0.0 && h > 0.0) else {
        return (240.0, 144.0);
    };
    let scale = (MAX_PREVIEW_W / nw).min(MAX_PREVIEW_H / nh).min(1.0);
    let w = (nw * scale).clamp(MIN_PREVIEW_W.min(nw), MAX_PREVIEW_W);
    let h = (nh * scale).clamp(MIN_PREVIEW_H.min(nh), MAX_PREVIEW_H);
    (w.round(), h.round())
}

/// Formats byte sizes cleanly (`420 B`, `42.5 KB`, `1.8 MB`).
pub fn format_bytes(bytes: u64) -> String {
    if bytes < 1024 {
        format!("{bytes} B")
    } else if bytes < 1024 * 1024 {
        format!("{:.1} KB", bytes as f64 / 1024.0)
    } else {
        format!("{:.1} MB", bytes as f64 / (1024.0 * 1024.0))
    }
}

fn truncate_line(line: &str, max_chars: usize) -> String {
    let expanded = line.replace('\t', "  ");
    if expanded.chars().count() <= max_chars {
        return expanded;
    }
    let cut: String = expanded.chars().take(max_chars.saturating_sub(1)).collect();
    format!("{cut}…")
}

fn truncate_middle(s: &str, max_chars: usize) -> String {
    let total = s.chars().count();
    if total <= max_chars || max_chars < 6 {
        return s.to_owned();
    }
    let keep_head = (max_chars - 1) / 3;
    let keep_tail = max_chars - 1 - keep_head;
    let head: String = s.chars().take(keep_head).collect();
    let tail: String = s.chars().skip(total - keep_tail).collect();
    format!("{head}…{tail}")
}

/// Renders an inline `file://` link (`[label](file://...)` or bare `file://...`) with a lazy
/// elevated GPUI hover preview card (image thumbnail, code snippet, or file metadata).
pub(crate) fn render_file_link_node<Open>(node: &CustomNode, on_open_url: Open) -> AnyElement
where
    Open: Fn(SharedString, Modifiers) + Copy + 'static,
{
    let raw_attr_url = node.attributes.get("url").map(String::as_str);
    let (clean_url, trailing_punct, explicit_label) = match raw_attr_url {
        Some(url) => (url, "", Some(node.text.as_str()).filter(|s| !s.trim().is_empty())),
        None => {
            let (u, punct) = split_trailing_url_punct(&node.text);
            (u, punct, None)
        }
    };

    let Some(parsed) = parse_file_url(clean_url) else {
        return text(node.text.clone()).into_element();
    };

    let display_label = explicit_label
        .filter(|lbl| !lbl.starts_with("file://"))
        .map(str::to_owned)
        .unwrap_or_else(|| parsed.default_inline_label());

    let hover_snapshot: Signal<Option<FileHoverSnapshot>> = signal(None);
    let parsed_for_inspect = parsed.clone();
    let parsed_for_card = parsed.clone();
    let url_shared = SharedString::from(parsed.raw_url.clone());

    let card = tooltip()
        .delay(200.0)
        .placement(Placement::Top)
        .offset(px(8.0))
        .margin(px(10.0))
        .on_open_change(move |ev: &TooltipEvent| {
            if matches!(ev, TooltipEvent::OpenChange(true, _)) && hover_snapshot.with_untracked(Option::is_none) {
                hover_snapshot.set(Some(inspect_file_preview(&parsed_for_inspect)));
            }
        })
        .child(dynamic(move || {
            let Some(snap) = hover_snapshot.get() else {
                return view().into_element();
            };
            render_hover_card(&parsed_for_card, &snap)
        }));

    let link_el = text(display_label)
        .test_id("vv-file-link")
        .role(AccessibilityRole::Link)
        .text_color(AdaptiveUi::INK)
        .underline()
        .text_decoration_color(move || UiPalette::for_mode(dark()).ink.opacity(0.45))
        .rounded(px(3.0))
        .px(px(1.5))
        .cursor_pointer()
        .hover(|s| s.bg(AdaptiveUi::HOVER))
        .tooltip(card)
        .on_press(move |ev: &PressEvent| {
            on_open_url(url_shared.clone(), ev.modifiers);
        });

    if trailing_punct.is_empty() {
        link_el.into_element()
    } else {
        text("").child(link_el).child(trailing_punct.to_owned()).into_element()
    }
}

fn render_hover_card(parsed: &ParsedFileUrl, snapshot: &FileHoverSnapshot) -> AnyElement {
    let card_shadow = BoxShadow {
        offset_x: px(0.0),
        offset_y: px(6.0),
        blur: px(16.0),
        spread: px(0.0),
        color: rgba(0x1c19_1726).into(),
        inset: false,
    };
    let mut card = view()
        .test_id("vv-file-hover-card")
        .flex_col()
        .gap(px(6.0))
        .p(px(8.0))
        .max_w(px(312.0))
        .rounded(px(10.0))
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::PAGE)
        .shadow([card_shadow]);

    let file_name = parsed.file_name();
    let short_dir = parsed.short_dir();

    match snapshot {
        FileHoverSnapshot::Image { uri, natural, bytes } => {
            let (pw, ph) = clamp_preview_size(*natural);
            let mut src = ImageSrc::from(uri.clone());
            if let Some((nw, nh)) = *natural {
                src = src.size(Size::new(px(nw), px(nh)));
            }
            let thumb = view()
                .test_id("vv-file-hover-image")
                .w(px(pw))
                .h(px(ph))
                .rounded(px(6.0))
                .overflow_hidden()
                .border_1()
                .border_color(AdaptiveUi::LINE)
                .bg(AdaptiveUi::SIDE)
                .items_center()
                .justify_center()
                .child(image(src).object_fit(ResizeMode::Contain).w(px(pw)).h(px(ph)));

            let meta_text = match natural {
                Some((nw, nh)) => format!("{}×{} · {}", *nw as u32, *nh as u32, format_bytes(*bytes)),
                None => format_bytes(*bytes),
            };
            card = card.child(thumb).child(render_card_header(&file_name, "IMG", Some(meta_text)));
        }
        FileHoverSnapshot::TextSnippet { lines, bytes, ext } => {
            let badge = if ext.is_empty() { "TEXT".to_owned() } else { ext.to_ascii_uppercase() };
            let meta = match parsed.line_badge() {
                Some(lb) => format!("{lb} · {}", format_bytes(*bytes)),
                None => format_bytes(*bytes),
            };
            let mut code_box = view()
                .test_id("vv-file-hover-snippet")
                .flex_col()
                .gap(px(1.5))
                .px(px(8.0))
                .py(px(6.0))
                .rounded(px(6.0))
                .border_1()
                .border_color(AdaptiveUi::LINE)
                .bg(AdaptiveUi::CODE_SURFACE);

            for (line_no, content, highlighted) in lines {
                let mut row = view().flex_row().items_center().gap(px(8.0)).rounded(px(3.0)).px(px(3.0));
                if *highlighted {
                    row = row.bg(AdaptiveUi::HOVER);
                }
                row = row
                    .child(
                        text(format!("{line_no:>3}"))
                            .font_family(CODE_FONT_MONO)
                            .text_size(px(10.5))
                            .line_height(px(15.0))
                            .text_color(AdaptiveUi::FAINT)
                            .tabular_nums(),
                    )
                    .child(
                        text(content.clone())
                            .font_family(CODE_FONT_MONO)
                            .text_size(px(11.0))
                            .line_height(px(15.0))
                            .text_color(AdaptiveUi::INK),
                    );
                code_box = code_box.child(row);
            }
            card = card.child(render_card_header(&file_name, &badge, Some(meta))).child(code_box);
        }
        FileHoverSnapshot::Directory { entries, capped } => {
            let count = if *capped {
                format!("{entries}+ items")
            } else if *entries == 1 {
                "1 item".to_owned()
            } else {
                format!("{entries} items")
            };
            card = card.child(render_card_header(&file_name, "DIR", Some(count)));
        }
        FileHoverSnapshot::File { bytes, kind, ext } => {
            let badge = if ext.is_empty() {
                kind.badge_label().to_owned()
            } else {
                ext.to_ascii_uppercase()
            };
            card = card.child(render_card_header(&file_name, &badge, Some(format_bytes(*bytes))));
        }
        FileHoverSnapshot::Missing => {
            card = card.child(render_card_header(&file_name, "MISSING", None));
        }
    }

    if !short_dir.is_empty() {
        card = card.child(
            text(short_dir)
                .font_family(CODE_FONT_MONO)
                .text_size(px(10.5))
                .line_height(px(14.0))
                .text_color(AdaptiveUi::FAINT),
        );
    }

    card.into_element()
}

fn render_card_header(file_name: &str, badge: &str, meta: Option<String>) -> AnyElement {
    let mut row = view().flex_row().items_center().justify_between().gap(px(8.0));
    let left = view()
        .flex_row()
        .items_center()
        .gap(px(6.0))
        .min_w(px(0.0))
        .child(
            view()
                .rounded(px(4.0))
                .bg(AdaptiveUi::SIDE)
                .border_1()
                .border_color(AdaptiveUi::LINE)
                .px(px(4.5))
                .py(px(1.0))
                .child(
                    text(badge.to_owned())
                        .font_family(CODE_FONT_MONO)
                        .text_size(px(9.5))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(AdaptiveUi::MUTED),
                ),
        )
        .child(
            text(truncate_middle(file_name, 26))
                .text_size(px(12.0))
                .font_weight(FontWeight::MEDIUM)
                .text_color(AdaptiveUi::INK),
        );
    row = row.child(left);
    if let Some(m) = meta {
        row = row.child(text(m).text_size(px(11.0)).text_color(AdaptiveUi::MUTED).tabular_nums());
    }
    row.into_element()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_file_urls_with_percent_encoding_and_line_anchors() {
        let img = parse_file_url("file:///Users/demo/my%20shot.png").expect("parse image url");
        assert_eq!(img.path, PathBuf::from("/Users/demo/my shot.png"));
        assert_eq!(img.kind, FilePreviewKind::Image);
        assert_eq!(img.file_name(), "my shot.png");
        assert_eq!(img.line_start, None);

        let code = parse_file_url("file:///Users/demo/src/lib.rs#L12-L24").expect("parse hash range");
        assert_eq!(code.path, PathBuf::from("/Users/demo/src/lib.rs"));
        assert_eq!(code.kind, FilePreviewKind::Code);
        assert_eq!(code.line_start, Some(12));
        assert_eq!(code.line_end, Some(24));
        assert_eq!(code.line_badge().as_deref(), Some("L12–24"));

        let colon = parse_file_url("file://localhost/tmp/app.ts:42:7").expect("parse colon line");
        assert_eq!(colon.path, PathBuf::from("/tmp/app.ts"));
        assert_eq!(colon.line_start, Some(42));
        assert_eq!(colon.line_end, None);

        assert!(parse_file_url("https://example.com/a.png").is_none());
        assert!(parse_file_url("file://relative/path.png").is_none());
    }

    #[test]
    fn splits_trailing_punctuation_cleanly_from_bare_urls() {
        assert_eq!(split_trailing_url_punct("file:///tmp/preview.png。"), ("file:///tmp/preview.png", "。"));
        assert_eq!(split_trailing_url_punct("file:///tmp/a(1).png,"), ("file:///tmp/a(1).png", ","));
    }

    #[test]
    fn clamps_preview_dimensions_without_upscaling() {
        assert_eq!(clamp_preview_size(Some((960.0, 540.0))), (288.0, 162.0));
        assert_eq!(clamp_preview_size(Some((540.0, 960.0))), (104.0, 184.0));
        assert_eq!(clamp_preview_size(Some((120.0, 80.0))), (120.0, 80.0));
    }

    #[test]
    fn inspects_real_temp_text_file_around_line_range() {
        let dir = std::env::temp_dir().join(format!("vv-file-link-test-{}", std::process::id()));
        let _ = fs::create_dir_all(&dir);
        let file = dir.join("demo.rs");
        fs::write(&file, "line1\nline2\nline3\nline4\nline5\n").expect("write temp file");

        let url = format!("file://{}#L3-L4", file.display());
        let parsed = parse_file_url(&url).expect("parse temp url");
        let snap = inspect_file_preview(&parsed);
        match snap {
            FileHoverSnapshot::TextSnippet { lines, ext, .. } => {
                assert_eq!(ext, "rs");
                assert!(lines.iter().any(|(n, txt, hi)| *n == 3 && txt == "line3" && *hi));
                assert!(lines.iter().any(|(n, txt, hi)| *n == 4 && txt == "line4" && *hi));
                assert!(lines.iter().any(|(n, txt, hi)| *n == 2 && txt == "line2" && !*hi));
            }
            other => panic!("expected TextSnippet, got {other:?}"),
        }

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn rewrites_markdown_and_bare_file_urls_while_preserving_streaming_safety_and_image_links() {
        let opts = crate::markdown_base::vv_markdown_options(true);
        let exts = crate::markdown_base::vv_markdown_extensions(true);
        assert!(crate::markdown_base::is_incremental_streaming_safe(&opts, &exts));

        let md = "See [shot.png](file:///tmp/shot.png) and bare file:///tmp/notes.rs#L10-L20。Also `file:///tmp/code.png` stays code and [![thumb](/tmp/a.png)](file:///tmp/a.png) stays link.";
        let doc = crate::markdown_base::parse_vv_markdown(md, true, false);
        let Block::Paragraph { content } = &doc.blocks[0] else {
            panic!("expected paragraph block");
        };

        let file_nodes: Vec<&CustomNode> = content
            .iter()
            .filter_map(|i| match i {
                Inline::Custom(n) if n.name == CustomNodeKind::FileLink.as_name() => Some(n),
                _ => None,
            })
            .collect();
        assert_eq!(file_nodes.len(), 2, "expected explicit markdown file link + bare file URL: {content:?}");
        assert_eq!(file_nodes[0].attributes.get("url").map(String::as_str), Some("file:///tmp/shot.png"));
        assert_eq!(file_nodes[0].text, "shot.png");
        assert!(file_nodes[1].text.starts_with("file:///tmp/notes.rs#L10-L20"));

        assert!(content.iter().any(|i| matches!(i, Inline::Code { code } if code == "file:///tmp/code.png")));
        assert!(content.iter().any(|i| matches!(i, Inline::Link { url, .. } if url == "file:///tmp/a.png")));
    }
}

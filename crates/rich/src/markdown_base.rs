//! Lower-layer base Markdown parsing, image resolution, typography, and rendering without `VvGenUi`.
//!
//! Kept strictly below `genui` and `markdown` so `genui` can embed Markdown blocks via
//! [`vv_base_markdown`] without a mutual module cycle or unbounded `markdown -> genui -> markdown`
//! recursion, while top-level [`crate::markdown::VvMarkdown`] layers `CustomNodeKind::GenUi` on top.

use std::cell::RefCell;
use std::collections::HashSet;
use std::fs::File;
use std::io::Read;
use std::num::NonZeroUsize;
use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};

use nsh_base::text_view::{
    CodeBlock, CustomNode, Document, Image as TextViewImage, ImageLength, MarkdownExtension, MarkdownOptions, Parser, TextViewClasses, TextViewLinkPressEvent,
    TextViewLinks, TextViewMath, TextViewStyles, TextViewTaskPressEvent, text_view,
};
use nsh_core::element::{ImageSrc, image_size};
use nsh_core::keymap::Modifiers;
use nsh_core::prelude::*;
use v_cache::hash_str;

use crate::file_link::{PATTERN_FILE_URL, render_file_link_node, rewrite_document_file_links};
pub use crate::markdown_ext::{PATTERN_NOTE, VvMarkdownSize};
use crate::markdown_ext::{build_vv_text_view_parts, parse_note_node_attrs, render_issue_chip, render_note_pill};
use crate::stream_doc::{LIVE_FENCE_NODE_NAME, StreamDocEngine};
use v_cache::ByteWeightedLruCache;
use v_component::canvas::vv_canvas;
use v_component::chart::vv_chart;
pub(crate) use v_component::code_block::VvCodeCopyEvent;
use v_component::code_block::vv_code_block;
pub(crate) use v_component::diagram::VvDiagramPressEvent;
use v_component::diagram::vv_diagram;
use v_component::math::render_math_element;
use v_component::theme::{AdaptiveUi, CODE_FONT_MONO};
use v_markdown::{AdaptiveStreamPacer, repair_partial_json};

/// Pattern for `#12` issue references outside code and links.
///
/// Rust's `regex` has no lookbehind, so group `"1"` captures the optional leading boundary
/// (rendered as plain text) and group `"2"` captures the issue number.
pub const PATTERN_ISSUE: &str = r"(^|[\s(（，。,])#(\d+)\b";
/// Pattern for `@mention` tokens outside code and links (enabled when `mentions = true`).
/// A canonical participant (`@agent:laozhou`, `@user:alice`) keeps its prefix, as the server reads it.
pub const PATTERN_MENTION: &str = r"(^|[\s(（，。,])@((?:agent:|user:|session:)?[\p{L}\p{N}_-]+)";

/// Single source of truth for rich fenced-block languages recognized in channel Markdown.
pub const CHANNEL_MARKDOWN_BLOCK_LANGUAGES: &[&str] = &["mermaid", "canvas", "chart", "genui", "widget", "kpi", "callout"];

/// Closed set of custom Markdown nodes emitted by [`vv_markdown_extensions`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum CustomNodeKind {
    Issue,
    Mention,
    Note,
    FileLink,
    Mermaid,
    Canvas,
    Chart,
    GenUi,
    Widget,
    Kpi,
    Callout,
}

impl CustomNodeKind {
    /// Extension identifier registered on `MarkdownExtension::name`.
    pub const fn as_name(self) -> &'static str {
        match self {
            Self::Issue => "vv_issue",
            Self::Mention => "vv_mention",
            Self::Note => "vv_note",
            Self::FileLink => "vv_file_link",
            Self::Mermaid => "vv_mermaid",
            Self::Canvas => "vv_canvas",
            Self::Chart => "vv_chart",
            Self::GenUi => "vv_genui",
            Self::Widget => "vv_widget",
            Self::Kpi => "vv_kpi",
            Self::Callout => "vv_callout",
        }
    }

    /// Decodes a `CustomNode.name` string into the closed [`CustomNodeKind`] enum.
    pub fn parse(name: &str) -> Option<Self> {
        match name {
            "vv_issue" => Some(Self::Issue),
            "vv_mention" => Some(Self::Mention),
            "vv_note" => Some(Self::Note),
            "vv_file_link" => Some(Self::FileLink),
            "vv_mermaid" => Some(Self::Mermaid),
            "vv_canvas" => Some(Self::Canvas),
            "vv_chart" => Some(Self::Chart),
            "vv_genui" => Some(Self::GenUi),
            "vv_widget" => Some(Self::Widget),
            "vv_kpi" => Some(Self::Kpi),
            "vv_callout" => Some(Self::Callout),
            _ => None,
        }
    }
}

/// Resolved destination of a Markdown image reference (`![alt](src)` or `<img src="...">`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ResolvedMarkdownImage {
    /// Remote HTTP(S) URL, inline `data:` URI, or bundled `asset:/` URI.
    Remote { uri: String },
    /// Verified readable local file (canonicalized absolute path accepted by `nsh-core`).
    LocalFile { path: PathBuf, uri: String },
    /// Unresolved or unreadable image reference (rendered as an explicit fallback badge).
    Missing { raw: String },
}

const IMAGE_HEADER_PROBE_BYTES: usize = 65_536;
const IMAGE_META_CACHE_CAPACITY: usize = 128;
const SMALL_INLINE_MAX_WIDTH: f32 = 160.0;
const SMALL_INLINE_MAX_HEIGHT: f32 = 36.0;

fn strip_query_and_fragment(raw: &str) -> &str {
    raw.split(['?', '#']).next().unwrap_or(raw)
}

fn has_prefix_ignore_ascii_case(value: &str, prefix: &str) -> bool {
    value.len() >= prefix.len() && value.is_char_boundary(prefix.len()) && value[..prefix.len()].eq_ignore_ascii_case(prefix)
}

fn verify_readable_local_file(candidate: &Path) -> Option<PathBuf> {
    let canonical = std::fs::canonicalize(candidate).ok()?;
    let meta = std::fs::metadata(&canonical).ok()?;
    if !meta.is_file() {
        return None;
    }
    File::open(&canonical).ok()?;
    Some(canonical)
}

fn resolve_local_candidate(raw: &str, base: Option<&Path>) -> Option<PathBuf> {
    let join = |segment: &str| -> PathBuf {
        match base {
            Some(dir) => dir.join(segment),
            None => PathBuf::from(segment),
        }
    };

    if let Some(found) = verify_readable_local_file(&join(raw)) {
        return Some(found);
    }

    let stripped = strip_query_and_fragment(raw);
    if stripped != raw
        && let Some(found) = verify_readable_local_file(&join(stripped))
    {
        return Some(found);
    }

    let decoded = percent_encoding::percent_decode_str(stripped).decode_utf8_lossy();
    if decoded != stripped
        && let Some(found) = verify_readable_local_file(&join(&decoded))
    {
        return Some(found);
    }

    None
}

/// Resolves a Markdown image `src` against an optional document `base_dir`.
///
/// `nsh-core`'s image loader rejects relative paths (`docs/images/farm.png`, `./a.png`, `../b.png`),
/// accepting only `http(s)://`, `data:`, `asset:/`, `file://`, and absolute filesystem paths.
/// Resolving relative paths to canonical absolute paths lets local images load cleanly and fail
/// explicitly when missing.
pub fn resolve_markdown_image_src(raw_src: &str, base_dir: Option<&str>) -> ResolvedMarkdownImage {
    let trimmed = raw_src.trim();
    if trimmed.is_empty() {
        return ResolvedMarkdownImage::Missing { raw: String::new() };
    }

    if has_prefix_ignore_ascii_case(trimmed, "https://")
        || has_prefix_ignore_ascii_case(trimmed, "http://")
        || has_prefix_ignore_ascii_case(trimmed, "data:")
        || has_prefix_ignore_ascii_case(trimmed, "asset:/")
    {
        return ResolvedMarkdownImage::Remote { uri: trimmed.to_owned() };
    }

    if has_prefix_ignore_ascii_case(trimmed, "file://") {
        let rest = &trimmed["file://".len()..];
        let local = if has_prefix_ignore_ascii_case(rest, "localhost/") {
            &rest["localhost".len()..]
        } else {
            rest
        };
        if Path::new(local).is_absolute()
            && let Some(path) = resolve_local_candidate(local, None)
        {
            let uri = path.to_string_lossy().into_owned();
            return ResolvedMarkdownImage::LocalFile { path, uri };
        }
        return ResolvedMarkdownImage::Missing { raw: trimmed.to_owned() };
    }

    if Path::new(trimmed).is_absolute() {
        if let Some(path) = resolve_local_candidate(trimmed, None) {
            let uri = path.to_string_lossy().into_owned();
            return ResolvedMarkdownImage::LocalFile { path, uri };
        }
        return ResolvedMarkdownImage::Missing { raw: trimmed.to_owned() };
    }

    if let Some(dir) = base_dir.map(str::trim).filter(|d| !d.is_empty())
        && let Some(path) = resolve_local_candidate(trimmed, Some(Path::new(dir)))
    {
        let uri = path.to_string_lossy().into_owned();
        return ResolvedMarkdownImage::LocalFile { path, uri };
    }

    ResolvedMarkdownImage::Missing { raw: trimmed.to_owned() }
}

/// Probes natural pixel dimensions from a local raster image header without decoding full pixels.
pub fn read_local_image_dimensions(path: &Path) -> Option<(f32, f32)> {
    let file = File::open(path).ok()?;
    let mut header = Vec::new();
    file.take(IMAGE_HEADER_PROBE_BYTES as u64).read_to_end(&mut header).ok()?;
    let size = nsh_core::picker::image_size(&header)?;
    (size.width.0 > 0 && size.height.0 > 0).then_some((size.width.0 as f32, size.height.0 as f32))
}

/// Props of [`crate::VvMarkdown`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvMarkdownProps {
    /// Markdown source text to render.
    pub text: Prop<SharedString>,
    /// Typography scale (`"base"`, `"sm"`, or `"doc"`).
    #[prop(default)]
    pub size: Prop<VvMarkdownSize>,
    /// Optional base directory used to resolve relative image paths (e.g. parent dir of a `.md` file).
    #[prop(default)]
    pub base_dir: Prop<Option<SharedString>>,
    /// Enable `@mention` inline parsing (default false).
    #[prop(default)]
    pub mentions: Prop<bool>,
    /// Stream-repair mode for AI replies still arriving token by token (preserves incremental parsing).
    #[prop(default)]
    pub streaming: Prop<bool>,
    /// Allow text selection across rendered blocks (default true).
    #[prop(default = true)]
    pub selectable: Prop<bool>,
    /// The `VvCore.setIssueDirectory` revision `#12` chips are drawn from; chips redraw when it changes.
    #[prop(default)]
    pub issue_revision: Prop<u32>,
    /// How link presses behave (`"report"` default, or `"open"`).
    #[prop(default)]
    pub links: Prop<TextViewLinks>,
    /// Optional Tailwind class overrides per `TextView` part.
    #[prop(default)]
    pub classes: Prop<TextViewClasses>,
    /// Optional inline style overrides per `TextView` part.
    #[prop(default)]
    pub styles: Prop<TextViewStyles>,
}

/// Payload for [`crate::VvMarkdownEvent::LinkPress`].
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvLinkPressEvent {
    /// Target URL or document anchor (`#...`).
    pub url: SharedString,
    /// Modifier keys held during the press.
    pub modifiers: Modifiers,
}

/// Payload for [`crate::VvMarkdownEvent::IssuePress`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvIssuePressEvent {
    /// Issue number parsed from `#12`.
    pub number: u32,
}

/// Payload for [`crate::VvMarkdownEvent::MentionPress`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMentionPressEvent {
    /// Mentioned handle parsed from `@name`.
    pub name: SharedString,
}

/// Payload for [`crate::VvMarkdownEvent::TaskPress`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvTaskPressEvent {
    /// Zero-based task checkbox index in reading order.
    pub index: u32,
    /// Requested checked state after toggling.
    pub checked: bool,
}

/// Internal events emitted by base Markdown rendering before [`crate::markdown::VvMarkdown`] wraps
/// them with `GenUiAction`.
pub(crate) enum BaseMarkdownEvent {
    LinkPress(VvLinkPressEvent),
    IssuePress(VvIssuePressEvent),
    MentionPress(VvMentionPressEvent),
    TaskPress(VvTaskPressEvent),
    CodeCopy(VvCodeCopyEvent),
    DiagramPress(VvDiagramPressEvent),
}

/// Constructs [`MarkdownOptions`] for [`crate::VvMarkdown`] with math, GitHub alerts, and HTML enabled,
/// keeping `mdx = false` so `nsh-base`'s incremental streaming parser stays active.
pub fn vv_markdown_options(streaming: bool) -> MarkdownOptions {
    MarkdownOptions {
        math: true,
        alerts: true,
        html: true,
        links: true,
        images: true,
        frontmatter: false,
        mdx: false,
        streaming,
    }
}

/// Constructs the base [`MarkdownExtension`] list without the `genui` fenced-block extension,
/// used for Markdown embedded inside `VvGenUi` to prevent recursive GenUI mounting.
pub(crate) fn vv_base_markdown_extensions(mentions: bool) -> Vec<MarkdownExtension> {
    let mut exts = Vec::with_capacity(8);
    exts.push(MarkdownExtension::pattern(CustomNodeKind::Issue.as_name(), PATTERN_ISSUE));
    if mentions {
        exts.push(MarkdownExtension::pattern(CustomNodeKind::Mention.as_name(), PATTERN_MENTION));
    }
    exts.push(MarkdownExtension::pattern(CustomNodeKind::Note.as_name(), PATTERN_NOTE));
    exts.push(MarkdownExtension::pattern(CustomNodeKind::FileLink.as_name(), PATTERN_FILE_URL));
    exts.push(MarkdownExtension::language(CustomNodeKind::Mermaid.as_name(), "mermaid"));
    exts.push(MarkdownExtension::language(CustomNodeKind::Canvas.as_name(), "canvas"));
    exts.push(MarkdownExtension::language(CustomNodeKind::Chart.as_name(), "chart"));
    exts.push(MarkdownExtension::language(CustomNodeKind::Kpi.as_name(), "kpi"));
    exts.push(MarkdownExtension::language(CustomNodeKind::Callout.as_name(), "callout"));
    exts
}

/// Constructs the declared [`MarkdownExtension`] list for [`crate::VvMarkdown`].
///
/// Uses only `MarkdownExtension::pattern` and `MarkdownExtension::language` (never `container`)
/// so `nsh-base`'s `incremental()` parser predicate remains `true` during streaming.
pub fn vv_markdown_extensions(mentions: bool) -> Vec<MarkdownExtension> {
    let mut exts = vv_base_markdown_extensions(mentions);
    exts.push(MarkdownExtension::language(CustomNodeKind::GenUi.as_name(), "genui"));
    exts.push(MarkdownExtension::language(CustomNodeKind::Widget.as_name(), "widget"));
    exts
}

/// Verifies that the parser configuration satisfies `nsh-base`'s incremental streaming invariants
/// (`!mdx`, zero `container` extensions, and no `MarkdownPlugin`s installed).
pub fn is_incremental_streaming_safe(options: &MarkdownOptions, extensions: &[MarkdownExtension]) -> bool {
    !options.mdx && extensions.iter().all(|ext| ext.container.is_none())
}

/// Parses Markdown using VibeValley's exact [`vv_markdown_options`] and [`vv_markdown_extensions`].
///
/// Useful for deterministic inspection and unit/integration testing without requiring a UI window.
pub fn parse_vv_markdown(source: &str, mentions: bool, streaming: bool) -> Document {
    let mut doc = Parser::new()
        .options(vv_markdown_options(streaming))
        .extensions(vv_markdown_extensions(mentions))
        .markdown(source);
    rewrite_document_file_links(&mut doc);
    doc
}

/// Builds VibeValley's default `TextViewParts` typography matching `Markdown.tsx` and `MarkdownPane.tsx`.
fn vv_text_view_parts(size: Prop<VvMarkdownSize>) -> nsh_base::text_view::TextViewParts {
    build_vv_text_view_parts(size)
}

fn render_missing_image(alt: &str, raw: &str) -> AnyElement {
    let label = alt.trim();
    let title = if label.is_empty() { "Image unavailable" } else { label };
    let path_hint = raw.trim();

    view()
        .test_id("vv-image-missing")
        .flex_row()
        .items_center()
        .gap(px(8.0))
        .px(px(12.0))
        .py(px(8.0))
        .my(px(4.0))
        .rounded(px(8.0))
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::SIDE)
        .max_w(relative(1.0))
        .child(
            text(title.to_owned())
                .text_size(px(12.5))
                .font_weight(FontWeight::MEDIUM)
                .text_color(AdaptiveUi::MUTED),
        )
        .when(!path_hint.is_empty(), |el| {
            el.child(
                text(path_hint.to_owned())
                    .font_family(CODE_FONT_MONO)
                    .text_size(px(11.5))
                    .text_color(AdaptiveUi::FAINT),
            )
        })
        .into_element()
}

fn render_resolved_image(img: &TextViewImage, uri: String, initial_natural: Option<Size<Points>>, size: VvMarkdownSize) -> AnyElement {
    let width = img.width;
    let height = img.height;
    let natural = signal(initial_natural);
    let load_failed = signal(false);

    let has_explicit_box = matches!((width, height), (Some(ImageLength::Points(_)), Some(ImageLength::Points(_))));
    if !has_explicit_box && initial_natural.is_none() {
        let probe_uri = uri.clone();
        spawn(async move {
            match image_size(probe_uri).await {
                Ok(measured) if measured.width.0 > 0 && measured.height.0 > 0 => {
                    natural.set(Some(Size::new(px(measured.width.0 as f32), px(measured.height.0 as f32))));
                }
                Ok(_) | Err(_) => {
                    load_failed.set(true);
                }
            }
        });
    }

    let explicit_ratio = match (width, height) {
        (Some(ImageLength::Points(w)), Some(ImageLength::Points(h))) if h > px(0.0) => Some(w / h),
        _ => None,
    };
    let aspect = move || natural.get().filter(|s| s.width > px(0.0) && s.height > px(0.0)).map(|s| s.width / s.height);
    let box_width = move || -> Length {
        match (width, height) {
            (Some(w), _) => DefiniteLength::from(w).into(),
            (None, Some(ImageLength::Points(h))) => (h * aspect().unwrap_or(1.0)).into(),
            (None, _) => natural.get().map_or(px(0.0), |s| s.width).into(),
        }
    };

    let is_small_inline = initial_natural.is_some_and(|s| s.width < px(SMALL_INLINE_MAX_WIDTH) || s.height <= px(SMALL_INLINE_MAX_HEIGHT))
        || matches!(width, Some(ImageLength::Points(w)) if w < px(SMALL_INLINE_MAX_WIDTH))
        || matches!(height, Some(ImageLength::Points(h)) if h <= px(SMALL_INLINE_MAX_HEIGHT));

    let alt = img.alt.clone();
    let title = img.title.clone();
    let raw_src = img.src.clone();

    view()
        .when(!is_small_inline, |v| v.w_full())
        .child(dynamic(move || {
            if load_failed.get() {
                return render_missing_image(&alt, &raw_src);
            }

            let mut src = ImageSrc::from(uri.clone());
            if let Some(nat) = initial_natural {
                src = src.size(nat);
            }

            let img_el = image(src)
                .test_id("vv-markdown-image")
                .object_fit(ResizeMode::Contain)
                .label(SharedString::from(alt.clone()))
                .when_some(title.clone(), |el, t| el.hint(t))
                .w_full()
                .aspect_ratio(move || explicit_ratio.or_else(aspect).unwrap_or(16.0 / 10.0));

            if is_small_inline {
                return view().w(box_width).max_w(relative(1.0)).child(img_el.rounded(px(4.0))).into_element();
            }

            let frame = view()
                .w(box_width)
                .max_w(relative(1.0))
                .rounded(px(if size.is_doc() { 10.0 } else { 8.0 }))
                .overflow_hidden()
                .border_1()
                .border_color(AdaptiveUi::LINE)
                .bg(AdaptiveUi::SIDE)
                .child(img_el);

            let caption = alt.trim();
            view()
                .w_full()
                .flex_col()
                .items_center()
                .my(px(if size.is_doc() { 12.0 } else { 6.0 }))
                .gap(px(8.0))
                .child(frame)
                .when(size.is_doc() && !caption.is_empty(), |el| {
                    el.child(
                        text(caption.to_owned())
                            .test_id("vv-image-caption")
                            .text_size(px(12.0))
                            .line_height(px(18.0))
                            .text_color(AdaptiveUi::MUTED)
                            .text_center(),
                    )
                })
                .into_element()
        }))
        .into_element()
}

const IMAGE_META_CACHE_MAX_BYTES: usize = 512 * 1024;

struct ImageMetaCacheKey {
    raw_src: String,
    base_dir: Option<String>,
}

type ImageMetaEntry = (ResolvedMarkdownImage, Option<(f32, f32)>);

fn image_meta_entry_bytes(raw_src: &str, base_dir: Option<&str>, entry: &ImageMetaEntry) -> usize {
    let resolved_bytes = match &entry.0 {
        ResolvedMarkdownImage::LocalFile { uri, path } => uri.len() + path.as_os_str().len(),
        ResolvedMarkdownImage::Remote { uri } => uri.len(),
        ResolvedMarkdownImage::Missing { raw } => raw.len(),
    };
    raw_src.len() + base_dir.map_or(0, str::len) + resolved_bytes + 96
}

fn image_meta_cache() -> &'static Mutex<ByteWeightedLruCache<ImageMetaCacheKey, ImageMetaEntry>> {
    static CACHE: OnceLock<Mutex<ByteWeightedLruCache<ImageMetaCacheKey, ImageMetaEntry>>> = OnceLock::new();
    CACHE.get_or_init(|| {
        Mutex::new(ByteWeightedLruCache::new(
            NonZeroUsize::new(IMAGE_META_CACHE_CAPACITY).expect("non-zero capacity"),
            NonZeroUsize::new(IMAGE_META_CACHE_MAX_BYTES).expect("non-zero byte budget"),
        ))
    })
}

fn resolve_markdown_image_cached(raw_src: &str, base_dir: Option<&str>) -> (ResolvedMarkdownImage, Option<(f32, f32)>) {
    let hash = hash_str(raw_src) ^ base_dir.map_or(0, |d| hash_str(d).rotate_left(13));
    if let Some(hit) = image_meta_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .get_by(hash, |k| k.raw_src == raw_src && k.base_dir.as_deref() == base_dir)
    {
        return hit;
    }

    let resolved = resolve_markdown_image_src(raw_src, base_dir);
    let dims = match &resolved {
        ResolvedMarkdownImage::LocalFile { path, .. } => read_local_image_dimensions(path),
        ResolvedMarkdownImage::Remote { .. } | ResolvedMarkdownImage::Missing { .. } => None,
    };
    let entry = (resolved, dims);
    if !matches!(entry.0, ResolvedMarkdownImage::Missing { .. }) {
        let weight = image_meta_entry_bytes(raw_src, base_dir, &entry);
        let key = ImageMetaCacheKey {
            raw_src: raw_src.to_owned(),
            base_dir: base_dir.map(str::to_owned),
        };
        image_meta_cache()
            .lock()
            .unwrap_or_else(|p| p.into_inner())
            .insert_by(hash, key, entry.clone(), weight, |k| k.raw_src == raw_src && k.base_dir.as_deref() == base_dir);
    }
    entry
}

fn render_markdown_image(img: &TextViewImage, base_dir: Option<&str>, size: VvMarkdownSize) -> AnyElement {
    let (resolved, dims) = resolve_markdown_image_cached(&img.src, base_dir);
    match resolved {
        ResolvedMarkdownImage::Missing { raw } => render_missing_image(&img.alt, &raw),
        ResolvedMarkdownImage::LocalFile { uri, .. } => {
            let initial_natural = dims.map(|(w, h)| Size::new(px(w), px(h)));
            render_resolved_image(img, uri, initial_natural, size)
        }
        ResolvedMarkdownImage::Remote { uri } => render_resolved_image(img, uri, None, size),
    }
}

fn with_optional_prefix(prefix: &str, token: Text) -> AnyElement {
    if prefix.is_empty() {
        token.into_element()
    } else {
        text("").child(text(prefix.to_owned())).child(token).into_element()
    }
}

fn render_custom_node<Emit, GenUi, WidgetFn>(
    node: &CustomNode,
    streaming: bool,
    issue_revision: Prop<u32>,
    seen_issues: &RefCell<HashSet<u32>>,
    emit: Emit,
    render_genui: &GenUi,
    render_widget: &WidgetFn,
) -> AnyElement
where
    Emit: Fn(BaseMarkdownEvent) + Copy + 'static,
    GenUi: Fn(&str, bool) -> AnyElement + 'static,
    WidgetFn: Fn(&str) -> AnyElement + 'static,
{
    let Some(kind) = CustomNodeKind::parse(&node.name) else {
        return text(node.text.clone()).into_element();
    };

    match kind {
        CustomNodeKind::Issue => {
            let prefix = node.attributes.get("1").map(String::as_str).unwrap_or("");
            let raw_num = node.attributes.get("2").map(String::as_str).unwrap_or("");
            let Ok(number) = raw_num.parse::<u32>() else {
                return text(node.text.clone()).into_element();
            };
            let compact = !seen_issues.borrow_mut().insert(number);
            let chip = render_issue_chip(number, issue_revision, compact, move || {
                emit(BaseMarkdownEvent::IssuePress(VvIssuePressEvent { number }))
            });
            with_optional_prefix(prefix, chip)
        }
        CustomNodeKind::Mention => {
            let prefix = node.attributes.get("1").map(String::as_str).unwrap_or("");
            let name = node.attributes.get("2").cloned().unwrap_or_default();
            if name.is_empty() {
                return text(node.text.clone()).into_element();
            }
            let display = format!("@{name}");
            let name_shared = SharedString::from(name);
            let span = text(display)
                .test_id("vv-mention")
                .role(AccessibilityRole::Button)
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(AdaptiveUi::ACCENT)
                .cursor_pointer()
                .on_press(move |_: &PressEvent| {
                    emit(BaseMarkdownEvent::MentionPress(VvMentionPressEvent { name: name_shared.clone() }));
                });
            with_optional_prefix(prefix, span)
        }
        CustomNodeKind::Note => {
            let Some((note_id, display_label)) =
                parse_note_node_attrs(node.attributes.get("1").map(String::as_str), node.attributes.get("2").map(String::as_str))
            else {
                return text(node.text.clone()).into_element();
            };
            render_note_pill(note_id, display_label, move |url, modifiers| {
                emit(BaseMarkdownEvent::LinkPress(VvLinkPressEvent { url, modifiers }));
            })
        }
        CustomNodeKind::FileLink => render_file_link_node(node, move |url, modifiers| {
            emit(BaseMarkdownEvent::LinkPress(VvLinkPressEvent { url, modifiers }));
        }),
        CustomNodeKind::Mermaid => vv_diagram()
            .source(node.text.clone())
            .interactive(true)
            .streaming(streaming)
            .on_press(move |ev: &VvDiagramPressEvent| {
                emit(BaseMarkdownEvent::DiagramPress(ev.clone()));
            })
            .into_element(),
        CustomNodeKind::Canvas => vv_canvas().data(node.text.clone()).streaming(streaming).into_element(),
        CustomNodeKind::Chart => vv_chart().spec(node.text.clone()).streaming(streaming).into_element(),
        CustomNodeKind::GenUi => render_genui(&node.text, streaming),
        CustomNodeKind::Widget => render_widget(&node.text),
        CustomNodeKind::Kpi => render_kpi_block(&node.text),
        CustomNodeKind::Callout => render_callout_block(&node.text),
    }
}

#[derive(Debug, Clone, PartialEq, Eq, serde::Deserialize)]
struct ParsedKpiItem {
    label: String,
    value: String,
    #[serde(default)]
    delta: Option<String>,
    #[serde(default)]
    tone: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, serde::Deserialize)]
struct ParsedKpiEnvelope {
    items: Vec<ParsedKpiItem>,
}

#[derive(Debug, Clone, PartialEq, Eq, serde::Deserialize)]
struct ParsedCallout {
    #[serde(default)]
    tone: Option<String>,
    #[serde(default)]
    title: Option<String>,
    #[serde(default, alias = "body", alias = "message")]
    text: String,
}

fn parse_kpi_block(raw: &str) -> Option<Vec<ParsedKpiItem>> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return None;
    }
    if let Ok(env) = serde_json::from_str::<ParsedKpiEnvelope>(trimmed)
        && !env.items.is_empty()
    {
        return Some(env.items);
    }
    if let Ok(items) = serde_json::from_str::<Vec<ParsedKpiItem>>(trimmed)
        && !items.is_empty()
    {
        return Some(items);
    }
    // Fallback for concise `Label: Value` or `Label | Value | Delta` lines.
    let mut items = Vec::new();
    for line in trimmed.lines() {
        let line = line.trim().trim_start_matches(['-', '*', '•']).trim();
        if line.is_empty() {
            continue;
        }
        if let Some((label, rest)) = line.split_once(':').or_else(|| line.split_once('：')) {
            let label = label.trim();
            let rest = rest.trim();
            if !label.is_empty() && !rest.is_empty() {
                items.push(ParsedKpiItem {
                    label: label.to_owned(),
                    value: rest.to_owned(),
                    delta: None,
                    tone: None,
                });
            }
        }
    }
    (!items.is_empty()).then_some(items)
}

fn parse_callout_block(raw: &str) -> Option<ParsedCallout> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return None;
    }
    if let Ok(parsed) = serde_json::from_str::<ParsedCallout>(trimmed)
        && (!parsed.text.trim().is_empty() || parsed.title.as_deref().is_some_and(|t| !t.trim().is_empty()))
    {
        return Some(parsed);
    }
    Some(ParsedCallout {
        tone: None,
        title: None,
        text: trimmed.to_owned(),
    })
}

fn kpi_tone_color(tone: Option<&str>) -> AdaptiveColor {
    match tone.map(str::to_ascii_lowercase).as_deref() {
        Some("ok" | "positive" | "success" | "good") => AdaptiveUi::OK_INK,
        Some("warn" | "warning") => AdaptiveUi::WARN_INK,
        Some("bad" | "danger" | "error") => AdaptiveUi::BERRY,
        Some("info" | "accent") => AdaptiveUi::WATER,
        _ => AdaptiveUi::MUTED,
    }
}

fn callout_tone_colors(tone: Option<&str>) -> (AdaptiveColor, AdaptiveColor, AdaptiveColor) {
    match tone.map(str::to_ascii_lowercase).as_deref() {
        Some("tip" | "ok" | "success" | "positive") => (AdaptiveUi::ACCENT, AdaptiveUi::OK_SOFT, AdaptiveUi::OK_INK),
        Some("warn" | "warning") => (AdaptiveUi::WHEAT, AdaptiveUi::SIDE, AdaptiveUi::WARN_INK),
        Some("danger" | "bad" | "error") => (AdaptiveUi::BERRY, AdaptiveUi::BAD_SOFT, AdaptiveUi::BERRY),
        Some("info") => (AdaptiveUi::WATER, AdaptiveUi::SIDE, AdaptiveUi::WATER),
        _ => (AdaptiveUi::LINE, AdaptiveUi::SIDE, AdaptiveUi::INK),
    }
}

fn render_kpi_block(raw: &str) -> AnyElement {
    let Some(items) = parse_kpi_block(raw) else {
        // Unrecognized or partial block falls back to plain prose, never a monospace code block.
        return text(raw.trim().to_owned()).text_size(px(14.0)).text_color(AdaptiveUi::INK).into_element();
    };
    let mut row = view().flex_row().flex_wrap().gap(px(8.0)).my(px(4.0));
    for item in items {
        let mut card = view()
            .flex_col()
            .gap(px(2.0))
            .px(px(12.0))
            .py(px(8.0))
            .rounded(px(8.0))
            .bg(AdaptiveUi::SIDE)
            .border(px(1.0))
            .border_color(AdaptiveUi::LINE)
            .min_w(px(112.0))
            .child(text(item.label).text_size(px(11.5)).text_color(AdaptiveUi::MUTED))
            .child(
                text(item.value)
                    .text_size(px(18.0))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(AdaptiveUi::INK),
            );
        if let Some(delta) = item.delta.filter(|d| !d.trim().is_empty()) {
            card = card.child(text(delta).text_size(px(11.5)).text_color(kpi_tone_color(item.tone.as_deref())));
        }
        row = row.child(card);
    }
    row.into_element()
}

fn render_callout_block(raw: &str) -> AnyElement {
    let Some(callout) = parse_callout_block(raw) else {
        return text(raw.trim().to_owned()).text_size(px(14.0)).text_color(AdaptiveUi::INK).into_element();
    };
    let (border, bg, title_fg) = callout_tone_colors(callout.tone.as_deref());
    let mut box_el = view()
        .flex_col()
        .gap(px(4.0))
        .my(px(4.0))
        .px(px(12.0))
        .py(px(10.0))
        .rounded(px(8.0))
        .bg(bg)
        .border_l(px(3.0))
        .border_color(border);
    if let Some(title) = callout.title.filter(|t| !t.trim().is_empty()) {
        box_el = box_el.child(text(title).text_size(px(13.0)).font_weight(FontWeight::SEMIBOLD).text_color(title_fg));
    }
    if !callout.text.trim().is_empty() {
        box_el = box_el.child(text(callout.text).text_size(px(13.5)).text_color(AdaptiveUi::INK));
    }
    box_el.into_element()
}

fn render_kpi_streaming(raw: &str, open: bool) -> AnyElement {
    if !open {
        return render_kpi_block(raw);
    }
    if let Some(repaired) = repair_partial_json(raw) {
        return render_kpi_block(&repaired);
    }
    view().into_element()
}

fn render_callout_streaming(raw: &str, open: bool) -> AnyElement {
    if !open {
        return render_callout_block(raw);
    }
    if let Some(repaired) = repair_partial_json(raw) {
        return render_callout_block(&repaired);
    }
    view().into_element()
}

/// Shared `nsh_base::text_view()` assembly used by both [`VvBaseMarkdown`] (without GenUI)
/// and [`crate::markdown::VvMarkdown`] (with GenUI and QuickJS widgets wired in).
pub(crate) fn render_markdown_view<Emit, GenUi, WidgetFn>(
    props: VvMarkdownProps,
    allow_genui: bool,
    emit: Emit,
    render_genui: GenUi,
    render_widget: WidgetFn,
) -> impl IntoElement
where
    Emit: Fn(BaseMarkdownEvent) + Copy + 'static,
    GenUi: Fn(&str, bool) -> AnyElement + 'static,
    WidgetFn: Fn(&str) -> AnyElement + 'static,
{
    provide_context(vv_text_view_parts(props.size));

    let seen_issues = Rc::new(RefCell::new(HashSet::<u32>::new()));
    let seen_for_options = Rc::clone(&seen_issues);
    let seen_for_doc = Rc::clone(&seen_issues);

    // Component-owned signals for the single trailing open fenced block so they outlive
    // every `computed` re-evaluation and never remount the active streaming component.
    let live_fence_text: Signal<SharedString> = signal(SharedString::default());
    let live_fence_open: Signal<bool> = signal(false);
    let live_fence_lang: Signal<Option<SharedString>> = signal(None);

    let stream_engine = Rc::new(RefCell::new(StreamDocEngine::new(props.mentions.get_untracked(), allow_genui)));
    let stream_pacer = Rc::new(RefCell::new({
        let mut pacer = AdaptiveStreamPacer::default();
        let initial_len = props.text.with_untracked(|t| t.len());
        if props.streaming.get_untracked() && initial_len > 0 {
            pacer.seed_existing(initial_len, 0);
        }
        pacer
    }));
    let pace_epoch = Instant::now();
    let trickle_tick: Signal<u64> = signal(0);
    let trickle_armed: Rc<RefCell<bool>> = Rc::new(RefCell::new(false));
    let committed_doc: Signal<Option<Document>> = signal(None);

    let options = computed(move || {
        seen_for_options.borrow_mut().clear();
        vv_markdown_options(props.streaming.get())
    });
    let extensions = computed(move || {
        let mentions = props.mentions.get();
        if allow_genui {
            vv_markdown_extensions(mentions)
        } else {
            vv_base_markdown_extensions(mentions)
        }
    });

    // Drive StreamDocEngine through AdaptiveStreamPacer:
    // - Smooths initial bursts via RampIn and eases cadence on long replies.
    // - Only updates `committed_doc` when block structure actually changes (zero TextView diff
    //   while streaming tokens into an open fence slot!).
    let eff_engine = Rc::clone(&stream_engine);
    let eff_pacer = Rc::clone(&stream_pacer);
    let eff_armed = Rc::clone(&trickle_armed);
    effect(move || {
        let source = props.text.get();
        let is_streaming = props.streaming.get();
        let mentions = props.mentions.get();
        let _tick = trickle_tick.get();

        let now_ms = pace_epoch.elapsed().as_millis() as u64;
        let decision = eff_pacer.borrow_mut().pace(source.as_str(), is_streaming, now_ms);

        if decision.should_emit || committed_doc.with_untracked(Option::is_none) {
            let visible = &source.as_str()[..decision.visible_end];
            let mut engine = eff_engine.borrow_mut();
            engine.configure(mentions, allow_genui);
            let upd = engine.update(visible, is_streaming, is_streaming);

            if let Some(fence) = upd.open_fence {
                let next_body = SharedString::from(fence.body);
                let next_lang = fence.language.map(SharedString::from);
                if live_fence_lang.get_untracked() != next_lang {
                    live_fence_lang.set(next_lang);
                }
                if live_fence_text.get_untracked() != next_body {
                    live_fence_text.set(next_body);
                }
                if !live_fence_open.get_untracked() {
                    live_fence_open.set(true);
                }
            } else if live_fence_open.get_untracked() {
                live_fence_open.set(false);
            }

            if upd.document_changed || committed_doc.with_untracked(Option::is_none) {
                seen_for_doc.borrow_mut().clear();
                committed_doc.set(Some((*upd.document).clone()));
            }
        }

        if let Some(delay_ms) = decision.next_tick_in_ms
            && !*eff_armed.borrow()
        {
            *eff_armed.borrow_mut() = true;
            let armed_cb = Rc::clone(&eff_armed);
            drop(set_timeout(Duration::from_millis(delay_ms.max(1)), move || {
                *armed_cb.borrow_mut() = false;
                trickle_tick.set(trickle_tick.get_untracked().wrapping_add(1));
            }));
        }
    });

    let render_genui = Rc::new(render_genui);
    let render_widget = Rc::new(render_widget);
    let selectable_prop = props.selectable;
    let size_prop = props.size;
    let base_dir_prop = props.base_dir;
    let issue_revision_prop = props.issue_revision;

    text_view()
        .document(move || committed_doc.get())
        .options(options)
        .extensions(extensions)
        .selectable(props.selectable)
        .links(props.links)
        .classes(props.classes)
        .styles(props.styles)
        .render_image(move |img| {
            let owned: TextViewImage = img.0.clone();
            dynamic(move || {
                let base_dir = base_dir_prop.get();
                render_markdown_image(&owned, base_dir.as_deref(), size_prop.get())
            })
        })
        .render_math(move |math: &TextViewMath| render_math_element(&math.tex, math.display, size_prop.get().body_pt(), selectable_prop.get()))
        .render_custom(move |node: &CustomNode| {
            if node.name == LIVE_FENCE_NODE_NAME {
                let lang = node.attributes.get("lang").map(String::as_str).unwrap_or("");
                let lang_prop = (!lang.is_empty()).then(|| SharedString::from(lang.to_owned()));
                return match lang {
                    "mermaid" => vv_diagram()
                        .source(move || live_fence_text.get())
                        .interactive(true)
                        .streaming(move || live_fence_open.get())
                        .on_press(move |ev: &VvDiagramPressEvent| {
                            emit(BaseMarkdownEvent::DiagramPress(ev.clone()));
                        })
                        .into_element(),
                    "chart" => vv_chart()
                        .spec(move || live_fence_text.get())
                        .streaming(move || live_fence_open.get())
                        .into_element(),
                    "canvas" => vv_canvas()
                        .data(move || live_fence_text.get())
                        .streaming(move || live_fence_open.get())
                        .into_element(),
                    "genui" if allow_genui => {
                        let rg = Rc::clone(&render_genui);
                        dynamic(move || rg(live_fence_text.get().as_str(), live_fence_open.get())).into_element()
                    }
                    "kpi" => dynamic(move || render_kpi_streaming(live_fence_text.get().as_str(), live_fence_open.get())).into_element(),
                    "callout" => dynamic(move || render_callout_streaming(live_fence_text.get().as_str(), live_fence_open.get())).into_element(),
                    "widget" if allow_genui => {
                        let rw = Rc::clone(&render_widget);
                        dynamic(move || {
                            if live_fence_open.get() {
                                view().into_element()
                            } else {
                                rw(live_fence_text.get().as_str())
                            }
                        })
                        .into_element()
                    }
                    _ => vv_code_block()
                        .code(move || live_fence_text.get())
                        .language(lang_prop)
                        .selectable(selectable_prop.get())
                        .streaming(move || live_fence_open.get())
                        .on_copy(move |ev: &VvCodeCopyEvent| {
                            emit(BaseMarkdownEvent::CodeCopy(ev.clone()));
                        })
                        .into_element(),
                };
            }

            // Frozen / already-closed custom blocks render with `streaming = false` even while
            // subsequent blocks in the same message are still streaming.
            render_custom_node(
                node,
                false,
                issue_revision_prop,
                &seen_issues,
                emit,
                render_genui.as_ref(),
                render_widget.as_ref(),
            )
        })
        .render_code_block(move |block: &CodeBlock| {
            vv_code_block()
                .code(block.code.clone())
                .language(block.language.clone().map(SharedString::from))
                .selectable(selectable_prop.get())
                .wrap(block.wrap)
                .on_copy(move |ev: &VvCodeCopyEvent| {
                    emit(BaseMarkdownEvent::CodeCopy(ev.clone()));
                })
        })
        .on_link_press(move |ev: &TextViewLinkPressEvent| {
            emit(BaseMarkdownEvent::LinkPress(VvLinkPressEvent {
                url: ev.url.clone(),
                modifiers: ev.modifiers,
            }));
        })
        .on_task_press(move |ev: &TextViewTaskPressEvent| {
            emit(BaseMarkdownEvent::TaskPress(VvTaskPressEvent {
                index: ev.index,
                checked: ev.checked,
            }));
        })
}

/// Internal Markdown component without `CustomNodeKind::GenUi`, embedded by [`crate::genui::VvGenUi`]
/// so Markdown nodes inside GenUI get isolated `TextViewParts` context without recursive GenUI blocks.
#[component]
pub(crate) fn VvBaseMarkdown(props: VvMarkdownProps) -> impl IntoElement {
    render_markdown_view(
        props,
        false,
        |_| {},
        |raw, _| vv_code_block().code(raw.to_owned()).language(Some(SharedString::from("genui"))).into_element(),
        |raw| vv_code_block().code(raw.to_owned()).language(Some(SharedString::from("widget"))).into_element(),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn channel_markdown_recognizes_kpi_and_callout_fenced_blocks() {
        assert!(CHANNEL_MARKDOWN_BLOCK_LANGUAGES.contains(&"kpi"));
        assert!(CHANNEL_MARKDOWN_BLOCK_LANGUAGES.contains(&"callout"));

        let exts = vv_markdown_extensions(true);
        assert!(is_incremental_streaming_safe(&vv_markdown_options(true), &exts));

        let kpi = parse_kpi_block(r#"{"items":[{"label":"已完成","value":"12","delta":"+3","tone":"ok"}]}"#).unwrap();
        assert_eq!(kpi.len(), 1);
        assert_eq!(kpi[0].label, "已完成");
        assert_eq!(kpi[0].value, "12");
        assert_eq!(kpi[0].delta.as_deref(), Some("+3"));

        let kpi_lines = parse_kpi_block("已完成: 12\n待审: 4").unwrap();
        assert_eq!(kpi_lines.len(), 2);

        let callout = parse_callout_block(r#"{"tone":"warn","title":"需要拍板","text":"请确认是否合并"}"#).unwrap();
        assert_eq!(callout.tone.as_deref(), Some("warn"));
        assert_eq!(callout.title.as_deref(), Some("需要拍板"));
        assert_eq!(callout.text, "请确认是否合并");

        let plain_callout = parse_callout_block("直接写正文也能当标注显示").unwrap();
        assert_eq!(plain_callout.text, "直接写正文也能当标注显示");
    }
}

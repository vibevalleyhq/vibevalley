//! Native `VvCodeBlock` component powered by pure-Rust `vibevalley-shiki` + `vibevalley-onig`.
//!
//! Replaces spawning a read-only `<Editor>` per fenced code block:
//! - Renders styled `nsh_core::element::text` spans reacting to `dark()`.
//! - Shows a language/line-count header, copy action with clipboard write & feedback, and 16-line fold.
//! - Tokenizes small blocks (and LRU cache hits) inline and offloads large blocks off the UI
//!   thread via [`crate::highlight::run_offloaded`] + `Signal` with instant plain-text first paint.

use std::cell::RefCell;
use std::rc::Rc;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant};

use nsh_core::prelude::*;
use vibevalley_core::i18n::t;

use crate::highlight::{HighlightedCode, IncrementalCodeHighlighter, cached_highlight_code_arc, highlight_code_arc, run_offloaded};
use crate::theme::{AdaptiveUi, CODE_FONT_MONO, UiPalette, shiki_rgba_to_hsla};

/// Default line threshold above which `VvCodeBlock` starts collapsed (matches `CodeBlock.tsx`).
pub const DEFAULT_FOLD_LINES: u32 = 16;
/// Line height in points for code block text (16 * 18 = 288pt collapsed height).
pub const CODE_LINE_HEIGHT: f32 = 18.0;
/// Code blocks above this byte size offload tokenization off the UI thread.
pub const ASYNC_HIGHLIGHT_BYTE_THRESHOLD: usize = 4_096;
/// Code blocks above this line count offload tokenization off the UI thread.
pub const ASYNC_HIGHLIGHT_LINE_THRESHOLD: usize = 120;

/// Props of [`VvCodeBlock`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvCodeBlockProps {
    /// Raw source code to display.
    pub code: Prop<SharedString>,
    /// Optional language identifier (e.g. `"rust"`, `"tsx"`, `"json"`).
    pub language: Prop<Option<SharedString>>,
    /// Collapse blocks taller than this many lines (default 16; 0 disables folding).
    #[prop(default = DEFAULT_FOLD_LINES)]
    pub fold_lines: Prop<u32>,
    /// Allow text selection across the code block (default true).
    #[prop(default = true)]
    pub selectable: Prop<bool>,
    /// Wrap long lines instead of scrolling horizontally (default false).
    #[prop(default)]
    pub wrap: Prop<bool>,
    /// When true, uses an incremental line-frontier TextMate highlighter that tokenizes only newly
    /// arrived lines and bypasses the global LRU cache until the block finishes streaming.
    #[prop(default)]
    pub streaming: Prop<bool>,
}

/// Payload emitted when a user copies a code block.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvCodeCopyEvent {
    /// Copied code text.
    pub code: SharedString,
    /// Language of the code block, if specified.
    pub language: Option<SharedString>,
}

/// Events emitted by [`VvCodeBlock`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvCodeBlockEvent {
    /// Fired after writing the code block's source text to the system clipboard.
    #[args(event)]
    Copy(VvCodeCopyEvent),
}

/// Counts display lines in `code` (matching `code.split("\n").length` in `CodeBlock.tsx`).
pub fn count_code_lines(code: &str) -> usize {
    code.bytes().filter(|&b| b == b'\n').count() + 1
}

/// Returns whether a code block should offload syntax highlighting onto a blocking thread.
pub fn should_offload_highlight(code: &str) -> bool {
    code.len() >= ASYNC_HIGHLIGHT_BYTE_THRESHOLD || count_code_lines(code) >= ASYNC_HIGHLIGHT_LINE_THRESHOLD
}

/// Builds styled `nsh_core::element::text` span elements from a [`HighlightedCode`] result,
/// optionally capping at `max_lines` so folded code blocks don't allocate thousands of hidden spans.
pub(crate) fn render_highlighted_spans(highlighted: &HighlightedCode, max_lines: Option<usize>) -> Vec<AnyElement> {
    let mut out = Vec::new();
    let total = highlighted.lines.len();
    let line_count = max_lines.map_or(total, |cap| total.min(cap));
    for (line_idx, line) in highlighted.lines.iter().take(line_count).enumerate() {
        let mut cursor = 0usize;
        for span in &line.spans {
            if span.range.start < cursor || span.range.end > line.text.len() || span.range.start >= span.range.end {
                continue;
            }
            if span.range.start > cursor {
                out.push(text(line.text[cursor..span.range.start].to_owned()).into_element());
            }
            let mut el = text(line.text[span.range.clone()].to_owned());
            if let Some(fg) = span.fg {
                el = el.text_color(shiki_rgba_to_hsla(fg));
            }
            if let Some(bg) = span.bg {
                el = el.bg(shiki_rgba_to_hsla(bg));
            }
            if span.font_style.is_italic() {
                el = el.italic();
            }
            if span.font_style.is_bold() {
                el = el.font_weight(FontWeight::BOLD);
            }
            if span.font_style.is_underline() {
                el = el.underline();
            }
            if span.font_style.is_strikethrough() {
                el = el.line_through();
            }
            out.push(el.into_element());
            cursor = span.range.end;
        }
        if cursor < line.text.len() {
            out.push(text(line.text[cursor..].to_owned()).into_element());
        }
        if line_idx + 1 < line_count {
            out.push(text("\n").into_element());
        }
    }
    out
}

fn visible_plain_code(code: &str, max_lines: Option<usize>) -> String {
    match max_lines {
        None => code.to_owned(),
        Some(limit) => code.lines().take(limit).collect::<Vec<_>>().join("\n"),
    }
}

#[derive(PartialEq)]
struct HighlightSlot {
    gen_id: u64,
    is_dark: bool,
    source: SharedString,
    highlighted: Arc<HighlightedCode>,
}

/// Syntax-highlighted fenced code block rendered natively via `vibevalley-shiki` (`vibevalley-onig`).
///
/// Tracks the surface's light/dark appearance reactively, folds long blocks past `foldLines`
/// (default 16), copies to the clipboard with feedback, and offloads large blocks onto a worker
/// thread while showing plain text immediately.
#[component]
pub fn VvCodeBlock(props: VvCodeBlockProps, cx: Scope<VvCodeBlockEvent>) -> impl IntoElement {
    let folded = signal(true);
    let wrap_override: Signal<Option<bool>> = signal(None);
    let copied = signal(false);
    let copy_seq = signal(0u64);
    let async_result: Signal<Option<HighlightSlot>> = signal(None);
    let generation = signal(0u64);
    let latest_gen = Arc::new(AtomicU64::new(0));
    let incremental_hl: Rc<RefCell<Option<IncrementalCodeHighlighter>>> = Rc::new(RefCell::new(None));
    let was_streaming = Rc::new(RefCell::new(false));
    let tail_hl_gate: Rc<RefCell<Option<Instant>>> = Rc::new(RefCell::new(None));

    // Kick off background tokenization when a large uncached non-streaming block mounts or changes.
    let effect_latest_gen = Arc::clone(&latest_gen);
    effect(move || {
        let code = props.code.get();
        let lang = props.language.get();
        let is_streaming = props.streaming.get();
        let is_dark = dark();

        let next_gen = generation.get_untracked().wrapping_add(1);
        generation.set(next_gen);
        effect_latest_gen.store(next_gen, Ordering::Release);

        if is_streaming || !should_offload_highlight(code.as_str()) || cached_highlight_code_arc(code.as_str(), lang.as_deref(), is_dark).is_some() {
            async_result.set(None);
            return;
        }

        // Preserve any previous matching-theme highlighted prefix while the worker tokenizes
        // the updated text so streaming code blocks never flash back to unhighlighted plain text.
        let code_snapshot = code.clone();
        let code_owned = code.to_string();
        let lang_owned = lang.map(|s| s.to_string());
        let job_latest_gen = Arc::clone(&effect_latest_gen);
        spawn(async move {
            let highlighted = run_offloaded(move || {
                (job_latest_gen.load(Ordering::Acquire) == next_gen).then(|| highlight_code_arc(&code_owned, lang_owned.as_deref(), is_dark))
            })
            .await;
            if let Some(highlighted) = highlighted
                && generation.get_untracked() == next_gen
            {
                async_result.set(Some(HighlightSlot {
                    gen_id: next_gen,
                    is_dark,
                    source: code_snapshot,
                    highlighted,
                }));
            }
        });
    });

    let header_label = move || {
        let lang = props.language.get();
        let lines = props.code.with(|c| count_code_lines(c.as_str()));
        let lines_text = t("web.base.rich.lines", &[("n", lines.into())]);
        if let Some(name) = lang.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            SharedString::from(format!("{name} · {lines_text}"))
        } else {
            SharedString::from(lines_text)
        }
    };

    let effective_wrap = move || wrap_override.get().unwrap_or_else(|| props.wrap.get());

    let is_long = move || {
        let limit = props.fold_lines.get() as usize;
        limit > 0 && props.code.with(|c| count_code_lines(c.as_str()) > limit)
    };

    let wrap_button = view()
        .test_id("code-wrap")
        .role(AccessibilityRole::Button)
        .accessibility_state(move || AccessibilityState {
            selected: effective_wrap(),
            ..AccessibilityState::default()
        })
        .label(move || {
            SharedString::from(if effective_wrap() {
                t("web.base.rich.unwrap", &[])
            } else {
                t("web.base.rich.wrap", &[])
            })
        })
        .rounded_sm()
        .px(px(6.0))
        .py(px(2.0))
        .cursor_pointer()
        .hover(|s| s.bg(AdaptiveUi::HOVER))
        .active(|s| s.opacity(0.75))
        .on_press(move |_: &PressEvent| {
            let next = !wrap_override.get_untracked().unwrap_or_else(|| props.wrap.get_untracked());
            wrap_override.set(Some(next));
        })
        .child(
            text(move || {
                SharedString::from(if effective_wrap() {
                    t("web.base.rich.unwrap", &[])
                } else {
                    t("web.base.rich.wrap", &[])
                })
            })
            .text_size(px(11.0))
            .text_color(move || {
                let p = UiPalette::for_mode(dark());
                if effective_wrap() { p.ink } else { p.muted }
            }),
        );

    let copy_button = view()
        .test_id("code-copy")
        .role(AccessibilityRole::Button)
        .label(move || {
            SharedString::from(if copied.get() {
                t("web.base.rich.copied", &[])
            } else {
                t("web.base.rich.copy", &[])
            })
        })
        .rounded_sm()
        .px(px(6.0))
        .py(px(2.0))
        .cursor_pointer()
        .hover(|s| s.bg(AdaptiveUi::HOVER))
        .active(|s| s.opacity(0.75))
        .on_press(move |_: &PressEvent| {
            let code = props.code.get_untracked();
            let language = props.language.get_untracked();
            drop(set_clipboard(code.to_string()));
            let seq = copy_seq.get_untracked().wrapping_add(1);
            copy_seq.set(seq);
            copied.set(true);
            cx.emit(VvCodeBlockEvent::Copy(VvCodeCopyEvent { code, language }));
            drop(set_timeout(Duration::from_millis(1500), move || {
                if copy_seq.get_untracked() == seq {
                    copied.set(false);
                }
            }));
        })
        .child(
            text(move || {
                SharedString::from(if copied.get() {
                    t("web.base.rich.copied", &[])
                } else {
                    t("web.base.rich.copy", &[])
                })
            })
            .text_size(px(11.0))
            .text_color(move || {
                let p = UiPalette::for_mode(dark());
                if copied.get() { p.ok_ink } else { p.muted }
            }),
        );

    let header = view()
        .flex_row()
        .items_center()
        .gap(px(8.0))
        .pt(px(5.0))
        .pr(px(6.0))
        .pl(px(10.0))
        .pb(px(4.0))
        .border_b_1()
        .border_color(AdaptiveUi::LINE)
        .child(
            text(header_label)
                .flex_1()
                .font_family(CODE_FONT_MONO)
                .text_size(px(11.0))
                .text_color(AdaptiveUi::MUTED),
        )
        .child(wrap_button)
        .child(copy_button);

    let body_inc = Rc::clone(&incremental_hl);
    let body_was_streaming = Rc::clone(&was_streaming);
    let body_tail_gate = Rc::clone(&tail_hl_gate);
    let body = dynamic(move || {
        let code = props.code.get();
        let lang = props.language.get();
        let is_streaming = props.streaming.get();
        let is_dark = dark();
        let selectable = props.selectable.get();
        let wrap = effective_wrap();
        let fold_limit = props.fold_lines.get();
        let collapsed = is_long() && folded.get();

        let (highlighted, streaming_tail): (Option<Arc<HighlightedCode>>, Option<&str>) = if is_streaming {
            *body_was_streaming.borrow_mut() = true;
            let now = Instant::now();
            let highlight_tail = {
                let mut gate = body_tail_gate.borrow_mut();
                if gate.is_none_or(|prev| now.duration_since(prev) >= Duration::from_millis(48)) {
                    *gate = Some(now);
                    true
                } else {
                    false
                }
            };
            let mut slot = body_inc.borrow_mut();
            let inc = slot.get_or_insert_with(|| IncrementalCodeHighlighter::new(lang.as_deref(), is_dark));
            inc.reconfigure(lang.as_deref(), is_dark);
            (Some(inc.update_with_tail_mode(code.as_str(), highlight_tail)), None)
        } else if *body_was_streaming.borrow() {
            *body_was_streaming.borrow_mut() = false;
            *body_tail_gate.borrow_mut() = None;
            if let Some(mut inc) = body_inc.borrow_mut().take() {
                inc.reconfigure(lang.as_deref(), is_dark);
                (Some(inc.finish(code.as_str())), None)
            } else {
                (Some(highlight_code_arc(code.as_str(), lang.as_deref(), is_dark)), None)
            }
        } else if should_offload_highlight(code.as_str()) {
            if let Some(hit) = cached_highlight_code_arc(code.as_str(), lang.as_deref(), is_dark) {
                (Some(hit), None)
            } else {
                let current_gen = generation.get_untracked();
                async_result.with(|slot| match slot {
                    Some(entry) if entry.gen_id == current_gen && entry.is_dark == is_dark => (Some(Arc::clone(&entry.highlighted)), None),
                    Some(entry) if entry.is_dark == is_dark && code.as_str().starts_with(entry.source.as_str()) => {
                        let tail = &code.as_str()[entry.source.len()..];
                        (Some(Arc::clone(&entry.highlighted)), (!tail.is_empty()).then_some(tail))
                    }
                    Some(_) | None => (None, None),
                })
            }
        } else {
            (Some(highlight_code_arc(code.as_str(), lang.as_deref(), is_dark)), None)
        };

        let visible_lines = collapsed.then_some(fold_limit as usize);
        let palette = UiPalette::for_mode(is_dark);
        let code_text = match highlighted {
            Some(res) if res.highlighted => {
                let base_fg = res.fg.map(shiki_rgba_to_hsla).unwrap_or(palette.code_ink);
                let mut children = render_highlighted_spans(&res, visible_lines);
                if let Some(tail) = streaming_tail {
                    let shown = res.lines.len();
                    let remaining = visible_lines.map(|cap| cap.saturating_sub(shown));
                    if remaining.is_none_or(|r| r > 0) {
                        let tail_text = match remaining {
                            None => tail.to_owned(),
                            Some(cap) => tail.lines().take(cap).collect::<Vec<_>>().join("\n"),
                        };
                        if !tail_text.is_empty() {
                            children.push(text(tail_text).into_element());
                        }
                    }
                }
                text("")
                    .font_family(CODE_FONT_MONO)
                    .text_size(px(12.0))
                    .line_height(px(CODE_LINE_HEIGHT))
                    .text_color(base_fg)
                    .when(selectable, |t| t.select_text())
                    .children(children)
            }
            Some(_) | None => text(visible_plain_code(code.as_str(), visible_lines))
                .font_family(CODE_FONT_MONO)
                .text_size(px(12.0))
                .line_height(px(CODE_LINE_HEIGHT))
                .text_color(palette.code_ink)
                .when(selectable, |t| t.select_text()),
        };

        let content: AnyElement = if wrap {
            code_text.into_element()
        } else {
            scroll().horizontal().child(code_text).into_element()
        };

        let mut container = view().px(px(10.0)).pb(px(8.0)).pt(px(6.0)).overflow_hidden();
        if collapsed {
            container = container.max_h(px(fold_limit as f32 * CODE_LINE_HEIGHT));
        }
        container.child(content)
    });

    let fold_footer = when(is_long, move || {
        view().flex_row().px(px(8.0)).pb(px(6.0)).child(
            view()
                .test_id("code-more")
                .role(AccessibilityRole::Button)
                .accessibility_state(move || AccessibilityState {
                    expanded: Some(!folded.get()),
                    ..AccessibilityState::default()
                })
                .rounded_sm()
                .px(px(6.0))
                .py(px(2.0))
                .cursor_pointer()
                .hover(|s| s.bg(AdaptiveUi::HOVER))
                .active(|s| s.opacity(0.75))
                .on_press(move |_: &PressEvent| folded.update(|f| *f = !*f))
                .child(
                    text(move || {
                        SharedString::from(if folded.get() {
                            t("web.base.rich.more", &[])
                        } else {
                            t("web.base.rich.less", &[])
                        })
                    })
                    .text_size(px(12.0))
                    .text_color(AdaptiveUi::MUTED),
                ),
        )
    });

    view()
        .test_id("code-block")
        .flex_col()
        .my(px(4.0))
        .rounded(px(8.0))
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::CODE_SURFACE)
        .overflow_hidden()
        .child(header)
        .child(body)
        .child(fold_footer)
}

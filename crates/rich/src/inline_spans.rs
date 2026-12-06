//! `nsh_core` JS-bridge adapter for [`v_markdown::inline`].
//!
//! All pure-Rust inline Markdown tokenization and CommonMark delimiter resolution lives in
//! `v_markdown::inline`; this module only converts [`InlineSpan`] runs into [`JsObject`] DTOs
//! exported across `"vibevalley/rich"`.

use nsh_core::prelude::{JsObject, SharedString};
pub use v_markdown::inline::{InlineMark, InlineRef, InlineRefKind, InlineSpan, parse_inline_spans};

/// One formatting or link mark on a [`VvInlineSpan`] returned across `"vibevalley/rich"`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvInlineMark {
    /// Mark kind (`"bold"`, `"italic"`, `"strike"`, `"code"`, or `"link"`).
    pub kind: SharedString,
    /// Link destination URL when `kind == "link"`.
    pub href: Option<SharedString>,
}

/// Entity reference payload carried by a [`VvInlineSpan`] when `kind == "ref"`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvInlineRef {
    /// Entity reference kind (`"note"`, `"issue"`, `"issueNumber"`, `"channel"`, or `"project"`).
    pub kind: SharedString,
    /// Target identifier or numeric issue string.
    pub id: SharedString,
    /// Display label or explicit alias.
    pub label: SharedString,
    /// Whether the reference was written as an embed (`![[...]]`).
    pub embed: bool,
    /// Original Markdown source token (`[[note:...]]`, `#42`, etc.).
    pub raw: SharedString,
}

/// One structured inline Markdown span exported by [`crate::VvCore::parse_inline_spans`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvInlineSpan {
    /// Span kind (`"text"`, `"ref"`, or `"hardBreak"`).
    pub kind: SharedString,
    /// Literal text content when `kind == "text"`.
    pub text: Option<SharedString>,
    /// Entity reference payload when `kind == "ref"`.
    pub target: Option<VvInlineRef>,
    /// Canonical sorted marks applied to this span (`link`, `bold`, `strike`, `italic`, `code`).
    pub marks: Vec<VvInlineMark>,
}

impl From<InlineMark> for VvInlineMark {
    fn from(mark: InlineMark) -> Self {
        match mark {
            InlineMark::Link { href } => Self {
                kind: SharedString::from("link"),
                href: Some(SharedString::from(href)),
            },
            InlineMark::Bold => Self {
                kind: SharedString::from("bold"),
                href: None,
            },
            InlineMark::Strike => Self {
                kind: SharedString::from("strike"),
                href: None,
            },
            InlineMark::Italic => Self {
                kind: SharedString::from("italic"),
                href: None,
            },
            InlineMark::Code => Self {
                kind: SharedString::from("code"),
                href: None,
            },
        }
    }
}

impl From<InlineRef> for VvInlineRef {
    fn from(target: InlineRef) -> Self {
        let kind = match target.kind {
            InlineRefKind::Note => "note",
            InlineRefKind::Issue => "issue",
            InlineRefKind::IssueNumber => "issueNumber",
            InlineRefKind::Channel => "channel",
            InlineRefKind::Project => "project",
        };
        Self {
            kind: SharedString::from(kind),
            id: SharedString::from(target.id),
            label: SharedString::from(target.label),
            embed: target.embed,
            raw: SharedString::from(target.raw),
        }
    }
}

impl From<InlineSpan> for VvInlineSpan {
    fn from(span: InlineSpan) -> Self {
        match span {
            InlineSpan::Text { text, marks } => Self {
                kind: SharedString::from("text"),
                text: Some(SharedString::from(text)),
                target: None,
                marks: marks.into_iter().map(VvInlineMark::from).collect(),
            },
            InlineSpan::Ref { target, marks } => Self {
                kind: SharedString::from("ref"),
                text: None,
                target: Some(VvInlineRef::from(target)),
                marks: marks.into_iter().map(VvInlineMark::from).collect(),
            },
            InlineSpan::HardBreak => Self {
                kind: SharedString::from("hardBreak"),
                text: None,
                target: None,
                marks: Vec::new(),
            },
        }
    }
}

/// Parses inline Markdown into [`VvInlineSpan`] JS-bridge objects for `"vibevalley/rich"`.
pub fn parse_inline_spans_js(input: &str) -> Vec<VvInlineSpan> {
    parse_inline_spans(input).into_iter().map(VvInlineSpan::from).collect()
}

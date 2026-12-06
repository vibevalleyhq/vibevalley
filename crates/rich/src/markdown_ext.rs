//! `[[note:...]]` inline extension rendering and recalibrated `VvMarkdown` typography styles.

use nsh_base::text_view::{TextViewPart, TextViewParts};
use nsh_core::keymap::Modifiers;
use nsh_core::prelude::*;

use vibevalley_core::i18n::t;
use vibevalley_protocol::IssueStatusTone;

use crate::issue_chip;
use v_component::theme::{AdaptiveUi, CODE_FONT_MONO, UiPalette};

/// Pattern for `[[note:id]]` or `[[note:id|Label]]` wiki links outside code and links.
pub const PATTERN_NOTE: &str = r"\[\[note:([^\]|\n]+)(?:\|([^\]\n]+))?\]\]";

/// Text scale preset for [`crate::VvMarkdown`], matching VibeValley's `Markdown.tsx` and `MarkdownPane.tsx`.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, PropEnum)]
pub enum VvMarkdownSize {
    /// Standard chat / report typography (14pt body, clear H1-H4 hierarchy).
    #[default]
    Base,
    /// Compact panel / sidebar / outline typography (13pt body).
    Sm,
    /// Editorial standalone document typography (14.5pt body, clear heading hierarchy, generous spacing).
    Doc,
}

impl VvMarkdownSize {
    pub const fn is_doc(self) -> bool {
        matches!(self, Self::Doc)
    }

    pub const fn body_pt(self) -> f32 {
        match self {
            Self::Base => 14.0,
            Self::Sm => 13.0,
            Self::Doc => 14.5,
        }
    }

    pub const fn line_height_pt(self) -> f32 {
        match self {
            Self::Base => 23.0,
            Self::Sm => 20.5,
            Self::Doc => 24.5,
        }
    }

    pub const fn root_gap_pt(self) -> f32 {
        match self {
            Self::Base => 6.0,
            Self::Sm => 4.0,
            Self::Doc => 10.0,
        }
    }

    pub const fn paragraph_my_pt(self) -> f32 {
        match self {
            Self::Base => 3.0,
            Self::Sm => 2.5,
            Self::Doc => 5.0,
        }
    }

    pub const fn list_item_my_pt(self) -> f32 {
        match self {
            Self::Base => 0.5,
            Self::Sm => 0.5,
            Self::Doc => 2.5,
        }
    }

    pub const fn h1_pt(self) -> f32 {
        match self {
            Self::Base => 19.0,
            Self::Sm => 17.0,
            Self::Doc => 26.0,
        }
    }

    pub const fn h1_line_height_pt(self) -> f32 {
        match self {
            Self::Base => 24.5,
            Self::Sm => 21.5,
            Self::Doc => 32.0,
        }
    }

    pub const fn h1_mt_pt(self) -> f32 {
        match self {
            Self::Base => 14.0,
            Self::Sm => 10.0,
            Self::Doc => 6.0,
        }
    }

    pub const fn h1_mb_pt(self) -> f32 {
        match self {
            Self::Base => 6.0,
            Self::Sm => 4.0,
            Self::Doc => 8.0,
        }
    }

    pub const fn h2_pt(self) -> f32 {
        match self {
            Self::Base => 16.5,
            Self::Sm => 15.0,
            Self::Doc => 19.5,
        }
    }

    pub const fn h2_line_height_pt(self) -> f32 {
        match self {
            Self::Base => 22.5,
            Self::Sm => 20.0,
            Self::Doc => 25.0,
        }
    }

    pub const fn h2_mt_pt(self) -> f32 {
        match self {
            Self::Base => 12.0,
            Self::Sm => 8.0,
            Self::Doc => 22.0,
        }
    }

    pub const fn h2_mb_pt(self) -> f32 {
        match self {
            Self::Base => 4.0,
            Self::Sm => 3.0,
            Self::Doc => 5.0,
        }
    }

    pub const fn h3_pt(self) -> f32 {
        match self {
            Self::Base => 14.5,
            Self::Sm => 13.5,
            Self::Doc => 16.0,
        }
    }

    pub const fn h3_line_height_pt(self) -> f32 {
        match self {
            Self::Base => 22.0,
            Self::Sm => 20.0,
            Self::Doc => 23.0,
        }
    }

    pub const fn h3_mt_pt(self) -> f32 {
        match self {
            Self::Base => 9.0,
            Self::Sm => 6.0,
            Self::Doc => 16.0,
        }
    }

    pub const fn h3_mb_pt(self) -> f32 {
        match self {
            Self::Base => 3.0,
            Self::Sm => 2.0,
            Self::Doc => 3.0,
        }
    }

    pub const fn h4_pt(self) -> f32 {
        match self {
            Self::Base => 14.0,
            Self::Sm => 13.0,
            Self::Doc => 14.5,
        }
    }

    pub const fn h4_mt_pt(self) -> f32 {
        match self {
            Self::Base => 7.0,
            Self::Sm => 5.0,
            Self::Doc => 12.0,
        }
    }

    pub const fn h4_mb_pt(self) -> f32 {
        match self {
            Self::Base => 2.0,
            Self::Sm => 1.5,
            Self::Doc => 2.0,
        }
    }

    pub const fn h5_pt(self) -> f32 {
        match self {
            Self::Base => 13.5,
            Self::Sm => 12.5,
            Self::Doc => 13.5,
        }
    }

    pub const fn h5_mt_pt(self) -> f32 {
        match self {
            Self::Base => 5.0,
            Self::Sm => 4.0,
            Self::Doc => 8.0,
        }
    }

    pub const fn h6_pt(self) -> f32 {
        match self {
            Self::Base => 13.0,
            Self::Sm => 12.0,
            Self::Doc => 13.0,
        }
    }

    pub const fn h6_mt_pt(self) -> f32 {
        match self {
            Self::Base => 4.0,
            Self::Sm => 3.0,
            Self::Doc => 6.0,
        }
    }
}

const LINE_STRONG_LIGHT: Hsla = rgba(0x1c19_1724).to_hsla();
const LINE_STRONG_DARK: Hsla = rgba(0xeceb_e829).to_hsla();
const WARN_SOFT: AdaptiveColor = AdaptiveUi::pair(rgb(0xfbf0d9).to_hsla(), rgb(0x332917).to_hsla());
const NOTE_SOFT: AdaptiveColor = AdaptiveUi::pair(rgba(0x2c6a_a312).to_hsla(), rgba(0x6aa6_dc1c).to_hsla());
const IMPORTANT_SOFT: AdaptiveColor = AdaptiveUi::pair(rgba(0x7c5c_bd12).to_hsla(), rgba(0xb48e_f51c).to_hsla());
const IMPORTANT_BORDER_LIGHT: Hsla = rgb(0x6e4eb2).to_hsla();
const IMPORTANT_BORDER_DARK: Hsla = rgb(0xb48ef5).to_hsla();
const TRANSPARENT: Hsla = rgba(0x0000_0000).to_hsla();

/// Parses `(note_id, display_label)` from a `[[note:...]]` custom node's regex capture attributes.
pub(crate) fn parse_note_node_attrs(id_raw: Option<&str>, alias_raw: Option<&str>) -> Option<(String, String)> {
    let id = id_raw?.trim();
    if id.is_empty() {
        return None;
    }
    let display = alias_raw
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(str::to_owned)
        .unwrap_or_else(|| id.to_owned());
    Some((id.to_owned(), display))
}

/// An entity reference in text (`#12`, `[[note:...]]`): one neutral pill with a subtle border so it never fuses into body prose.
pub(crate) fn entity_pill(label: String, test_id: &'static str) -> Text {
    text(label)
        .test_id(test_id)
        .role(AccessibilityRole::Link)
        .rounded(px(4.0))
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::SIDE)
        .px(px(5.0))
        .py(px(0.5))
        .mx(px(2.0))
        .font_weight(FontWeight::MEDIUM)
        .text_color(AdaptiveUi::INK)
        .tabular_nums()
        .cursor_pointer()
        .hover(|s| s.bg(AdaptiveUi::HOVER))
}

fn status_color(tone: IssueStatusTone) -> AdaptiveColor {
    match tone {
        IssueStatusTone::Faint => AdaptiveUi::FAINT,
        IssueStatusTone::Muted => AdaptiveUi::MUTED,
        IssueStatusTone::Water => AdaptiveUi::WATER,
        IssueStatusTone::Wheat => AdaptiveUi::WHEAT,
        IssueStatusTone::Leaf => AdaptiveUi::LEAF,
    }
}

/// An inline `#12`: first occurrence in a message shows status dot, number, and short title; repeated occurrences
/// show only `#12` with the full title and status on hover. Redraws when `revision` changes.
pub(crate) fn render_issue_chip<Press>(number: u32, revision: Prop<u32>, compact: bool, on_press: Press) -> Text
where
    Press: Fn() + 'static,
{
    let found = move || {
        let _ = revision.get();
        issue_chip::chip(number)
    };
    let dot = text(move || if !compact && found().is_some() { "● " } else { "" })
        .text_size(px(8.0))
        .text_color(move || found().map_or(AdaptiveUi::FAINT, |c| status_color(c.status.spec().tone)));
    let label = text(move || match found() {
        Some(c) if !compact => format!("#{number} {}", c.short_title()),
        _ => format!("#{number}"),
    });
    let hint = text(move || match found() {
        Some(c) => format!("#{number} {} · {}", c.title.trim(), t(&format!("shared.status.{}", c.status.as_str()), &[])),
        None => format!("#{number}"),
    });
    entity_pill(String::new(), "vv-issue")
        .child(dot)
        .child(label)
        .tooltip(hint.into_element())
        .on_press(move |_: &PressEvent| on_press())
}

/// Renders an inline `[[note:...]]` link as a clickable pill emitting `/notes/<id>`.
pub(crate) fn render_note_pill<Open>(id: String, label: String, on_open_url: Open) -> AnyElement
where
    Open: Fn(SharedString, Modifiers) + Copy + 'static,
{
    let url = SharedString::from(format!("/notes/{id}"));
    entity_pill(label, "vv-note")
        .on_press(move |ev: &PressEvent| {
            on_open_url(url.clone(), ev.modifiers);
        })
        .into_element()
}

/// Builds VibeValley's calibrated `TextViewParts` typography across `Base`, `Sm`, and `Doc`.
pub(crate) fn build_vv_text_view_parts(size: Prop<VvMarkdownSize>) -> TextViewParts {
    TextViewParts::new()
        .part(TextViewPart::Root, move |s| {
            s.min_w(px(0.0))
                .gap(move || px(size.get().root_gap_pt()))
                .text_size(move || Length::from(px(size.get().body_pt())))
                .line_height(move || px(size.get().line_height_pt()))
                .text_color(AdaptiveUi::INK)
        })
        .part(TextViewPart::Paragraph, move |s| s.my(move || px(size.get().paragraph_my_pt())))
        .part(TextViewPart::Heading, |s| {
            s.mt(px(0.0)).mb(px(0.0)).font_weight(FontWeight::SEMIBOLD).text_color(AdaptiveUi::INK)
        })
        .part(TextViewPart::Heading1, move |s| {
            s.text_size(move || Length::from(px(size.get().h1_pt())))
                .line_height(move || px(size.get().h1_line_height_pt()))
                .font_weight(FontWeight::BOLD)
                .mt(move || px(size.get().h1_mt_pt()))
                .mb(move || px(size.get().h1_mb_pt()))
                .pb(move || px(if size.get().is_doc() { 10.0 } else { 4.0 }))
                .border_b(move || AbsoluteLength::from(px(if size.get().is_doc() { 1.0 } else { 0.0 })))
                .border_color(AdaptiveUi::LINE)
        })
        .part(TextViewPart::Heading2, move |s| {
            s.text_size(move || Length::from(px(size.get().h2_pt())))
                .line_height(move || px(size.get().h2_line_height_pt()))
                .mt(move || px(size.get().h2_mt_pt()))
                .mb(move || px(size.get().h2_mb_pt()))
                .pb(move || px(if size.get().is_doc() { 7.0 } else { 3.0 }))
                .border_b(move || AbsoluteLength::from(px(if size.get().is_doc() { 1.0 } else { 0.0 })))
                .border_color(AdaptiveUi::LINE)
        })
        .part(TextViewPart::Heading3, move |s| {
            s.text_size(move || Length::from(px(size.get().h3_pt())))
                .line_height(move || px(size.get().h3_line_height_pt()))
                .mt(move || px(size.get().h3_mt_pt()))
                .mb(move || px(size.get().h3_mb_pt()))
        })
        .part(TextViewPart::Heading4, move |s| {
            s.text_size(move || Length::from(px(size.get().h4_pt())))
                .mt(move || px(size.get().h4_mt_pt()))
                .mb(move || px(size.get().h4_mb_pt()))
        })
        .part(TextViewPart::Heading5, move |s| {
            s.text_size(move || Length::from(px(size.get().h5_pt()))).mt(move || px(size.get().h5_mt_pt()))
        })
        .part(TextViewPart::Heading6, move |s| {
            s.text_size(move || Length::from(px(size.get().h6_pt())))
                .mt(move || px(size.get().h6_mt_pt()))
                .text_color(AdaptiveUi::MUTED)
        })
        // Blue means "in progress" only; a link is body text, underlined (docs/design/01-philosophy-and-tokens.md).
        .part(TextViewPart::Link, |s| {
            s.text_color(AdaptiveUi::INK)
                .underline()
                .text_decoration_color(move || UiPalette::for_mode(dark()).ink.opacity(0.42))
        })
        .part(TextViewPart::Blockquote, move |s| {
            s.my(move || px(if size.get().is_doc() { 8.0 } else { 4.0 }))
                .border_l(move || AbsoluteLength::from(px(if size.get().is_doc() { 3.0 } else { 2.0 })))
                .border_color(move || {
                    let is_dark = dark();
                    if size.get().is_doc() {
                        if is_dark { LINE_STRONG_DARK } else { LINE_STRONG_LIGHT }
                    } else {
                        UiPalette::for_mode(is_dark).line
                    }
                })
                .pl(move || px(if size.get().is_doc() { 14.0 } else { 12.0 }))
                .pr(move || px(if size.get().is_doc() { 12.0 } else { 4.0 }))
                .py(move || px(if size.get().is_doc() { 6.0 } else { 2.0 }))
                .rounded_r(move || Length::from(px(if size.get().is_doc() { 6.0 } else { 4.0 })))
                .bg(move || if size.get().is_doc() { UiPalette::for_mode(dark()).side } else { TRANSPARENT })
                .text_color(AdaptiveUi::MUTED)
        })
        .part(TextViewPart::Alert, move |s| {
            s.my(move || px(if size.get().is_doc() { 8.0 } else { 4.0 }))
                .py(move || px(if size.get().is_doc() { 12.0 } else { 8.0 }))
                .px(move || px(if size.get().is_doc() { 14.0 } else { 12.0 }))
                .rounded(px(8.0))
                .border_1()
                .border_l(px(3.0))
                .text_color(AdaptiveUi::INK)
        })
        .part(TextViewPart::AlertNote, |s| {
            s.bg(NOTE_SOFT).border_color(move || UiPalette::for_mode(dark()).water.opacity(0.45))
        })
        .part(TextViewPart::AlertTip, |s| {
            s.bg(AdaptiveUi::OK_SOFT).border_color(move || UiPalette::for_mode(dark()).leaf.opacity(0.45))
        })
        .part(TextViewPart::AlertImportant, |s| {
            s.bg(IMPORTANT_SOFT).border_color(move || {
                let base = if dark() { IMPORTANT_BORDER_DARK } else { IMPORTANT_BORDER_LIGHT };
                base.opacity(0.45)
            })
        })
        .part(TextViewPart::AlertWarning, |s| {
            s.bg(WARN_SOFT).border_color(move || UiPalette::for_mode(dark()).wheat.opacity(0.55))
        })
        .part(TextViewPart::AlertCaution, |s| {
            s.bg(AdaptiveUi::BAD_SOFT).border_color(move || UiPalette::for_mode(dark()).berry.opacity(0.45))
        })
        .part(TextViewPart::Code, move |s| {
            s.rounded(px(4.0))
                .bg(AdaptiveUi::INLINE_CODE_BG)
                .px(move || px(if size.get().is_doc() { 5.5 } else { 4.5 }))
                .py(px(0.5))
                .mx(px(1.5))
                .font_family(CODE_FONT_MONO)
                .text_size(move || Length::from(px(size.get().body_pt() - 1.0)))
                .text_color(AdaptiveUi::INK)
        })
        .part(TextViewPart::List, move |s| {
            s.my(move || px(if size.get().is_doc() { 5.0 } else { 3.0 }))
                .pl(move || px(if size.get().is_doc() { 6.0 } else { 0.0 }))
        })
        .part(TextViewPart::ListItem, move |s| s.my(move || px(size.get().list_item_my_pt())))
        // An item's text is a paragraph; outside a document its margins cancel, so chat lists sit about 1.2 lines apart.
        .part(TextViewPart::ListItemContent, move |s| {
            s.my(move || px(if size.get().is_doc() { 0.0 } else { -size.get().paragraph_my_pt() }))
        })
        // `ListMarker` is absolutely positioned at `top: 0` inside `ListItemContent`, while the item's
        // first `Paragraph` starts at `y = paragraph_my_pt()`. Match its top offset so `1.` / `•` align
        // on the exact same horizontal baseline as the item text; keep `TaskMarker` (in-flow checkbox) at 0.
        .part(TextViewPart::ListMarker, move |s| {
            s.text_color(AdaptiveUi::MUTED).top(move || px(size.get().paragraph_my_pt()))
        })
        .part(TextViewPart::TaskMarker, |s| s.top(px(0.0)))
        .part(TextViewPart::Table, move |s| {
            s.my(move || px(if size.get().is_doc() { 10.0 } else { 7.0 }))
                .text_size(move || Length::from(px(if size.get().is_doc() { 13.5 } else { 13.0 })))
                .line_height(move || px(if size.get().is_doc() { 21.0 } else { 19.5 }))
                .tabular_nums()
        })
        .part(TextViewPart::TableScroll, move |s| {
            s.rounded(move || Length::from(px(if size.get().is_doc() { 8.0 } else { 6.0 })))
                .overflow_hidden()
                .border_1()
                .border_color(AdaptiveUi::LINE)
        })
        .part(TextViewPart::TableRow, |s| s.border_b_1().border_color(AdaptiveUi::LINE))
        .part(TextViewPart::TableHead, |s| s.bg(AdaptiveUi::SIDE))
        .part(TextViewPart::TableCell, move |s| {
            s.border_r_1()
                .border_b_1()
                .border_color(AdaptiveUi::LINE)
                .px(move || px(if size.get().is_doc() { 14.0 } else { 10.0 }))
                .py(move || px(if size.get().is_doc() { 9.0 } else { 6.0 }))
                .tabular_nums()
        })
        .part(TextViewPart::TableHeaderCell, move |s| {
            s.bg(AdaptiveUi::SIDE)
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(AdaptiveUi::INK)
                .text_size(move || Length::from(px(if size.get().is_doc() { 13.0 } else { 12.5 })))
        })
        .part(TextViewPart::Rule, move |s| {
            s.my(move || px(if size.get().is_doc() { 16.0 } else { 8.0 })).border_color(AdaptiveUi::LINE)
        })
}

#[cfg(test)]
mod tests {
    use super::VvMarkdownSize;

    #[test]
    fn heading_hierarchy_and_tight_display_leading_hold_across_all_sizes() {
        for size in [VvMarkdownSize::Sm, VvMarkdownSize::Base, VvMarkdownSize::Doc] {
            assert!(size.h1_pt() > size.h2_pt());
            assert!(size.h2_pt() > size.h3_pt());
            assert!(size.h3_pt() >= size.body_pt());
            let h1_ratio = size.h1_line_height_pt() / size.h1_pt();
            let h2_ratio = size.h2_line_height_pt() / size.h2_pt();
            assert!((1.15..=1.35).contains(&h1_ratio), "h1 ratio {h1_ratio} out of range for {size:?}");
            assert!((1.20..=1.40).contains(&h2_ratio), "h2 ratio {h2_ratio} out of range for {size:?}");
        }
    }
}

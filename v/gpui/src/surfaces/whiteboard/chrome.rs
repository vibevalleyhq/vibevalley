//! Native GPUI chrome primitives for [`super::WhiteboardView`], backed by the
//! single-source `v-component` icon registry and `Palette` tokens.

use gpui::{AnyElement, Div, FontWeight, Hsla, InteractiveElement as _, MouseButton, ParentElement as _, SharedString, Stateful, Styled as _, div, px};

use super::vdp_bridge::{ControlBoundsMap, WbControlId, bounds_probe};
use crate::kit::{ThemePalette, gpui_icon};

#[derive(Clone, Copy)]
pub(super) enum WbIcon {
    Cursor,
    Hand,
    Text,
    Frame,
    Card,
    Sticky,
    Rect,
    Arrow,
    Timeline,
    Table,
    Pen,
    Highlighter,
    Eraser,
    Sticker,
    Minus,
    Plus,
    Fit,
    Minimap,
}

impl WbIcon {
    const fn icon_name(self) -> &'static str {
        match self {
            Self::Cursor => "wbCursor",
            Self::Hand => "wbHand",
            Self::Text => "wbText",
            Self::Frame => "wbFrame",
            Self::Card => "wbCard",
            Self::Sticky => "wbSticky",
            Self::Rect => "wbRect",
            Self::Arrow => "wbArrow",
            Self::Timeline => "wbTimeline",
            Self::Table => "wbTable",
            Self::Pen => "wbPen",
            Self::Highlighter => "wbHighlighter",
            Self::Eraser => "wbEraser",
            Self::Sticker => "wbSticker",
            Self::Minus => "minus",
            Self::Plus => "add",
            Self::Fit => "wbFit",
            Self::Minimap => "wbMinimap",
        }
    }
}

/// Paints a whiteboard toolbar icon from the shared `v-component` vector registry.
pub(super) fn wb_icon(icon: WbIcon, size_px: f32, color: Hsla) -> AnyElement {
    gpui_icon(icon.icon_name(), size_px, color)
}

pub(super) fn elevated_bg(colors: &ThemePalette) -> Hsla {
    colors.elevated
}

pub(super) use crate::kit::{floating_card, floating_pill, pill_divider};

pub(super) fn pill_text_btn(
    id: WbControlId,
    bounds: &ControlBoundsMap,
    label: impl Into<SharedString>,
    active: bool,
    danger: bool,
    colors: &ThemePalette,
) -> Stateful<Div> {
    let fg = if danger {
        colors.danger
    } else if active {
        colors.text
    } else {
        colors.muted
    };
    let bg = if active { colors.selected } else { elevated_bg(colors) };
    let hover_bg = colors.hover;
    div()
        .id(id.as_str())
        .relative()
        .rounded(px(7.0))
        .px(px(8.0))
        .py(px(4.0))
        .bg(bg)
        .cursor_pointer()
        .hover(move |s| s.bg(hover_bg))
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .text_size(px(11.5))
        .font_weight(if active { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM })
        .text_color(fg)
        .child(bounds_probe(id, bounds))
        .child(label.into())
}

pub(super) fn pill_icon_btn(id: WbControlId, bounds: &ControlBoundsMap, icon: WbIcon, active: bool, disabled: bool, colors: &ThemePalette) -> Stateful<Div> {
    let fg = if disabled {
        colors.faint
    } else if active {
        colors.text
    } else {
        colors.muted
    };
    let bg = if active { colors.selected } else { elevated_bg(colors) };
    let hover_bg = colors.hover;
    let base = div()
        .id(id.as_str())
        .relative()
        .size(px(26.0))
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(7.0))
        .bg(bg)
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .child(bounds_probe(id, bounds))
        .child(wb_icon(icon, 14.0, fg));
    if disabled {
        base
    } else {
        base.cursor_pointer().hover(move |s| s.bg(hover_bg))
    }
}

pub(super) fn ctx_item(id: WbControlId, bounds: &ControlBoundsMap, label: impl Into<SharedString>, danger: bool, colors: &ThemePalette) -> Stateful<Div> {
    let hover_bg = colors.hover;
    div()
        .id(id.as_str())
        .relative()
        .rounded(px(6.0))
        .px(px(9.0))
        .py(px(5.0))
        .cursor_pointer()
        .hover(move |s| s.bg(hover_bg))
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .text_size(px(12.0))
        .text_color(if danger { colors.danger } else { colors.text })
        .child(bounds_probe(id, bounds))
        .child(label.into())
}

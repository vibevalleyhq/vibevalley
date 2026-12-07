//! Shared GPUI button primitives (toolbar icon buttons, compact row buttons,
//! caret triggers, tab-bar toggles, and labeled action buttons).

use gpui::{Div, ElementId, Hsla, InteractiveElement as _, ParentElement as _, SharedString, Stateful, StatefulInteractiveElement as _, Styled as _, div, px};

use super::icon::gpui_icon;
use super::palette::{ThemePalette, transparent};
use super::tooltip::{TOOLTIP_SHOW_DELAY, gpui_tooltip};

/// Fixed 24x24 zero-layout-shift toolbar icon button with a 300ms hover tooltip.
pub fn icon_button(id: impl Into<ElementId>, icon_name: &'static str, tooltip: impl Into<SharedString>, active: bool, colors: &ThemePalette) -> Stateful<Div> {
    let hover = colors.hover;
    let base = div()
        .id(id)
        .size(px(24.0))
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(5.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip(tooltip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY);
    if active {
        base.bg(colors.selected)
            .border_color(colors.border)
            .hover(move |s| s.bg(hover))
            .child(gpui_icon(icon_name, 13.5, colors.accent))
    } else {
        base.bg(transparent())
            .border_color(transparent())
            .hover(move |s| s.bg(hover))
            .child(gpui_icon(icon_name, 13.5, colors.muted))
    }
}

/// Fixed 24x24 zero-layout-shift destructive icon button with danger hover tint.
pub fn icon_button_danger(id: impl Into<ElementId>, icon_name: &'static str, tooltip: impl Into<SharedString>, colors: &ThemePalette) -> Stateful<Div> {
    let hover_bg = colors.removed_bg;
    let hover_border = Hsla { a: 0.35, ..colors.danger };
    div()
        .id(id)
        .size(px(24.0))
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(5.0))
        .border_1()
        .bg(transparent())
        .border_color(transparent())
        .cursor_pointer()
        .hover(move |s| s.bg(hover_bg).border_color(hover_border))
        .tooltip(gpui_tooltip(tooltip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
        .child(gpui_icon(icon_name, 13.5, colors.danger))
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CompactIconTone {
    Default,
    Accent,
    Danger,
    Disabled,
}

/// Compact 20x20 zero-layout-shift icon button for dense rows (e.g. diff hunk headers).
pub fn compact_icon_button(
    id: impl Into<ElementId>,
    icon_name: &'static str,
    tooltip: impl Into<SharedString>,
    tone: CompactIconTone,
    colors: &ThemePalette,
) -> Stateful<Div> {
    let base = div()
        .id(id)
        .size(px(20.0))
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(4.0))
        .border_1()
        .bg(transparent())
        .border_color(transparent())
        .tooltip(gpui_tooltip(tooltip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY);
    match tone {
        CompactIconTone::Default => {
            let hover = colors.hover;
            base.cursor_pointer()
                .hover(move |s| s.bg(hover))
                .child(gpui_icon(icon_name, 12.0, colors.muted))
        }
        CompactIconTone::Accent => {
            let hover_bg = colors.added_bg;
            let hover_border = Hsla { a: 0.35, ..colors.accent };
            base.cursor_pointer()
                .hover(move |s| s.bg(hover_bg).border_color(hover_border))
                .child(gpui_icon(icon_name, 12.0, colors.accent))
        }
        CompactIconTone::Danger => {
            let hover_bg = colors.removed_bg;
            let hover_border = Hsla { a: 0.35, ..colors.danger };
            base.cursor_pointer()
                .hover(move |s| s.bg(hover_bg).border_color(hover_border))
                .child(gpui_icon(icon_name, 12.0, colors.danger))
        }
        CompactIconTone::Disabled => base.child(gpui_icon(icon_name, 12.0, colors.faint)),
    }
}

/// Compact icon + downward caret trigger for toolbar popover menus (e.g. "Open in editor…").
pub fn icon_caret_button(
    id: impl Into<ElementId>,
    icon_name: &'static str,
    tooltip: impl Into<SharedString>,
    open: bool,
    colors: &ThemePalette,
) -> Stateful<Div> {
    let hover = colors.hover;
    let base = div()
        .id(id)
        .h(px(24.0))
        .px(px(5.0))
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .justify_center()
        .gap(px(2.0))
        .rounded(px(5.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip(tooltip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY);
    if open {
        base.bg(colors.selected)
            .border_color(colors.border)
            .hover(move |s| s.bg(hover))
            .child(gpui_icon(icon_name, 13.5, colors.accent))
            .child(gpui_icon("choose", 9.0, colors.accent))
    } else {
        base.bg(transparent())
            .border_color(transparent())
            .hover(move |s| s.bg(hover))
            .child(gpui_icon(icon_name, 13.5, colors.muted))
            .child(gpui_icon("choose", 9.0, colors.faint))
    }
}

/// Tab-bar / chrome toggle icon button (26x26) with customizable icon size.
pub fn icon_toggle_button(
    id: impl Into<ElementId>,
    icon: &str,
    icon_size: f32,
    tip: impl Into<SharedString>,
    active: bool,
    colors: &ThemePalette,
) -> Stateful<Div> {
    let hover_bg = colors.hover;
    let btn = div()
        .id(id)
        .size(px(26.0))
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(6.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip(tip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY);
    if active {
        btn.bg(colors.elevated)
            .border_color(colors.border)
            .child(gpui_icon(icon, icon_size, colors.text))
    } else {
        btn.bg(transparent())
            .border_color(transparent())
            .hover(move |s| s.bg(hover_bg))
            .child(gpui_icon(icon, icon_size, colors.muted))
    }
}

/// Labeled button primitive for overlays, dialogs, and recovery cards.
pub fn action_button_div(id: impl Into<ElementId>, label: impl Into<SharedString>, primary: bool, danger: bool, colors: &ThemePalette) -> Stateful<Div> {
    let (bg, border, text_color, hover_bg) = if danger {
        (colors.danger, colors.danger, colors.on_accent, colors.danger)
    } else if primary {
        (colors.accent, colors.accent, colors.on_accent, colors.accent)
    } else {
        (colors.surface, colors.border, colors.text, colors.hover)
    };
    div()
        .id(id)
        .cursor_pointer()
        .px(px(12.0))
        .py(px(6.0))
        .rounded(px(6.0))
        .bg(bg)
        .border_1()
        .border_color(border)
        .text_sm()
        .text_color(text_color)
        .hover(move |s| s.bg(hover_bg))
        .child(label.into())
}

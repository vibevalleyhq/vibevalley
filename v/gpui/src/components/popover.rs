//! Shared GPUI popover, floating HUD pill/card, and context-menu row primitives.

use gpui::{Div, ElementId, InteractiveElement as _, MouseButton, Stateful, Styled as _, div, px};

use super::palette::ThemePalette;

/// Elevated popover/menu container styled with theme tokens and shadow.
pub fn popover_surface(id: impl Into<ElementId>, width: f32, colors: &ThemePalette) -> Stateful<Div> {
    div()
        .id(id)
        .w(px(width))
        .p(px(4.0))
        .rounded(px(8.0))
        .border_1()
        .border_color(colors.border)
        .bg(colors.elevated)
        .shadow_lg()
        .flex()
        .flex_col()
        .gap(px(1.0))
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
}

/// Single interactive row inside a popover or context menu.
pub fn menu_row(id: impl Into<ElementId>, colors: &ThemePalette) -> Stateful<Div> {
    let hover = colors.hover;
    div()
        .id(id)
        .h(px(28.0))
        .px(px(8.0))
        .rounded(px(6.0))
        .flex()
        .flex_row()
        .items_center()
        .text_size(px(12.5))
        .text_color(colors.text)
        .cursor_pointer()
        .hover(move |s| s.bg(hover))
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
}

/// Horizontal hairline divider inside a popover/menu.
pub fn menu_divider(colors: &ThemePalette) -> Div {
    div().my(px(2.0)).mx(px(4.0)).h(px(1.0)).bg(colors.border)
}

/// Floating horizontal pill bar (used by whiteboard / canvas HUD docks).
pub fn floating_pill(colors: &ThemePalette) -> Div {
    div()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(3.0))
        .rounded(px(12.0))
        .border_1()
        .border_color(colors.border)
        .bg(colors.elevated)
        .px(px(6.0))
        .py(px(4.0))
        .shadow_md()
}

/// Floating rounded card container (used by minimaps, context menus, inspect overlays).
pub fn floating_card(colors: &ThemePalette) -> Div {
    div().rounded(px(12.0)).border_1().border_color(colors.border).bg(colors.elevated).shadow_lg()
}

/// Vertical hairline divider inside a [`floating_pill`].
pub fn pill_divider(colors: &ThemePalette) -> Div {
    div().w(px(1.0)).h(px(16.0)).mx(px(2.0)).bg(colors.border)
}

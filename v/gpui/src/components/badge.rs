//! Pure base badge, status-dot, and avatar primitives for native GPUI chrome.

use gpui::{Div, FontWeight, Hsla, ParentElement as _, SharedString, Styled as _, div, px};

use super::palette::ThemePalette;

/// Compact rounded pill badge (e.g. issue status, note type, language tag).
pub fn pill_badge(label: impl Into<SharedString>, colors: &ThemePalette) -> Div {
    div()
        .flex_shrink_0()
        .rounded(px(4.0))
        .bg(colors.hover)
        .px(px(6.0))
        .py(px(1.5))
        .text_size(px(10.5))
        .text_color(colors.muted)
        .child(label.into())
}

/// Circular colored indicator dot (status / notification / attention marker).
pub fn status_dot(size_px: f32, color: Hsla) -> Div {
    div().w(px(size_px)).h(px(size_px)).rounded(px(999.0)).flex_none().bg(color)
}

/// Circular initial/monogram avatar chip for native GPUI headers and presence pills.
pub fn avatar_chip(initials: impl Into<SharedString>, size_px: f32, bg: Hsla, fg: Hsla) -> Div {
    div()
        .size(px(size_px))
        .flex_none()
        .rounded(px(999.0))
        .bg(bg)
        .flex()
        .items_center()
        .justify_center()
        .text_size(px((size_px * 0.46).max(9.0)))
        .font_weight(FontWeight::SEMIBOLD)
        .text_color(fg)
        .child(initials.into())
}

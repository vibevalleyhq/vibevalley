//! Lightweight GPUI tooltip pill matching the design system's inverse `Bubble` style.

use std::time::Duration;

use gpui::{AnyView, App, AppContext as _, Context, FontWeight, Hsla, IntoElement, ParentElement as _, Render, SharedString, Styled as _, Window, div, px};

use super::palette::ThemePalette;

/// Hover delay before native GPUI tooltips appear.
pub const TOOLTIP_SHOW_DELAY: Duration = Duration::from_millis(300);

#[derive(Clone)]
pub struct TooltipView {
    pub text: SharedString,
    pub bg: Hsla,
    pub border: Hsla,
    pub text_color: Hsla,
}

impl TooltipView {
    pub fn new(text: impl Into<SharedString>, colors: &ThemePalette) -> Self {
        Self {
            text: text.into(),
            bg: colors.text,
            border: Hsla { a: 0.14, ..colors.bg },
            text_color: colors.bg,
        }
    }
}

impl Render for TooltipView {
    fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
        div()
            .px(px(8.0))
            .py(px(4.0))
            .rounded(px(6.0))
            .border_1()
            .border_color(self.border)
            .bg(self.bg)
            .shadow_md()
            .text_size(px(11.5))
            .font_weight(FontWeight::MEDIUM)
            .whitespace_nowrap()
            .text_color(self.text_color)
            .child(self.text.clone())
    }
}

/// Builds a GPUI `.tooltip(...)` closure rendering a `Bubble`-styled pill.
pub fn gpui_tooltip(text: impl Into<SharedString>, colors: &ThemePalette) -> impl Fn(&mut Window, &mut App) -> AnyView + 'static {
    let view = TooltipView::new(text, colors);
    move |_, cx| {
        let view = view.clone();
        cx.new(move |_| view).into()
    }
}

#[cfg(test)]
mod tests {
    use gpui::hsla;

    use super::*;

    #[test]
    fn tooltip_uses_inverse_palette_and_300ms_delay() {
        let palette = ThemePalette {
            dark: true,
            bg: hsla(0.0, 0.0, 0.1, 1.0),
            text: hsla(0.0, 0.0, 0.95, 1.0),
            ..ThemePalette::test_light()
        };
        let tip = TooltipView::new("Preview Markdown", &palette);
        assert_eq!(tip.text.as_ref(), "Preview Markdown");
        assert_eq!(tip.bg, palette.text);
        assert_eq!(tip.text_color, palette.bg);
        assert!((tip.border.a - 0.14).abs() < 1e-6);
        assert_eq!(TOOLTIP_SHOW_DELAY.as_millis(), 300);
    }

    #[test]
    fn toolbar_icon_names_are_all_registered() {
        for name in [
            "show",
            "copy",
            "check",
            "refresh",
            "folder",
            "open",
            "choose",
            "terminal",
            "plug",
            "ticked",
            "file",
            "collapseAll",
            "expandAll",
            "add",
            "minus",
            "undo",
            "close",
            "sidebar",
            "sidebarRight",
            "wbCursor",
            "wbHand",
            "wbFit",
            "wbMinimap",
        ] {
            assert!(v_component::icon::icon_shapes(name).is_some(), "missing icon shape for `{name}`");
            assert!(v_component::icon::icon_paths(name).is_some(), "missing icon paths for `{name}`");
        }
    }
}

//! Native GPUI chrome primitives and crisp vector icons for [`super::WhiteboardView`],
//! matching `crates/whiteboard/src/ui/chrome.rs` 1-to-1.

use gpui::{
    AnyElement, Bounds, Div, FontWeight, Hsla, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, PathBuilder, Pixels, SharedString,
    Stateful, Styled as _, canvas, div, hsla, point, px, rgb,
};

use crate::theme::Palette;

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
    Undo,
    Redo,
    Minus,
    Plus,
    Fit,
    Minimap,
    Sketch,
}

fn pt(b: Bounds<Pixels>, x: f32, y: f32, s: f32) -> gpui::Point<Pixels> {
    point(b.origin.x + px(x * s), b.origin.y + px(y * s))
}

fn add_line(pb: &mut PathBuilder, b: Bounds<Pixels>, s: f32, x0: f32, y0: f32, x1: f32, y1: f32) {
    pb.move_to(pt(b, x0, y0, s));
    pb.line_to(pt(b, x1, y1, s));
}

fn add_rect(pb: &mut PathBuilder, b: Bounds<Pixels>, s: f32, x: f32, y: f32, w: f32, h: f32) {
    pb.move_to(pt(b, x, y, s));
    pb.line_to(pt(b, x + w, y, s));
    pb.line_to(pt(b, x + w, y + h, s));
    pb.line_to(pt(b, x, y + h, s));
    pb.close();
}

fn add_circle(pb: &mut PathBuilder, b: Bounds<Pixels>, s: f32, cx: f32, cy: f32, r: f32) {
    let k = r * 0.552_284_8;
    pb.move_to(pt(b, cx + r, cy, s));
    pb.cubic_bezier_to(pt(b, cx, cy + r, s), pt(b, cx + r, cy + k, s), pt(b, cx + k, cy + r, s));
    pb.cubic_bezier_to(pt(b, cx - r, cy, s), pt(b, cx - k, cy + r, s), pt(b, cx - r, cy + k, s));
    pb.cubic_bezier_to(pt(b, cx, cy - r, s), pt(b, cx - r, cy - k, s), pt(b, cx - k, cy - r, s));
    pb.cubic_bezier_to(pt(b, cx + r, cy, s), pt(b, cx + k, cy - r, s), pt(b, cx + r, cy - k, s));
    pb.close();
}

/// Paints one of the 21 crisp 24×24 whiteboard toolbar icons via GPUI `PathBuilder`.
pub(super) fn wb_icon(icon: WbIcon, size_px: f32, color: Hsla) -> AnyElement {
    canvas(
        |_, _, _| {},
        move |bounds, _, window, _| {
            let side = f32::from(bounds.size.width).min(f32::from(bounds.size.height));
            if side <= 0.0 {
                return;
            }
            let s = side / 24.0;
            let mut pb = PathBuilder::stroke(px((1.75 * s).max(1.0)));
            match icon {
                WbIcon::Cursor => {
                    pb.move_to(pt(bounds, 5.0, 4.0, s));
                    pb.line_to(pt(bounds, 18.0, 11.0, s));
                    pb.line_to(pt(bounds, 12.0, 13.0, s));
                    pb.line_to(pt(bounds, 9.0, 19.0, s));
                    pb.close();
                }
                WbIcon::Hand => {
                    add_line(&mut pb, bounds, s, 8.0, 12.0, 8.0, 6.0);
                    add_line(&mut pb, bounds, s, 11.0, 11.0, 11.0, 4.5);
                    add_line(&mut pb, bounds, s, 14.0, 11.0, 14.0, 5.5);
                    add_line(&mut pb, bounds, s, 17.0, 12.0, 17.0, 7.5);
                    pb.move_to(pt(bounds, 6.0, 13.0, s));
                    pb.line_to(pt(bounds, 8.0, 19.5, s));
                    pb.line_to(pt(bounds, 16.0, 19.5, s));
                    pb.line_to(pt(bounds, 18.0, 12.0, s));
                }
                WbIcon::Text => {
                    add_line(&mut pb, bounds, s, 5.0, 6.0, 19.0, 6.0);
                    add_line(&mut pb, bounds, s, 12.0, 6.0, 12.0, 19.0);
                    add_line(&mut pb, bounds, s, 9.0, 19.0, 15.0, 19.0);
                }
                WbIcon::Frame => {
                    add_line(&mut pb, bounds, s, 4.0, 9.0, 20.0, 9.0);
                    add_line(&mut pb, bounds, s, 4.0, 15.0, 20.0, 15.0);
                    add_line(&mut pb, bounds, s, 9.0, 4.0, 9.0, 20.0);
                    add_line(&mut pb, bounds, s, 15.0, 4.0, 15.0, 20.0);
                }
                WbIcon::Card => {
                    add_rect(&mut pb, bounds, s, 4.0, 4.0, 16.0, 16.0);
                    pb.move_to(pt(bounds, 14.0, 20.0, s));
                    pb.line_to(pt(bounds, 14.0, 15.0, s));
                    pb.line_to(pt(bounds, 20.0, 15.0, s));
                }
                WbIcon::Sticky => {
                    add_rect(&mut pb, bounds, s, 4.0, 4.0, 16.0, 16.0);
                    add_line(&mut pb, bounds, s, 8.0, 10.0, 16.0, 10.0);
                    add_line(&mut pb, bounds, s, 8.0, 14.0, 13.0, 14.0);
                }
                WbIcon::Rect => {
                    add_rect(&mut pb, bounds, s, 4.0, 5.0, 16.0, 14.0);
                }
                WbIcon::Arrow => {
                    add_line(&mut pb, bounds, s, 5.0, 19.0, 19.0, 5.0);
                    pb.move_to(pt(bounds, 11.0, 5.0, s));
                    pb.line_to(pt(bounds, 19.0, 5.0, s));
                    pb.line_to(pt(bounds, 19.0, 13.0, s));
                }
                WbIcon::Timeline => {
                    pb.move_to(pt(bounds, 3.0, 16.0, s));
                    pb.cubic_bezier_to(pt(bounds, 21.0, 8.0, s), pt(bounds, 7.0, 10.0, s), pt(bounds, 17.0, 18.0, s));
                    add_circle(&mut pb, bounds, s, 6.0, 14.0, 2.0);
                    add_circle(&mut pb, bounds, s, 18.0, 10.0, 2.0);
                }
                WbIcon::Table => {
                    add_rect(&mut pb, bounds, s, 3.0, 5.0, 18.0, 14.0);
                    add_line(&mut pb, bounds, s, 3.0, 10.0, 21.0, 10.0);
                    add_line(&mut pb, bounds, s, 9.0, 5.0, 9.0, 19.0);
                    add_line(&mut pb, bounds, s, 15.0, 5.0, 15.0, 19.0);
                }
                WbIcon::Pen => {
                    pb.move_to(pt(bounds, 14.0, 4.0, s));
                    pb.line_to(pt(bounds, 20.0, 10.0, s));
                    pb.line_to(pt(bounds, 10.0, 20.0, s));
                    pb.line_to(pt(bounds, 4.0, 20.0, s));
                    pb.line_to(pt(bounds, 4.0, 14.0, s));
                    pb.close();
                }
                WbIcon::Highlighter => {
                    pb.move_to(pt(bounds, 9.0, 11.0, s));
                    pb.line_to(pt(bounds, 4.0, 16.0, s));
                    pb.line_to(pt(bounds, 4.0, 20.0, s));
                    pb.line_to(pt(bounds, 8.0, 20.0, s));
                    pb.line_to(pt(bounds, 13.0, 15.0, s));
                    pb.move_to(pt(bounds, 15.0, 5.0, s));
                    pb.line_to(pt(bounds, 19.0, 9.0, s));
                    pb.line_to(pt(bounds, 13.0, 15.0, s));
                    pb.line_to(pt(bounds, 9.0, 11.0, s));
                    pb.close();
                }
                WbIcon::Eraser => {
                    add_line(&mut pb, bounds, s, 7.0, 20.0, 18.0, 20.0);
                    pb.move_to(pt(bounds, 5.5, 14.5, s));
                    pb.line_to(pt(bounds, 14.0, 6.0, s));
                    pb.line_to(pt(bounds, 19.5, 11.5, s));
                    pb.line_to(pt(bounds, 13.0, 18.0, s));
                    pb.line_to(pt(bounds, 7.5, 18.0, s));
                    pb.close();
                }
                WbIcon::Sticker => {
                    add_circle(&mut pb, bounds, s, 12.0, 12.0, 9.0);
                    add_circle(&mut pb, bounds, s, 9.0, 10.0, 0.8);
                    add_circle(&mut pb, bounds, s, 15.0, 10.0, 0.8);
                    pb.move_to(pt(bounds, 8.5, 14.5, s));
                    pb.curve_to(pt(bounds, 15.5, 14.5, s), pt(bounds, 12.0, 17.5, s));
                }
                WbIcon::Undo => {
                    pb.move_to(pt(bounds, 9.0, 14.0, s));
                    pb.line_to(pt(bounds, 4.0, 9.0, s));
                    pb.line_to(pt(bounds, 9.0, 4.0, s));
                    pb.move_to(pt(bounds, 4.0, 9.0, s));
                    pb.line_to(pt(bounds, 14.0, 9.0, s));
                    pb.cubic_bezier_to(pt(bounds, 14.0, 20.0, s), pt(bounds, 20.0, 9.0, s), pt(bounds, 20.0, 20.0, s));
                    pb.line_to(pt(bounds, 11.0, 20.0, s));
                }
                WbIcon::Redo => {
                    pb.move_to(pt(bounds, 15.0, 14.0, s));
                    pb.line_to(pt(bounds, 20.0, 9.0, s));
                    pb.line_to(pt(bounds, 15.0, 4.0, s));
                    pb.move_to(pt(bounds, 20.0, 9.0, s));
                    pb.line_to(pt(bounds, 10.0, 9.0, s));
                    pb.cubic_bezier_to(pt(bounds, 10.0, 20.0, s), pt(bounds, 4.0, 9.0, s), pt(bounds, 4.0, 20.0, s));
                    pb.line_to(pt(bounds, 13.0, 20.0, s));
                }
                WbIcon::Minus => add_line(&mut pb, bounds, s, 5.0, 12.0, 19.0, 12.0),
                WbIcon::Plus => {
                    add_line(&mut pb, bounds, s, 12.0, 5.0, 12.0, 19.0);
                    add_line(&mut pb, bounds, s, 5.0, 12.0, 19.0, 12.0);
                }
                WbIcon::Fit => {
                    pb.move_to(pt(bounds, 4.0, 9.0, s));
                    pb.line_to(pt(bounds, 4.0, 5.0, s));
                    pb.line_to(pt(bounds, 8.0, 5.0, s));
                    pb.move_to(pt(bounds, 20.0, 9.0, s));
                    pb.line_to(pt(bounds, 20.0, 5.0, s));
                    pb.line_to(pt(bounds, 16.0, 5.0, s));
                    pb.move_to(pt(bounds, 4.0, 15.0, s));
                    pb.line_to(pt(bounds, 4.0, 19.0, s));
                    pb.line_to(pt(bounds, 8.0, 19.0, s));
                    pb.move_to(pt(bounds, 20.0, 15.0, s));
                    pb.line_to(pt(bounds, 20.0, 19.0, s));
                    pb.line_to(pt(bounds, 16.0, 19.0, s));
                }
                WbIcon::Minimap => {
                    add_rect(&mut pb, bounds, s, 3.0, 4.0, 18.0, 16.0);
                    add_rect(&mut pb, bounds, s, 11.0, 10.0, 7.0, 6.0);
                }
                WbIcon::Sketch => {
                    pb.move_to(pt(bounds, 14.5, 5.5, s));
                    pb.line_to(pt(bounds, 18.5, 9.5, s));
                    pb.line_to(pt(bounds, 10.0, 18.0, s));
                    pb.line_to(pt(bounds, 6.0, 18.0, s));
                    pb.line_to(pt(bounds, 6.0, 14.0, s));
                    pb.close();
                }
            }
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        },
    )
    .size(px(size_px))
    .into_any_element()
}

pub(super) fn elevated_bg(colors: &Palette) -> Hsla {
    if colors.dark { rgb(0x22201d).into() } else { rgb(0xffffff).into() }
}

pub(super) fn floating_pill(colors: &Palette) -> Div {
    div()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(3.0))
        .rounded(px(12.0))
        .border_1()
        .border_color(colors.border)
        .bg(elevated_bg(colors))
        .px(px(6.0))
        .py(px(4.0))
        .shadow_md()
}

pub(super) fn floating_card(colors: &Palette) -> Div {
    div()
        .rounded(px(12.0))
        .border_1()
        .border_color(colors.border)
        .bg(elevated_bg(colors))
        .shadow_lg()
}

pub(super) fn pill_divider(colors: &Palette) -> Div {
    div().w(px(1.0)).h(px(16.0)).mx(px(2.0)).bg(colors.border)
}

pub(super) fn pill_text_btn(id: &'static str, label: impl Into<SharedString>, active: bool, danger: bool, colors: &Palette) -> Stateful<Div> {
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
        .id(id)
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
        .child(label.into())
}

pub(super) fn pill_icon_text_btn(id: &'static str, label: impl Into<SharedString>, icon: WbIcon, active: bool, colors: &Palette) -> Stateful<Div> {
    let fg = if active { colors.text } else { colors.muted };
    let bg = if active { colors.selected } else { elevated_bg(colors) };
    let hover_bg = colors.hover;
    div()
        .id(id)
        .flex()
        .flex_row()
        .items_center()
        .gap(px(4.0))
        .rounded(px(7.0))
        .px(px(8.0))
        .py(px(4.0))
        .bg(bg)
        .cursor_pointer()
        .hover(move |s| s.bg(hover_bg))
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .child(wb_icon(icon, 13.0, fg))
        .child(
            div()
                .text_size(px(11.5))
                .font_weight(if active { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM })
                .text_color(fg)
                .child(label.into()),
        )
}

pub(super) fn pill_icon_btn(id: &'static str, icon: WbIcon, active: bool, disabled: bool, colors: &Palette) -> Stateful<Div> {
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
        .id(id)
        .size(px(26.0))
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(7.0))
        .bg(bg)
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .child(wb_icon(icon, 14.0, fg));
    if disabled {
        base
    } else {
        base.cursor_pointer().hover(move |s| s.bg(hover_bg))
    }
}

pub(super) fn ctx_item(id: &'static str, label: impl Into<SharedString>, danger: bool, colors: &Palette) -> Stateful<Div> {
    let hover_bg = colors.hover;
    div()
        .id(id)
        .rounded(px(6.0))
        .px(px(9.0))
        .py(px(5.0))
        .cursor_pointer()
        .hover(move |s| s.bg(hover_bg))
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .text_size(px(12.0))
        .text_color(if danger { colors.danger } else { colors.text })
        .child(label.into())
}

pub(super) fn hex_hsla(hex: u32) -> Hsla {
    rgb(hex).into()
}

pub(super) fn transparent() -> Hsla {
    hsla(0.0, 0.0, 0.0, 0.0)
}

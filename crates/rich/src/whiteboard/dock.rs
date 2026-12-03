use nsh_core::prelude::*;
use vibevalley_i18n::t_in;

use crate::engine::whiteboard::{
    BoardAction, MINIMAP_DEFAULT_HEIGHT, MINIMAP_DEFAULT_WIDTH, MinimapTransform, Point2, ShapeKind, Tool, paint_minimap_painter,
};
use crate::theme::AdaptiveUi;

use super::chrome::{
    ICON_ARROW, ICON_CARD, ICON_CURSOR, ICON_ERASER, ICON_FIT, ICON_FRAME, ICON_HAND, ICON_HIGHLIGHTER, ICON_MINIMAP, ICON_MINUS, ICON_PEN, ICON_PLUS,
    ICON_RECT, ICON_STICKER, ICON_STICKY, ICON_TABLE, ICON_TEXT, ICON_TIMELINE, floating_card, floating_pill, pill_divider, pill_icon_btn, pill_text_btn,
};
use super::state::{ToolKindTag, WbState, animations_disabled};

fn build_bottom_dock(st: &WbState) -> impl IntoElement {
    let st = st.clone();
    dynamic(move || {
        let snap = st.ui_snap.get();
        let ro = st.props.read_only.get();
        let l = st.loc_str();
        let is_en = l.starts_with("en");

        let mut dock = floating_pill()
            .test_id("wb-bottom-dock")
            .max_w(relative(1.0))
            .min_w(px(0.0))
            .gap(px(2.0))
            .px(px(6.0))
            .py(px(4.0))
            .flex_wrap()
            .child(pill_icon_btn(
                "wb-tool-select",
                &t_in(l.as_str(), "web.note.whiteboard.select", &[]),
                ICON_CURSOR,
                snap.tool == ToolKindTag::Select,
                false,
                {
                    let st = st.clone();
                    move || st.set_tool(Tool::Select)
                },
            ))
            .child(pill_icon_btn(
                "wb-tool-pan",
                &t_in(l.as_str(), "web.note.whiteboard.pan", &[]),
                ICON_HAND,
                snap.tool == ToolKindTag::Hand,
                false,
                {
                    let st = st.clone();
                    move || st.set_tool(Tool::Hand)
                },
            ));

        if !ro {
            dock = dock
                .child(pill_divider())
                .child(pill_icon_btn(
                    "wb-tool-text",
                    &t_in(l.as_str(), "web.note.whiteboard.text", &[]),
                    ICON_TEXT,
                    snap.tool == ToolKindTag::Text,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Text)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-add-frame",
                    &t_in(l.as_str(), "web.note.whiteboard.container", &[]),
                    ICON_FRAME,
                    snap.tool == ToolKindTag::Container,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Container)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-add-node",
                    &t_in(l.as_str(), "web.note.whiteboard.card", &[]),
                    ICON_CARD,
                    snap.tool == ToolKindTag::Card,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Card)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-sticky",
                    &t_in(l.as_str(), "web.note.whiteboard.sticky", &[]),
                    ICON_STICKY,
                    snap.tool == ToolKindTag::Sticky,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Sticky)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-rect",
                    &t_in(l.as_str(), "web.note.whiteboard.rect", &[]),
                    ICON_RECT,
                    snap.tool == ToolKindTag::Rect,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Shape(ShapeKind::Rect))
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-arrow",
                    &t_in(l.as_str(), "web.note.whiteboard.arrow", &[]),
                    ICON_ARROW,
                    snap.tool == ToolKindTag::Arrow,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Arrow)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-timeline",
                    &t_in(l.as_str(), "web.note.whiteboard.timeline", &[]),
                    ICON_TIMELINE,
                    snap.tool == ToolKindTag::Timeline,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Timeline)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-table",
                    if is_en { "Table" } else { "表格" },
                    ICON_TABLE,
                    snap.tool == ToolKindTag::Table,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Table)
                    },
                ))
                .child(pill_divider())
                .child(pill_icon_btn(
                    "wb-tool-pen",
                    &t_in(l.as_str(), "web.note.whiteboard.pen", &[]),
                    ICON_PEN,
                    snap.tool == ToolKindTag::Pen,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Pen)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-highlighter",
                    if is_en { "Highlighter" } else { "荧光笔" },
                    ICON_HIGHLIGHTER,
                    snap.tool == ToolKindTag::Highlighter,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Highlighter)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-eraser",
                    if is_en { "Eraser" } else { "橡皮擦" },
                    ICON_ERASER,
                    snap.tool == ToolKindTag::Eraser,
                    false,
                    {
                        let st = st.clone();
                        move || st.set_tool(Tool::Eraser)
                    },
                ))
                .child(pill_icon_btn(
                    "wb-tool-sticker",
                    &t_in(l.as_str(), "web.note.whiteboard.sticker", &[]),
                    ICON_STICKER,
                    st.sticker_picker_open.get() || snap.tool == ToolKindTag::Sticker,
                    false,
                    {
                        let st = st.clone();
                        move || {
                            st.template_picker_open.set(false);
                            st.sticker_picker_open.set(!st.sticker_picker_open.get_untracked());
                        }
                    },
                ));
        }

        dock = dock.child(pill_divider()).child(
            view()
                .test_id("wb-chat")
                .role(AccessibilityRole::Button)
                .flex_row()
                .items_center()
                .gap(px(4.0))
                .rounded(px(999.0))
                .bg(AdaptiveUi::ACCENT)
                .px(px(10.0))
                .py(px(4.0))
                .cursor_pointer()
                .active(|s| s.opacity(0.85))
                .on_press({
                    let st = st.clone();
                    move |_: &PressEvent| st.run_action(BoardAction::AskOrchestrator)
                })
                .child(
                    text(t_in(l.as_str(), "web.note.whiteboard.chatWithOrchestrator", &[]))
                        .text_size(px(11.5))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(AdaptiveColor {
                            light: rgb(0xfefefe).to_hsla(),
                            dark: rgb(0x151413).to_hsla(),
                        }),
                ),
        );

        dock.into_element()
    })
}

fn pan_from_minimap_pos(st: &WbState, minimap_pos: Point2, mw: f32, mh: f32, animate: bool) {
    let effs = {
        let mut ctrl = st.controller.borrow_mut();
        ctrl.smooth_animations = !animations_disabled();
        let vw_vh = st.viewport_size.get_untracked();
        let viewport = (f64::from(vw_vh.0.max(1.0)), f64::from(vw_vh.1.max(1.0)));
        let world_view = ctrl.camera.visible_world_rect(viewport.0, viewport.1);
        let xf = MinimapTransform::compute(ctrl.doc.content_bounds(), world_view, (mw, mh));
        let target = xf.pan_camera_to_minimap_point(minimap_pos, ctrl.camera, viewport);
        ctrl.pan_camera_to(target, animate)
    };
    st.dispatch_effects(effs, false, !animate);
}

fn build_zoom_bar(st: &WbState) -> impl IntoElement {
    let st = st.clone();
    dynamic(move || {
        let l = st.loc_str();
        let is_en = l.starts_with("en");
        let pct_label = format!("{}%", st.zoom_pct.get());
        floating_pill()
            .test_id("wb-zoom-bar")
            .rounded(px(10.0))
            .gap(px(2.0))
            .px(px(4.0))
            .py(px(3.0))
            .child(pill_icon_btn(
                "wb-zoom-out",
                &t_in(l.as_str(), "web.note.whiteboard.zoomOut", &[]),
                ICON_MINUS,
                false,
                false,
                {
                    let st = st.clone();
                    move || st.run_action(BoardAction::ZoomBy(-0.15))
                },
            ))
            .child(
                pill_text_btn("wb-zoom-reset", &pct_label, false, false, {
                    let st = st.clone();
                    move || st.run_action(BoardAction::ResetZoom)
                })
                .px(px(6.0)),
            )
            .child(pill_icon_btn(
                "wb-zoom-in",
                &t_in(l.as_str(), "web.note.whiteboard.zoomIn", &[]),
                ICON_PLUS,
                false,
                false,
                {
                    let st = st.clone();
                    move || st.run_action(BoardAction::ZoomBy(0.15))
                },
            ))
            .child(pill_divider())
            .child(pill_icon_btn(
                "wb-fit",
                &t_in(l.as_str(), "web.note.whiteboard.fitView", &[]),
                ICON_FIT,
                false,
                false,
                {
                    let st = st.clone();
                    move || st.run_action(BoardAction::FitToContent)
                },
            ))
            .child(pill_icon_btn(
                "wb-minimap-toggle",
                if is_en { "Minimap" } else { "缩略图" },
                ICON_MINIMAP,
                st.minimap_open.get(),
                false,
                {
                    let minimap_open = st.minimap_open;
                    let minimap_user_toggled = st.minimap_user_toggled.clone();
                    move || {
                        minimap_user_toggled.set(true);
                        minimap_open.set(!minimap_open.get_untracked());
                    }
                },
            ))
            .into_element()
    })
}

fn build_zoom_minimap_cluster(st: &WbState) -> View {
    let mw = MINIMAP_DEFAULT_WIDTH;
    let mh = MINIMAP_DEFAULT_HEIGHT;

    let minimap_panel = {
        let st = st.clone();
        dynamic(move || {
            if !st.minimap_open.get() {
                return view().into_element();
            }
            let st_paint = st.clone();
            let st_press = st.clone();
            let st_move = st.clone();
            let st_up = st.clone();
            let minimap_view = canvas(move || {
                let _ = st_paint.canvas_tick.get();
                let is_dark = dark();
                let vw_vh = st_paint.viewport_size.get();
                let ctrl = st_paint.controller.borrow();
                paint_minimap_painter(&ctrl.doc, &ctrl.lookup, ctrl.camera, vw_vh, (mw, mh), is_dark)
            })
            .test_id("wb-minimap")
            .w(px(mw))
            .h(px(mh))
            .cursor_pointer()
            .on_press_down(move |e: &PressEvent| {
                st_press.minimap_dragging.set(true);
                let pos = Point2::new(f64::from(e.position.x.0), f64::from(e.position.y.0));
                pan_from_minimap_pos(&st_press, pos, mw, mh, true);
            })
            .on_mouse_move(move |e: &MouseEvent| {
                if !st_move.minimap_dragging.get() {
                    return;
                }
                if e.pressed_button.is_none() {
                    st_move.minimap_dragging.set(false);
                    return;
                }
                let pos = Point2::new(f64::from(e.position.x.0), f64::from(e.position.y.0));
                pan_from_minimap_pos(&st_move, pos, mw, mh, false);
            })
            .on_mouse_up(move |_: &MouseEvent| {
                st_up.minimap_dragging.set(false);
            });
            floating_card()
                .test_id("wb-minimap-card")
                .mb(px(6.0))
                .p(px(3.0))
                .rounded(px(8.0))
                .child(minimap_view)
                .into_element()
        })
    };

    let zoom_bar = build_zoom_bar(st);

    view()
        .test_id("wb-zoom-hud")
        .flex_col()
        .items_end()
        .flex_shrink_0()
        .pointer_events(PointerEvents::BoxNone)
        .child(minimap_panel)
        .child(zoom_bar)
}

// Unified bottom HUD row: centers the tool dock on wide viewports while anchoring the
// Zoom + Minimap cluster cleanly in the bottom-right corner without overlapping on narrow viewports.
pub(super) fn build_bottom_hud(st: &WbState) -> View {
    let bottom_dock = build_bottom_dock(st);
    let zoom_cluster = build_zoom_minimap_cluster(st);
    view()
        .test_id("wb-bottom-hud")
        .absolute()
        .bottom(px(12.0))
        .left(px(12.0))
        .right(px(12.0))
        .flex_row()
        .items_end()
        .gap(px(8.0))
        .pointer_events(PointerEvents::BoxNone)
        .child(view().flex_1().min_w(px(0.0)).pointer_events(PointerEvents::BoxNone))
        .child(
            view()
                .flex_shrink(1.0)
                .min_w(px(0.0))
                .flex_row()
                .justify_center()
                .pointer_events(PointerEvents::BoxNone)
                .child(bottom_dock),
        )
        .child(
            view()
                .flex_1()
                .min_w(px(MINIMAP_DEFAULT_WIDTH + 8.0))
                .flex_row()
                .justify_end()
                .pointer_events(PointerEvents::BoxNone)
                .child(zoom_cluster),
        )
}

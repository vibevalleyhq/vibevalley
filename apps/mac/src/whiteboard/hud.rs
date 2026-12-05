//! Top-right HUD, bottom 14-tool icon Dock, contextual 8-color Style Bar, and Minimap + Zoom cluster.

use std::rc::Rc;

use gpui::{
    AnyElement, Context, FontWeight, InteractiveElement as _, IntoElement, MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent, ParentElement as _,
    StatefulInteractiveElement as _, Styled as _, canvas, div, px, rgb,
};
use vibevalley_core::i18n::t_in;
use vibevalley_whiteboard::engine::{
    AlignOp, ArrowCurve, BoardAction, DistributeAxis, ElementKind, GridStyle, MINIMAP_DEFAULT_HEIGHT, MINIMAP_DEFAULT_WIDTH, ShapeKind, StrokeStyle, Tool,
    WbFill, paint_minimap_painter,
};

use super::WhiteboardView;
use super::chrome::{WbIcon, floating_card, floating_pill, hex_hsla, pill_divider, pill_icon_btn, pill_icon_text_btn, pill_text_btn};
use crate::icon::{TOOLTIP_SHOW_DELAY, gpui_tooltip};
use crate::theme::Palette;

impl WhiteboardView {
    pub(super) fn render_top_right_hud(&self, colors: &Palette, cx: &mut Context<Self>) -> AnyElement {
        let locale = vibevalley_core::i18n::locale();
        let is_en = locale.starts_with("en");
        let count = self.controller.doc.elements.len();
        let count_txt = t_in(locale.as_str(), "web.note.whiteboard.elements", &[("n", count.into())]);
        let can_undo = self.controller.history.can_undo();
        let can_redo = self.controller.history.can_redo();
        let ro = self.read_only;

        let next_grid = match self.controller.doc.meta.grid {
            GridStyle::Architectural => GridStyle::Dots,
            GridStyle::Dots => GridStyle::None,
            GridStyle::None => GridStyle::Architectural,
        };
        let grid_lbl = match self.controller.doc.meta.grid {
            GridStyle::Architectural => {
                if is_en {
                    "Grid"
                } else {
                    "方格"
                }
            }
            GridStyle::Dots => {
                if is_en {
                    "Dots"
                } else {
                    "点阵"
                }
            }
            GridStyle::None => {
                if is_en {
                    "Plain"
                } else {
                    "纯白"
                }
            }
        };
        let sketch_on = self.controller.sketch_mode;

        let mut row = floating_pill(colors)
            .children(ro.then(|| {
                div()
                    .px(px(6.0))
                    .py(px(2.0))
                    .rounded(px(4.0))
                    .bg(colors.hover)
                    .text_size(px(11.0))
                    .font_weight(FontWeight::MEDIUM)
                    .text_color(colors.muted)
                    .child(if is_en { "Read-only" } else { "只读" })
            }))
            .child(
                div()
                    .text_size(px(11.5))
                    .font_weight(FontWeight::MEDIUM)
                    .text_color(colors.muted)
                    .px(px(6.0))
                    .child(count_txt),
            )
            .child(pill_divider(colors))
            .child(
                pill_icon_btn("wb-m-undo", WbIcon::Undo, false, !can_undo || ro, colors)
                    .tooltip(gpui_tooltip(if is_en { "Undo (⌘Z)" } else { "撤销 (⌘Z)" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            if can_undo && !ro {
                                this.run_action(BoardAction::Undo, cx);
                            }
                        }),
                    ),
            )
            .child(
                pill_icon_btn("wb-m-redo", WbIcon::Redo, false, !can_redo || ro, colors)
                    .tooltip(gpui_tooltip(if is_en { "Redo (⇧⌘Z)" } else { "重做 (⇧⌘Z)" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            if can_redo && !ro {
                                this.run_action(BoardAction::Redo, cx);
                            }
                        }),
                    ),
            )
            .child(pill_divider(colors))
            .child(pill_text_btn("wb-m-grid", grid_lbl, false, false, colors).on_mouse_down(
                MouseButton::Left,
                cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.run_action(BoardAction::SetGrid(next_grid), cx);
                }),
            ))
            .child(
                pill_icon_text_btn("wb-m-sketch", if is_en { "Sketch" } else { "手绘" }, WbIcon::Sketch, sketch_on, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.run_action(BoardAction::SetSketchMode(!sketch_on), cx);
                    }),
                ),
            );

        if !ro {
            row = row.child(pill_divider(colors)).child(
                pill_text_btn("wb-m-tpl", if is_en { "Templates" } else { "模板" }, self.template_picker_open, false, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.export_menu_open = false;
                        this.context_menu = None;
                        this.template_picker_open = !this.template_picker_open;
                        cx.notify();
                    }),
                ),
            );
        }

        row = row
            .child(pill_divider(colors))
            .child(pill_text_btn("wb-m-more", "⋯", self.export_menu_open, false, colors).on_mouse_down(
                MouseButton::Left,
                cx.listener(|this, _, _, cx| {
                    cx.stop_propagation();
                    this.template_picker_open = false;
                    this.context_menu = None;
                    this.export_menu_open = !this.export_menu_open;
                    cx.notify();
                }),
            ))
            .child(pill_divider(colors))
            .child(
                pill_text_btn(
                    "wb-m-inspector",
                    t_in(locale.as_str(), "web.note.whiteboard.inspector", &[]),
                    self.inspector_open,
                    false,
                    colors,
                )
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.inspector_open = !this.inspector_open;
                        cx.notify();
                    }),
                ),
            );

        div().absolute().top(px(12.0)).right(px(12.0)).child(row).into_any_element()
    }

    pub(super) fn render_style_bar(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        if self.controller.selection.is_empty() || self.read_only {
            return None;
        }
        let locale = vibevalley_core::i18n::locale();
        let is_en = locale.starts_with("en");
        let first_el = self.controller.selection.first().and_then(|id| self.controller.doc.element(id));
        let active_fill = first_el.and_then(|el| match &el.kind {
            ElementKind::Shape { fill, .. } | ElementKind::Container { fill, .. } | ElementKind::Table { fill, .. } => Some(fill.as_str()),
            ElementKind::Text { fill: Some(fill), .. } => Some(fill.as_str()),
            _ => None,
        });
        let is_arrow = first_el.is_some_and(|el| matches!(el.kind, ElementKind::Arrow { .. }));
        let active_curve = first_el.and_then(|el| match &el.kind {
            ElementKind::Arrow { curve, .. } => Some(*curve),
            _ => None,
        });
        let active_style = first_el.and_then(|el| match &el.kind {
            ElementKind::Arrow { style, .. } => Some(*style),
            _ => None,
        });
        let is_locked = first_el.is_some_and(|el| el.locked);

        let mut row = floating_pill(colors);
        for (fill, hex, id) in [
            (WbFill::Default, 0xfffdf9u32, "wb-m-fill-def"),
            (WbFill::Sun, 0xffe57fu32, "wb-m-fill-sun"),
            (WbFill::Peach, 0xf9ba7bu32, "wb-m-fill-peach"),
            (WbFill::Leaf, 0xcce6b6u32, "wb-m-fill-leaf"),
            (WbFill::Water, 0xcde2f8u32, "wb-m-fill-water"),
            (WbFill::Lavender, 0xdfd4f8u32, "wb-m-fill-lav"),
            (WbFill::Berry, 0xf8d0cau32, "wb-m-fill-berry"),
            (WbFill::Side, 0xf6f5f3u32, "wb-m-fill-side"),
        ] {
            let active = active_fill == Some(fill.as_str());
            let f = fill.clone();
            row = row.child(
                div()
                    .id(id)
                    .size(px(18.0))
                    .rounded_full()
                    .bg(hex_hsla(hex))
                    .border(if active { px(2.0) } else { px(1.0) })
                    .border_color(if active { colors.accent } else { colors.border })
                    .cursor_pointer()
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::SetFillSelection(f.clone()), cx);
                        }),
                    ),
            );
        }

        if is_arrow {
            row = row.child(pill_divider(colors));
            for (c, key, id) in [
                (ArrowCurve::Smooth, "web.note.whiteboard.curveSmooth", "wb-m-curve-s"),
                (ArrowCurve::Orthogonal, "web.note.whiteboard.curveOrthogonal", "wb-m-curve-o"),
                (ArrowCurve::Straight, "web.note.whiteboard.curveStraight", "wb-m-curve-l"),
            ] {
                row = row.child(
                    pill_text_btn(id, t_in(locale.as_str(), key, &[]), active_curve == Some(c), false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::SetArrowCurveSelection(c), cx);
                        }),
                    ),
                );
            }
            row = row.child(pill_divider(colors));
            for (st_val, key, id) in [
                (StrokeStyle::Solid, "web.note.whiteboard.styleSolid", "wb-m-st-solid"),
                (StrokeStyle::Dashed, "web.note.whiteboard.styleDashed", "wb-m-st-dash"),
            ] {
                row = row.child(
                    pill_text_btn(id, t_in(locale.as_str(), key, &[]), active_style == Some(st_val), false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::SetStrokeStyleSelection(st_val), cx);
                        }),
                    ),
                );
            }
        }

        if self.controller.selection.len() >= 2 {
            row = row
                .child(pill_divider(colors))
                .child(
                    pill_text_btn("wb-m-al", if is_en { "Align L" } else { "左对齐" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::Align(AlignOp::Left), cx);
                        }),
                    ),
                )
                .child(
                    pill_text_btn("wb-m-ac", if is_en { "Center" } else { "居中" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::Align(AlignOp::CenterH), cx);
                        }),
                    ),
                )
                .child(
                    pill_text_btn("wb-m-dh", if is_en { "Dist" } else { "等距" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::Distribute(DistributeAxis::Horizontal), cx);
                        }),
                    ),
                )
                .child(
                    pill_text_btn("wb-m-tidy", if is_en { "Tidy" } else { "整理" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::TidyGrid, cx);
                        }),
                    ),
                );
        }

        row = row
            .child(pill_divider(colors))
            .child(
                pill_text_btn("wb-m-dup", t_in(locale.as_str(), "web.note.whiteboard.duplicate", &[]), false, false, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.run_action(BoardAction::DuplicateSelection, cx);
                    }),
                ),
            )
            .child(
                pill_text_btn(
                    "wb-m-lock",
                    if is_locked {
                        if is_en { "Unlock" } else { "解锁" }
                    } else if is_en {
                        "Lock"
                    } else {
                        "锁定"
                    },
                    is_locked,
                    false,
                    colors,
                )
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.run_action(BoardAction::ToggleLockSelection, cx);
                    }),
                ),
            )
            .child(
                pill_text_btn(
                    "wb-m-del",
                    t_in(locale.as_str(), "web.note.whiteboard.deleteSelected", &[]),
                    false,
                    true,
                    colors,
                )
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.run_action(BoardAction::DeleteSelection, cx);
                    }),
                ),
            );

        Some(
            div()
                .absolute()
                .bottom(px(56.0))
                .left_0()
                .right_0()
                .flex()
                .justify_center()
                .child(row)
                .into_any_element(),
        )
    }

    pub(super) fn render_bottom_dock(&self, colors: &Palette, cx: &mut Context<Self>) -> AnyElement {
        let locale = vibevalley_core::i18n::locale();
        let active_tool = self.controller.tool.clone();
        let ro = self.read_only;

        let is_en = locale.starts_with("en");
        let tool_btn = |id: &'static str, icon: WbIcon, tip_en: &'static str, tip_zh: &'static str, tool: Tool, cx: &mut Context<Self>| {
            let is_active = active_tool == tool;
            pill_icon_btn(id, icon, is_active, false, colors)
                .tooltip(gpui_tooltip(if is_en { tip_en } else { tip_zh }, colors))
                .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        let _ = this.controller.set_tool(tool.clone());
                        this.bump_frame();
                        cx.notify();
                    }),
                )
        };

        let mut dock = floating_pill(colors)
            .gap(px(2.0))
            .px(px(6.0))
            .py(px(4.0))
            .child(tool_btn("wb-m-t-sel", WbIcon::Cursor, "Select (V)", "选择 (V)", Tool::Select, cx))
            .child(tool_btn("wb-m-t-hand", WbIcon::Hand, "Hand / Pan (H)", "抓手拖拽 (H)", Tool::Hand, cx));

        if !ro {
            dock = dock
                .child(pill_divider(colors))
                .child(tool_btn("wb-m-t-text", WbIcon::Text, "Text (T)", "文本 (T)", Tool::Text, cx))
                .child(tool_btn("wb-m-t-frame", WbIcon::Frame, "Frame (F)", "分区框架 (F)", Tool::Container, cx))
                .child(tool_btn("wb-m-t-card", WbIcon::Card, "Card", "卡片", Tool::Card, cx))
                .child(tool_btn("wb-m-t-sticky", WbIcon::Sticky, "Sticky note (S)", "便签 (S)", Tool::Sticky, cx))
                .child(tool_btn(
                    "wb-m-t-rect",
                    WbIcon::Rect,
                    "Rectangle (R)",
                    "矩形 (R)",
                    Tool::Shape(ShapeKind::Rect),
                    cx,
                ))
                .child(tool_btn(
                    "wb-m-t-arrow",
                    WbIcon::Arrow,
                    "Arrow / Connector (A)",
                    "连线箭头 (A)",
                    Tool::Arrow,
                    cx,
                ))
                .child(tool_btn("wb-m-t-tl", WbIcon::Timeline, "Timeline", "时间轴", Tool::Timeline, cx))
                .child(tool_btn("wb-m-t-tbl", WbIcon::Table, "Table", "表格", Tool::Table, cx))
                .child(pill_divider(colors))
                .child(tool_btn("wb-m-t-pen", WbIcon::Pen, "Pen (P)", "画笔 (P)", Tool::Pen, cx))
                .child(tool_btn("wb-m-t-hi", WbIcon::Highlighter, "Highlighter", "荧光笔", Tool::Highlighter, cx))
                .child(tool_btn("wb-m-t-era", WbIcon::Eraser, "Eraser (E)", "橡皮擦 (E)", Tool::Eraser, cx))
                .child(tool_btn(
                    "wb-m-t-stk",
                    WbIcon::Sticker,
                    "Sticker",
                    "贴纸",
                    Tool::Sticker("rocket".to_owned()),
                    cx,
                ));
        }

        let ask_label = t_in(locale.as_str(), "web.note.whiteboard.chatWithOrchestrator", &[]);
        let live_label = t_in(locale.as_str(), "web.note.whiteboard.meeting.liveAssistant", &[]);
        dock = dock
            .child(pill_divider(colors))
            .child(
                div()
                    .id("wb-m-ask")
                    .flex()
                    .flex_row()
                    .items_center()
                    .rounded_full()
                    .bg(colors.accent)
                    .px(px(10.0))
                    .py(px(4.0))
                    .cursor_pointer()
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::AskOrchestrator, cx);
                        }),
                    )
                    .text_size(px(11.5))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(if colors.dark { rgb(0x151413) } else { rgb(0xfefefe) })
                    .child(ask_label),
            )
            .child(
                div()
                    .id("wb-m-live-assistant")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(5.0))
                    .rounded_full()
                    .border_1()
                    .border_color(colors.border)
                    .bg(colors.surface)
                    .hover(|s| s.bg(colors.hover))
                    .px(px(10.0))
                    .py(px(3.5))
                    .cursor_pointer()
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            if !this.note_id.is_empty() {
                                cx.emit(super::WhiteboardEvent::StartLiveAssistant { note_id: this.note_id.clone() });
                            }
                        }),
                    )
                    .child(div().size(px(6.0)).rounded_full().bg(colors.accent))
                    .text_size(px(11.5))
                    .font_weight(FontWeight::MEDIUM)
                    .text_color(colors.text)
                    .child(live_label),
            );

        div()
            .absolute()
            .bottom(px(12.0))
            .left_0()
            .right_0()
            .flex()
            .justify_center()
            .child(dock)
            .into_any_element()
    }

    pub(super) fn render_zoom_minimap_cluster(&self, vw_vh: (f32, f32), colors: &Palette, cx: &mut Context<Self>) -> AnyElement {
        let zoom_pct = (self.controller.camera.zoom * 100.0).round() as u32;
        let frame_gen = self.frame_gen;
        let dark = colors.dark;
        let minimap_open = self.minimap_open;

        let minimap_el = minimap_open.then(|| {
            let mm_drawing = Rc::new(
                paint_minimap_painter(
                    &self.controller.doc,
                    &self.controller.lookup,
                    self.controller.camera,
                    vw_vh,
                    (MINIMAP_DEFAULT_WIDTH, MINIMAP_DEFAULT_HEIGHT),
                    dark,
                )
                .finish(),
            );
            let mm_surface = Rc::clone(&self.minimap_surface);
            let mm_bounds_cell = Rc::clone(&self.minimap_bounds);
            let mm_canvas = canvas(
                move |bounds, _, _| {
                    mm_bounds_cell.set(Some(bounds));
                },
                move |bounds, _, window, _| {
                    mm_surface.borrow_mut().paint_drawing(&mm_drawing, frame_gen, bounds, window);
                },
            )
            .w(px(MINIMAP_DEFAULT_WIDTH))
            .h(px(MINIMAP_DEFAULT_HEIGHT));

            floating_card(colors)
                .id("wb-metal-minimap")
                .mb(px(6.0))
                .p(px(3.0))
                .rounded(px(8.0))
                .cursor_pointer()
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, e: &MouseDownEvent, _, cx| {
                        cx.stop_propagation();
                        this.minimap_dragging = true;
                        let pos = this.minimap_local(e.position);
                        this.pan_from_minimap(pos, cx);
                    }),
                )
                .on_mouse_move(cx.listener(|this, e: &MouseMoveEvent, _, cx| {
                    if !this.minimap_dragging {
                        return;
                    }
                    if e.pressed_button != Some(MouseButton::Left) {
                        this.minimap_dragging = false;
                        return;
                    }
                    cx.stop_propagation();
                    let pos = this.minimap_local(e.position);
                    this.pan_from_minimap(pos, cx);
                }))
                .on_mouse_up(
                    MouseButton::Left,
                    cx.listener(|this, _: &MouseUpEvent, _, _| {
                        this.minimap_dragging = false;
                    }),
                )
                .child(mm_canvas)
        });

        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let zoom_bar = floating_pill(colors)
            .rounded(px(10.0))
            .gap(px(2.0))
            .px(px(4.0))
            .py(px(3.0))
            .child(
                pill_icon_btn("wb-m-zout", WbIcon::Minus, false, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Zoom out" } else { "缩小" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::ZoomBy(-0.15), cx);
                        }),
                    ),
            )
            .child(
                pill_text_btn("wb-m-zrst", format!("{zoom_pct}%"), false, false, colors)
                    .px(px(6.0))
                    .tooltip(gpui_tooltip(if is_en { "Reset zoom (100%)" } else { "重置缩放 (100%)" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::ResetZoom, cx);
                        }),
                    ),
            )
            .child(
                pill_icon_btn("wb-m-zin", WbIcon::Plus, false, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Zoom in" } else { "放大" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::ZoomBy(0.15), cx);
                        }),
                    ),
            )
            .child(pill_divider(colors))
            .child(
                pill_icon_btn("wb-m-fit", WbIcon::Fit, false, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Fit to content" } else { "自适应全览" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.run_action(BoardAction::FitToContent, cx);
                        }),
                    ),
            )
            .child(
                pill_icon_btn("wb-m-mm", WbIcon::Minimap, minimap_open, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Toggle minimap" } else { "切换小地图" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.minimap_open = !this.minimap_open;
                            cx.notify();
                        }),
                    ),
            );

        div()
            .absolute()
            .bottom(px(12.0))
            .right(px(12.0))
            .flex()
            .flex_col()
            .items_end()
            .children(minimap_el)
            .child(zoom_bar)
            .into_any_element()
    }
}

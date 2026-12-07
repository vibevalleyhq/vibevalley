//! Bottom 14-tool icon Dock, contextual 8-color Style Bar, and Minimap + Zoom cluster.

use std::rc::Rc;

use super::WhiteboardView;
use super::chrome::{WbIcon, floating_card, floating_pill, pill_divider, pill_icon_btn, pill_text_btn};
use super::vdp_bridge::{WbControlId, bounds_probe};
use crate::kit::strings::{is_en, tr};
use crate::kit::{TOOLTIP_SHOW_DELAY, ThemePalette, gpui_tooltip};
use gpui::{
    AnyElement, Context, FontWeight, InteractiveElement as _, IntoElement, MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent, ParentElement as _,
    StatefulInteractiveElement as _, Styled as _, canvas, div, px, rgb,
};
use v_whiteboard::engine::{
    AlignOp, ArrowCurve, BoardAction, DistributeAxis, ElementKind, GridStyle, MINIMAP_DEFAULT_HEIGHT, MINIMAP_DEFAULT_WIDTH, ShapeKind, StrokeStyle, Tool,
    WbFill, WhiteboardPalette, paint_minimap_painter,
};

impl WhiteboardView {
    pub(super) fn render_history_bar(&self, colors: &ThemePalette, cx: &mut Context<Self>) -> Option<AnyElement> {
        if self.read_only {
            return None;
        }
        let is_en = is_en();
        let bounds = &self.control_bounds;
        let can_undo = self.controller.history.can_undo();
        let can_redo = self.controller.history.can_redo();
        let bar = floating_pill(colors)
            .id("wb-m-history")
            .rounded(px(10.0))
            .gap(px(2.0))
            .px(px(4.0))
            .py(px(3.0))
            .child(
                pill_text_btn(WbControlId::Undo, bounds, "↩", false, false, colors)
                    .px(px(7.0))
                    .opacity(if can_undo { 1.0 } else { 0.35 })
                    .tooltip(gpui_tooltip(if is_en { "Undo (⌘Z)" } else { "撤销 (⌘Z)" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::Undo, cx);
                        }),
                    ),
            )
            .child(
                pill_text_btn(WbControlId::Redo, bounds, "↪", false, false, colors)
                    .px(px(7.0))
                    .opacity(if can_redo { 1.0 } else { 0.35 })
                    .tooltip(gpui_tooltip(if is_en { "Redo (⇧⌘Z)" } else { "重做 (⇧⌘Z)" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::Redo, cx);
                        }),
                    ),
            );
        Some(div().absolute().top(px(12.0)).left(px(12.0)).child(bar).into_any_element())
    }

    pub(super) fn render_style_bar(&self, colors: &ThemePalette, cx: &mut Context<Self>) -> Option<AnyElement> {
        if self.controller.selection.is_empty() || self.read_only {
            return None;
        }
        let is_en = is_en();
        let bounds = &self.control_bounds;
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

        let wb_pal = WhiteboardPalette::for_mode(colors.dark);
        let mut row = floating_pill(colors);
        for (fill, id) in [
            (WbFill::Default, WbControlId::FillDefault),
            (WbFill::Sun, WbControlId::FillSun),
            (WbFill::Peach, WbControlId::FillPeach),
            (WbFill::Leaf, WbControlId::FillLeaf),
            (WbFill::Water, WbControlId::FillWater),
            (WbFill::Lavender, WbControlId::FillLavender),
            (WbFill::Berry, WbControlId::FillBerry),
            (WbFill::Side, WbControlId::FillSide),
        ] {
            let active = active_fill == Some(fill.as_str());
            let tone = wb_pal.tone(&fill);
            let swatch_bg = gpui::hsla(tone.fill.h, tone.fill.s, tone.fill.l, tone.fill.a);
            let f = fill.clone();
            row = row.child(
                div()
                    .id(id.as_str())
                    .relative()
                    .size(px(22.0))
                    .rounded_full()
                    .bg(swatch_bg)
                    .border(if active { px(2.0) } else { px(1.0) })
                    .border_color(if active { colors.accent } else { colors.border })
                    .cursor_pointer()
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::SetFillSelection(f.clone()), cx);
                        }),
                    )
                    .child(bounds_probe(id, bounds)),
            );
        }

        if is_arrow {
            row = row.child(pill_divider(colors));
            for (c, key, fallback, id) in [
                (ArrowCurve::Smooth, "web.note.whiteboard.curveSmooth", "Smooth", WbControlId::CurveSmooth),
                (
                    ArrowCurve::Orthogonal,
                    "web.note.whiteboard.curveOrthogonal",
                    "Elbow",
                    WbControlId::CurveOrthogonal,
                ),
                (
                    ArrowCurve::Straight,
                    "web.note.whiteboard.curveStraight",
                    "Straight",
                    WbControlId::CurveStraight,
                ),
            ] {
                row = row.child(
                    pill_text_btn(id, bounds, tr(key, fallback), active_curve == Some(c), false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::SetArrowCurveSelection(c), cx);
                        }),
                    ),
                );
            }
            row = row.child(pill_divider(colors));
            for (st_val, key, fallback, id) in [
                (StrokeStyle::Solid, "web.note.whiteboard.styleSolid", "Solid", WbControlId::StrokeSolid),
                (StrokeStyle::Dashed, "web.note.whiteboard.styleDashed", "Dashed", WbControlId::StrokeDashed),
            ] {
                row = row.child(
                    pill_text_btn(id, bounds, tr(key, fallback), active_style == Some(st_val), false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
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
                    pill_text_btn(WbControlId::AlignLeft, bounds, if is_en { "Align L" } else { "左对齐" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::Align(AlignOp::Left), cx);
                        }),
                    ),
                )
                .child(
                    pill_text_btn(WbControlId::AlignCenter, bounds, if is_en { "Center" } else { "居中" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::Align(AlignOp::CenterH), cx);
                        }),
                    ),
                )
                .child(
                    pill_text_btn(WbControlId::DistributeH, bounds, if is_en { "Dist" } else { "等距" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::Distribute(DistributeAxis::Horizontal), cx);
                        }),
                    ),
                )
                .child(
                    pill_text_btn(WbControlId::TidyGrid, bounds, if is_en { "Tidy" } else { "整理" }, false, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::TidyGrid, cx);
                        }),
                    ),
                );
        }

        row = row
            .child(pill_divider(colors))
            .child(
                pill_text_btn(
                    WbControlId::Duplicate,
                    bounds,
                    tr("web.note.whiteboard.duplicate", "Duplicate"),
                    false,
                    false,
                    colors,
                )
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.prepare_hud_action(cx);
                        this.run_action(BoardAction::DuplicateSelection, cx);
                    }),
                ),
            )
            .child(
                pill_text_btn(
                    WbControlId::Lock,
                    bounds,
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
                        this.prepare_hud_action(cx);
                        this.run_action(BoardAction::ToggleLockSelection, cx);
                    }),
                ),
            )
            .child(
                pill_text_btn(
                    WbControlId::Delete,
                    bounds,
                    tr("web.note.whiteboard.deleteSelected", "Delete"),
                    false,
                    true,
                    colors,
                )
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.prepare_hud_action(cx);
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

    pub(super) fn render_bottom_dock(&self, colors: &ThemePalette, cx: &mut Context<Self>) -> AnyElement {
        let active_tool = self.controller.tool.clone();
        let ro = self.read_only;
        let bounds = &self.control_bounds;

        let is_en = is_en();
        let tool_btn = |id: WbControlId, icon: WbIcon, tip_en: &'static str, tip_zh: &'static str, tool: Tool, cx: &mut Context<Self>| {
            let is_active = active_tool == tool;
            pill_icon_btn(id, bounds, icon, is_active, false, colors)
                .tooltip(gpui_tooltip(if is_en { tip_en } else { tip_zh }, colors))
                .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.prepare_hud_action(cx);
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
            .child(tool_btn(WbControlId::ToolSelect, WbIcon::Cursor, "Select (V)", "选择 (V)", Tool::Select, cx))
            .child(tool_btn(WbControlId::ToolHand, WbIcon::Hand, "Hand / Pan (H)", "抓手拖拽 (H)", Tool::Hand, cx));

        if !ro {
            dock = dock
                .child(pill_divider(colors))
                .child(tool_btn(WbControlId::ToolText, WbIcon::Text, "Text (T)", "文本 (T)", Tool::Text, cx))
                .child(tool_btn(
                    WbControlId::ToolContainer,
                    WbIcon::Frame,
                    "Frame (F)",
                    "分区框架 (F)",
                    Tool::Container,
                    cx,
                ))
                .child(tool_btn(WbControlId::ToolCard, WbIcon::Card, "Card", "卡片", Tool::Card, cx))
                .child(tool_btn(
                    WbControlId::ToolSticky,
                    WbIcon::Sticky,
                    "Sticky note (S)",
                    "便签 (S)",
                    Tool::Sticky,
                    cx,
                ))
                .child(tool_btn(
                    WbControlId::ToolRect,
                    WbIcon::Rect,
                    "Rectangle (R)",
                    "矩形 (R)",
                    Tool::Shape(ShapeKind::Rect),
                    cx,
                ))
                .child(tool_btn(
                    WbControlId::ToolArrow,
                    WbIcon::Arrow,
                    "Arrow / Connector (A)",
                    "连线箭头 (A)",
                    Tool::Arrow,
                    cx,
                ))
                .child(tool_btn(WbControlId::ToolTimeline, WbIcon::Timeline, "Timeline", "时间轴", Tool::Timeline, cx))
                .child(tool_btn(WbControlId::ToolTable, WbIcon::Table, "Table", "表格", Tool::Table, cx))
                .child(pill_divider(colors))
                .child(tool_btn(WbControlId::ToolPen, WbIcon::Pen, "Pen (P)", "画笔 (P)", Tool::Pen, cx))
                .child(tool_btn(
                    WbControlId::ToolHighlighter,
                    WbIcon::Highlighter,
                    "Highlighter",
                    "荧光笔",
                    Tool::Highlighter,
                    cx,
                ))
                .child(tool_btn(WbControlId::ToolEraser, WbIcon::Eraser, "Eraser (E)", "橡皮擦 (E)", Tool::Eraser, cx))
                .child(tool_btn(
                    WbControlId::ToolSticker,
                    WbIcon::Sticker,
                    "Sticker",
                    "贴纸",
                    Tool::Sticker("rocket".to_owned()),
                    cx,
                ));
        }

        let is_en = crate::kit::strings::is_en();
        let ask_label = if !self.ask_label.is_empty() {
            self.ask_label.clone()
        } else if is_en {
            "Ask".to_owned()
        } else {
            "提问".to_owned()
        };
        let live_label = if !self.live_label.is_empty() {
            self.live_label.clone()
        } else {
            match (self.live_phase.as_str(), self.live_muted) {
                ("live", true) => if is_en { "Muted" } else { "已静音" }.to_owned(),
                ("connecting", _) => if is_en { "Connecting…" } else { "连接中…" }.to_owned(),
                ("reconnecting", _) => if is_en { "Reconnecting…" } else { "重连中…" }.to_owned(),
                _ => if is_en { "Live" } else { "实时" }.to_owned(),
            }
        };
        let (live_dot, live_border, live_bg) = match (self.live_phase.as_str(), self.live_muted) {
            ("live", true) => (colors.danger, colors.danger, colors.surface),
            ("live", false) => (colors.success, colors.success, colors.hover),
            ("connecting" | "reconnecting", _) => (colors.warning, colors.warning, colors.surface),
            _ => (colors.accent, colors.border, colors.surface),
        };
        dock = dock
            .child(pill_divider(colors))
            .child(
                div()
                    .id(WbControlId::AskOrchestrator.as_str())
                    .relative()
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
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::AskOrchestrator, cx);
                        }),
                    )
                    .text_size(px(11.5))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(if colors.dark { rgb(0x151413) } else { rgb(0xfefefe) })
                    .child(bounds_probe(WbControlId::AskOrchestrator, bounds))
                    .child(ask_label),
            )
            .child(
                div()
                    .id(WbControlId::LiveAssistant.as_str())
                    .relative()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(5.0))
                    .rounded_full()
                    .border_1()
                    .border_color(live_border)
                    .bg(live_bg)
                    .hover(|s| s.bg(colors.hover))
                    .px(px(10.0))
                    .py(px(3.5))
                    .cursor_pointer()
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            if !this.note_id.is_empty() {
                                cx.emit(super::WhiteboardEvent::StartLiveVoice { note_id: this.note_id.clone() });
                            }
                        }),
                    )
                    .child(bounds_probe(WbControlId::LiveAssistant, bounds))
                    .child(div().size(px(6.0)).rounded_full().bg(live_dot))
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

    pub(super) fn render_zoom_minimap_cluster(&self, vw_vh: (f32, f32), colors: &ThemePalette, cx: &mut Context<Self>) -> AnyElement {
        let zoom_pct = (self.controller.camera.zoom * 100.0).round() as u32;
        let frame_gen = self.frame_gen;
        let dark = colors.dark;
        let minimap_open = self.minimap_open;
        let bounds = &self.control_bounds;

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
            let mm_ctrl_bounds = Rc::clone(bounds);
            let mm_canvas = canvas(
                move |b, _, _| {
                    mm_bounds_cell.set(Some(b));
                    mm_ctrl_bounds.borrow_mut().insert(WbControlId::Minimap, b);
                },
                move |b, _, window, _| {
                    mm_surface.borrow_mut().paint_drawing(&mm_drawing, frame_gen, b, window);
                },
            )
            .w(px(MINIMAP_DEFAULT_WIDTH))
            .h(px(MINIMAP_DEFAULT_HEIGHT));

            floating_card(colors)
                .id(WbControlId::Minimap.as_str())
                .mb(px(6.0))
                .p(px(3.0))
                .rounded(px(8.0))
                .cursor_pointer()
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, e: &MouseDownEvent, _, cx| {
                        cx.stop_propagation();
                        this.prepare_hud_action(cx);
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

        let is_en = is_en();
        let zoom_bar = floating_pill(colors)
            .rounded(px(10.0))
            .gap(px(2.0))
            .px(px(4.0))
            .py(px(3.0))
            .child(
                pill_icon_btn(WbControlId::ZoomOut, bounds, WbIcon::Minus, false, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Zoom out" } else { "缩小" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::ZoomBy(-0.25), cx);
                        }),
                    ),
            )
            .child(
                pill_text_btn(WbControlId::ZoomReset, bounds, format!("{zoom_pct}%"), false, false, colors)
                    .px(px(6.0))
                    .tooltip(gpui_tooltip(if is_en { "Reset zoom (100%)" } else { "重置缩放 (100%)" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::ResetZoom, cx);
                        }),
                    ),
            )
            .child(
                pill_icon_btn(WbControlId::ZoomIn, bounds, WbIcon::Plus, false, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Zoom in" } else { "放大" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::ZoomBy(0.25), cx);
                        }),
                    ),
            )
            .child(pill_divider(colors))
            .child(
                pill_icon_btn(WbControlId::FitToContent, bounds, WbIcon::Fit, false, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Fit to content" } else { "自适应全览" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            this.run_action(BoardAction::FitToContent, cx);
                        }),
                    ),
            )
            .child(
                pill_text_btn(
                    WbControlId::CycleGrid,
                    bounds,
                    match self.controller.doc.meta.grid {
                        GridStyle::Architectural => "#",
                        GridStyle::Dots => "∷",
                        GridStyle::None => "□",
                    },
                    self.controller.doc.meta.grid != GridStyle::None,
                    false,
                    colors,
                )
                .px(px(6.0))
                .tooltip(gpui_tooltip(if is_en { "Cycle grid style" } else { "切换背景网格" }, colors))
                .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.prepare_hud_action(cx);
                        let next = match this.controller.doc.meta.grid {
                            GridStyle::Architectural => GridStyle::Dots,
                            GridStyle::Dots => GridStyle::None,
                            GridStyle::None => GridStyle::Architectural,
                        };
                        this.run_action(BoardAction::SetGrid(next), cx);
                    }),
                ),
            )
            .child(
                pill_text_btn(WbControlId::ToggleSketch, bounds, "✎", self.controller.sketch_mode, false, colors)
                    .px(px(6.0))
                    .tooltip(gpui_tooltip(if is_en { "Toggle sketch mode" } else { "切换手绘风格" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
                            let next = !this.controller.sketch_mode;
                            this.run_action(BoardAction::SetSketchMode(next), cx);
                        }),
                    ),
            )
            .child(
                pill_icon_btn(WbControlId::ToggleMinimap, bounds, WbIcon::Minimap, minimap_open, false, colors)
                    .tooltip(gpui_tooltip(if is_en { "Toggle minimap" } else { "切换小地图" }, colors))
                    .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.prepare_hud_action(cx);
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

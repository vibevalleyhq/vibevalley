//! Template popover, export menu, right-click context menu, double-click inline editor,
//! and collapsible right-side Inspector drawer for [`super::WhiteboardView`].

use gpui::{AnyElement, Context, FontWeight, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Styled as _, div, px};
use vibevalley_core::i18n::t_in;
use vibevalley_whiteboard::engine::{BoardAction, ElementKind, ExportFormat, TemplateKind, WbFill, ZOrderDir};

use super::WhiteboardView;
use super::chrome::{ctx_item, elevated_bg, floating_card, hex_hsla, pill_text_btn};
use crate::theme::Palette;

impl WhiteboardView {
    pub(super) fn render_template_popover(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.template_picker_open || self.read_only {
            return None;
        }
        let locale = vibevalley_core::i18n::locale();
        let is_en = locale.starts_with("en");
        let items = [
            (
                TemplateKind::Timeline,
                t_in(locale.as_str(), "web.note.whiteboard.templateTimeline", &[]),
                "wb-m-tpl-tl",
            ),
            (
                TemplateKind::Workshop,
                if is_en { "Launch Workshop" } else { "启动工作坊" }.to_owned(),
                "wb-m-tpl-ws",
            ),
            (
                TemplateKind::Architecture,
                t_in(locale.as_str(), "web.note.whiteboard.templateArchitecture", &[]),
                "wb-m-tpl-arch",
            ),
            (
                TemplateKind::UserJourney,
                if is_en { "User Journey" } else { "用户旅程图" }.to_owned(),
                "wb-m-tpl-uj",
            ),
            (
                TemplateKind::Quadrant,
                if is_en { "2x2 Quadrant" } else { "四象限矩阵" }.to_owned(),
                "wb-m-tpl-q",
            ),
            (
                TemplateKind::Comparison,
                if is_en { "Comparison Table" } else { "方案对比表" }.to_owned(),
                "wb-m-tpl-cmp",
            ),
        ];
        let mut panel = floating_card(colors).w(px(200.0)).p(px(6.0)).flex().flex_col().gap(px(2.0));
        for (kind, name, id) in items {
            panel = panel.child(ctx_item(id, name, false, colors).on_mouse_down(
                MouseButton::Left,
                cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.template_picker_open = false;
                    this.run_action(BoardAction::ApplyTemplate(kind, is_en), cx);
                }),
            ));
        }
        Some(div().absolute().top(px(52.0)).right(px(120.0)).child(panel).into_any_element())
    }

    pub(super) fn render_export_popover(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.export_menu_open {
            return None;
        }
        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let panel = floating_card(colors)
            .w(px(176.0))
            .p(px(5.0))
            .flex()
            .flex_col()
            .gap(px(2.0))
            .child(
                ctx_item("wb-m-exp-svg", if is_en { "Export SVG" } else { "导出 SVG" }, false, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.export_menu_open = false;
                        this.run_action(BoardAction::Export(ExportFormat::Svg), cx);
                    }),
                ),
            )
            .child(
                ctx_item("wb-m-exp-json", if is_en { "Export JSON" } else { "导出 JSON" }, false, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.export_menu_open = false;
                        this.run_action(BoardAction::Export(ExportFormat::Json), cx);
                    }),
                ),
            )
            .child(
                ctx_item("wb-m-exp-jc", if is_en { "Export JSON Canvas" } else { "导出 JSON Canvas" }, false, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.export_menu_open = false;
                        this.run_action(BoardAction::Export(ExportFormat::JsonCanvas), cx);
                    }),
                ),
            );
        Some(div().absolute().top(px(52.0)).right(px(80.0)).child(panel).into_any_element())
    }

    pub(super) fn render_context_menu(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        let cm = self.context_menu?;
        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let mut menu = floating_card(colors).w(px(190.0)).p(px(5.0)).flex().flex_col().gap(px(2.0));
        if cm.has_selection && !self.read_only {
            menu = menu
                .child(
                    ctx_item("wb-m-ctx-dup", if is_en { "Duplicate" } else { "复制所选" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::DuplicateSelection, cx);
                        }),
                    ),
                )
                .child(
                    ctx_item("wb-m-ctx-front", if is_en { "Bring to Front" } else { "置于顶层" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::Reorder(ZOrderDir::Front), cx);
                        }),
                    ),
                )
                .child(
                    ctx_item("wb-m-ctx-back", if is_en { "Send to Back" } else { "置于底层" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::Reorder(ZOrderDir::Back), cx);
                        }),
                    ),
                )
                .child(ctx_item("wb-m-ctx-grp", if is_en { "Group" } else { "编组" }, false, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.context_menu = None;
                        this.run_action(BoardAction::GroupSelection, cx);
                    }),
                ))
                .child(
                    ctx_item("wb-m-ctx-ungrp", if is_en { "Ungroup" } else { "取消编组" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::UngroupSelection, cx);
                        }),
                    ),
                )
                .child(
                    ctx_item("wb-m-ctx-wrap", if is_en { "Wrap in Section" } else { "包进分区容器" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::WrapInContainer(if is_en { "Section" } else { "分区" }.to_owned()), cx);
                        }),
                    ),
                )
                .child(ctx_item("wb-m-ctx-del", if is_en { "Delete" } else { "删除" }, true, colors).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        this.context_menu = None;
                        this.run_action(BoardAction::DeleteSelection, cx);
                    }),
                ));
        } else {
            menu = menu
                .child(
                    ctx_item("wb-m-ctx-fit", if is_en { "Fit to Content" } else { "适应画布" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::FitToContent, cx);
                        }),
                    ),
                )
                .child(
                    ctx_item("wb-m-ctx-all", if is_en { "Select All" } else { "全选元素" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::SelectAll, cx);
                        }),
                    ),
                );
        }
        Some(div().absolute().left(px(cm.x)).top(px(cm.y)).child(menu).into_any_element())
    }

    pub(super) fn render_inline_editor(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        let edit = self.inline_edit.as_ref()?;
        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let el = self.controller.doc.element(&edit.id)?;
        let world_r = el.bbox(&self.controller.lookup);
        let tl = self
            .controller
            .camera
            .world_to_screen(vibevalley_whiteboard::engine::Point2::new(world_r.x, world_r.y));
        let x = (tl.x as f32).max(16.0);
        let y = (tl.y as f32).max(52.0);
        let editing_body = edit.editing_body;

        let card = floating_card(colors)
            .w(px(280.0))
            .p(px(10.0))
            .flex()
            .flex_col()
            .gap(px(6.0))
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_between()
                    .child(
                        div()
                            .text_size(px(11.0))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(colors.muted)
                            .child(if is_en {
                                "Edit Text (Tab switches field)"
                            } else {
                                "编辑文本（Tab 切换标题/正文）"
                            }),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .gap(px(4.0))
                            .child(
                                pill_text_btn("wb-m-ed-cancel", if is_en { "Esc" } else { "取消" }, false, false, colors).on_mouse_down(
                                    MouseButton::Left,
                                    cx.listener(|this, _, _, cx| {
                                        cx.stop_propagation();
                                        this.inline_edit = None;
                                        this.bump_frame();
                                        cx.notify();
                                    }),
                                ),
                            )
                            .child(
                                pill_text_btn("wb-m-ed-save", if is_en { "Save" } else { "保存" }, true, false, colors).on_mouse_down(
                                    MouseButton::Left,
                                    cx.listener(|this, _, _, cx| {
                                        cx.stop_propagation();
                                        this.commit_inline_edit(cx);
                                    }),
                                ),
                            ),
                    ),
            )
            .child(
                div()
                    .id("wb-m-ed-title")
                    .px(px(8.0))
                    .py(px(5.0))
                    .rounded(px(6.0))
                    .border_1()
                    .border_color(if !editing_body { colors.accent } else { colors.border })
                    .bg(colors.surface)
                    .text_size(px(12.5))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(colors.text)
                    .cursor_pointer()
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            if let Some(ed) = &mut this.inline_edit {
                                ed.editing_body = false;
                                cx.notify();
                            }
                        }),
                    )
                    .child(if edit.title.is_empty() {
                        if is_en { "Title..." } else { "输入标题..." }.to_owned()
                    } else if !editing_body {
                        format!("{}|", edit.title)
                    } else {
                        edit.title.clone()
                    }),
            )
            .child(
                div()
                    .id("wb-m-ed-body")
                    .px(px(8.0))
                    .py(px(5.0))
                    .min_h(px(42.0))
                    .rounded(px(6.0))
                    .border_1()
                    .border_color(if editing_body { colors.accent } else { colors.border })
                    .bg(colors.surface)
                    .text_size(px(11.5))
                    .text_color(colors.muted)
                    .cursor_pointer()
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            if let Some(ed) = &mut this.inline_edit {
                                ed.editing_body = true;
                                cx.notify();
                            }
                        }),
                    )
                    .child(if edit.body.is_empty() {
                        if is_en { "Details..." } else { "输入说明..." }.to_owned()
                    } else if editing_body {
                        format!("{}|", edit.body)
                    } else {
                        edit.body.clone()
                    }),
            );

        Some(div().absolute().left(px(x)).top(px(y)).child(card).into_any_element())
    }

    pub(super) fn render_inspector_drawer(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.inspector_open {
            return None;
        }
        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let selected_el = self.controller.selection.first().and_then(|id| self.controller.doc.element(id));

        let mut body = div().flex().flex_col().gap(px(10.0)).p(px(12.0));
        if let Some(el) = selected_el {
            let r = el.bbox(&self.controller.lookup);
            let kind_lbl = match &el.kind {
                ElementKind::Shape { shape, .. } => format!("{shape:?}"),
                ElementKind::Container { .. } => "Container".to_owned(),
                ElementKind::Text { .. } => "Text".to_owned(),
                ElementKind::Arrow { .. } => "Arrow".to_owned(),
                ElementKind::Timeline { .. } => "Timeline".to_owned(),
                ElementKind::Table { .. } => "Table".to_owned(),
                ElementKind::Path { .. } => "Path".to_owned(),
                ElementKind::Image { .. } => "Image".to_owned(),
                ElementKind::Sticker { .. } => "Sticker".to_owned(),
                ElementKind::Svg { .. } => "SVG".to_owned(),
                ElementKind::HtmlEmbed { .. } => "Embed".to_owned(),
                ElementKind::Claim { .. } => "Claim".to_owned(),
            };
            body = body
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(4.0))
                        .child(div().text_size(px(11.0)).text_color(colors.muted).child(kind_lbl))
                        .child(
                            div()
                                .text_size(px(13.0))
                                .font_weight(FontWeight::SEMIBOLD)
                                .text_color(colors.text)
                                .child(el.primary_label().to_owned()),
                        )
                        .child(
                            div()
                                .text_size(px(11.0))
                                .text_color(colors.muted)
                                .child(format!("x: {:.0}  y: {:.0}  w: {:.0}  h: {:.0}", r.x, r.y, r.w, r.h)),
                        ),
                )
                .children((!self.read_only).then(|| {
                    let mut sw = div().flex().flex_row().flex_wrap().gap(px(6.0));
                    for (fill, hex, id) in [
                        (WbFill::Default, 0xfffdf9u32, "wb-i-f-def"),
                        (WbFill::Sun, 0xffe57fu32, "wb-i-f-sun"),
                        (WbFill::Peach, 0xf9ba7bu32, "wb-i-f-peach"),
                        (WbFill::Leaf, 0xcce6b6u32, "wb-i-f-leaf"),
                        (WbFill::Water, 0xcde2f8u32, "wb-i-f-water"),
                        (WbFill::Lavender, 0xdfd4f8u32, "wb-i-f-lav"),
                        (WbFill::Berry, 0xf8d0cau32, "wb-i-f-berry"),
                        (WbFill::Side, 0xf6f5f3u32, "wb-i-f-side"),
                    ] {
                        let f = fill.clone();
                        sw = sw.child(
                            div()
                                .id(id)
                                .size(px(20.0))
                                .rounded_full()
                                .bg(hex_hsla(hex))
                                .border_1()
                                .border_color(colors.border)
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
                    sw
                }));
        } else {
            body = body.child(div().text_size(px(11.5)).text_color(colors.muted).child(if is_en {
                "Select an element to inspect"
            } else {
                "选中元素查看属性"
            }));
        }

        let mut list = div().flex().flex_col().gap(px(3.0));
        for (idx, el) in self.controller.doc.elements.iter().take(40).enumerate() {
            let id = el.id.clone();
            let selected = self.controller.selection.contains(&id);
            let hover_bg = colors.hover;
            list = list.child(
                div()
                    .id(("wb-insp-el", idx))
                    .px(px(8.0))
                    .py(px(4.0))
                    .rounded(px(6.0))
                    .bg(if selected { colors.selected } else { elevated_bg(colors) })
                    .cursor_pointer()
                    .hover(move |s| s.bg(hover_bg))
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.controller.selection = vec![id.clone()];
                            if !this.note_id.is_empty() {
                                cx.emit(super::WhiteboardEvent::ViewportContext(this.voice_viewport_context()));
                            }
                            this.bump_frame();
                            cx.notify();
                        }),
                    )
                    .text_size(px(11.5))
                    .text_color(if selected { colors.text } else { colors.muted })
                    .child(el.primary_label().to_owned()),
            );
        }

        body = body
            .child(div().h(px(1.0)).bg(colors.border))
            .child(
                div()
                    .text_size(px(11.0))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(colors.muted)
                    .child(if is_en { "Elements" } else { "画布元素" }),
            )
            .child(list);

        Some(
            div()
                .w(px(256.0))
                .h_full()
                .flex_none()
                .border_l_1()
                .border_color(colors.border)
                .bg(elevated_bg(colors))
                .overflow_hidden()
                .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .child(body)
                .into_any_element(),
        )
    }
}

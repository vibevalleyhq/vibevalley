//! Right-click context menu overlay for [`super::WhiteboardView`].

use gpui::{AnyElement, Context, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Styled as _, div, px};
use vibevalley_whiteboard::engine::{BoardAction, ZOrderDir};

use super::WhiteboardView;
use super::chrome::{ctx_item, floating_card};
use crate::theme::Palette;

impl WhiteboardView {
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
}

//! Right-click context menu overlay for [`super::WhiteboardView`].

use gpui::{AnyElement, Context, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Styled as _, div, px};
use v_whiteboard::engine::{BoardAction, ZOrderDir};

use super::WhiteboardView;
use super::chrome::{ctx_item, floating_card};
use super::vdp_bridge::WbControlId;
use crate::theme::Palette;

const MENU_WIDTH: f32 = 190.0;
const ITEM_HEIGHT: f32 = 30.0;

impl WhiteboardView {
    pub(super) fn render_context_menu(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        let cm = self.context_menu?;
        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let bounds = &self.control_bounds;
        let mut menu = floating_card(colors).w(px(MENU_WIDTH)).p(px(5.0)).flex().flex_col().gap(px(2.0));
        let mut item_count = 0usize;

        if cm.has_selection && !self.read_only {
            let can_group = self.controller.selection.len() >= 2;
            let can_ungroup = self
                .controller
                .selection
                .iter()
                .filter_map(|id| self.controller.doc.element(id))
                .any(|el| el.group_id.is_some());

            menu = menu
                .child(
                    ctx_item(WbControlId::CtxDuplicate, bounds, if is_en { "Duplicate" } else { "复制所选" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::DuplicateSelection, cx);
                        }),
                    ),
                )
                .child(
                    ctx_item(WbControlId::CtxFront, bounds, if is_en { "Bring to Front" } else { "置于顶层" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::Reorder(ZOrderDir::Front), cx);
                        }),
                    ),
                )
                .child(
                    ctx_item(WbControlId::CtxBack, bounds, if is_en { "Send to Back" } else { "置于底层" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::Reorder(ZOrderDir::Back), cx);
                        }),
                    ),
                );
            item_count += 3;

            if can_group {
                menu = menu.child(
                    ctx_item(WbControlId::CtxGroup, bounds, if is_en { "Group" } else { "编组" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::GroupSelection, cx);
                        }),
                    ),
                );
                item_count += 1;
            }
            if can_ungroup {
                menu = menu.child(
                    ctx_item(WbControlId::CtxUngroup, bounds, if is_en { "Ungroup" } else { "取消编组" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::UngroupSelection, cx);
                        }),
                    ),
                );
                item_count += 1;
            }

            menu = menu
                .child(
                    ctx_item(
                        WbControlId::CtxWrap,
                        bounds,
                        if is_en { "Wrap in Section" } else { "包进分区容器" },
                        false,
                        colors,
                    )
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::WrapInContainer(if is_en { "Section" } else { "分区" }.to_owned()), cx);
                        }),
                    ),
                )
                .child(
                    ctx_item(WbControlId::CtxDelete, bounds, if is_en { "Delete" } else { "删除" }, true, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::DeleteSelection, cx);
                        }),
                    ),
                );
            item_count += 2;
        } else {
            menu = menu
                .child(
                    ctx_item(WbControlId::CtxFit, bounds, if is_en { "Fit to Content" } else { "适应画布" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::FitToContent, cx);
                        }),
                    ),
                )
                .child(
                    ctx_item(WbControlId::CtxSelectAll, bounds, if is_en { "Select All" } else { "全选元素" }, false, colors).on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.context_menu = None;
                            this.run_action(BoardAction::SelectAll, cx);
                        }),
                    ),
                );
            item_count += 2;
        }

        // Clamp inside stage bounds so right-clicking near right/bottom edges never clips the menu.
        let est_h = (item_count as f32) * ITEM_HEIGHT + 14.0;
        let (x, y) = if let Some(stage) = self.stage_bounds.get() {
            let max_x = (f32::from(stage.size.width) - MENU_WIDTH - 12.0).max(12.0);
            let max_y = (f32::from(stage.size.height) - est_h - 12.0).max(12.0);
            (cm.x.clamp(12.0, max_x), cm.y.clamp(12.0, max_y))
        } else {
            (cm.x.max(12.0), cm.y.max(12.0))
        };

        Some(div().absolute().left(px(x)).top(px(y)).child(menu).into_any_element())
    }
}

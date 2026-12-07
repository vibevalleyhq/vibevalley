//! Pane entity variants, titlebar geometry constants, and terminal display title
//! delegation. Shell layout rendering lives in `crate::shell::pane_layout`.

use gpui::{AnyElement, App, Entity, FocusHandle, Focusable, IntoElement};

use crate::hosted::HostedView;
use crate::hosted::adapters::detail_pane::DetailView;
use crate::hosted::adapters::diorama::DioramaView;
use crate::hosted::adapters::markdown_pane::MarkdownView;
use crate::platform::host::types::shell_name;
use v_gpui::diff::DiffView;
use v_gpui::viewer::FileViewer;

pub(crate) const TITLEBAR_HEIGHT: f32 = 36.0;
pub(crate) const WINDOW_DRAG_SLOP: f32 = 3.0;

pub(crate) fn is_titlebar_hit(y: f32) -> bool {
    (0.0..TITLEBAR_HEIGHT).contains(&y)
}

pub(crate) fn exceeded_window_drag_slop(origin: (f32, f32), current: (f32, f32)) -> bool {
    (current.0 - origin.0).abs() > WINDOW_DRAG_SLOP || (current.1 - origin.1).abs() > WINDOW_DRAG_SLOP
}

#[derive(Clone)]
pub enum PaneEntity {
    File(Entity<FileViewer>),
    Markdown(Entity<MarkdownView>),
    Detail(Entity<DetailView>),
    Diff(Entity<DiffView>),
    Hosted(Entity<HostedView>),
    Diorama(Entity<DioramaView>),
}

impl PaneEntity {
    pub fn focus_handle(&self, cx: &App) -> FocusHandle {
        match self {
            PaneEntity::File(v) => v.read(cx).focus_handle(cx),
            PaneEntity::Markdown(v) => v.read(cx).focus_handle(cx),
            PaneEntity::Detail(v) => v.read(cx).focus_handle(cx),
            PaneEntity::Diff(v) => v.read(cx).focus_handle(cx),
            PaneEntity::Hosted(view) => view.read(cx).focus_handle(cx),
            PaneEntity::Diorama(v) => v.read(cx).focus_handle(cx),
        }
    }

    pub(crate) fn element(&self) -> AnyElement {
        match self {
            PaneEntity::File(v) => v.clone().into_any_element(),
            PaneEntity::Markdown(v) => v.clone().into_any_element(),
            PaneEntity::Detail(v) => v.clone().into_any_element(),
            PaneEntity::Diff(v) => v.clone().into_any_element(),
            PaneEntity::Hosted(view) => view.clone().into_any_element(),
            PaneEntity::Diorama(v) => v.clone().into_any_element(),
        }
    }
}

/// Resolves a terminal tab's display title via `v_term::title::resolve_terminal_name`.
pub fn terminal_name(t: &v_gpui::terminal::TerminalView) -> String {
    let status = t.terminal_status();
    v_term::title::resolve_terminal_name(t.link_title(), t.osc_title(), t.running_command(), &status, &shell_name())
}

#[cfg(test)]
mod tests {
    #[test]
    fn titlebar_hit_uses_strict_half_open_36px_strip() {
        assert!(!super::is_titlebar_hit(-0.1));
        assert!(super::is_titlebar_hit(0.0));
        assert!(super::is_titlebar_hit(18.0));
        assert!(super::is_titlebar_hit(35.99));
        assert!(!super::is_titlebar_hit(36.0));
        assert!(!super::is_titlebar_hit(40.0));
        assert!(!super::is_titlebar_hit(f32::NAN));
    }

    #[test]
    fn window_drag_slop_requires_movement_beyond_3px_threshold() {
        let origin = (100.0, 18.0);
        assert!(!super::exceeded_window_drag_slop(origin, (100.0, 18.0)));
        assert!(!super::exceeded_window_drag_slop(origin, (103.0, 21.0)));
        assert!(!super::exceeded_window_drag_slop(origin, (97.0, 15.0)));
        assert!(super::exceeded_window_drag_slop(origin, (103.1, 18.0)));
        assert!(super::exceeded_window_drag_slop(origin, (100.0, 14.9)));
    }
}

use super::{should_mount_inspector, should_raise_workbench_overlay, should_start_sidebar, visible_pane_tabs};
use vibevalley_workspace::{Axis, Layout, PaneKind};

#[test]
fn lazy_inspector_mounts_only_when_workspace_inspector_open_and_viewport_wide() {
    assert!(!should_mount_inspector(false, true, 1440.0));
    assert!(!should_mount_inspector(true, false, 1440.0));
    assert!(!should_mount_inspector(true, true, 1039.0));
    assert!(should_mount_inspector(true, true, 1040.0));
    assert!(should_mount_inspector(true, true, 1440.0));
}

#[test]
fn modal_overlay_raises_workbench_only_over_native_surfaces() {
    assert!(!should_raise_workbench_overlay(false, false, false));
    assert!(!should_raise_workbench_overlay(false, true, false));
    assert!(!should_raise_workbench_overlay(false, false, true));
    assert!(!should_raise_workbench_overlay(true, false, false));
    assert!(should_raise_workbench_overlay(true, true, false));
    assert!(should_raise_workbench_overlay(true, false, true));
    assert!(should_raise_workbench_overlay(true, true, true));
}

fn file_tab(path: &str) -> PaneKind {
    PaneKind::File { path: path.into() }
}

/// regression: an HTML preview's native web view stayed on screen after switching to another tab.
#[test]
fn only_active_tabs_of_a_shown_workspace_count_as_visible() {
    let mut layout = Layout::new();
    let html = layout.add_tab(None, file_tab("index.html"));
    let other = layout.add_tab(None, file_tab("src/main.rs"));
    let visible = visible_pane_tabs(Some(&layout), true);
    assert!(visible.contains(&other));
    assert!(!visible.contains(&html), "a background tab in the same group is hidden");

    layout.activate(html);
    let (_, right) = layout.split(layout.focused, Axis::Horizontal, file_tab("README.md")).unwrap();
    let visible = visible_pane_tabs(Some(&layout), true);
    assert!(visible.contains(&right), "the active tab of every split group is drawn");
    assert!(visible.contains(&html));

    assert!(
        visible_pane_tabs(Some(&layout), false).is_empty(),
        "an overlay or another surface hides every pane"
    );
    assert!(visible_pane_tabs(None, true).is_empty());
}

#[test]
fn sidebar_engine_starts_only_when_the_workspace_shows_the_sidebar() {
    assert!(!should_start_sidebar(false, false));
    assert!(!should_start_sidebar(false, true), "the workbench pages never show the workspace sidebar");
    assert!(!should_start_sidebar(true, false), "a hidden sidebar needs no engine");
    assert!(should_start_sidebar(true, true));
}

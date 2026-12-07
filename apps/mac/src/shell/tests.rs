use super::overlays::inspector::{SurfaceSyncDecision, surface_sync_decision};
use super::pane_layout::compute_tab_drop_index;
use super::{
    should_ensure_workspace_panes, should_mount_inspector, should_raise_workbench_overlay, should_start_sidebar, should_warm_workspace_projects,
    visible_pane_tabs,
};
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
fn hidden_inspector_outside_workspace_or_narrow_viewport_schedules_release() {
    assert_eq!(
        surface_sync_decision(should_mount_inspector(false, true, 1440.0), true),
        SurfaceSyncDecision::ScheduleRelease,
        "leaving /workspace while inspector_open stays true must schedule VM release"
    );
    assert_eq!(
        surface_sync_decision(should_mount_inspector(true, true, 900.0), true),
        SurfaceSyncDecision::ScheduleRelease,
        "narrowing below inspector minimum width must schedule VM release"
    );
    assert_eq!(
        surface_sync_decision(should_mount_inspector(false, true, 1440.0), false),
        SurfaceSyncDecision::Idle,
        "booting off /workspace does not allocate an inspector VM"
    );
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

    assert_eq!(
        surface_sync_decision(should_start_sidebar(false, true), false),
        SurfaceSyncDecision::Idle,
        "booting off /workspace allocates no sidebar view"
    );
    assert_eq!(
        surface_sync_decision(should_start_sidebar(true, true), false),
        SurfaceSyncDecision::Mount,
        "entering /workspace with sidebar visible lazily mounts the sidebar"
    );
    assert_eq!(
        surface_sync_decision(should_start_sidebar(false, true), true),
        SurfaceSyncDecision::ScheduleRelease,
        "leaving /workspace schedules sidebar VM release"
    );
    assert_eq!(
        surface_sync_decision(should_start_sidebar(true, false), true),
        SurfaceSyncDecision::ScheduleRelease,
        "hiding the sidebar schedules sidebar VM release"
    );
}

#[test]
fn workspace_panes_are_not_instantiated_until_workspace_is_shown() {
    assert!(!should_ensure_workspace_panes(false));
    assert!(should_ensure_workspace_panes(true));
}

#[test]
fn workspace_project_indexing_and_git_summaries_defer_until_workspace_is_shown() {
    assert!(!should_warm_workspace_projects(false));
    assert!(should_warm_workspace_projects(true));
}

#[test]
fn tab_drag_drop_reorders_within_group_and_moves_across_splits() {
    let mut layout = Layout::new();
    let a = layout.add_tab(None, file_tab("a.rs"));
    let b = layout.add_tab(None, file_tab("b.rs"));
    let c = layout.add_tab(None, file_tab("c.rs"));
    let g1 = layout.focused;

    // Drag c (index 2) onto left edge of a (index 0) -> [c, a, b]
    let (from_g, from_i) = layout.locate(c).unwrap();
    let idx = compute_tab_drop_index(from_g, from_i, g1, 0);
    assert!(layout.move_tab(c, g1, idx));
    let ids: Vec<_> = layout.group(g1).unwrap().tabs.iter().map(|t| t.id).collect();
    assert_eq!(ids, vec![c, a, b]);

    // Drag c (index 0) onto left edge of b (index 2) -> [a, c, b]
    let (from_g, from_i) = layout.locate(c).unwrap();
    let idx = compute_tab_drop_index(from_g, from_i, g1, 2);
    assert!(layout.move_tab(c, g1, idx));
    let ids: Vec<_> = layout.group(g1).unwrap().tabs.iter().map(|t| t.id).collect();
    assert_eq!(ids, vec![a, c, b]);

    // Drag a (index 0) to trailing tail (len = 3) -> [c, b, a]
    assert!(layout.move_tab(a, g1, 3));
    let ids: Vec<_> = layout.group(g1).unwrap().tabs.iter().map(|t| t.id).collect();
    assert_eq!(ids, vec![c, b, a]);

    // Cross-group drag into a split pane
    let (g2, d) = layout.split(g1, Axis::Horizontal, file_tab("d.rs")).unwrap();
    let (from_g, from_i) = layout.locate(b).unwrap();
    let idx = compute_tab_drop_index(from_g, from_i, g2, 0);
    assert!(layout.move_tab(b, g2, idx));
    let g2_ids: Vec<_> = layout.group(g2).unwrap().tabs.iter().map(|t| t.id).collect();
    assert_eq!(g2_ids, vec![b, d]);
}

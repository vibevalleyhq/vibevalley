use super::overlays::inspector::{SurfaceSyncDecision, surface_sync_decision};
use super::pane_layout::compute_tab_drop_index;
use super::{should_ensure_workspace_panes, should_raise_workbench_overlay, should_start_sidebar, should_warm_workspace_projects, visible_pane_tabs};
use vibevalley_workspace::{Layout, PaneKind};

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

/// regression: an HTML preview's native web view stayed on screen after switching to another companion tab or session.
#[test]
fn only_active_tabs_of_a_shown_workspace_count_as_visible() {
    let mut layout = Layout::new();
    let chat = layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
    let html = layout.open_companion(file_tab("index.html")).unwrap();
    let other = layout.open_companion(file_tab("src/main.rs")).unwrap();
    let visible = visible_pane_tabs(Some(&layout), true);
    assert!(visible.contains(&chat), "active session chat stays visible on the left");
    assert!(visible.contains(&other), "active companion tab is visible on the right");
    assert!(!visible.contains(&html), "inactive companion tab is hidden");

    layout.collapse_companion();
    let visible = visible_pane_tabs(Some(&layout), true);
    assert!(visible.contains(&chat));
    assert!(!visible.contains(&other), "collapsing companion pane hides right tab");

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
fn tab_drag_drop_reorders_within_session_companion_strip() {
    let mut layout = Layout::new();
    layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
    let a = layout.open_companion(file_tab("a.rs")).unwrap();
    let b = layout.open_companion(file_tab("b.rs")).unwrap();
    let c = layout.open_companion(file_tab("c.rs")).unwrap();

    // Drag c (index 2) onto left edge of a (index 0) -> [c, a, b]
    let idx = compute_tab_drop_index(2, 0);
    assert!(layout.move_companion_tab(c, idx));
    let ids: Vec<_> = layout.active_session().unwrap().companions.iter().map(|t| t.id).collect();
    assert_eq!(ids, vec![c, a, b]);

    // Drag c (index 0) onto left edge of b (index 2) -> [a, c, b]
    let idx = compute_tab_drop_index(0, 2);
    assert!(layout.move_companion_tab(c, idx));
    let ids: Vec<_> = layout.active_session().unwrap().companions.iter().map(|t| t.id).collect();
    assert_eq!(ids, vec![a, c, b]);

    // Drag a (index 0) to trailing tail (len = 3) -> [c, b, a]
    assert!(layout.move_companion_tab(a, 3));
    let ids: Vec<_> = layout.active_session().unwrap().companions.iter().map(|t| t.id).collect();
    assert_eq!(ids, vec![c, b, a]);
}

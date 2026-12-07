//! Tier 2 — UI-level composite GPUI widgets (pane chrome, external-editor menu,
//! and pure-Rust `nsh` view host helpers).

pub mod chrome;
pub mod editor_menu;
pub mod nsh_host;

pub use chrome::{doc_skeleton, error_card, pane_header, split_display_path};
pub use editor_menu::{EditorOption, EditorProvider, EditorTarget, EditorToolbarState, editor_popover, install_editor_provider};
pub use nsh_host::{ensure_ui_sets, install_nsh_host, spawn_rust_app_view, sync_app_view_dark, sync_app_view_font_scale, views_data_dir};

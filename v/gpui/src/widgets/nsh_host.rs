//! Shared host helpers for mounting `nsh_platform_gpui::App` roots inside GPUI
//! with synchronized light/dark appearance and UI font scale.

use std::path::PathBuf;
use std::sync::OnceLock;

use gpui::{App, AppContext as _, Entity, Window};
use nsh_platform_gpui::{App as NshApp, AppOptions, AppView, Appearance};

static ENSURE_UI_SETS: OnceLock<fn()> = OnceLock::new();
static VIEWS_DATA_DIR: OnceLock<fn() -> PathBuf> = OnceLock::new();

/// Registers the host application's `nsh` UI-set initializer and view data directory once at startup.
pub fn install_nsh_host(ensure_ui_sets: fn(), views_data_dir: fn() -> PathBuf) {
    let _ = ENSURE_UI_SETS.set(ensure_ui_sets);
    let _ = VIEWS_DATA_DIR.set(views_data_dir);
}

pub fn ensure_ui_sets() {
    if let Some(f) = ENSURE_UI_SETS.get() {
        f();
    }
}

pub fn views_data_dir() -> Option<PathBuf> {
    VIEWS_DATA_DIR.get().map(|f| f())
}

/// Spawns an [`AppView`] hosting `nsh_app` (e.g. `NshApp::Rust(root)` for zero-JS native views)
/// with initial dark/light appearance and UI font scale applied.
pub fn spawn_rust_app_view(nsh_app: NshApp, data_dir: Option<PathBuf>, dark: bool, ui_font_size: f32, window: &mut Window, cx: &mut App) -> Entity<AppView> {
    let options = AppOptions {
        appearance: Appearance::System,
        data_dir,
        ..Default::default()
    };
    cx.new(|cx| {
        let app = AppView::new(options, window, cx);
        app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx);
        let scale = ui_font_size / 13.0;
        if (scale - 1.0).abs() > 0.01 {
            app.set_font_scale(Some(scale), cx);
        }
        app.load(nsh_app);
        app
    })
}

/// Synchronizes light/dark appearance on a hosted [`AppView`].
pub fn sync_app_view_dark(app: &Entity<AppView>, dark: bool, cx: &mut App) {
    app.update(cx, |app, cx| {
        app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx);
    });
}

/// Synchronizes UI font scale on a hosted [`AppView`].
pub fn sync_app_view_font_scale(app: &Entity<AppView>, ui_font_size: f32, cx: &mut App) {
    let scale = ui_font_size / 13.0;
    let opt = ((scale - 1.0).abs() > 0.01).then_some(scale);
    app.update(cx, |app, cx| {
        app.set_font_scale(opt, cx);
    });
}

#![forbid(unsafe_code)]
//! Interactive whiteboard engine and native `VvWhiteboard` UI component (`"vibevalley/whiteboard"`).

pub mod engine;
pub mod ui;

use nsh_core::element::Registry;

pub use engine::stickers::{clear_sticker_cache, sticker_cache_stats};
pub use ui::{
    VvWhiteboard, VvWhiteboardBatchEvent, VvWhiteboardChatEvent, VvWhiteboardCursorEvent, VvWhiteboardElement, VvWhiteboardEvent, VvWhiteboardExportEvent,
    VvWhiteboardPresence, VvWhiteboardPresenceViewport, VvWhiteboardProps, VvWhiteboardSelectionEvent, VvWhiteboardViewportEvent, VvWhiteboardWrite,
    vv_whiteboard,
};

/// JS module specifier passed to `nativeModule("vibevalley/whiteboard")` and `Registry::ui_set`.
pub const SPECIFIER: &str = "vibevalley/whiteboard";

/// Builds the `vibevalley/whiteboard` UI set registry for `nsh_platform_gpui::set_ui_sets`.
pub fn registry() -> Registry {
    let mut set = Registry::ui_set(SPECIFIER);
    set.register::<VvWhiteboard>();
    set
}

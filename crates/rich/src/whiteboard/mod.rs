//! Native interactive `VvWhiteboard` `#[component]` backed by pure-Rust `engine::whiteboard`.
//!
//! Renders infinite pan/zoom boards from one paint pass per frame (so background grid, world
//! elements, selection chrome, snap guides, and collaborator cursors always share the same
//! camera transform): shapes go to a single [`nsh_core::prelude::canvas`] view and the text
//! that pass placed is drawn above it as native text. Around it sit GPUI-native floating docks,
//! borderless in-place inline editing, minimap, context menu, and collapsible inspector (zero
//! `WKWebView`).

mod chrome;
mod component;
mod dock;
mod hud;
mod inline_editor;
mod inspector;
mod overlays;
mod props;
mod replica;
mod stage;
mod state;
mod text_layer;

pub use component::{VvWhiteboard, VvWhiteboardElement, vv_whiteboard};
pub use props::{
    VvWhiteboardBatchEvent, VvWhiteboardChatEvent, VvWhiteboardCursorEvent, VvWhiteboardEvent, VvWhiteboardExportEvent, VvWhiteboardPresence,
    VvWhiteboardPresenceViewport, VvWhiteboardProps, VvWhiteboardSelectionEvent, VvWhiteboardViewportEvent, VvWhiteboardWrite,
};

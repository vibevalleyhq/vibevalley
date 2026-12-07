#![forbid(unsafe_code)]
//! Domain-agnostic GPUI UI library organized in three clean tiers (`v-gpui`):
//!
//! 1. [`components`] — Pure atomic GPUI primitives (theme palette, vector icons,
//!    tooltips, buttons, popovers, badges/avatars, i18n hooks).
//! 2. [`widgets`] — UI-level composite widgets (pane header/skeleton/error chrome,
//!    external-editor toolbar & picker, `nsh` Rust view host).
//! 3. [`surfaces`] — Encapsulated heavy desktop surfaces (`terminal`, `viewer`,
//!    `diff`, `whiteboard`, `dolly`).
//!
//! Zero VibeValley product dependencies and zero macOS Objective-C FFI.

pub mod components;
pub mod surfaces;
pub mod widgets;

/// Convenience prelude re-exporting Tier 1 [`components`] and Tier 2 [`widgets`].
pub mod kit {
    pub use crate::components::*;
    pub use crate::widgets::*;
}

pub use surfaces::{diff, dolly, terminal, viewer, whiteboard};

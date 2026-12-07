//! Floating shell overlays: launch opening splash, command palette, inspector drawer,
//! developer tools panel, and startup error view.

pub mod devtools;
pub mod inspector;
pub mod opening;
pub mod palette;
pub mod startup_error;

pub use devtools::devtools_enabled;
pub use opening::OpeningView;

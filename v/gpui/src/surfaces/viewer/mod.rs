//! Encapsulated GPUI read-only file viewer (syntax-highlighted code, images, and sandboxed HTML preview).

pub mod highlight;
mod render;
mod toolbar;
mod view;

#[cfg(test)]
mod tests;

use std::path::Path;
use std::sync::Arc;

use v_vfs::Language;

pub use crate::kit::{EditorOption, EditorTarget, EditorToolbarState, split_display_path};
pub use highlight::Line;
pub use toolbar::{ViewerError, build_html_preview_document, is_html_path, with_html_csp_policy};
pub use view::{FileViewer, ViewerEvent};

pub(super) const MAX_BYTES: u64 = 8 * 1024 * 1024;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum HtmlViewMode {
    Preview,
    Source,
}

impl HtmlViewMode {
    pub(super) fn default_for_path(path: &Path) -> Self {
        if is_html_path(path) { Self::Preview } else { Self::Source }
    }
}

pub(super) enum State {
    Loading,
    Text {
        lines: Arc<Vec<Line>>,
        language: Option<Language>,
        html_doc: Option<Arc<str>>,
    },
    Image,
    Binary(u64),
    TooLarge(u64),
    Error(String),
}

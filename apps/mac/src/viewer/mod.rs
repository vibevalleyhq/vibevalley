//! The read-only file viewer: highlighted text painted by GPUI, images,
//! inline native Markdown preview, sandboxed HTML preview, and placeholders
//! for binary or oversized files. Every file can open in Cursor, VS Code,
//! Zed, `$EDITOR`, or macOS Default App.

pub(crate) mod highlight;
mod render;
#[cfg(test)]
mod tests;
mod toolbar;
mod view;

use std::path::Path;
use std::sync::Arc;

use v_vfs::Language;

pub use highlight::Line;
use toolbar::{is_html_path, is_markdown_path};
pub use view::{FileViewer, ViewerEvent};

pub(super) const MAX_BYTES: u64 = 8 * 1024 * 1024;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum PreviewMode {
    Preview,
    Source,
}

impl PreviewMode {
    pub(super) fn default_for_path(path: &Path) -> Self {
        if is_html_path(path) || is_markdown_path(path) {
            Self::Preview
        } else {
            Self::Source
        }
    }
}

pub(super) enum State {
    Loading,
    Text {
        lines: Arc<Vec<Line>>,
        language: Option<Language>,
        html_doc: Option<Arc<str>>,
        markdown_doc: Option<Arc<str>>,
    },
    Image,
    Binary(u64),
    TooLarge(u64),
    Error(String),
}

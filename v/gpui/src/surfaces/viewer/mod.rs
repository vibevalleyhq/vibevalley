//! Encapsulated GPUI read-only file viewer (syntax-highlighted code, images, inline native Markdown preview, and sandboxed HTML preview).

pub mod highlight;
mod render;
mod toolbar;
mod view;

#[cfg(test)]
mod tests;

use std::path::{Path, PathBuf};
use std::sync::{Arc, OnceLock};

use gpui::{App, Entity, Window};
use nsh_platform_gpui::AppView;
use tokio::sync::mpsc::UnboundedReceiver;
use v_vfs::Language;

pub use crate::kit::{EditorOption, EditorTarget, EditorToolbarState, split_display_path};
pub use highlight::Line;
pub use toolbar::{ViewerError, build_html_preview_document, is_html_path, is_markdown_path, with_html_csp_policy};
pub use view::{FileViewer, ViewerEvent};

pub(super) const MAX_BYTES: u64 = 8 * 1024 * 1024;

/// Events emitted from an embedded native Markdown preview surface back to [`FileViewer`].
#[derive(Debug, Clone)]
pub enum MarkdownPreviewEvent {
    OpenFile(PathBuf),
    OpenUrl(String),
    OpenRoute(String),
}

/// Live handle to an embedded native Markdown preview surface mounted inside [`FileViewer`].
pub struct MarkdownPreviewHandle {
    pub app: Entity<AppView>,
    pub update_text: Box<dyn Fn(&str) + Send>,
    pub event_rx: UnboundedReceiver<MarkdownPreviewEvent>,
}

/// Process-wide factory injected by the desktop shell so [`FileViewer`] renders Markdown inline
/// with the product's unified native `VvMarkdown` engine without opening a second tab.
pub trait MarkdownPreviewHost: Send + Sync + 'static {
    fn mount(&self, path: &Path, initial_text: &str, dark: bool, ui_font_size: f32, window: &mut Window, cx: &mut App) -> MarkdownPreviewHandle;
}

static MARKDOWN_PREVIEW_HOST: OnceLock<Arc<dyn MarkdownPreviewHost>> = OnceLock::new();

pub fn install_markdown_preview_host(host: Arc<dyn MarkdownPreviewHost>) {
    let _ = MARKDOWN_PREVIEW_HOST.set(host);
}

pub(super) fn markdown_preview_host() -> Option<&'static Arc<dyn MarkdownPreviewHost>> {
    MARKDOWN_PREVIEW_HOST.get()
}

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

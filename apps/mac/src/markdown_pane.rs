//! Unified native Markdown preview host (`vibevalley_rich::VvMarkdown`) mounted inline inside
//! `crate::viewer::FileViewer` so `.md`/`.markdown`/`.mdx` files render Preview | Source in a
//! single tab without spawning a QuickJS VM or opening a duplicate companion tab.

use std::path::{Component, Path, PathBuf};
use std::sync::OnceLock;

use gpui::{App, AppContext as _, ClipboardItem, Entity, Window};
use nsh_platform_gpui::{App as NshApp, AppOptions, AppView, Appearance};
use serde_json::json;
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use vibevalley_rich::{NativeMarkdownDoc, NativeMarkdownEvent, native_markdown_root};

/// Events emitted from an embedded native Markdown preview surface back to [`crate::viewer::FileViewer`].
#[derive(Debug, Clone)]
pub(crate) enum MarkdownPreviewEvent {
    File(PathBuf),
    Url(String),
    Route(String),
}

/// Live handle to an embedded native Markdown preview surface mounted inside [`crate::viewer::FileViewer`].
pub(crate) struct MarkdownPreviewHandle {
    pub(crate) app: Entity<AppView>,
    pub(crate) update_text: Box<dyn Fn(&str) + Send>,
    pub(crate) event_rx: UnboundedReceiver<MarkdownPreviewEvent>,
}

pub(crate) fn sync_markdown_dark(app: &Entity<AppView>, dark: bool, cx: &mut App) {
    app.update(cx, |app, cx| app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx));
}

pub(crate) fn sync_markdown_font_size(app: &Entity<AppView>, size: f32, cx: &mut App) {
    let scale = size / 13.0;
    let opt = ((scale - 1.0).abs() > 0.01).then_some(scale);
    app.update(cx, |app, cx| app.set_font_scale(opt, cx));
}

pub(crate) fn mount_markdown_preview(
    path: &Path,
    initial_text: &str,
    dark: bool,
    ui_font_size: f32,
    window: &mut Window,
    cx: &mut App,
) -> MarkdownPreviewHandle {
    crate::hosted::ensure_ui_sets();
    let base_dir = path.parent().map(|p| p.to_string_lossy().into_owned());
    let caps_json = markdown_capabilities_json(path);
    let native = native_markdown_root(
        NativeMarkdownDoc {
            text: initial_text.to_owned(),
            base_dir: base_dir.clone(),
        },
        Some(&caps_json),
    );
    let doc_tx = native.doc_tx;
    let mut raw_rx = native.event_rx;
    let root = native.root;
    let options = AppOptions {
        appearance: Appearance::System,
        data_dir: Some(crate::host::Storage::configured().views),
        ..Default::default()
    };
    let app = cx.new(|cx| {
        let app = AppView::new(options, window, cx);
        app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx);
        let scale = ui_font_size / 13.0;
        if (scale - 1.0).abs() > 0.01 {
            app.set_font_scale(Some(scale), cx);
        }
        app.load(NshApp::Rust(root));
        app
    });

    let (tx, event_rx) = unbounded_channel();
    let parent_dir = path.parent().map(Path::to_path_buf);
    cx.spawn(async move |cx| {
        while let Some(event) = raw_rx.recv().await {
            match event {
                NativeMarkdownEvent::LinkPress(url) => {
                    let trimmed = url.trim();
                    if trimmed.is_empty() || trimmed.starts_with('#') {
                        continue;
                    }
                    if is_external_url(trimmed) {
                        let _ = tx.send(MarkdownPreviewEvent::Url(trimmed.to_owned()));
                    } else if let Some(local) = resolve_local_link(trimmed, parent_dir.as_deref()) {
                        let _ = tx.send(MarkdownPreviewEvent::File(local));
                    } else {
                        let _ = tx.send(MarkdownPreviewEvent::Url(trimmed.to_owned()));
                    }
                }
                NativeMarkdownEvent::IssuePress(number) => {
                    let _ = tx.send(MarkdownPreviewEvent::Route(format!("/issues/{number}")));
                }
                NativeMarkdownEvent::GenUiAction { action, payload } => {
                    let action = action.trim();
                    let payload = payload.trim();
                    if action == "navigate" && payload.starts_with('/') {
                        let _ = tx.send(MarkdownPreviewEvent::Route(payload.to_owned()));
                    } else if action == "copy" && !payload.is_empty() {
                        let text = payload.to_owned();
                        cx.update(|cx| cx.write_to_clipboard(ClipboardItem::new_string(text)));
                    }
                }
                NativeMarkdownEvent::CodeCopy(code) => {
                    cx.update(|cx| cx.write_to_clipboard(ClipboardItem::new_string(code)));
                }
            }
        }
    })
    .detach();

    let update_text = Box::new(move |next: &str| {
        let _ = doc_tx.send(NativeMarkdownDoc {
            text: next.to_owned(),
            base_dir: base_dir.clone(),
        });
    });

    MarkdownPreviewHandle { app, update_text, event_rx }
}

fn base_markdown_capability_roots() -> &'static [PathBuf] {
    static ROOTS: OnceLock<Vec<PathBuf>> = OnceLock::new();
    ROOTS.get_or_init(|| {
        let mut candidates = vec![crate::env::work_root(), crate::assets::assets_dir(), crate::hosted::server_home()];
        if let Some(home) = std::env::var_os("HOME").map(PathBuf::from) {
            candidates.push(home);
        }
        let mut roots: Vec<PathBuf> = candidates.into_iter().filter_map(|p| std::fs::canonicalize(p).ok()).collect();
        roots.sort();
        roots.dedup();
        roots
    })
}

fn markdown_capabilities_json(path: &Path) -> String {
    let mut roots = base_markdown_capability_roots().to_vec();
    if let Some(parent) = path.parent()
        && let Ok(canon) = std::fs::canonicalize(parent)
        && !roots.contains(&canon)
    {
        roots.push(canon);
        roots.sort();
    }
    json!({
        "clipboard": true,
        "fs": {
            "read": roots,
            "write": [],
        }
    })
    .to_string()
}

fn has_ascii_prefix_ci(value: &str, prefix: &str) -> bool {
    value.len() >= prefix.len() && value.is_char_boundary(prefix.len()) && value[..prefix.len()].eq_ignore_ascii_case(prefix)
}

fn is_external_url(url: &str) -> bool {
    has_ascii_prefix_ci(url, "https://") || has_ascii_prefix_ci(url, "http://") || has_ascii_prefix_ci(url, "mailto:")
}

fn has_uri_scheme(url: &str) -> bool {
    let Some((scheme, _)) = url.split_once(':') else {
        return false;
    };
    let mut bytes = scheme.bytes();
    matches!(bytes.next(), Some(b'a'..=b'z' | b'A'..=b'Z')) && bytes.all(|b| b.is_ascii_alphanumeric() || matches!(b, b'+' | b'-' | b'.'))
}

fn normalize_path(path: &Path) -> PathBuf {
    let mut out = PathBuf::new();
    for comp in path.components() {
        match comp {
            Component::Prefix(prefix) => out.push(prefix.as_os_str()),
            Component::RootDir => out.push(comp.as_os_str()),
            Component::CurDir => {}
            Component::ParentDir => {
                if !out.pop() {
                    out.push("..");
                }
            }
            Component::Normal(part) => out.push(part),
        }
    }
    out
}

pub(crate) fn resolve_local_link(raw_url: &str, base_dir: Option<&Path>) -> Option<PathBuf> {
    let trimmed = raw_url.trim();
    if trimmed.is_empty() || trimmed.starts_with('#') {
        return None;
    }
    if has_ascii_prefix_ci(trimmed, "file://") {
        let rest = &trimmed["file://".len()..];
        let local = if has_ascii_prefix_ci(rest, "localhost/") {
            &rest["localhost".len()..]
        } else {
            rest
        };
        let stripped = local.split(['?', '#']).next().unwrap_or("");
        if stripped.is_empty() {
            return None;
        }
        let decoded = crate::host::percent_decode(stripped);
        return Some(normalize_path(Path::new(&decoded)));
    }
    if has_uri_scheme(trimmed) {
        return None;
    }
    let stripped = trimmed.split(['?', '#']).next().unwrap_or("");
    if stripped.is_empty() {
        return None;
    }
    let decoded = crate::host::percent_decode(stripped);
    let candidate = Path::new(&decoded);
    if candidate.is_absolute() {
        Some(normalize_path(candidate))
    } else if let Some(dir) = base_dir {
        Some(normalize_path(&dir.join(candidate)))
    } else {
        Some(normalize_path(candidate))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn resolve_local_link_handles_relative_absolute_file_urls_and_skips_external_or_anchors() {
        let base = Path::new("/work/repo/docs");
        assert_eq!(
            resolve_local_link("./arch.md#overview", Some(base)),
            Some(PathBuf::from("/work/repo/docs/arch.md"))
        );
        assert_eq!(resolve_local_link("../README.md", Some(base)), Some(PathBuf::from("/work/repo/README.md")));
        assert_eq!(resolve_local_link("/tmp/notes%201.md", Some(base)), Some(PathBuf::from("/tmp/notes 1.md")));
        assert_eq!(
            resolve_local_link("file://localhost/tmp/guide%202.md?raw=1#top", Some(base)),
            Some(PathBuf::from("/tmp/guide 2.md"))
        );
        assert_eq!(resolve_local_link("#section", Some(base)), None);
        assert_eq!(resolve_local_link("https://example.com/doc", Some(base)), None);
        assert_eq!(resolve_local_link("mailto:dev@example.com", Some(base)), None);
    }

    #[test]
    fn markdown_capabilities_json_includes_document_parent_directory() {
        let dir = tempfile::tempdir().expect("tempdir");
        let md = dir.path().join("doc.md");
        std::fs::write(&md, "# hi").expect("write");
        let parsed: serde_json::Value = serde_json::from_str(&markdown_capabilities_json(&md)).expect("json");
        let reads = parsed["fs"]["read"].as_array().expect("fs.read array");
        let canon = std::fs::canonicalize(dir.path()).expect("canon");
        assert!(reads.iter().any(|v| v.as_str() == Some(canon.to_string_lossy().as_ref())));
    }
}

//! Unified native Markdown preview host (`vibevalley_rich::VvMarkdown`) installed into
//! `v_gpui::viewer::FileViewer` so `.md` files render inline (Preview | Source) inside a
//! single tab without spawning a QuickJS VM or opening a duplicate companion tab.

use std::path::{Component, Path, PathBuf};
use std::sync::Arc;

use gpui::{App, ClipboardItem, Window};
use serde_json::json;
use tokio::sync::mpsc::unbounded_channel;
use v_gpui::kit::spawn_rust_app_view;
use v_gpui::viewer::{MarkdownPreviewEvent, MarkdownPreviewHandle, MarkdownPreviewHost};
use vibevalley_rich::{NativeMarkdownDoc, NativeMarkdownEvent, native_markdown_root};

struct RichMarkdownPreviewHost;

impl MarkdownPreviewHost for RichMarkdownPreviewHost {
    fn mount(&self, path: &Path, initial_text: &str, dark: bool, ui_font_size: f32, window: &mut Window, cx: &mut App) -> MarkdownPreviewHandle {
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
        let app = spawn_rust_app_view(
            nsh_platform_gpui::App::Rust(native.root),
            Some(crate::platform::host::Storage::configured().views),
            dark,
            ui_font_size,
            window,
            cx,
        );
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
                            let _ = tx.send(MarkdownPreviewEvent::OpenUrl(trimmed.to_owned()));
                        } else if let Some(local) = resolve_local_link(trimmed, parent_dir.as_deref()) {
                            let _ = tx.send(MarkdownPreviewEvent::OpenFile(local));
                        } else {
                            let _ = tx.send(MarkdownPreviewEvent::OpenUrl(trimmed.to_owned()));
                        }
                    }
                    NativeMarkdownEvent::IssuePress(number) => {
                        let _ = tx.send(MarkdownPreviewEvent::OpenRoute(format!("/issues/{number}")));
                    }
                    NativeMarkdownEvent::GenUiAction { action, payload } => {
                        let action = action.trim();
                        let payload = payload.trim();
                        if action == "navigate" && payload.starts_with('/') {
                            let _ = tx.send(MarkdownPreviewEvent::OpenRoute(payload.to_owned()));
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
}

pub fn install_markdown_preview_host() {
    v_gpui::viewer::install_markdown_preview_host(Arc::new(RichMarkdownPreviewHost));
}

fn base_markdown_capability_roots() -> &'static [PathBuf] {
    static ROOTS: std::sync::OnceLock<Vec<PathBuf>> = std::sync::OnceLock::new();
    ROOTS.get_or_init(|| {
        let mut candidates = vec![
            crate::platform::env::work_root(),
            crate::platform::assets::assets_dir(),
            crate::hosted::server_home(),
        ];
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
        let decoded = crate::platform::host::percent_decode(stripped);
        return Some(normalize_path(Path::new(&decoded)));
    }
    if has_uri_scheme(trimmed) {
        return None;
    }
    let stripped = trimmed.split(['?', '#']).next().unwrap_or("");
    if stripped.is_empty() {
        return None;
    }
    let decoded = crate::platform::host::percent_decode(stripped);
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
}

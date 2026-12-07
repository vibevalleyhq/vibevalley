use std::fmt;
use std::path::Path;

use nsh_platform_gpui::Bundle;

/// Errors returned while constructing viewer preview bundles.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ViewerError {
    /// Failed to configure the sandboxed `nsh` preview bundle.
    Bundle(String),
}

impl fmt::Display for ViewerError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Bundle(msg) => f.write_str(msg),
        }
    }
}

impl std::error::Error for ViewerError {}

pub(super) const HTML_PREVIEW_CAPABILITIES: &str = r#"{"webview":{"hosts":[]}}"#;
const HTML_PREVIEW_JS: &str = r#"import { host, mount, signal, WebView } from "nsh";
import { component } from "nsh:rt";

const html = signal(typeof host.params.html === "string" ? host.params.html : "");
const covered = signal(Boolean(host.params.covered));
host.on("html", (next) => {
  if (typeof next === "string") html.set(next);
});
host.on("covered", (next) => {
  covered.set(Boolean(next));
});

mount(() =>
  component(WebView, {
    get html() {
      return html();
    },
    incognito: true,
    get style() {
      return covered()
        ? { flexGrow: 1, flexShrink: 1, flexBasis: 0, width: "100%", height: "100%", opacity: 0 }
        : { flexGrow: 1, flexShrink: 1, flexBasis: 0, width: "100%", height: "100%" };
    },
  }),
);
"#;

const POLICY_META: &str = concat!(
    "<meta http-equiv=\"Content-Security-Policy\" content=\"",
    "default-src 'none'; ",
    "script-src 'unsafe-inline'; ",
    "style-src 'unsafe-inline'; ",
    "img-src data: blob:; ",
    "font-src data:; ",
    "media-src data: blob:; ",
    "connect-src 'none'; ",
    "form-action 'none'; ",
    "base-uri 'none'",
    "\">",
);

fn find_ascii_ci(haystack: &str, needle: &str) -> Option<usize> {
    let h = haystack.as_bytes();
    let n = needle.as_bytes();
    if n.is_empty() || h.len() < n.len() {
        return None;
    }
    h.windows(n.len()).position(|w| w.eq_ignore_ascii_case(n))
}

fn starts_with_ci(s: &str, prefix: &str) -> bool {
    s.get(..prefix.len()).is_some_and(|head| head.eq_ignore_ascii_case(prefix))
}

fn find_head_tag_end(page: &str) -> Option<usize> {
    let mut offset = 0usize;
    while let Some(rel) = find_ascii_ci(&page[offset..], "<head") {
        let start = offset + rel;
        let after = &page[start + "<head".len()..];
        let next_ok = after.as_bytes().first().is_some_and(|b| b.is_ascii_whitespace() || *b == b'>');
        if next_ok && let Some(gt) = after.find('>') {
            return Some(start + "<head".len() + gt + 1);
        }
        offset = start + "<head".len();
    }
    None
}

/// Inserts the strict CSP `<meta>` right after `<head>`, else after `<!doctype ...>`, else first.
pub fn with_html_csp_policy(page: &str) -> String {
    if let Some(head_idx) = find_head_tag_end(page) {
        let mut out = String::with_capacity(page.len() + POLICY_META.len());
        out.push_str(&page[..head_idx]);
        out.push_str(POLICY_META);
        out.push_str(&page[head_idx..]);
        return out;
    }
    let trimmed_start = page.len() - page.trim_start().len();
    if let Some(after_ws) = page.get(trimmed_start..)
        && starts_with_ci(after_ws, "<!doctype")
        && let Some(gt) = after_ws.find('>')
    {
        let insert_at = trimmed_start + gt + 1;
        let mut out = String::with_capacity(page.len() + POLICY_META.len());
        out.push_str(&page[..insert_at]);
        out.push_str(POLICY_META);
        out.push_str(&page[insert_at..]);
        return out;
    }
    format!("{POLICY_META}{page}")
}

pub fn is_html_path(path: &Path) -> bool {
    path.extension()
        .and_then(|e| e.to_str())
        .is_some_and(|ext| ext.eq_ignore_ascii_case("html") || ext.eq_ignore_ascii_case("htm"))
}

pub fn is_markdown_path(path: &Path) -> bool {
    path.extension()
        .and_then(|e| e.to_str())
        .is_some_and(|ext| ext.eq_ignore_ascii_case("md") || ext.eq_ignore_ascii_case("markdown") || ext.eq_ignore_ascii_case("mdx"))
}

pub fn build_html_preview_document(raw_html: &str) -> String {
    with_html_csp_policy(raw_html)
}

pub(super) fn build_html_preview_bundle() -> Result<Bundle, ViewerError> {
    Bundle::source(HTML_PREVIEW_JS.to_owned())
        .with_app_id(Some("dev.vibevalley.html-preview"))
        .with_capabilities_json(Some(HTML_PREVIEW_CAPABILITIES))
        .map_err(ViewerError::Bundle)
}

pub(super) fn html_mode_labels() -> (String, String) {
    (
        crate::kit::strings::tr("web.note.page.previewTab", "Preview"),
        crate::kit::strings::tr("web.base.rich.viewSource", "Source"),
    )
}

pub(super) fn format_bytes(bytes: u64) -> String {
    const KB: f64 = 1024.0;
    const MB: f64 = KB * 1024.0;
    const GB: f64 = MB * 1024.0;
    let b = bytes as f64;
    if b >= GB {
        format!("{:.1} GB", b / GB)
    } else if b >= MB {
        format!("{:.1} MB", b / MB)
    } else if b >= KB {
        format!("{:.1} KB", b / KB)
    } else {
        format!("{bytes} B")
    }
}

pub(crate) use crate::kit::split_display_path;

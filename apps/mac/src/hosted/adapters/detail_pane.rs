//! Pure-Rust native GPUI detail tab for Issues (`/issues/<id>`) and Notes (`/notes/<id>`).
//!
//! Backed directly by `vibevalley_rich`'s pure-Rust `VvMarkdown` root (`nsh_platform_gpui::App::Rust`),
//! opening an Issue or Note as a workspace tab spawns zero QuickJS VMs, paints immediately on
//! `colors.surface` without a white flash, and lets users read Issues/Notes side-by-side with code,
//! diffs, terminals, and chat, or jump to the full Hub editor with one click.

use gpui::{
    ClipboardItem, Context, Entity, EventEmitter, FocusHandle, Focusable, FontWeight, InteractiveElement as _, IntoElement, ParentElement as _, Render,
    StatefulInteractiveElement as _, Styled as _, Window, div, prelude::FluentBuilder as _, px,
};
use nsh_platform_gpui::AppView;
use serde_json::json;
use tokio::sync::mpsc::UnboundedSender;
use v_gpui::kit::{pane_header, spawn_rust_app_view, sync_app_view_dark, sync_app_view_font_scale};
pub use vibevalley_core::detail_markdown::{DetailKind, canonical_detail_route, parse_detail_route};
use vibevalley_core::detail_markdown::{DetailMarkdown as LoadedDetail, format_issue_markdown, format_note_markdown};
use vibevalley_protocol::{DocView, Issue, Note, NoteContent, NoteType};
use vibevalley_rich::{NativeMarkdownDoc, NativeMarkdownEvent, native_markdown_root};

use crate::platform::theme::Ui;
use v_gpui::kit::{gpui_icon, icon_button};

pub enum DetailPaneEvent {
    OpenRoute(String),
    OpenInHub(String),
    OpenUrl(String),
    TitleChanged,
}

enum LoadState {
    Loading,
    Loaded,
    Error(String),
}

pub struct DetailView {
    route: String,
    kind: DetailKind,
    target_id: String,
    title: String,
    badge: Option<String>,
    state: LoadState,
    app: Entity<AppView>,
    doc_tx: UnboundedSender<NativeMarkdownDoc>,
    focus: FocusHandle,
    reloads: u64,
    load_gen: u64,
}

impl DetailView {
    pub fn new(route: String, window: &mut Window, cx: &mut Context<Self>) -> Self {
        crate::hosted::ensure_ui_sets();
        let (kind, target_id) = parse_detail_route(&route).unwrap_or((DetailKind::Note, route.clone()));
        let canonical = canonical_detail_route(&route).unwrap_or(route);
        let fallback_title = match kind {
            DetailKind::Issue => format!("#{target_id}"),
            DetailKind::Note => target_id.clone(),
        };
        let ui = Ui::get(cx);
        let dark = ui.colors.dark;
        let ui_font_size = ui.settings.ui_font_size;
        let native = native_markdown_root(
            NativeMarkdownDoc {
                text: String::new(),
                base_dir: None,
            },
            None,
        );
        let doc_tx = native.doc_tx;
        let mut event_rx = native.event_rx;
        let root = native.root;
        let app = spawn_rust_app_view(
            nsh_platform_gpui::App::Rust(root),
            Some(crate::platform::host::Storage::configured().views),
            dark,
            ui_font_size,
            window,
            cx,
        );

        cx.spawn(async move |this, cx| {
            while let Some(event) = event_rx.recv().await {
                let alive = this.update(cx, |view, cx| view.on_native_event(event, cx));
                if alive.is_err() {
                    break;
                }
            }
        })
        .detach();

        let mut view = Self {
            route: canonical,
            kind,
            target_id,
            title: fallback_title,
            badge: None,
            state: LoadState::Loading,
            app,
            doc_tx,
            focus: cx.focus_handle(),
            reloads: 0,
            load_gen: 0,
        };
        view.reload(cx);
        view
    }

    pub fn title(&self) -> &str {
        &self.title
    }

    pub fn route(&self) -> &str {
        &self.route
    }

    pub fn status(&self) -> &'static str {
        match self.state {
            LoadState::Loading => "loading",
            LoadState::Loaded => "loaded",
            LoadState::Error(_) => "error",
        }
    }

    pub fn reloads(&self) -> u64 {
        self.reloads
    }

    pub fn set_dark(&mut self, dark: bool, cx: &mut Context<Self>) {
        sync_app_view_dark(&self.app, dark, cx);
        cx.notify();
    }

    pub fn set_ui_font_size(&mut self, size: f32, cx: &mut Context<Self>) {
        sync_app_view_font_scale(&self.app, size, cx);
        cx.notify();
    }

    pub fn reload(&mut self, cx: &mut Context<Self>) {
        self.load_gen = self.load_gen.wrapping_add(1);
        let load_gen = self.load_gen;
        let kind = self.kind;
        let target_id = self.target_id.clone();
        let Some(server) = cx.try_global::<crate::hosted::BridgeHub>().map(|h| h.0.server().clone()) else {
            self.state = LoadState::Error("Embedded server is not ready".into());
            cx.notify();
            return;
        };
        self.state = LoadState::Loading;
        cx.notify();

        cx.spawn(async move |this, cx| {
            let loaded = cx
                .background_executor()
                .spawn(async move { fetch_detail_markdown(&server, kind, &target_id).await })
                .await;
            let _ = this.update(cx, |view, cx| {
                if view.load_gen != load_gen {
                    return;
                }
                match loaded {
                    Ok(doc) => {
                        let changed = view.title != doc.title;
                        view.title = doc.title;
                        view.badge = doc.badge;
                        view.state = LoadState::Loaded;
                        view.reloads += 1;
                        let _ = view.doc_tx.send(NativeMarkdownDoc {
                            text: doc.markdown,
                            base_dir: None,
                        });
                        if changed {
                            cx.emit(DetailPaneEvent::TitleChanged);
                        }
                    }
                    Err(err) => {
                        view.state = LoadState::Error(err.to_string());
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    fn on_native_event(&mut self, event: NativeMarkdownEvent, cx: &mut Context<Self>) {
        match event {
            NativeMarkdownEvent::LinkPress(url) => {
                let trimmed = url.trim();
                if trimmed.is_empty() || trimmed.starts_with('#') {
                    return;
                }
                if trimmed.starts_with('/') {
                    cx.emit(DetailPaneEvent::OpenRoute(trimmed.to_string()));
                } else {
                    cx.emit(DetailPaneEvent::OpenUrl(trimmed.to_string()));
                }
            }
            NativeMarkdownEvent::IssuePress(number) => {
                cx.emit(DetailPaneEvent::OpenRoute(format!("/issues/{number}")));
            }
            NativeMarkdownEvent::GenUiAction { action, payload } => {
                let action = action.trim();
                let payload = payload.trim();
                if action == "navigate" && payload.starts_with('/') {
                    cx.emit(DetailPaneEvent::OpenRoute(payload.to_string()));
                } else if action == "copy" && !payload.is_empty() {
                    cx.write_to_clipboard(ClipboardItem::new_string(payload.to_string()));
                }
            }
            NativeMarkdownEvent::CodeCopy(code) => {
                cx.write_to_clipboard(ClipboardItem::new_string(code));
            }
        }
    }
}

#[derive(Debug)]
enum DetailFetchError {
    Rpc(String),
    NotFound(&'static str),
    Decode { label: &'static str, source: serde_json::Error },
}

impl std::fmt::Display for DetailFetchError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Rpc(msg) => f.write_str(msg),
            Self::NotFound(kind) => write!(f, "{kind} not found"),
            Self::Decode { label, source } => write!(f, "Failed to decode {label}: {source}"),
        }
    }
}

impl std::error::Error for DetailFetchError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Decode { source, .. } => Some(source),
            _ => None,
        }
    }
}

async fn fetch_detail_markdown(server: &std::sync::Arc<dyn vibevalley_server::Server>, kind: DetailKind, id: &str) -> Result<LoadedDetail, DetailFetchError> {
    use crate::hosted::{TypedRpcError, call_server_typed};

    let map_err = |label: &'static str, not_found: &'static str| {
        move |err: TypedRpcError| match err {
            TypedRpcError::Rpc(msg) => DetailFetchError::Rpc(msg),
            TypedRpcError::MissingData => DetailFetchError::NotFound(not_found),
            TypedRpcError::Decode(source) => DetailFetchError::Decode { label, source },
        }
    };

    match kind {
        DetailKind::Issue => {
            let issue: Issue = call_server_typed(server, vibevalley_server::CallerContext::default(), "issue.get", json!({ "id": id }))
                .await
                .map_err(map_err("issue", "Issue"))?;
            Ok(format_issue_markdown(&issue))
        }
        DetailKind::Note => {
            let note: Note = call_server_typed(server, vibevalley_server::CallerContext::default(), "note.get", json!({ "id": id }))
                .await
                .map_err(map_err("note", "Note"))?;
            let doc_body = if note.note_type == NoteType::Doc {
                let text = if let Ok(doc_view) =
                    call_server_typed::<DocView>(server, vibevalley_server::CallerContext::default(), "note.doc.view", json!({ "id": id })).await
                {
                    vibevalley_note::doc::blocks_to_markdown(&doc_view.blocks)
                } else {
                    call_server_typed::<NoteContent>(server, vibevalley_server::CallerContext::default(), "note.content.get", json!({ "id": id }))
                        .await
                        .map(|c| c.content)
                        .unwrap_or_default()
                };
                Some(text)
            } else {
                None
            };
            Ok(format_note_markdown(&note, id, doc_body.as_deref()))
        }
    }
}

impl EventEmitter<DetailPaneEvent> for DetailView {}

impl Focusable for DetailView {
    fn focus_handle(&self, cx: &gpui::App) -> FocusHandle {
        match self.state {
            LoadState::Loaded => self.app.read(cx).focus_handle(cx),
            LoadState::Loading | LoadState::Error(_) => self.focus.clone(),
        }
    }
}

impl Render for DetailView {
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let colors = Ui::get(cx).colors.clone();
        let icon_name = match self.kind {
            DetailKind::Issue => "issues",
            DetailKind::Note => "notes",
        };
        let route_for_hub = self.route.clone();
        let header = pane_header(&colors)
            .id("detail-pane-header")
            .child(
                div()
                    .min_w_0()
                    .flex_1()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.0))
                    .child(gpui_icon(icon_name, 13.0, colors.muted))
                    .child(
                        div()
                            .min_w_0()
                            .truncate()
                            .text_size(px(12.5))
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(colors.text)
                            .child(self.title.clone()),
                    )
                    .when_some(self.badge.clone(), |el, badge| {
                        el.child(
                            div()
                                .flex_shrink_0()
                                .rounded(px(4.0))
                                .bg(colors.hover)
                                .px(px(6.0))
                                .py(px(1.5))
                                .text_size(px(10.5))
                                .text_color(colors.muted)
                                .child(badge),
                        )
                    }),
            )
            .child(
                div()
                    .flex_shrink_0()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(4.0))
                    .child(
                        icon_button("detail-reload", "refresh", "Reload", false, &colors).on_click(cx.listener(|this, _, _, cx| {
                            this.reload(cx);
                        })),
                    )
                    .child(
                        icon_button("detail-open-hub", "open", "Open in Hub", false, &colors).on_click(cx.listener(move |_, _, _, cx| {
                            cx.emit(DetailPaneEvent::OpenInHub(route_for_hub.clone()));
                        })),
                    ),
            );

        let body = match &self.state {
            LoadState::Loading => div()
                .flex_1()
                .bg(colors.surface)
                .p(px(24.0))
                .flex()
                .flex_col()
                .gap(px(10.0))
                .child(div().h(px(18.0)).w(px(220.0)).rounded(px(4.0)).bg(colors.hover))
                .child(div().h(px(12.0)).w(px(360.0)).rounded(px(4.0)).bg(colors.hover))
                .child(div().h(px(12.0)).w(px(290.0)).rounded(px(4.0)).bg(colors.hover))
                .into_any_element(),
            LoadState::Error(msg) => div()
                .flex_1()
                .bg(colors.surface)
                .p(px(24.0))
                .text_size(px(12.5))
                .text_color(colors.muted)
                .child(msg.clone())
                .into_any_element(),
            LoadState::Loaded => div().flex_1().min_h_0().bg(colors.surface).child(self.app.clone()).into_any_element(),
        };

        div()
            .id("detail-pane")
            .track_focus(&self.focus)
            .size_full()
            .flex()
            .flex_col()
            .bg(colors.surface)
            .child(header)
            .child(body)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_and_canonicalizes_issue_and_note_detail_routes() {
        assert_eq!(parse_detail_route("/issues/408"), Some((DetailKind::Issue, "408".into())));
        assert_eq!(parse_detail_route("/issues/#408?tab=comments"), Some((DetailKind::Issue, "408".into())));
        assert_eq!(canonical_detail_route("/issues/iss-77#top"), Some("/issues/iss-77".into()));
        assert_eq!(canonical_detail_route("/notes/note_123/?mode=edit"), Some("/notes/note_123".into()));
        // Hub roots and unrelated routes are not detail tabs.
        assert_eq!(parse_detail_route("/issues"), None);
        assert_eq!(parse_detail_route("/notes/"), None);
        assert_eq!(parse_detail_route("/dashboard/runs?session=s1"), None);
    }
}

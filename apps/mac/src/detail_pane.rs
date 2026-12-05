//! Pure-Rust native GPUI detail tab for Issues (`/issues/<id>`) and Notes (`/notes/<id>`).
//!
//! Backed directly by `vibevalley_rich`'s pure-Rust `VvMarkdown` root (`nsh_platform_gpui::App::Rust`),
//! opening an Issue or Note as a workspace tab spawns zero QuickJS VMs, paints immediately on
//! `colors.surface` without a white flash, and lets users read Issues/Notes side-by-side with code,
//! diffs, terminals, and chat, or jump to the full Hub editor with one click.

use gpui::{
    AppContext as _, ClipboardItem, Context, Entity, EventEmitter, FocusHandle, Focusable, FontWeight, InteractiveElement as _, IntoElement,
    ParentElement as _, Render, StatefulInteractiveElement as _, Styled as _, Window, div, prelude::FluentBuilder as _, px,
};
use nsh_platform_gpui::{App as NshApp, AppOptions, AppView, Appearance};
use serde_json::json;
use tokio::sync::mpsc::UnboundedSender;
use vibevalley_protocol::{DocView, Issue, Note, NoteContent, NotePreview, NoteType};
use vibevalley_rich::{NativeMarkdownDoc, NativeMarkdownEvent, native_markdown_root};
use vibevalley_server::ServerExt as _;

use crate::icon::{gpui_icon, icon_button};
use crate::theme::Ui;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DetailKind {
    Issue,
    Note,
}

/// Parses a workbench detail route (`/issues/<id>` or `/notes/<id>`), stripping query/hash.
pub fn parse_detail_route(route: &str) -> Option<(DetailKind, String)> {
    let trimmed = route.trim();
    let without_query = trimmed.split('?').next().unwrap_or(trimmed).trim_end_matches('/');
    if let Some(rest) = without_query.strip_prefix("/issues/") {
        let rest = rest.trim().trim_start_matches('#');
        let id = rest.split('#').next().unwrap_or(rest).trim().trim_end_matches('/');
        if !id.is_empty() && !id.contains('/') {
            return Some((DetailKind::Issue, id.to_owned()));
        }
    }
    if let Some(rest) = without_query.strip_prefix("/notes/") {
        let id = rest.split('#').next().unwrap_or(rest).trim().trim_end_matches('/');
        if !id.is_empty() && !id.contains('/') {
            return Some((DetailKind::Note, id.to_owned()));
        }
    }
    None
}

/// Normalizes a detail route to its canonical deduplication key (`/issues/<id>` or `/notes/<id>`).
pub fn canonical_detail_route(route: &str) -> Option<String> {
    let (kind, id) = parse_detail_route(route)?;
    Some(match kind {
        DetailKind::Issue => format!("/issues/{id}"),
        DetailKind::Note => format!("/notes/{id}"),
    })
}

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
        self.app.update(cx, |app, cx| {
            app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx);
        });
        cx.notify();
    }

    pub fn set_ui_font_size(&mut self, size: f32, cx: &mut Context<Self>) {
        let scale = size / 13.0;
        self.app.update(cx, |app, cx| {
            app.set_font_scale(if (scale - 1.0).abs() > 0.01 { Some(scale) } else { None }, cx);
        });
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
                        view.state = LoadState::Error(err);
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

struct LoadedDetail {
    title: String,
    badge: Option<String>,
    markdown: String,
}

async fn fetch_detail_markdown(server: &std::sync::Arc<dyn vibevalley_server::Server>, kind: DetailKind, id: &str) -> Result<LoadedDetail, String> {
    match kind {
        DetailKind::Issue => {
            let res = server
                .clone()
                .call_with_async(vibevalley_server::CallerContext::default(), "issue.get".to_owned(), json!({ "id": id }))
                .await;
            if res.biz_code != 0 {
                return Err(res.message);
            }
            let val = res.data.ok_or_else(|| "Issue not found".to_owned())?;
            let issue: Issue = serde_json::from_value(val).map_err(|e| format!("Failed to decode issue: {e}"))?;
            let title = format!("#{} {}", issue.number, issue.title);
            let badge = Some(format!("{:?}", issue.status));
            let mut md = format!("# #{num} {t}\n\n", num = issue.number, t = issue.title);
            let mut meta = vec![format!("Status: `{:?}`", issue.status), format!("Priority: `{:?}`", issue.priority)];
            if let Some(repo) = issue.repo.as_deref().filter(|r| !r.is_empty()) {
                meta.push(format!("Repo: `{repo}`"));
            }
            if let Some(agent) = issue.assigned_agent.as_deref().filter(|a| !a.is_empty()) {
                meta.push(format!("Assignee: `{agent}`"));
            }
            md.push_str(&meta.join(" · "));
            md.push_str("\n\n---\n\n");
            if !issue.description.trim().is_empty() {
                md.push_str(issue.description.trim());
                md.push('\n');
            } else {
                md.push_str("_No description._\n");
            }
            if !issue.questions.is_empty() {
                md.push_str("\n## Questions\n\n");
                for q in &issue.questions {
                    md.push_str(&format!("- {}\n", q.question));
                }
            }
            if !issue.findings.is_empty() {
                md.push_str("\n## Findings\n\n");
                for f in &issue.findings {
                    md.push_str(&format!("- {}\n", f.text));
                }
            }
            Ok(LoadedDetail { title, badge, markdown: md })
        }
        DetailKind::Note => {
            let meta_res = server
                .clone()
                .call_with_async(vibevalley_server::CallerContext::default(), "note.get".to_owned(), json!({ "id": id }))
                .await;
            if meta_res.biz_code != 0 {
                return Err(meta_res.message);
            }
            let meta_val = meta_res.data.ok_or_else(|| "Note not found".to_owned())?;
            let note: Note = serde_json::from_value(meta_val).map_err(|e| format!("Failed to decode note: {e}"))?;
            let badge = Some(match note.note_type {
                NoteType::Doc => "Doc".to_owned(),
                NoteType::Base => "Base".to_owned(),
                NoteType::Canvas => "Canvas".to_owned(),
                NoteType::Media => "Media".to_owned(),
            });
            let body = match note.note_type {
                NoteType::Doc => {
                    let doc_res = server
                        .clone()
                        .call_with_async(vibevalley_server::CallerContext::default(), "note.doc.view".to_owned(), json!({ "id": id }))
                        .await;
                    if let Some(val) = doc_res.data
                        && let Ok(doc_view) = serde_json::from_value::<DocView>(val)
                    {
                        vibevalley_note::doc::blocks_to_markdown(&doc_view.blocks)
                    } else {
                        let content_res = server
                            .clone()
                            .call_with_async(vibevalley_server::CallerContext::default(), "note.content.get".to_owned(), json!({ "id": id }))
                            .await;
                        content_res
                            .data
                            .and_then(|v| serde_json::from_value::<NoteContent>(v).ok())
                            .map(|c| c.content)
                            .unwrap_or_default()
                    }
                }
                _ => match note.preview.as_deref() {
                    Some(NotePreview::Doc { excerpt, .. }) if !excerpt.trim().is_empty() => format!("{}\n", excerpt.trim()),
                    Some(NotePreview::Base { columns, rows, total_rows, .. }) if !columns.is_empty() => {
                        let mut table = format!("| {} |\n| {} |\n", columns.join(" | "), vec!["---"; columns.len()].join(" | "));
                        for row in rows.iter().take(20) {
                            let cells: Vec<String> = (0..columns.len())
                                .map(|i| row.get(i).cloned().unwrap_or_default().replace('|', "\\|"))
                                .collect();
                            table.push_str(&format!("| {} |\n", cells.join(" | ")));
                        }
                        if *total_rows as usize > rows.len() {
                            table.push_str(&format!("\n_{total_rows} total rows. Open in Hub to edit._\n"));
                        }
                        table
                    }
                    _ => "Open in Hub for full interactive view.\n".to_owned(),
                },
            };
            let title = if note.title.trim().is_empty() { id.to_owned() } else { note.title.clone() };
            let markdown = if body.trim().is_empty() {
                format!("# {title}\n\n_Empty note._\n")
            } else {
                format!("# {title}\n\n{}\n", body.trim())
            };
            Ok(LoadedDetail { title, badge, markdown })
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
        let header = div()
            .id("detail-pane-header")
            .h(px(34.0))
            .flex_shrink_0()
            .flex()
            .flex_row()
            .items_center()
            .justify_between()
            .gap(px(8.0))
            .px(px(12.0))
            .bg(colors.surface)
            .border_b_1()
            .border_color(colors.border)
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

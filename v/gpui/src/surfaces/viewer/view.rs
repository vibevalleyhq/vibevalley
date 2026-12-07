use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use gpui::{AppContext as _, Context, Entity, EventEmitter, FocusHandle, Focusable, ScrollStrategy, UniformListScrollHandle, Window};
use nsh_platform_gpui::{App as NshApp, AppOptions, AppView, Appearance};
use v_vfs::FileContent;

use crate::kit::{EditorTarget, EditorToolbarState, ThemeGlobal as Ui, ensure_ui_sets, sync_app_view_dark, sync_app_view_font_scale, views_data_dir};

use super::highlight::prepare;
use super::toolbar::{build_html_preview_bundle, build_html_preview_document, is_html_path, is_markdown_path};
use super::{MAX_BYTES, MarkdownPreviewEvent, PreviewMode, State, markdown_preview_host};

enum HtmlPreviewEvent<'a> {
    Covered(bool),
    Html(&'a str),
}

impl HtmlPreviewEvent<'_> {
    const fn wire_name(&self) -> &'static str {
        match self {
            Self::Covered(_) => "covered",
            Self::Html(_) => "html",
        }
    }

    fn emit(self, host: &nsh_engine::HostChannel) {
        let name = self.wire_name();
        let payload = match self {
            Self::Covered(covered) => serde_json::Value::Bool(covered),
            Self::Html(html) => serde_json::Value::String(html.to_owned()),
        };
        let _ = host.send(name, payload);
    }
}

pub enum ViewerEvent {
    OpenInEditor(EditorTarget),
    OpenFile(PathBuf),
    OpenUrl(String),
    OpenRoute(String),
    Reveal,
}

pub(super) struct MarkdownPreviewSlot {
    pub(super) app: Entity<AppView>,
    update_text: Box<dyn Fn(&str) + Send>,
    dark: bool,
    font_size: f32,
}

pub struct FileViewer {
    pub(super) path: PathBuf,
    pub(super) state: State,
    pub(super) focus: FocusHandle,
    pub(super) scroll: UniformListScrollHandle,
    pending_line: Option<u32>,
    reloads: u64,
    load_gen: u64,
    pub(super) show_skeleton: bool,
    pub(super) toolbar: EditorToolbarState,
    pub(super) preview_mode: PreviewMode,
    pub(super) html_preview: Option<Entity<AppView>>,
    html_preview_dark: Option<bool>,
    pub(super) html_preview_error: Option<String>,
    pub(super) markdown_preview: Option<MarkdownPreviewSlot>,
    /// The preview is a native web view that stays on screen even when GPUI stops drawing this pane (another tab, project or overlay is in front), so the shell tells it when it is hidden.
    occluded: bool,
    pub(super) image_context_menu: Option<gpui::Point<gpui::Pixels>>,
    pub(super) image_zoom: f32,
}

impl FileViewer {
    pub fn new(path: PathBuf, cx: &mut Context<Self>) -> Self {
        let preview_mode = PreviewMode::default_for_path(&path);
        let mut viewer = FileViewer {
            path,
            state: State::Loading,
            focus: cx.focus_handle(),
            scroll: UniformListScrollHandle::new(),
            pending_line: None,
            reloads: 0,
            load_gen: 0,
            show_skeleton: false,
            toolbar: EditorToolbarState::new(),
            preview_mode,
            html_preview: None,
            html_preview_dark: None,
            html_preview_error: None,
            markdown_preview: None,
            occluded: false,
            image_context_menu: None,
            image_zoom: 1.0,
        };
        EditorToolbarState::refresh_editors(cx, |v: &mut Self| &mut v.toolbar);
        viewer.reload(cx);
        viewer
    }

    pub(super) fn copy_path(&mut self, cx: &mut Context<Self>) {
        self.toolbar.copy_path(&self.path, cx, |v| &mut v.toolbar);
    }

    pub(super) fn copy_mention(&mut self, cx: &mut Context<Self>) {
        let mention = format!("@{}", self.path.to_string_lossy());
        cx.write_to_clipboard(gpui::ClipboardItem::new_string(mention));
        self.toolbar.copied = true;
        cx.notify();
    }

    pub(super) fn toggle_editor_menu(&mut self, was_open: bool, window: &mut Window, cx: &mut Context<Self>) {
        self.toolbar.toggle_editor_menu(was_open, &self.focus, window, cx, |v| &mut v.toolbar);
        self.sync_html_covered(cx);
    }

    pub(super) fn set_editor_menu_open(&mut self, open: bool, cx: &mut Context<Self>) {
        if self.toolbar.editor_menu_open != open {
            self.toolbar.editor_menu_open = open;
            self.sync_html_covered(cx);
            cx.notify();
        }
    }

    pub(super) fn set_image_context_menu(&mut self, pos: Option<gpui::Point<gpui::Pixels>>, cx: &mut Context<Self>) {
        if self.image_context_menu != pos {
            self.image_context_menu = pos;
            cx.notify();
        }
    }

    pub(super) fn zoom_in(&mut self, cx: &mut Context<Self>) {
        let next = (self.image_zoom * 1.25).min(4.0);
        if (next - self.image_zoom).abs() > f32::EPSILON {
            self.image_zoom = next;
            cx.notify();
        }
    }

    pub(super) fn zoom_out(&mut self, cx: &mut Context<Self>) {
        let next = (self.image_zoom / 1.25).max(0.25);
        if (next - self.image_zoom).abs() > f32::EPSILON {
            self.image_zoom = next;
            cx.notify();
        }
    }

    pub(super) fn zoom_reset(&mut self, cx: &mut Context<Self>) {
        if (self.image_zoom - 1.0).abs() > f32::EPSILON {
            self.image_zoom = 1.0;
            cx.notify();
        }
    }

    fn html_covered(&self) -> bool {
        self.toolbar.editor_menu_open || self.occluded
    }

    fn sync_html_covered(&self, cx: &gpui::App) {
        if let Some(app) = &self.html_preview {
            HtmlPreviewEvent::Covered(self.html_covered()).emit(&app.read(cx).host());
        }
    }

    fn drop_html_preview(&mut self) -> bool {
        self.html_preview_dark = None;
        self.html_preview.take().is_some()
    }

    /// Marks whether this pane is currently drawn; a hidden HTML preview drops its native web view
    /// so `native_views` can empty and re-enable self-pausing `CAMetalDisplayLink`.
    pub fn set_occluded(&mut self, occluded: bool, cx: &mut Context<Self>) {
        if self.occluded == occluded {
            return;
        }
        self.occluded = occluded;
        if occluded {
            if self.drop_html_preview() {
                cx.notify();
            }
        } else if self.html_preview.is_none() && self.is_html() && self.preview_mode == PreviewMode::Preview {
            cx.notify();
        } else {
            self.sync_html_covered(cx);
        }
    }

    pub fn set_dark(&mut self, dark: bool, cx: &mut Context<Self>) {
        if let Some(slot) = &mut self.markdown_preview
            && slot.dark != dark
        {
            slot.dark = dark;
            sync_app_view_dark(&slot.app, dark, cx);
        }
        cx.notify();
    }

    pub fn set_ui_font_size(&mut self, size: f32, cx: &mut Context<Self>) {
        if let Some(slot) = &mut self.markdown_preview
            && (slot.font_size - size).abs() > f32::EPSILON
        {
            slot.font_size = size;
            sync_app_view_font_scale(&slot.app, size, cx);
        }
        cx.notify();
    }

    pub(super) fn set_preview_mode(&mut self, mode: PreviewMode, cx: &mut Context<Self>) {
        if self.preview_mode != mode {
            self.preview_mode = mode;
            if mode != PreviewMode::Preview {
                self.drop_html_preview();
            }
            cx.notify();
        }
    }

    pub(super) fn ensure_markdown_preview(&mut self, text: Arc<str>, window: &mut Window, cx: &mut Context<Self>) {
        let ui = Ui::get(cx);
        let dark = ui.colors.dark;
        let font_size = ui.config.ui_font_size;
        if let Some(slot) = &mut self.markdown_preview {
            if slot.dark != dark {
                slot.dark = dark;
                sync_app_view_dark(&slot.app, dark, cx);
            }
            if (slot.font_size - font_size).abs() > f32::EPSILON {
                slot.font_size = font_size;
                sync_app_view_font_scale(&slot.app, font_size, cx);
            }
            return;
        }
        let Some(host) = markdown_preview_host() else {
            return;
        };
        let handle = host.mount(&self.path, &text, dark, font_size, window, cx);
        let mut event_rx = handle.event_rx;
        cx.spawn(async move |this, cx| {
            while let Some(ev) = event_rx.recv().await {
                let alive = this.update(cx, |_, cx| match ev {
                    MarkdownPreviewEvent::OpenFile(p) => cx.emit(ViewerEvent::OpenFile(p)),
                    MarkdownPreviewEvent::OpenUrl(u) => cx.emit(ViewerEvent::OpenUrl(u)),
                    MarkdownPreviewEvent::OpenRoute(r) => cx.emit(ViewerEvent::OpenRoute(r)),
                });
                if alive.is_err() {
                    break;
                }
            }
        })
        .detach();
        self.markdown_preview = Some(MarkdownPreviewSlot {
            app: handle.app,
            update_text: handle.update_text,
            dark,
            font_size,
        });
    }

    pub(super) fn ensure_html_preview(&mut self, html: Arc<str>, window: &mut Window, cx: &mut Context<Self>) {
        if self.occluded {
            self.drop_html_preview();
            return;
        }
        let dark = Ui::get(cx).colors.dark;
        if let Some(app) = &self.html_preview {
            if self.html_preview_dark != Some(dark) {
                self.html_preview_dark = Some(dark);
                app.update(cx, |app, cx| app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx));
            }
            return;
        }
        if self.html_preview_error.is_some() {
            return;
        }
        let bundle = match build_html_preview_bundle() {
            Ok(b) => b,
            Err(err) => {
                self.html_preview_error = Some(err.to_string());
                return;
            }
        };
        ensure_ui_sets();
        let covered = self.html_covered();
        let options = AppOptions {
            appearance: Appearance::System,
            data_dir: views_data_dir(),
            inline_root: true,
            ..Default::default()
        };
        let app = cx.new(|cx| {
            let app = AppView::new(options, window, cx);
            app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx);
            let host = app.host();
            let mut params = serde_json::Map::new();
            params.insert("html".into(), serde_json::Value::String(html.to_string()));
            params.insert("covered".into(), serde_json::Value::Bool(covered));
            host.set_params(params);
            app.on_error(|message| {
                tracing::warn!(target: "vibevalley::viewer", %message, "html preview error");
            });
            app.load(NshApp::Js(bundle));
            app
        });
        self.html_preview = Some(app);
        self.html_preview_dark = Some(dark);
    }

    pub fn path(&self) -> &Path {
        &self.path
    }

    pub fn status(&self) -> String {
        match &self.state {
            State::Loading => "loading".into(),
            State::Text { lines, language, .. } => {
                format!("text {} lines {}", lines.len(), language.as_ref().map_or("plain", |l| l.0.as_str()))
            }
            State::Image => "image".into(),
            State::Binary(n) => format!("binary {n} bytes"),
            State::TooLarge(n) => format!("too large {n} bytes"),
            State::Error(e) => format!("error {e}"),
        }
    }

    pub fn reloads(&self) -> u64 {
        self.reloads
    }

    pub fn reload(&mut self, cx: &mut Context<Self>) {
        self.load_gen = self.load_gen.wrapping_add(1);
        let generation = self.load_gen;
        if matches!(self.state, State::Loading) {
            self.show_skeleton = false;
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_millis(150)).await;
                let _ = this.update(cx, |v, cx| {
                    if v.load_gen == generation && matches!(v.state, State::Loading) {
                        v.show_skeleton = true;
                        cx.notify();
                    }
                });
            })
            .detach();
        }
        let path = self.path.clone();
        let is_html = is_html_path(&path);
        let is_md_path = is_markdown_path(&path);
        let task = cx.background_spawn(async move {
            match v_vfs::load_file(&path, MAX_BYTES) {
                Ok(FileContent::Text { text, language }) => {
                    let is_md = is_md_path || language.as_ref().is_some_and(|l| l.0 == "markdown");
                    let lines = prepare(&text, language.as_ref());
                    let html_doc = is_html.then(|| Arc::<str>::from(build_html_preview_document(&text)));
                    let markdown_doc = is_md.then(|| Arc::<str>::from(text));
                    State::Text {
                        lines: Arc::new(lines),
                        language,
                        html_doc,
                        markdown_doc,
                    }
                }
                Ok(FileContent::Image { .. }) => State::Image,
                Ok(FileContent::Binary { size }) => State::Binary(size),
                Ok(FileContent::TooLarge { size }) => State::TooLarge(size),
                Err(e) => State::Error(e.to_string()),
            }
        });
        cx.spawn(async move |this, cx| {
            let state = task.await;
            let _ = this.update(cx, |v, cx| {
                if v.load_gen != generation {
                    return;
                }
                v.state = state;
                v.show_skeleton = false;
                v.reloads += 1;
                if let (State::Text { html_doc: Some(html), .. }, Some(app)) = (&v.state, &v.html_preview) {
                    HtmlPreviewEvent::Html(html.as_ref()).emit(&app.read(cx).host());
                } else if !matches!(v.state, State::Text { html_doc: Some(_), .. }) {
                    v.drop_html_preview();
                }
                if let (State::Text { markdown_doc: Some(md), .. }, Some(slot)) = (&v.state, &v.markdown_preview) {
                    (slot.update_text)(md.as_ref());
                } else if !matches!(v.state, State::Text { markdown_doc: Some(_), .. }) {
                    v.markdown_preview = None;
                }
                if let Some(line) = v.pending_line.take() {
                    v.scroll_to_line(line, cx);
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// 1-based line, as search hits give it.
    pub fn scroll_to_line(&mut self, line: u32, cx: &mut Context<Self>) {
        if self.is_html() || self.is_markdown() {
            self.preview_mode = PreviewMode::Source;
            self.drop_html_preview();
        }
        match self.state {
            State::Text { .. } => self.scroll.scroll_to_item(line.saturating_sub(1) as usize, ScrollStrategy::Center),
            _ => self.pending_line = Some(line),
        }
        cx.notify();
    }

    pub(super) fn is_markdown(&self) -> bool {
        matches!(&self.state, State::Text { language: Some(l), .. } if l.0 == "markdown") || is_markdown_path(&self.path)
    }

    pub(super) fn is_html(&self) -> bool {
        is_html_path(&self.path)
    }
}

impl EventEmitter<ViewerEvent> for FileViewer {}

impl Focusable for FileViewer {
    fn focus_handle(&self, cx: &gpui::App) -> FocusHandle {
        if self.is_markdown()
            && self.preview_mode == PreviewMode::Preview
            && let Some(slot) = &self.markdown_preview
        {
            return slot.app.read(cx).focus_handle(cx);
        }
        self.focus.clone()
    }
}

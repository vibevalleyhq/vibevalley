//! First-class `nsh` `NativeComponent` hosts for GPUI views embedded inside TSX pages.
//!
//! Registering these components on the workbench `AppView` replaces legacy cyclic
//! `GPUI -> TSX -> coordinate IPC -> GPUI overlay` ping-pong: `nsh-platform-gpui` lays
//! out and paints each GPUI view in the exact same `SurfaceElement::prepaint` frame as
//! its TSX container, with zero coordinate IPC, zero resize desync, and natural
//! Z-ordering beneath TSX popovers and modals.

use std::cell::RefCell;
use std::path::PathBuf;
use std::rc::Rc;

use gpui::{
    AnyElement, App, AppContext as _, Entity, FocusHandle, Focusable as _, IntoElement as _, ParentElement as _, Styled as _, Subscription, WeakEntity, Window,
    div,
};
use nsh_platform_gpui::{ComponentContext, NativeComponent};
use serde_json::{Value, json};
use vibevalley_server::ServerExt as _;
use vibevalley_workspace::DiffSpec;

use crate::diff::{DiffView, DiffViewOptions, Mode as DiffMode};
use crate::viewer::FileViewer;
use crate::whiteboard::{WhiteboardEvent, WhiteboardView};

use super::Shell;

pub const CODE_VIEWPORT_COMPONENT: &str = "vv.code-viewport";
pub const WHITEBOARD_VIEWPORT_COMPONENT: &str = "vv.whiteboard-viewport";

#[derive(Default)]
struct CodeViewportRegistryInner {
    active_diff: Option<WeakEntity<DiffView>>,
    active_file: Option<WeakEntity<FileViewer>>,
    active_whiteboard: Option<WeakEntity<WhiteboardView>>,
    file_active: bool,
}

/// Handle kept by `Shell` so git refreshes can reload the embedded `/code` `DiffView`,
/// modal/palette overlays can occlude an embedded HTML-preview `FileViewer` `WKWebView`,
/// and VDP can inspect or type into the active embedded `/notes` `WhiteboardView`.
#[derive(Clone, Default)]
pub struct CodeViewportRegistry {
    inner: Rc<RefCell<CodeViewportRegistryInner>>,
}

impl CodeViewportRegistry {
    pub fn reload_active_diff(&self, cx: &mut App) {
        let diff = self.inner.borrow().active_diff.as_ref().and_then(WeakEntity::upgrade);
        if let Some(diff) = diff {
            diff.update(cx, |v, cx| v.reload(cx));
        }
    }

    pub fn sync_file_occlusion(&self, unoccluded: bool, cx: &mut App) {
        let (file, file_active) = {
            let guard = self.inner.borrow();
            (guard.active_file.as_ref().and_then(WeakEntity::upgrade), guard.file_active)
        };
        if let Some(file) = file {
            let shown = unoccluded && file_active;
            file.update(cx, |v, cx| v.set_occluded(!shown, cx));
        }
    }

    pub fn set_active_whiteboard(&self, view: Option<WeakEntity<WhiteboardView>>) {
        self.inner.borrow_mut().active_whiteboard = view;
    }

    pub fn whiteboard_debug_state(&self, cx: &App) -> Option<Value> {
        let wb = self.inner.borrow().active_whiteboard.as_ref().and_then(WeakEntity::upgrade)?;
        Some(wb.read(cx).debug_state())
    }

    pub fn type_into_whiteboard(&self, text: &str, cx: &mut App) -> bool {
        let Some(wb) = self.inner.borrow().active_whiteboard.as_ref().and_then(WeakEntity::upgrade) else {
            return false;
        };
        wb.update(cx, |v, cx| v.insert_ime_text(text, cx))
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
enum CodeViewportKind {
    #[default]
    Empty,
    Diff,
    File,
}

impl CodeViewportKind {
    fn from_prop(raw: Option<&str>) -> Self {
        match raw {
            Some("diff") => Self::Diff,
            Some("file") => Self::File,
            _ => Self::Empty,
        }
    }
}

/// Embedded native GPUI `DiffView` / `FileViewer` inside `/code` (`vv.code-viewport`).
struct CodeViewportComponent {
    cx: ComponentContext,
    shell: WeakEntity<Shell>,
    registry: CodeViewportRegistry,
    active: bool,
    kind: CodeViewportKind,
    repo_path: String,
    path: String,
    staged: bool,
    commit_id: String,
    mode: String,
    ignore_whitespace: bool,
    hunk_nav_seq: String,
    dirty: bool,
    diff: Option<Entity<DiffView>>,
    _diff_sub: Option<Subscription>,
    file: Option<(PathBuf, Entity<FileViewer>)>,
    focus: Option<FocusHandle>,
}

impl CodeViewportComponent {
    fn new(cx: ComponentContext, shell: WeakEntity<Shell>, registry: CodeViewportRegistry) -> Self {
        Self {
            cx,
            shell,
            registry,
            active: false,
            kind: CodeViewportKind::Empty,
            repo_path: String::new(),
            path: String::new(),
            staged: false,
            commit_id: String::new(),
            mode: String::new(),
            ignore_whitespace: false,
            hunk_nav_seq: String::new(),
            dirty: true,
            diff: None,
            _diff_sub: None,
            file: None,
            focus: None,
        }
    }

    fn resolve_root(&self, cx: &App) -> Option<PathBuf> {
        // Prefer Shell's active workspace project root (which tracks the selected worktree);
        // fall back to the prop-provided path when Shell has not activated a project yet.
        self.shell
            .read_with(cx, |s, _| s.workspace.ws.active().map(|p| p.root().to_path_buf()))
            .ok()
            .flatten()
            .or_else(|| (!self.repo_path.is_empty()).then(|| PathBuf::from(&self.repo_path)))
    }

    fn hide_file(&self, cx: &mut App) {
        if let Some((_, viewer)) = &self.file {
            viewer.update(cx, |v, cx| v.set_occluded(true, cx));
        }
        self.registry.inner.borrow_mut().file_active = false;
    }

    fn sync(&mut self, cx: &mut App) {
        self.dirty = false;
        if !self.active || self.kind == CodeViewportKind::Empty {
            self.hide_file(cx);
            self.focus = None;
            return;
        }
        let Some(root) = self.resolve_root(cx) else {
            self.hide_file(cx);
            self.focus = None;
            return;
        };
        match self.kind {
            CodeViewportKind::Empty => {
                self.hide_file(cx);
                self.focus = None;
            }
            CodeViewportKind::Diff => {
                self.hide_file(cx);
                let spec = if !self.commit_id.is_empty() {
                    DiffSpec::Commit { id: self.commit_id.clone() }
                } else if self.staged {
                    DiffSpec::Staged
                } else {
                    DiffSpec::Unstaged
                };
                let rel_path = (!self.path.is_empty()).then(|| PathBuf::from(&self.path));
                let diff_mode = match self.mode.as_str() {
                    "split" => Some(DiffMode::Split),
                    "unified" => Some(DiffMode::Unified),
                    _ => None,
                };
                let options = DiffViewOptions {
                    mode: diff_mode,
                    ignore_whitespace: self.ignore_whitespace,
                    embedded: true,
                };
                if let Some(existing) = self.diff.clone() {
                    existing.update(cx, |v, cx| {
                        v.set_target(root, spec, rel_path, options, cx);
                    });
                    self.focus = Some(existing.read(cx).focus_handle(cx));
                    self.registry.inner.borrow_mut().active_diff = Some(existing.downgrade());
                } else {
                    let view = cx.new(|cx| DiffView::new(root.clone(), spec.clone(), rel_path.clone(), cx));
                    view.update(cx, |v, cx| {
                        v.set_target(root, spec, rel_path, options, cx);
                    });
                    let shell_weak = self.shell.clone();
                    let sub = cx.subscribe(&view, move |_, _: &crate::diff::DiffChanged, cx| {
                        let _ = shell_weak.update(cx, |this, cx| {
                            if let Some(id) = this.workspace.ws.active_id() {
                                this.refresh_git(id, cx);
                            }
                        });
                    });
                    self.focus = Some(view.read(cx).focus_handle(cx));
                    self.registry.inner.borrow_mut().active_diff = Some(view.downgrade());
                    self.diff = Some(view);
                    self._diff_sub = Some(sub);
                }
            }
            CodeViewportKind::File => {
                if self.path.is_empty() {
                    self.hide_file(cx);
                    self.focus = None;
                    return;
                }
                let full_path = {
                    let p = PathBuf::from(&self.path);
                    if p.is_absolute() { p } else { root.join(p) }
                };
                let already_same = self.file.as_ref().is_some_and(|(p, _)| *p == full_path);
                if !already_same {
                    self.hide_file(cx);
                    let view = cx.new(|cx| FileViewer::new(full_path.clone(), cx));
                    self.file = Some((full_path, view));
                }
                if let Some((_, viewer)) = &self.file {
                    viewer.update(cx, |v, cx| v.set_occluded(false, cx));
                    self.focus = Some(viewer.read(cx).focus_handle(cx));
                    let mut reg = self.registry.inner.borrow_mut();
                    reg.active_file = Some(viewer.downgrade());
                    reg.file_active = true;
                }
            }
        }
    }
}

impl Drop for CodeViewportComponent {
    fn drop(&mut self) {
        let mut reg = self.registry.inner.borrow_mut();
        reg.active_diff = None;
        reg.active_file = None;
        reg.file_active = false;
    }
}

impl NativeComponent for CodeViewportComponent {
    fn render(&mut self, _window: &mut Window, cx: &mut App) -> Option<AnyElement> {
        if self.dirty {
            self.sync(cx);
        }
        if !self.active {
            return None;
        }
        match self.kind {
            CodeViewportKind::Empty => None,
            CodeViewportKind::Diff => self.diff.as_ref().map(|v| div().size_full().child(v.clone()).into_any_element()),
            CodeViewportKind::File => self.file.as_ref().map(|(_, v)| div().size_full().child(v.clone()).into_any_element()),
        }
    }

    fn focus_handle(&self) -> Option<FocusHandle> {
        self.focus.clone()
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, _window: &mut Window, cx: &mut App) {
        match name {
            "active" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.active != next {
                    self.active = next;
                    self.dirty = true;
                    if !next {
                        self.hide_file(cx);
                    }
                    self.cx.redraw();
                }
            }
            "kind" => {
                let next = CodeViewportKind::from_prop(value.and_then(Value::as_str));
                if self.kind != next {
                    self.kind = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "repoPath" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.repo_path != next {
                    self.repo_path.clear();
                    self.repo_path.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "path" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.path != next {
                    self.path.clear();
                    self.path.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "staged" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.staged != next {
                    self.staged = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "commitId" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.commit_id != next {
                    self.commit_id.clear();
                    self.commit_id.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "mode" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.mode != next {
                    self.mode.clear();
                    self.mode.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "ignoreWhitespace" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.ignore_whitespace != next {
                    self.ignore_whitespace = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "hunkNavSeq" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if !next.is_empty() && self.hunk_nav_seq != next {
                    self.hunk_nav_seq.clear();
                    self.hunk_nav_seq.push_str(next);
                    if let Some(diff) = self.diff.clone() {
                        let delta = if next.starts_with("prev:") { -1 } else { 1 };
                        diff.update(cx, |v, cx| v.step_hunk(delta, cx));
                    }
                }
            }
            _ => {}
        }
    }
}

type LoadedBoardKey = (String, i64, Option<i64>);

/// Embedded native GPUI Metal whiteboard inside `/notes` (`vv.whiteboard-viewport`).
struct WhiteboardViewportComponent {
    cx: ComponentContext,
    registry: CodeViewportRegistry,
    active: bool,
    note_id: String,
    title: String,
    seq: i64,
    version: Option<i64>,
    read_only: bool,
    live_phase: String,
    live_muted: bool,
    dirty: bool,
    loaded: Rc<RefCell<Option<LoadedBoardKey>>>,
    fetch_gen: Rc<RefCell<u64>>,
    active_flag: Rc<RefCell<bool>>,
    view: Option<Entity<WhiteboardView>>,
    _sub: Option<Subscription>,
    focus: Option<FocusHandle>,
}

impl WhiteboardViewportComponent {
    fn new(cx: ComponentContext, registry: CodeViewportRegistry) -> Self {
        Self {
            cx,
            registry,
            active: false,
            note_id: String::new(),
            title: String::new(),
            seq: 0,
            version: None,
            read_only: false,
            live_phase: "idle".to_owned(),
            live_muted: false,
            dirty: true,
            loaded: Rc::new(RefCell::new(None)),
            fetch_gen: Rc::new(RefCell::new(0)),
            active_flag: Rc::new(RefCell::new(false)),
            view: None,
            _sub: None,
            focus: None,
        }
    }

    fn clear_voice_context(&self, cx: &App) {
        if let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
            && let Some(voice) = hub.0.server().voice()
        {
            voice.set_viewport_context(None);
        }
    }

    fn ensure_view(&mut self, cx: &mut App) {
        if self.view.is_some() {
            return;
        }
        let view = cx.new(|cx| WhiteboardView::new(self.note_id.clone(), &self.title, "", 0, self.read_only, cx));
        let loaded_ref = self.loaded.clone();
        let active_flag = self.active_flag.clone();
        let emit_cx = self.cx.clone();
        let sub = cx.subscribe(&view, move |view_ent, event: &WhiteboardEvent, cx| match event {
            WhiteboardEvent::PatchBoard { note_id, ops } => {
                let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>() else { return };
                let server = hub.0.server().clone();
                let note_id_owned = note_id.clone();
                let payload = json!({
                    "id": note_id,
                    "ops": ops,
                });
                let view_weak = view_ent.downgrade();
                let loaded_ref = loaded_ref.clone();
                cx.spawn(async move |cx| {
                    let res = cx
                        .background_executor()
                        .spawn(async move {
                            server
                                .call_with(vibevalley_server::CallerContext::default(), "note.canvas.patch".to_owned(), payload)
                                .await
                        })
                        .await;
                    if let Some(val) = res.data
                        && let Ok(patched) = serde_json::from_value::<vibevalley_protocol::NoteCanvasMutationResult>(val)
                    {
                        let next_seq = patched.seq;
                        let _ = view_weak.update(cx, |v, _| v.mark_persisted_seq(&note_id_owned, next_seq));
                        let mut loaded = loaded_ref.borrow_mut();
                        if loaded.as_ref().is_some_and(|(id, _, ver)| id == &note_id_owned && ver.is_none()) {
                            *loaded = Some((note_id_owned, next_seq, None));
                        }
                    }
                })
                .detach();
            }
            WhiteboardEvent::PersistBoard { note_id, board_json } => {
                let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>() else { return };
                let server = hub.0.server().clone();
                let note_id_owned = note_id.clone();
                let payload = json!({
                    "id": note_id,
                    "files": [{
                        "path": "structure/board.json",
                        "content": board_json,
                        "mime": "application/json",
                    }],
                });
                let view_weak = view_ent.downgrade();
                let loaded_ref = loaded_ref.clone();
                cx.spawn(async move |cx| {
                    let res = cx
                        .background_executor()
                        .spawn(async move {
                            server
                                .call_with(vibevalley_server::CallerContext::default(), "note.file.write".to_owned(), payload)
                                .await
                        })
                        .await;
                    if let Some(val) = res.data
                        && let Ok(written) = serde_json::from_value::<vibevalley_protocol::NoteFileWriteResult>(val)
                    {
                        let next_seq = written.seq;
                        let _ = view_weak.update(cx, |v, _| v.mark_persisted_seq(&note_id_owned, next_seq));
                        let mut loaded = loaded_ref.borrow_mut();
                        if loaded.as_ref().is_some_and(|(id, _, ver)| id == &note_id_owned && ver.is_none()) {
                            *loaded = Some((note_id_owned, next_seq, None));
                        }
                    }
                })
                .detach();
            }
            WhiteboardEvent::ViewportContext(ctx) => {
                if *active_flag.borrow()
                    && let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
                    && let Some(voice) = hub.0.server().voice()
                {
                    voice.set_viewport_context(Some(ctx.clone()));
                }
            }
            WhiteboardEvent::ViewportChanged { pan_x, pan_y, zoom } => {
                if *active_flag.borrow() {
                    emit_cx.emit("viewportChange", json!({ "panX": pan_x, "panY": pan_y, "zoom": zoom }));
                }
            }
            WhiteboardEvent::SelectionChanged { selected_ids } => {
                if *active_flag.borrow() {
                    emit_cx.emit("boardSelection", json!({ "selectedIds": selected_ids }));
                }
            }
            WhiteboardEvent::OpenChatWithSelection { note_id, selected_ids } => {
                if *active_flag.borrow() {
                    emit_cx.emit("openChat", json!({ "noteId": note_id, "selectedIds": selected_ids }));
                }
            }
            WhiteboardEvent::ImportDroppedFiles { note_id, paths } => {
                let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>() else { return };
                let server = hub.0.server().clone();
                let note_id_owned = note_id.clone();
                let image_paths: Vec<PathBuf> = paths
                    .iter()
                    .filter(|p| {
                        p.extension()
                            .and_then(|e| e.to_str())
                            .is_some_and(|ext| matches!(ext.to_ascii_lowercase().as_str(), "png" | "jpg" | "jpeg" | "webp" | "gif"))
                    })
                    .cloned()
                    .collect();
                if image_paths.is_empty() {
                    return;
                }
                cx.spawn(async move |cx| {
                    cx.background_executor()
                        .spawn(async move {
                            for path in image_paths {
                                let alt = path.file_stem().and_then(|s| s.to_str()).unwrap_or("Image").to_owned();
                                let import_res = server
                                    .clone()
                                    .call_with(
                                        vibevalley_server::CallerContext::default(),
                                        "note.asset.import".to_owned(),
                                        json!({
                                            "id": note_id_owned,
                                            "sourcePath": path.to_string_lossy(),
                                        }),
                                    )
                                    .await;
                                if let Some(val) = import_res.data
                                    && let Ok(imported) = serde_json::from_value::<vibevalley_protocol::NoteAssetImportResult>(val)
                                {
                                    let _ = server
                                        .clone()
                                        .call_with(
                                            vibevalley_server::CallerContext::default(),
                                            "note.canvas.pinImage".to_owned(),
                                            json!({
                                                "id": note_id_owned,
                                                "uri": imported.asset_path,
                                                "alt": alt,
                                            }),
                                        )
                                        .await;
                                }
                            }
                        })
                        .await;
                })
                .detach();
            }
            WhiteboardEvent::StartLiveAssistant { note_id } => {
                if let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
                    && let Some(voice) = hub.0.server().voice()
                {
                    voice.set_viewport_context(Some(view_ent.read(cx).voice_viewport_context()));
                }
                if *active_flag.borrow() {
                    emit_cx.emit("startLiveAssistant", json!({ "noteId": note_id }));
                }
            }
        });
        if let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
            && let Some(voice) = hub.0.server().voice()
            && let Some(mut rx) = voice.subscribe_canvas_commands()
        {
            let view_weak = view.downgrade();
            cx.spawn(async move |cx| {
                loop {
                    match rx.recv().await {
                        Ok(cmd) => {
                            if view_weak.update(cx, |v, cx| v.apply_voice_command(cmd, cx)).is_err() {
                                break;
                            }
                        }
                        Err(tokio::sync::broadcast::error::RecvError::Lagged(skipped)) => {
                            tracing::warn!(skipped, "whiteboard voice command receiver lagged");
                        }
                        Err(tokio::sync::broadcast::error::RecvError::Closed) => break,
                    }
                }
            })
            .detach();
        }
        self.focus = Some(view.read(cx).focus_handle(cx));
        self.registry.set_active_whiteboard(Some(view.downgrade()));
        self.view = Some(view);
        self._sub = Some(sub);
    }

    fn sync(&mut self, cx: &mut App) {
        self.dirty = false;
        *self.active_flag.borrow_mut() = self.active;
        if !self.active || self.note_id.is_empty() {
            self.clear_voice_context(cx);
            self.registry.set_active_whiteboard(None);
            return;
        }
        self.ensure_view(cx);
        if let Some(view) = &self.view {
            let phase = self.live_phase.clone();
            let muted = self.live_muted;
            view.update(cx, |v, cx| v.set_live_status(&phase, muted, cx));
            self.registry.set_active_whiteboard(Some(view.downgrade()));
        }
        let needs_fetch = self.loaded.borrow().as_ref().is_none_or(|(loaded_id, loaded_seq, loaded_ver)| {
            loaded_id != &self.note_id || *loaded_ver != self.version || (self.version.is_none() && self.seq > *loaded_seq)
        });
        if needs_fetch {
            let next_gen = {
                let mut g = self.fetch_gen.borrow_mut();
                *g = g.wrapping_add(1);
                *g
            };
            let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>() else { return };
            let server = hub.0.server().clone();
            let note_id_req = self.note_id.clone();
            let title_req = self.title.clone();
            let seq = self.seq;
            let version = self.version;
            let read_only = self.read_only || version.is_some();
            let mut payload = json!({
                "id": note_id_req,
                "path": "structure/board.json",
            });
            if let Some(ver) = version
                && let Some(obj) = payload.as_object_mut()
            {
                obj.insert("version".to_owned(), json!(ver));
            }
            let fetch_gen = self.fetch_gen.clone();
            let loaded_ref = self.loaded.clone();
            let active_flag = self.active_flag.clone();
            let view_weak = self.view.as_ref().map(Entity::downgrade);
            let redraw_cx = self.cx.clone();
            cx.spawn(async move |cx| {
                let res = cx
                    .background_executor()
                    .spawn(async move {
                        server
                            .call_with(vibevalley_server::CallerContext::default(), "note.file.get".to_owned(), payload)
                            .await
                    })
                    .await;
                let board_json = if let Some(val) = res.data {
                    serde_json::from_value::<vibevalley_protocol::NoteFileContent>(val)
                        .map(|f| f.content)
                        .unwrap_or_default()
                } else {
                    String::new()
                };
                if *fetch_gen.borrow() != next_gen || !*active_flag.borrow() {
                    return;
                }
                *loaded_ref.borrow_mut() = Some((note_id_req.clone(), seq, version));
                if let Some(view_weak) = view_weak {
                    let _ = view_weak.update(cx, |v, cx| {
                        v.sync_board(&note_id_req, &title_req, &board_json, seq, read_only, cx);
                        if let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
                            && let Some(voice) = hub.0.server().voice()
                        {
                            voice.set_viewport_context(Some(v.voice_viewport_context()));
                        }
                    });
                    redraw_cx.redraw();
                }
            })
            .detach();
        } else if let Some(view) = self.view.clone() {
            let effective_ro = self.read_only || self.version.is_some();
            if view.read(cx).read_only != effective_ro {
                view.update(cx, |v, cx| {
                    v.read_only = effective_ro;
                    cx.notify();
                });
            }
            if let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
                && let Some(voice) = hub.0.server().voice()
            {
                voice.set_viewport_context(Some(view.read(cx).voice_viewport_context()));
            }
        }
    }
}

impl Drop for WhiteboardViewportComponent {
    fn drop(&mut self) {
        *self.active_flag.borrow_mut() = false;
        self.registry.set_active_whiteboard(None);
    }
}

impl NativeComponent for WhiteboardViewportComponent {
    fn render(&mut self, _window: &mut Window, cx: &mut App) -> Option<AnyElement> {
        if self.dirty {
            self.sync(cx);
        }
        if !self.active {
            return None;
        }
        self.view.as_ref().map(|v| div().size_full().child(v.clone()).into_any_element())
    }

    fn focus_handle(&self) -> Option<FocusHandle> {
        self.focus.clone()
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, _window: &mut Window, cx: &mut App) {
        match name {
            "active" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.active != next {
                    self.active = next;
                    *self.active_flag.borrow_mut() = next;
                    self.dirty = true;
                    if !next {
                        self.clear_voice_context(cx);
                    }
                    self.cx.redraw();
                }
            }
            "noteId" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.note_id != next {
                    self.note_id.clear();
                    self.note_id.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "title" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.title != next {
                    self.title.clear();
                    self.title.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "seq" => {
                let next = value.and_then(Value::as_i64).unwrap_or(0);
                if self.seq != next {
                    self.seq = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "version" => {
                let next = value.and_then(Value::as_i64);
                if self.version != next {
                    self.version = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "readOnly" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.read_only != next {
                    self.read_only = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "livePhase" => {
                let next = value.and_then(Value::as_str).unwrap_or("idle");
                if self.live_phase != next {
                    self.live_phase.clear();
                    self.live_phase.push_str(next);
                    if let Some(view) = &self.view {
                        let phase = self.live_phase.clone();
                        let muted = self.live_muted;
                        view.update(cx, |v, cx| v.set_live_status(&phase, muted, cx));
                    }
                    self.cx.redraw();
                }
            }
            "liveMuted" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.live_muted != next {
                    self.live_muted = next;
                    if let Some(view) = &self.view {
                        let phase = self.live_phase.clone();
                        let muted = self.live_muted;
                        view.update(cx, |v, cx| v.set_live_status(&phase, muted, cx));
                    }
                    self.cx.redraw();
                }
            }
            _ => {}
        }
    }
}

/// Registers all embedded GPUI native components on the workbench `HostedView`.
pub fn register_workbench_components(workbench: &Entity<crate::hosted::HostedView>, shell: WeakEntity<Shell>, code_registry: CodeViewportRegistry, cx: &App) {
    let wb_registry = code_registry.clone();
    workbench.read(cx).register_component(
        CODE_VIEWPORT_COMPONENT,
        Rc::new(move |ctx| Box::new(CodeViewportComponent::new(ctx, shell.clone(), code_registry.clone()))),
        cx,
    );
    workbench.read(cx).register_component(
        WHITEBOARD_VIEWPORT_COMPONENT,
        Rc::new(move |ctx| Box::new(WhiteboardViewportComponent::new(ctx, wb_registry.clone()))),
        cx,
    );
}

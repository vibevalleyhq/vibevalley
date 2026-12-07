//! Embedded native GPUI Metal whiteboard adapter inside `/notes` (`vv.whiteboard-viewport`).

use std::cell::RefCell;
use std::future::Future;
use std::path::PathBuf;
use std::pin::Pin;
use std::rc::Rc;
use std::sync::Arc;

use base64::Engine as _;
use gpui::{
    AnyElement, App, AppContext as _, Entity, FocusHandle, Focusable as _, IntoElement as _, ParentElement as _, Styled as _, Subscription, Window, div,
};
use nsh_platform_gpui::{ComponentContext, NativeComponent};
use serde_json::{Value, json};
use v_gpui::whiteboard::{
    WhiteboardAssetLoader, WhiteboardEvent, WhiteboardGuidanceCommand, WhiteboardPatchEntry, WhiteboardPatchOpKind, WhiteboardView, WhiteboardViewportSnapshot,
};
use vibevalley_server::ServerExt as _;

use super::ViewportRegistry;

pub const WHITEBOARD_VIEWPORT_COMPONENT: &str = "vv.whiteboard-viewport";

struct BridgeAssetLoader {
    server: Arc<dyn vibevalley_server::Server>,
}

impl WhiteboardAssetLoader for BridgeAssetLoader {
    fn load_asset(&self, note_id: String, rel_path: String) -> Pin<Box<dyn Future<Output = Option<Vec<u8>>> + Send>> {
        let server = self.server.clone();
        Box::pin(async move {
            let payload = json!({
                "id": note_id,
                "path": rel_path,
            });
            let file: vibevalley_protocol::NoteFileContent =
                crate::hosted::call_server_typed(&server, vibevalley_server::CallerContext::default(), "note.file.get", payload)
                    .await
                    .ok()?;
            match file.encoding {
                vibevalley_protocol::NoteFileEncoding::Base64 => base64::engine::general_purpose::STANDARD.decode(file.content.trim()).ok(),
                vibevalley_protocol::NoteFileEncoding::Utf8 => Some(file.content.into_bytes()),
            }
        })
    }
}

fn to_voice_viewport_context(snap: WhiteboardViewportSnapshot) -> vibevalley_server::gateway::api::VoiceViewportContext {
    vibevalley_server::gateway::api::VoiceViewportContext {
        note_id: snap.note_id,
        title: snap.title,
        selected_ids: snap.selected_ids,
        selected_labels: snap.selected_labels,
        viewport_x: snap.viewport_x,
        viewport_y: snap.viewport_y,
        viewport_w: snap.viewport_w,
        viewport_h: snap.viewport_h,
        zoom: snap.zoom,
        active_agents: Vec::new(),
    }
}

fn to_guidance_command(cmd: vibevalley_server::gateway::api::WhiteboardVoiceCommand) -> WhiteboardGuidanceCommand {
    match cmd {
        vibevalley_server::gateway::api::WhiteboardVoiceCommand::Focus {
            note_id,
            element_ids,
            fit_all,
            zoom,
        } => WhiteboardGuidanceCommand::Focus {
            note_id,
            element_ids,
            fit_all,
            zoom,
        },
        vibevalley_server::gateway::api::WhiteboardVoiceCommand::Highlight {
            note_id,
            element_ids,
            dim_others,
            clear,
        } => WhiteboardGuidanceCommand::Highlight {
            note_id,
            element_ids,
            dim_others,
            clear,
        },
    }
}

v_core::mirror_enum!(
    fn to_canvas_patch_op(WhiteboardPatchOpKind) -> vibevalley_protocol::CanvasPatchOpKind {
        UpsertElement, DeleteElement, SetMeta
    }
);

fn to_canvas_patch_entries(ops: &[WhiteboardPatchEntry]) -> Vec<vibevalley_protocol::CanvasPatchEntry> {
    ops.iter()
        .map(|entry| vibevalley_protocol::CanvasPatchEntry {
            op: to_canvas_patch_op(entry.op),
            element_id: entry.element_id.clone(),
            value_json: entry.value_json.clone(),
        })
        .collect()
}

type LoadedBoardKey = (String, i64, Option<i64>);

/// Embedded native GPUI Metal whiteboard inside `/notes` (`vv.whiteboard-viewport`).
pub(super) struct WhiteboardViewportComponent {
    cx: ComponentContext,
    registry: ViewportRegistry,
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
    pub(super) fn new(cx: ComponentContext, registry: ViewportRegistry) -> Self {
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
        let asset_loader = cx.try_global::<crate::hosted::BridgeHub>().map(|hub| {
            Arc::new(BridgeAssetLoader {
                server: hub.0.server().clone(),
            }) as Arc<dyn WhiteboardAssetLoader>
        });
        let view = cx.new(|cx| WhiteboardView::new(self.note_id.clone(), &self.title, "", 0, self.read_only, asset_loader, cx));
        let loaded_ref = self.loaded.clone();
        let active_flag = self.active_flag.clone();
        let emit_cx = self.cx.clone();
        let sub = cx.subscribe(&view, move |view_ent, event: &WhiteboardEvent, cx| match event {
            WhiteboardEvent::PatchBoard { note_id, ops } => {
                let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>() else { return };
                let server = hub.0.server().clone();
                let note_id_owned = note_id.clone();
                let protocol_ops = to_canvas_patch_entries(ops);
                let payload = json!({
                    "id": note_id,
                    "ops": protocol_ops,
                });
                let view_weak = view_ent.downgrade();
                let loaded_ref = loaded_ref.clone();
                cx.spawn(async move |cx| {
                    let patched = cx
                        .background_executor()
                        .spawn(async move {
                            crate::hosted::call_server_typed::<vibevalley_protocol::NoteCanvasMutationResult>(
                                &server,
                                vibevalley_server::CallerContext::default(),
                                "note.canvas.patch",
                                payload,
                            )
                            .await
                            .ok()
                        })
                        .await;
                    if let Some(patched) = patched {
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
                    let written = cx
                        .background_executor()
                        .spawn(async move {
                            crate::hosted::call_server_typed::<vibevalley_protocol::NoteFileWriteResult>(
                                &server,
                                vibevalley_server::CallerContext::default(),
                                "note.file.write",
                                payload,
                            )
                            .await
                            .ok()
                        })
                        .await;
                    if let Some(written) = written {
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
                    voice.set_viewport_context(Some(to_voice_viewport_context(ctx.clone())));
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
                                if let Ok(imported) = crate::hosted::call_server_typed::<vibevalley_protocol::NoteAssetImportResult>(
                                    &server,
                                    vibevalley_server::CallerContext::default(),
                                    "note.asset.import",
                                    json!({
                                        "id": note_id_owned,
                                        "sourcePath": path.to_string_lossy(),
                                    }),
                                )
                                .await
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
                    voice.set_viewport_context(Some(to_voice_viewport_context(view_ent.read(cx).viewport_snapshot())));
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
                            if view_weak.update(cx, |v, cx| v.apply_guidance_command(to_guidance_command(cmd), cx)).is_err() {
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
                let board_json = cx
                    .background_executor()
                    .spawn(async move {
                        crate::hosted::call_server_typed::<vibevalley_protocol::NoteFileContent>(
                            &server,
                            vibevalley_server::CallerContext::default(),
                            "note.file.get",
                            payload,
                        )
                        .await
                        .map(|f| f.content)
                        .unwrap_or_default()
                    })
                    .await;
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
                            voice.set_viewport_context(Some(to_voice_viewport_context(v.viewport_snapshot())));
                        }
                    });
                    redraw_cx.redraw();
                }
            })
            .detach();
        } else if let Some(view) = self.view.clone() {
            let effective_ro = self.read_only || self.version.is_some();
            if view.read(cx).is_read_only() != effective_ro {
                view.update(cx, |v, cx| {
                    v.set_read_only(effective_ro, cx);
                });
            }
            if let Some(hub) = cx.try_global::<crate::hosted::BridgeHub>()
                && let Some(voice) = hub.0.server().voice()
            {
                voice.set_viewport_context(Some(to_voice_viewport_context(view.read(cx).viewport_snapshot())));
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

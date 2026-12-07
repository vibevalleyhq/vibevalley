//! Embedded native GPUI Metal whiteboard surface inside `/notes` (`vv.whiteboard-viewport`).
//!
//! Speaks typed [`vibevalley_protocol::ops`] directly and syncs user viewport/selection and
//! agent `CanvasGuidance` (`focus` / `highlight`) over the shared [`NotePresence`] collaboration
//! bus, with zero private voice side-channels and zero duplicate `board.json` downloads in TypeScript.

use std::cell::RefCell;
use std::collections::{BTreeSet, HashMap};
use std::path::PathBuf;
use std::rc::Rc;
use std::sync::Arc;
use std::time::Duration;

use base64::Engine as _;
use gpui::{
    AnyElement, App, AppContext as _, Entity, FocusHandle, Focusable as _, IntoElement as _, ParentElement as _, Styled as _, Subscription, WeakEntity, Window,
    div,
};
use nsh_platform_gpui::{ComponentContext, NativeComponent};
use serde_json::{Value, json};
use tokio::sync::mpsc::UnboundedSender;
use v_core::sync::CancellationToken;
use v_gpui::whiteboard::{AssetByteLoader, WhiteboardEvent, WhiteboardView};
use v_whiteboard::engine::{WhiteboardEntryOp, WhiteboardWriteInput};
use vibevalley_protocol::{
    CanvasGuidanceKind, CanvasPatchEntry, CanvasPatchOpKind, JsNumber, LOCAL_USER_PARTICIPANT, NoteAssetImportRequest, NoteCanvasPatchRequest,
    NoteCanvasPinImageRequest, NoteEvent, NoteFileEncoding, NoteFileGetRequest, NoteFileWriteItem, NoteFileWriteRequest, NoteFollowPayload, NoteGetInput,
    NotePresence, NotePresenceEvent, NotePresenceFollowRequest, NotePresenceKind, NotePresenceUpdateRequest, Subscription as _, ViewportRect, ops,
    subscriptions,
};
use vibevalley_server::{CallerContext, Server, ServerExt as _};

use super::ViewportRegistry;
use crate::hosted::{BridgeHub, TypedRpcError, call_server_op};

pub const WHITEBOARD_VIEWPORT_COMPONENT: &str = "vv.whiteboard-viewport";
const BOARD_FILE_PATH: &str = "structure/board.json";
const PRESENCE_HEARTBEAT_INTERVAL: Duration = Duration::from_secs(15);
const CAMERA_PRESENCE_DEBOUNCE: Duration = Duration::from_millis(180);

type LoadedBoardKey = (String, i64, Option<i64>, u64);

enum StreamUpdate {
    BoardSeq(i64),
    Presence(Box<NotePresenceEvent>),
}

#[derive(Default)]
struct BoardProps {
    active: bool,
    note_id: String,
    title: String,
    seq: i64,
    reload_key: u64,
    version: Option<i64>,
    read_only: bool,
}

struct HudProps {
    phase: String,
    muted: bool,
    live_label: String,
    ask_label: String,
}

impl Default for HudProps {
    fn default() -> Self {
        Self {
            phase: "idle".to_owned(),
            muted: false,
            live_label: String::new(),
            ask_label: String::new(),
        }
    }
}

struct ActiveWatchHandle {
    note_id: String,
    version: Option<i64>,
    cancel: CancellationToken,
}

#[derive(Clone)]
struct SharedRuntime {
    loaded: Rc<RefCell<Option<LoadedBoardKey>>>,
    fetch_gen: Rc<RefCell<u64>>,
    camera_debounce_gen: Rc<RefCell<u64>>,
    active_flag: Rc<RefCell<bool>>,
    emit_cx: ComponentContext,
}

fn writes_to_patch_entries(writes: &[WhiteboardWriteInput]) -> Vec<CanvasPatchEntry> {
    let mut ops = Vec::with_capacity(writes.len());
    let mut seen_elements: BTreeSet<&str> = BTreeSet::new();
    for w in writes {
        if let Some(el_id) = w.path.strip_prefix("elements/") {
            if !seen_elements.insert(el_id) {
                continue;
            }
            match w.op {
                WhiteboardEntryOp::Delete => ops.push(CanvasPatchEntry {
                    op: CanvasPatchOpKind::DeleteElement,
                    element_id: Some(el_id.to_owned()),
                    value_json: None,
                }),
                WhiteboardEntryOp::Set | WhiteboardEntryOp::Patch | WhiteboardEntryOp::Copy => {
                    if let Some(val) = &w.value {
                        ops.push(CanvasPatchEntry {
                            op: CanvasPatchOpKind::UpsertElement,
                            element_id: Some(el_id.to_owned()),
                            value_json: Some(val.clone()),
                        });
                    }
                }
            }
        } else if w.path == "board/meta"
            && let Some(val) = &w.value
        {
            ops.push(CanvasPatchEntry {
                op: CanvasPatchOpKind::SetMeta,
                element_id: None,
                value_json: Some(val.clone()),
            });
        }
    }
    ops
}

fn spawn_user_presence_update(
    server: Arc<dyn Server>,
    note_id: String,
    title: String,
    selected_ids: Vec<String>,
    world_vp: (f64, f64, f64, f64, f64),
    cx: &App,
) {
    if note_id.is_empty() {
        return;
    }
    let first = selected_ids.first().cloned();
    let kind = if first.is_some() {
        NotePresenceKind::Selection
    } else {
        NotePresenceKind::Viewport
    };
    let req = NotePresenceUpdateRequest {
        id: note_id,
        presence: Some(NotePresence {
            id: LOCAL_USER_PARTICIPANT.to_owned(),
            name: "User".to_owned(),
            color: Some("blue".to_owned()),
            avatar: None,
            kind,
            x: None,
            y: None,
            w: None,
            h: None,
            status: (!title.trim().is_empty()).then(|| title.trim().to_owned()),
            node_id: first.clone(),
            offset: None,
            end_offset: None,
            selector: first,
            selected_ids: (!selected_ids.is_empty()).then_some(selected_ids),
            guidance: None,
            path: Some(BOARD_FILE_PATH.to_owned()),
            viewport: Some(ViewportRect {
                x: JsNumber(world_vp.0),
                y: JsNumber(world_vp.1),
                w: JsNumber(world_vp.2),
                h: JsNumber(world_vp.3),
                zoom: Some(JsNumber(world_vp.4)),
            }),
            session_id: None,
            updated_at: 0,
        }),
        peer_id: None,
    };
    cx.background_executor()
        .spawn(async move {
            let _ = call_server_op::<ops::NotePresenceUpdate>(&server, CallerContext::default(), &req).await;
        })
        .detach();
}

fn spawn_user_presence_clear(server: Arc<dyn Server>, note_id: String, cx: &App) {
    if note_id.is_empty() {
        return;
    }
    let req = NotePresenceUpdateRequest {
        id: note_id,
        presence: None,
        peer_id: Some(LOCAL_USER_PARTICIPANT.to_owned()),
    };
    cx.background_executor()
        .spawn(async move {
            let _ = call_server_op::<ops::NotePresenceUpdate>(&server, CallerContext::default(), &req).await;
        })
        .detach();
}

fn publish_view_presence(view: &WhiteboardView, server: Arc<dyn Server>, override_note_id: Option<&str>, cx: &App) {
    if view.is_read_only() {
        return;
    }
    let info = view.debug_state();
    let note_id = override_note_id
        .map(str::to_owned)
        .unwrap_or_else(|| info.get("noteId").and_then(Value::as_str).unwrap_or_default().to_owned());
    let title = info.get("title").and_then(Value::as_str).unwrap_or_default().to_owned();
    let (sel, world_vp) = view.selection_and_world_viewport();
    spawn_user_presence_update(server, note_id, title, sel, world_vp, cx);
}

fn record_persisted_seq(
    view_weak: &WeakEntity<WhiteboardView>,
    loaded_ref: &Rc<RefCell<Option<LoadedBoardKey>>>,
    note_id: &str,
    next_seq: i64,
    cx: &mut gpui::AsyncApp,
) {
    let _ = view_weak.update(cx, |v, _| v.mark_persisted_seq(note_id, next_seq));
    let mut loaded = loaded_ref.borrow_mut();
    if let Some((id, seq_slot, None, _)) = loaded.as_mut()
        && id == note_id
    {
        *seq_slot = (*seq_slot).max(next_seq);
    }
}

fn build_asset_loader(cx: &App) -> Option<AssetByteLoader> {
    let hub = cx.try_global::<BridgeHub>()?;
    let server = hub.0.server().clone();
    Some(Arc::new(
        move |note_id: String, rel_path: String| -> std::pin::Pin<Box<dyn std::future::Future<Output = Option<Vec<u8>>> + Send>> {
            let server = server.clone();
            Box::pin(async move {
                let req = NoteFileGetRequest {
                    id: note_id,
                    path: rel_path,
                    version: None,
                };
                let file = call_server_op::<ops::NoteFileGet>(&server, CallerContext::default(), &req).await.ok()?;
                match file.encoding {
                    NoteFileEncoding::Base64 => base64::engine::general_purpose::STANDARD.decode(file.content.trim()).ok(),
                    NoteFileEncoding::Utf8 => Some(file.content.into_bytes()),
                }
            })
        },
    ))
}

fn handle_whiteboard_event(view_ent: Entity<WhiteboardView>, event: &WhiteboardEvent, rt: &SharedRuntime, cx: &mut App) {
    match event {
        WhiteboardEvent::PatchBoard { note_id, writes } => {
            let Some(hub) = cx.try_global::<BridgeHub>() else { return };
            let req = NoteCanvasPatchRequest {
                id: note_id.clone(),
                ops: writes_to_patch_entries(writes),
                origin: None,
                summary: None,
            };
            if req.ops.is_empty() {
                return;
            }
            if *rt.active_flag.borrow() {
                rt.emit_cx.emit("boardMeta", view_ent.read(cx).board_layout_summary());
            }
            let server = hub.0.server().clone();
            let note_id_owned = note_id.clone();
            let view_weak = view_ent.downgrade();
            let loaded_ref = rt.loaded.clone();
            cx.spawn(async move |cx| {
                let patched = cx
                    .background_executor()
                    .spawn(async move { call_server_op::<ops::NoteCanvasPatch>(&server, CallerContext::default(), &req).await.ok() })
                    .await;
                if let Some(patched) = patched {
                    record_persisted_seq(&view_weak, &loaded_ref, &note_id_owned, patched.seq, cx);
                }
            })
            .detach();
        }
        WhiteboardEvent::PersistBoard { note_id, board_json } => {
            let Some(hub) = cx.try_global::<BridgeHub>() else { return };
            let req = NoteFileWriteRequest {
                id: note_id.clone(),
                files: vec![NoteFileWriteItem {
                    path: BOARD_FILE_PATH.to_owned(),
                    content: board_json.clone(),
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some("application/json".to_owned()),
                    expected_hash: None,
                }],
                origin: None,
                summary: None,
                announce: Some(false),
            };
            if *rt.active_flag.borrow() {
                rt.emit_cx.emit("boardMeta", view_ent.read(cx).board_layout_summary());
            }
            let server = hub.0.server().clone();
            let note_id_owned = note_id.clone();
            let view_weak = view_ent.downgrade();
            let loaded_ref = rt.loaded.clone();
            cx.spawn(async move |cx| {
                let written = cx
                    .background_executor()
                    .spawn(async move { call_server_op::<ops::NoteFileWrite>(&server, CallerContext::default(), &req).await.ok() })
                    .await;
                if let Some(written) = written {
                    record_persisted_seq(&view_weak, &loaded_ref, &note_id_owned, written.seq, cx);
                }
            })
            .detach();
        }
        WhiteboardEvent::ViewportChanged { pan_x, pan_y, zoom } => {
            if !*rt.active_flag.borrow() {
                return;
            }
            rt.emit_cx.emit("viewportChange", json!({ "panX": pan_x, "panY": pan_y, "zoom": zoom }));
            if view_ent.read(cx).is_read_only() {
                return;
            }
            let next_gen = {
                let mut g = rt.camera_debounce_gen.borrow_mut();
                *g = g.wrapping_add(1);
                *g
            };
            let debounce_ref = rt.camera_debounce_gen.clone();
            let active_ref = rt.active_flag.clone();
            let view_weak = view_ent.downgrade();
            cx.spawn(async move |cx| {
                cx.background_executor().timer(CAMERA_PRESENCE_DEBOUNCE).await;
                if *debounce_ref.borrow() != next_gen || !*active_ref.borrow() {
                    return;
                }
                cx.update(|cx| {
                    if let Some(hub) = cx.try_global::<BridgeHub>()
                        && let Some(view) = view_weak.upgrade()
                    {
                        publish_view_presence(view.read(cx), hub.0.server().clone(), None, cx);
                    }
                });
            })
            .detach();
        }
        WhiteboardEvent::SelectionChanged { selected_ids } => {
            if !*rt.active_flag.borrow() {
                return;
            }
            rt.emit_cx.emit("boardSelection", json!({ "selectedIds": selected_ids }));
            if let Some(hub) = cx.try_global::<BridgeHub>() {
                publish_view_presence(view_ent.read(cx), hub.0.server().clone(), None, cx);
            }
        }
        WhiteboardEvent::OpenChatWithSelection { note_id, selected_ids } => {
            if *rt.active_flag.borrow() {
                rt.emit_cx.emit("openChat", json!({ "noteId": note_id, "selectedIds": selected_ids }));
            }
        }
        WhiteboardEvent::ImportDroppedFiles { note_id, paths } => {
            spawn_dropped_images_import(note_id.clone(), paths, cx);
        }
        WhiteboardEvent::StartLiveVoice { note_id } => {
            if let Some(hub) = cx.try_global::<BridgeHub>() {
                publish_view_presence(view_ent.read(cx), hub.0.server().clone(), Some(note_id), cx);
            }
            if *rt.active_flag.borrow() {
                rt.emit_cx.emit("startLiveVoice", json!({ "noteId": note_id }));
            }
        }
    }
}

fn spawn_dropped_images_import(note_id: String, paths: &[PathBuf], cx: &mut App) {
    let Some(hub) = cx.try_global::<BridgeHub>() else { return };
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
    let server = hub.0.server().clone();
    cx.background_executor()
        .spawn(async move {
            for path in image_paths {
                let alt = path.file_stem().and_then(|s| s.to_str()).unwrap_or("Image").to_owned();
                let import_req = NoteAssetImportRequest {
                    id: note_id.clone(),
                    source_path: Some(path.to_string_lossy().into_owned()),
                    attachment_id: None,
                    media_job_id: None,
                    url: None,
                    target_path: None,
                    append_media_block: None,
                    after_block_id: None,
                    set_as_cover: None,
                    focal_y: None,
                    source: None,
                    prompt: None,
                    caption: None,
                    origin: None,
                };
                if let Ok(imported) = call_server_op::<ops::NoteAssetImport>(&server, CallerContext::default(), &import_req).await {
                    let pin_req = NoteCanvasPinImageRequest {
                        id: note_id.clone(),
                        uri: imported.asset_path,
                        attachment_id: None,
                        alt: Some(alt),
                        element_id: None,
                        frame_id: None,
                        near_element_id: None,
                        x: None,
                        y: None,
                        w: None,
                        h: None,
                        agent: None,
                        origin: None,
                        summary: None,
                    };
                    let _ = call_server_op::<ops::NoteCanvasPinImage>(&server, CallerContext::default(), &pin_req).await;
                }
            }
        })
        .detach();
}

async fn pump_server_streams(server: Arc<dyn Server>, note_id: String, initial_after: i64, cancel: CancellationToken, tx: UnboundedSender<StreamUpdate>) {
    let follow_payload = serde_json::to_value(NoteFollowPayload {
        id: note_id.clone(),
        after: initial_after,
    })
    .unwrap_or_default();
    let presence_payload = serde_json::to_value(NotePresenceFollowRequest { id: note_id }).unwrap_or_default();

    let note_sub = server
        .clone()
        .subscribe_with(CallerContext::default(), subscriptions::NoteFollow::NAME.to_owned(), follow_payload)
        .await
        .ok();
    let pres_sub = server
        .clone()
        .subscribe_with(CallerContext::default(), subscriptions::NotePresenceFollow::NAME.to_owned(), presence_payload)
        .await
        .ok();
    let (note_sub_id, mut note_rx) = note_sub.map_or((None, None), |(id, rx)| (Some(id), Some(rx)));
    let (pres_sub_id, mut pres_rx) = pres_sub.map_or((None, None), |(id, rx)| (Some(id), Some(rx)));

    loop {
        tokio::select! {
            biased;
            _ = cancel.cancelled() => break,
            ev = async {
                match note_rx.as_mut() {
                    Some(r) => r.recv().await,
                    None => std::future::pending().await,
                }
            } => match ev {
                Some(raw) => {
                    if let Ok(parsed) = serde_json::from_value::<NoteEvent>(raw) {
                        let seq = match parsed {
                            NoteEvent::Files { seq, .. } => seq,
                            NoteEvent::Reset {} => i64::MAX,
                        };
                        if tx.send(StreamUpdate::BoardSeq(seq)).is_err() {
                            break;
                        }
                    }
                }
                None => note_rx = None,
            },
            ev = async {
                match pres_rx.as_mut() {
                    Some(r) => r.recv().await,
                    None => std::future::pending().await,
                }
            } => match ev {
                Some(raw) => {
                    if let Ok(parsed) = serde_json::from_value::<NotePresenceEvent>(raw)
                        && tx.send(StreamUpdate::Presence(Box::new(parsed))).is_err()
                    {
                        break;
                    }
                }
                None => pres_rx = None,
            },
        }
    }

    if let Some(id) = note_sub_id {
        server.unsubscribe(id);
    }
    if let Some(id) = pres_sub_id {
        server.unsubscribe(id);
    }
}

fn apply_guidance_presence(
    event: NotePresenceEvent,
    applied_at: &mut HashMap<String, i64>,
    view_weak: &WeakEntity<WhiteboardView>,
    emit_cx: &ComponentContext,
    cx: &mut gpui::AsyncApp,
) {
    match event {
        NotePresenceEvent::Snapshot { peers } => {
            for p in peers {
                if p.guidance.is_some() {
                    applied_at.insert(p.id, p.updated_at);
                }
            }
        }
        NotePresenceEvent::Upsert { peer } => {
            let Some(guidance) = peer.guidance else { return };
            if peer.id == LOCAL_USER_PARTICIPANT || applied_at.get(&peer.id).is_some_and(|&ts| peer.updated_at <= ts) {
                return;
            }
            applied_at.insert(peer.id, peer.updated_at);
            let _ = view_weak.update(cx, |v, cx| match guidance.kind {
                CanvasGuidanceKind::Focus => {
                    v.focus_elements(&guidance.element_ids, guidance.fit_all.unwrap_or(false), guidance.zoom.map(JsNumber::get), cx);
                }
                CanvasGuidanceKind::Highlight => {
                    v.highlight_elements(&guidance.element_ids, guidance.dim_others.unwrap_or(false), guidance.clear.unwrap_or(false), cx);
                }
            });
            emit_cx.redraw();
        }
        NotePresenceEvent::Remove { peer_id } => {
            applied_at.remove(&peer_id);
        }
    }
}

/// Embedded native GPUI Metal whiteboard inside `/notes` (`vv.whiteboard-viewport`).
pub(super) struct WhiteboardViewportComponent {
    registry: ViewportRegistry,
    props: BoardProps,
    hud: HudProps,
    dirty: bool,
    rt: SharedRuntime,
    watch: Option<ActiveWatchHandle>,
    published_note_id: Option<String>,
    view: Option<Entity<WhiteboardView>>,
    _sub: Option<Subscription>,
    focus: Option<FocusHandle>,
}

impl WhiteboardViewportComponent {
    pub(super) fn new(cx: ComponentContext, registry: ViewportRegistry) -> Self {
        Self {
            registry,
            props: BoardProps::default(),
            hud: HudProps::default(),
            dirty: true,
            rt: SharedRuntime {
                loaded: Rc::new(RefCell::new(None)),
                fetch_gen: Rc::new(RefCell::new(0)),
                camera_debounce_gen: Rc::new(RefCell::new(0)),
                active_flag: Rc::new(RefCell::new(false)),
                emit_cx: cx,
            },
            watch: None,
            published_note_id: None,
            view: None,
            _sub: None,
            focus: None,
        }
    }

    fn stop_watch_and_clear_presence(&mut self, cx: &App) {
        if let Some(w) = self.watch.take() {
            w.cancel.cancel();
        }
        if let Some(prev_id) = self.published_note_id.take()
            && let Some(hub) = cx.try_global::<BridgeHub>()
        {
            spawn_user_presence_clear(hub.0.server().clone(), prev_id, cx);
        }
    }

    fn publish_current_presence(&mut self, cx: &App) {
        if !self.props.active || self.props.note_id.is_empty() || self.props.version.is_some() {
            return;
        }
        let Some(hub) = cx.try_global::<BridgeHub>() else { return };
        let Some(view) = &self.view else { return };
        let (selected_ids, world_vp) = view.read(cx).selection_and_world_viewport();
        self.published_note_id = Some(self.props.note_id.clone());
        spawn_user_presence_update(
            hub.0.server().clone(),
            self.props.note_id.clone(),
            self.props.title.clone(),
            selected_ids,
            world_vp,
            cx,
        );
    }

    fn ensure_view(&mut self, cx: &mut App) {
        if self.view.is_some() {
            return;
        }
        let asset_loader = build_asset_loader(cx);
        let note_id = self.props.note_id.clone();
        let title = self.props.title.clone();
        let ro = self.props.read_only;
        let view = cx.new(|cx| WhiteboardView::new(note_id, &title, "", 0, ro, asset_loader, cx));
        self.view = Some(view.clone());
        self.sync_hud_labels(cx);

        let rt = self.rt.clone();
        let sub = cx.subscribe(&view, move |view_ent, event: &WhiteboardEvent, cx| {
            handle_whiteboard_event(view_ent, event, &rt, cx);
        });
        self.focus = Some(view.read(cx).focus_handle(cx));
        self.registry.set_active_whiteboard(Some(view.downgrade()));
        self._sub = Some(sub);
    }

    fn fetch_board(&self, cx: &mut App) {
        let Some(hub) = cx.try_global::<BridgeHub>() else { return };
        let next_gen = {
            let mut g = self.rt.fetch_gen.borrow_mut();
            *g = g.wrapping_add(1);
            *g
        };
        let server = hub.0.server().clone();
        let note_id_req = self.props.note_id.clone();
        let title_req = self.props.title.clone();
        let seq = self.props.seq;
        let version = self.props.version;
        let read_only = self.props.read_only || version.is_some();
        let reload_key = self.props.reload_key;
        let rt = self.rt.clone();
        let view_weak = self.view.as_ref().map(Entity::downgrade);

        cx.spawn(async move |cx| {
            let note_id_get = note_id_req.clone();
            let outcome: Result<String, TypedRpcError> = cx
                .background_executor()
                .spawn(async move {
                    let req = NoteFileGetRequest {
                        id: note_id_get.clone(),
                        path: BOARD_FILE_PATH.to_owned(),
                        version,
                    };
                    match call_server_op::<ops::NoteFileGet>(&server, CallerContext::default(), &req).await {
                        Ok(file) => Ok(file.content),
                        Err(err) => {
                            let probe = NoteGetInput { id: note_id_get };
                            match call_server_op::<ops::NoteGet>(&server, CallerContext::default(), &probe).await {
                                Ok(_) => Ok(String::new()),
                                Err(_) => Err(err),
                            }
                        }
                    }
                })
                .await;
            if *rt.fetch_gen.borrow() != next_gen || !*rt.active_flag.borrow() {
                return;
            }
            match outcome {
                Ok(board_json) => {
                    *rt.loaded.borrow_mut() = Some((note_id_req.clone(), seq, version, reload_key));
                    if let Some(view_weak) = view_weak {
                        let _ = view_weak.update(cx, |v, cx| {
                            v.sync_board(&note_id_req, &title_req, &board_json, seq, read_only, cx);
                            rt.emit_cx.emit("boardMeta", v.board_layout_summary());
                            if version.is_none()
                                && !read_only
                                && let Some(hub) = cx.try_global::<BridgeHub>()
                            {
                                publish_view_presence(v, hub.0.server().clone(), Some(&note_id_req), cx);
                            }
                        });
                        rt.emit_cx.redraw();
                    }
                }
                Err(error) => {
                    rt.emit_cx.emit(
                        "boardMeta",
                        json!({ "ready": false, "error": error.to_string(), "isBlank": false, "elements": [] }),
                    );
                }
            }
        })
        .detach();
    }

    fn ensure_watch(&mut self, cx: &mut App) {
        if !self.props.active || self.props.note_id.is_empty() || self.props.version.is_some() {
            if let Some(w) = self.watch.take() {
                w.cancel.cancel();
            }
            return;
        }
        if self
            .watch
            .as_ref()
            .is_some_and(|w| w.note_id == self.props.note_id && w.version == self.props.version && !w.cancel.is_cancelled())
        {
            return;
        }
        if let Some(prev) = self.watch.take() {
            prev.cancel.cancel();
        }
        let Some(hub) = cx.try_global::<BridgeHub>() else { return };
        let Some(view) = &self.view else { return };
        let server = hub.0.server().clone();
        let cancel = CancellationToken::new();
        let note_id = self.props.note_id.clone();

        let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<StreamUpdate>();
        v_core::rt::spawn(pump_server_streams(server.clone(), note_id.clone(), self.props.seq, cancel.clone(), tx));

        let view_weak = view.downgrade();
        let rt = self.rt.clone();
        let cancel_ui = cancel.clone();
        let note_id_ui = note_id.clone();
        let server_ui = server.clone();
        cx.spawn(async move |cx| {
            let mut applied_at: HashMap<String, i64> = HashMap::new();
            while let Some(item) = rx.recv().await {
                if cancel_ui.is_cancelled() || !*rt.active_flag.borrow() {
                    break;
                }
                match item {
                    StreamUpdate::BoardSeq(remote_seq) => {
                        let should_reload = rt
                            .loaded
                            .borrow()
                            .as_ref()
                            .is_none_or(|(id, cur_seq, ver, _)| id == &note_id_ui && ver.is_none() && remote_seq > *cur_seq);
                        if !should_reload {
                            continue;
                        }
                        let next_gen = {
                            let mut g = rt.fetch_gen.borrow_mut();
                            *g = g.wrapping_add(1);
                            *g
                        };
                        let req = NoteFileGetRequest {
                            id: note_id_ui.clone(),
                            path: BOARD_FILE_PATH.to_owned(),
                            version: None,
                        };
                        let srv = server_ui.clone();
                        let fetched = cx
                            .background_executor()
                            .spawn(async move { call_server_op::<ops::NoteFileGet>(&srv, CallerContext::default(), &req).await.ok() })
                            .await;
                        if *rt.fetch_gen.borrow() != next_gen || cancel_ui.is_cancelled() || !*rt.active_flag.borrow() {
                            continue;
                        }
                        if let Some(file) = fetched {
                            let target_seq = if remote_seq == i64::MAX {
                                rt.loaded.borrow().as_ref().map_or(1, |(_, s, _, _)| s.saturating_add(1))
                            } else {
                                remote_seq
                            };
                            let prev_rk = rt.loaded.borrow().as_ref().map_or(0, |(_, _, _, rk)| *rk);
                            *rt.loaded.borrow_mut() = Some((note_id_ui.clone(), target_seq, None, prev_rk));
                            let _ = view_weak.update(cx, |v, cx| {
                                let title = v.debug_state().get("title").and_then(Value::as_str).unwrap_or_default().to_owned();
                                v.sync_board(&note_id_ui, &title, &file.content, target_seq, v.is_read_only(), cx);
                                rt.emit_cx.emit("boardMeta", v.board_layout_summary());
                            });
                            rt.emit_cx.redraw();
                        }
                    }
                    StreamUpdate::Presence(ev) => apply_guidance_presence(*ev, &mut applied_at, &view_weak, &rt.emit_cx, cx),
                }
            }
        })
        .detach();

        let view_hb = view.downgrade();
        let cancel_hb = cancel.clone();
        let active_hb = self.rt.active_flag.clone();
        let note_id_hb = note_id.clone();
        cx.spawn(async move |cx| {
            loop {
                cx.background_executor().timer(PRESENCE_HEARTBEAT_INTERVAL).await;
                if cancel_hb.is_cancelled() || !*active_hb.borrow() {
                    break;
                }
                let alive = cx.update(|cx| {
                    let Some(v_ent) = view_hb.upgrade() else { return false };
                    let v = v_ent.read(cx);
                    if v.is_read_only() {
                        return false;
                    }
                    publish_view_presence(v, server.clone(), Some(&note_id_hb), cx);
                    true
                });
                if !alive {
                    break;
                }
            }
        })
        .detach();

        self.watch = Some(ActiveWatchHandle {
            note_id,
            version: self.props.version,
            cancel,
        });
    }

    fn sync(&mut self, cx: &mut App) {
        self.dirty = false;
        *self.rt.active_flag.borrow_mut() = self.props.active;
        if !self.props.active || self.props.note_id.is_empty() {
            self.stop_watch_and_clear_presence(cx);
            self.registry.set_active_whiteboard(None);
            return;
        }
        if self.published_note_id.as_deref().is_some_and(|prev| prev != self.props.note_id) {
            self.stop_watch_and_clear_presence(cx);
        }
        self.ensure_view(cx);
        if let Some(view) = &self.view {
            self.registry.set_active_whiteboard(Some(view.downgrade()));
        }
        self.ensure_watch(cx);

        let needs_fetch = self.rt.loaded.borrow().as_ref().is_none_or(|(id, seq, ver, rk)| {
            id != &self.props.note_id || *ver != self.props.version || *rk != self.props.reload_key || (self.props.version.is_none() && self.props.seq > *seq)
        });
        let effective_ro = self.props.read_only || self.props.version.is_some();
        if needs_fetch {
            self.fetch_board(cx);
        } else if let Some(view) = self.view.clone() {
            if view.read(cx).is_read_only() != effective_ro {
                view.update(cx, |v, cx| v.set_read_only(effective_ro, cx));
            }
            self.publish_current_presence(cx);
        }
    }

    fn sync_hud_labels(&self, cx: &mut App) {
        if let Some(view) = &self.view {
            let phase = self.hud.phase.clone();
            let muted = self.hud.muted;
            let live_lbl = self.hud.live_label.clone();
            let ask_lbl = self.hud.ask_label.clone();
            view.update(cx, |v, cx| v.set_live_status(&phase, muted, &live_lbl, &ask_lbl, cx));
        }
    }

    fn mark_board_dirty(&mut self) {
        self.dirty = true;
        self.rt.emit_cx.redraw();
    }
}

impl Drop for WhiteboardViewportComponent {
    fn drop(&mut self) {
        *self.rt.active_flag.borrow_mut() = false;
        if let Some(w) = self.watch.take() {
            w.cancel.cancel();
        }
        self.registry.set_active_whiteboard(None);
    }
}

impl NativeComponent for WhiteboardViewportComponent {
    fn render(&mut self, _window: &mut Window, cx: &mut App) -> Option<AnyElement> {
        if self.dirty {
            self.sync(cx);
        }
        if !self.props.active {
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
                if self.props.active != next {
                    self.props.active = next;
                    *self.rt.active_flag.borrow_mut() = next;
                    if !next {
                        self.stop_watch_and_clear_presence(cx);
                    }
                    self.mark_board_dirty();
                }
            }
            "noteId" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.props.note_id != next {
                    self.stop_watch_and_clear_presence(cx);
                    self.props.note_id = next.to_owned();
                    self.mark_board_dirty();
                }
            }
            "title" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.props.title != next {
                    self.props.title = next.to_owned();
                    self.mark_board_dirty();
                }
            }
            "seq" => {
                let next = value.and_then(Value::as_i64).unwrap_or(0);
                if self.props.seq != next {
                    self.props.seq = next;
                    self.mark_board_dirty();
                }
            }
            "reloadKey" => {
                let next = value.and_then(Value::as_u64).unwrap_or(0);
                if self.props.reload_key != next {
                    self.props.reload_key = next;
                    self.mark_board_dirty();
                }
            }
            "version" => {
                let next = value.and_then(Value::as_i64);
                if self.props.version != next {
                    self.props.version = next;
                    self.mark_board_dirty();
                }
            }
            "readOnly" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.props.read_only != next {
                    self.props.read_only = next;
                    self.mark_board_dirty();
                }
            }
            "livePhase" | "liveMuted" | "liveLabel" | "askLabel" => {
                let changed = match name {
                    "livePhase" => set_str(&mut self.hud.phase, value.and_then(Value::as_str).unwrap_or("idle")),
                    "liveMuted" => set_val(&mut self.hud.muted, value.and_then(Value::as_bool).unwrap_or(false)),
                    "liveLabel" => set_str(&mut self.hud.live_label, value.and_then(Value::as_str).unwrap_or_default()),
                    "askLabel" => set_str(&mut self.hud.ask_label, value.and_then(Value::as_str).unwrap_or_default()),
                    _ => false,
                };
                if changed {
                    self.sync_hud_labels(cx);
                    self.rt.emit_cx.redraw();
                }
            }
            _ => {}
        }
    }
}

fn set_str(slot: &mut String, next: &str) -> bool {
    if slot == next {
        return false;
    }
    slot.clear();
    slot.push_str(next);
    true
}

fn set_val<T: PartialEq>(slot: &mut T, next: T) -> bool {
    if *slot == next {
        return false;
    }
    *slot = next;
    true
}

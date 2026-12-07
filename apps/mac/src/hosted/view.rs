use std::collections::HashMap;
use std::sync::Arc;

use gpui::{
    App, AppContext as _, Context, Entity, EventEmitter, FocusHandle, Focusable, InteractiveElement as _, IntoElement, ParentElement as _, Render, Styled as _,
    Window, div,
};
use nsh_platform_gpui::{App as NshApp, AppOptions, AppView, Appearance};
use serde_json::{Map, Value, json};
use vibevalley_protocol::{HostEvent, HostFarmKey, HostFrame, HostSoundName, Locale, Op as _, UpdateState, VdpUiConfig, VdpUiRequest, host_events, host_ops};
use vibevalley_server::ClientRpc;

use super::bridge::{self, Action, Outbox};
use super::bundle::bundle_for;
use super::connection;
use super::hub::{ActiveDesktopConnection, BridgeHub, ChannelOutlet, Replier, client_identity_for, handle_desktop_connection_op, server_home};

#[derive(Debug, Clone)]
pub enum HostedEvent {
    Action(Action),
    /// The view's script (re)started: it has no frames, push them all.
    Ready,
    /// The view committed its first real frame after applying host/bridge state.
    ContentReady,
    /// A decoded `host.*` bridge call answered by the shell on the UI thread.
    HostCall {
        op: vibevalley_protocol::HostOp,
        reply: Replier,
    },
}

enum EngineMessage {
    Action(Value),
    HostCall { id: String, op: vibevalley_protocol::HostOp },
}

pub struct HostedView {
    app: Entity<AppView>,
    view: String,
    outbox: Outbox,
    /// Last rev the view reported applied, per topic (updated directly on the engine thread).
    applied: Arc<v_core::sync::Mutex<HashMap<String, u64>>>,
    ready: bool,
    /// The surface committed a tree after the script applied a pushed frame: what it draws is no longer the bare first render.
    has_content: bool,
    /// The view's engine (its QuickJS VM) runs; `false` only for a [`HostedView::deferred`] view before [`HostedView::start`].
    started: bool,
    /// In-flight route navigation timestamp measured until the next `AppView` commit (#233 P1/P4).
    pending_nav: Option<(String, std::time::Instant)>,
    errors: Vec<String>,
    _bridge: Option<std::sync::Arc<vibevalley_server::gateway::bridge::Client>>,
}

pub fn ensure_ui_sets() {
    // nsh serves only nsh/base's core part unless the host names more; register both nsh/base and vibevalley/rich.
    static UI_SETS: std::sync::Once = std::sync::Once::new();
    UI_SETS.call_once(|| nsh_platform_gpui::set_ui_sets(vec![nsh_base::registry(), vibevalley_rich::registry()]));
}

impl HostedView {
    /// `view` selects the surface in `ui/App.tsx`; `params` reach it as
    /// `host.params`.
    pub fn new(view: &str, params: Map<String, Value>, dark: bool, window: &mut Window, cx: &mut Context<Self>) -> Self {
        Self::build(view, params, dark, true, window, cx)
    }

    /// As [`HostedView::new`], without the engine: no bundle is loaded and no QuickJS VM exists
    /// until [`HostedView::start`]. Events sent before then wait in the host channel.
    pub fn deferred(view: &str, params: Map<String, Value>, dark: bool, window: &mut Window, cx: &mut Context<Self>) -> Self {
        Self::build(view, params, dark, false, window, cx)
    }

    /// Starts a [`HostedView::deferred`] view's engine; its `Ready` event follows once the script ran.
    /// Bundle disk I/O and capability canonicalization run on a background thread so the GPUI main
    /// thread never stalls reading multi-MB `.nshc` bytecode.
    pub fn start(&mut self, cx: &mut Context<Self>) {
        if self.started {
            return;
        }
        self.started = true;
        crate::platform::perf::hosted_view_started();
        let motion = cx
            .try_global::<crate::platform::theme::Ui>()
            .map(|ui| ui.settings.effective_motion())
            .unwrap_or_default();
        let view = self.view.clone();
        self.app.update(cx, |app, _cx| {
            // The launch params were taken at construction; the locale and motion may have changed since.
            let host = app.host();
            let mut params = host.params();
            params.insert("locale".into(), json!(vibevalley_core::i18n::locale()));
            params.insert("motion".into(), json!(motion.as_str()));
            host.set_params(params);
        });
        #[cfg(feature = "nsh-dev")]
        if let Some(url) = vibevalley_env::env::var("VIBEVALLEY_UI_DEV") {
            self.app.update(cx, |app, cx| app.connect_dev_server(url, cx));
            return;
        }
        let app_weak = self.app.downgrade();
        cx.spawn(async move |_, cx| {
            let bundle = cx.background_executor().spawn(async move { bundle_for(&view) }).await;
            let _ = app_weak.update(cx, |app, _| {
                app.load(NshApp::Js(bundle));
            });
        })
        .detach();
    }

    pub fn is_started(&self) -> bool {
        self.started
    }

    fn build(view: &str, params: Map<String, Value>, dark: bool, start: bool, window: &mut Window, cx: &mut Context<Self>) -> Self {
        ensure_ui_sets();
        let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<EngineMessage>();
        let (err_tx, mut err_rx) = tokio::sync::mpsc::unbounded_channel::<String>();
        let trace_perf = crate::platform::perf::trace_enabled() && super::bundle::is_workbench_view(view);
        let options = AppOptions {
            appearance: Appearance::System,
            data_dir: Some(crate::platform::host::Storage::configured().views),
            inline_root: true,
            transparent: true,
            trace: trace_perf,
            fps: trace_perf,
            ..Default::default()
        };
        let name = view.to_string();
        let hub = cx.try_global::<BridgeHub>().map(|h| h.0.clone());
        let active_connection = cx
            .try_global::<ActiveDesktopConnection>()
            .map(|c| c.0.clone())
            .unwrap_or_else(|| Arc::new(connection::Mode::Embedded));
        let mut client = None;
        let applied = Arc::new(v_core::sync::Mutex::new(HashMap::new()));
        let applied_for_engine = applied.clone();
        let ui_font_size = cx.try_global::<crate::platform::theme::Ui>().map(|ui| ui.settings.ui_font_size).unwrap_or(13.0);
        let motion = cx
            .try_global::<crate::platform::theme::Ui>()
            .map(|ui| ui.settings.effective_motion())
            .unwrap_or_default();
        let app = cx.new(|cx| {
            let app = AppView::new(options, window, cx);
            app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx);
            let scale = ui_font_size / 13.0;
            if (scale - 1.0).abs() > 0.01 {
                app.set_font_scale(Some(scale), cx);
            }
            let host = app.host();
            let mut params = params;
            params.insert("view".into(), json!(name));
            params.entry("locale").or_insert_with(|| json!(vibevalley_core::i18n::locale()));
            params.entry("motion").or_insert_with(|| json!(motion.as_str()));
            params.entry("connectionMode").or_insert_with(|| json!(active_connection.as_str()));
            params.entry("randomSeed").or_insert_with(|| json!(crate::platform::host::random_seed_hex()));
            if crate::platform::vdp_bus::vdp_enabled() || crate::platform::env::devtools_enabled() {
                params.entry("vdpEnabled").or_insert_with(|| json!(true));
            }
            static ASSETS_DIR: std::sync::OnceLock<(std::path::PathBuf, bool)> = std::sync::OnceLock::new();
            let (assets_dir, has_assets_dir) = ASSETS_DIR.get_or_init(|| {
                let dir = crate::platform::assets::assets_dir();
                let exists = dir.is_dir();
                (dir, exists)
            });
            let assets_dir = assets_dir.clone();
            let has_assets_dir = *has_assets_dir;
            if has_assets_dir {
                params.insert("assetsDir".into(), json!(assets_dir));
            }
            let identity = client_identity_for(&name, &params);
            host.set_params(params);
            let bridge = hub.map(|hub| Arc::new(hub.attach(identity, Arc::new(ChannelOutlet(host.clone())))));
            client = bridge.clone();
            let reply_host = host.clone();
            let vdp_view_name = name.clone();
            // Runs on the engine thread. Server traffic, VDP UI probe replies, and
            // stateless host ops answer directly here; decoded shell host ops go to the GPUI thread.
            host.handle("action", move |call| {
                let v = call.data();
                match v.get("type").and_then(Value::as_str) {
                    Some("vdp_ui_res") => {
                        crate::platform::vdp_bus::resolve_ui_response(v);
                        return;
                    }
                    Some("vdp_ui_log" | "ui_log") => {
                        if let Ok(msg) = <crate::platform::vdp_bus::UiLogMessage as serde::Deserialize>::deserialize(v) {
                            crate::platform::vdp_bus::record_ui_console(&vdp_view_name, msg);
                        }
                        return;
                    }
                    _ => {}
                }
                if v["type"].as_str() == Some("call")
                    && let Some(op) = v["op"].as_str()
                    && op.starts_with("host.")
                {
                    let id = v["id"].as_str().unwrap_or_default();
                    let send_reply = |env: vibevalley_server::gateway::bridge::Envelope| {
                        if !id.is_empty() {
                            let _ = reply_host.send(format!("reply:{id}"), env.into_value());
                        }
                    };
                    if [host_ops::ConnectionState::NAME, host_ops::ConnectionSave::NAME, host_ops::ConnectionReset::NAME].contains(&op) {
                        if !id.is_empty() {
                            let (op_name, payload, reply_id, reply_host, active) = (
                                op.to_string(),
                                v["payload"].clone(),
                                id.to_string(),
                                reply_host.clone(),
                                active_connection.clone(),
                            );
                            v_core::rt::current_or_global_handle().spawn(async move {
                                let env = handle_desktop_connection_op(&op_name, payload, &server_home(), &active).await;
                                let _ = reply_host.send(format!("reply:{reply_id}"), env.into_value());
                            });
                        }
                        return;
                    }
                    match crate::platform::host::decode_host_op(op, v["payload"].clone()) {
                        Err(env) => send_reply(*env),
                        Ok(vibevalley_protocol::HostOp::AssetsDir) => {
                            let env = if has_assets_dir {
                                vibevalley_server::gateway::bridge::Envelope::answer::<host_ops::AssetsDir>(vibevalley_protocol::HostAssetsDir {
                                    path: assets_dir.to_string_lossy().into_owned(),
                                })
                            } else {
                                vibevalley_server::gateway::bridge::refusal(
                                    vibevalley_server::gateway::bridge::BizCode::NotFound,
                                    "the assets directory is not installed",
                                )
                            };
                            send_reply(env);
                        }
                        Ok(host_op) => {
                            if let Some(env) = crate::platform::host::handle_stateless_op(&host_op) {
                                send_reply(env);
                            } else if !id.is_empty() {
                                let _ = tx.send(EngineMessage::HostCall {
                                    id: id.to_string(),
                                    op: host_op,
                                });
                            }
                        }
                    }
                    return;
                }
                if v["type"].as_str() == Some("applied")
                    && let Some(topic) = v["topic"].as_str()
                    && let Some(rev) = v["rev"].as_u64()
                {
                    if let Some(bridge) = &bridge
                        && topic.starts_with("slice:")
                    {
                        bridge.applied_slice(topic, rev);
                    }
                    let mut applied = applied_for_engine.lock();
                    if let Some(entry) = applied.get_mut(topic) {
                        *entry = rev;
                    } else {
                        applied.insert(topic.to_string(), rev);
                    }
                    return;
                }
                if let Some(bridge) = &bridge
                    && route_to_bridge(bridge, v)
                {
                    return;
                }
                let _ = tx.send(EngineMessage::Action(v.clone()));
            });
            let label = name.clone();
            app.on_error(move |message| {
                tracing::warn!(view = %label, message = %message, "hosted view error");
                crate::platform::vdp_bus::emit_ui_error(&label, message);
                let _ = err_tx.send(message.to_string());
            });
            app
        });
        if start {
            crate::platform::perf::hosted_view_started();
            #[cfg(feature = "nsh-dev")]
            if let Some(url) = vibevalley_env::env::var("VIBEVALLEY_UI_DEV") {
                app.update(cx, |app, cx| app.connect_dev_server(url, cx));
            } else {
                let view_name = view.to_string();
                let app_weak = app.downgrade();
                cx.spawn(async move |_, cx| {
                    let bundle = cx.background_executor().spawn(async move { bundle_for(&view_name) }).await;
                    let _ = app_weak.update(cx, |app, _| {
                        app.load(NshApp::Js(bundle));
                    });
                })
                .detach();
            }
            #[cfg(not(feature = "nsh-dev"))]
            {
                let view_name = view.to_string();
                let app_weak = app.downgrade();
                cx.spawn(async move |_, cx| {
                    let bundle = cx.background_executor().spawn(async move { bundle_for(&view_name) }).await;
                    let _ = app_weak.update(cx, |app, _| {
                        app.load(NshApp::Js(bundle));
                    });
                })
                .detach();
            }
        }
        cx.spawn(async move |this, cx| {
            while let Some(message) = rx.recv().await {
                let alive = this.update(cx, |view, cx| view.on_message(message, cx));
                if alive.is_err() {
                    break;
                }
            }
        })
        .detach();
        // nsh notifies the app view after each commit to its surface.
        cx.observe(&app, |this: &mut Self, _, cx| this.on_commit(cx)).detach();
        cx.spawn(async move |this, cx| {
            while let Some(message) = err_rx.recv().await {
                if this.update(cx, |view, _| view.errors.push(message)).is_err() {
                    break;
                }
            }
        })
        .detach();
        HostedView {
            app,
            view: view.to_string(),
            outbox: Outbox::default(),
            applied,
            ready: false,
            has_content: false,
            started: start,
            pending_nav: None,
            errors: Vec::new(),
            _bridge: client,
        }
    }

    fn on_message(&mut self, message: EngineMessage, cx: &mut Context<Self>) {
        match message {
            EngineMessage::HostCall { id, op } => {
                let reply = Replier::new(self.app.read(cx).host(), id);
                cx.emit(HostedEvent::HostCall { op, reply });
            }
            EngineMessage::Action(value) => match bridge::parse_action(&value) {
                Ok(Action::Applied { topic, rev }) => {
                    self.applied.lock().insert(topic, rev);
                }
                Ok(Action::Ready) => {
                    self.ready = true;
                    if super::bundle::is_workbench_view(&self.view) {
                        crate::platform::perf::mark_workbench_ready();
                    }
                    self.outbox.reset();
                    self.applied.lock().clear();
                    if crate::platform::vdp_bus::is_vdp_log_active() {
                        self.set_vdp_log_enabled(true, cx);
                    }
                    cx.emit(HostedEvent::Ready);
                }
                Ok(Action::Call { id, op, payload }) => {
                    let reply = Replier::new(self.app.read(cx).host(), id);
                    match crate::platform::host::decode_host_op(&op, payload) {
                        Ok(host_op) => cx.emit(HostedEvent::HostCall { op: host_op, reply }),
                        Err(envelope) => reply.send(*envelope),
                    }
                }
                Ok(action) => cx.emit(HostedEvent::Action(action)),
                Err(e) => tracing::warn!(view = %self.view, error = %e, "failed to parse hosted view action"),
            },
        }
    }

    pub fn is_ready(&self) -> bool {
        self.ready
    }

    /// Tracks view-layer route-switch commit latency (#233 P1/P4) and marks first host-pushed frame content.
    fn on_commit(&mut self, cx: &mut Context<Self>) {
        if self.ready
            && let Some((route, started_at)) = self.pending_nav.take()
        {
            let commit_us = started_at.elapsed().as_micros() as u64;
            let commit_ms = commit_us as f64 / 1000.0;
            if commit_ms >= super::SEVERE_STALL_MS {
                tracing::warn!(
                    target: "perf.long_task",
                    view = %self.view,
                    route = %route,
                    commit_ms,
                    "hosted view route commit stall (>300ms)"
                );
            }
            if let Some(handle) = cx.try_global::<super::ShellDebugHandle>() {
                handle.record_view_commit(&self.view, &route, commit_us);
            }
            crate::platform::perf::attach_route_commit_ms(&route, commit_ms);
            if crate::platform::vdp_bus::vdp_enabled() && crate::platform::vdp_bus::is_vdp_log_active() && commit_us >= super::LONG_TASK_US {
                crate::platform::vdp_bus::emit_log_entry(
                    vibevalley_protocol::VdpLogLevel::Warn,
                    "perf.view_commit",
                    format!("view={} route={} commit_ms={commit_ms:.1}", self.view, route),
                    Some(json!({
                        "view": self.view,
                        "route": route,
                        "commitMs": (commit_ms * 100.0).round() / 100.0,
                    })),
                );
            }
        }
        let is_workbench = super::bundle::is_workbench_view(&self.view);
        if self.has_content || !self.ready || self.applied.lock().is_empty() {
            if is_workbench {
                crate::platform::perf::mark_workbench_commit(self.has_content);
            }
            return;
        }
        self.has_content = true;
        if is_workbench {
            crate::platform::perf::mark_workbench_commit(true);
        }
        cx.emit(HostedEvent::ContentReady);
        cx.notify();
    }

    /// The view has committed a tree that shows at least one frame the host pushed after `Ready`, so mounting it no
    /// longer shows an empty first render.
    pub fn has_content(&self) -> bool {
        self.has_content
    }

    pub fn view_name(&self) -> &str {
        &self.view
    }

    /// Registers a native GPUI component factory (`nsh` `nativeComponent`) on this view's `AppView`.
    pub fn register_component(&self, name: &str, factory: nsh_platform_gpui::ComponentFactory, cx: &App) {
        self.app.read(cx).register_component(name, factory);
    }

    /// Returns the underlying `nsh_platform_gpui::AppView` entity.
    pub fn app_view(&self) -> &Entity<nsh_platform_gpui::AppView> {
        &self.app
    }

    /// Sends event `E` to the view's script.
    fn send<E: HostEvent>(&self, data: &E::Data, cx: &App) {
        let _ = self
            .app
            .read(cx)
            .host()
            .send(E::NAME, serde_json::to_value(data).expect("a host event serializes"));
    }

    pub fn send_vdp_ui_req(&self, request: &VdpUiRequest, cx: &App) {
        self.send::<host_events::VdpUiRequest>(request, cx);
    }

    pub fn set_vdp_log_enabled(&self, enabled: bool, cx: &App) {
        self.send::<host_events::VdpUiConfig>(&VdpUiConfig { log_enabled: enabled }, cx);
    }

    /// Sends `data` as frame `F` unless the view already has it.
    pub fn push<F: HostFrame>(&mut self, data: &F::Data, cx: &App) {
        let data = serde_json::to_value(data).expect("a host frame serializes");
        if let Some((name, envelope)) = self.outbox.envelope(F::NAME, data) {
            let _ = self.app.read(cx).host().send(name, envelope);
        }
    }

    /// Sends a pre-encoded frame shared across a multi-view fan-out unless the view
    /// already has the same digest.
    pub fn push_encoded(&mut self, frame: &super::EncodedFrame, cx: &App) {
        if let Some((name, envelope)) = self.outbox.envelope_encoded(frame) {
            let _ = self.app.read(cx).host().send(name, envelope);
        }
    }

    pub fn play_farm_sound(&self, name: HostSoundName, cx: &App) {
        self.send::<host_events::FarmSound>(&name, cx);
    }

    pub fn notify_repos_changed(&self, cx: &App) {
        // A view that has not started reads the repos when it does; queueing the event would only replay it.
        if !self.started {
            return;
        }
        self.send::<host_events::ReposChanged>(&(), cx);
    }

    pub fn navigate(&mut self, route: &str, cx: &App) {
        self.pending_nav = Some((route.to_owned(), std::time::Instant::now()));
        self.send::<host_events::Route>(&route.to_owned(), cx);
    }

    pub fn set_dark(&self, dark: bool, cx: &mut App) {
        self.app
            .update(cx, |app, cx| app.set_appearance(if dark { Appearance::Dark } else { Appearance::Light }, cx));
    }

    pub fn set_locale(&self, locale: Locale, cx: &App) {
        self.send::<host_events::Locale>(&locale, cx);
    }

    pub fn set_motion(&self, motion: crate::platform::theme::MotionChoice, cx: &App) {
        self.send::<host_events::Motion>(&motion, cx);
    }

    pub fn push_update_state(&self, state: &UpdateState, cx: &App) {
        self.send::<host_events::UpdateState>(state, cx);
    }

    pub fn set_ui_font_size(&self, size: f32, cx: &mut App) {
        let scale = size / 13.0;
        let scale = ((scale - 1.0).abs() > 0.01).then_some(scale);
        self.app.update(cx, |app, cx| app.set_font_scale(scale, cx));
    }

    /// For the debug dump: what was sent and what the view applied.
    pub fn debug_state(&self) -> Value {
        let applied = self.applied.lock();
        let mut topics: Vec<&String> = applied.keys().collect();
        topics.sort();
        json!({
            "view": self.view,
            "ready": self.ready,
            "started": self.started,
            "applied": topics.iter().map(|t| json!({ "topic": t, "rev": applied[*t], "sent": self.outbox.rev(t) })).collect::<Vec<_>>(),
            "errors": self.errors,
        })
    }
}

/// Handles the server half of the bridge on the engine thread; `false` for
/// actions the shell handles (including `call`s of `host.*` ops).
pub(super) fn route_to_bridge(bridge: &vibevalley_server::gateway::bridge::Client, v: &Value) -> bool {
    let s = |k: &str| v[k].as_str().unwrap_or_default().to_string();
    match v["type"].as_str() {
        Some("call") if !s("op").starts_with("host.") => bridge.call(&s("id"), s("op"), v["payload"].clone()),
        Some("watch") => {
            if let Err(e) = bridge.watch(&s("topic")) {
                tracing::warn!(error = %e, "bridge watch failed");
            }
        }
        Some("applied") => {
            if let Some(topic) = v["topic"].as_str()
                && topic.starts_with("slice:")
                && let Some(rev) = v["rev"].as_u64()
            {
                bridge.applied_slice(topic, rev);
            }
            return false;
        }
        Some("unwatch") => bridge.unwatch(&s("topic")),
        Some("subscribe") => bridge.subscribe(&s("id"), &s("name"), v["payload"].clone()),
        Some("unsubscribe") => bridge.unsubscribe(&s("id")),
        _ => return false,
    }
    true
}

impl EventEmitter<HostedEvent> for HostedView {}

impl Drop for HostedView {
    fn drop(&mut self) {
        if self.started {
            crate::platform::perf::hosted_view_stopped();
        }
    }
}

impl Focusable for HostedView {
    fn focus_handle(&self, cx: &App) -> FocusHandle {
        self.app.read(cx).focus_handle(cx)
    }
}

impl Render for HostedView {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let view = div().size_full().child(self.app.clone());
        if self.view != "farm-phone" {
            return view;
        }
        // nsh keymaps deliver presses; the runner also needs to know when a held duck key is released.
        view.capture_key_up(cx.listener(|this, event: &gpui::KeyUpEvent, _, cx| {
            let key = event.keystroke.key.as_ref();
            let key = match key {
                "down" => HostFarmKey::Down,
                "x" => HostFarmKey::X,
                _ => return,
            };
            this.send::<host_events::FarmKeyUp>(&key, cx);
        }))
    }
}

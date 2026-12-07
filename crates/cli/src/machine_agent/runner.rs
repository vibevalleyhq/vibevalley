use std::collections::HashMap;
use std::fs;
use std::path::{Component, Path, PathBuf};
use std::sync::Arc;

use v_core::core::OptionStrExt;
use v_core::sync::{CancellationToken, Mutex};
use v_core::time::DurationExt;
use v_net::ws::{WsError, WsFrame, WsStream};
use v_oar::{McpServer, PermissionMode, RefusableOption, Registry, SessionOptions};
use vibevalley_protocol::{
    MachineHello, MachineHelloAck, MachineInventory, MachinePong, MachineRuntimeSummary, MachineSessionAck, MachineSessionAttach, MachineSessionInput,
    MachineSessionOpen, MachineSessionOpened, MachineSessionRespond, MachineWireError, MachineWireFrame,
};

use super::auth::{MachineAgentConfig, detect_platform, machine_ws_url};
use super::error::MachineAgentError;
use super::mcp_proxy::{LocalMcpProxy, PendingMcpMap, resolve_mcp_response};
use super::runtime_probe::probe_runtime_summaries;
use super::session::ManagedSession;
use super::transport::TransportSlot;
use crate::{Failure, exit};

fn sanitize_segment(raw: &str) -> Result<String, MachineAgentError> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Err(MachineAgentError::EmptyIdentifier);
    }
    let clean: String = trimmed
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '.') { c } else { '-' })
        .collect();
    if clean == "." || clean == ".." || clean.chars().all(|c| c == '.') {
        return Err(MachineAgentError::InvalidPathIdentifier(raw.to_string()));
    }
    Ok(clean)
}

fn canonicalize_within(base: &Path, target: &Path) -> Result<PathBuf, MachineAgentError> {
    let base_canon = fs::canonicalize(base).map_err(|source| MachineAgentError::IoContext {
        action: "failed to resolve base",
        path: base.to_path_buf(),
        source,
    })?;
    let target_canon = fs::canonicalize(target).map_err(|source| MachineAgentError::IoContext {
        action: "failed to resolve path",
        path: target.to_path_buf(),
        source,
    })?;
    if target_canon == base_canon || !target_canon.starts_with(&base_canon) {
        return Err(MachineAgentError::PathOutsideBase {
            target: target.to_path_buf(),
            base: base_canon,
        });
    }
    Ok(target_canon)
}

fn prepare_session_dir(root: &Path, session_id: &str) -> Result<PathBuf, MachineAgentError> {
    let slug = sanitize_segment(session_id)?;
    let base = root.join("sessions");
    fs::create_dir_all(&base).map_err(|source| MachineAgentError::IoContext {
        action: "failed to create sessions dir",
        path: base.clone(),
        source,
    })?;
    let target = base.join(slug);
    fs::create_dir_all(&target).map_err(|source| MachineAgentError::IoContext {
        action: "failed to create session dir",
        path: target.clone(),
        source,
    })?;
    canonicalize_within(&base, &target)
}

/// Resolves the session working directory: starts in `explicit` when provided and valid on this host,
/// otherwise creates a neutral isolated directory under `<root>/sessions/<session_id>` (returns `(path, created_neutral)`).
fn resolve_session_workdir(root: &Path, session_id: &str, explicit: Option<&str>) -> Result<(PathBuf, bool), MachineAgentError> {
    if let Some(dir) = explicit.trimmed_non_empty() {
        let candidate = PathBuf::from(dir);
        if candidate.is_absolute() {
            if candidate.is_dir() {
                return Ok((candidate, false));
            }
            // A control-plane host path (e.g. macOS `/Users/...`) may not exist on a remote Linux/container worker;
            // fall back to a dedicated neutral directory under `--workdir` instead of failing open.
        } else {
            if candidate
                .components()
                .any(|c| matches!(c, Component::ParentDir | Component::RootDir | Component::Prefix(_)))
            {
                return Err(MachineAgentError::WorkdirTraversal(dir.to_string()));
            }
            let joined = root.join(candidate);
            fs::create_dir_all(&joined).map_err(|source| MachineAgentError::IoContext {
                action: "failed to create workdir",
                path: joined.clone(),
                source,
            })?;
            return Ok((canonicalize_within(root, &joined)?, false));
        }
    }
    let neutral = prepare_session_dir(root, session_id)?;
    Ok((neutral, true))
}

struct TempDirGuard(Option<PathBuf>);

impl TempDirGuard {
    fn new(dir: Option<PathBuf>) -> Self {
        Self(dir)
    }

    fn disarm(&mut self) -> Option<PathBuf> {
        self.0.take()
    }
}

impl Drop for TempDirGuard {
    fn drop(&mut self) {
        if let Some(dir) = self.0.take() {
            let _ = fs::remove_dir_all(dir);
        }
    }
}

fn session_opened_ok(request_id: String, session_id: String, workdir: &Path) -> MachineWireFrame {
    MachineWireFrame::MachineSessionOpened(MachineSessionOpened {
        request_id,
        session_id,
        ok: true,
        workdir: Some(workdir.display().to_string()),
        error: None,
    })
}

fn session_opened_err(request_id: String, session_id: String, error: String) -> MachineWireFrame {
    MachineWireFrame::MachineSessionOpened(MachineSessionOpened {
        request_id,
        session_id,
        ok: false,
        workdir: None,
        error: Some(error),
    })
}

/// Execution-host daemon connecting outbound to `/api/v1/machine/ws` and serving local OAR runtimes.
pub struct MachineAgent {
    config: MachineAgentConfig,
    registry: Arc<Registry>,
    runtimes: Vec<MachineRuntimeSummary>,
    sessions: Arc<Mutex<HashMap<String, Arc<ManagedSession>>>>,
    transport: Arc<TransportSlot>,
    pending_mcp: Arc<PendingMcpMap>,
    cancel: CancellationToken,
    tasks: v_core::task::TaskGroup,
}

impl MachineAgent {
    pub async fn new(config: MachineAgentConfig, registry: Arc<Registry>, cancel: CancellationToken) -> Self {
        let runtimes = probe_runtime_summaries(&registry).await;
        Self {
            config,
            registry,
            runtimes,
            sessions: Arc::new(Mutex::new(HashMap::new())),
            transport: Arc::new(TransportSlot::new()),
            pending_mcp: Arc::new(PendingMcpMap::new()),
            cancel,
            tasks: v_core::task::TaskGroup::new(),
        }
    }

    pub fn runtime_summaries(&self) -> &[MachineRuntimeSummary] {
        &self.runtimes
    }

    pub fn cancel_token(&self) -> CancellationToken {
        self.cancel.clone()
    }

    /// Runs the outbound WebSocket connection loop with bounded exponential backoff (`1s..=16s`),
    /// preserving active local OAR sessions across transient disconnects until cancelled or `--once` completes.
    pub async fn run(&self) -> Result<(), Failure> {
        let ws_url = machine_ws_url(&self.config.server_url)?;
        let mut delay = self.config.reconnect_base_delay;
        let max_delay = self.config.reconnect_max_delay.max(delay);

        loop {
            if self.cancel.is_cancelled() {
                break;
            }

            let connect_result = v_net::ws::connect(ws_url.as_str())
                .bearer(self.config.token.expose())
                .header("X-VibeValley-Client", "machine")
                .cancel(&self.cancel)
                .connect()
                .await;

            match connect_result {
                Ok(ws_stream) => {
                    let received_ack = self.drive_connection(ws_stream).await;
                    if received_ack {
                        delay = self.config.reconnect_base_delay;
                    }
                    if self.config.once || self.cancel.is_cancelled() {
                        break;
                    }
                }
                Err(WsError::Cancelled) => break,
                Err(WsError::InvalidUrl(e)) => return Err(Failure::usage("InvalidValue", format!("invalid WebSocket URL {ws_url:?}: {e}"))),
                Err(WsError::InvalidHeader(_)) => return Err(Failure::usage("InvalidValue", "token contains invalid HTTP header characters")),
                Err(WsError::Http { status, .. }) if matches!(status, 401 | 403) => {
                    let tag = if status == 401 { "Unauthorized" } else { "Forbidden" };
                    self.shutdown();
                    return Err(Failure {
                        code: exit::REFUSED,
                        tag: tag.into(),
                        text: format!("machine WebSocket rejected with HTTP {status}"),
                        biz_code: None,
                        status: Some(status),
                        next: vec![],
                    });
                }
                Err(err) => {
                    if self.config.once {
                        self.shutdown();
                        return Err(Failure::new(exit::UNREACHABLE, "Unreachable", format!("failed to connect to {ws_url}: {err}")));
                    }
                }
            }

            tokio::select! {
                biased;
                () = self.cancel.cancelled() => break,
                () = v_core::task::sleep(delay) => {}
            }
            delay = (delay * 2).min(max_delay);
        }

        self.shutdown();
        let _ = self.tasks.shutdown(5.seconds()).await;
        Ok(())
    }

    /// Runs a single connected WebSocket lifecycle; returns `true` if `MachineHelloAck` was received.
    async fn drive_connection(&self, ws_stream: WsStream) -> bool {
        let conn_cancel = self.cancel.child_token();
        let (writer, mut reader) = ws_stream.into_actor(conn_cancel.clone(), 512);
        let conn_id = self.transport.install_writer(writer.clone());

        let hello = MachineWireFrame::MachineHello(MachineHello {
            machine_id: self.config.machine_id.clone(),
            name: self.config.name.clone(),
            platform: detect_platform(self.config.ephemeral),
            ephemeral: self.config.ephemeral,
            runtimes: self.runtimes.clone(),
        });
        let inventory = MachineWireFrame::MachineInventory(MachineInventory {
            machine_id: self.config.machine_id.clone(),
            runtimes: self.runtimes.clone(),
        });
        let _ = writer.send_json(&hello).await;
        let _ = writer.send_json(&inventory).await;

        let mut received_ack = false;
        while let Some(Ok(msg)) = reader.recv().await {
            match msg {
                WsFrame::Text(text) => match serde_json::from_str::<MachineWireFrame>(&text) {
                    Ok(frame) => {
                        if matches!(frame, MachineWireFrame::MachineHelloAck(_)) {
                            received_ack = true;
                        }
                        self.handle_frame(frame);
                    }
                    Err(err) => {
                        let _ = self.transport.send(MachineWireFrame::MachineWireError(MachineWireError {
                            request_id: None,
                            code: "invalid_frame".into(),
                            message: format!("failed to decode MachineWireFrame: {err}"),
                        }));
                    }
                },
                WsFrame::Ping(_) | WsFrame::Pong(_) | WsFrame::Binary(_) => {}
                WsFrame::Close(_) => break,
            }
        }

        self.transport.clear_if(conn_id);
        let _ = writer.close().await;
        conn_cancel.cancel();
        received_ack
    }

    fn handle_frame(&self, frame: MachineWireFrame) {
        match frame {
            MachineWireFrame::MachineHelloAck(MachineHelloAck { .. }) => {}
            MachineWireFrame::MachinePing(ping) => {
                self.transport.send(MachineWireFrame::MachinePong(MachinePong { ts: ping.ts }));
            }
            MachineWireFrame::MachineSessionOpen(req) => {
                self.handle_session_open(req);
            }
            MachineWireFrame::MachineSessionInput(req) => {
                self.handle_session_input(req);
            }
            MachineWireFrame::MachineSessionRespond(req) => {
                self.handle_session_respond(req);
            }
            MachineWireFrame::MachineSessionAttach(req) => {
                self.handle_session_attach(req);
            }
            MachineWireFrame::MachineMcpResponse(resp) => {
                let _ = resolve_mcp_response(&self.pending_mcp, resp);
            }
            MachineWireFrame::MachineHello(_)
            | MachineWireFrame::MachineInventory(_)
            | MachineWireFrame::MachinePong(_)
            | MachineWireFrame::MachineSessionOpened(_)
            | MachineWireFrame::MachineSessionAck(_)
            | MachineWireFrame::MachineSessionEvent(_)
            | MachineWireFrame::MachineSessionRecord(_)
            | MachineWireFrame::MachineMcpRequest(_)
            | MachineWireFrame::MachineAttachmentFetch(_)
            | MachineWireFrame::MachineAttachmentData(_)
            | MachineWireFrame::MachineWireError(_) => {}
        }
    }

    fn handle_session_open(&self, req: MachineSessionOpen) {
        if let Some(existing) = self.sessions.lock().get(&req.session_id).cloned() {
            self.transport.send(session_opened_ok(req.request_id, req.session_id, &existing.workdir));
            return;
        }

        let Some(runtime) = self.registry.get(&req.runtime_id) else {
            self.transport.send(session_opened_err(
                req.request_id,
                req.session_id,
                format!("runtime `{}` is not available on machine `{}`", req.runtime_id, self.config.machine_id),
            ));
            return;
        };

        let workdir_root = self.config.workdir.clone();
        let sessions = self.sessions.clone();
        let transport = self.transport.clone();
        let pending_mcp = self.pending_mcp.clone();
        let cancel = self.cancel.clone();
        let ephemeral = self.config.ephemeral;
        let tasks = self.tasks.clone();

        // Spawn off the WS read loop so `MachineMcpResponse` and `MachinePing` keep flowing
        // even when a runtime performs an MCP `initialize` handshake during `runtime.open(...)`.
        self.tasks.spawn_named("machine.session.open", async move {
            let session_id_for_dir = req.session_id.clone();
            let explicit_workdir = req.workdir.clone();

            let prepared = v_core::task::spawn_blocking(move || resolve_session_workdir(&workdir_root, &session_id_for_dir, explicit_workdir.as_deref())).await;

            let (workdir, created_neutral) = match prepared {
                Ok(Ok(pair)) => pair,
                Ok(Err(err)) => {
                    transport.send(session_opened_err(req.request_id, req.session_id, err.to_string()));
                    return;
                }
                Err(join_err) => {
                    transport.send(session_opened_err(req.request_id, req.session_id, format!("workdir task panicked: {join_err}")));
                    return;
                }
            };
            let mut ephemeral_guard = TempDirGuard::new((ephemeral && created_neutral).then(|| workdir.clone()));

            if cancel.is_cancelled() {
                return;
            }

            let proxy = match LocalMcpProxy::start(
                req.session_id.clone(),
                req.mcp_session_token.clone().unwrap_or_default(),
                transport.clone(),
                pending_mcp,
                cancel.clone(),
            )
            .await
            {
                Ok(proxy) => proxy,
                Err(err) => {
                    transport.send(session_opened_err(req.request_id, req.session_id, err.to_string()));
                    return;
                }
            };

            let mut headers = Vec::new();
            if let Some(tok) = req.mcp_session_token.trimmed_non_empty() {
                headers.push(("authorization".to_string(), format!("Bearer {tok}")));
            }
            let mcp_server = McpServer::Http {
                name: "vibevalley".into(),
                url: proxy.url().to_string(),
                headers,
            };

            let refused = runtime.refused_options();
            let mut opts = SessionOptions {
                cwd: workdir.clone(),
                model: req.model.trimmed_non_empty().map(str::to_owned),
                permission_mode: PermissionMode::Bypass,
                env: req.env.iter().map(|(k, v)| (k.clone(), v.clone())).collect(),
                mcp_servers: vec![mcp_server],
                ..Default::default()
            };
            if let Some(prompt) = req.system_prompt.trimmed_non_empty().map(str::to_owned) {
                if !refused.contains(&RefusableOption::SystemPrompt) {
                    opts.system_prompt = Some(prompt);
                } else if !refused.contains(&RefusableOption::AppendSystemPrompt) {
                    opts.append_system_prompt = Some(prompt);
                }
            }
            if let Some(effort) = req.effort.trimmed_non_empty().map(str::to_owned)
                && !refused.contains(&RefusableOption::Effort)
            {
                opts.effort = Some(effort);
            }

            let oar_session = match runtime.open(opts).await {
                Ok(session) => session,
                Err(err) => {
                    proxy.shutdown();
                    transport.send(session_opened_err(req.request_id, req.session_id, err.to_string()));
                    return;
                }
            };

            if cancel.is_cancelled() {
                proxy.shutdown();
                oar_session.dispose().await;
                return;
            }

            let mut events_rx = oar_session.events_with_history();
            let managed = Arc::new(ManagedSession::new(
                req.session_id.clone(),
                workdir.clone(),
                ephemeral_guard.disarm(),
                oar_session,
                Some(proxy),
            ));
            sessions.lock().insert(req.session_id.clone(), managed.clone());

            // Emit `MachineSessionOpened` BEFORE spawning the event pump so the server always sees Opened before seq=1.
            transport.send(session_opened_ok(req.request_id, req.session_id, &workdir));

            tasks.spawn_named("machine.session.events", async move {
                loop {
                    tokio::select! {
                        biased;
                        () = cancel.cancelled() => break,
                        event = events_rx.recv() => {
                            let Some(ev) = event else { break };
                            let wire = managed.record_and_forward(&ev, &transport);
                            if wire.terminal {
                                break;
                            }
                        }
                    }
                }
            });
        });
    }

    fn handle_session_input(&self, req: MachineSessionInput) {
        let Some(managed) = self.sessions.lock().get(&req.session_id).cloned() else {
            self.transport.send(MachineWireFrame::MachineSessionAck(MachineSessionAck {
                request_id: req.request_id,
                session_id: req.session_id.clone(),
                input_id: req.input_id,
                ok: false,
                error: Some(format!("session `{}` not found on machine", req.session_id)),
            }));
            return;
        };

        let transport = self.transport.clone();
        self.tasks.spawn_named("machine.session.input", async move {
            let ack = managed.handle_input(&req).await;
            transport.send(MachineWireFrame::MachineSessionAck(ack));
        });
    }

    fn handle_session_respond(&self, req: MachineSessionRespond) {
        let Some(managed) = self.sessions.lock().get(&req.session_id).cloned() else {
            self.transport.send(MachineWireFrame::MachineSessionAck(MachineSessionAck {
                request_id: req.request_id,
                session_id: req.session_id.clone(),
                input_id: req.target_id,
                ok: false,
                error: Some(format!("session `{}` not found on machine", req.session_id)),
            }));
            return;
        };

        let transport = self.transport.clone();
        self.tasks.spawn_named("machine.session.respond", async move {
            let ack = managed.handle_respond(&req).await;
            transport.send(MachineWireFrame::MachineSessionAck(ack));
        });
    }

    fn handle_session_attach(&self, req: MachineSessionAttach) {
        let Some(managed) = self.sessions.lock().get(&req.session_id).cloned() else {
            self.transport.send(MachineWireFrame::MachineWireError(MachineWireError {
                request_id: Some(req.request_id),
                code: "session_not_found".into(),
                message: format!("session `{}` not found on machine", req.session_id),
            }));
            return;
        };
        managed.attach_and_replay(req.after_seq, &self.transport);
    }

    /// Gracefully disposes active sessions, shuts down local MCP proxies, and removes ephemeral session workspaces.
    pub fn shutdown(&self) {
        self.cancel.cancel();
        let active: Vec<Arc<ManagedSession>> = self.sessions.lock().values().cloned().collect();
        for session in active {
            session.signal_dispose();
        }
        self.pending_mcp.fail_all();
    }
}

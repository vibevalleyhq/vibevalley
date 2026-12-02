use std::collections::HashMap;
use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use base64::Engine as _;
use tokio::sync::mpsc;
use tracing::Instrument as _;
use vibevalley_core::SliceMask;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::RwLock;
use vibevalley_kit::task::TaskGroup;
use vibevalley_machine::{LocalMachine, Machine as RuntimeMachine, MachineRegistry, RemoteMachine};
use vibevalley_oar::Registry;
use vibevalley_protocol::{
    ApiError, LOCAL_MACHINE_ID, Machine as ProtocolMachine, MachineAttachmentData, MachineAttachmentFetch, MachineHello, MachineHelloAck, MachineInfo,
    MachinePing, MachinePlatform, MachineRuntimeSummary, MachineStatus, MachineWireError, MachineWireFrame, Millis, RuntimeCapability,
};

pub type MachineBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// Narrow host port decoupling [`Machine`] from `Context`, `LiveState`, and `Storage`.
pub trait MachineHost: Send + Sync + 'static {
    fn now(&self) -> Millis;
    fn task(&self) -> &TaskGroup;
    fn mark_dirty(&self, mask: SliceMask);
    fn upsert_live_machine(&self, machine: ProtocolMachine) -> bool;
    fn remove_live_machine(&self, machine_id: &str) -> bool;
    fn read_attachment_bytes_async<'a>(&'a self, id: &'a str) -> MachineBoxFuture<'a, Result<(String, Vec<u8>), ApiError>>;
}

/// Heartbeat interval advertised in `MachineHelloAck` and used by `gateway::http::machine_ws`.
pub const MACHINE_HEARTBEAT_MS: u64 = 15_000;

fn current_protocol_platform() -> MachinePlatform {
    if cfg!(target_os = "macos") {
        MachinePlatform::Macos
    } else if cfg!(target_os = "linux") {
        MachinePlatform::Linux
    } else {
        MachinePlatform::Other
    }
}

fn local_runtime_summaries(registry: &Registry) -> Vec<MachineRuntimeSummary> {
    registry
        .list()
        .iter()
        .map(|rt| {
            let wire_id = rt.id().strip_prefix("acp:").unwrap_or(rt.id()).to_string();
            let caps = rt.capabilities();
            let mut capabilities = Vec::new();
            if caps.model_selection {
                capabilities.push(RuntimeCapability::ListModels);
            }
            if caps.usage {
                capabilities.push(RuntimeCapability::AccountUsage);
            }
            MachineRuntimeSummary {
                id: wire_id,
                label: rt.display_name().to_string(),
                models: Vec::new(),
                capabilities,
                available: true,
            }
        })
        .collect()
}

fn valid_remote_machine_id(id: &str) -> bool {
    let id = id.trim();
    !id.is_empty()
        && id != LOCAL_MACHINE_ID
        && id.len() <= 128
        && !id.contains('/')
        && id.bytes().all(|b| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.' | b':'))
}

/// Manages local + remote/sandbox execution machines.
pub struct Machine {
    host: Arc<dyn MachineHost>,
    registry: Arc<MachineRegistry>,
    local_registry: Arc<Registry>,
    local_name: String,
    local_joined_at: Millis,
    remotes: RwLock<HashMap<String, Arc<RemoteMachine>>>,
    server_version: String,
    next_conn_id: AtomicU64,
    cancel: CancellationToken,
}

impl Machine {
    pub fn open(host: Arc<dyn MachineHost>, local_registry: Arc<Registry>, server_version: String) -> Arc<Self> {
        let local_name = "Local".to_string();
        let local_joined_at = host.now();
        let registry = Arc::new(MachineRegistry::new());
        registry.register(Arc::new(LocalMachine::new(local_registry.clone()).with_label(local_name.clone())));

        let cancel = host.task().child_token();
        let manager = Arc::new(Self {
            host,
            registry,
            local_registry,
            local_name,
            local_joined_at,
            remotes: RwLock::new(HashMap::new()),
            server_version,
            next_conn_id: AtomicU64::new(1),
            cancel,
        });

        let local_machine = manager.local_protocol_machine();
        if manager.host.upsert_live_machine(local_machine) {
            manager.host.mark_dirty(SliceMask::SESSIONS);
        }

        // Probe every connected remote machine immediately whenever macOS wakes from sleep.
        let weak_self = Arc::downgrade(&manager);
        let wake_cancel = manager.cancel.clone();
        let mut wake_rx = manager.host.task().subscribe_wake();
        manager.host.task().spawn_named("machine.wake_probe", async move {
            loop {
                tokio::select! {
                    biased;
                    _ = wake_cancel.cancelled() => return,
                    res = wake_rx.changed() => {
                        if res.is_err() {
                            return;
                        }
                        let _ = *wake_rx.borrow_and_update();
                        let Some(mgr) = weak_self.upgrade() else { return };
                        mgr.ping_online_remotes();
                    }
                }
            }
        });

        manager
    }

    /// Returns the [`SharedMachineBus`] adapter for wiring into [`crate::context::api::GatewayPorts`].
    pub fn accept_connection(self: &Arc<Self>, incoming: mpsc::Receiver<MachineWireFrame>, outgoing: mpsc::Sender<MachineWireFrame>) {
        self.host.task().spawn(self.clone().drive_connection(incoming, outgoing));
    }

    pub fn registry(&self) -> &Arc<MachineRegistry> {
        &self.registry
    }

    pub fn close(&self) {
        self.cancel.cancel();
        let remotes: Vec<_> = self.remotes.read().values().cloned().collect();
        for remote in remotes {
            remote.close();
        }
    }

    fn local_protocol_machine(&self) -> ProtocolMachine {
        let runtimes = local_runtime_summaries(&self.local_registry).into_iter().map(|r| r.id).collect();
        ProtocolMachine {
            id: LOCAL_MACHINE_ID.to_string(),
            name: self.local_name.clone(),
            here: true,
            online: true,
            joined_at: self.local_joined_at,
            platform: Some(current_protocol_platform()),
            status: Some(MachineStatus::Online),
            ephemeral: false,
            runtimes,
        }
    }

    fn local_info(&self) -> MachineInfo {
        MachineInfo {
            id: LOCAL_MACHINE_ID.to_string(),
            name: self.local_name.clone(),
            platform: current_protocol_platform(),
            status: MachineStatus::Online,
            here: true,
            ephemeral: false,
            joined_at: self.local_joined_at,
            last_seen_at: Some(self.host.now()),
            runtimes: local_runtime_summaries(&self.local_registry),
        }
    }

    /// Lists `"local"` first followed by all registered remote & sandbox machines sorted by id.
    pub fn list(&self) -> Vec<MachineInfo> {
        let mut out = Vec::new();
        out.push(self.local_info());
        let mut remotes: Vec<MachineInfo> = self.remotes.read().values().map(|m| m.info()).collect();
        remotes.sort_by(|a, b| a.id.cmp(&b.id));
        out.extend(remotes);
        out
    }

    pub fn resolve_machine(&self, machine_id: Option<&str>) -> Option<Arc<dyn RuntimeMachine>> {
        let id = machine_id.map(str::trim).filter(|s| !s.is_empty()).unwrap_or(LOCAL_MACHINE_ID);
        self.registry.get(id)
    }

    fn emit_changed(&self, machine: ProtocolMachine) {
        if self.host.upsert_live_machine(machine) {
            self.host.mark_dirty(SliceMask::SESSIONS);
        }
    }

    fn emit_removed(&self, machine_id: &str) {
        if self.host.remove_live_machine(machine_id) {
            self.host.mark_dirty(SliceMask::SESSIONS);
        }
    }

    fn ping_online_remotes(&self) {
        let ping = MachineWireFrame::MachinePing(MachinePing { ts: self.host.now() });
        let remotes: Vec<_> = self.remotes.read().values().cloned().collect();
        for remote in remotes {
            if remote.status() == MachineStatus::Online {
                let _ = remote.try_send_frame(ping.clone());
            }
        }
    }

    async fn handle_hello_async(
        &self,
        mut hello: MachineHello,
        conn_id: u64,
        outgoing: &tokio::sync::mpsc::Sender<MachineWireFrame>,
    ) -> Result<Arc<RemoteMachine>, MachineWireError> {
        hello.machine_id = hello.machine_id.trim().to_string();
        if !valid_remote_machine_id(&hello.machine_id) {
            return Err(MachineWireError {
                request_id: None,
                code: "invalid_machine_id".into(),
                message: format!("invalid remote machineId `{}`", hello.machine_id),
            });
        }
        if hello.name.trim().is_empty() {
            hello.name = hello.machine_id.clone();
        }
        let at = self.host.now();
        let (remote, attaches) = {
            let mut remotes = self.remotes.write();
            if let Some(existing) = remotes.get(&hello.machine_id).cloned() {
                let attaches = existing.reconnect(&hello, conn_id, outgoing.clone(), at);
                (existing, attaches)
            } else {
                let created = RemoteMachine::new(&hello, conn_id, outgoing.clone(), at);
                remotes.insert(hello.machine_id.clone(), created.clone());
                (created, Vec::new())
            }
        };

        self.registry.register(remote.clone() as Arc<dyn RuntimeMachine>);
        self.emit_changed(remote.protocol_machine());

        let _ = outgoing
            .send(MachineWireFrame::MachineHelloAck(MachineHelloAck {
                machine_id: hello.machine_id,
                server_version: self.server_version.clone(),
                heartbeat_ms: MACHINE_HEARTBEAT_MS,
            }))
            .await;
        for attach in attaches {
            let _ = outgoing.send(MachineWireFrame::MachineSessionAttach(attach)).await;
        }
        Ok(remote)
    }

    fn handle_disconnect(&self, remote: &Arc<RemoteMachine>, conn_id: u64) {
        let Some(ephemeral) = remote.on_disconnect(conn_id) else {
            return;
        };
        let machine_id = remote.machine_id();
        if ephemeral {
            self.remotes.write().remove(machine_id);
            self.registry.unregister(machine_id);
            self.emit_removed(machine_id);
        } else {
            self.registry.notify_updated(machine_id);
            self.emit_changed(remote.protocol_machine());
        }
    }

    fn handle_attachment_fetch(&self, req: MachineAttachmentFetch, outgoing: tokio::sync::mpsc::Sender<MachineWireFrame>) {
        let span = tracing::debug_span!("machine.conn", op = "attachment_fetch", request_id = %req.request_id);
        let host = self.host.clone();
        self.host.task().spawn(
            async move {
                let reply = match host.read_attachment_bytes_async(&req.attachment_id).await {
                    Ok((mime, bytes)) => MachineAttachmentData {
                        request_id: req.request_id,
                        ok: true,
                        mime: Some(mime),
                        bytes_b64: Some(base64::engine::general_purpose::STANDARD.encode(bytes)),
                        error: None,
                    },
                    Err(err) => MachineAttachmentData {
                        request_id: req.request_id,
                        ok: false,
                        mime: None,
                        bytes_b64: None,
                        error: Some(err.message),
                    },
                };
                let _ = outgoing.send(MachineWireFrame::MachineAttachmentData(reply)).await;
            }
            .instrument(span),
        );
    }

    async fn drive_connection(self: Arc<Self>, mut incoming: mpsc::Receiver<MachineWireFrame>, outgoing: mpsc::Sender<MachineWireFrame>) {
        let conn_id = self.next_conn_id.fetch_add(1, Ordering::Relaxed);
        let span = tracing::debug_span!("machine.conn", conn_id, machine_id = tracing::field::Empty);
        async move {
            let cancel = self.cancel.clone();
            let mut active: Option<Arc<RemoteMachine>> = None;

            loop {
                let frame = tokio::select! {
                    biased;
                    _ = cancel.cancelled() => break,
                    res = incoming.recv() => match res {
                        Some(frame) => frame,
                        None => break,
                    },
                };

                match frame {
                    MachineWireFrame::MachineHello(hello) => match self.handle_hello_async(hello, conn_id, &outgoing).await {
                        Ok(remote) => {
                            tracing::Span::current().record("machine_id", remote.machine_id());
                            active = Some(remote);
                        }
                        Err(err) => {
                            let _ = outgoing.send(MachineWireFrame::MachineWireError(err)).await;
                            break;
                        }
                    },
                    MachineWireFrame::MachineInventory(inv) => {
                        if let Some(remote) = &active {
                            remote.update_inventory(inv.runtimes, self.host.now());
                            self.registry.notify_updated(remote.machine_id());
                            self.emit_changed(remote.protocol_machine());
                        } else {
                            let _ = outgoing
                                .send(MachineWireFrame::MachineWireError(MachineWireError {
                                    request_id: None,
                                    code: "hello_required".into(),
                                    message: "expected machine.hello before machine.inventory".into(),
                                }))
                                .await;
                        }
                    }
                    MachineWireFrame::MachinePong(_) => {
                        if let Some(remote) = &active {
                            remote.touch_last_seen(self.host.now());
                        }
                    }
                    MachineWireFrame::MachinePing(_) => {
                        if let Some(remote) = &active {
                            remote.touch_last_seen(self.host.now());
                        }
                    }
                    MachineWireFrame::MachineSessionOpened(opened) => {
                        if let Some(remote) = &active {
                            remote.handle_session_opened(opened);
                        }
                    }
                    MachineWireFrame::MachineSessionAck(ack) => {
                        if let Some(remote) = &active {
                            remote.handle_session_ack(ack);
                        }
                    }
                    MachineWireFrame::MachineSessionEvent(ev) => {
                        if let Some(remote) = &active {
                            remote.handle_session_event(ev);
                        }
                    }
                    MachineWireFrame::MachineSessionRecord(rec) => {
                        if let Some(remote) = &active {
                            remote.handle_session_record(rec);
                        }
                    }
                    MachineWireFrame::MachineAttachmentFetch(req) => {
                        if active.is_some() {
                            self.handle_attachment_fetch(req, outgoing.clone());
                        } else {
                            let _ = outgoing
                                .send(MachineWireFrame::MachineAttachmentData(MachineAttachmentData {
                                    request_id: req.request_id,
                                    ok: false,
                                    mime: None,
                                    bytes_b64: None,
                                    error: Some("expected machine.hello first".into()),
                                }))
                                .await;
                        }
                    }
                    MachineWireFrame::MachineWireError(err) => {
                        if let Some(remote) = &active {
                            remote.handle_wire_error(err);
                        }
                    }
                    // Server-to-machine frames should not be sent by peers; ignore gracefully.
                    MachineWireFrame::MachineHelloAck(_)
                    | MachineWireFrame::MachineSessionOpen(_)
                    | MachineWireFrame::MachineSessionInput(_)
                    | MachineWireFrame::MachineSessionRespond(_)
                    | MachineWireFrame::MachineSessionAttach(_)
                    | MachineWireFrame::MachineMcpRequest(_)
                    | MachineWireFrame::MachineMcpResponse(_)
                    | MachineWireFrame::MachineAttachmentData(_) => {}
                }
            }

            if let Some(remote) = active {
                self.handle_disconnect(&remote, conn_id);
            }
        }
        .instrument(span)
        .await
    }
}

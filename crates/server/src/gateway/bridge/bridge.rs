use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Weak};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use tokio::sync::{Notify, Semaphore, broadcast};
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::sync::{CancellationToken, DropGuard};

use crate::context::SliceSubscription;
use crate::gateway::bridge::{
    BizCode, BridgeRpc, Caller, CallerContext, CallerPrincipal, ClientIdentity, ClientRpc, Envelope, LiveEvent, Server, ServerExt, SliceKind, refusal,
};

/// Where a view's events go (the app wires it to nsh's `HostChannel::send`).
pub trait Outlet: Send + Sync + 'static {
    fn send(&self, event: &str, data: Value);
}

/// Read-only view of one attached bridge client for DevTools Graph.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ClientSnapshot {
    pub identity: ClientIdentity,
    pub watches: Vec<String>,
    pub subscriptions: Vec<String>,
}

struct ClientRecord {
    identity: ClientIdentity,
    inner: Weak<Mutex<Inner>>,
}

struct ParsedSliceSlot {
    json: Arc<str>,
    value: Arc<Value>,
}

/// Bounded 2-slot-per-slice parsed `Value` cache keyed by `Arc<str>` pointer identity so
/// multiple clients attached to the same slice revision parse JSON once (keeping both Farm
/// `burst` and initial `clean` snapshots hot).
struct SliceValueSlots {
    by_kind: [Mutex<[Option<ParsedSliceSlot>; 2]>; SliceKind::ALL.len()],
}

impl Default for SliceValueSlots {
    fn default() -> Self {
        Self {
            by_kind: std::array::from_fn(|_| Mutex::new([None, None])),
        }
    }
}

fn slice_kind_index(kind: SliceKind) -> usize {
    match kind {
        SliceKind::Board => 0,
        SliceKind::Sessions => 1,
        SliceKind::Collab => 2,
        SliceKind::Inbox => 3,
        SliceKind::Ops => 4,
        SliceKind::Farm => 5,
    }
}

impl SliceValueSlots {
    fn parse(&self, kind: SliceKind, json: &Arc<str>) -> Result<Arc<Value>, serde_json::Error> {
        let slot_lock = &self.by_kind[slice_kind_index(kind)];
        {
            let slots = slot_lock.lock();
            for slot in slots.iter().flatten() {
                if Arc::ptr_eq(&slot.json, json) {
                    return Ok(Arc::clone(&slot.value));
                }
            }
        }
        let parsed = Arc::new(serde_json::from_str::<Value>(json)?);
        let mut slots = slot_lock.lock();
        for slot in slots.iter().flatten() {
            if Arc::ptr_eq(&slot.json, json) {
                return Ok(Arc::clone(&slot.value));
            }
        }
        slots[1] = slots[0].take();
        slots[0] = Some(ParsedSliceSlot {
            json: Arc::clone(json),
            value: Arc::clone(&parsed),
        });
        Ok(parsed)
    }
}

/// Serves one server to any number of views.
#[derive(Clone)]
pub struct Bridge {
    server: Arc<dyn Server>,
    permits: Arc<Semaphore>,
    clients: Arc<Mutex<HashMap<u64, ClientRecord>>>,
    next_client: Arc<AtomicU64>,
    parsed_slices: Arc<SliceValueSlots>,
}

impl Bridge {
    /// Limits concurrent blocking calls to `workers` on the shared `vibevalley-io` runtime.
    pub fn new(server: Arc<dyn Server>, workers: usize) -> Bridge {
        Bridge {
            server,
            permits: Arc::new(Semaphore::new(workers.max(1))),
            clients: Arc::new(Mutex::new(HashMap::new())),
            next_client: Arc::new(AtomicU64::new(0)),
            parsed_slices: Arc::new(SliceValueSlots::default()),
        }
    }

    pub fn server(&self) -> &Arc<dyn Server> {
        &self.server
    }

    /// Attaches one view with an explicit [`ClientIdentity`] and returns its stream handle.
    pub fn attach(&self, identity: ClientIdentity, outlet: Arc<dyn Outlet>) -> Client {
        let client_key = self.next_client.fetch_add(1, Ordering::Relaxed) + 1;
        let inner = Arc::new(Mutex::new(Inner::default()));
        self.clients.lock().insert(
            client_key,
            ClientRecord {
                identity: identity.clone(),
                inner: Arc::downgrade(&inner),
            },
        );
        Client {
            bridge: self.clone(),
            client_key,
            identity,
            outlet,
            inner,
            cancel: CancellationToken::new(),
            revisions: Arc::new(AtomicU64::new(0)),
        }
    }

    /// Snapshot of all connected clients and their active watches and subscriptions.
    pub fn clients_snapshot(&self) -> Vec<ClientSnapshot> {
        let active: Vec<(ClientIdentity, Arc<Mutex<Inner>>)> = {
            let mut clients = self.clients.lock();
            clients.retain(|_, rec| rec.inner.strong_count() > 0);
            clients
                .values()
                .filter_map(|rec| rec.inner.upgrade().map(|inner| (rec.identity.clone(), inner)))
                .collect()
        };
        let mut out = Vec::with_capacity(active.len());
        for (identity, inner) in active {
            let guard = inner.lock();
            let mut watches: Vec<String> = guard.watches.keys().cloned().collect();
            watches.sort();
            let mut subscriptions: Vec<String> = guard.subs.values().map(|(name, _)| name.clone()).collect();
            subscriptions.sort();
            out.push(ClientSnapshot {
                identity,
                watches,
                subscriptions,
            });
        }
        out.sort_by(|a, b| a.identity.id.cmp(&b.identity.id));
        out
    }
}

impl BridgeRpc for Bridge {
    /// Runs `op` on the shared runtime with explicit caller context and hands its envelope to `reply`.
    fn call_with(&self, ctx: CallerContext, op: String, payload: Value, reply: impl FnOnce(Envelope) + Send + 'static) {
        let server = self.server.clone();
        let permits = self.permits.clone();
        vibevalley_kit::rt::current_or_global_handle().spawn(async move {
            let Ok(_permit) = permits.acquire_owned().await else { return };
            let envelope = server.call_with_async(ctx, op, payload).await;
            reply(envelope);
        });
    }

    /// Runs `op` on a worker and hands its envelope to `reply` there.
    fn call(&self, op: String, payload: Value, reply: impl FnOnce(Envelope) + Send + 'static) {
        self.call_with(CallerContext::local(), op, payload, reply);
    }
}

/// Cancels a forwarding task when dropped.
struct Pump {
    _cancel_guard: DropGuard,
    server_sub: Option<u64>,
}

struct SliceReceipt {
    pending: AtomicU64,
    ack: Notify,
}

#[derive(Default)]
struct Inner {
    slice_receipts: HashMap<String, Arc<SliceReceipt>>,
    watches: HashMap<String, Pump>,
    subs: HashMap<String, (String, Pump)>,
}

/// One view's watches and subscriptions; dropping it stops them all.
pub struct Client {
    bridge: Bridge,
    client_key: u64,
    identity: ClientIdentity,
    outlet: Arc<dyn Outlet>,
    inner: Arc<Mutex<Inner>>,
    cancel: CancellationToken,
    revisions: Arc<AtomicU64>,
}

fn parse_slice_topic(topic: &str) -> Option<SliceKind> {
    topic.strip_prefix("slice:").and_then(SliceKind::from_str)
}

/// Forwards every item from `rx` until `cancel` fires or the source closes.
async fn pump_mpsc_async<T: Send + 'static>(
    mut rx: tokio::sync::mpsc::Receiver<T>,
    cancel: CancellationToken,
    mut each: impl FnMut(T) + Send + 'static,
    ended: impl FnOnce(bool) + Send + 'static,
) {
    let stopped = loop {
        let item = tokio::select! {
            biased;
            _ = cancel.cancelled() => break true,
            res = rx.recv() => match res {
                Some(item) => item,
                None => break false,
            },
        };
        each(item);
    };
    ended(stopped);
}

/// Runs `start` immediately when `server` is ready, or awaits `ready_async()`
/// first on the Tokio runtime (stopping early if `cancel` fires).
fn spawn_when_ready<F, Fut>(server: Arc<dyn Server>, cancel: CancellationToken, start: F)
where
    F: FnOnce(Arc<dyn Server>, CancellationToken) -> Fut + Send + 'static,
    Fut: std::future::Future<Output = ()> + Send + 'static,
{
    let handle = vibevalley_kit::rt::current_or_global_handle();
    if let Some(ready) = server.ready_async() {
        handle.spawn(async move {
            tokio::select! {
                biased;
                _ = cancel.cancelled() => return,
                _ = ready => {}
            }
            if cancel.is_cancelled() {
                return;
            }
            start(server, cancel).await;
        });
    } else {
        handle.spawn(start(server, cancel));
    }
}

struct SlicePump {
    server: Arc<dyn Server>,
    kind: SliceKind,
    parsed_slices: Arc<SliceValueSlots>,
    receipt: Arc<SliceReceipt>,
    revisions: Arc<AtomicU64>,
    outlet: Arc<dyn Outlet>,
    event_name: String,
}

async fn pump_slice_subscription(pump: SlicePump, mut sub: SliceSubscription, task_cancel: CancellationToken) {
    let slice_topic = sub.topic();
    let mut is_initial = true;
    let mut seen_gen = None;
    loop {
        let frame = sub.borrow_and_update(is_initial);
        let generation = frame.generation;
        if !is_initial && seen_gen == Some(generation) {
            let changed = tokio::select! {
                biased;
                _ = task_cancel.cancelled() => break,
                ok = sub.changed() => ok,
            };
            if !changed {
                break;
            }
            continue;
        }
        if let Some(gate) = pump.server.fault_gate() {
            if gate.should_disconnect(slice_topic) {
                break;
            }
            let delay = gate.delay_ms(slice_topic);
            if delay > 0 {
                tokio::select! {
                    biased;
                    _ = task_cancel.cancelled() => break,
                    _ = vibevalley_kit::task::sleep(Duration::from_millis(delay)) => {}
                }
            }
        }
        if task_cancel.is_cancelled() {
            break;
        }
        seen_gen = Some(generation);
        is_initial = false;
        let data: Value = match pump.parsed_slices.parse(pump.kind, &frame.json) {
            Ok(data) => (*data).clone(),
            Err(err) => {
                tracing::error!(topic = slice_topic, seq = frame.seq, error = %err, "bridge.slice decode failed; skipping malformed frame");
                let changed = tokio::select! {
                    biased;
                    _ = task_cancel.cancelled() => break,
                    ok = sub.changed() => ok,
                };
                if !changed {
                    break;
                }
                continue;
            }
        };
        let notified = pump.receipt.ack.notified();
        tokio::pin!(notified);
        notified.as_mut().enable();
        let rev = pump.revisions.fetch_add(1, Ordering::Relaxed) + 1;
        pump.receipt.pending.store(rev, Ordering::Release);
        pump.outlet.send(&pump.event_name, json!({ "rev": rev, "data": data }));
        tokio::select! {
            biased;
            _ = task_cancel.cancelled() => break,
            _ = notified => {}
        }
        let changed = tokio::select! {
            biased;
            _ = task_cancel.cancelled() => break,
            ok = sub.changed() => ok,
        };
        if !changed {
            break;
        }
    }
}

async fn pump_live_broadcast(mut rx: broadcast::Receiver<LiveEvent>, outlet: Arc<dyn Outlet>, task_cancel: CancellationToken) {
    let mut rev = 0u64;
    loop {
        let event = tokio::select! {
            biased;
            _ = task_cancel.cancelled() => break,
            res = rx.recv() => match res {
                Ok(ev) => ev,
                Err(broadcast::error::RecvError::Lagged(skipped)) => {
                    tracing::warn!(skipped, "bridge.live broadcast lagged; skipped live events");
                    continue;
                }
                Err(broadcast::error::RecvError::Closed) => break,
            },
        };
        let data = match serde_json::to_value(&event) {
            Ok(data) => data,
            Err(err) => {
                tracing::error!(error = %err, "bridge.live serialize failed; skipping malformed event");
                continue;
            }
        };
        rev += 1;
        outlet.send("frame:live", json!({ "rev": rev, "data": data }));
    }
}

impl Client {
    pub fn identity(&self) -> &ClientIdentity {
        &self.identity
    }

    /// Starts `frame:<topic>` events for `"slice:board"`, `"slice:sessions"`,
    /// `"slice:collab"`, `"slice:inbox"`, `"slice:ops"`, `"slice:farm"`, or `"live"`.
    /// A topic watched twice keeps one stream.
    pub fn watch(&self, topic: &str) -> Result<(), String> {
        let mut inner = self.inner.lock();
        if inner.watches.contains_key(topic) {
            return Ok(());
        }
        let outlet = self.outlet.clone();
        let cancel = self.cancel.child_token();
        if let Some(slice_kind) = parse_slice_topic(topic) {
            let receipt = Arc::new(SliceReceipt {
                pending: AtomicU64::new(0),
                ack: Notify::new(),
            });
            inner.slice_receipts.insert(topic.to_string(), receipt.clone());
            let revisions = self.revisions.clone();
            let server = self.bridge.server.clone();
            let parsed_slices = self.bridge.parsed_slices.clone();
            let event_name = format!("frame:{topic}");
            spawn_when_ready(server, cancel.clone(), move |server, task_cancel| async move {
                if let Some(sub) = server.clone().subscribe_slice_async(slice_kind).await {
                    let pump = SlicePump {
                        server,
                        kind: slice_kind,
                        parsed_slices,
                        receipt,
                        revisions,
                        outlet,
                        event_name,
                    };
                    pump_slice_subscription(pump, sub, task_cancel).await;
                } else {
                    tracing::warn!(slice = slice_kind.as_str(), "bridge.watch slice stream unavailable");
                }
            });
        } else if topic == "live" {
            let server = self.bridge.server.clone();
            spawn_when_ready(server, cancel.clone(), move |server, task_cancel| async move {
                if let Some(rx) = server.subscribe_live() {
                    pump_live_broadcast(rx, outlet, task_cancel).await;
                } else {
                    let mut rev = 0u64;
                    pump_mpsc_async(
                        server.live(),
                        task_cancel,
                        move |event| match serde_json::to_value(&event) {
                            Ok(data) => {
                                rev += 1;
                                outlet.send("frame:live", json!({ "rev": rev, "data": data }));
                            }
                            Err(err) => {
                                tracing::error!(error = %err, "bridge.live serialize failed; skipping malformed event");
                            }
                        },
                        |_| {},
                    )
                    .await;
                }
            });
        } else {
            return Err(format!("no topic {topic}"));
        }
        inner.watches.insert(
            topic.to_string(),
            Pump {
                _cancel_guard: cancel.drop_guard(),
                server_sub: None,
            },
        );
        Ok(())
    }

    /// Acknowledges that the view applied revision `rev` for `topic` (`"slice:<kind>"`),
    /// releasing Bounded-1 backpressure for that slice stream.
    pub fn applied_slice(&self, topic: &str, rev: u64) {
        let inner = self.inner.lock();
        if rev != 0
            && let Some(receipt) = inner.slice_receipts.get(topic)
            && receipt.pending.compare_exchange(rev, 0, Ordering::AcqRel, Ordering::Acquire).is_ok()
        {
            receipt.ack.notify_one();
        }
    }

    pub fn unwatch(&self, topic: &str) {
        let mut inner = self.inner.lock();
        inner.watches.remove(topic);
        inner.slice_receipts.remove(topic);
    }

    pub fn unsubscribe(&self, id: &str) {
        let entry = self.inner.lock().subs.remove(id);
        if let Some((_, mut pump)) = entry {
            if let Some(server_id) = pump.server_sub.take() {
                self.bridge.server.unsubscribe(server_id);
            }
            drop(pump);
        }
    }

    pub fn subscription_count(&self) -> usize {
        self.inner.lock().subs.len()
    }
}

impl ClientRpc for Client {
    /// Runs a call for this view with its [`ClientIdentity`]: the envelope comes back as `reply:<id>`.
    fn call(&self, id: &str, op: String, payload: Value) {
        let outlet = self.outlet.clone();
        let event = format!("reply:{id}");
        let ctx = CallerContext {
            caller: Caller::User,
            principal: CallerPrincipal::LocalOwner,
            client: Some(self.identity.clone()),
            trace_id: vibevalley_protocol::new_trace_id(),
        };
        self.bridge.call_with(ctx, op, payload, move |envelope| {
            let wire = match serde_json::to_value(&envelope) {
                Ok(v) => v,
                Err(err) => {
                    tracing::error!(event = %event, error = %err, "bridge.call serialize failed");
                    json!({
                        "bizCode": BizCode::InternalError.code(),
                        "message": format!("failed to serialize envelope: {err}"),
                        "data": Value::Null,
                    })
                }
            };
            outlet.send(&event, wire);
        });
    }

    /// Starts subscription `id` (the view's own id): events `sub:<id>`
    /// carrying `{ event }`, then once `{ end: null }`, or `{ end: <envelope> }`
    /// for a refusal. Dispatches asynchronously on the Tokio runtime so the
    /// caller thread (e.g. the nsh JS engine) never blocks.
    fn subscribe(&self, id: &str, name: &str, payload: Value) {
        let event_name = format!("sub:{id}");
        let cancel = {
            let mut inner = self.inner.lock();
            if inner.subs.contains_key(id) {
                drop(inner);
                let e = refusal(BizCode::InvalidInput, format!("subscription {id} already exists"));
                self.outlet.send(&event_name, json!({ "end": e }));
                return;
            }
            let cancel = self.cancel.child_token();
            let pump = Pump {
                _cancel_guard: cancel.clone().drop_guard(),
                server_sub: None,
            };
            inner.subs.insert(id.to_string(), (name.to_string(), pump));
            cancel
        };
        let ctx = CallerContext {
            caller: Caller::User,
            principal: CallerPrincipal::LocalOwner,
            client: Some(self.identity.clone()),
            trace_id: vibevalley_protocol::new_trace_id(),
        };
        let server = self.bridge.server.clone();
        let outlet = self.outlet.clone();
        let inner = Arc::downgrade(&self.inner);
        let key = id.to_string();
        let sub_name = name.to_string();
        vibevalley_kit::rt::current_or_global_handle().spawn(async move {
            if cancel.is_cancelled() {
                return;
            }
            // Await `subscribe_with_async` to completion rather than cancelling it via `select!`:
            // dropping the future mid-call would leak the server-side subscription handle.
            let opened = server.clone().subscribe_with_async(ctx, sub_name, payload).await;
            match opened {
                Ok((server_id, rx)) => {
                    let registered = if let Some(inner_arc) = inner.upgrade() {
                        let mut guard = inner_arc.lock();
                        if cancel.is_cancelled() {
                            false
                        } else if let Some((_, pump)) = guard.subs.get_mut(&key) {
                            pump.server_sub = Some(server_id);
                            true
                        } else {
                            false
                        }
                    } else {
                        false
                    };
                    if !registered {
                        server.unsubscribe(server_id);
                        return;
                    }
                    let each_outlet = outlet.clone();
                    let each_name = event_name.clone();
                    pump_mpsc_async(
                        rx,
                        cancel,
                        move |event| each_outlet.send(&each_name, json!({ "event": event })),
                        move |stopped| {
                            // Only a subscription still registered ended on the
                            // server's side; one the view stopped says nothing.
                            if stopped {
                                return;
                            }
                            let Some(inner) = inner.upgrade() else { return };
                            let Some((_, mut pump)) = inner.lock().subs.remove(&key) else { return };
                            pump.server_sub = None;
                            outlet.send(&event_name, json!({ "end": null }));
                        },
                    )
                    .await;
                }
                Err(envelope) => {
                    if let Some(inner) = inner.upgrade() {
                        let removed = inner.lock().subs.remove(&key);
                        if removed.is_some() && !cancel.is_cancelled() {
                            outlet.send(&event_name, json!({ "end": envelope }));
                        }
                    }
                }
            }
        });
    }
}

impl Drop for Client {
    fn drop(&mut self) {
        self.bridge.clients.lock().remove(&self.client_key);
        let inner = std::mem::take(&mut *self.inner.lock());
        self.cancel.cancel();
        for (_, (_, mut pump)) in inner.subs {
            if let Some(id) = pump.server_sub.take() {
                self.bridge.server.unsubscribe(id);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use super::*;
    use crate::gateway::bridge::ClientKind;
    use crate::gateway::bridge::fake::{FakeServer, empty_bundle};
    use vibevalley_protocol::{Issue, LiveEvent};

    #[derive(Default)]
    struct Recorder {
        events: Mutex<Vec<(String, Value)>>,
        notify: Notify,
    }

    impl Outlet for Recorder {
        fn send(&self, event: &str, data: Value) {
            self.events.lock().push((event.to_string(), data));
            self.notify.notify_waiters();
        }
    }

    impl Recorder {
        fn named(&self, name: &str) -> Vec<Value> {
            self.events.lock().iter().filter(|(n, _)| n == name).map(|(_, d)| d.clone()).collect()
        }

        fn wait_for(&self, what: &str, mut f: impl FnMut(&Self) -> bool) {
            vibevalley_kit::rt::block_on(async {
                vibevalley_kit::task::timeout(Duration::from_secs(3), async {
                    loop {
                        let notified = self.notify.notified();
                        tokio::pin!(notified);
                        notified.as_mut().enable();
                        if f(self) {
                            return;
                        }
                        notified.await;
                    }
                })
                .await
            })
            .unwrap_or_else(|_| panic!("timed out waiting for {what}"));
        }
    }

    struct SignaledFake {
        inner: Arc<FakeServer>,
        on_subscribe: Notify,
        on_live: Notify,
    }

    impl SignaledFake {
        fn new() -> Arc<Self> {
            Arc::new(Self {
                inner: Arc::new(FakeServer::new()),
                on_subscribe: Notify::new(),
                on_live: Notify::new(),
            })
        }

        fn wait_subscribers(&self, what: &str, expected: usize) {
            vibevalley_kit::rt::block_on(async {
                vibevalley_kit::task::timeout(Duration::from_secs(3), async {
                    loop {
                        let notified = self.on_subscribe.notified();
                        tokio::pin!(notified);
                        notified.as_mut().enable();
                        if self.inner.subscriber_count() == expected {
                            return;
                        }
                        notified.await;
                    }
                })
                .await
            })
            .unwrap_or_else(|_| panic!("timed out waiting for {what}"));
        }

        fn wait_live_watcher(&self, what: &str) {
            vibevalley_kit::rt::block_on(async {
                vibevalley_kit::task::timeout(Duration::from_secs(3), async {
                    loop {
                        let notified = self.on_live.notified();
                        tokio::pin!(notified);
                        notified.as_mut().enable();
                        if self.inner.live_watchers() == 1 {
                            return;
                        }
                        notified.await;
                    }
                })
                .await
            })
            .unwrap_or_else(|_| panic!("timed out waiting for {what}"));
        }
    }

    impl Server for SignaledFake {
        fn call_with_raw(self: Arc<Self>, ctx: CallerContext, op: String, payload: Value) -> crate::gateway::api::BoxFuture<'static, Envelope> {
            self.inner.clone().call_with_raw(ctx, op, payload)
        }
        fn slice_snapshot_json(&self, slice: SliceKind) -> Arc<str> {
            self.inner.slice_snapshot_json(slice)
        }
        fn subscribe_slice(&self, slice: SliceKind) -> Option<SliceSubscription> {
            self.inner.subscribe_slice(slice)
        }
        fn live(&self) -> tokio::sync::mpsc::Receiver<vibevalley_protocol::LiveEvent> {
            let rx = self.inner.live();
            self.on_live.notify_waiters();
            rx
        }
        fn subscribe_live(&self) -> Option<broadcast::Receiver<vibevalley_protocol::LiveEvent>> {
            let rx = self.inner.subscribe_live();
            self.on_live.notify_waiters();
            rx
        }
        fn subscribe_with_raw(
            self: Arc<Self>,
            ctx: CallerContext,
            name: String,
            payload: Value,
        ) -> crate::gateway::api::BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>> {
            Box::pin(async move {
                let res = self.inner.clone().subscribe_with_raw(ctx, name, payload).await;
                self.on_subscribe.notify_waiters();
                res
            })
        }
        fn unsubscribe(&self, id: u64) {
            self.inner.unsubscribe(id);
            self.on_subscribe.notify_waiters();
        }
    }

    fn wait_task_cleanup(what: &str, mut f: impl FnMut() -> bool) {
        vibevalley_kit::rt::block_on(async {
            vibevalley_kit::task::timeout(Duration::from_secs(3), async {
                let mut yields = 0usize;
                while !f() {
                    if yields < 64 {
                        yields += 1;
                        tokio::task::yield_now().await;
                    } else {
                        vibevalley_kit::task::sleep(Duration::from_millis(1)).await;
                    }
                }
            })
            .await
        })
        .unwrap_or_else(|_| panic!("timed out waiting for {what}"));
    }

    fn test_identity(id: &str) -> ClientIdentity {
        ClientIdentity {
            id: id.into(),
            kind: ClientKind::GpuiWorkbench,
            label: format!("test-{id}"),
        }
    }

    fn setup() -> (Arc<SignaledFake>, Bridge, Arc<Recorder>, Client) {
        let fake = SignaledFake::new();
        let hub = Bridge::new(fake.clone(), 2);
        let rec = Arc::new(Recorder::default());
        let client = hub.attach(test_identity("c1"), rec.clone());
        (fake, hub, rec, client)
    }

    #[test]
    fn calls_reply_by_id_and_forward_client_identity() {
        let (fake, _hub, rec, client) = setup();
        client.call("1", "health".into(), Value::Null);
        client.call("2", "no.such.op".into(), json!({}));
        rec.wait_for("replies", |r| r.named("reply:1").len() == 1 && r.named("reply:2").len() == 1);
        assert_eq!(rec.named("reply:1")[0]["bizCode"], 0);
        assert_eq!(rec.named("reply:2")[0]["bizCode"], 100005);
        assert_eq!(fake.inner.calls().len(), 2);
        assert_eq!(fake.inner.last_client().as_ref().map(|c| c.id.as_str()), Some("c1"));
    }

    #[test]
    fn slices_start_with_current_snapshot_follow_ack_and_reject_legacy_state_topic() {
        let (fake, hub, rec, client) = setup();
        assert!(client.watch("state").is_err(), "legacy state topic must be rejected");
        client.watch("slice:board").unwrap();
        client.watch("slice:board").unwrap();
        rec.wait_for("first board slice", |r| r.named("frame:slice:board").len() == 1);
        let snap = hub.clients_snapshot();
        assert_eq!(snap.len(), 1);
        assert_eq!(snap[0].identity.id, "c1");
        assert_eq!(snap[0].watches, vec!["slice:board"]);

        client.applied_slice("slice:board", 1);
        let mut next = empty_bundle(1);
        next.board.issues.push(Issue::new("i1", 1, "Added", 1));
        fake.inner.swap_bundle(next);
        rec.wait_for("second board slice", |r| r.named("frame:slice:board").len() >= 2);
        let frames = rec.named("frame:slice:board");
        assert_eq!(frames.last().unwrap()["data"]["issues"][0]["id"], "i1");
        assert_eq!(frames.last().unwrap()["data"]["seq"], 1);
        client.unwatch("slice:board");
        wait_task_cleanup("watcher gone", || fake.inner.slice_watchers(SliceKind::Board) == 0);
    }

    #[test]
    fn live_events_each_arrive() {
        let (fake, _hub, rec, client) = setup();
        client.watch("live").unwrap();
        fake.wait_live_watcher("live watcher");
        for text in ["a", "b"] {
            let event: LiveEvent = serde_json::from_value(json!({ "type": "notice", "at": 1, "level": "info", "text": text })).unwrap();
            fake.inner.push_live(event);
        }
        rec.wait_for("two events", |r| r.named("frame:live").len() == 2);
        let live = rec.named("frame:live");
        assert_eq!(live[1]["data"]["text"], "b");
        assert_eq!(live[1]["data"]["type"], "notice");
        assert_eq!(live[1]["rev"], 2);
        assert!(client.watch("nope").is_err());
    }

    #[test]
    fn subscriptions_stream_end_and_stop() {
        let (fake, hub, rec, client) = setup();
        client.subscribe("s1", "channel.follow", json!({ "id": "c", "after": 0 }));
        client.subscribe("s2", "channel.follow", json!({ "id": "c", "after": 0 }));
        assert_eq!(client.subscription_count(), 2);
        assert_eq!(hub.clients_snapshot()[0].subscriptions, vec!["channel.follow", "channel.follow"]);
        fake.wait_subscribers("subscribers registered", 2);
        fake.inner.emit("channel.follow", json!({ "n": 1 }));
        rec.wait_for("events", |r| r.named("sub:s1").len() == 1 && r.named("sub:s2").len() == 1);
        assert_eq!(rec.named("sub:s1")[0], json!({ "event": { "n": 1 } }));
        client.unsubscribe("s2");
        fake.wait_subscribers("unsubscribed s2", 1);
        fake.inner.emit("channel.follow", json!({ "n": 2 }));
        fake.inner.end("channel.follow");
        rec.wait_for("end", |r| r.named("sub:s1").last() == Some(&json!({ "end": null })));
        assert_eq!(rec.named("sub:s1").len(), 3);
        assert_eq!(rec.named("sub:s2").len(), 1, "no end event after unsubscribe");
        wait_task_cleanup("bookkeeping", || client.subscription_count() == 0);
        client.subscribe("s3", "fake.refuse", json!({}));
        rec.wait_for("refusal", |r| r.named("sub:s3").len() == 1);
        assert_eq!(rec.named("sub:s3")[0]["end"]["bizCode"], 500001);
        wait_task_cleanup("refusal cleanup", || client.subscription_count() == 0);
    }

    #[test]
    fn dropping_the_client_unsubscribes_and_removes_from_snapshot() {
        let (fake, hub, _rec, client) = setup();
        client.subscribe("s", "x", json!({}));
        fake.wait_subscribers("subscriber registered", 1);
        assert_eq!(hub.clients_snapshot().len(), 1);
        drop(client);
        wait_task_cleanup("drop unsubscribes", || fake.inner.subscriber_count() == 0);
        assert!(hub.clients_snapshot().is_empty());
    }

    #[test]
    fn pump_live_broadcast_recovers_after_lag() {
        vibevalley_kit::rt::block_on(async {
            let (tx, rx) = broadcast::channel::<LiveEvent>(2);
            for (at, text) in [(1, "drop-1"), (2, "drop-2"), (3, "keep-1"), (4, "keep-2")] {
                let ev: LiveEvent = serde_json::from_value(json!({ "type": "notice", "at": at, "level": "info", "text": text })).unwrap();
                let _ = tx.send(ev);
            }
            let rec = Arc::new(Recorder::default());
            let cancel = CancellationToken::new();
            let task = vibevalley_kit::task::spawn(pump_live_broadcast(rx, rec.clone(), cancel.clone()));

            vibevalley_kit::task::timeout(Duration::from_secs(2), async {
                loop {
                    if rec.named("frame:live").len() >= 2 {
                        break;
                    }
                    tokio::task::yield_now().await;
                }
            })
            .await
            .expect("pump_live_broadcast should recover after broadcast lag");

            let live = rec.named("frame:live");
            assert_eq!(live[0]["data"]["text"], "keep-1");
            assert_eq!(live[1]["data"]["text"], "keep-2");
            cancel.cancel();
            let _ = task.await;
        });
    }

    #[test]
    fn pump_slice_subscription_skips_malformed_json_without_emitting_null() {
        vibevalley_kit::rt::block_on(async {
            let feed = crate::context::StateFeed::new();
            feed.feed(SliceKind::Board).publish(1, "{not valid json");
            let sub = feed.subscribe(SliceKind::Board);
            let receipt = Arc::new(SliceReceipt {
                pending: AtomicU64::new(0),
                ack: Notify::new(),
            });
            let revisions = Arc::new(AtomicU64::new(0));
            let rec = Arc::new(Recorder::default());
            let cancel = CancellationToken::new();
            let fake = SignaledFake::new();
            let parsed_slices = Arc::new(SliceValueSlots::default());
            let pump = SlicePump {
                server: fake,
                kind: SliceKind::Board,
                parsed_slices,
                receipt: receipt.clone(),
                revisions,
                outlet: rec.clone(),
                event_name: "frame:slice:board".into(),
            };
            let task = vibevalley_kit::task::spawn(pump_slice_subscription(pump, sub, cancel.clone()));

            vibevalley_kit::task::sleep(Duration::from_millis(20)).await;
            assert!(rec.named("frame:slice:board").is_empty(), "malformed JSON must not emit null frame");

            feed.feed(SliceKind::Board).publish(2, r#"{"seq":2,"issues":[]}"#);
            vibevalley_kit::task::timeout(Duration::from_secs(2), async {
                while rec.named("frame:slice:board").is_empty() {
                    tokio::task::yield_now().await;
                }
            })
            .await
            .expect("valid subsequent frame must be delivered after skipping malformed JSON");
            let frames = rec.named("frame:slice:board");
            assert_eq!(frames.len(), 1);
            assert_eq!(frames[0]["data"]["seq"], 2);
            cancel.cancel();
            let _ = task.await;
        });
    }

    #[test]
    fn slice_value_slots_cache_by_arc_ptr_and_keep_two_slots_per_slice() {
        let slots = SliceValueSlots::default();
        let burst: Arc<str> = Arc::from(r#"{"seq":1,"effects":[{"kind":"coin"}]}"#);
        let clean: Arc<str> = Arc::from(r#"{"seq":1,"effects":[]}"#);
        let next: Arc<str> = Arc::from(r#"{"seq":2,"effects":[]}"#);

        let v_burst_1 = slots.parse(SliceKind::Farm, &burst).unwrap();
        let v_burst_2 = slots.parse(SliceKind::Farm, &burst).unwrap();
        assert!(Arc::ptr_eq(&v_burst_1, &v_burst_2));

        let v_clean_1 = slots.parse(SliceKind::Farm, &clean).unwrap();
        let v_burst_3 = slots.parse(SliceKind::Farm, &burst).unwrap();
        let v_clean_2 = slots.parse(SliceKind::Farm, &clean).unwrap();
        assert!(Arc::ptr_eq(&v_burst_1, &v_burst_3), "both burst and clean stay cached");
        assert!(Arc::ptr_eq(&v_clean_1, &v_clean_2));

        let v_next = slots.parse(SliceKind::Farm, &next).unwrap();
        assert_eq!(v_next["seq"], 2);
        let v_clean_3 = slots.parse(SliceKind::Farm, &clean).unwrap();
        assert!(Arc::ptr_eq(&v_clean_1, &v_clean_3), "most recent previous slot stays resident");
    }

    #[test]
    fn bridge_client_call_assigns_non_empty_ulid_trace_id() {
        struct TraceCaptureServer {
            traces: vibevalley_kit::sync::Mutex<Vec<String>>,
        }
        impl Server for TraceCaptureServer {
            fn call_with_raw(self: Arc<Self>, ctx: CallerContext, _op: String, _payload: Value) -> crate::gateway::api::BoxFuture<'static, Envelope> {
                self.traces.lock().push(ctx.trace_id.clone());
                Box::pin(async move { Envelope::ok(json!({ "ok": true })).with_trace_id(ctx.trace_id) })
            }
            fn slice_snapshot_json(&self, _: SliceKind) -> Arc<str> {
                Arc::from("{}")
            }
            fn live(&self) -> tokio::sync::mpsc::Receiver<LiveEvent> {
                tokio::sync::mpsc::channel(1).1
            }
            fn subscribe_with_raw(
                self: Arc<Self>,
                _ctx: CallerContext,
                _name: String,
                _payload: Value,
            ) -> crate::gateway::api::BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>> {
                Box::pin(async { Err(refusal(BizCode::RouteNotFound, "unused")) })
            }
            fn unsubscribe(&self, _: u64) {}
        }

        let server = Arc::new(TraceCaptureServer {
            traces: vibevalley_kit::sync::Mutex::new(Vec::new()),
        });
        let bridge = Bridge::new(server.clone(), 2);
        let rec = Arc::new(Recorder::default());
        let client = bridge.attach(test_identity("trace-view"), rec.clone());
        client.call("1", "server.health.get".into(), json!({}));
        let deadline = std::time::Instant::now() + Duration::from_secs(2);
        while rec.named("reply:1").is_empty() {
            assert!(std::time::Instant::now() < deadline, "timed out waiting for bridge reply");
            vibevalley_kit::rt::block_on(async { vibevalley_kit::task::sleep(Duration::from_millis(5)).await });
        }
        let traces = server.traces.lock().clone();
        assert_eq!(traces.len(), 1);
        assert!(vibevalley_protocol::is_valid_trace_id(&traces[0]), "got {}", traces[0]);
        let replies = rec.named("reply:1");
        assert_eq!(replies[0]["traceId"].as_str(), Some(traces[0].as_str()));
    }
}

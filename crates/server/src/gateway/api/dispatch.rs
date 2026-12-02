use std::sync::Arc;

use serde_json::Value;

use super::media;
use crate::context::api::*;
use crate::log::SharedInvokeObserver;

/// In-process JSON-RPC bridge dispatch operations implemented by `gateway::bridge::Bridge`.
pub trait BridgeRpc: Send + Sync + 'static {
    fn call_with(&self, ctx: CallerContext, op: String, payload: Value, reply: impl FnOnce(Envelope) + Send + 'static);
    fn call(&self, op: String, payload: Value, reply: impl FnOnce(Envelope) + Send + 'static);
}

/// Per-view JSON-RPC & subscription dispatch implemented by `gateway::bridge::Client`.
pub trait ClientRpc: Send + Sync {
    fn call(&self, id: &str, op: String, payload: Value);
    fn subscribe(&self, id: &str, name: &str, payload: Value);
}

/// What the server provides to views and transports (async-first).
///
/// External callers use [`ServerExt`] (which enforces [`vibevalley_kit::rt::on_runtime`]
/// once at the boundary, provides generic [`ServerExt::subscribe_typed`], and exposes
/// [`GatewayPorts`] convenience accessors).
pub trait Server: Send + Sync + 'static {
    /// Raw asynchronous endpoint invocation carrying caller identity, principal, and trace id.
    fn call_with_raw(self: Arc<Self>, ctx: CallerContext, op: String, payload: Value) -> BoxFuture<'static, Envelope>;
    /// Cached pre-encoded UTF-8 JSON snapshot for one domain slice (O(1) non-blocking read).
    fn slice_snapshot_json(&self, slice: SliceKind) -> Arc<str>;
    /// Raw asynchronous pre-encoded UTF-8 JSON snapshot for one domain slice.
    fn slice_snapshot_json_raw(self: Arc<Self>, slice: SliceKind) -> BoxFuture<'static, Arc<str>> {
        Box::pin(async move { self.slice_snapshot_json(slice) })
    }
    /// Optional asynchronous readiness hook for proxies that finish startup
    /// off-thread (such as desktop `LateServer`). Returning `None` indicates
    /// the server is immediately ready for [`Self::subscribe_slice`] and
    /// [`Self::subscribe_live`].
    fn ready_async(&self) -> Option<std::pin::Pin<Box<dyn std::future::Future<Output = ()> + Send>>> {
        None
    }
    /// Direct `tokio::sync::watch` subscription for a domain slice when backed
    /// by [`crate::context::SliceFeed`], avoiding blocking threads on SSE and bridge pumps.
    fn subscribe_slice(&self, _slice: SliceKind) -> Option<crate::context::SliceSubscription> {
        None
    }
    /// Raw asynchronous `tokio::sync::watch` subscription for a domain slice.
    fn subscribe_slice_raw(self: Arc<Self>, slice: SliceKind) -> BoxFuture<'static, Option<crate::context::SliceSubscription>> {
        Box::pin(async move { self.subscribe_slice(slice) })
    }
    /// Type-erased `watch::Receiver<Arc<T>>` hook for in-process zero-JSON feeds.
    /// Callers use [`ServerExt::subscribe_typed`].
    fn subscribe_typed_raw(&self, _slice: SliceKind) -> Option<Box<dyn std::any::Any + Send + Sync>> {
        None
    }
    /// Current fault-injection gate, if attached.
    fn fault_gate(&self) -> Option<SharedFaultGate> {
        None
    }
    /// `LiveEvent`s from now on; a new bounded receiver per call.
    fn live(&self) -> tokio::sync::mpsc::Receiver<LiveEvent>;
    /// Broadcast subscription for `LiveEvent`s when backed by a broadcast ring
    /// buffer, allowing SSE and bridge consumers to stream directly.
    fn subscribe_live(&self) -> Option<tokio::sync::broadcast::Receiver<LiveEvent>> {
        None
    }
    /// Raw asynchronous subscription invocation carrying caller identity and principal for `can` RBAC enforcement.
    #[allow(clippy::result_large_err, reason = "the approved contract returns the refusal envelope itself")]
    fn subscribe_with_raw(
        self: Arc<Self>,
        ctx: CallerContext,
        name: String,
        payload: Value,
    ) -> BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>>;
    fn unsubscribe(&self, id: u64);
    /// Non-RPC stream and protocol ports (`mcp`, `remote`, `machine`, `media_input`, `voice`, `speech`).
    fn ports(&self) -> GatewayPorts {
        GatewayPorts::default()
    }
    /// Optional host shell debug bridge attached by the desktop app.
    fn host_debug(&self) -> Option<SharedHostDebug> {
        None
    }
}

/// Blanket extension trait over [`Server`] providing runtime-safe async entry points,
/// generic typed slice subscriptions, and [`GatewayPorts`] convenience accessors.
pub trait ServerExt: Server {
    /// Asynchronous endpoint invocation on the shared Tokio runtime.
    fn call_with_async(self: Arc<Self>, ctx: CallerContext, op: String, payload: Value) -> BoxFuture<'static, Envelope> {
        Box::pin(vibevalley_kit::rt::on_runtime(async move { self.call_with_raw(ctx, op, payload).await }))
    }

    /// Asynchronous pre-encoded UTF-8 JSON snapshot for one domain slice on the shared Tokio runtime.
    fn slice_snapshot_json_async(self: Arc<Self>, slice: SliceKind) -> BoxFuture<'static, Arc<str>> {
        Box::pin(vibevalley_kit::rt::on_runtime(async move { self.slice_snapshot_json_raw(slice).await }))
    }

    /// Asynchronous `tokio::sync::watch` subscription for a domain slice on the shared Tokio runtime.
    fn subscribe_slice_async(self: Arc<Self>, slice: SliceKind) -> BoxFuture<'static, Option<crate::context::SliceSubscription>> {
        Box::pin(vibevalley_kit::rt::on_runtime(async move { self.subscribe_slice_raw(slice).await }))
    }

    /// Asynchronous subscription invocation on the shared Tokio runtime.
    #[allow(clippy::result_large_err, reason = "the approved contract returns the refusal envelope itself")]
    fn subscribe_with_async(
        self: Arc<Self>,
        ctx: CallerContext,
        name: String,
        payload: Value,
    ) -> BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>> {
        Box::pin(vibevalley_kit::rt::on_runtime(async move { self.subscribe_with_raw(ctx, name, payload).await }))
    }

    /// Typed `watch::Receiver<Arc<T>>` for in-process Rust consumers. Uses the
    /// server's zero-JSON feed when available, otherwise decodes JSON frames once
    /// at this boundary. `None` until ready.
    fn subscribe_typed<T: crate::context::TypedSlice>(&self) -> Option<tokio::sync::watch::Receiver<Arc<T>>> {
        if let Some(boxed) = self.subscribe_typed_raw(T::KIND)
            && let Ok(rx) = boxed.downcast::<tokio::sync::watch::Receiver<Arc<T>>>()
        {
            return Some(*rx);
        }
        self.subscribe_slice(T::KIND).and_then(typed_from_json::<T>)
    }

    /// Convenience accessor delegating to [`Server::ports`].
    fn media_inputs(&self) -> Option<media::SharedMediaInputs> {
        self.ports().media_input
    }
    /// Convenience accessor delegating to [`Server::ports`].
    fn speech_streams(&self) -> Option<media::SharedSpeechStreams> {
        self.ports().speech
    }
    /// Convenience accessor delegating to [`Server::ports`].
    fn mcp(&self) -> Option<SharedMcp> {
        self.ports().mcp
    }
    /// Convenience accessor delegating to [`Server::ports`].
    fn voice(&self) -> Option<SharedLiveVoice> {
        self.ports().voice
    }
    /// Convenience accessor delegating to [`Server::ports`].
    fn remote_auth(&self) -> Option<SharedRemoteAuth> {
        self.ports().remote
    }
    /// Convenience accessor delegating to [`Server::ports`].
    fn machine_bus(&self) -> Option<SharedMachineBus> {
        self.ports().machine
    }
}

impl<S: Server + ?Sized> ServerExt for S {}

/// Adapts a pre-encoded JSON slice subscription into a typed watch receiver for
/// servers without an in-process typed feed. Each frame is decoded once here;
/// the pump stops (releasing its JSON watcher) once every typed receiver drops.
fn typed_from_json<T>(mut sub: crate::context::SliceSubscription) -> Option<tokio::sync::watch::Receiver<Arc<T>>>
where
    T: serde::de::DeserializeOwned + Send + Sync + 'static,
{
    let initial = serde_json::from_str::<T>(&sub.borrow_and_update(true).json).ok()?;
    let (tx, rx) = tokio::sync::watch::channel(Arc::new(initial));
    vibevalley_kit::rt::current_or_global_handle().spawn(async move {
        loop {
            tokio::select! {
                biased;
                () = tx.closed() => break,
                alive = sub.changed() => {
                    if !alive {
                        break;
                    }
                    let frame = sub.borrow_and_update(false);
                    match serde_json::from_str::<T>(&frame.json) {
                        Ok(value) => {
                            tx.send_replace(Arc::new(value));
                        }
                        Err(err) => tracing::warn!(topic = sub.topic(), error = %err, "typed slice decode failed; keeping previous value"),
                    }
                }
            }
        }
    });
    Some(rx)
}

fn decode_sub<S: vibevalley_protocol::Subscription>(p: Value) -> Result<S::Payload, ApiError> {
    super::rpc::decode(p)
}

fn decode_subscription(id: vibevalley_protocol::SubscriptionId, p: Value) -> Result<DomainSubscription, ApiError> {
    use vibevalley_protocol::{SubscriptionId as S, subscriptions as sub};
    Ok(match id {
        S::ChannelFollow => DomainSubscription::ChannelFollow(decode_sub::<sub::ChannelFollow>(p)?),
        S::ChannelReports => DomainSubscription::ChannelReports(decode_sub::<sub::ChannelReports>(p)?),
        S::NoteFollow => DomainSubscription::NoteFollow(decode_sub::<sub::NoteFollow>(p)?),
        S::NoteSuggestionFollow => DomainSubscription::NoteSuggestionFollow(decode_sub::<sub::NoteSuggestionFollow>(p)?),
        S::NotePresenceFollow => DomainSubscription::NotePresenceFollow(decode_sub::<sub::NotePresenceFollow>(p)?),
        S::SessionWatch => DomainSubscription::SessionWatch(decode_sub::<sub::SessionWatch>(p)?),
        S::IssueWatch => DomainSubscription::IssueWatch(decode_sub::<sub::IssueWatch>(p)?),
    })
}

#[allow(clippy::result_large_err)]
pub(crate) async fn open_subscription_channel<F, Fut>(
    gw: &GatewayMeta,
    ctx: &CallerContext,
    name: &str,
    payload: Value,
    open_domain: F,
) -> Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>
where
    F: FnOnce(DomainSubscription, crate::context::Sink) -> Fut,
    Fut: std::future::Future<Output = Result<(), ApiError>>,
{
    use std::sync::atomic::Ordering;
    let Some(sub_id) = vibevalley_protocol::SubscriptionId::from_name(name) else {
        return Err(refusal(BizCode::RouteNotFound, format!("no subscription {name}")));
    };
    let spec = sub_id.spec();
    if ctx.caller != Caller::User && !spec.can.contains(&ctx.caller) {
        return Err(refusal(BizCode::Forbidden, format!("{name} is not for the {:?}", ctx.caller)));
    }
    if !ctx.has_remote_client_scope() {
        return Err(refusal(BizCode::Forbidden, format!("remote scope does not permit subscription {name}")));
    }
    let p = if payload.is_null() { Value::Object(Default::default()) } else { payload };
    let domain_sub = decode_subscription(sub_id, p).map_err(|e| Envelope::failure(&e))?;
    let stop = vibevalley_kit::sync::CancellationToken::new();
    let id = gw.subs.next_id.fetch_add(1, Ordering::Relaxed);
    let (sink, rx) = crate::context::Sink::with_default_capacity(stop.clone());
    if let Err(err) = open_domain(domain_sub, sink).await {
        return Err(Envelope::failure(&err));
    }
    let mut active = gw.subs.active.lock();
    active.insert(id, stop);
    gw.subs.count.store(active.len(), Ordering::Release);
    Ok((id, rx))
}

pub(crate) async fn flush_and_snapshot_json(ctx: Arc<crate::context::Context>, slice: SliceKind) -> Arc<str> {
    if ctx.feed.feed(slice).seq() < ctx.feed.dirty_seq(slice) {
        ctx.feed.flush().await;
    }
    ctx.feed.snapshot_json(slice)
}

pub(crate) async fn flush_and_subscribe_slice(ctx: Arc<crate::context::Context>, slice: SliceKind) -> Option<crate::context::SliceSubscription> {
    if ctx.feed.feed(slice).seq() < ctx.feed.dirty_seq(slice) {
        ctx.feed.flush().await;
    }
    Some(ctx.feed.subscribe(slice))
}

#[derive(Default)]
pub(crate) struct SubscriptionRegistry {
    pub(crate) active: vibevalley_kit::sync::Mutex<std::collections::HashMap<u64, vibevalley_kit::sync::CancellationToken>>,
    pub(crate) next_id: std::sync::atomic::AtomicU64,
    pub(crate) count: Arc<std::sync::atomic::AtomicUsize>,
}

impl SubscriptionRegistry {
    pub(crate) fn with_counter(count: Arc<std::sync::atomic::AtomicUsize>) -> Self {
        Self {
            active: vibevalley_kit::sync::Mutex::new(std::collections::HashMap::new()),
            next_id: std::sync::atomic::AtomicU64::new(1),
            count,
        }
    }
    pub(crate) fn len(&self) -> u32 {
        self.active.lock().len() as u32
    }
    pub(crate) fn close_all(&self) {
        let a = std::mem::take(&mut *self.active.lock());
        self.count.store(0, std::sync::atomic::Ordering::Release);
        for token in a.into_values() {
            token.cancel();
        }
    }
    pub(crate) fn remove(&self, id: u64) {
        let mut a = self.active.lock();
        let removed = a.remove(&id);
        self.count.store(a.len(), std::sync::atomic::Ordering::Release);
        drop(a);
        if let Some(token) = removed {
            token.cancel();
        }
    }
}

pub(crate) struct GatewayMeta {
    pub(crate) ports: GatewayPorts,
    pub(crate) observer: Option<SharedInvokeObserver>,
    pub(crate) fault_gate: Option<SharedFaultGate>,
    pub(crate) host_debug: Option<SharedHostDebug>,
    pub(crate) subs: SubscriptionRegistry,
    pub(crate) kernel: vibevalley_kit::web::Pipeline<GatewayMeta, super::rpc::RpcCall, Envelope>,
}

impl GatewayMeta {
    pub(crate) fn new(
        ports: GatewayPorts,
        observer: Option<SharedInvokeObserver>,
        fault_gate: Option<SharedFaultGate>,
        host_debug: Option<SharedHostDebug>,
        active_subscriptions: Arc<std::sync::atomic::AtomicUsize>,
    ) -> Self {
        Self {
            ports,
            observer,
            fault_gate,
            host_debug,
            subs: SubscriptionRegistry::with_counter(active_subscriptions),
            kernel: super::rpc::rpc_pipeline(),
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::AtomicUsize;

    use super::*;

    #[tokio::test]
    async fn open_subscription_channel_resolves_exhaustive_subscription_id() {
        let gw = GatewayMeta::new(GatewayPorts::default(), None, None, None, Arc::new(AtomicUsize::new(0)));
        let ctx = CallerContext::from_caller(Caller::User);

        let missing = open_subscription_channel(&gw, &ctx, "unknown.sub", Value::Null, |_, _| async { Ok(()) })
            .await
            .expect_err("unknown subscription must return RouteNotFound");
        assert_eq!(missing.biz_code, BizCode::RouteNotFound.code());

        let (id, _rx) = open_subscription_channel(&gw, &ctx, "channel.reports", Value::Null, |sub, _sink| async move {
            assert!(matches!(sub, DomainSubscription::ChannelReports(_)));
            Ok(())
        })
        .await
        .expect("channel.reports should open");
        assert_eq!(gw.subs.len(), 1);
        gw.subs.remove(id);
        assert_eq!(gw.subs.len(), 0);
    }
}

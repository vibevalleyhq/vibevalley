//! Declarative 4-stage RPC middleware kernel (`Pipeline<GatewayMeta, RpcCall, Envelope>`)
//! and generic typed endpoint handler runners (`handle`, `handle_void`, `handle_sync`).

use std::future::Future;

use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::Value;
use tracing::Instrument as _;
use vibevalley_kit::web::{BoxFuture, Middleware, Next, Pipeline};
use vibevalley_protocol::{ApiError, BizCode, Caller, Endpoint, EndpointId, Envelope, NativeEndpointId, Op, native_ops};

use super::dispatch::GatewayMeta;
use crate::context::api::{CallerContext, CallerPrincipal, NativeEndpointInput, refusal};

/// Resolved target endpoint attached by [`AuthorizeCan`] before invoking the terminal handler.
#[derive(Debug, Clone, Copy)]
pub(crate) enum ResolvedEndpoint {
    Standard(EndpointId),
    Native(NativeEndpointId),
}

impl ResolvedEndpoint {
    pub(crate) fn spec(self) -> &'static Endpoint {
        match self {
            Self::Standard(id) => id.spec(),
            Self::Native(id) => id.spec(),
        }
    }
}

/// Request object flowing through the 4-stage RPC [`Pipeline`].
pub(crate) struct RpcCall {
    pub(crate) ctx: CallerContext,
    pub(crate) op: String,
    pub(crate) payload: Value,
    pub(crate) resolved: Option<ResolvedEndpoint>,
}

impl RpcCall {
    pub(crate) fn new(ctx: CallerContext, op: impl Into<String>, payload: Value) -> Self {
        Self {
            ctx,
            op: op.into(),
            payload,
            resolved: None,
        }
    }
}

/// Stage 1: normalizes `trace_id`, binds the request tracing span and task-local trace id,
/// echoes `trace_id` on the response envelope, and records RPC log + global metrics.
pub(crate) struct TraceAndMetrics;

impl Middleware<GatewayMeta, RpcCall, Envelope> for TraceAndMetrics {
    fn handle<'a>(&'a self, state: &'a GatewayMeta, mut req: RpcCall, next: Next<'a, GatewayMeta, RpcCall, Envelope>) -> BoxFuture<'a, Envelope> {
        Box::pin(async move {
            if req.ctx.trace_id.trim().is_empty() || req.ctx.trace_id == "0" {
                req.ctx.trace_id = vibevalley_protocol::new_trace_id();
            }
            let trace_id = req.ctx.trace_id.clone();
            let op = req.op.clone();
            let started = std::time::Instant::now();
            let envelope = vibevalley_kit::trace::with_trace_id(trace_id.clone(), next.run(state, req).instrument(crate::log::request_span(&op, &trace_id)))
                .await
                .with_trace_id(trace_id.clone());
            let elapsed_us = started.elapsed().as_micros().min(u64::MAX as u128) as u64;
            crate::log::record_call(&op, &trace_id, envelope.biz_code, elapsed_us);
            vibevalley_kit::trace::global_metrics().record_rpc(elapsed_us, envelope.biz_code != 0);
            envelope
        })
    }
}

/// Stage 2: notifies the attached [`crate::log::InvokeObserver`] around non-`debug.*` calls.
pub(crate) struct InvokeObserve;

impl Middleware<GatewayMeta, RpcCall, Envelope> for InvokeObserve {
    fn handle<'a>(&'a self, state: &'a GatewayMeta, req: RpcCall, next: Next<'a, GatewayMeta, RpcCall, Envelope>) -> BoxFuture<'a, Envelope> {
        Box::pin(async move {
            let observer = (!req.op.starts_with("debug.")).then_some(state.observer.as_ref()).flatten();
            let Some(obs) = observer else {
                return next.run(state, req).await;
            };
            let ctx = req.ctx.clone();
            let op = req.op.clone();
            obs.on_call_start(&ctx, &op, &req.payload);
            let started = std::time::Instant::now();
            let envelope = next.run(state, req).await;
            let duration_us = started.elapsed().as_micros().min(u64::MAX as u128) as u64;
            obs.on_call_end(&ctx, &op, envelope.biz_code, duration_us);
            envelope
        })
    }
}

/// Stage 3: injects configured [`crate::context::api::SharedFaultGate`] latency for non-`debug.*` calls.
pub(crate) struct FaultInject;

impl Middleware<GatewayMeta, RpcCall, Envelope> for FaultInject {
    fn handle<'a>(&'a self, state: &'a GatewayMeta, req: RpcCall, next: Next<'a, GatewayMeta, RpcCall, Envelope>) -> BoxFuture<'a, Envelope> {
        Box::pin(async move {
            if !req.op.starts_with("debug.")
                && let Some(gate) = state.fault_gate.as_ref()
            {
                let delay = gate.delay_ms(&req.op);
                if delay > 0 {
                    vibevalley_kit::task::sleep(std::time::Duration::from_millis(delay)).await;
                }
            }
            next.run(state, req).await
        })
    }
}

/// Stage 4: resolves `EndpointId` / `NativeEndpointId`, enforces `can` RBAC and remote scope,
/// and normalizes the JSON payload before handing off to the typed router.
pub(crate) struct AuthorizeCan;

impl Middleware<GatewayMeta, RpcCall, Envelope> for AuthorizeCan {
    fn handle<'a>(&'a self, state: &'a GatewayMeta, mut req: RpcCall, next: Next<'a, GatewayMeta, RpcCall, Envelope>) -> BoxFuture<'a, Envelope> {
        Box::pin(async move {
            let resolved = if let Some(id) = EndpointId::from_op(&req.op) {
                ResolvedEndpoint::Standard(id)
            } else if let Some(id) = NativeEndpointId::from_op(&req.op) {
                ResolvedEndpoint::Native(id)
            } else {
                return refusal(BizCode::RouteNotFound, format!("no endpoint {}", req.op));
            };
            let spec = resolved.spec();
            if let Some(denied) = check_can(&req.ctx, &req.op, spec) {
                return denied;
            }
            req.payload = normalize_payload(spec, req.payload);
            req.resolved = Some(resolved);
            next.run(state, req).await
        })
    }
}

/// Builds the shared 4-stage RPC kernel pipeline used by HTTP, Bridge, and Remote transports.
pub(crate) fn rpc_pipeline() -> Pipeline<GatewayMeta, RpcCall, Envelope> {
    Pipeline::new().pipe(TraceAndMetrics).pipe(InvokeObserve).pipe(FaultInject).pipe(AuthorizeCan)
}

/// Runs an RPC call through the shared 4-stage [`Pipeline`] and dispatches the resolved
/// standard or native endpoint to the caller-provided handlers.
pub(crate) async fn run_rpc<T: Sync + ?Sized, FE, FN>(
    target: &T,
    gw: &GatewayMeta,
    ctx: CallerContext,
    op: String,
    payload: Value,
    dispatch_ep: FE,
    dispatch_native: FN,
) -> Envelope
where
    FE: for<'a> FnOnce(&'a T, &'a CallerContext, EndpointId, Value) -> BoxFuture<'a, Result<Value, ApiError>> + Send,
    FN: for<'a> FnOnce(&'a T, NativeEndpointInput) -> BoxFuture<'a, Result<crate::context::api::NativeEndpointOutput, ApiError>> + Send,
{
    gw.kernel
        .run(gw, RpcCall::new(ctx, op, payload), |req| async move {
            let Some(resolved) = req.resolved else {
                return refusal(BizCode::RouteNotFound, format!("no endpoint {}", req.op));
            };
            let outcome = match resolved {
                ResolvedEndpoint::Standard(id) => dispatch_ep(target, &req.ctx, id, req.payload).await,
                ResolvedEndpoint::Native(id) => match decode_native_input(id, req.payload) {
                    Ok(input) => dispatch_native(target, input).await.and_then(ok_json),
                    Err(e) => Err(e),
                },
            };
            finish_outcome(resolved.spec(), outcome)
        })
        .await
}

/// Enforces remote device `scope` for `Caller::Remote` requests (fail-closed).
///
/// - `RemotePairing` (unauthenticated pairing handshake) may call only `remote.pair.exchange`.
/// - `SCOPE_REMOTE_MACHINE` (`"remote:runtime"`) may call only `remote.whoami`, `remote.device.rotate`,
///   and `server.health.get` (in addition to `/api/v1/machine/ws` gated separately by `MachineAuth`).
/// - `SCOPE_REMOTE_CLIENT` (`"remote:default"`) may call any endpoint whose `can` includes `Caller::Remote`.
/// - Any empty, unknown, or mismatched principal/scope is rejected with `403 Forbidden`.
pub(crate) fn check_remote_scope(ctx: &CallerContext, op: &str) -> Option<Envelope> {
    if ctx.caller != Caller::Remote {
        return None;
    }
    match &ctx.principal {
        CallerPrincipal::RemotePairing => {
            if op == "remote.pair.exchange" {
                None
            } else {
                Some(refusal(BizCode::Forbidden, format!("{op} requires an authenticated remote device")))
            }
        }
        CallerPrincipal::RemoteDevice { scope, .. } if scope == vibevalley_protocol::SCOPE_REMOTE_MACHINE => {
            if matches!(op, "remote.whoami" | "remote.device.rotate" | "server.health.get") {
                None
            } else {
                Some(refusal(BizCode::Forbidden, format!("remote scope `{scope}` does not permit {op}")))
            }
        }
        CallerPrincipal::RemoteDevice { scope, .. } if scope == vibevalley_protocol::SCOPE_REMOTE_CLIENT => None,
        CallerPrincipal::RemoteDevice { scope, .. } => Some(refusal(BizCode::Forbidden, format!("unknown remote scope `{scope}` for {op}"))),
        CallerPrincipal::LocalOwner | CallerPrincipal::LocalAnonymous | CallerPrincipal::Connector { .. } => {
            Some(refusal(BizCode::Forbidden, format!("invalid remote principal for {op}")))
        }
    }
}

pub(crate) fn check_can(ctx: &CallerContext, op: &str, spec: &Endpoint) -> Option<Envelope> {
    if matches!(ctx.principal, CallerPrincipal::LocalAnonymous) {
        if op == "server.health.get" {
            return None;
        }
        return Some(refusal(BizCode::Forbidden, format!("{op} requires a local authentication token")));
    }
    if ctx.caller != Caller::User && !spec.can.contains(&ctx.caller) {
        return Some(refusal(BizCode::Forbidden, format!("{op} is not for the {:?}", ctx.caller)));
    }
    check_remote_scope(ctx, op)
}

pub(crate) fn normalize_payload(spec: &Endpoint, payload: Value) -> Value {
    match (spec.input, payload) {
        (None, _) => Value::Null,
        (Some(_), Value::Null) => Value::Object(Default::default()),
        (Some(_), p) => p,
    }
}

pub(crate) fn finish_outcome(spec: &Endpoint, outcome: Result<Value, ApiError>) -> Envelope {
    match outcome {
        Ok(_) if spec.result.is_none() => Envelope::void(),
        Ok(data) => Envelope::ok(data),
        Err(err) => Envelope::failure(&err),
    }
}

pub fn ok_json<T: Serialize>(value: T) -> Result<Value, ApiError> {
    crate::context::ApiResultExt::map_internal(serde_json::to_value(value))
}

pub fn decode<T: DeserializeOwned>(payload: Value) -> Result<T, ApiError> {
    serde_path_to_error::deserialize(payload).map_err(|e| {
        let path = e.path().to_string();
        let problem = e.into_inner().to_string();
        let message = if path == "." || path.is_empty() {
            problem
        } else {
            format!("{path}: {problem}")
        };
        ApiError::new(BizCode::InvalidInput, message)
    })
}

/// Decodes `O::Input`, awaits the typed async handler, converts `E: Into<ApiError>`,
/// and encodes `O::Result` as JSON.
pub async fn handle<O, F, Fut, E>(payload: Value, f: F) -> Result<Value, ApiError>
where
    O: Op,
    F: FnOnce(O::Input) -> Fut,
    Fut: Future<Output = Result<O::Result, E>>,
    E: Into<ApiError>,
{
    let input: O::Input = decode(payload)?;
    let out: O::Result = f(input).await.map_err(Into::into)?;
    ok_json(out)
}

/// Decodes `O::Input`, awaits a void-contract async handler (discarding any unit/ignored
/// return value), converts `E: Into<ApiError>`, and returns `Value::Null`.
pub async fn handle_void<O, F, Fut, T, E>(payload: Value, f: F) -> Result<Value, ApiError>
where
    O: Op<Result = ()>,
    F: FnOnce(O::Input) -> Fut,
    Fut: Future<Output = Result<T, E>>,
    E: Into<ApiError>,
{
    let input: O::Input = decode(payload)?;
    let _ = f(input).await.map_err(Into::into)?;
    Ok(Value::Null)
}

/// Synchronous counterpart of [`handle`] for non-async typed handlers.
pub fn handle_sync<O, F, E>(payload: Value, f: F) -> Result<Value, ApiError>
where
    O: Op,
    F: FnOnce(O::Input) -> Result<O::Result, E>,
    E: Into<ApiError>,
{
    let input: O::Input = decode(payload)?;
    let out: O::Result = f(input).map_err(Into::into)?;
    ok_json(out)
}

/// Boxed dispatch wrapper around [`decode`] + [`ok_json`] that evaluates `f(input)` eagerly
/// so large `EndpointId` match tables keep an O(1) stack frame without moving closures.
pub(crate) fn handle_boxed<'a, O, F, Fut, E>(payload: Value, f: F) -> BoxFuture<'a, Result<Value, ApiError>>
where
    O: Op,
    F: FnOnce(O::Input) -> Fut,
    Fut: Future<Output = Result<O::Result, E>> + Send + 'a,
    E: Into<ApiError> + 'a,
{
    match decode::<O::Input>(payload) {
        Ok(input) => {
            let fut = f(input);
            Box::pin(async move { ok_json(fut.await.map_err(Into::into)?) })
        }
        Err(err) => Box::pin(std::future::ready(Err(err))),
    }
}

/// Boxed void-contract counterpart of [`handle_boxed`].
pub(crate) fn handle_void_boxed<'a, O, F, Fut, T, E>(payload: Value, f: F) -> BoxFuture<'a, Result<Value, ApiError>>
where
    O: Op<Result = ()>,
    F: FnOnce(O::Input) -> Fut,
    Fut: Future<Output = Result<T, E>> + Send + 'a,
    E: Into<ApiError> + 'a,
{
    match decode::<O::Input>(payload) {
        Ok(input) => {
            let fut = f(input);
            Box::pin(async move {
                let _ = fut.await.map_err(Into::into)?;
                Ok(Value::Null)
            })
        }
        Err(err) => Box::pin(std::future::ready(Err(err))),
    }
}

/// Boxed synchronous counterpart of [`handle_boxed`].
pub(crate) fn handle_sync_boxed<O, F, E>(payload: Value, f: F) -> BoxFuture<'static, Result<Value, ApiError>>
where
    O: Op,
    F: FnOnce(O::Input) -> Result<O::Result, E>,
    E: Into<ApiError>,
{
    Box::pin(std::future::ready(handle_sync::<O, F, E>(payload, f)))
}

/// Boxed immediate JSON result for no-input synchronous endpoints.
pub(crate) fn ok_boxed<T: Serialize>(value: T) -> BoxFuture<'static, Result<Value, ApiError>> {
    Box::pin(std::future::ready(ok_json(value)))
}

/// Boxed infallible async JSON result for no-input async endpoints.
pub(crate) fn ok_fut_boxed<'a, T: Serialize + 'a>(fut: impl Future<Output = T> + Send + 'a) -> BoxFuture<'a, Result<Value, ApiError>> {
    Box::pin(async move { ok_json(fut.await) })
}

/// Boxed fallible async JSON result for no-input async endpoints.
pub(crate) fn ok_try_boxed<'a, T: Serialize + 'a, E: Into<ApiError> + 'a>(
    fut: impl Future<Output = Result<T, E>> + Send + 'a,
) -> BoxFuture<'a, Result<Value, ApiError>> {
    Box::pin(async move { ok_json(fut.await.map_err(Into::into)?) })
}

pub(crate) fn decode_native_input(id: NativeEndpointId, p: Value) -> Result<NativeEndpointInput, ApiError> {
    Ok(match id {
        NativeEndpointId::AttachmentFile => {
            let r: <native_ops::AttachmentFile as Op>::Input = decode(p)?;
            NativeEndpointInput::Attachment(r.id)
        }
        NativeEndpointId::MediaInputFile => {
            let r: <native_ops::MediaInputFile as Op>::Input = decode(p)?;
            NativeEndpointInput::MediaInput(r.id)
        }
        NativeEndpointId::MediaInputUploadFile => {
            let r: <native_ops::MediaInputUploadFile as Op>::Input = decode(p)?;
            NativeEndpointInput::MediaInputUpload(r.id, std::path::PathBuf::from(r.path))
        }
    })
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::AtomicUsize;

    use vibevalley_protocol::{Caller, EndpointId, SCOPE_REMOTE_CLIENT, SCOPE_REMOTE_MACHINE, ops};

    use super::*;
    use crate::context::api::GatewayPorts;
    use crate::log::InvokeObserver;

    fn remote_ctx(principal: CallerPrincipal) -> CallerContext {
        CallerContext {
            caller: Caller::Remote,
            principal,
            client: None,
            trace_id: vibevalley_protocol::new_trace_id(),
        }
    }

    fn local_ctx() -> CallerContext {
        CallerContext {
            caller: Caller::User,
            principal: CallerPrincipal::LocalOwner,
            client: None,
            trace_id: String::new(),
        }
    }

    #[test]
    fn remote_scope_enforces_endpoint_allowlists_and_rejects_unknown_or_pairing() {
        let issue_list = EndpointId::IssueList.spec();
        let setting_update = EndpointId::SettingUpdate.spec();
        let whoami = EndpointId::RemoteWhoami.spec();
        let health = EndpointId::ServerHealthGet.spec();
        let pair_exchange = EndpointId::RemotePairExchange.spec();

        let client = remote_ctx(CallerPrincipal::RemoteDevice {
            device_id: "dev-1".into(),
            scope: SCOPE_REMOTE_CLIENT.into(),
        });
        assert!(check_can(&client, issue_list.op, issue_list).is_none());
        assert!(check_can(&client, whoami.op, whoami).is_none());
        assert_eq!(
            check_can(&client, setting_update.op, setting_update).unwrap().biz_code,
            BizCode::Forbidden.code()
        );

        let machine = remote_ctx(CallerPrincipal::RemoteDevice {
            device_id: "mach-1".into(),
            scope: SCOPE_REMOTE_MACHINE.into(),
        });
        assert!(check_can(&machine, whoami.op, whoami).is_none());
        assert!(check_can(&machine, health.op, health).is_none());
        assert_eq!(check_can(&machine, issue_list.op, issue_list).unwrap().biz_code, BizCode::Forbidden.code());
        assert_eq!(
            check_can(&machine, setting_update.op, setting_update).unwrap().biz_code,
            BizCode::Forbidden.code()
        );

        let pairing = remote_ctx(CallerPrincipal::RemotePairing);
        assert!(check_can(&pairing, pair_exchange.op, pair_exchange).is_none());
        assert_eq!(check_can(&pairing, issue_list.op, issue_list).unwrap().biz_code, BizCode::Forbidden.code());
        assert_eq!(check_can(&pairing, whoami.op, whoami).unwrap().biz_code, BizCode::Forbidden.code());

        let empty_scope = remote_ctx(CallerPrincipal::RemoteDevice {
            device_id: "bad-1".into(),
            scope: String::new(),
        });
        assert_eq!(check_can(&empty_scope, issue_list.op, issue_list).unwrap().biz_code, BizCode::Forbidden.code());

        let unknown_scope = remote_ctx(CallerPrincipal::RemoteDevice {
            device_id: "bad-2".into(),
            scope: "remote:admin".into(),
        });
        assert_eq!(
            check_can(&unknown_scope, issue_list.op, issue_list).unwrap().biz_code,
            BizCode::Forbidden.code()
        );
    }

    #[tokio::test]
    async fn rpc_warn_log_includes_trace_id_under_info_filter_and_envelope_echoes_trace_id() {
        use std::io::Write;
        use tracing::instrument::WithSubscriber as _;
        use tracing_subscriber::EnvFilter;
        use vibevalley_kit::sync::Mutex;

        #[derive(Clone, Default)]
        struct BufWriter(Arc<Mutex<Vec<u8>>>);
        impl Write for BufWriter {
            fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
                self.0.lock().extend_from_slice(buf);
                Ok(buf.len())
            }
            fn flush(&mut self) -> std::io::Result<()> {
                Ok(())
            }
        }

        let buf = BufWriter::default();
        let writer = buf.clone();
        let subscriber = tracing_subscriber::fmt()
            .with_env_filter(EnvFilter::new("info"))
            .with_ansi(false)
            .with_writer(move || writer.clone())
            .finish();

        let gw = GatewayMeta::new(GatewayPorts::default(), None, None, None, Arc::new(AtomicUsize::new(0)));
        let kernel = rpc_pipeline();

        let env = kernel
            .run(&gw, RpcCall::new(local_ctx(), "server.health.get", serde_json::json!({})), |req| async move {
                assert!(matches!(req.resolved, Some(ResolvedEndpoint::Standard(EndpointId::ServerHealthGet))));
                let active = vibevalley_kit::trace::current_trace_id();
                assert!(active.as_deref().is_some_and(vibevalley_protocol::is_valid_trace_id));
                tracing::warn!("simulated rpc warning for trace_id check");
                finish_outcome(req.resolved.unwrap().spec(), Ok(serde_json::json!({ "ok": true, "version": "test" })))
            })
            .with_subscriber(subscriber)
            .await;

        let trace_id = env.trace_id.as_deref().expect("envelope must echo traceId");
        assert!(vibevalley_protocol::is_valid_trace_id(trace_id), "expected valid ULID, got {trace_id}");
        let logs = String::from_utf8(buf.0.lock().clone()).unwrap();
        assert!(logs.contains("simulated rpc warning for trace_id check"), "missing warn log: {logs}");
        assert!(logs.contains(trace_id), "warn log must include trace_id {trace_id}, got: {logs}");
    }

    #[tokio::test]
    async fn pipeline_observes_non_debug_and_skips_debug_and_short_circuits_unknown_ops() {
        use vibevalley_kit::sync::Mutex;

        #[derive(Default)]
        struct RecordingObserver {
            events: Mutex<Vec<String>>,
        }

        impl InvokeObserver for RecordingObserver {
            fn on_call_start(&self, _ctx: &CallerContext, op: &str, _payload: &Value) {
                self.events.lock().push(format!("start:{op}"));
            }
            fn on_call_end(&self, _ctx: &CallerContext, op: &str, biz_code: u32, _duration_us: u64) {
                self.events.lock().push(format!("end:{op}:{biz_code}"));
            }
            fn on_apply(&self, _seq: i64, _dirty: vibevalley_core::SliceMask, _transitions: &[vibevalley_core::Transition], _duration_us: u64) {}
        }

        let obs = Arc::new(RecordingObserver::default());
        let gw = GatewayMeta::new(GatewayPorts::default(), Some(obs.clone()), None, None, Arc::new(AtomicUsize::new(0)));
        let kernel = rpc_pipeline();

        let unknown = kernel
            .run(&gw, RpcCall::new(local_ctx(), "does.not.exist", Value::Null), |_| async {
                unreachable!("AuthorizeCan must short-circuit unknown ops")
            })
            .await;
        assert_eq!(unknown.biz_code, BizCode::RouteNotFound.code());
        assert!(unknown.trace_id.as_deref().is_some_and(vibevalley_protocol::is_valid_trace_id));

        let dbg = kernel
            .run(&gw, RpcCall::new(local_ctx(), "debug.snapshot", Value::Null), |req| async move {
                finish_outcome(req.resolved.unwrap().spec(), Ok(serde_json::json!({})))
            })
            .await;
        assert_eq!(dbg.biz_code, 0);

        let events = obs.events.lock().clone();
        assert_eq!(
            events,
            vec![
                "start:does.not.exist".to_owned(),
                format!("end:does.not.exist:{}", BizCode::RouteNotFound.code()),
            ]
        );
    }

    #[tokio::test]
    async fn handle_decodes_input_converts_error_and_encodes_result() {
        let ok = handle::<ops::ServerHealthGet, _, _, ApiError>(Value::Null, |()| async {
            Ok(vibevalley_protocol::Health {
                ok: true,
                version: "1.0".into(),
            })
        })
        .await
        .expect("handle should succeed");
        assert_eq!(ok["ok"], true);
        assert_eq!(ok["version"], "1.0");

        let void_ok = handle_void::<ops::IssueDelete, _, _, _, ApiError>(serde_json::json!({ "id": "iss-1" }), |r| async move {
            assert_eq!(r.id, "iss-1");
            Ok(())
        })
        .await
        .expect("handle_void should succeed");
        assert_eq!(void_ok, Value::Null);

        let bad_input = handle_void::<ops::IssueDelete, _, _, _, ApiError>(serde_json::json!({}), |_| async { Ok(()) })
            .await
            .expect_err("missing required field should fail decode");
        assert_eq!(bad_input.biz_code, BizCode::InvalidInput);
    }
}

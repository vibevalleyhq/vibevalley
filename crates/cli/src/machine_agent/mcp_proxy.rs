//! Ephemeral loopback HTTP proxy (`127.0.0.1:0/mcp`) that tunnels child coding-agent
//! `POST /mcp` JSON-RPC calls over the active machine WebSocket (`MachineMcpRequest` / `MachineMcpResponse`).

use std::sync::Arc;
use std::time::Duration;

use tokio::net::TcpListener;
use uuid::Uuid;
use vibevalley_kit::sync::{CancellationToken, DropGuard, PendingRpcTable, RpcWaitError};
use vibevalley_kit::web::Router;
use vibevalley_kit::web::extract::{DefaultBodyLimit, State};
use vibevalley_kit::web::http::{HeaderMap, HeaderValue, StatusCode, Uri, header};
use vibevalley_kit::web::response::{IntoResponse, Response};
use vibevalley_kit::web::routing::post;
use vibevalley_protocol::{MachineMcpRequest, MachineMcpResponse, MachineWireFrame};

use super::transport::TransportSlot;

const MAX_BODY_BYTES: usize = 16 * 1024 * 1024;
const DEFAULT_MCP_TIMEOUT: Duration = Duration::from_secs(60);
const JSON_CONTENT_TYPE: &str = "application/json; charset=utf-8";
const DISCONNECTED_JSONRPC_ERROR: &str = r#"{"jsonrpc":"2.0","id":null,"error":{"code":-32000,"message":"machine websocket disconnected"}}"#;

pub type PendingMcpMap = PendingRpcTable<String, MachineMcpResponse>;

/// Resolves an in-flight proxied MCP request when `MachineWireFrame::MachineMcpResponse` arrives.
pub fn resolve_mcp_response(pending: &PendingMcpMap, response: MachineMcpResponse) -> bool {
    let request_id = response.request_id.clone();
    pending.resolve(&request_id, response)
}

/// Loopback HTTP server bound on `127.0.0.1:0` dedicated to one remote OAR session's `/mcp` traffic.
pub struct LocalMcpProxy {
    url: String,
    cancel: CancellationToken,
    _cancel_guard: DropGuard,
}

impl LocalMcpProxy {
    pub async fn start(
        session_id: String,
        default_session_token: String,
        transport: Arc<TransportSlot>,
        pending: Arc<PendingMcpMap>,
        parent_cancel: CancellationToken,
    ) -> Result<Self, String> {
        let listener = TcpListener::bind("127.0.0.1:0")
            .await
            .map_err(|e| format!("failed to bind local MCP proxy: {e}"))?;
        let addr = listener.local_addr().map_err(|e| format!("failed to read local MCP proxy address: {e}"))?;
        let url = format!("http://{addr}/mcp");
        let cancel = parent_cancel.child_token();
        let _cancel_guard = cancel.clone().drop_guard();
        let loop_cancel = cancel.clone();

        let state = ProxyState {
            session_id,
            default_token: default_session_token,
            transport,
            pending,
            cancel: cancel.clone(),
        };
        let app = Router::new()
            .route("/mcp", post(handle_mcp))
            .layer(DefaultBodyLimit::max(MAX_BODY_BYTES))
            .with_state(state);

        vibevalley_kit::task::spawn(async move {
            let _ = vibevalley_kit::web::serve(listener, app)
                .with_graceful_shutdown(loop_cancel.cancelled_owned())
                .await;
        });

        Ok(Self { url, cancel, _cancel_guard })
    }

    pub fn url(&self) -> &str {
        &self.url
    }

    pub fn shutdown(&self) {
        self.cancel.cancel();
    }
}

#[derive(Clone)]
struct ProxyState {
    session_id: String,
    default_token: String,
    transport: Arc<TransportSlot>,
    pending: Arc<PendingMcpMap>,
    cancel: CancellationToken,
}

fn bearer_from_headers(headers: &HeaderMap) -> Option<String> {
    let raw = headers.get(header::AUTHORIZATION)?.to_str().ok()?.trim();
    if raw.get(..7)?.eq_ignore_ascii_case("bearer ") {
        let tok = raw[7..].trim();
        if !tok.is_empty() {
            return Some(tok.to_string());
        }
    }
    None
}

async fn handle_mcp(State(state): State<ProxyState>, uri: Uri, headers: HeaderMap, body: String) -> Response {
    let session_token = bearer_from_headers(&headers).unwrap_or_else(|| state.default_token.clone());
    let path = uri.path_and_query().map_or_else(|| uri.path().to_string(), |pq| pq.as_str().to_string());
    let request_id = Uuid::new_v4().to_string();
    let guard = state.pending.register(request_id.clone());

    let frame = MachineWireFrame::MachineMcpRequest(MachineMcpRequest {
        request_id,
        session_id: state.session_id,
        session_token,
        method: "POST".to_string(),
        path,
        body,
    });

    if !state.transport.send(frame) {
        return (
            StatusCode::SERVICE_UNAVAILABLE,
            [(header::CONTENT_TYPE, HeaderValue::from_static(JSON_CONTENT_TYPE))],
            DISCONNECTED_JSONRPC_ERROR,
        )
            .into_response();
    }

    let response = match guard.wait(&state.cancel, Some(DEFAULT_MCP_TIMEOUT)).await {
        Ok(resp) => resp,
        Err(RpcWaitError::Cancelled) => return (StatusCode::SERVICE_UNAVAILABLE, "proxy shutting down").into_response(),
        Err(RpcWaitError::Closed) => return (StatusCode::BAD_GATEWAY, "upstream closed").into_response(),
        Err(RpcWaitError::Timeout(_)) => return (StatusCode::GATEWAY_TIMEOUT, "mcp tunnel timeout").into_response(),
    };

    let status = StatusCode::from_u16(response.status).unwrap_or(StatusCode::BAD_GATEWAY);
    let ct = response.content_type.trim();
    let content_type = if ct.is_empty() {
        HeaderValue::from_static(JSON_CONTENT_TYPE)
    } else {
        HeaderValue::from_str(ct).unwrap_or_else(|_| HeaderValue::from_static(JSON_CONTENT_TYPE))
    };

    (status, [(header::CONTENT_TYPE, content_type)], response.body).into_response()
}

#[cfg(test)]
mod tests {
    use tokio::sync::mpsc;
    use vibevalley_kit::web::body::to_bytes;

    use super::*;

    fn test_state(cancel: CancellationToken) -> (ProxyState, mpsc::UnboundedReceiver<MachineWireFrame>) {
        let transport = Arc::new(TransportSlot::new());
        let (tx, rx) = mpsc::unbounded_channel();
        transport.install(tx);
        let state = ProxyState {
            session_id: "sess-1".into(),
            default_token: "tok-default".into(),
            transport,
            pending: Arc::new(PendingMcpMap::new()),
            cancel,
        };
        (state, rx)
    }

    #[tokio::test(start_paused = true)]
    async fn handle_mcp_times_out_and_cleans_pending_on_virtual_clock() {
        let wall = std::time::Instant::now();
        let cancel = CancellationToken::new();
        let (state, mut rx) = test_state(cancel);
        let pending = state.pending.clone();

        let resp_task = vibevalley_kit::task::spawn(handle_mcp(
            State(state),
            Uri::from_static("/mcp?x=1"),
            HeaderMap::new(),
            r#"{"jsonrpc":"2.0","id":1,"method":"tools/list"}"#.into(),
        ));

        let frame = rx.recv().await.expect("MachineMcpRequest sent");
        match frame {
            MachineWireFrame::MachineMcpRequest(req) => {
                assert_eq!(req.session_token, "tok-default");
                assert_eq!(req.path, "/mcp?x=1");
            }
            other => panic!("unexpected frame: {other:?}"),
        };
        assert_eq!(pending.len(), 1);

        tokio::time::advance(DEFAULT_MCP_TIMEOUT - Duration::from_secs(1)).await;
        tokio::task::yield_now().await;
        assert!(!resp_task.is_finished());

        tokio::time::advance(Duration::from_secs(1)).await;
        let resp = resp_task.await.unwrap();
        assert_eq!(resp.status(), StatusCode::GATEWAY_TIMEOUT);
        assert!(pending.is_empty(), "PendingRpcGuard must clean up timed-out request");
        assert!(wall.elapsed() < Duration::from_secs(1), "virtual timeout took {:?}", wall.elapsed());
    }

    #[tokio::test(start_paused = true)]
    async fn handle_mcp_cancels_immediately_and_cleans_pending() {
        let cancel = CancellationToken::new();
        let (state, mut rx) = test_state(cancel.clone());
        let pending = state.pending.clone();

        let resp_task = vibevalley_kit::task::spawn(handle_mcp(State(state), Uri::from_static("/mcp"), HeaderMap::new(), "{}".into()));

        match rx.recv().await.expect("MachineMcpRequest sent") {
            MachineWireFrame::MachineMcpRequest(_) => {}
            other => panic!("unexpected frame: {other:?}"),
        };
        assert_eq!(pending.len(), 1);

        cancel.cancel();
        let resp = resp_task.await.unwrap();
        assert_eq!(resp.status(), StatusCode::SERVICE_UNAVAILABLE);
        let body = to_bytes(resp.into_body(), 1024).await.unwrap();
        assert_eq!(&body[..], b"proxy shutting down");
        assert!(pending.is_empty());
    }
}

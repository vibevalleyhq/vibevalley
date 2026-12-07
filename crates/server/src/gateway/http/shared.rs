use std::io::{self, SeekFrom};
use std::sync::Arc;

use tokio::io::AsyncSeekExt;
use v_core::sync::CancellationToken;
use v_net::net::gateway::range::{RangeOutcome, bounded_range_stream, encode_rfc5987_filename, evaluate_range, unsatisfiable_content_range};
use v_net::stream::Stream;
use v_net::web::body::{Body, Bytes};
use v_net::web::extract::FromRef;
use v_net::web::http::{HeaderMap, HeaderName, HeaderValue, StatusCode};
use v_net::web::response::{IntoResponse, Response};
use vibevalley_protocol::{ApiError, BizCode, Envelope, Op};

use crate::gateway::api::{CallerContext, GatewayPorts, Server, ServerExt as _};

const FILE_STREAM_CHUNK_BYTES: usize = 64 * 1024;

pub(super) type Shared = Arc<dyn Server>;

#[derive(Clone)]
pub(super) struct HttpState {
    pub(super) server: Shared,
    pub(super) ports: Option<GatewayPorts>,
    pub(super) shutdown: CancellationToken,
    pub(super) is_remote: bool,
    pub(super) local_token: Option<v_core::core::Secret>,
}

impl HttpState {
    pub(super) fn ports(&self) -> GatewayPorts {
        self.ports.clone().unwrap_or_else(|| self.server.ports())
    }
}

impl FromRef<HttpState> for Shared {
    fn from_ref(state: &HttpState) -> Self {
        state.server.clone()
    }
}

/// The envelope as VibeValley sends it, with the HTTP status its code has.
pub(super) struct HttpEnvelope(pub(super) Envelope);

impl From<Envelope> for HttpEnvelope {
    fn from(envelope: Envelope) -> Self {
        Self(envelope)
    }
}

impl IntoResponse for HttpEnvelope {
    fn into_response(self) -> Response {
        let status = if self.0.biz_code == 0 {
            StatusCode::OK
        } else {
            BizCode::from_code(self.0.biz_code)
                .and_then(|c| StatusCode::from_u16(c.meta().status).ok())
                .unwrap_or(StatusCode::INTERNAL_SERVER_ERROR)
        };
        let wire = if status.is_server_error() {
            tracing::error!(
                biz_code = self.0.biz_code,
                status = status.as_u16(),
                message = %self.0.message,
                detail = ?self.0.error,
                "redacting internal server error on HTTP gateway"
            );
            let safe_msg = if status == StatusCode::SERVICE_UNAVAILABLE {
                "service unavailable"
            } else {
                "internal server error"
            };
            Envelope {
                biz_code: self.0.biz_code,
                message: safe_msg.to_owned(),
                data: None,
                error: None,
                trace_id: self.0.trace_id,
            }
        } else {
            self.0
        };
        let trace_header = wire.trace_id.as_deref().and_then(|tid| HeaderValue::from_str(tid).ok());
        let body = serde_json::to_vec(&wire).unwrap_or_default();
        let mut resp = (status, [("content-type", "application/json; charset=utf-8")], body).into_response();
        if let Some(val) = trace_header {
            resp.headers_mut().insert(HeaderName::from_static("x-trace-id"), val);
        }
        resp
    }
}

/// Typed HTTP error adapter for [`ApiError`], rendering the JSON refusal envelope
/// with the HTTP status mapped from its [`BizCode`].
pub(super) struct HttpError(pub(super) ApiError);

impl HttpError {
    pub(super) fn new(code: BizCode, message: impl Into<String>) -> Self {
        Self(ApiError::new(code, message))
    }
}

impl From<ApiError> for HttpError {
    fn from(err: ApiError) -> Self {
        Self(err)
    }
}

impl IntoResponse for HttpError {
    fn into_response(self) -> Response {
        HttpEnvelope(Envelope::failure(&self.0)).into_response()
    }
}

pub(super) type HttpResult<T = Response> = Result<T, HttpError>;

pub(super) async fn invoke_op<O: Op>(server: &Shared, ctx: CallerContext, input: O::Input) -> HttpResult<O::Result> {
    let payload = serde_json::to_value(input).map_err(|e| HttpError::new(BizCode::InvalidInput, e.to_string()))?;
    let envelope = server.clone().call_with(ctx, O::NAME.into(), payload).await;
    if envelope.biz_code != 0 {
        let code = BizCode::from_code(envelope.biz_code).unwrap_or(BizCode::InternalError);
        return Err(HttpError(ApiError {
            biz_code: code,
            message: envelope.message,
            detail: envelope.error.unwrap_or_default(),
        }));
    }
    let data = envelope
        .data
        .ok_or_else(|| HttpError::new(BizCode::InternalError, format!("{} answered no data", O::NAME)))?;
    serde_json::from_value(data).map_err(|e| HttpError::new(BizCode::InternalError, format!("{} answered invalid data: {e}", O::NAME)))
}

/// Streams exactly `length` bytes from `file` via [`v_net::net::gateway::range::bounded_range_stream`],
/// surfacing `UnexpectedEof` if the file was truncated beneath `length`.
pub(super) fn file_range_stream(file: tokio::fs::File, length: u64, truncated_msg: &'static str) -> impl Stream<Item = io::Result<Bytes>> + Send + 'static {
    bounded_range_stream(file, length, FILE_STREAM_CHUNK_BYTES, truncated_msg)
}

pub(super) fn is_media_input_uuid(id: &str) -> bool {
    id.len() == 36 && !id.bytes().any(|b| b.is_ascii_uppercase()) && uuid::Uuid::parse_str(id).is_ok()
}

#[cfg(test)]
pub(super) fn parse_byte_range(text: &str, size: u64) -> Option<(u64, u64)> {
    v_net::net::gateway::range::parse_byte_range(text, size).map(|r| (r.start, r.end))
}

pub(super) struct FileRangeSpec<'a> {
    pub(super) path: &'a std::path::Path,
    pub(super) content_type: &'a str,
    pub(super) filename: &'a str,
    pub(super) cache_control: &'a str,
    pub(super) truncated_msg: &'static str,
}

pub(super) enum FileServeError {
    Open(io::Error),
    Seek(io::Error),
}

pub(super) fn mcp_json_response(status: StatusCode, protocol_version: impl Into<String>, cache_control: impl Into<String>, body: Option<String>) -> Response {
    let protocol_version = protocol_version.into();
    let cache_control = cache_control.into();
    match body {
        Some(json) => (
            status,
            [
                ("content-type", "application/json".to_string()),
                (v_oar::mcp::HEADER_PROTOCOL_VERSION, protocol_version),
                ("cache-control", cache_control),
            ],
            json,
        )
            .into_response(),
        None => (
            status,
            [(v_oar::mcp::HEADER_PROTOCOL_VERSION, protocol_version), ("cache-control", cache_control)],
        )
            .into_response(),
    }
}

pub(super) fn mcp_parse_error_response(protocol_version: impl Into<String>) -> Response {
    let error = v_oar::mcp::RpcResponse::err(v_oar::mcp::RpcId::Null, v_oar::mcp::RpcError::parse_error("parse error"));
    let body = serde_json::to_string(&error).unwrap_or_else(|_| r#"{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}"#.into());
    mcp_json_response(StatusCode::BAD_REQUEST, protocol_version, "no-store", Some(body))
}

pub(super) enum MissingFileResponse {
    Envelope,
    NotFoundStatus,
}

pub(super) async fn serve_file_range_response(headers: &HeaderMap, spec: FileRangeSpec<'_>, missing: MissingFileResponse) -> HttpResult {
    match serve_file_range(headers, spec).await {
        Ok(response) => Ok(response),
        Err(FileServeError::Open(e)) => match missing {
            MissingFileResponse::Envelope => Err(HttpError::new(BizCode::NotFound, e.to_string())),
            MissingFileResponse::NotFoundStatus => Ok(StatusCode::NOT_FOUND.into_response()),
        },
        Err(FileServeError::Seek(e)) => Err(HttpError::new(BizCode::InternalError, e.to_string())),
    }
}

fn file_response(status: StatusCode, spec: &FileRangeSpec<'_>, content_length: u64, disposition: &str, content_range: Option<String>, body: Body) -> Response {
    let mut builder = Response::builder()
        .status(status)
        .header("content-type", spec.content_type)
        .header("content-length", content_length)
        .header("accept-ranges", "bytes")
        .header("content-disposition", disposition)
        .header("cache-control", spec.cache_control)
        .header("x-content-type-options", "nosniff")
        .header("content-security-policy", "sandbox");
    if let Some(cr) = content_range {
        builder = builder.header("content-range", cr);
    }
    builder.body(body).unwrap_or_else(|_| StatusCode::INTERNAL_SERVER_ERROR.into_response())
}

pub(super) async fn serve_file_range(headers: &HeaderMap, spec: FileRangeSpec<'_>) -> Result<Response, FileServeError> {
    let mut file = tokio::fs::File::open(spec.path).await.map_err(FileServeError::Open)?;
    let size = file.metadata().await.map_err(FileServeError::Open)?.len();
    let disposition = format!("inline; filename*=UTF-8''{}", encode_rfc5987_filename(spec.filename));

    let range_str = match headers.get("range") {
        Some(value) => match value.to_str() {
            Ok(s) => Some(s),
            Err(_) => return Ok((StatusCode::RANGE_NOT_SATISFIABLE, [("content-range", unsatisfiable_content_range(size))]).into_response()),
        },
        None => None,
    };

    match evaluate_range(range_str, size) {
        RangeOutcome::Unsatisfiable { total } => {
            Ok((StatusCode::RANGE_NOT_SATISFIABLE, [("content-range", unsatisfiable_content_range(total))]).into_response())
        }
        RangeOutcome::Full { total: 0 } => Ok(file_response(StatusCode::OK, &spec, 0, &disposition, None, Body::empty())),
        RangeOutcome::Full { total } => {
            let stream = file_range_stream(file, total, spec.truncated_msg);
            Ok(file_response(StatusCode::OK, &spec, total, &disposition, None, Body::from_stream(stream)))
        }
        RangeOutcome::Partial(range) => {
            if range.start > 0 {
                file.seek(SeekFrom::Start(range.start)).await.map_err(FileServeError::Seek)?;
            }
            let length = range.len();
            let stream = file_range_stream(file, length, spec.truncated_msg);
            Ok(file_response(
                StatusCode::PARTIAL_CONTENT,
                &spec,
                length,
                &disposition,
                Some(range.content_range_header()),
                Body::from_stream(stream),
            ))
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use v_net::web::body::to_bytes;

    #[tokio::test]
    async fn http_envelope_redacts_5xx_internal_details_and_preserves_4xx() {
        let internal = ApiError::new(BizCode::InternalError, "sqlite error at /Users/secret/server.db").with_next(vec![vibevalley_protocol::Next {
            say: "internal hint".into(),
            run: None,
        }]);
        let resp = HttpEnvelope(Envelope::failure(&internal)).into_response();
        assert_eq!(resp.status(), StatusCode::INTERNAL_SERVER_ERROR);
        let bytes = to_bytes(resp.into_body(), 4096).await.unwrap();
        let wire: Envelope = serde_json::from_slice(&bytes).unwrap();
        assert_eq!(wire.biz_code, BizCode::InternalError.code());
        assert_eq!(wire.message, "internal server error");
        assert!(wire.error.is_none());

        let unavail = ApiError::new(BizCode::ServiceUnavailable, "upstream panic: token=sk-123");
        let resp503 = HttpEnvelope(Envelope::failure(&unavail)).into_response();
        assert_eq!(resp503.status(), StatusCode::SERVICE_UNAVAILABLE);
        let bytes503 = to_bytes(resp503.into_body(), 4096).await.unwrap();
        let wire503: Envelope = serde_json::from_slice(&bytes503).unwrap();
        assert_eq!(wire503.message, "service unavailable");
        assert!(wire503.error.is_none());

        let bad_req = ApiError::new(BizCode::InvalidInput, "title is required").with_next(vec![vibevalley_protocol::Next {
            say: "provide a non-empty title".into(),
            run: None,
        }]);
        let resp400 = HttpEnvelope(Envelope::failure(&bad_req)).into_response();
        assert_eq!(resp400.status(), StatusCode::BAD_REQUEST);
        let bytes400 = to_bytes(resp400.into_body(), 4096).await.unwrap();
        let wire400: Envelope = serde_json::from_slice(&bytes400).unwrap();
        assert_eq!(wire400.message, "title is required");
        assert!(wire400.error.is_some());
    }
}

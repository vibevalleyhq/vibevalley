//! Typed Axum authentication extractors for the HTTP gateway.
//!
//! Every route handler declares its security requirement in its parameter list so
//! missing authentication or loopback checks fail to compile rather than slipping
//! through at runtime.

use v_core::core::constant_time_eq;
use v_net::net::gateway::remote as kit_remote;
use v_net::web::extract::{FromRequestParts, Query};
use v_net::web::http::request::Parts;
use v_net::web::http::{HeaderMap, Uri};
use vibevalley_protocol::{ApiError, BizCode, Caller, Envelope};

use crate::gateway::api::{CallerContext, CallerPrincipal, ClientIdentity, ClientKind, GatewayAction, RemoteDeviceIdentity, authorize_api, principal_context};

use super::shared::{HttpEnvelope, HttpError, HttpState};

pub(super) const LOCAL_TOKEN_PREFIX: &str = "vv_local_";

#[derive(serde::Deserialize)]
struct TokenQuery {
    token: Option<String>,
}

#[derive(serde::Deserialize)]
struct SignedMediaQuery {
    did: Option<String>,
    exp: Option<i64>,
    sig: Option<String>,
}

fn signed_media_query(uri: &Uri) -> Option<(String, i64, String)> {
    let Query(q) = Query::<SignedMediaQuery>::try_from_uri(uri).ok()?;
    let did = q.did.map(|s| s.trim().to_string()).filter(|s| !s.is_empty())?;
    let exp = q.exp?;
    let sig = q.sig.map(|s| s.trim().to_string()).filter(|s| !s.is_empty())?;
    Some((did, exp, sig))
}

#[cfg(test)]
pub(super) fn is_loopback(host: &str) -> bool {
    kit_remote::is_loopback_host(host)
}

/// Only this machine's own pages and tools.
pub fn from_the_farm(headers: &HeaderMap) -> bool {
    let header = |name: &str| headers.get(name).and_then(|v| v.to_str().ok());
    kit_remote::is_same_origin_loopback(header("host").unwrap_or(""), header("origin"), header("sec-fetch-site"))
}

pub(super) fn bearer_token(headers: &HeaderMap) -> Option<&str> {
    let raw = headers.get("authorization")?.to_str().ok()?;
    kit_remote::parse_bearer_header(raw)
}

fn query_token(uri: &Uri) -> Option<String> {
    Query::<TokenQuery>::try_from_uri(uri).ok().and_then(|Query(q)| q.token)
}

pub(super) fn request_trace_id(headers: &HeaderMap) -> String {
    headers
        .get("x-trace-id")
        .and_then(|v| v.to_str().ok())
        .map(str::trim)
        .filter(|v| vibevalley_protocol::is_valid_trace_id(v))
        .map(str::to_owned)
        .unwrap_or_else(vibevalley_protocol::new_trace_id)
}

fn http_caller_context(headers: &HeaderMap, principal: CallerPrincipal) -> CallerContext {
    let is_cli = headers
        .get("x-vibevalley-client")
        .and_then(|v| v.to_str().ok())
        .is_some_and(|v| v.eq_ignore_ascii_case("cli"));
    let (id, kind, label) = if is_cli {
        ("cli", ClientKind::Cli, "CLI")
    } else {
        ("http-loopback", ClientKind::HttpLoopback, "HTTP loopback")
    };
    CallerContext {
        caller: Caller::User,
        principal,
        client: Some(ClientIdentity {
            id: id.into(),
            kind,
            label: label.into(),
        }),
        trace_id: request_trace_id(headers),
    }
}

pub(super) fn matches_local_token(state: &HttpState, token: &str) -> bool {
    !state.is_remote
        && state
            .local_token
            .as_ref()
            .is_some_and(|expected| !expected.is_empty() && constant_time_eq(token.as_bytes(), expected.expose().as_bytes()))
}

async fn authenticate_parts(state: &HttpState, parts: &Parts, allow_signed_query: bool) -> Result<CallerContext, ApiError> {
    let normalized_path = parts.uri.path().trim_end_matches('/');
    let remote_auth = state.ports().remote;
    if let Some(token) = bearer_token(&parts.headers) {
        if matches_local_token(state, token) {
            if !from_the_farm(&parts.headers) {
                return Err(ApiError::new(BizCode::Forbidden, "forbidden"));
            }
            return Ok(http_caller_context(&parts.headers, CallerPrincipal::LocalOwner));
        }
        if token.starts_with(LOCAL_TOKEN_PREFIX) {
            return Err(ApiError::new(
                BizCode::Unauthorized,
                vibevalley_core::i18n::t("server.remote.unauthorized", &[]),
            ));
        }
        let Some(auth) = remote_auth else {
            return Err(ApiError::new(
                BizCode::Unauthorized,
                vibevalley_core::i18n::t("server.remote.unauthorized", &[]),
            ));
        };
        let identity = auth.verify_bearer(token.to_string()).await?;
        return Ok(CallerContext {
            caller: Caller::Remote,
            principal: CallerPrincipal::RemoteDevice {
                device_id: identity.device_id.clone(),
                scope: identity.scope,
            },
            client: Some(ClientIdentity {
                id: identity.device_id,
                kind: ClientKind::RemoteDevice,
                label: identity.name,
            }),
            trace_id: request_trace_id(&parts.headers),
        });
    }
    if allow_signed_query {
        if query_token(&parts.uri).as_deref().is_some_and(|t| !t.trim().is_empty()) {
            return Err(ApiError::new(
                BizCode::Unauthorized,
                "long-lived tokens are not permitted in URL query parameters; use a signed media URL",
            ));
        }
        if let Some((did, exp, sig)) = signed_media_query(&parts.uri) {
            let Some(auth) = remote_auth else {
                return Err(ApiError::new(
                    BizCode::Unauthorized,
                    vibevalley_core::i18n::t("server.remote.unauthorized", &[]),
                ));
            };
            let identity = auth.verify_signed_media_url(normalized_path.to_string(), did, exp, sig).await?;
            if identity.device_id == "local" {
                if state.is_remote || !from_the_farm(&parts.headers) {
                    return Err(ApiError::new(BizCode::Forbidden, "forbidden"));
                }
                return Ok(http_caller_context(&parts.headers, CallerPrincipal::LocalOwner));
            }
            return Ok(CallerContext {
                caller: Caller::Remote,
                principal: CallerPrincipal::RemoteDevice {
                    device_id: identity.device_id.clone(),
                    scope: identity.scope,
                },
                client: Some(ClientIdentity {
                    id: identity.device_id,
                    kind: ClientKind::RemoteDevice,
                    label: identity.name,
                }),
                trace_id: request_trace_id(&parts.headers),
            });
        }
    }
    if normalized_path == "/api/v1/remote/pair/exchange" && remote_auth.is_some_and(|a| a.is_enabled()) {
        return Ok(CallerContext {
            caller: Caller::Remote,
            principal: CallerPrincipal::RemotePairing,
            client: Some(ClientIdentity {
                id: "remote-pairing".into(),
                kind: ClientKind::RemoteDevice,
                label: "Remote pairing".into(),
            }),
            trace_id: request_trace_id(&parts.headers),
        });
    }
    if !state.is_remote && from_the_farm(&parts.headers) && normalized_path == "/api/v1/server/health/get" {
        return Ok(http_caller_context(&parts.headers, CallerPrincipal::LocalAnonymous));
    }
    Err(ApiError::new(BizCode::Forbidden, "forbidden"))
}

fn traced_error_envelope(err: ApiError, headers: &HeaderMap) -> HttpEnvelope {
    HttpEnvelope(Envelope::failure(&err).with_trace_id(request_trace_id(headers)))
}

async fn authenticate_client_parts(state: &HttpState, parts: &Parts, allow_signed_query: bool) -> Result<CallerContext, ApiError> {
    let ctx = authenticate_parts(state, parts, allow_signed_query).await?;
    authorize_api(&ctx, &GatewayAction::ClientScope)?;
    Ok(ctx)
}

/// Authenticated caller via `Authorization: Bearer`, the `/api/v1/remote/pair/exchange`
/// pairing handshake, or loopback `from_the_farm` origin validation.
pub(super) struct Authenticated(pub(super) CallerContext);

impl FromRequestParts<HttpState> for Authenticated {
    type Rejection = HttpEnvelope;

    async fn from_request_parts(parts: &mut Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        authenticate_parts(state, parts, false)
            .await
            .map(Self)
            .map_err(|err| traced_error_envelope(err, &parts.headers))
    }
}

/// Like [`Authenticated`], also accepting a signed media URL query for routes
/// loaded directly by browser tags (`<img>`, `<a>`, etc.) where custom headers cannot be attached.
pub(super) struct AuthenticatedQuery(pub(super) CallerContext);

impl FromRequestParts<HttpState> for AuthenticatedQuery {
    type Rejection = HttpEnvelope;

    async fn from_request_parts(parts: &mut Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        authenticate_parts(state, parts, true)
            .await
            .map(Self)
            .map_err(|err| traced_error_envelope(err, &parts.headers))
    }
}

/// Authenticated caller with remote client scope (or local owner).
pub(super) struct ClientAuth(pub(super) CallerContext);

impl FromRequestParts<HttpState> for ClientAuth {
    type Rejection = HttpEnvelope;

    async fn from_request_parts(parts: &mut Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        authenticate_client_parts(state, parts, false)
            .await
            .map(Self)
            .map_err(|err| traced_error_envelope(err, &parts.headers))
    }
}

/// Like [`ClientAuth`], also accepting a signed media URL query.
pub(super) struct ClientQueryAuth(pub(super) CallerContext);

impl FromRequestParts<HttpState> for ClientQueryAuth {
    type Rejection = HttpEnvelope;

    async fn from_request_parts(parts: &mut Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        authenticate_client_parts(state, parts, true)
            .await
            .map(Self)
            .map_err(|err| traced_error_envelope(err, &parts.headers))
    }
}

/// Enforces loopback listener and `from_the_farm` headers, rejecting with a JSON
/// `BizCode::Forbidden` envelope.
pub(super) struct LocalOnly;

impl FromRequestParts<HttpState> for LocalOnly {
    type Rejection = HttpError;

    async fn from_request_parts(parts: &mut Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        if state.is_remote || !from_the_farm(&parts.headers) {
            return Err(HttpError::new(BizCode::Forbidden, "forbidden"));
        }
        Ok(Self)
    }
}

/// Enforces strict Bearer or `?token=` authentication with [`SCOPE_REMOTE_MACHINE`].
/// Never falls back to `LocalOwner`, even on loopback.
pub(super) struct MachineAuth(pub(super) RemoteDeviceIdentity);

impl FromRequestParts<HttpState> for MachineAuth {
    type Rejection = HttpError;

    async fn from_request_parts(parts: &mut Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        let query_tok = query_token(&parts.uri);
        let token = bearer_token(&parts.headers)
            .map(str::trim)
            .filter(|t| !t.is_empty())
            .or_else(|| query_tok.as_deref().map(str::trim).filter(|t| !t.is_empty()))
            .ok_or_else(|| HttpError::new(BizCode::Unauthorized, vibevalley_core::i18n::t("server.remote.unauthorized", &[])))?;

        let auth = state
            .ports()
            .remote
            .ok_or_else(|| HttpError::new(BizCode::Unauthorized, vibevalley_core::i18n::t("server.remote.unauthorized", &[])))?;

        let identity = auth.verify_bearer(token.to_string()).await?;
        let ctx = principal_context(&CallerPrincipal::RemoteDevice {
            device_id: identity.device_id.clone(),
            scope: identity.scope.clone(),
        });
        authorize_api(&ctx, &GatewayAction::MachineScope)?;

        Ok(Self(identity))
    }
}

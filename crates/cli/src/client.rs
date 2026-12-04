//! Pooled HTTP client, target/auth resolution, typed protocol RPC (`ask`/`mutate`), SSE streaming, and structured CLI errors.

use std::path::PathBuf;
use std::time::Duration;

use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use vibevalley_env::home::AnnouncedServer;
use vibevalley_kit::http::{self as kit_http, HttpError};
use vibevalley_kit::time::DurationExt;
use vibevalley_protocol::{ApiErrorKind, BizCode, Envelope, Health, Next, Op, Preview, SliceKind, ops};

use crate::auth::{self, AuthConfig, Secret, normalize_server_url_lossy, same_server};
use crate::output::Output;
pub use vibevalley_cli::{Done, Failure, exit, no_dry_run};

pub fn decode_failure(e: impl std::fmt::Display) -> Failure {
    Failure::new(exit::OTHER, "Server", e.to_string())
}

fn code_of(kind: ApiErrorKind) -> i32 {
    match kind {
        ApiErrorKind::InvalidInput => exit::USAGE,
        ApiErrorKind::Unauthorized | ApiErrorKind::Forbidden | ApiErrorKind::Refused | ApiErrorKind::VoiceUnavailable | ApiErrorKind::ServiceUnavailable => {
            exit::REFUSED
        }
        ApiErrorKind::Missing => exit::MISSING,
        ApiErrorKind::VoiceCallFailed | ApiErrorKind::InternalError | ApiErrorKind::BadGateway => exit::OTHER,
    }
}

fn kind_name(kind: ApiErrorKind) -> &'static str {
    match kind {
        ApiErrorKind::InvalidInput => "InvalidInput",
        ApiErrorKind::Unauthorized => "Unauthorized",
        ApiErrorKind::Forbidden => "Forbidden",
        ApiErrorKind::Missing => "Missing",
        ApiErrorKind::Refused => "Refused",
        ApiErrorKind::VoiceUnavailable => "VoiceUnavailable",
        ApiErrorKind::VoiceCallFailed => "VoiceCallFailed",
        ApiErrorKind::InternalError => "InternalError",
        ApiErrorKind::BadGateway => "BadGateway",
        ApiErrorKind::ServiceUnavailable => "ServiceUnavailable",
    }
}

fn unreachable(base: &str, why: impl std::fmt::Display) -> Failure {
    let mut failure = Failure::new(exit::UNREACHABLE, "Unreachable", format!("cannot reach server at {base}: {why}"));
    failure.next = vec![Next {
        say: "Start VibeValley (desktop app or `cargo run -p vibevalley-server`)".into(),
        run: None,
    }];
    failure
}

fn failure_of(status: u16, text: &str) -> Failure {
    let envelope = serde_json::from_str::<Envelope>(text)
        .ok()
        .and_then(|env| BizCode::from_code(env.biz_code).map(|biz| (env, biz)));
    let Some((env, biz)) = envelope else {
        let (code, tag) = match status {
            404 => (exit::MISSING, "Missing"),
            400 => (exit::USAGE, "InvalidInput"),
            401 => (exit::REFUSED, "Unauthorized"),
            403 => (exit::REFUSED, "Forbidden"),
            _ => (exit::OTHER, "Server"),
        };
        let mut failure = Failure::new(code, tag, text.trim());
        failure.status = Some(status);
        return failure;
    };
    let kind = biz.meta().kind;
    Failure {
        code: code_of(kind),
        tag: kind_name(kind).into(),
        text: env.message,
        biz_code: Some(env.biz_code),
        status: Some(status),
        next: env.error.and_then(|detail| detail.next).unwrap_or_default(),
    }
}

/// Default loopback URL for the active release channel when no server announcement exists.
pub fn fallback_server() -> String {
    format!("http://127.0.0.1:{}", vibevalley_env::home::default_port())
}

const MAX_DOWNLOAD_BYTES: u64 = 512 * 1024 * 1024;
const MAX_JSON_RESPONSE_BYTES: usize = 64 * 1024 * 1024;

pub(crate) fn build_http_client(server: &str) -> kit_http::Client {
    let mut builder = kit_http::Client::builder()
        .connect_timeout(5.seconds())
        .max_body(MAX_JSON_RESPONSE_BYTES)
        .max_err_body(MAX_JSON_RESPONSE_BYTES);
    if vibevalley_kit::net::is_loopback_url(server) {
        builder = builder.no_proxy();
    }
    builder.build().expect("kit::http CLI client")
}

/// Origin of the active server base URL.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ServerSource {
    Flag,
    Env,
    AuthFile,
    ServerJson,
    DefaultPort,
}

impl ServerSource {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Flag => "flag",
            Self::Env => "env",
            Self::AuthFile => "auth.json",
            Self::ServerJson => "server.json",
            Self::DefaultPort => "default",
        }
    }
}

/// Origin of the active Bearer token (when present).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TokenSource {
    Flag,
    Env,
    AuthFile,
    ServerJson,
    None,
}

impl TokenSource {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Flag => "flag",
            Self::Env => "env",
            Self::AuthFile => "auth.json",
            Self::ServerJson => "server.json",
            Self::None => "none",
        }
    }
}

/// Result of resolving base URL and Bearer token from CLI flags, env vars, `auth.json`, and `server.json`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ResolvedTarget {
    pub server: String,
    pub server_source: ServerSource,
    pub token: Option<Secret>,
    pub token_source: TokenSource,
}

fn non_empty_string(raw: Option<String>) -> Option<String> {
    raw.map(|s| s.trim().to_string()).filter(|s| !s.is_empty())
}

fn non_empty_secret(raw: Option<Secret>) -> Option<Secret> {
    raw.and_then(|s| s.trimmed())
}

/// Inputs for resolving CLI server URL and Bearer token precedence via [`resolve_target`].
#[derive(Debug, Default)]
pub struct TargetInputs<'a> {
    pub flag_server: Option<String>,
    pub env_server: Option<String>,
    pub flag_token: Option<Secret>,
    pub env_token: Option<Secret>,
    pub stored_auth: Option<&'a AuthConfig>,
    pub announced_server: Option<&'a AnnouncedServer>,
    pub fallback: String,
}

/// Resolves target server URL and Bearer token according to precedence rules:
/// - Server: `--server` > `VIBEVALLEY_SERVER` > `auth.json` > `server.json` > default port.
/// - Token: `--token` > `VIBEVALLEY_REMOTE_TOKEN`/`VIBEVALLEY_TOKEN` > `auth.json` (same server) > `server.json` (same server).
pub fn resolve_target(inputs: TargetInputs<'_>) -> ResolvedTarget {
    let TargetInputs {
        flag_server,
        env_server,
        flag_token,
        env_token,
        stored_auth,
        announced_server,
        fallback,
    } = inputs;
    let flag_server = non_empty_string(flag_server);
    let env_server = non_empty_string(env_server);
    let announced_url = announced_server.and_then(|a| non_empty_string(Some(a.url.clone())));

    let (server, server_source) = if let Some(s) = flag_server {
        (normalize_server_url_lossy(&s), ServerSource::Flag)
    } else if let Some(s) = env_server {
        (normalize_server_url_lossy(&s), ServerSource::Env)
    } else if let Some(cfg) = stored_auth.filter(|c| !c.server.trim().is_empty()) {
        (normalize_server_url_lossy(&cfg.server), ServerSource::AuthFile)
    } else if let Some(s) = announced_url.clone() {
        (normalize_server_url_lossy(&s), ServerSource::ServerJson)
    } else {
        (normalize_server_url_lossy(&fallback), ServerSource::DefaultPort)
    };

    let (token, token_source) = if let Some(tok) = non_empty_secret(flag_token) {
        (Some(tok), TokenSource::Flag)
    } else if let Some(tok) = non_empty_secret(env_token) {
        (Some(tok), TokenSource::Env)
    } else if let Some(cfg) = stored_auth
        && let Some(tok) = cfg.token.trimmed()
        && (server_source == ServerSource::AuthFile || same_server(&server, &cfg.server))
    {
        (Some(tok), TokenSource::AuthFile)
    } else if let Some(announced) = announced_server
        && let Some(tok) = announced.token.as_ref().and_then(Secret::trimmed)
        && (server_source == ServerSource::ServerJson || announced_url.as_deref().is_some_and(|u| same_server(&server, u)))
    {
        (Some(tok), TokenSource::ServerJson)
    } else {
        (None, TokenSource::None)
    };

    ResolvedTarget {
        server,
        server_source,
        token,
        token_source,
    }
}

fn detect_terminal_runtime() -> Option<&'static str> {
    if vibevalley_env::env::var_trimmed("ANTIGRAVITY_CLI").is_some() || vibevalley_env::env::var_trimmed("AGY_SESSION_ID").is_some() {
        return Some("antigravity");
    }
    if vibevalley_env::env::var_trimmed("CLAUDECODE").is_some() {
        return Some("claude");
    }
    if vibevalley_env::env::var_trimmed("CODEX_THREAD_ID").is_some() {
        return Some("codex");
    }
    None
}

fn attach_headers(req: kit_http::RequestBuilder, token: Option<&Secret>) -> kit_http::RequestBuilder {
    let mut req = req.header("x-vibevalley-client", "cli").bearer(token.map(Secret::expose));
    if let Some(agent) = vibevalley_env::env::var_trimmed("VIBEVALLEY_AGENT") {
        req = req.header("x-vibevalley-agent", agent);
    } else if let Some(runtime) = vibevalley_env::env::var_trimmed("VIBEVALLEY_RUNTIME") {
        req = req.header("x-vibevalley-runtime", runtime);
    } else if let Some(runtime) = detect_terminal_runtime() {
        req = req.header("x-vibevalley-runtime", runtime);
    }
    req
}

/// Pooled HTTP client shared across a single CLI invocation.
pub struct Client {
    pub home: PathBuf,
    pub server: String,
    pub server_source: ServerSource,
    pub token_source: TokenSource,
    pub dry_run: bool,
    pub output: Output,
    token: Option<Secret>,
    explicit_server: Option<String>,
    flag_token: Option<Secret>,
    env_token: Option<Secret>,
    stored_auth: Option<AuthConfig>,
    http: kit_http::Client,
}

/// Explicit inputs for constructing a CLI [`Client`] via [`Client::from_parts`].
#[derive(Debug, Default)]
pub struct ClientParts {
    pub home: PathBuf,
    pub flag_server: Option<String>,
    pub env_server: Option<String>,
    pub flag_token: Option<Secret>,
    pub env_token: Option<Secret>,
    pub stored_auth: Option<AuthConfig>,
    pub announced_server: Option<AnnouncedServer>,
    pub dry_run: bool,
    pub json: bool,
}

impl Client {
    pub fn new(server: Option<String>, token: Option<Secret>, dry_run: bool, json: bool) -> Self {
        let home = vibevalley_env::home::home();
        let env_server = vibevalley_env::env::var("VIBEVALLEY_SERVER");
        let env_token = vibevalley_env::env::var_secret("VIBEVALLEY_REMOTE_TOKEN").or_else(|| vibevalley_env::env::var_secret("VIBEVALLEY_TOKEN"));
        let stored_auth = auth::load(&home).ok().flatten();
        let announced_server = vibevalley_env::home::announced_info(&home);
        Self::from_parts(ClientParts {
            home,
            flag_server: server,
            env_server,
            flag_token: token,
            env_token,
            stored_auth,
            announced_server,
            dry_run,
            json,
        })
    }

    pub fn from_parts(parts: ClientParts) -> Self {
        let ClientParts {
            home,
            flag_server,
            env_server,
            flag_token,
            env_token,
            stored_auth,
            announced_server,
            dry_run,
            json,
        } = parts;
        let explicit_server = non_empty_string(flag_server.clone()).or_else(|| non_empty_string(env_server.clone()));
        let flag_token_clean = non_empty_secret(flag_token);
        let env_token_clean = non_empty_secret(env_token);
        let resolved = resolve_target(TargetInputs {
            flag_server,
            env_server,
            flag_token: flag_token_clean.clone(),
            env_token: env_token_clean.clone(),
            stored_auth: stored_auth.as_ref(),
            announced_server: announced_server.as_ref(),
            fallback: fallback_server(),
        });
        let http = build_http_client(&resolved.server);
        Self {
            home,
            server: resolved.server,
            server_source: resolved.server_source,
            token_source: resolved.token_source,
            dry_run,
            output: Output { json },
            token: resolved.token,
            explicit_server,
            flag_token: flag_token_clean,
            env_token: env_token_clean,
            stored_auth,
            http,
        }
    }

    /// Creates a derived client aimed at an explicit server URL and optional Bearer token
    /// (used by `auth login` and `auth logout --revoke` to avoid leaking unrelated credentials).
    pub fn for_target(&self, server: String, token: Option<Secret>) -> Self {
        let server = normalize_server_url_lossy(&server);
        let token = non_empty_secret(token);
        let token_source = if token.is_some() { TokenSource::Flag } else { TokenSource::None };
        let http = build_http_client(&server);
        Self {
            home: self.home.clone(),
            server,
            server_source: ServerSource::Flag,
            token_source,
            dry_run: self.dry_run,
            output: self.output,
            token,
            explicit_server: None,
            flag_token: None,
            env_token: None,
            stored_auth: None,
            http,
        }
    }

    pub fn token(&self) -> Option<&Secret> {
        self.token.as_ref()
    }

    pub fn explicit_server(&self) -> Option<&str> {
        self.explicit_server.as_deref()
    }

    pub fn flag_token(&self) -> Option<&Secret> {
        self.flag_token.as_ref()
    }

    pub fn env_token(&self) -> Option<&Secret> {
        self.env_token.as_ref()
    }

    pub fn stored_auth(&self) -> Option<&AuthConfig> {
        self.stored_auth.as_ref()
    }

    fn url(&self, path: &str) -> String {
        format!("{}{path}", self.server.trim_end_matches('/'))
    }

    /// Calls a typed protocol op over `POST /api/v1/<op>`.
    pub async fn ask<O: Op>(&self, input: &O::Input) -> Result<O::Result, Failure> {
        let payload = serde_json::to_value(input).unwrap_or(Value::Null);
        let value = self.ask_raw(O::NAME, &payload).await?;
        serde_json::from_value(value).map_err(decode_failure)
    }

    fn map_http_err(&self, err: HttpError) -> Failure {
        match err {
            HttpError::Status { status, body, .. } => failure_of(status, &body),
            other => unreachable(&self.server, other),
        }
    }

    async fn send_envelope(&self, req: kit_http::RequestBuilder) -> Result<Value, Failure> {
        let response = attach_headers(req, self.token.as_ref())
            .send()
            .await
            .map_err(|e| unreachable(&self.server, e))?;
        let status = response.status();
        let text = response.text().await.map_err(|e| unreachable(&self.server, e))?;
        decode_envelope(status, &text)
    }

    /// Calls an op by name with an explicit JSON payload over `POST /api/v1/<op>`.
    pub async fn ask_raw(&self, op: &str, body: &Value) -> Result<Value, Failure> {
        let url = self.url(&format!("/api/v1/{}", op.replace('.', "/")));
        let body = if body.is_null() { json!({}) } else { body.clone() };
        self.send_envelope(self.http.post(&url).header("content-type", "application/json").body_text(body.to_string()))
            .await
    }

    /// Probes `/api/v1/health` first (accepting either raw `Health` JSON or a protocol `Envelope`),
    /// falling back to `POST /api/v1/server/health/get` when a server does not expose `GET /api/v1/health`.
    pub async fn probe_health(&self) -> Result<Health, Failure> {
        let url = self.url("/api/v1/health");
        let response = attach_headers(self.http.get(&url).header("accept", "application/json"), self.token.as_ref())
            .send()
            .await
            .map_err(|e| unreachable(&self.server, e))?;
        let status = response.status();
        let text = response.text().await.map_err(|e| unreachable(&self.server, e))?;
        if matches!(status, 404 | 405) {
            return self.ask::<ops::ServerHealthGet>(&()).await;
        }
        if status >= 300 {
            return Err(failure_of(status, &text));
        }
        if let Ok(env) = serde_json::from_str::<Envelope>(&text) {
            if env.biz_code == 0 {
                if let Some(data) = env.data
                    && let Ok(health) = serde_json::from_value::<Health>(data)
                {
                    return Ok(health);
                }
                return Ok(Health {
                    ok: true,
                    version: String::new(),
                });
            }
            return Err(failure_of(status, &text));
        }
        if let Ok(health) = serde_json::from_str::<Health>(&text) {
            return Ok(health);
        }
        if let Ok(val) = serde_json::from_str::<Value>(&text) {
            let ok = val.get("ok").and_then(Value::as_bool).unwrap_or(true);
            let version = val.get("version").and_then(Value::as_str).unwrap_or_default().to_string();
            return Ok(Health { ok, version });
        }
        Err(decode_failure("invalid health response"))
    }

    /// Fetches raw response text from a `GET` endpoint.
    pub async fn get_text(&self, path: &str) -> Result<String, Failure> {
        let url = self.url(path);
        attach_headers(self.http.get(&url).header("accept", "application/json"), self.token.as_ref())
            .send_text()
            .await
            .map_err(|err| self.map_http_err(err))
    }

    /// Fetches raw JSON from a `GET` endpoint (e.g. `/api/v1/slice/<name>?once=1`).
    pub async fn get_json<T: DeserializeOwned>(&self, path: &str) -> Result<T, Failure> {
        serde_json::from_str(&self.get_text(path).await?).map_err(decode_failure)
    }

    /// Fetches a single typed slice snapshot via `GET /api/v1/slice/<name>?once=1`.
    pub async fn slice<T: DeserializeOwned>(&self, kind: SliceKind) -> Result<T, Failure> {
        self.get_json(&format!("/api/v1/slice/{}?once=1", kind.as_str())).await
    }

    /// Executes a mutating op, or automatically runs its protocol `dry_run` preview op when `--dry-run` is set.
    pub async fn mutate<O: Op>(&self, command: &str, input: &O::Input, format: impl FnOnce(&O::Result) -> String) -> Done {
        if self.dry_run {
            let Some(preview_op) = vibevalley_protocol::endpoint(O::NAME).and_then(|e| e.dry_run) else {
                return Err(no_dry_run(command));
            };
            let payload = serde_json::to_value(input).unwrap_or(Value::Null);
            let raw = self.ask_raw(preview_op, &payload).await?;
            let preview: Preview = serde_json::from_value(raw).map_err(decode_failure)?;
            self.output.show(&preview, |p| p.does.join("\n"));
            return Ok(());
        }
        let result = self.ask::<O>(input).await?;
        self.output.show(&result, format);
        Ok(())
    }

    /// Downloads raw bytes from a `GET` endpoint (e.g. `/api/v1/attachment/{id}`).
    pub async fn get_bytes(&self, path: &str) -> Result<(Vec<u8>, Option<String>), Failure> {
        let url = self.url(path);
        let mut response = attach_headers(self.http.get(&url), self.token.as_ref())
            .send()
            .await
            .map_err(|e| unreachable(&self.server, e))?
            .ok()
            .await
            .map_err(|err| self.map_http_err(err))?;
        let content_type = response.header("content-type").map(ToString::to_string);
        if let Some(len) = response.content_length()
            && len > MAX_DOWNLOAD_BYTES
        {
            return Err(unreachable(&self.server, "response body exceeded 512 MiB limit"));
        }
        let mut bytes = Vec::new();
        while let Some(chunk) = response.chunk().await.map_err(|e| unreachable(&self.server, e))? {
            if (bytes.len() as u64).saturating_add(chunk.len() as u64) > MAX_DOWNLOAD_BYTES {
                return Err(unreachable(&self.server, "response body exceeded 512 MiB limit"));
            }
            bytes.extend_from_slice(&chunk);
        }
        Ok((bytes, content_type))
    }

    /// Streams binary bytes to a `PUT` endpoint and decodes its JSON `Envelope`.
    pub async fn put_bytes<T: DeserializeOwned>(&self, path: &str, content_type: &str, bytes: &[u8]) -> Result<T, Failure> {
        let url = self.url(path);
        let data = self
            .send_envelope(self.http.put(&url).header("content-type", content_type).body_bytes(bytes.to_vec()))
            .await?;
        serde_json::from_value(data).map_err(decode_failure)
    }

    /// Reads server-sent events from `path`, calling `on` with each event's `data` payload until `on` returns `Ok(false)` or `timeout` elapses.
    pub async fn sse(&self, path: &str, timeout: Option<Duration>, mut on: impl AsyncFnMut(&str) -> Result<bool, Failure>) -> Done {
        let stream = async {
            let url = self.url(path);
            let response = attach_headers(self.http.get(&url).header("accept", "text/event-stream"), self.token.as_ref())
                .send()
                .await
                .map_err(|e| unreachable(&self.server, e))?
                .ok()
                .await
                .map_err(|err| self.map_http_err(err))?;
            let mut events = response.into_sse_stream();
            while let Some(ev) = events.next_event().await.map_err(|_| unreachable(&self.server, "stream ended"))? {
                if !ev.data.is_empty() && !on(&ev.data).await? {
                    return Ok(());
                }
            }
            Err(unreachable(&self.server, "stream ended"))
        };

        match timeout {
            Some(dur) => vibevalley_kit::task::timeout(dur, stream)
                .await
                .map_err(|_| Failure::new(exit::OTHER, "Timeout", "timed out waiting for server event"))?,
            None => stream.await,
        }
    }
}

fn decode_envelope(status: u16, text: &str) -> Result<Value, Failure> {
    match serde_json::from_str::<Envelope>(text) {
        Ok(env) if env.biz_code == 0 && status < 300 => Ok(env.data.unwrap_or(Value::Null)),
        _ => Err(failure_of(status, text)),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_auth() -> AuthConfig {
        AuthConfig {
            server: "http://100.64.0.5:8890".into(),
            token: Secret::new("vv_dev_stored_token_123456"),
            device_id: "dev_1".into(),
            device_name: "laptop".into(),
            server_name: Some("Mac Studio".into()),
            scope: Some("remote:default".into()),
        }
    }

    #[test]
    fn detects_loopback_servers_for_no_proxy() {
        use vibevalley_kit::net::is_loopback_url;
        assert!(is_loopback_url("http://127.0.0.1:8790"));
        assert!(is_loopback_url("http://127.0.0.1:8790/"));
        assert!(is_loopback_url("http://localhost:8790"));
        assert!(is_loopback_url("http://LOCALHOST:8790"));
        assert!(is_loopback_url("http://[::1]:8790"));
        assert!(!is_loopback_url("https://api.example.com"));
        assert!(!is_loopback_url("http://192.168.1.5:8790"));
    }

    #[test]
    fn target_resolution_precedence_and_token_isolation() {
        let auth = sample_auth();
        let fallback = "http://127.0.0.1:8790".to_string();
        let announced = AnnouncedServer {
            url: "http://127.0.0.1:8791".into(),
            pid: 42,
            token: Some(Secret::new("vv_local_announced_token")),
        };

        // 1. Default: auth.json beats server.json and attaches stored token.
        let r = resolve_target(TargetInputs {
            stored_auth: Some(&auth),
            announced_server: Some(&announced),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server, "http://100.64.0.5:8890");
        assert_eq!(r.server_source, ServerSource::AuthFile);
        assert_eq!(r.token.as_ref().map(Secret::expose), Some("vv_dev_stored_token_123456"));
        assert_eq!(r.token_source, TokenSource::AuthFile);

        // 2. Without auth.json: server.json beats default fallback and attaches its local token.
        let r = resolve_target(TargetInputs {
            announced_server: Some(&announced),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server, "http://127.0.0.1:8791");
        assert_eq!(r.server_source, ServerSource::ServerJson);
        assert_eq!(r.token.as_ref().map(Secret::expose), Some("vv_local_announced_token"));
        assert_eq!(r.token_source, TokenSource::ServerJson);

        // 2b. Explicit VIBEVALLEY_SERVER matching server.json also attaches local token, while a different server never does.
        let r = resolve_target(TargetInputs {
            env_server: Some("http://127.0.0.1:8791/".into()),
            announced_server: Some(&announced),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server_source, ServerSource::Env);
        assert_eq!(r.token.as_ref().map(Secret::expose), Some("vv_local_announced_token"));
        assert_eq!(r.token_source, TokenSource::ServerJson);

        let r = resolve_target(TargetInputs {
            flag_server: Some("http://127.0.0.1:9999".into()),
            announced_server: Some(&announced),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.token, None);
        assert_eq!(r.token_source, TokenSource::None);

        // 3. --server matching normalized auth.json server keeps stored token.
        let r = resolve_target(TargetInputs {
            flag_server: Some("HTTP://100.64.0.5:8890/".into()),
            stored_auth: Some(&auth),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server, "http://100.64.0.5:8890");
        assert_eq!(r.server_source, ServerSource::Flag);
        assert_eq!(r.token.as_ref().map(Secret::expose), Some("vv_dev_stored_token_123456"));
        assert_eq!(r.token_source, TokenSource::AuthFile);

        // 4. --server differing from auth.json NEVER leaks stored token!
        let r = resolve_target(TargetInputs {
            flag_server: Some("http://127.0.0.1:8790".into()),
            stored_auth: Some(&auth),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server, "http://127.0.0.1:8790");
        assert_eq!(r.server_source, ServerSource::Flag);
        assert_eq!(r.token, None);
        assert_eq!(r.token_source, TokenSource::None);

        // 5. VIBEVALLEY_SERVER differing from auth.json NEVER leaks stored token either!
        let r = resolve_target(TargetInputs {
            env_server: Some("https://100.64.0.5:8890".into()),
            stored_auth: Some(&auth),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server, "https://100.64.0.5:8890");
        assert_eq!(r.server_source, ServerSource::Env);
        assert_eq!(r.token, None);
        assert_eq!(r.token_source, TokenSource::None);

        // 6. --token > VIBEVALLEY_REMOTE_TOKEN > auth.json; explicit token attaches even to a different --server.
        let r = resolve_target(TargetInputs {
            flag_server: Some("http://other.host:8890".into()),
            env_server: Some("http://env.host:8890".into()),
            flag_token: Some(Secret::new("vv_dev_flag_tok")),
            env_token: Some(Secret::new("vv_dev_env_tok")),
            stored_auth: Some(&auth),
            fallback: fallback.clone(),
            ..Default::default()
        });
        assert_eq!(r.server, "http://other.host:8890");
        assert_eq!(r.server_source, ServerSource::Flag);
        assert_eq!(r.token.as_ref().map(Secret::expose), Some("vv_dev_flag_tok"));
        assert_eq!(r.token_source, TokenSource::Flag);

        let r = resolve_target(TargetInputs {
            flag_server: Some("http://other.host:8890".into()),
            env_token: Some(Secret::new("vv_dev_env_tok")),
            stored_auth: Some(&auth),
            fallback,
            ..Default::default()
        });
        assert_eq!(r.token.as_ref().map(Secret::expose), Some("vv_dev_env_tok"));
        assert_eq!(r.token_source, TokenSource::Env);
    }

    async fn spawn_mock(
        router: vibevalley_kit::web::Router,
    ) -> (std::net::SocketAddr, vibevalley_kit::sync::CancellationToken, vibevalley_kit::sync::DropGuard) {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        let cancel = vibevalley_kit::sync::CancellationToken::new();
        let guard = cancel.clone().drop_guard();
        let shutdown = cancel.clone();
        vibevalley_kit::task::spawn(async move {
            let _ = vibevalley_kit::web::serve(listener, router)
                .with_graceful_shutdown(shutdown.cancelled_owned())
                .await;
        });
        (addr, cancel, guard)
    }

    #[tokio::test]
    async fn sse_streams_multiline_events_and_enforces_timeout_with_bearer_header() {
        use vibevalley_kit::web::http::HeaderMap;
        use vibevalley_kit::web::response::sse::{Event, Sse};
        use vibevalley_kit::web::routing::get;

        let (auth_tx, auth_rx) = std::sync::mpsc::channel::<Option<String>>();
        let stream_cancel = vibevalley_kit::sync::CancellationToken::new();
        let stream_cancel_for_route = stream_cancel.clone();
        let router = vibevalley_kit::web::Router::new().route(
            "/events",
            get(move |headers: HeaderMap| {
                let auth = headers.get("authorization").and_then(|v| v.to_str().ok()).map(ToString::to_string);
                let _ = auth_tx.send(auth);
                let cancel = stream_cancel_for_route.clone();
                let stream = vibevalley_kit::stream::unfold((true, cancel), |(first, cancel)| async move {
                    if first {
                        Some((Ok::<_, std::convert::Infallible>(Event::default().data("line-1\nline-2")), (false, cancel)))
                    } else {
                        cancel.cancelled().await;
                        None
                    }
                });
                async move { Sse::new(stream) }
            }),
        );
        let (addr, _cancel, _guard) = spawn_mock(router).await;
        let _stream_guard = stream_cancel.drop_guard();

        let client = Client::from_parts(ClientParts {
            home: PathBuf::from("/tmp"),
            flag_server: Some(format!("http://{addr}")),
            flag_token: Some(Secret::new("vv_dev_sse_token_1234")),
            ..Default::default()
        });
        let mut seen = Vec::new();
        let err = client
            .sse("/events", Some(Duration::from_millis(120)), async |payload| {
                seen.push(payload.to_string());
                Ok(true)
            })
            .await
            .unwrap_err();
        let captured_auth = auth_rx.recv_timeout(Duration::from_secs(2)).unwrap();
        assert_eq!(
            captured_auth.as_deref(),
            Some("Bearer vv_dev_sse_token_1234"),
            "SSE request missing Bearer header"
        );
        assert_eq!(seen, vec!["line-1\nline-2"]);
        assert_eq!((err.code, err.tag.as_str()), (exit::OTHER, "Timeout"));
    }

    #[tokio::test]
    async fn api_download_and_upload_attach_bearer_header() {
        use vibevalley_kit::web::http::{HeaderMap, StatusCode, Uri, header};

        let (req_tx, req_rx) = std::sync::mpsc::channel::<Option<String>>();
        let router = vibevalley_kit::web::Router::new().fallback(move |uri: Uri, headers: HeaderMap| {
            let req_tx = req_tx.clone();
            async move {
                let auth = headers.get(header::AUTHORIZATION).and_then(|v| v.to_str().ok()).map(ToString::to_string);
                let _ = req_tx.send(auth);
                let (content_type, body) = match uri.path() {
                    "/api/v1/server/health/get" => ("application/json", r#"{"bizCode":0,"message":"ok","data":{"ok":true}}"#),
                    "/api/v1/health" => ("application/json", r#"{"ok":true}"#),
                    "/api/v1/attachment/att-1" => ("application/octet-stream", "hello"),
                    _ => ("application/json", r#"{"bizCode":0,"message":"ok","data":{"ok":true}}"#),
                };
                (StatusCode::OK, [(header::CONTENT_TYPE, content_type)], body)
            }
        });
        let (addr, _cancel, _guard) = spawn_mock(router).await;

        let client = Client::from_parts(ClientParts {
            home: PathBuf::from("/tmp"),
            flag_server: Some(format!("http://{addr}")),
            flag_token: Some(Secret::new("vv_dev_all_paths_token")),
            ..Default::default()
        });

        let _ = client.ask_raw("server.health.get", &json!({})).await.unwrap();
        let _: Value = client.get_json("/api/v1/health").await.unwrap();
        let (bytes, _) = client.get_bytes("/api/v1/attachment/att-1").await.unwrap();
        assert_eq!(bytes, b"hello");
        let _: Value = client
            .put_bytes("/api/v1/media/input/in-1/content", "application/octet-stream", b"abc")
            .await
            .unwrap();

        for i in 0..4 {
            let auth = req_rx.recv_timeout(Duration::from_secs(2)).unwrap();
            assert_eq!(auth.as_deref(), Some("Bearer vv_dev_all_paths_token"), "request #{i} missing Bearer header");
        }
    }
}

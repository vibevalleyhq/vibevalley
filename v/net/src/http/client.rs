use std::net::SocketAddr;
use std::pin::Pin;
use std::sync::OnceLock;
use std::time::Duration;

use futures_util::{Stream, TryStreamExt as _};
use serde::Serialize;
use serde::de::DeserializeOwned;
use tokio_util::sync::CancellationToken;

use super::sse::{SseDriveError, SseEvent, SseStream, drive_sse_events, drive_sse_lines};
pub use crate::net::outbound::install_tls;
use v_core::core::IntoBearer;
use v_core::core::resilience::{RetryPolicy, parse_retry_after, sleep_cancelable};
use v_core::core::secret::global_redactor;
use v_core::sync::IntoCancelToken;

/// Default maximum response body size enforced by [`Response::bytes`], [`Response::text`], and [`Response::json`] (4 MiB).
pub const DEFAULT_MAX_BODY_BYTES: usize = 4 * 1024 * 1024;

/// Default maximum error response body prefix captured by [`Response::ok`] (8 KiB).
pub const DEFAULT_MAX_ERR_BODY_BYTES: usize = 8 * 1024;

fn scrub(raw: String) -> String {
    let mut count = 0;
    global_redactor().redact_owned(raw, &mut count)
}

fn format_status_body(body: &str) -> String {
    if body.is_empty() { String::new() } else { format!(": {body}") }
}

/// HTTP verb used by [`Client::request`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Method {
    Get,
    Post,
    Put,
    Patch,
    Delete,
    Head,
}

impl Method {
    fn to_reqwest(self) -> reqwest::Method {
        match self {
            Self::Get => reqwest::Method::GET,
            Self::Post => reqwest::Method::POST,
            Self::Put => reqwest::Method::PUT,
            Self::Patch => reqwest::Method::PATCH,
            Self::Delete => reqwest::Method::DELETE,
            Self::Head => reqwest::Method::HEAD,
        }
    }
}

/// Errors produced by [`Client`], [`RequestBuilder`], and [`Response`].
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum HttpError {
    #[error("request cancelled")]
    Cancelled,
    #[error("request timed out")]
    Timeout,
    #[error("redirect refused: {0}")]
    Redirect(String),
    #[error("response body exceeds maximum size of {max_bytes} bytes")]
    BodyTooLarge { max_bytes: usize },
    #[error("failed to decode HTTP payload: {0}")]
    Decode(String),
    #[error("HTTP {status}{}", format_status_body(body))]
    Status { status: u16, body: String, retry_after: Option<Duration> },
    #[error("{message}")]
    Transport { message: String, retryable: bool },
}

impl HttpError {
    pub(crate) fn from_reqwest(err: reqwest::Error) -> Self {
        if err.is_timeout() {
            return Self::Timeout;
        }
        if err.is_redirect() {
            return Self::Redirect(scrub(err.to_string()));
        }
        let retryable = !err.is_builder() && (err.is_connect() || err.is_request() || err.is_body());
        Self::Transport {
            message: scrub(err.to_string()),
            retryable,
        }
    }

    pub fn is_cancelled(&self) -> bool {
        matches!(self, Self::Cancelled)
    }

    pub fn is_timeout(&self) -> bool {
        matches!(self, Self::Timeout)
    }

    pub fn is_redirect(&self) -> bool {
        matches!(self, Self::Redirect(_))
    }

    pub fn status_code(&self) -> Option<u16> {
        match self {
            Self::Status { status, .. } => Some(*status),
            _ => None,
        }
    }

    pub fn retry_after(&self) -> Option<Duration> {
        match self {
            Self::Status { retry_after, .. } => *retry_after,
            _ => None,
        }
    }

    pub fn is_retryable(&self) -> bool {
        match self {
            Self::Timeout => true,
            Self::Status { status, .. } => RetryPolicy::is_retryable_status(*status),
            Self::Transport { retryable, .. } => *retryable,
            Self::Cancelled | Self::Redirect(_) | Self::BodyTooLarge { .. } | Self::Decode(_) => false,
        }
    }
}

/// Shared pooled outbound [`Client`] with `ring` TLS installed and automatic redirects disabled.
pub fn client() -> Client {
    static SHARED: OnceLock<Client> = OnceLock::new();
    SHARED
        .get_or_init(|| Client::builder().redirect_none().build().expect("kit::http::client"))
        .clone()
}

/// Shared pooled loopback [`Client`] bypassing system HTTP proxies (`no_proxy`) and redirects.
pub fn loopback_client() -> Client {
    static LOOPBACK: OnceLock<Client> = OnceLock::new();
    LOOPBACK
        .get_or_init(|| Client::builder().no_proxy().redirect_none().build().expect("kit::http::loopback_client"))
        .clone()
}

/// Fluent builder for [`Client`], installing the `ring` TLS crypto provider automatically.
pub struct ClientBuilder {
    inner: reqwest::ClientBuilder,
    max_body_bytes: usize,
    max_err_body_bytes: usize,
}

impl ClientBuilder {
    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.inner = self.inner.timeout(timeout);
        self
    }

    pub fn connect_timeout(mut self, timeout: Duration) -> Self {
        self.inner = self.inner.connect_timeout(timeout);
        self
    }

    pub fn redirect_none(mut self) -> Self {
        self.inner = self.inner.redirect(reqwest::redirect::Policy::none());
        self
    }

    pub fn redirect_https_only(mut self, max_hops: usize) -> Self {
        let policy = reqwest::redirect::Policy::custom(move |attempt| {
            if attempt.previous().len() >= max_hops {
                return attempt.error("too many redirects");
            }
            if attempt.url().scheme() != "https" {
                return attempt.error("redirect to non-https URL refused");
            }
            attempt.follow()
        });
        self.inner = self.inner.redirect(policy);
        self
    }

    pub fn redirect_custom_local_disabled(mut self, local_http: bool, max_hops: usize) -> Self {
        let policy = reqwest::redirect::Policy::custom(move |attempt| {
            if local_http {
                return attempt.error("redirects are disabled for local loopback feeds");
            }
            if attempt.previous().len() >= max_hops {
                return attempt.error("too many redirects");
            }
            if attempt.url().scheme() != "https" {
                return attempt.error("redirect to non-https URL refused");
            }
            attempt.follow()
        });
        self.inner = self.inner.redirect(policy);
        self
    }

    pub fn user_agent(mut self, ua: impl Into<String>) -> Self {
        self.inner = self.inner.user_agent(ua.into());
        self
    }

    pub fn no_proxy(mut self) -> Self {
        self.inner = self.inner.no_proxy();
        self
    }

    /// Overrides the default maximum response body size (default: 4 MiB).
    pub fn max_body(mut self, max_bytes: usize) -> Self {
        self.max_body_bytes = max_bytes;
        self
    }

    /// Overrides the default maximum error body prefix size captured by [`Response::ok`] (default: 8 KiB).
    pub fn max_err_body(mut self, max_bytes: usize) -> Self {
        self.max_err_body_bytes = max_bytes;
        self
    }

    pub fn build(self) -> Result<Client, HttpError> {
        let max_body_bytes = self.max_body_bytes;
        let max_err_body_bytes = self.max_err_body_bytes;
        self.inner
            .build()
            .map(|inner| Client {
                inner,
                max_body_bytes,
                max_err_body_bytes,
            })
            .map_err(HttpError::from_reqwest)
    }
}

/// Pooled HTTP client facade (`laravel::http` counterpart) hiding `reqwest` from domain crates.
#[derive(Clone, Debug)]
pub struct Client {
    inner: reqwest::Client,
    max_body_bytes: usize,
    max_err_body_bytes: usize,
}

impl Client {
    #[allow(clippy::disallowed_methods, reason = "v HTTP facade")]
    pub fn builder() -> ClientBuilder {
        install_tls();
        ClientBuilder {
            inner: reqwest::Client::builder(),
            max_body_bytes: DEFAULT_MAX_BODY_BYTES,
            max_err_body_bytes: DEFAULT_MAX_ERR_BODY_BYTES,
        }
    }

    /// Builds a DNS-pinned public client bound to `addrs` with proxies and redirects disabled.
    pub fn pinned_public(host: &str, addrs: &[SocketAddr]) -> Result<Self, HttpError> {
        crate::net::outbound::pinned_public_client(host, addrs)
            .map(|inner| Self {
                inner,
                max_body_bytes: DEFAULT_MAX_BODY_BYTES,
                max_err_body_bytes: DEFAULT_MAX_ERR_BODY_BYTES,
            })
            .map_err(|err| HttpError::Transport {
                message: scrub(err.to_string()),
                retryable: false,
            })
    }

    pub fn request(&self, method: Method, url: impl AsRef<str>) -> RequestBuilder {
        RequestBuilder {
            client: self.inner.clone(),
            method: method.to_reqwest(),
            url: url.as_ref().to_owned(),
            query_pairs: Vec::new(),
            headers: Vec::new(),
            body: None,
            timeout: None,
            cancel: None,
            retry: None,
            max_body_bytes: self.max_body_bytes,
            max_err_body_bytes: self.max_err_body_bytes,
        }
    }

    pub fn get(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Get, url)
    }

    pub fn post(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Post, url)
    }

    pub fn put(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Put, url)
    }

    pub fn patch(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Patch, url)
    }

    pub fn delete(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Delete, url)
    }

    pub fn head(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Head, url)
    }
}

enum RequestPayload {
    Bytes(Vec<u8>),
    Json(Vec<u8>),
    InvalidJson(String),
}

#[derive(Clone, Copy)]
struct RetryConfig {
    policy: RetryPolicy,
    retry_status: fn(u16) -> bool,
}

/// Fluent outbound HTTP request builder supporting cancellation, retries, secrets, query pairs, and JSON bodies.
pub struct RequestBuilder {
    client: reqwest::Client,
    method: reqwest::Method,
    url: String,
    query_pairs: Vec<(String, String)>,
    headers: Vec<(String, String)>,
    body: Option<RequestPayload>,
    timeout: Option<Duration>,
    cancel: Option<CancellationToken>,
    retry: Option<RetryConfig>,
    max_body_bytes: usize,
    max_err_body_bytes: usize,
}

impl RequestBuilder {
    pub fn header(mut self, name: impl AsRef<str>, value: impl AsRef<str>) -> Self {
        self.headers.push((name.as_ref().to_owned(), value.as_ref().to_owned()));
        self
    }

    pub fn headers<K: AsRef<str>, V: AsRef<str>>(mut self, pairs: impl IntoIterator<Item = (K, V)>) -> Self {
        for (k, v) in pairs {
            self.headers.push((k.as_ref().to_owned(), v.as_ref().to_owned()));
        }
        self
    }

    /// Attaches an `Authorization: Bearer <token>` header when `token` is non-empty after trimming.
    pub fn bearer(self, token: impl IntoBearer) -> Self {
        match token.as_bearer() {
            Some(tok) => self.header("authorization", format!("Bearer {tok}")),
            None => self,
        }
    }

    pub fn query<K: AsRef<str>, V: AsRef<str>>(mut self, pairs: &[(K, V)]) -> Self {
        for (k, v) in pairs {
            self.query_pairs.push((k.as_ref().to_owned(), v.as_ref().to_owned()));
        }
        self
    }

    pub fn json<T: Serialize + ?Sized>(mut self, value: &T) -> Self {
        self.body = Some(match serde_json::to_vec(value) {
            Ok(bytes) => RequestPayload::Json(bytes),
            Err(e) => RequestPayload::InvalidJson(scrub(e.to_string())),
        });
        self
    }

    pub fn body_bytes(mut self, bytes: impl Into<Vec<u8>>) -> Self {
        self.body = Some(RequestPayload::Bytes(bytes.into()));
        self
    }

    pub fn body_text(self, text: impl Into<String>) -> Self {
        self.body_bytes(text.into().into_bytes())
    }

    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.timeout = Some(timeout);
        self
    }

    /// Overrides the maximum response body size for this request.
    pub fn max_body(mut self, max_bytes: usize) -> Self {
        self.max_body_bytes = max_bytes;
        self
    }

    /// Overrides the maximum error response body prefix captured by [`Response::ok`].
    pub fn max_err_body(mut self, max_bytes: usize) -> Self {
        self.max_err_body_bytes = max_bytes;
        self
    }

    pub fn cancel(mut self, token: impl IntoCancelToken) -> Self {
        self.cancel = token.into_cancel_token();
        self
    }

    /// Retries retryable transport errors and 408/429/500/502/503/504 responses, honoring `Retry-After` and cancellation.
    pub fn retry(mut self, policy: RetryPolicy) -> Self {
        self.retry = Some(RetryConfig {
            policy,
            retry_status: RetryPolicy::is_retryable_status,
        });
        self
    }

    /// Retries retryable transport errors and statuses matching `retry_status`, honoring `Retry-After` and cancellation.
    pub fn retry_on(mut self, policy: RetryPolicy, retry_status: fn(u16) -> bool) -> Self {
        self.retry = Some(RetryConfig { policy, retry_status });
        self
    }

    fn resolve_url(&self) -> Result<String, HttpError> {
        if self.query_pairs.is_empty() {
            return Ok(self.url.clone());
        }
        let mut parsed = url::Url::parse(&self.url).map_err(|e| HttpError::Transport {
            message: scrub(format!("invalid request URL: {e}")),
            retryable: false,
        })?;
        parsed.query_pairs_mut().extend_pairs(&self.query_pairs);
        Ok(parsed.into())
    }

    fn build_reqwest(&self, final_url: &str, body_bytes: Option<Vec<u8>>, is_json: bool) -> reqwest::RequestBuilder {
        let mut req = self.client.request(self.method.clone(), final_url);
        if let Some(timeout) = self.timeout {
            req = req.timeout(timeout);
        }
        let has_content_type = self.headers.iter().any(|(k, _)| k.eq_ignore_ascii_case("content-type"));
        for (k, v) in &self.headers {
            req = req.header(k.as_str(), v.as_str());
        }
        if is_json && !has_content_type {
            req = req.header("content-type", "application/json");
        }
        if let Some(bytes) = body_bytes {
            req = req.body(bytes);
        }
        req
    }

    async fn send_once(req: reqwest::RequestBuilder, cancel: Option<&CancellationToken>) -> Result<reqwest::Response, HttpError> {
        match cancel {
            Some(token) => tokio::select! {
                biased;
                () = token.cancelled() => Err(HttpError::Cancelled),
                res = req.send() => res.map_err(HttpError::from_reqwest),
            },
            None => req.send().await.map_err(HttpError::from_reqwest),
        }
    }

    async fn sleep_backoff(delay: Duration, cancel: Option<&CancellationToken>) -> bool {
        match cancel {
            Some(token) => sleep_cancelable(delay, token).await,
            None => {
                if !delay.is_zero() {
                    tokio::time::sleep(delay).await;
                }
                true
            }
        }
    }

    pub async fn send(self) -> Result<Response, HttpError> {
        if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(HttpError::Cancelled);
        }

        let final_url = self.resolve_url()?;
        let (body_bytes, is_json) = match &self.body {
            Some(RequestPayload::Json(bytes)) => (Some(bytes.as_slice()), true),
            Some(RequestPayload::InvalidJson(msg)) => return Err(HttpError::Decode(msg.clone())),
            Some(RequestPayload::Bytes(bytes)) => (Some(bytes.as_slice()), false),
            None => (None, false),
        };

        let Some(cfg) = self.retry else {
            let owned_body = body_bytes.map(<[u8]>::to_vec);
            let req = self.build_reqwest(&final_url, owned_body, is_json);
            let resp = Self::send_once(req, self.cancel.as_ref()).await?;
            return Ok(Response {
                inner: resp,
                cancel: self.cancel,
                max_body_bytes: self.max_body_bytes,
                max_err_body_bytes: self.max_err_body_bytes,
            });
        };

        let mut backoff = cfg.policy.backoff();
        loop {
            if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
                return Err(HttpError::Cancelled);
            }
            let req = self.build_reqwest(&final_url, body_bytes.map(<[u8]>::to_vec), is_json);
            match Self::send_once(req, self.cancel.as_ref()).await {
                Ok(resp) => {
                    let status = resp.status().as_u16();
                    if (cfg.retry_status)(status)
                        && let Some(base_delay) = backoff.next()
                    {
                        let retry_after = resp.headers().get("retry-after").and_then(|v| v.to_str().ok()).and_then(parse_retry_after);
                        drop(resp);
                        let delay = RetryPolicy::resolve_delay(base_delay, retry_after);
                        if !Self::sleep_backoff(delay, self.cancel.as_ref()).await {
                            return Err(HttpError::Cancelled);
                        }
                        continue;
                    }
                    return Ok(Response {
                        inner: resp,
                        cancel: self.cancel,
                        max_body_bytes: self.max_body_bytes,
                        max_err_body_bytes: self.max_err_body_bytes,
                    });
                }
                Err(err) => {
                    if err.is_retryable()
                        && let Some(delay) = backoff.next()
                    {
                        if !Self::sleep_backoff(delay, self.cancel.as_ref()).await {
                            return Err(HttpError::Cancelled);
                        }
                        continue;
                    }
                    return Err(err);
                }
            }
        }
    }

    /// Sends the request, enforces a 2xx response, and decodes a bounded JSON body.
    pub async fn send_json<T: DeserializeOwned>(self) -> Result<T, HttpError> {
        self.send().await?.ok_json().await
    }

    /// Sends the request, enforces a 2xx response, and reads a bounded UTF-8 text body.
    pub async fn send_text(self) -> Result<String, HttpError> {
        self.send().await?.ok_text().await
    }
}

/// Outbound HTTP response supporting default-bounded body reads and UTF-8-safe SSE streaming.
pub struct Response {
    inner: reqwest::Response,
    cancel: Option<CancellationToken>,
    max_body_bytes: usize,
    max_err_body_bytes: usize,
}

impl Response {
    pub fn status(&self) -> u16 {
        self.inner.status().as_u16()
    }

    pub fn is_success(&self) -> bool {
        self.inner.status().is_success()
    }

    pub fn is_redirection(&self) -> bool {
        self.inner.status().is_redirection()
    }

    pub fn header(&self, name: &str) -> Option<&str> {
        self.inner.headers().get(name).and_then(|v| v.to_str().ok())
    }

    pub fn retry_after(&self) -> Option<Duration> {
        self.header("retry-after").and_then(parse_retry_after)
    }

    pub fn content_length(&self) -> Option<u64> {
        self.inner.content_length()
    }

    /// Overrides the maximum response body size for this response.
    pub fn max_body(mut self, max_bytes: usize) -> Self {
        self.max_body_bytes = max_bytes;
        self
    }

    /// Reads the next raw body chunk, respecting any request cancellation token.
    pub async fn chunk(&mut self) -> Result<Option<Vec<u8>>, HttpError> {
        if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(HttpError::Cancelled);
        }
        let next = match &self.cancel {
            Some(token) => tokio::select! {
                biased;
                () = token.cancelled() => return Err(HttpError::Cancelled),
                res = self.inner.chunk() => res.map_err(HttpError::from_reqwest)?,
            },
            None => self.inner.chunk().await.map_err(HttpError::from_reqwest)?,
        };
        Ok(next.map(|b| b.to_vec()))
    }

    /// Reads the response body up to the configured `max_body` limit, failing fast as soon as it is exceeded.
    pub async fn bytes(mut self) -> Result<Vec<u8>, HttpError> {
        let max_bytes = self.max_body_bytes;
        let mut out = Vec::new();
        loop {
            if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
                return Err(HttpError::Cancelled);
            }
            let next = match &self.cancel {
                Some(token) => tokio::select! {
                    biased;
                    () = token.cancelled() => return Err(HttpError::Cancelled),
                    res = self.inner.chunk() => res.map_err(HttpError::from_reqwest)?,
                },
                None => self.inner.chunk().await.map_err(HttpError::from_reqwest)?,
            };
            let Some(chunk) = next else {
                return Ok(out);
            };
            if out.len().saturating_add(chunk.len()) > max_bytes {
                return Err(HttpError::BodyTooLarge { max_bytes });
            }
            out.extend_from_slice(&chunk);
        }
    }

    /// Reads up to `max_bytes` from the response body, truncating cleanly once `max_bytes` are buffered.
    pub async fn bytes_prefix(mut self, max_bytes: usize) -> Result<Vec<u8>, HttpError> {
        let mut out = Vec::new();
        while out.len() < max_bytes {
            if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
                return Err(HttpError::Cancelled);
            }
            let chunk_res = match &self.cancel {
                Some(token) => tokio::select! {
                    biased;
                    () = token.cancelled() => return Err(HttpError::Cancelled),
                    res = self.inner.chunk() => res,
                },
                None => self.inner.chunk().await,
            };
            match chunk_res {
                Ok(Some(chunk)) => {
                    let take = chunk.len().min(max_bytes - out.len());
                    out.extend_from_slice(&chunk[..take]);
                }
                Ok(None) => break,
                Err(err) => {
                    if out.is_empty() {
                        return Err(HttpError::from_reqwest(err));
                    }
                    break;
                }
            }
        }
        Ok(out)
    }

    /// Reads the response body as UTF-8 text bounded to the configured `max_body` limit.
    pub async fn text(self) -> Result<String, HttpError> {
        let bytes = self.bytes().await?;
        Ok(match String::from_utf8(bytes) {
            Ok(s) => s,
            Err(e) => String::from_utf8_lossy(e.as_bytes()).into_owned(),
        })
    }

    /// Reads and deserializes a JSON response body bounded to the configured `max_body` limit.
    pub async fn json<T: DeserializeOwned>(self) -> Result<T, HttpError> {
        let bytes = self.bytes().await?;
        serde_json::from_slice::<T>(&bytes).map_err(|e| HttpError::Decode(scrub(e.to_string())))
    }

    /// Returns `Ok(self)` if status is 2xx, otherwise reads up to `max_err_body` and returns [`HttpError::Status`].
    pub async fn ok(self) -> Result<Self, HttpError> {
        if self.is_success() {
            return Ok(self);
        }
        let status = self.status();
        let retry_after = self.retry_after();
        let max_err_bytes = self.max_err_body_bytes;
        let bytes = self.bytes_prefix(max_err_bytes).await.unwrap_or_default();
        let body = scrub(String::from_utf8_lossy(&bytes).trim().to_owned());
        Err(HttpError::Status { status, body, retry_after })
    }

    /// Enforces a 2xx status, then reads and deserializes a bounded JSON response body.
    pub async fn ok_json<T: DeserializeOwned>(self) -> Result<T, HttpError> {
        self.ok().await?.json().await
    }

    /// Enforces a 2xx status, then reads a bounded UTF-8 text response body.
    pub async fn ok_text(self) -> Result<String, HttpError> {
        self.ok().await?.text().await
    }

    /// Streams UTF-8-safe SSE lines until EOF, cancellation, or `on_line` returning `Ok(true)`.
    pub async fn sse_lines<F, E>(self, cancel: impl IntoCancelToken, on_line: F) -> Result<(), SseDriveError<E>>
    where
        F: FnMut(&str) -> Result<bool, E>,
    {
        let token = cancel.into_cancel_token().unwrap_or_default();
        drive_sse_lines(self, &token, on_line).await
    }

    /// Streams decoded [`SseEvent`] frames until EOF, cancellation, or `on_event` returning `Ok(true)`.
    pub async fn sse_events<F, E>(self, cancel: impl IntoCancelToken, on_event: F) -> Result<(), SseDriveError<E>>
    where
        F: FnMut(SseEvent) -> Result<bool, E>,
    {
        let token = cancel.into_cancel_token().unwrap_or_default();
        drive_sse_events(self, &token, on_event).await
    }

    pub fn into_sse_stream(self) -> SseStream {
        let (chunks, cancel) = self.into_parts();
        SseStream::new(chunks, cancel)
    }

    pub fn into_bytes_stream(self) -> ByteChunkStream {
        self.into_parts().0
    }

    pub(crate) fn into_parts(self) -> (ByteChunkStream, Option<CancellationToken>) {
        let stream = self.inner.bytes_stream().map_ok(|b| b.to_vec()).map_err(HttpError::from_reqwest);
        (Box::pin(stream), self.cancel)
    }
}

pub type ByteChunkStream = Pin<Box<dyn Stream<Item = Result<Vec<u8>, HttpError>> + Send>>;

#[cfg(test)]
mod tests {
    use serde::Deserialize;
    use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
    use tokio::net::TcpListener;

    use super::*;

    #[derive(Debug, Deserialize, PartialEq, Eq)]
    struct EchoResp {
        ok: bool,
    }

    #[tokio::test]
    async fn client_handles_bearer_secret_query_bounded_json_and_sse_lines() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        let server = tokio::spawn(async move {
            // 1. JSON + bearer_secret + query + Retry-After header
            let (mut s1, _) = listener.accept().await.unwrap();
            let mut buf = [0u8; 2048];
            let n = s1.read(&mut buf).await.unwrap();
            let req = String::from_utf8_lossy(&buf[..n]);
            assert!(req.contains("GET /v1/echo?q=rust&limit=2 HTTP/1.1"));
            assert!(req.to_ascii_lowercase().contains("authorization: bearer sec_tok_123456"));
            let body = br#"{"ok":true}"#;
            let hdr = format!(
                "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nRetry-After: 3\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                body.len()
            );
            s1.write_all(hdr.as_bytes()).await.unwrap();
            s1.write_all(body).await.unwrap();
            let _ = s1.shutdown().await;

            // 2. Oversized body rejected by bytes_bounded
            let (mut s2, _) = listener.accept().await.unwrap();
            let _ = s2.read(&mut buf).await.unwrap();
            s2.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 16\r\nConnection: close\r\n\r\n0123456789abcdef")
                .await
                .unwrap();
            let _ = s2.shutdown().await;

            // 3. Chunked UTF-8 split SSE stream
            let (mut s3, _) = listener.accept().await.unwrap();
            let _ = s3.read(&mut buf).await.unwrap();
            let sse = "data: 你好世界\n\ndata: [DONE]\n\n".as_bytes();
            let split = 9; // splits inside multi-byte UTF-8 sequence
            s3.write_all(b"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n")
                .await
                .unwrap();
            s3.write_all(&sse[..split]).await.unwrap();
            s3.flush().await.unwrap();
            s3.write_all(&sse[split..]).await.unwrap();
            let _ = s3.shutdown().await;
        });

        let http = loopback_client();
        let secret = v_core::core::Secret::new("  sec_tok_123456  ");
        let resp = http
            .get(format!("http://{addr}/v1/echo"))
            .query(&[("q", "rust"), ("limit", "2")])
            .bearer(&secret)
            .timeout(Duration::from_secs(5))
            .send()
            .await
            .unwrap();
        assert_eq!(resp.status(), 200);
        assert!(resp.is_success());
        assert_eq!(resp.retry_after(), Some(Duration::from_secs(3)));
        assert_eq!(resp.json::<EchoResp>().await.unwrap(), EchoResp { ok: true });

        let resp2 = http.get(format!("http://{addr}/big")).max_body(8).send().await.unwrap();
        assert_eq!(resp2.bytes().await, Err(HttpError::BodyTooLarge { max_bytes: 8 }));

        let resp3 = http.get(format!("http://{addr}/sse")).send().await.unwrap();
        let cancel = CancellationToken::new();
        let mut lines = Vec::new();
        resp3
            .sse_lines(&cancel, |line| {
                if !line.is_empty() {
                    lines.push(line.to_owned());
                }
                Ok::<bool, &'static str>(line == "data: [DONE]")
            })
            .await
            .unwrap();
        assert_eq!(lines, vec!["data: 你好世界", "data: [DONE]"]);

        server.await.unwrap();
    }

    #[tokio::test]
    async fn retry_headers_ensure_success_and_send_json_work_end_to_end() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        let server = tokio::spawn(async move {
            let mut buf = [0u8; 2048];
            // Attempt 1: 503 retryable
            let (mut s1, _) = listener.accept().await.unwrap();
            let n = s1.read(&mut buf).await.unwrap();
            let req = String::from_utf8_lossy(&buf[..n]);
            assert!(req.to_ascii_lowercase().contains("x-one: 1"));
            assert!(req.to_ascii_lowercase().contains("x-two: 2"));
            s1.write_all(b"HTTP/1.1 503 Service Unavailable\r\nContent-Length: 4\r\nConnection: close\r\n\r\nbusy")
                .await
                .unwrap();
            let _ = s1.shutdown().await;

            // Attempt 2: 200 OK JSON
            let (mut s2, _) = listener.accept().await.unwrap();
            let _ = s2.read(&mut buf).await.unwrap();
            let body = br#"{"ok":true}"#;
            let hdr = format!(
                "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                body.len()
            );
            s2.write_all(hdr.as_bytes()).await.unwrap();
            s2.write_all(body).await.unwrap();
            let _ = s2.shutdown().await;

            // Non-retryable 404 -> HttpError::Status
            let (mut s3, _) = listener.accept().await.unwrap();
            let _ = s3.read(&mut buf).await.unwrap();
            s3.write_all(b"HTTP/1.1 404 Not Found\r\nContent-Length: 7\r\nConnection: close\r\n\r\nmissing")
                .await
                .unwrap();
            let _ = s3.shutdown().await;
        });

        let http = loopback_client();
        let policy = RetryPolicy::new(2, Duration::from_millis(5), Duration::from_millis(10));
        let echoed: EchoResp = http
            .get(format!("http://{addr}/retry"))
            .headers([("X-One", "1"), ("X-Two", "2")])
            .retry(policy)
            .send_json()
            .await
            .unwrap();
        assert_eq!(echoed, EchoResp { ok: true });

        let err = http.get(format!("http://{addr}/missing")).retry(policy).send_text().await.unwrap_err();
        assert_eq!(err.status_code(), Some(404));
        assert!(!err.is_retryable());
        assert_eq!(err.to_string(), "HTTP 404: missing");

        server.await.unwrap();
    }
}

use std::sync::Arc;

use serde_json::Value;
use v_core::core::resilience::RetryPolicy;
use v_core::time::DurationExt;
use v_net::http::{Client, HttpError, Response, SseDriveError, SseEvent};

use crate::ai::stream::CancelToken;
use crate::{BrainError, Result};

const ERROR_BODY_MAX_BYTES: usize = 512 * 1024;

pub(crate) fn build_http_client() -> Client {
    Client::builder()
        .timeout(600.seconds())
        .max_err_body(ERROR_BODY_MAX_BYTES)
        .build()
        .expect("kit::http model client")
}

pub(crate) struct ProviderBase {
    pub(crate) base_url: String,
    pub(crate) key: Arc<dyn Fn() -> Option<String> + Send + Sync>,
    pub(crate) retry: RetryPolicy,
    pub(crate) client: Client,
}

impl ProviderBase {
    pub(crate) fn new(base_url: impl Into<String>, key: Arc<dyn Fn() -> Option<String> + Send + Sync>) -> Self {
        Self::with_client(base_url, key, build_http_client())
    }

    pub(crate) fn with_client(base_url: impl Into<String>, key: Arc<dyn Fn() -> Option<String> + Send + Sync>, client: Client) -> Self {
        Self {
            base_url: base_url.into().trim_end_matches('/').to_string(),
            key,
            retry: RetryPolicy::default(),
            client,
        }
    }

    pub(crate) fn resolve_key(&self, cancel: &CancelToken) -> Result<String> {
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
        (self.key)().filter(|k| !k.trim().is_empty()).ok_or(BrainError::NoKey)
    }

    pub(crate) async fn post_sse(&self, cancel: &CancelToken, url: &str, headers: &[(&str, &str)], body: &Value) -> Result<Response> {
        let resp = match self
            .client
            .post(url)
            .header("Accept", "text/event-stream")
            .headers(headers.iter().copied())
            .cancel(cancel.token())
            .json(body)
            .retry(self.retry)
            .send()
            .await
        {
            Ok(resp) => resp.ok().await,
            Err(err) => Err(err),
        };
        match resp {
            Ok(r) => Ok(r),
            Err(HttpError::Cancelled) => Err(BrainError::Cancelled),
            Err(HttpError::Status { status, body, .. }) => Err(classify_http_error(status, &body)),
            Err(err) => Err(BrainError::Network(err.to_string())),
        }
    }
}

macro_rules! impl_model_client {
    ($ty:ty) => {
        impl crate::ai::types::ModelClient for $ty {
            fn complete<'a>(
                &'a self,
                request: &'a crate::ai::types::ChatRequest,
                on: &'a mut (dyn FnMut(crate::ai::types::Delta) + Send),
            ) -> v_oar::BoxFuture<'a, crate::Result<crate::ai::types::Completion>> {
                Box::pin(async move { self.complete_request(request, &crate::ai::stream::CancelToken::never(), on).await })
            }

            fn complete_cancellable<'a>(
                &'a self,
                request: &'a crate::ai::types::ChatRequest,
                cancel: &'a crate::ai::stream::CancelToken,
                on: &'a mut (dyn FnMut(crate::ai::types::Delta) + Send),
            ) -> v_oar::BoxFuture<'a, crate::Result<crate::ai::types::Completion>> {
                Box::pin(self.complete_request(request, cancel, on))
            }
        }
    };
}
pub(crate) use impl_model_client;

pub(crate) fn error_message(text: &str) -> String {
    serde_json::from_str::<Value>(text)
        .ok()
        .and_then(|v| v.pointer("/error/message").and_then(Value::as_str).map(str::to_string))
        .unwrap_or_else(|| text.to_string())
}

pub(crate) fn classify_http_error(status: u16, text: &str) -> BrainError {
    let message = error_message(text);
    let lower = message.to_lowercase();
    if matches!(status, 400 | 413 | 422)
        && (lower.contains("context length")
            || lower.contains("context window")
            || lower.contains("prompt is too long")
            || lower.contains("exceeds the maximum")
            || text.contains("context_length_exceeded"))
    {
        BrainError::ContextOverflow(message)
    } else {
        BrainError::Model(format!("HTTP {status}: {message}"))
    }
}

pub(crate) async fn drive_sse_events(response: Response, cancel: &CancelToken, on_event: impl FnMut(SseEvent) -> Result<bool>) -> Result<()> {
    match response.sse_events(cancel.token(), on_event).await {
        Ok(()) => Ok(()),
        Err(SseDriveError::Transport(HttpError::Cancelled)) => Err(BrainError::Cancelled),
        Err(SseDriveError::Transport(err)) => Err(BrainError::Network(err.to_string())),
        Err(SseDriveError::Callback(err)) => Err(err),
    }
}

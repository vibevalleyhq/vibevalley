use std::time::Duration;

use serde_json::Value;
use vibevalley_kit::http::{Client, HttpError, Response, SseDriveError, SseEvent};

use crate::ai::retry::{RetryPolicy, sleep_interruptible};
use crate::ai::stream::CancelToken;
use crate::{BrainError, Result};

pub(crate) const ERROR_BODY_MAX_BYTES: usize = 512 * 1024;

pub(crate) fn build_http_client() -> Client {
    Client::builder().timeout(Duration::from_secs(600)).build().expect("kit::http model client")
}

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

pub(crate) async fn post_sse_with_retry(
    client: &Client,
    retry: RetryPolicy,
    cancel: &CancelToken,
    url: &str,
    headers: &[(&str, &str)],
    body: &Value,
) -> Result<Response> {
    let mut backoff = retry.backoff();
    loop {
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
        let mut req = client.post(url).header("Accept", "text/event-stream").cancel_opt(cancel.token());
        for (name, val) in headers {
            req = req.header(*name, *val);
        }
        let response = match req.json(body).send().await {
            Ok(r) => r,
            Err(HttpError::Cancelled) => return Err(BrainError::Cancelled),
            Err(err) => {
                let network = BrainError::Network(err.to_string());
                if RetryPolicy::is_retryable_error(&err)
                    && let Some(delay) = backoff.next()
                {
                    if !sleep_interruptible(delay, cancel).await {
                        return Err(BrainError::Cancelled);
                    }
                    continue;
                }
                return Err(network);
            }
        };
        let status = response.status();
        let retry_after = response.retry_after();
        if status >= 400 {
            let text = match response.text_bounded(ERROR_BODY_MAX_BYTES).await {
                Ok(t) => t,
                Err(HttpError::Cancelled) => return Err(BrainError::Cancelled),
                Err(_) if cancel.is_cancelled() => return Err(BrainError::Cancelled),
                Err(_) => String::new(),
            };
            let err = classify_http_error(status, &text);
            if RetryPolicy::is_retryable_status(status)
                && let Some(default_delay) = backoff.next()
            {
                let delay = RetryPolicy::resolve_delay(default_delay, retry_after);
                if !sleep_interruptible(delay, cancel).await {
                    return Err(BrainError::Cancelled);
                }
                continue;
            }
            return Err(err);
        }
        return Ok(response);
    }
}

pub(crate) async fn drive_sse_events(response: Response, cancel: &CancelToken, on_event: impl FnMut(SseEvent) -> Result<bool>) -> Result<()> {
    let tok = cancel.token().cloned().unwrap_or_default();
    match response.sse_events(&tok, on_event).await {
        Ok(()) => Ok(()),
        Err(SseDriveError::Transport(HttpError::Cancelled)) => Err(BrainError::Cancelled),
        Err(SseDriveError::Transport(err)) => Err(BrainError::Network(err.to_string())),
        Err(SseDriveError::Callback(err)) => Err(err),
    }
}

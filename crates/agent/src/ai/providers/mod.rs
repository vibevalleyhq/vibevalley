use std::io;
use std::time::Duration;

use futures_util::{StreamExt, TryStreamExt};
use serde_json::Value;
use tokio_util::codec::{FramedRead, LinesCodec};
use tokio_util::io::StreamReader;

use crate::ai::retry::{RetryPolicy, parse_retry_after, sleep_interruptible};
use crate::ai::stream::CancelToken;
use crate::{BrainError, Result};

pub mod anthropic;
pub mod deepseek;
pub mod gemini;
pub mod openai_compat;
pub mod routing;

pub(crate) fn build_http_client() -> reqwest::Client {
    // Install ring before building reqwest so rustls-no-provider + platform verifier works without webpki-roots.
    let _ = rustls::crypto::ring::default_provider().install_default();
    reqwest::Client::builder()
        .timeout(Duration::from_secs(600))
        .build()
        .expect("reqwest model client")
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
    client: &reqwest::Client,
    retry: RetryPolicy,
    cancel: &CancelToken,
    url: &str,
    headers: &[(&str, &str)],
    body: &Value,
) -> Result<reqwest::Response> {
    let mut backoff = retry.backoff();
    loop {
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
        let mut req = client.post(url).header("Accept", "text/event-stream");
        for (name, val) in headers {
            req = req.header(*name, *val);
        }
        let sent = tokio::select! {
            biased;
            () = cancel.cancelled() => return Err(BrainError::Cancelled),
            res = req.json(body).send() => res,
        };
        let response = match sent {
            Ok(r) => r,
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
        let status = response.status().as_u16();
        let retry_after = response.headers().get("retry-after").and_then(|v| v.to_str().ok()).and_then(parse_retry_after);
        if status >= 400 {
            let text = tokio::select! {
                biased;
                () = cancel.cancelled() => return Err(BrainError::Cancelled),
                res = response.text() => res.unwrap_or_default(),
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

pub(crate) async fn drive_sse_lines(response: reqwest::Response, cancel: &CancelToken, mut on_line: impl FnMut(&str) -> Result<bool>) -> Result<()> {
    let stream = response.bytes_stream().map_err(io::Error::other);
    let lines = FramedRead::new(StreamReader::new(stream), LinesCodec::new());
    tokio::pin!(lines);
    loop {
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
        let next = tokio::select! {
            biased;
            () = cancel.cancelled() => return Err(BrainError::Cancelled),
            item = lines.next() => item,
        };
        let Some(line) = next else {
            break;
        };
        let line = line.map_err(|e| BrainError::Network(e.to_string()))?;
        if on_line(&line)? {
            break;
        }
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
    }
    Ok(())
}

use serde::{Deserialize, Deserializer, Serialize};
use serde_json::Value;

use crate::ai::providers::openai_compat::{OpenAiDialect, compat_request_body, complete_openai_request};
use crate::ai::providers::{build_http_client, error_message};
use crate::ai::retry::{RetryPolicy, parse_retry_after};
use crate::ai::stream::CancelToken;
use crate::ai::types::{ChatRequest, Completion, Delta, ModelClient};
use crate::{BrainError, Result};
use vibevalley_oar::BoxFuture;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct BalanceEntry {
    pub currency: String,
    #[serde(deserialize_with = "de_f64_or_string")]
    pub total_balance: f64,
    #[serde(default, deserialize_with = "de_f64_or_string")]
    pub granted_balance: f64,
    #[serde(default, deserialize_with = "de_f64_or_string")]
    pub topped_up_balance: f64,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AccountBalance {
    pub is_available: bool,
    #[serde(default)]
    pub balance_infos: Vec<BalanceEntry>,
}

fn de_f64_or_string<'de, D>(deserializer: D) -> std::result::Result<f64, D::Error>
where
    D: Deserializer<'de>,
{
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum NumOrStr {
        Num(f64),
        Str(String),
    }
    match NumOrStr::deserialize(deserializer)? {
        NumOrStr::Num(n) => Ok(n),
        NumOrStr::Str(s) => s.trim().parse::<f64>().map_err(serde::de::Error::custom),
    }
}

/// DeepSeek (or any OpenAI-compatible endpoint). The key is read on every
/// request, so a key set in the settings takes effect without a restart.
pub struct OpenAiClient {
    pub base_url: String,
    pub key: Box<dyn Fn() -> Option<String> + Send + Sync>,
    pub retry: RetryPolicy,
    client: reqwest::Client,
}

impl OpenAiClient {
    pub fn deepseek(key: impl Fn() -> Option<String> + Send + Sync + 'static) -> OpenAiClient {
        let base_url = std::env::var("DEEPSEEK_BASE_URL")
            .ok()
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| "https://api.deepseek.com".to_string());
        OpenAiClient::new(base_url, key)
    }

    pub fn new(base_url: impl Into<String>, key: impl Fn() -> Option<String> + Send + Sync + 'static) -> OpenAiClient {
        OpenAiClient {
            base_url: base_url.into().trim_end_matches('/').to_string(),
            key: Box::new(key),
            retry: RetryPolicy::default(),
            client: build_http_client(),
        }
    }

    pub fn with_retry(mut self, policy: RetryPolicy) -> Self {
        self.retry = policy;
        self
    }

    pub async fn fetch_balance(&self) -> Result<AccountBalance> {
        let key = (self.key)().filter(|k| !k.trim().is_empty()).ok_or(BrainError::NoKey)?;
        let url = format!("{}/user/balance", self.base_url);
        let client = &self.client;
        let retry = self.retry;
        let mut backoff = retry.backoff();
        loop {
            match client.get(&url).header("Authorization", format!("Bearer {key}")).send().await {
                Ok(response) => {
                    let status = response.status().as_u16();
                    let retry_after = response.headers().get("retry-after").and_then(|v| v.to_str().ok()).and_then(parse_retry_after);
                    let text = response.text().await.map_err(|e| BrainError::Network(e.to_string()))?;
                    if status >= 400 {
                        if RetryPolicy::is_retryable_status(status)
                            && let Some(default_delay) = backoff.next()
                        {
                            tokio::time::sleep(RetryPolicy::resolve_delay(default_delay, retry_after)).await;
                            continue;
                        }
                        return Err(BrainError::Model(format!("HTTP {status}: {}", error_message(&text))));
                    }
                    return serde_json::from_str(&text).map_err(|e| BrainError::Model(format!("invalid balance response: {e}")));
                }
                Err(err) => {
                    if RetryPolicy::is_retryable_error(&err)
                        && let Some(delay) = backoff.next()
                    {
                        tokio::time::sleep(delay).await;
                        continue;
                    }
                    return Err(BrainError::Network(err.to_string()));
                }
            }
        }
    }
}

pub fn request_body(request: &ChatRequest) -> Value {
    compat_request_body(OpenAiDialect::DeepSeek, request)
}

impl OpenAiClient {
    pub(crate) async fn complete_cancellable_async(
        &self,
        request: &ChatRequest,
        cancel: &CancelToken,
        on: &mut (dyn FnMut(Delta) + Send),
    ) -> Result<Completion> {
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
        let key = (self.key)().filter(|k| !k.trim().is_empty()).ok_or(BrainError::NoKey)?;
        complete_openai_request(&self.client, self.retry, OpenAiDialect::DeepSeek, &self.base_url, &key, request, cancel, on).await
    }
}

impl ModelClient for OpenAiClient {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> BoxFuture<'a, Result<Completion>> {
        Box::pin(async move { self.complete_cancellable_async(request, &CancelToken::never(), on).await })
    }

    fn complete_cancellable<'a>(
        &'a self,
        request: &'a ChatRequest,
        cancel: &'a CancelToken,
        on: &'a mut (dyn FnMut(Delta) + Send),
    ) -> BoxFuture<'a, Result<Completion>> {
        Box::pin(self.complete_cancellable_async(request, cancel, on))
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    use tokio::net::TcpListener;

    use super::*;
    use crate::ai::types::Message;

    #[tokio::test]
    async fn regression_deepseek_sse_preserves_multibyte_utf8_split_across_chunks() {
        let chinese = "你好深度求索：分片测试";
        let payload = format!("data: {{\"choices\":[{{\"index\":0,\"delta\":{{\"content\":\"{chinese}\"}}}}]}}\n\ndata: [DONE]\n\n");
        let raw = payload.as_bytes().to_vec();
        let first_non_ascii = raw.iter().position(|&b| b >= 0x80).expect("multi-byte UTF-8");
        let split_at = first_non_ascii + 1;
        assert!(std::str::from_utf8(&raw[..split_at]).is_err());
        let part1 = raw[..split_at].to_vec();
        let part2 = raw[split_at..].to_vec();

        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        tokio::spawn(async move {
            let (mut sock, _) = listener.accept().await.unwrap();
            let mut req_buf = vec![0u8; 4096];
            let _ = sock.read(&mut req_buf).await;
            sock.write_all(b"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
                .await
                .unwrap();
            sock.write_all(format!("{:x}\r\n", part1.len()).as_bytes()).await.unwrap();
            sock.write_all(&part1).await.unwrap();
            sock.write_all(b"\r\n").await.unwrap();
            sock.flush().await.unwrap();
            tokio::time::sleep(Duration::from_millis(15)).await;
            sock.write_all(format!("{:x}\r\n", part2.len()).as_bytes()).await.unwrap();
            sock.write_all(&part2).await.unwrap();
            sock.write_all(b"\r\n0\r\n\r\n").await.unwrap();
            sock.flush().await.unwrap();
        });

        let client = OpenAiClient::new(format!("http://{addr}"), || Some("sk-test".into())).with_retry(RetryPolicy::none());
        let req = ChatRequest {
            model: "deepseek-chat".into(),
            messages: vec![Message::user("hi")],
            ..Default::default()
        };
        let mut streamed = String::new();
        let completion = client
            .complete(&req, &mut |delta| {
                if let Delta::Text(t) = delta {
                    streamed.push_str(&t);
                }
            })
            .await
            .unwrap();
        assert!(!streamed.contains('\u{FFFD}'));
        assert_eq!(streamed, chinese);
        assert_eq!(completion.message.content.as_deref(), Some(chinese));
    }
}

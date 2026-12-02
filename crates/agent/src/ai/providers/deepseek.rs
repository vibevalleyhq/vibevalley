use std::sync::Arc;

use serde::{Deserialize, Deserializer, Serialize};
use serde_json::Value;

use crate::ai::providers::openai_compat::{OpenAiCompatClient, OpenAiDialect, compat_request_body};
use crate::ai::providers::{ERROR_BODY_MAX_BYTES, error_message, impl_model_client};
use crate::ai::retry::RetryPolicy;
use crate::ai::stream::CancelToken;
use crate::ai::types::{ChatRequest, Completion, Delta};
use crate::{BrainError, Result};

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

/// DeepSeek (or any OpenAI-compatible endpoint) backed by [`OpenAiCompatClient`].
pub struct OpenAiClient(OpenAiCompatClient);

impl OpenAiClient {
    pub fn deepseek(key: impl Fn() -> Option<String> + Send + Sync + 'static) -> OpenAiClient {
        let base_url = vibevalley_protocol::env::var_trimmed("DEEPSEEK_BASE_URL").unwrap_or_else(|| "https://api.deepseek.com".to_string());
        OpenAiClient::new(base_url, key)
    }

    pub fn new(base_url: impl Into<String>, key: impl Fn() -> Option<String> + Send + Sync + 'static) -> OpenAiClient {
        OpenAiClient(OpenAiCompatClient::new(base_url, OpenAiDialect::DeepSeek, Arc::new(key)))
    }

    pub fn with_retry(mut self, policy: RetryPolicy) -> Self {
        self.0 = self.0.with_retry(policy);
        self
    }

    pub async fn fetch_balance(&self) -> Result<AccountBalance> {
        let base = &self.0.base;
        let key = base.resolve_key(&CancelToken::never())?;
        let url = format!("{}/user/balance", base.base_url);
        let mut backoff = base.retry.backoff();
        loop {
            match base.client.get(&url).bearer_auth(&key).send().await {
                Ok(response) => {
                    let status = response.status();
                    let retry_after = response.retry_after();
                    let text = response
                        .text_bounded(ERROR_BODY_MAX_BYTES)
                        .await
                        .map_err(|e| BrainError::Network(e.to_string()))?;
                    if status >= 400 {
                        if RetryPolicy::is_retryable_status(status)
                            && let Some(default_delay) = backoff.next()
                        {
                            vibevalley_kit::task::sleep(RetryPolicy::resolve_delay(default_delay, retry_after)).await;
                            continue;
                        }
                        return Err(BrainError::Model(format!("HTTP {status}: {}", error_message(&text))));
                    }
                    return serde_json::from_str(&text).map_err(|e| BrainError::Model(format!("invalid balance response: {e}")));
                }
                Err(err) => {
                    if err.is_retryable()
                        && let Some(delay) = backoff.next()
                    {
                        vibevalley_kit::task::sleep(delay).await;
                        continue;
                    }
                    return Err(BrainError::Network(err.to_string()));
                }
            }
        }
    }

    pub(crate) async fn complete_cancellable_async(
        &self,
        request: &ChatRequest,
        cancel: &CancelToken,
        on: &mut (dyn FnMut(Delta) + Send),
    ) -> Result<Completion> {
        self.0.complete_cancellable_async(request, cancel, on).await
    }
}

impl_model_client!(OpenAiClient);

pub fn request_body(request: &ChatRequest) -> Value {
    compat_request_body(OpenAiDialect::DeepSeek, request)
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    use tokio::net::TcpListener;

    use super::*;
    use crate::ai::types::{Message, ModelClient};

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
        vibevalley_kit::task::spawn(async move {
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
            vibevalley_kit::task::sleep(Duration::from_millis(15)).await;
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

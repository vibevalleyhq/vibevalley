use std::sync::Arc;

use serde_json::{Value, json};
use vibevalley_kit::http::Client;

use crate::ai::models::{Price, register_dynamic_price};
use crate::ai::providers::{build_http_client, drive_sse_events, post_sse_with_retry};
use crate::ai::retry::RetryPolicy;
use crate::ai::stream::{CancelToken, SseFold};
use crate::ai::types::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient};
use crate::{BrainError, Result};
use vibevalley_oar::BoxFuture;

const MAX_BUILTIN_WEB_SEARCH_ROUNDS: usize = 2;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OpenAiDialect {
    DeepSeek,
    MiniMax,
    Kimi,
    OpenRouter,
    Qwen,
    Zhipu,
    SiliconFlow,
    Doubao,
    OpenAi,
    Grok,
    Custom,
}

pub struct OpenAiCompatClient {
    pub base_url: String,
    pub dialect: OpenAiDialect,
    pub key: Arc<dyn Fn() -> Option<String> + Send + Sync>,
    pub retry: RetryPolicy,
    client: Client,
}

impl OpenAiCompatClient {
    pub fn new(base_url: impl Into<String>, dialect: OpenAiDialect, key: Arc<dyn Fn() -> Option<String> + Send + Sync>) -> Self {
        Self {
            base_url: base_url.into().trim_end_matches('/').to_string(),
            dialect,
            key,
            retry: RetryPolicy::default(),
            client: build_http_client(),
        }
    }

    pub(crate) fn with_http_client(mut self, client: Client) -> Self {
        self.client = client;
        self
    }

    pub fn with_retry(mut self, policy: RetryPolicy) -> Self {
        self.retry = policy;
        self
    }

    pub fn sync_openrouter_pricing(list: &Value) {
        self::sync_openrouter_pricing(list);
    }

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
        complete_openai_request(&self.client, self.retry, self.dialect, &self.base_url, &key, request, cancel, on).await
    }
}

pub fn sync_openrouter_pricing(list: &Value) {
    let Some(items) = list.get("data").and_then(Value::as_array) else {
        return;
    };
    for item in items {
        let Some(id) = item.get("id").and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty()) else {
            continue;
        };
        let Some(pricing) = item.get("pricing") else {
            continue;
        };
        let Some(prompt_per_token) = parse_json_f64(&pricing["prompt"]) else {
            continue;
        };
        let Some(completion_per_token) = parse_json_f64(&pricing["completion"]) else {
            continue;
        };
        let cache_per_token = parse_json_f64(&pricing["input_cache_read"]).unwrap_or(0.0);
        let context_window = item.get("context_length").and_then(Value::as_u64).and_then(|v| usize::try_from(v).ok());
        let price = Price {
            input: prompt_per_token * 1_000_000.0,
            output: completion_per_token * 1_000_000.0,
            cache_read: cache_per_token * 1_000_000.0,
        };
        register_dynamic_price(id, context_window, price);
    }
}

fn parse_json_f64(value: &Value) -> Option<f64> {
    let parsed = match value {
        Value::Number(n) => n.as_f64(),
        Value::String(s) => s.trim().parse::<f64>().ok(),
        _ => None,
    }?;
    (parsed.is_finite() && parsed >= 0.0).then_some(parsed)
}

pub fn compat_request_body(dialect: OpenAiDialect, request: &ChatRequest) -> Value {
    let model = if dialect == OpenAiDialect::OpenRouter && request.web_search && !request.model.ends_with(":online") {
        format!("{}:online", request.model)
    } else {
        request.model.clone()
    };

    let mut body = json!({
        "model": model,
        "messages": request.messages.iter().map(Message::to_wire).collect::<Vec<_>>(),
        "stream": true,
        "stream_options": { "include_usage": true },
    });

    let mut tools: Vec<Value> = request
        .tools
        .iter()
        .map(|t| {
            json!({
                "type": "function",
                "function": {
                    "name": t.name,
                    "description": t.description,
                    "parameters": t.parameters
                }
            })
        })
        .collect();

    if dialect == OpenAiDialect::Kimi && request.web_search {
        tools.push(json!({
            "type": "builtin_function",
            "function": { "name": "$web_search" }
        }));
    }

    if !tools.is_empty() {
        body["tools"] = Value::Array(tools);
    }

    match &request.effort {
        Some(effort) => {
            body["reasoning_effort"] = json!(effort);
            if matches!(dialect, OpenAiDialect::DeepSeek | OpenAiDialect::Zhipu) {
                body["thinking"] = json!({ "type": "enabled" });
            }
        }
        None => {
            if dialect == OpenAiDialect::DeepSeek {
                body["thinking"] = json!({ "type": "disabled" });
            }
        }
    }

    if dialect == OpenAiDialect::DeepSeek && request.web_search {
        body["web_search_options"] = json!({ "search_context_size": "medium" });
        body["enable_search"] = json!(true);
    }

    if let Some(format) = request.response_format {
        body["response_format"] = format.to_wire();
    }
    if let Some(max_tokens) = request.max_tokens {
        body["max_tokens"] = json!(max_tokens);
    }
    if let Some(temperature) = request.temperature {
        body["temperature"] = json!(temperature);
    }
    body
}

#[allow(clippy::too_many_arguments)]
pub(crate) async fn complete_openai_request(
    client: &Client,
    retry: RetryPolicy,
    dialect: OpenAiDialect,
    base_url: &str,
    key: &str,
    request: &ChatRequest,
    cancel: &CancelToken,
    on: &mut (dyn FnMut(Delta) + Send),
) -> Result<Completion> {
    let url = format!("{}/chat/completions", base_url.trim_end_matches('/'));
    let auth = format!("Bearer {key}");
    let mut headers = vec![("Authorization", auth.as_str())];
    if dialect == OpenAiDialect::OpenRouter {
        headers.push(("HTTP-Referer", "https://vibevalley.dev"));
        headers.push(("X-Title", "VibeValley"));
    }

    let mut working = request.clone();
    let mut total_usage = crate::ai::types::Usage::default();
    let mut builtin_rounds = 0usize;

    loop {
        let body = compat_request_body(dialect, &working);
        let response = post_sse_with_retry(client, retry, cancel, &url, &headers, &body).await?;
        let mut fold = SseFold::new();
        drive_sse_events(response, cancel, |ev| fold.push_event(&ev, on)).await?;
        let mut completion = fold.finish();
        total_usage.add(completion.usage);

        let all_builtin_web_search = dialect == OpenAiDialect::Kimi
            && working.web_search
            && matches!(completion.finish, FinishReason::ToolCalls)
            && !completion.message.tool_calls.is_empty()
            && completion.message.tool_calls.iter().all(|c| c.name == "$web_search");

        if all_builtin_web_search && builtin_rounds < MAX_BUILTIN_WEB_SEARCH_ROUNDS {
            builtin_rounds += 1;
            let assistant_msg = completion.message.clone();
            let tool_echoes: Vec<Message> = assistant_msg
                .tool_calls
                .iter()
                .map(|call| Message::tool(call.id.clone(), call.arguments.clone()))
                .collect();
            working.messages.push(assistant_msg);
            working.messages.extend(tool_echoes);
            continue;
        }

        completion.usage = total_usage;
        return Ok(completion);
    }
}

impl ModelClient for OpenAiCompatClient {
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

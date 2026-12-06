use std::sync::Arc;

use serde_json::{Value, json};
use v_net::http::Client;

use crate::Result;
use crate::ai::models::{Price, register_dynamic_price};
use crate::ai::providers::{ProviderBase, drive_sse_events, impl_model_client};
use crate::ai::retry::RetryPolicy;
use crate::ai::stream::{CancelToken, SseFold};
use crate::ai::types::{ChatRequest, Completion, Delta, FinishReason, Message};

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
    pub(crate) base: ProviderBase,
    pub dialect: OpenAiDialect,
}

impl OpenAiCompatClient {
    pub fn new(base_url: impl Into<String>, dialect: OpenAiDialect, key: Arc<dyn Fn() -> Option<String> + Send + Sync>) -> Self {
        Self {
            base: ProviderBase::new(base_url, key),
            dialect,
        }
    }

    pub(crate) fn with_client(base_url: impl Into<String>, dialect: OpenAiDialect, key: Arc<dyn Fn() -> Option<String> + Send + Sync>, client: Client) -> Self {
        Self {
            base: ProviderBase::with_client(base_url, key, client),
            dialect,
        }
    }

    pub fn with_retry(mut self, policy: RetryPolicy) -> Self {
        self.base.retry = policy;
        self
    }

    pub fn sync_openrouter_pricing(list: &Value) {
        self::sync_openrouter_pricing(list);
    }

    pub(crate) async fn complete_request(&self, request: &ChatRequest, cancel: &CancelToken, on: &mut (dyn FnMut(Delta) + Send)) -> Result<Completion> {
        let key = self.base.resolve_key(cancel)?;
        let url = format!("{}/chat/completions", self.base.base_url);
        let auth = format!("Bearer {key}");
        let mut headers = vec![("Authorization", auth.as_str())];
        if self.dialect == OpenAiDialect::OpenRouter {
            headers.push(("HTTP-Referer", "https://vibevalley.dev"));
            headers.push(("X-Title", "VibeValley"));
        }

        let mut working = request.clone();
        let mut total_usage = crate::ai::types::Usage::default();
        let mut builtin_rounds = 0usize;

        loop {
            let body = compat_request_body(self.dialect, &working);
            let response = self.base.post_sse(cancel, &url, &headers, &body).await?;
            let mut fold = SseFold::new();
            drive_sse_events(response, cancel, |ev| fold.push_event(&ev, on)).await?;
            let mut completion = fold.finish();
            total_usage.add(completion.usage);

            let all_builtin_web_search = self.dialect == OpenAiDialect::Kimi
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
}

impl_model_client!(OpenAiCompatClient);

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

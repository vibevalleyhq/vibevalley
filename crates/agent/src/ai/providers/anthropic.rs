use std::collections::HashMap;
use std::sync::Arc;

use serde_json::{Value, json};

use crate::ai::providers::{build_http_client, drive_sse_lines, post_sse_with_retry};
use crate::ai::retry::RetryPolicy;
use crate::ai::stream::CancelToken;
use crate::ai::types::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, Role, ToolCall, Usage};
use crate::{BrainError, Result};
use vibevalley_oar::BoxFuture;

const ANTHROPIC_VERSION: &str = "2023-06-01";
const DEFAULT_MAX_TOKENS: u32 = 8192;
const DEFAULT_THINKING_BUDGET: u32 = 4096;

pub struct AnthropicClient {
    pub base_url: String,
    pub key: Arc<dyn Fn() -> Option<String> + Send + Sync>,
    pub retry: RetryPolicy,
    client: reqwest::Client,
}

impl AnthropicClient {
    pub fn new(base_url: impl Into<String>, key: Arc<dyn Fn() -> Option<String> + Send + Sync>) -> Self {
        Self {
            base_url: base_url.into().trim_end_matches('/').to_string(),
            key,
            retry: RetryPolicy::default(),
            client: build_http_client(),
        }
    }

    pub(crate) fn with_http_client(mut self, client: reqwest::Client) -> Self {
        self.client = client;
        self
    }

    pub fn with_retry(mut self, policy: RetryPolicy) -> Self {
        self.retry = policy;
        self
    }

    fn messages_url(&self) -> String {
        let base = self.base_url.trim_end_matches('/');
        if base == "https://api.anthropic.com" {
            format!("{base}/v1/messages")
        } else {
            format!("{base}/messages")
        }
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
        let url = self.messages_url();
        let body = anthropic_request_body(request);
        let headers = [("x-api-key", key.as_str()), ("anthropic-version", ANTHROPIC_VERSION)];
        let response = post_sse_with_retry(&self.client, self.retry, cancel, &url, &headers, &body).await?;
        let mut fold = AnthropicSseFold::default();
        drive_sse_lines(response, cancel, |line| fold.push_line(line, on)).await?;
        Ok(fold.finish())
    }
}

pub fn anthropic_request_body(request: &ChatRequest) -> Value {
    let mut system_parts = Vec::new();
    let mut wire_messages: Vec<Value> = Vec::new();
    let mut idx = 0usize;

    while idx < request.messages.len() {
        let msg = &request.messages[idx];
        match msg.role {
            Role::System => {
                if let Some(text) = msg.content.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                    system_parts.push(text.to_string());
                }
                idx += 1;
            }
            Role::User => {
                wire_messages.push(json!({
                    "role": "user",
                    "content": msg.content.as_deref().unwrap_or("")
                }));
                idx += 1;
            }
            Role::Assistant => {
                let mut blocks: Vec<Value> = Vec::new();
                if let Some(reasoning) = msg.reasoning.as_deref().filter(|s| !s.is_empty()) {
                    blocks.push(json!({
                        "type": "thinking",
                        "thinking": reasoning
                    }));
                }
                if let Some(text) = msg.content.as_deref().filter(|s| !s.is_empty()) {
                    blocks.push(json!({
                        "type": "text",
                        "text": text
                    }));
                }
                for call in &msg.tool_calls {
                    let input: Value = serde_json::from_str(&call.arguments).unwrap_or_else(|_| json!({}));
                    blocks.push(json!({
                        "type": "tool_use",
                        "id": call.id,
                        "name": call.name,
                        "input": input
                    }));
                }
                if blocks.is_empty() {
                    blocks.push(json!({ "type": "text", "text": "" }));
                }
                wire_messages.push(json!({
                    "role": "assistant",
                    "content": blocks
                }));
                idx += 1;
            }
            Role::Tool => {
                let mut results: Vec<Value> = Vec::new();
                while idx < request.messages.len() && request.messages[idx].role == Role::Tool {
                    let tool_msg = &request.messages[idx];
                    results.push(json!({
                        "type": "tool_result",
                        "tool_use_id": tool_msg.tool_call_id.as_deref().unwrap_or(""),
                        "content": tool_msg.content.as_deref().unwrap_or("")
                    }));
                    idx += 1;
                }
                wire_messages.push(json!({
                    "role": "user",
                    "content": results
                }));
            }
        }
    }

    let mut body = json!({
        "model": request.model,
        "messages": wire_messages,
        "max_tokens": request.max_tokens.unwrap_or(DEFAULT_MAX_TOKENS),
        "stream": true,
    });

    if !system_parts.is_empty() {
        body["system"] = json!(system_parts.join("\n\n"));
    }

    if !request.tools.is_empty() {
        body["tools"] = request
            .tools
            .iter()
            .map(|t| {
                json!({
                    "name": t.name,
                    "description": t.description,
                    "input_schema": t.parameters
                })
            })
            .collect();
    }

    if request.effort.is_some() {
        body["thinking"] = json!({
            "type": "enabled",
            "budget_tokens": DEFAULT_THINKING_BUDGET
        });
    } else if let Some(temperature) = request.temperature {
        body["temperature"] = json!(temperature);
    }

    body
}

#[derive(Default)]
struct AnthropicSseFold {
    current_event: String,
    text: String,
    reasoning: String,
    calls: Vec<ToolCall>,
    block_to_call: HashMap<usize, usize>,
    initial_inputs: HashMap<usize, String>,
    finish: Option<FinishReason>,
    usage: Usage,
}

impl AnthropicSseFold {
    fn push_line(&mut self, line: &str, on: &mut dyn FnMut(Delta)) -> Result<bool> {
        let trimmed = line.trim();
        if let Some(ev) = trimmed.strip_prefix("event:").map(str::trim) {
            self.current_event = ev.to_string();
            return Ok(false);
        }
        let Some(data) = trimmed.strip_prefix("data:").map(str::trim) else {
            return Ok(false);
        };
        if data.is_empty() {
            return Ok(false);
        }
        let Ok(chunk) = serde_json::from_str::<Value>(data) else {
            return Ok(false);
        };

        let event_type = chunk["type"].as_str().unwrap_or(self.current_event.as_str());
        match event_type {
            "error" => {
                let msg = chunk
                    .pointer("/error/message")
                    .and_then(Value::as_str)
                    .or_else(|| chunk["message"].as_str())
                    .unwrap_or("anthropic stream error");
                return Err(BrainError::Model(msg.to_string()));
            }
            "message_start" => {
                if let Some(u) = chunk.pointer("/message/usage") {
                    let cache_read = u["cache_read_input_tokens"].as_u64().unwrap_or(0);
                    let cache_create = u["cache_creation_input_tokens"].as_u64().unwrap_or(0);
                    let uncached = u["input_tokens"].as_u64().unwrap_or(0);
                    self.usage.cache_read = cache_read;
                    self.usage.input = uncached.saturating_add(cache_read).saturating_add(cache_create);
                    if let Some(out) = u["output_tokens"].as_u64() {
                        self.usage.output = out;
                    }
                }
            }
            "content_block_start" => {
                let index = chunk["index"].as_u64().unwrap_or(0) as usize;
                let block = &chunk["content_block"];
                match block["type"].as_str() {
                    Some("tool_use") => {
                        let call_idx = self.calls.len();
                        let id = block["id"].as_str().unwrap_or("").to_string();
                        let name = block["name"].as_str().unwrap_or("").to_string();
                        if let Some(obj) = block.get("input").and_then(Value::as_object)
                            && !obj.is_empty()
                        {
                            self.initial_inputs.insert(call_idx, block["input"].to_string());
                        }
                        self.calls.push(ToolCall {
                            id,
                            name,
                            arguments: String::new(),
                        });
                        self.block_to_call.insert(index, call_idx);
                    }
                    Some("thinking") => {
                        if let Some(t) = block["thinking"].as_str().filter(|s| !s.is_empty()) {
                            self.reasoning.push_str(t);
                            on(Delta::Reasoning(t.to_string()));
                        }
                    }
                    Some("text") => {
                        if let Some(t) = block["text"].as_str().filter(|s| !s.is_empty()) {
                            self.text.push_str(t);
                            on(Delta::Text(t.to_string()));
                        }
                    }
                    _ => {}
                }
            }
            "content_block_delta" => {
                let index = chunk["index"].as_u64().unwrap_or(0) as usize;
                let delta = &chunk["delta"];
                match delta["type"].as_str() {
                    Some("text_delta") => {
                        if let Some(t) = delta["text"].as_str().filter(|s| !s.is_empty()) {
                            self.text.push_str(t);
                            on(Delta::Text(t.to_string()));
                        }
                    }
                    Some("thinking_delta") => {
                        if let Some(t) = delta["thinking"].as_str().filter(|s| !s.is_empty()) {
                            self.reasoning.push_str(t);
                            on(Delta::Reasoning(t.to_string()));
                        }
                    }
                    Some("input_json_delta") => {
                        if let Some(partial) = delta["partial_json"].as_str() {
                            let call_idx = self.block_to_call.get(&index).copied();
                            let target = match call_idx {
                                Some(i) => self.calls.get_mut(i),
                                None => self.calls.last_mut(),
                            };
                            if let Some(call) = target {
                                call.arguments.push_str(partial);
                            }
                        }
                    }
                    _ => {}
                }
            }
            "message_delta" => {
                if let Some(reason) = chunk.pointer("/delta/stop_reason").and_then(Value::as_str) {
                    self.finish = Some(match reason {
                        "end_turn" | "stop_sequence" => FinishReason::Stop,
                        "tool_use" => FinishReason::ToolCalls,
                        "max_tokens" => FinishReason::Length,
                        other => FinishReason::Other(other.to_string()),
                    });
                }
                if let Some(u) = chunk.get("usage")
                    && let Some(out) = u["output_tokens"].as_u64()
                {
                    self.usage.output = out;
                }
            }
            "message_stop" => return Ok(true),
            _ => {}
        }
        Ok(false)
    }

    fn finish(mut self) -> Completion {
        for (idx, call) in self.calls.iter_mut().enumerate() {
            if call.id.is_empty() {
                call.id = format!("toolu_{idx}");
            }
            if call.arguments.is_empty() {
                if let Some(initial) = self.initial_inputs.remove(&idx) {
                    call.arguments = initial;
                } else {
                    call.arguments = "{}".to_string();
                }
            }
        }
        let finish = self
            .finish
            .unwrap_or(if self.calls.is_empty() { FinishReason::Stop } else { FinishReason::ToolCalls });
        Completion {
            message: Message {
                role: Role::Assistant,
                content: (!self.text.is_empty()).then_some(self.text),
                reasoning: (!self.reasoning.is_empty()).then_some(self.reasoning),
                tool_calls: self.calls,
                tool_call_id: None,
            },
            finish,
            usage: self.usage,
        }
    }
}

impl ModelClient for AnthropicClient {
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

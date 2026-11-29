use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use serde_json::{Map, Value, json};

use crate::ai::providers::{build_http_client, drive_sse_lines, post_sse_with_retry};
use crate::ai::retry::RetryPolicy;
use crate::ai::stream::CancelToken;
use crate::ai::types::{ChatRequest, Completion, Delta, FinishReason, Message, ModelClient, ResponseFormat, Role, ToolCall, Usage};
use crate::{BrainError, Result};
use vibevalley_oar::BoxFuture;

pub struct GeminiClient {
    pub base_url: String,
    pub key: Arc<dyn Fn() -> Option<String> + Send + Sync>,
    pub retry: RetryPolicy,
    client: reqwest::Client,
}

impl GeminiClient {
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
        let model = request.model.strip_prefix("models/").unwrap_or(&request.model);
        let url = format!("{}/models/{model}:streamGenerateContent?alt=sse", self.base_url.trim_end_matches('/'));
        let body = gemini_request_body(request);
        let headers = [("x-goog-api-key", key.as_str())];
        let response = post_sse_with_retry(&self.client, self.retry, cancel, &url, &headers, &body).await?;
        let mut fold = GeminiSseFold::default();
        drive_sse_lines(response, cancel, |line| fold.push_line(line, on)).await?;
        Ok(fold.finish(on))
    }
}

pub fn gemini_request_body(request: &ChatRequest) -> Value {
    let mut call_names: HashMap<String, String> = HashMap::new();
    for msg in &request.messages {
        if msg.role == Role::Assistant {
            for call in &msg.tool_calls {
                call_names.insert(call.id.clone(), call.name.clone());
            }
        }
    }

    let mut system_parts = Vec::new();
    let mut contents: Vec<Value> = Vec::new();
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
                contents.push(json!({
                    "role": "user",
                    "parts": [{ "text": msg.content.as_deref().unwrap_or("") }]
                }));
                idx += 1;
            }
            Role::Assistant => {
                let mut parts: Vec<Value> = Vec::new();
                if let Some(reasoning) = msg.reasoning.as_deref().filter(|s| !s.is_empty()) {
                    parts.push(json!({ "text": reasoning, "thought": true }));
                }
                if let Some(text) = msg.content.as_deref().filter(|s| !s.is_empty()) {
                    parts.push(json!({ "text": text }));
                }
                for call in &msg.tool_calls {
                    let args: Value = serde_json::from_str(&call.arguments).unwrap_or_else(|_| json!({}));
                    parts.push(json!({
                        "functionCall": {
                            "name": call.name,
                            "args": args
                        }
                    }));
                }
                if parts.is_empty() {
                    parts.push(json!({ "text": "" }));
                }
                contents.push(json!({
                    "role": "model",
                    "parts": parts
                }));
                idx += 1;
            }
            Role::Tool => {
                let mut parts: Vec<Value> = Vec::new();
                while idx < request.messages.len() && request.messages[idx].role == Role::Tool {
                    let tool_msg = &request.messages[idx];
                    let call_id = tool_msg.tool_call_id.as_deref().unwrap_or("");
                    let name = call_names.get(call_id).map(String::as_str).unwrap_or(call_id);
                    let raw = tool_msg.content.as_deref().unwrap_or("");
                    let response_val = match serde_json::from_str::<Value>(raw) {
                        Ok(Value::Object(map)) => Value::Object(map),
                        Ok(other) => json!({ "result": other }),
                        Err(_) => json!({ "result": raw }),
                    };
                    parts.push(json!({
                        "functionResponse": {
                            "name": name,
                            "response": response_val
                        }
                    }));
                    idx += 1;
                }
                contents.push(json!({
                    "role": "user",
                    "parts": parts
                }));
            }
        }
    }

    let mut body = json!({ "contents": contents });

    if !system_parts.is_empty() {
        body["systemInstruction"] = json!({
            "parts": [{ "text": system_parts.join("\n\n") }]
        });
    }

    let mut tool_entries: Vec<Value> = Vec::new();
    if !request.tools.is_empty() {
        let decls: Vec<Value> = request
            .tools
            .iter()
            .map(|t| {
                json!({
                    "name": t.name,
                    "description": t.description,
                    "parameters": t.parameters
                })
            })
            .collect();
        tool_entries.push(json!({ "functionDeclarations": decls }));
    }
    if request.web_search {
        tool_entries.push(json!({ "google_search": {} }));
    }
    if !tool_entries.is_empty() {
        body["tools"] = Value::Array(tool_entries);
    }

    let mut gen_cfg = Map::new();
    if let Some(max_tokens) = request.max_tokens {
        gen_cfg.insert("maxOutputTokens".into(), json!(max_tokens));
    }
    if let Some(temperature) = request.temperature {
        gen_cfg.insert("temperature".into(), json!(temperature));
    }
    if matches!(request.response_format, Some(ResponseFormat::JsonObject)) {
        gen_cfg.insert("responseMimeType".into(), json!("application/json"));
    }
    if request.effort.is_some() {
        gen_cfg.insert("thinkingConfig".into(), json!({ "includeThoughts": true }));
    }
    if !gen_cfg.is_empty() {
        body["generationConfig"] = Value::Object(gen_cfg);
    }

    body
}

#[derive(Default)]
struct GeminiSseFold {
    text: String,
    reasoning: String,
    calls: Vec<ToolCall>,
    finish: Option<FinishReason>,
    usage: Usage,
    grounding: Vec<(String, String)>,
    seen_uris: HashSet<String>,
}

impl GeminiSseFold {
    fn push_line(&mut self, line: &str, on: &mut dyn FnMut(Delta)) -> Result<bool> {
        let Some(data) = line.strip_prefix("data:").map(str::trim) else {
            return Ok(false);
        };
        if data.is_empty() || data == "[DONE]" {
            return Ok(data == "[DONE]");
        }
        let Ok(chunk) = serde_json::from_str::<Value>(data) else {
            return Ok(false);
        };
        if let Some(error) = chunk.get("error") {
            let msg = error.get("message").and_then(Value::as_str).unwrap_or("gemini stream error");
            return Err(BrainError::Model(msg.to_string()));
        }

        if let Some(u) = chunk.get("usageMetadata") {
            let input = u["promptTokenCount"].as_u64().unwrap_or(self.usage.input);
            let cache_read = u["cachedContentTokenCount"].as_u64().unwrap_or(self.usage.cache_read);
            let candidates = u["candidatesTokenCount"].as_u64().unwrap_or(0);
            let thoughts = u["thoughtsTokenCount"].as_u64().unwrap_or(0);
            self.usage = Usage {
                input,
                output: candidates.saturating_add(thoughts),
                cache_read,
            };
        }

        let Some(candidate) = chunk.pointer("/candidates/0") else {
            return Ok(false);
        };

        for part in candidate.pointer("/content/parts").and_then(Value::as_array).into_iter().flatten() {
            if let Some(fc) = part.get("functionCall") {
                let name = fc["name"].as_str().unwrap_or("").to_string();
                let args = fc.get("args").map(Value::to_string).unwrap_or_else(|| "{}".to_string());
                let id = fc["id"]
                    .as_str()
                    .filter(|s| !s.is_empty())
                    .map(str::to_string)
                    .unwrap_or_else(|| format!("gemini_call_{}", self.calls.len()));
                self.calls.push(ToolCall { id, name, arguments: args });
            } else if let Some(t) = part["text"].as_str().filter(|s| !s.is_empty()) {
                if part["thought"].as_bool() == Some(true) {
                    self.reasoning.push_str(t);
                    on(Delta::Reasoning(t.to_string()));
                } else {
                    self.text.push_str(t);
                    on(Delta::Text(t.to_string()));
                }
            }
        }

        for gchunk in candidate
            .pointer("/groundingMetadata/groundingChunks")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
        {
            if let Some(uri) = gchunk.pointer("/web/uri").and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty()) {
                let title = gchunk
                    .pointer("/web/title")
                    .and_then(Value::as_str)
                    .map(str::trim)
                    .filter(|s| !s.is_empty())
                    .unwrap_or(uri);
                if self.seen_uris.insert(uri.to_string()) {
                    self.grounding.push((title.to_string(), uri.to_string()));
                }
            }
        }

        if let Some(reason) = candidate["finishReason"].as_str() {
            self.finish = Some(match reason {
                "STOP" => FinishReason::Stop,
                "MAX_TOKENS" => FinishReason::Length,
                other => FinishReason::Other(other.to_string()),
            });
        }

        Ok(false)
    }

    fn finish(mut self, on: &mut dyn FnMut(Delta)) -> Completion {
        if !self.grounding.is_empty() && self.grounding.iter().any(|(_, uri)| !self.text.contains(uri.as_str())) {
            let mut citations = String::from("\n\n");
            for (idx, (title, uri)) in self.grounding.iter().enumerate() {
                citations.push_str(&format!("[{}] {} ({})\n", idx + 1, title, uri));
            }
            self.text.push_str(&citations);
            on(Delta::Text(citations));
        }

        let finish = if !self.calls.is_empty() {
            FinishReason::ToolCalls
        } else {
            self.finish.unwrap_or(FinishReason::Stop)
        };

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

impl ModelClient for GeminiClient {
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

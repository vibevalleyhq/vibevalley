use std::net::SocketAddr;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};

use serde_json::{Value, json};
use tokio::net::TcpListener;
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::sync::{CancellationToken, DropGuard};
use vibevalley_kit::web::Router;
use vibevalley_kit::web::body::Bytes;
use vibevalley_kit::web::http::{HeaderMap, StatusCode, Uri, header};
use vibevalley_kit::web::routing::{get, post};

use vibevalley_agent::ai::models::model_price;
use vibevalley_agent::ai::retry::RetryPolicy;
use vibevalley_agent::tools::{DeepSearchArgs, DeepSearchTool, WebFetchTool, WebSearchArgs, WebSearchTool, extract_readable_markdown};
use vibevalley_agent::{
    AnthropicClient, BrainError, ChatRequest, Delta, FinishReason, GeminiClient, Message, ModelClient, OpenAiCompatClient, OpenAiDialect, ProviderEndpoint,
    ResolvedTarget, Role, RoutedModelClient, RoutedPlan, SearchProviderKind, SearchSettings, ToolCall, ToolContext, ToolSpec, TypedTool, Usage,
    sync_openrouter_pricing,
};
use vibevalley_kit::net::outbound::{Fetch, FetchError, Http, MemoryFetch, MemoryResponse, Request as OutboundRequest, Response as OutboundResponse};

async fn spawn_mock(router: Router) -> (SocketAddr, DropGuard) {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let cancel = CancellationToken::new();
    let guard = cancel.clone().drop_guard();
    vibevalley_kit::task::spawn(async move {
        let _ = vibevalley_kit::web::serve(listener, router)
            .with_graceful_shutdown(cancel.cancelled_owned())
            .await;
    });
    (addr, guard)
}

#[tokio::test]
async fn openai_compat_deepseek_streams_reasoning_and_tool_calls() {
    let seen_body = Arc::new(Mutex::new(None::<Value>));
    let seen_route = seen_body.clone();

    let app = Router::new().route(
        "/chat/completions",
        post(move |body: Bytes| {
            let parsed: Value = serde_json::from_slice(&body).unwrap();
            *seen_route.lock() = Some(parsed);
            async move {
                let sse = concat!(
                    "data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"think-1 \"}}]}\n\n",
                    "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"answer \"}}]}\n\n",
                    "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_ds_1\",\"type\":\"function\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n",
                    "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"a.rs\\\"}\"}}]}}]}\n\n",
                    "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":8,\"prompt_cache_hit_tokens\":4}}\n\n",
                    "data: [DONE]\n\n"
                );
                (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
            }
        }),
    );
    let (addr, _guard) = spawn_mock(app).await;

    let client = OpenAiCompatClient::new(format!("http://{addr}"), OpenAiDialect::DeepSeek, Arc::new(|| Some("sk-ds".into()))).with_retry(RetryPolicy::none());

    let req = ChatRequest {
        model: "deepseek-v4-pro".into(),
        messages: vec![Message::user("check a.rs")],
        tools: vec![ToolSpec {
            name: "read".into(),
            description: "read file".into(),
            parameters: json!({"type": "object"}),
        }],
        effort: Some("high".into()),
        web_search: true,
        ..Default::default()
    };

    let mut deltas = Vec::new();
    let completion = client.complete(&req, &mut |d| deltas.push(d)).await.unwrap();

    let body = seen_body.lock().clone().unwrap();
    assert_eq!(body["thinking"]["type"], "enabled");
    assert_eq!(body["reasoning_effort"], "high");
    assert_eq!(body["enable_search"], true);
    assert_eq!(body["web_search_options"]["search_context_size"], "medium");

    assert_eq!(deltas, vec![Delta::Reasoning("think-1 ".into()), Delta::Text("answer ".into())]);
    assert_eq!(completion.finish, FinishReason::ToolCalls);
    assert_eq!(completion.message.reasoning.as_deref(), Some("think-1 "));
    assert_eq!(completion.message.content.as_deref(), Some("answer "));
    assert_eq!(
        completion.message.tool_calls,
        vec![ToolCall {
            id: "call_ds_1".into(),
            name: "read".into(),
            arguments: "{\"path\":\"a.rs\"}".into(),
        }]
    );
    assert_eq!(
        completion.usage,
        Usage {
            input: 12,
            output: 8,
            cache_read: 4,
        }
    );
}

#[tokio::test]
async fn openai_compat_kimi_builtin_web_search_runs_followup_round() {
    let seen_requests = Arc::new(Mutex::new(Vec::<Value>::new()));
    let seen_route = seen_requests.clone();

    let app = Router::new().route(
        "/chat/completions",
        post(move |body: Bytes| {
            let parsed: Value = serde_json::from_slice(&body).unwrap();
            let round = {
                let mut guard = seen_route.lock();
                guard.push(parsed);
                guard.len()
            };
            async move {
                let sse = if round == 1 {
                    concat!(
                        "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"kimi_ws_1\",\"type\":\"function\",\"function\":{\"name\":\"$web_search\",\"arguments\":\"{\\\"query\\\":\\\"rust 2024\\\"}\"}}]}}]}\n\n",
                        "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n",
                        "data: [DONE]\n\n"
                    )
                } else {
                    concat!(
                        "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Rust 2024 is out.\"}}]}\n\n",
                        "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":25,\"completion_tokens\":6}}\n\n",
                        "data: [DONE]\n\n"
                    )
                };
                (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
            }
        }),
    );
    let (addr, _guard) = spawn_mock(app).await;

    let client = OpenAiCompatClient::new(format!("http://{addr}"), OpenAiDialect::Kimi, Arc::new(|| Some("sk-kimi".into()))).with_retry(RetryPolicy::none());

    let req = ChatRequest {
        model: "kimi-k2-0905-preview".into(),
        messages: vec![Message::user("What is new in Rust 2024?")],
        web_search: true,
        ..Default::default()
    };

    let mut text = String::new();
    let completion = client
        .complete(&req, &mut |d| {
            if let Delta::Text(t) = d {
                text.push_str(&t);
            }
        })
        .await
        .unwrap();

    assert_eq!(text, "Rust 2024 is out.");
    assert_eq!(completion.finish, FinishReason::Stop);
    assert_eq!(completion.message.content.as_deref(), Some("Rust 2024 is out."));
    assert_eq!(completion.usage.input, 35);
    assert_eq!(completion.usage.output, 11);

    let reqs = seen_requests.lock();
    assert_eq!(reqs.len(), 2);
    assert_eq!(reqs[0]["tools"][0]["type"], "builtin_function");
    assert_eq!(reqs[0]["tools"][0]["function"]["name"], "$web_search");
    assert!(reqs[0].get("thinking").is_none(), "non-DeepSeek should not emit thinking:disabled");

    // Round 2 echoes assistant tool_call and tool response with call.arguments.
    assert_eq!(reqs[1]["messages"][1]["role"], "assistant");
    assert_eq!(reqs[1]["messages"][1]["tool_calls"][0]["id"], "kimi_ws_1");
    assert_eq!(reqs[1]["messages"][2]["role"], "tool");
    assert_eq!(reqs[1]["messages"][2]["tool_call_id"], "kimi_ws_1");
    assert_eq!(reqs[1]["messages"][2]["content"], "{\"query\":\"rust 2024\"}");
}

#[tokio::test]
async fn openai_compat_openrouter_headers_online_suffix_reasoning_and_pricing_sync() {
    let seen_headers = Arc::new(Mutex::new(Vec::<(String, String)>::new()));
    let seen_body = Arc::new(Mutex::new(None::<Value>));
    let hdr_route = seen_headers.clone();
    let body_route = seen_body.clone();

    let app = Router::new().route(
        "/chat/completions",
        post(move |headers: HeaderMap, body: Bytes| {
            let captured: Vec<(String, String)> = headers
                .iter()
                .filter_map(|(k, v)| Some((k.as_str().to_string(), v.to_str().ok()?.to_string())))
                .collect();
            *hdr_route.lock() = captured;
            *body_route.lock() = Some(serde_json::from_slice(&body).unwrap());
            async move {
                let sse = concat!(
                    "data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning\":\"or-thought \"}}]}\n\n",
                    "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"or-reply\"}}]}\n\n",
                    "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
                    "data: [DONE]\n\n"
                );
                (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
            }
        }),
    );
    let (addr, _guard) = spawn_mock(app).await;

    let client =
        OpenAiCompatClient::new(format!("http://{addr}"), OpenAiDialect::OpenRouter, Arc::new(|| Some("sk-or".into()))).with_retry(RetryPolicy::none());
    let req = ChatRequest {
        model: "anthropic/claude-sonnet-4".into(),
        messages: vec![Message::user("hi")],
        web_search: true,
        ..Default::default()
    };

    let mut deltas = Vec::new();
    let completion = client.complete(&req, &mut |d| deltas.push(d)).await.unwrap();
    assert_eq!(deltas, vec![Delta::Reasoning("or-thought ".into()), Delta::Text("or-reply".into())]);
    assert_eq!(completion.message.reasoning.as_deref(), Some("or-thought "));

    let body = seen_body.lock().clone().unwrap();
    assert_eq!(body["model"], "anthropic/claude-sonnet-4:online");

    let hdrs = seen_headers.lock();
    assert!(
        hdrs.iter()
            .any(|(k, v)| k.eq_ignore_ascii_case("http-referer") && v == "https://vibevalley.dev")
    );
    assert!(hdrs.iter().any(|(k, v)| k.eq_ignore_ascii_case("x-title") && v == "VibeValley"));

    sync_openrouter_pricing(&json!({
        "data": [
            {
                "id": "vendor/custom-or-model",
                "context_length": 200000,
                "pricing": {
                    "prompt": "0.0000025",
                    "completion": "0.00001",
                    "input_cache_read": "0.0000005"
                }
            }
        ]
    }));
    let price = model_price("openrouter/vendor/custom-or-model").expect("dynamic price registered");
    assert!((price.input - 2.5).abs() < 1e-9);
    assert!((price.output - 10.0).abs() < 1e-9);
    assert!((price.cache_read - 0.5).abs() < 1e-9);
}

#[tokio::test]
async fn anthropic_client_encodes_grouped_tool_results_and_streams_thinking_text_and_tool_use() {
    let seen_headers = Arc::new(Mutex::new(Vec::<(String, String)>::new()));
    let seen_body = Arc::new(Mutex::new(None::<Value>));
    let hdr_route = seen_headers.clone();
    let body_route = seen_body.clone();

    let app = Router::new().route(
        "/messages",
        post(move |headers: HeaderMap, body: Bytes| {
            let captured: Vec<(String, String)> = headers
                .iter()
                .filter_map(|(k, v)| Some((k.as_str().to_string(), v.to_str().ok()?.to_string())))
                .collect();
            *hdr_route.lock() = captured;
            *body_route.lock() = Some(serde_json::from_slice(&body).unwrap());
            async move {
                let sse = concat!(
                    "event: message_start\n",
                    "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":20,\"cache_read_input_tokens\":5,\"output_tokens\":1}}}\n\n",
                    "event: content_block_start\n",
                    "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\"}}\n\n",
                    "event: content_block_delta\n",
                    "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"step-by-step\"}}\n\n",
                    "event: content_block_stop\n",
                    "data: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
                    "event: content_block_start\n",
                    "data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n",
                    "event: content_block_delta\n",
                    "data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"Checking now.\"}}\n\n",
                    "event: content_block_stop\n",
                    "data: {\"type\":\"content_block_stop\",\"index\":1}\n\n",
                    "event: content_block_start\n",
                    "data: {\"type\":\"content_block_start\",\"index\":2,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_99\",\"name\":\"grep\",\"input\":{}}}\n\n",
                    "event: content_block_delta\n",
                    "data: {\"type\":\"content_block_delta\",\"index\":2,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"pattern\\\":\"}}\n\n",
                    "event: content_block_delta\n",
                    "data: {\"type\":\"content_block_delta\",\"index\":2,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"\\\"needle\\\"}\"}}\n\n",
                    "event: content_block_stop\n",
                    "data: {\"type\":\"content_block_stop\",\"index\":2}\n\n",
                    "event: message_delta\n",
                    "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":18}}\n\n",
                    "event: message_stop\n",
                    "data: {\"type\":\"message_stop\"}\n\n"
                );
                (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
            }
        }),
    );
    let (addr, _guard) = spawn_mock(app).await;

    let client = AnthropicClient::new(format!("http://{addr}"), Arc::new(|| Some("sk-ant".into()))).with_retry(RetryPolicy::none());
    let req = ChatRequest {
        model: "claude-sonnet-4-20250514".into(),
        messages: vec![
            Message::system("Be concise."),
            Message::user("Check files."),
            Message {
                role: Role::Assistant,
                content: Some("Running tools".into()),
                reasoning: Some("need two reads".into()),
                tool_calls: vec![
                    ToolCall {
                        id: "t1".into(),
                        name: "read".into(),
                        arguments: "{\"path\":\"a.rs\"}".into(),
                    },
                    ToolCall {
                        id: "t2".into(),
                        name: "read".into(),
                        arguments: "{\"path\":\"b.rs\"}".into(),
                    },
                ],
                tool_call_id: None,
            },
            Message::tool("t1", "contents-a"),
            Message::tool("t2", "contents-b"),
        ],
        tools: vec![ToolSpec {
            name: "grep".into(),
            description: "search files".into(),
            parameters: json!({"type": "object"}),
        }],
        effort: Some("high".into()),
        ..Default::default()
    };

    let mut deltas = Vec::new();
    let completion = client.complete(&req, &mut |d| deltas.push(d)).await.unwrap();

    let hdrs = seen_headers.lock();
    assert!(hdrs.iter().any(|(k, v)| k.eq_ignore_ascii_case("x-api-key") && v == "sk-ant"));
    assert!(hdrs.iter().any(|(k, v)| k.eq_ignore_ascii_case("anthropic-version") && v == "2023-06-01"));

    let body = seen_body.lock().clone().unwrap();
    assert_eq!(body["system"], "Be concise.");
    assert_eq!(body["max_tokens"], 8192);
    assert_eq!(body["thinking"], json!({"type": "enabled", "budget_tokens": 4096}));
    assert_eq!(body["tools"][0]["input_schema"]["type"], "object");
    // Consecutive Role::Tool messages are grouped into one user message.
    assert_eq!(body["messages"].as_array().unwrap().len(), 3);
    assert_eq!(body["messages"][2]["role"], "user");
    assert_eq!(body["messages"][2]["content"][0]["type"], "tool_result");
    assert_eq!(body["messages"][2]["content"][0]["tool_use_id"], "t1");
    assert_eq!(body["messages"][2]["content"][1]["type"], "tool_result");
    assert_eq!(body["messages"][2]["content"][1]["tool_use_id"], "t2");

    assert_eq!(deltas, vec![Delta::Reasoning("step-by-step".into()), Delta::Text("Checking now.".into())]);
    assert_eq!(completion.finish, FinishReason::ToolCalls);
    assert_eq!(completion.message.reasoning.as_deref(), Some("step-by-step"));
    assert_eq!(completion.message.content.as_deref(), Some("Checking now."));
    assert_eq!(
        completion.message.tool_calls,
        vec![ToolCall {
            id: "toolu_99".into(),
            name: "grep".into(),
            arguments: "{\"pattern\":\"needle\"}".into(),
        }]
    );
    assert_eq!(
        completion.usage,
        Usage {
            input: 25,
            output: 18,
            cache_read: 5,
        }
    );
}

#[tokio::test]
async fn gemini_client_streams_thought_text_function_call_and_grounding_citations() {
    let seen_headers = Arc::new(Mutex::new(Vec::<(String, String)>::new()));
    let seen_body = Arc::new(Mutex::new(None::<Value>));
    let hdr_route = seen_headers.clone();
    let body_route = seen_body.clone();

    let app = Router::new().route(
        "/models/gemini-2.5-pro:streamGenerateContent",
        post(move |headers: HeaderMap, body: Bytes| {
            let captured: Vec<(String, String)> = headers
                .iter()
                .filter_map(|(k, v)| Some((k.as_str().to_string(), v.to_str().ok()?.to_string())))
                .collect();
            *hdr_route.lock() = captured;
            *body_route.lock() = Some(serde_json::from_slice(&body).unwrap());
            async move {
                let sse = concat!(
                    "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"reasoning...\",\"thought\":true}]}}]}\n\n",
                    "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Verified answer.\"},{\"functionCall\":{\"name\":\"lookup\",\"args\":{\"id\":42}}}]},\"groundingMetadata\":{\"groundingChunks\":[{\"web\":{\"title\":\"Rust Docs\",\"uri\":\"https://doc.rust-lang.org\"}}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":30,\"candidatesTokenCount\":12,\"thoughtsTokenCount\":4,\"cachedContentTokenCount\":6}}\n\n"
                );
                (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
            }
        }),
    );
    let (addr, _guard) = spawn_mock(app).await;

    let client = GeminiClient::new(format!("http://{addr}"), Arc::new(|| Some("gk-test".into()))).with_retry(RetryPolicy::none());
    let req = ChatRequest {
        model: "gemini-2.5-pro".into(),
        messages: vec![
            Message::system("Follow specs."),
            Message::user("Lookup 42"),
            Message {
                role: Role::Assistant,
                content: None,
                reasoning: None,
                tool_calls: vec![ToolCall {
                    id: "gc_0".into(),
                    name: "prev_tool".into(),
                    arguments: "{\"x\":1}".into(),
                }],
                tool_call_id: None,
            },
            Message::tool("gc_0", "{\"ok\":true}"),
        ],
        tools: vec![ToolSpec {
            name: "lookup".into(),
            description: "lookup item".into(),
            parameters: json!({"type": "object"}),
        }],
        effort: Some("high".into()),
        web_search: true,
        ..Default::default()
    };

    let mut deltas = Vec::new();
    let completion = client.complete(&req, &mut |d| deltas.push(d)).await.unwrap();

    let hdrs = seen_headers.lock();
    assert!(hdrs.iter().any(|(k, v)| k.eq_ignore_ascii_case("x-goog-api-key") && v == "gk-test"));

    let body = seen_body.lock().clone().unwrap();
    assert_eq!(body["systemInstruction"]["parts"][0]["text"], "Follow specs.");
    assert_eq!(body["tools"][0]["functionDeclarations"][0]["name"], "lookup");
    assert_eq!(body["tools"][1], json!({"google_search": {}}));
    assert_eq!(body["generationConfig"]["thinkingConfig"]["includeThoughts"], true);
    assert_eq!(body["contents"][2]["role"], "user");
    assert_eq!(body["contents"][2]["parts"][0]["functionResponse"]["name"], "prev_tool");
    assert_eq!(body["contents"][2]["parts"][0]["functionResponse"]["response"]["ok"], true);

    assert_eq!(completion.finish, FinishReason::ToolCalls);
    assert_eq!(completion.message.reasoning.as_deref(), Some("reasoning..."));
    let content = completion.message.content.as_deref().unwrap();
    assert!(content.contains("Verified answer."));
    assert!(content.contains("[1] Rust Docs (https://doc.rust-lang.org)"));
    assert_eq!(completion.message.tool_calls[0].name, "lookup");
    assert_eq!(
        completion.usage,
        Usage {
            input: 30,
            output: 16,
            cache_read: 6,
        }
    );
    assert!(matches!(deltas.first(), Some(Delta::Reasoning(r)) if r == "reasoning..."));
}

#[tokio::test]
async fn routed_model_client_fails_over_on_primary_503_to_fallback() {
    let primary_hits = Arc::new(AtomicUsize::new(0));
    let p_hits = primary_hits.clone();
    let primary_app = Router::new().route(
        "/chat/completions",
        post(move || {
            p_hits.fetch_add(1, Ordering::SeqCst);
            async move { (StatusCode::SERVICE_UNAVAILABLE, r#"{"error":{"message":"down"}}"#) }
        }),
    );
    let (primary_addr, _g1) = spawn_mock(primary_app).await;

    let fallback_app = Router::new().route(
        "/messages",
        post(|| async {
            let sse = concat!(
                "event: content_block_delta\n",
                "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"from-fallback\"}}\n\n",
                "event: message_stop\n",
                "data: {\"type\":\"message_stop\"}\n\n"
            );
            (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
        }),
    );
    let (fallback_addr, _g2) = spawn_mock(fallback_app).await;

    let routed = RoutedModelClient::new(Arc::new(move |_| RoutedPlan {
        targets: vec![
            ResolvedTarget {
                endpoint: ProviderEndpoint::OpenAiCompat {
                    base_url: format!("http://{primary_addr}"),
                    dialect: OpenAiDialect::DeepSeek,
                    key: Some("sk-1".into()),
                },
                model: "deepseek-chat".into(),
            },
            ResolvedTarget {
                endpoint: ProviderEndpoint::Anthropic {
                    base_url: format!("http://{fallback_addr}"),
                    key: Some("sk-2".into()),
                },
                model: "claude-sonnet-4-20250514".into(),
            },
        ],
        web_search: false,
    }))
    .with_retry(RetryPolicy::none());

    let req = ChatRequest {
        model: "auto".into(),
        messages: vec![Message::user("hello")],
        ..Default::default()
    };
    let mut streamed = String::new();
    let completion = routed
        .complete(&req, &mut |d| {
            if let Delta::Text(t) = d {
                streamed.push_str(&t);
            }
        })
        .await
        .unwrap();

    assert_eq!(primary_hits.load(Ordering::SeqCst), 1);
    assert_eq!(streamed, "from-fallback");
    assert_eq!(completion.message.content.as_deref(), Some("from-fallback"));

    // Mid-stream failure after emitting a delta must NOT fail over.
    let mid_stream_app = Router::new().route(
        "/chat/completions",
        post(|| async {
            let sse = concat!(
                "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"partial\"}}]}\n\n",
                "data: {\"error\":{\"message\":\"boom\"}}\n\n"
            );
            (StatusCode::OK, [(header::CONTENT_TYPE, "text/event-stream")], sse)
        }),
    );
    let (mid_addr, _g3) = spawn_mock(mid_stream_app).await;
    let no_failover_after_delta = RoutedModelClient::new(Arc::new(move |_| RoutedPlan {
        targets: vec![
            ResolvedTarget {
                endpoint: ProviderEndpoint::OpenAiCompat {
                    base_url: format!("http://{mid_addr}"),
                    dialect: OpenAiDialect::OpenAi,
                    key: Some("sk-1".into()),
                },
                model: "gpt-4o".into(),
            },
            ResolvedTarget {
                endpoint: ProviderEndpoint::Anthropic {
                    base_url: format!("http://{fallback_addr}"),
                    key: Some("sk-2".into()),
                },
                model: "claude-sonnet-4-20250514".into(),
            },
        ],
        web_search: false,
    }))
    .with_retry(RetryPolicy::none());

    let err = no_failover_after_delta.complete(&req, &mut |_| {}).await.unwrap_err();
    assert!(matches!(err, BrainError::Model(ref msg) if msg == "boom"), "got {err:?}");
}

#[tokio::test]
async fn web_fetch_blocks_ssrf_urls_and_extracts_clean_markdown() {
    let tool = WebFetchTool::new();
    let ctx = ToolContext::background();

    for blocked in [
        "https://127.0.0.1/a",
        "https://169.254.169.254/latest",
        "https://10.0.0.1/b",
        "http://example.com/",
    ] {
        let err = tool
            .execute(
                vibevalley_agent::tools::WebFetchArgs {
                    url: blocked.into(),
                    max_chars: None,
                },
                &ctx,
            )
            .await
            .unwrap_err();
        assert!(err.contains("SSRF"), "expected SSRF guard rejection for {blocked}, got: {err}");
    }

    let html = r#"
        <html>
          <head>
            <title>VibeValley &amp; Docs</title>
            <script>alert('bad');</script>
            <style>.x { color: red; }</style>
          </head>
          <body>
            <nav><a href="/nav">Menu</a></nav>
            <main>
              <h1>Overview</h1>
              <p>Read <a href="/guide/start">Getting Started</a> &amp; more.</p>
              <blockquote>Important note</blockquote>
              <ul><li>Item one</li><li>Item two</li></ul>
              <pre><code>let x = 1;</code></pre>
            </main>
            <footer>Copyright</footer>
          </body>
        </html>
    "#;
    let doc = extract_readable_markdown(html, "https://docs.example.com/root/index.html", 16_000);
    assert_eq!(doc.title, "VibeValley & Docs");
    assert!(!doc.markdown.contains("alert('bad')"));
    assert!(!doc.markdown.contains("color: red"));
    assert!(!doc.markdown.contains("Menu"));
    assert!(!doc.markdown.contains("Copyright"));
    assert!(doc.markdown.contains("# Overview"), "{}", doc.markdown);
    assert!(
        doc.markdown.contains("[Getting Started](https://docs.example.com/guide/start)"),
        "{}",
        doc.markdown
    );
    assert!(doc.markdown.contains("> Important note"), "{}", doc.markdown);
    assert!(doc.markdown.contains("- Item one"), "{}", doc.markdown);
    assert!(
        doc.markdown.contains("```\n`let x = 1;`\n```") || doc.markdown.contains("let x = 1;"),
        "{}",
        doc.markdown
    );

    // Custom fetcher verifies TTL cache hit.
    let mem = Arc::new(MemoryFetch::new());
    mem.enqueue_ok(MemoryResponse {
        status: 200,
        headers: vec![("content-type".into(), "text/html".into())],
        body: b"<html><head><title>Cached</title></head><body><p>Hello</p></body></html>".to_vec(),
    });
    let cached_tool = WebFetchTool::with_custom_fetcher(mem.clone());
    let first = cached_tool
        .execute(
            vibevalley_agent::tools::WebFetchArgs {
                url: "https://example.com/cached".into(),
                max_chars: None,
            },
            &ctx,
        )
        .await
        .unwrap();
    let second = cached_tool
        .execute(
            vibevalley_agent::tools::WebFetchArgs {
                url: "https://example.com/cached".into(),
                max_chars: None,
            },
            &ctx,
        )
        .await
        .unwrap();
    assert!(!first.details.unwrap().cached);
    assert!(second.details.unwrap().cached);
    assert_eq!(mem.requests().len(), 1);
}

struct LocalTestHttpFetch;

impl Fetch for LocalTestHttpFetch {
    fn fetch_async(
        self: Arc<Self>,
        request: OutboundRequest,
        cancel: CancellationToken,
    ) -> vibevalley_kit::net::outbound::BoxFuture<'static, std::result::Result<OutboundResponse, FetchError>> {
        Box::pin(Http::fetch_async(request, Some(cancel)))
    }
}

#[tokio::test]
async fn web_search_cache_and_deep_search_multi_hop_citations_and_pills() {
    let search_hits = Arc::new(AtomicUsize::new(0));
    let fetch_hits = Arc::new(AtomicUsize::new(0));
    let s_hits = search_hits.clone();
    let f1 = fetch_hits.clone();
    let f2 = fetch_hits.clone();
    let f3 = fetch_hits.clone();

    let addr_holder = Arc::new(Mutex::new(String::new()));
    let addr_for_search = addr_holder.clone();

    let app = Router::new()
        .route(
            "/search",
            get(move |uri: Uri| {
                s_hits.fetch_add(1, Ordering::SeqCst);
                let base = addr_for_search.lock().clone();
                let q = uri
                    .query()
                    .and_then(|qs| url::form_urlencoded::parse(qs.as_bytes()).find(|(k, _)| k == "q").map(|(_, v)| v.into_owned()))
                    .unwrap_or_default();
                async move {
                    let body = if q.contains("details") || q.contains("best practices") {
                        json!({
                            "results": [
                                {
                                    "title": "Deep Hop Two Spec",
                                    "url": format!("http://{base}/page2"),
                                    "content": "Secondary verification detail."
                                }
                            ]
                        })
                    } else if q.contains("verification") || q.contains("limitations") {
                        json!({
                            "results": [
                                {
                                    "title": "Deep Hop Three Notes",
                                    "url": format!("http://{base}/page3"),
                                    "content": "Third hop edge case notes."
                                }
                            ]
                        })
                    } else {
                        json!({
                            "results": [
                                {
                                    "title": "Primary Guide",
                                    "url": format!("http://{base}/page1"),
                                    "content": "Primary architecture guide."
                                },
                                {
                                    "title": "Deep Hop Two Spec",
                                    "url": format!("http://{base}/page2"),
                                    "content": "Duplicate URL across hops should deduplicate."
                                }
                            ]
                        })
                    };
                    (StatusCode::OK, [(header::CONTENT_TYPE, "application/json")], body.to_string())
                }
            }),
        )
        .route(
            "/page1",
            get(move || {
                f1.fetch_add(1, Ordering::SeqCst);
                async {
                    (
                        StatusCode::OK,
                        [(header::CONTENT_TYPE, "text/html")],
                        "<html><head><title>Primary Guide Page</title></head><body><h1>Primary</h1><p>Core design finding one.</p></body></html>",
                    )
                }
            }),
        )
        .route(
            "/page2",
            get(move || {
                f2.fetch_add(1, Ordering::SeqCst);
                async {
                    (
                        StatusCode::OK,
                        [(header::CONTENT_TYPE, "text/html")],
                        "<html><head><title>Spec Page Two</title></head><body><p>Secondary spec finding two.</p></body></html>",
                    )
                }
            }),
        )
        .route(
            "/page3",
            get(move || {
                f3.fetch_add(1, Ordering::SeqCst);
                async {
                    (
                        StatusCode::OK,
                        [(header::CONTENT_TYPE, "text/html")],
                        "<html><head><title>Notes Page Three</title></head><body><p>Third hop finding three.</p></body></html>",
                    )
                }
            }),
        );

    let (addr, _guard) = spawn_mock(app).await;
    *addr_holder.lock() = addr.to_string();

    let base_url = format!("http://{addr}");
    let search_tool = WebSearchTool::new(Arc::new(move || SearchSettings {
        engine: SearchProviderKind::Searxng,
        api_key: None,
        base_url: Some(base_url.clone()),
    }));
    let fetch_tool = WebFetchTool::with_custom_fetcher(Arc::new(LocalTestHttpFetch));

    // 1. Verify TtlCache hit on duplicate WebSearchTool query.
    let ctx = ToolContext::background();
    let first = search_tool
        .execute(
            WebSearchArgs {
                query: "vibevalley architecture".into(),
                max_results: Some(5),
            },
            &ctx,
        )
        .await
        .unwrap();
    let second = search_tool
        .execute(
            WebSearchArgs {
                query: "vibevalley architecture".into(),
                max_results: Some(5),
            },
            &ctx,
        )
        .await
        .unwrap();
    assert!(!first.details.unwrap().cached);
    assert!(second.details.unwrap().cached);
    assert_eq!(search_hits.load(Ordering::SeqCst), 1, "duplicate query must hit TtlCache");

    // 2. Verify DeepSearchTool runs 3 hops, emits ToolUpdate pills, deduplicates URLs, and formats [1][2] citations.
    let updates = Arc::new(Mutex::new(Vec::<String>::new()));
    let updates_sink = updates.clone();
    let mut deep_ctx = ToolContext::background();
    deep_ctx.on_update = Some(Arc::new(move |u| updates_sink.lock().push(u.text)));

    let deep = DeepSearchTool::new(search_tool, fetch_tool);
    let out = deep
        .execute(
            DeepSearchArgs {
                query: "vibevalley routing".into(),
                sub_queries: Some(vec!["vibevalley routing overview".into()]),
                max_hops: Some(3),
                max_sources: Some(4),
            },
            &deep_ctx,
        )
        .await
        .unwrap();

    let details = out.details.unwrap();
    assert_eq!(details.hops_completed, 3);
    assert_eq!(details.related_searches.len(), 4);
    assert_eq!(details.sources.len(), 3, "deduplicated page1, page2, page3");
    assert_eq!(fetch_hits.load(Ordering::SeqCst), 3);

    assert!(out.text.contains("[1]"), "{}", out.text);
    assert!(out.text.contains("[2]"), "{}", out.text);
    assert!(out.text.contains("### Sources"), "{}", out.text);
    assert!(out.text.contains("### Related Searches"), "{}", out.text);
    assert!(out.text.contains("Core design finding one."), "{}", out.text);

    let emitted = updates.lock();
    assert_eq!(emitted.len(), 3, "one ToolUpdate per hop");
    for (idx, raw) in emitted.iter().enumerate() {
        let parsed: Value = serde_json::from_str(raw).unwrap();
        assert_eq!(parsed["kind"], "deep_search");
        assert_eq!(parsed["hop"], (idx + 1) as u64);
        assert_eq!(parsed["relatedSearches"].as_array().unwrap().len(), 4);
    }
}

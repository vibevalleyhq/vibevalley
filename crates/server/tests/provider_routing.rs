//! Multi-provider routing (`Setting::resolve_routed_plan`), vendor discovery
//! (Gemini / OpenRouter / Anthropic headers & dynamic pricing), and web search
//! settings (`StoredWebSearch`, `SearchSettings`, `scene_policies.web_search`).

use std::io::Cursor;
use std::sync::Arc;

use serde_json::json;
use vibevalley_agent::{OpenAiDialect, Price, ProviderEndpoint, SearchProviderKind, model_price};
use vibevalley_protocol::{BizCode, ProviderConnectionAdapter, ProviderScene, ProviderUpdate, ProviderVerifyRequest, WebSearchEngine};
use vibevalley_server::context::http::{Fetch, FetchError, Request, Response};
use vibevalley_server::provider::{Provider, connections_over};
use vibevalley_server::setting::{Setting, SettingConfig};

fn mock_fetch(handler: impl Fn(Request) -> Result<Response, FetchError> + Send + Sync + 'static) -> Arc<dyn Fetch> {
    Arc::new(handler)
}

#[test]
fn resolve_routed_plan_covers_all_adapters_and_priority_tiers() {
    let dir = tempfile::tempdir().unwrap();
    vibevalley_kit::rt::block_on(async {
        let setting = Setting::open_async(SettingConfig {
            home: dir.path().into(),
            work_root: dir.path().into(),
            deepseek_api_key: "sk-env-deepseek".into(),
            ..Default::default()
        })
        .await;

        let update: ProviderUpdate = serde_json::from_value(json!({
            "revision": 0,
            "connections": [
                { "id": "ant", "name": "Anthropic", "adapter": "anthropic", "enabled": true, "key": "sk-ant" },
                { "id": "gem", "name": "Gemini", "adapter": "gemini", "enabled": true, "key": "sk-gem" },
                { "id": "or", "name": "OpenRouter", "adapter": "openrouter", "enabled": true, "key": "sk-or" },
                { "id": "kimi", "name": "Kimi", "adapter": "kimi", "enabled": true, "key": "sk-kimi" },
                { "id": "qwen", "name": "Qwen", "adapter": "qwen", "enabled": true, "key": "sk-qwen" },
                { "id": "zhipu", "name": "Zhipu", "adapter": "zhipu", "enabled": true, "key": "sk-zhipu" },
                { "id": "sf", "name": "SiliconFlow", "adapter": "siliconflow", "enabled": true, "key": "sk-sf" },
                { "id": "doubao", "name": "Doubao", "adapter": "doubao", "enabled": true, "key": "sk-doubao" },
                { "id": "oai", "name": "OpenAI", "adapter": "openai", "enabled": true, "key": "sk-oai" },
                { "id": "grok", "name": "Grok", "adapter": "grok", "enabled": true, "key": "sk-grok" },
                { "id": "custom", "name": "Custom", "adapter": "custom", "enabled": true, "key": "sk-custom", "baseUrl": "https://llm.local/v1" },
                { "id": "mm", "name": "MiniMax", "adapter": "minimax", "enabled": true, "key": "sk-mm" },
                { "id": "moss", "name": "MOSS", "adapter": "moss", "enabled": true, "key": "sk-moss" }
            ],
            "orchestrator": { "connection": "ant", "model": "claude-sonnet-4-5" },
            "polish": null, "image": null, "understanding": null,
            "speech": null, "live": null, "speakers": null, "voiceDesign": null,
            "transcription": null, "vision": null,
            "scenePolicies": [
                {
                    "scene": "orchestrator",
                    "fallbacks": [
                        { "connection": "gem", "model": "gemini-2.5-pro" },
                        { "connection": "or", "model": "anthropic/claude-sonnet-4" }
                    ],
                    "webSearch": true
                }
            ]
        }))
        .unwrap();
        setting.update_providers_async(|cur| connections_over(cur, &update)).await.unwrap();

        // Priority 3: empty or exact primary bound model -> primary + fallbacks + DeepSeek env fallback + web_search.
        let primary_plan = setting.resolve_routed_plan(ProviderScene::Orchestrator, "");
        assert!(primary_plan.web_search);
        assert_eq!(primary_plan.targets.len(), 4);
        assert!(matches!(
            &primary_plan.targets[0].endpoint,
            ProviderEndpoint::Anthropic { base_url, key: Some(k) }
            if base_url == "https://api.anthropic.com/v1" && k == "sk-ant"
        ));
        assert_eq!(primary_plan.targets[0].model, "claude-sonnet-4-5");
        assert!(matches!(
            &primary_plan.targets[1].endpoint,
            ProviderEndpoint::Gemini { base_url, key: Some(k) }
            if base_url == "https://generativelanguage.googleapis.com/v1beta" && k == "sk-gem"
        ));
        assert!(matches!(
            &primary_plan.targets[2].endpoint,
            ProviderEndpoint::OpenAiCompat {
                dialect: OpenAiDialect::OpenRouter,
                ..
            }
        ));
        assert_eq!(primary_plan.targets[2].model, "anthropic/claude-sonnet-4");
        assert!(matches!(
            &primary_plan.targets[3].endpoint,
            ProviderEndpoint::OpenAiCompat { dialect: OpenAiDialect::DeepSeek, key: Some(k), .. } if k == "sk-env-deepseek"
        ));

        // Priority 2: non-empty unprefixed model != primary -> routes via primary connection + fallbacks.
        let override_plan = setting.resolve_routed_plan(ProviderScene::Orchestrator, "claude-3-5-haiku");
        assert_eq!(override_plan.targets[0].model, "claude-3-5-haiku");
        assert!(matches!(&override_plan.targets[0].endpoint, ProviderEndpoint::Anthropic { .. }));
        assert_eq!(override_plan.targets.len(), 3);

        // Priority 1: explicit `<prefix>/<model>` matching connection id (including nested OpenRouter `vendor/model`) + fallbacks.
        let or_plan = setting.resolve_routed_plan(ProviderScene::Orchestrator, "or/openai/gpt-4o");
        assert!(matches!(
            &or_plan.targets[0].endpoint,
            ProviderEndpoint::OpenAiCompat {
                dialect: OpenAiDialect::OpenRouter,
                ..
            }
        ));
        assert_eq!(or_plan.targets[0].model, "openai/gpt-4o");

        // Verify dialect mapping across all remaining OpenAI-compatible adapters and MOSS exclusion.
        let expected_dialects = [
            ("kimi/kimi-k2.5", OpenAiDialect::Kimi, "https://api.moonshot.cn/v1"),
            ("qwen/qwen-max", OpenAiDialect::Qwen, "https://dashscope.aliyuncs.com/compatible-mode/v1"),
            ("zhipu/glm-4.5", OpenAiDialect::Zhipu, "https://open.bigmodel.cn/api/paas/v4"),
            ("sf/Qwen/Qwen2.5-72B", OpenAiDialect::SiliconFlow, "https://api.siliconflow.cn/v1"),
            ("doubao/doubao-1.5-pro", OpenAiDialect::Doubao, "https://ark.cn-beijing.volces.com/api/v3"),
            ("oai/gpt-4o", OpenAiDialect::OpenAi, "https://api.openai.com/v1"),
            ("grok/grok-3", OpenAiDialect::Grok, "https://api.x.ai/v1"),
            ("custom/local-model", OpenAiDialect::Custom, "https://llm.local/v1"),
            ("mm/MiniMax-M2.5", OpenAiDialect::MiniMax, "https://api.minimaxi.com/v1"),
        ];
        for (req, expected_dialect, expected_base) in expected_dialects {
            let plan = setting.resolve_routed_plan(ProviderScene::Orchestrator, req);
            assert!(
                matches!(
                    &plan.targets[0].endpoint,
                    ProviderEndpoint::OpenAiCompat { base_url, dialect, key: Some(_) }
                    if base_url == expected_base && *dialect == expected_dialect
                ),
                "unexpected endpoint for {req}: {:?}",
                plan.targets[0]
            );
        }

        // MOSS must not produce a chat endpoint; only bound fallbacks remain.
        let moss_plan = setting.resolve_routed_plan(ProviderScene::Orchestrator, "moss/moss-live-1.0");
        assert!(!moss_plan.targets.iter().any(|t| t.model == "moss-live-1.0"));
    });
}

#[test]
fn gemini_openrouter_and_anthropic_verify_headers_discovery_and_dynamic_pricing() {
    let dir = tempfile::tempdir().unwrap();
    vibevalley_kit::rt::block_on(async {
        let setting = Setting::open_async(SettingConfig {
            home: dir.path().into(),
            work_root: dir.path().into(),
            ..Default::default()
        })
        .await;

        let fetch = mock_fetch(|req| {
            let header = |name: &str| req.headers.iter().find(|(k, _)| k.eq_ignore_ascii_case(name)).map(|(_, v)| v.as_str());
            if req.url == "https://api.anthropic.com/v1/models" {
                assert_eq!(header("x-api-key"), Some("sk-ant"));
                assert_eq!(header("anthropic-version"), Some("2023-06-01"));
                let body = serde_json::to_vec(&json!({
                    "data": [{ "id": "claude-sonnet-4-5", "owned_by": "anthropic" }]
                }))
                .unwrap();
                return Ok(Response {
                    status: 200,
                    headers: vec![],
                    body: Box::new(Cursor::new(body)),
                });
            }
            if req.url == "https://generativelanguage.googleapis.com/v1beta/models" {
                assert_eq!(header("x-goog-api-key"), Some("sk-gem"));
                let body = serde_json::to_vec(&json!({
                    "models": [
                        { "name": "models/gemini-2.5-pro", "inputTokenLimit": 1048576 },
                        { "name": "models/imagen-3.0-generate", "inputTokenLimit": 4096 }
                    ]
                }))
                .unwrap();
                return Ok(Response {
                    status: 200,
                    headers: vec![],
                    body: Box::new(Cursor::new(body)),
                });
            }
            if req.url == "https://openrouter.ai/api/v1/models" {
                assert_eq!(header("authorization"), Some("Bearer sk-or"));
                assert_eq!(header("http-referer"), Some("https://vibevalley.dev"));
                assert_eq!(header("x-title"), Some("VibeValley"));
                let body = serde_json::to_vec(&json!({
                    "data": [
                        {
                            "id": "openrouter-test/claude-sonnet-4",
                            "context_length": 200000,
                            "pricing": { "prompt": "0.000003", "completion": "0.000015" }
                        }
                    ]
                }))
                .unwrap();
                return Ok(Response {
                    status: 200,
                    headers: vec![],
                    body: Box::new(Cursor::new(body)),
                });
            }
            Err(FetchError::Network(format!("unexpected url: {}", req.url)))
        });

        let provider = Provider::new(setting.clone(), fetch, vibevalley_kit::time::system_clock());
        let saved = provider
            .update_async(
                &serde_json::from_value(json!({
                    "revision": 0,
                    "connections": [
                        { "id": "ant", "name": "Anthropic", "adapter": "anthropic", "enabled": true, "key": "sk-ant" },
                        { "id": "gem", "name": "Gemini", "adapter": "gemini", "enabled": true, "key": "sk-gem" },
                        { "id": "or", "name": "OpenRouter", "adapter": "openrouter", "enabled": true, "key": "sk-or" }
                    ],
                    "orchestrator": null, "polish": null, "speech": null, "understanding": null,
                    "image": null, "live": null, "speakers": null, "voiceDesign": null,
                    "transcription": null, "vision": null, "scenePolicies": []
                }))
                .unwrap(),
            )
            .await
            .unwrap();

        let s1 = provider
            .verify_async(&ProviderVerifyRequest {
                connection: "ant".into(),
                revision: saved.revision,
            })
            .await
            .unwrap();
        let s2 = provider
            .verify_async(&ProviderVerifyRequest {
                connection: "gem".into(),
                revision: s1.revision,
            })
            .await
            .unwrap();
        let s3 = provider
            .verify_async(&ProviderVerifyRequest {
                connection: "or".into(),
                revision: s2.revision,
            })
            .await
            .unwrap();

        let gem = s3.connections.iter().find(|c| c.id == "gem").unwrap();
        assert_eq!(gem.models[0].id, "gemini-2.5-pro");
        assert_eq!(gem.models[0].context_window, Some(1_048_576));
        assert_eq!(gem.models[0].owner, ProviderConnectionAdapter::Gemini.as_str());

        let or = s3.connections.iter().find(|c| c.id == "or").unwrap();
        assert_eq!(or.models[0].id, "openrouter-test/claude-sonnet-4");
        assert_eq!(or.models[0].context_window, Some(200_000));
        assert_eq!(or.models[0].input_price_usd, Some(3.0));
        assert_eq!(or.models[0].output_price_usd, Some(15.0));

        assert_eq!(
            model_price("openrouter-test/claude-sonnet-4"),
            Some(Price {
                input: 3.0,
                output: 15.0,
                cache_read: 0.0,
            })
        );
    });
}

#[test]
fn web_search_settings_update_redaction_and_scene_policy_retention() {
    let dir = tempfile::tempdir().unwrap();
    vibevalley_kit::rt::block_on(async {
        let setting = Setting::open_async(SettingConfig {
            home: dir.path().into(),
            work_root: dir.path().into(),
            ..Default::default()
        })
        .await;
        let provider = Provider::new(
            setting.clone(),
            Arc::new(vibevalley_server::context::Http),
            vibevalley_kit::time::system_clock(),
        );

        let bad_url: ProviderUpdate = serde_json::from_value(json!({
            "revision": 0,
            "connections": [],
            "orchestrator": null, "polish": null, "speech": null, "understanding": null,
            "image": null, "live": null, "speakers": null, "voiceDesign": null,
            "transcription": null, "vision": null, "scenePolicies": [],
            "webSearch": { "engine": "tavily", "key": "tvly-test-1234", "baseUrl": "ftp://bad" }
        }))
        .unwrap();
        assert_eq!(provider.update_async(&bad_url).await.unwrap_err().biz_code, BizCode::ProviderRefused);

        let saved = provider
            .update_async(
                &serde_json::from_value(json!({
                    "revision": 0,
                    "connections": [
                        { "id": "ds", "name": "DeepSeek", "adapter": "deepseek", "enabled": true, "key": "sk-ds-9999" }
                    ],
                    "orchestrator": null, "polish": null, "speech": null, "understanding": null,
                    "image": null, "live": null, "speakers": null, "voiceDesign": null,
                    "transcription": null, "vision": null,
                    "scenePolicies": [
                        { "scene": "orchestrator", "fallbacks": [], "webSearch": true }
                    ],
                    "webSearch": { "engine": "tavily", "key": " tvly-secret-9876 ", "baseUrl": "https://api.tavily.com/" }
                }))
                .unwrap(),
            )
            .await
            .unwrap();

        let ws = saved.web_search.as_ref().unwrap();
        assert_eq!(ws.engine, WebSearchEngine::Tavily);
        assert_eq!(ws.key.hint.as_deref(), Some("…9876"));
        assert_eq!(ws.base_url.as_deref(), Some("https://api.tavily.com"));
        assert!(!serde_json::to_string(&saved).unwrap().contains("tvly-secret-9876"));

        assert!(setting.live_secrets().iter().any(|s| s == "tvly-secret-9876"));
        let search = setting.search_settings();
        assert_eq!(search.engine, SearchProviderKind::Tavily);
        assert_eq!(search.api_key.as_deref(), Some("tvly-secret-9876"));
        assert_eq!(search.base_url.as_deref(), Some("https://api.tavily.com"));

        // Clearing DeepSeek key via setting.update must preserve scene_policies entry that has `webSearch: Some(true)`.
        setting
            .save_async(serde_json::from_value(json!({ "deepseekApiKey": "" })).unwrap())
            .await
            .unwrap();
        let after_clear = setting.providers();
        assert_eq!(after_clear.scene_policies.len(), 1);
        assert_eq!(after_clear.scene_policies[0].web_search, Some(true));
    });
}

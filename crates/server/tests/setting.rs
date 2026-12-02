//! `setting.*`, ported from VibeValley `platform/setting/setting.test.ts`.

use crate::support::ServerTestExt as _;
use std::os::unix::fs::PermissionsExt;
use std::path::Path;

use serde_json::{Value, json};
use vibevalley_protocol::Secret;
use vibevalley_server::setting::{Setting, SettingConfig};
use vibevalley_server::{App, Config, create_app};

fn config(home: &Path) -> SettingConfig {
    SettingConfig {
        home: home.to_path_buf(),
        work_root: home.join("work"),
        version: "test".into(),
        deepseek_api_key: "sk-from-config-0000".into(),
        ..Default::default()
    }
}

fn file(home: &Path) -> Value {
    serde_json::from_str(&std::fs::read_to_string(home.join("settings.json")).unwrap()).unwrap()
}

fn app(home: &Path) -> App {
    vibevalley_kit::rt::block_on(create_app(Config {
        home: home.to_path_buf(),
        work_root: home.join("work"),
        version: "test".into(),
        deepseek_api_key: "sk-from-config-0000".into(),
        probe_runtimes: false,
        orchestrator_listens: false,
        link_previews: false,
        tick_crons: false,
        ..Config::under(home)
    }))
    .unwrap()
}

fn call(app: &App, op: &str, payload: Value) -> Value {
    serde_json::to_value(app.router().call(op, payload)).unwrap()
}

#[test]
fn a_key_saved_here_wins_over_the_configurations_and_only_its_end_is_shown() {
    let dir = tempfile::tempdir().unwrap();
    let app = app(dir.path());
    let before = call(&app, "setting.get", Value::Null)["data"].clone();
    assert_eq!(before["deepseekApiKey"], json!({ "source": "config", "hint": "…0000" }));
    assert!(before["paths"].get("worktrees").is_none());
    assert!(before["paths"].get("pkm").is_none());
    let after = call(
        &app,
        "setting.update",
        json!({ "deepseekApiKey": " sk-saved-in-settings-1234 ", "locale": "en" }),
    )["data"]
        .clone();
    assert_eq!(after["deepseekApiKey"], json!({ "source": "settings", "hint": "…1234" }));
    assert_eq!(after["locale"], "en");
    assert_eq!(after["readiness"]["orchestrator"], json!({ "ready": true }));
    assert_eq!(after["readiness"]["call"], json!({ "ready": false, "missing": "mossAccount" }));
    assert!(!after.to_string().contains("sk-saved"));
    let mode = std::fs::metadata(dir.path().join("settings.json")).unwrap().permissions().mode() & 0o777;
    assert_eq!(mode, 0o600);
    let saved_file = file(dir.path());
    assert_eq!(saved_file["locale"], "en");
    assert!(saved_file.get("deepseekApiKey").is_none());
    assert_eq!(saved_file["providers"]["connections"][0]["adapter"], "deepseek");
    assert_eq!(saved_file["providers"]["connections"][0]["key"], "sk-saved-in-settings-1234");
    let cleared = call(&app, "setting.update", json!({ "deepseekApiKey": "" }))["data"].clone();
    assert_eq!(cleared["deepseekApiKey"], json!({ "source": "config", "hint": "…0000" }));
    assert!(file(dir.path()).get("deepseekApiKey").is_none());
    // Read again from the file.
    let again = vibevalley_kit::rt::block_on(Setting::open_async(config(dir.path())));
    assert_eq!(again.status().locale, vibevalley_protocol::Locale::En);
    vibevalley_kit::rt::block_on(app.close());
}

#[test]
fn legacy_top_level_deepseek_key_folds_into_unified_providers_on_open() {
    let dir = tempfile::tempdir().unwrap();
    std::fs::write(dir.path().join("settings.json"), r#"{"deepseekApiKey":"sk-legacy-5678"}"#).unwrap();
    let setting = vibevalley_kit::rt::block_on(Setting::open_async(SettingConfig {
        home: dir.path().to_path_buf(),
        work_root: dir.path().join("work"),
        version: "test".into(),
        ..Default::default()
    }));
    assert_eq!(setting.deepseek_api_key().as_ref().map(Secret::expose), Some("sk-legacy-5678"));
    let p_status = setting.provider_status();
    assert_eq!(p_status.connections.len(), 1);
    assert_eq!(p_status.connections[0].adapter, vibevalley_protocol::ProviderConnectionAdapter::DeepSeek);
    assert_eq!(p_status.connections[0].key.hint.as_deref(), Some("…5678"));
}

#[test]
fn nothing_is_saved_when_something_cannot_be_right() {
    let dir = tempfile::tempdir().unwrap();
    let app = app(dir.path());
    let refused = call(&app, "setting.update", json!({ "deepseekApiKey": "short" }));
    assert_eq!(refused["bizCode"], 700007);
    assert!(!dir.path().join("settings.json").exists());
    let problem = call(&app, "setting.validate", json!({ "voice": { "persona": "  " } }));
    assert!(!problem["data"]["problem"].as_str().unwrap().is_empty());
    vibevalley_kit::rt::block_on(app.close());
}

#[test]
fn the_voice_keeps_only_what_differs_from_its_defaults() {
    let dir = tempfile::tempdir().unwrap();
    let app = app(dir.path());
    let before = call(&app, "setting.get", Value::Null)["data"].clone();
    assert!(!before["voiceDefaults"]["persona"].as_str().unwrap().is_empty());
    assert!(!before["voiceDefaults"]["greeting"].as_str().unwrap().is_empty());
    assert_eq!(before["voice"], before["voiceDefaults"]);
    let saved = call(&app, "setting.update", json!({ "voice": { "greeting": "在呢。" } }));
    assert_eq!(saved["data"]["voice"]["greeting"], "在呢。");
    assert_eq!(file(dir.path())["voice"], json!({ "greeting": "在呢。" }));
    let reset = call(&app, "setting.update", json!({ "voice": before["voiceDefaults"] }))["data"].clone();
    assert_eq!(reset["voice"], reset["voiceDefaults"]);
    assert!(file(dir.path()).get("voice").is_none());
    vibevalley_kit::rt::block_on(app.close());
}

#[test]
fn readiness_follows_moss_providers_and_hides_keys() {
    let dir = tempfile::tempdir().unwrap();
    vibevalley_kit::rt::block_on(async {
        let setting = Setting::open_async(config(dir.path())).await;
        let status = serde_json::to_value(setting.status()).unwrap();
        assert_eq!(status["readiness"]["live"], json!({ "ready": false, "missing": "mossAccount" }));
        assert_eq!(status["readiness"]["call"], json!({ "ready": false, "missing": "mossAccount" }));
        assert!(status["readiness"].get("dictation").is_none());
        setting
            .update_providers_async(|p| {
                let mut p = serde_json::to_value(p).unwrap();
                p["revision"] = 1.into();
                p["connections"] = json!([{ "id": "moss", "name": "MOSS", "adapter": "moss", "enabled": true, "key": "test-private-key" }]);
                p["live"] = json!({ "connection": "moss", "model": "moss-live-1.0" });
                Ok(serde_json::from_value(p).unwrap())
            })
            .await
            .unwrap();
        let ready = serde_json::to_value(setting.status()).unwrap();
        assert_eq!(ready["readiness"]["live"], json!({ "ready": true }));
        assert_eq!(ready["readiness"]["call"], json!({ "ready": true }));
        assert_eq!(ready["readiness"]["image"], json!({ "ready": false, "missing": "binding" }));
        assert!(!ready.to_string().contains("test-private-key"));
        assert_eq!(setting.providers().revision, 1);
    });
}

#[test]
fn user_profile_persists_merges_and_clears_fields() {
    let dir = tempfile::tempdir().unwrap();
    let app = app(dir.path());
    let before = call(&app, "setting.get", Value::Null)["data"].clone();
    assert!(before.get("profile").is_none());
    assert_eq!(before["storageBackend"], "local_fs");

    let saved = call(
        &app,
        "setting.update",
        json!({
            "profile": {
                "displayName": "  Lucas  ",
                "avatarPreset": "avatar-orchestrator",
                "tagline": "Building VibeValley"
            }
        }),
    )["data"]
        .clone();
    assert_eq!(
        saved["profile"],
        json!({
            "displayName": "Lucas",
            "avatarPreset": "avatar-orchestrator",
            "tagline": "Building VibeValley"
        })
    );

    // Partial update keeps other fields and allows switching to custom attachment while clearing preset.
    let updated = call(
        &app,
        "setting.update",
        json!({
            "profile": {
                "avatarAttachmentId": "att-123",
                "avatarPreset": ""
            }
        }),
    )["data"]
        .clone();
    assert_eq!(
        updated["profile"],
        json!({
            "displayName": "Lucas",
            "avatarAttachmentId": "att-123",
            "tagline": "Building VibeValley"
        })
    );

    // Clearing all fields drops `profile` from settings.json cleanly.
    let cleared = call(
        &app,
        "setting.update",
        json!({
            "profile": {
                "displayName": "",
                "avatarAttachmentId": "",
                "tagline": ""
            }
        }),
    )["data"]
        .clone();
    assert!(cleared.get("profile").is_none());
    assert!(file(dir.path()).get("profile").is_none());

    // Excessively long displayName is refused.
    let too_long = "x".repeat(81);
    let refused = call(&app, "setting.update", json!({ "profile": { "displayName": too_long } }));
    assert_eq!(refused["bizCode"], 700007);

    vibevalley_kit::rt::block_on(app.close());
}

#[test]
fn github_token_saves_masks_clears_and_never_leaks_via_debug() {
    use vibevalley_server::setting::Secret;

    let dir = tempfile::tempdir().unwrap();
    let cfg = Config {
        home: dir.path().to_path_buf(),
        work_root: dir.path().join("work"),
        version: "test".into(),
        deepseek_api_key: "sk-from-config-0000".into(),
        github_token: Some(Secret::new("ghp_from_config_0000")),
        probe_runtimes: false,
        orchestrator_listens: false,
        link_previews: false,
        tick_crons: false,
        ..Config::under(dir.path())
    };
    let debug_cfg = format!("{:?}", cfg.github_token);
    assert!(!debug_cfg.contains("ghp_from_config_0000"), "Secret Debug must mask github_token");

    let app = vibevalley_kit::rt::block_on(create_app(cfg)).unwrap();
    let before = call(&app, "setting.get", Value::Null)["data"].clone();
    assert_eq!(before["githubToken"], json!({ "source": "config", "hint": "…0000" }));
    assert!(!before.to_string().contains("ghp_from_config"));

    let saved = call(&app, "setting.update", json!({ "githubToken": " github_pat_saved_9999 " }))["data"].clone();
    assert_eq!(saved["githubToken"], json!({ "source": "settings", "hint": "…9999" }));
    assert!(!saved.to_string().contains("github_pat_saved"));
    assert_eq!(file(dir.path())["githubToken"], "github_pat_saved_9999");

    let cleared = call(&app, "setting.update", json!({ "githubToken": "" }))["data"].clone();
    assert_eq!(cleared["githubToken"], json!({ "source": "config", "hint": "…0000" }));
    assert!(file(dir.path()).get("githubToken").is_none());

    vibevalley_kit::rt::block_on(app.close());
}

#[test]
fn non_deepseek_chat_provider_unlocks_orchestrator_readiness_even_unbound() {
    let dir = tempfile::tempdir().unwrap();
    vibevalley_kit::rt::block_on(async {
        let setting = Setting::open_async(SettingConfig {
            home: dir.path().to_path_buf(),
            work_root: dir.path().join("work"),
            version: "test".into(),
            ..Default::default()
        })
        .await;
        assert!(!setting.has_any_chat_key());
        let before = serde_json::to_value(setting.status()).unwrap();
        assert_eq!(before["readiness"]["orchestrator"], json!({ "ready": false, "missing": "deepseekKey" }));

        setting
            .update_providers_async(|p| {
                let mut v = serde_json::to_value(p).unwrap();
                v["revision"] = 1.into();
                v["connections"] = json!([{
                    "id": "anthropic",
                    "name": "Anthropic",
                    "adapter": "anthropic",
                    "enabled": true,
                    "key": "sk-ant-test-key"
                }]);
                Ok(serde_json::from_value(v).unwrap())
            })
            .await
            .unwrap();

        assert!(setting.has_any_chat_key());
        let after = serde_json::to_value(setting.status()).unwrap();
        assert_eq!(after["readiness"]["orchestrator"], json!({ "ready": true }));
        assert_eq!(after["readiness"]["call"], json!({ "ready": false, "missing": "mossAccount" }));
    });
}

#[test]
fn regression_a_startup_deepseek_key_alone_reads_ready_everywhere() {
    let dir = tempfile::tempdir().unwrap();
    vibevalley_kit::rt::block_on(async {
        let setting = Setting::open_async(config(dir.path())).await;
        let status = serde_json::to_value(setting.status()).unwrap();
        let providers = serde_json::to_value(setting.provider_status()).unwrap();
        assert_eq!(status["readiness"]["orchestrator"], json!({ "ready": true }));
        assert_eq!(providers["chat"], status["readiness"]["orchestrator"]);
        assert!(setting.has_any_chat_key());
        let synthesized = &providers["connections"][0];
        assert_eq!(synthesized["key"]["source"], "config");
        assert_eq!(synthesized["models"], json!([]));
    });
}

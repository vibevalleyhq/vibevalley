//! End-to-end integration tests for Issue #199:
//! - Directory-backed Note Cover lifecycle (`asset/cover.<hash>.<ext>`, `manifest.json`, `focalY`, `clear`)
//! - `note.asset.import` across local file, attachment, completed `MediaImageJob`, and URL SSRF validation
//! - Helper session media & cover tool unlock across Execution vs Drafting/ReadOnly modes
//! - Streamable HTTP MCP multimodal image tools (`vv_note_read`, `vv_attachment_read`,
//!   `vv_note_asset_import`, `vv_note_cover_set`, `vv_media_image_create`, `vv_media_job_get`)

use std::io::Write;
use std::sync::Arc;
use std::time::{Duration, Instant};

use base64::Engine as _;
use serde_json::{Value, json};
use vibevalley_oar::scripted::ScriptedRuntime;
use vibevalley_oar::{Capabilities, Installation, McpServer, ModelInfo, Runtime, Session, SessionOptions};
use vibevalley_protocol::{Caller, Toolset};

use crate::support::RouterTestExt as _;

struct Recording {
    inner: ScriptedRuntime,
    opened: std::sync::mpsc::Sender<SessionOptions>,
}

impl Runtime for Recording {
    fn id(&self) -> &str {
        self.inner.id()
    }
    fn display_name(&self) -> &str {
        self.inner.display_name()
    }
    fn capabilities(&self) -> Capabilities {
        self.inner.capabilities()
    }
    fn installation(&self) -> vibevalley_oar::BoxFuture<'_, Installation> {
        self.inner.installation()
    }
    fn list_models(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Vec<ModelInfo>>> {
        self.inner.list_models()
    }
    fn open(&self, opts: SessionOptions) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Arc<dyn Session>>> {
        let _ = self.opened.send(opts.clone());
        self.inner.open(opts)
    }
}

fn valid_png(width: u32, height: u32) -> Vec<u8> {
    let mut b = b"\x89PNG\r\n\x1a\n".to_vec();
    let mut chunk = |kind: &[u8], data: &[u8]| {
        b.extend_from_slice(&(data.len() as u32).to_be_bytes());
        b.extend_from_slice(kind);
        b.extend_from_slice(data);
        let mut crc = crc32fast::Hasher::new();
        crc.update(kind);
        crc.update(data);
        b.extend_from_slice(&crc.finalize().to_be_bytes());
    };
    let mut header = Vec::new();
    header.extend_from_slice(&width.to_be_bytes());
    header.extend_from_slice(&height.to_be_bytes());
    header.extend_from_slice(&[8, 2, 0, 0, 0]);
    chunk(b"IHDR", &header);
    let mut z = flate2::write::ZlibEncoder::new(Vec::new(), flate2::Compression::default());
    z.write_all(&vec![0; ((width * 3 + 1) * height) as usize]).unwrap();
    chunk(b"IDAT", &z.finish().unwrap());
    chunk(b"IEND", &[]);
    b
}

/// Asserts `asset_path` is `asset/cover.<12 hex>.<ext>` and returns it.
fn hashed_cover(asset_path: &Value, ext: &str) -> String {
    let rel = asset_path.as_str().unwrap_or_default().to_owned();
    let hash = rel
        .strip_prefix("asset/cover.")
        .and_then(|rest| rest.strip_suffix(&format!(".{ext}")))
        .unwrap_or_else(|| panic!("cover path {rel:?} is not asset/cover.<hash>.{ext}"));
    assert!(hash.len() == 12 && hash.chars().all(|c| c.is_ascii_hexdigit()), "{rel}");
    rel
}

fn rpc(url: &str, token: Option<&str>, id: i64, method: &str, params: Value) -> Value {
    let body = json!({ "jsonrpc": "2.0", "id": id, "method": method, "params": params });
    vibevalley_kit::rt::block_on(async {
        let mut req = vibevalley_kit::http::loopback_client().post(url).json(&body);
        if let Some(tok) = token {
            req = req.header("authorization", format!("Bearer {tok}"));
        }
        req.send().await.expect("POST /mcp").json().await.expect("JSON-RPC response")
    })
}

fn vibevalley_token_from(opts: &SessionOptions) -> String {
    opts.mcp_servers
        .iter()
        .find_map(|s| match s {
            McpServer::Http { name, headers, .. } if name == "vibevalley" => headers
                .iter()
                .find(|(k, _)| k == "authorization")
                .map(|(_, v)| v.trim_start_matches("Bearer ").to_string()),
            _ => None,
        })
        .expect("vibevalley bearer token")
}

fn setup_offline_image_provider(app: &vibevalley_server::App) {
    let status = app.router().call_as_sync(Caller::User, "provider.get", Value::Null);
    assert_eq!(status.biz_code, 0, "{}", status.message);
    let rev = status.data.unwrap()["revision"].as_i64().unwrap();
    let updated = app.router().call_as_sync(
        Caller::User,
        "provider.update",
        json!({
            "revision": rev,
            "connections": [{"id":"moss","name":"MOSS","adapter":"moss","enabled":true,"key":"test-image-key"}],
            "image": {"connection":"moss","model":"moss-image-base-1.0"},
            "speech": null,
            "speakers": null,
            "voiceDesign": null,
            "transcription": null,
            "understanding": null,
            "live": null,
            "vision": null,
        }),
    );
    assert_eq!(updated.biz_code, 0, "{}", updated.message);
}

#[test]
fn directory_cover_lifecycle_and_asset_import_roundtrip() {
    let dir = tempfile::tempdir().unwrap();
    let mut registry = vibevalley_oar::Registry::new();
    registry.register(Arc::new(ScriptedRuntime::demo()));
    let app = vibevalley_kit::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        vibevalley_server::Config::for_test(dir.path()),
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)).offline_media(),
    ))
    .unwrap();
    setup_offline_image_provider(&app);
    let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
    let base_url = listener.url();

    let call = |op: &str, p: Value| app.router().call_as_sync(Caller::User, op, p);

    // 1. Create a doc note
    let note_res = call("note.create", json!({ "title": "Cover & Import Doc", "noteType": "doc" }));
    assert_eq!(note_res.biz_code, 0, "{}", note_res.message);
    let note_id = note_res.data.unwrap()["id"].as_str().unwrap().to_string();

    // 2. Set cover using Papertrails preset (`preset:morning`)
    let preset_set = call("note.cover.set", json!({ "id": note_id, "assetPath": "preset:morning", "focalY": 0.25 }));
    assert_eq!(preset_set.biz_code, 0, "{}", preset_set.message);
    let cover = preset_set.data.unwrap();
    let preset_rel = hashed_cover(&cover["assetPath"], "webp");
    assert_eq!(cover["mime"], "image/webp");
    assert_eq!(cover["source"], "preset");
    assert_eq!(cover["focalY"], 0.25);

    // Verify manifest.json and the hashed cover exist and GET /api/v1/note/{id}/cover serves it
    let note_dir = dir.path().join("note").join(&note_id);
    assert!(note_dir.join(&preset_rel).is_file());
    let manifest: Value = serde_json::from_str(&std::fs::read_to_string(note_dir.join("manifest.json")).unwrap()).unwrap();
    assert_eq!(manifest["meta"]["cover"]["assetPath"], preset_rel.as_str());
    assert_eq!(manifest["meta"]["cover"]["focalY"], 0.25);
    assert!(manifest["files"].as_array().unwrap().iter().any(|v| v.as_str() == Some(preset_rel.as_str())));

    let (status, content_type, body) = vibevalley_kit::rt::block_on(async {
        let cover_http = vibevalley_kit::http::loopback_client()
            .get(format!("{base_url}/api/v1/note/{note_id}/cover"))
            .header("authorization", format!("Bearer {}", listener.local_token().unwrap()))
            .send()
            .await
            .unwrap();
        let status = cover_http.status();
        let content_type = cover_http.header("content-type").unwrap().to_owned();
        let body = cover_http.bytes().await.unwrap();
        (status, content_type, body)
    });
    assert_eq!(status, 200);
    assert_eq!(content_type, "image/webp");
    assert!(!body.is_empty());

    // 3. Reposition focalY only (clamped out-of-bounds value -> 1.0)
    let repos = call("note.cover.set", json!({ "id": note_id, "focalY": 1.8 }));
    assert_eq!(repos.biz_code, 0, "{}", repos.message);
    assert_eq!(repos.data.unwrap()["focalY"], 1.0);
    let manifest_after_repos: Value = serde_json::from_str(&std::fs::read_to_string(note_dir.join("manifest.json")).unwrap()).unwrap();
    assert_eq!(manifest_after_repos["meta"]["cover"]["focalY"], 1.0);

    // 4. Preserve capture behavior (`seq` + `source: None` writes `.cover-<seq>-...`, not `asset/cover.*`)
    let png_bytes = valid_png(64, 48);
    let png_b64 = base64::engine::general_purpose::STANDARD.encode(&png_bytes);
    let capture_set = call(
        "note.cover.set",
        json!({ "id": note_id, "seq": 99, "mime": "image/png", "data": png_b64, "width": 64, "height": 48 }),
    );
    assert_eq!(capture_set.biz_code, 0, "{}", capture_set.message);
    let capture_cover = capture_set.data.unwrap();
    assert!(capture_cover["assetPath"].is_null(), "capture must not overwrite assetPath: {capture_cover}");
    assert_eq!(capture_cover["seq"], 99);

    // 5. Upload source (`source: "upload"`) writes `asset/cover.<hash>.png`
    let upload_set = call(
        "note.cover.set",
        json!({ "id": note_id, "mime": "image/png", "data": png_b64, "source": "upload", "focalY": 0.4 }),
    );
    assert_eq!(upload_set.biz_code, 0, "{}", upload_set.message);
    let first_upload = upload_set.data.unwrap();
    let upload_rel = hashed_cover(&first_upload["assetPath"], "png");
    assert!(note_dir.join(&upload_rel).is_file());
    assert!(!note_dir.join(&preset_rel).exists());

    // regression (#264): a second cover with the same extension gets a new file path and URL, so the desktop
    // image layer (keyed by path) shows the new picture; the old file is removed.
    let other_png_b64 = base64::engine::general_purpose::STANDARD.encode(valid_png(32, 24));
    let replaced = call(
        "note.cover.set",
        json!({ "id": note_id, "mime": "image/png", "data": other_png_b64, "source": "upload" }),
    );
    assert_eq!(replaced.biz_code, 0, "{}", replaced.message);
    let replaced = replaced.data.unwrap();
    let replaced_rel = hashed_cover(&replaced["assetPath"], "png");
    assert_ne!(replaced_rel, upload_rel);
    assert_ne!(replaced["path"], first_upload["path"]);
    assert!(note_dir.join(&replaced_rel).is_file());
    assert!(!note_dir.join(&upload_rel).exists());

    // 6. Clear cover removes `.cover*`, `asset/cover.*`, and `meta["cover"]`
    let cleared = call("note.cover.set", json!({ "id": note_id, "clear": true }));
    assert_eq!(cleared.biz_code, 0, "{}", cleared.message);
    assert!(cleared.data.unwrap().is_null());
    assert!(!note_dir.join(&replaced_rel).exists());
    assert!(!note_dir.join(".cover.json").exists());
    let manifest_cleared: Value = serde_json::from_str(&std::fs::read_to_string(note_dir.join("manifest.json")).unwrap()).unwrap();
    assert!(manifest_cleared["meta"].get("cover").is_none());
    let after_clear_get = call("note.get", json!({ "id": note_id }));
    assert!(after_clear_get.data.unwrap()["cover"].is_null());

    // 7. `note.asset.import` validations: reject 0 sources, 2 sources, path traversal, non-public URL
    assert_ne!(call("note.asset.import", json!({ "id": note_id })).biz_code, 0);
    assert_ne!(
        call(
            "note.asset.import",
            json!({ "id": note_id, "sourcePath": "preset:day", "url": "https://example.com/a.png" })
        )
        .biz_code,
        0
    );
    assert_ne!(call("note.asset.import", json!({ "id": note_id, "sourcePath": "../secret.png" })).biz_code, 0);
    assert_ne!(
        call("note.asset.import", json!({ "id": note_id, "url": "https://127.0.0.1/a.png" })).biz_code,
        0
    );

    // 8. Import from local PNG file + appendMediaBlock + setAsCover
    let local_png = dir.path().join("hero-local.png");
    std::fs::write(&local_png, &png_bytes).unwrap();
    let imported_local = call(
        "note.asset.import",
        json!({
            "id": note_id,
            "sourcePath": local_png.to_string_lossy(),
            "targetPath": "asset/imported-hero.png",
            "appendMediaBlock": true,
            "setAsCover": true,
            "focalY": 0.6,
            "caption": "Local hero"
        }),
    );
    assert_eq!(imported_local.biz_code, 0, "{}", imported_local.message);
    let imp_data = imported_local.data.unwrap();
    assert_eq!(imp_data["assetPath"], "asset/imported-hero.png");
    hashed_cover(&imp_data["cover"]["assetPath"], "png");
    assert_eq!(imp_data["cover"]["focalY"], 0.6);
    assert!(imp_data["appendedBlockId"].as_str().is_some());

    let doc_view = call("note.doc.view", json!({ "id": note_id }));
    let blocks = doc_view.data.unwrap()["blocks"].as_array().unwrap().clone();
    assert!(
        blocks
            .iter()
            .any(|b| b["type"] == "media" && b["src"] == "asset/imported-hero.png" && b["caption"] == "Local hero"),
        "{blocks:?}"
    );

    // 9. Import from completed MediaImageJob
    let job_res = call(
        "media.image.create",
        json!({
            "id": "job-cover-1",
            "prompt": "paper landscape",
            "format": "text",
            "width": 256,
            "height": 256,
            "enhance": false,
            "watermark": false
        }),
    );
    assert_eq!(job_res.biz_code, 0, "{}", job_res.message);
    let deadline = Instant::now() + Duration::from_secs(5);
    loop {
        let j = call("media.job.get", json!({ "id": "job-cover-1" })).data.unwrap();
        if j["phase"] == "ready" {
            break;
        }
        assert!(Instant::now() < deadline, "media job did not finish: {j}");
        vibevalley_kit::rt::block_on(async { vibevalley_kit::task::sleep(Duration::from_millis(25)).await });
    }
    let imported_ai = call(
        "note.asset.import",
        json!({
            "id": note_id,
            "mediaJobId": "job-cover-1",
            "appendMediaBlock": true,
            "setAsCover": true,
            "focalY": 0.3
        }),
    );
    assert_eq!(imported_ai.biz_code, 0, "{}", imported_ai.message);
    let ai_data = imported_ai.data.unwrap();
    assert_eq!(ai_data["cover"]["source"], "ai");
    assert_eq!(ai_data["cover"]["prompt"], "paper landscape");
    assert_eq!(ai_data["cover"]["focalY"], 0.3);

    drop(listener);
    vibevalley_kit::rt::block_on(app.close());
}

#[test]
fn external_mcp_multimodal_tools_and_helper_media_unlock() {
    let dir = tempfile::tempdir().unwrap();
    let (opened_tx, opened_rx) = std::sync::mpsc::channel();
    let mut registry = vibevalley_oar::Registry::new();
    registry.register(Arc::new(Recording {
        inner: ScriptedRuntime::demo(),
        opened: opened_tx,
    }));
    let app = vibevalley_kit::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        vibevalley_server::Config::for_test(dir.path()),
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)).offline_media(),
    ))
    .unwrap();
    setup_offline_image_provider(&app);
    let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
    let door = format!("{}/mcp", listener.url());
    app.set_mcp_url(door.clone());

    let call = |op: &str, p: Value| app.router().call_as_sync(Caller::User, op, p);
    assert!(call("repo.create", json!({ "name": "farm" })).data.is_some());

    // 1. External Streamable HTTP MCP (no bearer token): check new tools listed & multimodal flows
    let ext_tools = rpc(&door, None, 1, "tools/list", json!({}));
    let ext_names: Vec<&str> = ext_tools["result"]["tools"]
        .as_array()
        .unwrap()
        .iter()
        .filter_map(|t| t["name"].as_str())
        .collect();
    for expected in [
        "vv_attachment_read",
        "vv_note_asset_import",
        "vv_note_cover_set",
        "vv_media_image_create",
        "vv_media_job_get",
    ] {
        assert!(ext_names.contains(&expected), "missing {expected} in {ext_names:?}");
    }

    // Create note & generate AI image over external MCP
    let note_made = rpc(
        &door,
        None,
        2,
        "tools/call",
        json!({ "name": "vv_note_create", "arguments": { "title": "MCP Cover Note", "noteType": "doc" } }),
    );
    let note_id = serde_json::from_str::<Value>(note_made["result"]["content"][0]["text"].as_str().unwrap()).unwrap()["id"]
        .as_str()
        .unwrap()
        .to_string();

    let img_req = rpc(
        &door,
        None,
        3,
        "tools/call",
        json!({
            "name": "vv_media_image_create",
            "arguments": { "id": "ext-img-1", "prompt": "autumn papercraft ridge", "width": 256, "height": 256 }
        }),
    );
    assert_eq!(img_req["result"]["isError"], false, "{img_req}");

    let deadline = Instant::now() + Duration::from_secs(5);
    let attachment_id = loop {
        let job_res = rpc(
            &door,
            None,
            4,
            "tools/call",
            json!({ "name": "vv_media_job_get", "arguments": { "id": "ext-img-1" } }),
        );
        let job: Value = serde_json::from_str(job_res["result"]["content"][0]["text"].as_str().unwrap()).unwrap();
        if job["phase"] == "ready" {
            break job["attachment"]["id"].as_str().unwrap().to_string();
        }
        assert!(Instant::now() < deadline, "ext-img-1 did not finish: {job}");
        vibevalley_kit::rt::block_on(async { vibevalley_kit::task::sleep(Duration::from_millis(25)).await });
    };

    // vv_attachment_read returns ContentBlock::Image + Text meta (and exportToPath writes raw bytes without base64)
    let att_read = rpc(
        &door,
        None,
        5,
        "tools/call",
        json!({ "name": "vv_attachment_read", "arguments": { "id": attachment_id } }),
    );
    assert_eq!(att_read["result"]["isError"], false, "{att_read}");
    let att_blocks = att_read["result"]["content"].as_array().unwrap();
    assert_eq!(att_blocks[0]["type"], "image");
    assert_eq!(att_blocks[0]["mimeType"], "image/png");
    assert_eq!(att_blocks[1]["type"], "text");
    assert!(!att_blocks[1]["text"].as_str().unwrap().contains(&att_blocks[0]["data"].as_str().unwrap()[..16]));

    let att_export = dir.path().join("exports/att.png");
    let att_exported = rpc(
        &door,
        None,
        6,
        "tools/call",
        json!({
            "name": "vv_attachment_read",
            "arguments": { "id": attachment_id, "exportToPath": att_export.to_string_lossy() }
        }),
    );
    assert_eq!(att_exported["result"]["isError"], false, "{att_exported}");
    assert_eq!(att_exported["result"]["content"].as_array().unwrap().len(), 1);
    assert!(att_export.is_file());
    assert!(
        rpc(
            &door,
            None,
            7,
            "tools/call",
            json!({ "name": "vv_attachment_read", "arguments": { "id": attachment_id, "exportToPath": "../escape.png" } })
        )["result"]["isError"]
            == true
    );

    // Import via vv_note_asset_import (from mediaJobId) & set as cover
    let imported = rpc(
        &door,
        None,
        8,
        "tools/call",
        json!({
            "name": "vv_note_asset_import",
            "arguments": { "id": note_id, "mediaJobId": "ext-img-1", "targetPath": "asset/ridge.png", "setAsCover": true, "focalY": 0.45 }
        }),
    );
    assert_eq!(imported["result"]["isError"], false, "{imported}");

    // vv_note_read on asset/ridge.png returns ContentBlock::Image + Text meta
    let note_img = rpc(
        &door,
        None,
        9,
        "tools/call",
        json!({ "name": "vv_note_read", "arguments": { "id": note_id, "path": "asset/ridge.png" } }),
    );
    assert_eq!(note_img["result"]["isError"], false, "{note_img}");
    let note_blocks = note_img["result"]["content"].as_array().unwrap();
    assert_eq!(note_blocks[0]["type"], "image");
    assert_eq!(note_blocks[0]["mimeType"], "image/png");
    let note_meta: Value = serde_json::from_str(note_blocks[1]["text"].as_str().unwrap()).unwrap();
    assert_eq!(note_meta["path"], "asset/ridge.png");
    assert_eq!(note_meta["width"], 256);
    assert_eq!(note_meta["height"], 256);

    // vv_note_read with exportToPath writes atomically without base64
    let note_export = dir.path().join("exports/ridge.png");
    let exported_note_img = rpc(
        &door,
        None,
        10,
        "tools/call",
        json!({
            "name": "vv_note_read",
            "arguments": { "id": note_id, "path": "asset/ridge.png", "exportToPath": note_export.to_string_lossy() }
        }),
    );
    assert_eq!(exported_note_img["result"]["isError"], false, "{exported_note_img}");
    assert!(note_export.is_file());
    let exp_json: Value = serde_json::from_str(exported_note_img["result"]["content"][0]["text"].as_str().unwrap()).unwrap();
    assert!(exp_json.get("content").is_none());
    assert_eq!(exp_json["width"], 256);

    // vv_note_cover_set updates preset & clears cleanly
    let cover_preset = rpc(
        &door,
        None,
        11,
        "tools/call",
        json!({ "name": "vv_note_cover_set", "arguments": { "id": note_id, "assetPath": "preset:night", "focalY": 0.8 } }),
    );
    assert_eq!(cover_preset["result"]["isError"], false, "{cover_preset}");
    let cover_json: Value = serde_json::from_str(cover_preset["result"]["content"][0]["text"].as_str().unwrap()).unwrap();
    hashed_cover(&cover_json["assetPath"], "webp");
    assert_eq!(cover_json["source"], "preset");

    // 2. Helper session in Execution mode with Media + Note toolsets can generate images and set cover
    let mut exec_helper = vibevalley_kit::rt::block_on(app.test_internals().agent.profile.store.install_template("reviewer")).unwrap();
    exec_helper.runtime = "scripted".into();
    exec_helper.name = "MediaHelper".into();
    exec_helper.toolsets = vec![Toolset::Issue, Toolset::Note, Toolset::Media];
    vibevalley_kit::rt::block_on(app.test_internals().agent.profile.store.save(exec_helper)).unwrap();

    let exec_issue = call(
        "issue.create",
        json!({ "title": "Generate diagram", "repo": "farm", "deliver": "change", "agent": "MediaHelper" }),
    );
    let exec_issue_id = exec_issue.data.unwrap()["id"].as_str().unwrap().to_string();
    assert_eq!(call("issue.status.update", json!({ "id": exec_issue_id, "status": "todo" })).biz_code, 0);
    let exec_opts = opened_rx.recv_timeout(Duration::from_secs(5)).expect("exec helper opened");
    let exec_token = vibevalley_token_from(&exec_opts);

    let exec_list = rpc(&door, Some(&exec_token), 20, "tools/list", json!({}));
    let exec_names: Vec<&str> = exec_list["result"]["tools"]
        .as_array()
        .unwrap()
        .iter()
        .filter_map(|t| t["name"].as_str())
        .collect();
    for expected in [
        "media_image_create",
        "media_job_get",
        "media_job_list",
        "media_job_cancel",
        "media_job_download",
        "note_cover_set",
        "note_asset_import",
    ] {
        assert!(exec_names.contains(&expected), "exec helper missing {expected}: {exec_names:?}");
    }

    let helper_img = rpc(
        &door,
        Some(&exec_token),
        21,
        "tools/call",
        json!({
            "name": "media_image_create",
            "arguments": {
                "id": "helper-img-1",
                "prompt": "storybook cottage",
                "format": "text",
                "width": 256,
                "height": 256,
                "enhance": false,
                "watermark": false
            }
        }),
    );
    assert_eq!(helper_img["result"]["isError"], false, "{helper_img}");

    let helper_cover = rpc(
        &door,
        Some(&exec_token),
        22,
        "tools/call",
        json!({
            "name": "note_cover_set",
            "arguments": { "id": note_id, "assetPath": "preset:paper", "focalY": 0.5 }
        }),
    );
    assert_eq!(helper_cover["result"]["isError"], false, "{helper_cover}");

    // 3. Helper session in ReadOnlyAnswer mode: media_job_get is exposed, write tools are blocked
    let ro_issue = call(
        "issue.create",
        json!({ "title": "Readonly media check", "repo": "farm", "deliver": "answer", "agent": "MediaHelper" }),
    );
    let ro_issue_id = ro_issue.data.unwrap()["id"].as_str().unwrap().to_string();
    assert_eq!(call("issue.status.update", json!({ "id": ro_issue_id, "status": "todo" })).biz_code, 0);
    let ro_opts = opened_rx.recv_timeout(Duration::from_secs(5)).expect("readonly helper opened");
    let ro_token = vibevalley_token_from(&ro_opts);

    let ro_list = rpc(&door, Some(&ro_token), 30, "tools/list", json!({}));
    let ro_names: Vec<&str> = ro_list["result"]["tools"]
        .as_array()
        .unwrap()
        .iter()
        .filter_map(|t| t["name"].as_str())
        .collect();
    assert!(ro_names.contains(&"media_job_get"), "{ro_names:?}");
    assert!(ro_names.contains(&"note_file_get"), "{ro_names:?}");
    assert!(!ro_names.contains(&"media_image_create"), "{ro_names:?}");
    assert!(!ro_names.contains(&"note_asset_import"), "{ro_names:?}");
    assert!(!ro_names.contains(&"note_cover_set"), "{ro_names:?}");

    let ro_blocked = rpc(
        &door,
        Some(&ro_token),
        31,
        "tools/call",
        json!({ "name": "note_cover_set", "arguments": { "id": note_id, "clear": true } }),
    );
    assert_eq!(ro_blocked["result"]["isError"], true, "{ro_blocked}");

    drop(listener);
    vibevalley_kit::rt::block_on(app.close());
}

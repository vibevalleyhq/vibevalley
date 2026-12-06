use serde_json::{Value, json};
use std::{io::Cursor, path::Path};
use v_core::testing::async_test;
use vibevalley_protocol::{BizCode, Caller, MediaInputPhase, MediaInputRequest};
use vibevalley_server::{App, Config, Router, create_app};

async fn database(root: &Path) -> sqlx::SqliteConnection {
    use sqlx::ConnectOptions;
    sqlx::sqlite::SqliteConnectOptions::new()
        .filename(root.join("server.db"))
        .connect()
        .await
        .unwrap()
}

async fn app_at(dir: &Path) -> App {
    create_app(Config::for_test(dir)).await.unwrap()
}

async fn setup() -> (tempfile::TempDir, App) {
    let dir = tempfile::tempdir().unwrap();
    let app = app_at(dir.path()).await;
    (dir, app)
}

fn request() -> MediaInputRequest {
    serde_json::from_value(json!({"kind":"image","mime":"image/png","name":"猫.png","size":24})).unwrap()
}

fn png() -> Vec<u8> {
    let mut b = b"\x89PNG\r\n\x1a\n".to_vec();
    b.resize(24, 0);
    b
}

async fn ok(r: &Router, op: &str, p: Value) -> Value {
    let e = r.call_as(Caller::User, op, p).await;
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
}

#[test]
fn protocol_adopts_a_kept_attachment_and_delete_preserves_its_bytes() {
    async_test(async {
        let (_dir, app) = setup().await;
        let files = &app.test_internals().storage.attachment;
        let inputs = &app.test_internals().storage.media_input;
        let router = app.router();
        let file = files.keep(png(), "猫.png".into(), "image/png".into()).await.unwrap();
        let r = ok(router, "media.input.adopt", json!({"attachment":file.id})).await;
        assert_eq!(r["phase"], "ready");
        assert_eq!(r["hash"], file.id);
        let id = r["id"].as_str().unwrap();
        assert_eq!(ok(router, "media.input.list", Value::Null).await, json!([r]));
        assert_eq!(
            ok(router, "media.input.previewDelete", json!({"id":id})).await["does"]
                .as_array()
                .unwrap()
                .len(),
            1
        );
        assert_eq!(std::fs::read(inputs.content(id).await.unwrap().path).unwrap(), png());
        ok(router, "media.input.delete", json!({"id":id})).await;
        ok(router, "media.input.delete", json!({"id":id})).await;
        assert!(files.path_of(&file.id).is_file());
        assert_eq!(ok(router, "media.input.previewDelete", json!({"id":id})).await, json!({"does":[]}));
        assert_ne!(
            router
                .call_as(Caller::Orchestrator, "media.input.create", serde_json::to_value(request()).unwrap())
                .await
                .biz_code,
            0
        );
        app.close().await;
    });
}

#[test]
fn invalid_metadata_sizes_and_disguised_files_are_refused_and_upload_can_retry() {
    async_test(async {
        let (_dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let router = app.router();
        for (field, value) in [
            ("size", json!(15)),
            ("size", json!(30_000_001)),
            ("mime", json!("audio/wav")),
            ("name", json!("../cat.png")),
            ("name", json!("\n")),
            ("name", json!(" ")),
        ] {
            let mut r = serde_json::to_value(request()).unwrap();
            r[field] = value;
            assert_eq!(
                router.call_as(Caller::User, "media.input.create", r).await.biz_code,
                BizCode::MediaRefused.code()
            );
        }
        let r = inputs.create(&request()).await.unwrap();
        for bytes in [vec![0; 24], png()[..20].to_vec(), vec![1; 25]] {
            assert!(inputs.upload(&r.id, Box::new(Cursor::new(bytes))).await.is_err());
            assert_eq!(inputs.get(&r.id).await.unwrap().phase, MediaInputPhase::Failed);
        }
        let ready = inputs.upload(&r.id, Box::new(Cursor::new(png()))).await.unwrap();
        assert_eq!(ready.phase, MediaInputPhase::Ready);
        assert_eq!(inputs.upload(&r.id, Box::new(Cursor::new(Vec::<u8>::new()))).await.unwrap(), ready);
        app.close().await;
    });
}

#[test]
fn pins_admission_rollback_expiry_and_restart() {
    async_test(async {
        let (dir, app) = setup().await;
        let r = app.test_internals().storage.media_input.create(&request()).await.unwrap();
        app.test_internals()
            .storage
            .media_input
            .upload(&r.id, Box::new(Cursor::new(png())))
            .await
            .unwrap();
        let bad = app.test_internals().storage.media_input.pin(&[r.id.clone(), "missing".into()], "job").await;
        assert!(bad.is_err());
        assert!(app.test_internals().storage.media_input.get(&r.id).await.unwrap().can_delete);
        app.test_internals()
            .storage
            .media_input
            .pin(&[r.id.clone(), r.id.clone()], "job")
            .await
            .unwrap();
        assert!(!app.test_internals().storage.media_input.get(&r.id).await.unwrap().can_delete);
        assert!(app.test_internals().storage.media_input.delete(&r.id).await.is_err());
        let mut conn = database(dir.path()).await;
        sqlx::query("update media_input set expires_at=0").execute(&mut conn).await.unwrap();
        app.test_internals().storage.media_input.sweep().await.unwrap();
        assert!(app.test_internals().storage.media_input.content(&r.id).await.is_ok());
        app.close().await;

        let restored = app_at(dir.path()).await;
        let inputs = &restored.test_internals().storage.media_input;
        assert!(!inputs.get(&r.id).await.unwrap().can_delete);
        inputs.release("job").await.unwrap();
        assert!(inputs.content(&r.id).await.is_err());
        inputs.sweep().await.unwrap();
        assert!(inputs.list().await.unwrap().is_empty());
        let interrupted = inputs.create(&request()).await.unwrap();
        sqlx::query("update media_input set phase='uploading' where id=?1")
            .bind(&interrupted.id)
            .execute(&mut conn)
            .await
            .unwrap();
        restored.close().await;

        let reopened = app_at(dir.path()).await;
        assert_eq!(
            reopened.test_internals().storage.media_input.get(&interrupted.id).await.unwrap().phase,
            MediaInputPhase::Failed
        );
        reopened.close().await;
    });
}

#[test]
fn quota_and_corrupted_content() {
    async_test(async {
        let (dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let files = &app.test_internals().storage.attachment;
        let mut r = request();
        r.kind = vibevalley_protocol::MediaInputKind::Audio;
        r.mime = "audio/wav".into();
        r.size = 512_000_000;
        for _ in 0..4 {
            inputs.create(&r).await.unwrap();
        }
        assert!(inputs.create(&r).await.is_err());
        let mut db = database(dir.path()).await;
        sqlx::query("update media_input set expires_at=0").execute(&mut db).await.unwrap();
        inputs.sweep().await.unwrap();
        let input = inputs.create(&request()).await.unwrap();
        let ready = inputs.upload(&input.id, Box::new(Cursor::new(png()))).await.unwrap();
        std::fs::write(files.path_of(ready.hash.as_ref().unwrap()), vec![1; 24]).unwrap();
        assert!(inputs.content(&input.id).await.is_err());
        for _ in 1..256 {
            inputs.create(&request()).await.unwrap();
        }
        assert!(inputs.create(&request()).await.is_err());
    });
}

#[test]
fn active_upload_cannot_be_deleted_or_pinned() {
    async_test(async {
        let (_dir, app) = setup().await;
        let inputs = app.test_internals().storage.media_input.clone();
        let r = inputs.create(&request()).await.unwrap();
        struct Paused {
            entered: std::sync::mpsc::Sender<()>,
            resume: std::sync::mpsc::Receiver<()>,
            bytes: Cursor<Vec<u8>>,
            first: bool,
        }
        impl std::io::Read for Paused {
            fn read(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
                if self.first {
                    self.first = false;
                    self.entered.send(()).unwrap();
                    self.resume.recv().unwrap();
                }
                std::io::Read::read(&mut self.bytes, b)
            }
        }
        let (tx, rx) = std::sync::mpsc::channel();
        let (go, wait) = std::sync::mpsc::channel();
        let i = inputs.clone();
        let id = r.id.clone();
        let task = v_core::task::spawn(async move {
            i.upload(
                &id,
                Box::new(Paused {
                    entered: tx,
                    resume: wait,
                    bytes: Cursor::new(png()),
                    first: true,
                }),
            )
            .await
        });
        v_core::task::spawn_blocking(move || rx.recv_timeout(std::time::Duration::from_secs(2)).unwrap())
            .await
            .unwrap();
        assert!(!inputs.get(&r.id).await.unwrap().can_delete);
        assert!(inputs.delete(&r.id).await.is_err());
        assert!(inputs.pin(&[r.id], "job").await.is_err());
        go.send(()).unwrap();
        assert!(task.await.unwrap().is_ok());
    });
}

#[test]
fn audio_requires_more_than_a_container_header() {
    async_test(async {
        let (_dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let mut r = request();
        r.kind = vibevalley_protocol::MediaInputKind::Audio;
        r.mime = "audio/wav".into();
        let input = inputs.create(&r).await.unwrap();
        let mut fake = vec![0; 24];
        fake[..4].copy_from_slice(b"RIFF");
        fake[8..12].copy_from_slice(b"WAVE");
        assert!(inputs.upload(&input.id, Box::new(Cursor::new(fake))).await.is_err());
        let mut wav = Vec::new();
        wav.extend_from_slice(b"RIFF");
        wav.extend_from_slice(&196u32.to_le_bytes());
        wav.extend_from_slice(b"WAVEfmt ");
        wav.extend_from_slice(&16u32.to_le_bytes());
        wav.extend_from_slice(&1u16.to_le_bytes());
        wav.extend_from_slice(&1u16.to_le_bytes());
        wav.extend_from_slice(&8000u32.to_le_bytes());
        wav.extend_from_slice(&16000u32.to_le_bytes());
        wav.extend_from_slice(&2u16.to_le_bytes());
        wav.extend_from_slice(&16u16.to_le_bytes());
        wav.extend_from_slice(b"data");
        wav.extend_from_slice(&160u32.to_le_bytes());
        wav.resize(204, 0);
        let mut truncated = wav.clone();
        truncated[4..8].copy_from_slice(&200u32.to_le_bytes());
        r.size = truncated.len() as i64;
        let broken = inputs.create(&r).await.unwrap();
        assert!(inputs.upload(&broken.id, Box::new(Cursor::new(truncated))).await.is_err());
        r.size = wav.len() as i64;
        let input = inputs.create(&r).await.unwrap();
        assert_eq!(
            inputs.upload(&input.id, Box::new(Cursor::new(wav))).await.unwrap().phase,
            MediaInputPhase::Ready
        );
    });
}

#[test]
fn real_http_upload_preview_ranges_and_origin_checks() {
    async_test(async {
        let (_dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let listener = vibevalley_server::gateway::http::serve(app.server(), "127.0.0.1:0".parse().unwrap()).unwrap();
        let client = v_net::http::loopback_client();
        let bearer = format!("Bearer {}", listener.local_token().unwrap());
        let r = inputs.create(&request()).await.unwrap();
        let url = format!("{}/api/v1/media/input/{}/content", listener.url(), r.id);
        let ready: Value = client
            .put(&url)
            .header("authorization", &bearer)
            .header("content-type", "application/octet-stream")
            .body_bytes(png())
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap();
        assert_eq!(ready["data"]["phase"], "ready");
        let response = client.get(&url).header("authorization", &bearer).send().await.unwrap();
        assert_eq!(response.status(), 200);
        assert_eq!(response.header("content-security-policy"), Some("sandbox"));
        assert_eq!(response.bytes().await.unwrap().as_slice(), png().as_slice());
        let range = client
            .get(&url)
            .header("authorization", &bearer)
            .header("range", "bytes=2-7")
            .send()
            .await
            .unwrap();
        assert_eq!(range.status(), 206);
        assert_eq!(range.header("content-range"), Some("bytes 2-7/24"));
        assert_eq!(range.bytes().await.unwrap().as_slice(), &png()[2..8]);
        assert_eq!(
            client
                .get(&url)
                .header("authorization", &bearer)
                .header("range", "bytes=30-")
                .send()
                .await
                .unwrap()
                .status(),
            416
        );
        assert_eq!(
            client
                .get(&url)
                .header("authorization", &bearer)
                .header("origin", "https://evil.example")
                .send()
                .await
                .unwrap()
                .status(),
            403
        );
        assert_eq!(
            client
                .put(&url)
                .header("authorization", &bearer)
                .header("content-type", "text/plain")
                .body_bytes(png())
                .send()
                .await
                .unwrap()
                .status(),
            415
        );
        // A reserved upload interrupted before its declared size is failed, then
        // the same reservation can be retried over the real transport.
        let interrupted = inputs.create(&request()).await.unwrap();
        let retry = format!("{}/api/v1/media/input/{}/content", listener.url(), interrupted.id);
        assert!(
            !client
                .put(&retry)
                .header("authorization", &bearer)
                .header("content-type", "application/octet-stream")
                .body_bytes(png()[..20].to_vec())
                .send()
                .await
                .unwrap()
                .is_success()
        );
        assert_eq!(inputs.get(&interrupted.id).await.unwrap().phase, MediaInputPhase::Failed);
        assert!(
            client
                .put(&retry)
                .header("authorization", &bearer)
                .header("content-type", "application/octet-stream")
                .body_bytes(png())
                .send()
                .await
                .unwrap()
                .is_success()
        );
        assert_eq!(inputs.get(&interrupted.id).await.unwrap().phase, MediaInputPhase::Ready);
    });
}

#[test]
fn failed_promotion_keeps_hash_and_refuses_changed_retry() {
    async_test(async {
        let (dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let r = inputs.create(&request()).await.unwrap();
        let mut db = database(dir.path()).await;
        sqlx::raw_sql("create trigger fail_attachment before insert on attachment begin select raise(abort, 'disk failure'); end;")
            .execute(&mut db)
            .await
            .unwrap();
        assert!(inputs.upload(&r.id, Box::new(Cursor::new(png()))).await.is_err());
        let failed = inputs.get(&r.id).await.unwrap();
        assert_eq!(failed.phase, MediaInputPhase::Failed);
        assert!(failed.hash.is_some());
        sqlx::query("drop trigger fail_attachment").execute(&mut db).await.unwrap();
        let mut changed = png();
        changed[23] = 1;
        assert!(inputs.upload(&r.id, Box::new(Cursor::new(changed))).await.is_err());
        assert_eq!(inputs.upload(&r.id, Box::new(Cursor::new(png()))).await.unwrap().phase, MediaInputPhase::Ready);
    });
}

#[test]
fn regression_native_media_paths_stream_validated_files_and_refuse_other_callers() {
    async_test(async {
        let (dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let router = app.router();
        let file = dir.path().join("sample.png");
        std::fs::write(&file, png()).unwrap();
        let reserved = inputs.create(&request()).await.unwrap();
        for caller in [Caller::Orchestrator, Caller::Remote] {
            assert_ne!(
                router
                    .call_as(caller, "media.input.uploadFile", json!({"id":reserved.id,"path":file}))
                    .await
                    .biz_code,
                0
            );
        }
        assert!(inputs.upload_file(&reserved.id, Path::new("relative.png").to_path_buf()).await.is_err());
        assert!(inputs.upload_file(&reserved.id, dir.path().to_path_buf()).await.is_err());
        let ready = ok(router, "media.input.uploadFile", json!({"id":reserved.id,"path":file})).await;
        assert_eq!(ready["phase"], "ready");
        let stored = ok(router, "media.input.file", json!({"id":reserved.id})).await;
        assert_eq!(std::fs::read(stored["path"].as_str().unwrap()).unwrap(), png());
        std::fs::write(stored["path"].as_str().unwrap(), b"changed").unwrap();
        assert_ne!(router.call_as(Caller::User, "media.input.file", json!({"id":reserved.id})).await.biz_code, 0);
        app.close().await;
    });
}

#[test]
fn regression_list_reads_without_write_lock_during_concurrent_transaction() {
    async_test(async {
        let (dir, app) = setup().await;
        let inputs = &app.test_internals().storage.media_input;
        let ready = inputs.create(&request()).await.unwrap();
        inputs.upload(&ready.id, Box::new(Cursor::new(png()))).await.unwrap();
        inputs.pin(std::slice::from_ref(&ready.id), "job-1").await.unwrap();
        let free = inputs.create(&request()).await.unwrap();

        // Hold a SQLite write lock open on a separate connection; `MediaInputStore::list()` must
        // use plain WAL reads without `BEGIN IMMEDIATE` and return immediately.
        let mut writer = database(dir.path()).await;
        sqlx::raw_sql("BEGIN IMMEDIATE").execute(&mut writer).await.unwrap();
        let started = std::time::Instant::now();
        let listed = inputs.list().await.expect("list must succeed while another connection holds write lock");
        assert!(
            started.elapsed() < std::time::Duration::from_secs(1),
            "list blocked on writer lock for {:?}",
            started.elapsed()
        );
        sqlx::raw_sql("ROLLBACK").execute(&mut writer).await.unwrap();

        let ready_entry = listed.iter().find(|i| i.id == ready.id).expect("ready input listed");
        let free_entry = listed.iter().find(|i| i.id == free.id).expect("free input listed");
        assert!(!ready_entry.can_delete);
        assert!(free_entry.can_delete);
    });
}

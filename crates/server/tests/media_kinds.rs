//! Several voices, a designed voice, a clone, a transcript and understanding on the job machine, against MOSS
//! answered offline. One network is kept across restarts, so the vendor remembers what it was asked.
#![allow(clippy::disallowed_types, reason = "synchronous test barrier for recorded fetch calls")]

use crate::support::ServerTestExt as _;

use serde_json::{Value, json};
use std::{
    io::Cursor,
    sync::{Arc, Condvar, Mutex},
    time::Duration,
};
use vibevalley_protocol::Caller;
use vibevalley_server::context::{Fetch, FetchError, Request, Response};
use vibevalley_server::{App, BoxFuture, Config};

struct RecordedFetch {
    inner: Arc<dyn Fetch>,
    calls: Arc<Mutex<Vec<String>>>,
    changed: Arc<Condvar>,
}

impl Fetch for RecordedFetch {
    fn fetch(self: Arc<Self>, r: Request, cancel: v_core::sync::CancellationToken) -> BoxFuture<'static, Result<Response, FetchError>> {
        Box::pin(async move {
            let path = r.url.trim_start_matches("https://api.mosi.cn/v1").to_string();
            self.calls.lock().unwrap().push(format!("{} {path}", r.method));
            self.changed.notify_all();
            self.inner.clone().fetch(r, cancel).await
        })
    }
}

struct Network {
    vendor: Arc<dyn Fetch>,
    download: Arc<dyn Fetch>,
    /// Every vendor request, as `METHOD /path`.
    calls: Arc<Mutex<Vec<String>>>,
}
impl Network {
    fn new() -> Network {
        let (vendor, download) = vibevalley_server::fake::moss::network();
        let calls = Arc::new(Mutex::new(Vec::new()));
        let changed = Arc::new(Condvar::new());
        let recorded: Arc<dyn Fetch> = Arc::new(RecordedFetch {
            inner: vendor,
            calls: calls.clone(),
            changed,
        });
        Network {
            vendor: recorded,
            download,
            calls,
        }
    }
    fn count(&self, call: &str) -> usize {
        self.calls.lock().unwrap().iter().filter(|c| c.starts_with(call)).count()
    }
}
fn start(dir: &std::path::Path, network: &Network) -> App {
    let mut registry = v_oar::Registry::new();
    registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
    v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        Config::for_test(dir),
        vibevalley_server::app::TestOverrides::new()
            .with_registry(Arc::new(registry))
            .with_media_network(network.vendor.clone(), network.download.clone()),
    ))
    .unwrap()
}
fn ok(s: &App, op: &str, p: Value) -> Value {
    let e = s.router().call(op, p);
    assert_eq!(e.biz_code, 0, "{op}: {}", e.message);
    e.data.unwrap_or(Value::Null)
}
fn refused(s: &App, op: &str, p: Value) {
    assert_ne!(s.router().call(op, p).biz_code, 0, "{op} was not refused");
}
/// Binds every media use to one account with `key`; the revision requests then name.
fn bind(s: &App, key: &str) -> i64 {
    let at = ok(s, "provider.get", Value::Null)["revision"].as_i64().unwrap();
    let to = |model: &str| json!({"connection":"moss","model":model});
    let status = ok(
        s,
        "provider.update",
        json!({
            "revision": at,
            "connections": [{"id":"moss","name":"MOSS","adapter":"moss","enabled":true,"key":key}],
            "speech": to("moss-tts-1.0-pro"),
            "speakers": to("moss-ttsd-1.0"),
            "voiceDesign": to("moss-voice-generator-1.0"),
            "transcription": to("moss-transcribe-diarize-pro"),
            "understanding": to("moss-vl-1.0"),
            "image": null, "live": null, "vision": null,
        }),
    );
    status["revision"].as_i64().unwrap()
}
fn input(s: &App, kind: &str, mime: &str, name: &str, bytes: Vec<u8>) -> String {
    let made = ok(s, "media.input.create", json!({"kind":kind,"mime":mime,"name":name,"size":bytes.len()}));
    let id = made["id"].as_str().unwrap().to_string();
    v_core::rt::block_on(s.test_internals().storage.media_input.upload(&id, Box::new(Cursor::new(bytes)))).unwrap();
    id
}
fn picture(s: &App) -> String {
    let mut png = b"\x89PNG\r\n\x1a\n".to_vec();
    png.resize(24, 0);
    input(s, "image", "image/png", "cat.png", png)
}
fn deletable(s: &App, input: &str) -> bool {
    ok(s, "media.input.list", Value::Null)
        .as_array()
        .unwrap()
        .iter()
        .find(|i| i["id"] == input)
        .unwrap()["canDelete"]
        == true
}
fn wait(s: &App, id: &str, phase: &str) -> Value {
    crate::support::wait_until_transition(s.ctx(), Duration::from_secs(10), phase, || {
        let j = ok(s, "media.job.get", json!({"id":id}));
        (j["phase"] == phase).then_some(j)
    })
}
fn dialogue(id: &str, revision: i64, text: &str) -> Value {
    json!({
        "id": id, "connection": "moss", "revision": revision, "format": "wav",
        "speakers": [{"id":"a","voice":"voice-one"},{"id":"b","voice":"voice-two"}],
        "segments": [{"speaker":"a","text":text},{"speaker":"b","text":"Hello back."}],
    })
}
fn design(id: &str, revision: i64, text: &str) -> Value {
    json!({"id":id,"connection":"moss","revision":revision,"format":"wav","text":text,"instruction":"A calm narrator."})
}
fn understanding(id: &str, revision: i64, input: &str, prompt: &str) -> Value {
    json!({"id":id,"connection":"moss","revision":revision,"inputs":[input],"prompt":prompt,"allowUpload":true,"maxOutputTokens":512})
}

#[test]
fn a_dialogue_and_a_designed_voice_are_followed_kept_and_released() {
    v_core::testing::async_test(async {
        let dir = tempfile::tempdir().unwrap();
        let network = Network::new();
        let s = start(dir.path(), &network);
        let revision = bind(&s, "test-audio");
        let made = ok(&s, "media.dialogue.create", dialogue("talk", revision, "Hello there."));
        assert_eq!(
            (&made["kind"], &made["prompt"]),
            (&json!("speakers"), &json!("a: Hello there.\nb: Hello back."))
        );
        let ready = wait(&s, "talk", "ready");
        assert_eq!((&ready["format"], &ready["contentType"]), (&json!("wav"), &json!("audio/wav")));
        assert_eq!(ready["metadata"]["sampleRate"].as_f64(), Some(24000.0));
        assert!((s.test_internals().storage.file(ready["attachment"]["id"].as_str().unwrap())).await.is_ok());
        // The same request is the same job; another under its id is refused; nothing is asked of the vendor twice.
        assert_eq!(ok(&s, "media.dialogue.create", dialogue("talk", revision, "Hello there."))["phase"], "ready");
        refused(&s, "media.dialogue.create", dialogue("talk", revision, "Something else."));
        refused(&s, "media.voiceDesign.create", design("talk", revision, "Hello there."));
        assert_eq!(network.count("POST /audio/speech/speakers"), 1);
        refused(&s, "media.dialogue.create", dialogue("stale", revision + 1, "Hello there."));

        ok(&s, "media.voiceDesign.create", design("voice", revision, "A short line."));
        let voice = wait(&s, "voice", "ready");
        assert_eq!(voice["kind"], "voiceDesign");
        // A short designed voice is an input too, to clone from.
        let preview = voice["previewInput"].as_str().unwrap().to_string();
        assert!(!deletable(&s, &preview));
        assert_eq!(ok(&s, "media.job.previewRelease", json!({"id":"voice"}))["does"].as_array().unwrap().len(), 3);
        let released = ok(&s, "media.job.release", json!({"id":"voice"}));
        assert_eq!((&released["canRelease"], &released["previewInput"]), (&json!(false), &Value::Null));
        assert!(released.get("attachment").is_none());
        assert!(ok(&s, "media.input.list", Value::Null).as_array().unwrap().iter().all(|i| i["id"] != preview));
        s.close().await;
    });
}

#[test]
fn regression_job_admission_rolls_back_input_pins_without_a_second_write() {
    v_core::testing::async_test(async {
        use sqlx::ConnectOptions;
        let dir = tempfile::tempdir().unwrap();
        let network = Network::new();
        let s = start(dir.path(), &network);
        let revision = bind(&s, "test-understanding");
        let image = picture(&s);
        let mut approved = understanding("atomic", revision, &image, "Describe");
        approved["channel"] = json!(s.test_internals().channel.default_channel());
        let mut db = sqlx::sqlite::SqliteConnectOptions::new()
            .filename(dir.path().join("server.db"))
            .connect()
            .await
            .unwrap();
        sqlx::raw_sql(
            "CREATE TRIGGER reject_job BEFORE INSERT ON media_job BEGIN SELECT RAISE(ABORT,'job store failed'); END;
         CREATE TRIGGER reject_unpin BEFORE DELETE ON media_input_pin BEGIN SELECT RAISE(ABORT,'storage unavailable'); END;",
        )
        .execute(&mut db)
        .await
        .unwrap();
        refused(&s, "media.understanding.authorize", approved.clone());
        assert!(deletable(&s, &image));
        refused(&s, "media.job.get", json!({"id":"atomic"}));
        sqlx::raw_sql("DROP TRIGGER reject_job; DROP TRIGGER reject_unpin;")
            .execute(&mut db)
            .await
            .unwrap();

        let r1 = s.router().clone();
        let r2 = s.router().clone();
        let p1 = approved.clone();
        let p2 = approved.clone();
        let (a, b) = tokio::join!(
            v_core::task::spawn(async move { r1.call_as(Caller::User, "media.understanding.authorize", p1).await }),
            v_core::task::spawn(async move { r2.call_as(Caller::User, "media.understanding.authorize", p2).await }),
        );
        let a = a.unwrap();
        let b = b.unwrap();
        assert_eq!(a.biz_code, 0, "{}", a.message);
        assert_eq!(b.biz_code, 0, "{}", b.message);
        assert_eq!(a.data.unwrap()["phase"], "authorized");
        assert_eq!(b.data.unwrap()["phase"], "authorized");
        assert!(!deletable(&s, &image));
        let different = picture(&s);
        let mut conflicting = approved;
        conflicting["inputs"] = json!([different]);
        refused(&s, "media.understanding.authorize", conflicting);
        assert!(!deletable(&s, &image));
        assert!(deletable(&s, &different));
        assert_eq!(network.count("POST /files"), 0);
        ok(&s, "media.job.cancel", json!({"id":"atomic"}));
        assert!(deletable(&s, &image));
        s.close().await;
    });
}

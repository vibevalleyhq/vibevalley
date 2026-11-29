//! Offline integration tests for `note.embed.unfurl`: SSRF blocking, provider normalization,
//! Twitter/X & OpenGraph parsing, `TtlCache` TTL expiration, and offline fallbacks via `MemoryFetch`.

use std::sync::Arc;
use std::time::Duration;

use serde_json::{Value, json};
use vibevalley_kit::core::time::ManualClock;
use vibevalley_kit::net::outbound::{FetchError, MemoryFetch, MemoryResponse};
use vibevalley_protocol::{BizCode, Caller, EmbedKind, Envelope};
use vibevalley_server::note::embed::Unfurler;

use crate::support::RouterTestExt as _;

struct KitClockWrapper(Arc<ManualClock>);

impl vibevalley_core::Clock for KitClockWrapper {
    fn now_ms(&self) -> i64 {
        vibevalley_kit::core::time::Clock::now_ms(&*self.0)
    }
}

fn start_with_fetch(dir: &std::path::Path, fetch: Arc<MemoryFetch>, clock: Arc<ManualClock>) -> vibevalley_server::App {
    let mut registry = vibevalley_runtime::oar::Registry::new();
    registry.register(Arc::new(vibevalley_runtime::oar::scripted::ScriptedRuntime::demo()));
    let http: Arc<dyn vibevalley_kit::net::outbound::Fetch> = Arc::new(MemoryFetch::new());
    let download: Arc<dyn vibevalley_kit::net::outbound::Fetch> = fetch;
    vibevalley_runtime::rt::block_on(vibevalley_server::create_app(vibevalley_server::Config {
        registry: Some(Arc::new(registry)),
        probe_runtimes: false,
        tick_crons: false,
        link_previews: false,
        orchestrator_listens: false,
        media_network: Some((http, download)),
        clock: Arc::new(KitClockWrapper(clock)),
        ..vibevalley_server::Config::under(dir)
    }))
    .unwrap()
}

fn ok(e: Envelope) -> Value {
    assert_eq!(e.biz_code, 0, "{}", e.message);
    e.data.unwrap_or(Value::Null)
}

#[test]
fn ssrf_blocks_non_http_private_loopback_metadata_and_unsafe_redirects() {
    let dir = tempfile::tempdir().unwrap();
    let fetch = Arc::new(MemoryFetch::new());
    let clock = Arc::new(ManualClock::new(1_700_000_000_000));
    let app = start_with_fetch(dir.path(), fetch.clone(), clock);
    let hub = app.router().clone();

    for blocked in [
        "file:///etc/passwd",
        "javascript:alert(1)",
        "http://127.0.0.1:8790/api/v1/slice/board",
        "http://[::1]:8080/secret",
        "http://localhost/admin",
        "http://10.0.0.5/internal",
        "http://172.16.4.2/internal",
        "http://192.168.1.10/router",
        "http://169.254.169.254/latest/meta-data/",
        "https://metadata.google.internal/computeMetadata/v1/",
    ] {
        let env = hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": blocked }));
        assert_eq!(env.biz_code, BizCode::NoteRefused.code(), "expected SSRF refusal for {blocked}");
    }
    assert!(fetch.requests().is_empty(), "direct SSRF blocks must never dispatch network requests");

    // Redirect-based SSRF to loopback / cloud metadata must also be blocked on the redirect hop.
    fetch.enqueue_ok(MemoryResponse::redirect(302, "http://127.0.0.1:8080/internal"));
    let redir_loopback = hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": "https://example.com/go" }));
    assert_eq!(redir_loopback.biz_code, BizCode::NoteRefused.code());

    fetch.enqueue_ok(MemoryResponse::redirect(301, "http://169.254.169.254/latest/meta-data/"));
    let redir_meta = hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": "https://example.com/meta" }));
    assert_eq!(redir_meta.biz_code, BizCode::NoteRefused.code());
    assert_eq!(fetch.requests().len(), 2);
}

#[test]
fn unfurl_normalizes_youtube_bilibili_twitter_opengraph_and_caches_with_ttl() {
    let dir = tempfile::tempdir().unwrap();
    let fetch = Arc::new(MemoryFetch::new());
    let clock = Arc::new(ManualClock::new(1_700_000_000_000));
    let app = start_with_fetch(dir.path(), fetch.clone(), clock.clone());
    let hub = app.router().clone();

    // 1. YouTube oEmbed + nocookie embed URL + startSecs
    fetch.enqueue_ok(MemoryResponse::ok_json(
        br#"{"title":"Papertrails Architecture","author_name":"VibeValley","thumbnail_url":"https://i.ytimg.com/vi/dQw4w9WgXcQ/maxresdefault.jpg"}"#.to_vec(),
    ));
    let yt = ok(hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": "https://youtu.be/dQw4w9WgXcQ?t=1m15s" })));
    assert_eq!(yt["provider"], "youtube");
    assert_eq!(yt["embedUrl"], "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?start=75");
    assert_eq!(yt["startSecs"], 75);
    assert_eq!(yt["title"], "Papertrails Architecture");
    assert_eq!(yt["authorName"], "VibeValley");

    // 2. Bilibili view API + bvid/page/start extraction
    fetch.enqueue_ok(MemoryResponse::ok_json(
        br#"{"code":0,"data":{"title":"Rust Async Internals","desc":"Tokio deep dive","pic":"http://i0.hdslb.com/bfs/archive/cover.jpg","duration":612,"owner":{"name":"Ferris","face":"//i0.hdslb.com/bfs/face/avatar.jpg"},"stat":{"view":12800,"like":940}}}"#
            .to_vec(),
    ));
    let bili = ok(hub.call_as(
        Caller::User,
        "note.embed.unfurl",
        json!({ "url": "https://www.bilibili.com/video/BV1xx411c7mD?p=2&t=30" }),
    ));
    assert_eq!(bili["provider"], "bilibili");
    assert_eq!(bili["bvid"], "BV1xx411c7mD");
    assert_eq!(bili["pageNum"], 2);
    assert_eq!(bili["startSecs"], 30);
    assert_eq!(
        bili["embedUrl"],
        "https://player.bilibili.com/player.html?bvid=BV1xx411c7mD&page=2&t=30&high_quality=1&autoplay=0"
    );
    assert_eq!(bili["thumbnailUrl"], "https://i0.hdslb.com/bfs/archive/cover.jpg");
    assert_eq!(bili["avatarUrl"], "https://i0.hdslb.com/bfs/face/avatar.jpg");
    assert_eq!(bili["durationSecs"], 612);

    // 3. Twitter / X Syndication JSON
    fetch.enqueue_ok(MemoryResponse::ok_json(
        br#"{"text":"Zero background WebViews for Papertrails embeds!","created_at":"2026-11-28T10:00:00.000Z","favorite_count":320,"conversation_count":18,"user":{"name":"Lucas","screen_name":"lucasay","profile_image_url_https":"https://pbs.twimg.com/profile_images/1/a.jpg"}}"#
            .to_vec(),
    ));
    let tw = ok(hub.call_as(
        Caller::User,
        "note.embed.unfurl",
        json!({ "url": "https://twitter.com/lucasay/status/1900000000000001" }),
    ));
    assert_eq!(tw["provider"], "twitter");
    assert_eq!(tw["canonicalUrl"], "https://x.com/lucasay/status/1900000000000001");
    assert_eq!(tw["authorName"], "Lucas");
    assert_eq!(tw["authorHandle"], "@lucasay");
    assert_eq!(tw["description"], "Zero background WebViews for Papertrails embeds!");
    assert_eq!(tw["statsLabel"], "320 likes · 18 replies");
    assert!(tw["embedUrl"].is_null());

    // 4. Generic Web OpenGraph HTML with relative URLs
    fetch.enqueue_ok(MemoryResponse {
        status: 200,
        headers: vec![("content-type".into(), "text/html; charset=utf-8".into())],
        body: br#"<!doctype html><html><head>
            <meta property="og:title" content="VibeValley Docs" />
            <meta property="og:description" content="Block Doc specification" />
            <meta property="og:site_name" content="VibeValley" />
            <meta property="og:image" content="/og.png" />
            <link rel="icon" href="/favicon.png" />
        </head></html>"#
            .to_vec(),
    });
    let web = ok(hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": "https://vibevalley.dev/docs/note" })));
    assert_eq!(web["provider"], "web");
    assert_eq!(web["title"], "VibeValley Docs");
    assert_eq!(web["thumbnailUrl"], "https://vibevalley.dev/og.png");
    assert_eq!(web["faviconUrl"], "https://vibevalley.dev/favicon.png");

    let reqs_before_cache = fetch.requests().len();
    assert_eq!(reqs_before_cache, 4);

    // 5. TtlCache hit: calling again does NOT hit MemoryFetch
    let web_cached = ok(hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": "https://vibevalley.dev/docs/note" })));
    assert_eq!(web_cached["title"], "VibeValley Docs");
    assert_eq!(fetch.requests().len(), reqs_before_cache);

    // 6. Advancing ManualClock past 30 min expires TtlCache and triggers a fresh fetch
    clock.advance(Duration::from_secs(30 * 60 + 1));
    fetch.enqueue_ok(MemoryResponse {
        status: 200,
        headers: vec![("content-type".into(), "text/html; charset=utf-8".into())],
        body: br#"<html><head><title>VibeValley Docs v2</title></head></html>"#.to_vec(),
    });
    let web_refreshed = ok(hub.call_as(Caller::User, "note.embed.unfurl", json!({ "url": "https://vibevalley.dev/docs/note" })));
    assert_eq!(web_refreshed["title"], "VibeValley Docs v2");
    assert_eq!(fetch.requests().len(), reqs_before_cache + 1);
}

#[tokio::test]
async fn offline_and_transient_network_errors_fall_back_to_canonical_meta() {
    let fetch = Arc::new(MemoryFetch::new());
    fetch.enqueue(Err(FetchError::Timeout));
    let clock: vibevalley_kit::core::time::SharedClock = Arc::new(ManualClock::new(1_700_000_000_000));
    let unfurler = Unfurler::new(clock, fetch, true);

    let yt = unfurler
        .unfurl_async("https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=12")
        .await
        .expect("recognized provider falls back cleanly");
    assert_eq!(yt.provider, EmbedKind::Youtube);
    assert_eq!(yt.embed_url.as_deref(), Some("https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?start=12"));
    assert_eq!(yt.thumbnail_url.as_deref(), Some("https://i.ytimg.com/vi/dQw4w9WgXcQ/hqdefault.jpg"));

    // Disabled outbound fetcher still returns canonical parsed metadata.
    let disabled = Unfurler::new(Arc::new(ManualClock::new(0)), Arc::new(MemoryFetch::new()), false);
    let figma = disabled
        .unfurl_async("https://www.figma.com/design/key99/System-Stage")
        .await
        .expect("offline canonical figma");
    assert_eq!(figma.provider, EmbedKind::Figma);
    assert_eq!(figma.title.as_deref(), Some("System Stage"));
}

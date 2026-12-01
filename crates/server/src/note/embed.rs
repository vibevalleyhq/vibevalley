//! External URL metadata unfurling (`note.embed.unfurl`) with SSRF protection and bounded caching.

use std::net::IpAddr;
use std::num::NonZeroUsize;
use std::sync::Arc;
use std::time::Duration;

use parking_lot::{Mutex, RwLock};
use percent_encoding::{NON_ALPHANUMERIC, utf8_percent_encode};
use serde::Deserialize;
use tokio_util::sync::CancellationToken;
use vibevalley_core::note::embed::{enrich_embed_from_html, parse_embed_url};
use vibevalley_i18n::t;
use vibevalley_kit::cache::TtlCache;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::net::outbound::{Fetch, Request, is_forbidden_ip, pinned_public_client, read_max, resolve_public_v4};
use vibevalley_protocol::{ApiError, BizCode, EmbedKind, EmbedMeta, NoteEmbedUnfurlRequest};

use super::Manager;
use crate::context::ApiResultExt as _;

const CACHE_CAPACITY: usize = 256;
const CACHE_TTL: Duration = Duration::from_secs(30 * 60);
const FETCH_TIMEOUT: Duration = Duration::from_secs(8);
const MAX_BODY_BYTES: usize = 512 * 1024;
const MAX_REDIRECTS: usize = 3;

#[derive(Deserialize)]
struct YoutubeOEmbed {
    title: Option<String>,
    author_name: Option<String>,
    thumbnail_url: Option<String>,
}

#[derive(Deserialize)]
struct BilibiliViewResp {
    code: i64,
    data: Option<BilibiliViewData>,
}

#[derive(Deserialize)]
struct BilibiliViewData {
    title: Option<String>,
    desc: Option<String>,
    pic: Option<String>,
    duration: Option<u32>,
    owner: Option<BilibiliOwner>,
    stat: Option<BilibiliStat>,
}

#[derive(Deserialize)]
struct BilibiliOwner {
    name: Option<String>,
    face: Option<String>,
}

#[derive(Deserialize)]
struct BilibiliStat {
    view: Option<u64>,
    like: Option<u64>,
}

#[derive(Deserialize)]
struct TwitterSyndication {
    text: Option<String>,
    created_at: Option<String>,
    favorite_count: Option<u64>,
    conversation_count: Option<u64>,
    user: Option<TwitterUser>,
    #[serde(rename = "mediaDetails")]
    media_details: Option<Vec<TwitterMedia>>,
}

#[derive(Deserialize)]
struct TwitterUser {
    name: Option<String>,
    screen_name: Option<String>,
    profile_image_url_https: Option<String>,
}

#[derive(Deserialize)]
struct TwitterMedia {
    media_url_https: Option<String>,
}

#[derive(Deserialize)]
struct TwitterOEmbed {
    author_name: Option<String>,
    author_url: Option<String>,
    html: Option<String>,
}

enum FetchOutcome {
    Payload { final_url: url::Url, media_type: String, body: Vec<u8> },
    SsrfBlocked(ApiError),
    TransientError,
}

/// SSRF-guarded, bounded-TTL metadata unfurler for external links in Block Doc notes.
pub struct Unfurler {
    cache: Mutex<TtlCache<String, EmbedMeta>>,
    fetch: RwLock<Arc<dyn Fetch>>,
    enabled: bool,
}

impl Unfurler {
    pub fn new(clock: SharedClock, fetch: Arc<dyn Fetch>, enabled: bool) -> Self {
        let cap = NonZeroUsize::new(CACHE_CAPACITY).expect("non-zero cache capacity");
        Self {
            cache: Mutex::new(TtlCache::new(cap, CACHE_TTL, clock)),
            fetch: RwLock::new(fetch),
            enabled,
        }
    }

    pub fn set_fetch(&self, fetch: Arc<dyn Fetch>) {
        *self.fetch.write() = fetch;
    }

    pub fn cache_len(&self) -> usize {
        self.cache.lock().len()
    }

    pub fn clear_cache(&self) {
        self.cache.lock().clear();
    }

    pub async fn unfurl_async(&self, raw_url: &str) -> Result<EmbedMeta, ApiError> {
        let parsed = url::Url::parse(raw_url.trim()).map_err(|e| ApiError::new(BizCode::NoteRefused, format!("invalid embed url: {e}")))?;
        validate_unfurl_url(&parsed)?;

        let mut meta = parse_embed_url(raw_url).map_err(|msg| ApiError::new(BizCode::NoteRefused, msg))?;
        if let Ok(canon) = url::Url::parse(&meta.canonical_url) {
            validate_unfurl_url(&canon)?;
        }

        let cache_key = cache_key_for(&meta);
        if let Some(cached) = self.cache.lock().get(&cache_key).cloned() {
            return Ok(cached);
        }

        if self.enabled {
            let fetcher = self.fetch.read().clone();
            match meta.provider {
                EmbedKind::Twitter => {
                    if let Some(tweet_id) = extract_tweet_id(&meta.canonical_url) {
                        self.enrich_twitter(&fetcher, &mut meta, &tweet_id).await?;
                    } else {
                        self.enrich_html(&fetcher, &mut meta).await?;
                    }
                }
                EmbedKind::Youtube => {
                    self.enrich_youtube(&fetcher, &mut meta).await?;
                }
                EmbedKind::Bilibili => {
                    if let Some(bvid) = meta.bvid.clone() {
                        self.enrich_bilibili(&fetcher, &mut meta, &bvid).await?;
                    } else {
                        self.enrich_html(&fetcher, &mut meta).await?;
                    }
                }
                EmbedKind::Github | EmbedKind::Figma | EmbedKind::Web => {
                    self.enrich_html(&fetcher, &mut meta).await?;
                }
            }
        }

        self.cache.lock().insert(cache_key, meta.clone());
        Ok(meta)
    }

    async fn enrich_youtube(&self, fetcher: &Arc<dyn Fetch>, meta: &mut EmbedMeta) -> Result<(), ApiError> {
        let encoded = utf8_percent_encode(&meta.canonical_url, NON_ALPHANUMERIC).to_string();
        let endpoint = format!("https://www.youtube.com/oembed?url={encoded}&format=json");
        match fetch_public_bytes(fetcher, &endpoint, "application/json, text/html").await {
            FetchOutcome::SsrfBlocked(err) => Err(err),
            FetchOutcome::TransientError => Ok(()),
            FetchOutcome::Payload { final_url, media_type, body } => {
                if media_type.contains("json")
                    && let Ok(oembed) = serde_json::from_slice::<YoutubeOEmbed>(&body)
                {
                    if let Some(title) = oembed.title.filter(|s| !s.trim().is_empty()) {
                        meta.title = Some(title);
                    }
                    if let Some(author) = oembed.author_name.filter(|s| !s.trim().is_empty()) {
                        meta.author_name = Some(author);
                    }
                    if let Some(thumb) = oembed.thumbnail_url.filter(|s| s.starts_with("http")) {
                        meta.thumbnail_url = Some(thumb);
                    }
                } else if is_html_type(&media_type) {
                    let html = String::from_utf8_lossy(&body);
                    enrich_embed_from_html(meta, final_url.as_str(), &html);
                }
                Ok(())
            }
        }
    }

    async fn enrich_bilibili(&self, fetcher: &Arc<dyn Fetch>, meta: &mut EmbedMeta, bvid: &str) -> Result<(), ApiError> {
        let endpoint = format!("https://api.bilibili.com/x/web-interface/view?bvid={bvid}");
        match fetch_public_bytes(fetcher, &endpoint, "application/json, text/html").await {
            FetchOutcome::SsrfBlocked(err) => Err(err),
            FetchOutcome::TransientError => Ok(()),
            FetchOutcome::Payload { final_url, media_type, body } => {
                if media_type.contains("json")
                    && let Ok(resp) = serde_json::from_slice::<BilibiliViewResp>(&body)
                    && resp.code == 0
                    && let Some(data) = resp.data
                {
                    if let Some(title) = data.title.filter(|s| !s.trim().is_empty()) {
                        meta.title = Some(title);
                    }
                    if let Some(desc) = data.desc.filter(|s| !s.trim().is_empty()) {
                        meta.description = Some(desc);
                    }
                    if let Some(pic) = data.pic.filter(|s| !s.trim().is_empty()) {
                        meta.thumbnail_url = Some(normalize_https_url(&pic));
                    }
                    if let Some(dur) = data.duration {
                        meta.duration_secs = Some(dur);
                    }
                    if let Some(owner) = data.owner {
                        if let Some(name) = owner.name.filter(|s| !s.trim().is_empty()) {
                            meta.author_name = Some(name);
                        }
                        if let Some(face) = owner.face.filter(|s| !s.trim().is_empty()) {
                            meta.avatar_url = Some(normalize_https_url(&face));
                        }
                    }
                    if let Some(stat) = data.stat {
                        let views = stat.view.unwrap_or(0);
                        let likes = stat.like.unwrap_or(0);
                        meta.stats_label = Some(t("server.note.embedStats.video", &[("views", count(views)), ("likes", count(likes))]));
                    }
                } else if is_html_type(&media_type) {
                    let html = String::from_utf8_lossy(&body);
                    enrich_embed_from_html(meta, final_url.as_str(), &html);
                }
                Ok(())
            }
        }
    }

    async fn enrich_twitter(&self, fetcher: &Arc<dyn Fetch>, meta: &mut EmbedMeta, tweet_id: &str) -> Result<(), ApiError> {
        let syndication_url = format!("https://cdn.syndication.twimg.com/tweet-result?id={tweet_id}&lang=en");
        match fetch_public_bytes(fetcher, &syndication_url, "application/json, text/html").await {
            FetchOutcome::SsrfBlocked(err) => return Err(err),
            FetchOutcome::Payload { final_url, media_type, body } => {
                if media_type.contains("json") {
                    if apply_twitter_json(meta, &body) {
                        return Ok(());
                    }
                } else if is_html_type(&media_type) {
                    let html = String::from_utf8_lossy(&body);
                    enrich_embed_from_html(meta, final_url.as_str(), &html);
                    return Ok(());
                }
            }
            FetchOutcome::TransientError => {}
        }

        let encoded = utf8_percent_encode(&meta.canonical_url, NON_ALPHANUMERIC).to_string();
        let oembed_url = format!("https://publish.twitter.com/oembed?url={encoded}&omit_script=1");
        match fetch_public_bytes(fetcher, &oembed_url, "application/json, text/html").await {
            FetchOutcome::SsrfBlocked(err) => Err(err),
            FetchOutcome::TransientError => Ok(()),
            FetchOutcome::Payload { final_url, media_type, body } => {
                if media_type.contains("json") {
                    let _ = apply_twitter_json(meta, &body);
                } else if is_html_type(&media_type) {
                    let html = String::from_utf8_lossy(&body);
                    enrich_embed_from_html(meta, final_url.as_str(), &html);
                }
                Ok(())
            }
        }
    }

    async fn enrich_html(&self, fetcher: &Arc<dyn Fetch>, meta: &mut EmbedMeta) -> Result<(), ApiError> {
        match fetch_public_bytes(fetcher, &meta.canonical_url, "text/html,application/xhtml+xml").await {
            FetchOutcome::SsrfBlocked(err) => Err(err),
            FetchOutcome::TransientError => Ok(()),
            FetchOutcome::Payload { final_url, media_type, body } => {
                if is_html_type(&media_type) {
                    let html = String::from_utf8_lossy(&body);
                    enrich_embed_from_html(meta, final_url.as_str(), &html);
                }
                Ok(())
            }
        }
    }
}

pub(super) async fn unfurl_embed_async(mgr: &Manager, req: &NoteEmbedUnfurlRequest) -> Result<EmbedMeta, ApiError> {
    mgr.embed.unfurl_async(&req.url).await
}

/// Validates that a URL uses HTTP(S), has no embedded credentials, and does not target
/// localhost, loopback, RFC1918 private networks, CGNAT, or link-local/cloud metadata IPs.
pub fn validate_unfurl_url(url: &url::Url) -> Result<(), ApiError> {
    if !matches!(url.scheme(), "http" | "https") {
        return Err(ApiError::new(BizCode::NoteRefused, "embed url must use http or https"));
    }
    if !url.username().is_empty() || url.password().is_some() {
        return Err(ApiError::new(BizCode::NoteRefused, "embed url must not contain credentials"));
    }
    match url.host() {
        Some(url::Host::Ipv4(ip)) => {
            if is_forbidden_ip(IpAddr::V4(ip)) {
                return Err(ApiError::new(BizCode::NoteRefused, format!("blocked non-public ip: {ip}")));
            }
        }
        Some(url::Host::Ipv6(ip)) => {
            if is_forbidden_ip(IpAddr::V6(ip)) {
                return Err(ApiError::new(BizCode::NoteRefused, format!("blocked non-public ip: {ip}")));
            }
        }
        Some(url::Host::Domain(raw)) => {
            let host = raw.trim_end_matches('.').to_ascii_lowercase();
            if host.is_empty()
                || host == "localhost"
                || host.ends_with(".localhost")
                || host.ends_with(".local")
                || host.ends_with(".internal")
                || host.ends_with(".arpa")
                || host == "metadata"
            {
                return Err(ApiError::new(BizCode::NoteRefused, format!("blocked internal host: {host}")));
            }
            if let Ok(ip) = host.parse::<IpAddr>()
                && is_forbidden_ip(ip)
            {
                return Err(ApiError::new(BizCode::NoteRefused, format!("blocked non-public ip: {ip}")));
            }
        }
        None => return Err(ApiError::new(BizCode::NoteRefused, "embed url must include a host")),
    }
    Ok(())
}

/// Resolves a domain via `resolve_public_v4` and binds a pinned `reqwest::Client` (`pinned_public_client`).
#[allow(dead_code)]
pub async fn fetch_pinned_public_url(url: &url::Url, accept: &str) -> Result<Vec<u8>, ApiError> {
    validate_unfurl_url(url)?;
    let host = url.host_str().ok_or_else(|| ApiError::new(BizCode::NoteRefused, "missing host"))?;
    let addrs = resolve_public_v4(host).await.map_refused(BizCode::NoteRefused)?;
    let client = pinned_public_client(host, &addrs).map_internal()?;
    let resp = client
        .get(url.as_str())
        .timeout(FETCH_TIMEOUT)
        .header("accept", accept)
        .header("user-agent", "VibeValley/1.0")
        .send()
        .await
        .map_internal()?;
    let bytes = resp.bytes().await.map_internal()?;
    if bytes.len() > MAX_BODY_BYTES {
        return Err(ApiError::new(BizCode::NoteRefused, "embed response too large"));
    }
    Ok(bytes.to_vec())
}

async fn fetch_public_bytes(fetcher: &Arc<dyn Fetch>, start_url: &str, accept: &str) -> FetchOutcome {
    let Ok(mut current) = url::Url::parse(start_url) else {
        return FetchOutcome::TransientError;
    };
    if let Err(err) = validate_unfurl_url(&current) {
        return FetchOutcome::SsrfBlocked(err);
    }

    for _hop in 0..=MAX_REDIRECTS {
        let req = Request {
            method: "GET",
            url: current.to_string(),
            headers: vec![("accept".to_owned(), accept.to_owned()), ("user-agent".to_owned(), "VibeValley/1.0".to_owned())],
            body: None,
            timeout: FETCH_TIMEOUT,
        };
        let Ok(resp) = fetcher.clone().fetch_async(req, CancellationToken::new()).await else {
            return FetchOutcome::TransientError;
        };

        if matches!(resp.status, 301 | 302 | 303 | 307 | 308) {
            let Some(loc) = resp.header("location") else {
                return FetchOutcome::TransientError;
            };
            let Ok(next) = current.join(loc.trim()) else {
                return FetchOutcome::SsrfBlocked(ApiError::new(BizCode::NoteRefused, "invalid redirect url"));
            };
            if let Err(err) = validate_unfurl_url(&next) {
                return FetchOutcome::SsrfBlocked(err);
            }
            current = next;
            continue;
        }

        if !(200..300).contains(&resp.status) {
            return FetchOutcome::TransientError;
        }
        let media_type = resp.media_type();
        let mut body = resp.body;
        let Ok(bytes) = tokio::task::spawn_blocking(move || read_max(&mut *body, MAX_BODY_BYTES))
            .await
            .ok()
            .and_then(Result::ok)
            .ok_or(())
        else {
            return FetchOutcome::TransientError;
        };
        return FetchOutcome::Payload {
            final_url: current,
            media_type,
            body: bytes,
        };
    }

    FetchOutcome::TransientError
}

fn cache_key_for(meta: &EmbedMeta) -> String {
    format!("{}|{}|{}", meta.canonical_url, meta.start_secs.unwrap_or(0), meta.page_num.unwrap_or(0))
}

fn is_html_type(media_type: &str) -> bool {
    media_type.is_empty() || media_type.contains("html") || media_type.contains("xml")
}

fn normalize_https_url(raw: &str) -> String {
    let trimmed = raw.trim();
    if let Some(rest) = trimmed.strip_prefix("//") {
        format!("https://{rest}")
    } else if let Some(rest) = trimmed.strip_prefix("http://") {
        format!("https://{rest}")
    } else {
        trimmed.to_owned()
    }
}

fn extract_tweet_id(canonical_url: &str) -> Option<String> {
    let parsed = url::Url::parse(canonical_url).ok()?;
    let segs: Vec<&str> = parsed.path_segments()?.filter(|s| !s.is_empty()).collect();
    if let Some(pos) = segs.iter().position(|&s| s == "status")
        && let Some(id) = segs.get(pos + 1)
        && id.chars().all(|c| c.is_ascii_digit())
    {
        return Some((*id).to_owned());
    }
    None
}

fn apply_twitter_json(meta: &mut EmbedMeta, body: &[u8]) -> bool {
    if let Ok(syn) = serde_json::from_slice::<TwitterSyndication>(body)
        && (syn.text.is_some() || syn.user.is_some())
    {
        if let Some(user) = syn.user {
            if let Some(name) = user.name.filter(|s| !s.trim().is_empty()) {
                meta.author_name = Some(name);
            }
            if let Some(screen) = user.screen_name.filter(|s| !s.trim().is_empty()) {
                meta.author_handle = Some(format!("@{screen}"));
            }
            if let Some(avatar) = user.profile_image_url_https.filter(|s| s.starts_with("http")) {
                meta.avatar_url = Some(avatar);
            }
        }
        if let Some(text) = syn.text.filter(|s| !s.trim().is_empty()) {
            meta.description = Some(text);
        }
        if let Some(created) = syn.created_at.filter(|s| !s.trim().is_empty()) {
            meta.published_at = Some(created);
        }
        if let Some(media) = syn.media_details.and_then(|list| list.into_iter().find_map(|m| m.media_url_https)) {
            meta.thumbnail_url = Some(media);
        }
        if meta.favorite_count_present(syn.favorite_count, syn.conversation_count) {
            let fav = syn.favorite_count.unwrap_or(0);
            let rep = syn.conversation_count.unwrap_or(0);
            meta.stats_label = Some(t("server.note.embedStats.post", &[("likes", count(fav)), ("replies", count(rep))]));
        }
        if let (Some(name), Some(handle)) = (&meta.author_name, &meta.author_handle) {
            meta.title = Some(format!("{name} ({handle})"));
        }
        return true;
    }

    if let Ok(oembed) = serde_json::from_slice::<TwitterOEmbed>(body)
        && (oembed.author_name.is_some() || oembed.html.is_some())
    {
        if let Some(author) = oembed.author_name.filter(|s| !s.trim().is_empty()) {
            meta.author_name = Some(author);
        }
        if let Some(author_url) = oembed.author_url
            && let Some(handle) = author_url.trim_end_matches('/').rsplit('/').next()
            && !handle.is_empty()
            && meta.author_handle.is_none()
        {
            meta.author_handle = Some(format!("@{handle}"));
        }
        if let Some(html) = oembed.html {
            let plain = strip_html_tags(&html);
            if !plain.is_empty() {
                meta.description = Some(plain);
            }
        }
        if let (Some(name), Some(handle)) = (&meta.author_name, &meta.author_handle) {
            meta.title = Some(format!("{name} ({handle})"));
        }
        return true;
    }

    false
}

trait TwitterStatsExt {
    fn favorite_count_present(&self, fav: Option<u64>, rep: Option<u64>) -> bool;
}

impl TwitterStatsExt for EmbedMeta {
    fn favorite_count_present(&self, fav: Option<u64>, rep: Option<u64>) -> bool {
        fav.is_some() || rep.is_some()
    }
}

fn strip_html_tags(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    let mut in_tag = false;
    for ch in raw.chars() {
        match ch {
            '<' => {
                in_tag = true;
                if !out.ends_with(' ') && !out.is_empty() {
                    out.push(' ');
                }
            }
            '>' => in_tag = false,
            _ if !in_tag => out.push(ch),
            _ => {}
        }
    }
    out.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// A provider's counter as a dictionary value.
fn count(n: u64) -> vibevalley_i18n::Value {
    i64::try_from(n).unwrap_or(i64::MAX).into()
}

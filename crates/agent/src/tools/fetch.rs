use std::net::IpAddr;
use std::num::NonZeroUsize;
use std::sync::{Arc, LazyLock};
use std::time::Duration;

use regex::Regex;
use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use url::Url;
use vibevalley_kit::sync::Mutex;

use super::{ReplayPolicy, ToolContext, TypedTool, TypedToolOutput};
use crate::ai::CancelToken;
use vibevalley_kit::cache::TtlCache;
use vibevalley_kit::core::time::system_clock;
use vibevalley_kit::net::outbound::{Fetch, PublicDownload, Request, is_forbidden_ip, public_https, read_max_until};
use vibevalley_oar::BoxFuture;

const FETCH_CACHE_CAPACITY: usize = 128;
const FETCH_CACHE_TTL: Duration = Duration::from_secs(15 * 60);
const FETCH_TIMEOUT: Duration = Duration::from_secs(15);
const MAX_FETCH_BYTES: usize = 2 * 1024 * 1024;
const MAX_REDIRECTS: usize = 3;
const DEFAULT_MAX_CHARS: usize = 16_000;
const MIN_MAX_CHARS: usize = 500;
const MAX_MAX_CHARS: usize = 32_000;

static TITLE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<title[^>]*>(.*?)</title>").expect("title regex"));
static NOISE_BLOCK_RE: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(
        r"(?is)<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>|<noscript\b[^>]*>.*?</noscript>|<svg\b[^>]*>.*?</svg>|<nav\b[^>]*>.*?</nav>|<footer\b[^>]*>.*?</footer>|<header\b[^>]*>.*?</header>|<aside\b[^>]*>.*?</aside>",
    )
    .expect("noise regex")
});
static COMMENT_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<!--.*?-->").expect("comment regex"));
static PRE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<pre[^>]*>(.*?)</pre>").expect("pre regex"));
static CODE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<code[^>]*>(.*?)</code>").expect("code regex"));
static LINK_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r#"(?is)<a\b[^>]*href\s*=\s*["']([^"']*)["'][^>]*>(.*?)</a>"#).expect("link regex"));
static HEADING_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<h([1-4])\b[^>]*>(.*?)</h[1-4]>").expect("heading regex"));
static BLOCKQUOTE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<blockquote\b[^>]*>(.*?)</blockquote>").expect("blockquote regex"));
static LI_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?is)<li\b[^>]*>(.*?)</li>").expect("li regex"));
static BR_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?i)<br\s*/?>").expect("br regex"));
static BLOCK_END_RE: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"(?i)</?(p|div|section|article|main|tr|table|ul|ol|dl|dt|dd|figure|figcaption)\b[^>]*>").expect("block tag regex"));
static TAG_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<[^>]+>").expect("tag regex"));
static MULTI_NL_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\n{3,}").expect("newline regex"));
static NUMERIC_ENTITY_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"&#(x[0-9a-fA-F]+|[0-9]+);").expect("entity regex"));

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct FetchedDocument {
    pub url: String,
    pub title: String,
    pub markdown: String,
    pub truncated: bool,
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub struct WebFetchArgs {
    /// Public HTTPS URL to fetch and extract as readable Markdown.
    pub url: String,
    /// Maximum output character count (clamped to 500..=32000, default 16000).
    #[serde(default)]
    pub max_chars: Option<usize>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct WebFetchDetails {
    pub url: String,
    pub title: String,
    pub truncated: bool,
    pub cached: bool,
}

#[derive(Clone)]
pub struct WebFetchTool {
    cache: Arc<Mutex<TtlCache<String, FetchedDocument>>>,
    custom_fetcher: Option<Arc<dyn Fetch>>,
}

impl Default for WebFetchTool {
    fn default() -> Self {
        Self::new()
    }
}

impl WebFetchTool {
    pub fn new() -> Self {
        Self {
            cache: Arc::new(Mutex::new(TtlCache::new(
                NonZeroUsize::new(FETCH_CACHE_CAPACITY).expect("non-zero cache capacity"),
                FETCH_CACHE_TTL,
                system_clock(),
            ))),
            custom_fetcher: None,
        }
    }

    pub fn with_custom_fetcher(fetcher: Arc<dyn Fetch>) -> Self {
        Self {
            cache: Arc::new(Mutex::new(TtlCache::new(
                NonZeroUsize::new(FETCH_CACHE_CAPACITY).expect("non-zero cache capacity"),
                FETCH_CACHE_TTL,
                system_clock(),
            ))),
            custom_fetcher: Some(fetcher),
        }
    }

    pub async fn fetch_document_async(&self, url: &str) -> Result<FetchedDocument, String> {
        let (doc, _) = self.fetch_document_with_options(url, DEFAULT_MAX_CHARS, &CancelToken::never()).await?;
        Ok(doc)
    }

    pub async fn fetch_document_with_limit(&self, url: &str, max_chars: usize, cancel: &CancelToken) -> Result<(FetchedDocument, bool), String> {
        self.fetch_document_with_options(url, max_chars, cancel).await
    }

    async fn fetch_document_with_options(&self, url: &str, max_chars: usize, cancel: &CancelToken) -> Result<(FetchedDocument, bool), String> {
        if cancel.is_cancelled() {
            return Err("aborted by the user".into());
        }
        let limit = max_chars.clamp(MIN_MAX_CHARS, MAX_MAX_CHARS);
        let cache_key = url.trim().to_string();
        if let Some(cached) = self.cache.lock().get(&cache_key).cloned() {
            return Ok((truncate_document(cached, limit), true));
        }

        let (final_url, media_type, bytes) = match &self.custom_fetcher {
            None => {
                let parsed = Url::parse(cache_key.as_str()).map_err(|_| "URL rejected by SSRF guard: invalid URL".to_string())?;
                if !public_https(&parsed) {
                    return Err("URL rejected by SSRF guard: only public HTTPS URLs on port 443 are allowed".to_string());
                }
                let download = tokio::select! {
                    biased;
                    () = cancel.cancelled() => return Err("aborted by the user".into()),
                    res = PublicDownload::get_bytes_with_redirects_async(&cache_key, FETCH_TIMEOUT, MAX_FETCH_BYTES, MAX_REDIRECTS) => {
                        res.map_err(|e| format!("fetch failed: {e}"))?
                    }
                };
                (download.url.to_string(), download.media_type, download.bytes)
            }
            Some(fetcher) => {
                validate_custom_url(&cache_key)?;
                let tok = cancel.token().cloned().unwrap_or_default();
                let resp = fetcher
                    .clone()
                    .fetch_async(
                        Request {
                            method: "GET",
                            url: cache_key.clone(),
                            headers: vec![("accept".into(), "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.8".into())],
                            body: None,
                            timeout: FETCH_TIMEOUT,
                        },
                        tok.clone(),
                    )
                    .await
                    .map_err(|e| format!("fetch failed: {e}"))?;
                if resp.status >= 400 {
                    return Err(format!("fetch failed: unexpected http status {}", resp.status));
                }
                let media_type = resp.media_type();
                let mut body = resp.body;
                let cancel_flag = cancel.clone();
                let bytes = vibevalley_kit::task::spawn_blocking(move || read_max_until(&mut *body, MAX_FETCH_BYTES, || cancel_flag.is_cancelled()))
                    .await
                    .map_err(|e| format!("fetch join failed: {e}"))?
                    .map_err(|e| format!("fetch read failed: {e}"))?;
                (cache_key.clone(), media_type, bytes)
            }
        };

        let raw_text = String::from_utf8_lossy(&bytes).into_owned();
        let doc = if media_type.contains("html") || looks_like_html(&raw_text) {
            extract_readable_markdown(&raw_text, &final_url, MAX_MAX_CHARS)
        } else {
            FetchedDocument {
                url: final_url,
                title: String::new(),
                markdown: raw_text.trim().to_string(),
                truncated: false,
            }
        };

        self.cache.lock().insert(cache_key, doc.clone());
        Ok((truncate_document(doc, limit), false))
    }
}

fn validate_custom_url(raw: &str) -> Result<(), String> {
    let parsed = Url::parse(raw).map_err(|e| format!("invalid URL: {e}"))?;
    if !matches!(parsed.scheme(), "http" | "https") {
        return Err("URL rejected: unsupported scheme".into());
    }
    if !parsed.username().is_empty() || parsed.password().is_some() {
        return Err("URL rejected: credentials are not allowed".into());
    }
    match parsed.host() {
        Some(url::Host::Ipv4(ip)) if !ip.is_loopback() && is_forbidden_ip(IpAddr::V4(ip)) => {
            return Err(format!("URL rejected by SSRF guard: forbidden IP {ip}"));
        }
        Some(url::Host::Ipv6(ip)) if !ip.is_loopback() && is_forbidden_ip(IpAddr::V6(ip)) => {
            return Err(format!("URL rejected by SSRF guard: forbidden IP {ip}"));
        }
        None => return Err("URL rejected: missing host".into()),
        _ => {}
    }
    Ok(())
}

fn looks_like_html(text: &str) -> bool {
    let lower = text.trim_start().get(..256).unwrap_or(text.trim_start()).to_ascii_lowercase();
    lower.contains("<!doctype html") || lower.contains("<html") || lower.contains("<body") || lower.contains("<article") || lower.contains("<p>")
}

fn truncate_document(mut doc: FetchedDocument, max_chars: usize) -> FetchedDocument {
    let limit = max_chars.clamp(MIN_MAX_CHARS, MAX_MAX_CHARS);
    if doc.markdown.chars().count() > limit {
        let byte_end = doc.markdown.char_indices().nth(limit).map(|(idx, _)| idx).unwrap_or(doc.markdown.len());
        doc.markdown.truncate(byte_end);
        doc.markdown = doc.markdown.trim_end().to_string();
        doc.truncated = true;
    }
    doc
}

pub fn extract_readable_markdown(html: &str, url: &str, max_chars: usize) -> FetchedDocument {
    let title = TITLE_RE
        .captures(html)
        .and_then(|c| c.get(1))
        .map(|m| decode_html_entities(&strip_tags(m.as_str())).trim().to_string())
        .unwrap_or_default();

    let base_url = Url::parse(url).ok();

    let mut text = COMMENT_RE.replace_all(html, "").into_owned();
    text = NOISE_BLOCK_RE.replace_all(&text, "").into_owned();

    text = PRE_RE
        .replace_all(&text, |caps: &regex::Captures| {
            let inner = decode_html_entities(&strip_tags(caps.get(1).map(|m| m.as_str()).unwrap_or("")));
            format!("\n\n```\n{}\n```\n\n", inner.trim())
        })
        .into_owned();

    text = CODE_RE
        .replace_all(&text, |caps: &regex::Captures| {
            let inner = decode_html_entities(&strip_tags(caps.get(1).map(|m| m.as_str()).unwrap_or("")));
            let trimmed = inner.trim();
            if trimmed.is_empty() { String::new() } else { format!("`{trimmed}`") }
        })
        .into_owned();

    text = HEADING_RE
        .replace_all(&text, |caps: &regex::Captures| {
            let level = caps.get(1).and_then(|m| m.as_str().parse::<usize>().ok()).unwrap_or(1);
            let hashes = "#".repeat(level.clamp(1, 4));
            let inner = decode_html_entities(&strip_tags(caps.get(2).map(|m| m.as_str()).unwrap_or("")));
            let trimmed = collapse_inline_ws(inner.trim());
            if trimmed.is_empty() {
                String::new()
            } else {
                format!("\n\n{hashes} {trimmed}\n\n")
            }
        })
        .into_owned();

    text = BLOCKQUOTE_RE
        .replace_all(&text, |caps: &regex::Captures| {
            let inner = decode_html_entities(&strip_tags(caps.get(1).map(|m| m.as_str()).unwrap_or("")));
            let lines: Vec<String> = inner
                .lines()
                .map(|l| collapse_inline_ws(l.trim()))
                .filter(|l| !l.is_empty())
                .map(|l| format!("> {l}"))
                .collect();
            if lines.is_empty() {
                String::new()
            } else {
                format!("\n\n{}\n\n", lines.join("\n"))
            }
        })
        .into_owned();

    text = LINK_RE
        .replace_all(&text, |caps: &regex::Captures| {
            let href = decode_html_entities(caps.get(1).map(|m| m.as_str()).unwrap_or("")).trim().to_string();
            let label = collapse_inline_ws(decode_html_entities(&strip_tags(caps.get(2).map(|m| m.as_str()).unwrap_or(""))).trim());
            if label.is_empty() {
                return String::new();
            }
            if href.is_empty() || href.starts_with('#') || href.to_ascii_lowercase().starts_with("javascript:") {
                return label;
            }
            let resolved = base_url.as_ref().and_then(|b| b.join(&href).ok()).map(|u| u.to_string()).unwrap_or(href);
            format!("[{label}]({resolved})")
        })
        .into_owned();

    text = LI_RE
        .replace_all(&text, |caps: &regex::Captures| {
            let inner = collapse_inline_ws(decode_html_entities(&strip_tags(caps.get(1).map(|m| m.as_str()).unwrap_or(""))).trim());
            if inner.is_empty() { String::new() } else { format!("\n- {inner}") }
        })
        .into_owned();

    text = BR_RE.replace_all(&text, "\n").into_owned();
    text = BLOCK_END_RE.replace_all(&text, "\n\n").into_owned();
    text = strip_tags(&text);
    text = decode_html_entities(&text);

    let normalized_lines: Vec<String> = text
        .lines()
        .map(|line| {
            let trimmed = line.trim_end();
            if trimmed.starts_with("```") || trimmed.starts_with('#') || trimmed.starts_with("- ") || trimmed.starts_with("> ") {
                trimmed.trim_start().to_string()
            } else {
                collapse_inline_ws(trimmed.trim())
            }
        })
        .collect();
    let joined = normalized_lines.join("\n");
    let collapsed = MULTI_NL_RE.replace_all(joined.trim(), "\n\n").into_owned();

    let doc = FetchedDocument {
        url: url.to_string(),
        title,
        markdown: collapsed,
        truncated: false,
    };
    truncate_document(doc, max_chars)
}

fn strip_tags(input: &str) -> String {
    TAG_RE.replace_all(input, "").into_owned()
}

fn collapse_inline_ws(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    let mut prev_ws = false;
    for ch in input.chars() {
        if ch.is_whitespace() {
            if !prev_ws {
                out.push(' ');
                prev_ws = true;
            }
        } else {
            out.push(ch);
            prev_ws = false;
        }
    }
    out
}

pub(crate) fn decode_html_entities(input: &str) -> String {
    let replaced = input
        .replace("&amp;", "&")
        .replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"")
        .replace("&#39;", "'")
        .replace("&apos;", "'")
        .replace("&nbsp;", " ");

    NUMERIC_ENTITY_RE
        .replace_all(&replaced, |caps: &regex::Captures| {
            let raw = caps.get(1).map(|m| m.as_str()).unwrap_or("");
            let code = if let Some(hex) = raw.strip_prefix('x').or_else(|| raw.strip_prefix('X')) {
                u32::from_str_radix(hex, 16).ok()
            } else {
                raw.parse::<u32>().ok()
            };
            code.and_then(char::from_u32)
                .map(|c| c.to_string())
                .unwrap_or_else(|| caps.get(0).map(|m| m.as_str()).unwrap_or("").to_string())
        })
        .into_owned()
}

impl TypedTool for WebFetchTool {
    type Args = WebFetchArgs;
    type Details = WebFetchDetails;

    fn name(&self) -> &'static str {
        "web_fetch"
    }

    fn description(&self) -> &'static str {
        "Fetch a public HTTPS web page and extract its main readable content as Markdown."
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, String>> {
        Box::pin(async move {
            let limit = args.max_chars.unwrap_or(DEFAULT_MAX_CHARS);
            let (doc, cached) = self.fetch_document_with_options(&args.url, limit, &ctx.cancel).await?;
            let text = if doc.title.is_empty() {
                format!("Source: {}\n\n{}", doc.url, doc.markdown)
            } else {
                format!("# {}\nSource: {}\n\n{}", doc.title, doc.url, doc.markdown)
            };
            Ok(TypedToolOutput::ok_with(
                text,
                WebFetchDetails {
                    url: doc.url,
                    title: doc.title,
                    truncated: doc.truncated,
                    cached,
                },
            ))
        })
    }
}

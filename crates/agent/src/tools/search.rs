use std::num::NonZeroUsize;
use std::sync::{Arc, LazyLock};
use std::time::Duration;

use parking_lot::Mutex;
use regex::Regex;
use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use url::Url;

use super::fetch::decode_html_entities;
use super::{ReplayPolicy, ToolContext, TypedTool, TypedToolOutput};
use crate::ai::CancelToken;
use vibevalley_kit::cache::TtlCache;
use vibevalley_kit::core::time::system_clock;
use vibevalley_kit::net::outbound::install_tls;
use vibevalley_oar::BoxFuture;

const SEARCH_CACHE_CAPACITY: usize = 256;
const SEARCH_CACHE_TTL: Duration = Duration::from_secs(15 * 60);
const SEARCH_TIMEOUT: Duration = Duration::from_secs(20);
const DEFAULT_MAX_RESULTS: usize = 8;

static DDG_LINK_RE: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r#"(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>"#).expect("ddg link regex"));
static DDG_SNIPPET_RE: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r#"(?is)<[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</[^>]+>"#).expect("ddg snippet regex"));
static HTML_TAG_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<[^>]+>").expect("html tag regex"));

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum SearchProviderKind {
    #[default]
    Auto,
    Tavily,
    Exa,
    Brave,
    Bocha,
    Searxng,
}

#[derive(Debug, Clone, Default)]
pub struct SearchSettings {
    pub engine: SearchProviderKind,
    pub api_key: Option<String>,
    pub base_url: Option<String>,
}

impl SearchSettings {
    pub fn from_env() -> SearchSettings {
        let engine = match env_non_empty("VIBEVALLEY_SEARCH_ENGINE").map(|s| s.to_ascii_lowercase()).as_deref() {
            Some("tavily") => SearchProviderKind::Tavily,
            Some("exa") => SearchProviderKind::Exa,
            Some("brave") => SearchProviderKind::Brave,
            Some("bocha") => SearchProviderKind::Bocha,
            Some("searxng") => SearchProviderKind::Searxng,
            _ => SearchProviderKind::Auto,
        };

        let base_url = env_non_empty("VIBEVALLEY_SEARCH_BASE_URL").or_else(|| env_non_empty("SEARXNG_BASE_URL"));
        let api_key = match engine {
            SearchProviderKind::Tavily => env_non_empty("VIBEVALLEY_SEARCH_API_KEY").or_else(|| env_non_empty("TAVILY_API_KEY")),
            SearchProviderKind::Exa => env_non_empty("VIBEVALLEY_SEARCH_API_KEY").or_else(|| env_non_empty("EXA_API_KEY")),
            SearchProviderKind::Brave => env_non_empty("VIBEVALLEY_SEARCH_API_KEY").or_else(|| env_non_empty("BRAVE_API_KEY")),
            SearchProviderKind::Bocha => env_non_empty("VIBEVALLEY_SEARCH_API_KEY").or_else(|| env_non_empty("BOCHA_API_KEY")),
            SearchProviderKind::Searxng => env_non_empty("VIBEVALLEY_SEARCH_API_KEY"),
            SearchProviderKind::Auto => env_non_empty("VIBEVALLEY_SEARCH_API_KEY")
                .or_else(|| env_non_empty("TAVILY_API_KEY"))
                .or_else(|| env_non_empty("EXA_API_KEY"))
                .or_else(|| env_non_empty("BRAVE_API_KEY"))
                .or_else(|| env_non_empty("BOCHA_API_KEY")),
        };

        SearchSettings { engine, api_key, base_url }
    }
}

fn env_non_empty(name: &str) -> Option<String> {
    std::env::var(name).ok().map(|v| v.trim().to_string()).filter(|v| !v.is_empty())
}

pub type SearchResolver = Arc<dyn Fn() -> SearchSettings + Send + Sync>;

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct SearchResultItem {
    pub title: String,
    pub url: String,
    pub snippet: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub score: Option<f64>,
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub struct WebSearchArgs {
    /// Search query string.
    pub query: String,
    /// Maximum number of search results (clamped to 1..=20, default 8).
    #[serde(default)]
    pub max_results: Option<usize>,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct WebSearchDetails {
    pub query: String,
    pub engine: SearchProviderKind,
    pub result_count: usize,
    pub cached: bool,
    pub results: Vec<SearchResultItem>,
}

#[derive(Clone)]
pub struct WebSearchTool {
    resolver: SearchResolver,
    cache: Arc<Mutex<TtlCache<String, Vec<SearchResultItem>>>>,
    client: reqwest::Client,
}

impl WebSearchTool {
    pub fn new(resolver: SearchResolver) -> Self {
        install_tls();
        let client = reqwest::Client::builder().timeout(SEARCH_TIMEOUT).build().expect("reqwest WebSearchTool");
        Self {
            resolver,
            cache: Arc::new(Mutex::new(TtlCache::new(
                NonZeroUsize::new(SEARCH_CACHE_CAPACITY).expect("non-zero search cache capacity"),
                SEARCH_CACHE_TTL,
                system_clock(),
            ))),
            client,
        }
    }

    pub async fn search_items(
        &self,
        query: &str,
        max_results: usize,
        cancel: &CancelToken,
    ) -> Result<(Vec<SearchResultItem>, SearchProviderKind, bool), String> {
        if cancel.is_cancelled() {
            return Err("aborted by the user".into());
        }
        let trimmed = query.trim();
        if trimmed.is_empty() {
            return Err("search query must not be empty".into());
        }
        let limit = max_results.clamp(1, 20);
        let settings = (self.resolver)();
        let cache_key = format!("{:?}:{}:{limit}:{trimmed}", settings.engine, settings.base_url.as_deref().unwrap_or(""));

        if let Some(items) = self.cache.lock().get(&cache_key).cloned() {
            return Ok((items, settings.engine, true));
        }

        let (resolved_engine, items) = self.dispatch_search(&settings, trimmed, limit, cancel).await?;
        self.cache.lock().insert(cache_key, items.clone());
        Ok((items, resolved_engine, false))
    }

    async fn dispatch_search(
        &self,
        settings: &SearchSettings,
        query: &str,
        limit: usize,
        cancel: &CancelToken,
    ) -> Result<(SearchProviderKind, Vec<SearchResultItem>), String> {
        let base = settings.base_url.as_deref().map(|u| u.trim_end_matches('/'));
        let key = settings.api_key.as_deref().map(str::trim).filter(|k| !k.is_empty());

        match settings.engine {
            SearchProviderKind::Tavily => {
                let key = key.ok_or_else(|| "Tavily search selected but no API key is configured".to_string())?;
                let items = self.search_tavily(base.unwrap_or("https://api.tavily.com"), key, query, limit, cancel).await?;
                Ok((SearchProviderKind::Tavily, items))
            }
            SearchProviderKind::Exa => {
                let key = key.ok_or_else(|| "Exa search selected but no API key is configured".to_string())?;
                let items = self.search_exa(base.unwrap_or("https://api.exa.ai"), key, query, limit, cancel).await?;
                Ok((SearchProviderKind::Exa, items))
            }
            SearchProviderKind::Brave => {
                let key = key.ok_or_else(|| "Brave search selected but no API key is configured".to_string())?;
                let items = self
                    .search_brave(base.unwrap_or("https://api.search.brave.com"), key, query, limit, cancel)
                    .await?;
                Ok((SearchProviderKind::Brave, items))
            }
            SearchProviderKind::Bocha => {
                let key = key.ok_or_else(|| "Bocha search selected but no API key is configured".to_string())?;
                let items = self.search_bocha(base.unwrap_or("https://api.bochaai.com"), key, query, limit, cancel).await?;
                Ok((SearchProviderKind::Bocha, items))
            }
            SearchProviderKind::Searxng => {
                let items = self.search_searxng(base.unwrap_or("http://127.0.0.1:8080"), query, limit, cancel).await?;
                Ok((SearchProviderKind::Searxng, items))
            }
            SearchProviderKind::Auto => {
                if let Some(k) = key {
                    let items = self.search_tavily(base.unwrap_or("https://api.tavily.com"), k, query, limit, cancel).await?;
                    return Ok((SearchProviderKind::Tavily, items));
                }
                if base.is_none() {
                    if let Some(k) = env_non_empty("TAVILY_API_KEY") {
                        let items = self.search_tavily("https://api.tavily.com", &k, query, limit, cancel).await?;
                        return Ok((SearchProviderKind::Tavily, items));
                    }
                    if let Some(k) = env_non_empty("EXA_API_KEY") {
                        let items = self.search_exa("https://api.exa.ai", &k, query, limit, cancel).await?;
                        return Ok((SearchProviderKind::Exa, items));
                    }
                    if let Some(k) = env_non_empty("BRAVE_API_KEY") {
                        let items = self.search_brave("https://api.search.brave.com", &k, query, limit, cancel).await?;
                        return Ok((SearchProviderKind::Brave, items));
                    }
                    if let Some(k) = env_non_empty("BOCHA_API_KEY") {
                        let items = self.search_bocha("https://api.bochaai.com", &k, query, limit, cancel).await?;
                        return Ok((SearchProviderKind::Bocha, items));
                    }
                }
                let items = self
                    .search_duckduckgo(base.unwrap_or("https://html.duckduckgo.com"), query, limit, cancel)
                    .await?;
                Ok((SearchProviderKind::Auto, items))
            }
        }
    }

    async fn send_cancellable(&self, req: reqwest::RequestBuilder, cancel: &CancelToken) -> Result<(u16, String), String> {
        let resp = tokio::select! {
            biased;
            () = cancel.cancelled() => return Err("aborted by the user".into()),
            res = req.send() => res.map_err(|e| format!("search request failed: {e}"))?,
        };
        let status = resp.status().as_u16();
        let body = tokio::select! {
            biased;
            () = cancel.cancelled() => return Err("aborted by the user".into()),
            res = resp.text() => res.map_err(|e| format!("search response read failed: {e}"))?,
        };
        if status >= 400 {
            return Err(format!("search HTTP {status}: {body}"));
        }
        Ok((status, body))
    }

    async fn search_tavily(&self, base_url: &str, key: &str, query: &str, limit: usize, cancel: &CancelToken) -> Result<Vec<SearchResultItem>, String> {
        let url = format!("{base_url}/search");
        let body = json!({
            "api_key": key,
            "query": query,
            "max_results": limit,
            "search_depth": "basic"
        });
        let (_, text) = self.send_cancellable(self.client.post(&url).json(&body), cancel).await?;
        let val: Value = serde_json::from_str(&text).map_err(|e| format!("invalid Tavily JSON: {e}"))?;
        Ok(parse_json_results(val.get("results"), &["title"], &["url"], &["content", "snippet"], limit))
    }

    async fn search_exa(&self, base_url: &str, key: &str, query: &str, limit: usize, cancel: &CancelToken) -> Result<Vec<SearchResultItem>, String> {
        let url = format!("{base_url}/search");
        let body = json!({
            "query": query,
            "numResults": limit,
            "contents": { "text": true }
        });
        let (_, text) = self
            .send_cancellable(self.client.post(&url).header("x-api-key", key).json(&body), cancel)
            .await?;
        let val: Value = serde_json::from_str(&text).map_err(|e| format!("invalid Exa JSON: {e}"))?;
        Ok(parse_json_results(val.get("results"), &["title"], &["url"], &["text", "snippet"], limit))
    }

    async fn search_brave(&self, base_url: &str, key: &str, query: &str, limit: usize, cancel: &CancelToken) -> Result<Vec<SearchResultItem>, String> {
        let mut parsed = Url::parse(&format!("{base_url}/res/v1/web/search")).map_err(|e| format!("invalid Brave URL: {e}"))?;
        parsed.query_pairs_mut().append_pair("q", query).append_pair("count", &limit.to_string());
        let (_, text) = self
            .send_cancellable(
                self.client.get(parsed).header("X-Subscription-Token", key).header("Accept", "application/json"),
                cancel,
            )
            .await?;
        let val: Value = serde_json::from_str(&text).map_err(|e| format!("invalid Brave JSON: {e}"))?;
        Ok(parse_json_results(
            val.pointer("/web/results"),
            &["title"],
            &["url"],
            &["description", "snippet"],
            limit,
        ))
    }

    async fn search_bocha(&self, base_url: &str, key: &str, query: &str, limit: usize, cancel: &CancelToken) -> Result<Vec<SearchResultItem>, String> {
        let url = format!("{base_url}/v1/web-search");
        let body = json!({
            "query": query,
            "count": limit,
            "summary": true
        });
        let (_, text) = self.send_cancellable(self.client.post(&url).bearer_auth(key).json(&body), cancel).await?;
        let val: Value = serde_json::from_str(&text).map_err(|e| format!("invalid Bocha JSON: {e}"))?;
        let array = val.pointer("/data/webPages/value").or_else(|| val.get("results"));
        Ok(parse_json_results(
            array,
            &["name", "title"],
            &["url"],
            &["summary", "snippet", "description"],
            limit,
        ))
    }

    async fn search_searxng(&self, base_url: &str, query: &str, limit: usize, cancel: &CancelToken) -> Result<Vec<SearchResultItem>, String> {
        let mut parsed = Url::parse(&format!("{base_url}/search")).map_err(|e| format!("invalid SearXNG URL: {e}"))?;
        parsed.query_pairs_mut().append_pair("q", query).append_pair("format", "json");
        let (_, text) = self
            .send_cancellable(self.client.get(parsed).header("Accept", "application/json"), cancel)
            .await?;
        let val: Value = serde_json::from_str(&text).map_err(|e| format!("invalid SearXNG JSON: {e}"))?;
        Ok(parse_json_results(val.get("results"), &["title"], &["url"], &["content", "snippet"], limit))
    }

    async fn search_duckduckgo(&self, base_url: &str, query: &str, limit: usize, cancel: &CancelToken) -> Result<Vec<SearchResultItem>, String> {
        let mut parsed = Url::parse(&format!("{base_url}/html/")).map_err(|e| format!("invalid DuckDuckGo URL: {e}"))?;
        parsed.query_pairs_mut().append_pair("q", query);
        let (_, html) = self
            .send_cancellable(self.client.get(parsed).header("User-Agent", "Mozilla/5.0 (compatible; VibeValley/1.0)"), cancel)
            .await?;
        Ok(parse_duckduckgo_html(&html, limit))
    }
}

fn first_str<'a>(obj: &'a Value, keys: &[&str]) -> Option<&'a str> {
    keys.iter()
        .find_map(|k| obj.get(*k).and_then(Value::as_str))
        .map(str::trim)
        .filter(|s| !s.is_empty())
}

fn parse_json_results(array: Option<&Value>, title_keys: &[&str], url_keys: &[&str], snippet_keys: &[&str], limit: usize) -> Vec<SearchResultItem> {
    array
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|item| {
            let url = first_str(item, url_keys)?.to_string();
            let title = first_str(item, title_keys).unwrap_or(&url).to_string();
            let snippet = first_str(item, snippet_keys).unwrap_or("").to_string();
            let score = item.get("score").and_then(Value::as_f64);
            Some(SearchResultItem { title, url, snippet, score })
        })
        .take(limit)
        .collect()
}

pub(crate) fn parse_duckduckgo_html(html: &str, limit: usize) -> Vec<SearchResultItem> {
    let snippets: Vec<String> = DDG_SNIPPET_RE
        .captures_iter(html)
        .map(|cap| clean_html_text(cap.get(1).map(|m| m.as_str()).unwrap_or("")))
        .collect();

    DDG_LINK_RE
        .captures_iter(html)
        .enumerate()
        .filter_map(|(idx, cap)| {
            let raw_href = decode_html_entities(cap.get(1).map(|m| m.as_str()).unwrap_or(""));
            let url = extract_ddg_target_url(&raw_href);
            if url.is_empty() {
                return None;
            }
            let title = clean_html_text(cap.get(2).map(|m| m.as_str()).unwrap_or(&url));
            let snippet = snippets.get(idx).cloned().unwrap_or_default();
            Some(SearchResultItem {
                title: if title.is_empty() { url.clone() } else { title },
                url,
                snippet,
                score: None,
            })
        })
        .take(limit)
        .collect()
}

fn extract_ddg_target_url(href: &str) -> String {
    let trimmed = href.trim();
    let normalized = if trimmed.starts_with("//") {
        format!("https:{trimmed}")
    } else {
        trimmed.to_string()
    };
    if let Ok(parsed) = Url::parse(&normalized)
        && let Some((_, target)) = parsed.query_pairs().find(|(k, _)| k == "uddg")
    {
        return target.into_owned();
    }
    normalized
}

fn clean_html_text(input: &str) -> String {
    let no_tags = HTML_TAG_RE.replace_all(input, "");
    decode_html_entities(&no_tags).split_whitespace().collect::<Vec<_>>().join(" ")
}

impl TypedTool for WebSearchTool {
    type Args = WebSearchArgs;
    type Details = WebSearchDetails;

    fn name(&self) -> &'static str {
        "web_search"
    }

    fn description(&self) -> &'static str {
        "Search the web for up-to-date information and return ranked URLs and snippets."
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, String>> {
        Box::pin(async move {
            let limit = args.max_results.unwrap_or(DEFAULT_MAX_RESULTS);
            let (results, engine, cached) = self.search_items(&args.query, limit, &ctx.cancel).await?;
            let text = if results.is_empty() {
                format!("No results found for `{}`.", args.query.trim())
            } else {
                let mut out = format!("Search results for `{}`:\n\n", args.query.trim());
                for (idx, item) in results.iter().enumerate() {
                    out.push_str(&format!("{}. [{}]({})", idx + 1, item.title, item.url));
                    if !item.snippet.is_empty() {
                        out.push_str(&format!("\n   {}", item.snippet));
                    }
                    out.push('\n');
                }
                out
            };
            Ok(TypedToolOutput::ok_with(
                text,
                WebSearchDetails {
                    query: args.query,
                    engine,
                    result_count: results.len(),
                    cached,
                    results,
                },
            ))
        })
    }
}

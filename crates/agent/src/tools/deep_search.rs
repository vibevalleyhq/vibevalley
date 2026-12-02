use std::collections::HashSet;
use std::num::NonZeroUsize;
use std::sync::Arc;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use serde_json::json;
use url::Url;
use vibevalley_kit::stream::{self, StreamExt as _};

use super::fetch::{FetchedDocument, WebFetchTool};
use super::search::{SearchResultItem, WebSearchTool};
use super::{ReplayPolicy, ToolContext, TypedTool, TypedToolOutput};
use vibevalley_kit::task::QuotaPool;
use vibevalley_oar::BoxFuture;

const MAX_CONCURRENT_REQUESTS: usize = 4;
const PER_HOST_CONCURRENCY: usize = 2;
const DEFAULT_MAX_HOPS: u8 = 3;
const DEFAULT_MAX_SOURCES: usize = 6;
const RELATED_PILL_COUNT: usize = 4;

#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub struct DeepSearchArgs {
    /// Primary research question or topic.
    pub query: String,
    /// Optional explicit sub-queries for the initial hop.
    #[serde(default)]
    pub sub_queries: Option<Vec<String>>,
    /// Maximum iterative search hops (clamped to 1..=3, default 3).
    #[serde(default)]
    pub max_hops: Option<u8>,
    /// Maximum fetched source pages to synthesize (clamped to 1..=12, default 6).
    #[serde(default)]
    pub max_sources: Option<usize>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct DeepSearchSource {
    pub index: usize,
    pub title: String,
    pub url: String,
    pub excerpt: String,
    pub fetched: bool,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct DeepSearchDetails {
    pub query: String,
    pub hops_completed: u8,
    pub queries_run: Vec<String>,
    pub sources: Vec<DeepSearchSource>,
    pub related_searches: Vec<String>,
}

#[derive(Clone)]
pub struct DeepSearchTool {
    search: WebSearchTool,
    fetch: WebFetchTool,
    quota: Arc<QuotaPool<String>>,
}

impl DeepSearchTool {
    pub fn new(search: WebSearchTool, fetch: WebFetchTool) -> Self {
        Self {
            search,
            fetch,
            quota: Arc::new(QuotaPool::new(
                NonZeroUsize::new(MAX_CONCURRENT_REQUESTS).expect("non-zero global quota"),
                NonZeroUsize::new(PER_HOST_CONCURRENCY).expect("non-zero per-host quota"),
            )),
        }
    }

    async fn run_search_hop(&self, queries: &[String], ctx: &ToolContext) -> Result<Vec<SearchResultItem>, String> {
        let futs: Vec<_> = queries
            .iter()
            .cloned()
            .map(|q| {
                let cancel = ctx.cancel.clone();
                async move {
                    let _permit = self.quota.acquire(format!("search:{q}")).await;
                    if cancel.is_cancelled() {
                        return Err("aborted by the user".to_string());
                    }
                    self.search.search_items(&q, 5, &cancel).await.map(|(items, _, _)| items)
                }
            })
            .collect();
        let outcomes: Vec<_> = stream::iter(futs).buffered(MAX_CONCURRENT_REQUESTS).collect().await;
        let mut combined = Vec::new();
        let mut first_err: Option<String> = None;
        for outcome in outcomes {
            match outcome {
                Ok(items) => combined.extend(items),
                Err(err) if err == "aborted by the user" => return Err(err),
                Err(err) => {
                    if first_err.is_none() {
                        first_err = Some(err);
                    }
                }
            }
        }
        if combined.is_empty()
            && let Some(err) = first_err
        {
            return Err(err);
        }
        Ok(combined)
    }

    async fn fetch_sources(
        &self,
        items: &[SearchResultItem],
        max_sources: usize,
        ctx: &ToolContext,
    ) -> Result<Vec<(SearchResultItem, Option<FetchedDocument>)>, String> {
        let targets: Vec<SearchResultItem> = items.iter().take(max_sources).cloned().collect();
        let futs = targets.into_iter().map(|item| {
            let cancel = ctx.cancel.clone();
            async move {
                let host = Url::parse(&item.url)
                    .ok()
                    .and_then(|u| u.host_str().map(str::to_string))
                    .unwrap_or_else(|| "fetch".to_string());
                let _permit = self.quota.acquire(host).await;
                if cancel.is_cancelled() {
                    return Err("aborted by the user".to_string());
                }
                let doc = match self.fetch.fetch_document_with_limit(&item.url, 4_000, &cancel).await {
                    Ok((d, _)) => Some(d),
                    Err(err) if err == "aborted by the user" => return Err(err),
                    Err(_) => None,
                };
                Ok((item, doc))
            }
        });

        let mut results = Vec::new();
        let outcomes: Vec<_> = stream::iter(futs).buffered(MAX_CONCURRENT_REQUESTS).collect().await;
        for outcome in outcomes {
            results.push(outcome?);
        }
        Ok(results)
    }
}

pub(crate) fn decompose_queries(query: &str, explicit: Option<&[String]>) -> Vec<String> {
    let base = query.trim();
    if let Some(list) = explicit {
        let cleaned = dedup_queries(list.iter().map(String::as_str), 5);
        if !cleaned.is_empty() {
            return cleaned;
        }
    }
    if base.is_empty() {
        return Vec::new();
    }

    let mut candidates = vec![base.to_string()];
    for part in base
        .split([',', ';'])
        .flat_map(|chunk| chunk.split(" and "))
        .map(str::trim)
        .filter(|s| s.split_whitespace().count() >= 2)
    {
        candidates.push(part.to_string());
    }
    candidates.push(format!("{base} overview architecture"));
    candidates.push(format!("{base} documentation specification"));
    candidates.push(format!("{base} comparison benchmarks"));

    dedup_queries(candidates.iter().map(String::as_str), 5)
}

pub(crate) fn generate_related_searches(query: &str, results: &[SearchResultItem]) -> Vec<String> {
    let base = query.trim();
    let mut pills = Vec::new();
    for item in results.iter().take(2) {
        let title_words: Vec<&str> = item.title.split_whitespace().filter(|w| w.len() > 2).take(4).collect();
        if !title_words.is_empty() {
            pills.push(format!("{} {}", base, title_words.join(" ")));
        }
    }
    pills.push(format!("{base} best practices"));
    pills.push(format!("{base} limitations tradeoffs"));
    pills.push(format!("{base} examples"));
    pills.push(format!("{base} specification"));
    dedup_queries(pills.iter().map(String::as_str), RELATED_PILL_COUNT)
}

fn next_hop_queries(base_query: &str, hop: u8, related: &[String], seen_queries: &HashSet<String>) -> Vec<String> {
    let mut next: Vec<String> = related
        .iter()
        .filter(|q| !seen_queries.contains(&q.to_ascii_lowercase()))
        .take(2)
        .cloned()
        .collect();
    if next.is_empty() {
        let fallback = match hop {
            2 => vec![format!("{base_query} details"), format!("{base_query} implementation")],
            _ => vec![format!("{base_query} verification"), format!("{base_query} edge cases")],
        };
        for q in fallback {
            if !seen_queries.contains(&q.to_ascii_lowercase()) {
                next.push(q);
            }
        }
    }
    next
}

fn dedup_queries<'a>(iter: impl Iterator<Item = &'a str>, limit: usize) -> Vec<String> {
    let mut seen = HashSet::new();
    let mut out = Vec::new();
    for raw in iter {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            continue;
        }
        let key = trimmed.to_ascii_lowercase();
        if seen.insert(key) {
            out.push(trimmed.to_string());
            if out.len() >= limit {
                break;
            }
        }
    }
    out
}

fn normalize_url_key(url: &str) -> String {
    url.trim().trim_end_matches('/').to_ascii_lowercase()
}

fn excerpt_text(item: &SearchResultItem, doc: Option<&FetchedDocument>) -> String {
    let raw = doc
        .map(|d| d.markdown.as_str())
        .filter(|s| !s.trim().is_empty())
        .unwrap_or(item.snippet.as_str());
    let single_line = raw.split_whitespace().collect::<Vec<_>>().join(" ");
    if single_line.chars().count() <= 280 {
        single_line
    } else {
        let end = single_line.char_indices().nth(277).map(|(i, _)| i).unwrap_or(single_line.len());
        format!("{}...", single_line[..end].trim_end())
    }
}

impl TypedTool for DeepSearchTool {
    type Args = DeepSearchArgs;
    type Details = DeepSearchDetails;

    fn name(&self) -> &'static str {
        "deep_search"
    }

    fn description(&self) -> &'static str {
        "Run multi-hop web research, fetch top sources concurrently, and synthesize a cited Markdown brief with follow-up queries."
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, String>> {
        Box::pin(async move {
            if ctx.cancel.is_cancelled() {
                return Err("aborted by the user".into());
            }
            let query = args.query.trim();
            if query.is_empty() {
                return Err("deep_search query must not be empty".into());
            }

            let max_hops = args.max_hops.unwrap_or(DEFAULT_MAX_HOPS).clamp(1, 3);
            let max_sources = args.max_sources.unwrap_or(DEFAULT_MAX_SOURCES).clamp(1, 12);

            let mut seen_urls: HashSet<String> = HashSet::new();
            let mut seen_queries: HashSet<String> = HashSet::new();
            let mut all_queries: Vec<String> = Vec::new();
            let mut ranked_items: Vec<SearchResultItem> = Vec::new();

            let mut hop_queries = decompose_queries(query, args.sub_queries.as_deref());
            let mut related = generate_related_searches(query, &[]);
            let mut hops_completed = 0u8;

            for hop in 1..=max_hops {
                if ctx.cancel.is_cancelled() {
                    return Err("aborted by the user".into());
                }
                if hop_queries.is_empty() {
                    break;
                }
                for q in &hop_queries {
                    seen_queries.insert(q.to_ascii_lowercase());
                    all_queries.push(q.clone());
                }

                let hop_results = self.run_search_hop(&hop_queries, ctx).await?;
                for item in hop_results {
                    let key = normalize_url_key(&item.url);
                    if !key.is_empty() && seen_urls.insert(key) {
                        ranked_items.push(item);
                    }
                }

                related = generate_related_searches(query, &ranked_items);
                hops_completed = hop;
                ctx.emit_update(
                    json!({
                        "kind": "deep_search",
                        "hop": hop,
                        "queries": hop_queries,
                        "relatedSearches": related,
                    })
                    .to_string(),
                );

                if hop < max_hops {
                    hop_queries = next_hop_queries(query, hop + 1, &related, &seen_queries);
                }
            }

            let fetched = self.fetch_sources(&ranked_items, max_sources, ctx).await?;
            let sources: Vec<DeepSearchSource> = fetched
                .iter()
                .enumerate()
                .map(|(idx, (item, doc))| DeepSearchSource {
                    index: idx + 1,
                    title: doc
                        .as_ref()
                        .map(|d| d.title.as_str())
                        .filter(|t| !t.is_empty())
                        .unwrap_or(item.title.as_str())
                        .to_string(),
                    url: item.url.clone(),
                    excerpt: excerpt_text(item, doc.as_ref()),
                    fetched: doc.is_some(),
                })
                .collect();

            let mut brief = format!("## Research Brief: {query}\n\n");
            brief.push_str("### Key Findings\n");
            if sources.is_empty() {
                brief.push_str("No external sources were retrieved for this query.\n\n");
            } else {
                for src in &sources {
                    let body = if src.excerpt.is_empty() { src.title.as_str() } else { src.excerpt.as_str() };
                    brief.push_str(&format!("- {} [{}]\n", body, src.index));
                }
                brief.push('\n');
            }

            brief.push_str("### Sources\n");
            if sources.is_empty() {
                brief.push_str("(none)\n\n");
            } else {
                for src in &sources {
                    let snippet = if src.excerpt.is_empty() {
                        String::new()
                    } else {
                        format!(" — {}", src.excerpt)
                    };
                    brief.push_str(&format!("[{}] [{}]({}){}\n", src.index, src.title, src.url, snippet));
                }
                brief.push('\n');
            }

            brief.push_str("### Related Searches\n");
            for pill in &related {
                brief.push_str(&format!("- {pill}\n"));
            }

            Ok(TypedToolOutput::ok_with(
                brief,
                DeepSearchDetails {
                    query: query.to_string(),
                    hops_completed,
                    queries_run: all_queries,
                    sources,
                    related_searches: related,
                },
            ))
        })
    }
}

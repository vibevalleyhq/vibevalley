package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/cache"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const (
	searchCacheCapacity    = 256
	searchCacheTTL         = 15 * time.Minute
	searchHTTPTimeout      = 20 * time.Second
	defaultMaxSearchResult = 8
)

// SearchProviderKind identifies the configured web search backend.
type SearchProviderKind string

const (
	SearchAuto    SearchProviderKind = "auto"
	SearchTavily  SearchProviderKind = "tavily"
	SearchExa     SearchProviderKind = "exa"
	SearchBrave   SearchProviderKind = "brave"
	SearchBocha   SearchProviderKind = "bocha"
	SearchSearxng SearchProviderKind = "searxng"
)

// SearchSettings configures a web search provider endpoint and credentials.
type SearchSettings struct {
	Engine  SearchProviderKind `json:"engine"`
	APIKey  string             `json:"apiKey,omitempty"`
	BaseURL string             `json:"baseUrl,omitempty"`
}

// SearchSettingsFromEnv reads search provider configuration from environment variables.
func SearchSettingsFromEnv() SearchSettings {
	var engine SearchProviderKind
	switch strings.ToLower(envNonEmpty("VIBEVALLEY_SEARCH_ENGINE")) {
	case "tavily":
		engine = SearchTavily
	case "exa":
		engine = SearchExa
	case "brave":
		engine = SearchBrave
	case "bocha":
		engine = SearchBocha
	case "searxng":
		engine = SearchSearxng
	default:
		engine = SearchAuto
	}

	baseURL := firstNonEmpty(envNonEmpty("VIBEVALLEY_SEARCH_BASE_URL"), envNonEmpty("SEARXNG_BASE_URL"))
	var apiKey string
	switch engine {
	case SearchTavily:
		apiKey = firstNonEmpty(envNonEmpty("VIBEVALLEY_SEARCH_API_KEY"), envNonEmpty("TAVILY_API_KEY"))
	case SearchExa:
		apiKey = firstNonEmpty(envNonEmpty("VIBEVALLEY_SEARCH_API_KEY"), envNonEmpty("EXA_API_KEY"))
	case SearchBrave:
		apiKey = firstNonEmpty(envNonEmpty("VIBEVALLEY_SEARCH_API_KEY"), envNonEmpty("BRAVE_API_KEY"))
	case SearchBocha:
		apiKey = firstNonEmpty(envNonEmpty("VIBEVALLEY_SEARCH_API_KEY"), envNonEmpty("BOCHA_API_KEY"))
	case SearchSearxng:
		apiKey = envNonEmpty("VIBEVALLEY_SEARCH_API_KEY")
	default:
		apiKey = firstNonEmpty(
			envNonEmpty("VIBEVALLEY_SEARCH_API_KEY"),
			envNonEmpty("TAVILY_API_KEY"),
			envNonEmpty("EXA_API_KEY"),
			envNonEmpty("BRAVE_API_KEY"),
			envNonEmpty("BOCHA_API_KEY"),
		)
	}

	return SearchSettings{
		Engine:  engine,
		APIKey:  apiKey,
		BaseURL: baseURL,
	}
}

func envNonEmpty(name string) string {
	return strings.TrimSpace(os.Getenv(name))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// SearchResolver dynamically resolves SearchSettings per search invocation.
type SearchResolver func() SearchSettings

// SearchResultItem is a single ranked web search result.
type SearchResultItem struct {
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Snippet string   `json:"snippet"`
	Score   *float64 `json:"score,omitempty"`
}

// WebSearchArgs are the JSON parameters for the web_search tool.
type WebSearchArgs struct {
	Query      string `json:"query" desc:"Search query string."`
	MaxResults *int   `json:"max_results,omitempty" desc:"Maximum number of search results (clamped to 1..=20, default 8)."`
}

// WebSearchDetails carries structured metadata for a web_search tool call.
type WebSearchDetails struct {
	Query       string             `json:"query"`
	Engine      SearchProviderKind `json:"engine"`
	ResultCount int                `json:"resultCount"`
	Cached      bool               `json:"cached"`
	Results     []SearchResultItem `json:"results"`
}

type ttlEntry[V any] struct {
	value     V
	expiresAt time.Time
}

type ttlCache[K comparable, V any] struct {
	mu  sync.Mutex
	lru *cache.LRU[K, ttlEntry[V]]
	ttl time.Duration
}

func newTTLCache[K comparable, V any](capacity int, ttl time.Duration) *ttlCache[K, V] {
	return &ttlCache[K, V]{
		lru: cache.NewLRU[K, ttlEntry[V]](capacity),
		ttl: ttl,
	}
}

func (c *ttlCache[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.lru.Get(key)
	if !ok {
		var zero V
		return zero, false
	}
	if time.Now().After(entry.expiresAt) {
		c.lru.Remove(key)
		var zero V
		return zero, false
	}
	return entry.value, true
}

func (c *ttlCache[K, V]) Put(key K, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lru.Insert(key, ttlEntry[V]{
		value:     val,
		expiresAt: time.Now().Add(c.ttl),
	})
}

type cachedSearchResult struct {
	engine SearchProviderKind
	items  []SearchResultItem
}

// WebSearchTool queries web search backends with a shared bounded TTL cache.
type WebSearchTool struct {
	resolver SearchResolver
	cache    *ttlCache[string, cachedSearchResult]
	client   *http.Client
}

// NewWebSearchTool constructs a WebSearchTool with a 15-minute TTL LRU cache.
func NewWebSearchTool(resolver SearchResolver) *WebSearchTool {
	if resolver == nil {
		resolver = SearchSettingsFromEnv
	}
	return &WebSearchTool{
		resolver: resolver,
		cache:    newTTLCache[string, cachedSearchResult](searchCacheCapacity, searchCacheTTL),
		client:   &http.Client{Timeout: searchHTTPTimeout},
	}
}

// WithHTTPClient returns a shallow clone of WebSearchTool using client (useful for httptest servers).
func (w *WebSearchTool) WithHTTPClient(client *http.Client) *WebSearchTool {
	if client == nil {
		return w
	}
	return &WebSearchTool{
		resolver: w.resolver,
		cache:    w.cache,
		client:   client,
	}
}

func (w *WebSearchTool) Name() string {
	return "web_search"
}

func (w *WebSearchTool) Description() string {
	return "Search the web for up-to-date information and return ranked URLs and snippets."
}

func (w *WebSearchTool) Replay() ReplayPolicy {
	return ReplaySafe
}

// SearchItems runs or serves from cache a web search query.
func (w *WebSearchTool) SearchItems(
	ctx context.Context,
	query string,
	maxResults int,
	cancel ai.CancelToken,
) ([]SearchResultItem, SearchProviderKind, bool, error) {
	if cancel.IsCancelled() || (ctx != nil && ctx.Err() != nil) {
		return nil, SearchAuto, false, NewToolCancelledError()
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, SearchAuto, false, NewToolInvalidInputError("search query must not be empty")
	}
	limit := clampInt(maxResults, 1, 20)
	settings := w.resolver()
	if settings.Engine == "" {
		settings.Engine = SearchAuto
	}
	cacheKey := fmt.Sprintf("%s:%s:%d:%s", settings.Engine, strings.TrimSpace(settings.BaseURL), limit, trimmed)

	if cached, ok := w.cache.Get(cacheKey); ok {
		return slices.Clone(cached.items), cached.engine, true, nil
	}

	reqCtx, stopCancel := mergeCancelToken(ctx, cancel)
	defer stopCancel()

	resolvedEngine, items, err := w.dispatchSearch(reqCtx, settings, trimmed, limit)
	if err != nil {
		return nil, SearchAuto, false, err
	}
	w.cache.Put(cacheKey, cachedSearchResult{
		engine: resolvedEngine,
		items:  slices.Clone(items),
	})
	return items, resolvedEngine, false, nil
}

func (w *WebSearchTool) ExecuteTyped(ctx context.Context, args WebSearchArgs, tctx *ToolContext) (TypedToolOutput[WebSearchDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[WebSearchDetails]{}, NewToolCancelledError()
	}
	limit := defaultMaxSearchResult
	if args.MaxResults != nil {
		limit = *args.MaxResults
	}
	var cancel ai.CancelToken
	if tctx != nil {
		cancel = tctx.Cancel
	}
	results, engine, cached, err := w.SearchItems(ctx, args.Query, limit, cancel)
	if err != nil {
		return TypedToolOutput[WebSearchDetails]{}, err
	}

	trimmed := strings.TrimSpace(args.Query)
	var text string
	if len(results) == 0 {
		text = fmt.Sprintf("No results found for `%s`.", trimmed)
	} else {
		var b strings.Builder
		fmt.Fprintf(&b, "Search results for `%s`:\n\n", trimmed)
		for idx, item := range results {
			fmt.Fprintf(&b, "%d. [%s](%s)", idx+1, item.Title, item.URL)
			if item.Snippet != "" {
				fmt.Fprintf(&b, "\n   %s", item.Snippet)
			}
			b.WriteByte('\n')
		}
		text = b.String()
	}

	return TypedOKWith(text, WebSearchDetails{
		Query:       args.Query,
		Engine:      engine,
		ResultCount: len(results),
		Cached:      cached,
		Results:     results,
	}), nil
}

func (w *WebSearchTool) dispatchSearch(
	ctx context.Context,
	settings SearchSettings,
	query string,
	limit int,
) (SearchProviderKind, []SearchResultItem, error) {
	base := strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
	key := strings.TrimSpace(settings.APIKey)

	switch settings.Engine {
	case SearchTavily:
		if key == "" {
			return SearchTavily, nil, NewToolInvalidInputError("Tavily search selected but no API key is configured")
		}
		items, err := w.searchTavily(ctx, defaultIfEmpty(base, "https://api.tavily.com"), key, query, limit)
		return SearchTavily, items, err
	case SearchExa:
		if key == "" {
			return SearchExa, nil, NewToolInvalidInputError("Exa search selected but no API key is configured")
		}
		items, err := w.searchExa(ctx, defaultIfEmpty(base, "https://api.exa.ai"), key, query, limit)
		return SearchExa, items, err
	case SearchBrave:
		if key == "" {
			return SearchBrave, nil, NewToolInvalidInputError("Brave search selected but no API key is configured")
		}
		items, err := w.searchBrave(ctx, defaultIfEmpty(base, "https://api.search.brave.com"), key, query, limit)
		return SearchBrave, items, err
	case SearchBocha:
		if key == "" {
			return SearchBocha, nil, NewToolInvalidInputError("Bocha search selected but no API key is configured")
		}
		items, err := w.searchBocha(ctx, defaultIfEmpty(base, "https://api.bochaai.com"), key, query, limit)
		return SearchBocha, items, err
	case SearchSearxng:
		items, err := w.searchSearxng(ctx, defaultIfEmpty(base, "http://127.0.0.1:8080"), query, limit)
		return SearchSearxng, items, err
	default:
		if key != "" {
			items, err := w.searchTavily(ctx, defaultIfEmpty(base, "https://api.tavily.com"), key, query, limit)
			return SearchTavily, items, err
		}
		if base == "" {
			if k := envNonEmpty("TAVILY_API_KEY"); k != "" {
				items, err := w.searchTavily(ctx, "https://api.tavily.com", k, query, limit)
				return SearchTavily, items, err
			}
			if k := envNonEmpty("EXA_API_KEY"); k != "" {
				items, err := w.searchExa(ctx, "https://api.exa.ai", k, query, limit)
				return SearchExa, items, err
			}
			if k := envNonEmpty("BRAVE_API_KEY"); k != "" {
				items, err := w.searchBrave(ctx, "https://api.search.brave.com", k, query, limit)
				return SearchBrave, items, err
			}
			if k := envNonEmpty("BOCHA_API_KEY"); k != "" {
				items, err := w.searchBocha(ctx, "https://api.bochaai.com", k, query, limit)
				return SearchBocha, items, err
			}
		}
		items, err := w.searchDuckDuckGo(ctx, defaultIfEmpty(base, "https://html.duckduckgo.com"), query, limit)
		return SearchAuto, items, err
	}
}

func defaultIfEmpty(val, fallback string) string {
	if val != "" {
		return val
	}
	return fallback
}

func mergeCancelToken(ctx context.Context, cancel ai.CancelToken) (context.Context, context.CancelFunc) {
	base := ctx
	if base == nil {
		base = context.Background()
	}
	if cancel.Context() == nil || cancel.Context().Done() == nil {
		return context.WithCancel(base)
	}
	out, cancelFn := context.WithCancel(base)
	if cancel.IsCancelled() {
		cancelFn()
		return out, cancelFn
	}
	stop := context.AfterFunc(cancel.Context(), cancelFn)
	return out, func() {
		stop()
		cancelFn()
	}
}

const maxSearchBodyBytes = 4 * 1024 * 1024

func (w *WebSearchTool) sendText(req *http.Request) (string, error) {
	resp, err := w.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || req.Context().Err() == context.Canceled {
			return "", NewToolCancelledError()
		}
		return "", WrapToolError(ToolErrHTTP, "search request failed", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSearchBodyBytes))
	if readErr != nil {
		if errors.Is(readErr, context.Canceled) || req.Context().Err() == context.Canceled {
			return "", NewToolCancelledError()
		}
		return "", WrapToolError(ToolErrHTTP, "search response read failed", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", NewToolExecutionError(fmt.Sprintf("search HTTP %d: %s", resp.StatusCode, string(raw)))
	}
	return string(raw), nil
}

type tavilyRequest struct {
	APIKey      string `json:"api_key"`
	Query       string `json:"query"`
	MaxResults  int    `json:"max_results"`
	SearchDepth string `json:"search_depth"`
}

type tavilyResult struct {
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Content string   `json:"content"`
	Snippet string   `json:"snippet"`
	Score   *float64 `json:"score,omitempty"`
}

type tavilyResponse struct {
	Results []tavilyResult `json:"results"`
}

func (w *WebSearchTool) searchTavily(ctx context.Context, baseURL, key, query string, limit int) ([]SearchResultItem, error) {
	payload, err := json.Marshal(tavilyRequest{
		APIKey:      key,
		Query:       query,
		MaxResults:  limit,
		SearchDepth: "basic",
	})
	if err != nil {
		return nil, WrapToolError(ToolErrJSON, "encode Tavily request", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/search", bytes.NewReader(payload))
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build Tavily request", err)
	}
	req.Header.Set("Content-Type", "application/json")
	text, err := w.sendText(req)
	if err != nil {
		return nil, err
	}
	var parsed tavilyResponse
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, WrapToolError(ToolErrJSON, "invalid Tavily JSON", err)
	}
	out := make([]SearchResultItem, 0, min(len(parsed.Results), limit))
	for _, r := range parsed.Results {
		if len(out) >= limit {
			break
		}
		u := strings.TrimSpace(r.URL)
		if u == "" {
			continue
		}
		out = append(out, SearchResultItem{
			Title:   firstNonEmpty(r.Title, u),
			URL:     u,
			Snippet: firstNonEmpty(r.Content, r.Snippet),
			Score:   r.Score,
		})
	}
	return out, nil
}

type exaContents struct {
	Text bool `json:"text"`
}

type exaRequest struct {
	Query      string      `json:"query"`
	NumResults int         `json:"numResults"`
	Contents   exaContents `json:"contents"`
}

type exaResult struct {
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Text    string   `json:"text"`
	Snippet string   `json:"snippet"`
	Score   *float64 `json:"score,omitempty"`
}

type exaResponse struct {
	Results []exaResult `json:"results"`
}

func (w *WebSearchTool) searchExa(ctx context.Context, baseURL, key, query string, limit int) ([]SearchResultItem, error) {
	payload, err := json.Marshal(exaRequest{
		Query:      query,
		NumResults: limit,
		Contents:   exaContents{Text: true},
	})
	if err != nil {
		return nil, WrapToolError(ToolErrJSON, "encode Exa request", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/search", bytes.NewReader(payload))
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build Exa request", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", key)
	text, err := w.sendText(req)
	if err != nil {
		return nil, err
	}
	var parsed exaResponse
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, WrapToolError(ToolErrJSON, "invalid Exa JSON", err)
	}
	out := make([]SearchResultItem, 0, min(len(parsed.Results), limit))
	for _, r := range parsed.Results {
		if len(out) >= limit {
			break
		}
		u := strings.TrimSpace(r.URL)
		if u == "" {
			continue
		}
		out = append(out, SearchResultItem{
			Title:   firstNonEmpty(r.Title, u),
			URL:     u,
			Snippet: firstNonEmpty(r.Text, r.Snippet),
			Score:   r.Score,
		})
	}
	return out, nil
}

type braveResult struct {
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Snippet     string   `json:"snippet"`
	Score       *float64 `json:"score,omitempty"`
}

type braveWeb struct {
	Results []braveResult `json:"results"`
}

type braveResponse struct {
	Web braveWeb `json:"web"`
}

func (w *WebSearchTool) searchBrave(ctx context.Context, baseURL, key, query string, limit int) ([]SearchResultItem, error) {
	endpoint := baseURL + "/res/v1/web/search"
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build Brave URL", err)
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("count", strconv.Itoa(limit))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build Brave request", err)
	}
	req.Header.Set("X-Subscription-Token", key)
	req.Header.Set("Accept", "application/json")
	text, err := w.sendText(req)
	if err != nil {
		return nil, err
	}
	var parsed braveResponse
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, WrapToolError(ToolErrJSON, "invalid Brave JSON", err)
	}
	out := make([]SearchResultItem, 0, min(len(parsed.Web.Results), limit))
	for _, r := range parsed.Web.Results {
		if len(out) >= limit {
			break
		}
		ru := strings.TrimSpace(r.URL)
		if ru == "" {
			continue
		}
		out = append(out, SearchResultItem{
			Title:   firstNonEmpty(r.Title, ru),
			URL:     ru,
			Snippet: firstNonEmpty(r.Description, r.Snippet),
			Score:   r.Score,
		})
	}
	return out, nil
}

type bochaRequest struct {
	Query   string `json:"query"`
	Count   int    `json:"count"`
	Summary bool   `json:"summary"`
}

type bochaItem struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Summary     string   `json:"summary"`
	Snippet     string   `json:"snippet"`
	Description string   `json:"description"`
	Score       *float64 `json:"score,omitempty"`
}

type bochaWebPages struct {
	Value []bochaItem `json:"value"`
}

type bochaData struct {
	WebPages bochaWebPages `json:"webPages"`
}

type bochaResponse struct {
	Data    bochaData   `json:"data"`
	Results []bochaItem `json:"results"`
}

func (w *WebSearchTool) searchBocha(ctx context.Context, baseURL, key, query string, limit int) ([]SearchResultItem, error) {
	payload, err := json.Marshal(bochaRequest{
		Query:   query,
		Count:   limit,
		Summary: true,
	})
	if err != nil {
		return nil, WrapToolError(ToolErrJSON, "encode Bocha request", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/web-search", bytes.NewReader(payload))
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build Bocha request", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	text, err := w.sendText(req)
	if err != nil {
		return nil, err
	}
	var parsed bochaResponse
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, WrapToolError(ToolErrJSON, "invalid Bocha JSON", err)
	}
	source := parsed.Data.WebPages.Value
	if len(source) == 0 {
		source = parsed.Results
	}
	out := make([]SearchResultItem, 0, min(len(source), limit))
	for _, r := range source {
		if len(out) >= limit {
			break
		}
		ru := strings.TrimSpace(r.URL)
		if ru == "" {
			continue
		}
		out = append(out, SearchResultItem{
			Title:   firstNonEmpty(r.Name, r.Title, ru),
			URL:     ru,
			Snippet: firstNonEmpty(r.Summary, r.Snippet, r.Description),
			Score:   r.Score,
		})
	}
	return out, nil
}

type searxngResult struct {
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Content string   `json:"content"`
	Snippet string   `json:"snippet"`
	Score   *float64 `json:"score,omitempty"`
}

type searxngResponse struct {
	Results []searxngResult `json:"results"`
}

func (w *WebSearchTool) searchSearxng(ctx context.Context, baseURL, query string, limit int) ([]SearchResultItem, error) {
	u, err := url.Parse(baseURL + "/search")
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build SearXNG URL", err)
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build SearXNG request", err)
	}
	req.Header.Set("Accept", "application/json")
	text, err := w.sendText(req)
	if err != nil {
		return nil, err
	}
	var parsed searxngResponse
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, WrapToolError(ToolErrJSON, "invalid SearXNG JSON", err)
	}
	out := make([]SearchResultItem, 0, min(len(parsed.Results), limit))
	for _, r := range parsed.Results {
		if len(out) >= limit {
			break
		}
		ru := strings.TrimSpace(r.URL)
		if ru == "" {
			continue
		}
		out = append(out, SearchResultItem{
			Title:   firstNonEmpty(r.Title, ru),
			URL:     ru,
			Snippet: firstNonEmpty(r.Content, r.Snippet),
			Score:   r.Score,
		})
	}
	return out, nil
}

func (w *WebSearchTool) searchDuckDuckGo(ctx context.Context, baseURL, query string, limit int) ([]SearchResultItem, error) {
	u, err := url.Parse(baseURL + "/html/")
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build DuckDuckGo URL", err)
	}
	q := u.Query()
	q.Set("q", query)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, WrapToolError(ToolErrHTTP, "build DuckDuckGo request", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; VibeValley/1.0)")
	html, err := w.sendText(req)
	if err != nil {
		return nil, err
	}
	return ParseDuckDuckGoHTML(html, limit), nil
}

// ParseDuckDuckGoHTML extracts ranked SearchResultItems from DuckDuckGo HTML search markup.
func ParseDuckDuckGoHTML(html string, limit int) []SearchResultItem {
	if limit <= 0 {
		return nil
	}
	snippetMatches := reDDGSnippet.FindAllStringSubmatch(html, -1)
	snippets := make([]string, len(snippetMatches))
	for i, m := range snippetMatches {
		if len(m) >= 2 {
			snippets[i] = cleanHTMLText(m[1])
		}
	}

	linkMatches := reDDGLink.FindAllStringSubmatch(html, -1)
	out := make([]SearchResultItem, 0, min(len(linkMatches), limit))
	for idx, m := range linkMatches {
		if len(out) >= limit {
			break
		}
		if len(m) < 3 {
			continue
		}
		rawHref := DecodeHTMLEntities(m[1])
		targetURL := extractDDGTargetURL(rawHref)
		if targetURL == "" {
			continue
		}
		title := cleanHTMLText(m[2])
		if title == "" {
			title = targetURL
		}
		snippet := ""
		if idx < len(snippets) {
			snippet = snippets[idx]
		}
		out = append(out, SearchResultItem{
			Title:   title,
			URL:     targetURL,
			Snippet: snippet,
		})
	}
	return out
}

func extractDDGTargetURL(href string) string {
	trimmed := strings.TrimSpace(href)
	normalized := trimmed
	if strings.HasPrefix(trimmed, "//") {
		normalized = "https:" + trimmed
	}
	if parsed, err := url.Parse(normalized); err == nil {
		if target := parsed.Query().Get("uddg"); target != "" {
			return target
		}
	}
	return normalized
}

func cleanHTMLText(input string) string {
	noTags := stripHTMLTags(input)
	decoded := DecodeHTMLEntities(noTags)
	return strings.Join(strings.Fields(decoded), " ")
}

const (
	fetchCacheCapacity = 128
	fetchCacheTTL      = 15 * time.Minute
	fetchHTTPTimeout   = 15 * time.Second
	maxFetchBytes      = 2 * 1024 * 1024
	maxFetchRedirects  = 3
)

// WebFetchArgs are the JSON parameters for the web_fetch tool.
type WebFetchArgs struct {
	URL      string `json:"url" desc:"Public HTTPS URL to fetch and extract as readable Markdown."`
	MaxChars *int   `json:"max_chars,omitempty" desc:"Maximum output character count (clamped to 500..=32000, default 16000)."`
}

// WebFetchDetails carries structured metadata for a web_fetch tool call.
type WebFetchDetails struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Truncated bool   `json:"truncated"`
	Cached    bool   `json:"cached"`
}

// WebFetchTool fetches web pages behind a strict SSRF guard and extracts readable Markdown.
type WebFetchTool struct {
	cache         *ttlCache[string, FetchedDocument]
	defaultClient *http.Client
	customClient  *http.Client
}

// NewWebFetchTool constructs a WebFetchTool with strict public-HTTPS SSRF protections and a 15-minute TTL cache.
func NewWebFetchTool() *WebFetchTool {
	return &WebFetchTool{
		cache:         newTTLCache[string, FetchedDocument](fetchCacheCapacity, fetchCacheTTL),
		defaultClient: newSSRFGuardedHTTPClient(),
	}
}

// WithHTTPClient constructs a WebFetchTool backed by a custom *http.Client (intended for tests and custom transports).
func WithHTTPClient(client *http.Client) *WebFetchTool {
	return &WebFetchTool{
		cache:         newTTLCache[string, FetchedDocument](fetchCacheCapacity, fetchCacheTTL),
		defaultClient: newSSRFGuardedHTTPClient(),
		customClient:  client,
	}
}

// WithHTTPClient returns a WebFetchTool sharing the same TTL cache but dispatching through client.
func (f *WebFetchTool) WithHTTPClient(client *http.Client) *WebFetchTool {
	return &WebFetchTool{
		cache:         f.cache,
		defaultClient: f.defaultClient,
		customClient:  client,
	}
}

func newSSRFGuardedHTTPClient() *http.Client {
	dialer := kitnet.NewSSRFSafeDialer(fetchHTTPTimeout)
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: fetchHTTPTimeout,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   fetchHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxFetchRedirects {
				return NewToolExecutionError(fmt.Sprintf("fetch failed: too many redirects (max %d)", maxFetchRedirects))
			}
			if !kitnet.IsPublicHTTPS(req.URL) {
				return NewToolPermissionDeniedError("URL rejected by SSRF guard: redirect target is not a public HTTPS URL on port 443")
			}
			return nil
		},
	}
}

func (f *WebFetchTool) Name() string {
	return "web_fetch"
}

func (f *WebFetchTool) Description() string {
	return "Fetch a public HTTPS web page and extract its main readable content as Markdown."
}

func (f *WebFetchTool) Replay() ReplayPolicy {
	return ReplaySafe
}

// FetchDocument fetches rawURL with the default character limit (16,000).
func (f *WebFetchTool) FetchDocument(ctx context.Context, rawURL string) (FetchedDocument, error) {
	doc, _, err := f.FetchDocumentWithLimit(ctx, rawURL, defaultMaxFetchChars, ai.NeverCancel())
	return doc, err
}

// FetchDocumentWithLimit fetches rawURL, returning the extracted document, cache hit flag, and any error.
func (f *WebFetchTool) FetchDocumentWithLimit(
	ctx context.Context,
	rawURL string,
	maxChars int,
	cancel ai.CancelToken,
) (FetchedDocument, bool, error) {
	if cancel.IsCancelled() || (ctx != nil && ctx.Err() != nil) {
		return FetchedDocument{}, false, NewToolCancelledError()
	}
	limit := clampInt(maxChars, minMaxFetchChars, maxMaxFetchChars)
	cacheKey := strings.TrimSpace(rawURL)
	if cached, ok := f.cache.Get(cacheKey); ok {
		return truncateDocument(cached, limit), true, nil
	}

	reqCtx, stopCancel := mergeCancelToken(ctx, cancel)
	defer stopCancel()

	var (
		finalURL  string
		mediaType string
		bodyBytes []byte
		err       error
	)

	if f.customClient == nil {
		parsed, parseErr := url.Parse(cacheKey)
		if parseErr != nil || parsed.Scheme == "" || parsed.Host == "" {
			return FetchedDocument{}, false, NewToolPermissionDeniedError("URL rejected by SSRF guard: invalid URL")
		}
		if !kitnet.IsPublicHTTPS(parsed) {
			return FetchedDocument{}, false, NewToolPermissionDeniedError(
				"URL rejected by SSRF guard: only public HTTPS URLs on port 443 are allowed",
			)
		}
		finalURL, mediaType, bodyBytes, err = f.doFetch(reqCtx, f.defaultClient, cacheKey)
		if err != nil {
			return FetchedDocument{}, false, err
		}
	} else {
		if valErr := validateCustomURL(cacheKey); valErr != nil {
			return FetchedDocument{}, false, valErr
		}
		finalURL, mediaType, bodyBytes, err = f.doFetch(reqCtx, f.customClient, cacheKey)
		if err != nil {
			return FetchedDocument{}, false, err
		}
	}

	rawText := string(bodyBytes)
	if !utf8.Valid(bodyBytes) {
		rawText = strings.ToValidUTF8(rawText, "\uFFFD")
	}

	var doc FetchedDocument
	if strings.Contains(mediaType, "html") || looksLikeHTML(rawText) {
		doc = ExtractReadableMarkdown(rawText, finalURL, maxMaxFetchChars)
	} else {
		doc = FetchedDocument{
			URL:       finalURL,
			Title:     "",
			Markdown:  strings.TrimSpace(rawText),
			Truncated: false,
		}
	}

	f.cache.Put(cacheKey, doc)
	return truncateDocument(doc, limit), false, nil
}

func (f *WebFetchTool) doFetch(ctx context.Context, client *http.Client, targetURL string) (string, string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", "", nil, WrapToolError(ToolErrHTTP, "fetch request build failed", err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled {
			return "", "", nil, NewToolCancelledError()
		}
		if te, ok := errors.AsType[*ToolError](err); ok {
			return "", "", nil, te
		}
		return "", "", nil, WrapToolError(ToolErrHTTP, "fetch failed", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", nil, NewToolExecutionError(fmt.Sprintf("fetch failed: unexpected http status %d", resp.StatusCode))
	}

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if readErr != nil {
		if errors.Is(readErr, context.Canceled) || ctx.Err() == context.Canceled {
			return "", "", nil, NewToolCancelledError()
		}
		return "", "", nil, WrapToolError(ToolErrHTTP, "fetch read failed", readErr)
	}
	if len(raw) > maxFetchBytes {
		return "", "", nil, NewToolExecutionError(fmt.Sprintf("fetch read failed: response exceeds %d bytes", maxFetchBytes))
	}

	mediaType := ""
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		first, _, _ := strings.Cut(ct, ";")
		mediaType = strings.ToLower(strings.TrimSpace(first))
	}
	finalURL := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return finalURL, mediaType, raw, nil
}

func validateCustomURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return NewToolInvalidInputError(fmt.Sprintf("URL rejected: %v", err))
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return NewToolInvalidInputError("URL rejected: unsupported scheme")
	}
	if parsed.User != nil {
		return NewToolInvalidInputError("URL rejected: credentials are not allowed")
	}
	host := parsed.Hostname()
	if host == "" {
		return NewToolInvalidInputError("URL rejected: missing host")
	}
	if addr, parseErr := netip.ParseAddr(host); parseErr == nil && !addr.Unmap().IsLoopback() && kitnet.IsForbiddenIP(addr) {
		return NewToolPermissionDeniedError(fmt.Sprintf("URL rejected by SSRF guard: forbidden IP %s", addr.String()))
	}
	return nil
}

func (f *WebFetchTool) ExecuteTyped(ctx context.Context, args WebFetchArgs, tctx *ToolContext) (TypedToolOutput[WebFetchDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[WebFetchDetails]{}, NewToolCancelledError()
	}
	limit := defaultMaxFetchChars
	if args.MaxChars != nil {
		limit = *args.MaxChars
	}
	var cancel ai.CancelToken
	if tctx != nil {
		cancel = tctx.Cancel
	}
	doc, cached, err := f.FetchDocumentWithLimit(ctx, args.URL, limit, cancel)
	if err != nil {
		return TypedToolOutput[WebFetchDetails]{}, err
	}
	var text string
	if doc.Title == "" {
		text = fmt.Sprintf("Source: %s\n\n%s", doc.URL, doc.Markdown)
	} else {
		text = fmt.Sprintf("# %s\nSource: %s\n\n%s", doc.Title, doc.URL, doc.Markdown)
	}
	return TypedOKWith(text, WebFetchDetails{
		URL:       doc.URL,
		Title:     doc.Title,
		Truncated: doc.Truncated,
		Cached:    cached,
	}), nil
}

var (
	reTitle         = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reNoiseBlock    = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>|<noscript\b[^>]*>.*?</noscript>|<svg\b[^>]*>.*?</svg>|<nav\b[^>]*>.*?</nav>|<footer\b[^>]*>.*?</footer>|<header\b[^>]*>.*?</header>|<aside\b[^>]*>.*?</aside>`)
	reComment       = regexp.MustCompile(`(?s)<!--.*?-->`)
	rePre           = regexp.MustCompile(`(?is)<pre[^>]*>(.*?)</pre>`)
	reCode          = regexp.MustCompile(`(?is)<code[^>]*>(.*?)</code>`)
	reLink          = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']([^"']*)["'][^>]*>(.*?)</a>`)
	reHeading       = regexp.MustCompile(`(?is)<h([1-4])\b[^>]*>(.*?)</h[1-4]>`)
	reBlockquote    = regexp.MustCompile(`(?is)<blockquote\b[^>]*>(.*?)</blockquote>`)
	reLi            = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	reBr            = regexp.MustCompile(`(?i)<br\s*/?>`)
	reBlockEnd      = regexp.MustCompile(`(?i)</?(p|div|section|article|main|tr|table|ul|ol|dl|dt|dd|figure|figcaption)\b[^>]*>`)
	reTag           = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiNL       = regexp.MustCompile(`\n{3,}`)
	reNumericEntity = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)
	reDDGLink       = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnippet    = regexp.MustCompile(`(?is)<[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</[^>]+>`)
)

// FetchedDocument represents a web page fetched and converted to readable Markdown.
type FetchedDocument struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Markdown  string `json:"markdown"`
	Truncated bool   `json:"truncated"`
}

const (
	defaultMaxFetchChars = 16_000
	minMaxFetchChars     = 500
	maxMaxFetchChars     = 32_000
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func truncateDocument(doc FetchedDocument, maxChars int) FetchedDocument {
	limit := clampInt(maxChars, minMaxFetchChars, maxMaxFetchChars)
	runes := []rune(doc.Markdown)
	if len(runes) > limit {
		doc.Markdown = strings.TrimRight(string(runes[:limit]), " \t\r\n")
		doc.Truncated = true
	}
	return doc
}

func stripHTMLTags(input string) string {
	return reTag.ReplaceAllString(input, "")
}

func collapseInlineWS(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	prevWS := false
	for _, r := range input {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v' {
			if !prevWS {
				b.WriteByte(' ')
				prevWS = true
			}
		} else {
			b.WriteRune(r)
			prevWS = false
		}
	}
	return b.String()
}

// DecodeHTMLEntities decodes standard named and numeric HTML character entities.
func DecodeHTMLEntities(input string) string {
	replacer := strings.NewReplacer(
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", `"`,
		"&#39;", "'",
		"&apos;", "'",
		"&nbsp;", " ",
	)
	replaced := replacer.Replace(input)
	return reNumericEntity.ReplaceAllStringFunc(replaced, func(match string) string {
		sub := reNumericEntity.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		raw := sub[1]
		var code int64
		var err error
		if strings.HasPrefix(raw, "x") || strings.HasPrefix(raw, "X") {
			code, err = strconv.ParseInt(raw[1:], 16, 32)
		} else {
			code, err = strconv.ParseInt(raw, 10, 32)
		}
		if err != nil || code < 0 || code > 0x10FFFF {
			return match
		}
		return string(rune(code))
	})
}

func looksLikeHTML(text string) bool {
	trimmed := strings.TrimLeft(text, " \t\r\n")
	if len(trimmed) > 256 {
		trimmed = trimmed[:256]
	}
	lower := strings.ToLower(trimmed)
	return strings.Contains(lower, "<!doctype html") ||
		strings.Contains(lower, "<html") ||
		strings.Contains(lower, "<body") ||
		strings.Contains(lower, "<article") ||
		strings.Contains(lower, "<p>")
}

// ExtractReadableMarkdown extracts title and readable Markdown from raw HTML.
func ExtractReadableMarkdown(html, rawURL string, maxChars int) FetchedDocument {
	title := ""
	if m := reTitle.FindStringSubmatch(html); len(m) >= 2 {
		title = strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(m[1])))
	}
	baseURL, _ := url.Parse(rawURL)

	text := reComment.ReplaceAllString(html, "")
	text = reNoiseBlock.ReplaceAllString(text, "")

	text = rePre.ReplaceAllStringFunc(text, func(match string) string {
		sub := rePre.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[1])))
		return "\n\n```\n" + inner + "\n```\n\n"
	})

	text = reCode.ReplaceAllStringFunc(text, func(match string) string {
		sub := reCode.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[1])))
		if inner == "" {
			return ""
		}
		return "`" + inner + "`"
	})

	text = reHeading.ReplaceAllStringFunc(text, func(match string) string {
		sub := reHeading.FindStringSubmatch(match)
		if len(sub) < 3 {
			return ""
		}
		level, err := strconv.Atoi(sub[1])
		if err != nil {
			level = 1
		}
		level = clampInt(level, 1, 4)
		hashes := strings.Repeat("#", level)
		inner := collapseInlineWS(strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[2]))))
		if inner == "" {
			return ""
		}
		return "\n\n" + hashes + " " + inner + "\n\n"
	})

	text = reBlockquote.ReplaceAllStringFunc(text, func(match string) string {
		sub := reBlockquote.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := DecodeHTMLEntities(stripHTMLTags(sub[1]))
		var lines []string
		for _, l := range SplitLines(inner) {
			cl := collapseInlineWS(strings.TrimSpace(l))
			if cl != "" {
				lines = append(lines, "> "+cl)
			}
		}
		if len(lines) == 0 {
			return ""
		}
		return "\n\n" + strings.Join(lines, "\n") + "\n\n"
	})

	text = reLink.ReplaceAllStringFunc(text, func(match string) string {
		sub := reLink.FindStringSubmatch(match)
		if len(sub) < 3 {
			return ""
		}
		href := strings.TrimSpace(DecodeHTMLEntities(sub[1]))
		label := collapseInlineWS(strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[2]))))
		if label == "" {
			return ""
		}
		if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			return label
		}
		resolved := href
		if baseURL != nil {
			if ref, err := url.Parse(href); err == nil {
				resolved = baseURL.ResolveReference(ref).String()
			}
		}
		return "[" + label + "](" + resolved + ")"
	})

	text = reLi.ReplaceAllStringFunc(text, func(match string) string {
		sub := reLi.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := collapseInlineWS(strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[1]))))
		if inner == "" {
			return ""
		}
		return "\n- " + inner
	})

	text = reBr.ReplaceAllString(text, "\n")
	text = reBlockEnd.ReplaceAllString(text, "\n\n")
	text = stripHTMLTags(text)
	text = DecodeHTMLEntities(text)

	rawLines := SplitLines(text)
	normLines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := strings.TrimRight(line, " \t\r")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "#") ||
			strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "> ") {
			normLines = append(normLines, strings.TrimLeft(trimmed, " \t"))
		} else {
			normLines = append(normLines, collapseInlineWS(strings.TrimSpace(trimmed)))
		}
	}
	joined := strings.TrimSpace(strings.Join(normLines, "\n"))
	collapsed := reMultiNL.ReplaceAllString(joined, "\n\n")

	doc := FetchedDocument{
		URL:       rawURL,
		Title:     title,
		Markdown:  collapsed,
		Truncated: false,
	}
	return truncateDocument(doc, maxChars)
}

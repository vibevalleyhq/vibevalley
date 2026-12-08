package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/cache"
)

const (
	searchCacheCapacity    = 256
	searchCacheTTL         = 15 * time.Minute
	searchHTTPTimeout      = 20 * time.Second
	defaultMaxSearchResult = 8
	maxSearchBodyBytes     = 4 * 1024 * 1024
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

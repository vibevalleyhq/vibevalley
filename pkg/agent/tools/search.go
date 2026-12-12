package tools

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/cache"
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

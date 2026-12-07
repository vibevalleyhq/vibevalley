package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

const (
	maxConcurrentRequests = 4
	perHostConcurrency    = 2
	defaultMaxHops        = 3
	defaultMaxSources     = 6
	relatedPillCount      = 4
	deepFetchMaxChars     = 4_000
)

// DeepSearchArgs are the JSON parameters for the deep_search tool.
type DeepSearchArgs struct {
	Query      string   `json:"query" desc:"Primary research question or topic."`
	SubQueries []string `json:"sub_queries,omitempty" desc:"Optional explicit sub-queries for the initial hop."`
	MaxHops    *uint8   `json:"max_hops,omitempty" desc:"Maximum iterative search hops (clamped to 1..=3, default 3)."`
	MaxSources *int     `json:"max_sources,omitempty" desc:"Maximum fetched source pages to synthesize (clamped to 1..=12, default 6)."`
}

// DeepSearchSource represents one cited source in a DeepSearchDetails result.
type DeepSearchSource struct {
	Index   int    `json:"index"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Excerpt string `json:"excerpt"`
	Fetched bool   `json:"fetched"`
}

// DeepSearchDetails carries structured metadata for a deep_search tool call.
type DeepSearchDetails struct {
	Query           string             `json:"query"`
	HopsCompleted   uint8              `json:"hopsCompleted"`
	QueriesRun      []string           `json:"queriesRun"`
	Sources         []DeepSearchSource `json:"sources"`
	RelatedSearches []string           `json:"relatedSearches"`
}

type deepSearchUpdate struct {
	Kind            string   `json:"kind"`
	Hop             uint8    `json:"hop"`
	Queries         []string `json:"queries"`
	RelatedSearches []string `json:"relatedSearches"`
}

// hostQuota enforces global and per-key bounded concurrency.
type hostQuota struct {
	global   chan struct{}
	perHost  int
	mu       sync.Mutex
	hostSems map[string]chan struct{}
}

func newHostQuota(globalCap, perHostCap int) *hostQuota {
	return &hostQuota{
		global:   make(chan struct{}, globalCap),
		perHost:  perHostCap,
		hostSems: make(map[string]chan struct{}),
	}
}

func (q *hostQuota) acquire(ctx context.Context, key string) (func(), error) {
	select {
	case q.global <- struct{}{}:
	case <-ctx.Done():
		return nil, NewToolCancelledError()
	}

	q.mu.Lock()
	hsem, ok := q.hostSems[key]
	if !ok {
		hsem = make(chan struct{}, q.perHost)
		q.hostSems[key] = hsem
	}
	q.mu.Unlock()

	select {
	case hsem <- struct{}{}:
	case <-ctx.Done():
		<-q.global
		return nil, NewToolCancelledError()
	}

	return func() {
		<-hsem
		<-q.global
	}, nil
}

// DeepSearchTool runs multi-hop web search, concurrent source fetching, and cited Markdown synthesis.
type DeepSearchTool struct {
	search *WebSearchTool
	fetch  *WebFetchTool
	quota  *hostQuota
}

// NewDeepSearchTool constructs a DeepSearchTool backed by search and fetch.
func NewDeepSearchTool(search *WebSearchTool, fetch *WebFetchTool) *DeepSearchTool {
	return &DeepSearchTool{
		search: search,
		fetch:  fetch,
		quota:  newHostQuota(maxConcurrentRequests, perHostConcurrency),
	}
}

func (d *DeepSearchTool) Name() string {
	return "deep_search"
}

func (d *DeepSearchTool) Description() string {
	return "Run multi-hop web research, fetch top sources concurrently, and synthesize a cited Markdown brief with follow-up queries."
}

func (d *DeepSearchTool) Replay() ReplayPolicy {
	return ReplaySafe
}

func (d *DeepSearchTool) ExecuteTyped(ctx context.Context, args DeepSearchArgs, tctx *ToolContext) (TypedToolOutput[DeepSearchDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[DeepSearchDetails]{}, NewToolCancelledError()
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return TypedToolOutput[DeepSearchDetails]{}, NewToolInvalidInputError("deep_search query must not be empty")
	}

	maxHops := uint8(defaultMaxHops)
	if args.MaxHops != nil {
		v := *args.MaxHops
		if v < 1 {
			v = 1
		} else if v > 3 {
			v = 3
		}
		maxHops = v
	}

	maxSources := defaultMaxSources
	if args.MaxSources != nil {
		maxSources = clampInt(*args.MaxSources, 1, 12)
	}

	runCtx, cancelRun := mergedContext(ctx, tctx)
	defer cancelRun()

	seenURLs := make(map[string]struct{})
	seenQueries := make(map[string]struct{})
	var allQueries []string
	var rankedItems []SearchResultItem

	hopQueries := decomposeQueries(query, args.SubQueries)
	related := generateRelatedSearches(query, nil)
	var hopsCompleted uint8

	for hop := uint8(1); hop <= maxHops; hop++ {
		if runCtx.Err() != nil {
			return TypedToolOutput[DeepSearchDetails]{}, NewToolCancelledError()
		}
		if len(hopQueries) == 0 {
			break
		}
		for _, q := range hopQueries {
			seenQueries[strings.ToLower(q)] = struct{}{}
			allQueries = append(allQueries, q)
		}

		hopResults, err := d.runSearchHop(runCtx, hopQueries, tctx)
		if err != nil {
			return TypedToolOutput[DeepSearchDetails]{}, err
		}
		for _, item := range hopResults {
			key := normalizeURLKey(item.URL)
			if key == "" {
				continue
			}
			if _, exists := seenURLs[key]; !exists {
				seenURLs[key] = struct{}{}
				rankedItems = append(rankedItems, item)
			}
		}

		related = generateRelatedSearches(query, rankedItems)
		hopsCompleted = hop

		if encoded, mErr := json.Marshal(deepSearchUpdate{
			Kind:            "deep_search",
			Hop:             hop,
			Queries:         hopQueries,
			RelatedSearches: related,
		}); mErr == nil {
			tctx.EmitUpdate(string(encoded))
		}

		if hop < maxHops {
			hopQueries = nextHopQueries(query, hop+1, related, seenQueries)
		}
	}

	fetched, err := d.fetchSources(runCtx, rankedItems, maxSources, tctx)
	if err != nil {
		return TypedToolOutput[DeepSearchDetails]{}, err
	}

	sources := make([]DeepSearchSource, 0, len(fetched))
	for idx, pair := range fetched {
		title := pair.item.Title
		if pair.doc != nil && strings.TrimSpace(pair.doc.Title) != "" {
			title = pair.doc.Title
		}
		sources = append(sources, DeepSearchSource{
			Index:   idx + 1,
			Title:   title,
			URL:     pair.item.URL,
			Excerpt: excerptText(pair.item, pair.doc),
			Fetched: pair.doc != nil,
		})
	}

	var brief strings.Builder
	fmt.Fprintf(&brief, "## Research Brief: %s\n\n", query)
	brief.WriteString("### Key Findings\n")
	if len(sources) == 0 {
		brief.WriteString("No external sources were retrieved for this query.\n\n")
	} else {
		for _, src := range sources {
			body := src.Excerpt
			if body == "" {
				body = src.Title
			}
			fmt.Fprintf(&brief, "- %s [%d]\n", body, src.Index)
		}
		brief.WriteByte('\n')
	}

	brief.WriteString("### Sources\n")
	if len(sources) == 0 {
		brief.WriteString("(none)\n\n")
	} else {
		for _, src := range sources {
			snippet := ""
			if src.Excerpt != "" {
				snippet = " — " + src.Excerpt
			}
			fmt.Fprintf(&brief, "[%d] [%s](%s)%s\n", src.Index, src.Title, src.URL, snippet)
		}
		brief.WriteByte('\n')
	}

	brief.WriteString("### Related Searches\n")
	for _, pill := range related {
		fmt.Fprintf(&brief, "- %s\n", pill)
	}

	return TypedOKWith(brief.String(), DeepSearchDetails{
		Query:           query,
		HopsCompleted:   hopsCompleted,
		QueriesRun:      allQueries,
		Sources:         sources,
		RelatedSearches: related,
	}), nil
}

type searchHopOutcome struct {
	items []SearchResultItem
	err   error
}

func (d *DeepSearchTool) runSearchHop(ctx context.Context, queries []string, tctx *ToolContext) ([]SearchResultItem, error) {
	outcomes := make([]searchHopOutcome, len(queries))
	tg := kitcore.NewTaskGroup(ctx)
	var wg sync.WaitGroup
	var cancel ai.CancelToken
	if tctx != nil {
		cancel = tctx.Cancel
	}

	for i, q := range queries {
		idx := i
		query := q
		wg.Add(1)
		started := tg.Go(fmt.Sprintf("deep-search-query-%d", idx), func(taskCtx context.Context) {
			defer wg.Done()
			release, err := d.quota.acquire(taskCtx, "search:"+query)
			if err != nil {
				outcomes[idx] = searchHopOutcome{err: err}
				return
			}
			defer release()
			if taskCtx.Err() != nil || cancel.IsCancelled() {
				outcomes[idx] = searchHopOutcome{err: NewToolCancelledError()}
				return
			}
			items, _, _, searchErr := d.search.SearchItems(taskCtx, query, 5, cancel)
			outcomes[idx] = searchHopOutcome{items: items, err: searchErr}
		})
		if !started {
			wg.Done()
			outcomes[idx] = searchHopOutcome{err: NewToolCancelledError()}
		}
	}

	wg.Wait()
	tg.Shutdown(time.Second)

	var combined []SearchResultItem
	var firstErr error
	for _, out := range outcomes {
		if out.err != nil {
			if IsToolCancelled(out.err) {
				return nil, out.err
			}
			if firstErr == nil {
				firstErr = out.err
			}
			continue
		}
		combined = append(combined, out.items...)
	}
	if len(combined) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return combined, nil
}

type fetchedPair struct {
	item SearchResultItem
	doc  *FetchedDocument
	err  error
}

func (d *DeepSearchTool) fetchSources(
	ctx context.Context,
	items []SearchResultItem,
	maxSources int,
	tctx *ToolContext,
) ([]fetchedPair, error) {
	count := len(items)
	if count > maxSources {
		count = maxSources
	}
	targets := items[:count]
	results := make([]fetchedPair, count)
	if count == 0 {
		return results, nil
	}

	tg := kitcore.NewTaskGroup(ctx)
	var wg sync.WaitGroup
	var cancel ai.CancelToken
	if tctx != nil {
		cancel = tctx.Cancel
	}

	for i, item := range targets {
		idx := i
		it := item
		wg.Add(1)
		started := tg.Go(fmt.Sprintf("deep-search-fetch-%d", idx), func(taskCtx context.Context) {
			defer wg.Done()
			host := "fetch"
			if parsed, err := url.Parse(it.URL); err == nil && parsed.Hostname() != "" {
				host = parsed.Hostname()
			}
			release, err := d.quota.acquire(taskCtx, host)
			if err != nil {
				results[idx] = fetchedPair{item: it, err: err}
				return
			}
			defer release()
			if taskCtx.Err() != nil || cancel.IsCancelled() {
				results[idx] = fetchedPair{item: it, err: NewToolCancelledError()}
				return
			}
			doc, _, fetchErr := d.fetch.FetchDocumentWithLimit(taskCtx, it.URL, deepFetchMaxChars, cancel)
			if fetchErr != nil {
				if IsToolCancelled(fetchErr) {
					results[idx] = fetchedPair{item: it, err: fetchErr}
					return
				}
				results[idx] = fetchedPair{item: it, doc: nil}
				return
			}
			dCopy := doc
			results[idx] = fetchedPair{item: it, doc: &dCopy}
		})
		if !started {
			wg.Done()
			results[idx] = fetchedPair{item: it, err: NewToolCancelledError()}
		}
	}

	wg.Wait()
	tg.Shutdown(time.Second)

	for _, r := range results {
		if r.err != nil {
			return nil, r.err
		}
	}
	return results, nil
}

func decomposeQueries(query string, explicit []string) []string {
	base := strings.TrimSpace(query)
	if len(explicit) > 0 {
		cleaned := dedupQueries(explicit, 5)
		if len(cleaned) > 0 {
			return cleaned
		}
	}
	if base == "" {
		return nil
	}

	candidates := []string{base}
	for _, chunk := range strings.FieldsFunc(base, func(r rune) bool { return r == ',' || r == ';' }) {
		for _, part := range strings.Split(chunk, " and ") {
			trimmed := strings.TrimSpace(part)
			if len(strings.Fields(trimmed)) >= 2 {
				candidates = append(candidates, trimmed)
			}
		}
	}
	candidates = append(
		candidates,
		base+" overview architecture",
		base+" documentation specification",
		base+" comparison benchmarks",
	)
	return dedupQueries(candidates, 5)
}

func generateRelatedSearches(query string, results []SearchResultItem) []string {
	base := strings.TrimSpace(query)
	var pills []string
	limit := len(results)
	if limit > 2 {
		limit = 2
	}
	for _, item := range results[:limit] {
		var titleWords []string
		for _, w := range strings.Fields(item.Title) {
			if len([]rune(w)) > 2 {
				titleWords = append(titleWords, w)
				if len(titleWords) == 4 {
					break
				}
			}
		}
		if len(titleWords) > 0 {
			pills = append(pills, base+" "+strings.Join(titleWords, " "))
		}
	}
	pills = append(
		pills,
		base+" best practices",
		base+" limitations tradeoffs",
		base+" examples",
		base+" specification",
	)
	return dedupQueries(pills, relatedPillCount)
}

func nextHopQueries(baseQuery string, hop uint8, related []string, seenQueries map[string]struct{}) []string {
	var next []string
	for _, q := range related {
		if _, seen := seenQueries[strings.ToLower(q)]; !seen {
			next = append(next, q)
			if len(next) == 2 {
				break
			}
		}
	}
	if len(next) == 0 {
		var fallback []string
		if hop == 2 {
			fallback = []string{baseQuery + " details", baseQuery + " implementation"}
		} else {
			fallback = []string{baseQuery + " verification", baseQuery + " edge cases"}
		}
		for _, q := range fallback {
			if _, seen := seenQueries[strings.ToLower(q)]; !seen {
				next = append(next, q)
			}
		}
	}
	return next
}

func dedupQueries(items []string, limit int) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, raw := range items {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func normalizeURLKey(raw string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(raw), "/"))
}

func excerptText(item SearchResultItem, doc *FetchedDocument) string {
	raw := item.Snippet
	if doc != nil && strings.TrimSpace(doc.Markdown) != "" {
		raw = doc.Markdown
	}
	singleLine := strings.Join(strings.Fields(raw), " ")
	runes := []rune(singleLine)
	if len(runes) <= 280 {
		return singleLine
	}
	return strings.TrimRight(string(runes[:277]), " \t\r\n") + "..."
}

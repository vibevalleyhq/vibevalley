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
	"strconv"
	"strings"
)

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

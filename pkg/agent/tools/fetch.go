package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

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

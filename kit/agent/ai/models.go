package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Price holds per-million-token USD pricing for a model.
type Price struct {
	Input     float64 `json:"input"`
	Output    float64 `json:"output"`
	CacheRead float64 `json:"cache_read"`
}

// ModelInfo describes a built-in catalog model.
type ModelInfo struct {
	ID            string   `json:"id"`
	DisplayName   string   `json:"display_name"`
	ContextWindow int      `json:"context_window"`
	EffortLevels  []string `json:"effort_levels"`
	Price         Price    `json:"price"`
	IsDefault     bool     `json:"is_default"`
}

// ModelSpec is an alias for ModelInfo matching Rust naming.
type ModelSpec = ModelInfo

// DefaultModel is the default model identifier used when none is specified.
const DefaultModel = "deepseek-flash"

var builtInCatalog = []ModelInfo{
	{
		ID:            "deepseek-flash",
		DisplayName:   "DeepSeek Flash",
		ContextWindow: 128_000,
		EffortLevels:  []string{"high", "max"},
		Price:         Price{Input: 0.14, Output: 0.28, CacheRead: 0.028},
		IsDefault:     true,
	},
	{
		ID:            "deepseek-v4-pro",
		DisplayName:   "DeepSeek V4 Pro",
		ContextWindow: 128_000,
		EffortLevels:  []string{"high", "max"},
		Price:         Price{Input: 1.74, Output: 3.48, CacheRead: 0.145},
		IsDefault:     false,
	},
	{
		ID:            "deepseek-chat",
		DisplayName:   "DeepSeek Chat",
		ContextWindow: 128_000,
		EffortLevels:  nil,
		Price:         Price{Input: 0.14, Output: 0.28, CacheRead: 0.028},
		IsDefault:     false,
	},
	{
		ID:            "deepseek-reasoner",
		DisplayName:   "DeepSeek Reasoner",
		ContextWindow: 128_000,
		EffortLevels:  nil,
		Price:         Price{Input: 0.55, Output: 2.19, CacheRead: 0.14},
		IsDefault:     false,
	},
	{
		ID:            "MiniMax-M2.5",
		DisplayName:   "MiniMax M2.5",
		ContextWindow: 1_000_000,
		EffortLevels:  []string{"high"},
		Price:         Price{Input: 0.30, Output: 1.20, CacheRead: 0.03},
		IsDefault:     false,
	},
	{
		ID:            "kimi-k2-0905-preview",
		DisplayName:   "Kimi K2",
		ContextWindow: 256_000,
		EffortLevels:  nil,
		Price:         Price{Input: 0.60, Output: 2.50, CacheRead: 0.15},
		IsDefault:     false,
	},
	{
		ID:            "moonshot-v1-128k",
		DisplayName:   "Moonshot v1 128K",
		ContextWindow: 128_000,
		EffortLevels:  nil,
		Price:         Price{Input: 0.84, Output: 0.84, CacheRead: 0.84},
		IsDefault:     false,
	},
	{
		ID:            "qwen-max",
		DisplayName:   "Qwen Max",
		ContextWindow: 128_000,
		EffortLevels:  []string{"high"},
		Price:         Price{Input: 1.60, Output: 6.40, CacheRead: 0.32},
		IsDefault:     false,
	},
	{
		ID:            "glm-4-plus",
		DisplayName:   "GLM-4 Plus",
		ContextWindow: 128_000,
		EffortLevels:  []string{"high"},
		Price:         Price{Input: 0.70, Output: 0.70, CacheRead: 0.14},
		IsDefault:     false,
	},
	{
		ID:            "gpt-4.1",
		DisplayName:   "GPT-4.1",
		ContextWindow: 1_047_576,
		EffortLevels:  []string{"low", "medium", "high"},
		Price:         Price{Input: 2.00, Output: 8.00, CacheRead: 0.50},
		IsDefault:     false,
	},
	{
		ID:            "gpt-4o",
		DisplayName:   "GPT-4o",
		ContextWindow: 128_000,
		EffortLevels:  nil,
		Price:         Price{Input: 2.50, Output: 10.00, CacheRead: 1.25},
		IsDefault:     false,
	},
	{
		ID:            "claude-sonnet-4-20250514",
		DisplayName:   "Claude Sonnet 4",
		ContextWindow: 200_000,
		EffortLevels:  []string{"high", "max"},
		Price:         Price{Input: 3.00, Output: 15.00, CacheRead: 0.30},
		IsDefault:     false,
	},
	{
		ID:            "gemini-2.5-pro",
		DisplayName:   "Gemini 2.5 Pro",
		ContextWindow: 1_048_576,
		EffortLevels:  []string{"high", "max"},
		Price:         Price{Input: 1.25, Output: 10.00, CacheRead: 0.31},
		IsDefault:     false,
	},
	{
		ID:            "gemini-2.5-flash",
		DisplayName:   "Gemini 2.5 Flash",
		ContextWindow: 1_048_576,
		EffortLevels:  []string{"high"},
		Price:         Price{Input: 0.15, Output: 0.60, CacheRead: 0.0375},
		IsDefault:     false,
	},
	{
		ID:            "grok-3",
		DisplayName:   "Grok 3",
		ContextWindow: 131_072,
		EffortLevels:  []string{"high"},
		Price:         Price{Input: 3.00, Output: 15.00, CacheRead: 0.75},
		IsDefault:     false,
	},
}

type dynamicPriceEntry struct {
	contextWindow *int
	price         Price
}

var (
	dynamicPricesMu sync.RWMutex
	dynamicPrices   = make(map[string]dynamicPriceEntry)
)

// Catalog returns a copy of all built-in models.
func Catalog() []ModelInfo {
	out := make([]ModelInfo, len(builtInCatalog))
	for i, spec := range builtInCatalog {
		spec.EffortLevels = slices.Clone(spec.EffortLevels)
		out[i] = spec
	}
	return out
}

// StripProviderPrefix removes a leading "<provider>/" segment if present.
func StripProviderPrefix(id string) string {
	if _, rest, ok := strings.Cut(id, "/"); ok {
		return rest
	}
	return id
}

// FindModel looks up a model in the built-in catalog, stripping "deepseek-official/"
// and defaulting an empty ID to DefaultModel.
func FindModel(id string) (ModelInfo, bool) {
	id = strings.TrimPrefix(id, "deepseek-official/")
	if id == "" {
		id = DefaultModel
	}
	for _, spec := range builtInCatalog {
		if spec.ID == id {
			spec.EffortLevels = slices.Clone(spec.EffortLevels)
			return spec, true
		}
	}
	return ModelInfo{}, false
}

// DeepSeekPrice returns the catalog Price for a model ID (accepting "deepseek-official/" prefix).
func DeepSeekPrice(model string) (Price, bool) {
	spec, ok := FindModel(model)
	if !ok {
		return Price{}, false
	}
	return spec.Price, true
}

// RegisterDynamicPrice registers a runtime price override for modelID.
func RegisterDynamicPrice(modelID string, price Price) {
	RegisterDynamicPriceWithContext(modelID, nil, price)
}

// RegisterDynamicPriceWithContext registers a runtime price and optional context window for modelID.
func RegisterDynamicPriceWithContext(modelID string, contextWindow *int, price Price) {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return
	}
	var cw *int
	if contextWindow != nil {
		v := *contextWindow
		cw = &v
	}
	dynamicPricesMu.Lock()
	dynamicPrices[trimmed] = dynamicPriceEntry{contextWindow: cw, price: price}
	dynamicPricesMu.Unlock()
}

// DynamicModelInfo looks up dynamic pricing and optional context window for model,
// checking exact match, provider-prefix-stripped match, and trailing segment after last '/'.
func DynamicModelInfo(model string) (*int, Price, bool) {
	dynamicPricesMu.RLock()
	defer dynamicPricesMu.RUnlock()

	if entry, ok := dynamicPrices[model]; ok {
		return cloneIntPtr(entry.contextWindow), entry.price, true
	}
	stripped := StripProviderPrefix(model)
	if entry, ok := dynamicPrices[stripped]; ok {
		return cloneIntPtr(entry.contextWindow), entry.price, true
	}
	if idx := strings.LastIndexByte(model, '/'); idx >= 0 {
		tail := model[idx+1:]
		if entry, ok := dynamicPrices[tail]; ok {
			return cloneIntPtr(entry.contextWindow), entry.price, true
		}
	}
	return nil, Price{}, false
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// ModelPrice resolves the per-million-token Price for model, preferring dynamic prices
// before falling back to the built-in catalog.
func ModelPrice(model string) (Price, bool) {
	if _, price, ok := DynamicModelInfo(model); ok {
		return price, true
	}
	if spec, ok := FindModel(model); ok {
		return spec.Price, true
	}
	stripped := StripProviderPrefix(model)
	if stripped != "" {
		if spec, ok := FindModel(stripped); ok {
			return spec.Price, true
		}
	}
	if idx := strings.LastIndexByte(model, '/'); idx >= 0 {
		tail := model[idx+1:]
		if tail != "" {
			if spec, ok := FindModel(tail); ok {
				return spec.Price, true
			}
		}
	}
	return Price{}, false
}

// ChargeUSD computes the USD cost for usage under price; cache hits are part of usage.Input.
func ChargeUSD(price Price, usage Usage) float64 {
	var fresh uint64
	if usage.Input > usage.CacheRead {
		fresh = usage.Input - usage.CacheRead
	}
	return (float64(fresh)*price.Input + float64(usage.Output)*price.Output + float64(usage.CacheRead)*price.CacheRead) / 1_000_000.0
}

// ChargeModelUSD resolves the price for model and computes its USD cost for usage.
func ChargeModelUSD(model string, usage Usage) (float64, bool) {
	price, ok := ModelPrice(model)
	if !ok {
		return 0, false
	}
	return ChargeUSD(price, usage), true
}

type openRouterModelsResponse struct {
	Data []openRouterModelItem `json:"data"`
}

type openRouterModelItem struct {
	ID            string             `json:"id"`
	ContextLength *uint64            `json:"context_length"`
	Pricing       *openRouterPricing `json:"pricing"`
}

type openRouterPricing struct {
	Prompt         json.RawMessage `json:"prompt"`
	Completion     json.RawMessage `json:"completion"`
	InputCacheRead json.RawMessage `json:"input_cache_read"`
}

// SyncOpenRouterPricingFromJSON parses an OpenRouter `/models` JSON payload and registers
// dynamic prices for all valid entries.
func SyncOpenRouterPricingFromJSON(raw json.RawMessage) error {
	var payload openRouterModelsResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return NewModelError(fmt.Sprintf("invalid openrouter pricing payload: %v", err))
	}
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || item.Pricing == nil {
			continue
		}
		promptPerToken, ok := parseJSONNonNegFloat(item.Pricing.Prompt)
		if !ok {
			continue
		}
		completionPerToken, ok := parseJSONNonNegFloat(item.Pricing.Completion)
		if !ok {
			continue
		}
		cachePerToken, ok := parseJSONNonNegFloat(item.Pricing.InputCacheRead)
		if !ok {
			cachePerToken = 0
		}
		var cw *int
		if item.ContextLength != nil && *item.ContextLength <= math.MaxInt {
			v := int(*item.ContextLength)
			cw = &v
		}
		RegisterDynamicPriceWithContext(id, cw, Price{
			Input:     promptPerToken * 1_000_000.0,
			Output:    completionPerToken * 1_000_000.0,
			CacheRead: cachePerToken * 1_000_000.0,
		})
	}
	return nil
}

// SyncOpenRouterPricing fetches `{baseURL}/models` (with optional Bearer apiKey) and registers
// dynamic prices into the catalog.
func SyncOpenRouterPricing(ctx context.Context, baseURL, apiKey string) error {
	return syncOpenRouterPricingWithClient(ctx, BuildHTTPClient(), baseURL, apiKey)
}

func syncOpenRouterPricingWithClient(ctx context.Context, client *http.Client, baseURL, apiKey string) error {
	if err := ctx.Err(); err != nil {
		return NewCancelledError()
	}
	url := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return NewNetworkErrorCause("invalid openrouter models URL", err)
	}
	if key := strings.TrimSpace(apiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("HTTP-Referer", "https://vibevalley.dev")
	req.Header.Set("X-Title", "VibeValley")

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return NewCancelledError()
		}
		return NewNetworkErrorCause(err.Error(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyMaxBytes))
		return ClassifyHTTPError(resp.StatusCode, string(body))
	}

	const maxPricingBodyBytes = 16 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPricingBodyBytes))
	if err != nil {
		if ctx.Err() != nil {
			return NewCancelledError()
		}
		return NewNetworkErrorCause(err.Error(), err)
	}
	return SyncOpenRouterPricingFromJSON(body)
}

func parseJSONNonNegFloat(raw json.RawMessage) (float64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		if !math.IsNaN(n) && !math.IsInf(n, 0) && n >= 0 {
			return n, true
		}
		return 0, false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed >= 0 {
			return parsed, true
		}
	}
	return 0, false
}

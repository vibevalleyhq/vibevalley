package ai

import (
	"context"
	"net/http"
)

var (
	_ ModelClient = (*OpenAiCompatClient)(nil)
	_ ModelClient = (*OpenAiClient)(nil)
	_ ModelClient = (*AnthropicClient)(nil)
	_ ModelClient = (*GeminiClient)(nil)
	_ ModelClient = (*RoutedModelClient)(nil)
)

// ProviderEndpointKind identifies the wire protocol spoken by a ProviderEndpoint.
type ProviderEndpointKind int

const (
	EndpointOpenAiCompat ProviderEndpointKind = iota
	EndpointAnthropic
	EndpointGemini
)

// ProviderEndpoint describes one concrete provider backend in a routed failover chain.
type ProviderEndpoint struct {
	Kind    ProviderEndpointKind
	BaseURL string
	Dialect OpenAiDialect
	Key     string
}

// OpenAiCompatEndpoint builds an OpenAI-compatible ProviderEndpoint.
func OpenAiCompatEndpoint(baseURL string, dialect OpenAiDialect, key string) ProviderEndpoint {
	return ProviderEndpoint{
		Kind:    EndpointOpenAiCompat,
		BaseURL: baseURL,
		Dialect: dialect,
		Key:     key,
	}
}

// AnthropicEndpoint builds an Anthropic Messages API ProviderEndpoint.
func AnthropicEndpoint(baseURL, key string) ProviderEndpoint {
	return ProviderEndpoint{
		Kind:    EndpointAnthropic,
		BaseURL: baseURL,
		Key:     key,
	}
}

// GeminiEndpoint builds a Gemini API ProviderEndpoint.
func GeminiEndpoint(baseURL, key string) ProviderEndpoint {
	return ProviderEndpoint{
		Kind:    EndpointGemini,
		BaseURL: baseURL,
		Key:     key,
	}
}

// ResolvedTarget pairs an endpoint with the concrete upstream model name to request.
type ResolvedTarget struct {
	Endpoint ProviderEndpoint
	Model    string
}

// RoutedPlan is an ordered failover list of targets produced by a routing resolver.
type RoutedPlan struct {
	Targets   []ResolvedTarget
	WebSearch bool
}

// RoutedModelClient routes each ChatRequest across an ordered failover plan of providers.
type RoutedModelClient struct {
	resolver func(model string) RoutedPlan
	retry    RetryPolicy
	client   *http.Client
}

// NewRoutedModelClient constructs a RoutedModelClient using resolver and the default HTTP client.
func NewRoutedModelClient(resolver func(model string) RoutedPlan) *RoutedModelClient {
	return &RoutedModelClient{
		resolver: resolver,
		retry:    DefaultRetryPolicy(),
		client:   BuildHTTPClient(),
	}
}

// WithRetry configures the per-target retry policy and returns c for chaining.
func (c *RoutedModelClient) WithRetry(policy RetryPolicy) *RoutedModelClient {
	c.retry = policy
	return c
}

// WithHTTPClient overrides the shared HTTP client across targets and returns c for chaining.
func (c *RoutedModelClient) WithHTTPClient(client *http.Client) *RoutedModelClient {
	if client != nil {
		c.client = client
	}
	return c
}

func (c *RoutedModelClient) completeTarget(ctx context.Context, target ResolvedTarget, req *ChatRequest, on func(Delta)) (*Completion, error) {
	keyFn := StaticKey(target.Endpoint.Key)
	switch target.Endpoint.Kind {
	case EndpointOpenAiCompat:
		client := NewOpenAiCompatClientWithHTTP(target.Endpoint.BaseURL, target.Endpoint.Dialect, keyFn, c.client).WithRetry(c.retry)
		return client.Complete(ctx, req, on)
	case EndpointAnthropic:
		client := NewAnthropicClientWithHTTP(target.Endpoint.BaseURL, keyFn, c.client).WithRetry(c.retry)
		return client.Complete(ctx, req, on)
	case EndpointGemini:
		client := NewGeminiClientWithHTTP(target.Endpoint.BaseURL, keyFn, c.client).WithRetry(c.retry)
		return client.Complete(ctx, req, on)
	default:
		return nil, NewModelError("unsupported provider endpoint kind")
	}
}

// Complete resolves the failover plan for req.Model and executes targets in order.
// Failover occurs only when no delta has been emitted yet, ctx is not cancelled,
// and the failure is ErrNoKey, ErrNetwork, or ErrModel (never ErrContextOverflow or ErrCancelled).
func (c *RoutedModelClient) Complete(ctx context.Context, req *ChatRequest, on func(Delta)) (*Completion, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, NewCancelledError()
	}
	if c.resolver == nil {
		return nil, NewNoKeyError()
	}
	plan := c.resolver(req.Model)
	if len(plan.Targets) == 0 {
		return nil, NewNoKeyError()
	}

	total := len(plan.Targets)
	for idx, target := range plan.Targets {
		if ctx.Err() != nil {
			return nil, NewCancelledError()
		}
		targetReq := req.Clone()
		targetReq.Model = target.Model
		targetReq.WebSearch = req.WebSearch || plan.WebSearch

		emittedAnyDelta := false
		wrappedOn := func(delta Delta) {
			emittedAnyDelta = true
			if on != nil {
				on(delta)
			}
		}

		comp, err := c.completeTarget(ctx, target, &targetReq, wrappedOn)
		if err == nil {
			return comp, nil
		}

		canFailover := idx+1 < total &&
			!emittedAnyDelta &&
			ctx.Err() == nil &&
			(IsKind(err, ErrNoKey) || IsKind(err, ErrNetwork) || IsKind(err, ErrModel))
		if canFailover {
			continue
		}
		return nil, err
	}

	return nil, NewNoKeyError()
}

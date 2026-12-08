package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const maxBuiltinWebSearchRounds = 2

// OpenAiDialect selects provider-specific wire adaptations for OpenAI-compatible endpoints.
type OpenAiDialect int

const (
	DialectDeepSeek OpenAiDialect = iota
	DialectMiniMax
	DialectKimi
	DialectOpenRouter
	DialectQwen
	DialectZhipu
	DialectSiliconFlow
	DialectDoubao
	DialectOpenAI
	DialectGrok
	DialectCustom
)

// String returns a readable name for the dialect.
func (d OpenAiDialect) String() string {
	switch d {
	case DialectDeepSeek:
		return "deepseek"
	case DialectMiniMax:
		return "minimax"
	case DialectKimi:
		return "kimi"
	case DialectOpenRouter:
		return "openrouter"
	case DialectQwen:
		return "qwen"
	case DialectZhipu:
		return "zhipu"
	case DialectSiliconFlow:
		return "siliconflow"
	case DialectDoubao:
		return "doubao"
	case DialectOpenAI:
		return "openai"
	case DialectGrok:
		return "grok"
	case DialectCustom:
		return "custom"
	default:
		return "custom"
	}
}

// OpenAiCompatClient implements ModelClient for OpenAI-compatible chat completions APIs.
type OpenAiCompatClient struct {
	base    ProviderBase
	Dialect OpenAiDialect
}

// NewOpenAiCompatClient constructs a new OpenAI-compatible client with the default HTTP client.
func NewOpenAiCompatClient(baseURL string, dialect OpenAiDialect, key KeyFunc) *OpenAiCompatClient {
	return &OpenAiCompatClient{
		base:    NewProviderBase(baseURL, key),
		Dialect: dialect,
	}
}

// NewOpenAiCompatClientWithHTTP constructs a new OpenAI-compatible client with a custom *http.Client.
func NewOpenAiCompatClientWithHTTP(baseURL string, dialect OpenAiDialect, key KeyFunc, client *http.Client) *OpenAiCompatClient {
	return &OpenAiCompatClient{
		base:    NewProviderBaseWithClient(baseURL, key, client),
		Dialect: dialect,
	}
}

// WithRetry configures the retry policy and returns c for chaining.
func (c *OpenAiCompatClient) WithRetry(policy RetryPolicy) *OpenAiCompatClient {
	c.base.Retry = policy
	return c
}

// WithHTTPClient overrides the HTTP client and returns c for chaining.
func (c *OpenAiCompatClient) WithHTTPClient(client *http.Client) *OpenAiCompatClient {
	if client != nil {
		c.base.Client = client
	}
	return c
}

// Complete executes a streaming chat completion request, handling Kimi's built-in $web_search
// echo rounds transparently when WebSearch is enabled.
func (c *OpenAiCompatClient) Complete(ctx context.Context, req *ChatRequest, on func(Delta)) (*Completion, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key, err := c.base.ResolveKey(ctx)
	if err != nil {
		return nil, err
	}
	url := c.base.BaseURL + "/chat/completions"
	headers := []HeaderPair{
		{Key: "Authorization", Value: "Bearer " + key},
	}
	if c.Dialect == DialectOpenRouter {
		headers = append(headers,
			HeaderPair{Key: "HTTP-Referer", Value: "https://vibevalley.dev"},
			HeaderPair{Key: "X-Title", Value: "VibeValley"},
		)
	}

	working := req.Clone()
	var totalUsage Usage
	builtinRounds := 0

	for {
		body := CompatRequestBody(c.Dialect, &working)
		resp, err := c.base.PostSSE(ctx, url, headers, body)
		if err != nil {
			return nil, err
		}
		fold := NewSseFold()
		streamErr := DriveSSEEvents(ctx, resp.Body, func(ev SseEvent) (bool, error) {
			return fold.PushEvent(ev, on)
		})
		_ = resp.Body.Close()
		if streamErr != nil {
			return nil, streamErr
		}
		completion := fold.Finish()
		totalUsage.Add(completion.Usage)

		if c.isBuiltinKimiWebSearch(&working, completion) && builtinRounds < maxBuiltinWebSearchRounds {
			builtinRounds++
			assistantMsg := completion.Message.Clone()
			working.Messages = append(working.Messages, assistantMsg)
			for _, call := range assistantMsg.ToolCalls {
				working.Messages = append(working.Messages, ToolMessage(call.ID, call.Arguments))
			}
			continue
		}

		completion.Usage = totalUsage
		return completion, nil
	}
}

func (c *OpenAiCompatClient) isBuiltinKimiWebSearch(req *ChatRequest, comp *Completion) bool {
	if c.Dialect != DialectKimi || !req.WebSearch {
		return false
	}
	if comp.Finish.Kind != FinishToolCalls || len(comp.Message.ToolCalls) == 0 {
		return false
	}
	for _, call := range comp.Message.ToolCalls {
		if call.Name != "$web_search" {
			return false
		}
	}
	return true
}

type compatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type compatToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type compatTool struct {
	Type     string             `json:"type"`
	Function compatToolFunction `json:"function"`
}

type compatThinking struct {
	Type string `json:"type"`
}

type compatWebSearchOptions struct {
	SearchContextSize string `json:"search_context_size"`
}

type compatRequestWire struct {
	Model            string                  `json:"model"`
	Messages         []json.RawMessage       `json:"messages"`
	Stream           bool                    `json:"stream"`
	StreamOptions    compatStreamOptions     `json:"stream_options"`
	Tools            []compatTool            `json:"tools,omitempty"`
	ReasoningEffort  *string                 `json:"reasoning_effort,omitempty"`
	Thinking         *compatThinking         `json:"thinking,omitempty"`
	WebSearchOptions *compatWebSearchOptions `json:"web_search_options,omitempty"`
	EnableSearch     *bool                   `json:"enable_search,omitempty"`
	ResponseFormat   json.RawMessage         `json:"response_format,omitempty"`
	MaxTokens        *uint32                 `json:"max_tokens,omitempty"`
	Temperature      *float32                `json:"temperature,omitempty"`
}

// CompatRequestBody encodes req into the OpenAI-compatible wire JSON payload for dialect.
func CompatRequestBody(dialect OpenAiDialect, req *ChatRequest) json.RawMessage {
	if req == nil {
		req = &ChatRequest{}
	}
	model := req.Model
	if dialect == DialectOpenRouter && req.WebSearch && !strings.HasSuffix(model, ":online") {
		model += ":online"
	}

	messages := make([]json.RawMessage, len(req.Messages))
	for i, m := range req.Messages {
		messages[i] = m.ToWire()
	}

	var tools []compatTool
	if len(req.Tools) > 0 {
		tools = make([]compatTool, 0, len(req.Tools)+1)
		for _, t := range req.Tools {
			params := t.Parameters
			if len(params) == 0 {
				params = json.RawMessage(`{}`)
			}
			tools = append(tools, compatTool{
				Type: "function",
				Function: compatToolFunction{
					Name:        t.Name,
					Description: t.Description,
					Parameters:  params,
				},
			})
		}
	}
	if dialect == DialectKimi && req.WebSearch {
		tools = append(tools, compatTool{
			Type: "builtin_function",
			Function: compatToolFunction{
				Name: "$web_search",
			},
		})
	}

	wire := compatRequestWire{
		Model:         model,
		Messages:      messages,
		Stream:        true,
		StreamOptions: compatStreamOptions{IncludeUsage: true},
		Tools:         tools,
		MaxTokens:     req.MaxTokens,
		Temperature:   req.Temperature,
	}

	if req.Effort != nil {
		wire.ReasoningEffort = req.Effort
		if dialect == DialectDeepSeek || dialect == DialectZhipu {
			wire.Thinking = &compatThinking{Type: "enabled"}
		}
	} else if dialect == DialectDeepSeek {
		wire.Thinking = &compatThinking{Type: "disabled"}
	}

	if dialect == DialectDeepSeek && req.WebSearch {
		wire.WebSearchOptions = &compatWebSearchOptions{SearchContextSize: "medium"}
		t := true
		wire.EnableSearch = &t
	}

	if req.ResponseFormat != nil {
		wire.ResponseFormat = req.ResponseFormat.ToWire()
	}

	raw, _ := json.Marshal(wire)
	return raw
}

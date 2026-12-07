package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// GeminiClient implements ModelClient for the Gemini streamGenerateContent SSE API.
type GeminiClient struct {
	base ProviderBase
}

// NewGeminiClient constructs a GeminiClient with the default HTTP client.
func NewGeminiClient(baseURL string, key KeyFunc) *GeminiClient {
	return &GeminiClient{
		base: NewProviderBase(baseURL, key),
	}
}

// NewGeminiClientWithHTTP constructs a GeminiClient with an explicit *http.Client.
func NewGeminiClientWithHTTP(baseURL string, key KeyFunc, client *http.Client) *GeminiClient {
	return &GeminiClient{
		base: NewProviderBaseWithClient(baseURL, key, client),
	}
}

// WithRetry configures the retry policy and returns c for chaining.
func (c *GeminiClient) WithRetry(policy RetryPolicy) *GeminiClient {
	c.base.Retry = policy
	return c
}

// WithHTTPClient overrides the HTTP client and returns c for chaining.
func (c *GeminiClient) WithHTTPClient(client *http.Client) *GeminiClient {
	if client != nil {
		c.base.Client = client
	}
	return c
}

// Complete streams one completion from Gemini's streamGenerateContent?alt=sse endpoint.
func (c *GeminiClient) Complete(ctx context.Context, req *ChatRequest, on func(Delta)) (*Completion, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key, err := c.base.ResolveKey(ctx)
	if err != nil {
		return nil, err
	}
	model := strings.TrimPrefix(req.Model, "models/")
	url := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", c.base.BaseURL, model)
	body := GeminiRequestBody(req)
	headers := []HeaderPair{
		{Key: "x-goog-api-key", Value: key},
	}
	resp, err := c.base.PostSSE(ctx, url, headers, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	fold := newGeminiSseFold()
	if err := DriveSSEEvents(ctx, resp.Body, func(ev SseEvent) (bool, error) {
		return fold.pushEvent(ev, on)
	}); err != nil {
		return nil, err
	}
	return fold.finish(on), nil
}

type geminiTextPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiFunctionCallWire struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type geminiFunctionCallPart struct {
	FunctionCall geminiFunctionCallWire `json:"functionCall"`
}

type geminiFunctionResponseWire struct {
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
}

type geminiFunctionResponsePart struct {
	FunctionResponse geminiFunctionResponseWire `json:"functionResponse"`
}

type geminiResultWrapper struct {
	Result json.RawMessage `json:"result"`
}

type geminiStringResultWrapper struct {
	Result string `json:"result"`
}

type geminiContentWire struct {
	Role  string            `json:"role,omitempty"`
	Parts []json.RawMessage `json:"parts"`
}

type geminiFunctionDeclWire struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type geminiToolDeclsEntry struct {
	FunctionDeclarations []geminiFunctionDeclWire `json:"functionDeclarations"`
}

type geminiGoogleSearchEntry struct {
	GoogleSearch struct{} `json:"google_search"`
}

type geminiThinkingConfig struct {
	IncludeThoughts bool `json:"includeThoughts"`
}

type geminiGenerationConfig struct {
	MaxOutputTokens  *uint32               `json:"maxOutputTokens,omitempty"`
	Temperature      *float32              `json:"temperature,omitempty"`
	ResponseMimeType string                `json:"responseMimeType,omitempty"`
	ThinkingConfig   *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type geminiRequestWire struct {
	Contents          []geminiContentWire     `json:"contents"`
	SystemInstruction *geminiContentWire      `json:"systemInstruction,omitempty"`
	Tools             []json.RawMessage       `json:"tools,omitempty"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
}

// GeminiRequestBody encodes req into the Gemini generateContent wire JSON payload.
func GeminiRequestBody(req *ChatRequest) json.RawMessage {
	if req == nil {
		req = &ChatRequest{}
	}
	callNames := make(map[string]string)
	for _, msg := range req.Messages {
		if msg.Role == RoleAssistant {
			for _, call := range msg.ToolCalls {
				callNames[call.ID] = call.Name
			}
		}
	}

	var systemParts []string
	contents := make([]geminiContentWire, 0, len(req.Messages))

	for idx := 0; idx < len(req.Messages); {
		msg := req.Messages[idx]
		switch msg.Role {
		case RoleSystem:
			if trimmed := strings.TrimSpace(msg.ContentText()); trimmed != "" {
				systemParts = append(systemParts, trimmed)
			}
			idx++
		case RoleUser:
			p, _ := json.Marshal(geminiTextPart{Text: msg.ContentText()})
			contents = append(contents, geminiContentWire{
				Role:  "user",
				Parts: []json.RawMessage{p},
			})
			idx++
		case RoleAssistant:
			var parts []json.RawMessage
			if reasoning := msg.ReasoningText(); reasoning != "" {
				p, _ := json.Marshal(geminiTextPart{Text: reasoning, Thought: true})
				parts = append(parts, p)
			}
			if text := msg.ContentText(); text != "" {
				p, _ := json.Marshal(geminiTextPart{Text: text})
				parts = append(parts, p)
			}
			for _, call := range msg.ToolCalls {
				p, _ := json.Marshal(geminiFunctionCallPart{
					FunctionCall: geminiFunctionCallWire{
						Name: call.Name,
						Args: normalizeJSONObject(call.Arguments),
					},
				})
				parts = append(parts, p)
			}
			if len(parts) == 0 {
				p, _ := json.Marshal(geminiTextPart{Text: ""})
				parts = append(parts, p)
			}
			contents = append(contents, geminiContentWire{
				Role:  "model",
				Parts: parts,
			})
			idx++
		case RoleTool:
			var parts []json.RawMessage
			for idx < len(req.Messages) && req.Messages[idx].Role == RoleTool {
				toolMsg := req.Messages[idx]
				callID := ""
				if toolMsg.ToolCallID != nil {
					callID = *toolMsg.ToolCallID
				}
				name := callNames[callID]
				if name == "" {
					name = callID
				}
				respVal := encodeGeminiToolResponse(toolMsg.ContentText())
				p, _ := json.Marshal(geminiFunctionResponsePart{
					FunctionResponse: geminiFunctionResponseWire{
						Name:     name,
						Response: respVal,
					},
				})
				parts = append(parts, p)
				idx++
			}
			contents = append(contents, geminiContentWire{
				Role:  "user",
				Parts: parts,
			})
		default:
			idx++
		}
	}

	wire := geminiRequestWire{
		Contents: contents,
	}
	if len(systemParts) > 0 {
		p, _ := json.Marshal(geminiTextPart{Text: strings.Join(systemParts, "\n\n")})
		wire.SystemInstruction = &geminiContentWire{
			Parts: []json.RawMessage{p},
		}
	}

	var toolEntries []json.RawMessage
	if len(req.Tools) > 0 {
		decls := make([]geminiFunctionDeclWire, len(req.Tools))
		for i, t := range req.Tools {
			params := t.Parameters
			if len(params) == 0 {
				params = json.RawMessage(`{}`)
			}
			decls[i] = geminiFunctionDeclWire{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			}
		}
		entry, _ := json.Marshal(geminiToolDeclsEntry{FunctionDeclarations: decls})
		toolEntries = append(toolEntries, entry)
	}
	if req.WebSearch {
		entry, _ := json.Marshal(geminiGoogleSearchEntry{})
		toolEntries = append(toolEntries, entry)
	}
	if len(toolEntries) > 0 {
		wire.Tools = toolEntries
	}

	var genCfg geminiGenerationConfig
	hasGenCfg := false
	if req.MaxTokens != nil {
		genCfg.MaxOutputTokens = req.MaxTokens
		hasGenCfg = true
	}
	if req.Temperature != nil {
		genCfg.Temperature = req.Temperature
		hasGenCfg = true
	}
	if req.ResponseFormat != nil && *req.ResponseFormat == ResponseFormatJsonObject {
		genCfg.ResponseMimeType = "application/json"
		hasGenCfg = true
	}
	if req.Effort != nil {
		genCfg.ThinkingConfig = &geminiThinkingConfig{IncludeThoughts: true}
		hasGenCfg = true
	}
	if hasGenCfg {
		wire.GenerationConfig = &genCfg
	}

	raw, _ := json.Marshal(wire)
	return raw
}

func encodeGeminiToolResponse(raw string) json.RawMessage {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" && json.Valid([]byte(trimmed)) {
		if trimmed[0] == '{' {
			return json.RawMessage(trimmed)
		}
		wrapped, _ := json.Marshal(geminiResultWrapper{Result: json.RawMessage(trimmed)})
		return wrapped
	}
	wrapped, _ := json.Marshal(geminiStringResultWrapper{Result: raw})
	return wrapped
}

type geminiGroundingEntry struct {
	title string
	uri   string
}

type geminiSseFold struct {
	text         strings.Builder
	reasoning    strings.Builder
	calls        []ToolCall
	finishReason *FinishReason
	usage        Usage
	grounding    []geminiGroundingEntry
	seenURIs     map[string]struct{}
}

func newGeminiSseFold() *geminiSseFold {
	return &geminiSseFold{
		seenURIs: make(map[string]struct{}),
	}
}

type geminiStreamChunk struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	UsageMetadata *struct {
		PromptTokenCount        *uint64 `json:"promptTokenCount"`
		CachedContentTokenCount *uint64 `json:"cachedContentTokenCount"`
		CandidatesTokenCount    uint64  `json:"candidatesTokenCount"`
		ThoughtsTokenCount      uint64  `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
	Candidates []struct {
		Content *struct {
			Parts []struct {
				Text         string `json:"text"`
				Thought      bool   `json:"thought"`
				FunctionCall *struct {
					ID   string          `json:"id"`
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
			} `json:"parts"`
		} `json:"content"`
		GroundingMetadata *struct {
			GroundingChunks []struct {
				Web *struct {
					URI   string `json:"uri"`
					Title string `json:"title"`
				} `json:"web"`
			} `json:"groundingChunks"`
		} `json:"groundingMetadata"`
		FinishReason *string `json:"finishReason"`
	} `json:"candidates"`
}

func (f *geminiSseFold) pushEvent(ev SseEvent, on func(Delta)) (bool, error) {
	data := strings.TrimSpace(ev.Data)
	if data == "" || data == "[DONE]" {
		return data == "[DONE]", nil
	}
	var chunk geminiStreamChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return false, nil
	}
	if chunk.Error != nil {
		msg := chunk.Error.Message
		if msg == "" {
			msg = "gemini stream error"
		}
		return false, NewModelError(msg)
	}
	if chunk.UsageMetadata != nil {
		u := chunk.UsageMetadata
		input := f.usage.Input
		if u.PromptTokenCount != nil {
			input = *u.PromptTokenCount
		}
		cacheRead := f.usage.CacheRead
		if u.CachedContentTokenCount != nil {
			cacheRead = *u.CachedContentTokenCount
		}
		f.usage = Usage{
			Input:     input,
			Output:    u.CandidatesTokenCount + u.ThoughtsTokenCount,
			CacheRead: cacheRead,
		}
	}
	if len(chunk.Candidates) == 0 {
		return false, nil
	}
	cand := &chunk.Candidates[0]
	if cand.Content != nil {
		for _, part := range cand.Content.Parts {
			if part.FunctionCall != nil {
				fc := part.FunctionCall
				args := "{}"
				if trimmed := strings.TrimSpace(string(fc.Args)); trimmed != "" && trimmed != "null" {
					args = trimmed
				}
				id := fc.ID
				if id == "" {
					id = fmt.Sprintf("gemini_call_%d", len(f.calls))
				}
				f.calls = append(f.calls, ToolCall{
					ID:        id,
					Name:      fc.Name,
					Arguments: args,
				})
			} else if part.Text != "" {
				if part.Thought {
					f.reasoning.WriteString(part.Text)
					if on != nil {
						on(ReasoningDelta(part.Text))
					}
				} else {
					f.text.WriteString(part.Text)
					if on != nil {
						on(TextDelta(part.Text))
					}
				}
			}
		}
	}
	if cand.GroundingMetadata != nil {
		for _, gchunk := range cand.GroundingMetadata.GroundingChunks {
			if gchunk.Web == nil {
				continue
			}
			uri := strings.TrimSpace(gchunk.Web.URI)
			if uri == "" {
				continue
			}
			title := strings.TrimSpace(gchunk.Web.Title)
			if title == "" {
				title = uri
			}
			if _, exists := f.seenURIs[uri]; !exists {
				f.seenURIs[uri] = struct{}{}
				f.grounding = append(f.grounding, geminiGroundingEntry{title: title, uri: uri})
			}
		}
	}
	if cand.FinishReason != nil && *cand.FinishReason != "" {
		var reason FinishReason
		switch *cand.FinishReason {
		case "STOP":
			reason = StopReason()
		case "MAX_TOKENS":
			reason = LengthReason()
		default:
			reason = OtherReason(*cand.FinishReason)
		}
		f.finishReason = &reason
	}
	return false, nil
}

func (f *geminiSseFold) finish(on func(Delta)) *Completion {
	if len(f.grounding) > 0 {
		currentText := f.text.String()
		needsCitations := false
		for _, g := range f.grounding {
			if !strings.Contains(currentText, g.uri) {
				needsCitations = true
				break
			}
		}
		if needsCitations {
			var cites strings.Builder
			cites.WriteString("\n\n")
			for i, g := range f.grounding {
				fmt.Fprintf(&cites, "[%d] %s (%s)\n", i+1, g.title, g.uri)
			}
			citationStr := cites.String()
			f.text.WriteString(citationStr)
			if on != nil {
				on(TextDelta(citationStr))
			}
		}
	}

	var finish FinishReason
	if len(f.calls) > 0 {
		finish = ToolCallsReason()
	} else if f.finishReason != nil {
		finish = *f.finishReason
	} else {
		finish = StopReason()
	}

	var content *string
	if f.text.Len() > 0 {
		s := f.text.String()
		content = &s
	}
	var reasoning *string
	if f.reasoning.Len() > 0 {
		s := f.reasoning.String()
		reasoning = &s
	}
	return &Completion{
		Message: Message{
			Role:      RoleAssistant,
			Content:   content,
			Reasoning: reasoning,
			ToolCalls: f.calls,
		},
		Finish: finish,
		Usage:  f.usage,
	}
}

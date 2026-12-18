package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	anthropicVersion      = "2023-06-01"
	anthropicDefaultMax   = uint32(8192)
	anthropicThinkBudget  = uint32(4096)
	anthropicOfficialBase = "https://api.anthropic.com"
)

// AnthropicClient implements ModelClient for the Anthropic Messages streaming API.
type AnthropicClient struct {
	base ProviderBase
}

// NewAnthropicClient creates an AnthropicClient with the default HTTP client.
func NewAnthropicClient(baseURL string, key KeyFunc) *AnthropicClient {
	return &AnthropicClient{
		base: NewProviderBase(baseURL, key),
	}
}

// NewAnthropicClientWithHTTP creates an AnthropicClient with an explicit *http.Client.
func NewAnthropicClientWithHTTP(baseURL string, key KeyFunc, client *http.Client) *AnthropicClient {
	return &AnthropicClient{
		base: NewProviderBaseWithClient(baseURL, key, client),
	}
}

// WithRetry configures the retry policy and returns c for chaining.
func (c *AnthropicClient) WithRetry(policy RetryPolicy) *AnthropicClient {
	c.base.Retry = policy
	return c
}

// WithHTTPClient overrides the HTTP client and returns c for chaining.
func (c *AnthropicClient) WithHTTPClient(client *http.Client) *AnthropicClient {
	if client != nil {
		c.base.Client = client
	}
	return c
}

func (c *AnthropicClient) messagesURL() string {
	if c.base.BaseURL == anthropicOfficialBase {
		return c.base.BaseURL + "/v1/messages"
	}
	return c.base.BaseURL + "/messages"
}

// Complete streams one completion from the Anthropic Messages API.
func (c *AnthropicClient) Complete(ctx context.Context, req *ChatRequest, on func(Delta)) (*Completion, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key, err := c.base.ResolveKey(ctx)
	if err != nil {
		return nil, err
	}
	url := c.messagesURL()
	body := AnthropicRequestBody(req)
	headers := []HeaderPair{
		{Key: "x-api-key", Value: key},
		{Key: "anthropic-version", Value: anthropicVersion},
	}
	resp, err := c.base.PostSSE(ctx, url, headers, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	fold := newAnthropicSseFold()
	if err := DriveSSEEvents(ctx, resp.Body, func(ev SseEvent) (bool, error) {
		return fold.pushEvent(ev, on)
	}); err != nil {
		return nil, err
	}
	return fold.finish(), nil
}

type anthropicThinkingBlock struct {
	Type     string `json:"type"`
	Thinking string `json:"thinking"`
}

type anthropicTextBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type anthropicToolUseBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type anthropicToolResultBlock struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
}

type anthropicUserMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicBlocksMessage struct {
	Role    string            `json:"role"`
	Content []json.RawMessage `json:"content"`
}

type anthropicToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicThinkingConfig struct {
	Type         string `json:"type"`
	BudgetTokens uint32 `json:"budget_tokens"`
}

type anthropicRequestWire struct {
	Model       string                   `json:"model"`
	Messages    []json.RawMessage        `json:"messages"`
	MaxTokens   uint32                   `json:"max_tokens"`
	Stream      bool                     `json:"stream"`
	System      string                   `json:"system,omitempty"`
	Tools       []anthropicToolSpec      `json:"tools,omitempty"`
	Thinking    *anthropicThinkingConfig `json:"thinking,omitempty"`
	Temperature *float32                 `json:"temperature,omitempty"`
}

// AnthropicRequestBody encodes req into the Anthropic Messages API wire JSON payload.
func AnthropicRequestBody(req *ChatRequest) json.RawMessage {
	if req == nil {
		req = &ChatRequest{}
	}
	var systemParts []string
	var wireMessages []json.RawMessage

	for idx := 0; idx < len(req.Messages); {
		msg := req.Messages[idx]
		switch msg.Role {
		case RoleSystem:
			if trimmed := strings.TrimSpace(msg.ContentText()); trimmed != "" {
				systemParts = append(systemParts, trimmed)
			}
			idx++
		case RoleUser:
			raw, _ := json.Marshal(anthropicUserMessage{
				Role:    "user",
				Content: msg.ContentText(),
			})
			wireMessages = append(wireMessages, raw)
			idx++
		case RoleAssistant:
			var blocks []json.RawMessage
			if reasoning := msg.ReasoningText(); reasoning != "" {
				b, _ := json.Marshal(anthropicThinkingBlock{
					Type:     "thinking",
					Thinking: reasoning,
				})
				blocks = append(blocks, b)
			}
			if text := msg.ContentText(); text != "" {
				b, _ := json.Marshal(anthropicTextBlock{
					Type: "text",
					Text: text,
				})
				blocks = append(blocks, b)
			}
			for _, call := range msg.ToolCalls {
				input := normalizeJSONObject(call.Arguments)
				b, _ := json.Marshal(anthropicToolUseBlock{
					Type:  "tool_use",
					ID:    call.ID,
					Name:  call.Name,
					Input: input,
				})
				blocks = append(blocks, b)
			}
			if len(blocks) == 0 {
				b, _ := json.Marshal(anthropicTextBlock{Type: "text", Text: ""})
				blocks = append(blocks, b)
			}
			raw, _ := json.Marshal(anthropicBlocksMessage{
				Role:    "assistant",
				Content: blocks,
			})
			wireMessages = append(wireMessages, raw)
			idx++
		case RoleTool:
			var results []json.RawMessage
			for idx < len(req.Messages) && req.Messages[idx].Role == RoleTool {
				toolMsg := req.Messages[idx]
				toolUseID := ""
				if toolMsg.ToolCallID != nil {
					toolUseID = *toolMsg.ToolCallID
				}
				b, _ := json.Marshal(anthropicToolResultBlock{
					Type:      "tool_result",
					ToolUseID: toolUseID,
					Content:   toolMsg.ContentText(),
				})
				results = append(results, b)
				idx++
			}
			raw, _ := json.Marshal(anthropicBlocksMessage{
				Role:    "user",
				Content: results,
			})
			wireMessages = append(wireMessages, raw)
		default:
			idx++
		}
	}

	if wireMessages == nil {
		wireMessages = []json.RawMessage{}
	}

	maxTokens := anthropicDefaultMax
	if req.MaxTokens != nil {
		maxTokens = *req.MaxTokens
	}

	wire := anthropicRequestWire{
		Model:     req.Model,
		Messages:  wireMessages,
		MaxTokens: maxTokens,
		Stream:    true,
	}
	if len(systemParts) > 0 {
		wire.System = strings.Join(systemParts, "\n\n")
	}
	if len(req.Tools) > 0 {
		wire.Tools = make([]anthropicToolSpec, len(req.Tools))
		for i, t := range req.Tools {
			schema := t.Parameters
			if len(schema) == 0 {
				schema = json.RawMessage(`{}`)
			}
			wire.Tools[i] = anthropicToolSpec{
				Name:        t.Name,
				Description: t.Description,
				InputSchema: schema,
			}
		}
	}
	if req.Effort != nil {
		wire.Thinking = &anthropicThinkingConfig{
			Type:         "enabled",
			BudgetTokens: anthropicThinkBudget,
		}
	} else if req.Temperature != nil {
		wire.Temperature = req.Temperature
	}

	raw, _ := json.Marshal(wire)
	return raw
}

func normalizeJSONObject(raw string) json.RawMessage {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(trimmed)
}

type anthropicSseFold struct {
	text          strings.Builder
	reasoning     strings.Builder
	calls         []ToolCall
	blockToCall   map[int]int
	initialInputs map[int]string
	finishReason  *FinishReason
	usage         Usage
}

func newAnthropicSseFold() *anthropicSseFold {
	return &anthropicSseFold{
		blockToCall:   make(map[int]int),
		initialInputs: make(map[int]string),
	}
}

type anthropicUsageWire struct {
	InputTokens              uint64  `json:"input_tokens"`
	OutputTokens             *uint64 `json:"output_tokens"`
	CacheReadInputTokens     uint64  `json:"cache_read_input_tokens"`
	CacheCreationInputTokens uint64  `json:"cache_creation_input_tokens"`
}

type anthropicContentBlockWire struct {
	Type     string          `json:"type"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
	Thinking string          `json:"thinking"`
	Text     string          `json:"text"`
}

type anthropicDeltaWire struct {
	Type        string  `json:"type"`
	Text        string  `json:"text"`
	Thinking    string  `json:"thinking"`
	PartialJSON string  `json:"partial_json"`
	StopReason  *string `json:"stop_reason"`
}

type anthropicEventEnvelope struct {
	Type  string `json:"type"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Index        int                        `json:"index"`
	Message      json.RawMessage            `json:"message"`
	ContentBlock *anthropicContentBlockWire `json:"content_block"`
	Delta        *anthropicDeltaWire        `json:"delta"`
	Usage        *anthropicUsageWire        `json:"usage"`
}

type anthropicMessageStartPayload struct {
	Usage *anthropicUsageWire `json:"usage"`
}

func (f *anthropicSseFold) pushEvent(ev SseEvent, on func(Delta)) (bool, error) {
	data := strings.TrimSpace(ev.Data)
	if data == "" {
		return ev.Event == "message_stop", nil
	}
	var chunk anthropicEventEnvelope
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return false, nil
	}

	eventType := chunk.Type
	if eventType == "" {
		eventType = ev.Event
	}

	switch eventType {
	case "error":
		return false, NewModelError(anthropicStreamErrorMessage(chunk))
	case "message_start":
		applyAnthropicMessageStart(f, chunk.Message)
	case "content_block_start":
		applyAnthropicBlockStart(f, chunk.Index, chunk.ContentBlock, on)
	case "content_block_delta":
		applyAnthropicBlockDelta(f, chunk.Index, chunk.Delta, on)
	case "message_delta":
		applyAnthropicMessageDelta(f, chunk)
	case "message_stop":
		return true, nil
	}

	return false, nil
}

func anthropicStreamErrorMessage(chunk anthropicEventEnvelope) string {
	if chunk.Error != nil && chunk.Error.Message != "" {
		return chunk.Error.Message
	}
	if len(chunk.Message) > 0 {
		var strMsg string
		if err := json.Unmarshal(chunk.Message, &strMsg); err == nil && strMsg != "" {
			return strMsg
		}
	}
	return "anthropic stream error"
}

func applyAnthropicMessageStart(f *anthropicSseFold, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var payload anthropicMessageStartPayload
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Usage == nil {
		return
	}
	u := payload.Usage
	f.usage.CacheRead = u.CacheReadInputTokens
	f.usage.Input = u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	if u.OutputTokens != nil {
		f.usage.Output = *u.OutputTokens
	}
}

func applyAnthropicBlockStart(f *anthropicSseFold, index int, block *anthropicContentBlockWire, on func(Delta)) {
	if block == nil {
		return
	}
	switch block.Type {
	case "tool_use":
		callIdx := len(f.calls)
		if isNonEmptyJSONObject(block.Input) {
			f.initialInputs[callIdx] = strings.TrimSpace(string(block.Input))
		}
		f.calls = append(f.calls, ToolCall{ID: block.ID, Name: block.Name})
		f.blockToCall[index] = callIdx
	case "thinking":
		emitAnthropicReasoning(f, block.Thinking, on)
	case "text":
		emitAnthropicText(f, block.Text, on)
	}
}

func applyAnthropicBlockDelta(f *anthropicSseFold, index int, d *anthropicDeltaWire, on func(Delta)) {
	if d == nil {
		return
	}
	switch d.Type {
	case "text_delta":
		emitAnthropicText(f, d.Text, on)
	case "thinking_delta":
		emitAnthropicReasoning(f, d.Thinking, on)
	case "input_json_delta":
		appendAnthropicToolInput(f, index, d.PartialJSON)
	}
}

func emitAnthropicText(f *anthropicSseFold, text string, on func(Delta)) {
	if text == "" {
		return
	}
	f.text.WriteString(text)
	if on != nil {
		on(TextDelta(text))
	}
}

func emitAnthropicReasoning(f *anthropicSseFold, thinking string, on func(Delta)) {
	if thinking == "" {
		return
	}
	f.reasoning.WriteString(thinking)
	if on != nil {
		on(ReasoningDelta(thinking))
	}
}

func appendAnthropicToolInput(f *anthropicSseFold, index int, partial string) {
	if partial == "" {
		return
	}
	if callIdx, ok := f.blockToCall[index]; ok && callIdx >= 0 && callIdx < len(f.calls) {
		f.calls[callIdx].Arguments += partial
		return
	}
	if len(f.calls) > 0 {
		f.calls[len(f.calls)-1].Arguments += partial
	}
}

func applyAnthropicMessageDelta(f *anthropicSseFold, chunk anthropicEventEnvelope) {
	if chunk.Delta != nil && chunk.Delta.StopReason != nil && *chunk.Delta.StopReason != "" {
		reason := mapAnthropicStopReason(*chunk.Delta.StopReason)
		f.finishReason = &reason
	}
	if chunk.Usage != nil && chunk.Usage.OutputTokens != nil {
		f.usage.Output = *chunk.Usage.OutputTokens
	}
}

func mapAnthropicStopReason(raw string) FinishReason {
	switch raw {
	case "end_turn", "stop_sequence":
		return StopReason()
	case "tool_use":
		return ToolCallsReason()
	case "max_tokens":
		return LengthReason()
	default:
		return OtherReason(raw)
	}
}

func isNonEmptyJSONObject(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return false
	}
	inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	return inner != ""
}

func (f *anthropicSseFold) finish() *Completion {
	for idx := range f.calls {
		if f.calls[idx].ID == "" {
			f.calls[idx].ID = fmt.Sprintf("toolu_%d", idx)
		}
		if f.calls[idx].Arguments == "" {
			if initial, ok := f.initialInputs[idx]; ok {
				f.calls[idx].Arguments = initial
			} else {
				f.calls[idx].Arguments = "{}"
			}
		}
	}
	var finish FinishReason
	if f.finishReason != nil {
		finish = *f.finishReason
	} else if len(f.calls) == 0 {
		finish = StopReason()
	} else {
		finish = ToolCallsReason()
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

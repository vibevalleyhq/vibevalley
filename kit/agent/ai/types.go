package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// Role identifies the speaker of a chat message.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ToolCall represents a function/tool invocation produced by a model.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ContentPart represents a structured content segment for multimodal messages.
type ContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Data     string `json:"data,omitempty"`
	URL      string `json:"url,omitempty"`
}

// Message is one turn in a chat transcript.
type Message struct {
	Role       Role          `json:"role"`
	Content    *string       `json:"content"`
	Reasoning  *string       `json:"reasoning,omitempty"`
	ToolCalls  []ToolCall    `json:"tool_calls,omitempty"`
	ToolCallID *string       `json:"tool_call_id,omitempty"`
	Parts      []ContentPart `json:"parts,omitempty"`
}

// StringPtr returns a pointer to s.
func StringPtr(s string) *string {
	return &s
}

// SystemMessage constructs a system-role message.
func SystemMessage(text string) Message {
	return Message{
		Role:    RoleSystem,
		Content: StringPtr(text),
	}
}

// UserMessage constructs a user-role message.
func UserMessage(text string) Message {
	return Message{
		Role:    RoleUser,
		Content: StringPtr(text),
	}
}

// AssistantMessage constructs an assistant-role message.
func AssistantMessage(text string) Message {
	return Message{
		Role:    RoleAssistant,
		Content: StringPtr(text),
	}
}

// ToolMessage constructs a tool-result message linked to toolCallID.
func ToolMessage(id, text string) Message {
	return Message{
		Role:       RoleTool,
		Content:    StringPtr(text),
		ToolCallID: StringPtr(id),
	}
}

// ContentText returns the dereferenced Content string or "".
func (m Message) ContentText() string {
	if m.Content == nil {
		return ""
	}
	return *m.Content
}

// ReasoningText returns the dereferenced Reasoning string or "".
func (m Message) ReasoningText() string {
	if m.Reasoning == nil {
		return ""
	}
	return *m.Reasoning
}

// Clone returns a deep copy of the message.
func (m Message) Clone() Message {
	out := Message{
		Role: m.Role,
	}
	if m.Content != nil {
		out.Content = StringPtr(*m.Content)
	}
	if m.Reasoning != nil {
		out.Reasoning = StringPtr(*m.Reasoning)
	}
	if m.ToolCallID != nil {
		out.ToolCallID = StringPtr(*m.ToolCallID)
	}
	if len(m.ToolCalls) > 0 {
		out.ToolCalls = slices.Clone(m.ToolCalls)
	}
	if len(m.Parts) > 0 {
		out.Parts = slices.Clone(m.Parts)
	}
	return out
}

type wireToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type wireToolCall struct {
	ID       string               `json:"id"`
	Type     string               `json:"type"`
	Function wireToolCallFunction `json:"function"`
}

type wireAssistantToolCallMessage struct {
	Role             Role           `json:"role"`
	Content          *string        `json:"content"`
	ReasoningContent *string        `json:"reasoning_content,omitempty"`
	ToolCalls        []wireToolCall `json:"tool_calls"`
	ToolCallID       *string        `json:"tool_call_id,omitempty"`
}

type wireStandardMessage struct {
	Role       Role    `json:"role"`
	Content    string  `json:"content"`
	ToolCallID *string `json:"tool_call_id,omitempty"`
}

// ToWire encodes the message into the OpenAI-compatible wire JSON object.
// For assistant messages with tool_calls, empty/nil content is explicitly encoded as null
// and reasoning is emitted under "reasoning_content" so DeepSeek accepts subsequent turns.
func (m Message) ToWire() json.RawMessage {
	if m.Role == RoleAssistant && len(m.ToolCalls) > 0 {
		var content *string
		if m.Content != nil && *m.Content != "" {
			content = m.Content
		}
		calls := make([]wireToolCall, len(m.ToolCalls))
		for i, c := range m.ToolCalls {
			calls[i] = wireToolCall{
				ID:   c.ID,
				Type: "function",
				Function: wireToolCallFunction{
					Name:      c.Name,
					Arguments: c.Arguments,
				},
			}
		}
		wire := wireAssistantToolCallMessage{
			Role:             m.Role,
			Content:          content,
			ReasoningContent: m.Reasoning,
			ToolCalls:        calls,
			ToolCallID:       m.ToolCallID,
		}
		raw, _ := json.Marshal(wire)
		return raw
	}
	wire := wireStandardMessage{
		Role:       m.Role,
		Content:    m.ContentText(),
		ToolCallID: m.ToolCallID,
	}
	raw, _ := json.Marshal(wire)
	return raw
}

// Usage tracks token consumption for a completion. Input includes cached prompt tokens.
type Usage struct {
	Input     uint64 `json:"input"`
	Output    uint64 `json:"output"`
	CacheRead uint64 `json:"cache_read"`
}

// Add accumulates token counts from other into u.
func (u *Usage) Add(other Usage) {
	u.Input += other.Input
	u.Output += other.Output
	u.CacheRead += other.CacheRead
}

// ToolSpec declares a tool callable by the model.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ResponseFormat controls structured output formatting on compatible providers.
type ResponseFormat string

const (
	ResponseFormatText       ResponseFormat = "text"
	ResponseFormatJsonObject ResponseFormat = "json_object"
)

type wireResponseFormat struct {
	Type string `json:"type"`
}

// ToWire returns the OpenAI wire object for the response format.
func (f ResponseFormat) ToWire() json.RawMessage {
	t := "text"
	if f == ResponseFormatJsonObject {
		t = "json_object"
	}
	raw, _ := json.Marshal(wireResponseFormat{Type: t})
	return raw
}

// ChatRequest configures a single streaming completion request.
type ChatRequest struct {
	Model          string          `json:"model"`
	Messages       []Message       `json:"messages"`
	Tools          []ToolSpec      `json:"tools,omitempty"`
	Effort         *string         `json:"effort,omitempty"`
	ResponseFormat *ResponseFormat `json:"response_format,omitempty"`
	MaxTokens      *uint32         `json:"max_tokens,omitempty"`
	Temperature    *float32        `json:"temperature,omitempty"`
	WebSearch      bool            `json:"web_search,omitempty"`
}

// Clone returns a deep copy of the request so providers can safely mutate working copies.
func (r *ChatRequest) Clone() ChatRequest {
	if r == nil {
		return ChatRequest{}
	}
	out := ChatRequest{
		Model:     r.Model,
		WebSearch: r.WebSearch,
	}
	if len(r.Messages) > 0 {
		out.Messages = make([]Message, len(r.Messages))
		for i, m := range r.Messages {
			out.Messages[i] = m.Clone()
		}
	}
	if len(r.Tools) > 0 {
		out.Tools = make([]ToolSpec, len(r.Tools))
		for i, t := range r.Tools {
			out.Tools[i] = ToolSpec{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  slices.Clone(t.Parameters),
			}
		}
	}
	if r.Effort != nil {
		out.Effort = StringPtr(*r.Effort)
	}
	if r.ResponseFormat != nil {
		rf := *r.ResponseFormat
		out.ResponseFormat = &rf
	}
	if r.MaxTokens != nil {
		mt := *r.MaxTokens
		out.MaxTokens = &mt
	}
	if r.Temperature != nil {
		temp := *r.Temperature
		out.Temperature = &temp
	}
	return out
}

// DeltaKind distinguishes visible output text from reasoning/thinking tokens.
type DeltaKind int

const (
	DeltaText DeltaKind = iota
	DeltaReasoning
)

// Delta is one incremental chunk emitted while streaming a completion.
type Delta struct {
	Kind DeltaKind
	Text string
}

// TextDelta constructs a visible text delta.
func TextDelta(s string) Delta {
	return Delta{Kind: DeltaText, Text: s}
}

// ReasoningDelta constructs a reasoning/thinking delta.
func ReasoningDelta(s string) Delta {
	return Delta{Kind: DeltaReasoning, Text: s}
}

// FinishReasonKind classifies why a model stopped generating tokens.
type FinishReasonKind int

const (
	FinishStop FinishReasonKind = iota
	FinishToolCalls
	FinishLength
	FinishOther
)

// FinishReason records the terminal reason for a completion.
type FinishReason struct {
	Kind  FinishReasonKind
	Other string
}

// StopReason returns FinishReason{Kind: FinishStop}.
func StopReason() FinishReason { return FinishReason{Kind: FinishStop} }

// ToolCallsReason returns FinishReason{Kind: FinishToolCalls}.
func ToolCallsReason() FinishReason { return FinishReason{Kind: FinishToolCalls} }

// LengthReason returns FinishReason{Kind: FinishLength}.
func LengthReason() FinishReason { return FinishReason{Kind: FinishLength} }

// OtherReason returns FinishReason{Kind: FinishOther, Other: reason}.
func OtherReason(reason string) FinishReason { return FinishReason{Kind: FinishOther, Other: reason} }

// String returns a readable representation of the finish reason.
func (f FinishReason) String() string {
	switch f.Kind {
	case FinishStop:
		return "Stop"
	case FinishToolCalls:
		return "ToolCalls"
	case FinishLength:
		return "Length"
	case FinishOther:
		return f.Other
	default:
		return "Stop"
	}
}

type finishReasonOtherWire struct {
	Other string `json:"Other"`
}

// MarshalJSON encodes FinishReason in Rust-serde-compatible format ("Stop", "ToolCalls", "Length", or {"Other": "..."}).
func (f FinishReason) MarshalJSON() ([]byte, error) {
	switch f.Kind {
	case FinishStop:
		return json.Marshal("Stop")
	case FinishToolCalls:
		return json.Marshal("ToolCalls")
	case FinishLength:
		return json.Marshal("Length")
	case FinishOther:
		return json.Marshal(finishReasonOtherWire{Other: f.Other})
	default:
		return json.Marshal("Stop")
	}
}

// UnmarshalJSON decodes FinishReason from either Rust-serde format or lowercase wire strings.
func (f *FinishReason) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		switch s {
		case "Stop", "stop":
			*f = StopReason()
		case "ToolCalls", "tool_calls":
			*f = ToolCallsReason()
		case "Length", "length":
			*f = LengthReason()
		default:
			*f = OtherReason(s)
		}
		return nil
	}
	var obj finishReasonOtherWire
	if err := json.Unmarshal(data, &obj); err == nil {
		*f = OtherReason(obj.Other)
		return nil
	}
	return fmt.Errorf("invalid FinishReason JSON: %s", string(data))
}

// Completion is the assembled result of a streaming completion call.
type Completion struct {
	Message Message      `json:"message"`
	Finish  FinishReason `json:"finish"`
	Usage   Usage        `json:"usage"`
}

// ModelClient streams one completion; on sees text and reasoning deltas as they arrive.
type ModelClient interface {
	Complete(ctx context.Context, req *ChatRequest, on func(Delta)) (*Completion, error)
}

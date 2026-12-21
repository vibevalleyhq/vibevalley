package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// PromptSection is a keyed system prompt block contributed by an extension or resource.
type PromptSection struct {
	Key     string `json:"key"`
	Content string `json:"content"`
}

// NewPromptSection creates a PromptSection.
func NewPromptSection(key, content string) PromptSection {
	return PromptSection{Key: key, Content: content}
}

// Transcript is a loaded snapshot of visible durable entries for a conversation.
type Transcript struct {
	ConversationID   string
	ProviderAffinity string
	Entries          []durable.Entry
	PrefixHash       string
}

// LoadTranscript loads a conversation and its visible entries from store.
func LoadTranscript(ctx context.Context, store *durable.Store, conv string) (*Transcript, error) {
	var c durable.Conversation
	var entries []durable.Entry
	if err := store.Read(ctx, func(r *durable.Read) error {
		var err error
		c, err = r.Conversation(conv)
		if err != nil {
			return err
		}
		entries, err = r.VisibleEntries(conv)
		return err
	}); err != nil {
		return nil, err
	}
	return &Transcript{
		ConversationID:   conv,
		ProviderAffinity: c.ProviderAffinity,
		Entries:          entries,
	}, nil
}

type textEntryPayload struct {
	Text  string `json:"text"`
	Delta bool   `json:"delta"`
}

type compactionSummaryPayload struct {
	Summary string `json:"summary"`
}

type assistantToolCallWire struct {
	ID           string          `json:"id"`
	ToolName     string          `json:"toolName"`
	ArgsJSON     json.RawMessage `json:"argsJson"`
	RawArguments *string         `json:"rawArguments,omitempty"`
}

type assistantEntryWire struct {
	Text           *string                 `json:"text"`
	Reasoning      *string                 `json:"reasoning,omitempty"`
	ToolCalls      []assistantToolCallWire `json:"toolCalls"`
	GenerationTask *string                 `json:"generationTask,omitempty"`
}

type toolResultEntryWire struct {
	ToolCallID        string          `json:"toolCallId"`
	ToolName          string          `json:"toolName"`
	Ok                *bool           `json:"ok"`
	Output            json.RawMessage `json:"output"`
	Error             string          `json:"error"`
	ClientOverridable *bool           `json:"clientOverridable,omitempty"`
}

func extractTextPayload(raw json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, false
	}
	var obj textEntryPayload
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.Text, obj.Delta
	}
	return "", false
}

// AgentMessages converts raw durable entries into structured AgentMessages.
func (t *Transcript) AgentMessages() []AgentMessage {
	if t == nil {
		return nil
	}
	out := make([]AgentMessage, 0, len(t.Entries))
	for _, e := range t.Entries {
		seq := e.Seq
		var msg AgentMessage
		switch e.Kind {
		case "pi.system":
			text, isDelta := extractTextPayload(e.Payload)
			msg = NewAgentMessage("pi.system", ai.SystemMessage(text))
			msg.IsDeltaSystem = isDelta

		case "pi.user":
			text, _ := extractTextPayload(e.Payload)
			msg = NewAgentMessage("pi.user", ai.UserMessage(text))

		case "pi.compaction":
			var p compactionSummaryPayload
			_ = json.Unmarshal(e.Payload, &p)
			msg = NewAgentMessage(
				"pi.compaction",
				ai.UserMessage("Summary of the conversation before this point:\n\n"+p.Summary),
			)

		case "pi.assistant":
			var p assistantEntryWire
			_ = json.Unmarshal(e.Payload, &p)
			calls := make([]ai.ToolCall, 0, len(p.ToolCalls))
			for _, c := range p.ToolCalls {
				if c.ID == "" || c.ToolName == "" {
					continue
				}
				var args string
				if c.RawArguments != nil {
					args = *c.RawArguments
				} else if len(c.ArgsJSON) > 0 {
					args = string(c.ArgsJSON)
				} else {
					args = "null"
				}
				calls = append(calls, ai.ToolCall{
					ID:        c.ID,
					Name:      c.ToolName,
					Arguments: args,
				})
			}
			content := p.Text
			if len(calls) > 0 && content != nil && *content == "" {
				content = nil
			}
			msg = NewAgentMessage("pi.assistant", ai.Message{
				Role:      ai.RoleAssistant,
				Content:   content,
				Reasoning: p.Reasoning,
				ToolCalls: calls,
			})
			msg.GenerationTask = p.GenerationTask

		case "pi.tool_result":
			var p toolResultEntryWire
			if err := json.Unmarshal(e.Payload, &p); err != nil || p.ToolCallID == "" {
				continue
			}
			var body string
			if p.Ok != nil && !*p.Ok {
				body = "ERROR: " + p.Error
			} else {
				var strOut string
				if err := json.Unmarshal(p.Output, &strOut); err == nil {
					body = strOut
				} else if len(p.Output) > 0 {
					body = string(p.Output)
				}
			}
			msg = NewAgentMessage("pi.tool_result", ai.ToolMessage(p.ToolCallID, body))

		default:
			continue
		}
		msg.Seq = &seq
		out = append(out, msg)
	}
	return out
}

// Messages converts the transcript directly into LLM wire messages.
func (t *Transcript) Messages() []ai.Message {
	return ConvertToLLM(t.AgentMessages())
}

type systemDeltaEntryPayload struct {
	Text  string        `json:"text"`
	Delta bool          `json:"delta"`
	Tools []ai.ToolSpec `json:"tools"`
}

// SystemDelta appends a pi.system delta entry to conversation.
func SystemDelta(ctx context.Context, store *durable.Store, conversation, text string, tools []ai.ToolSpec) (durable.Entry, error) {
	if tools == nil {
		tools = []ai.ToolSpec{}
	}
	raw, err := json.Marshal(systemDeltaEntryPayload{
		Text:  text,
		Delta: true,
		Tools: tools,
	})
	if err != nil {
		return durable.Entry{}, durable.WrapError(durable.ErrJSON, "marshal system delta", err)
	}
	var entry durable.Entry
	err = store.Write(ctx, func(tx *durable.Tx) error {
		var e error
		entry, e = tx.AppendEntry(conversation, "pi.system", raw)
		return e
	})
	return entry, err
}

// ModelPayload encodes an assistant ai.Message into a durable pi.assistant entry payload.
func ModelPayload(message *ai.Message, generationTask string) (json.RawMessage, error) {
	calls := make([]assistantToolCallWire, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		var argsJSON json.RawMessage
		if json.Valid([]byte(call.Arguments)) {
			argsJSON = json.RawMessage(call.Arguments)
		} else {
			b, _ := json.Marshal(call.Arguments)
			argsJSON = b
		}
		rawArgs := call.Arguments
		calls = append(calls, assistantToolCallWire{
			ID:           call.ID,
			ToolName:     call.Name,
			ArgsJSON:     argsJSON,
			RawArguments: &rawArgs,
		})
	}
	var genTask *string
	if generationTask != "" {
		g := generationTask
		genTask = &g
	}
	wire := assistantEntryWire{
		Text:           message.Content,
		Reasoning:      message.Reasoning,
		ToolCalls:      calls,
		GenerationTask: genTask,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, durable.WrapError(durable.ErrJSON, "marshal assistant entry", err)
	}
	return raw, nil
}

// TransformContext runs extension on_context hooks over messages.
func TransformContext(ctx context.Context, messages []AgentMessage, extensions *ExtensionRunner, hctx *DurableHookCtx) ([]AgentMessage, error) {
	if extensions == nil {
		return messages, nil
	}
	if err := extensions.RunContext(ctx, hctx, &messages); err != nil {
		return nil, err
	}
	return messages, nil
}

// ConvertToLLM converts transcript messages into LLM wire messages:
// preserves chronological position of pi.system deltas (protecting prefix cache),
// preserves reasoning_content on assistant tool calls,
// sets Content to nil when assistant has tool_calls and empty text,
// and enforces strict tool_call_id pairing before any subsequent non-tool message.
func ConvertToLLM(messages []AgentMessage) []ai.Message {
	out := make([]ai.Message, 0, len(messages))
	var pendingCallIDs []string
	var tailDeltas []ai.Message

	flushMissingTools := func() {
		for _, missingID := range pendingCallIDs {
			out = append(out, ai.ToolMessage(missingID, "ERROR: missing tool result"))
		}
		pendingCallIDs = pendingCallIDs[:0]
	}

	flushTailDeltas := func() {
		out = append(out, tailDeltas...)
		tailDeltas = tailDeltas[:0]
	}

	for _, entry := range messages {
		msg := entry.Message.Clone()
		switch msg.Role {
		case ai.RoleSystem:
			if len(pendingCallIDs) > 0 {
				tailDeltas = append(tailDeltas, msg)
				continue
			}
			out = append(out, msg)

		case ai.RoleAssistant:
			flushMissingTools()
			flushTailDeltas()
			if len(msg.ToolCalls) > 0 {
				if msg.Content != nil && *msg.Content == "" {
					msg.Content = nil
				}
				for _, c := range msg.ToolCalls {
					pendingCallIDs = append(pendingCallIDs, c.ID)
				}
			}
			out = append(out, msg)

		case ai.RoleTool:
			if msg.ToolCallID == nil {
				continue
			}
			callID := *msg.ToolCallID
			pos := -1
			for i, id := range pendingCallIDs {
				if id == callID {
					pos = i
					break
				}
			}
			if pos >= 0 {
				pendingCallIDs = append(pendingCallIDs[:pos], pendingCallIDs[pos+1:]...)
				out = append(out, msg)
				if len(pendingCallIDs) == 0 {
					flushTailDeltas()
				}
			}

		case ai.RoleUser:
			flushMissingTools()
			flushTailDeltas()
			out = append(out, msg)

		default:
			_ = fmt.Sprintf("unknown role %s", msg.Role)
		}
	}

	flushMissingTools()
	flushTailDeltas()
	return out
}

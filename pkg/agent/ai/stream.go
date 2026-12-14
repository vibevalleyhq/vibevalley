package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

// CancelToken wraps a context.Context for Rust-parity cooperative cancellation.
type CancelToken struct {
	ctx context.Context
}

// NeverCancel returns a CancelToken backed by context.Background().
func NeverCancel() CancelToken {
	return CancelToken{ctx: context.Background()}
}

// CancelTokenFromContext wraps ctx in a CancelToken.
func CancelTokenFromContext(ctx context.Context) CancelToken {
	if ctx == nil {
		return NeverCancel()
	}
	return CancelToken{ctx: ctx}
}

// Context returns the underlying context (never nil).
func (t CancelToken) Context() context.Context {
	if t.ctx == nil {
		return context.Background()
	}
	return t.ctx
}

// IsCancelled reports whether the underlying context has been cancelled.
func (t CancelToken) IsCancelled() bool {
	if t.ctx == nil {
		return false
	}
	return t.ctx.Err() != nil
}

// Done returns the underlying context's Done channel.
func (t CancelToken) Done() <-chan struct{} {
	return t.Context().Done()
}

// CancelHandle owns a cancellable context that can be cancelled and reset cleanly.
type CancelHandle struct {
	mu     sync.Mutex
	parent context.Context
	ctx    context.Context
	cancel context.CancelFunc
}

// NewCancelHandle creates a new CancelHandle backed by context.Background().
func NewCancelHandle() *CancelHandle {
	return NewCancelHandleWithParent(context.Background())
}

// NewCancelHandleWithParent creates a CancelHandle derived from parent.
func NewCancelHandleWithParent(parent context.Context) *CancelHandle {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &CancelHandle{
		parent: parent,
		ctx:    ctx,
		cancel: cancel,
	}
}

// Token returns a CancelToken observing the handle's current generation.
func (h *CancelHandle) Token() CancelToken {
	h.mu.Lock()
	defer h.mu.Unlock()
	return CancelToken{ctx: h.ctx}
}

// Context returns the current cancellable context.
func (h *CancelHandle) Context() context.Context {
	return h.Token().Context()
}

// Cancel cancels the current token immediately.
func (h *CancelHandle) Cancel() {
	h.mu.Lock()
	cancel := h.cancel
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Reset replaces a cancelled token with a fresh uncancelled one.
func (h *CancelHandle) Reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx.Err() != nil {
		h.ctx, h.cancel = context.WithCancel(h.parent)
	}
}

// SseEvent represents one decoded Server-Sent Events frame.
type SseEvent struct {
	Event string
	Data  string
	ID    string
	Retry *uint64
}

func fromNetSSE(ev kitnet.SSEEvent) SseEvent {
	out := SseEvent{Event: ev.Event, Data: ev.Data, ID: ev.ID}
	if ev.Retry != 0 {
		r := ev.Retry
		out.Retry = &r
	}
	return out
}

// SseDecoder wraps pkg/net.SSEDecoder for stateful, UTF-8 chunk-split-safe SSE decoding.
type SseDecoder struct {
	dec *kitnet.SSEDecoder
}

func NewSseDecoder() *SseDecoder { return &SseDecoder{dec: kitnet.NewSSEDecoder()} }

func NewSseDecoderWithMaxLineBytes(maxLineBytes int) *SseDecoder {
	return &SseDecoder{dec: kitnet.NewSSEDecoderWithLimit(maxLineBytes)}
}

func (d *SseDecoder) PushLinesFromChunk(chunk []byte) ([]string, error) {
	return d.dec.PushLinesFromChunk(chunk)
}
func (d *SseDecoder) FinishLines() (string, bool, error) { return d.dec.FinishLines() }
func (d *SseDecoder) PushLine(rawLine string) (SseEvent, bool) {
	ev, ok := d.dec.PushLine(rawLine)
	if !ok {
		return SseEvent{}, false
	}
	return fromNetSSE(ev), true
}

func (d *SseDecoder) PushChunk(chunk []byte) ([]SseEvent, error) {
	raw, err := d.dec.PushChunk(chunk)
	if err != nil {
		return nil, err
	}
	out := make([]SseEvent, len(raw))
	for i, ev := range raw {
		out[i] = fromNetSSE(ev)
	}
	return out, nil
}

func (d *SseDecoder) Finish() ([]SseEvent, error) {
	raw, err := d.dec.Finish()
	if err != nil {
		return nil, err
	}
	out := make([]SseEvent, len(raw))
	for i, ev := range raw {
		out[i] = fromNetSSE(ev)
	}
	return out, nil
}

// DriveSSEEvents reads raw bytes from r, decodes SSE frames via pkg/net, and invokes onEvent.
func DriveSSEEvents(ctx context.Context, r io.Reader, onEvent func(SseEvent) (done bool, err error)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	err := kitnet.ReadSSEStream(ctx, r, func(ev kitnet.SSEEvent) (bool, error) {
		return onEvent(fromNetSSE(ev))
	})
	if err == nil {
		return nil
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return NewCancelledError()
	}
	if _, ok := errors.AsType[*BrainError](err); ok {
		return err
	}
	return NewNetworkErrorCause(err.Error(), err)
}

// SseFold folds OpenAI-style chat completion SSE events into a single Completion.
type SseFold struct {
	text      strings.Builder
	reasoning strings.Builder
	calls     []ToolCall
	finish    *FinishReason
	usage     Usage
}

// NewSseFold constructs a fresh OpenAI-style SSE accumulator.
func NewSseFold() *SseFold {
	return &SseFold{}
}

type sseChunkWire struct {
	Error   *sseErrorWire   `json:"error"`
	Usage   *sseUsageWire   `json:"usage"`
	Choices []sseChoiceWire `json:"choices"`
}

type sseErrorWire struct {
	Message string `json:"message"`
}

type ssePromptTokensDetailsWire struct {
	CachedTokens *uint64 `json:"cached_tokens"`
}

type sseUsageWire struct {
	PromptTokens         uint64                      `json:"prompt_tokens"`
	CompletionTokens     uint64                      `json:"completion_tokens"`
	PromptCacheHitTokens *uint64                     `json:"prompt_cache_hit_tokens"`
	PromptTokensDetails  *ssePromptTokensDetailsWire `json:"prompt_tokens_details"`
}

type sseChoiceWire struct {
	Delta        sseDeltaWire  `json:"delta"`
	FinishReason *string       `json:"finish_reason"`
	Usage        *sseUsageWire `json:"usage"`
}

type sseDeltaWire struct {
	Content          string             `json:"content"`
	ReasoningContent string             `json:"reasoning_content"`
	Reasoning        string             `json:"reasoning"`
	ToolCalls        []sseToolCallPiece `json:"tool_calls"`
}

type sseToolCallPiece struct {
	Index    *int                `json:"index"`
	ID       string              `json:"id"`
	Function *sseToolCallFnPiece `json:"function"`
}

type sseToolCallFnPiece struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// PushEvent consumes one SSE event and returns done=true once [DONE] is observed.
func (f *SseFold) PushEvent(ev SseEvent, on func(Delta)) (bool, error) {
	data := strings.TrimSpace(ev.Data)
	if data == "" {
		return false, nil
	}
	if data == "[DONE]" {
		return true, nil
	}
	var chunk sseChunkWire
	if err := json.Unmarshal([]byte(data), &chunk); err == nil {
		return f.pushChunk(&chunk, on)
	}
	if strings.ContainsRune(data, '\n') {
		for rawPart := range strings.SplitSeq(data, "\n") {
			part := strings.TrimSpace(rawPart)
			if part == "" {
				continue
			}
			if part == "[DONE]" {
				return true, nil
			}
			var sub sseChunkWire
			if err := json.Unmarshal([]byte(part), &sub); err == nil {
				done, err := f.pushChunk(&sub, on)
				if err != nil {
					return false, err
				}
				if done {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func (f *SseFold) applyUsage(u *sseUsageWire) {
	if u == nil {
		return
	}
	var cacheRead uint64
	if u.PromptCacheHitTokens != nil {
		cacheRead = *u.PromptCacheHitTokens
	} else if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens != nil {
		cacheRead = *u.PromptTokensDetails.CachedTokens
	}
	f.usage = Usage{
		Input:     u.PromptTokens,
		Output:    u.CompletionTokens,
		CacheRead: cacheRead,
	}
}

func (f *SseFold) pushChunk(chunk *sseChunkWire, on func(Delta)) (bool, error) {
	if chunk.Error != nil {
		msg := chunk.Error.Message
		if msg == "" {
			msg = "error"
		}
		return false, NewModelError(msg)
	}
	if chunk.Usage != nil {
		f.applyUsage(chunk.Usage)
	}
	if len(chunk.Choices) == 0 {
		return false, nil
	}
	choice := &chunk.Choices[0]
	if choice.Usage != nil {
		f.applyUsage(choice.Usage)
	}

	reasoning := choice.Delta.ReasoningContent
	if reasoning == "" {
		reasoning = choice.Delta.Reasoning
	}
	if reasoning != "" {
		f.reasoning.WriteString(reasoning)
		if on != nil {
			on(ReasoningDelta(reasoning))
		}
	}
	if choice.Delta.Content != "" {
		f.text.WriteString(choice.Delta.Content)
		if on != nil {
			on(TextDelta(choice.Delta.Content))
		}
	}
	for _, piece := range choice.Delta.ToolCalls {
		idx := len(f.calls)
		if piece.Index != nil && *piece.Index >= 0 {
			idx = *piece.Index
		}
		for len(f.calls) <= idx {
			f.calls = append(f.calls, ToolCall{})
		}
		call := &f.calls[idx]
		if piece.ID != "" {
			call.ID = piece.ID
		}
		if piece.Function != nil {
			call.Name += piece.Function.Name
			call.Arguments += piece.Function.Arguments
		}
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		var reason FinishReason
		switch *choice.FinishReason {
		case "stop":
			reason = StopReason()
		case "tool_calls":
			reason = ToolCallsReason()
		case "length":
			reason = LengthReason()
		default:
			reason = OtherReason(*choice.FinishReason)
		}
		f.finish = &reason
	}
	return false, nil
}

// Finish finalizes the folded completion, assigning synthetic IDs to any nameless tool calls.
func (f *SseFold) Finish() *Completion {
	for i := range f.calls {
		if f.calls[i].ID == "" {
			f.calls[i].ID = fmt.Sprintf("call_%d", i)
		}
	}
	var finish FinishReason
	if f.finish != nil {
		finish = *f.finish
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

// FoldStream folds an OpenAI-style SSE byte stream into one Completion, checking ctx between chunks.
func FoldStream(ctx context.Context, r io.Reader, on func(Delta)) (*Completion, error) {
	fold := NewSseFold()
	if err := DriveSSEEvents(ctx, r, func(ev SseEvent) (bool, error) {
		return fold.PushEvent(ev, on)
	}); err != nil {
		return nil, err
	}
	return fold.Finish(), nil
}

// FoldStreamBytes is a convenience wrapper over FoldStream for raw byte slices.
func FoldStreamBytes(ctx context.Context, data []byte, on func(Delta)) (*Completion, error) {
	return FoldStream(ctx, bytes.NewReader(data), on)
}

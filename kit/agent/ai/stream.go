package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	defaultMaxSSELineBytes = 8 * 1024 * 1024
	utf8BOM                = "\uFEFF"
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

// SseDecoder is a stateful, UTF-8 chunk-split-safe Server-Sent Events decoder.
// Incomplete lines are buffered as raw bytes until \n, \r\n, or confirmed \r arrives,
// guaranteeing multi-byte UTF-8 sequences split across TCP chunks are never corrupted.
type SseDecoder struct {
	rawBuf       []byte
	maxLineBytes int
	firstLine    bool
	hasEvent     bool
	eventType    string
	dataLines    []string
	hasID        bool
	lastID       string
	retry        *uint64
}

// NewSseDecoder constructs an SseDecoder with the default 8 MiB line limit.
func NewSseDecoder() *SseDecoder {
	return NewSseDecoderWithMaxLineBytes(defaultMaxSSELineBytes)
}

// NewSseDecoderWithMaxLineBytes constructs an SseDecoder with a custom max line size.
func NewSseDecoderWithMaxLineBytes(maxLineBytes int) *SseDecoder {
	if maxLineBytes < 1 {
		maxLineBytes = 1
	}
	return &SseDecoder{
		maxLineBytes: maxLineBytes,
		firstLine:    true,
	}
}

func (d *SseDecoder) decodeLineBytes(b []byte) (string, error) {
	if len(b) > d.maxLineBytes {
		return "", fmt.Errorf("SSE line exceeds maximum size of %d bytes", d.maxLineBytes)
	}
	var text string
	if utf8.Valid(b) {
		text = string(b)
	} else {
		text = strings.ToValidUTF8(string(b), "\uFFFD")
	}
	if d.firstLine {
		d.firstLine = false
		text = strings.TrimPrefix(text, utf8BOM)
	}
	return text, nil
}

// PushLinesFromChunk appends raw bytes and extracts all complete lines,
// holding back a trailing lone \r until the next byte disambiguates \r\n vs \r.
func (d *SseDecoder) PushLinesFromChunk(chunk []byte) ([]string, error) {
	if len(chunk) == 0 {
		return nil, nil
	}
	d.rawBuf = append(d.rawBuf, chunk...)
	var lines []string
	start := 0
	n := len(d.rawBuf)
	i := 0
	for i < n {
		b := d.rawBuf[i]
		if b == '\n' {
			lineEnd := i
			if i > start && d.rawBuf[i-1] == '\r' {
				lineEnd = i - 1
			}
			line, err := d.decodeLineBytes(d.rawBuf[start:lineEnd])
			if err != nil {
				d.rawBuf = d.rawBuf[:0]
				return nil, err
			}
			lines = append(lines, line)
			start = i + 1
			i++
			continue
		}
		if b == '\r' {
			if i+1 < n {
				line, err := d.decodeLineBytes(d.rawBuf[start:i])
				if err != nil {
					d.rawBuf = d.rawBuf[:0]
					return nil, err
				}
				lines = append(lines, line)
				if d.rawBuf[i+1] == '\n' {
					start = i + 2
					i += 2
				} else {
					start = i + 1
					i++
				}
				continue
			}
			// Trailing \r at end of chunk: wait for next byte.
			break
		}
		if i-start+1 > d.maxLineBytes {
			d.rawBuf = d.rawBuf[:0]
			return nil, fmt.Errorf("SSE line exceeds maximum size of %d bytes", d.maxLineBytes)
		}
		i++
	}
	if start > 0 {
		remaining := copy(d.rawBuf, d.rawBuf[start:])
		d.rawBuf = d.rawBuf[:remaining]
	}
	return lines, nil
}

// FinishLines flushes any trailing unterminated line at stream EOF.
func (d *SseDecoder) FinishLines() (string, bool, error) {
	if len(d.rawBuf) == 0 {
		return "", false, nil
	}
	tail := d.rawBuf
	d.rawBuf = nil
	if len(tail) > 0 && tail[len(tail)-1] == '\r' {
		tail = tail[:len(tail)-1]
	}
	line, err := d.decodeLineBytes(tail)
	if err != nil {
		return "", false, err
	}
	return line, true, nil
}

func (d *SseDecoder) dispatchPending() (SseEvent, bool) {
	if len(d.dataLines) == 0 && !d.hasEvent && !d.hasID && d.retry == nil {
		return SseEvent{}, false
	}
	ev := SseEvent{
		Event: d.eventType,
		Data:  strings.Join(d.dataLines, "\n"),
		ID:    d.lastID,
		Retry: d.retry,
	}
	d.hasEvent = false
	d.eventType = ""
	d.dataLines = d.dataLines[:0]
	d.hasID = false
	d.lastID = ""
	d.retry = nil
	return ev, true
}

// PushLine feeds a single decoded SSE line, returning an event on a blank dispatch line.
func (d *SseDecoder) PushLine(rawLine string) (SseEvent, bool) {
	line := strings.TrimRight(rawLine, "\r\n")
	if d.firstLine {
		d.firstLine = false
		line = strings.TrimPrefix(line, utf8BOM)
	}
	if line == "" {
		return d.dispatchPending()
	}
	if strings.HasPrefix(line, ":") {
		return SseEvent{}, false
	}
	field, rawVal, hasColon := strings.Cut(line, ":")
	if hasColon {
		rawVal = strings.TrimPrefix(rawVal, " ")
	}
	switch field {
	case "event":
		if rawVal != "" {
			d.eventType = rawVal
			d.hasEvent = true
		} else {
			d.eventType = ""
			d.hasEvent = false
		}
	case "data":
		d.dataLines = append(d.dataLines, rawVal)
	case "id":
		if !strings.ContainsRune(rawVal, '\x00') {
			d.lastID = rawVal
			d.hasID = true
		}
	case "retry":
		if rawVal != "" && isAllASCIIDigits(rawVal) {
			if ms, err := strconv.ParseUint(rawVal, 10, 64); err == nil {
				d.retry = &ms
			}
		}
	}
	return SseEvent{}, false
}

func isAllASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// PushChunk feeds raw bytes and returns all complete SSE events decoded so far.
func (d *SseDecoder) PushChunk(chunk []byte) ([]SseEvent, error) {
	lines, err := d.PushLinesFromChunk(chunk)
	if err != nil {
		return nil, err
	}
	var events []SseEvent
	for _, line := range lines {
		if ev, ok := d.PushLine(line); ok {
			events = append(events, ev)
		}
	}
	return events, nil
}

// Finish flushes any trailing line and pending event fields at clean stream EOF.
func (d *SseDecoder) Finish() ([]SseEvent, error) {
	var events []SseEvent
	if tail, ok, err := d.FinishLines(); err != nil {
		return nil, err
	} else if ok {
		if ev, dispatched := d.PushLine(tail); dispatched {
			events = append(events, ev)
		}
	}
	if pending, ok := d.dispatchPending(); ok {
		events = append(events, pending)
	}
	return events, nil
}

// DriveSSEEvents reads raw bytes from r, decodes SSE frames safely across UTF-8 chunk splits,
// checks ctx between reads and events, and invokes onEvent until it returns done=true or EOF.
func DriveSSEEvents(ctx context.Context, r io.Reader, onEvent func(SseEvent) (done bool, err error)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	decoder := NewSseDecoder()
	buf := make([]byte, 4096)

	for {
		if ctx.Err() != nil {
			return NewCancelledError()
		}
		n, readErr := r.Read(buf)
		if n > 0 {
			events, err := decoder.PushChunk(buf[:n])
			if err != nil {
				return NewNetworkErrorCause(err.Error(), err)
			}
			for _, ev := range events {
				if ctx.Err() != nil {
					return NewCancelledError()
				}
				done, err := onEvent(ev)
				if err != nil {
					return err
				}
				if ctx.Err() != nil {
					return NewCancelledError()
				}
				if done {
					return nil
				}
			}
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return NewCancelledError()
			}
			if errors.Is(readErr, io.EOF) {
				tail, err := decoder.Finish()
				if err != nil {
					return NewNetworkErrorCause(err.Error(), err)
				}
				for _, ev := range tail {
					if ctx.Err() != nil {
						return NewCancelledError()
					}
					done, err := onEvent(ev)
					if err != nil {
						return err
					}
					if ctx.Err() != nil {
						return NewCancelledError()
					}
					if done {
						return nil
					}
				}
				return nil
			}
			return NewNetworkErrorCause(readErr.Error(), readErr)
		}
	}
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
		for _, rawPart := range strings.Split(data, "\n") {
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

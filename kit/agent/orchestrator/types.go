package orchestrator

import (
	"context"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
)

const defaultReplyCapacity = 64

// Source identifies who woke the orchestrator and determines prompt framing and intake priority.
type Source string

const (
	SourceUser   Source = "User"
	SourceChat   Source = "Chat"
	SourceIssue  Source = "Issue"
	SourceCron   Source = "Cron"
	SourcePatrol Source = "Patrol"
	SourceCall   Source = "Call"
)

// Now reports whether this source enters the in-progress turn immediately rather than batching.
func (s Source) Now() bool {
	return s == SourceUser
}

// ReplySender is the sender half of a live orchestrator reply port.
type ReplySender struct {
	ch chan string
}

// Send delivers a text chunk or returns ctx.Err() if cancelled.
func (s *ReplySender) Send(ctx context.Context, text string) error {
	select {
	case s.ch <- text:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close closes the underlying reply channel.
func (s *ReplySender) Close() {
	close(s.ch)
}

// ReplyReceiver is the receiver half of a live orchestrator reply port.
type ReplyReceiver struct {
	ch <-chan string
}

// NewReplyReceiver wraps an existing receive channel.
func NewReplyReceiver(ch <-chan string) *ReplyReceiver {
	return &ReplyReceiver{ch: ch}
}

// Next returns the next text chunk, or ("", false) once closed or wait elapses.
func (r *ReplyReceiver) Next(wait time.Duration) (string, bool) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case chunk, ok := <-r.ch:
		return chunk, ok
	case <-timer.C:
		return "", false
	}
}

// Whole collects all chunks emitted until the turn ends or wait elapses between chunks.
func (r *ReplyReceiver) Whole(wait time.Duration) string {
	var said []string
	for {
		words, ok := r.Next(wait)
		if !ok {
			break
		}
		said = append(said, words)
	}
	return strings.TrimSpace(strings.Join(said, "\n"))
}

// ReplyChannel creates a bounded live reply channel pair.
func ReplyChannel(capacity int) (*ReplySender, *ReplyReceiver) {
	if capacity <= 0 {
		capacity = defaultReplyCapacity
	}
	ch := make(chan string, capacity)
	return &ReplySender{ch: ch}, NewReplyReceiver(ch)
}

// EvalEntryKind discriminates one entry in a reconstructed orchestrator transcript.
type EvalEntryKind uint8

const (
	EvalTurnStarted EvalEntryKind = iota + 1
	EvalMessage
	EvalCompacted
)

// EvalEntry is one entry from a durable orchestrator conversation reconstructed for evaluation/replay.
type EvalEntry struct {
	Kind    EvalEntryKind
	Input   string
	Message ai.Message
	Summary string
}

// ToldBefore reconstructs the model context prior to a turn: the last compaction summary (if any)
// followed by every message and turn prompt since.
func ToldBefore(entries []EvalEntry) []ai.Message {
	from := 0
	for i, entrie := range slices.Backward(entries) {
		if entrie.Kind == EvalCompacted {
			from = i
			break
		}
	}
	out := make([]ai.Message, 0, len(entries)-from)
	for _, e := range entries[from:] {
		switch e.Kind {
		case EvalCompacted:
			out = append(out, ai.SystemMessage(e.Summary))
		case EvalMessage:
			out = append(out, e.Message.Clone())
		case EvalTurnStarted:
			out = append(out, ai.UserMessage(e.Input))
		}
	}
	return out
}

// MessageOfTurn extracts a turn's own messages up to where the next turn starts.
// Returns (msg, hasMsg, continueIter).
func MessageOfTurn(entry EvalEntry) (ai.Message, bool, bool) {
	switch entry.Kind {
	case EvalTurnStarted:
		return ai.Message{}, false, false
	case EvalMessage:
		return entry.Message.Clone(), true, true
	case EvalCompacted:
		return ai.Message{}, false, true
	default:
		return ai.Message{}, false, false
	}
}

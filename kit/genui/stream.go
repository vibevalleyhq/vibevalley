package genui

import (
	"encoding/json"
	"maps"
	"strings"
	"unicode/utf8"
)

// StreamLimits bounds incoming JSONL stream line lengths and patch counts.
type StreamLimits struct {
	MaxLineBytes int
	MaxPatches   int
}

// DefaultStreamLimits returns the standard GenUI stream limits (256 KiB/line, 10k patches).
func DefaultStreamLimits() StreamLimits {
	return StreamLimits{
		MaxLineBytes: 256 * 1024,
		MaxPatches:   10_000,
	}
}

// StreamEventKind discriminates events yielded by GenUiStream.
type StreamEventKind uint8

const (
	StreamEventPatch StreamEventKind = iota
	StreamEventComplete
	StreamEventError
)

// StreamEvent is a single event emitted while incrementally parsing JSONL patches.
type StreamEvent struct {
	Kind       StreamEventKind
	Line       int
	Generation uint64
	Op         PatchOp
	Error      *GenUiError
}

// GenUiStream incrementally decodes UTF-8 byte/string JSONL patch streams.
type GenUiStream struct {
	limits              StreamLimits
	lineBuf             strings.Builder
	utf8Pending         []byte
	discardingOversized bool
	lineNumber          int
	generation          uint64
	patchCount          int
	complete            bool
	nodeGenerations     map[string]uint64
}

// NewStream creates a GenUiStream with default limits.
func NewStream() *GenUiStream {
	return NewStreamWithLimits(DefaultStreamLimits())
}

// NewStreamWithLimits creates a GenUiStream with custom limits.
func NewStreamWithLimits(limits StreamLimits) *GenUiStream {
	return &GenUiStream{
		limits:          limits,
		lineNumber:      1,
		nodeGenerations: make(map[string]uint64),
	}
}

// IsComplete reports whether a `done` patch has been observed.
func (s *GenUiStream) IsComplete() bool { return s.complete }

// Generation returns the latest patch generation number.
func (s *GenUiStream) Generation() uint64 { return s.generation }

// NodeGeneration returns the last generation that touched node id.
func (s *GenUiStream) NodeGeneration(id string) (uint64, bool) {
	g, ok := s.nodeGenerations[id]
	return g, ok
}

// NodeGenerations returns a snapshot copy of all tracked node generations.
func (s *GenUiStream) NodeGenerations() map[string]uint64 {
	out := make(map[string]uint64, len(s.nodeGenerations))
	maps.Copy(out, s.nodeGenerations)
	return out
}

// PendingBytes returns the number of buffered bytes awaiting a newline or UTF-8 completion.
func (s *GenUiStream) PendingBytes() int {
	return s.lineBuf.Len() + len(s.utf8Pending)
}

// PushBytes feeds raw bytes (potentially split mid-UTF-8 rune) into the JSONL stream.
func (s *GenUiStream) PushBytes(data []byte) []StreamEvent {
	var events []StreamEvent
	s.utf8Pending = append(s.utf8Pending, data...)

	for len(s.utf8Pending) > 0 {
		if utf8.Valid(s.utf8Pending) {
			chunk := string(s.utf8Pending)
			s.utf8Pending = s.utf8Pending[:0]
			if chunk != "" {
				events = append(events, s.PushChunk(chunk)...)
			}
			break
		}

		// Find longest valid UTF-8 prefix.
		validUpTo := 0
		for validUpTo < len(s.utf8Pending) {
			r, size := utf8.DecodeRune(s.utf8Pending[validUpTo:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			validUpTo += size
		}
		if validUpTo > 0 {
			chunk := string(s.utf8Pending[:validUpTo])
			s.utf8Pending = append(s.utf8Pending[:0], s.utf8Pending[validUpTo:]...)
			events = append(events, s.PushChunk(chunk)...)
		}

		// Check if remaining bytes are an incomplete multi-byte UTF-8 sequence at EOF.
		if isIncompleteUTF8Prefix(s.utf8Pending) {
			break
		}

		// Consume 1 invalid byte and emit InvalidUTF8.
		s.utf8Pending = append(s.utf8Pending[:0], s.utf8Pending[1:]...)
		events = append(events, StreamEvent{
			Kind:  StreamEventError,
			Line:  s.lineNumber,
			Error: &GenUiError{Code: ErrCodeInvalidUTF8},
		})
	}

	return events
}

func isIncompleteUTF8Prefix(b []byte) bool {
	if len(b) == 0 || len(b) >= 4 {
		return false
	}
	lead := b[0]
	var expected int
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		expected = 2
	case lead >= 0xE0 && lead <= 0xEF:
		expected = 3
	case lead >= 0xF0 && lead <= 0xF4:
		expected = 4
	default:
		return false
	}
	if len(b) >= expected {
		return false
	}
	for i := 1; i < len(b); i++ {
		if b[i]&0xC0 != 0x80 {
			return false
		}
	}
	return true
}

// PushChunk feeds a UTF-8 string delta into the JSONL stream.
func (s *GenUiStream) PushChunk(delta string) []StreamEvent {
	var events []StreamEvent
	rest := delta

	for len(rest) > 0 {
		if s.discardingOversized {
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				s.discardingOversized = false
				s.lineNumber++
				rest = rest[nl+1:]
			} else {
				break
			}
			continue
		}

		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			piece := rest[:nl]
			if s.lineBuf.Len()+len(piece) > s.limits.MaxLineBytes {
				line := s.lineNumber
				s.lineBuf.Reset()
				s.lineNumber++
				events = append(events, StreamEvent{
					Kind:  StreamEventError,
					Line:  line,
					Error: &GenUiError{Code: ErrCodeLineTooLong, Limit: s.limits.MaxLineBytes},
				})
			} else {
				s.lineBuf.WriteString(piece)
				raw := s.lineBuf.String()
				s.lineBuf.Reset()
				line := s.lineNumber
				s.lineNumber++
				s.processLine(raw, line, &events)
			}
			rest = rest[nl+1:]
		} else {
			if s.lineBuf.Len()+len(rest) > s.limits.MaxLineBytes {
				line := s.lineNumber
				s.lineBuf.Reset()
				s.discardingOversized = true
				events = append(events, StreamEvent{
					Kind:  StreamEventError,
					Line:  line,
					Error: &GenUiError{Code: ErrCodeLineTooLong, Limit: s.limits.MaxLineBytes},
				})
			} else {
				s.lineBuf.WriteString(rest)
			}
			break
		}
	}

	return events
}

// Finish flushes any trailing line or incomplete UTF-8 bytes at end-of-stream.
func (s *GenUiStream) Finish() []StreamEvent {
	var events []StreamEvent
	if len(s.utf8Pending) > 0 {
		s.utf8Pending = s.utf8Pending[:0]
		events = append(events, StreamEvent{
			Kind:  StreamEventError,
			Line:  s.lineNumber,
			Error: &GenUiError{Code: ErrCodeInvalidUTF8},
		})
	}
	if s.discardingOversized {
		s.discardingOversized = false
		s.lineNumber++
		return events
	}
	if s.lineBuf.Len() > 0 {
		raw := s.lineBuf.String()
		s.lineBuf.Reset()
		line := s.lineNumber
		s.lineNumber++
		s.processLine(raw, line, &events)
	}
	return events
}

func (s *GenUiStream) processLine(raw string, line int, events *[]StreamEvent) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "\ufeff")
	if trimmed == "" {
		return
	}
	if s.complete {
		*events = append(*events, StreamEvent{
			Kind:  StreamEventError,
			Line:  line,
			Error: &GenUiError{Code: ErrCodeStreamAlreadyComplete},
		})
		return
	}
	if s.patchCount >= s.limits.MaxPatches {
		*events = append(*events, StreamEvent{
			Kind:  StreamEventError,
			Line:  line,
			Error: &GenUiError{Code: ErrCodePatchLimitExceeded, Limit: s.limits.MaxPatches},
		})
		return
	}

	var op PatchOp
	if err := json.Unmarshal([]byte(trimmed), &op); err != nil {
		*events = append(*events, StreamEvent{
			Kind:  StreamEventError,
			Line:  line,
			Error: &GenUiError{Code: ErrCodeInvalidPatchJSON, Message: err.Error()},
		})
		return
	}

	s.patchCount++
	s.generation++
	gen := s.generation

	switch op.Op {
	case OpSetNode:
		if op.Node != nil {
			s.nodeGenerations[op.Node.ID] = gen
		}
	case OpAppendChild:
		s.nodeGenerations[op.ParentID] = gen
		if op.Node != nil {
			s.nodeGenerations[op.ChildID] = gen
		}
	case OpUpdateProps:
		s.nodeGenerations[op.ID] = gen
	case OpRemoveNode:
		delete(s.nodeGenerations, op.ID)
	case OpDone:
		s.complete = true
	}

	*events = append(*events, StreamEvent{
		Kind:       StreamEventPatch,
		Line:       line,
		Generation: gen,
		Op:         op,
	})
	if op.Op == OpDone {
		*events = append(*events, StreamEvent{
			Kind:       StreamEventComplete,
			Line:       line,
			Generation: gen,
		})
	}
}

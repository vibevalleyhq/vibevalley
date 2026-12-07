package durable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	TelemetryEventSubmit     = "pi.durable.submit"
	TelemetryEventPhase      = "pi.durable.phase"
	TelemetryEventEntry      = "pi.durable.entry"
	TelemetryEventSubmission = "pi.durable.submission"
	TelemetryEventCheckpoint = "pi.durable.checkpoint"
)

// TelemetryEvent is a structured metadata-only telemetry event emitted by durable commits
// and scheduler phases. Never carries prompt text, tool arguments, or model/tool payloads.
type TelemetryEvent struct {
	Event          string  `json:"event"`
	ConversationID string  `json:"conversationId,omitempty"`
	RequestID      string  `json:"requestId,omitempty"`
	SubmissionID   string  `json:"submissionId,omitempty"`
	TaskID         string  `json:"taskId,omitempty"`
	Kind           string  `json:"kind,omitempty"`
	Phase          string  `json:"phase,omitempty"`
	Status         string  `json:"status,omitempty"`
	Seq            int64   `json:"seq,omitempty"`
	Attempt        uint32  `json:"attempt,omitempty"`
	Resumed        bool    `json:"resumed,omitempty"`
	Deduplicated   bool    `json:"deduplicated,omitempty"`
	Outcome        string  `json:"outcome,omitempty"`
	ErrorKind      *string `json:"errorKind,omitempty"`
	DurationMS     int64   `json:"durationMs,omitempty"`
	AtMS           int64   `json:"atMs"`
}

// EventName returns the canonical event tag (e.g. "pi.durable.phase").
func (e TelemetryEvent) EventName() string {
	return e.Event
}

// NewSubmitTelemetry constructs a pi.durable.submit telemetry event.
func NewSubmitTelemetry(convID, reqID, subID, status string, deduplicated bool, durationMS, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event:          TelemetryEventSubmit,
		ConversationID: convID,
		RequestID:      reqID,
		SubmissionID:   subID,
		Status:         status,
		Deduplicated:   deduplicated,
		DurationMS:     durationMS,
		AtMS:           atMS,
	}
}

// NewPhaseTelemetry constructs a pi.durable.phase telemetry event.
func NewPhaseTelemetry(taskID, convID, kind, phase string, attempt uint32, resumed bool, outcome string, errorKind *string, durationMS, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event:          TelemetryEventPhase,
		TaskID:         taskID,
		ConversationID: convID,
		Kind:           kind,
		Phase:          phase,
		Attempt:        attempt,
		Resumed:        resumed,
		Outcome:        outcome,
		ErrorKind:      errorKind,
		DurationMS:     durationMS,
		AtMS:           atMS,
	}
}

// NewEntryTelemetry constructs a pi.durable.entry telemetry event.
func NewEntryTelemetry(convID string, seq int64, kind string, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event:          TelemetryEventEntry,
		ConversationID: convID,
		Seq:            seq,
		Kind:           kind,
		AtMS:           atMS,
	}
}

// NewSubmissionTelemetry constructs a pi.durable.submission telemetry event.
func NewSubmissionTelemetry(convID, subID, status string, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event:          TelemetryEventSubmission,
		ConversationID: convID,
		SubmissionID:   subID,
		Status:         status,
		AtMS:           atMS,
	}
}

// NewCheckpointTelemetry constructs a pi.durable.checkpoint telemetry event.
func NewCheckpointTelemetry(taskID, phase string, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event:  TelemetryEventCheckpoint,
		TaskID: taskID,
		Phase:  phase,
		AtMS:   atMS,
	}
}

// TelemetrySink receives committed metadata-only durable telemetry events.
type TelemetrySink interface {
	Record(event TelemetryEvent)
}

// NoopTelemetrySink discards all telemetry events.
type NoopTelemetrySink struct{}

func (NoopTelemetrySink) Record(_ TelemetryEvent) {}

// MemoryTelemetrySink records telemetry events in memory for tests and inspection.
type MemoryTelemetrySink struct {
	mu     sync.Mutex
	events []TelemetryEvent
}

// NewMemoryTelemetrySink constructs an empty MemoryTelemetrySink.
func NewMemoryTelemetrySink() *MemoryTelemetrySink {
	return &MemoryTelemetrySink{}
}

func (s *MemoryTelemetrySink) Record(event TelemetryEvent) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

// Events returns a copy of all recorded telemetry events.
func (s *MemoryTelemetrySink) Events() []TelemetryEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TelemetryEvent, len(s.events))
	copy(out, s.events)
	return out
}

// Clear removes all recorded telemetry events.
func (s *MemoryTelemetrySink) Clear() {
	s.mu.Lock()
	s.events = nil
	s.mu.Unlock()
}

// JsonlTelemetrySink appends newline-delimited JSON telemetry events to a file.
type JsonlTelemetrySink struct {
	mu   sync.Mutex
	file *os.File
}

// OpenJsonlTelemetrySink opens (or creates) a JSONL telemetry file for appending.
func OpenJsonlTelemetrySink(path string) (*JsonlTelemetrySink, error) {
	parent := filepath.Dir(path)
	if parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return nil, WrapError(ErrInvalid, fmt.Sprintf("create telemetry dir %s", parent), err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, WrapError(ErrInvalid, fmt.Sprintf("open telemetry %s", path), err)
	}
	return &JsonlTelemetrySink{file: f}, nil
}

func (s *JsonlTelemetrySink) Record(event TelemetryEvent) {
	line, err := json.Marshal(event)
	if err != nil {
		return
	}
	line = append(line, '\n')
	s.mu.Lock()
	if s.file != nil {
		_, _ = s.file.Write(line)
	}
	s.mu.Unlock()
}

// Close closes the underlying telemetry file.
func (s *JsonlTelemetrySink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

// ReadTelemetryJSONL reads metadata telemetry events from a JSONL file.
// Missing files return an empty slice; an incomplete torn trailing line is ignored gracefully.
func ReadTelemetryJSONL(path string) ([]TelemetryEvent, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []TelemetryEvent{}, nil
		}
		return nil, WrapError(ErrInvalid, fmt.Sprintf("stat telemetry %s", path), err)
	}
	if info.IsDir() {
		return []TelemetryEvent{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, WrapError(ErrInvalid, fmt.Sprintf("read telemetry %s", path), err)
	}
	events := []TelemetryEvent{}
	chunks := splitInclusiveNewline(data)
	lastIdx := len(chunks) - 1
	for idx, chunk := range chunks {
		isTail := idx == lastIdx
		if !bytes.HasSuffix(chunk, []byte{'\n'}) && isTail {
			if utf8.Valid(chunk) {
				trimmed := strings.TrimSpace(string(chunk))
				if trimmed != "" {
					var ev TelemetryEvent
					if err := json.Unmarshal([]byte(trimmed), &ev); err == nil && ev.Event != "" {
						events = append(events, ev)
					}
				}
			}
			break
		}
		if !utf8.Valid(chunk) {
			if isTail {
				break
			}
			return nil, NewError(ErrInvalid, fmt.Sprintf("invalid UTF-8 in telemetry line %d", idx+1))
		}
		trimmed := strings.TrimSpace(string(chunk))
		if trimmed == "" {
			continue
		}
		var ev TelemetryEvent
		if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
			if isTail {
				break
			}
			return nil, WrapError(ErrJSON, fmt.Sprintf("parse telemetry line %d", idx+1), err)
		}
		events = append(events, ev)
	}
	return events, nil
}

func splitInclusiveNewline(data []byte) [][]byte {
	if len(data) == 0 {
		return nil
	}
	var out [][]byte
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			out = append(out, data[start:i+1])
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, data[start:])
	}
	return out
}

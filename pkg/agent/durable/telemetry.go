package durable

import "sync"

const (
	TelemetryEventSubmit     = "pi.durable.submit"
	TelemetryEventPhase      = "pi.durable.phase"
	TelemetryEventEntry      = "pi.durable.entry"
	TelemetryEventSubmission = "pi.durable.submission"
	TelemetryEventCheckpoint = "pi.durable.checkpoint"
)

// TelemetryEvent is a metadata-only telemetry event emitted by durable commits and scheduler phases.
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

func (e TelemetryEvent) EventName() string { return e.Event }

func NewSubmitTelemetry(convID, reqID, subID, status string, deduplicated bool, durationMS, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event: TelemetryEventSubmit, ConversationID: convID, RequestID: reqID, SubmissionID: subID,
		Status: status, Deduplicated: deduplicated, DurationMS: durationMS, AtMS: atMS,
	}
}

func NewPhaseTelemetry(taskID, convID, kind, phase string, attempt uint32, resumed bool, outcome string, errorKind *string, durationMS, atMS int64) TelemetryEvent {
	return TelemetryEvent{
		Event: TelemetryEventPhase, TaskID: taskID, ConversationID: convID, Kind: kind, Phase: phase,
		Attempt: attempt, Resumed: resumed, Outcome: outcome, ErrorKind: errorKind, DurationMS: durationMS, AtMS: atMS,
	}
}

func NewEntryTelemetry(convID string, seq int64, kind string, atMS int64) TelemetryEvent {
	return TelemetryEvent{Event: TelemetryEventEntry, ConversationID: convID, Seq: seq, Kind: kind, AtMS: atMS}
}

func NewSubmissionTelemetry(convID, subID, status string, atMS int64) TelemetryEvent {
	return TelemetryEvent{Event: TelemetryEventSubmission, ConversationID: convID, SubmissionID: subID, Status: status, AtMS: atMS}
}

func NewCheckpointTelemetry(taskID, phase string, atMS int64) TelemetryEvent {
	return TelemetryEvent{Event: TelemetryEventCheckpoint, TaskID: taskID, Phase: phase, AtMS: atMS}
}

// TelemetrySink consumes committed metadata-only durable telemetry events.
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

func NewMemoryTelemetrySink() *MemoryTelemetrySink { return &MemoryTelemetrySink{} }

func (s *MemoryTelemetrySink) Record(event TelemetryEvent) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

func (s *MemoryTelemetrySink) Events() []TelemetryEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TelemetryEvent, len(s.events))
	copy(out, s.events)
	return out
}

func (s *MemoryTelemetrySink) Clear() {
	s.mu.Lock()
	s.events = s.events[:0]
	s.mu.Unlock()
}

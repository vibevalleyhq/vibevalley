package core

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"strings"
	"time"
)

const (
	VoyageFormat  = "oar-voyage/3"
	voyageVersion = uint8(3)
)

// NowMs returns milliseconds since the Unix epoch.
func NowMs() uint64 {
	ms := time.Now().UnixMilli()
	if ms < 0 {
		return 0
	}
	return uint64(ms)
}

// VoyageHeader is line 1 of an oar-voyage/3 JSONL recording.
type VoyageHeader struct {
	Format    string            `json:"format"`
	Version   uint8             `json:"version"`
	Runtime   string            `json:"runtime,omitempty"`
	SessionID string            `json:"sessionId,omitempty"`
	CreatedAt uint64            `json:"createdAt"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

func NewVoyageHeader(runtime, id string, createdAt uint64) VoyageHeader {
	return VoyageHeader{
		Format:    VoyageFormat,
		Version:   voyageVersion,
		Runtime:   runtime,
		SessionID: id,
		CreatedAt: createdAt,
		Metadata:  map[string]string{},
	}
}

func (h *VoyageHeader) validate() error {
	if h.Format != VoyageFormat || (h.Version != 0 && h.Version != voyageVersion) {
		return ProtocolError("invalid oar-voyage/3 header")
	}
	h.Version = voyageVersion
	return nil
}

// VoyageKind categorizes a VoyageRecord.
type VoyageKind string

const (
	VoyageFrame   VoyageKind = "frame"
	VoyageControl VoyageKind = "control"
	VoyageMarker  VoyageKind = "marker"
)

// NormalizeTraceID trims a trace id and maps empty/"0" to nil.
func NormalizeTraceID(traceID *string) *string {
	if traceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*traceID)
	if trimmed == "" || trimmed == "0" {
		return nil
	}
	return &trimmed
}

// VoyageRecord is one line in an oar-voyage/3 JSONL stream.
type VoyageRecord struct {
	Seq          uint64            `json:"seq"`
	Kind         VoyageKind        `json:"kind"`
	SessionID    string            `json:"sessionId"`
	AgentPath    []string          `json:"agentPath"`
	ReceivedAt   uint64            `json:"receivedAt"`
	SpanID       string            `json:"spanId,omitempty"`
	TraceID      *string           `json:"traceId,omitempty"`
	FrameType    string            `json:"frameType,omitempty"`
	Raw          []byte            `json:"raw,omitempty"`
	Events       []json.RawMessage `json:"events,omitempty"`
	Control      json.RawMessage   `json:"control,omitempty"`
	Marker       json.RawMessage   `json:"marker,omitempty"`
	NativeEvents []Event           `json:"nativeEvents,omitempty"`
	Elided       bool              `json:"elided,omitempty"`
}

func (r VoyageRecord) MarshalJSON() ([]byte, error) {
	path := r.AgentPath
	if path == nil {
		path = []string{}
	}
	var rawB64 string
	if len(r.Raw) > 0 {
		rawB64 = base64.StdEncoding.EncodeToString(r.Raw)
	}
	traceID := NormalizeTraceID(r.TraceID)
	type wire struct {
		Seq          uint64            `json:"seq"`
		Kind         VoyageKind        `json:"kind"`
		SessionID    string            `json:"sessionId"`
		AgentPath    []string          `json:"agentPath"`
		ReceivedAt   uint64            `json:"receivedAt"`
		SpanID       string            `json:"spanId,omitempty"`
		TraceID      *string           `json:"traceId,omitempty"`
		FrameType    string            `json:"frameType,omitempty"`
		Raw          string            `json:"raw,omitempty"`
		Events       []json.RawMessage `json:"events,omitempty"`
		Control      json.RawMessage   `json:"control,omitempty"`
		Marker       json.RawMessage   `json:"marker,omitempty"`
		NativeEvents []Event           `json:"nativeEvents,omitempty"`
		Elided       bool              `json:"elided,omitempty"`
	}
	var ctrl, mark json.RawMessage
	if !isJSONNull(r.Control) {
		ctrl = r.Control
	}
	if !isJSONNull(r.Marker) {
		mark = r.Marker
	}
	return json.Marshal(wire{
		Seq:          r.Seq,
		Kind:         r.Kind,
		SessionID:    r.SessionID,
		AgentPath:    path,
		ReceivedAt:   r.ReceivedAt,
		SpanID:       r.SpanID,
		TraceID:      traceID,
		FrameType:    r.FrameType,
		Raw:          rawB64,
		Events:       r.Events,
		Control:      ctrl,
		Marker:       mark,
		NativeEvents: r.NativeEvents,
		Elided:       r.Elided,
	})
}

func (r *VoyageRecord) UnmarshalJSON(data []byte) error {
	var wire struct {
		Seq          *uint64           `json:"seq"`
		Kind         VoyageKind        `json:"kind"`
		SessionID    string            `json:"sessionId"`
		AgentPath    json.RawMessage   `json:"agentPath"`
		ReceivedAt   uint64            `json:"receivedAt"`
		SpanID       string            `json:"spanId"`
		TraceID      *string           `json:"traceId"`
		FrameType    string            `json:"frameType"`
		Raw          *string           `json:"raw"`
		Events       []json.RawMessage `json:"events"`
		Control      json.RawMessage   `json:"control"`
		Marker       json.RawMessage   `json:"marker"`
		NativeEvents []Event           `json:"nativeEvents"`
		Elided       bool              `json:"elided"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Seq == nil {
		return ProtocolError("voyage record missing seq")
	}
	switch wire.Kind {
	case VoyageFrame, VoyageControl, VoyageMarker:
	default:
		return ProtocolError("invalid voyage record kind")
	}
	trimmedPath := bytes.TrimSpace(wire.AgentPath)
	if len(trimmedPath) == 0 || bytes.Equal(trimmedPath, []byte("null")) {
		return ProtocolError("voyage record agentPath must be an array")
	}
	var agentPath []string
	if err := json.Unmarshal(trimmedPath, &agentPath); err != nil {
		return err
	}
	if agentPath == nil {
		agentPath = []string{}
	}
	var rawBytes []byte
	if wire.Raw != nil && *wire.Raw != "" {
		decoded, err := base64.StdEncoding.DecodeString(*wire.Raw)
		if err != nil {
			return err
		}
		rawBytes = decoded
	}
	var ctrl, mark json.RawMessage
	if !isJSONNull(wire.Control) {
		ctrl = wire.Control
	}
	if !isJSONNull(wire.Marker) {
		mark = wire.Marker
	}
	*r = VoyageRecord{
		Seq:          *wire.Seq,
		Kind:         wire.Kind,
		SessionID:    wire.SessionID,
		AgentPath:    agentPath,
		ReceivedAt:   wire.ReceivedAt,
		SpanID:       wire.SpanID,
		TraceID:      NormalizeTraceID(wire.TraceID),
		FrameType:    wire.FrameType,
		Raw:          rawBytes,
		Events:       wire.Events,
		Control:      ctrl,
		Marker:       mark,
		NativeEvents: wire.NativeEvents,
		Elided:       wire.Elided,
	}
	return nil
}

func (r *VoyageRecord) validate(lastSeq *uint64) error {
	if r.Seq > math.MaxInt64 {
		return ProtocolError("voyage seq exceeds int64")
	}
	if strings.TrimSpace(r.SessionID) == "" {
		return ProtocolError("voyage record missing sessionId")
	}
	if lastSeq != nil && *lastSeq >= r.Seq {
		return ProtocolError("non-monotonic voyage record sequence")
	}
	return nil
}

// Clone returns a deep copy of r.
func (r VoyageRecord) Clone() VoyageRecord {
	cp := r
	if r.AgentPath != nil {
		cp.AgentPath = append([]string(nil), r.AgentPath...)
	}
	if r.TraceID != nil {
		s := *r.TraceID
		cp.TraceID = &s
	}
	if r.Raw != nil {
		cp.Raw = append([]byte(nil), r.Raw...)
	}
	if r.Events != nil {
		cp.Events = make([]json.RawMessage, len(r.Events))
		for i, ev := range r.Events {
			cp.Events[i] = append(json.RawMessage(nil), ev...)
		}
	}
	if r.Control != nil {
		cp.Control = append(json.RawMessage(nil), r.Control...)
	}
	if r.Marker != nil {
		cp.Marker = append(json.RawMessage(nil), r.Marker...)
	}
	if r.NativeEvents != nil {
		cp.NativeEvents = append([]Event(nil), r.NativeEvents...)
	}
	return cp
}

// NewVoyageRecord creates an empty VoyageRecord.
func NewVoyageRecord(kind VoyageKind, sessionID string, at uint64) VoyageRecord {
	return VoyageRecord{
		Kind:       kind,
		SessionID:  sessionID,
		AgentPath:  []string{},
		ReceivedAt: at,
	}
}

// VoyageRecordFromEvent converts a native Event into a VoyageRecord envelope.
func VoyageRecordFromEvent(sessionID string, event *Event) VoyageRecord {
	rec := NewVoyageRecord(VoyageFrame, sessionID, event.AtMs)
	rec.AgentPath = append([]string{}, event.AgentPath...)
	k := &event.Kind
	switch k.Type {
	case EventSessionStarted:
		rec.Kind = VoyageMarker
		rec.Marker = mustJSON(struct {
			Name string `json:"name"`
		}{Name: "session_started"})
		if k.Model != nil {
			rec.Events = append(rec.Events, mustJSON(struct {
				Kind  string `json:"kind"`
				Model string `json:"model"`
			}{Kind: "model", Model: *k.Model}))
		}
	case EventTurnStarted:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind  string `json:"kind"`
			Input string `json:"input"`
		}{Kind: "turn_started", Input: k.Prompt}))
	case EventTextDelta:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		}{Kind: "text_delta", Text: k.Text}))
	case EventThinkingDelta:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind          string `json:"kind"`
			ReasoningKind string `json:"reasoningKind"`
			Text          string `json:"text"`
		}{Kind: "reasoning", ReasoningKind: "text", Text: k.Text}))
	case EventToolCallStarted:
		inStr := "null"
		if len(bytes.TrimSpace(k.Input)) > 0 {
			inStr = compactJSON(k.Input)
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind   string `json:"kind"`
			CallID string `json:"callId"`
			Tool   string `json:"tool"`
			Input  string `json:"input"`
		}{Kind: "tool_call_started", CallID: k.ID, Tool: k.Name, Input: inStr}))
	case EventToolCallInput:
		inStr := "null"
		if len(bytes.TrimSpace(k.Input)) > 0 {
			inStr = compactJSON(k.Input)
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind   string `json:"kind"`
			CallID string `json:"callId"`
			Input  string `json:"input"`
		}{Kind: "tool_call_input", CallID: k.ID, Input: inStr}))
	case EventToolCallInputDelta:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind   string `json:"kind"`
			CallID string `json:"callId"`
			Delta  string `json:"delta"`
		}{Kind: "tool_call_input_delta", CallID: k.ID, Delta: k.Delta}))
	case EventInputDropped:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind    string `json:"kind"`
			InputID string `json:"inputId"`
			Reason  string `json:"reason"`
		}{Kind: "input_dropped", InputID: k.InputID, Reason: k.Message}))
	case EventInputHandled:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind      string `json:"kind"`
			RequestID string `json:"requestId"`
			InputID   string `json:"inputId,omitempty"`
		}{Kind: "input_handled", RequestID: k.RequestID, InputID: k.InputID}))
	case EventToolCallFinished:
		res := "failed"
		if k.OK {
			res = "ok"
		}
		type textItem struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind    string     `json:"kind"`
			CallID  string     `json:"callId"`
			Result  string     `json:"result"`
			Content []textItem `json:"content"`
		}{
			Kind:    "tool_call_ended",
			CallID:  k.ID,
			Result:  res,
			Content: []textItem{{Type: "text", Text: k.Output}},
		}))
	case EventSubagentSpawned:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind           string  `json:"kind"`
			ParentThreadID string  `json:"parentThreadId"`
			ThreadID       string  `json:"threadId"`
			AgentName      *string `json:"agentName"`
			Task           *string `json:"task"`
		}{
			Kind:           "subagent_spawned",
			ParentThreadID: k.ParentThreadID,
			ThreadID:       k.ThreadID,
			AgentName:      k.AgentName,
			Task:           k.Task,
		}))
	case EventSubagentWait:
		targets := k.Targets
		if targets == nil {
			targets = []string{}
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind     string   `json:"kind"`
			ThreadID string   `json:"threadId"`
			CallID   string   `json:"callId"`
			Targets  []string `json:"targets"`
			Waiting  bool     `json:"waiting"`
		}{
			Kind:     "subagent_wait",
			ThreadID: k.ThreadID,
			CallID:   k.CallID,
			Targets:  targets,
			Waiting:  k.Waiting,
		}))
	case EventSubagentStatusChanged:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind     string         `json:"kind"`
			ThreadID string         `json:"threadId"`
			TurnID   *string        `json:"turnId"`
			Status   SubagentStatus `json:"status"`
			Message  *string        `json:"message"`
		}{
			Kind:     "subagent_status_changed",
			ThreadID: k.ThreadID,
			TurnID:   k.TurnIDOpt,
			Status:   k.Status,
			Message:  k.MessageOpt,
		}))
	case EventSubagentMessage:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind     string `json:"kind"`
			ThreadID string `json:"threadId"`
			TurnID   string `json:"turnId"`
			Text     string `json:"text"`
		}{
			Kind:     "subagent_message",
			ThreadID: k.ThreadID,
			TurnID:   k.TurnID,
			Text:     k.Text,
		}))
	case EventSubagentPlanUpdated:
		steps := k.Steps
		if steps == nil {
			steps = []SubagentPlanStep{}
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind     string             `json:"kind"`
			ThreadID string             `json:"threadId"`
			TurnID   string             `json:"turnId"`
			Steps    []SubagentPlanStep `json:"steps"`
		}{
			Kind:     "subagent_plan_updated",
			ThreadID: k.ThreadID,
			TurnID:   k.TurnID,
			Steps:    steps,
		}))
	case EventInteractionRequested:
		rec.Kind = VoyageMarker
		rec.Marker = mustJSON(struct {
			Name string `json:"name"`
		}{Name: "interaction_requested"})
		opts := k.Options
		if opts == nil {
			opts = []InteractionOption{}
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind        string              `json:"kind"`
			RequestID   string              `json:"requestId"`
			Question    string              `json:"question"`
			Options     []InteractionOption `json:"options"`
			AllowCustom bool                `json:"allowCustom"`
			Header      *string             `json:"header"`
			MultiSelect bool                `json:"multiSelect"`
		}{
			Kind:        "interaction_requested",
			RequestID:   k.RequestID,
			Question:    k.QuestionText,
			Options:     opts,
			AllowCustom: k.AllowCustom,
			Header:      k.Header,
			MultiSelect: k.MultiSelect,
		}))
	case EventInteractionResolved:
		rec.Kind = VoyageMarker
		rec.Marker = mustJSON(struct {
			Name string `json:"name"`
		}{Name: "interaction_resolved"})
		dec := InteractionDecision{Kind: InteractionCancel}
		if k.InteractionDecision != nil {
			dec = *k.InteractionDecision
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind      string              `json:"kind"`
			RequestID string              `json:"requestId"`
			Decision  InteractionDecision `json:"decision"`
		}{
			Kind:      "interaction_resolved",
			RequestID: k.RequestID,
			Decision:  dec,
		}))
	case EventTurnFinished:
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind  string `json:"kind"`
			Usage struct {
				Tokens json.RawMessage `json:"tokens"`
			} `json:"usage"`
		}{
			Kind: "usage",
			Usage: struct {
				Tokens json.RawMessage `json:"tokens"`
			}{Tokens: usageToTokensJSON(&k.Usage)},
		}))
		outcome := "failed"
		switch k.Reason {
		case StopCompleted:
			outcome = "completed"
		case StopAborted:
			outcome = "aborted"
		}
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind    string `json:"kind"`
			Outcome struct {
				Kind string `json:"kind"`
			} `json:"outcome"`
		}{
			Kind: "turn_ended",
			Outcome: struct {
				Kind string `json:"kind"`
			}{Kind: outcome},
		}))
	case EventSessionEnded:
		rec.Kind = VoyageMarker
		rec.Marker = mustJSON(struct {
			Name string `json:"name"`
		}{Name: "session_ended"})
		rec.Events = append(rec.Events, mustJSON(struct {
			Kind string `json:"kind"`
		}{Kind: "exited"}))
	default:
		rec.Kind = VoyageMarker
		rec.Marker = mustJSON(struct {
			Name EventType `json:"name"`
		}{Name: k.Type})
	}
	rec.FrameType = "marker"
	if len(rec.Events) > 0 {
		if kindStr, ok := getStringField(decodeJSONObj(rec.Events[0]), "kind"); ok && kindStr != "" {
			rec.FrameType = kindStr
		}
	}
	rec.NativeEvents = append(rec.NativeEvents, *event)
	return rec
}

func usageToTokensJSON(u *Usage) json.RawMessage {
	if u.InputTokens == nil && u.OutputTokens == nil && u.CostUSD == nil {
		return json.RawMessage("null")
	}
	var in, out, cr, cw, rs uint64
	if u.InputTokens != nil {
		in = *u.InputTokens
	}
	if u.OutputTokens != nil {
		out = *u.OutputTokens
	}
	if u.CacheReadTokens != nil {
		cr = *u.CacheReadTokens
	}
	if u.CacheWriteTokens != nil {
		cw = *u.CacheWriteTokens
	}
	if u.ReasoningTokens != nil {
		rs = *u.ReasoningTokens
	}
	var cost *int64
	if u.CostUSD != nil {
		c := int64(math.Round(*u.CostUSD * 1_000_000.0))
		cost = &c
	}
	return mustJSON(struct {
		InputTokens      uint64 `json:"inputTokens"`
		OutputTokens     uint64 `json:"outputTokens"`
		CacheReadTokens  uint64 `json:"cacheReadTokens"`
		CacheWriteTokens uint64 `json:"cacheWriteTokens"`
		ReasoningTokens  uint64 `json:"reasoningTokens"`
		CostMicros       *int64 `json:"costMicros,omitempty"`
	}{
		InputTokens:      in,
		OutputTokens:     out,
		CacheReadTokens:  cr,
		CacheWriteTokens: cw,
		ReasoningTokens:  rs,
		CostMicros:       cost,
	})
}

func writeJSONLine(w io.Writer, item any) error {
	b, err := json.Marshal(item)
	if err != nil {
		return ProtocolError(err.Error())
	}
	b = append(b, '\n')
	if _, err := w.Write(b); err != nil {
		return IoError(err.Error())
	}
	return nil
}

// VoyageWriter writes validated oar-voyage/3 JSONL lines.
type VoyageWriter struct {
	out  io.Writer
	last *uint64
}

func NewVoyageWriter(out io.Writer, header VoyageHeader) (*VoyageWriter, error) {
	if header.Format == "" {
		header.Format = VoyageFormat
	}
	if err := header.validate(); err != nil {
		return nil, err
	}
	if err := writeJSONLine(out, header); err != nil {
		return nil, err
	}
	return &VoyageWriter{out: out}, nil
}

func newVoyageWriterExisting(out io.Writer, last *uint64) *VoyageWriter {
	return &VoyageWriter{out: out, last: copyUint64Ptr(last)}
}

func (w *VoyageWriter) Write(rec *VoyageRecord) error {
	if err := rec.validate(w.last); err != nil {
		return err
	}
	if err := writeJSONLine(w.out, rec); err != nil {
		return err
	}
	seq := rec.Seq
	w.last = &seq
	return nil
}

// VoyageReader reads and validates an oar-voyage/3 JSONL stream.
type VoyageReader struct {
	reader *bufio.Reader
	last   *uint64
	Header VoyageHeader
}

func NewVoyageReader(r io.Reader) (*VoyageReader, error) {
	br := bufio.NewReader(r)
	line, ok, err := nextNonEmptyLine(br)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ProtocolError("empty voyage")
	}
	var hdr VoyageHeader
	if err := json.Unmarshal(line, &hdr); err != nil {
		return nil, ProtocolError(err.Error())
	}
	if err := hdr.validate(); err != nil {
		return nil, err
	}
	return &VoyageReader{reader: br, Header: hdr}, nil
}

func (r *VoyageReader) Read() (*VoyageRecord, error) {
	line, ok, err := nextNonEmptyLine(r.reader)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	var rec VoyageRecord
	if err := json.Unmarshal(line, &rec); err != nil {
		return nil, ProtocolError(err.Error())
	}
	if err := rec.validate(r.last); err != nil {
		return nil, err
	}
	seq := rec.Seq
	r.last = &seq
	return &rec, nil
}

func nextNonEmptyLine(br *bufio.Reader) ([]byte, bool, error) {
	for {
		line, err := br.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, false, IoError(err.Error())
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			return trimmed, true, nil
		}
		if err == io.EOF {
			return nil, false, nil
		}
	}
}

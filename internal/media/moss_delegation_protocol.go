package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// MAX_DELEGATION_ID_BYTES is the maximum UTF-8 byte length of a delegation id.
	MAX_DELEGATION_ID_BYTES = IDBytes
	// MAX_CONTENT_CHARS is the maximum Unicode scalar count in a delegation objective or append payload.
	MAX_CONTENT_CHARS = AppendChars
	// MAX_CONTEXT_LINES is the maximum recent conversation turns carried on a delegated task.
	MAX_CONTEXT_LINES = 6
	// MAX_CONTEXT_ROLE_BYTES is the maximum UTF-8 byte length of a context line role name.
	MAX_CONTEXT_ROLE_BYTES = 64
	// MAX_CONTEXT_CONTENT_CHARS is the maximum Unicode scalar count in one context line.
	MAX_CONTEXT_CONTENT_CHARS = 600
)

// TaskPurpose indicates why MOSS delegated work to the client runner.
type TaskPurpose string

const (
	// TaskPurposeTask is a background long-running task; conversation continues concurrently.
	TaskPurposeTask TaskPurpose = "task"
	// TaskPurposeReasoning means the current turn waits briefly (timeout_ms) for the result.
	TaskPurposeReasoning TaskPurpose = "reasoning"
)

// ContextLine is one recent dialogue excerpt attached to a delegated Task.
type ContextLine struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Task is an immutable delegated task handed to a TaskRunner.
type DelegatedTask struct {
	SessionID    string        `json:"session_id"`
	DelegationID string        `json:"delegation_id"`
	Objective    string        `json:"objective"`
	Purpose      TaskPurpose   `json:"purpose"`
	Context      []ContextLine `json:"context"`
}

// Equal reports deep equality between two Tasks.
func (t DelegatedTask) Equal(other DelegatedTask) bool {
	if t.SessionID != other.SessionID ||
		t.DelegationID != other.DelegationID ||
		t.Objective != other.Objective ||
		t.Purpose != other.Purpose ||
		len(t.Context) != len(other.Context) {
		return false
	}
	for i := range t.Context {
		if t.Context[i] != other.Context[i] {
			return false
		}
	}
	return true
}

// Clone returns a deep copy of Task.
func (t DelegatedTask) Clone() DelegatedTask {
	cp := t
	if t.Context != nil {
		cp.Context = make([]ContextLine, len(t.Context))
		copy(cp.Context, t.Context)
	}
	return cp
}

// OutboundFrameKind identifies the variant of an OutboundFrame.
type OutboundFrameKind string

const (
	OutboundAttachSession      OutboundFrameKind = "attach_session"
	OutboundThinkingAppend     OutboundFrameKind = "session.thinking.append"
	OutboundCommentaryAppend   OutboundFrameKind = "session.commentary.append"
	OutboundInstructionsAppend OutboundFrameKind = "session.instructions.append"
	OutboundDelegationCancel   OutboundFrameKind = "session.delegation.cancel"
)

// OutboundFrame is a typed outbound frame emitted by DelegationBridge and ConnectLive.
type OutboundFrame struct {
	Kind         OutboundFrameKind
	SessionID    *string
	MemoryScope  *MemoryScope
	EventID      string
	DelegationID *string
	Content      string
	Status       *AppendStatus
}

// NewAttachSessionFrame builds an attach_session frame with delegation: {"type":"client"}.
func NewAttachSessionFrame(sessionID *string, memoryScope *MemoryScope) OutboundFrame {
	return OutboundFrame{
		Kind:        OutboundAttachSession,
		SessionID:   sessionID,
		MemoryScope: memoryScope,
	}
}

// NewThinkingAppendFrame builds a session.thinking.append frame.
func NewThinkingAppendFrame(eventID, delegationID, content string, status AppendStatus) OutboundFrame {
	did := delegationID
	st := status
	return OutboundFrame{
		Kind:         OutboundThinkingAppend,
		EventID:      eventID,
		DelegationID: &did,
		Content:      content,
		Status:       &st,
	}
}

// NewCommentaryAppendFrame builds a session.commentary.append frame.
func NewCommentaryAppendFrame(eventID, delegationID, content string, status AppendStatus) OutboundFrame {
	did := delegationID
	st := status
	return OutboundFrame{
		Kind:         OutboundCommentaryAppend,
		EventID:      eventID,
		DelegationID: &did,
		Content:      content,
		Status:       &st,
	}
}

// NewInstructionsAppendFrame builds a session.instructions.append frame.
func NewInstructionsAppendFrame(eventID string, delegationID *string, content string, status *AppendStatus) OutboundFrame {
	return OutboundFrame{
		Kind:         OutboundInstructionsAppend,
		EventID:      eventID,
		DelegationID: delegationID,
		Content:      content,
		Status:       status,
	}
}

// NewDelegationCancelOutboundFrame builds a session.delegation.cancel frame.
func NewDelegationCancelOutboundFrame(delegationID string) OutboundFrame {
	did := delegationID
	return OutboundFrame{
		Kind:         OutboundDelegationCancel,
		DelegationID: &did,
	}
}

// ToJSON serializes this frame into a JSON WebSocket text payload.
func (f OutboundFrame) ToJSON() string {
	var b []byte
	var err error
	switch f.Kind {
	case OutboundAttachSession:
		b, err = json.Marshal(struct {
			Action      string         `json:"action"`
			SessionID   *string        `json:"session_id"`
			MemoryScope *MemoryScope   `json:"memory_scope,omitempty"`
			Delegation  delegationWire `json:"delegation"`
		}{
			Action:      "attach_session",
			SessionID:   f.SessionID,
			MemoryScope: f.MemoryScope,
			Delegation:  delegationWire{Type: delegationClient},
		})
	case OutboundThinkingAppend, OutboundCommentaryAppend:
		did := ""
		if f.DelegationID != nil {
			did = *f.DelegationID
		}
		var st AppendStatus
		if f.Status != nil {
			st = *f.Status
		}
		b, err = json.Marshal(struct {
			Action       string       `json:"action"`
			EventID      string       `json:"event_id"`
			DelegationID string       `json:"delegation_id"`
			Content      string       `json:"content"`
			Status       AppendStatus `json:"status"`
		}{
			Action:       string(f.Kind),
			EventID:      f.EventID,
			DelegationID: did,
			Content:      f.Content,
			Status:       st,
		})
	case OutboundInstructionsAppend:
		b, err = json.Marshal(struct {
			Action       string        `json:"action"`
			EventID      string        `json:"event_id"`
			DelegationID *string       `json:"delegation_id"`
			Content      string        `json:"content"`
			Status       *AppendStatus `json:"status,omitempty"`
		}{
			Action:       string(f.Kind),
			EventID:      f.EventID,
			DelegationID: f.DelegationID,
			Content:      f.Content,
			Status:       f.Status,
		})
	case OutboundDelegationCancel:
		did := ""
		if f.DelegationID != nil {
			did = *f.DelegationID
		}
		b, err = json.Marshal(struct {
			Action       string `json:"action"`
			DelegationID string `json:"delegation_id"`
		}{
			Action:       string(f.Kind),
			DelegationID: did,
		})
	default:
		panic(fmt.Sprintf("unknown MOSS delegation outbound frame kind %q", f.Kind))
	}
	if err != nil {
		panic(fmt.Sprintf("MOSS delegation outbound frame serializes: %v", err))
	}
	return string(b)
}

// EventID returns the event_id for append frames tracked against server acknowledgements.
func (f OutboundFrame) GetEventID() (string, bool) {
	switch f.Kind {
	case OutboundThinkingAppend, OutboundCommentaryAppend, OutboundInstructionsAppend:
		return f.EventID, true
	default:
		return "", false
	}
}

// DelegationCreated is a validated session.delegation.created payload before binding to session_id.
type DelegationCreated struct {
	DelegationID string
	Objective    string
	Purpose      TaskPurpose
	Context      []ContextLine
	EventID      *string
	OwnerTurnID  *string
	OffsetMs     *uint64
	TimeoutMs    *uint64
}

// InboundEventKind identifies the variant of a decoded InboundEvent.
type InboundEventKind int

const (
	InboundOther InboundEventKind = iota
	InboundSessionAttached
	InboundDelegationCreated
	InboundDelegationCancelled
	InboundThinkingAppended
	InboundCommentaryAppended
	InboundInstructionsAppended
	InboundError
)

// InboundEvent is a typed inbound WebSocket event decoded once at the boundary for DelegationBridge.
type InboundEvent struct {
	Kind InboundEventKind

	// SessionAttached fields
	SessionID   string
	Delegation  string
	MemoryScope *string

	// DelegationCreated payload
	Created *DelegationCreated

	// DelegationCancelled / *Appended fields
	DelegationID  string
	Reason        *string
	EventID       *string
	ClientEventID *string

	// Error fields
	Code    *string
	Message *string
}

func isValidContent(text string) bool {
	return strings.TrimSpace(text) != "" && runeCount(text) <= MAX_CONTENT_CHARS
}

func parseInboundDelegationMode(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	var bare string
	if err := json.Unmarshal(trimmed, &bare); err == nil {
		return bare, true
	}
	var tagged struct {
		Type *string `json:"type"`
	}
	if err := json.Unmarshal(trimmed, &tagged); err == nil && tagged.Type != nil {
		return *tagged.Type, true
	}
	return "", false
}

// DecodeInbound decodes one inbound WebSocket text frame into a typed InboundEvent.
func DecodeInbound(raw string) (InboundEvent, error) {
	if len(raw) > TextFrameMax {
		return InboundEvent{}, NewLiveErrorWithDetail(
			LiveErrInvalidEvent,
			fmt.Sprintf("frame is %d bytes (max %d)", len(raw), TextFrameMax),
		)
	}
	var env struct {
		Action *string         `json:"action"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return InboundEvent{}, NewLiveErrorWithDetail(LiveErrInvalidEvent, err.Error())
	}
	if env.Action == nil {
		return InboundEvent{}, NewLiveErrorWithDetail(LiveErrInvalidEvent, "missing field `action`")
	}
	dataBytes := bytes.TrimSpace(env.Data)
	if len(dataBytes) == 0 || bytes.Equal(dataBytes, []byte("null")) {
		dataBytes = []byte("{}")
	}

	switch *env.Action {
	case "session_attached":
		var payload struct {
			SessionID   *string         `json:"session_id"`
			Delegation  json.RawMessage `json:"delegation"`
			MemoryScope *string         `json:"memory_scope"`
		}
		if err := json.Unmarshal(dataBytes, &payload); err != nil {
			return InboundEvent{}, NewLiveError(LiveErrClientDelegationRequired)
		}
		if payload.SessionID == nil || *payload.SessionID == "" {
			return InboundEvent{}, NewLiveError(LiveErrClientDelegationRequired)
		}
		delegation, ok := parseInboundDelegationMode(payload.Delegation)
		if !ok {
			return InboundEvent{}, NewLiveError(LiveErrClientDelegationRequired)
		}
		return InboundEvent{
			Kind:        InboundSessionAttached,
			SessionID:   *payload.SessionID,
			Delegation:  delegation,
			MemoryScope: payload.MemoryScope,
		}, nil

	case "session.delegation.created":
		var payload struct {
			Delegation *struct {
				ID     *string `json:"id"`
				Target *string `json:"target"`
			} `json:"delegation"`
			Objective *string `json:"objective"`
			Purpose   *string `json:"purpose"`
			Context   []struct {
				Role    *string `json:"role"`
				Content *string `json:"content"`
			} `json:"context"`
			EventID     *string `json:"event_id"`
			OwnerTurnID *string `json:"owner_turn_id"`
			OffsetMs    *uint64 `json:"offset_ms"`
			TimeoutMs   *uint64 `json:"timeout_ms"`
		}
		if err := json.Unmarshal(dataBytes, &payload); err != nil {
			return InboundEvent{}, NewLiveError(LiveErrInvalidDelegation)
		}
		if payload.Delegation == nil || payload.Delegation.ID == nil || *payload.Delegation.ID == "" || len(*payload.Delegation.ID) > MAX_DELEGATION_ID_BYTES {
			return InboundEvent{}, NewLiveError(LiveErrInvalidDelegation)
		}
		if payload.Delegation.Target != nil && *payload.Delegation.Target != "client" {
			return InboundEvent{}, NewLiveError(LiveErrInvalidDelegation)
		}
		if payload.Objective == nil || !isValidContent(*payload.Objective) {
			return InboundEvent{}, NewLiveError(LiveErrInvalidDelegation)
		}
		var purpose TaskPurpose
		if payload.Purpose == nil {
			return InboundEvent{}, NewLiveError(LiveErrInvalidDelegation)
		}
		switch *payload.Purpose {
		case "task":
			purpose = TaskPurposeTask
		case "reasoning":
			purpose = TaskPurposeReasoning
		default:
			return InboundEvent{}, NewLiveError(LiveErrInvalidDelegation)
		}
		if len(payload.Context) > MAX_CONTEXT_LINES {
			return InboundEvent{}, NewLiveError(LiveErrInvalidContext)
		}
		ctxLines := make([]ContextLine, 0, len(payload.Context))
		for _, line := range payload.Context {
			if line.Role == nil || len(*line.Role) > MAX_CONTEXT_ROLE_BYTES {
				return InboundEvent{}, NewLiveError(LiveErrInvalidContext)
			}
			if line.Content == nil || runeCount(*line.Content) > MAX_CONTEXT_CONTENT_CHARS {
				return InboundEvent{}, NewLiveError(LiveErrInvalidContext)
			}
			ctxLines = append(ctxLines, ContextLine{Role: *line.Role, Content: *line.Content})
		}
		return InboundEvent{
			Kind: InboundDelegationCreated,
			Created: &DelegationCreated{
				DelegationID: *payload.Delegation.ID,
				Objective:    *payload.Objective,
				Purpose:      purpose,
				Context:      ctxLines,
				EventID:      payload.EventID,
				OwnerTurnID:  payload.OwnerTurnID,
				OffsetMs:     payload.OffsetMs,
				TimeoutMs:    payload.TimeoutMs,
			},
		}, nil

	case "session.delegation.cancelled":
		var payload struct {
			DelegationID string  `json:"delegation_id"`
			Reason       *string `json:"reason"`
			EventID      *string `json:"event_id"`
		}
		if err := json.Unmarshal(dataBytes, &payload); err != nil {
			return InboundEvent{}, NewLiveError(LiveErrInvalidEvent)
		}
		return InboundEvent{
			Kind:         InboundDelegationCancelled,
			DelegationID: payload.DelegationID,
			Reason:       payload.Reason,
			EventID:      payload.EventID,
		}, nil

	case "session.thinking.appended", "session.commentary.appended", "session.instructions.appended":
		var payload struct {
			ClientEventID *string `json:"client_event_id"`
			DelegationID  string  `json:"delegation_id"`
		}
		if err := json.Unmarshal(dataBytes, &payload); err != nil {
			return InboundEvent{}, NewLiveError(LiveErrInvalidEvent)
		}
		kind := InboundInstructionsAppended
		switch *env.Action {
		case "session.thinking.appended":
			kind = InboundThinkingAppended
		case "session.commentary.appended":
			kind = InboundCommentaryAppended
		}
		return InboundEvent{
			Kind:          kind,
			ClientEventID: payload.ClientEventID,
			DelegationID:  payload.DelegationID,
		}, nil

	case "error":
		var payload struct {
			Error *struct {
				Code          *string `json:"code"`
				Message       *string `json:"message"`
				ClientEventID *string `json:"client_event_id"`
			} `json:"error"`
		}
		_ = json.Unmarshal(dataBytes, &payload)
		ev := InboundEvent{Kind: InboundError}
		if payload.Error != nil {
			ev.Code = payload.Error.Code
			ev.Message = payload.Error.Message
			ev.ClientEventID = payload.Error.ClientEventID
		}
		return ev, nil

	default:
		return InboundEvent{Kind: InboundOther}, nil
	}
}

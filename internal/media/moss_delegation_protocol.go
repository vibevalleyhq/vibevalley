package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// MAX_DELEGATION_ID_BYTES is the maximum UTF-8 byte length of a delegation id.
	max_delegation_id_bytes = idBytes
	// MAX_CONTENT_CHARS is the maximum Unicode scalar count in a delegation objective or append payload.
	max_content_chars = appendChars
	// MAX_CONTEXT_LINES is the maximum recent conversation turns carried on a delegated task.
	max_context_lines = 6
	// MAX_CONTEXT_ROLE_BYTES is the maximum UTF-8 byte length of a context line role name.
	max_context_role_bytes = 64
	// MAX_CONTEXT_CONTENT_CHARS is the maximum Unicode scalar count in one context line.
	max_context_content_chars = 600
)

// Task is an immutable delegated task handed to a TaskRunner.
type delegatedTask struct {
	SessionID    string        `json:"session_id"`
	DelegationID string        `json:"delegation_id"`
	Objective    string        `json:"objective"`
	Purpose      TaskPurpose   `json:"purpose"`
	Context      []ContextLine `json:"context"`
}

// Clone returns a deep copy of Task.
func (t delegatedTask) Clone() delegatedTask {
	cp := t
	if t.Context != nil {
		cp.Context = make([]ContextLine, len(t.Context))
		copy(cp.Context, t.Context)
	}
	return cp
}

// NewAttachSessionFrame builds an attach_session frame with delegation: {"type":"client"}.
func newAttachSessionFrame(sessionID *string, memoryScope *MemoryScope) OutboundFrame {
	return OutboundFrame{
		Kind:        OutboundAttachSession,
		SessionID:   sessionID,
		MemoryScope: memoryScope,
	}
}

// NewThinkingAppendFrame builds a session.thinking.append frame.
func newThinkingAppendFrameImpl(eventID, delegationID, content string, status AppendStatus) OutboundFrame {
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
func newCommentaryAppendFrameImpl(eventID, delegationID, content string, status AppendStatus) OutboundFrame {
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

func isValidContent(text string) bool {
	return strings.TrimSpace(text) != "" && runeCount(text) <= max_content_chars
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
func decodeInbound(raw string) (InboundEvent, error) {
	if len(raw) > textFrameMax {
		return InboundEvent{}, newLiveErrorWithDetail(
			liveErrInvalidEvent,
			fmt.Sprintf("frame is %d bytes (max %d)", len(raw), textFrameMax),
		)
	}
	var env struct {
		Action *string         `json:"action"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return InboundEvent{}, newLiveErrorWithDetail(liveErrInvalidEvent, err.Error())
	}
	if env.Action == nil {
		return InboundEvent{}, newLiveErrorWithDetail(liveErrInvalidEvent, "missing field `action`")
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
			return InboundEvent{}, newLiveError(liveErrClientDelegationRequired)
		}
		if payload.SessionID == nil || *payload.SessionID == "" {
			return InboundEvent{}, newLiveError(liveErrClientDelegationRequired)
		}
		delegation, ok := parseInboundDelegationMode(payload.Delegation)
		if !ok {
			return InboundEvent{}, newLiveError(liveErrClientDelegationRequired)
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
			return InboundEvent{}, newLiveError(liveErrInvalidDelegation)
		}
		if payload.Delegation == nil || payload.Delegation.ID == nil || *payload.Delegation.ID == "" || len(*payload.Delegation.ID) > max_delegation_id_bytes {
			return InboundEvent{}, newLiveError(liveErrInvalidDelegation)
		}
		if payload.Delegation.Target != nil && *payload.Delegation.Target != "client" {
			return InboundEvent{}, newLiveError(liveErrInvalidDelegation)
		}
		if payload.Objective == nil || !isValidContent(*payload.Objective) {
			return InboundEvent{}, newLiveError(liveErrInvalidDelegation)
		}
		var purpose TaskPurpose
		if payload.Purpose == nil {
			return InboundEvent{}, newLiveError(liveErrInvalidDelegation)
		}
		switch *payload.Purpose {
		case "task":
			purpose = TaskPurposeTask
		case "reasoning":
			purpose = TaskPurposeReasoning
		default:
			return InboundEvent{}, newLiveError(liveErrInvalidDelegation)
		}
		if len(payload.Context) > max_context_lines {
			return InboundEvent{}, newLiveError(liveErrInvalidContext)
		}
		ctxLines := make([]ContextLine, 0, len(payload.Context))
		for _, line := range payload.Context {
			if line.Role == nil || len(*line.Role) > max_context_role_bytes {
				return InboundEvent{}, newLiveError(liveErrInvalidContext)
			}
			if line.Content == nil || runeCount(*line.Content) > max_context_content_chars {
				return InboundEvent{}, newLiveError(liveErrInvalidContext)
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
			return InboundEvent{}, newLiveError(liveErrInvalidEvent)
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
			return InboundEvent{}, newLiveError(liveErrInvalidEvent)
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

package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// DecodeError is returned when an inbound MOSS realtime text frame exceeds TextFrameMax or is malformed.
type DecodeError struct {
	TooLarge bool
	Size     int
	Action   string
	Reason   string
}

func (e *DecodeError) Error() string {
	if e == nil {
		return ""
	}
	if e.TooLarge {
		return fmt.Sprintf("MOSS text frame is %d bytes, over the %d-byte cap", e.Size, TextFrameMax)
	}
	return fmt.Sprintf("MOSS sent an unreadable `%s` frame: %s", e.Action, e.Reason)
}

type liveWireErrorCode string

const (
	liveWireInvalidRequest          liveWireErrorCode = "invalid_request"
	liveWireInvalidPublicRequest    liveWireErrorCode = "invalid_public_request"
	liveWireServerError             liveWireErrorCode = "server_error"
	liveWireMemoryScopeRequiresUser liveWireErrorCode = "memory_scope_requires_user"
	liveWireMemoryScopeImmutable    liveWireErrorCode = "memory_scope_immutable"
	liveWireInvalidMemoryScope      liveWireErrorCode = "invalid_memory_scope"
	liveWireSessionOptionMismatch   liveWireErrorCode = "session_option_mismatch"
	liveWireInvalidSessionOption    liveWireErrorCode = "invalid_session_option"
	liveWireInvalidContent          liveWireErrorCode = "invalid_content"
	liveWireContentTooLong          liveWireErrorCode = "content_too_long"
	liveWireInstructionsFull        liveWireErrorCode = "instructions_full"
	liveWireInvalidStatus           liveWireErrorCode = "invalid_status"
	liveWireUnknownCallID           liveWireErrorCode = "unknown_call_id"
	liveWireInvalidEventID          liveWireErrorCode = "invalid_event_id"
	liveWireEventIDConflict         liveWireErrorCode = "event_id_conflict"
	liveWireInvalidDelegationID     liveWireErrorCode = "invalid_delegation_id"
	liveWireUnknownDelegationID     liveWireErrorCode = "unknown_delegation_id"
	liveWireDelegationTerminal      liveWireErrorCode = "delegation_terminal"
	liveWireDelegationCancelFailed  liveWireErrorCode = "delegation_cancel_failed"
	liveWireDelegationUnavailable   liveWireErrorCode = "delegation_unavailable"
	liveWireDelegationSubmitFailed  liveWireErrorCode = "delegation_submit_failed"
	liveWirePresentationCapacity    liveWireErrorCode = "presentation_capacity"
	liveWireFilesUnavailable        liveWireErrorCode = "files_unavailable"
	liveWireFilesAttachFailed       liveWireErrorCode = "files_attach_failed"
	liveWireToolTaskConflict        liveWireErrorCode = "tool_task_conflict"
	liveWireUnknownToolTask         liveWireErrorCode = "unknown_tool_task"
	liveWireUnsupportedControl      liveWireErrorCode = "unsupported_control"
)

type attachedData struct {
	sessionID   string
	memoryScope MemoryScope
	delegation  delegationMode
}

type acknowledgedData struct {
	errMsg *string
}

type mediaConfiguredData struct {
	outputAudio *outputAudio
	inputAudio  *inputAudio
	playback    *playbackMode
	profile     *AudioProfile
	video       *VideoConfig
	errMsg      *string
}

func (m mediaConfiguredData) output() outputAudio {
	if m.outputAudio != nil {
		return *m.outputAudio
	}
	return defaultOutputAudio()
}

func (m mediaConfiguredData) playbackMode() playbackMode {
	if m.playback != nil {
		return *m.playback
	}
	return playbackModeClient
}

func (m mediaConfiguredData) hasNegotiatedVideoStream() bool {
	return m.video != nil && m.video.Stream != nil && m.video.Stream.Codec != ""
}

type inputTranscriptData struct {
	text string
	turn *string
}

type inputCompletedData struct {
	outcome string
	runID   string
}

type outputTranscriptData struct {
	text string
}

type audioContextData struct {
	runID      string
	turnID     string
	chunkID    string
	durationMs *uint32
}

func (a audioContextData) chunk() chunkRef {
	return chunkRef{RunID: a.runID, TurnID: a.turnID, ChunkID: a.chunkID}
}

func (a audioContextData) turn() turnRef {
	return turnRef{RunID: a.runID, TurnID: a.turnID}
}

type audioStopData struct {
	runID string
}

type endStatus string

const (
	endStatusCompleted endStatus = "completed"
	endStatusAborted   endStatus = "aborted"
	endStatusFailed    endStatus = "failed"
	endStatusOther     endStatus = "other"
)

func parseEndStatus(raw string) endStatus {
	switch raw {
	case "completed":
		return endStatusCompleted
	case "aborted":
		return endStatusAborted
	case "failed":
		return endStatusFailed
	default:
		return endStatusOther
	}
}

type responseEndedData struct {
	runID  string
	status endStatus
}

type interruptedData struct {
	runID string
}

type responseDoneData struct {
	status string
	calls  []ToolCall
}

type toolCancelData struct {
	callID string
	reason *string
}

type itemCreatedData struct {
	kind   itemKind
	callID string
	itemID string
}

type pausedData struct {
	reason       string
	idleTimeoutS float64
}

type resumedData struct {
	reason   string
	pausedMs uint64
}

type closingData struct {
	code      *string
	reason    *string
	reconnect *bool
}

type closedData struct {
	sessionID string
	usage     SessionUsage
}

type liveErrorFrameData struct {
	code    liveWireErrorCode
	message string
}

type serverEventKind int

const (
	serverEventUnknown serverEventKind = iota
	serverEventAttached
	serverEventSessionUpdated
	serverEventVoiceChanged
	serverEventMediaConfigured
	serverEventSpeechStarted
	serverEventInputTranscript
	serverEventInputTranscriptDone
	serverEventInputCompleted
	serverEventOutputTranscript
	serverEventOutputTranscriptDone
	serverEventAudioContext
	serverEventAudioDone
	serverEventAudioStop
	serverEventResponseEnded
	serverEventInterrupted
	serverEventToolCall
	serverEventResponseDone
	serverEventToolCancel
	serverEventItemCreated
	serverEventPaused
	serverEventResumed
	serverEventClosing
	serverEventClosed
	serverEventError
)

type serverEvent struct {
	kind            serverEventKind
	attached        attachedData
	acknowledged    acknowledgedData
	mediaConfigured mediaConfiguredData
	inputTranscript inputTranscriptData
	inputCompleted  inputCompletedData
	outputText      outputTranscriptData
	audioContext    audioContextData
	audioDone       turnRef
	audioStop       audioStopData
	responseEnded   responseEndedData
	interrupted     interruptedData
	toolCall        ToolCall
	responseDone    responseDoneData
	toolCancel      toolCancelData
	itemCreated     itemCreatedData
	paused          pausedData
	resumed         resumedData
	closing         closingData
	closed          closedData
	errFrame        liveErrorFrameData
}

func parseProblem(raw json.RawMessage) (*string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		if strings.TrimSpace(s) == "" {
			return nil, nil
		}
		return &s, nil
	}
	var detail struct {
		Code    *string `json:"code"`
		Message *string `json:"message"`
	}
	if err := json.Unmarshal(trimmed, &detail); err == nil {
		var combined string
		switch {
		case detail.Code != nil && detail.Message != nil:
			combined = fmt.Sprintf("%s: %s", *detail.Code, *detail.Message)
		case detail.Code != nil:
			combined = *detail.Code
		case detail.Message != nil:
			combined = *detail.Message
		}
		if strings.TrimSpace(combined) == "" {
			return nil, nil
		}
		return &combined, nil
	}
	return nil, fmt.Errorf("invalid error field")
}

func parseLenientString(raw json.RawMessage) (*string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return &s, nil
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err == nil {
		str := strconv.FormatInt(n, 10)
		return &str, nil
	}
	return nil, fmt.Errorf("expected string or integer")
}

func parseDelegationEcho(raw json.RawMessage) (delegationMode, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return delegationNone, nil
	}
	var bare string
	if err := json.Unmarshal(trimmed, &bare); err == nil {
		return validateDelegationMode(bare)
	}
	var tagged struct {
		Type *string `json:"type"`
	}
	if err := json.Unmarshal(trimmed, &tagged); err == nil && tagged.Type != nil {
		return validateDelegationMode(*tagged.Type)
	}
	return "", fmt.Errorf("invalid delegation value")
}

func validateDelegationMode(s string) (delegationMode, error) {
	switch delegationMode(s) {
	case delegationNone:
		return delegationNone, nil
	case delegationServer:
		return delegationServer, nil
	case delegationClient:
		return delegationClient, nil
	default:
		return "", fmt.Errorf("unknown delegation mode %q", s)
	}
}

func validateMemoryScope(s string) (MemoryScope, error) {
	switch MemoryScope(s) {
	case MemoryScopeSession:
		return MemoryScopeSession, nil
	case MemoryScopeUser:
		return MemoryScopeUser, nil
	default:
		return "", fmt.Errorf("unknown memory scope %q", s)
	}
}

func actionOf(raw string) string {
	var head struct {
		Action *string `json:"action"`
	}
	if err := json.Unmarshal([]byte(raw), &head); err == nil && head.Action != nil {
		return *head.Action
	}
	return ""
}

func decodeServerEvent(raw string) (serverEvent, error) {
	if len(raw) > TextFrameMax {
		return serverEvent{}, &DecodeError{TooLarge: true, Size: len(raw)}
	}
	var env struct {
		Action *string         `json:"action"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		act := actionOf(raw)
		if act == "" {
			act = "?"
		}
		return serverEvent{}, &DecodeError{Action: act, Reason: err.Error()}
	}
	if env.Action == nil {
		return serverEvent{}, &DecodeError{Action: "?", Reason: "missing field `action`"}
	}
	act := *env.Action
	malformed := func(reason string) error {
		return &DecodeError{Action: act, Reason: reason}
	}
	hasData := len(bytes.TrimSpace(env.Data)) > 0 && !bytes.Equal(bytes.TrimSpace(env.Data), []byte("null"))

	switch act {
	case "session_attached":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			SessionID   *string         `json:"session_id"`
			MemoryScope *string         `json:"memory_scope"`
			Delegation  json.RawMessage `json:"delegation"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.SessionID == nil {
			return serverEvent{}, malformed("missing field `session_id`")
		}
		scope := MemoryScopeSession
		if payload.MemoryScope != nil {
			s, err := validateMemoryScope(*payload.MemoryScope)
			if err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			scope = s
		}
		del, err := parseDelegationEcho(payload.Delegation)
		if err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		return serverEvent{
			kind:     serverEventAttached,
			attached: attachedData{sessionID: *payload.SessionID, memoryScope: scope, delegation: del},
		}, nil

	case "session.updated":
		var ack acknowledgedData
		if hasData {
			var payload struct {
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			prob, err := parseProblem(payload.Error)
			if err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			ack.errMsg = prob
		}
		return serverEvent{kind: serverEventSessionUpdated, acknowledged: ack}, nil

	case "voice_changed":
		return serverEvent{kind: serverEventVoiceChanged}, nil

	case "media.configured":
		var mc mediaConfiguredData
		if hasData {
			var payload struct {
				OutputAudio *outputAudio    `json:"output_audio"`
				InputAudio  *inputAudio     `json:"input_audio"`
				Playback    *playbackMode   `json:"playback"`
				Profile     *AudioProfile   `json:"profile"`
				Video       *VideoConfig    `json:"video"`
				Error       json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			prob, err := parseProblem(payload.Error)
			if err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			mc = mediaConfiguredData{
				outputAudio: payload.OutputAudio,
				inputAudio:  payload.InputAudio,
				playback:    payload.Playback,
				profile:     payload.Profile,
				video:       payload.Video,
				errMsg:      prob,
			}
		}
		return serverEvent{kind: serverEventMediaConfigured, mediaConfigured: mc}, nil

	case "input.speech.started":
		return serverEvent{kind: serverEventSpeechStarted}, nil

	case "input.transcript.updated", "input.transcript.done":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			Text *string         `json:"text"`
			Turn json.RawMessage `json:"turn"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.Text == nil {
			return serverEvent{}, malformed("missing field `text`")
		}
		turn, err := parseLenientString(payload.Turn)
		if err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		kind := serverEventInputTranscript
		if act == "input.transcript.done" {
			kind = serverEventInputTranscriptDone
		}
		return serverEvent{kind: kind, inputTranscript: inputTranscriptData{text: *payload.Text, turn: turn}}, nil

	case "input.completed":
		var ic inputCompletedData
		if hasData {
			var payload struct {
				Outcome string `json:"outcome"`
				RunID   string `json:"run_id"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			ic = inputCompletedData{outcome: payload.Outcome, runID: payload.RunID}
		}
		return serverEvent{kind: serverEventInputCompleted, inputCompleted: ic}, nil

	case "output.transcript.updated", "output.transcript.done":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			Text *string `json:"text"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.Text == nil {
			return serverEvent{}, malformed("missing field `text`")
		}
		kind := serverEventOutputTranscript
		if act == "output.transcript.done" {
			kind = serverEventOutputTranscriptDone
		}
		return serverEvent{kind: kind, outputText: outputTranscriptData{text: *payload.Text}}, nil

	case "response.audio.context":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			RunID      *string `json:"run_id"`
			TurnID     string  `json:"turn_id"`
			ChunkID    *string `json:"chunk_id"`
			DurationMs *uint32 `json:"duration_ms"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.RunID == nil || payload.ChunkID == nil {
			return serverEvent{}, malformed("missing field `run_id` or `chunk_id`")
		}
		return serverEvent{
			kind: serverEventAudioContext,
			audioContext: audioContextData{
				runID:      *payload.RunID,
				turnID:     payload.TurnID,
				chunkID:    *payload.ChunkID,
				durationMs: payload.DurationMs,
			},
		}, nil

	case "response.audio.done":
		var tr turnRef
		if hasData {
			if err := json.Unmarshal(env.Data, &tr); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
		}
		return serverEvent{kind: serverEventAudioDone, audioDone: tr}, nil

	case "response.audio.stop":
		var stop audioStopData
		if hasData {
			var payload struct {
				RunID string `json:"run_id"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			stop.runID = payload.RunID
		}
		return serverEvent{kind: serverEventAudioStop, audioStop: stop}, nil

	case "response.ended":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			RunID  string `json:"run_id"`
			Status string `json:"status"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		return serverEvent{
			kind:          serverEventResponseEnded,
			responseEnded: responseEndedData{runID: payload.RunID, status: parseEndStatus(payload.Status)},
		}, nil

	case "response.interrupted":
		var intr interruptedData
		if hasData {
			var payload struct {
				RunID string `json:"run_id"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			intr.runID = payload.RunID
		}
		return serverEvent{kind: serverEventInterrupted, interrupted: intr}, nil

	case "response.function_call_arguments.done":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			CallID    *string `json:"call_id"`
			Name      *string `json:"name"`
			Arguments *string `json:"arguments"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.CallID == nil || payload.Name == nil || payload.Arguments == nil {
			return serverEvent{}, malformed("missing tool call fields")
		}
		return serverEvent{
			kind:     serverEventToolCall,
			toolCall: ToolCall{CallID: *payload.CallID, Name: *payload.Name, Arguments: *payload.Arguments},
		}, nil

	case "response.done":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			Response *struct {
				Status string `json:"status"`
				Output []struct {
					Type      string  `json:"type"`
					Status    string  `json:"status"`
					CallID    *string `json:"call_id"`
					Name      *string `json:"name"`
					Arguments *string `json:"arguments"`
				} `json:"output"`
			} `json:"response"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.Response == nil {
			return serverEvent{}, malformed("missing field `response`")
		}
		rd := responseDoneData{status: payload.Response.Status}
		if payload.Response.Status == "completed" {
			for _, item := range payload.Response.Output {
				if item.Type == "function_call" && item.Status == "completed" {
					if item.CallID == nil || item.Name == nil || item.Arguments == nil {
						return serverEvent{}, malformed("missing function_call fields")
					}
					rd.calls = append(rd.calls, ToolCall{
						CallID:    *item.CallID,
						Name:      *item.Name,
						Arguments: *item.Arguments,
					})
				}
			}
		}
		return serverEvent{kind: serverEventResponseDone, responseDone: rd}, nil

	case "response.function_call.cancel_requested":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			CallID *string `json:"call_id"`
			Reason *string `json:"reason"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.CallID == nil {
			return serverEvent{}, malformed("missing field `call_id`")
		}
		return serverEvent{
			kind:       serverEventToolCancel,
			toolCancel: toolCancelData{callID: *payload.CallID, reason: payload.Reason},
		}, nil

	case "conversation.item.created":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			Item *struct {
				ID     string `json:"id"`
				Type   string `json:"type"`
				CallID string `json:"call_id"`
			} `json:"item"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.Item == nil {
			return serverEvent{}, malformed("missing field `item`")
		}
		return serverEvent{
			kind: serverEventItemCreated,
			itemCreated: itemCreatedData{
				kind:   parseItemKind(payload.Item.Type),
				callID: payload.Item.CallID,
				itemID: payload.Item.ID,
			},
		}, nil

	case "session.paused":
		var p pausedData
		if hasData {
			var payload struct {
				Reason       string  `json:"reason"`
				IdleTimeoutS float64 `json:"idle_timeout_s"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			p = pausedData{reason: payload.Reason, idleTimeoutS: payload.IdleTimeoutS}
		}
		return serverEvent{kind: serverEventPaused, paused: p}, nil

	case "session.resumed":
		var r resumedData
		if hasData {
			var payload struct {
				Reason   string `json:"reason"`
				PausedMs uint64 `json:"paused_ms"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			r = resumedData{reason: payload.Reason, pausedMs: payload.PausedMs}
		}
		return serverEvent{kind: serverEventResumed, resumed: r}, nil

	case "session.closing":
		var cl closingData
		if hasData {
			var payload struct {
				Code      json.RawMessage `json:"code"`
				Reason    *string         `json:"reason"`
				Reconnect *bool           `json:"reconnect"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			code, err := parseLenientString(payload.Code)
			if err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			cl = closingData{code: code, reason: payload.Reason, reconnect: payload.Reconnect}
		}
		return serverEvent{kind: serverEventClosing, closing: cl}, nil

	case "session.closed":
		var cd closedData
		if hasData {
			var payload struct {
				SessionID string       `json:"session_id"`
				Usage     SessionUsage `json:"usage"`
			}
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				return serverEvent{}, malformed(err.Error())
			}
			cd = closedData{sessionID: payload.SessionID, usage: payload.Usage}
		}
		return serverEvent{kind: serverEventClosed, closed: cd}, nil

	case "error":
		if !hasData {
			return serverEvent{}, malformed("missing field `data`")
		}
		var payload struct {
			Error *struct {
				Code    *string `json:"code"`
				Message string  `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return serverEvent{}, malformed(err.Error())
		}
		if payload.Error == nil || payload.Error.Code == nil {
			return serverEvent{}, malformed("missing field `error.code`")
		}
		return serverEvent{
			kind:     serverEventError,
			errFrame: liveErrorFrameData{code: liveWireErrorCode(*payload.Error.Code), message: payload.Error.Message},
		}, nil

	default:
		return serverEvent{kind: serverEventUnknown}, nil
	}
}

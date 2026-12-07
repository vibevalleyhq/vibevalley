package moss

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// TextFrameMax is the cap on one inbound text frame (256 KiB).
	TextFrameMax = 256 * 1024
	// PersonaPromptChars is the maximum persona prompt rune length.
	PersonaPromptChars = 8000
	// InstructionsChars is the maximum cumulative instructions rune length.
	InstructionsChars = 16_000
	// ToolsMax is the maximum number of tools registered on a session.
	ToolsMax = 128
	// ToolNameChars is the maximum tool name rune length.
	ToolNameChars = 64
	// AppendChars is the maximum rune length of a single append frame.
	AppendChars = 2000
	// EventIDBytes is the maximum UTF-8 byte length of an event_id.
	EventIDBytes = 256
	// IDBytes is the maximum UTF-8 byte length of MOSS identifiers (session, run, turn, chunk, call).
	IDBytes = 256
)

// SplitInstructionChunks splits text into MOSS-bounded commentary/instruction chunks
// (at most AppendChars Unicode runes each, after trimming surrounding whitespace).
func SplitInstructionChunks(text string) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	out := make([]string, 0, (len(runes)+AppendChars-1)/AppendChars)
	for i := 0; i < len(runes); i += AppendChars {
		end := i + AppendChars
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
	}
	return out
}

// MemoryScope selects session-scoped vs user-scoped memory on attach_session.
type MemoryScope string

const (
	MemoryScopeSession MemoryScope = "session"
	MemoryScopeUser    MemoryScope = "user"
)

// AppendStatus indicates progress/terminal state on append frames.
type AppendStatus string

const (
	AppendStatusCompleted  AppendStatus = "completed"
	AppendStatusInProgress AppendStatus = "in_progress"
	AppendStatusFailed     AppendStatus = "failed"
)

// ToolCall describes one function call requested by the voice model.
type ToolCall struct {
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// NewToolCall constructs a ToolCall.
func NewToolCall(callID, name, arguments string) ToolCall {
	return ToolCall{
		CallID:    callID,
		Name:      name,
		Arguments: arguments,
	}
}

// DecodeArguments unmarshals the JSON arguments text into dst.
func (tc ToolCall) DecodeArguments(dst any) error {
	return json.Unmarshal([]byte(tc.Arguments), dst)
}

// LiveFrame is an encoded-on-demand outbound MOSS Live control frame produced by Session.
type LiveFrame struct {
	event clientEvent
}

// ToJSON serializes this LiveFrame to its wire JSON representation.
func (f LiveFrame) ToJSON() string {
	return f.event.encode()
}

// Action returns the wire action name of this LiveFrame.
func (f LiveFrame) Action() string {
	return f.event.action
}

type endpoint struct {
	model LiveModel
	user  string
}

func newEndpoint(model LiveModel) endpoint {
	return endpoint{model: model}
}

func (e endpoint) url() string {
	pairs := []string{"model=" + url.QueryEscape(e.model.String())}
	if e.user != "" {
		pairs = append(pairs, "user="+url.QueryEscape(e.user))
	}
	return LiveURL + "?" + strings.Join(pairs, "&")
}

type delegationMode string

const (
	delegationNone   delegationMode = "none"
	delegationServer delegationMode = "server"
	delegationClient delegationMode = "client"
)

type delegationWire struct {
	Type delegationMode `json:"type"`
}

type attachPayload struct {
	SessionID   string
	MemoryScope MemoryScope
	Delegation  delegationMode
}

func defaultAttachPayload() attachPayload {
	return attachPayload{
		MemoryScope: MemoryScopeSession,
		Delegation:  delegationNone,
	}
}

type patchState uint8

const (
	patchKeep patchState = iota
	patchReset
	patchSet
)

type personaPatch struct {
	state patchState
	value persona
}

type persona struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Prompt  string   `json:"prompt"`
}

type executionMode string

const (
	executionModeSync        executionMode = "sync"
	executionModeAsyncQuery  executionMode = "async_query"
	executionModeAsyncEffect executionMode = "async_effect"
)

type toolSpec struct {
	Kind          string          `json:"type"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Parameters    json.RawMessage `json:"parameters"`
	ExecutionMode executionMode   `json:"execution_mode"`
	ReadOnly      bool            `json:"read_only,omitempty"`
}

func newFunctionTool(name, description string, parameters any, mode executionMode) (toolSpec, error) {
	raw, err := json.Marshal(parameters)
	if err != nil {
		return toolSpec{}, err
	}
	return toolSpec{
		Kind:          "function",
		Name:          name,
		Description:   description,
		Parameters:    json.RawMessage(raw),
		ExecutionMode: mode,
	}, nil
}

func (t toolSpec) withReadOnly() toolSpec {
	t.ReadOnly = true
	return t
}

func (t toolSpec) check() error {
	if err := limitChars("tool name", t.Name, 1, ToolNameChars); err != nil {
		return err
	}
	for i := 0; i < len(t.Name); i++ {
		c := t.Name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !isAlphaNum {
			return newLimit("tool name", t.Name, "letters, digits and underscores")
		}
	}
	return nil
}

type sessionPatch struct {
	persona      personaPatch
	instructions *string
	tools        *[]toolSpec
}

func (p sessionPatch) clone() sessionPatch {
	cp := sessionPatch{
		persona: p.persona,
	}
	if len(p.persona.value.Aliases) > 0 {
		cp.persona.value.Aliases = append([]string(nil), p.persona.value.Aliases...)
	}
	if p.instructions != nil {
		v := *p.instructions
		cp.instructions = &v
	}
	if p.tools != nil {
		list := make([]toolSpec, len(*p.tools))
		copy(list, *p.tools)
		cp.tools = &list
	}
	return cp
}

func (p sessionPatch) check() error {
	if p.persona.state == patchSet {
		if err := limitChars("persona prompt", p.persona.value.Prompt, 0, PersonaPromptChars); err != nil {
			return err
		}
	}
	if p.instructions != nil {
		if err := limitChars("session instructions", *p.instructions, 0, InstructionsChars); err != nil {
			return err
		}
	}
	if p.tools != nil {
		if err := limitCount("tools", len(*p.tools), 0, ToolsMax); err != nil {
			return err
		}
		seen := make(map[string]struct{}, len(*p.tools))
		for _, t := range *p.tools {
			if err := t.check(); err != nil {
				return err
			}
			if _, dup := seen[t.Name]; dup {
				return newLimit("tool name", t.Name, "unique names")
			}
			seen[t.Name] = struct{}{}
		}
	}
	return nil
}

func (p sessionPatch) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	writeField := func(name string, val []byte) {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		buf.WriteString(strconv.Quote(name))
		buf.WriteByte(':')
		buf.Write(val)
	}
	switch p.persona.state {
	case patchReset:
		writeField("persona", []byte("null"))
	case patchSet:
		b, err := json.Marshal(p.persona.value)
		if err != nil {
			return nil, err
		}
		writeField("persona", b)
	}
	if p.instructions != nil {
		b, err := json.Marshal(*p.instructions)
		if err != nil {
			return nil, err
		}
		writeField("instructions", b)
	}
	if p.tools != nil {
		list := *p.tools
		if list == nil {
			list = []toolSpec{}
		}
		b, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		writeField("tools", b)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

type outputFormat string

const (
	outputFormatPCM16 outputFormat = "pcm16"
	outputFormatOpus  outputFormat = "opus"
	outputFormatMP3   outputFormat = "mp3"
)

type inputFormat string

const (
	inputFormatPCM16 inputFormat = "pcm16"
	inputFormatOpus  inputFormat = "opus"
)

type outputAudio struct {
	Format     outputFormat `json:"format"`
	SampleRate *uint32      `json:"sample_rate,omitempty"`
	Bitrate    *uint32      `json:"bitrate,omitempty"`
}

func defaultOutputAudio() outputAudio {
	rate := uint32(48_000)
	return outputAudio{
		Format:     outputFormatPCM16,
		SampleRate: &rate,
	}
}

func (o outputAudio) check() error {
	switch o.Format {
	case outputFormatPCM16:
		if o.SampleRate != nil {
			if err := limitOneOfUint32("pcm16 output sample rate", *o.SampleRate, []uint32{48_000, 24_000, 16_000}); err != nil {
				return err
			}
		}
	case outputFormatOpus:
		if o.SampleRate != nil {
			if err := limitOneOfUint32("opus output sample rate", *o.SampleRate, []uint32{48_000}); err != nil {
				return err
			}
		}
		if o.Bitrate != nil {
			if err := limitRangeUint32("opus output bitrate", *o.Bitrate, 6_000, 128_000); err != nil {
				return err
			}
		}
	case outputFormatMP3:
		rate := uint32(16_000)
		if o.SampleRate != nil {
			rate = *o.SampleRate
		}
		if err := limitOneOfUint32("mp3 output sample rate", rate, []uint32{16_000, 22_050, 24_000, 32_000, 44_100, 48_000}); err != nil {
			return err
		}
		if o.Bitrate != nil {
			if rate <= 24_000 {
				if err := limitRangeUint32("mp3 output bitrate", *o.Bitrate, 8_000, 160_000); err != nil {
					return err
				}
			} else {
				if err := limitRangeUint32("mp3 output bitrate", *o.Bitrate, 32_000, 320_000); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (o outputAudio) pcmRate() (uint32, bool) {
	if o.Format != outputFormatPCM16 {
		return 0, false
	}
	if o.SampleRate != nil {
		return *o.SampleRate, true
	}
	return 48_000, true
}

type inputAudio struct {
	Format     inputFormat `json:"format"`
	SampleRate *uint32     `json:"sample_rate,omitempty"`
	Bitrate    *uint32     `json:"bitrate,omitempty"`
}

func (i inputAudio) check() error {
	switch i.Format {
	case inputFormatPCM16:
		if i.SampleRate != nil {
			if err := limitOneOfUint32("pcm16 input sample rate", *i.SampleRate, []uint32{16_000}); err != nil {
				return err
			}
		}
	case inputFormatOpus:
		if i.SampleRate != nil {
			if err := limitOneOfUint32("opus input sample rate", *i.SampleRate, []uint32{8_000, 12_000, 16_000, 24_000, 48_000}); err != nil {
				return err
			}
		}
		if i.Bitrate != nil {
			if err := limitRangeUint32("opus input bitrate", *i.Bitrate, 6_000, 128_000); err != nil {
				return err
			}
		}
	}
	return nil
}

type playbackMode string

const (
	playbackModeClient playbackMode = "client"
	playbackModeServer playbackMode = "server"
)

type mediaConfig struct {
	OutputAudio *outputAudio       `json:"output_audio,omitempty"`
	InputAudio  *inputAudio        `json:"input_audio,omitempty"`
	Playback    *playbackMode      `json:"playback,omitempty"`
	Profile     *AudioProfile      `json:"profile,omitempty"`
	VideoStream *VideoStreamConfig `json:"video_stream,omitempty"`
}

func (m mediaConfig) clone() mediaConfig {
	cp := mediaConfig{}
	if m.OutputAudio != nil {
		v := *m.OutputAudio
		if v.SampleRate != nil {
			r := *v.SampleRate
			v.SampleRate = &r
		}
		if v.Bitrate != nil {
			b := *v.Bitrate
			v.Bitrate = &b
		}
		cp.OutputAudio = &v
	}
	if m.InputAudio != nil {
		v := *m.InputAudio
		if v.SampleRate != nil {
			r := *v.SampleRate
			v.SampleRate = &r
		}
		if v.Bitrate != nil {
			b := *v.Bitrate
			v.Bitrate = &b
		}
		cp.InputAudio = &v
	}
	if m.Playback != nil {
		v := *m.Playback
		cp.Playback = &v
	}
	if m.Profile != nil {
		v := *m.Profile
		cp.Profile = &v
	}
	if m.VideoStream != nil {
		v := *m.VideoStream
		if v.Width != nil {
			x := *v.Width
			v.Width = &x
		}
		if v.Height != nil {
			x := *v.Height
			v.Height = &x
		}
		if v.FPS != nil {
			x := *v.FPS
			v.FPS = &x
		}
		if v.Bitrate != nil {
			x := *v.Bitrate
			v.Bitrate = &x
		}
		cp.VideoStream = &v
	}
	return cp
}

func (m mediaConfig) check() error {
	if m.OutputAudio != nil {
		if err := m.OutputAudio.check(); err != nil {
			return err
		}
	}
	if m.InputAudio != nil {
		if err := m.InputAudio.check(); err != nil {
			return err
		}
	}
	if m.VideoStream != nil {
		if err := m.VideoStream.Check(); err != nil {
			return err
		}
	}
	return nil
}

type binaryProtocol string

const binaryProtocolTaggedV1 binaryProtocol = "tagged-v1"

type clientContext struct {
	TimeZone string `json:"time_zone"`
}

type turnRef struct {
	RunID  string `json:"run_id"`
	TurnID string `json:"turn_id"`
}

type chunkRef struct {
	RunID   string `json:"run_id"`
	TurnID  string `json:"turn_id"`
	ChunkID string `json:"chunk_id"`
}

type appendPayload struct {
	Content      string        `json:"content"`
	DelegationID *string       `json:"delegation_id"`
	EventID      *string       `json:"event_id,omitempty"`
	Status       *AppendStatus `json:"status,omitempty"`
}

func (a appendPayload) check() error {
	if err := limitChars("appended content", a.Content, 1, AppendChars); err != nil {
		return err
	}
	return checkEventID(a.EventID)
}

func checkEventID(id *string) error {
	if id == nil {
		return nil
	}
	if *id == "" {
		return newLimit("event_id", "empty", "1 byte or more")
	}
	return limitBytes("event_id", len(*id), EventIDBytes)
}

type itemKind string

const (
	itemKindFunctionCallOutput itemKind = "function_call_output"
	itemKindMessage            itemKind = "message"
	itemKindOther              itemKind = "other"
)

func parseItemKind(raw string) itemKind {
	switch raw {
	case "function_call_output":
		return itemKindFunctionCallOutput
	case "message":
		return itemKindMessage
	default:
		return itemKindOther
	}
}

type toolOutputItem struct {
	Kind   itemKind `json:"type"`
	CallID string   `json:"call_id"`
	Output string   `json:"output"`
}

type responseCreate struct {
	CallIDs []string `json:"call_ids"`
}

type clientEvent struct {
	action          string
	attach          *attachPayload
	voiceName       string
	session         *sessionPatch
	media           *mediaConfig
	binaryProtocol  binaryProtocol
	context         *clientContext
	micEnabled      bool
	chunkPlayed     *chunkRef
	playbackDone    *turnRef
	playbackStopped *struct {
		runID         string
		turnID        string
		playedAudioMs uint64
	}
	toolOutput     *toolOutputItem
	responseCreate *responseCreate
	append         *appendPayload
	delegationID   string
	videoSource    VideoSource
	videoEnabled   bool
}

func (e clientEvent) encode() string {
	var b []byte
	var err error
	switch e.action {
	case "attach_session":
		a := e.attach
		if a == nil {
			d := defaultAttachPayload()
			a = &d
		}
		var sid *string
		if a.SessionID != "" {
			s := a.SessionID
			sid = &s
		}
		b, err = json.Marshal(struct {
			Action      string         `json:"action"`
			SessionID   *string        `json:"session_id,omitempty"`
			MemoryScope MemoryScope    `json:"memory_scope"`
			Delegation  delegationWire `json:"delegation"`
		}{
			Action:      "attach_session",
			SessionID:   sid,
			MemoryScope: a.MemoryScope,
			Delegation:  delegationWire{Type: a.Delegation},
		})
	case "change_voice":
		b, err = json.Marshal(struct {
			Action    string `json:"action"`
			VoiceName string `json:"voice_name"`
		}{Action: "change_voice", VoiceName: e.voiceName})
	case "session.update":
		sp := sessionPatch{}
		if e.session != nil {
			sp = *e.session
		}
		b, err = json.Marshal(struct {
			Action  string       `json:"action"`
			Session sessionPatch `json:"session"`
		}{Action: "session.update", Session: sp})
	case "media.configure":
		mc := mediaConfig{}
		if e.media != nil {
			mc = *e.media
		}
		b, err = json.Marshal(struct {
			Action      string             `json:"action"`
			OutputAudio *outputAudio       `json:"output_audio,omitempty"`
			InputAudio  *inputAudio        `json:"input_audio,omitempty"`
			Playback    *playbackMode      `json:"playback,omitempty"`
			Profile     *AudioProfile      `json:"profile,omitempty"`
			VideoStream *VideoStreamConfig `json:"video_stream,omitempty"`
		}{
			Action:      "media.configure",
			OutputAudio: mc.OutputAudio,
			InputAudio:  mc.InputAudio,
			Playback:    mc.Playback,
			Profile:     mc.Profile,
			VideoStream: mc.VideoStream,
		})
	case "media.mode":
		b, err = json.Marshal(struct {
			Action         string         `json:"action"`
			BinaryProtocol binaryProtocol `json:"binary_protocol"`
		}{Action: "media.mode", BinaryProtocol: e.binaryProtocol})
	case "client_context.update":
		b, err = json.Marshal(struct {
			Action  string        `json:"action"`
			Context clientContext `json:"context"`
		}{Action: "client_context.update", Context: *e.context})
	case "mic_state":
		b, err = json.Marshal(struct {
			Action  string `json:"action"`
			Enabled bool   `json:"enabled"`
		}{Action: "mic_state", Enabled: e.micEnabled})
	case "playback.chunk.completed":
		b, err = json.Marshal(struct {
			Action  string `json:"action"`
			RunID   string `json:"run_id"`
			TurnID  string `json:"turn_id"`
			ChunkID string `json:"chunk_id"`
		}{
			Action:  "playback.chunk.completed",
			RunID:   e.chunkPlayed.RunID,
			TurnID:  e.chunkPlayed.TurnID,
			ChunkID: e.chunkPlayed.ChunkID,
		})
	case "playback.completed":
		b, err = json.Marshal(struct {
			Action string `json:"action"`
			RunID  string `json:"run_id"`
			TurnID string `json:"turn_id"`
		}{
			Action: "playback.completed",
			RunID:  e.playbackDone.RunID,
			TurnID: e.playbackDone.TurnID,
		})
	case "playback.stopped":
		b, err = json.Marshal(struct {
			Action        string `json:"action"`
			RunID         string `json:"run_id"`
			TurnID        string `json:"turn_id"`
			PlayedAudioMs uint64 `json:"played_audio_ms"`
		}{
			Action:        "playback.stopped",
			RunID:         e.playbackStopped.runID,
			TurnID:        e.playbackStopped.turnID,
			PlayedAudioMs: e.playbackStopped.playedAudioMs,
		})
	case "conversation.item.create":
		b, err = json.Marshal(struct {
			Action string         `json:"action"`
			Item   toolOutputItem `json:"item"`
		}{Action: "conversation.item.create", Item: *e.toolOutput})
	case "response.create":
		b, err = json.Marshal(struct {
			Action   string         `json:"action"`
			Response responseCreate `json:"response"`
		}{Action: "response.create", Response: *e.responseCreate})
	case "session.thinking.append", "session.commentary.append", "session.instructions.append":
		b, err = json.Marshal(struct {
			Action       string        `json:"action"`
			Content      string        `json:"content"`
			DelegationID *string       `json:"delegation_id"`
			EventID      *string       `json:"event_id,omitempty"`
			Status       *AppendStatus `json:"status,omitempty"`
		}{
			Action:       e.action,
			Content:      e.append.Content,
			DelegationID: e.append.DelegationID,
			EventID:      e.append.EventID,
			Status:       e.append.Status,
		})
	case "session.delegation.cancel":
		b, err = json.Marshal(struct {
			Action       string `json:"action"`
			DelegationID string `json:"delegation_id"`
		}{Action: "session.delegation.cancel", DelegationID: e.delegationID})
	case "video.state":
		b, err = json.Marshal(struct {
			Action  string      `json:"action"`
			Source  VideoSource `json:"source"`
			Enabled bool        `json:"enabled"`
		}{Action: "video.state", Source: e.videoSource, Enabled: e.videoEnabled})
	case "video.stream_focus":
		b, err = json.Marshal(struct {
			Action string      `json:"action"`
			Source VideoSource `json:"source"`
		}{Action: "video.stream_focus", Source: e.videoSource})
	default:
		panic(fmt.Sprintf("unknown MOSS client event action %q", e.action))
	}
	if err != nil {
		panic(fmt.Sprintf("MOSS client events have string keys and finite shapes: %v", err))
	}
	return string(b)
}

func (e clientEvent) check() error {
	switch e.action {
	case "change_voice":
		return limitChars("voice_name", e.voiceName, 1, IDBytes)
	case "session.update":
		if e.session != nil {
			return e.session.check()
		}
	case "media.configure":
		if e.media != nil {
			return e.media.check()
		}
	case "client_context.update":
		if e.context != nil {
			return limitChars("time_zone", e.context.TimeZone, 1, 64)
		}
	case "session.thinking.append", "session.commentary.append", "session.instructions.append":
		if e.append != nil {
			return e.append.check()
		}
	case "session.delegation.cancel":
		return limitBytes("delegation_id", len(e.delegationID), IDBytes)
	}
	return nil
}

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

// Inbound server event types (internal to package moss).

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
	videoStream *VideoStreamConfig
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

type inputTranscriptData struct {
	text string
	turn *string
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
}

type closingData struct {
	code      *string
	reason    *string
	reconnect *bool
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
	serverEventClosing
	serverEventError
)

type serverEvent struct {
	kind            serverEventKind
	attached        attachedData
	acknowledged    acknowledgedData
	mediaConfigured mediaConfiguredData
	inputTranscript inputTranscriptData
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
	closing         closingData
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
			kind: serverEventAttached,
			attached: attachedData{
				sessionID:   *payload.SessionID,
				memoryScope: scope,
				delegation:  del,
			},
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
				OutputAudio *outputAudio       `json:"output_audio"`
				InputAudio  *inputAudio        `json:"input_audio"`
				Playback    *playbackMode      `json:"playback"`
				Profile     *AudioProfile      `json:"profile"`
				VideoStream *VideoStreamConfig `json:"video_stream"`
				Error       json.RawMessage    `json:"error"`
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
				videoStream: payload.VideoStream,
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
			kind: serverEventResponseEnded,
			responseEnded: responseEndedData{
				runID:  payload.RunID,
				status: parseEndStatus(payload.Status),
			},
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
			kind: serverEventToolCall,
			toolCall: ToolCall{
				CallID:    *payload.CallID,
				Name:      *payload.Name,
				Arguments: *payload.Arguments,
			},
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
			},
		}, nil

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
			kind: serverEventError,
			errFrame: liveErrorFrameData{
				code:    liveWireErrorCode(*payload.Error.Code),
				message: payload.Error.Message,
			},
		}, nil

	default:
		return serverEvent{kind: serverEventUnknown}, nil
	}
}

func runeCount(s string) int {
	return utf8.RuneCountInString(s)
}

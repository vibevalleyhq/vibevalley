package moss

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// AudioProfile is the negotiated audio bitrate profile on media.configure / media.configured.
type AudioProfile string

const (
	AudioProfileDefault AudioProfile = "default"
	// AudioProfileLow enables low-bitrate Opus mode using MLD1 packet tables.
	AudioProfileLow AudioProfile = "low"
)

// VideoCodec is a supported realtime video codec negotiated via media.configure / media.configured.
type VideoCodec string

const (
	VideoCodecVP8  VideoCodec = "vp8"
	VideoCodecVP9  VideoCodec = "vp9"
	VideoCodecH264 VideoCodec = "h264"
)

// VideoStreamConfig specifies video stream parameters requested in media.configure
// and echoed in media.configured.
type VideoStreamConfig struct {
	Codec   VideoCodec `json:"codec"`
	Width   *uint32    `json:"width,omitempty"`
	Height  *uint32    `json:"height,omitempty"`
	FPS     *uint32    `json:"fps,omitempty"`
	Bitrate *uint32    `json:"bitrate,omitempty"`
}

// Check validates VideoStreamConfig against MOSS documented ranges.
func (c VideoStreamConfig) Check() error {
	if c.FPS != nil {
		if err := limitRangeUint32("video fps", *c.FPS, 1, 60); err != nil {
			return err
		}
	}
	if c.Width != nil {
		if err := limitRangeUint32("video width", *c.Width, 64, 3840); err != nil {
			return err
		}
	}
	if c.Height != nil {
		if err := limitRangeUint32("video height", *c.Height, 64, 2160); err != nil {
			return err
		}
	}
	return nil
}

// VideoControlFrame represents outbound video.state / video.stream_focus control frames.
type VideoControlFrame struct {
	Action  string      `json:"action"`
	Source  VideoSource `json:"source"`
	Enabled *bool       `json:"enabled,omitempty"`
}

// NewVideoStateFrame constructs a video.state control frame.
func NewVideoStateFrame(source VideoSource, enabled bool) VideoControlFrame {
	return VideoControlFrame{
		Action:  "video.state",
		Source:  source,
		Enabled: &enabled,
	}
}

// NewVideoStreamFocusFrame constructs a video.stream_focus control frame.
func NewVideoStreamFocusFrame(source VideoSource) VideoControlFrame {
	return VideoControlFrame{
		Action: "video.stream_focus",
		Source: source,
	}
}

// ToJSON encodes the VideoControlFrame as a JSON string.
func (f VideoControlFrame) ToJSON() string {
	b, err := json.Marshal(f)
	if err != nil {
		panic(fmt.Sprintf("video control frame serializes: %v", err))
	}
	return string(b)
}

// SandboxFileRef is one file reference submitted via session.files.attach.
type SandboxFileRef struct {
	FileID string  `json:"file_id"`
	Name   *string `json:"name,omitempty"`
	MIME   *string `json:"mime,omitempty"`
}

// ServerSandboxFrame represents outbound server-managed sandbox delegation control frames
// (delegation.type = server).
type ServerSandboxFrame struct {
	Action       string           `json:"action"`
	Files        []SandboxFileRef `json:"files,omitempty"`
	Objective    string           `json:"objective,omitempty"`
	EventID      *string          `json:"event_id,omitempty"`
	DelegationID string           `json:"delegation_id,omitempty"`
}

// NewFilesAttachFrame constructs a session.files.attach frame.
func NewFilesAttachFrame(files []SandboxFileRef) ServerSandboxFrame {
	if files == nil {
		files = []SandboxFileRef{}
	}
	return ServerSandboxFrame{
		Action: "session.files.attach",
		Files:  files,
	}
}

// NewDelegationSubmitFrame constructs a session.delegation.submit frame.
func NewDelegationSubmitFrame(objective string, eventID *string) ServerSandboxFrame {
	return ServerSandboxFrame{
		Action:    "session.delegation.submit",
		Objective: objective,
		EventID:   eventID,
	}
}

// NewDelegationListFrame constructs a session.delegation.list frame.
func NewDelegationListFrame() ServerSandboxFrame {
	return ServerSandboxFrame{
		Action: "session.delegation.list",
	}
}

// NewDelegationCancelFrame constructs a session.delegation.cancel frame.
func NewDelegationCancelFrame(delegationID string) ServerSandboxFrame {
	return ServerSandboxFrame{
		Action:       "session.delegation.cancel",
		DelegationID: delegationID,
	}
}

// ToJSON encodes the ServerSandboxFrame as a JSON string.
func (f ServerSandboxFrame) ToJSON() string {
	switch f.Action {
	case "session.files.attach":
		files := f.Files
		if files == nil {
			files = []SandboxFileRef{}
		}
		b, err := json.Marshal(struct {
			Action string           `json:"action"`
			Files  []SandboxFileRef `json:"files"`
		}{Action: f.Action, Files: files})
		if err != nil {
			panic(fmt.Sprintf("server sandbox frame serializes: %v", err))
		}
		return string(b)
	case "session.delegation.submit":
		b, err := json.Marshal(struct {
			Action    string  `json:"action"`
			Objective string  `json:"objective"`
			EventID   *string `json:"event_id,omitempty"`
		}{Action: f.Action, Objective: f.Objective, EventID: f.EventID})
		if err != nil {
			panic(fmt.Sprintf("server sandbox frame serializes: %v", err))
		}
		return string(b)
	case "session.delegation.list":
		return `{"action":"session.delegation.list"}`
	case "session.delegation.cancel":
		b, err := json.Marshal(struct {
			Action       string `json:"action"`
			DelegationID string `json:"delegation_id"`
		}{Action: f.Action, DelegationID: f.DelegationID})
		if err != nil {
			panic(fmt.Sprintf("server sandbox frame serializes: %v", err))
		}
		return string(b)
	default:
		b, err := json.Marshal(f)
		if err != nil {
			panic(fmt.Sprintf("server sandbox frame serializes: %v", err))
		}
		return string(b)
	}
}

// ServerDelegationSnapshot holds the status of one server-managed delegation.
type ServerDelegationSnapshot struct {
	DelegationID  string  `json:"delegation_id"`
	Status        string  `json:"status"`
	Objective     *string `json:"objective,omitempty"`
	Progress      *string `json:"progress,omitempty"`
	Summary       *string `json:"summary,omitempty"`
	HeartbeatAtMs *uint64 `json:"heartbeat_at_ms,omitempty"`
}

// ServerSandboxEventKind identifies the variant of a decoded ServerSandboxEvent.
type ServerSandboxEventKind string

const (
	ServerSandboxEventFilesAttached       ServerSandboxEventKind = "session.files.attached"
	ServerSandboxEventDelegationSubmitted ServerSandboxEventKind = "session.delegation.submitted"
	ServerSandboxEventDelegationListed    ServerSandboxEventKind = "session.delegation.listed"
	ServerSandboxEventDelegationUpdated   ServerSandboxEventKind = "session.delegation.updated"
)

// ServerSandboxEvent represents inbound server-managed sandbox events.
type ServerSandboxEvent struct {
	Kind          ServerSandboxEventKind
	Files         []SandboxFileRef
	DelegationID  string
	ClientEventID *string
	Delegations   []ServerDelegationSnapshot
	Updated       *ServerDelegationSnapshot
}

type rawActionDataEnvelope struct {
	Action string          `json:"action"`
	Data   json.RawMessage `json:"data"`
}

// DecodeServerSandboxEvent decodes one inbound server-managed sandbox event frame.
func DecodeServerSandboxEvent(raw string) (ServerSandboxEvent, error) {
	var env rawActionDataEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return ServerSandboxEvent{}, err
	}
	if len(env.Data) == 0 {
		return ServerSandboxEvent{}, fmt.Errorf("missing data field for action %q", env.Action)
	}
	switch ServerSandboxEventKind(env.Action) {
	case ServerSandboxEventFilesAttached:
		var payload struct {
			Files []SandboxFileRef `json:"files"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return ServerSandboxEvent{}, err
		}
		return ServerSandboxEvent{
			Kind:  ServerSandboxEventFilesAttached,
			Files: payload.Files,
		}, nil
	case ServerSandboxEventDelegationSubmitted:
		var payload struct {
			DelegationID  *string `json:"delegation_id"`
			ClientEventID *string `json:"client_event_id"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return ServerSandboxEvent{}, err
		}
		if payload.DelegationID == nil {
			return ServerSandboxEvent{}, fmt.Errorf("missing delegation_id in %q", env.Action)
		}
		return ServerSandboxEvent{
			Kind:          ServerSandboxEventDelegationSubmitted,
			DelegationID:  *payload.DelegationID,
			ClientEventID: payload.ClientEventID,
		}, nil
	case ServerSandboxEventDelegationListed:
		var payload struct {
			Delegations []ServerDelegationSnapshot `json:"delegations"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return ServerSandboxEvent{}, err
		}
		return ServerSandboxEvent{
			Kind:        ServerSandboxEventDelegationListed,
			Delegations: payload.Delegations,
		}, nil
	case ServerSandboxEventDelegationUpdated:
		var payload struct {
			DelegationID  *string `json:"delegation_id"`
			Status        *string `json:"status"`
			Objective     *string `json:"objective"`
			Progress      *string `json:"progress"`
			Summary       *string `json:"summary"`
			HeartbeatAtMs *uint64 `json:"heartbeat_at_ms"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return ServerSandboxEvent{}, err
		}
		if payload.DelegationID == nil || payload.Status == nil {
			return ServerSandboxEvent{}, fmt.Errorf("missing delegation_id or status in %q", env.Action)
		}
		snap := ServerDelegationSnapshot{
			DelegationID:  *payload.DelegationID,
			Status:        *payload.Status,
			Objective:     payload.Objective,
			Progress:      payload.Progress,
			Summary:       payload.Summary,
			HeartbeatAtMs: payload.HeartbeatAtMs,
		}
		return ServerSandboxEvent{
			Kind:    ServerSandboxEventDelegationUpdated,
			Updated: &snap,
		}, nil
	default:
		return ServerSandboxEvent{}, fmt.Errorf("unknown server sandbox action %q", env.Action)
	}
}

// InterpretEndpoint builds simultaneous interpretation WebSocket URLs
// (wss://api.mosi.cn/v1/realtime/interpret).
type InterpretEndpoint struct {
	Model         LiveModel
	Source        string
	Target        string
	Bidirectional bool
	Voice         string
}

// NewInterpretEndpoint constructs an InterpretEndpoint.
func NewInterpretEndpoint(model LiveModel, source, target string) InterpretEndpoint {
	return InterpretEndpoint{
		Model:  model,
		Source: source,
		Target: target,
	}
}

// WithBidirectional sets bidirectional interpretation mode.
func (e InterpretEndpoint) WithBidirectional(bidirectional bool) InterpretEndpoint {
	e.Bidirectional = bidirectional
	return e
}

// WithVoice sets the interpretation voice name.
func (e InterpretEndpoint) WithVoice(voice string) InterpretEndpoint {
	e.Voice = voice
	return e
}

// URL validates language codes and builds the interpretation endpoint URL with ordered query parameters.
func (e InterpretEndpoint) URL() (string, error) {
	if err := limitChars("interpret source language", e.Source, 2, 32); err != nil {
		return "", err
	}
	if err := limitChars("interpret target language", e.Target, 2, 32); err != nil {
		return "", err
	}
	if !e.Model.Valid() {
		return "", UnknownModel{Raw: string(e.Model)}
	}
	var pairs []string
	pairs = append(pairs, "model="+url.QueryEscape(e.Model.String()))
	pairs = append(pairs, "source="+url.QueryEscape(e.Source))
	pairs = append(pairs, "target="+url.QueryEscape(e.Target))
	if e.Bidirectional {
		pairs = append(pairs, "bidirectional=true")
	}
	if strings.TrimSpace(e.Voice) != "" {
		pairs = append(pairs, "voice="+url.QueryEscape(e.Voice))
	}
	return LiveURL + "/interpret?" + strings.Join(pairs, "&"), nil
}

// InterpretEventKind identifies the variant of a decoded InterpretEvent.
type InterpretEventKind string

const (
	InterpretEventStableText InterpretEventKind = "stable_text"
	InterpretEventSourceTurn InterpretEventKind = "source_turn"
	InterpretEventError      InterpretEventKind = "error"
	InterpretEventClosing    InterpretEventKind = "session.closing"
)

// InterpretEvent is a streamlined event emitted by /v1/realtime/interpret.
type InterpretEvent struct {
	Kind    InterpretEventKind
	Text    string
	TurnID  *string
	Lang    *string
	IsFinal bool
	Code    *string
	Message *string
	Reason  *string
}

// DecodeInterpretEvent decodes one inbound /v1/realtime/interpret JSON text frame.
func DecodeInterpretEvent(raw string) (InterpretEvent, error) {
	var env rawActionDataEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return InterpretEvent{}, err
	}
	if len(env.Data) == 0 {
		return InterpretEvent{}, fmt.Errorf("missing data field for interpret action %q", env.Action)
	}
	switch InterpretEventKind(env.Action) {
	case InterpretEventStableText:
		var payload struct {
			Text   *string `json:"text"`
			TurnID *string `json:"turn_id"`
			Lang   *string `json:"lang"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return InterpretEvent{}, err
		}
		if payload.Text == nil {
			return InterpretEvent{}, fmt.Errorf("missing text in stable_text")
		}
		return InterpretEvent{
			Kind:   InterpretEventStableText,
			Text:   *payload.Text,
			TurnID: payload.TurnID,
			Lang:   payload.Lang,
		}, nil
	case InterpretEventSourceTurn:
		var payload struct {
			Text    *string `json:"text"`
			TurnID  *string `json:"turn_id"`
			IsFinal bool    `json:"is_final"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return InterpretEvent{}, err
		}
		if payload.Text == nil {
			return InterpretEvent{}, fmt.Errorf("missing text in source_turn")
		}
		return InterpretEvent{
			Kind:    InterpretEventSourceTurn,
			Text:    *payload.Text,
			TurnID:  payload.TurnID,
			IsFinal: payload.IsFinal,
		}, nil
	case InterpretEventError:
		var payload struct {
			Code    *string `json:"code"`
			Message *string `json:"message"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return InterpretEvent{}, err
		}
		return InterpretEvent{
			Kind:    InterpretEventError,
			Code:    payload.Code,
			Message: payload.Message,
		}, nil
	case InterpretEventClosing:
		var payload struct {
			Code   *string `json:"code"`
			Reason *string `json:"reason"`
		}
		if err := json.Unmarshal(env.Data, &payload); err != nil {
			return InterpretEvent{}, err
		}
		return InterpretEvent{
			Kind:   InterpretEventClosing,
			Code:   payload.Code,
			Reason: payload.Reason,
		}, nil
	default:
		return InterpretEvent{}, fmt.Errorf("unknown interpret action %q", env.Action)
	}
}

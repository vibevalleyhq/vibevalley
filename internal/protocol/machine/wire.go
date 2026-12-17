package machine

import (
	"bytes"
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

var _ = bytes.TrimSpace

type MachineInputKind string

const (
	MachineInputKindPrompt    MachineInputKind = "prompt"
	MachineInputKindSteer     MachineInputKind = "steer"
	MachineInputKindQueue     MachineInputKind = "queue"
	MachineInputKindAbort     MachineInputKind = "abort"
	MachineInputKindSetConfig MachineInputKind = "setConfig"
	MachineInputKindDispose   MachineInputKind = "dispose"
)

var AllMachineInputKinds = []MachineInputKind{
	MachineInputKindPrompt,
	MachineInputKindSteer,
	MachineInputKindQueue,
	MachineInputKindAbort,
	MachineInputKindSetConfig,
	MachineInputKindDispose,
}

func ParseMachineInputKind(s string) (MachineInputKind, bool) {
	return protocol.ParseWireEnum(s, AllMachineInputKinds)
}

func (k *MachineInputKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "MachineInputKind", ParseMachineInputKind, k)
}

type MachineHello struct {
	MachineId string                           `json:"machineId"`
	Name      string                           `json:"name"`
	Platform  protocol.MachinePlatform         `json:"platform"`
	Ephemeral bool                             `json:"ephemeral"`
	Runtimes  []protocol.MachineRuntimeSummary `json:"runtimes"`
}

func (h MachineHello) MarshalJSON() ([]byte, error) {
	type alias MachineHello
	cp := alias(h)
	cp.Runtimes = protocol.NonNilSlice(cp.Runtimes)
	return json.Marshal(cp)
}

type MachineHelloAck struct {
	MachineId     string `json:"machineId"`
	ServerVersion string `json:"serverVersion"`
	HeartbeatMs   uint64 `json:"heartbeatMs"`
}

type MachineInventory struct {
	MachineId string                           `json:"machineId"`
	Runtimes  []protocol.MachineRuntimeSummary `json:"runtimes"`
}

func (i MachineInventory) MarshalJSON() ([]byte, error) {
	type alias MachineInventory
	cp := alias(i)
	cp.Runtimes = protocol.NonNilSlice(cp.Runtimes)
	return json.Marshal(cp)
}

type MachinePing struct {
	Ts int64 `json:"ts"`
}

type MachinePong struct {
	Ts int64 `json:"ts"`
}

type MachineSessionOpen struct {
	RequestId       string            `json:"requestId"`
	SessionId       string            `json:"sessionId"`
	RuntimeId       string            `json:"runtimeId"`
	RepoRef         *string           `json:"repoRef,omitempty"`
	Workdir         *string           `json:"workdir,omitempty"`
	SystemPrompt    *string           `json:"systemPrompt,omitempty"`
	Model           *string           `json:"model,omitempty"`
	Effort          *string           `json:"effort,omitempty"`
	McpSessionToken *string           `json:"mcpSessionToken,omitempty"`
	Env             map[string]string `json:"env"`
}

func (o MachineSessionOpen) MarshalJSON() ([]byte, error) {
	type alias MachineSessionOpen
	cp := alias(o)
	cp.Env = protocol.NonNilMap(cp.Env)
	return json.Marshal(cp)
}

type MachineSessionOpened struct {
	RequestId string  `json:"requestId"`
	SessionId string  `json:"sessionId"`
	Ok        bool    `json:"ok"`
	Workdir   *string `json:"workdir,omitempty"`
	Error     *string `json:"error,omitempty"`
}

type MachineSessionInput struct {
	RequestId string           `json:"requestId"`
	SessionId string           `json:"sessionId"`
	InputId   string           `json:"inputId"`
	Kind      MachineInputKind `json:"kind"`
	Text      *string          `json:"text,omitempty"`
	Model     *string          `json:"model,omitempty"`
	Effort    *string          `json:"effort,omitempty"`
}

type MachineSessionAck struct {
	RequestId string  `json:"requestId"`
	SessionId string  `json:"sessionId"`
	InputId   string  `json:"inputId"`
	Ok        bool    `json:"ok"`
	Error     *string `json:"error,omitempty"`
}

type MachineRespondPayloadKind string

const (
	MachineRespondPayloadKindPermissionAllowOnce   MachineRespondPayloadKind = "permission_allow_once"
	MachineRespondPayloadKindPermissionAllowAlways MachineRespondPayloadKind = "permission_allow_always"
	MachineRespondPayloadKindPermissionDeny        MachineRespondPayloadKind = "permission_deny"
	MachineRespondPayloadKindInteractionSelect     MachineRespondPayloadKind = "interaction_select"
	MachineRespondPayloadKindInteractionSelectMany MachineRespondPayloadKind = "interaction_select_many"
	MachineRespondPayloadKindInteractionCustom     MachineRespondPayloadKind = "interaction_custom"
	MachineRespondPayloadKindInteractionCancel     MachineRespondPayloadKind = "interaction_cancel"
)

// MachineRespondPayload is a lossless permission or interaction decision forwarded over `/api/v1/machine/ws`.
// Internally tagged by "kind" with snake_case variant names and snake_case field names matching Rust serde.
type MachineRespondPayload struct {
	Kind      MachineRespondPayloadKind `json:"kind"`
	Message   *string                   `json:"message,omitempty"`
	OptionId  string                    `json:"option_id,omitempty"`
	OptionIds []string                  `json:"option_ids,omitempty"`
	Text      string                    `json:"text,omitempty"`
}

func MachineRespondPermissionAllowOnce() MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindPermissionAllowOnce}
}

func MachineRespondPermissionAllowAlways() MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindPermissionAllowAlways}
}

func MachineRespondPermissionDeny(message *string) MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindPermissionDeny, Message: message}
}

func MachineRespondInteractionSelect(optionId string) MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindInteractionSelect, OptionId: optionId}
}

func MachineRespondInteractionSelectMany(optionIds []string) MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindInteractionSelectMany, OptionIds: optionIds}
}

func MachineRespondInteractionCustom(text string) MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindInteractionCustom, Text: text}
}

func MachineRespondInteractionCancel() MachineRespondPayload {
	return MachineRespondPayload{Kind: MachineRespondPayloadKindInteractionCancel}
}

func (p MachineRespondPayload) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case MachineRespondPayloadKindPermissionAllowOnce,
		MachineRespondPayloadKindPermissionAllowAlways,
		MachineRespondPayloadKindInteractionCancel:
		return protocol.MarshalTagOnly("kind", p.Kind)
	case MachineRespondPayloadKindPermissionDeny:
		return protocol.MarshalTaggedValue("kind", p.Kind, struct {
			Message *string `json:"message,omitempty"`
		}{p.Message})
	case MachineRespondPayloadKindInteractionSelect:
		return protocol.MarshalTaggedValue("kind", p.Kind, struct {
			OptionId string `json:"option_id"`
		}{p.OptionId})
	case MachineRespondPayloadKindInteractionSelectMany:
		return protocol.MarshalTaggedValue("kind", p.Kind, struct {
			OptionIds []string `json:"option_ids"`
		}{protocol.NonNilSlice(p.OptionIds)})
	case MachineRespondPayloadKindInteractionCustom:
		return protocol.MarshalTaggedValue("kind", p.Kind, struct {
			Text string `json:"text"`
		}{p.Text})
	default:
		return nil, fmt.Errorf("MachineRespondPayload: unknown kind %q", p.Kind)
	}
}

func (p *MachineRespondPayload) UnmarshalJSON(data []byte) error {
	type alias MachineRespondPayload
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case MachineRespondPayloadKindPermissionAllowOnce,
		MachineRespondPayloadKindPermissionAllowAlways,
		MachineRespondPayloadKindInteractionCancel:
		*p = MachineRespondPayload{Kind: raw.Kind}
	case MachineRespondPayloadKindPermissionDeny:
		*p = MachineRespondPayload{Kind: raw.Kind, Message: raw.Message}
	case MachineRespondPayloadKindInteractionSelect:
		*p = MachineRespondPayload{Kind: raw.Kind, OptionId: raw.OptionId}
	case MachineRespondPayloadKindInteractionSelectMany:
		*p = MachineRespondPayload{Kind: raw.Kind, OptionIds: raw.OptionIds}
	case MachineRespondPayloadKindInteractionCustom:
		*p = MachineRespondPayload{Kind: raw.Kind, Text: raw.Text}
	default:
		return fmt.Errorf("MachineRespondPayload: unknown kind %q", raw.Kind)
	}
	return nil
}

type MachineSessionRespond struct {
	RequestId string                `json:"requestId"`
	SessionId string                `json:"sessionId"`
	TargetId  string                `json:"targetId"`
	Decision  MachineRespondPayload `json:"decision"`
}

type MachineSessionAttach struct {
	RequestId string `json:"requestId"`
	SessionId string `json:"sessionId"`
	AfterSeq  uint64 `json:"afterSeq"`
}

type MachineSessionEvent struct {
	SessionId string `json:"sessionId"`
	Seq       uint64 `json:"seq"`
	At        int64  `json:"at"`
	EventJson string `json:"eventJson"`
	Terminal  bool   `json:"terminal"`
}

type MachineSessionRecord struct {
	SessionId  string `json:"sessionId"`
	Seq        uint64 `json:"seq"`
	RecordJson string `json:"recordJson"`
}

type MachineMcpRequest struct {
	RequestId    string `json:"requestId"`
	SessionId    string `json:"sessionId"`
	SessionToken string `json:"sessionToken"`
	Method       string `json:"method"`
	Path         string `json:"path"`
	Body         string `json:"body"`
}

type MachineMcpResponse struct {
	RequestId   string `json:"requestId"`
	Status      uint16 `json:"status"`
	ContentType string `json:"contentType"`
	Body        string `json:"body"`
}

type MachineAttachmentFetch struct {
	RequestId    string `json:"requestId"`
	AttachmentId string `json:"attachmentId"`
}

type MachineAttachmentData struct {
	RequestId string  `json:"requestId"`
	Ok        bool    `json:"ok"`
	Mime      *string `json:"mime,omitempty"`
	BytesB64  *string `json:"bytesB64,omitempty"`
	Error     *string `json:"error,omitempty"`
}

type MachineWireError struct {
	RequestId *string `json:"requestId,omitempty"`
	Code      string  `json:"code"`
	Message   string  `json:"message"`
}

type MachineExec struct {
	RequestId string  `json:"requestId"`
	Command   string  `json:"command"`
	Cwd       *string `json:"cwd,omitempty"`
	TimeoutMs *int64  `json:"timeoutMs,omitempty"`
}

type MachineExecResult struct {
	RequestId  string  `json:"requestId"`
	Ok         bool    `json:"ok"`
	Cwd        string  `json:"cwd,omitempty"`
	Stdout     string  `json:"stdout,omitempty"`
	Stderr     string  `json:"stderr,omitempty"`
	ExitCode   int     `json:"exitCode"`
	DurationMs int64   `json:"durationMs"`
	TimedOut   bool    `json:"timedOut,omitempty"`
	Truncated  bool    `json:"truncated,omitempty"`
	Error      *string `json:"error,omitempty"`
}

type MachineWireFrameType string

const (
	MachineWireFrameTypeMachineHello           MachineWireFrameType = "machine.hello"
	MachineWireFrameTypeMachineHelloAck        MachineWireFrameType = "machine.helloAck"
	MachineWireFrameTypeMachineInventory       MachineWireFrameType = "machine.inventory"
	MachineWireFrameTypeMachinePing            MachineWireFrameType = "machine.ping"
	MachineWireFrameTypeMachinePong            MachineWireFrameType = "machine.pong"
	MachineWireFrameTypeMachineSessionOpen     MachineWireFrameType = "session.open"
	MachineWireFrameTypeMachineSessionOpened   MachineWireFrameType = "session.opened"
	MachineWireFrameTypeMachineSessionInput    MachineWireFrameType = "session.input"
	MachineWireFrameTypeMachineSessionAck      MachineWireFrameType = "session.ack"
	MachineWireFrameTypeMachineSessionRespond  MachineWireFrameType = "session.respond"
	MachineWireFrameTypeMachineSessionAttach   MachineWireFrameType = "session.attach"
	MachineWireFrameTypeMachineSessionEvent    MachineWireFrameType = "session.event"
	MachineWireFrameTypeMachineSessionRecord   MachineWireFrameType = "session.record"
	MachineWireFrameTypeMachineMcpRequest      MachineWireFrameType = "mcp.request"
	MachineWireFrameTypeMachineMcpResponse     MachineWireFrameType = "mcp.response"
	MachineWireFrameTypeMachineAttachmentFetch MachineWireFrameType = "attachment.fetch"
	MachineWireFrameTypeMachineAttachmentData  MachineWireFrameType = "attachment.data"
	MachineWireFrameTypeMachineExec            MachineWireFrameType = "machine.exec"
	MachineWireFrameTypeMachineExecResult      MachineWireFrameType = "machine.execResult"
	MachineWireFrameTypeMachineWireError       MachineWireFrameType = "error"
)

// MachineWireFrame is the bidirectional WebSocket wire frame for `/api/v1/machine/ws`, internally tagged by "type".
type MachineWireFrame struct {
	Type                   MachineWireFrameType    `json:"type"`
	MachineHello           *MachineHello           `json:"-"`
	MachineHelloAck        *MachineHelloAck        `json:"-"`
	MachineInventory       *MachineInventory       `json:"-"`
	MachinePing            *MachinePing            `json:"-"`
	MachinePong            *MachinePong            `json:"-"`
	MachineSessionOpen     *MachineSessionOpen     `json:"-"`
	MachineSessionOpened   *MachineSessionOpened   `json:"-"`
	MachineSessionInput    *MachineSessionInput    `json:"-"`
	MachineSessionAck      *MachineSessionAck      `json:"-"`
	MachineSessionRespond  *MachineSessionRespond  `json:"-"`
	MachineSessionAttach   *MachineSessionAttach   `json:"-"`
	MachineSessionEvent    *MachineSessionEvent    `json:"-"`
	MachineSessionRecord   *MachineSessionRecord   `json:"-"`
	MachineMcpRequest      *MachineMcpRequest      `json:"-"`
	MachineMcpResponse     *MachineMcpResponse     `json:"-"`
	MachineAttachmentFetch *MachineAttachmentFetch `json:"-"`
	MachineAttachmentData  *MachineAttachmentData  `json:"-"`
	MachineExec            *MachineExec            `json:"-"`
	MachineExecResult      *MachineExecResult      `json:"-"`
	MachineWireError       *MachineWireError       `json:"-"`
}

func (f MachineWireFrame) MarshalJSON() ([]byte, error) {
	switch f.Type {
	case MachineWireFrameTypeMachineHello:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineHello)
	case MachineWireFrameTypeMachineHelloAck:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineHelloAck)
	case MachineWireFrameTypeMachineInventory:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineInventory)
	case MachineWireFrameTypeMachinePing:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachinePing)
	case MachineWireFrameTypeMachinePong:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachinePong)
	case MachineWireFrameTypeMachineSessionOpen:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionOpen)
	case MachineWireFrameTypeMachineSessionOpened:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionOpened)
	case MachineWireFrameTypeMachineSessionInput:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionInput)
	case MachineWireFrameTypeMachineSessionAck:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionAck)
	case MachineWireFrameTypeMachineSessionRespond:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionRespond)
	case MachineWireFrameTypeMachineSessionAttach:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionAttach)
	case MachineWireFrameTypeMachineSessionEvent:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionEvent)
	case MachineWireFrameTypeMachineSessionRecord:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineSessionRecord)
	case MachineWireFrameTypeMachineMcpRequest:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineMcpRequest)
	case MachineWireFrameTypeMachineMcpResponse:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineMcpResponse)
	case MachineWireFrameTypeMachineAttachmentFetch:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineAttachmentFetch)
	case MachineWireFrameTypeMachineAttachmentData:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineAttachmentData)
	case MachineWireFrameTypeMachineExec:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineExec)
	case MachineWireFrameTypeMachineExecResult:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineExecResult)
	case MachineWireFrameTypeMachineWireError:
		return protocol.MarshalTagged("MachineWireFrame", "type", f.Type, f.MachineWireError)
	default:
		return nil, fmt.Errorf("MachineWireFrame: unknown type %q", f.Type)
	}
}

func (f *MachineWireFrame) UnmarshalJSON(data []byte) error {
	t, err := protocol.UnmarshalTypeTag[MachineWireFrameType](data)
	if err != nil {
		return err
	}
	*f = MachineWireFrame{Type: t}
	switch t {
	case MachineWireFrameTypeMachineHello:
		return protocol.UnmarshalTagged(data, &f.MachineHello)
	case MachineWireFrameTypeMachineHelloAck:
		return protocol.UnmarshalTagged(data, &f.MachineHelloAck)
	case MachineWireFrameTypeMachineInventory:
		return protocol.UnmarshalTagged(data, &f.MachineInventory)
	case MachineWireFrameTypeMachinePing:
		return protocol.UnmarshalTagged(data, &f.MachinePing)
	case MachineWireFrameTypeMachinePong:
		return protocol.UnmarshalTagged(data, &f.MachinePong)
	case MachineWireFrameTypeMachineSessionOpen:
		return protocol.UnmarshalTagged(data, &f.MachineSessionOpen)
	case MachineWireFrameTypeMachineSessionOpened:
		return protocol.UnmarshalTagged(data, &f.MachineSessionOpened)
	case MachineWireFrameTypeMachineSessionInput:
		return protocol.UnmarshalTagged(data, &f.MachineSessionInput)
	case MachineWireFrameTypeMachineSessionAck:
		return protocol.UnmarshalTagged(data, &f.MachineSessionAck)
	case MachineWireFrameTypeMachineSessionRespond:
		return protocol.UnmarshalTagged(data, &f.MachineSessionRespond)
	case MachineWireFrameTypeMachineSessionAttach:
		return protocol.UnmarshalTagged(data, &f.MachineSessionAttach)
	case MachineWireFrameTypeMachineSessionEvent:
		return protocol.UnmarshalTagged(data, &f.MachineSessionEvent)
	case MachineWireFrameTypeMachineSessionRecord:
		return protocol.UnmarshalTagged(data, &f.MachineSessionRecord)
	case MachineWireFrameTypeMachineMcpRequest:
		return protocol.UnmarshalTagged(data, &f.MachineMcpRequest)
	case MachineWireFrameTypeMachineMcpResponse:
		return protocol.UnmarshalTagged(data, &f.MachineMcpResponse)
	case MachineWireFrameTypeMachineAttachmentFetch:
		return protocol.UnmarshalTagged(data, &f.MachineAttachmentFetch)
	case MachineWireFrameTypeMachineAttachmentData:
		return protocol.UnmarshalTagged(data, &f.MachineAttachmentData)
	case MachineWireFrameTypeMachineExec:
		return protocol.UnmarshalTagged(data, &f.MachineExec)
	case MachineWireFrameTypeMachineExecResult:
		return protocol.UnmarshalTagged(data, &f.MachineExecResult)
	case MachineWireFrameTypeMachineWireError:
		return protocol.UnmarshalTagged(data, &f.MachineWireError)
	default:
		return fmt.Errorf("MachineWireFrame: unknown type %q", t)
	}
}

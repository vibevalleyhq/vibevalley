package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

// LocalMachineId is the machine id for the execution host co-located in the control plane process.
const LocalMachineId = "local"

type MachinePlatform string

const (
	MachinePlatformMacos     MachinePlatform = "macos"
	MachinePlatformLinux     MachinePlatform = "linux"
	MachinePlatformContainer MachinePlatform = "container"
	MachinePlatformOther     MachinePlatform = "other"
)

var AllMachinePlatforms = []MachinePlatform{
	MachinePlatformMacos,
	MachinePlatformLinux,
	MachinePlatformContainer,
	MachinePlatformOther,
}

func ParseMachinePlatform(s string) (MachinePlatform, bool) {
	switch MachinePlatform(s) {
	case MachinePlatformMacos, MachinePlatformLinux, MachinePlatformContainer, MachinePlatformOther:
		return MachinePlatform(s), true
	default:
		return "", false
	}
}

func (p *MachinePlatform) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MachinePlatform", ParseMachinePlatform, p)
}

type MachineStatus string

const (
	MachineStatusOnline   MachineStatus = "online"
	MachineStatusOffline  MachineStatus = "offline"
	MachineStatusDraining MachineStatus = "draining"
)

var AllMachineStatuses = []MachineStatus{
	MachineStatusOnline,
	MachineStatusOffline,
	MachineStatusDraining,
}

func ParseMachineStatus(s string) (MachineStatus, bool) {
	switch MachineStatus(s) {
	case MachineStatusOnline, MachineStatusOffline, MachineStatusDraining:
		return MachineStatus(s), true
	default:
		return "", false
	}
}

func (s *MachineStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MachineStatus", ParseMachineStatus, s)
}

type RuntimeRefParseErrorKind string

const (
	RuntimeRefParseErrorInvalidFormat  RuntimeRefParseErrorKind = "invalid_format"
	RuntimeRefParseErrorEmptyMachineId RuntimeRefParseErrorKind = "empty_machine_id"
	RuntimeRefParseErrorEmptyRuntimeId RuntimeRefParseErrorKind = "empty_runtime_id"
)

type RuntimeRefParseError struct {
	Kind RuntimeRefParseErrorKind
	Raw  string
}

func (e *RuntimeRefParseError) Error() string {
	switch e.Kind {
	case RuntimeRefParseErrorEmptyMachineId:
		return fmt.Sprintf("runtime ref `%s` has an empty machine_id", e.Raw)
	case RuntimeRefParseErrorEmptyRuntimeId:
		return fmt.Sprintf("runtime ref `%s` has an empty runtime_id", e.Raw)
	default:
		return fmt.Sprintf("runtime ref `%s` must be formatted as `<machine_id>/<runtime_id>`", e.Raw)
	}
}

// RuntimeRef is a composite routing target `<machine_id>/<runtime_id>`.
type RuntimeRef struct {
	MachineId string `json:"machineId"`
	RuntimeId string `json:"runtimeId"`
}

func NewRuntimeRef(machineId, runtimeId string) RuntimeRef {
	return RuntimeRef{MachineId: machineId, RuntimeId: runtimeId}
}

func LocalRuntimeRef(runtimeId string) RuntimeRef {
	return NewRuntimeRef(LocalMachineId, runtimeId)
}

func ParseRuntimeRef(raw string) (RuntimeRef, error) {
	machineId, runtimeId, ok := strings.Cut(raw, "/")
	if !ok || strings.Contains(runtimeId, "/") {
		return RuntimeRef{}, &RuntimeRefParseError{Kind: RuntimeRefParseErrorInvalidFormat, Raw: raw}
	}
	machineId = strings.TrimSpace(machineId)
	runtimeId = strings.TrimSpace(runtimeId)
	if machineId == "" {
		return RuntimeRef{}, &RuntimeRefParseError{Kind: RuntimeRefParseErrorEmptyMachineId, Raw: raw}
	}
	if runtimeId == "" {
		return RuntimeRef{}, &RuntimeRefParseError{Kind: RuntimeRefParseErrorEmptyRuntimeId, Raw: raw}
	}
	return RuntimeRef{MachineId: machineId, RuntimeId: runtimeId}, nil
}

func (r RuntimeRef) IsLocal() bool  { return r.MachineId == LocalMachineId }
func (r RuntimeRef) String() string { return r.MachineId + "/" + r.RuntimeId }

type MachineRuntimeSummary struct {
	Id           string              `json:"id"`
	Label        string              `json:"label"`
	Models       []ModelEntry        `json:"models"`
	Capabilities []RuntimeCapability `json:"capabilities"`
	Available    bool                `json:"available"`
}

func (s MachineRuntimeSummary) MarshalJSON() ([]byte, error) {
	type alias MachineRuntimeSummary
	cp := alias(s)
	cp.Models = NonNilSlice(cp.Models)
	cp.Capabilities = NonNilSlice(cp.Capabilities)
	return json.Marshal(cp)
}

type MachineInfo struct {
	Id         string                  `json:"id"`
	Name       string                  `json:"name"`
	Platform   MachinePlatform         `json:"platform"`
	Status     MachineStatus           `json:"status"`
	Here       bool                    `json:"here"`
	Ephemeral  bool                    `json:"ephemeral"`
	JoinedAt   int64                   `json:"joinedAt"`
	LastSeenAt *int64                  `json:"lastSeenAt,omitempty"`
	Runtimes   []MachineRuntimeSummary `json:"runtimes"`
}

func (m MachineInfo) MarshalJSON() ([]byte, error) {
	type alias MachineInfo
	cp := alias(m)
	cp.Runtimes = NonNilSlice(cp.Runtimes)
	return json.Marshal(cp)
}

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
	switch MachineInputKind(s) {
	case MachineInputKindPrompt,
		MachineInputKindSteer,
		MachineInputKindQueue,
		MachineInputKindAbort,
		MachineInputKindSetConfig,
		MachineInputKindDispose:
		return MachineInputKind(s), true
	default:
		return "", false
	}
}

func (k *MachineInputKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MachineInputKind", ParseMachineInputKind, k)
}

type MachineHello struct {
	MachineId string                  `json:"machineId"`
	Name      string                  `json:"name"`
	Platform  MachinePlatform         `json:"platform"`
	Ephemeral bool                    `json:"ephemeral"`
	Runtimes  []MachineRuntimeSummary `json:"runtimes"`
}

func (h MachineHello) MarshalJSON() ([]byte, error) {
	type alias MachineHello
	cp := alias(h)
	cp.Runtimes = NonNilSlice(cp.Runtimes)
	return json.Marshal(cp)
}

type MachineHelloAck struct {
	MachineId     string `json:"machineId"`
	ServerVersion string `json:"serverVersion"`
	HeartbeatMs   uint64 `json:"heartbeatMs"`
}

type MachineInventory struct {
	MachineId string                  `json:"machineId"`
	Runtimes  []MachineRuntimeSummary `json:"runtimes"`
}

func (i MachineInventory) MarshalJSON() ([]byte, error) {
	type alias MachineInventory
	cp := alias(i)
	cp.Runtimes = NonNilSlice(cp.Runtimes)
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
	cp.Env = NonNilMap(cp.Env)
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
		return json.Marshal(struct {
			Kind MachineRespondPayloadKind `json:"kind"`
		}{p.Kind})
	case MachineRespondPayloadKindPermissionDeny:
		return json.Marshal(struct {
			Kind    MachineRespondPayloadKind `json:"kind"`
			Message *string                   `json:"message,omitempty"`
		}{p.Kind, p.Message})
	case MachineRespondPayloadKindInteractionSelect:
		return json.Marshal(struct {
			Kind     MachineRespondPayloadKind `json:"kind"`
			OptionId string                    `json:"option_id"`
		}{p.Kind, p.OptionId})
	case MachineRespondPayloadKindInteractionSelectMany:
		return json.Marshal(struct {
			Kind      MachineRespondPayloadKind `json:"kind"`
			OptionIds []string                  `json:"option_ids"`
		}{p.Kind, NonNilSlice(p.OptionIds)})
	case MachineRespondPayloadKindInteractionCustom:
		return json.Marshal(struct {
			Kind MachineRespondPayloadKind `json:"kind"`
			Text string                    `json:"text"`
		}{p.Kind, p.Text})
	default:
		return nil, fmt.Errorf("MachineRespondPayload: unknown kind %q", p.Kind)
	}
}

func (p *MachineRespondPayload) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MachineRespondPayloadKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case MachineRespondPayloadKindPermissionAllowOnce,
		MachineRespondPayloadKindPermissionAllowAlways,
		MachineRespondPayloadKindInteractionCancel:
		*p = MachineRespondPayload{Kind: tag.Kind}
		return nil
	case MachineRespondPayloadKindPermissionDeny:
		var v struct {
			Message *string `json:"message,omitempty"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = MachineRespondPayload{Kind: tag.Kind, Message: v.Message}
		return nil
	case MachineRespondPayloadKindInteractionSelect:
		var v struct {
			OptionId string `json:"option_id"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = MachineRespondPayload{Kind: tag.Kind, OptionId: v.OptionId}
		return nil
	case MachineRespondPayloadKindInteractionSelectMany:
		var v struct {
			OptionIds []string `json:"option_ids"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = MachineRespondPayload{Kind: tag.Kind, OptionIds: v.OptionIds}
		return nil
	case MachineRespondPayloadKindInteractionCustom:
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = MachineRespondPayload{Kind: tag.Kind, Text: v.Text}
		return nil
	default:
		return fmt.Errorf("MachineRespondPayload: unknown kind %q", tag.Kind)
	}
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
	MachineWireError       *MachineWireError       `json:"-"`
}

func (f MachineWireFrame) MarshalJSON() ([]byte, error) {
	switch f.Type {
	case MachineWireFrameTypeMachineHello:
		if f.MachineHello == nil {
			return nil, fmt.Errorf("MachineWireFrame(machine.hello): nil payload")
		}
		type raw MachineHello
		cp := raw(*f.MachineHello)
		cp.Runtimes = NonNilSlice(cp.Runtimes)
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			raw
		}{f.Type, cp})
	case MachineWireFrameTypeMachineHelloAck:
		if f.MachineHelloAck == nil {
			return nil, fmt.Errorf("MachineWireFrame(machine.helloAck): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineHelloAck
		}{f.Type, f.MachineHelloAck})
	case MachineWireFrameTypeMachineInventory:
		if f.MachineInventory == nil {
			return nil, fmt.Errorf("MachineWireFrame(machine.inventory): nil payload")
		}
		type raw MachineInventory
		cp := raw(*f.MachineInventory)
		cp.Runtimes = NonNilSlice(cp.Runtimes)
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			raw
		}{f.Type, cp})
	case MachineWireFrameTypeMachinePing:
		if f.MachinePing == nil {
			return nil, fmt.Errorf("MachineWireFrame(machine.ping): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachinePing
		}{f.Type, f.MachinePing})
	case MachineWireFrameTypeMachinePong:
		if f.MachinePong == nil {
			return nil, fmt.Errorf("MachineWireFrame(machine.pong): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachinePong
		}{f.Type, f.MachinePong})
	case MachineWireFrameTypeMachineSessionOpen:
		if f.MachineSessionOpen == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.open): nil payload")
		}
		type raw MachineSessionOpen
		cp := raw(*f.MachineSessionOpen)
		cp.Env = NonNilMap(cp.Env)
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			raw
		}{f.Type, cp})
	case MachineWireFrameTypeMachineSessionOpened:
		if f.MachineSessionOpened == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.opened): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionOpened
		}{f.Type, f.MachineSessionOpened})
	case MachineWireFrameTypeMachineSessionInput:
		if f.MachineSessionInput == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.input): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionInput
		}{f.Type, f.MachineSessionInput})
	case MachineWireFrameTypeMachineSessionAck:
		if f.MachineSessionAck == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.ack): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionAck
		}{f.Type, f.MachineSessionAck})
	case MachineWireFrameTypeMachineSessionRespond:
		if f.MachineSessionRespond == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.respond): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionRespond
		}{f.Type, f.MachineSessionRespond})
	case MachineWireFrameTypeMachineSessionAttach:
		if f.MachineSessionAttach == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.attach): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionAttach
		}{f.Type, f.MachineSessionAttach})
	case MachineWireFrameTypeMachineSessionEvent:
		if f.MachineSessionEvent == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.event): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionEvent
		}{f.Type, f.MachineSessionEvent})
	case MachineWireFrameTypeMachineSessionRecord:
		if f.MachineSessionRecord == nil {
			return nil, fmt.Errorf("MachineWireFrame(session.record): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineSessionRecord
		}{f.Type, f.MachineSessionRecord})
	case MachineWireFrameTypeMachineMcpRequest:
		if f.MachineMcpRequest == nil {
			return nil, fmt.Errorf("MachineWireFrame(mcp.request): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineMcpRequest
		}{f.Type, f.MachineMcpRequest})
	case MachineWireFrameTypeMachineMcpResponse:
		if f.MachineMcpResponse == nil {
			return nil, fmt.Errorf("MachineWireFrame(mcp.response): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineMcpResponse
		}{f.Type, f.MachineMcpResponse})
	case MachineWireFrameTypeMachineAttachmentFetch:
		if f.MachineAttachmentFetch == nil {
			return nil, fmt.Errorf("MachineWireFrame(attachment.fetch): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineAttachmentFetch
		}{f.Type, f.MachineAttachmentFetch})
	case MachineWireFrameTypeMachineAttachmentData:
		if f.MachineAttachmentData == nil {
			return nil, fmt.Errorf("MachineWireFrame(attachment.data): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineAttachmentData
		}{f.Type, f.MachineAttachmentData})
	case MachineWireFrameTypeMachineWireError:
		if f.MachineWireError == nil {
			return nil, fmt.Errorf("MachineWireFrame(error): nil payload")
		}
		return json.Marshal(struct {
			Type MachineWireFrameType `json:"type"`
			*MachineWireError
		}{f.Type, f.MachineWireError})
	default:
		return nil, fmt.Errorf("MachineWireFrame: unknown type %q", f.Type)
	}
}

func (f *MachineWireFrame) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type MachineWireFrameType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*f = MachineWireFrame{Type: tag.Type}
	switch tag.Type {
	case MachineWireFrameTypeMachineHello:
		var v MachineHello
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineHello = &v
	case MachineWireFrameTypeMachineHelloAck:
		var v MachineHelloAck
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineHelloAck = &v
	case MachineWireFrameTypeMachineInventory:
		var v MachineInventory
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineInventory = &v
	case MachineWireFrameTypeMachinePing:
		var v MachinePing
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachinePing = &v
	case MachineWireFrameTypeMachinePong:
		var v MachinePong
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachinePong = &v
	case MachineWireFrameTypeMachineSessionOpen:
		var v MachineSessionOpen
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionOpen = &v
	case MachineWireFrameTypeMachineSessionOpened:
		var v MachineSessionOpened
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionOpened = &v
	case MachineWireFrameTypeMachineSessionInput:
		var v MachineSessionInput
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionInput = &v
	case MachineWireFrameTypeMachineSessionAck:
		var v MachineSessionAck
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionAck = &v
	case MachineWireFrameTypeMachineSessionRespond:
		var v MachineSessionRespond
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionRespond = &v
	case MachineWireFrameTypeMachineSessionAttach:
		var v MachineSessionAttach
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionAttach = &v
	case MachineWireFrameTypeMachineSessionEvent:
		var v MachineSessionEvent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionEvent = &v
	case MachineWireFrameTypeMachineSessionRecord:
		var v MachineSessionRecord
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineSessionRecord = &v
	case MachineWireFrameTypeMachineMcpRequest:
		var v MachineMcpRequest
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineMcpRequest = &v
	case MachineWireFrameTypeMachineMcpResponse:
		var v MachineMcpResponse
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineMcpResponse = &v
	case MachineWireFrameTypeMachineAttachmentFetch:
		var v MachineAttachmentFetch
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineAttachmentFetch = &v
	case MachineWireFrameTypeMachineAttachmentData:
		var v MachineAttachmentData
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineAttachmentData = &v
	case MachineWireFrameTypeMachineWireError:
		var v MachineWireError
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineWireError = &v
	default:
		return fmt.Errorf("MachineWireFrame: unknown type %q", tag.Type)
	}
	return nil
}

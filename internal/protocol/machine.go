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

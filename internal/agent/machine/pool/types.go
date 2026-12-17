package pool

import (
	"context"
	"runtime"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// Re-export machine identity/status types from internal/protocol.
const LocalMachineID = protocol.LocalMachineId

type (
	MachinePlatform      = protocol.MachinePlatform
	MachineStatus        = protocol.MachineStatus
	RuntimeRef           = protocol.RuntimeRef
	RuntimeRefParseError = protocol.RuntimeRefParseError
	RemoteDispatchMeta   = oarcore.RemoteDispatchMeta
)

// CurrentPlatform returns the protocol MachinePlatform for the current GOOS.
func CurrentPlatform() MachinePlatform {
	switch runtime.GOOS {
	case "darwin":
		return protocol.MachinePlatformMacos
	case "linux":
		return protocol.MachinePlatformLinux
	default:
		return protocol.MachinePlatformOther
	}
}

// MachineDescriptor describes a local, remote, or ephemeral sandbox machine.
type MachineDescriptor struct {
	MachineID string          `json:"machineId"`
	Label     string          `json:"label"`
	Platform  MachinePlatform `json:"platform"`
	Status    MachineStatus   `json:"status"`
	Ephemeral bool            `json:"ephemeral"`
	Local     bool            `json:"local"`
}

// Machine is an execution host (local process, remote WS machine, or sandbox)
// that owns a set of OAR runtimes.
type Machine interface {
	Descriptor() MachineDescriptor
	MachineID() string
	Runtimes() []oarcore.Runtime
	Runtime(runtimeID string) oarcore.Runtime
	Exec(ctx context.Context, req ExecRequest) (ExecResult, error)
}

// MachineRegistryEventKind discriminates registry change events.
type MachineRegistryEventKind string

const (
	EventRegistered   MachineRegistryEventKind = "registered"
	EventUpdated      MachineRegistryEventKind = "updated"
	EventUnregistered MachineRegistryEventKind = "unregistered"
)

// MachineRegistryEvent is emitted when a Machine is registered, updated, or removed.
type MachineRegistryEvent struct {
	Kind       MachineRegistryEventKind `json:"kind"`
	Descriptor MachineDescriptor        `json:"descriptor"`
}

// MachineID returns the affected machine's ID.
func (e MachineRegistryEvent) MachineID() string {
	return e.Descriptor.MachineID
}

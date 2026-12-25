package machine

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/agent/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	// LocalID identifies the built-in local execution machine.
	LocalID = pool.LocalMachineID
	// HeartbeatMS is the heartbeat interval sent in hello acknowledgements.
	HeartbeatMS = uint64(15_000)
)

// Host decouples Service from server context, live state, and attachment storage.
type Host interface {
	Now() int64
	Tasks() *kitcore.TaskGroup
	MarkDirty(mask protocol.SliceMask)
	UpsertLiveMachine(machine protocol.Machine) bool
	RemoveLiveMachine(machineID string) bool
	ReadAttachmentBytes(ctx context.Context, id string) (mime string, data []byte, err *protocol.ApiError)
}

// TokenAuth validates a paired remote device bearer token and reports whether
// it authenticated and whether it carries the remote machine scope.
type TokenAuth func(ctx context.Context, token string) (authed bool, machineScope bool)

// Service manages local and remote/sandbox execution machines.
type Service struct {
	host          Host
	registry      *pool.MachineRegistry
	localProvider pool.LocalRuntimeProvider
	localName     string
	localJoinedAt int64
	serverVersion string

	remotesMu  sync.RWMutex
	remotes    map[string]*pool.RemoteMachine
	nextConnID atomic.Uint64

	ctx    context.Context
	cancel context.CancelFunc
}

// ValidRemoteID validates a remote machine identifier.
func ValidRemoteID(id string) bool {
	return validRemoteID(id)
}

// Open initializes Service, registers the local host, and starts wake-probe monitoring.
func Open(host Host, localProvider pool.LocalRuntimeProvider, serverVersion string) *Service {
	return openService(host, localProvider, serverVersion)
}

// Registry returns the underlying machine registry.
func (s *Service) Registry() *pool.MachineRegistry { return s.registry }

// AcceptConnection drives a single bidirectional MachineBus WebSocket link.
func (s *Service) AcceptConnection(incoming <-chan machineproto.MachineWireFrame, outgoing chan<- machineproto.MachineWireFrame) {
	s.acceptConnection(incoming, outgoing)
}

// Exec runs a timeout-bounded bash command on the named machine (defaulting to LocalID).
func (s *Service) Exec(ctx context.Context, machineID string, req pool.ExecRequest) (pool.ExecResult, error) {
	return s.exec(ctx, machineID, req)
}

// Close cancels background loops and closes all remote machine links.
func (s *Service) Close() {
	s.close()
}

// List returns LocalID first followed by all registered remote/sandbox machines sorted by ID.
func (s *Service) List() []protocol.MachineInfo {
	return s.list()
}

// ProtocolMachines returns LocalID first followed by all registered remote/sandbox machines
// in wire protocol.Machine format sorted by ID.
func (s *Service) ProtocolMachines() []protocol.Machine {
	return s.protocolMachines()
}

// ResolveMachine resolves machineID (defaulting to LocalID when empty).
func (s *Service) ResolveMachine(machineID string) pool.Machine {
	return s.resolveMachine(machineID)
}

// WSHandler returns an http.Handler for `/api/v1/machine/ws` that authenticates
// paired remote device tokens, enforces machine scope, upgrades to WebSocket,
// and bridges bidirectional MachineWireFrame messages into Service.
func (s *Service) WSHandler(auth TokenAuth) http.Handler {
	return s.wsHandler(auth)
}

// Package machine manages local and remote/sandbox execution machines and the
// bidirectional WebSocket MachineBus protocol.
package agent

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/agent/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// Re-export pool types at package machine level (matching crates/agent/src/machine/mod.rs).
const (
	LocalMachineID     = pool.LocalMachineID
	MachineHeartbeatMs = uint64(15_000)
)

type (
	RuntimeMachine       = pool.Machine
	LocalMachine         = pool.LocalMachine
	RemoteMachine        = pool.RemoteMachine
	RemoteRuntime        = pool.RemoteRuntime
	RemoteSession        = pool.RemoteSession
	MachineDescriptor    = pool.MachineDescriptor
	MachinePlatform      = pool.MachinePlatform
	MachineRegistry      = pool.MachineRegistry
	MachineRegistryEvent = pool.MachineRegistryEvent
	MachineStatus        = pool.MachineStatus
	RemoteDispatchMeta   = pool.RemoteDispatchMeta
	RuntimeRef           = pool.RuntimeRef
	RuntimeRefParseError = pool.RuntimeRefParseError
)

// MachineHost decouples Machine from server Context, LiveState, and Storage.
type MachineHost interface {
	Now() int64
	Tasks() *kitcore.TaskGroup
	MarkDirty(mask protocol.SliceMask)
	UpsertLiveMachine(machine protocol.Machine) bool
	RemoveLiveMachine(machineID string) bool
	ReadAttachmentBytes(ctx context.Context, id string) (mime string, data []byte, err *protocol.ApiError)
}

func localRuntimeSummaries(provider pool.LocalRuntimeProvider) []protocol.MachineRuntimeSummary {
	if provider == nil {
		return nil
	}
	rts := provider.List()
	out := make([]protocol.MachineRuntimeSummary, 0, len(rts))
	for _, rt := range rts {
		wireID := strings.TrimPrefix(rt.ID(), "acp:")
		caps := rt.Capabilities()
		var list []protocol.RuntimeCapability
		if caps.ModelSelection {
			list = append(list, protocol.RuntimeCapabilityListModels)
		}
		if caps.Usage {
			list = append(list, protocol.RuntimeCapabilityAccountUsage)
		}
		out = append(out, protocol.MachineRuntimeSummary{
			Id:           wireID,
			Label:        rt.DisplayName(),
			Models:       []protocol.ModelEntry{},
			Capabilities: list,
			Available:    true,
		})
	}
	return out
}

// ValidRemoteMachineID validates a remote machine ID.
func ValidRemoteMachineID(id string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed == LocalMachineID || len(trimmed) > 128 || strings.Contains(trimmed, "/") {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		ok := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') ||
			b == '-' || b == '_' || b == '.' || b == ':'
		if !ok {
			return false
		}
	}
	return true
}

// Service manages local + remote/sandbox execution machines.
type MachineService struct {
	host          MachineHost
	registry      *MachineRegistry
	localProvider pool.LocalRuntimeProvider
	localName     string
	localJoinedAt int64
	serverVersion string

	remotesMu  sync.RWMutex
	remotes    map[string]*RemoteMachine
	nextConnID atomic.Uint64

	ctx    context.Context
	cancel context.CancelFunc
}

// Open initializes the Machine service, registers the local host, and starts wake-probe monitoring.
func OpenMachineService(host MachineHost, localProvider pool.LocalRuntimeProvider, serverVersion string) *MachineService {
	localName := "Local"
	joinedAt := host.Now()
	reg := pool.NewMachineRegistry()
	reg.Register(pool.NewLocalMachine(localProvider).WithLabel(localName))

	ctx, cancel := host.Tasks().ChildContext()
	svc := &MachineService{
		host:          host,
		registry:      reg,
		localProvider: localProvider,
		localName:     localName,
		localJoinedAt: joinedAt,
		serverVersion: serverVersion,
		remotes:       make(map[string]*RemoteMachine),
		ctx:           ctx,
		cancel:        cancel,
	}

	if svc.host.UpsertLiveMachine(svc.localProtocolMachine()) {
		svc.host.MarkDirty(protocol.SliceMaskSessions)
	}

	// Probe online remotes on OS sleep-wake events.
	wakeCh, unsubWake := host.Tasks().SubscribeWake()
	host.Tasks().Go("machine.wake_probe", func(_ context.Context) {
		defer unsubWake()
		for {
			select {
			case <-svc.ctx.Done():
				return
			case _, ok := <-wakeCh:
				if !ok {
					return
				}
				svc.pingOnlineRemotes()
			}
		}
	})

	return svc
}

// Registry returns the underlying MachineRegistry.
func (s *MachineService) Registry() *MachineRegistry { return s.registry }

// AcceptConnection drives a single bidirectional MachineBus WebSocket link.
func (s *MachineService) AcceptConnection(incoming <-chan machineproto.MachineWireFrame, outgoing chan<- machineproto.MachineWireFrame) {
	s.host.Tasks().Go("machine.conn", func(_ context.Context) {
		s.driveConnection(incoming, outgoing)
	})
}

// Exec runs a timeout-bounded bash command on the named machine (defaulting to LocalMachineID).
func (s *MachineService) Exec(ctx context.Context, machineID string, req pool.ExecRequest) (pool.ExecResult, error) {
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = LocalMachineID
	}
	m := s.registry.Get(id)
	if m == nil {
		return pool.ExecResult{}, fmt.Errorf("machine `%s` is not registered", id)
	}
	if desc := m.Descriptor(); desc.Status != protocol.MachineStatusOnline {
		return pool.ExecResult{}, fmt.Errorf("machine `%s` is %s", id, desc.Status)
	}
	return m.Exec(ctx, req)
}

// Close cancels background loops and closes all remote machine links.
func (s *MachineService) Close() {
	s.cancel()
	s.remotesMu.RLock()
	remotes := make([]*RemoteMachine, 0, len(s.remotes))
	for _, r := range s.remotes {
		remotes = append(remotes, r)
	}
	s.remotesMu.RUnlock()
	for _, r := range remotes {
		r.Close()
	}
}

func (s *MachineService) localProtocolMachine() protocol.Machine {
	summaries := localRuntimeSummaries(s.localProvider)
	ids := make([]string, len(summaries))
	for i, r := range summaries {
		ids[i] = r.Id
	}
	p := pool.CurrentPlatform()
	st := protocol.MachineStatusOnline
	return protocol.Machine{
		Id:        LocalMachineID,
		Name:      s.localName,
		Here:      true,
		Online:    true,
		JoinedAt:  s.localJoinedAt,
		Platform:  &p,
		Status:    &st,
		Ephemeral: false,
		Runtimes:  ids,
	}
}

func (s *MachineService) localInfo() protocol.MachineInfo {
	now := s.host.Now()
	return protocol.MachineInfo{
		Id:         LocalMachineID,
		Name:       s.localName,
		Platform:   pool.CurrentPlatform(),
		Status:     protocol.MachineStatusOnline,
		Here:       true,
		Ephemeral:  false,
		JoinedAt:   s.localJoinedAt,
		LastSeenAt: &now,
		Runtimes:   localRuntimeSummaries(s.localProvider),
	}
}

// List returns "local" first followed by all registered remote/sandbox machines sorted by ID.
func (s *MachineService) List() []protocol.MachineInfo {
	s.remotesMu.RLock()
	remotes := make([]protocol.MachineInfo, 0, len(s.remotes))
	for _, m := range s.remotes {
		remotes = append(remotes, m.Info())
	}
	s.remotesMu.RUnlock()

	sort.Slice(remotes, func(i, j int) bool { return remotes[i].Id < remotes[j].Id })
	out := make([]protocol.MachineInfo, 0, 1+len(remotes))
	out = append(out, s.localInfo())
	return append(out, remotes...)
}

// ProtocolMachines returns "local" first followed by all registered remote/sandbox machines
// in wire protocol.Machine format sorted by ID.
func (s *MachineService) ProtocolMachines() []protocol.Machine {
	s.remotesMu.RLock()
	remotes := make([]protocol.Machine, 0, len(s.remotes))
	for _, m := range s.remotes {
		remotes = append(remotes, m.ProtocolMachine())
	}
	s.remotesMu.RUnlock()

	sort.Slice(remotes, func(i, j int) bool { return remotes[i].Id < remotes[j].Id })
	out := make([]protocol.Machine, 0, 1+len(remotes))
	out = append(out, s.localProtocolMachine())
	return append(out, remotes...)
}

// ResolveMachine resolves machineID (defaulting to LocalMachineID when empty).
func (s *MachineService) ResolveMachine(machineID string) RuntimeMachine {
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = LocalMachineID
	}
	return s.registry.Get(id)
}

func (s *MachineService) emitChanged(m protocol.Machine) {
	if s.host.UpsertLiveMachine(m) {
		s.host.MarkDirty(protocol.SliceMaskSessions)
	}
}

func (s *MachineService) emitRemoved(machineID string) {
	if s.host.RemoveLiveMachine(machineID) {
		s.host.MarkDirty(protocol.SliceMaskSessions)
	}
}

func (s *MachineService) pingOnlineRemotes() {
	ping := machineproto.MachineWireFrame{
		Type:        machineproto.MachineWireFrameTypeMachinePing,
		MachinePing: &machineproto.MachinePing{Ts: s.host.Now()},
	}
	s.remotesMu.RLock()
	remotes := make([]*RemoteMachine, 0, len(s.remotes))
	for _, r := range s.remotes {
		remotes = append(remotes, r)
	}
	s.remotesMu.RUnlock()
	for _, r := range remotes {
		if r.Status() == protocol.MachineStatusOnline {
			_ = r.TrySendFrame(ping)
		}
	}
}

func sendWire(ctx context.Context, outgoing chan<- machineproto.MachineWireFrame, frame machineproto.MachineWireFrame) {
	select {
	case outgoing <- frame:
	case <-ctx.Done():
	}
}

func (s *MachineService) handleHello(hello machineproto.MachineHello, connID uint64, outgoing chan<- machineproto.MachineWireFrame) (*RemoteMachine, *machineproto.MachineWireError) {
	hello.MachineId = strings.TrimSpace(hello.MachineId)
	if !ValidRemoteMachineID(hello.MachineId) {
		return nil, &machineproto.MachineWireError{
			Code:    "invalid_machine_id",
			Message: fmt.Sprintf("invalid remote machineId `%s`", hello.MachineId),
		}
	}
	if strings.TrimSpace(hello.Name) == "" {
		hello.Name = hello.MachineId
	}

	at := s.host.Now()
	s.remotesMu.Lock()
	var remote *RemoteMachine
	var attaches []machineproto.MachineSessionAttach
	if existing, ok := s.remotes[hello.MachineId]; ok {
		attaches = existing.Reconnect(&hello, connID, outgoing, at)
		remote = existing
	} else {
		remote = pool.NewRemoteMachine(&hello, connID, outgoing, at)
		s.remotes[hello.MachineId] = remote
	}
	s.remotesMu.Unlock()

	s.registry.Register(remote)
	s.emitChanged(remote.ProtocolMachine())

	sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineHelloAck,
		MachineHelloAck: &machineproto.MachineHelloAck{
			MachineId:     hello.MachineId,
			ServerVersion: s.serverVersion,
			HeartbeatMs:   MachineHeartbeatMs,
		},
	})
	for i := range attaches {
		att := attaches[i]
		sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
			Type:                 machineproto.MachineWireFrameTypeMachineSessionAttach,
			MachineSessionAttach: &att,
		})
	}
	return remote, nil
}

func (s *MachineService) handleDisconnect(remote *RemoteMachine, connID uint64) {
	ephemeral, transitioned := remote.OnDisconnect(connID)
	if !transitioned {
		return
	}
	id := remote.MachineID()
	if ephemeral {
		s.remotesMu.Lock()
		delete(s.remotes, id)
		s.remotesMu.Unlock()
		s.registry.Unregister(id)
		s.emitRemoved(id)
	} else {
		s.registry.NotifyUpdated(id)
		s.emitChanged(remote.ProtocolMachine())
	}
}

func (s *MachineService) handleAttachmentFetch(req machineproto.MachineAttachmentFetch, outgoing chan<- machineproto.MachineWireFrame) {
	s.host.Tasks().Go("machine.attachment_fetch", func(ctx context.Context) {
		mime, bytes, apiErr := s.host.ReadAttachmentBytes(ctx, req.AttachmentId)
		var reply machineproto.MachineAttachmentData
		if apiErr == nil {
			b64 := base64.StdEncoding.EncodeToString(bytes)
			reply = machineproto.MachineAttachmentData{
				RequestId: req.RequestId,
				Ok:        true,
				Mime:      &mime,
				BytesB64:  &b64,
			}
		} else {
			msg := apiErr.Message
			reply = machineproto.MachineAttachmentData{
				RequestId: req.RequestId,
				Ok:        false,
				Error:     &msg,
			}
		}
		sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
			Type:                  machineproto.MachineWireFrameTypeMachineAttachmentData,
			MachineAttachmentData: &reply,
		})
	})
}

func (s *MachineService) driveConnection(incoming <-chan machineproto.MachineWireFrame, outgoing chan<- machineproto.MachineWireFrame) {
	connID := s.nextConnID.Add(1)
	var active *RemoteMachine
	defer func() {
		if active != nil {
			s.handleDisconnect(active, connID)
		}
	}()

	for {
		var frame machineproto.MachineWireFrame
		var ok bool
		select {
		case <-s.ctx.Done():
			return
		case frame, ok = <-incoming:
			if !ok {
				return
			}
		}

		switch frame.Type {
		case machineproto.MachineWireFrameTypeMachineHello:
			if frame.MachineHello == nil {
				continue
			}
			remote, wireErr := s.handleHello(*frame.MachineHello, connID, outgoing)
			if wireErr != nil {
				sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
					Type:             machineproto.MachineWireFrameTypeMachineWireError,
					MachineWireError: wireErr,
				})
				return
			}
			active = remote

		case machineproto.MachineWireFrameTypeMachineInventory:
			if frame.MachineInventory == nil {
				continue
			}
			if active != nil {
				active.UpdateInventory(frame.MachineInventory.Runtimes, s.host.Now())
				s.registry.NotifyUpdated(active.MachineID())
				s.emitChanged(active.ProtocolMachine())
			} else {
				sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
					Type: machineproto.MachineWireFrameTypeMachineWireError,
					MachineWireError: &machineproto.MachineWireError{
						Code:    "hello_required",
						Message: "expected machine.hello before machine.inventory",
					},
				})
			}

		case machineproto.MachineWireFrameTypeMachinePing, machineproto.MachineWireFrameTypeMachinePong:
			if active != nil {
				active.TouchLastSeen(s.host.Now())
			}

		case machineproto.MachineWireFrameTypeMachineSessionOpened:
			if active != nil && frame.MachineSessionOpened != nil {
				active.HandleSessionOpened(*frame.MachineSessionOpened)
			}

		case machineproto.MachineWireFrameTypeMachineSessionAck:
			if active != nil && frame.MachineSessionAck != nil {
				active.HandleSessionAck(*frame.MachineSessionAck)
			}

		case machineproto.MachineWireFrameTypeMachineSessionEvent:
			if active != nil && frame.MachineSessionEvent != nil {
				active.HandleSessionEvent(*frame.MachineSessionEvent)
			}

		case machineproto.MachineWireFrameTypeMachineSessionRecord:
			if active != nil && frame.MachineSessionRecord != nil {
				active.HandleSessionRecord(*frame.MachineSessionRecord)
			}

		case machineproto.MachineWireFrameTypeMachineExecResult:
			if active != nil && frame.MachineExecResult != nil {
				active.HandleExecResult(*frame.MachineExecResult)
			}

		case machineproto.MachineWireFrameTypeMachineAttachmentFetch:
			if frame.MachineAttachmentFetch == nil {
				continue
			}
			if active != nil {
				s.handleAttachmentFetch(*frame.MachineAttachmentFetch, outgoing)
			} else {
				errMsg := "expected machine.hello first"
				sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
					Type: machineproto.MachineWireFrameTypeMachineAttachmentData,
					MachineAttachmentData: &machineproto.MachineAttachmentData{
						RequestId: frame.MachineAttachmentFetch.RequestId,
						Ok:        false,
						Error:     &errMsg,
					},
				})
			}

		case machineproto.MachineWireFrameTypeMachineWireError:
			if active != nil && frame.MachineWireError != nil {
				active.HandleWireError(*frame.MachineWireError)
			}
		}
	}
}

// Keep unused import check satisfied if oarcore is only referenced via interfaces.
var _ oarcore.Runtime

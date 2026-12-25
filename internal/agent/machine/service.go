package machine

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/agent/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
)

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

func validRemoteID(id string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed == LocalID || len(trimmed) > 128 || strings.Contains(trimmed, "/") {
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

func openService(host Host, localProvider pool.LocalRuntimeProvider, serverVersion string) *Service {
	localName := "Local"
	joinedAt := host.Now()
	reg := pool.NewMachineRegistry()
	reg.Register(pool.NewLocalMachine(localProvider).WithLabel(localName))

	ctx, cancel := host.Tasks().ChildContext()
	svc := &Service{
		host:          host,
		registry:      reg,
		localProvider: localProvider,
		localName:     localName,
		localJoinedAt: joinedAt,
		serverVersion: serverVersion,
		remotes:       make(map[string]*pool.RemoteMachine),
		ctx:           ctx,
		cancel:        cancel,
	}

	if svc.host.UpsertLiveMachine(svc.localProtocolMachine()) {
		svc.host.MarkDirty(protocol.SliceMaskSessions)
	}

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

func (s *Service) acceptConnection(incoming <-chan machineproto.MachineWireFrame, outgoing chan<- machineproto.MachineWireFrame) {
	s.host.Tasks().Go("machine.conn", func(_ context.Context) {
		s.driveConnection(incoming, outgoing)
	})
}

func (s *Service) exec(ctx context.Context, machineID string, req pool.ExecRequest) (pool.ExecResult, error) {
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = LocalID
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

func (s *Service) close() {
	s.cancel()
	s.remotesMu.RLock()
	remotes := make([]*pool.RemoteMachine, 0, len(s.remotes))
	for _, r := range s.remotes {
		remotes = append(remotes, r)
	}
	s.remotesMu.RUnlock()
	for _, r := range remotes {
		r.Close()
	}
}

func (s *Service) localProtocolMachine() protocol.Machine {
	summaries := localRuntimeSummaries(s.localProvider)
	ids := make([]string, len(summaries))
	for i, r := range summaries {
		ids[i] = r.Id
	}
	p := pool.CurrentPlatform()
	st := protocol.MachineStatusOnline
	return protocol.Machine{
		Id:        LocalID,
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

func (s *Service) localInfo() protocol.MachineInfo {
	now := s.host.Now()
	return protocol.MachineInfo{
		Id:         LocalID,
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

func (s *Service) list() []protocol.MachineInfo {
	s.remotesMu.RLock()
	remotes := make([]protocol.MachineInfo, 0, len(s.remotes))
	for _, m := range s.remotes {
		remotes = append(remotes, m.Info())
	}
	s.remotesMu.RUnlock()

	slices.SortFunc(remotes, func(a, b protocol.MachineInfo) int {
		return cmp.Compare(a.Id, b.Id)
	})
	out := make([]protocol.MachineInfo, 0, 1+len(remotes))
	out = append(out, s.localInfo())
	return append(out, remotes...)
}

func (s *Service) protocolMachines() []protocol.Machine {
	s.remotesMu.RLock()
	remotes := make([]protocol.Machine, 0, len(s.remotes))
	for _, m := range s.remotes {
		remotes = append(remotes, m.ProtocolMachine())
	}
	s.remotesMu.RUnlock()

	slices.SortFunc(remotes, func(a, b protocol.Machine) int {
		return cmp.Compare(a.Id, b.Id)
	})
	out := make([]protocol.Machine, 0, 1+len(remotes))
	out = append(out, s.localProtocolMachine())
	return append(out, remotes...)
}

func (s *Service) resolveMachine(machineID string) pool.Machine {
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = LocalID
	}
	return s.registry.Get(id)
}

func (s *Service) emitChanged(m protocol.Machine) {
	if s.host.UpsertLiveMachine(m) {
		s.host.MarkDirty(protocol.SliceMaskSessions)
	}
}

func (s *Service) emitRemoved(machineID string) {
	if s.host.RemoveLiveMachine(machineID) {
		s.host.MarkDirty(protocol.SliceMaskSessions)
	}
}

func (s *Service) pingOnlineRemotes() {
	ping := machineproto.MachineWireFrame{
		Type:        machineproto.MachineWireFrameTypeMachinePing,
		MachinePing: &machineproto.MachinePing{Ts: s.host.Now()},
	}
	s.remotesMu.RLock()
	remotes := make([]*pool.RemoteMachine, 0, len(s.remotes))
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

func (s *Service) handleHello(hello machineproto.MachineHello, connID uint64, outgoing chan<- machineproto.MachineWireFrame) (*pool.RemoteMachine, *machineproto.MachineWireError) {
	hello.MachineId = strings.TrimSpace(hello.MachineId)
	if !validRemoteID(hello.MachineId) {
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
	var remote *pool.RemoteMachine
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
			HeartbeatMs:   HeartbeatMS,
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

func (s *Service) handleDisconnect(remote *pool.RemoteMachine, connID uint64) {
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

func (s *Service) handleAttachmentFetch(req machineproto.MachineAttachmentFetch, outgoing chan<- machineproto.MachineWireFrame) {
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

func (s *Service) driveConnection(incoming <-chan machineproto.MachineWireFrame, outgoing chan<- machineproto.MachineWireFrame) {
	connID := s.nextConnID.Add(1)
	var active *pool.RemoteMachine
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
		if stop := s.dispatchFrame(frame, &active, connID, outgoing); stop {
			return
		}
	}
}

func (s *Service) dispatchFrame(frame machineproto.MachineWireFrame, active **pool.RemoteMachine, connID uint64, outgoing chan<- machineproto.MachineWireFrame) bool {
	switch frame.Type {
	case machineproto.MachineWireFrameTypeMachineHello:
		return s.dispatchHelloFrame(frame.MachineHello, active, connID, outgoing)
	case machineproto.MachineWireFrameTypeMachineInventory:
		s.dispatchInventoryFrame(frame.MachineInventory, *active, outgoing)
	case machineproto.MachineWireFrameTypeMachinePing, machineproto.MachineWireFrameTypeMachinePong:
		if *active != nil {
			(*active).TouchLastSeen(s.host.Now())
		}
	case machineproto.MachineWireFrameTypeMachineAttachmentFetch:
		s.dispatchAttachmentFrame(frame.MachineAttachmentFetch, *active, outgoing)
	default:
		dispatchSessionFrame(frame, *active)
	}
	return false
}

func (s *Service) dispatchHelloFrame(hello *machineproto.MachineHello, active **pool.RemoteMachine, connID uint64, outgoing chan<- machineproto.MachineWireFrame) bool {
	if hello == nil {
		return false
	}
	remote, wireErr := s.handleHello(*hello, connID, outgoing)
	if wireErr != nil {
		sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
			Type:             machineproto.MachineWireFrameTypeMachineWireError,
			MachineWireError: wireErr,
		})
		return true
	}
	*active = remote
	return false
}

func (s *Service) dispatchInventoryFrame(inv *machineproto.MachineInventory, active *pool.RemoteMachine, outgoing chan<- machineproto.MachineWireFrame) {
	if inv == nil {
		return
	}
	if active != nil {
		active.UpdateInventory(inv.Runtimes, s.host.Now())
		s.registry.NotifyUpdated(active.MachineID())
		s.emitChanged(active.ProtocolMachine())
		return
	}
	sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineWireError,
		MachineWireError: &machineproto.MachineWireError{
			Code:    "hello_required",
			Message: "expected machine.hello before machine.inventory",
		},
	})
}

func (s *Service) dispatchAttachmentFrame(req *machineproto.MachineAttachmentFetch, active *pool.RemoteMachine, outgoing chan<- machineproto.MachineWireFrame) {
	if req == nil {
		return
	}
	if active != nil {
		s.handleAttachmentFetch(*req, outgoing)
		return
	}
	errMsg := "expected machine.hello first"
	sendWire(s.ctx, outgoing, machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineAttachmentData,
		MachineAttachmentData: &machineproto.MachineAttachmentData{
			RequestId: req.RequestId,
			Ok:        false,
			Error:     &errMsg,
		},
	})
}

func dispatchSessionFrame(frame machineproto.MachineWireFrame, active *pool.RemoteMachine) {
	if active == nil {
		return
	}
	switch frame.Type {
	case machineproto.MachineWireFrameTypeMachineSessionOpened:
		if frame.MachineSessionOpened != nil {
			active.HandleSessionOpened(*frame.MachineSessionOpened)
		}
	case machineproto.MachineWireFrameTypeMachineSessionAck:
		if frame.MachineSessionAck != nil {
			active.HandleSessionAck(*frame.MachineSessionAck)
		}
	case machineproto.MachineWireFrameTypeMachineSessionEvent:
		if frame.MachineSessionEvent != nil {
			active.HandleSessionEvent(*frame.MachineSessionEvent)
		}
	case machineproto.MachineWireFrameTypeMachineSessionRecord:
		if frame.MachineSessionRecord != nil {
			active.HandleSessionRecord(*frame.MachineSessionRecord)
		}
	case machineproto.MachineWireFrameTypeMachineExecResult:
		if frame.MachineExecResult != nil {
			active.HandleExecResult(*frame.MachineExecResult)
		}
	case machineproto.MachineWireFrameTypeMachineWireError:
		if frame.MachineWireError != nil {
			active.HandleWireError(*frame.MachineWireError)
		}
	}
}

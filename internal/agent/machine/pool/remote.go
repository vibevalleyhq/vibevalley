package pool

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"uuid"

	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

const defaultRPCTimeout = 30 * time.Second

// MachineLinkErrorKind categorizes remote machine link failures.
type MachineLinkErrorKind string

const (
	LinkErrOffline      MachineLinkErrorKind = "offline"
	LinkErrLinkClosed   MachineLinkErrorKind = "link_closed"
	LinkErrRPCTimeout   MachineLinkErrorKind = "rpc_timeout"
	LinkErrDisconnected MachineLinkErrorKind = "disconnected"
)

// MachineLinkError is returned when sending a wire frame or RPC over a remote machine link fails.
type MachineLinkError struct {
	Kind      MachineLinkErrorKind
	MachineID string
	RequestID string
}

func (e *MachineLinkError) Error() string {
	switch e.Kind {
	case LinkErrOffline:
		return fmt.Sprintf("machine `%s` is offline", e.MachineID)
	case LinkErrLinkClosed:
		return fmt.Sprintf("machine `%s` link closed", e.MachineID)
	case LinkErrRPCTimeout:
		return fmt.Sprintf("machine `%s` request `%s` timed out", e.MachineID, e.RequestID)
	case LinkErrDisconnected:
		return fmt.Sprintf("machine `%s` disconnected", e.MachineID)
	default:
		return fmt.Sprintf("machine `%s` link error", e.MachineID)
	}
}

func hasRuntimeCap(caps []protocol.RuntimeCapability, target protocol.RuntimeCapability) bool {
	return slices.Contains(caps, target)
}

func capabilitiesFromSummary(summary *protocol.MachineRuntimeSummary) oarcore.Capabilities {
	if spec, ok := oarcore.LookupRuntimeSpec(summary.Id); ok {
		caps := spec.Capabilities
		caps.ModelSelection = caps.ModelSelection || hasRuntimeCap(summary.Capabilities, protocol.RuntimeCapabilityListModels)
		caps.Usage = caps.Usage || hasRuntimeCap(summary.Capabilities, protocol.RuntimeCapabilityAccountUsage)
		return caps
	}
	return oarcore.Capabilities{
		Resume:             true,
		Steer:              true,
		Queue:              true,
		PermissionRequests: true,
		ModelSelection:     hasRuntimeCap(summary.Capabilities, protocol.RuntimeCapabilityListModels) || len(summary.Models) > 0,
		Subagents:          false,
		Usage:              hasRuntimeCap(summary.Capabilities, protocol.RuntimeCapabilityAccountUsage),
		ConfigOptions:      true,
	}
}

type pendingReply struct {
	opened       *machineproto.MachineSessionOpened
	ack          *machineproto.MachineSessionAck
	execResult   *machineproto.MachineExecResult
	wireErr      *machineproto.MachineWireError
	disconnected string
}

type liveLink struct {
	connID   uint64
	outgoing chan<- machineproto.MachineWireFrame
}

type remoteMeta struct {
	name       string
	platform   MachinePlatform
	status     MachineStatus
	ephemeral  bool
	joinedAt   int64
	lastSeenAt *int64
	runtimes   []protocol.MachineRuntimeSummary
}

type remoteMachineInner struct {
	machineID string

	metaMu sync.RWMutex
	meta   remoteMeta

	linkMu sync.Mutex
	link   *liveLink

	pendingMu sync.Mutex
	pending   map[string]chan pendingReply

	sessionsMu sync.Mutex
	sessions   map[string]*remoteSessionInner
}

func newRemoteMachineInner(hello *machineproto.MachineHello, connID uint64, outgoing chan<- machineproto.MachineWireFrame, at int64) *remoteMachineInner {
	runtimes := make([]protocol.MachineRuntimeSummary, len(hello.Runtimes))
	copy(runtimes, hello.Runtimes)
	seen := at
	return &remoteMachineInner{
		machineID: hello.MachineId,
		meta: remoteMeta{
			name:       hello.Name,
			platform:   hello.Platform,
			status:     protocol.MachineStatusOnline,
			ephemeral:  hello.Ephemeral,
			joinedAt:   at,
			lastSeenAt: &seen,
			runtimes:   runtimes,
		},
		link:     &liveLink{connID: connID, outgoing: outgoing},
		pending:  make(map[string]chan pendingReply),
		sessions: make(map[string]*remoteSessionInner),
	}
}

func (m *remoteMachineInner) reconnect(hello *machineproto.MachineHello, connID uint64, outgoing chan<- machineproto.MachineWireFrame, at int64) []machineproto.MachineSessionAttach {
	m.metaMu.Lock()
	m.meta.name = hello.Name
	m.meta.platform = hello.Platform
	m.meta.status = protocol.MachineStatusOnline
	m.meta.ephemeral = hello.Ephemeral
	seen := at
	m.meta.lastSeenAt = &seen
	if len(hello.Runtimes) > 0 {
		runtimes := make([]protocol.MachineRuntimeSummary, len(hello.Runtimes))
		copy(runtimes, hello.Runtimes)
		m.meta.runtimes = runtimes
	}
	m.metaMu.Unlock()

	m.linkMu.Lock()
	m.link = &liveLink{connID: connID, outgoing: outgoing}
	m.linkMu.Unlock()

	m.sessionsMu.Lock()
	var attaches []machineproto.MachineSessionAttach
	for id, sess := range m.sessions {
		sess.mu.Lock()
		active := !sess.ended && !sess.disposed
		lastSeq := sess.lastSeq
		sess.mu.Unlock()
		if active {
			attaches = append(attaches, machineproto.MachineSessionAttach{
				RequestId: "att_" + strings.ReplaceAll(uuid.New().String(), "-", ""),
				SessionId: id,
				AfterSeq:  lastSeq,
			})
		}
	}
	m.sessionsMu.Unlock()
	return attaches
}

func (m *remoteMachineInner) updateInventory(runtimes []protocol.MachineRuntimeSummary, at int64) {
	cp := make([]protocol.MachineRuntimeSummary, len(runtimes))
	copy(cp, runtimes)
	m.metaMu.Lock()
	m.meta.runtimes = cp
	seen := at
	m.meta.lastSeenAt = &seen
	m.metaMu.Unlock()
}

func (m *remoteMachineInner) touchLastSeen(at int64) {
	m.metaMu.Lock()
	seen := at
	m.meta.lastSeenAt = &seen
	m.metaMu.Unlock()
}

func (m *remoteMachineInner) resolveAllPending(reason string) {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	for id, ch := range m.pending {
		select {
		case ch <- pendingReply{disconnected: reason}:
		default:
		}
		delete(m.pending, id)
	}
}

func (m *remoteMachineInner) resolvePending(requestID string, reply pendingReply) {
	m.pendingMu.Lock()
	ch, ok := m.pending[requestID]
	if ok {
		delete(m.pending, requestID)
	}
	m.pendingMu.Unlock()
	if ok {
		select {
		case ch <- reply:
		default:
		}
	}
}

func (m *remoteMachineInner) onDisconnect(connID uint64) (ephemeral bool, transitioned bool) {
	m.linkMu.Lock()
	if m.link == nil || m.link.connID != connID {
		m.linkMu.Unlock()
		return false, false
	}
	m.link = nil
	m.linkMu.Unlock()

	m.resolveAllPending(fmt.Sprintf("machine `%s` disconnected", m.machineID))

	m.metaMu.Lock()
	m.meta.status = protocol.MachineStatusOffline
	ephemeral = m.meta.ephemeral
	m.metaMu.Unlock()

	if ephemeral {
		m.sessionsMu.Lock()
		toFinish := make([]*remoteSessionInner, 0, len(m.sessions))
		for id, sess := range m.sessions {
			toFinish = append(toFinish, sess)
			delete(m.sessions, id)
		}
		m.sessionsMu.Unlock()
		for _, sess := range toFinish {
			sess.finishAbruptly(fmt.Sprintf("ephemeral sandbox `%s` disconnected", m.machineID))
		}
	}
	return ephemeral, true
}

func (m *remoteMachineInner) close() {
	m.linkMu.Lock()
	m.link = nil
	m.linkMu.Unlock()

	m.resolveAllPending("server shutting down")

	m.sessionsMu.Lock()
	toFinish := make([]*remoteSessionInner, 0, len(m.sessions))
	for id, sess := range m.sessions {
		toFinish = append(toFinish, sess)
		delete(m.sessions, id)
	}
	m.sessionsMu.Unlock()
	for _, sess := range toFinish {
		sess.finishAbruptly("server shutting down")
	}
}

func (m *remoteMachineInner) trySendFrame(frame machineproto.MachineWireFrame) error {
	m.linkMu.Lock()
	var outgoing chan<- machineproto.MachineWireFrame
	if m.link != nil {
		outgoing = m.link.outgoing
	}
	m.linkMu.Unlock()
	if outgoing == nil {
		return &MachineLinkError{Kind: LinkErrOffline, MachineID: m.machineID}
	}
	select {
	case outgoing <- frame:
		return nil
	default:
		return &MachineLinkError{Kind: LinkErrLinkClosed, MachineID: m.machineID}
	}
}

func (m *remoteMachineInner) sendFrame(ctx context.Context, frame machineproto.MachineWireFrame) error {
	m.linkMu.Lock()
	var outgoing chan<- machineproto.MachineWireFrame
	if m.link != nil {
		outgoing = m.link.outgoing
	}
	m.linkMu.Unlock()
	if outgoing == nil {
		return &MachineLinkError{Kind: LinkErrOffline, MachineID: m.machineID}
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case outgoing <- frame:
		return nil
	case <-ctx.Done():
		return &MachineLinkError{Kind: LinkErrDisconnected, MachineID: m.machineID}
	case <-timer.C:
		return &MachineLinkError{Kind: LinkErrLinkClosed, MachineID: m.machineID}
	}
}

func (m *remoteMachineInner) sendRPC(ctx context.Context, requestID string, frame machineproto.MachineWireFrame, timeout time.Duration) (pendingReply, error) {
	ch := make(chan pendingReply, 1)
	m.pendingMu.Lock()
	m.pending[requestID] = ch
	m.pendingMu.Unlock()

	cleanup := func() {
		m.pendingMu.Lock()
		delete(m.pending, requestID)
		m.pendingMu.Unlock()
	}

	if err := m.sendFrame(ctx, frame); err != nil {
		cleanup()
		return pendingReply{}, err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case reply := <-ch:
		return reply, nil
	case <-ctx.Done():
		cleanup()
		return pendingReply{}, &MachineLinkError{Kind: LinkErrDisconnected, MachineID: m.machineID}
	case <-timer.C:
		cleanup()
		return pendingReply{}, &MachineLinkError{Kind: LinkErrRPCTimeout, MachineID: m.machineID, RequestID: requestID}
	}
}

func (m *remoteMachineInner) handleSessionOpened(opened machineproto.MachineSessionOpened) {
	cp := opened
	m.resolvePending(opened.RequestId, pendingReply{opened: &cp})
}

func (m *remoteMachineInner) handleSessionAck(ack machineproto.MachineSessionAck) {
	cp := ack
	m.resolvePending(ack.RequestId, pendingReply{ack: &cp})
}

func (m *remoteMachineInner) handleExecResult(res machineproto.MachineExecResult) {
	cp := res
	m.resolvePending(res.RequestId, pendingReply{execResult: &cp})
}

func (m *remoteMachineInner) handleWireError(err machineproto.MachineWireError) {
	if err.RequestId != nil && *err.RequestId != "" {
		cp := err
		m.resolvePending(*err.RequestId, pendingReply{wireErr: &cp})
	}
}

func (m *remoteMachineInner) handleSessionEvent(ev machineproto.MachineSessionEvent) {
	m.sessionsMu.Lock()
	sess := m.sessions[ev.SessionId]
	m.sessionsMu.Unlock()
	if sess == nil {
		return
	}
	if sess.ingestEvent(&ev) {
		m.sessionsMu.Lock()
		delete(m.sessions, ev.SessionId)
		m.sessionsMu.Unlock()
	}
}

func (m *remoteMachineInner) handleSessionRecord(rec machineproto.MachineSessionRecord) {
	m.sessionsMu.Lock()
	sess := m.sessions[rec.SessionId]
	m.sessionsMu.Unlock()
	if sess != nil {
		sess.ingestRecord(&rec)
	}
}

func (m *remoteMachineInner) info() protocol.MachineInfo {
	m.metaMu.RLock()
	defer m.metaMu.RUnlock()
	rts := make([]protocol.MachineRuntimeSummary, len(m.meta.runtimes))
	copy(rts, m.meta.runtimes)
	var seen *int64
	if m.meta.lastSeenAt != nil {
		v := *m.meta.lastSeenAt
		seen = &v
	}
	return protocol.MachineInfo{
		Id:         m.machineID,
		Name:       m.meta.name,
		Platform:   m.meta.platform,
		Status:     m.meta.status,
		Here:       false,
		Ephemeral:  m.meta.ephemeral,
		JoinedAt:   m.meta.joinedAt,
		LastSeenAt: seen,
		Runtimes:   rts,
	}
}

func (m *remoteMachineInner) protocolMachine() protocol.Machine {
	m.metaMu.RLock()
	defer m.metaMu.RUnlock()
	ids := make([]string, len(m.meta.runtimes))
	for i, r := range m.meta.runtimes {
		ids[i] = r.Id
	}
	p := m.meta.platform
	st := m.meta.status
	return protocol.Machine{
		Id:        m.machineID,
		Name:      m.meta.name,
		Here:      false,
		Online:    m.meta.status == protocol.MachineStatusOnline,
		JoinedAt:  m.meta.joinedAt,
		Platform:  &p,
		Status:    &st,
		Ephemeral: m.meta.ephemeral,
		Runtimes:  ids,
	}
}

func (m *remoteMachineInner) status() MachineStatus {
	m.metaMu.RLock()
	defer m.metaMu.RUnlock()
	return m.meta.status
}

func (m *remoteMachineInner) descriptor() MachineDescriptor {
	m.metaMu.RLock()
	defer m.metaMu.RUnlock()
	return MachineDescriptor{
		MachineID: m.machineID,
		Label:     m.meta.name,
		Platform:  m.meta.platform,
		Status:    m.meta.status,
		Ephemeral: m.meta.ephemeral,
		Local:     false,
	}
}

// RemoteMachine represents a remote execution host connected over /api/v1/machine/ws.
type RemoteMachine struct {
	inner *remoteMachineInner
}

// NewRemoteMachine creates a RemoteMachine from a machine.hello frame.
func NewRemoteMachine(hello *machineproto.MachineHello, connID uint64, outgoing chan<- machineproto.MachineWireFrame, at int64) *RemoteMachine {
	return &RemoteMachine{inner: newRemoteMachineInner(hello, connID, outgoing, at)}
}

func (m *RemoteMachine) Reconnect(hello *machineproto.MachineHello, connID uint64, outgoing chan<- machineproto.MachineWireFrame, at int64) []machineproto.MachineSessionAttach {
	return m.inner.reconnect(hello, connID, outgoing, at)
}

func (m *RemoteMachine) UpdateInventory(runtimes []protocol.MachineRuntimeSummary, at int64) {
	m.inner.updateInventory(runtimes, at)
}

func (m *RemoteMachine) TouchLastSeen(at int64) { m.inner.touchLastSeen(at) }

func (m *RemoteMachine) OnDisconnect(connID uint64) (ephemeral bool, transitioned bool) {
	return m.inner.onDisconnect(connID)
}

func (m *RemoteMachine) Close() { m.inner.close() }

func (m *RemoteMachine) Status() MachineStatus { return m.inner.status() }

func (m *RemoteMachine) TrySendFrame(frame machineproto.MachineWireFrame) error {
	return m.inner.trySendFrame(frame)
}

func (m *RemoteMachine) HandleSessionOpened(opened machineproto.MachineSessionOpened) {
	m.inner.handleSessionOpened(opened)
}

func (m *RemoteMachine) HandleSessionAck(ack machineproto.MachineSessionAck) {
	m.inner.handleSessionAck(ack)
}

func (m *RemoteMachine) HandleExecResult(res machineproto.MachineExecResult) {
	m.inner.handleExecResult(res)
}

func (m *RemoteMachine) HandleSessionEvent(ev machineproto.MachineSessionEvent) {
	m.inner.handleSessionEvent(ev)
}

func (m *RemoteMachine) HandleSessionRecord(rec machineproto.MachineSessionRecord) {
	m.inner.handleSessionRecord(rec)
}

func (m *RemoteMachine) HandleWireError(err machineproto.MachineWireError) {
	m.inner.handleWireError(err)
}

func (m *RemoteMachine) Info() protocol.MachineInfo { return m.inner.info() }

func (m *RemoteMachine) ProtocolMachine() protocol.Machine { return m.inner.protocolMachine() }

func (m *RemoteMachine) Descriptor() MachineDescriptor { return m.inner.descriptor() }

func (m *RemoteMachine) MachineID() string { return m.inner.machineID }

func (m *RemoteMachine) Runtimes() []oarcore.Runtime {
	m.inner.metaMu.RLock()
	summaries := make([]protocol.MachineRuntimeSummary, len(m.inner.meta.runtimes))
	copy(summaries, m.inner.meta.runtimes)
	m.inner.metaMu.RUnlock()

	out := make([]oarcore.Runtime, len(summaries))
	for i, s := range summaries {
		out[i] = &RemoteRuntime{machine: m.inner, summary: s}
	}
	return out
}

func (m *RemoteMachine) Runtime(runtimeID string) oarcore.Runtime {
	return oarcore.FindRuntime(m.Runtimes(), runtimeID)
}

// Exec implements Machine by forwarding a timeout-bounded bash command over the remote WS link.
func (m *RemoteMachine) Exec(ctx context.Context, req ExecRequest) (ExecResult, error) {
	cmdText := strings.TrimSpace(req.Command)
	if cmdText == "" {
		return ExecResult{}, errors.New("command is required")
	}
	timeout := ClampExecTimeout(req.Timeout)
	timeoutMs := timeout.Milliseconds()
	requestID := "exec_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	var cwdPtr *string
	if c := strings.TrimSpace(req.Cwd); c != "" {
		cwdPtr = &c
	}
	frame := machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineExec,
		MachineExec: &machineproto.MachineExec{
			RequestId: requestID,
			Command:   cmdText,
			Cwd:       cwdPtr,
			TimeoutMs: &timeoutMs,
		},
	}
	reply, err := m.inner.sendRPC(ctx, requestID, frame, timeout+10*time.Second)
	if err != nil {
		return ExecResult{}, err
	}
	if reply.disconnected != "" {
		return ExecResult{}, fmt.Errorf("machine `%s`: %s", m.inner.machineID, reply.disconnected)
	}
	if reply.wireErr != nil {
		return ExecResult{}, fmt.Errorf("machine `%s` (%s): %s", m.inner.machineID, reply.wireErr.Code, reply.wireErr.Message)
	}
	if reply.execResult == nil {
		return ExecResult{}, fmt.Errorf("machine `%s`: unexpected empty exec response", m.inner.machineID)
	}
	if !reply.execResult.Ok {
		msg := "remote bash execution failed"
		if reply.execResult.Error != nil && *reply.execResult.Error != "" {
			msg = *reply.execResult.Error
		}
		return ExecResult{}, errors.New(msg)
	}
	return ExecResult{
		Cwd:        reply.execResult.Cwd,
		Stdout:     reply.execResult.Stdout,
		Stderr:     reply.execResult.Stderr,
		ExitCode:   reply.execResult.ExitCode,
		DurationMs: reply.execResult.DurationMs,
		TimedOut:   reply.execResult.TimedOut,
		Truncated:  reply.execResult.Truncated,
	}, nil
}

// IsMachineLinkError checks if err is a *MachineLinkError with kind.
func IsMachineLinkError(err error, kind MachineLinkErrorKind) bool {
	mle, ok := errors.AsType[*MachineLinkError](err)
	return ok && mle.Kind == kind
}

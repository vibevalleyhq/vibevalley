package pool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"uuid"

	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func nonEmptyPtr(v *string) *string {
	if v == nil || *v == "" {
		return nil
	}
	cp := *v
	return &cp
}

func resolveDispatchMeta(meta *RemoteDispatchMeta, mcpServers []oarcore.McpServer) RemoteDispatchMeta {
	var resolved RemoteDispatchMeta
	if meta != nil {
		resolved.SessionID = nonEmptyPtr(meta.SessionID)
		resolved.RepoRef = nonEmptyPtr(meta.RepoRef)
		resolved.McpSessionToken = nonEmptyPtr(meta.McpSessionToken)
	}
	if resolved.McpSessionToken == nil {
		resolved.McpSessionToken = extractMCPBearerToken(mcpServers)
	}
	return resolved
}

func extractMCPBearerToken(mcpServers []oarcore.McpServer) *string {
	for _, srv := range mcpServers {
		if srv.Kind != oarcore.McpServerHttp || srv.Name != "vibevalley" {
			continue
		}
		for _, h := range srv.Headers {
			if !strings.EqualFold(h.Key, "authorization") {
				continue
			}
			fields := strings.Fields(h.Value)
			if len(fields) < 2 || !strings.EqualFold(fields[0], "bearer") {
				continue
			}
			if tok := strings.TrimSpace(fields[1]); tok != "" {
				return &tok
			}
		}
	}
	return nil
}

func renderContent(blocks []oarcore.ContentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		switch b.Kind {
		case oarcore.ContentText:
			parts = append(parts, b.Text)
		case oarcore.ContentFile:
			if b.Lines != nil {
				parts = append(parts, fmt.Sprintf("@%s:%d-%d", b.Path, b.Lines.From, b.Lines.To))
			} else {
				parts = append(parts, "@"+b.Path)
			}
		case oarcore.ContentImage:
			parts = append(parts, fmt.Sprintf("[image: %s]", b.Path))
		}
	}
	return strings.Join(parts, "\n")
}

func mergeSystemPrompts(system, appendPrompt *string) *string {
	var a, b string
	if system != nil {
		a = strings.TrimSpace(*system)
	}
	if appendPrompt != nil {
		b = strings.TrimSpace(*appendPrompt)
	}
	switch {
	case a != "" && b != "":
		merged := a + "\n\n" + b
		return &merged
	case a != "":
		return &a
	case b != "":
		return &b
	default:
		return nil
	}
}

func decodeWireEvent(ev *machineproto.MachineSessionEvent) *oarcore.Event {
	raw := strings.TrimSpace(ev.EventJson)
	if raw == "" {
		if !ev.Terminal {
			return nil
		}
		var atMs uint64
		if ev.At > 0 {
			atMs = uint64(ev.At)
		}
		return &oarcore.Event{
			Seq:  ev.Seq,
			AtMs: atMs,
			Kind: oarcore.EventKind{Type: oarcore.EventSessionEnded},
		}
	}
	var full oarcore.Event
	if err := json.Unmarshal([]byte(raw), &full); err == nil && full.Kind.Type != "" {
		if ev.Seq > 0 {
			full.Seq = ev.Seq
		}
		return &full
	}
	var kind oarcore.EventKind
	if err := json.Unmarshal([]byte(raw), &kind); err == nil && kind.Type != "" {
		var atMs uint64
		if ev.At > 0 {
			atMs = uint64(ev.At)
		}
		return &oarcore.Event{
			Seq:  ev.Seq,
			AtMs: atMs,
			Kind: kind,
		}
	}
	return nil
}

// RemoteRuntime is an OAR Runtime proxy forwarding Open onto a RemoteMachine over WS.
type RemoteRuntime struct {
	machine *remoteMachineInner
	summary protocol.MachineRuntimeSummary
}

func (r *RemoteRuntime) ID() string { return r.summary.Id }

func (r *RemoteRuntime) DisplayName() string {
	if r.summary.Label != "" {
		return r.summary.Label
	}
	return r.summary.Id
}

func (r *RemoteRuntime) Capabilities() oarcore.Capabilities {
	return capabilitiesFromSummary(&r.summary)
}

func (r *RemoteRuntime) RefusedOptions() []oarcore.RefusableOption {
	return oarcore.RuntimeRefusedOptions(r.summary.Id)
}

func (r *RemoteRuntime) ProbesStartAgent() bool { return false }

func (r *RemoteRuntime) Installation(_ context.Context) oarcore.Installation {
	if r.machine.status() != protocol.MachineStatusOnline {
		return oarcore.Installation{
			Kind:   oarcore.InstallUnusable,
			Reason: fmt.Sprintf("remote machine `%s` is %s", r.machine.machineID, r.machine.status()),
		}
	}
	if !r.summary.Available {
		return oarcore.Installation{Kind: oarcore.InstallNotInstalled}
	}
	return oarcore.Installation{
		Kind: oarcore.InstallAvailable,
		Path: fmt.Sprintf("%s/%s", r.machine.machineID, r.summary.Id),
	}
}

func (r *RemoteRuntime) ListModels(_ context.Context) ([]oarcore.ModelInfo, error) {
	out := make([]oarcore.ModelInfo, 0, len(r.summary.Models))
	for _, m := range r.summary.Models {
		mi := oarcore.NewModelInfo(m.Id, m.Name)
		mi.IsDefault = m.IsDefault
		mi.EffortLevels = append([]string(nil), m.EffortLevels...)
		mi.DefaultEffort = m.DefaultEffort
		out = append(out, mi)
	}
	return out, nil
}

func (r *RemoteRuntime) AccountUsage(_ context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{
		Kind:   oarcore.AccountUsageUnsupported,
		Reason: "remote account usage not implemented",
	}, nil
}

func (r *RemoteRuntime) Open(ctx context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	meta := resolveDispatchMeta(opts.RemoteDispatch, opts.McpServers)
	sessionID := "rs_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	if meta.SessionID != nil {
		sessionID = *meta.SessionID
	}
	requestID := "open_" + strings.ReplaceAll(uuid.New().String(), "-", "")

	env := make(map[string]string, len(opts.Env))
	for _, e := range opts.Env {
		env[e.Key] = e.Value
	}
	var workdir *string
	if strings.TrimSpace(opts.Cwd) != "" {
		wd := opts.Cwd
		workdir = &wd
	}

	sess := newRemoteSessionInner(r.machine, sessionID, r.summary.Id)
	r.machine.sessionsMu.Lock()
	r.machine.sessions[sessionID] = sess
	r.machine.sessionsMu.Unlock()

	openFrame := machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineSessionOpen,
		MachineSessionOpen: &machineproto.MachineSessionOpen{
			RequestId:       requestID,
			SessionId:       sessionID,
			RuntimeId:       r.summary.Id,
			RepoRef:         meta.RepoRef,
			Workdir:         workdir,
			SystemPrompt:    mergeSystemPrompts(opts.SystemPrompt, opts.AppendSystemPrompt),
			Model:           opts.Model,
			Effort:          opts.Effort,
			McpSessionToken: meta.McpSessionToken,
			Env:             env,
		},
	}

	timeout := defaultRPCTimeout
	if opts.RequestTimeout != nil && *opts.RequestTimeout > 0 {
		timeout = *opts.RequestTimeout
	}

	reply, err := r.machine.sendRPC(ctx, requestID, openFrame, timeout)
	if err != nil {
		r.machine.sessionsMu.Lock()
		delete(r.machine.sessions, sessionID)
		r.machine.sessionsMu.Unlock()
		return nil, oarcore.IoError(err.Error())
	}

	switch {
	case reply.opened != nil && reply.opened.Ok:
		return &RemoteSession{inner: sess}, nil
	case reply.opened != nil:
		r.machine.sessionsMu.Lock()
		delete(r.machine.sessions, sessionID)
		r.machine.sessionsMu.Unlock()
		msg := "remote session open failed"
		if reply.opened.Error != nil && *reply.opened.Error != "" {
			msg = *reply.opened.Error
		}
		return nil, oarcore.ProtocolError(msg)
	case reply.wireErr != nil:
		r.machine.sessionsMu.Lock()
		delete(r.machine.sessions, sessionID)
		r.machine.sessionsMu.Unlock()
		return nil, oarcore.ProtocolError(fmt.Sprintf("%s: %s", reply.wireErr.Code, reply.wireErr.Message))
	default:
		r.machine.sessionsMu.Lock()
		delete(r.machine.sessions, sessionID)
		r.machine.sessionsMu.Unlock()
		return nil, oarcore.IoError(reply.disconnected)
	}
}

type remoteSessionInner struct {
	machine   *remoteMachineInner
	sessionID string
	runtimeID string

	mu         sync.Mutex
	fold       *oarcore.StatusFold
	status     oarcore.SessionStatus
	lastSeq    uint64
	ended      bool
	disposed   bool
	history    []oarcore.Event
	eventSubs  map[chan oarcore.Event]struct{}
	records    []oarcore.VoyageRecord
	recordSubs map[chan oarcore.VoyageRecord]struct{}
	doneCh     chan struct{}
	doneOnce   sync.Once
}

func newRemoteSessionInner(machine *remoteMachineInner, sessionID, runtimeID string) *remoteSessionInner {
	return &remoteSessionInner{
		machine:    machine,
		sessionID:  sessionID,
		runtimeID:  runtimeID,
		fold:       oarcore.NewStatusFold(),
		status:     oarcore.StatusIdle,
		eventSubs:  make(map[chan oarcore.Event]struct{}),
		recordSubs: make(map[chan oarcore.VoyageRecord]struct{}),
		doneCh:     make(chan struct{}),
	}
}

func (s *remoteSessionInner) ingestEvent(ev *machineproto.MachineSessionEvent) bool {
	decoded := decodeWireEvent(ev)
	if decoded == nil {
		return false
	}

	s.mu.Lock()
	if ev.Seq > 0 && ev.Seq <= s.lastSeq {
		s.mu.Unlock()
		return s.ended
	}
	if ev.Seq > s.lastSeq {
		s.lastSeq = ev.Seq
	}
	s.status = s.fold.Apply(decoded)
	if len(s.history) >= oarcore.HistoryLimit {
		copy(s.history, s.history[1:])
		s.history[len(s.history)-1] = *decoded
	} else {
		s.history = append(s.history, *decoded)
	}
	for ch := range s.eventSubs {
		select {
		case ch <- *decoded:
		default:
		}
	}
	ended := ev.Terminal || decoded.Kind.Type == oarcore.EventSessionEnded
	if ended && !s.ended {
		s.ended = true
		for ch := range s.eventSubs {
			close(ch)
			delete(s.eventSubs, ch)
		}
		for ch := range s.recordSubs {
			close(ch)
			delete(s.recordSubs, ch)
		}
		s.doneOnce.Do(func() { close(s.doneCh) })
	}
	s.mu.Unlock()
	return ended
}

func (s *remoteSessionInner) ingestRecord(rec *machineproto.MachineSessionRecord) {
	var parsed oarcore.VoyageRecord
	if err := json.Unmarshal([]byte(rec.RecordJson), &parsed); err != nil {
		return
	}
	s.mu.Lock()
	if len(s.records) >= oarcore.RecordHistoryLimit {
		copy(s.records, s.records[1:])
		s.records[len(s.records)-1] = parsed
	} else {
		s.records = append(s.records, parsed)
	}
	for ch := range s.recordSubs {
		select {
		case ch <- parsed:
		default:
		}
	}
	s.mu.Unlock()
}

func (s *remoteSessionInner) finishAbruptly(reason string) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	s.ended = true
	s.lastSeq++
	errEv := oarcore.Event{
		Seq:  s.lastSeq,
		AtMs: uint64(time.Now().UnixMilli()),
		Kind: oarcore.EventKind{Type: oarcore.EventError, Message: reason},
	}
	s.status = s.fold.Apply(&errEv)
	s.history = append(s.history, errEv)
	s.lastSeq++
	endEv := oarcore.Event{
		Seq:  s.lastSeq,
		AtMs: uint64(time.Now().UnixMilli()),
		Kind: oarcore.EventKind{Type: oarcore.EventSessionEnded},
	}
	s.status = s.fold.Apply(&endEv)
	s.history = append(s.history, endEv)
	for ch := range s.eventSubs {
		select {
		case ch <- errEv:
		default:
		}
		select {
		case ch <- endEv:
		default:
		}
		close(ch)
		delete(s.eventSubs, ch)
	}
	for ch := range s.recordSubs {
		close(ch)
		delete(s.recordSubs, ch)
	}
	s.doneOnce.Do(func() { close(s.doneCh) })
	s.mu.Unlock()
}

// RemoteSession implements oarcore.Session over a RemoteMachine WS link.
type RemoteSession struct {
	inner *remoteSessionInner
}

func (s *RemoteSession) ID() string        { return s.inner.sessionID }
func (s *RemoteSession) RuntimeID() string { return s.inner.runtimeID }
func (s *RemoteSession) ResumeID() *string { return nil }
func (s *RemoteSession) ProcessGroupID() *uint32 {
	return nil
}
func (s *RemoteSession) Usage() *oarcore.TokenTotals           { return nil }
func (s *RemoteSession) SwarmSnapshot() *oarcore.SwarmSnapshot { return nil }
func (s *RemoteSession) SessionTitle() *string                 { return nil }
func (s *RemoteSession) ReadChildTranscript(_ string, _ int) []oarcore.ChildTranscriptStep {
	return nil
}

func (s *RemoteSession) ReadSubagent(_ context.Context, _ string, _ *string) (oarcore.SubagentSnapshot, error) {
	return oarcore.SubagentSnapshot{}, oarcore.UnsupportedError("read_subagent", "not supported over remote link")
}

func (s *RemoteSession) Status() oarcore.SessionStatus {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.status
}

func (s *RemoteSession) Records() []oarcore.VoyageRecord {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	cp := make([]oarcore.VoyageRecord, len(s.inner.records))
	copy(cp, s.inner.records)
	return cp
}

func (s *RemoteSession) SubscribeRecords(_ *uint64) <-chan oarcore.VoyageRecord {
	ch := make(chan oarcore.VoyageRecord, oarcore.RecordSubscriberCapacity)
	s.inner.mu.Lock()
	if s.inner.ended {
		close(ch)
	} else {
		s.inner.recordSubs[ch] = struct{}{}
	}
	s.inner.mu.Unlock()
	return ch
}

func (s *RemoteSession) Events() <-chan oarcore.Event {
	ch := make(chan oarcore.Event, oarcore.EventSubscriberCapacity)
	s.inner.mu.Lock()
	if s.inner.ended {
		close(ch)
	} else {
		s.inner.eventSubs[ch] = struct{}{}
	}
	s.inner.mu.Unlock()
	return ch
}

func (s *RemoteSession) EventsWithHistory() <-chan oarcore.Event {
	s.inner.mu.Lock()
	capSize := max(len(s.inner.history)+64, oarcore.EventSubscriberCapacity)
	ch := make(chan oarcore.Event, capSize)
	for _, ev := range s.inner.history {
		ch <- ev
	}
	if s.inner.ended {
		close(ch)
	} else {
		s.inner.eventSubs[ch] = struct{}{}
	}
	s.inner.mu.Unlock()
	return ch
}

func (s *RemoteSession) Wait(ctx context.Context) error {
	select {
	case <-s.inner.doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *RemoteSession) sendInput(ctx context.Context, kind machineproto.MachineInputKind, text, model, effort *string) error {
	reqID := "in_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	inputID := "inp_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	frame := machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineSessionInput,
		MachineSessionInput: &machineproto.MachineSessionInput{
			RequestId: reqID,
			SessionId: s.inner.sessionID,
			InputId:   inputID,
			Kind:      kind,
			Text:      text,
			Model:     model,
			Effort:    effort,
		},
	}
	reply, err := s.inner.machine.sendRPC(ctx, reqID, frame, defaultRPCTimeout)
	if err != nil {
		return oarcore.IoError(err.Error())
	}
	switch {
	case reply.ack != nil && reply.ack.Ok:
		return nil
	case reply.ack != nil:
		msg := "remote session input rejected"
		if reply.ack.Error != nil && *reply.ack.Error != "" {
			msg = *reply.ack.Error
		}
		return oarcore.RejectedError(msg)
	case reply.wireErr != nil:
		return oarcore.ProtocolError(fmt.Sprintf("%s: %s", reply.wireErr.Code, reply.wireErr.Message))
	default:
		return oarcore.IoError(reply.disconnected)
	}
}

func (s *RemoteSession) Prompt(ctx context.Context, content []oarcore.ContentBlock) error {
	txt := renderContent(content)
	return s.sendInput(ctx, machineproto.MachineInputKindPrompt, &txt, nil, nil)
}

func (s *RemoteSession) PromptWith(ctx context.Context, content []oarcore.ContentBlock, _ oarcore.TurnOptions) error {
	return s.Prompt(ctx, content)
}

func (s *RemoteSession) Steer(ctx context.Context, content []oarcore.ContentBlock) error {
	txt := renderContent(content)
	return s.sendInput(ctx, machineproto.MachineInputKindSteer, &txt, nil, nil)
}

func (s *RemoteSession) Queue(ctx context.Context, content []oarcore.ContentBlock) error {
	txt := renderContent(content)
	return s.sendInput(ctx, machineproto.MachineInputKindQueue, &txt, nil, nil)
}

func (s *RemoteSession) QueueWith(ctx context.Context, content []oarcore.ContentBlock, _ oarcore.TurnOptions) error {
	return s.Queue(ctx, content)
}

func (s *RemoteSession) Abort(ctx context.Context) error {
	return s.sendInput(ctx, machineproto.MachineInputKindAbort, nil, nil, nil)
}

func (s *RemoteSession) SetConfig(ctx context.Context, model, effort *string, _ *oarcore.PermissionMode) error {
	return s.sendInput(ctx, machineproto.MachineInputKindSetConfig, nil, model, effort)
}

func (s *RemoteSession) Control(ctx context.Context, action oarcore.ControlAction, arg, inputID, spanID string) (oarcore.ControlOutcome, error) {
	return s.ControlWith(ctx, action, arg, inputID, spanID, oarcore.TurnOptions{})
}

func (s *RemoteSession) ControlWith(_ context.Context, action oarcore.ControlAction, _, _, _ string, _ oarcore.TurnOptions) (oarcore.ControlOutcome, error) {
	return oarcore.ControlOutcome{}, oarcore.UnsupportedError(string(action), "control action not supported over remote link")
}

func (s *RemoteSession) RespondPermission(ctx context.Context, requestID string, decision oarcore.PermissionDecision) error {
	var payload machineproto.MachineRespondPayload
	switch decision.Kind {
	case oarcore.DecisionAllowOnce:
		payload = machineproto.MachineRespondPermissionAllowOnce()
	case oarcore.DecisionAllowAlways:
		payload = machineproto.MachineRespondPermissionAllowAlways()
	default:
		payload = machineproto.MachineRespondPermissionDeny(decision.Message)
	}
	return s.sendRespond(ctx, requestID, payload)
}

func (s *RemoteSession) RespondInteraction(ctx context.Context, requestID string, decision oarcore.InteractionDecision) error {
	var payload machineproto.MachineRespondPayload
	switch decision.Kind {
	case oarcore.InteractionSelect:
		payload = machineproto.MachineRespondInteractionSelect(decision.OptionID)
	case oarcore.InteractionSelectMany:
		payload = machineproto.MachineRespondPayload{
			Kind:      machineproto.MachineRespondPayloadKindInteractionSelectMany,
			OptionIds: decision.OptionIDs,
		}
	case oarcore.InteractionCustom:
		payload = machineproto.MachineRespondPayload{
			Kind: machineproto.MachineRespondPayloadKindInteractionCustom,
			Text: decision.Text,
		}
	default:
		payload = machineproto.MachineRespondPayload{
			Kind: machineproto.MachineRespondPayloadKindInteractionCancel,
		}
	}
	return s.sendRespond(ctx, requestID, payload)
}

func (s *RemoteSession) AnswerQuestion(ctx context.Context, requestID string, answer oarcore.UserQuestionAnswer) error {
	return s.RespondInteraction(ctx, requestID, oarcore.QuestionAnswerToInteractionDecision(nil, answer))
}

func (s *RemoteSession) sendRespond(ctx context.Context, targetID string, payload machineproto.MachineRespondPayload) error {
	reqID := "resp_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	frame := machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineSessionRespond,
		MachineSessionRespond: &machineproto.MachineSessionRespond{
			RequestId: reqID,
			SessionId: s.inner.sessionID,
			TargetId:  targetID,
			Decision:  payload,
		},
	}
	if err := s.inner.machine.sendFrame(ctx, frame); err != nil {
		return oarcore.IoError(err.Error())
	}
	return nil
}

func (s *RemoteSession) Dispose(ctx context.Context) {
	s.inner.mu.Lock()
	already := s.inner.disposed
	s.inner.disposed = true
	s.inner.mu.Unlock()
	if already {
		return
	}
	_ = s.sendInput(ctx, machineproto.MachineInputKindDispose, nil, nil, nil)
	s.inner.machine.sessionsMu.Lock()
	delete(s.inner.machine.sessions, s.inner.sessionID)
	s.inner.machine.sessionsMu.Unlock()
}

func (s *RemoteSession) SignalDispose() {
	s.inner.mu.Lock()
	already := s.inner.disposed
	s.inner.disposed = true
	s.inner.mu.Unlock()
	if already {
		return
	}
	_ = s.inner.machine.trySendFrame(machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineSessionInput,
		MachineSessionInput: &machineproto.MachineSessionInput{
			RequestId: "disp_" + strings.ReplaceAll(uuid.New().String(), "-", ""),
			SessionId: s.inner.sessionID,
			InputId:   "disp_" + strings.ReplaceAll(uuid.New().String(), "-", ""),
			Kind:      machineproto.MachineInputKindDispose,
		},
	})
	s.inner.machine.sessionsMu.Lock()
	delete(s.inner.machine.sessions, s.inner.sessionID)
	s.inner.machine.sessionsMu.Unlock()
}

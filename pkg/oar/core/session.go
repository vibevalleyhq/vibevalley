package core

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"uuid"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// SubagentDriver is an optional Driver extension for runtimes that can read
// live subagent thread snapshots (implemented by ACP and Codex drivers).
type SubagentDriver interface {
	ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error)
}

type Driver interface {
	SwarmSnapshot() *SwarmSnapshot
	ReadChildTranscript(conversationID string, limit int) []ChildTranscriptStep
	SessionTitle() *string
	ProcessGroupID() *uint32
	CheckContent(content []ContentBlock) error
	StartTurn(ctx context.Context, content []ContentBlock) error
	Steer(ctx context.Context, content []ContentBlock) error
	Abort(ctx context.Context) error
	Compact(ctx context.Context) error
	StopTask(ctx context.Context, id string) error
	RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error
	AnswerQuestion(ctx context.Context, requestID string, answer UserQuestionAnswer) (*UserQuestionPrompt, error)
	SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error
	Dispose(ctx context.Context)
	SignalDispose()
}

// BaseDriver provides default implementations for optional Driver methods.
type BaseDriver struct{}

func (BaseDriver) SwarmSnapshot() *SwarmSnapshot                             { return nil }
func (BaseDriver) ReadChildTranscript(_ string, _ int) []ChildTranscriptStep { return nil }
func (BaseDriver) SessionTitle() *string                                     { return nil }
func (BaseDriver) ProcessGroupID() *uint32                                   { return nil }
func (BaseDriver) CheckContent(_ []ContentBlock) error                       { return nil }
func (BaseDriver) Compact(_ context.Context) error {
	return UnsupportedError("compact", "runtime has no manual compaction")
}
func (BaseDriver) StopTask(_ context.Context, _ string) error {
	return UnsupportedError("stop_task", "runtime cannot stop individual tasks")
}
func (BaseDriver) AnswerQuestion(_ context.Context, _ string, _ UserQuestionAnswer) (*UserQuestionPrompt, error) {
	return nil, UnsupportedError("answer_question", "runtime has no interactive question channel")
}
func (BaseDriver) SetConfig(_ context.Context, _ *string, _ *string, _ *PermissionMode) error {
	return UnsupportedError("set_config", "runtime does not support live config updates")
}
func (BaseDriver) SignalDispose() {}

// CoreSession wraps a Driver with shared lifecycle, queuing, control, and recording rules.
type CoreSession struct {
	core         *SessionCore
	driver       Driver
	capabilities Capabilities
	turnProcs    *TurnProcessGuard
	onDispose    []func()
}

func NewCoreSession(core *SessionCore, driver Driver, caps Capabilities) *CoreSession {
	s := &CoreSession{
		core:         core,
		driver:       driver,
		capabilities: caps,
	}
	core.afterTurnMu.Lock()
	core.afterTurn = func(reason StopReason) {
		if s.turnProcs.Enabled() {
			s.turnProcs.OnTurnEnded(context.Background(), s.core, reason)
		}
		s.drainQueue()
	}
	core.afterTurnMu.Unlock()
	return s
}

// ApplySessionOptions configures cross-runtime kernel options (RetainedBytes, EndTurnProcessesOnAbort).
func (s *CoreSession) ApplySessionOptions(opts *SessionOptions) {
	if s == nil || opts == nil {
		return
	}
	if opts.RetainedBytes > 0 {
		s.core.SetRetainedBytes(opts.RetainedBytes)
	}
	if opts.EndTurnProcessesOnAbort {
		s.turnProcs = NewTurnProcessGuard(true)
	}
}

func (s *CoreSession) Core() *SessionCore { return s.core }
func (s *CoreSession) Driver() Driver     { return s.driver }

func (s *CoreSession) drainQueue() {
	if content, ok := s.core.nextQueued(); ok {
		s.core.Spawn(func() {
			_ = s.runTurn(context.Background(), content)
		})
	}
}

func (s *CoreSession) runTurn(ctx context.Context, content []ContentBlock) error {
	if s.turnProcs.Enabled() {
		s.turnProcs.BeforeTurn(ctx, s.driver.ProcessGroupID())
	}
	if err := s.driver.StartTurn(ctx, content); err != nil {
		if s.turnProcs.Enabled() {
			s.turnProcs.ClearTurn()
		}
		s.core.EmitRoot(EventKind{Type: EventError, Message: err.Error()})
		s.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopError})
		return err
	}
	return nil
}

func (s *CoreSession) check(content []ContentBlock) error {
	if len(content) == 0 {
		return Rejected(RejectionUnsupported, "empty input")
	}
	return s.driver.CheckContent(content)
}

func (s *CoreSession) steerInput(ctx context.Context, content []ContentBlock) error {
	if !s.capabilities.Steer {
		return UnsupportedError("steer", fmt.Sprintf("%s cannot inject input into a running turn; use queue", s.core.RuntimeID()))
	}
	if err := s.check(content); err != nil {
		return err
	}
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	if !s.core.state.Fold.TurnActive() {
		s.core.mu.Unlock()
		return Rejected(RejectionNoActiveTurn, "nothing is running; use prompt")
	}
	s.core.mu.Unlock()
	return s.driver.Steer(ctx, content)
}

func (s *CoreSession) abortInput(ctx context.Context) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	if !s.core.state.Fold.TurnActive() {
		s.core.mu.Unlock()
		return Rejected(RejectionNoActiveTurn, "nothing is running")
	}
	dropped := s.core.state.Queue
	s.core.state.Queue = nil
	s.core.mu.Unlock()
	for _, q := range dropped {
		if q.id != "" {
			s.core.EmitRoot(EventKind{
				Type:    EventInputDropped,
				InputID: q.id,
				Message: "turn_interrupted",
			})
		}
	}
	if s.turnProcs.Enabled() {
		s.turnProcs.BeforeAbort(ctx, s.driver.ProcessGroupID())
	}
	return s.driver.Abort(ctx)
}

func (s *CoreSession) dispatch(ctx context.Context, action ControlAction, content []ContentBlock, arg, inputID, spanID string, opts TurnOptions) (ControlOutcome, error, error) {
	traceID := NormalizeTraceID(opts.TraceID)
	var actionErr error
	switch action {
	case ActionPrompt:
		if err := s.check(content); err != nil {
			actionErr = err
		} else if err := s.core.beginSpan(RenderText(content), inputID, spanID, traceID); err != nil {
			actionErr = err
		} else {
			actionErr = s.runTurn(ctx, content)
		}
	case ActionSteer:
		actionErr = s.steerInput(ctx, content)
	case ActionQueue:
		if !s.capabilities.Queue {
			actionErr = UnsupportedError("queue", "runtime does not hold input")
		} else if err := s.check(content); err != nil {
			actionErr = err
		} else {
			started, err := s.core.beginTurnOrQueue(content, inputID, spanID, traceID)
			if err != nil {
				actionErr = err
			} else if started {
				actionErr = s.runTurn(ctx, content)
			}
		}
	case ActionAbort:
		actionErr = s.abortInput(ctx)
	case ActionWithdraw:
		s.core.mu.Lock()
		if err := s.core.state.Lifecycle.Rejection(); err != nil {
			actionErr = err
		} else {
			idx := -1
			if arg != "" {
				for i, q := range s.core.state.Queue {
					if q.id == arg {
						idx = i
						break
					}
				}
			}
			if idx >= 0 {
				s.core.state.Queue = append(s.core.state.Queue[:idx], s.core.state.Queue[idx+1:]...)
			} else {
				actionErr = Rejected("not_found", "input is not queued")
			}
		}
		s.core.mu.Unlock()
	case ActionCompact:
		if !RuntimeTakesManualCompaction(s.RuntimeID()) {
			actionErr = UnsupportedError("compact", "no manual compaction")
		} else {
			s.core.mu.Lock()
			if err := s.core.state.Lifecycle.Rejection(); err != nil {
				actionErr = err
			} else if s.core.state.Fold.TurnActive() || s.core.state.Compaction.IsActive() {
				actionErr = Rejected(RejectionBusy, "cannot compact during a turn")
			} else {
				s.core.state.Compaction = CompactionManual
				s.core.state.Trace.SpanID = fmt.Sprintf("compact-%d", s.core.state.Recording.NextRecordSeq)
				s.core.state.Trace.TraceID = traceID
				s.core.compactEventLocked(true, "manual")
			}
			s.core.mu.Unlock()
			if actionErr == nil {
				actionErr = s.driver.Compact(ctx)
				if actionErr != nil || s.RuntimeID() == "vivian" {
					s.core.mu.Lock()
					s.core.state.Compaction = CompactionIdle
					outcomeStr := "completed"
					if actionErr != nil {
						outcomeStr = "failed"
					}
					s.core.compactEventLocked(false, outcomeStr)
					s.core.state.Trace.ClearTurn()
					s.core.mu.Unlock()
				}
			}
		}
	case ActionStopTask:
		s.core.mu.Lock()
		if err := s.core.state.Lifecycle.Rejection(); err != nil {
			actionErr = err
		} else if strings.TrimSpace(arg) == "" {
			actionErr = Rejected("invalid_task_id", "task identifier is empty")
		}
		s.core.mu.Unlock()
		if actionErr == nil {
			actionErr = s.driver.StopTask(ctx, arg)
		}
	}

	var status ControlStatus
	var code, reason string
	if actionErr == nil {
		status = ControlAccepted
	} else if ae, ok := actionErr.(*AgentError); ok && ae.Kind == ErrUnsupported {
		status = ControlUnsupported
		code = "unsupported"
		reason = ae.Reason
	} else if ae, ok := actionErr.(*AgentError); ok && ae.Kind == ErrRejected {
		rc, _ := ae.RejectionCode()
		if rc == "" {
			rc = "rejected"
		}
		if rc == RejectionDisposed || rc == RejectionRuntimeExited {
			status = ControlNotRunning
			code = "not_running"
		} else {
			status = ControlRejected
			code = rc
		}
		reason = ae.Error()
	} else {
		return ControlOutcome{}, nil, actionErr
	}

	s.core.mu.Lock()
	span := spanID
	if span == "" {
		span = s.core.state.Trace.SpanID
	}
	outInputID := inputID
	if action == ActionWithdraw {
		outInputID = arg
	}
	outcome := ControlOutcome{
		Action:  action,
		Status:  status,
		Code:    code,
		Reason:  reason,
		SpanID:  span,
		InputID: outInputID,
	}
	rec := NewVoyageRecord(VoyageControl, s.ID(), NowMs())
	rec.SpanID = span
	rec.TraceID = s.core.state.Trace.EffectiveTraceID(traceID)
	rec.FrameType = string(action)
	type ctrlWire struct {
		Action  ControlAction  `json:"action"`
		Outcome ControlOutcome `json:"outcome"`
		InputID string         `json:"inputId,omitempty"`
		TaskID  string         `json:"taskId,omitempty"`
		Origin  *InputOrigin   `json:"origin,omitempty"`
	}
	cw := ctrlWire{Action: action, Outcome: outcome, InputID: outcome.InputID, Origin: opts.Origin}
	if action == ActionStopTask {
		cw.TaskID = arg
	}
	rec.Control = mustJSON(cw)
	c := s.core
	c.recordLocked(rec)
	c.mu.Unlock()
	return outcome, actionErr, nil
}

func (s *CoreSession) legacyControl(ctx context.Context, action ControlAction, content []ContentBlock, opts TurnOptions) error {
	_, actionErr, fatalErr := s.dispatch(ctx, action, content, "", "", "", opts)
	if fatalErr != nil {
		return fatalErr
	}
	return actionErr
}

// Session interface implementation on CoreSession:

func (s *CoreSession) ID() string              { return s.core.SessionID() }
func (s *CoreSession) RuntimeID() string       { return s.core.RuntimeID() }
func (s *CoreSession) Status() SessionStatus   { return s.core.Status() }
func (s *CoreSession) ProcessGroupID() *uint32 { return s.driver.ProcessGroupID() }
func (s *CoreSession) SwarmSnapshot() *SwarmSnapshot {
	return s.driver.SwarmSnapshot()
}
func (s *CoreSession) ReadChildTranscript(conversationID string, limit int) []ChildTranscriptStep {
	return s.driver.ReadChildTranscript(conversationID, limit)
}
func (s *CoreSession) SessionTitle() *string { return s.driver.SessionTitle() }
func (s *CoreSession) Events() <-chan Event  { return s.core.Subscribe(false) }
func (s *CoreSession) EventsWithHistory() <-chan Event {
	return s.core.Subscribe(true)
}

func (s *CoreSession) Control(ctx context.Context, action ControlAction, arg, inputID, spanID string) (ControlOutcome, error) {
	return s.ControlWith(ctx, action, arg, inputID, spanID, TurnOptions{})
}

func (s *CoreSession) ControlWith(ctx context.Context, action ControlAction, arg, inputID, spanID string, opts TurnOptions) (ControlOutcome, error) {
	outcome, _, fatalErr := s.dispatch(ctx, action, []ContentBlock{TextBlock(arg)}, arg, inputID, spanID, opts)
	if fatalErr != nil {
		return ControlOutcome{}, fatalErr
	}
	return outcome, nil
}

func (s *CoreSession) Wait(ctx context.Context) error {
	rx := s.Events()
	for {
		select {
		case <-ctx.Done():
			return IoError(ctx.Err().Error())
		case ev, ok := <-rx:
			if !ok {
				goto done
			}
			if ev.Kind.Type == EventSessionEnded {
				goto done
			}
		}
	}
done:
	s.core.mu.Lock()
	exitErr := s.core.state.Lifecycle.ExitError
	s.core.mu.Unlock()
	if exitErr != nil {
		return IoError(*exitErr)
	}
	return nil
}

func (s *CoreSession) Usage() *TokenTotals {
	s.core.mu.Lock()
	defer s.core.mu.Unlock()
	if s.core.state.Billing.LastUsage == nil {
		return nil
	}
	cp := *s.core.state.Billing.LastUsage
	return &cp
}

func (s *CoreSession) Records() []VoyageRecord {
	s.core.mu.Lock()
	path := s.core.state.Recording.RecordPath
	base := s.core.state.Recording.RecordBase
	count := s.core.state.Recording.NextRecordSeq
	if path != "" {
		if s.core.state.Recording.Recorder != nil {
			_ = s.core.state.Recording.Recorder.Flush()
		}
		s.core.mu.Unlock()
		return ReadSessionRecords(path, base, count)
	}
	out := s.core.state.Recording.RecordHub.snapshot()
	s.core.mu.Unlock()
	return out
}

func (s *CoreSession) SubscribeRecords(after *uint64) <-chan VoyageRecord {
	s.core.mu.Lock()
	defer s.core.mu.Unlock()
	needsHistory := after == nil || (*after+1 < s.core.state.Recording.NextRecordSeq)
	var history []VoyageRecord
	if needsHistory {
		var all []VoyageRecord
		if s.core.state.Recording.RecordPath != "" {
			if s.core.state.Recording.Recorder != nil {
				_ = s.core.state.Recording.Recorder.Flush()
			}
			all = ReadSessionRecords(s.core.state.Recording.RecordPath, s.core.state.Recording.RecordBase, s.core.state.Recording.NextRecordSeq)
		} else {
			all = s.core.state.Recording.RecordHub.snapshot()
		}
		for _, rec := range all {
			if after == nil || rec.Seq > *after {
				history = append(history, rec)
			}
		}
	}
	capSize := max(len(history)+RecordSubscriberCapacity, RecordSubscriberCapacity)
	ch := make(chan VoyageRecord, capSize)
	for _, rec := range history {
		ch <- rec
	}
	if s.core.state.Lifecycle.Ended {
		close(ch)
	} else {
		s.core.state.Recording.RecordSubscribers = append(s.core.state.Recording.RecordSubscribers, ch)
	}
	return ch
}

func (s *CoreSession) ResumeID() *string {
	s.core.mu.Lock()
	unresumable := s.core.state.Lifecycle.Unresumable
	s.core.mu.Unlock()
	if unresumable {
		return nil
	}
	id := s.ID()
	if (s.RuntimeID() == "qwen" && id == "qwen-pending") || (s.RuntimeID() == "qoder" && id == "qoder-pending") {
		return nil
	}
	return &id
}

func (s *CoreSession) ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error) {
	if sd, ok := s.driver.(SubagentDriver); ok {
		return sd.ReadSubagent(ctx, threadID, turnID)
	}
	return SubagentSnapshot{}, SubagentSnapshotUnsupported()
}

func (s *CoreSession) Prompt(ctx context.Context, content []ContentBlock) error {
	return s.PromptWith(ctx, content, TurnOptions{})
}

func (s *CoreSession) PromptWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error {
	return s.legacyControl(ctx, ActionPrompt, content, opts)
}

func (s *CoreSession) Steer(ctx context.Context, content []ContentBlock) error {
	return s.legacyControl(ctx, ActionSteer, content, TurnOptions{})
}

func (s *CoreSession) Queue(ctx context.Context, content []ContentBlock) error {
	return s.QueueWith(ctx, content, TurnOptions{})
}

func (s *CoreSession) QueueWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error {
	return s.legacyControl(ctx, ActionQueue, content, opts)
}

func (s *CoreSession) Abort(ctx context.Context) error {
	return s.legacyControl(ctx, ActionAbort, nil, TurnOptions{})
}

func (s *CoreSession) RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	path, ok := s.core.state.Fold.permissionPath(requestID)
	s.core.mu.Unlock()
	if !ok {
		return Rejected(RejectionUnknownRequest, fmt.Sprintf("no permission request `%s` is waiting", requestID))
	}
	if err := s.driver.RespondPermission(ctx, requestID, decision); err != nil {
		return err
	}
	d := decision
	s.core.Emit(path, EventKind{
		Type:               EventPermissionResolved,
		RequestID:          requestID,
		PermissionDecision: &d,
	})
	return nil
}

func (s *CoreSession) RespondInteraction(ctx context.Context, requestID string, decision InteractionDecision) error {
	return s.AnswerQuestion(ctx, requestID, InteractionDecisionToQuestionAnswer(decision))
}

func (s *CoreSession) AnswerQuestion(ctx context.Context, requestID string, answer UserQuestionAnswer) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	path, ok := s.core.state.Fold.interactionPath(requestID)
	s.core.mu.Unlock()
	if !ok {
		return Rejected(RejectionUnknownRequest, fmt.Sprintf("no interaction request `%s` is waiting", requestID))
	}
	prompt, err := s.driver.AnswerQuestion(ctx, requestID, answer)
	if err != nil {
		return err
	}
	redacted := RedactQuestionAnswer(prompt, answer)
	dec := QuestionAnswerToInteractionDecision(prompt, redacted)
	s.core.Emit(path, EventKind{
		Type:                EventInteractionResolved,
		RequestID:           requestID,
		InteractionDecision: &dec,
		QuestionAnswer:      &redacted,
	})
	return nil
}

func (s *CoreSession) SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	s.core.mu.Unlock()
	return s.driver.SetConfig(ctx, model, effort, permissionMode)
}

// OnDispose registers a cleanup callback invoked once when the session is disposed.
func (s *CoreSession) OnDispose(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.core.mu.Lock()
	ended := s.core.state.Lifecycle.Disposed
	if !ended {
		s.onDispose = append(s.onDispose, fn)
	}
	s.core.mu.Unlock()
	if ended {
		fn()
	}
}

func (s *CoreSession) runDisposeHooks() {
	s.core.mu.Lock()
	hooks := s.onDispose
	s.onDispose = nil
	s.core.mu.Unlock()
	for _, fn := range hooks {
		fn()
	}
}

func (s *CoreSession) Dispose(ctx context.Context) {
	s.core.mu.Lock()
	first := s.core.state.Lifecycle.MarkDisposed()
	s.core.mu.Unlock()
	if !first {
		return
	}
	s.driver.Dispose(ctx)
	s.core.Finish(nil)
	s.core.WaitTasks(2 * time.Second)
	s.runDisposeHooks()
}

func (s *CoreSession) SignalDispose() {
	s.core.mu.Lock()
	first := s.core.state.Lifecycle.MarkDisposed()
	s.core.mu.Unlock()
	if !first {
		return
	}
	s.driver.SignalDispose()
	s.core.Finish(nil)
	s.runDisposeHooks()
}

// RenderText formats prompt ContentBlocks into a single string.
func RenderText(content []ContentBlock) string {
	var b strings.Builder
	for _, block := range content {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		switch block.Kind {
		case ContentText:
			b.WriteString(block.Text)
		case ContentFile:
			if block.Lines != nil {
				fmt.Fprintf(&b, "@%s:%d-%d", block.Path, block.Lines.From, block.Lines.To)
			} else {
				fmt.Fprintf(&b, "@%s", block.Path)
			}
		case ContentImage:
			fmt.Fprintf(&b, "[image: %s]", block.Path)
		}
	}
	return b.String()
}

// AbsolutePath resolves path relative to cwd when not already absolute.
func AbsolutePath(cwd, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cwd, path)
}

// FileAsText renders a file attachment (and optional 1-based inclusive line range) as text.
func FileAsText(cwd, path string, lines *LineRange) (string, error) {
	full := AbsolutePath(cwd, path)
	if lines == nil {
		return fmt.Sprintf("File: %s", full), nil
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", Rejected(RejectionUnsupported, fmt.Sprintf("cannot read %s: %v", full, err))
	}
	allLines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	// Match Rust str::lines() trailing newline behavior.
	if len(allLines) > 0 && allLines[len(allLines)-1] == "" && bytes.HasSuffix(data, []byte("\n")) {
		allLines = allLines[:len(allLines)-1]
	}
	skip := 0
	if lines.From > 0 {
		skip = int(lines.From - 1)
	}
	take := 1
	if lines.To >= lines.From {
		take = int(lines.To-lines.From) + 1
	}
	var excerpt []string
	if skip < len(allLines) {
		end := min(skip+take, len(allLines))
		excerpt = allLines[skip:end]
	}
	return fmt.Sprintf("File: %s (lines %d-%d)\n```\n%s\n```", full, lines.From, lines.To, strings.Join(excerpt, "\n")), nil
}

// DetectImageMime sniffs supported image MIME types from magic bytes, falling back to extension.
func DetectImageMime(data []byte, path string) (string, bool) {
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png", true
	}
	if bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
		return "image/jpeg", true
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return "image/gif", true
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "png":
		return "image/png", true
	case "jpg", "jpeg":
		return "image/jpeg", true
	case "gif":
		return "image/gif", true
	case "webp":
		return "image/webp", true
	default:
		return "", false
	}
}

// ReadImageBytes loads an image from disk and detects its MIME type.
func ReadImageBytes(cwd, path string, unsupportedMsg func(full string) string) (string, []byte, error) {
	full := AbsolutePath(cwd, path)
	data, err := os.ReadFile(full)
	if err != nil {
		return "", nil, Rejected(RejectionUnsupported, fmt.Sprintf("cannot read %s: %v", full, err))
	}
	mime, ok := DetectImageMime(data, full)
	if !ok {
		return "", nil, Rejected(RejectionUnsupported, unsupportedMsg(full))
	}
	return mime, data, nil
}

// CheckCwd validates that cwd is non-empty and exists as a directory.
func CheckCwd(cwd string) error {
	if cwd == "" {
		return UnsupportedError("cwd", "a working directory is required")
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return UnsupportedError("cwd", fmt.Sprintf("%s is not a directory", cwd))
	}
	return nil
}

// SessionFork requests branching a new session from an existing saved session.
type SessionFork struct {
	SessionID string  `json:"sessionId"`
	Through   *string `json:"through,omitempty"`
}

// UserConfigPolicy controls whether user-level plugins, hooks, and settings are loaded.
type UserConfigPolicy string

const (
	UserConfigInclude UserConfigPolicy = "include"
	UserConfigExclude UserConfigPolicy = "exclude"
)

// InputOriginKind identifies who generated a delivered session input.
type InputOriginKind string

const (
	OriginUser     InputOriginKind = "user"
	OriginSubagent InputOriginKind = "subagent"
	OriginSystem   InputOriginKind = "system"
	OriginSchedule InputOriginKind = "schedule"
)

// InputOrigin records provenance on delivered inputs so UIs and logs can distinguish
// human prompts from subagent wakeup reports or background triggers.
type InputOrigin struct {
	Kind   InputOriginKind `json:"kind"`
	Source string          `json:"source,omitempty"`
}

// DeliverWhen controls how Deliver lands input when a turn is already active.
type DeliverWhen string

const (
	// DeliverAuto prompts when idle, steers when active (or queues if steering is unsupported).
	DeliverAuto DeliverWhen = "auto"
	// DeliverSteer requires mid-turn steering (rejected when idle or unsupported).
	DeliverSteer DeliverWhen = "steer"
	// DeliverQueue enqueues behind any active turn (starting immediately if idle).
	DeliverQueue DeliverWhen = "queue"
	// DeliverInterrupt withdraws queued inputs, aborts the active turn, merges inputs, and prompts.
	DeliverInterrupt DeliverWhen = "interrupt"
)

// DeliverDisposition reports how an accepted Deliver call landed on the session.
type DeliverDisposition string

const (
	LandedPrompted    DeliverDisposition = "prompted"
	LandedSteered     DeliverDisposition = "steered"
	LandedQueued      DeliverDisposition = "queued"
	LandedInterrupted DeliverDisposition = "interrupted"
)

// DeliverMergeFunc combines withdrawn queued inputs with the new interrupting input.
type DeliverMergeFunc func(withdrawn [][]ContentBlock, incoming []ContentBlock) []ContentBlock

// DeliverOptions configures Deliver.
type DeliverOptions struct {
	InputID string
	When    DeliverWhen
	Origin  *InputOrigin
	MaxWait time.Duration
	Merge   DeliverMergeFunc
	TraceID *string
}

// DeliverResult describes the outcome of a Deliver call.
type DeliverResult struct {
	Accepted  bool               `json:"accepted"`
	Landed    DeliverDisposition `json:"landed,omitempty"`
	InputID   string             `json:"inputId"`
	Withdrawn []string           `json:"withdrawn,omitempty"`
	Outcome   ControlOutcome     `json:"outcome"`
}

const defaultInterruptMaxWait = 15 * time.Second

func defaultMergeBlocks(withdrawn [][]ContentBlock, incoming []ContentBlock) []ContentBlock {
	if len(withdrawn) == 0 {
		return slices.Clone(incoming)
	}
	var out []ContentBlock
	for _, group := range withdrawn {
		out = append(out, group...)
	}
	out = append(out, incoming...)
	return out
}

// Deliver sends host- or user-generated input to sess at the appropriate moment:
// starting a turn when idle, steering or queueing when busy, or interrupting and merging when requested.
func Deliver(ctx context.Context, sess Session, content []ContentBlock, opts DeliverOptions) (DeliverResult, error) {
	if sess == nil {
		return DeliverResult{}, Rejected(RejectionDisposed, "session is nil")
	}
	inputID := strings.TrimSpace(opts.InputID)
	if inputID == "" {
		inputID = uuid.New().String()
	}
	when := opts.When
	if when == "" {
		when = DeliverAuto
	}
	turnOpts := TurnOptions{
		TraceID: opts.TraceID,
		Origin:  opts.Origin,
	}

	if cs, ok := sess.(*CoreSession); ok {
		return cs.deliverBlocks(ctx, content, inputID, when, opts, turnOpts)
	}
	return deliverGenericSession(ctx, sess, content, inputID, when, opts, turnOpts)
}

func (s *CoreSession) deliverBlocks(
	ctx context.Context,
	content []ContentBlock,
	inputID string,
	when DeliverWhen,
	opts DeliverOptions,
	turnOpts TurnOptions,
) (DeliverResult, error) {
	switch when {
	case DeliverSteer:
		out, actionErr, fatalErr := s.dispatch(ctx, ActionSteer, content, RenderText(content), inputID, "", turnOpts)
		if fatalErr != nil {
			return DeliverResult{}, fatalErr
		}
		return DeliverResult{
			Accepted: out.Status == ControlAccepted && actionErr == nil,
			Landed:   LandedSteered,
			InputID:  inputID,
			Outcome:  out,
		}, actionErr

	case DeliverQueue:
		return s.deliverViaQueue(ctx, content, inputID, turnOpts)

	case DeliverInterrupt:
		maxWait := opts.MaxWait
		if maxWait <= 0 {
			maxWait = defaultInterruptMaxWait
		}
		mergeFn := opts.Merge
		if mergeFn == nil {
			mergeFn = defaultMergeBlocks
		}
		rx := s.Events()
		withdrawnIDs, withdrawnBlocks, active := s.drainHeldQueueForInterrupt()
		if active {
			_, _, fatalErr := s.dispatch(ctx, ActionAbort, nil, "", "", "", turnOpts)
			if fatalErr != nil {
				return DeliverResult{}, fatalErr
			}
			waitCtx, cancel := context.WithTimeout(ctx, maxWait)
			_ = waitUntilIdle(waitCtx, s, rx)
			cancel()
		}
		merged := mergeFn(withdrawnBlocks, content)
		res, err := s.deliverAutoLoop(ctx, merged, inputID, turnOpts)
		if res.Accepted {
			res.Landed = LandedInterrupted
		}
		res.Withdrawn = withdrawnIDs
		return res, err

	default:
		return s.deliverAutoLoop(ctx, content, inputID, turnOpts)
	}
}

func (s *CoreSession) drainHeldQueueForInterrupt() ([]string, [][]ContentBlock, bool) {
	s.core.mu.Lock()
	defer s.core.mu.Unlock()
	active := s.core.state.Fold.TurnActive() || s.core.state.Compaction.IsActive()
	if len(s.core.state.Queue) == 0 {
		return nil, nil, active
	}
	ids := make([]string, 0, len(s.core.state.Queue))
	blocks := make([][]ContentBlock, 0, len(s.core.state.Queue))
	for _, item := range s.core.state.Queue {
		if item.id != "" {
			ids = append(ids, item.id)
		}
		blocks = append(blocks, item.content)
	}
	s.core.state.Queue = nil
	return ids, blocks, active
}

func (s *CoreSession) deliverViaQueue(
	ctx context.Context,
	content []ContentBlock,
	inputID string,
	turnOpts TurnOptions,
) (DeliverResult, error) {
	wasBusy := s.core.TurnActive() || s.core.Compaction().IsActive()
	out, actionErr, fatalErr := s.dispatch(ctx, ActionQueue, content, RenderText(content), inputID, "", turnOpts)
	if fatalErr != nil {
		return DeliverResult{}, fatalErr
	}
	landed := LandedQueued
	if !wasBusy && out.Status == ControlAccepted && s.core.TurnActive() {
		landed = LandedPrompted
	}
	return DeliverResult{
		Accepted: out.Status == ControlAccepted && actionErr == nil,
		Landed:   landed,
		InputID:  inputID,
		Outcome:  out,
	}, actionErr
}

func (s *CoreSession) deliverAutoLoop(
	ctx context.Context,
	content []ContentBlock,
	inputID string,
	turnOpts TurnOptions,
) (DeliverResult, error) {
	for range 3 {
		if !s.core.TurnActive() && !s.core.Compaction().IsActive() {
			out, actionErr, fatalErr := s.dispatch(ctx, ActionPrompt, content, RenderText(content), inputID, "", turnOpts)
			if fatalErr != nil {
				return DeliverResult{}, fatalErr
			}
			if out.Status == ControlAccepted && actionErr == nil {
				return DeliverResult{
					Accepted: true,
					Landed:   LandedPrompted,
					InputID:  inputID,
					Outcome:  out,
				}, nil
			}
			if code, ok := RejectionCodeOf(actionErr); !ok || (code != RejectionBusy && code != "compacting") {
				return DeliverResult{
					Accepted: false,
					InputID:  inputID,
					Outcome:  out,
				}, actionErr
			}
		}

		if s.capabilities.Steer && !s.core.Compaction().IsActive() {
			out, actionErr, fatalErr := s.dispatch(ctx, ActionSteer, content, RenderText(content), inputID, "", turnOpts)
			if fatalErr != nil {
				return DeliverResult{}, fatalErr
			}
			if out.Status == ControlAccepted && actionErr == nil {
				return DeliverResult{
					Accepted: true,
					Landed:   LandedSteered,
					InputID:  inputID,
					Outcome:  out,
				}, nil
			}
			if code, ok := RejectionCodeOf(actionErr); ok && code == RejectionNoActiveTurn {
				// Active turn settled right before Steer; retry Prompt on next iteration.
				continue
			}
			// Unsupported or runtime_refused mid-turn steering falls back to Queue.
		}

		return s.deliverViaQueue(ctx, content, inputID, turnOpts)
	}
	return s.deliverViaQueue(ctx, content, inputID, turnOpts)
}

func deliverGenericSession(
	ctx context.Context,
	sess Session,
	content []ContentBlock,
	inputID string,
	when DeliverWhen,
	opts DeliverOptions,
	turnOpts TurnOptions,
) (DeliverResult, error) {
	text := RenderText(content)
	switch when {
	case DeliverSteer:
		err := sess.Steer(ctx, content)
		if err != nil {
			return DeliverResult{Accepted: false, InputID: inputID}, err
		}
		return DeliverResult{
			Accepted: true,
			Landed:   LandedSteered,
			InputID:  inputID,
			Outcome:  ControlOutcome{Action: ActionSteer, Status: ControlAccepted, InputID: inputID},
		}, nil
	case DeliverQueue:
		ins, ok := InspectSession(sess)
		if !ok {
			return DeliverResult{Accepted: false, InputID: inputID}, UnsupportedError("queue", "session does not support queuing")
		}
		err := ins.QueueWith(ctx, content, turnOpts)
		if err != nil {
			return DeliverResult{Accepted: false, InputID: inputID}, err
		}
		return DeliverResult{
			Accepted: true,
			Landed:   LandedQueued,
			InputID:  inputID,
			Outcome:  ControlOutcome{Action: ActionQueue, Status: ControlAccepted, InputID: inputID},
		}, nil
	case DeliverInterrupt:
		maxWait := opts.MaxWait
		if maxWait <= 0 {
			maxWait = defaultInterruptMaxWait
		}
		rx := sess.Events()
		_ = sess.Abort(ctx)
		waitCtx, cancel := context.WithTimeout(ctx, maxWait)
		_ = waitUntilIdle(waitCtx, sess, rx)
		cancel()
	}

	if sess.Status() == StatusIdle || sess.Status() == StatusWaitingReply {
		if err := sess.PromptWith(ctx, content, turnOpts); err == nil {
			return DeliverResult{
				Accepted: true,
				Landed:   LandedPrompted,
				InputID:  inputID,
				Outcome:  ControlOutcome{Action: ActionPrompt, Status: ControlAccepted, InputID: inputID},
			}, nil
		}
	}
	if err := sess.Steer(ctx, content); err == nil {
		return DeliverResult{
			Accepted: true,
			Landed:   LandedSteered,
			InputID:  inputID,
			Outcome:  ControlOutcome{Action: ActionSteer, Status: ControlAccepted, InputID: inputID},
		}, nil
	}
	ins, ok := InspectSession(sess)
	if !ok {
		return DeliverResult{Accepted: false, InputID: inputID}, UnsupportedError("queue", "session does not support queuing")
	}
	out, err := ins.ControlWith(ctx, ActionQueue, text, inputID, "", turnOpts)
	if err != nil {
		return DeliverResult{Accepted: false, InputID: inputID, Outcome: out}, err
	}
	return DeliverResult{
		Accepted: out.Status == ControlAccepted,
		Landed:   LandedQueued,
		InputID:  inputID,
		Outcome:  out,
	}, nil
}

func waitUntilIdle(ctx context.Context, sess Session, rx <-chan Event) error {
	switch sess.Status() {
	case StatusIdle, StatusEnded, StatusFailed:
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-rx:
			if !ok {
				return nil
			}
			if len(ev.AgentPath) == 0 && (ev.Kind.Type == EventTurnFinished || ev.Kind.Type == EventSessionEnded) {
				return nil
			}
		}
	}
}

// Withdraw removes a previously queued input identified by inputID before it starts a turn.
func Withdraw(ctx context.Context, sess Session, inputID string) (ControlOutcome, error) {
	ins, ok := InspectSession(sess)
	if !ok {
		return ControlOutcome{Action: ActionWithdraw, Status: ControlUnsupported, InputID: inputID}, UnsupportedError("withdraw", "session does not support control actions")
	}
	return ins.Control(ctx, ActionWithdraw, inputID, inputID, "")
}

// Compact triggers native manual context compaction on sess.
func Compact(ctx context.Context, sess Session) (ControlOutcome, error) {
	ins, ok := InspectSession(sess)
	if !ok {
		return ControlOutcome{Action: ActionCompact, Status: ControlUnsupported}, UnsupportedError("compact", "session does not support control actions")
	}
	return ins.Control(ctx, ActionCompact, "", "", "")
}

// StopTask stops a single native background task without aborting the parent turn.
func StopTask(ctx context.Context, sess Session, taskID string) (ControlOutcome, error) {
	ins, ok := InspectSession(sess)
	if !ok {
		return ControlOutcome{Action: ActionStopTask, Status: ControlUnsupported}, UnsupportedError("stop_task", "session does not support control actions")
	}
	return ins.Control(ctx, ActionStopTask, taskID, "", "")
}

// TurnResult captures the settled outcome, root assistant text, usage, and structured failure of one turn.
type TurnResult struct {
	SessionID string         `json:"sessionId"`
	Reason    StopReason     `json:"reason"`
	Text      string         `json:"text"`
	Usage     Usage          `json:"usage"`
	Failure   *FailureDetail `json:"failure,omitempty"`
}

// PromptAndWait subscribes to sess before dispatching content, waits for the root turn
// to settle (or the session to exit), and returns the collected root text and outcome.
func PromptAndWait(ctx context.Context, sess Session, content []ContentBlock, opts TurnOptions) (TurnResult, error) {
	rx := sess.Events()
	if err := sess.PromptWith(ctx, content, opts); err != nil {
		return TurnResult{}, err
	}
	var text strings.Builder
	var lastErr string
	for {
		select {
		case <-ctx.Done():
			_ = sess.Abort(context.Background())
			return TurnResult{}, ctx.Err()
		case ev, ok := <-rx:
			if !ok {
				res := TurnResult{
					SessionID: sess.ID(),
					Reason:    StopError,
					Text:      text.String(),
				}
				reason := lastErr
				if reason == "" {
					reason = "runtime_exited: session closed before turn finished"
				}
				fd := ParseFailure(reason)
				res.Failure = &fd
				return res, nil
			}
			if len(ev.AgentPath) != 0 {
				continue
			}
			switch ev.Kind.Type {
			case EventTextDelta:
				text.WriteString(ev.Kind.Text)
			case EventError:
				lastErr = ev.Kind.Message
			case EventTurnFinished:
				res := TurnResult{
					SessionID: sess.ID(),
					Reason:    ev.Kind.Reason,
					Text:      text.String(),
					Usage:     ev.Kind.Usage,
					Failure:   ev.Kind.Failure,
				}
				if res.Reason == StopError && res.Failure == nil {
					reason := lastErr
					if reason == "" {
						reason = "turn failed"
					}
					fd := ParseFailure(reason)
					res.Failure = &fd
				}
				return res, nil
			case EventSessionEnded:
				res := TurnResult{
					SessionID: sess.ID(),
					Reason:    StopError,
					Text:      text.String(),
				}
				reason := lastErr
				if reason == "" {
					reason = "runtime_exited: session ended before turn finished"
				}
				fd := ParseFailure(reason)
				res.Failure = &fd
				return res, nil
			}
		}
	}
}

// CoalesceOptions configures CoalesceEvents.
type CoalesceOptions struct {
	// MaxHold bounds how long buffered text_delta or thinking_delta chunks wait during a quiet pause.
	// Zero flushes only when event type/agent changes or the input stream closes.
	MaxHold time.Duration
}

// CoalesceEvents merges consecutive root or sub-agent text_delta and thinking_delta events
// sharing the same AgentPath into single chunks, keeping the last piece's Seq and AtMs envelope.
func CoalesceEvents(ctx context.Context, in <-chan Event, opts CoalesceOptions) <-chan Event {
	out := make(chan Event, 256)
	tg := kitcore.NewTaskGroup(ctx)
	tg.Go("oar.coalesce_events", func(ctx context.Context) {
		defer close(out)
		var (
			hasPending bool
			pending    Event
			buf        strings.Builder
			timer      *time.Timer
			timerC     <-chan time.Time
		)
		stopTimer := func() {
			if timer != nil {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
			}
			timerC = nil
		}
		armTimer := func() {
			if opts.MaxHold <= 0 {
				return
			}
			if timer == nil {
				timer = time.NewTimer(opts.MaxHold)
			} else {
				stopTimer()
				timer.Reset(opts.MaxHold)
			}
			timerC = timer.C
		}
		flush := func() bool {
			if !hasPending {
				return true
			}
			stopTimer()
			ev := pending
			ev.Kind.Text = buf.String()
			buf.Reset()
			hasPending = false
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}

		for {
			select {
			case <-ctx.Done():
				stopTimer()
				return
			case <-timerC:
				if !flush() {
					return
				}
			case ev, ok := <-in:
				if !ok {
					_ = flush()
					return
				}
				isDelta := ev.Kind.Type == EventTextDelta || ev.Kind.Type == EventThinkingDelta
				if isDelta {
					if hasPending && pending.Kind.Type == ev.Kind.Type && slices.Equal(pending.AgentPath, ev.AgentPath) {
						buf.WriteString(ev.Kind.Text)
						pending.Seq = ev.Seq
						pending.AtMs = ev.AtMs
						continue
					}
					if !flush() {
						return
					}
					hasPending = true
					pending = ev
					pending.AgentPath = slices.Clone(ev.AgentPath)
					buf.WriteString(ev.Kind.Text)
					armTimer()
					continue
				}
				if !flush() {
					return
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	})
	return out
}

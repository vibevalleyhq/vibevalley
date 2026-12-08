package moss

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

const (
	defaultMaxConcurrency   = 2
	defaultMaxQueue         = 8
	defaultExecutionTimeout = 600 * time.Second
	defaultCancelGrace      = 5 * time.Second
	defaultAckTimeout       = 15 * time.Second
	defaultMaxPendingWrites = 256
	defaultMaxTaskRecords   = 4096
)

// RunLimits communicates active progress byte and final result character budgets to a TaskRunner.
type RunLimits struct {
	MaxProgressBytes int
	MaxResultChars   int
}

// RunContext is handed to TaskRunner.Run for cancellation, limits, and progress reporting.
type RunContext struct {
	// Ctx is cancelled on user cancellation, execution timeout, disconnect, or bridge close.
	// The runner must stop all owned work before returning.
	Ctx      context.Context
	Limits   RunLimits
	Progress *ProgressSink
}

// ReportProgress emits a silent progress milestone (session.thinking.append).
func (c RunContext) ReportProgress(text string) (bool, error) {
	return c.Progress.Report(text)
}

// ReportProgressWith emits a progress milestone with explicit ProgressOptions.
func (c RunContext) ReportProgressWith(text string, opts ProgressOptions) (bool, error) {
	return c.Progress.ReportWith(text, opts)
}

// RunnerErrorKind classifies failures returned by a TaskRunner or ResultSummarizer.
type RunnerErrorKind string

const (
	RunnerErrCancelled   RunnerErrorKind = "cancelled"
	RunnerErrUnavailable RunnerErrorKind = "unavailable"
	RunnerErrTimedOut    RunnerErrorKind = "timed_out"
	RunnerErrFailed      RunnerErrorKind = "failed"
)

// RunnerError is a typed error returned by a TaskRunner or ResultSummarizer.
type RunnerError struct {
	Kind    RunnerErrorKind
	Message string
}

// NewRunnerCancelledError constructs a Cancelled RunnerError.
func NewRunnerCancelledError() *RunnerError {
	return &RunnerError{Kind: RunnerErrCancelled, Message: "cancelled"}
}

// NewRunnerUnavailableError constructs an Unavailable RunnerError.
func NewRunnerUnavailableError(msg string) *RunnerError {
	return &RunnerError{Kind: RunnerErrUnavailable, Message: msg}
}

// NewRunnerTimedOutError constructs a TimedOut RunnerError.
func NewRunnerTimedOutError(msg string) *RunnerError {
	return &RunnerError{Kind: RunnerErrTimedOut, Message: msg}
}

// NewRunnerFailedError constructs a Failed RunnerError.
func NewRunnerFailedError(msg string) *RunnerError {
	return &RunnerError{Kind: RunnerErrFailed, Message: msg}
}

func (e *RunnerError) Error() string {
	if e == nil {
		return ""
	}
	if e.Kind == RunnerErrCancelled && e.Message == "" {
		return "cancelled"
	}
	return e.Message
}

// TaskRunner is the unified client-side delegation executor contract.
type TaskRunner interface {
	Run(ctx RunContext, task Task) (string, error)
}

// FnRunner wraps a function as a TaskRunner.
type FnRunner struct {
	Fn func(ctx RunContext, task Task) (string, error)
}

// Run invokes the wrapped function.
func (r FnRunner) Run(ctx RunContext, task Task) (string, error) {
	return r.Fn(ctx, task)
}

// RunnerFn constructs a TaskRunner from a function.
func RunnerFn(fn func(ctx RunContext, task Task) (string, error)) TaskRunner {
	return FnRunner{Fn: fn}
}

// ResultSummarizer is invoked when a runner's final answer exceeds MAX_CONTENT_CHARS (2000 runes).
type ResultSummarizer func(ctx context.Context, raw string, task Task, maxChars int) (string, error)

// ErrorObserver is notified on fatal or executor-level LiveErrors.
type ErrorObserver func(err *LiveError)

// EventSender is the outbound frame delivery sink for DelegationBridge.
type EventSender func(ctx context.Context, frame OutboundFrame) error

// RunnerOptions configures DelegationBridge (mirrors `@mossai/mosslive`'s RunnerOptions).
type RunnerOptions struct {
	Runner           TaskRunner
	OnError          ErrorObserver
	MaxConcurrency   int
	MaxQueue         int
	ExecutionTimeout *time.Duration // nil disables execution deadline; default 600s
	MaxProgressBytes int
	MaxPendingWrites *int // nil removes cap; default 256
	MaxTaskRecords   *int // nil removes cap; default 4096
	SummarizeResult  ResultSummarizer
	CancelGrace      time.Duration
	AckTimeout       time.Duration
}

// NewRunnerOptions constructs RunnerOptions with documented defaults.
func NewRunnerOptions(runner TaskRunner) RunnerOptions {
	execTO := defaultExecutionTimeout
	maxPending := defaultMaxPendingWrites
	maxRecords := defaultMaxTaskRecords
	return RunnerOptions{
		Runner:           runner,
		MaxConcurrency:   defaultMaxConcurrency,
		MaxQueue:         defaultMaxQueue,
		ExecutionTimeout: &execTO,
		MaxProgressBytes: MAX_PROGRESS_BYTES,
		MaxPendingWrites: &maxPending,
		MaxTaskRecords:   &maxRecords,
		CancelGrace:      defaultCancelGrace,
		AckTimeout:       defaultAckTimeout,
	}
}

func (o RunnerOptions) WithOnError(obs ErrorObserver) RunnerOptions {
	o.OnError = obs
	return o
}

func (o RunnerOptions) WithMaxConcurrency(n int) RunnerOptions {
	o.MaxConcurrency = n
	return o
}

func (o RunnerOptions) WithMaxQueue(n int) RunnerOptions {
	o.MaxQueue = n
	return o
}

func (o RunnerOptions) WithExecutionTimeout(d *time.Duration) RunnerOptions {
	if d == nil {
		o.ExecutionTimeout = nil
	} else {
		v := *d
		o.ExecutionTimeout = &v
	}
	return o
}

func (o RunnerOptions) WithMaxProgressBytes(n int) RunnerOptions {
	o.MaxProgressBytes = n
	return o
}

func (o RunnerOptions) WithMaxPendingWrites(cap *int) RunnerOptions {
	if cap == nil {
		o.MaxPendingWrites = nil
	} else {
		v := *cap
		o.MaxPendingWrites = &v
	}
	return o
}

func (o RunnerOptions) WithMaxTaskRecords(cap *int) RunnerOptions {
	if cap == nil {
		o.MaxTaskRecords = nil
	} else {
		v := *cap
		o.MaxTaskRecords = &v
	}
	return o
}

func (o RunnerOptions) WithSummarizer(fn ResultSummarizer) RunnerOptions {
	o.SummarizeResult = fn
	return o
}

func (o RunnerOptions) WithCancelGrace(d time.Duration) RunnerOptions {
	o.CancelGrace = d
	return o
}

func (o RunnerOptions) WithAckTimeout(d time.Duration) RunnerOptions {
	o.AckTimeout = d
	return o
}

func (o RunnerOptions) validate() error {
	if o.MaxConcurrency <= 0 {
		return NewLiveError(LiveErrInvalidConcurrency)
	}
	if o.MaxQueue < 0 {
		return NewLiveError(LiveErrInvalidQueue)
	}
	if o.ExecutionTimeout != nil && *o.ExecutionTimeout <= 0 {
		return NewLiveError(LiveErrInvalidTimeout)
	}
	if o.CancelGrace <= 0 {
		return NewLiveError(LiveErrInvalidCancelGrace)
	}
	if o.AckTimeout <= 0 {
		return NewLiveError(LiveErrInvalidAckTimeout)
	}
	if o.MaxProgressBytes <= 0 {
		return NewLiveError(LiveErrInvalidProgressLimit)
	}
	if o.MaxPendingWrites != nil && *o.MaxPendingWrites <= 0 {
		return NewLiveError(LiveErrInvalidPendingCapacity)
	}
	if o.MaxTaskRecords != nil && *o.MaxTaskRecords <= 0 {
		return NewLiveError(LiveErrInvalidTaskCapacity)
	}
	return nil
}

// BridgeStats is a snapshot of live DelegationBridge counters.
type BridgeStats struct {
	Active  int
	Queued  int
	Pending int
	Tasks   int
}

type taskEntry struct {
	task       Task
	ctx        context.Context
	cancel     context.CancelFunc
	started    atomic.Bool
	settled    atomic.Bool
	cancelled  atomic.Bool // true only on explicit cancellation or shutdown (not execution timeout)
	finalSent  atomic.Bool
	timerMu    sync.Mutex
	execTimer  *time.Timer
	graceTimer *time.Timer
}

func newTaskEntry(task Task) *taskEntry {
	ctx, cancel := context.WithCancel(context.Background())
	return &taskEntry{
		task:   task,
		ctx:    ctx,
		cancel: cancel,
	}
}

func (e *taskEntry) clearTimers() {
	e.timerMu.Lock()
	if e.execTimer != nil {
		e.execTimer.Stop()
		e.execTimer = nil
	}
	if e.graceTimer != nil {
		e.graceTimer.Stop()
		e.graceTimer = nil
	}
	e.timerMu.Unlock()
}

type pendingWrite struct {
	delegationID string
	ackTimer     *time.Timer
}

type writeCmd struct {
	eventID string
	entry   *taskEntry
	frame   OutboundFrame
	flushCh chan struct{}
}

// DelegationBridge manages `delegation: {"type":"client"}` tasks for one MOSS Live session.
// One bridge belongs to one live session and never opens or reconnects sockets itself.
type DelegationBridge struct {
	opts   RunnerOptions
	limits RunLimits
	sender EventSender

	mu           sync.Mutex
	sessionID    string
	closed       bool
	closing      bool
	active       int
	entries      map[string]*taskEntry
	queue        []*taskEntry
	pending      map[string]*pendingWrite
	idleCh       chan struct{}
	closeDoneCh  chan struct{}
	closeResult  error
	hasCloseRes  bool
	writerCtx    context.Context
	writerCancel context.CancelFunc

	writeMu     sync.Mutex
	writeQueue  []writeCmd
	writeNotify chan struct{}
	writeClosed bool

	tg *core.TaskGroup
	wg sync.WaitGroup
}

// NewDelegationBridge creates a DelegationBridge bound to an outbound EventSender.
func NewDelegationBridge(opts RunnerOptions, sessionID string, sender EventSender) (*DelegationBridge, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}
	writerCtx, writerCancel := context.WithCancel(context.Background())
	b := &DelegationBridge{
		opts: opts,
		limits: RunLimits{
			MaxProgressBytes: opts.MaxProgressBytes,
			MaxResultChars:   MAX_CONTENT_CHARS,
		},
		sender:       sender,
		sessionID:    sessionID,
		entries:      make(map[string]*taskEntry),
		pending:      make(map[string]*pendingWrite),
		idleCh:       make(chan struct{}),
		closeDoneCh:  make(chan struct{}),
		writerCtx:    writerCtx,
		writerCancel: writerCancel,
		writeNotify:  make(chan struct{}, 1),
		tg:           core.NewTaskGroup(context.Background()),
	}

	b.wg.Add(1)
	b.tg.Go("moss-bridge-writer", func(_ context.Context) {
		b.writerLoop()
	})
	return b, nil
}

func (b *DelegationBridge) enqueueWrite(cmd writeCmd) bool {
	b.writeMu.Lock()
	if b.writeClosed {
		b.writeMu.Unlock()
		return false
	}
	b.writeQueue = append(b.writeQueue, cmd)
	b.writeMu.Unlock()
	select {
	case b.writeNotify <- struct{}{}:
	default:
	}
	return true
}

func (b *DelegationBridge) closeWriteQueue() {
	b.writeMu.Lock()
	b.writeClosed = true
	b.writeMu.Unlock()
	select {
	case b.writeNotify <- struct{}{}:
	default:
	}
}

func (b *DelegationBridge) writerLoop() {
	defer b.wg.Done()
	for {
		b.writeMu.Lock()
		if len(b.writeQueue) == 0 {
			done := b.writeClosed
			b.writeMu.Unlock()
			if done {
				return
			}
			<-b.writeNotify
			continue
		}
		cmd := b.writeQueue[0]
		b.writeQueue = b.writeQueue[1:]
		b.writeMu.Unlock()

		if cmd.flushCh != nil {
			close(cmd.flushCh)
			continue
		}

		skip := false
		b.mu.Lock()
		if b.closed || cmd.entry.cancelled.Load() {
			if pw, ok := b.pending[cmd.eventID]; ok {
				pw.ackTimer.Stop()
				delete(b.pending, cmd.eventID)
			}
			skip = true
		}
		b.mu.Unlock()
		if skip {
			continue
		}

		if err := b.sender(b.writerCtx, cmd.frame); err != nil {
			b.fatal(LiveErrDeliveryFailed)
		}
	}
}

func (b *DelegationBridge) notify(code LiveErrorCode) {
	if b.opts.OnError != nil {
		b.opts.OnError(NewLiveError(code))
	}
}

func (b *DelegationBridge) signalIdleLocked() {
	close(b.idleCh)
	b.idleCh = make(chan struct{})
}

func (b *DelegationBridge) clearPendingLocked() {
	for id, pw := range b.pending {
		pw.ackTimer.Stop()
		delete(b.pending, id)
	}
}

func (b *DelegationBridge) stopEntryLocked(entry *taskEntry) {
	if entry.cancelled.Swap(true) {
		return
	}
	entry.cancel()
	did := entry.task.DelegationID
	for id, pw := range b.pending {
		if pw.delegationID == did {
			pw.ackTimer.Stop()
			delete(b.pending, id)
		}
	}
	if entry.settled.Load() || !entry.started.Load() {
		entry.settled.Store(true)
		entry.clearTimers()
		return
	}
	b.armCancelGrace(entry)
}

func (b *DelegationBridge) armCancelGrace(entry *taskEntry) {
	entry.timerMu.Lock()
	if entry.graceTimer != nil {
		entry.timerMu.Unlock()
		return
	}
	entry.graceTimer = time.AfterFunc(b.opts.CancelGrace, func() {
		if !entry.settled.Load() {
			b.fatal(LiveErrCancellationUnconfirmed)
		}
	})
	entry.timerMu.Unlock()
}

func (b *DelegationBridge) fatal(code LiveErrorCode) {
	b.mu.Lock()
	notify := false
	if !b.closed {
		b.closed = true
		b.clearPendingLocked()
		for _, entry := range b.entries {
			b.stopEntryLocked(entry)
		}
		b.queue = nil
		b.signalIdleLocked()
		notify = true
	}
	b.mu.Unlock()
	if notify {
		b.notify(code)
	}
}

func (b *DelegationBridge) appendLocked(entry *taskEntry, content string, status AppendStatus, spoken bool) (bool, *LiveErrorCode, error) {
	if b.closed || entry.cancelled.Load() || entry.finalSent.Load() {
		return false, nil, nil
	}
	if !isValidContent(content) {
		return false, nil, NewLiveError(LiveErrOutputMustBe1To2000Chars)
	}
	if b.opts.MaxPendingWrites != nil && len(b.pending) >= *b.opts.MaxPendingWrites {
		code := LiveErrDeliveryCapacity
		return false, &code, nil
	}
	if status != AppendStatusInProgress {
		entry.finalSent.Store(true)
	}
	eventID := newUUIDv7()
	did := entry.task.DelegationID
	var frame OutboundFrame
	if spoken {
		frame = NewCommentaryAppendFrame(eventID, did, content, status)
	} else {
		frame = NewThinkingAppendFrame(eventID, did, content, status)
	}

	ackTimer := time.AfterFunc(b.opts.AckTimeout, func() {
		b.mu.Lock()
		_, stillPending := b.pending[eventID]
		b.mu.Unlock()
		if stillPending {
			b.fatal(LiveErrDeliveryUnconfirmed)
		}
	})
	b.pending[eventID] = &pendingWrite{
		delegationID: did,
		ackTimer:     ackTimer,
	}
	b.enqueueWrite(writeCmd{
		eventID: eventID,
		entry:   entry,
		frame:   frame,
	})
	return true, nil, nil
}

func (b *DelegationBridge) appendFrame(entry *taskEntry, content string, status AppendStatus, spoken bool) (bool, error) {
	b.mu.Lock()
	accepted, fatalCode, err := b.appendLocked(entry, content, status, spoken)
	b.mu.Unlock()
	if err != nil {
		return false, err
	}
	if fatalCode != nil {
		b.fatal(*fatalCode)
	}
	return accepted, nil
}

func (b *DelegationBridge) pump() {
	b.mu.Lock()
	var batch []*taskEntry
	for !b.closed && b.active < b.opts.MaxConcurrency && len(b.queue) > 0 {
		entry := b.queue[0]
		b.queue = b.queue[1:]
		if entry.cancelled.Load() {
			continue
		}
		b.active++
		entry.started.Store(true)
		batch = append(batch, entry)
	}
	b.signalIdleLocked()
	b.mu.Unlock()

	for _, entry := range batch {
		b.spawnEntry(entry)
	}
}

func (b *DelegationBridge) spawnEntry(entry *taskEntry) {
	if b.opts.ExecutionTimeout != nil {
		timeout := *b.opts.ExecutionTimeout
		entry.timerMu.Lock()
		entry.execTimer = time.AfterFunc(timeout, func() {
			if entry.cancelled.Load() || entry.settled.Load() {
				return
			}
			_, _ = b.appendFrame(entry, "Task exceeded the execution time limit.", AppendStatusFailed, true)
			// Preserve failure delivery while signalling cancellation to the runner.
			entry.cancel()
			b.armCancelGrace(entry)
		})
		entry.timerMu.Unlock()
	}

	b.wg.Add(1)
	b.tg.Go("moss-bridge-task", func(_ context.Context) {
		defer b.wg.Done()
		progress, err := NewProgressSink(
			func(text string, opts ProgressOptions) bool {
				ok, _ := b.appendFrame(entry, text, AppendStatusInProgress, opts.Spoken)
				return ok
			},
			func() bool {
				b.mu.Lock()
				closed := b.closed
				b.mu.Unlock()
				return entry.ctx.Err() == nil && !entry.settled.Load() && !closed
			},
			b.limits.MaxProgressBytes,
		)
		if err != nil {
			panic(fmt.Sprintf("validated max_progress_bytes: %v", err))
		}

		ctx := RunContext{
			Ctx:      entry.ctx,
			Limits:   b.limits,
			Progress: progress,
		}

		var result string
		var runErr error
		if entry.ctx.Err() != nil {
			runErr = NewRunnerCancelledError()
		} else {
			result, runErr = b.opts.Runner.Run(ctx, entry.task.Clone())
		}

		if entry.ctx.Err() == nil {
			if runErr == nil {
				finalText := result
				haveFinal := true
				if runeCount(result) > MAX_CONTENT_CHARS {
					if b.opts.SummarizeResult != nil {
						summarized, sumErr := b.opts.SummarizeResult(entry.ctx, result, entry.task.Clone(), MAX_CONTENT_CHARS)
						if sumErr == nil {
							finalText = summarized
						} else {
							haveFinal = false
						}
					} else {
						haveFinal = false
					}
				}
				if entry.ctx.Err() == nil {
					if haveFinal {
						if _, appErr := b.appendFrame(entry, finalText, AppendStatusCompleted, true); appErr != nil {
							b.notify(LiveErrExecutorFailed)
							_, _ = b.appendFrame(entry, "Task execution failed.", AppendStatusFailed, true)
						}
					} else {
						b.notify(LiveErrExecutorFailed)
						_, _ = b.appendFrame(entry, "Task execution failed.", AppendStatusFailed, true)
					}
				}
			} else {
				b.notify(LiveErrExecutorFailed)
				_, _ = b.appendFrame(entry, "Task execution failed.", AppendStatusFailed, true)
			}
		}

		entry.settled.Store(true)
		entry.clearTimers()

		b.mu.Lock()
		if b.active > 0 {
			b.active--
		}
		b.signalIdleLocked()
		b.mu.Unlock()

		b.pump()
	})
}

// SessionID returns the attached session_id (empty before attach).
func (b *DelegationBridge) SessionID() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sessionID
}

// IsClosed reports whether the bridge has closed (explicitly or fatally).
func (b *DelegationBridge) IsClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

// Stats returns a snapshot of current active, queued, pending, and lifetime task record counts.
func (b *DelegationBridge) Stats() BridgeStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return BridgeStats{
		Active:  b.active,
		Queued:  len(b.queue),
		Pending: len(b.pending),
		Tasks:   len(b.entries),
	}
}

// HandleText decodes one raw WebSocket text frame and routes it through Handle.
// Returns (true, nil) if handled by the bridge, (false, nil) if unrelated.
func (b *DelegationBridge) HandleText(raw string) (bool, error) {
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return false, nil
	}
	ev, err := DecodeInbound(raw)
	if err != nil {
		return false, err
	}
	return b.Handle(ev)
}

// Handle processes a pre-decoded InboundEvent.
func (b *DelegationBridge) Handle(ev InboundEvent) (bool, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return false, nil
	}
	b.mu.Unlock()

	switch ev.Kind {
	case InboundSessionAttached:
		if ev.SessionID == "" || ev.Delegation != "client" {
			return false, NewLiveError(LiveErrClientDelegationRequired)
		}
		b.mu.Lock()
		if b.sessionID != "" && b.sessionID != ev.SessionID {
			b.mu.Unlock()
			return false, NewLiveError(LiveErrSessionChanged)
		}
		b.sessionID = ev.SessionID
		b.mu.Unlock()
		return true, nil

	case InboundDelegationCreated:
		var fatalCode *LiveErrorCode
		shouldPump := false

		b.mu.Lock()
		if b.sessionID == "" {
			b.mu.Unlock()
			return false, NewLiveError(LiveErrSessionNotAttached)
		}
		created := ev.Created
		task := Task{
			SessionID:    b.sessionID,
			DelegationID: created.DelegationID,
			Objective:    created.Objective,
			Purpose:      created.Purpose,
			Context:      created.Context,
		}
		if old, exists := b.entries[task.DelegationID]; exists {
			if !old.task.Equal(task) {
				b.mu.Unlock()
				return false, NewLiveError(LiveErrDelegationConflict)
			}
			b.mu.Unlock()
			return true, nil
		}
		if b.opts.MaxTaskRecords != nil && len(b.entries) >= *b.opts.MaxTaskRecords {
			code := LiveErrSessionTaskCapacity
			fatalCode = &code
		} else {
			entry := newTaskEntry(task)
			b.entries[task.DelegationID] = entry
			if b.active >= b.opts.MaxConcurrency && len(b.queue) >= b.opts.MaxQueue {
				_, capErr, appErr := b.appendLocked(entry, "Task queue is full.", AppendStatusFailed, true)
				if appErr != nil {
					b.mu.Unlock()
					return false, appErr
				}
				entry.settled.Store(true)
				fatalCode = capErr
			} else {
				b.queue = append(b.queue, entry)
				b.signalIdleLocked()
				shouldPump = true
			}
		}
		b.mu.Unlock()

		if fatalCode != nil {
			b.fatal(*fatalCode)
		} else if shouldPump {
			b.pump()
		}
		return true, nil

	case InboundDelegationCancelled:
		b.mu.Lock()
		if entry, ok := b.entries[ev.DelegationID]; ok {
			b.stopEntryLocked(entry)
		}
		kept := b.queue[:0]
		for _, e := range b.queue {
			if !e.cancelled.Load() {
				kept = append(kept, e)
			}
		}
		b.queue = kept
		b.signalIdleLocked()
		b.mu.Unlock()
		b.pump()
		return true, nil

	case InboundThinkingAppended, InboundCommentaryAppended, InboundInstructionsAppended:
		if ev.ClientEventID == nil {
			return false, nil
		}
		b.mu.Lock()
		pw, ok := b.pending[*ev.ClientEventID]
		if ok {
			delete(b.pending, *ev.ClientEventID)
		}
		b.mu.Unlock()
		if ok {
			pw.ackTimer.Stop()
			return true, nil
		}
		return false, nil

	case InboundError:
		if ev.ClientEventID == nil {
			return false, nil
		}
		b.mu.Lock()
		pw, ok := b.pending[*ev.ClientEventID]
		if ok {
			delete(b.pending, *ev.ClientEventID)
		}
		b.mu.Unlock()
		if ok {
			pw.ackTimer.Stop()
			b.fatal(LiveErrDeliveryRejected)
			return true, nil
		}
		return false, nil

	default:
		return false, nil
	}
}

// Flush waits for all previously queued outbound writes to finish invoking sender.
func (b *DelegationBridge) Flush(ctx context.Context) error {
	ch := make(chan struct{})
	if !b.enqueueWrite(writeCmd{flushCh: ch}) {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// WhenIdle waits until no local tasks are active or queued (does not wait for server acks).
func (b *DelegationBridge) WhenIdle(ctx context.Context) error {
	for {
		b.mu.Lock()
		if b.active == 0 && len(b.queue) == 0 {
			b.mu.Unlock()
			return nil
		}
		ch := b.idleCh
		b.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Close cancels all active/queued tasks, clears pending acks, and awaits local settlement
// up to CancelGrace. Returns LiveErrCancellationUnconfirmed if runners do not settle in time.
func (b *DelegationBridge) Close(ctx context.Context) error {
	b.mu.Lock()
	if b.hasCloseRes {
		res := b.closeResult
		b.mu.Unlock()
		return res
	}
	alreadyClosing := b.closing
	if !alreadyClosing {
		b.closing = true
		b.closed = true
		b.clearPendingLocked()
		for _, entry := range b.entries {
			b.stopEntryLocked(entry)
		}
		b.queue = nil
		b.signalIdleLocked()
	}
	doneCh := b.closeDoneCh
	b.mu.Unlock()

	if alreadyClosing {
		select {
		case <-doneCh:
			b.mu.Lock()
			res := b.closeResult
			b.mu.Unlock()
			return res
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	graceCtx, cancelGrace := context.WithTimeout(ctx, b.opts.CancelGrace)
	defer cancelGrace()

	var outcome error
	if err := b.WhenIdle(graceCtx); err != nil {
		b.notify(LiveErrCancellationUnconfirmed)
		outcome = NewLiveError(LiveErrCancellationUnconfirmed)
	}

	b.writerCancel()
	b.closeWriteQueue()

	b.mu.Lock()
	b.closeResult = outcome
	b.hasCloseRes = true
	close(b.closeDoneCh)
	b.mu.Unlock()

	if outcome == nil {
		b.wg.Wait()
		b.tg.Shutdown(time.Second)
	} else {
		b.tg.Shutdown(0)
	}
	return outcome
}

// newUUIDv7 generates a lowercase RFC 9562 UUIDv7 string using stdlib crypto/rand.
func newUUIDv7() string {
	var raw [16]byte
	ms := uint64(time.Now().UnixMilli())
	raw[0] = byte(ms >> 40)
	raw[1] = byte(ms >> 32)
	raw[2] = byte(ms >> 24)
	raw[3] = byte(ms >> 16)
	raw[4] = byte(ms >> 8)
	raw[5] = byte(ms)
	_, _ = rand.Read(raw[6:])
	raw[6] = (raw[6] & 0x0F) | 0x70
	raw[8] = (raw[8] & 0x3F) | 0x80
	return fmt.Sprintf(
		"%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(raw[0:4]),
		binary.BigEndian.Uint16(raw[4:6]),
		binary.BigEndian.Uint16(raw[6:8]),
		binary.BigEndian.Uint16(raw[8:10]),
		raw[10:16],
	)
}

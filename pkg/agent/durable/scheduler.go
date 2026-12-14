package durable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/pkg/core"
)

const wokenMemoKey = "__durable_woken_signal"

// TransitionKind discriminates the phase transition returned by a task Handler.
type TransitionKind uint8

const (
	TransitionNext TransitionKind = iota + 1
	TransitionSleep
	TransitionWait
	TransitionComplete
	TransitionFail
	TransitionCancel
)

// Transition is the durable state transition returned by a task phase Handler.
type Transition struct {
	Kind          TransitionKind
	Phase         string
	Checkpoint    json.RawMessage
	HasCheckpoint bool
	UntilMS       *int64
	Signal        string
	WaitMode      WaitMode
	Children      []string
	Result        json.RawMessage
	ErrorText     string
	CancelReason  string
}

// NextPhase transitions the task to Pending in the given phase (keeping current phase if empty).
func NextPhase(phase string, checkpoint json.RawMessage) Transition {
	return Transition{
		Kind:          TransitionNext,
		Phase:         phase,
		Checkpoint:    cloneJSON(checkpoint),
		HasCheckpoint: len(bytes.TrimSpace(checkpoint)) > 0,
	}
}

// Sleep parks the task until untilMS elapses or signal arrives.
func Sleep(phase string, checkpoint json.RawMessage, untilMS *int64, signal string) Transition {
	var untilCopy *int64
	if untilMS != nil {
		v := *untilMS
		untilCopy = &v
	}
	return Transition{
		Kind:          TransitionSleep,
		Phase:         phase,
		Checkpoint:    cloneJSON(checkpoint),
		HasCheckpoint: len(bytes.TrimSpace(checkpoint)) > 0,
		UntilMS:       untilCopy,
		Signal:        signal,
	}
}

// WakeAfter parks the task until the clock reaches untilMS.
func WakeAfter(phase string, checkpoint json.RawMessage, untilMS int64) Transition {
	return Sleep(phase, checkpoint, &untilMS, "")
}

// WaitSignal parks the task until a signal with the given name arrives.
func WaitSignal(phase string, checkpoint json.RawMessage, signal string) Transition {
	return Sleep(phase, checkpoint, nil, signal)
}

// WaitChildren parks the task until child tasks settle according to mode.
func WaitChildren(phase string, checkpoint json.RawMessage, mode WaitMode, children []string) Transition {
	cp := make([]string, len(children))
	copy(cp, children)
	return Transition{
		Kind:          TransitionWait,
		Phase:         phase,
		Checkpoint:    cloneJSON(checkpoint),
		HasCheckpoint: len(bytes.TrimSpace(checkpoint)) > 0,
		WaitMode:      mode,
		Children:      cp,
	}
}

// Complete marks the task terminal with terminal_reason="completed" and persists result.
func Complete(result json.RawMessage) Transition {
	return Transition{
		Kind:   TransitionComplete,
		Result: cloneJSON(result),
	}
}

// Fail terminates the task and its subtree with terminal_reason="failed" and records errText.
func Fail(errText string) Transition {
	return Transition{
		Kind:      TransitionFail,
		ErrorText: errText,
	}
}

// Cancel terminates the task and its subtree with reason (defaulting to "cancelled").
func Cancel(reason string) Transition {
	if reason == "" {
		reason = "cancelled"
	}
	return Transition{
		Kind:         TransitionCancel,
		CancelReason: reason,
	}
}

// Handler executes one phase of a durable task and returns its next Transition.
type Handler func(ctx context.Context, tc *TaskContext) (Transition, error)

// TaskContext is passed to a phase Handler with the task snapshot, store, wakeup signal,
// observed children, and cooperative cancellation context.
type TaskContext struct {
	Task     Task
	Store    *Store
	Signal   *Signal
	Children []Task

	cancelCtx context.Context
}

// Context returns the task's cooperative cancellation context.
func (tc *TaskContext) Context() context.Context {
	if tc.cancelCtx == nil {
		return context.Background()
	}
	return tc.cancelCtx
}

// IsCancelled reports whether this phase execution has been cancelled or aborted.
func (tc *TaskContext) IsCancelled() bool {
	return tc.cancelCtx != nil && tc.cancelCtx.Err() != nil
}

func (tc *TaskContext) liveTask(r *Read) (Task, error) {
	task, err := r.Task(tc.Task.ID)
	if err != nil {
		return Task{}, err
	}
	if tc.IsCancelled() || task.Status != TaskRunning {
		return Task{}, NewError(ErrInvalid, "phase is no longer running")
	}
	return task, nil
}

// Checkpoint atomically persists checkpoint data, resets restart_count to 0, and emits checkpoint telemetry.
func (tc *TaskContext) Checkpoint(ctx context.Context, data json.RawMessage) error {
	norm, err := normalizeJSON(data, "null")
	if err != nil {
		return err
	}
	return tc.Store.Write(ctx, func(tx *Tx) error {
		task, err := tc.liveTask(tx.Read)
		if err != nil {
			return err
		}
		task.Checkpoint = norm
		task.RestartCount = 0
		phase := task.PhaseName
		taskID := task.ID
		atMS := tx.NowMS
		if _, err := tx.UpdateTask(task); err != nil {
			return err
		}
		tx.recordTelemetry(NewCheckpointTelemetry(taskID, phase, atMS))
		return nil
	})
}

// Memo returns the persisted memo value for key if already computed, or computes and durably persists it.
func (tc *TaskContext) Memo(ctx context.Context, key string, compute func(ctx context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	if key == wokenMemoKey {
		return nil, NewError(ErrInvalid, "reserved memo key")
	}
	var existing json.RawMessage
	var found bool
	if err := tc.Store.Read(ctx, func(r *Read) error {
		task, err := tc.liveTask(r)
		if err != nil {
			return err
		}
		obj, err := decodeJSONObject(task.Memo)
		if err != nil {
			return NewError(ErrInvalid, "task memo must be an object")
		}
		if val, ok := obj[key]; ok {
			existing = cloneJSON(val)
			found = true
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if found {
		return existing, nil
	}

	computed, err := compute(ctx)
	if err != nil {
		return nil, err
	}
	norm, err := normalizeJSON(computed, "null")
	if err != nil {
		return nil, err
	}
	var saved json.RawMessage
	if err := tc.Store.Write(ctx, func(tx *Tx) error {
		task, err := tc.liveTask(tx.Read)
		if err != nil {
			return err
		}
		obj, err := decodeJSONObject(task.Memo)
		if err != nil {
			return NewError(ErrInvalid, "task memo must be an object")
		}
		if prev, ok := obj[key]; ok {
			saved = cloneJSON(prev)
			return nil
		}
		obj[key] = norm
		encoded, err := encodeJSONObject(obj)
		if err != nil {
			return err
		}
		task.Memo = encoded
		if _, err := tx.UpdateTask(task); err != nil {
			return err
		}
		saved = norm
		return nil
	}); err != nil {
		return nil, err
	}
	return saved, nil
}

// SpawnChild creates a durable child task owned by tc.Task (inheriting conversation_id if unset).
func (tc *TaskContext) SpawnChild(ctx context.Context, task Task) (Task, bool, error) {
	task.OwnerTaskID = tc.Task.ID
	if task.ConversationID == "" {
		task.ConversationID = tc.Task.ConversationID
	}
	var created Task
	var dedup bool
	err := tc.Store.Write(ctx, func(tx *Tx) error {
		if _, err := tc.liveTask(tx.Read); err != nil {
			return err
		}
		var err error
		created, dedup, err = tx.CreateTask(task)
		return err
	})
	return created, dedup, err
}

type phaseKey struct {
	kind  string
	phase string
}

// Scheduler runs durable state-machine tasks backed by a Store with bounded worker concurrency,
// timer wakeups, signal delivery, child wait modes, crash recovery, and tree cancellation.
type Scheduler struct {
	store      *Store
	maxWorkers int

	dispatchMu sync.Mutex

	rtMu       sync.Mutex
	active     map[string]context.CancelFunc
	handlers   map[phaseKey]Handler
	started    bool
	idleNotify chan struct{}

	wakeCh chan struct{}

	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc
	unsubTasks     func()
	tasks          *core.TaskGroup
	closeOnce      sync.Once
}

// NewScheduler creates a Scheduler attached to store with maxWorkers concurrent task workers.
func NewScheduler(store *Store, maxWorkers int) *Scheduler {
	if maxWorkers <= 0 {
		maxWorkers = 32
	}
	changes, unsub, err := store.SubscribeTasks()
	if err != nil {
		panic("durable.NewScheduler requires an open durable store: " + err.Error())
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Scheduler{
		store:          store,
		maxWorkers:     maxWorkers,
		active:         make(map[string]context.CancelFunc),
		handlers:       make(map[phaseKey]Handler),
		idleNotify:     make(chan struct{}),
		wakeCh:         make(chan struct{}, 1),
		shutdownCtx:    ctx,
		shutdownCancel: cancel,
		unsubTasks:     unsub,
		tasks:          core.NewTaskGroup(ctx),
	}
	s.tasks.Go("agent.durable.coordinator", func(runCtx context.Context) {
		s.runCoordinator(runCtx, changes)
	})
	return s
}

// Store returns the underlying durable Store.
func (s *Scheduler) Store() *Store {
	return s.store
}

// Register binds a Handler to a (kind, phase) pair.
func (s *Scheduler) Register(kind, phase string, handler Handler) {
	s.rtMu.Lock()
	s.handlers[phaseKey{kind: kind, phase: phase}] = handler
	s.rtMu.Unlock()
}

// Start persists task (deduplicating on (owner_task_id, dedup_key) if set) and activates the scheduler.
func (s *Scheduler) Start(ctx context.Context, task Task) (Task, bool, error) {
	if s.shutdownCtx.Err() != nil {
		return Task{}, false, NewError(ErrClosed, "")
	}
	var created Task
	var dedup bool
	if err := s.store.Write(ctx, func(tx *Tx) error {
		var err error
		created, dedup, err = tx.CreateTask(task)
		return err
	}); err != nil {
		return Task{}, false, err
	}
	s.rtMu.Lock()
	s.started = true
	s.rtMu.Unlock()
	s.Wake()
	return created, dedup, nil
}

// SendSignal delivers a durable signal to taskID and immediately wakes it if sleeping on that signal.
func (s *Scheduler) SendSignal(ctx context.Context, taskID, name, key string, payload json.RawMessage) (Signal, bool, error) {
	var sig Signal
	var dedup bool
	err := s.store.Write(ctx, func(tx *Tx) error {
		var err error
		sig, dedup, err = tx.SendSignal(taskID, name, key, payload)
		if err != nil {
			return err
		}
		task, err := tx.Task(taskID)
		if err == nil && task.Status == TaskSleeping {
			if _, err := wakeSleep(tx, &task); err != nil {
				return err
			}
		}
		return nil
	})
	return sig, dedup, err
}

// Recover reconciles interrupted active tasks after a process restart, tripping the restart_limit
// circuit breaker for non-model tasks that crashed restart_limit times without checkpointing.
func (s *Scheduler) Recover(ctx context.Context) error {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	if s.shutdownCtx.Err() != nil {
		return NewError(ErrClosed, "")
	}
	s.rtMu.Lock()
	activeIDs := make(map[string]struct{}, len(s.active))
	for id := range s.active {
		activeIDs[id] = struct{}{}
	}
	s.rtMu.Unlock()

	var aborts []string
	if err := s.store.Write(ctx, func(tx *Tx) error {
		active, err := tx.ActiveTasks()
		if err != nil {
			return err
		}
		for _, item := range active {
			if _, running := activeIDs[item.ID]; running {
				continue
			}
			t, err := tx.Task(item.ID)
			if err != nil {
				return err
			}
			switch t.Status {
			case TaskRunning, TaskCompleting:
				if !t.IsModelTask {
					t.RestartCount++
					if t.RestartCount >= t.RestartLimit {
						if _, err := tx.UpdateTask(t); err != nil {
							return err
						}
						order, err := abortTree(tx, t.ID, "restart_limit")
						if err != nil {
							return err
						}
						aborts = append(aborts, order...)
						alertPayload, err := json.Marshal(restartLimitAlert{
							Kind:           "restart_limit",
							TaskID:         t.ID,
							ConversationID: t.ConversationID,
							Title:          "Task restart limit tripped",
							Message:        fmt.Sprintf("task %s crashed %d times without advancing checkpoint", t.ID, t.RestartCount),
							CreatedAtMS:    tx.NowMS,
						})
						if err != nil {
							return WrapError(ErrJSON, "marshal restart_limit alert", err)
						}
						if _, err := tx.Alert(t.ConversationID, alertPayload); err != nil {
							return err
						}
						continue
					}
				}
				t.Status = TaskPending
				if _, err := tx.UpdateTask(t); err != nil {
					return err
				}
			case TaskSleeping:
				if _, err := wakeSleep(tx, &t); err != nil {
					return err
				}
			case TaskWaiting:
				if _, err := wakeChildren(tx, &t); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}

	s.rtMu.Lock()
	s.started = true
	s.cancelActiveLocked(aborts)
	s.rtMu.Unlock()
	s.Wake()
	return nil
}

type restartLimitAlert struct {
	Kind           string `json:"kind"`
	TaskID         string `json:"taskId"`
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	Message        string `json:"message"`
	CreatedAtMS    int64  `json:"createdAtMs"`
}

// Abort terminates taskID and all of its descendants (children before parent) with terminal_reason="aborted".
func (s *Scheduler) Abort(ctx context.Context, taskID string) error {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	if s.shutdownCtx.Err() != nil {
		return NewError(ErrClosed, "")
	}
	var order []string
	if err := s.store.Write(ctx, func(tx *Tx) error {
		var err error
		order, err = abortTree(tx, taskID, "aborted")
		return err
	}); err != nil {
		return err
	}
	s.rtMu.Lock()
	s.cancelActiveLocked(order)
	s.rtMu.Unlock()
	return nil
}

// Wake nudges the coordinator to immediately re-scan sleepers, waiters, and pending tasks.
func (s *Scheduler) Wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// ActiveWorkers returns the number of currently executing phase workers.
func (s *Scheduler) ActiveWorkers() int {
	s.rtMu.Lock()
	defer s.rtMu.Unlock()
	return len(s.active)
}

// Step performs one synchronous dispatch pass, waits for the tasks claimed in that pass to finish,
// and returns the count of claimed tasks.
func (s *Scheduler) Step(ctx context.Context) (int, error) {
	if s.shutdownCtx.Err() != nil {
		return 0, NewError(ErrClosed, "")
	}
	claimed, _, err := s.dispatchOnce(ctx)
	if err != nil {
		return 0, err
	}
	if claimed == 0 {
		return 0, nil
	}
	if err := s.waitIdle(ctx); err != nil {
		return claimed, err
	}
	return claimed, nil
}

// RunUntilIdle drives the scheduler until there are no active workers and no immediately runnable tasks.
func (s *Scheduler) RunUntilIdle(ctx context.Context) error {
	if s.shutdownCtx.Err() != nil {
		return NewError(ErrClosed, "")
	}
	s.rtMu.Lock()
	s.started = true
	s.rtMu.Unlock()
	s.Wake()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.shutdownCtx.Err() != nil {
			return NewError(ErrClosed, "")
		}
		claimed, _, err := s.dispatchOnce(ctx)
		if err != nil {
			return err
		}
		if claimed > 0 {
			if err := s.waitIdle(ctx); err != nil {
				return err
			}
			continue
		}
		if s.ActiveWorkers() > 0 {
			if err := s.waitIdle(ctx); err != nil {
				return err
			}
			continue
		}
		// Double-check no runnable tasks appeared between waitIdle and now.
		hasRunnable, err := s.hasRunnableTasks(ctx)
		if err != nil {
			return err
		}
		if !hasRunnable {
			return nil
		}
	}
}

func (s *Scheduler) hasRunnableTasks(ctx context.Context) (bool, error) {
	var runnable bool
	now := s.store.NowMS()
	err := s.store.Read(ctx, func(r *Read) error {
		active, err := r.ActiveTasks()
		if err != nil {
			return err
		}
		for _, t := range active {
			switch t.Status {
			case TaskPending, TaskRunning:
				runnable = true
				return nil
			case TaskSleeping:
				if t.WakeUntilMS > 0 && t.WakeUntilMS <= now {
					runnable = true
					return nil
				}
				if t.WaitSignalName != "" {
					sigs, err := r.Signals(t.ID, false)
					if err != nil {
						return err
					}
					for _, sig := range sigs {
						if sig.SignalName == t.WaitSignalName {
							runnable = true
							return nil
						}
					}
				}
			case TaskWaiting:
				ready, err := isWaitingReady(r, t)
				if err == nil && ready {
					runnable = true
					return nil
				}
			}
		}
		return nil
	})
	return runnable, err
}

// WaitUntilDone waits until taskID reaches TaskTerminal or ctx/scheduler is cancelled.
func (s *Scheduler) WaitUntilDone(ctx context.Context, taskID string) (Task, error) {
	changes, unsub, err := s.store.SubscribeTasks()
	if err != nil {
		return Task{}, err
	}
	defer unsub()

	for {
		var task Task
		if err := s.store.Read(ctx, func(r *Read) error {
			var err error
			task, err = r.Task(taskID)
			return err
		}); err != nil {
			return Task{}, err
		}
		if task.Status == TaskTerminal {
			return task, nil
		}
		if s.shutdownCtx.Err() != nil {
			return Task{}, NewError(ErrClosed, "")
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return Task{}, NewError(ErrTimeout, "")
			}
			return Task{}, NewError(ErrClosed, "")
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return Task{}, NewError(ErrTimeout, "")
			}
			return Task{}, NewError(ErrClosed, "")
		case <-s.shutdownCtx.Done():
			return Task{}, NewError(ErrClosed, "")
		case _, ok := <-changes:
			if !ok {
				return Task{}, NewError(ErrClosed, "")
			}
		}
	}
}

// WaitTask waits up to timeout for taskID to reach TaskTerminal (returning ErrTimeout on expiry).
func (s *Scheduler) WaitTask(ctx context.Context, taskID string, timeout time.Duration) (Task, error) {
	if timeout <= 0 {
		return s.WaitUntilDone(ctx, taskID)
	}
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return s.WaitUntilDone(tCtx, taskID)
}

// Wait is an alias for WaitTask matching Rust's Scheduler::wait.
func (s *Scheduler) Wait(ctx context.Context, taskID string, timeout time.Duration) (Task, error) {
	return s.WaitTask(ctx, taskID, timeout)
}

// Stop cancels the scheduler coordinator and all active workers and waits for them to drain.
func (s *Scheduler) Stop(ctx context.Context) {
	s.Close(ctx)
}

// Close cancels the scheduler coordinator and all active workers and waits for them to drain.

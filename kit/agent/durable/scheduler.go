package durable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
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
func (s *Scheduler) Close(ctx context.Context) {
	s.closeOnce.Do(func() {
		s.rtMu.Lock()
		s.shutdownCancel()
		for _, cancel := range s.active {
			cancel()
		}
		s.rtMu.Unlock()
		if s.unsubTasks != nil {
			s.unsubTasks()
		}
		s.Wake()

		grace := 5 * time.Second
		if ctx != nil {
			if dl, ok := ctx.Deadline(); ok {
				if rem := time.Until(dl); rem > 0 && rem < grace {
					grace = rem
				}
			}
		}
		s.tasks.Shutdown(grace)
	})
}

func (s *Scheduler) cancelActiveLocked(ids []string) {
	for _, id := range ids {
		if cancel, ok := s.active[id]; ok {
			cancel()
		}
	}
}

func (s *Scheduler) broadcastIdleLocked() {
	close(s.idleNotify)
	s.idleNotify = make(chan struct{})
}

func (s *Scheduler) waitIdle(ctx context.Context) error {
	for {
		s.rtMu.Lock()
		if len(s.active) == 0 {
			s.rtMu.Unlock()
			return nil
		}
		ch := s.idleNotify
		s.rtMu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		case <-s.shutdownCtx.Done():
			return NewError(ErrClosed, "")
		}
	}
}

func (s *Scheduler) runCoordinator(ctx context.Context, changes <-chan struct{}) {
	for {
		if ctx.Err() != nil {
			return
		}
		s.rtMu.Lock()
		started := s.started
		s.rtMu.Unlock()

		var waitDur *time.Duration
		if started {
			_, nextWait, err := s.dispatchOnce(ctx)
			if err != nil {
				if IsKind(err, ErrClosed) || ctx.Err() != nil {
					return
				}
				slog.Warn("durable dispatch failed", slog.String("error", err.Error()))
				d := 100 * time.Millisecond
				waitDur = &d
			} else {
				waitDur = nextWait
			}
		}

		if ctx.Err() != nil {
			return
		}
		if waitDur != nil {
			timer := time.NewTimer(*waitDur)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-s.wakeCh:
				timer.Stop()
			case _, ok := <-changes:
				timer.Stop()
				if !ok {
					return
				}
			case <-timer.C:
			}
		} else {
			select {
			case <-ctx.Done():
				return
			case <-s.wakeCh:
			case _, ok := <-changes:
				if !ok {
					return
				}
			}
		}
	}
}

type claimedTask struct {
	task     Task
	signal   *Signal
	children []Task
}

func (s *Scheduler) dispatchOnce(ctx context.Context) (int, *time.Duration, error) {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()

	if s.shutdownCtx.Err() != nil {
		return 0, nil, NewError(ErrClosed, "")
	}

	s.rtMu.Lock()
	activeIDs := make(map[string]struct{}, len(s.active))
	for id := range s.active {
		activeIDs[id] = struct{}{}
	}
	capacity := max(s.maxWorkers-len(activeIDs), 0)
	s.rtMu.Unlock()

	var claimed []claimedTask
	var nearest *int64
	if err := s.store.Write(ctx, func(tx *Tx) error {
		active, err := tx.ActiveTasks()
		if err != nil {
			return err
		}
		for _, task := range active {
			if _, running := activeIDs[task.ID]; running {
				continue
			}
			switch task.Status {
			case TaskSleeping:
				woke, err := wakeSleep(tx, &task)
				if err != nil {
					return err
				}
				if !woke && task.WakeUntilMS > 0 {
					if nearest == nil || task.WakeUntilMS < *nearest {
						v := task.WakeUntilMS
						nearest = &v
					}
				}
			case TaskWaiting:
				if _, err := wakeChildren(tx, &task); err != nil {
					return err
				}
			}
			if task.Status != TaskPending || len(claimed) >= capacity {
				continue
			}
			task.Status = TaskRunning
			if _, err := tx.UpdateTask(task); err != nil {
				return err
			}
			var sig *Signal
			if obj, err := decodeJSONObject(task.Memo); err == nil {
				if rawSig, ok := obj[wokenMemoKey]; ok {
					var decoded Signal
					if err := json.Unmarshal(rawSig, &decoded); err != nil {
						return WrapError(ErrJSON, "decode woken signal", err)
					}
					sig = &decoded
				}
			}
			var children []Task
			for _, cid := range task.WaitTaskIDs {
				child, err := tx.Task(cid)
				if err == nil {
					children = append(children, child)
				} else if !IsKind(err, ErrMissing) {
					return err
				}
			}
			claimed = append(claimed, claimedTask{
				task:     task,
				signal:   sig,
				children: children,
			})
		}
		return nil
	}); err != nil {
		return 0, nil, err
	}

	for _, item := range claimed {
		taskCtx, taskCancel := context.WithCancel(s.shutdownCtx)
		s.rtMu.Lock()
		s.active[item.task.ID] = taskCancel
		handler := s.handlers[phaseKey{kind: item.task.Kind, phase: item.task.PhaseName}]
		s.rtMu.Unlock()

		tc := &TaskContext{
			Task:      item.task,
			Store:     s.store,
			Signal:    item.signal,
			Children:  item.children,
			cancelCtx: taskCtx,
		}
		spawned := s.tasks.Go("agent.durable.task", func(_ context.Context) {
			s.runTaskWorker(tc, handler, taskCancel)
		})
		if !spawned {
			taskCancel()
			s.rtMu.Lock()
			delete(s.active, item.task.ID)
			s.broadcastIdleLocked()
			s.rtMu.Unlock()
		}
	}

	var waitDur *time.Duration
	if nearest != nil {
		deltaMS := max(*nearest-s.store.NowMS(), 0)
		d := time.Duration(deltaMS) * time.Millisecond
		waitDur = &d
	}
	return len(claimed), waitDur, nil
}

func (s *Scheduler) runTaskWorker(tc *TaskContext, handler Handler, taskCancel context.CancelFunc) {
	defer taskCancel()

	startedMS := s.store.NowMS()
	attempt := tc.Task.RestartCount + 1
	cp := bytes.TrimSpace(tc.Task.Checkpoint)
	resumed := tc.Task.RestartCount > 0 || (len(cp) > 0 && string(cp) != "null")
	hasHandler := handler != nil
	taskID := tc.Task.ID
	convID := tc.Task.ConversationID
	kind := tc.Task.Kind
	phaseName := tc.Task.PhaseName

	var (
		outcome      Transition
		outcomeLabel string
		errorKind    *string
	)
	if !hasHandler {
		outcome = Fail(fmt.Sprintf("unregistered phase %s/%s", kind, phaseName))
		outcomeLabel = "fail"
		ek := "unregistered_phase"
		errorKind = &ek
	} else {
		tr, handlerErr, panicked := invokeHandlerSafe(tc.cancelCtx, tc, handler)
		switch {
		case panicked:
			msg := "phase panicked"
			if handlerErr != nil {
				msg = handlerErr.Error()
			}
			outcome = Fail(msg)
			outcomeLabel = "fail"
			ek := "phase_panicked"
			errorKind = &ek
		case handlerErr != nil:
			outcome = Fail(handlerErr.Error())
			outcomeLabel = "fail"
			ek := "phase_failed"
			errorKind = &ek
		default:
			outcome = tr
			switch tr.Kind {
			case TransitionNext:
				outcomeLabel = "next"
			case TransitionSleep:
				outcomeLabel = "sleep"
			case TransitionWait:
				outcomeLabel = "wait"
			case TransitionComplete:
				outcomeLabel = "complete"
			case TransitionFail:
				outcomeLabel = "fail"
				ek := "phase_failed"
				errorKind = &ek
			case TransitionCancel:
				outcomeLabel = "cancelled"
			default:
				outcome = Fail("unknown transition kind")
				outcomeLabel = "fail"
				ek := "phase_failed"
				errorKind = &ek
			}
		}
	}

	finalOutcome := outcomeLabel
	var abortedOrder []string
	if s.shutdownCtx.Err() == nil && tc.cancelCtx.Err() == nil {
		err := s.store.Write(s.shutdownCtx, func(tx *Tx) error {
			var err error
			abortedOrder, err = advanceTask(tx, taskID, outcome)
			return err
		})
		if err != nil {
			finalOutcome = "fail"
			ek := "advance_failed"
			errorKind = &ek
			slog.Warn("durable phase advance failed", slog.String("taskId", taskID), slog.String("error", err.Error()))
			abortedOrder = nil
		} else if len(abortedOrder) > 0 && finalOutcome != "fail" && finalOutcome != "cancelled" {
			finalOutcome = "aborted"
		}
	} else if tc.cancelCtx.Err() != nil {
		finalOutcome = "cancelled"
	}

	s.rtMu.Lock()
	s.cancelActiveLocked(abortedOrder)
	delete(s.active, taskID)
	s.broadcastIdleLocked()
	s.rtMu.Unlock()
	s.Wake()

	atMS := s.store.NowMS()
	durMS := max(atMS-startedMS, 0)
	s.store.emitTelemetry(NewPhaseTelemetry(
		taskID,
		convID,
		kind,
		phaseName,
		attempt,
		resumed,
		finalOutcome,
		errorKind,
		durMS,
		atMS,
	))
}

func invokeHandlerSafe(ctx context.Context, tc *TaskContext, handler Handler) (tr Transition, err error, panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			stack := string(debug.Stack())
			taskID := ""
			phase := ""
			if tc != nil {
				taskID = tc.Task.ID
				phase = tc.Task.PhaseName
			}
			slog.Error("durable phase panicked",
				slog.String("taskId", taskID),
				slog.String("phase", phase),
				slog.Any("panic", r),
				slog.String("stack", stack),
			)
			err = fmt.Errorf("phase panicked: %v\n%s", r, stack)
		}
	}()
	tr, err = handler(ctx, tc)
	return tr, err, false
}

func advanceTask(tx *Tx, id string, outcome Transition) ([]string, error) {
	t, err := tx.Task(id)
	if err != nil {
		return nil, err
	}
	if t.Status != TaskRunning {
		return nil, nil
	}
	if obj, err := decodeJSONObject(t.Memo); err == nil {
		if _, exists := obj[wokenMemoKey]; exists {
			delete(obj, wokenMemoKey)
			if encoded, err := encodeJSONObject(obj); err == nil {
				t.Memo = encoded
			}
		}
	}
	t.WaitTaskIDs = []string{}
	t.WaitMode = nil
	t.WaitSignalName = ""
	t.WakeUntilMS = 0

	var phase string
	var checkpoint json.RawMessage
	var hasCheckpoint bool

	switch outcome.Kind {
	case TransitionNext:
		t.Status = TaskPending
		phase = outcome.Phase
		checkpoint = outcome.Checkpoint
		hasCheckpoint = outcome.HasCheckpoint
	case TransitionSleep:
		t.Status = TaskSleeping
		t.WaitSignalName = outcome.Signal
		if outcome.UntilMS != nil {
			t.WakeUntilMS = *outcome.UntilMS
		}
		phase = outcome.Phase
		checkpoint = outcome.Checkpoint
		hasCheckpoint = outcome.HasCheckpoint
	case TransitionWait:
		t.Status = TaskWaiting
		mode := outcome.WaitMode
		t.WaitMode = &mode
		if outcome.Children != nil {
			t.WaitTaskIDs = outcome.Children
		}
		phase = outcome.Phase
		checkpoint = outcome.Checkpoint
		hasCheckpoint = outcome.HasCheckpoint
	case TransitionComplete:
		t.Status = TaskTerminal
		t.TerminalReason = "completed"
		norm, err := normalizeJSON(outcome.Result, "null")
		if err != nil {
			return nil, err
		}
		t.Result = norm
		t.ErrorText = ""
		if _, err := tx.UpdateTask(t); err != nil {
			return nil, err
		}
		return nil, nil
	case TransitionFail:
		t.ErrorText = outcome.ErrorText
		if _, err := tx.UpdateTask(t); err != nil {
			return nil, err
		}
		return abortTree(tx, id, "failed")
	case TransitionCancel:
		reason := outcome.CancelReason
		if reason == "" {
			reason = "cancelled"
		}
		return abortTree(tx, id, reason)
	default:
		return nil, NewError(ErrInvalid, "unknown transition kind")
	}

	if hasCheckpoint || (phase != "" && t.PhaseName != phase) {
		t.RestartCount = 0
	}
	if phase != "" {
		t.PhaseName = phase
	}
	if hasCheckpoint {
		norm, err := normalizeJSON(checkpoint, "null")
		if err != nil {
			return nil, err
		}
		t.Checkpoint = norm
	}
	if _, err := tx.UpdateTask(t); err != nil {
		return nil, err
	}
	switch t.Status {
	case TaskSleeping:
		if _, err := wakeSleep(tx, &t); err != nil {
			return nil, err
		}
	case TaskWaiting:
		if _, err := wakeChildren(tx, &t); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// abortTree terminates id and all descendant tasks in post-order (children before parent).
func abortTree(tx *Tx, rootID, reason string) ([]string, error) {
	type frame struct {
		id   string
		post bool
	}
	stack := []frame{{id: rootID, post: false}}
	var order []string
	visited := make(map[string]struct{})

	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !top.post {
			if _, seen := visited[top.id]; seen {
				continue
			}
			visited[top.id] = struct{}{}
			children, err := tx.Children(top.id)
			if err != nil {
				return nil, err
			}
			stack = append(stack, frame{id: top.id, post: true})
			for _, c := range slices.Backward(children) {
				stack = append(stack, frame{id: c.ID, post: false})
			}
		} else {
			task, err := tx.Task(top.id)
			if err != nil {
				return nil, err
			}
			if task.Status != TaskTerminal {
				task.Status = TaskTerminal
				if top.id == rootID {
					task.TerminalReason = reason
				} else {
					task.TerminalReason = "aborted"
				}
				task.WakeUntilMS = 0
				task.WaitSignalName = ""
				if _, err := tx.UpdateTask(task); err != nil {
					return nil, err
				}
				order = append(order, top.id)
			}
		}
	}
	return order, nil
}

func wakeSleep(tx *Tx, t *Task) (bool, error) {
	var sig *Signal
	if t.WaitSignalName != "" {
		var err error
		sig, err = tx.ConsumeFirstSignal(t.ID, t.WaitSignalName)
		if err != nil {
			return false, err
		}
	}
	if sig == nil && (t.WakeUntilMS <= 0 || t.WakeUntilMS > tx.NowMS) {
		return false, nil
	}
	if sig != nil {
		obj, err := decodeJSONObject(t.Memo)
		if err != nil {
			return false, NewError(ErrInvalid, "task memo must be an object")
		}
		sigJSON, err := json.Marshal(*sig)
		if err != nil {
			return false, WrapError(ErrJSON, "marshal woken signal", err)
		}
		obj[wokenMemoKey] = sigJSON
		encoded, err := encodeJSONObject(obj)
		if err != nil {
			return false, err
		}
		t.Memo = encoded
	}
	t.Status = TaskPending
	t.WakeUntilMS = 0
	t.WaitSignalName = ""
	if _, err := tx.UpdateTask(*t); err != nil {
		return false, err
	}
	return true, nil
}

func isWaitingReady(r *Read, t Task) (bool, error) {
	completed := 0
	failed := 0
	for _, cid := range t.WaitTaskIDs {
		child, err := r.Task(cid)
		if err != nil {
			if IsKind(err, ErrMissing) {
				failed++
				continue
			}
			return false, err
		}
		if child.Status == TaskTerminal {
			if child.TerminalReason == "completed" {
				completed++
			} else {
				failed++
			}
		}
	}
	all := completed+failed == len(t.WaitTaskIDs)
	if t.WaitMode == nil {
		return false, NewError(ErrInvalid, "missing wait mode")
	}
	switch *t.WaitMode {
	case WaitModeAny:
		return completed > 0 || all, nil
	case WaitModeFailFast:
		return failed > 0 || all, nil
	case WaitModeAllSettled:
		return all, nil
	default:
		return false, NewError(ErrInvalid, fmt.Sprintf("unrecognized WaitMode %q", *t.WaitMode))
	}
}

func wakeChildren(tx *Tx, t *Task) (bool, error) {
	ready, err := isWaitingReady(tx.Read, *t)
	if err != nil {
		return false, err
	}
	if ready {
		t.Status = TaskPending
		if _, err := tx.UpdateTask(*t); err != nil {
			return false, err
		}
	}
	return ready, nil
}

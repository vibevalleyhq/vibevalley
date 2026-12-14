package durable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"
)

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

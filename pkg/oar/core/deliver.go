package core

import (
	"context"
	"slices"
	"strings"
	"time"

	"uuid"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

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
		err := sess.QueueWith(ctx, content, turnOpts)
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
	out, err := sess.ControlWith(ctx, ActionQueue, text, inputID, "", turnOpts)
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
	return sess.Control(ctx, ActionWithdraw, inputID, inputID, "")
}

// Compact triggers native manual context compaction on sess.
func Compact(ctx context.Context, sess Session) (ControlOutcome, error) {
	return sess.Control(ctx, ActionCompact, "", "", "")
}

// StopTask stops a single native background task without aborting the parent turn.
func StopTask(ctx context.Context, sess Session, taskID string) (ControlOutcome, error) {
	return sess.Control(ctx, ActionStopTask, taskID, "", "")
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

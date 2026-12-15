package oar

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// ManagedSubagent wraps one child Session inside a Crew.
type ManagedSubagent struct {
	crew      *Crew
	id        string
	name      string
	runtimeID string
	logPath   string
	session   core.Session

	mu        sync.Mutex
	state     SubagentState
	turns     int
	disposed  bool
	observers []chan *SubagentReport
	obs       subagentObserveState
}

func newManagedSubagent(crew *Crew, id, name, runtimeID, logPath string, sess core.Session) *ManagedSubagent {
	return &ManagedSubagent{
		crew:      crew,
		id:        id,
		name:      name,
		runtimeID: runtimeID,
		logPath:   logPath,
		session:   sess,
		state:     SubagentStateRunning,
	}
}

func (a *ManagedSubagent) ID() string            { return a.id }
func (a *ManagedSubagent) Name() string          { return a.name }
func (a *ManagedSubagent) Runtime() string       { return a.runtimeID }
func (a *ManagedSubagent) Session() core.Session { return a.session }

func (a *ManagedSubagent) stateAtomic() SubagentState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// Info returns a point-in-time summary of the subagent.
func (a *ManagedSubagent) Info() SubagentInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return SubagentInfo{
		ID:        a.id,
		Name:      a.name,
		Runtime:   a.runtimeID,
		SessionID: a.session.ID(),
		State:     a.state,
		Turns:     a.turns,
		Log:       a.logPath,
	}
}

// NextReport observes the subagent's next finished turn report without consuming it from Crew.Unread().
func (a *ManagedSubagent) NextReport(ctx context.Context) (*SubagentReport, error) {
	a.mu.Lock()
	if a.state == SubagentStateClosed {
		a.mu.Unlock()
		return nil, nil
	}
	ch := make(chan *SubagentReport, 1)
	a.observers = append(a.observers, ch)
	a.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case rep := <-ch:
		return rep, nil
	}
}

// Send dispatches a follow-up, mid-turn steer, or queued message to the subagent.
func (a *ManagedSubagent) Send(ctx context.Context, message string, images []string, mode SendMode) (SendResult, error) {
	if mode == "" {
		mode = SendFollowup
	}
	blocks := buildSubagentBlocks(message, images)
	if len(blocks) == 0 {
		return SendResult{Accepted: false, Code: core.RejectionUnsupported, Reason: "empty subagent message"}, nil
	}

	a.crew.mu.Lock()
	if a.crew.closed {
		a.crew.mu.Unlock()
		return SendResult{Accepted: false, Code: "closed", Reason: "crew is closed"}, nil
	}
	st := a.stateAtomic()
	if st == SubagentStateClosed {
		a.crew.mu.Unlock()
		return SendResult{Accepted: false, Code: core.RejectionDisposed, Reason: "subagent is closed"}, nil
	}
	needsSlot := st == SubagentStateIdle && (mode == SendFollowup || mode == SendQueue)
	if needsSlot && a.crew.runningLocked() >= a.crew.maxRunning {
		a.crew.mu.Unlock()
		return SendResult{
			Accepted: false,
			Code:     string(RefusedRunningLimit),
			Reason:   fmt.Sprintf("%d subagents are already running; wait for one to finish", a.crew.maxRunning),
		}, nil
	}
	if needsSlot {
		a.mu.Lock()
		a.state = SubagentStateRunning
		a.mu.Unlock()
	}
	a.crew.mu.Unlock()

	var when core.DeliverWhen
	switch mode {
	case SendSteer:
		when = core.DeliverSteer
	case SendQueue:
		when = core.DeliverQueue
	default:
		when = core.DeliverAuto
	}
	origin := core.InputOrigin{Kind: core.OriginSystem, Source: "crew_send"}
	res, err := core.Deliver(ctx, a.session, blocks, core.DeliverOptions{
		When:   when,
		Origin: &origin,
	})
	if !res.Accepted {
		if needsSlot && a.session.Status() == core.StatusIdle {
			a.mu.Lock()
			if a.state != SubagentStateClosed {
				a.state = SubagentStateIdle
			}
			a.mu.Unlock()
		}
		code := res.Outcome.Code
		reason := res.Outcome.Reason
		if err != nil {
			if rc, ok := core.RejectionCodeOf(err); ok {
				code = rc
			} else if code == "" {
				code = "rejected"
			}
			if reason == "" {
				reason = err.Error()
			}
		}
		return SendResult{Accepted: false, Code: code, Reason: reason}, nil
	}
	a.recordPrompt(message)
	a.crew.notifyChange()
	return SendResult{Accepted: true, Landed: res.Landed}, nil
}

// Interrupt aborts the subagent's active turn.
func (a *ManagedSubagent) Interrupt(ctx context.Context) (core.ControlOutcome, error) {
	out, err := a.session.Control(ctx, core.ActionAbort, "", "", "")
	a.crew.notifyChange()
	return out, err
}

// Close disposes the subagent session and transitions it to SubagentStateClosed.
func (a *ManagedSubagent) Close(ctx context.Context) error {
	a.mu.Lock()
	a.disposed = true
	a.mu.Unlock()
	a.session.Dispose(ctx)
	a.crew.notifyChange()
	return nil
}

func (a *ManagedSubagent) publishTurnLocked(_ SubagentReport) []chan *SubagentReport {
	obs := a.observers
	a.observers = nil
	return obs
}

func (a *ManagedSubagent) watchEvents(rx <-chan core.Event) {
	var (
		turnOpen    bool
		textBuf     strings.Builder
		thinkingBuf strings.Builder
		lastErr     string
	)

	emitReport := func(outcome TurnOutcome, usage core.Usage) {
		a.mu.Lock()
		a.turns++
		turnNum := a.turns
		if a.state != SubagentStateClosed {
			a.state = SubagentStateIdle
		}
		rep := SubagentReport{
			ID:        a.id,
			Name:      a.name,
			Runtime:   a.runtimeID,
			SessionID: a.session.ID(),
			Turn:      turnNum,
			Outcome:   outcome,
			Text:      textBuf.String(),
			Usage:     usage,
			Log:       a.logPath,
			EndedAt:   core.NowMs(),
		}
		a.recordTurnReportLocked(rep, thinkingBuf.String())
		obs := a.publishTurnLocked(rep)
		a.mu.Unlock()

		textBuf.Reset()
		thinkingBuf.Reset()
		lastErr = ""
		turnOpen = false

		for _, ch := range obs {
			cp := rep
			ch <- &cp
			close(ch)
		}
		a.crew.receiveReport(rep)
		a.crew.notifyChange()
	}

	for ev := range rx {
		if len(ev.AgentPath) != 0 {
			continue
		}
		switch ev.Kind.Type {
		case core.EventSessionStarted:
			if ev.Kind.Model != nil && strings.TrimSpace(*ev.Kind.Model) != "" {
				a.mu.Lock()
				a.obs.model = strings.TrimSpace(*ev.Kind.Model)
				a.mu.Unlock()
			}
		case core.EventTurnStarted:
			turnOpen = true
			textBuf.Reset()
			thinkingBuf.Reset()
			lastErr = ""
			a.mu.Lock()
			if a.state != SubagentStateClosed {
				a.state = SubagentStateRunning
			}
			a.mu.Unlock()
			a.crew.notifyChange()
		case core.EventThinkingDelta:
			thinkingBuf.WriteString(ev.Kind.Text)
		case core.EventToolCallStarted:
			a.recordToolCallStart(ev.Kind.Name, ev.Kind.Input)
		case core.EventTextDelta:
			if !turnOpen {
				turnOpen = true
			}
			textBuf.WriteString(ev.Kind.Text)
		case core.EventError:
			lastErr = ev.Kind.Message
		case core.EventTurnFinished:
			var outcome TurnOutcome
			switch ev.Kind.Reason {
			case core.StopCompleted, core.StopMaxTurns:
				outcome = TurnOutcome{Kind: OutcomeCompleted}
			case core.StopAborted:
				outcome = TurnOutcome{Kind: OutcomeAborted}
			default:
				reason := lastErr
				if reason == "" && ev.Kind.Failure != nil {
					reason = ev.Kind.Failure.Reason
				}
				if reason == "" {
					reason = "turn failed"
				}
				fd := core.ParseFailure(reason)
				if ev.Kind.Failure != nil {
					fd = *ev.Kind.Failure
				}
				outcome = TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}
			}
			emitReport(outcome, ev.Kind.Usage)
		case core.EventSessionEnded:
			if turnOpen {
				a.mu.Lock()
				disposed := a.disposed
				a.mu.Unlock()
				if disposed {
					emitReport(TurnOutcome{Kind: OutcomeAborted}, core.Usage{})
				} else {
					reason := lastErr
					if reason == "" {
						reason = "runtime_exited"
					}
					fd := core.ParseFailure(reason)
					emitReport(TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}, core.Usage{})
				}
			}
		}
	}

	if turnOpen {
		a.mu.Lock()
		disposed := a.disposed
		a.mu.Unlock()
		if disposed {
			emitReport(TurnOutcome{Kind: OutcomeAborted}, core.Usage{})
		} else {
			reason := lastErr
			if reason == "" {
				reason = "runtime_exited"
			}
			fd := core.ParseFailure(reason)
			emitReport(TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}, core.Usage{})
		}
	}

	a.mu.Lock()
	a.state = SubagentStateClosed
	remObs := a.observers
	a.observers = nil
	a.mu.Unlock()
	for _, ch := range remObs {
		ch <- nil
		close(ch)
	}

	a.crew.mu.Lock()
	a.crew.wakeLocked()
	a.crew.mu.Unlock()
	a.crew.notifyChange()
}

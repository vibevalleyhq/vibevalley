package projects

import (
	"fmt"
	"strings"
	"sync/atomic"

	"vibevalley.dev/vibevalley/gui/components/chat"
)

var queuedPromptSeq atomic.Uint64

func nextQueuedPromptID() string {
	n := queuedPromptSeq.Add(1)
	return fmt.Sprintf("qp-%d", n)
}

// TurnInFlightKind records the single in-flight local RPC mutation for a session (L1 client fact).
type TurnInFlightKind uint8

const (
	InFlightNone TurnInFlightKind = iota
	InFlightSending
	InFlightStopping
)

// TurnPhase is Region 1 of L2 derived state: mutually exclusive execution phase of a session.
type turnPhase uint8

const (
	turnPhaseIdle turnPhase = iota
	turnPhaseSending
	turnPhaseStreaming
	turnPhaseAwaitingGate
	turnPhaseStopping
)

func (p turnPhase) String() string {
	switch p {
	case turnPhaseSending:
		return "sending"
	case turnPhaseStreaming:
		return "streaming"
	case turnPhaseAwaitingGate:
		return "awaiting_gate"
	case turnPhaseStopping:
		return "stopping"
	default:
		return "idle"
	}
}

// IsBusy reports whether the session cannot accept an immediate direct RPC send.
func (p turnPhase) IsBusy() bool {
	return p != turnPhaseIdle
}

// CanStop reports whether an active server turn can be interrupted via session.stop.
func (p turnPhase) CanStop() bool {
	return p == turnPhaseStreaming || p == turnPhaseAwaitingGate
}

// QueuePhase is Region 2 of L2 derived state: scheduling status of the session's pending queue.
type queuePhase uint8

const (
	queuePhaseEmpty queuePhase = iota
	queuePhaseArmed
	queuePhasePaused
	queuePhaseSteering
)

// ComposerPrimaryAction is the L3 lookup projection for the composer primary action button.
type composerPrimaryAction uint8

const (
	composerActionDisabled composerPrimaryAction = iota
	composerActionSend
	composerActionEnqueue
	composerActionStop
	composerActionBusy
)

// SessionTurnFacts holds the L1 canonical facts for one session (single source of truth).
// No derived booleans are stored here; L2 states are purely computed via DeriveTurnState.
type SessionTurnFacts struct {
	// L1-A: Observed server facts
	EventWorking bool
	LiveActive   bool
	HasEvents    bool
	GatePending  bool

	// L1-B: Client intent facts
	InFlight       TurnInFlightKind
	InFlightPrompt *chat.QueuedPrompt
	InFlightOptID  string
	SteerTargetID  string
	Queue          []chat.QueuedPrompt
}

// SessionTurnState holds the L2 orthogonal finite state combination derived purely from SessionTurnFacts.
type sessionTurnState struct {
	Phase      turnPhase
	QueuePhase queuePhase
	QueueLen   int
}

// DeriveTurnState computes L2 (TurnPhase x QueuePhase) deterministically from L1 facts.
func deriveTurnState(f SessionTurnFacts) sessionTurnState {
	serverRunning := f.EventWorking || (f.LiveActive && f.HasEvents)
	var phase turnPhase
	switch {
	case f.InFlight == InFlightStopping:
		phase = turnPhaseStopping
	case f.InFlight == InFlightSending:
		phase = turnPhaseSending
	case serverRunning && f.GatePending:
		phase = turnPhaseAwaitingGate
	case serverRunning:
		phase = turnPhaseStreaming
	default:
		phase = turnPhaseIdle
	}

	var qPhase queuePhase
	switch {
	case len(f.Queue) == 0:
		qPhase = queuePhaseEmpty
	case f.SteerTargetID != "":
		qPhase = queuePhaseSteering
	case f.Queue[0].Paused:
		qPhase = queuePhasePaused
	default:
		qPhase = queuePhaseArmed
	}

	return sessionTurnState{
		Phase:      phase,
		QueuePhase: qPhase,
		QueueLen:   len(f.Queue),
	}
}

// DeriveComposerAction projects L2 TurnPhase + draft presence into the L3 primary composer action.
func deriveComposerAction(phase turnPhase, hasDraftContent bool) composerPrimaryAction {
	switch phase {
	case turnPhaseIdle:
		if hasDraftContent {
			return composerActionSend
		}
		return composerActionDisabled
	case turnPhaseStreaming, turnPhaseAwaitingGate:
		if hasDraftContent {
			return composerActionEnqueue
		}
		return composerActionStop
	case turnPhaseSending, turnPhaseStopping:
		if hasDraftContent {
			return composerActionEnqueue
		}
		return composerActionBusy
	default:
		return composerActionDisabled
	}
}

// TurnEventKind enumerates all events accepted by StepTurnMachine.
type turnEventKind uint8

const (
	turnEvSubmitPrompt turnEventKind = iota
	turnEvBindOptimisticID
	turnEvSendSucceeded
	turnEvSendConflictActiveTurn
	turnEvSendFailed
	turnEvRequestStop
	turnEvStopFailed
	turnEvTurnSettled
	turnEvTriggerQueued
	turnEvRemoveQueued
	turnEvClearQueue
	turnEvRestorePersistedQueue
	turnEvSyncServerFacts
)

// TurnEvent represents an input event into the pure session turn state machine.
type turnEvent struct {
	Kind        turnEventKind
	Prompt      chat.QueuedPrompt
	OptID       string
	ErrText     string
	QueueIndex  int
	QueueID     string
	Restored    []chat.QueuedPrompt
	EventWork   bool
	LiveActive  bool
	HasEvents   bool
	GatePending bool
}

// TurnEffectKind enumerates side-effects returned as data by StepTurnMachine.
type turnEffectKind uint8

const (
	turnEffSendRPC turnEffectKind = iota
	turnEffStopRPC
	turnEffClearComposer
	turnEffEnsurePoller
	turnEffDropOptimistic
	turnEffFailOptimistic
	turnEffPersistQueue
)

// TurnEffect describes one decoupled side-effect to execute outside the state lock.
type turnEffect struct {
	Kind    turnEffectKind
	Prompt  chat.QueuedPrompt
	OptID   string
	ErrText string
}

func cloneQueuedPrompt(p chat.QueuedPrompt) chat.QueuedPrompt {
	out := p
	if out.ID == "" {
		out.ID = nextQueuedPromptID()
	}
	if len(p.Attachments) > 0 {
		out.Attachments = append([]string(nil), p.Attachments...)
	} else {
		out.Attachments = nil
	}
	if len(p.AttachNames) > 0 {
		out.AttachNames = append([]string(nil), p.AttachNames...)
	} else {
		out.AttachNames = nil
	}
	return out
}

func cloneQueuedPromptSlice(in []chat.QueuedPrompt) []chat.QueuedPrompt {
	if len(in) == 0 {
		return nil
	}
	out := make([]chat.QueuedPrompt, len(in))
	for i, it := range in {
		out[i] = cloneQueuedPrompt(it)
	}
	return out
}

func isActiveTurnConflictError(errText string) bool {
	low := strings.ToLower(errText)
	return strings.Contains(low, "already has active turn")
}

// StepTurnMachine is the pure XState-style transition function:
// (SessionTurnFacts, TurnEvent) -> (SessionTurnFacts, []TurnEffect).
// It performs zero I/O, zero locking, and zero UI mutation.
func stepTurnMachine(f SessionTurnFacts, ev turnEvent) (SessionTurnFacts, []turnEffect) {
	next := f
	next.Queue = cloneQueuedPromptSlice(f.Queue)
	if f.InFlightPrompt != nil {
		cp := cloneQueuedPrompt(*f.InFlightPrompt)
		next.InFlightPrompt = &cp
	}

	var effects []turnEffect

	switch ev.Kind {
	case turnEvSyncServerFacts:
		next.EventWorking = ev.EventWork
		next.LiveActive = ev.LiveActive
		next.HasEvents = ev.HasEvents
		next.GatePending = ev.GatePending
		return next, nil

	case turnEvSubmitPrompt:
		p := cloneQueuedPrompt(ev.Prompt)
		p.Text = strings.TrimSpace(p.Text)
		p.Paused = false
		if p.Text == "" && len(p.Attachments) == 0 {
			return next, nil
		}
		st := deriveTurnState(next)
		if st.Phase == turnPhaseIdle {
			next.InFlight = InFlightSending
			next.InFlightPrompt = &p
			next.InFlightOptID = ""
			effects = append(effects,
				turnEffect{Kind: turnEffClearComposer},
				turnEffect{Kind: turnEffSendRPC, Prompt: p},
			)
			return next, effects
		}
		// Busy (Sending, Streaming, AwaitingGate, Stopping): unconditionally enqueue (text, image, or mixed).
		next.Queue = append(next.Queue, p)
		effects = append(effects,
			turnEffect{Kind: turnEffClearComposer},
			turnEffect{Kind: turnEffPersistQueue},
		)
		return next, effects

	case turnEvBindOptimisticID:
		if next.InFlight == InFlightSending {
			next.InFlightOptID = ev.OptID
		}
		return next, nil

	case turnEvSendSucceeded:
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		next.LiveActive = true
		next.HasEvents = true
		effects = append(effects, turnEffect{Kind: turnEffEnsurePoller})
		return next, effects

	case turnEvSendConflictActiveTurn:
		// Server confirmed an active turn is running: reconcile L1 facts and seamlessly move prompt to queue head.
		optID := next.InFlightOptID
		inFlight := next.InFlightPrompt
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		next.LiveActive = true
		next.HasEvents = true
		if optID != "" {
			effects = append(effects, turnEffect{Kind: turnEffDropOptimistic, OptID: optID})
		}
		if inFlight != nil && (inFlight.Text != "" || len(inFlight.Attachments) > 0) {
			inFlight.Paused = false
			next.Queue = append([]chat.QueuedPrompt{*inFlight}, next.Queue...)
			effects = append(effects, turnEffect{Kind: turnEffPersistQueue})
		}
		effects = append(effects, turnEffect{Kind: turnEffEnsurePoller})
		return next, effects

	case turnEvSendFailed:
		if isActiveTurnConflictError(ev.ErrText) {
			return stepTurnMachine(f, turnEvent{Kind: turnEvSendConflictActiveTurn})
		}
		optID := next.InFlightOptID
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		if optID != "" {
			effects = append(effects, turnEffect{Kind: turnEffFailOptimistic, OptID: optID, ErrText: ev.ErrText})
		}
		return next, effects

	case turnEvRequestStop:
		st := deriveTurnState(next)
		if st.Phase.CanStop() || next.InFlight == InFlightSending {
			next.InFlight = InFlightStopping
			effects = append(effects, turnEffect{Kind: turnEffStopRPC})
		}
		return next, effects

	case turnEvStopFailed:
		if next.InFlight == InFlightStopping {
			next.InFlight = InFlightNone
			next.SteerTargetID = ""
		}
		return next, effects

	case turnEvTriggerQueued:
		idx := findQueuedIndex(next.Queue, ev.QueueIndex, ev.QueueID)
		if idx < 0 {
			return next, nil
		}
		target := next.Queue[idx]
		target.Paused = false
		st := deriveTurnState(next)
		if st.Phase == turnPhaseIdle {
			// Idle (e.g. after app restart): pop and send immediately on user's manual trigger!
			next.Queue = append(next.Queue[:idx], next.Queue[idx+1:]...)
			next.SteerTargetID = ""
			next.InFlight = InFlightSending
			next.InFlightPrompt = &target
			next.InFlightOptID = ""
			effects = append(effects,
				turnEffect{Kind: turnEffPersistQueue},
				turnEffect{Kind: turnEffSendRPC, Prompt: target},
			)
			return next, effects
		}
		// Busy: promote to head of queue, arm steer target, and request stop if currently streaming.
		rest := append(next.Queue[:idx], next.Queue[idx+1:]...)
		next.Queue = append([]chat.QueuedPrompt{target}, rest...)
		next.SteerTargetID = target.ID
		effects = append(effects, turnEffect{Kind: turnEffPersistQueue})
		if st.Phase.CanStop() {
			next.InFlight = InFlightStopping
			effects = append(effects, turnEffect{Kind: turnEffStopRPC})
		}
		return next, effects

	case turnEvRemoveQueued:
		idx := findQueuedIndex(next.Queue, ev.QueueIndex, ev.QueueID)
		if idx < 0 {
			return next, nil
		}
		removedID := next.Queue[idx].ID
		next.Queue = append(next.Queue[:idx], next.Queue[idx+1:]...)
		if next.SteerTargetID != "" && next.SteerTargetID == removedID {
			next.SteerTargetID = ""
		}
		effects = append(effects, turnEffect{Kind: turnEffPersistQueue})
		return next, effects

	case turnEvClearQueue:
		if len(next.Queue) == 0 {
			return next, nil
		}
		next.Queue = nil
		next.SteerTargetID = ""
		effects = append(effects, turnEffect{Kind: turnEffPersistQueue})
		return next, effects

	case turnEvRestorePersistedQueue:
		// Restored across restart: preserve items & attachments, but mark Paused=true so they never auto-fire.
		restored := make([]chat.QueuedPrompt, 0, len(ev.Restored))
		for _, raw := range ev.Restored {
			p := cloneQueuedPrompt(raw)
			p.Text = strings.TrimSpace(p.Text)
			if p.Text == "" && len(p.Attachments) == 0 {
				continue
			}
			p.Paused = true
			restored = append(restored, p)
		}
		next.Queue = restored
		next.SteerTargetID = ""
		return next, nil

	case turnEvTurnSettled:
		next.EventWorking = false
		next.LiveActive = false
		next.GatePending = false
		if next.InFlight == InFlightStopping {
			next.InFlight = InFlightNone
		}
		// Idempotency guard: if a queued item was already popped into InFlightSending by another poller, do not pop twice.
		if next.InFlight == InFlightSending {
			return next, nil
		}
		drainIdx := -1
		if next.SteerTargetID != "" {
			drainIdx = findQueuedIndex(next.Queue, -1, next.SteerTargetID)
			next.SteerTargetID = ""
		}
		if drainIdx < 0 && len(next.Queue) > 0 && !next.Queue[0].Paused {
			drainIdx = 0
		}
		if drainIdx >= 0 {
			head := next.Queue[drainIdx]
			head.Paused = false
			next.Queue = append(next.Queue[:drainIdx], next.Queue[drainIdx+1:]...)
			next.InFlight = InFlightSending
			next.InFlightPrompt = &head
			next.InFlightOptID = ""
			effects = append(effects,
				turnEffect{Kind: turnEffPersistQueue},
				turnEffect{Kind: turnEffSendRPC, Prompt: head},
			)
		}
		return next, effects
	}

	return next, nil
}

func findQueuedIndex(q []chat.QueuedPrompt, idx int, id string) int {
	if id != "" {
		for i, it := range q {
			if it.ID == id {
				return i
			}
		}
	}
	if idx >= 0 && idx < len(q) {
		return idx
	}
	return -1
}

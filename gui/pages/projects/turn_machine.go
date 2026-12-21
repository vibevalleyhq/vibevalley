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
type TurnPhase uint8

const (
	TurnPhaseIdle TurnPhase = iota
	TurnPhaseSending
	TurnPhaseStreaming
	TurnPhaseAwaitingGate
	TurnPhaseStopping
)

func (p TurnPhase) String() string {
	switch p {
	case TurnPhaseSending:
		return "sending"
	case TurnPhaseStreaming:
		return "streaming"
	case TurnPhaseAwaitingGate:
		return "awaiting_gate"
	case TurnPhaseStopping:
		return "stopping"
	default:
		return "idle"
	}
}

// IsBusy reports whether the session cannot accept an immediate direct RPC send.
func (p TurnPhase) IsBusy() bool {
	return p != TurnPhaseIdle
}

// CanStop reports whether an active server turn can be interrupted via session.stop.
func (p TurnPhase) CanStop() bool {
	return p == TurnPhaseStreaming || p == TurnPhaseAwaitingGate
}

// QueuePhase is Region 2 of L2 derived state: scheduling status of the session's pending queue.
type QueuePhase uint8

const (
	QueuePhaseEmpty QueuePhase = iota
	QueuePhaseArmed
	QueuePhasePaused
	QueuePhaseSteering
)

// ComposerPrimaryAction is the L3 lookup projection for the composer primary action button.
type ComposerPrimaryAction uint8

const (
	ComposerActionDisabled ComposerPrimaryAction = iota
	ComposerActionSend
	ComposerActionEnqueue
	ComposerActionStop
	ComposerActionBusy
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
type SessionTurnState struct {
	Phase      TurnPhase
	QueuePhase QueuePhase
	QueueLen   int
}

// DeriveTurnState computes L2 (TurnPhase x QueuePhase) deterministically from L1 facts.
func DeriveTurnState(f SessionTurnFacts) SessionTurnState {
	serverRunning := f.EventWorking || (f.LiveActive && f.HasEvents)
	var phase TurnPhase
	switch {
	case f.InFlight == InFlightStopping:
		phase = TurnPhaseStopping
	case f.InFlight == InFlightSending:
		phase = TurnPhaseSending
	case serverRunning && f.GatePending:
		phase = TurnPhaseAwaitingGate
	case serverRunning:
		phase = TurnPhaseStreaming
	default:
		phase = TurnPhaseIdle
	}

	var qPhase QueuePhase
	switch {
	case len(f.Queue) == 0:
		qPhase = QueuePhaseEmpty
	case f.SteerTargetID != "":
		qPhase = QueuePhaseSteering
	case f.Queue[0].Paused:
		qPhase = QueuePhasePaused
	default:
		qPhase = QueuePhaseArmed
	}

	return SessionTurnState{
		Phase:      phase,
		QueuePhase: qPhase,
		QueueLen:   len(f.Queue),
	}
}

// DeriveComposerAction projects L2 TurnPhase + draft presence into the L3 primary composer action.
func DeriveComposerAction(phase TurnPhase, hasDraftContent bool) ComposerPrimaryAction {
	switch phase {
	case TurnPhaseIdle:
		if hasDraftContent {
			return ComposerActionSend
		}
		return ComposerActionDisabled
	case TurnPhaseStreaming, TurnPhaseAwaitingGate:
		if hasDraftContent {
			return ComposerActionEnqueue
		}
		return ComposerActionStop
	case TurnPhaseSending, TurnPhaseStopping:
		if hasDraftContent {
			return ComposerActionEnqueue
		}
		return ComposerActionBusy
	default:
		return ComposerActionDisabled
	}
}

// TurnEventKind enumerates all events accepted by StepTurnMachine.
type TurnEventKind uint8

const (
	TurnEvSubmitPrompt TurnEventKind = iota
	TurnEvBindOptimisticID
	TurnEvSendSucceeded
	TurnEvSendConflictActiveTurn
	TurnEvSendFailed
	TurnEvRequestStop
	TurnEvStopFailed
	TurnEvTurnSettled
	TurnEvTriggerQueued
	TurnEvRemoveQueued
	TurnEvClearQueue
	TurnEvRestorePersistedQueue
	TurnEvSyncServerFacts
)

// TurnEvent represents an input event into the pure session turn state machine.
type TurnEvent struct {
	Kind        TurnEventKind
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
type TurnEffectKind uint8

const (
	TurnEffSendRPC TurnEffectKind = iota
	TurnEffStopRPC
	TurnEffClearComposer
	TurnEffEnsurePoller
	TurnEffDropOptimistic
	TurnEffFailOptimistic
	TurnEffPersistQueue
)

// TurnEffect describes one decoupled side-effect to execute outside the state lock.
type TurnEffect struct {
	Kind    TurnEffectKind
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
func StepTurnMachine(f SessionTurnFacts, ev TurnEvent) (SessionTurnFacts, []TurnEffect) {
	next := f
	next.Queue = cloneQueuedPromptSlice(f.Queue)
	if f.InFlightPrompt != nil {
		cp := cloneQueuedPrompt(*f.InFlightPrompt)
		next.InFlightPrompt = &cp
	}

	var effects []TurnEffect

	switch ev.Kind {
	case TurnEvSyncServerFacts:
		next.EventWorking = ev.EventWork
		next.LiveActive = ev.LiveActive
		next.HasEvents = ev.HasEvents
		next.GatePending = ev.GatePending
		return next, nil

	case TurnEvSubmitPrompt:
		p := cloneQueuedPrompt(ev.Prompt)
		p.Text = strings.TrimSpace(p.Text)
		p.Paused = false
		if p.Text == "" && len(p.Attachments) == 0 {
			return next, nil
		}
		st := DeriveTurnState(next)
		if st.Phase == TurnPhaseIdle {
			next.InFlight = InFlightSending
			next.InFlightPrompt = &p
			next.InFlightOptID = ""
			effects = append(effects,
				TurnEffect{Kind: TurnEffClearComposer},
				TurnEffect{Kind: TurnEffSendRPC, Prompt: p},
			)
			return next, effects
		}
		// Busy (Sending, Streaming, AwaitingGate, Stopping): unconditionally enqueue (text, image, or mixed).
		next.Queue = append(next.Queue, p)
		effects = append(effects,
			TurnEffect{Kind: TurnEffClearComposer},
			TurnEffect{Kind: TurnEffPersistQueue},
		)
		return next, effects

	case TurnEvBindOptimisticID:
		if next.InFlight == InFlightSending {
			next.InFlightOptID = ev.OptID
		}
		return next, nil

	case TurnEvSendSucceeded:
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		next.LiveActive = true
		next.HasEvents = true
		effects = append(effects, TurnEffect{Kind: TurnEffEnsurePoller})
		return next, effects

	case TurnEvSendConflictActiveTurn:
		// Server confirmed an active turn is running: reconcile L1 facts and seamlessly move prompt to queue head.
		optID := next.InFlightOptID
		inFlight := next.InFlightPrompt
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		next.LiveActive = true
		next.HasEvents = true
		if optID != "" {
			effects = append(effects, TurnEffect{Kind: TurnEffDropOptimistic, OptID: optID})
		}
		if inFlight != nil && (inFlight.Text != "" || len(inFlight.Attachments) > 0) {
			inFlight.Paused = false
			next.Queue = append([]chat.QueuedPrompt{*inFlight}, next.Queue...)
			effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		}
		effects = append(effects, TurnEffect{Kind: TurnEffEnsurePoller})
		return next, effects

	case TurnEvSendFailed:
		if isActiveTurnConflictError(ev.ErrText) {
			return StepTurnMachine(f, TurnEvent{Kind: TurnEvSendConflictActiveTurn})
		}
		optID := next.InFlightOptID
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		if optID != "" {
			effects = append(effects, TurnEffect{Kind: TurnEffFailOptimistic, OptID: optID, ErrText: ev.ErrText})
		}
		return next, effects

	case TurnEvRequestStop:
		st := DeriveTurnState(next)
		if st.Phase.CanStop() || next.InFlight == InFlightSending {
			next.InFlight = InFlightStopping
			effects = append(effects, TurnEffect{Kind: TurnEffStopRPC})
		}
		return next, effects

	case TurnEvStopFailed:
		if next.InFlight == InFlightStopping {
			next.InFlight = InFlightNone
			next.SteerTargetID = ""
		}
		return next, effects

	case TurnEvTriggerQueued:
		idx := findQueuedIndex(next.Queue, ev.QueueIndex, ev.QueueID)
		if idx < 0 {
			return next, nil
		}
		target := next.Queue[idx]
		target.Paused = false
		st := DeriveTurnState(next)
		if st.Phase == TurnPhaseIdle {
			// Idle (e.g. after app restart): pop and send immediately on user's manual trigger!
			next.Queue = append(next.Queue[:idx], next.Queue[idx+1:]...)
			next.SteerTargetID = ""
			next.InFlight = InFlightSending
			next.InFlightPrompt = &target
			next.InFlightOptID = ""
			effects = append(effects,
				TurnEffect{Kind: TurnEffPersistQueue},
				TurnEffect{Kind: TurnEffSendRPC, Prompt: target},
			)
			return next, effects
		}
		// Busy: promote to head of queue, arm steer target, and request stop if currently streaming.
		rest := append(next.Queue[:idx], next.Queue[idx+1:]...)
		next.Queue = append([]chat.QueuedPrompt{target}, rest...)
		next.SteerTargetID = target.ID
		effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		if st.Phase.CanStop() {
			next.InFlight = InFlightStopping
			effects = append(effects, TurnEffect{Kind: TurnEffStopRPC})
		}
		return next, effects

	case TurnEvRemoveQueued:
		idx := findQueuedIndex(next.Queue, ev.QueueIndex, ev.QueueID)
		if idx < 0 {
			return next, nil
		}
		removedID := next.Queue[idx].ID
		next.Queue = append(next.Queue[:idx], next.Queue[idx+1:]...)
		if next.SteerTargetID != "" && next.SteerTargetID == removedID {
			next.SteerTargetID = ""
		}
		effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		return next, effects

	case TurnEvClearQueue:
		if len(next.Queue) == 0 {
			return next, nil
		}
		next.Queue = nil
		next.SteerTargetID = ""
		effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		return next, effects

	case TurnEvRestorePersistedQueue:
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

	case TurnEvTurnSettled:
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
				TurnEffect{Kind: TurnEffPersistQueue},
				TurnEffect{Kind: TurnEffSendRPC, Prompt: head},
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

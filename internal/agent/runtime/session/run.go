package session

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

// CanTransitionPhase enforces the canonical session phase FSM invariant:
// Closed is terminal except for explicit Working reopen or idempotent Closed.
func CanTransitionPhase(from, to protocol.Phase) bool {
	if from.Tag == protocol.PhaseKindClosed {
		return to.Tag == protocol.PhaseKindClosed || to.Tag == protocol.PhaseKindWorking
	}
	return true
}

// SettledPhaseForOutcome maps a settled run Outcome to its resting/terminal Phase.
func SettledPhaseForOutcome(outcome protocol.Outcome) protocol.Phase {
	switch outcome {
	case protocol.OutcomeCompleted:
		return protocol.NewPhaseDone()
	case protocol.OutcomeInterrupted:
		return protocol.NewPhaseResting()
	default:
		return protocol.NewPhaseFailed()
	}
}

// StopReasonToOutcome maps an OAR StopReason to protocol.Outcome.
func StopReasonToOutcome(reason oarcore.StopReason) protocol.Outcome {
	switch reason {
	case oarcore.StopCompleted, oarcore.StopMaxTurns:
		return protocol.OutcomeCompleted
	case oarcore.StopAborted:
		return protocol.OutcomeInterrupted
	default:
		return protocol.OutcomeFailed
	}
}

func ClosedPhase(at int64, closed protocol.SessionClose) protocol.Phase {
	return protocol.NewPhaseClosed(at, closed)
}

func RestingPhase() protocol.Phase { return protocol.NewPhaseResting() }
func FailedPhase() protocol.Phase  { return protocol.NewPhaseFailed() }

// TriggerOf builds a RunTrigger with optional trimmed message.
func TriggerOf(kind protocol.RunTriggerKind, message *string) protocol.RunTrigger {
	var clean *string
	if message != nil {
		if m := strings.TrimSpace(*message); m != "" {
			clean = &m
		}
	}
	return protocol.RunTrigger{
		Kind:    kind,
		Message: clean,
	}
}

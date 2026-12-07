package acp

import (
	"fmt"
	"sync/atomic"
)

const (
	replayingBit   uint64 = 1 << 63
	abortWantedBit uint64 = 1 << 62
	detachedBit    uint64 = 1 << 61
	flagsMask      uint64 = replayingBit | abortWantedBit | detachedBit
	inFlightMask   uint64 = ^flagsMask
)

// PromptStart is returned when registering a newly dispatched `session/prompt`.
type PromptStart struct {
	// IsFirst is true when `in_flight` transitioned 0 -> 1 (first prompt of a turn).
	IsFirst bool
}

// PromptOkKind discriminates PromptOkOutcome variants.
type PromptOkKind uint8

const (
	// PromptOkStillInFlight means another steered prompt is still in flight; keep the turn open.
	PromptOkStillInFlight PromptOkKind = iota + 1
	// PromptOkDetached means the last prompt completed with open background work and no abort requested;
	// wait for `usage_update` or cancel.
	PromptOkDetached
	// PromptOkFinish means the last prompt finished the turn; emit TurnFinished now.
	PromptOkFinish
)

// PromptOkOutcome is returned when a `session/prompt` reply arrives with Ok.
type PromptOkOutcome struct {
	Kind        PromptOkKind
	AbortWanted bool
}

// PromptErrKind discriminates PromptErrOutcome variants.
type PromptErrKind uint8

const (
	// PromptErrStillInFlight means another steered prompt is still in flight; keep the turn open.
	PromptErrStillInFlight PromptErrKind = iota + 1
	// PromptErrFinish means the last prompt failed; emit TurnFinished (Aborted if AbortWanted, else Error).
	PromptErrFinish
)

// PromptErrOutcome is returned when a `session/prompt` reply arrives with Err.
type PromptErrOutcome struct {
	Kind        PromptErrKind
	AbortWanted bool
}

// UsageOutcomeKind discriminates UsageOutcome variants.
type UsageOutcomeKind uint8

const (
	UsageNoOp UsageOutcomeKind = iota + 1
	// UsageFinishDetached means a detached continuation finished; emit TurnFinished now.
	UsageFinishDetached
)

// UsageOutcome is returned when a root `usage_update` arrives on Antigravity.
type UsageOutcome struct {
	Kind        UsageOutcomeKind
	AbortWanted bool
}

// CancelOutcome is returned when Cancel is processed by the connection loop.
type CancelOutcome uint8

const (
	// CancelPending means either a prompt is still in flight or no detached turn was waiting.
	CancelPending CancelOutcome = iota + 1
	// CancelFinishAborted means a detached continuation was active with zero in-flight prompts;
	// emit TurnFinished(StopAborted) now.
	CancelFinishAborted
)

// ReplayGuard clears replayingBit when Close is called (via defer), even if `session/load` fails.
type ReplayGuard struct {
	machine *TurnMachine
	closed  atomic.Bool
}

// Close clears the replaying bit idempotently.
func (g *ReplayGuard) Close() {
	if g == nil || g.machine == nil {
		return
	}
	if g.closed.CompareAndSwap(false, true) {
		g.machine.SetReplaying(false)
	}
}

// TurnMachine is a single-word bit-packed atomic CAS state machine for ACP turn lifecycle.
//
// It converges `replaying`, `abort_wanted`, `detached_continuation`, and `in_flight_prompts`
// into a single uint64 so prompt completion, Antigravity detached-continuation `usage_update`,
// and `abort`/Cancel cannot race into double `TurnFinished` emissions or stuck detached turns.
type TurnMachine struct {
	state atomic.Uint64
}

// AcpTurnMachine aliases TurnMachine to mirror Rust's `AcpTurnMachine` name.
type AcpTurnMachine = TurnMachine

// NewTurnMachine constructs an idle TurnMachine.
func NewTurnMachine() *TurnMachine {
	return &TurnMachine{}
}

func casUpdate[R any](m *TurnMachine, fn func(cur uint64) (uint64, R)) R {
	cur := m.state.Load()
	for {
		next, out := fn(cur)
		if next == cur {
			return out
		}
		if m.state.CompareAndSwap(cur, next) {
			return out
		}
		cur = m.state.Load()
	}
}

// EnterReplay sets the replaying bit and returns a ReplayGuard whose Close clears it.
func (m *TurnMachine) EnterReplay() *ReplayGuard {
	m.SetReplaying(true)
	return &ReplayGuard{machine: m}
}

// SetReplaying sets or clears the replaying bit.
func (m *TurnMachine) SetReplaying(active bool) {
	casUpdate(m, func(cur uint64) (uint64, struct{}) {
		var next uint64
		if active {
			next = cur | replayingBit
		} else {
			next = cur &^ replayingBit
		}
		return next, struct{}{}
	})
}

// IsReplaying reports whether session history replay is in progress.
func (m *TurnMachine) IsReplaying() bool {
	return (m.state.Load() & replayingBit) != 0
}

// InFlight returns the current in-flight prompt count.
func (m *TurnMachine) InFlight() uint64 {
	return m.state.Load() & inFlightMask
}

// IsDetached reports whether a detached continuation is currently open.
func (m *TurnMachine) IsDetached() bool {
	return (m.state.Load() & detachedBit) != 0
}

// IsAbortWanted reports whether an abort has been requested for the active turn.
func (m *TurnMachine) IsAbortWanted() bool {
	return (m.state.Load() & abortWantedBit) != 0
}

// BeginPrompt registers a newly dispatched prompt, clearing any stale detachedBit
// while preserving replayingBit and abortWantedBit.
func (m *TurnMachine) BeginPrompt() PromptStart {
	return casUpdate(m, func(cur uint64) (uint64, PromptStart) {
		inFlight := cur & inFlightMask
		if inFlight >= inFlightMask {
			panic("in-flight prompt count overflow")
		}
		nextInFlight := inFlight + 1
		next := (cur & (replayingBit | abortWantedBit)) | nextInFlight
		return next, PromptStart{IsFirst: inFlight == 0}
	})
}

// RollbackPrompt reverts a BeginPrompt call when sending the request fails synchronously.
func (m *TurnMachine) RollbackPrompt() {
	casUpdate(m, func(cur uint64) (uint64, struct{}) {
		inFlight := cur & inFlightMask
		var nextInFlight uint64
		if inFlight > 0 {
			nextInFlight = inFlight - 1
		}
		return (cur & flagsMask) | nextInFlight, struct{}{}
	})
}

// TryFinishSteeredPrompt is the fast path for steered turns: if inFlight > 1,
// it atomically decrements by 1 and returns true so intermediate prompt completions
// skip turn-end checks.
func (m *TurnMachine) TryFinishSteeredPrompt() bool {
	return casUpdate(m, func(cur uint64) (uint64, bool) {
		inFlight := cur & inFlightMask
		if inFlight > 1 {
			return (cur & flagsMask) | (inFlight - 1), true
		}
		return cur, false
	})
}

// OnPromptOk records a `session/prompt` Ok completion.
//
// Atomically checks inFlight and abortWantedBit together so an interleaved abort
// can never leave the turn stuck in detachedBit.
func (m *TurnMachine) OnPromptOk(mayDetach bool) PromptOkOutcome {
	return casUpdate(m, func(cur uint64) (uint64, PromptOkOutcome) {
		inFlight := cur & inFlightMask
		abortWanted := (cur & abortWantedBit) != 0
		var nextInFlight uint64
		if inFlight > 0 {
			nextInFlight = inFlight - 1
		}
		if nextInFlight > 0 {
			return (cur & flagsMask) | nextInFlight, PromptOkOutcome{Kind: PromptOkStillInFlight}
		}
		replay := cur & replayingBit
		if mayDetach && !abortWanted {
			return replay | detachedBit, PromptOkOutcome{Kind: PromptOkDetached}
		}
		return replay, PromptOkOutcome{Kind: PromptOkFinish, AbortWanted: abortWanted}
	})
}

// OnPromptErr records a `session/prompt` Err completion.
func (m *TurnMachine) OnPromptErr() PromptErrOutcome {
	return casUpdate(m, func(cur uint64) (uint64, PromptErrOutcome) {
		inFlight := cur & inFlightMask
		abortWanted := (cur & abortWantedBit) != 0
		var nextInFlight uint64
		if inFlight > 0 {
			nextInFlight = inFlight - 1
		}
		if nextInFlight > 0 {
			return (cur & flagsMask) | nextInFlight, PromptErrOutcome{Kind: PromptErrStillInFlight}
		}
		replay := cur & replayingBit
		return replay, PromptErrOutcome{Kind: PromptErrFinish, AbortWanted: abortWanted}
	})
}

// OnUsageUpdate handles a root `usage_update`: finishes the turn if and only if
// inFlight == 0 and detachedBit is set in the same atomic snapshot.
func (m *TurnMachine) OnUsageUpdate() UsageOutcome {
	return casUpdate(m, func(cur uint64) (uint64, UsageOutcome) {
		inFlight := cur & inFlightMask
		detached := (cur & detachedBit) != 0
		if inFlight == 0 && detached {
			abortWanted := (cur & abortWantedBit) != 0
			return cur & replayingBit, UsageOutcome{Kind: UsageFinishDetached, AbortWanted: abortWanted}
		}
		return cur, UsageOutcome{Kind: UsageNoOp}
	})
}

// RequestAbort marks abort requested from AcpDriver.Abort prior to queuing cancel.
func (m *TurnMachine) RequestAbort() {
	casUpdate(m, func(cur uint64) (uint64, struct{}) {
		return cur | abortWantedBit, struct{}{}
	})
}

// OnCancel processes cancel on the connection loop.
//
//   - If inFlight == 0 && detached: consumes detached and clears abortWanted, returning CancelFinishAborted.
//   - If inFlight == 0 && !detached: clears stale abortWanted and returns CancelPending.
//   - If inFlight > 0: ensures abortWanted stays set for the in-flight prompt.
func (m *TurnMachine) OnCancel() CancelOutcome {
	return casUpdate(m, func(cur uint64) (uint64, CancelOutcome) {
		inFlight := cur & inFlightMask
		detached := (cur & detachedBit) != 0
		if inFlight == 0 {
			next := cur & replayingBit
			if detached {
				return next, CancelFinishAborted
			}
			return next, CancelPending
		}
		return cur | abortWantedBit, CancelPending
	})
}

// String formats a human-readable snapshot of the turn state machine.
func (m *TurnMachine) String() string {
	bits := m.state.Load()
	return fmt.Sprintf("TurnMachine{in_flight:%d detached:%t abort_wanted:%t replaying:%t}",
		bits&inFlightMask,
		(bits&detachedBit) != 0,
		(bits&abortWantedBit) != 0,
		(bits&replayingBit) != 0,
	)
}

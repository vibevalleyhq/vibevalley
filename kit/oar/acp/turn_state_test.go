package acp

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestTurnMachineTracksPromptsDetachedAbortReplayWithoutUnderflow(t *testing.T) {
	turn := NewTurnMachine()
	if turn.InFlight() != 0 || turn.IsDetached() || turn.IsAbortWanted() || turn.IsReplaying() {
		t.Fatalf("unexpected initial state: %s", turn.String())
	}

	// Underflow on idle must saturate at 0.
	turn.RollbackPrompt()
	if turn.InFlight() != 0 {
		t.Fatalf("in_flight underflowed: %d", turn.InFlight())
	}

	// Replay guard sets and clears replaying bit independently of prompts.
	guard := turn.EnterReplay()
	if !turn.IsReplaying() {
		t.Fatalf("expected replaying")
	}
	if !turn.BeginPrompt().IsFirst {
		t.Fatalf("expected first prompt")
	}
	if turn.InFlight() != 1 || !turn.IsReplaying() {
		t.Fatalf("unexpected state during replay: %s", turn.String())
	}
	guard.Close()
	if turn.IsReplaying() || turn.InFlight() != 1 {
		t.Fatalf("unexpected state after replay close: %s", turn.String())
	}

	// Detached completion followed by usage_update finishes once.
	if got := turn.OnPromptOk(true); got != (PromptOkOutcome{Kind: PromptOkDetached}) {
		t.Fatalf("expected Detached, got %+v", got)
	}
	if !turn.IsDetached() || turn.InFlight() != 0 {
		t.Fatalf("expected detached with 0 in_flight: %s", turn.String())
	}
	if got := turn.OnUsageUpdate(); got != (UsageOutcome{Kind: UsageFinishDetached, AbortWanted: false}) {
		t.Fatalf("expected FinishDetached, got %+v", got)
	}
	if turn.IsDetached() {
		t.Fatalf("detached bit should be cleared")
	}
	if got := turn.OnUsageUpdate(); got != (UsageOutcome{Kind: UsageNoOp}) {
		t.Fatalf("expected NoOp on second usage_update, got %+v", got)
	}

	// Abort during active prompt refuses detach and turns error into Aborted.
	if !turn.BeginPrompt().IsFirst {
		t.Fatalf("expected first prompt")
	}
	turn.RequestAbort()
	if !turn.IsAbortWanted() {
		t.Fatalf("expected abort_wanted")
	}
	if got := turn.OnCancel(); got != CancelPending {
		t.Fatalf("expected CancelPending while prompt in flight, got %v", got)
	}
	if got := turn.OnPromptErr(); got != (PromptErrOutcome{Kind: PromptErrFinish, AbortWanted: true}) {
		t.Fatalf("expected PromptErrFinish{AbortWanted:true}, got %+v", got)
	}
	if turn.IsAbortWanted() || turn.InFlight() != 0 {
		t.Fatalf("expected clean state after abort finish: %s", turn.String())
	}
}

func TestTurnMachineRacePromptOkOpenBgAbortAndUsageUpdateEmitsExactlyOnce(t *testing.T) {
	const iterations = 500
	for iter := 0; iter < iterations; iter++ {
		turn := NewTurnMachine()
		var finished atomic.Int64
		if !turn.BeginPrompt().IsFirst {
			t.Fatalf("iter %d: expected first prompt", iter)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(3)

		go func() {
			defer wg.Done()
			<-start
			if turn.OnPromptOk(true).Kind == PromptOkFinish {
				finished.Add(1)
			}
		}()

		go func() {
			defer wg.Done()
			<-start
			turn.RequestAbort()
			if turn.OnCancel() == CancelFinishAborted {
				finished.Add(1)
			}
		}()

		go func() {
			defer wg.Done()
			<-start
			if turn.OnUsageUpdate().Kind == UsageFinishDetached {
				finished.Add(1)
			}
		}()

		close(start)
		wg.Wait()

		// If detached won without cancel/usage catching it during the race, either
		// abort cancelled it or usage finished it — because abort called OnCancel(),
		// detached must NEVER remain stuck!
		if finished.Load() != 1 {
			t.Fatalf("iter %d: turn_finished must fire exactly once, got %d (%s)", iter, finished.Load(), turn.String())
		}
		if turn.InFlight() != 0 || turn.IsDetached() || turn.IsAbortWanted() {
			t.Fatalf("iter %d: leaked state: %s", iter, turn.String())
		}
	}
}

func TestTurnMachineRaceSteeredPromptsCompletionErrorAndAbortNeverUnderflow(t *testing.T) {
	const iterations = 500
	for iter := 0; iter < iterations; iter++ {
		turn := NewTurnMachine()
		var finished atomic.Int64
		if !turn.BeginPrompt().IsFirst {
			t.Fatalf("iter %d: expected first prompt", iter)
		}
		if turn.BeginPrompt().IsFirst {
			t.Fatalf("iter %d: expected second prompt not first", iter)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(3)

		go func() {
			defer wg.Done()
			<-start
			if !turn.TryFinishSteeredPrompt() {
				if turn.OnPromptOk(true).Kind == PromptOkFinish {
					finished.Add(1)
				}
			}
		}()

		go func() {
			defer wg.Done()
			<-start
			if turn.OnPromptErr().Kind == PromptErrFinish {
				finished.Add(1)
			}
		}()

		go func() {
			defer wg.Done()
			<-start
			turn.RequestAbort()
			if turn.OnCancel() == CancelFinishAborted {
				finished.Add(1)
			}
		}()

		close(start)
		wg.Wait()

		if finished.Load() != 1 {
			t.Fatalf("iter %d: steered turn must emit turn_finished exactly once, got %d (%s)", iter, finished.Load(), turn.String())
		}
		if turn.InFlight() != 0 || turn.IsDetached() || turn.IsAbortWanted() {
			t.Fatalf("iter %d: leaked state: %s", iter, turn.String())
		}
	}
}

func TestTurnMachineRacePromptErrAbortAndCancelEmitsExactlyOnce(t *testing.T) {
	const iterations = 500
	for iter := 0; iter < iterations; iter++ {
		turn := NewTurnMachine()
		var finished atomic.Int64
		if !turn.BeginPrompt().IsFirst {
			t.Fatalf("iter %d: expected first prompt", iter)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			<-start
			if turn.OnPromptErr().Kind == PromptErrFinish {
				finished.Add(1)
			}
		}()

		go func() {
			defer wg.Done()
			<-start
			turn.RequestAbort()
			if turn.OnCancel() == CancelFinishAborted {
				finished.Add(1)
			}
		}()

		close(start)
		wg.Wait()

		if finished.Load() != 1 {
			t.Fatalf("iter %d: expected exactly 1 finish, got %d", iter, finished.Load())
		}
		if turn.InFlight() != 0 || turn.IsDetached() || turn.IsAbortWanted() {
			t.Fatalf("iter %d: leaked state: %s", iter, turn.String())
		}
	}
}

func TestTurnMachineRaceReplayFlagNeverCorruptsTurnCompletionOrInFlight(t *testing.T) {
	const iterations = 500
	for iter := 0; iter < iterations; iter++ {
		turn := NewTurnMachine()
		var finished atomic.Int64
		if !turn.BeginPrompt().IsFirst {
			t.Fatalf("iter %d: expected first prompt", iter)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			<-start
			guard := turn.EnterReplay()
			if !turn.IsReplaying() {
				t.Errorf("iter %d: expected replaying inside guard", iter)
			}
			guard.Close()
		}()

		go func() {
			defer wg.Done()
			<-start
			switch turn.OnPromptOk(true).Kind {
			case PromptOkFinish:
				finished.Add(1)
			case PromptOkDetached:
				if turn.OnUsageUpdate().Kind == UsageFinishDetached {
					finished.Add(1)
				}
			default:
				t.Errorf("iter %d: unexpected StillInFlight", iter)
			}
			// Extra rollback on idle state must never underflow in_flight.
			turn.RollbackPrompt()
			if turn.InFlight() != 0 {
				t.Errorf("iter %d: in_flight underflowed: %d", iter, turn.InFlight())
			}
		}()

		close(start)
		wg.Wait()

		if finished.Load() != 1 {
			t.Fatalf("iter %d: expected 1 finish, got %d", iter, finished.Load())
		}
		if turn.InFlight() != 0 || turn.IsReplaying() || turn.IsDetached() || turn.IsAbortWanted() {
			t.Fatalf("iter %d: leaked state: %s", iter, turn.String())
		}
	}
}

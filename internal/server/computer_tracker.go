package server

import (
	"context"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/computer"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const computerTakeoverActiveTTL = 15 * time.Second

type computerTakeoverTracker struct {
	eng        *computer.Engine
	clock      kitcore.Clock
	syncSlices func(ctx context.Context, mask protocol.SliceMask)

	changed   chan struct{}
	mu        sync.Mutex
	active    bool
	summary   string
	updatedAt time.Time
}

func newComputerTakeoverTracker(
	eng *computer.Engine,
	clock kitcore.Clock,
	syncSlices func(ctx context.Context, mask protocol.SliceMask),
) *computerTakeoverTracker {
	if clock == nil {
		clock = kitcore.SystemClock{}
	}
	t := &computerTakeoverTracker{
		eng:        eng,
		changed:    make(chan struct{}, 1),
		clock:      clock,
		syncSlices: syncSlices,
	}
	if eng != nil {
		pol := eng.Policy()
		prev := pol.OnTakeover
		pol.OnTakeover = func(active bool, summary string) {
			if prev != nil {
				prev(active, summary)
			}
			t.record(active, summary)
		}
		eng.SetPolicy(pol)
	}
	return t
}

func (t *computerTakeoverTracker) record(active bool, summary string) {
	now := t.clock.Now()
	t.mu.Lock()
	t.active = active
	t.summary = strings.TrimSpace(summary)
	t.updatedAt = now
	t.mu.Unlock()
	select {
	case t.changed <- struct{}{}:
	default:
	}
	if t.syncSlices != nil {
		t.syncSlices(context.Background(), protocol.SliceMaskInbox)
	}
}

// runExpiry publishes the end of recent activity even when the inbox is idle.
// Re-read the deadline under lock so a late timer cannot expire a newer action.
func (t *computerTakeoverTracker) runExpiry(ctx context.Context) {
	timer := time.NewTimer(computerTakeoverActiveTTL)
	defer timer.Stop()
	var deadline <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.changed:
		case <-deadline:
		}
		t.mu.Lock()
		left := t.updatedAt.Add(computerTakeoverActiveTTL).Sub(t.clock.Now())
		expired := t.active && left <= 0
		if expired {
			t.active = false
		}
		if t.active {
			timer.Reset(left)
			deadline = timer.C
		} else {
			timer.Stop()
			deadline = nil
		}
		t.mu.Unlock()
		if expired && t.syncSlices != nil {
			t.syncSlices(ctx, protocol.SliceMaskInbox)
		}
	}
}

func (t *computerTakeoverTracker) Status() *protocol.ComputerTakeoverStatus {
	if t == nil || t.eng == nil {
		return nil
	}
	tripped, reason := t.eng.KillSwitchStatus()
	now := t.clock.Now()

	t.mu.Lock()
	active := t.active && !tripped && !t.updatedAt.IsZero() && now.Sub(t.updatedAt) < computerTakeoverActiveTTL
	summary := t.summary
	updatedMS := t.updatedAt.UnixMilli()
	t.mu.Unlock()

	if !tripped && !active {
		return nil
	}
	if updatedMS <= 0 {
		updatedMS = now.UnixMilli()
	}
	return &protocol.ComputerTakeoverStatus{
		Active:    active,
		Summary:   summary,
		Tripped:   tripped,
		Reason:    reason,
		UpdatedAt: updatedMS,
	}
}

func (t *computerTakeoverTracker) KillSwitch(ctx context.Context, req protocol.ComputerKillSwitchInput) (protocol.ComputerTakeoverStatus, *protocol.ApiError) {
	if t == nil || t.eng == nil {
		return protocol.ComputerTakeoverStatus{}, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "computer engine unavailable")
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "", "trip", "stop":
		t.eng.TripKillSwitch(req.Reason)
	case "reset", "resume":
		t.eng.ResetKillSwitch()
		t.mu.Lock()
		t.active = false
		t.summary = ""
		t.updatedAt = t.clock.Now()
		t.mu.Unlock()
	case "status":
	default:
		return protocol.ComputerTakeoverStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "action must be 'trip', 'reset', or 'status'")
	}
	if t.syncSlices != nil {
		t.syncSlices(ctx, protocol.SliceMaskInbox)
	}
	if st := t.Status(); st != nil {
		return *st, nil
	}
	return protocol.ComputerTakeoverStatus{UpdatedAt: t.clock.Now().UnixMilli()}, nil
}

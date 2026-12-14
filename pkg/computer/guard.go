package computer

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TakeoverObserver receives notifications when active desktop takeover starts,
// updates, or trips the kill switch (e.g. for apps/island Dynamic Island indicator).
type TakeoverObserver func(active bool, summary string)

// KillSwitch is an atomic emergency stop latch for all mutating desktop actions.
type KillSwitch struct {
	tripped atomic.Bool
	mu      sync.Mutex
	reason  string
}

// Trip immediately blocks all future mutating desktop actions until Reset is called.
func (k *KillSwitch) Trip(reason string) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "manual emergency stop"
	}
	k.mu.Lock()
	k.reason = reason
	k.mu.Unlock()
	k.tripped.Store(true)
}

// Reset clears the emergency stop latch, allowing desktop actions to proceed again.
func (k *KillSwitch) Reset() {
	k.mu.Lock()
	k.reason = ""
	k.mu.Unlock()
	k.tripped.Store(false)
}

// Status reports whether the kill switch is currently tripped and why.
func (k *KillSwitch) Status() (tripped bool, reason string) {
	if !k.tripped.Load() {
		return false, ""
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return true, k.reason
}

// Policy defines mandatory safety boundaries evaluated before every desktop action.
type Policy struct {
	// AllowedApps restricts mouse/keyboard injection to periods when the frontmost
	// application matches at least one entry (case-insensitive name or bundle ID).
	// Empty means unrestricted across apps (still subject to KillSwitch & SecureInput).
	AllowedApps []string
	// RequirePermissions enforces OS Accessibility/ScreenRecording preflight before actions.
	RequirePermissions bool
	// MaxScreenshotEdge caps the longest image edge (pixels) returned by Screenshot (default 1280).
	MaxScreenshotEdge int
	// BeforeActionGate optionally holds mutating input actions (e.g. while user barge-in voice speech is active)
	// and aborts if ctx is cancelled or returns an error.
	BeforeActionGate func(ctx context.Context, action string) error
	// YieldOnPhysicalInput pauses synthetic input when physical human mouse movement or hardware Escape is detected.
	YieldOnPhysicalInput bool
	// PhysicalYieldWindow sets the physical HID detection window (defaults to 350ms when YieldOnPhysicalInput is true).
	PhysicalYieldWindow time.Duration
	// OnPhysicalYield optionally notifies observers (e.g. MOSS Live voice commentary) when yielding to human input.
	OnPhysicalYield func(reason string)
	// OnTakeover optionally notifies UI shells (such as apps/island) of takeover state changes.
	OnTakeover TakeoverObserver
}

func (p Policy) checkFrontmostApp(frontmost string) error {
	if len(p.AllowedApps) == 0 {
		return nil
	}
	cur := strings.ToLower(strings.TrimSpace(frontmost))
	if cur == "" {
		return fmt.Errorf("%w: unable to verify frontmost application (allowed: %s)", ErrAppOutOfScope, strings.Join(p.AllowedApps, ", "))
	}
	for _, raw := range p.AllowedApps {
		want := strings.ToLower(strings.TrimSpace(raw))
		if want == "" {
			continue
		}
		if cur == want || strings.Contains(cur, want) {
			return nil
		}
	}
	return fmt.Errorf("%w: frontmost=%q, allowed=[%s]", ErrAppOutOfScope, frontmost, strings.Join(p.AllowedApps, ", "))
}

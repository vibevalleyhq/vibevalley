package computer

import (
	"fmt"
	"strings"
)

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

package platform

import (
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// GlancePulseKind classifies the most salient transition between two consecutive glances.
type GlancePulseKind string

const (
	PulseNone            GlancePulseKind = "none"
	PulseUrgentArrived   GlancePulseKind = "urgentArrived"
	PulseWorkStarted     GlancePulseKind = "workStarted"
	PulseActivityChanged GlancePulseKind = "activityChanged"
	PulseAllClear        GlancePulseKind = "allClear"
)

// GlancePulse describes the micro-animation trigger emitted by DiffGlance.
type GlancePulse struct {
	Kind     GlancePulseKind
	Tone     string
	Activity protocol.HostIslandActivityKind
}

// DiffGlance mirrors apps/island/Sources/IslandCore/Transitions.swift GlanceDiff.pulse 1:1.
func DiffGlance(previous, next protocol.HostIslandGlance) GlancePulse {
	if reflect.DeepEqual(previous, next) {
		return GlancePulse{Kind: PulseNone}
	}

	prevUrgent := make(map[string]bool, len(previous.Rows))
	for _, r := range previous.Rows {
		if r.NeedsHuman || r.Tone != "working" {
			prevUrgent[r.Issue] = true
		}
	}
	for _, r := range next.Rows {
		if (r.NeedsHuman || r.Tone != "working") && !prevUrgent[r.Issue] {
			tone := "waiting"
			if r.Tone == "stuck" {
				tone = "stuck"
			}
			return GlancePulse{Kind: PulseUrgentArrived, Tone: tone}
		}
	}
	if next.Waiting > previous.Waiting {
		tone := "waiting"
		for _, r := range next.Rows {
			if r.Tone == "stuck" {
				tone = "stuck"
				break
			}
		}
		return GlancePulse{Kind: PulseUrgentArrived, Tone: tone}
	}

	prevActive := previous.Working + previous.Waiting
	nextActive := next.Working + next.Waiting
	if prevActive > 0 && nextActive == 0 && len(next.Rows) == 0 {
		return GlancePulse{Kind: PulseAllClear}
	}

	if (len(previous.Rows) == 0 && len(next.Rows) > 0) || next.Working > previous.Working {
		return GlancePulse{Kind: PulseWorkStarted}
	}

	if len(previous.Rows) > 0 && len(next.Rows) > 0 {
		prevLead := previous.Rows[0]
		nextLead := next.Rows[0]
		if prevLead.Issue != nextLead.Issue ||
			prevLead.ActivityKind != nextLead.ActivityKind ||
			prevLead.ActivityDetail != nextLead.ActivityDetail {
			return GlancePulse{Kind: PulseActivityChanged, Activity: nextLead.ActivityKind}
		}
	}

	return GlancePulse{Kind: PulseNone}
}

// FormatElapsed formats elapsed seconds compactly (e.g. "8s", "4m", "1h12m", "2h").
func FormatElapsed(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	mins := seconds / 60
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins > 0 {
		return fmt.Sprintf("%dh%dm", hours, remMins)
	}
	return fmt.Sprintf("%dh", hours)
}

// AgentMonogram returns the first uppercase alphanumeric rune of an agent's name.
func AgentMonogram(row protocol.HostIslandGlanceRow) string {
	if row.AgentName == nil {
		return ""
	}
	name := strings.TrimSpace(*row.AgentName)
	if name == "" {
		return ""
	}
	var fallback rune
	for _, r := range name {
		if fallback == 0 {
			fallback = r
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return strings.ToUpper(string(r))
		}
	}
	return strings.ToUpper(string(fallback))
}

// NeedsFastTimer returns true when any visible expanded row is under 60 seconds old.
func NeedsFastTimer(g protocol.HostIslandGlance, nowMs int64) bool {
	limit := len(g.Rows)
	if limit > IslandMaxRows {
		limit = IslandMaxRows
	}
	for i := 0; i < limit; i++ {
		since := g.Rows[i].SinceMs
		if since == nil || *since <= 0 {
			continue
		}
		elapsed := (nowMs - *since) / 1000
		if elapsed < 0 {
			elapsed = 0
		}
		if elapsed < 60 {
			return true
		}
	}
	return false
}

// HoverIntentState tracks hover-intent dwell (65ms), exit grace (260ms), drag guard,
// and post-click suppression until pointer exit — matching IslandController in Island.swift.
type HoverIntentState struct {
	Open                       bool
	PointerInside              bool
	SuppressedUntilPointerExit bool

	hoverEnteredAt time.Time
	hoverArmed     bool
	leftAt         time.Time
	closeArmed     bool
}

// UpdatePointer evaluates pointer position against the island hit region at timestamp now.
// When dragging is true (e.g., user dragging a window across the top bezel), passive open is blocked.
func (h *HoverIntentState) UpdatePointer(inside bool, dragging bool, canOpen bool, now time.Time) (changed bool) {
	prevOpen := h.Open

	if dragging {
		// Drag guard: never passively open while a mouse button is dragged across the menu bar.
		h.hoverArmed = false
		if !inside && h.Open && !h.closeArmed {
			h.leftAt = now
			h.closeArmed = true
		}
		h.PointerInside = inside
		return h.Open != prevOpen
	}

	if inside {
		h.PointerInside = true
		h.closeArmed = false
		if h.Open || h.SuppressedUntilPointerExit || !canOpen {
			h.hoverArmed = false
			return h.Open != prevOpen
		}
		if !h.hoverArmed {
			h.hoverArmed = true
			h.hoverEnteredAt = now
			return false
		}
		if now.Sub(h.hoverEnteredAt) >= IslandHoverIntentDelay {
			h.Open = true
			h.hoverArmed = false
		}
		return h.Open != prevOpen
	}

	// Pointer is outside the hit region.
	h.PointerInside = false
	h.SuppressedUntilPointerExit = false
	h.hoverArmed = false
	if h.Open {
		if !h.closeArmed {
			h.closeArmed = true
			h.leftAt = now
			return false
		}
		if now.Sub(h.leftAt) >= IslandCloseGraceDelay {
			h.Open = false
			h.closeArmed = false
		}
	}
	return h.Open != prevOpen
}

// DismissFromAction collapses the island immediately after an explicit click (strip close or
// row selection) and suppresses passive re-open until the cursor exits the hit region.
func (h *HoverIntentState) DismissFromAction() {
	h.Open = false
	h.hoverArmed = false
	h.closeArmed = false
	if h.PointerInside {
		h.SuppressedUntilPointerExit = true
	}
}

// ToggleFromStripTap flips open/closed on an explicit tap on the compact strip.
func (h *HoverIntentState) ToggleFromStripTap(canOpen bool) {
	if h.Open {
		h.DismissFromAction()
		return
	}
	if canOpen {
		h.Open = true
		h.hoverArmed = false
		h.closeArmed = false
		h.SuppressedUntilPointerExit = false
	}
}

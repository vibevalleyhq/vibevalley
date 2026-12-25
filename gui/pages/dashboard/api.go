package dashboard

import (
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Page owns UI state, digest/retro caches, and navigation callbacks for `/dashboard`
// on the MyGo main thread with zero mutexes.
type Page struct {
	rev               *myui.Signal[uint64]
	tabSig            *myui.Signal[string] // "overview" | "retro"
	retroWindowSig    *myui.Signal[protocol.RetroWindow]
	digest            *protocol.MorningDigest
	digestBoardSeq    int64
	digestReloadRev   *myui.Signal[uint64]
	retro             *protocol.IssueRetroReport
	retroWindowLoaded protocol.RetroWindow
	retroBoardSeq     int64
	retroReloadRev    *myui.Signal[uint64]
	triageConfirmed   map[string]bool
	triageDismissed   map[string]bool
	ux                *dashboardUXState
}

// DecisionItem wraps one prioritized attention item for the Overview decision queue.
type DecisionItem struct {
	Item     dashboardAttentionItem
	Category string // "approval" | "failed" | "mention" | "review" | "high_priority"
	Priority int    // higher = pinned earlier
}

// New constructs a Dashboard page defaulted to Overview and a 7-day Retro window.
func New() *Page {
	return newPage()
}

// TimeGreeting returns a time-of-day aware greeting and vector icon key.
func TimeGreeting(s *state.App, now time.Time) (string, string) {
	return timeGreeting(s, now)
}

// ComputeSectionOrder dynamically ranks top-level overview sections based on live work state.
func ComputeSectionOrder(decisions []DecisionItem, working []protocol.SessionView) []string {
	return computeSectionOrder(decisions, working)
}

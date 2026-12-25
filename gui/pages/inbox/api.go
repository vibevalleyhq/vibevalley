package inbox

import myui "github.com/egoist/mygo/ui"

// Page owns local read, archive, and draft triage state scoped to `/inbox`
// on the MyGo main thread with zero mutexes and without mutating Bridge snapshots.
type Page struct {
	localRev *myui.Signal[uint64]
	Filter   *myui.Signal[string] // "all" | "unread" | "mentions"
	readSet  map[string]bool
	ux       *inboxUXState
}

// New constructs an Inbox page defaulted to the "all" filter.
func New() *Page {
	return newPage()
}

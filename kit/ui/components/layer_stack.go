package components

import (
	"slices"
	"sync"

	myui "github.com/egoist/mygo/ui"
)

// LayerKind classifies a dismissible overlay registered in LayerStack.
type LayerKind uint8

const (
	LayerPopover LayerKind = iota
	LayerContextMenu
	LayerModal
	LayerCommandPalette
	LayerSheet
	LayerDrawer
)

// LayerEntry describes one active dismissible overlay layer.
type LayerEntry struct {
	ID             string
	Kind           LayerKind
	CloseOnEscape  bool
	CloseOnOutside bool
	TrapFocus      bool
	Bounds         myui.Rect // optional interactive surface bounds for outside-click hit testing
	OnDismiss      func()
}

// LayerStack is the single dismissible overlay stack for a window.
// Invariant: Escape and outside clicks are consumed exclusively by the topmost layer
// so each action closes at most one layer.
type LayerStack struct {
	mu      sync.Mutex
	entries []LayerEntry
}

// NewLayerStack creates an empty LayerStack.
func NewLayerStack() *LayerStack {
	return &LayerStack{}
}

// Push registers (or brings to front if ID already exists) a dismissible layer.
func (s *LayerStack) Push(entry LayerEntry) {
	if entry.ID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == entry.ID {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			break
		}
	}
	s.entries = append(s.entries, entry)
}

// UpdateBounds updates the recorded surface bounds for an active layer without changing z-order.
func (s *LayerStack) UpdateBounds(id string, bounds myui.Rect) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			s.entries[i].Bounds = bounds
			return
		}
	}
}

// Remove removes a layer by ID without invoking its OnDismiss callback.
func (s *LayerStack) Remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			return true
		}
	}
	return false
}

// Contains reports whether a layer with id is currently active.
func (s *LayerStack) Contains(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			return true
		}
	}
	return false
}

// Len returns the number of active layers.
func (s *LayerStack) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// Top returns the topmost layer entry, if any.
func (s *LayerStack) Top() (LayerEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) == 0 {
		return LayerEntry{}, false
	}
	return s.entries[len(s.entries)-1], true
}

// IsTop reports whether id is currently the topmost active layer.
func (s *LayerStack) IsTop(id string) bool {
	top, ok := s.Top()
	return ok && top.ID == id
}

// ZIndexFor returns the deterministic z-index for layer id (base 1000 + stack depth*10).
func (s *LayerStack) ZIndexFor(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			return 1000 + i*10
		}
	}
	return 1000
}

// DismissTop pops and invokes OnDismiss for the topmost layer only.
func (s *LayerStack) DismissTop() bool {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return false
	}
	top := s.entries[len(s.entries)-1]
	s.entries = s.entries[:len(s.entries)-1]
	s.mu.Unlock()

	if top.OnDismiss != nil {
		top.OnDismiss()
	}
	return true
}

// DismissByID removes a specific layer and invokes its OnDismiss callback.
func (s *LayerStack) DismissByID(id string) bool {
	s.mu.Lock()
	var found *LayerEntry
	for i := range s.entries {
		if s.entries[i].ID == id {
			e := s.entries[i]
			found = &e
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			break
		}
	}
	s.mu.Unlock()

	if found == nil {
		return false
	}
	if found.OnDismiss != nil {
		found.OnDismiss()
	}
	return true
}

// DismissAll pops all layers from top to bottom, invoking each OnDismiss callback.
func (s *LayerStack) DismissAll() {
	s.mu.Lock()
	old := s.entries
	s.entries = nil
	s.mu.Unlock()

	for _, o := range slices.Backward(old) {
		if o.OnDismiss != nil {
			o.OnDismiss()
		}
	}
}

// HandleEscape lets the topmost layer consume an Escape key press (closing at most one layer).
// Returns true if the event was consumed.
func (s *LayerStack) HandleEscape() bool {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return false
	}
	top := s.entries[len(s.entries)-1]
	if !top.CloseOnEscape {
		s.mu.Unlock()
		return top.TrapFocus
	}
	s.entries = s.entries[:len(s.entries)-1]
	s.mu.Unlock()

	if top.OnDismiss != nil {
		top.OnDismiss()
	}
	return true
}

// HandleOutsideClick lets the topmost layer handle a click at (x, y) in window DIPs.
// If the click lies outside top.Bounds and CloseOnOutside is set, it dismisses only the top layer
// and returns true (consumed).
func (s *LayerStack) HandleOutsideClick(x, y float32) bool {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return false
	}
	top := s.entries[len(s.entries)-1]
	if top.Bounds.W > 0 && top.Bounds.H > 0 && top.Bounds.Contains(myui.Point{X: x, Y: y}) {
		s.mu.Unlock()
		return false
	}
	if !top.CloseOnOutside {
		s.mu.Unlock()
		return top.TrapFocus
	}
	s.entries = s.entries[:len(s.entries)-1]
	s.mu.Unlock()

	if top.OnDismiss != nil {
		top.OnDismiss()
	}
	return true
}

package blockeditor

import (
	"sync"

	myui "github.com/egoist/mygo/ui"
)

// ReadBlockHitTarget stores a mounted read-state block box for click-to-edit hit-testing
// inside a Selectable blockeditor-tree container (without setting flagClickable on the box).
type ReadBlockHitTarget struct {
	BlockID      string
	Text         string
	Box          myui.Element
	OnStartEdit  func(blockID, initialText string)
	OnShiftClick func(blockID string)
}

// ReadBlockHitRegistry holds mounted read-state block boxes for one blockeditor-tree.
type ReadBlockHitRegistry struct {
	mu      sync.Mutex
	targets map[string]ReadBlockHitTarget
}

// NewReadBlockHitRegistry constructs an empty hit-test registry for a blockeditor-tree.
func NewReadBlockHitRegistry() *ReadBlockHitRegistry {
	return &ReadBlockHitRegistry{targets: make(map[string]ReadBlockHitTarget, 32)}
}

// Register records a mounted read-state block box.
func (r *ReadBlockHitRegistry) Register(t ReadBlockHitTarget) {
	if r == nil || t.BlockID == "" {
		return
	}
	r.mu.Lock()
	if r.targets == nil {
		r.targets = make(map[string]ReadBlockHitTarget, 32)
	}
	r.targets[t.BlockID] = t
	r.mu.Unlock()
}

// HitTest locates the read-state block box containing window point (wx, wy).
func (r *ReadBlockHitRegistry) HitTest(wx, wy float32) (ReadBlockHitTarget, bool) {
	if r == nil {
		return ReadBlockHitTarget{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var best ReadBlockHitTarget
	var bestArea float32
	found := false
	for _, t := range r.targets {
		b := t.Box.LayoutBounds()
		if b.W <= 0 || b.H <= 0 {
			continue
		}
		if wx >= b.X && wx <= b.X+b.W && wy >= b.Y && wy <= b.Y+b.H {
			area := b.W * b.H
			if !found || area < bestArea {
				best = t
				bestArea = area
				found = true
			}
		}
	}
	return best, found
}

// AttachSelectableTree enables cross-block text selection on root while routing
// clean non-drag single clicks on read-state blocks to their edit handler.
func AttachSelectableTree(root myui.Element, reg *ReadBlockHitRegistry, readOnly bool) myui.Element {
	root = root.Selectable()
	if readOnly || reg == nil {
		return root
	}
	var pressed bool
	var dragging bool
	var pressX, pressY float32
	return root.OnPointer(func(ev myui.PointerEvent) {
		switch ev.Kind {
		case myui.PointerPress:
			if ev.Button == 0 && ev.Mods&myui.Shift != 0 {
				pressed = false
				dragging = true
				if hit, ok := reg.HitTest(ev.Window.X, ev.Window.Y); ok && hit.OnShiftClick != nil {
					hit.OnShiftClick(hit.BlockID)
				}
				return
			}
			if ev.Button == 0 && ev.Clicks <= 1 {
				pressed = true
				dragging = false
				pressX, pressY = ev.X, ev.Y
			} else {
				pressed = false
				dragging = true
			}
		case myui.PointerMove:
			if pressed && !dragging {
				dx, dy := ev.X-pressX, ev.Y-pressY
				if dx < 0 {
					dx = -dx
				}
				if dy < 0 {
					dy = -dy
				}
				if dx > 4 || dy > 4 {
					dragging = true
				}
			}
		case myui.PointerRelease:
			wasClick := pressed && !dragging && ev.Button == 0
			pressed = false
			dragging = false
			if !wasClick {
				return
			}
			if hit, ok := reg.HitTest(ev.Window.X, ev.Window.Y); ok && hit.OnStartEdit != nil {
				if h := hit.Box.LayoutBounds().H; h > 0 {
					recordBlockReadHeight(hit.BlockID, h)
				}
				hit.OnStartEdit(hit.BlockID, hit.Text)
			}
		case myui.PointerCancel:
			pressed = false
			dragging = false
		}
	})
}

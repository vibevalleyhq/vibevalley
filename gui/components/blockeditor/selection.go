package blockeditor

import (
	"math"
	"sync"
	"unicode/utf8"

	myui "github.com/egoist/mygo/ui"
)

// BlockBoundsRegistry tracks mounted block frame elements by logical block ID so
// outline rails, TOC blocks, comment cards, and block-anchored slash/wikilink menus
// can locate exact laid-out coordinates without DOM polling.
type BlockBoundsRegistry struct {
	mu       sync.Mutex
	elements map[string]myui.Element
}

// NewBlockBoundsRegistry constructs an empty BlockBoundsRegistry.
func NewBlockBoundsRegistry() *BlockBoundsRegistry {
	return &BlockBoundsRegistry{elements: make(map[string]myui.Element, 32)}
}

// Register records a block frame element for blockID.
func (r *BlockBoundsRegistry) Register(blockID string, el myui.Element) {
	if r == nil || blockID == "" || !el.Valid() {
		return
	}
	r.mu.Lock()
	if r.elements == nil {
		r.elements = make(map[string]myui.Element, 32)
	}
	r.elements[blockID] = el
	r.mu.Unlock()
}

// Bounds returns the current laid-out Rect for blockID in window coordinates.
func (r *BlockBoundsRegistry) Bounds(blockID string) (myui.Rect, bool) {
	if r == nil || blockID == "" {
		return myui.Rect{}, false
	}
	r.mu.Lock()
	el, ok := r.elements[blockID]
	r.mu.Unlock()
	if !ok || !el.Valid() {
		return myui.Rect{}, false
	}
	b := el.LayoutBounds()
	if b.W <= 0 && b.H <= 0 {
		return myui.Rect{}, false
	}
	return b, true
}

// ReadBlockHitTarget stores a mounted read-state block box for click-to-edit hit-testing
// inside a Selectable blockeditor-tree container (without setting flagClickable on the box).
type ReadBlockHitTarget struct {
	BlockID       string
	Text          string
	FontSize      float32
	LineHeight    float32
	Box           myui.Element
	OnStartEdit   func(blockID, initialText string)
	OnStartEditAt func(blockID, initialText string, caretOffset int)
	OnShiftClick  func(blockID string)
}

// EstimateClickedCaretOffset computes a proportional Unicode rune caret offset from a
// pointer click (wx, wy) inside a read-state block's LayoutBounds.
func EstimateClickedCaretOffset(text string, b myui.Rect, fontSize, lineHeight, wx, wy float32) int {
	totalRunes := utf8.RuneCountInString(text)
	if totalRunes == 0 || b.W <= 0 || b.H <= 0 {
		return 0
	}
	if fontSize <= 0 {
		fontSize = 14.5
	}
	if lineHeight <= 0 {
		lineHeight = inlineBodyLineHeight
	}
	lineHPx := max(float32(16), fontSize*lineHeight)
	visualLines := max(1, int(math.Round(float64(b.H/lineHPx))))
	lineIdx := max(0, int(math.Floor(float64((wy-b.Y)/lineHPx))))
	if lineIdx >= visualLines {
		return totalRunes
	}
	relX := min(max((wx-b.X)/b.W, 0), 1)
	frac := (float32(lineIdx) + relX) / float32(visualLines)
	est := int(math.Round(float64(frac * float32(totalRunes))))
	return min(max(est, 0), totalRunes)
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
			if hit, ok := reg.HitTest(ev.Window.X, ev.Window.Y); ok && (hit.OnStartEditAt != nil || hit.OnStartEdit != nil) {
				b := hit.Box.LayoutBounds()
				if b.H > 0 {
					recordBlockReadHeight(hit.BlockID, b.H)
				}
				caret := EstimateClickedCaretOffset(hit.Text, b, hit.FontSize, hit.LineHeight, ev.Window.X, ev.Window.Y)
				if hit.OnStartEditAt != nil {
					hit.OnStartEditAt(hit.BlockID, hit.Text, caret)
				} else if hit.OnStartEdit != nil {
					hit.OnStartEdit(hit.BlockID, hit.Text)
				}
			}
		case myui.PointerCancel:
			pressed = false
			dragging = false
		}
	})
}

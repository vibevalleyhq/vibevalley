package design

import myui "github.com/egoist/mygo/ui"

// OnKeyOutsideText attaches a key handler to el that fires fn only when mods+key
// match AND keyboard focus is NOT currently in a text-editing element.
// Unlike Element.OnShortcut (which unconditionally returns true and causes macOS
// Cocoa to drop printable characters like '/' and '?'), this returns false while
// editing text so normal typing and IME composition are never swallowed.
func OnKeyOutsideText(el myui.Element, mods myui.Modifiers, key myui.Key, fn func()) myui.Element {
	return OnKeyOutsideTextIf(el, mods, key, nil, fn)
}

// OnKeyOutsideTextIf behaves like OnKeyOutsideText with an optional extraSkip
// predicate (for example, a component's own IsInputFocused signal).
func OnKeyOutsideTextIf(el myui.Element, mods myui.Modifiers, key myui.Key, extraSkip func() bool, fn func()) myui.Element {
	return el.OnKey(func(k myui.KeyEvent) bool {
		if k.Mods != mods || k.Key != key {
			return false
		}
		if c := myui.Current(); c != nil && c.FocusTakesText() {
			return false
		}
		if extraSkip != nil && extraSkip() {
			return false
		}
		if fn != nil {
			fn()
			return true
		}
		return false
	})
}

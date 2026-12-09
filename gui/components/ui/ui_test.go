package ui_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
)

func TestOnKeyOutsideTextNeverSwallowsTypingKeys(t *testing.T) {
	inputSig := myui.NewSignal("")
	areaSig := myui.NewSignal("")
	slashBubbled := false
	questionBubbled := false
	slashHits := 0
	questionHits := 0

	tester := myui.NewTester(func() {
		myui.Box().
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
			OnKey(func(k myui.KeyEvent) bool {
				if k.Mods == 0 && k.Key == myui.KeySlash {
					slashBubbled = true
				}
				if k.Mods == myui.Shift && k.Key == myui.KeySlash {
					questionBubbled = true
				}
				return false
			}).
			Children(func() {
				col := myui.Column().Style(style.Gap(8))
				guiui.OnKeyOutsideText(col, 0, myui.KeySlash, func() { slashHits++ })
				guiui.OnKeyOutsideText(col, myui.Shift, myui.KeySlash, func() { questionHits++ })
				col.Children(func() {
					myui.TextInput(inputSig).Label("ui-test-input")
					myui.TextAreaBase(areaSig).Label("ui-test-area")
					myui.ButtonBase().Label("ui-test-btn").Children(func() {
						myui.Text("Button")
					})
				})
			})
	}, 600, 400)
	defer tester.Close()
	tester.Frame()

	// Focused on TextInput: neither '/' nor '?' is swallowed.
	if err := tester.Click("ui-test-input"); err != nil {
		t.Fatalf("click ui-test-input: %v", err)
	}
	tester.Key(0, myui.KeySlash)
	tester.Key(myui.Shift, myui.KeySlash)
	if !slashBubbled || !questionBubbled {
		t.Fatalf("expected '/' and '?' to bubble unhandled in TextInput (slash=%v q=%v)", slashBubbled, questionBubbled)
	}
	if slashHits != 0 || questionHits != 0 {
		t.Fatalf("expected 0 shortcut hits in TextInput, got slash=%d q=%d", slashHits, questionHits)
	}

	// Focused on TextAreaBase: neither '/' nor '?' is swallowed.
	slashBubbled, questionBubbled = false, false
	if err := tester.Click("ui-test-area"); err != nil {
		t.Fatalf("click ui-test-area: %v", err)
	}
	tester.Key(0, myui.KeySlash)
	tester.Key(myui.Shift, myui.KeySlash)
	if !slashBubbled || !questionBubbled {
		t.Fatalf("expected '/' and '?' to bubble unhandled in TextAreaBase (slash=%v q=%v)", slashBubbled, questionBubbled)
	}

	// Focused on non-text ButtonBase: both shortcuts fire and consume the key.
	slashBubbled, questionBubbled = false, false
	if err := tester.Focus("ui-test-btn"); err != nil {
		t.Fatalf("focus ui-test-btn: %v", err)
	}
	tester.Key(0, myui.KeySlash)
	tester.Key(myui.Shift, myui.KeySlash)
	if slashHits != 1 || questionHits != 1 {
		t.Fatalf("expected 1 hit each outside text, got slash=%d q=%d", slashHits, questionHits)
	}
	if slashBubbled || questionBubbled {
		t.Fatalf("expected shortcuts consumed outside text (slashBubbled=%v qBubbled=%v)", slashBubbled, questionBubbled)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

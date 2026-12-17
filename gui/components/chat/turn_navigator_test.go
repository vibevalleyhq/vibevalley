package chat

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestTurnNavWaveBellCurveAndBidirectionalSync(t *testing.T) {
	w := newTurnNavWaveState(6)
	t0 := time.Unix(1000, 0)

	// Hovering rail tick 3 seeds center at 3 and marks active[3] true.
	w.setRailHover(3, true)
	if !w.active[3].Peek() {
		t.Fatalf("expected active[3] true after rail hover")
	}
	if w.targetIdx() != 3 {
		t.Fatalf("targetIdx = %d, want 3", w.targetIdx())
	}

	// Step several frames to build wave energy smoothly.
	for step := 1; step <= 20; step++ {
		w.step(t0.Add(time.Duration(step)*16*time.Millisecond), false)
	}
	peak := w.waveAt(3)
	n1 := w.waveAt(2)
	n2 := w.waveAt(1)
	far := w.waveAt(0)
	if !(peak > n1 && n1 > n2 && n2 > far && peak > 0.95 && n1 > 0.55) {
		t.Fatalf("expected smooth Gaussian wave falloff, got peak=%.3f n1=%.3f n2=%.3f far=%.3f", peak, n1, n2, far)
	}

	// Hovering TOC row 1 moves active highlight cleanly from 3 -> 1 and glides center toward 1.
	w.setRailHover(3, false)
	w.setTocHover(1, true)
	if w.active[3].Peek() || !w.active[1].Peek() {
		t.Fatalf("expected active highlight to switch 3 -> 1, got active[3]=%v active[1]=%v", w.active[3].Peek(), w.active[1].Peek())
	}
	prevCenter := w.center
	w.step(t0.Add(21*16*time.Millisecond), false)
	if !(w.center < prevCenter && w.center > 1.0) {
		t.Fatalf("expected continuous glide toward index 1, prev=%.3f cur=%.3f", prevCenter, w.center)
	}

	// Reduced motion snaps immediately and settles.
	more := w.step(t0.Add(22*16*time.Millisecond), true)
	if more || w.center != 1.0 || w.energy != 1.0 {
		t.Fatalf("expected reduced-motion snap to (1,1), got more=%v center=%.3f energy=%.3f", more, w.center, w.energy)
	}
}

func TestTurnNavigatorRendersAndSelectsTurn(t *testing.T) {
	turns := []TurnAnchor{
		{Index: 1, EntryIndex: 0, Preview: "First prompt"},
		{Index: 2, EntryIndex: 3, Preview: "Second prompt"},
		{Index: 3, EntryIndex: 6, Preview: "Third prompt"},
	}
	var picked int
	tester := myui.NewTester(func() {
		myui.Box().Style(style.Width(420), style.Height(320)).Children(func() {
			TurnNavigator(design.LightPalette, turns, 9, false, func(a TurnAnchor, _ float32) {
				picked = a.Index
			})
		})
	}, 420, 320)
	defer tester.Close()
	if err := tester.Click("chat-turn-nav-2"); err != nil {
		t.Fatalf("click chat-turn-nav-2: %v", err)
	}
	if picked != 2 {
		t.Fatalf("picked turn = %d, want 2", picked)
	}
}

func TestEaseCubicBezierStandardCurve(t *testing.T) {
	if got := easeCubicBezier(0, 0.4, 0, 0.2, 1); got != 0 {
		t.Fatalf("ease(0) = %v, want 0", got)
	}
	if got := easeCubicBezier(1, 0.4, 0, 0.2, 1); got != 1 {
		t.Fatalf("ease(1) = %v, want 1", got)
	}
	prev := 0.0
	for i := 1; i <= 10; i++ {
		cur := easeCubicBezier(float64(i)/10.0, 0.4, 0, 0.2, 1)
		if cur < prev {
			t.Fatalf("easeCubicBezier not monotonic at %.1f: %v < %v", float64(i)/10.0, cur, prev)
		}
		prev = cur
	}
	// Standard ease-in-out (0.4, 0, 0.2, 1) decelerates strongly in the second half: y(0.5) > 0.5.
	if mid := easeCubicBezier(0.5, 0.4, 0, 0.2, 1); mid <= 0.65 || mid >= 0.90 {
		t.Fatalf("ease(0.5) = %.3f, expected smooth fast-out deceleration in (0.65, 0.90)", mid)
	}
}

// Package testkit provides MyGo UI testing hygiene guards, render budget assertions,
// and a typed pure-Go client for MyGo's plugins/automation Unix socket protocol.
package testkit

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
)

// HygieneOptions controls which MyGo signal and frame hygiene checks AssertHygiene enforces.
// The zero value enforces all signal hygiene checks (Untracked, StaticEffects, OwnedWrites,
// StoreWrites, DisposedMemos).
type HygieneOptions struct {
	AllowUntracked     bool
	AllowStaticEffects bool
	AllowOwnedWrites   bool
	AllowStoreWrites   bool
	AllowDisposedMemos bool
	RequireSettled     bool
}

// NewTester creates a myui.Tester and registers t.Cleanup to run AssertHygiene and close
// the tester automatically, preventing retained signal-graph leaks across tests.
func NewTester(t testing.TB, view func(), w, h float32, opts ...HygieneOptions) *myui.Tester {
	t.Helper()
	tt := myui.NewTester(view, w, h)
	registerTesterCleanup(t, tt, opts...)
	return tt
}

// NewTesterWith creates a myui.Tester with explicit TesterOptions and registers automatic
// hygiene checks and Close cleanup.
func NewTesterWith(t testing.TB, view func(), w, h float32, topts myui.TesterOptions, opts ...HygieneOptions) *myui.Tester {
	t.Helper()
	tt := myui.NewTesterWith(view, w, h, topts)
	registerTesterCleanup(t, tt, opts...)
	return tt
}

func registerTesterCleanup(t testing.TB, tt *myui.Tester, opts ...HygieneOptions) {
	t.Cleanup(func() {
		defer tt.Close()
		if t.Failed() {
			return
		}
		AssertHygiene(t, tt, opts...)
	})
}

func resolveHygieneOptions(opts []HygieneOptions) HygieneOptions {
	if len(opts) == 0 {
		return HygieneOptions{}
	}
	return opts[0]
}

// AssertHygiene verifies MyGo signal hygiene invariants on tt.
func AssertHygiene(t testing.TB, tt *myui.Tester, opts ...HygieneOptions) {
	t.Helper()
	cfg := resolveHygieneOptions(opts)
	if !cfg.AllowUntracked {
		if got := tt.Untracked(); len(got) > 0 {
			t.Errorf("mygo hygiene: untracked signal reads: %v", got)
		}
	}
	if !cfg.AllowStaticEffects {
		if got := tt.StaticEffects(); len(got) > 0 {
			t.Errorf("mygo hygiene: static effects/watches reading no signal: %v", got)
		}
	}
	if !cfg.AllowOwnedWrites {
		if got := tt.OwnedWrites(); len(got) > 0 {
			t.Errorf("mygo hygiene: signal writes inside view/effect/memo/binding: %v", got)
		}
	}
	if !cfg.AllowStoreWrites {
		if got := tt.StoreWrites(); len(got) > 0 {
			t.Errorf("mygo hygiene: store mutated outside Update: %v", got)
		}
	}
	if !cfg.AllowDisposedMemos {
		if got := tt.DisposedMemos(); len(got) > 0 {
			t.Errorf("mygo hygiene: disposed memos read after unmount: %v", got)
		}
	}
	if cfg.RequireSettled {
		AssertSettled(t, tt)
	}
}

// AssertSettled verifies that no animations are running and no extra frame was requested.
func AssertSettled(t testing.TB, tt *myui.Tester) {
	t.Helper()
	if tt.Animating() || tt.FrameRequested() {
		t.Errorf("mygo hygiene: view not settled (animating=%v frameRequested=%v)", tt.Animating(), tt.FrameRequested())
	}
}

// AssertNoRemakes runs action followed by tt.Frame() and fails if any Dynamic/DynamicOn
// boundary tore down and remade its subtree.
func AssertNoRemakes(t testing.TB, tt *myui.Tester, action func()) {
	t.Helper()
	before := len(tt.Remakes())
	action()
	tt.Frame()
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() {
			t.Errorf("mygo hygiene: unexpected remake at %s (made=%d cause=%v)", r.At, r.Made, r.Cause)
		}
	}
}

// AssertFrameBudget runs action followed by tt.Frame() and fails if the Stats delta
// exceeds maxMade or maxPainted (pass a negative limit to skip that dimension).
func AssertFrameBudget(t testing.TB, tt *myui.Tester, maxMade, maxPainted int, action func()) {
	t.Helper()
	before := tt.Stats()
	action()
	tt.Frame()
	after := tt.Stats()
	if maxMade >= 0 && after.Made-before.Made > maxMade {
		t.Errorf("mygo budget: made %d nodes, want <= %d", after.Made-before.Made, maxMade)
	}
	if maxPainted >= 0 && after.Painted-before.Painted > maxPainted {
		t.Errorf("mygo budget: painted %d nodes, want <= %d", after.Painted-before.Painted, maxPainted)
	}
}

// AssertVisibleBounds verifies that each named element exists, has positive size,
// and lies within the window viewport [0, winW] x [0, winH].
func AssertVisibleBounds(t testing.TB, tt *myui.Tester, winW, winH float32, labels ...string) {
	t.Helper()
	for _, label := range labels {
		rect, ok := tt.Find(label)
		if !ok {
			t.Errorf("mygo bounds: element %q not found", label)
			continue
		}
		if rect.W <= 0 || rect.H <= 0 {
			t.Errorf("mygo bounds: element %q has non-positive size %+v", label, rect)
			continue
		}
		if rect.X < -1 || rect.Y < -1 || rect.X+rect.W > winW+1 || rect.Y+rect.H > winH+1 {
			t.Errorf("mygo bounds: element %q rect %+v exceeds viewport %.0fx%.0f", label, rect, winW, winH)
		}
	}
}

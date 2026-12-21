package desktop

import (
	"math"
	"testing"

	"pgregory.net/rapid"
	"vibevalley.dev/vibevalley/gui/testkit"
)

type shellLayoutMachine struct {
	prefsDir string
	sh       *Shell
	winW     float32
	winH     float32
	restarts int
}

func (m *shellLayoutMachine) init(prefsDir string) {
	m.prefsDir = prefsDir
	m.winW = 1280
	m.winH = 820
	m.sh = NewShellWithOptions(nil, nil, false, Options{PrefsDir: m.prefsDir})
	m.sh.OpeningVisible = false
}

func (m *shellLayoutMachine) cleanup() {
	if m.sh != nil {
		m.sh.Close()
		m.sh = nil
	}
}

func (m *shellLayoutMachine) SetSidebarOpen(t *rapid.T) {
	open := rapid.Bool().Draw(t, "open")
	m.sh.SetSidebarOpen(open)
	if m.sh.SidebarOpen() != open || m.sh.SidebarSig.Peek() != open {
		t.Fatalf("SetSidebarOpen(%v): open=%v sig=%v", open, m.sh.SidebarOpen(), m.sh.SidebarSig.Peek())
	}
}

func (m *shellLayoutMachine) SetSplitPaneOpen(t *rapid.T) {
	open := rapid.Bool().Draw(t, "splitOpen")
	m.sh.SetSplitPaneOpen(open)
	if m.sh.SplitPaneOpen() != open || m.sh.SplitSig.Peek() != open {
		t.Fatalf("SetSplitPaneOpen(%v): open=%v sig=%v", open, m.sh.SplitPaneOpen(), m.sh.SplitSig.Peek())
	}
}

func (m *shellLayoutMachine) SetSplitRatio(t *rapid.T) {
	ratio := float32(rapid.Float64Range(-0.5, 1.5).Draw(t, "ratio"))
	m.sh.SetSplitRatio(ratio)
}

func (m *shellLayoutMachine) ResizeWindow(t *rapid.T) {
	m.winW = float32(rapid.IntRange(640, 2560).Draw(t, "winW"))
	m.winH = float32(rapid.IntRange(480, 1440).Draw(t, "winH"))
}

func (m *shellLayoutMachine) Restart(t *rapid.T) {
	wantSplit := m.sh.SplitPaneOpen()
	m.sh.Close()
	m.sh = NewShellWithOptions(nil, nil, false, Options{PrefsDir: m.prefsDir})
	m.sh.OpeningVisible = false
	m.restarts++
	if !m.sh.SidebarOpen() || !m.sh.SidebarSig.Peek() {
		t.Fatalf("restart #%d failed invariant: SidebarOpen=%v sig=%v, want true", m.restarts, m.sh.SidebarOpen(), m.sh.SidebarSig.Peek())
	}
	if m.sh.SplitPaneOpen() != wantSplit {
		t.Fatalf("restart #%d lost SplitPaneOpen: got %v, want %v", m.restarts, m.sh.SplitPaneOpen(), wantSplit)
	}
}

func (m *shellLayoutMachine) Check(t *rapid.T) {
	w := splitPaneWidthForWindow(m.winW, m.sh.SplitRatio(), m.sh.SidebarOpen())
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w < 240 {
		t.Fatalf("invalid splitPaneWidthForWindow(%v, %v, %v) = %v", m.winW, m.sh.SplitRatio(), m.sh.SidebarOpen(), w)
	}
	if m.winW >= 1200 {
		railW := float32(0)
		if m.sh.SidebarOpen() {
			railW = ResponsiveLayoutForWidth(m.winW).RailWidth
		}
		maxW := (m.winW-railW)*0.65 + 0.5
		if w > maxW {
			t.Fatalf("splitPaneWidthForWindow(%v, %v, %v) = %v exceeds 65%% cap %v", m.winW, m.sh.SplitRatio(), m.sh.SidebarOpen(), w, maxW)
		}
	}
}

func TestShellLayoutStateMachineRapidInvariants(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		m := &shellLayoutMachine{}
		m.init(t.TempDir())
		defer m.cleanup()
		rt.Repeat(rapid.StateMachineActions(m))

		// Render the final state in a real MyGo tester to verify UI invariants:
		// either nav-rail is visible or nav-rail-reopen is visible and clickable.
		tt := testkit.NewTester(t, m.sh.View, m.winW, m.winH)
		defer tt.Close()
		tt.Frame()
		if m.sh.SidebarOpen() {
			testkit.AssertVisibleBounds(t, tt, m.winW, m.winH, "nav-rail")
		} else {
			testkit.AssertVisibleBounds(t, tt, m.winW, m.winH, "nav-rail-reopen")
		}
		testkit.AssertHygiene(t, tt)
	})
}

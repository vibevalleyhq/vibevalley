package term

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/pty"
	"vibevalley.dev/vibevalley/kit/pty/hooks"
	"vibevalley.dev/vibevalley/kit/termvt"
)

func testTheme() Theme {
	var ansiColors [16]Rgb
	for i := range 16 {
		ansiColors[i] = Rgb{R: uint8(i + 1), G: 100, B: 100}
	}
	return Theme{
		Foreground: Rgb{R: 200, G: 200, B: 200},
		Background: Rgb{R: 10, G: 10, B: 10},
		Cursor:     Rgb{R: 255, G: 255, B: 255},
		Selection:  Rgb{R: 50, G: 80, B: 120},
		Ansi:       ansiColors,
	}
}

func makeSize(cols, rows uint16) TermSize {
	return TermSize{Cols: cols, Rows: rows, CellWidthPx: 8, CellHeightPx: 16}
}

func rowText(snap *Snapshot, row int) string {
	if snap == nil || row < 0 || row >= len(snap.Rows) {
		return ""
	}
	var b strings.Builder
	col := uint16(0)
	for _, run := range snap.Rows[row].Runs {
		for col < run.StartCol {
			b.WriteByte(' ')
			col++
		}
		b.WriteString(run.Text)
		col += run.Cols
	}
	return b.String()
}

func screenText(snap *Snapshot) string {
	if snap == nil {
		return ""
	}
	lines := make([]string, len(snap.Rows))
	for i := range snap.Rows {
		lines[i] = rowText(snap, i)
	}
	return strings.Join(lines, "\n")
}

type harness struct {
	t       *testing.T
	session *Session
	events  chan TermEvent
}

func spawnSh(t *testing.T, script string, sz TermSize) *harness {
	t.Helper()
	return spawnOpts(t, SpawnOptions{
		Cwd:             os.TempDir(),
		Program:         "/bin/sh",
		Args:            []string{"-c", script},
		Env:             []EnvVar{{Key: "PS1", Value: "$ "}, {Key: "ENV", Value: ""}},
		Size:            sz,
		ScrollbackLines: 5000,
		Theme:           testTheme(),
	}, ResolvedTerminalHooks{}, "")
}

func spawnOpts(t *testing.T, opts SpawnOptions, resolved ResolvedTerminalHooks, history string) *harness {
	t.Helper()
	ch := make(chan TermEvent, 2048)
	sess, err := SpawnWithHistoryAndHooks(opts, history, resolved, func(ev TermEvent) {
		select {
		case ch <- ev:
		default:
		}
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	t.Cleanup(func() {
		sess.ShutdownAndWait(3 * time.Second)
	})
	return &harness{t: t, session: sess, events: ch}
}

func (h *harness) waitFor(what string, pred func(*Snapshot) bool) *Snapshot {
	h.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		snap := h.session.Snapshot()
		if pred(snap) {
			return snap
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s; screen:\n%s", what, screenText(snap))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *harness) waitText(needle string) *Snapshot {
	h.t.Helper()
	return h.waitFor(needle, func(s *Snapshot) bool {
		return strings.Contains(screenText(s), needle)
	})
}

func (h *harness) waitExit() *int {
	h.t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case ev := <-h.events:
			if ev.Kind == termvt.EventExited {
				return ev.ExitCode
			}
		case <-deadline:
			h.t.Fatalf("timed out waiting for exit; screen:\n%s", screenText(h.session.Snapshot()))
		}
	}
}

func TestHeadlessRunnerFeedAndSnapshot(t *testing.T) {
	opts := SpawnOptions{
		Size:            makeSize(40, 6),
		ScrollbackLines: 100,
		Theme:           testTheme(),
	}
	shared := newSharedState(opts.Size, nil, 0, false)
	var events []TermEvent
	r := NewRunner(opts, nil, shared, func(ev TermEvent) {
		events = append(events, ev)
	})
	r.feed([]byte("\x1b]2;Headless\x07\x1b]7;file://localhost/tmp/work\x07hello\r\nworld"))
	r.publish()

	snap := shared.snapshot.Load()
	if snap.Title != "Headless" || !snap.HasTitle {
		t.Fatalf("unexpected title: %q (%v)", snap.Title, snap.HasTitle)
	}
	if rowText(snap, 0) != "hello" || rowText(snap, 1) != "world" {
		t.Fatalf("unexpected screen:\n%s", screenText(snap))
	}
	shared.cwdMu.RLock()
	cwd := shared.cwd
	shared.cwdMu.RUnlock()
	if cwd != "/tmp/work" {
		t.Fatalf("unexpected cwd: %q", cwd)
	}
	if len(events) == 0 {
		t.Fatal("expected emitted events")
	}
}

func TestLivePTYEchoResizeScrollbackSelectionAndEvents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix PTY integration test")
	}

	// 1. Plain text, exit code, and Subscribe
	h := spawnSh(t, "printf 'hello\\nab'; exit 7", makeSize(40, 10))
	subExit := make(chan *int, 1)
	unsub := h.session.Subscribe(func(ev TermEvent) {
		if ev.Kind == termvt.EventExited {
			subExit <- ev.ExitCode
		}
	})
	defer unsub()

	code := h.waitExit()
	if code == nil || *code != 7 {
		t.Fatalf("expected exit code 7, got %v", code)
	}
	select {
	case sc := <-subExit:
		if sc == nil || *sc != 7 {
			t.Fatalf("subscriber exit code = %v, want 7", sc)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not receive exit event")
	}
	s := h.session.Snapshot()
	if rowText(s, 0) != "hello" || rowText(s, 1) != "ab" || s.Cursor.Row != 1 || s.Cursor.Col != 2 || h.session.IsAlive() {
		t.Fatalf("unexpected snapshot: row0=%q row1=%q cursor=%+v alive=%v", rowText(s, 0), rowText(s, 1), s.Cursor, h.session.IsAlive())
	}

	// 2. Resize reflow & SIGWINCH delivery
	h2 := spawnSh(t, "printf 'abcdefghijklmnopqrstuvwxyz0123'; read x; stty size", makeSize(40, 10))
	h2.waitText("0123")
	h2.session.Resize(makeSize(20, 8))
	s2 := h2.waitFor("reflow", func(s *Snapshot) bool { return s.Size.Cols == 20 && len(s.Rows) == 8 })
	if rowText(s2, 0) != "abcdefghijklmnopqrst" || !s2.Rows[0].Wrapped || rowText(s2, 1) != "uvwxyz0123" {
		t.Fatalf("reflow mismatch:\n%s", screenText(s2))
	}
	h2.session.SendText("\n")
	h2.waitText("8 20")
	h2.waitExit()

	// 3. Scrollback + Selection
	h3 := spawnSh(t, "i=1; while [ $i -le 100 ]; do echo line$i; i=$((i+1)); done; read x", makeSize(40, 10))
	s3 := h3.waitText("line100")
	if s3.ScrollbackLen != 91 || rowText(s3, 8) != "line100" {
		t.Fatalf("scrollback len=%d row8=%q", s3.ScrollbackLen, rowText(s3, 8))
	}
	h3.session.ScrollLines(10)
	s3 = h3.waitFor("scroll 10", func(s *Snapshot) bool { return s.ScrollOffset == 10 })
	if rowText(s3, 0) != "line82" {
		t.Fatalf("scrolled row 0 = %q, want line82", rowText(s3, 0))
	}
	h3.session.ScrollToBottom()
	h3.waitFor("bottom", func(s *Snapshot) bool { return s.ScrollOffset == 0 })
	if tail := strings.TrimSpace(h3.session.ScrollbackText(4)); tail != "line98\nline99\nline100" {
		t.Fatalf("unexpected tail: %q", tail)
	}
	h3.session.SelectionStart(Point{Row: 8, Col: 0}, termvt.SelectionWord)
	if txt, ok := h3.session.SelectionText(); !ok || txt != "line100" {
		t.Fatalf("selection text = %q (%v)", txt, ok)
	}
	h3.session.SendText("\n")
	h3.waitExit()

	// 4. Title, Bell, OSC 7, OSC 133 Command Blocks
	h4 := spawnSh(t,
		"printf '\\033]2;my title\\007\\a\\033]7;file://localhost/tmp/a%%20b\\007"+
			"\\033]133;A\\007$ \\033]133;B\\007echo hi\\n\\033]133;C\\007hi\\nthere\\n\\033]133;D;3\\007'; read x",
		makeSize(60, 10),
	)
	var gotTitle, gotCwd string
	gotBell := false
	var finishedBlock *CommandBlock
	deadline := time.After(10 * time.Second)
	for finishedBlock == nil {
		select {
		case ev := <-h4.events:
			switch ev.Kind {
			case termvt.EventTitleChanged:
				gotTitle = ev.Title
			case termvt.EventBell:
				gotBell = true
			case termvt.EventCwdChanged:
				gotCwd = ev.Cwd
			case termvt.EventCommandFinished:
				finishedBlock = ev.Command
			}
		case <-deadline:
			t.Fatalf("timed out waiting for OSC events; screen:\n%s", screenText(h4.session.Snapshot()))
		}
	}
	if gotTitle != "my title" || !gotBell || gotCwd != "/tmp/a b" {
		t.Fatalf("title=%q bell=%v cwd=%q", gotTitle, gotBell, gotCwd)
	}
	if finishedBlock.Command != "echo hi" || finishedBlock.ExitCode == nil || *finishedBlock.ExitCode != 3 {
		t.Fatalf("command block mismatch: %+v", finishedBlock)
	}
	if out, ok := h4.session.CommandOutput(finishedBlock.ID); !ok || out != "hi\nthere" {
		t.Fatalf("command output = %q (%v)", out, ok)
	}
	h4.session.SendText("\n")
	h4.waitExit()
}

func TestLivePTYMode2026AndFloodResponsiveness(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix PTY integration test")
	}

	// Mode 2026 synchronized output holds partial frame until ESU.
	h := spawnSh(t, "printf 'BEFORE\\n'; sleep 0.05; printf '\\033[?2026hMID'; sleep 0.25; printf 'DONE\\033[?2026l\\n'; read x", makeSize(80, 10))
	h.waitText("BEFORE")
	deadline := time.Now().Add(5 * time.Second)
	for {
		txt := screenText(h.session.Snapshot())
		if strings.Contains(txt, "MIDDONE") {
			break
		}
		if strings.Contains(txt, "MID") {
			t.Fatalf("Mode 2026 published partial frame before ESU: %q", txt)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for MIDDONE; screen:\n%s", txt)
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.session.SendText("\n")
	h.waitExit()

	// Output flood keeps SelectionText round-trips fast and coalesces Dirty.
	hf := spawnSh(t, "yes 'the quick brown fox jumps over the lazy dog 0123456789' | head -n 60000; echo FLOOD-DONE", makeSize(80, 16))
	start := time.Now()
	var slowest time.Duration
	roundTrips := 0
	var exitCode *int
	for exitCode == nil {
		t0 := time.Now()
		_, _ = hf.session.SelectionText()
		if d := time.Since(t0); d > slowest {
			slowest = d
		}
		roundTrips++
		dirty := 0
	drain:
		for {
			select {
			case ev := <-hf.events:
				switch ev.Kind {
				case termvt.EventDirty:
					dirty++
				case termvt.EventExited:
					exitCode = ev.ExitCode
				}
			default:
				break drain
			}
		}
		if dirty > 1 {
			t.Fatalf("expected at most 1 coalesced Dirty event without Snapshot(), got %d", dirty)
		}
		if time.Since(start) > 30*time.Second {
			t.Fatal("flood timed out")
		}
		time.Sleep(2 * time.Millisecond)
	}
	if *exitCode != 0 {
		t.Fatalf("flood exit code = %d", *exitCode)
	}
	if slowest > 500*time.Millisecond {
		t.Fatalf("round trip too slow under flood: %v", slowest)
	}
	snap := hf.session.Snapshot()
	if !strings.Contains(screenText(snap), "FLOOD-DONE") {
		t.Fatalf("missing FLOOD-DONE in final screen:\n%s", screenText(snap))
	}
}

func TestLivePTYScopedHooksHistoryAndGracefulShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix PTY integration test")
	}

	// History restore above new output.
	hh := spawnOpts(t, SpawnOptions{
		Cwd:             os.TempDir(),
		Program:         "/bin/sh",
		Args:            []string{"-c", "printf NEW-OUTPUT; sleep 5"},
		Size:            makeSize(40, 10),
		ScrollbackLines: 200,
		Theme:           testTheme(),
	}, ResolvedTerminalHooks{}, "old line one\nold line two")
	s := hh.waitText("NEW-OUTPUT")
	if rowText(s, 0) != "old line one" || !strings.Contains(screenText(s), "old line two") {
		t.Fatalf("history missing:\n%s", screenText(s))
	}
	hh.session.ShutdownAndWait(3 * time.Second)
	if hh.session.IsAlive() {
		t.Fatal("session should be stopped after ShutdownAndWait")
	}

	// Scoped hook injection and temp dir cleanup.
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("/bin/zsh not installed")
	}
	dir := t.TempDir()
	userHome := filepath.Join(dir, "home")
	userZdot := filepath.Join(dir, "user_zdot")
	_ = os.MkdirAll(userHome, 0o755)
	_ = os.MkdirAll(userZdot, 0o755)
	_ = os.WriteFile(filepath.Join(userZdot, ".zshrc"), []byte("PS1=\"SOLO> \"\n"), 0o600)

	var cfg hooks.TerminalHooksConfig
	cfg.UpsertCustomHook(hooks.TerminalHookTemplate{
		ID:        "devtool",
		Label:     "devtool",
		Env:       map[string]string{"DEVTOOL_ACTIVE": "yes"},
		Shims:     []hooks.PathShimSpec{{Name: "devtool-hello", Script: "#!/bin/sh\necho DEVTOOL_SHIM_RAN\n"}},
		ZshScript: "export DEVTOOL_ZSH=loaded\n",
	})
	var tab hooks.TabHookOverrides
	tab.SetEnabled("devtool", false, true)
	resolved := cfg.ResolveForTab("", tab)

	hk := spawnOpts(t, SpawnOptions{
		Cwd:     dir,
		Program: "/bin/zsh",
		Args:    []string{"-i"},
		Env: []EnvVar{
			{Key: "HOME", Value: userHome},
			{Key: "ZDOTDIR", Value: userZdot},
		},
		Size:            makeSize(120, 24),
		ScrollbackLines: 100,
		Theme:           testTheme(),
	}, resolved, "")
	hk.waitText("SOLO>")
	hk.session.SendText("echo CHECK:$DEVTOOL_ACTIVE:$DEVTOOL_ZSH\n")
	hk.waitText("CHECK:yes:loaded")
	hk.session.SendText("devtool-hello\n")
	hk.waitText("DEVTOOL_SHIM_RAN")
	hk.session.SendText("printf 'ZDOT_OUT:%s\\n' \"$VV_SHIM_ZDOTDIR\"\n")
	sHook := hk.waitText("ZDOT_OUT:/")

	var runtimeDir string
	for line := range strings.SplitSeq(screenText(sHook), "\n") {
		if _, after, ok := strings.Cut(line, "ZDOT_OUT:"); ok {
			zdot := strings.TrimSpace(after)
			if strings.HasPrefix(zdot, "/") {
				runtimeDir = filepath.Dir(zdot)
				break
			}
		}
	}
	if runtimeDir == "" {
		t.Fatalf("failed to parse ZDOT_OUT from:\n%s", screenText(sHook))
	}
	if _, err := os.Stat(runtimeDir); err != nil {
		t.Fatalf("runtime dir %s should exist while alive: %v", runtimeDir, err)
	}
	hk.session.ShutdownAndWait(3 * time.Second)
	if _, err := os.Stat(runtimeDir); !os.IsNotExist(err) {
		t.Fatalf("runtime dir %s must be cleaned up on shutdown", runtimeDir)
	}

	// Verify pty.HistoryDirFor / LinkAt integration
	_ = pty.HistoryDirFor(dir)
	filePath := filepath.Join(dir, "demo.rs")
	_ = os.WriteFile(filePath, []byte("fn main() {}\n"), 0o644)
	hl := spawnOpts(t, SpawnOptions{
		Cwd:             dir,
		Program:         "/bin/sh",
		Args:            []string{"-c", fmt.Sprintf("printf '\\033]8;;https://example.com\\033\\\\docs\\033]8;;\\033\\\\ demo.rs:3:1'")},
		Size:            makeSize(40, 4),
		ScrollbackLines: 50,
		Theme:           testTheme(),
	}, ResolvedTerminalHooks{}, "")
	hl.waitExit()
	snapLink := hl.session.Snapshot()
	ctx := termvt.NewLinkResolveContext(dir, "")
	if m := LinkAt(snapLink, Point{Row: 0, Col: 1}, ctx); m == nil || m.Target.URL != "https://example.com" {
		t.Fatalf("expected osc8 link, got %+v", m)
	}
	if m := LinkAt(snapLink, Point{Row: 0, Col: 7}, ctx); m == nil || m.Target.Kind != termvt.LinkTargetFile || m.Target.Line == nil || *m.Target.Line != 3 {
		t.Fatalf("expected file link, got %+v", m)
	}
}

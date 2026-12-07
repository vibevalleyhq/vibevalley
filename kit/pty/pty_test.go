package pty

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/pty/hooks"
)

func TestCommandBuilderEnvLayeringAndShell(t *testing.T) {
	cmd := NewCommand("/bin/echo")
	pathVal, pathOk := os.LookupEnv("PATH")
	gotPath, gotOk := cmd.GetEnv("PATH")
	if gotOk != pathOk || gotPath != pathVal {
		t.Fatalf("expected inherited PATH %q (%v), got %q (%v)", pathVal, pathOk, gotPath, gotOk)
	}
	cmd.Env("VV_TERM_TEST", "1")
	if v, ok := cmd.GetEnv("VV_TERM_TEST"); !ok || v != "1" {
		t.Fatalf("expected VV_TERM_TEST=1, got %q (%v)", v, ok)
	}
	cmd.EnvRemove("PATH")
	if _, ok := cmd.GetEnv("PATH"); ok {
		t.Fatal("expected PATH removed")
	}

	shell := NewDefaultProg().GetShell()
	if shell == "" {
		t.Fatal("expected non-empty default shell")
	}
}

func TestRingBufferWrapAndReset(t *testing.T) {
	r := NewRingBuffer(8)
	_, _ = r.Write([]byte("hello"))
	if string(r.Bytes()) != "hello" || r.Len() != 5 || r.Cap() != 8 {
		t.Fatalf("unexpected state: %q len=%d cap=%d", r.Bytes(), r.Len(), r.Cap())
	}
	_, _ = r.Write([]byte(" world!"))
	if string(r.Bytes()) != "o world!" {
		t.Fatalf("expected wrapped tail %q, got %q", "o world!", r.Bytes())
	}
	_, _ = r.Write([]byte("0123456789"))
	if string(r.Bytes()) != "23456789" {
		t.Fatalf("expected overwrite tail %q, got %q", "23456789", r.Bytes())
	}
	r.Reset()
	if r.Len() != 0 || r.Bytes() != nil {
		t.Fatalf("expected empty after reset, got len=%d", r.Len())
	}
}

func TestBudgetBackpressureAndClose(t *testing.T) {
	b := NewBudgetWithLimit(16)
	if !b.Acquire(10) {
		t.Fatal("first acquire failed")
	}
	if !b.Acquire(10) {
		t.Fatal("second acquire under limit before add should succeed")
	}
	done := make(chan bool, 1)
	go func() {
		done <- b.Acquire(4)
	}()
	select {
	case <-done:
		t.Fatal("acquire should block while outstanding >= limit")
	case <-time.After(30 * time.Millisecond):
	}
	b.Release(10)
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("expected acquire to succeed after release")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for acquire after release")
	}
	b.Close()
	if b.Acquire(1) {
		t.Fatal("acquire after close must return false")
	}
}

func TestEnsureZdotdirAndHistoryFiles(t *testing.T) {
	dir := t.TempDir()
	shim := ShimDirFor(dir)
	if err := EnsureZdotdir(shim); err != nil {
		t.Fatalf("EnsureZdotdir: %v", err)
	}
	for _, f := range zdotdirShimFiles {
		got, err := os.ReadFile(filepath.Join(shim, f.name))
		if err != nil {
			t.Fatalf("read %s: %v", f.name, err)
		}
		if string(got) != f.contents {
			t.Fatalf("mismatch in %s", f.name)
		}
	}
	st1, err := os.Stat(filepath.Join(shim, ".zshrc"))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if err := EnsureZdotdir(shim); err != nil {
		t.Fatalf("EnsureZdotdir second call: %v", err)
	}
	st2, err := os.Stat(filepath.Join(shim, ".zshrc"))
	if err != nil {
		t.Fatalf("stat2: %v", err)
	}
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("second EnsureZdotdir should be idempotent no-op")
	}

	hdir := HistoryDirFor(dir)
	if got := HistoryFileFor(hdir, "abc123"); got != filepath.Join(hdir, "abc123.zsh_history") {
		t.Fatalf("unexpected history path: %s", got)
	}
	if got := HistoryFileFor(hdir, "../weird/id"); got != filepath.Join(hdir, "___weird_id.zsh_history") {
		t.Fatalf("unexpected sanitized path: %s", got)
	}
	if got := HistoryFileFor(hdir, ""); got != filepath.Join(hdir, "default.zsh_history") {
		t.Fatalf("unexpected default path: %s", got)
	}

	file := HistoryFileFor(hdir, "tab1")
	if err := os.WriteFile(file, []byte(": 1:0;echo hi\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := RemoveHistoryFile(file); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("history file should be deleted")
	}
	if err := RemoveHistoryFile(file); err != nil {
		t.Fatalf("missing remove should be silent no-op: %v", err)
	}
}

func TestApplyPtyHooksZeroOverheadWhenDisabled(t *testing.T) {
	cmd := NewCommand("/bin/zsh")
	rt, err := ApplyPtyHooks(cmd, nil, ResolvedTerminalHooks{}, true)
	if err != nil {
		t.Fatalf("ApplyPtyHooks: %v", err)
	}
	if rt != nil {
		t.Fatal("expected nil HookRuntime when disabled")
	}
	for _, key := range []string{hooks.EnvActiveHooks, hooks.EnvTermHookZsh, hooks.EnvHookIdegraph} {
		if _, ok := cmd.GetEnv(key); ok {
			t.Fatalf("unexpected env %s set when disabled", key)
		}
	}
}

func TestUnixSpawnEchoResizeAndProcessCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix PTY test")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	evCh := make(chan Event, 64)
	p, handle, err := Spawn(
		SpawnOptions{
			Cwd:             dir,
			Program:         "/bin/sh",
			Args:            []string{"-c", "printf 'PTY_OK\\n'; stty size; exit 5"},
			Size:            Size{Cols: 90, Rows: 30, CellWidthPx: 8, CellHeightPx: 16},
			HistoryCapacity: 4096,
		},
		ResolvedTerminalHooks{},
		func(ev Event) bool {
			evCh <- ev
			return true
		},
	)
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	defer func() {
		_ = handle.Close()
		p.Shutdown()
	}()

	var output strings.Builder
	var exitCode *int
	deadline := time.After(5 * time.Second)
	gotExit := false
	gotEOF := false
	for !(gotExit && gotEOF) {
		select {
		case ev := <-evCh:
			switch ev.Kind {
			case EventData:
				output.Write(ev.Data)
				p.Budget().Release(len(ev.Data))
			case EventChildExited:
				gotExit = true
				exitCode = ev.ExitCode
				p.ReleaseSlave()
			case EventEOF:
				gotEOF = true
			}
		case <-deadline:
			t.Fatalf("timed out; output=%q gotExit=%v gotEOF=%v", output.String(), gotExit, gotEOF)
		}
	}
	if exitCode == nil || *exitCode != 5 {
		t.Fatalf("expected exit code 5, got %v", exitCode)
	}
	if !strings.Contains(output.String(), "PTY_OK") || !strings.Contains(output.String(), "30 90") {
		t.Fatalf("unexpected PTY output: %q", output.String())
	}
	if !strings.Contains(string(p.History()), "PTY_OK") {
		t.Fatalf("expected ring buffer to retain PTY_OK, got %q", string(p.History()))
	}

	// Verify ProcessCwd works on our own process.
	cwd, ok := ProcessCwd(os.Getpid())
	if !ok || cwd == "" {
		t.Fatalf("ProcessCwd(self) failed: ok=%v cwd=%q", ok, cwd)
	}
}

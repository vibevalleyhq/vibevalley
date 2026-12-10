package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReadLineBounded(t *testing.T) {
	// Normal lines within cap.
	br := bufio.NewReader(strings.NewReader("alpha\nbeta\n"))
	l1, err := readLineBounded(br, 16)
	if err != nil || l1 != "alpha\n" {
		t.Fatalf("l1 = (%q, %v), want (\"alpha\\n\", nil)", l1, err)
	}
	l2, err := readLineBounded(br, 16)
	if err != nil || l2 != "beta\n" {
		t.Fatalf("l2 = (%q, %v), want (\"beta\\n\", nil)", l2, err)
	}
	_, err = readLineBounded(br, 16)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("eof err = %v, want io.EOF", err)
	}

	// Exceeding cap without newline returns ErrChildLineTooLong immediately.
	oversized := bytes.Repeat([]byte("a"), 1024)
	br2 := bufio.NewReaderSize(bytes.NewReader(oversized), 64)
	_, err = readLineBounded(br2, 256)
	if !errors.Is(err, ErrChildLineTooLong) {
		t.Fatalf("oversized err = %v, want ErrChildLineTooLong", err)
	}
}

// TestHelperOversizedStdout is invoked as a subprocess by TestSpawnLineChildOversizedLineNoLeak.
func TestHelperOversizedStdout(t *testing.T) {
	if os.Getenv("OAR_TEST_OVERSIZED_STDOUT") != "1" {
		return
	}
	// Write 20 MiB without a newline to trigger the 16 MiB line cap.
	chunk := bytes.Repeat([]byte("x"), 64*1024)
	for range 320 {
		if _, err := os.Stdout.Write(chunk); err != nil {
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func TestSpawnLineChildOversizedLineNoLeak(t *testing.T) {
	// Stabilize baseline goroutine count.
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baseGoroutines := runtime.NumGoroutine()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	exitCh := make(chan string, 1)
	child, err := SpawnLineChild(
		SpawnSpec{
			Label:  "test-oversized",
			Binary: exe,
			Args:   []string{"-test.run=^TestHelperOversizedStdout$"},
			Env:    []EnvVar{{Key: "OAR_TEST_OVERSIZED_STDOUT", Value: "1"}},
		},
		nil,
		func(_ *int, stderr string) {
			exitCh <- stderr
		},
	)
	if err != nil {
		t.Fatalf("SpawnLineChild: %v", err)
	}

	select {
	case stderr := <-exitCh:
		if !strings.Contains(stderr, ErrChildLineTooLong.Error()) {
			t.Fatalf("expected stderr to contain %q, got %q", ErrChildLineTooLong.Error(), stderr)
		}
	case <-time.After(10 * time.Second):
		child.Kill(context.Background())
		t.Fatal("timed out waiting for oversized-line child to exit")
	}

	// Ensure Kill/Shutdown is idempotent and drains all tracked tasks.
	killCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	child.Kill(killCtx)

	if child.tasks == nil || !child.tasks.IsCancelled() {
		t.Fatalf("expected LineChild TaskGroup to be retained and cancelled on exit")
	}

	// Wait briefly for goroutines to settle and verify no leak.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("possible goroutine leak: baseline=%d after=%d", baseGoroutines, runtime.NumGoroutine())
}

func TestRunOutputWithTimeoutTrappedSigterm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sh test")
	}
	cmd := exec.Command("/bin/sh", "-c", "trap '' TERM; echo started; sleep 30")
	out, err := RunOutputWithTimeout(context.Background(), cmd, 80*time.Millisecond, 1024)
	if err != nil {
		t.Fatalf("RunOutputWithTimeout: %v", err)
	}
	if !out.TimedOut || out.Success() {
		t.Fatalf("expected TimedOut=true Success=false, got %+v", out)
	}
	if !strings.Contains(out.StdoutLossy(), "started") {
		t.Fatalf("expected partial stdout to contain 'started', got %q", out.StdoutLossy())
	}
}

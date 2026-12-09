package island_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/platform/island"
)

func TestIslandHelperCloseEOFGraceAndCrashRespawnFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script helper test")
	}

	dir := t.TempDir()

	// 1. Clean EOF teardown: helper exits gracefully when stdin closes, writing a marker file.
	eofMarker := filepath.Join(dir, "eof.ok")
	startMarker := filepath.Join(dir, "started.ok")
	eofScript := filepath.Join(dir, "helper-eof.sh")
	if err := os.WriteFile(eofScript, []byte("#!/bin/sh\necho s > \""+startMarker+"\"\nread line\necho ok > \""+eofMarker+"\"\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write eof script: %v", err)
	}
	proc, err := island.StartIslandHelperProcess(context.Background(), eofScript, nil)
	if err != nil {
		t.Fatalf("StartIslandHelperProcess: %v", err)
	}
	// Wait for helper script to actually start before testing EOF teardown.
	startDeadline := time.Now().Add(10 * time.Second)
	started := false
	for time.Now().Before(startDeadline) {
		if _, err := os.Stat(startMarker); err == nil {
			started = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !started {
		proc.Close()
		entries, _ := os.ReadDir(dir)
		t.Fatalf("helper-eof.sh did not start within 10s (dir=%v)", entries)
	}
	proc.Close()
	if _, err := os.Stat(eofMarker); err != nil {
		entries, _ := os.ReadDir(dir)
		t.Fatalf("expected helper to exit cleanly via stdin EOF grace window before SIGKILL: %v (dir=%v)", err, entries)
	}

	// 2. Crash respawn: killing helper with SIGKILL must reap and respawn a new PID.
	liveScript := filepath.Join(dir, "helper-live.sh")
	if err := os.WriteFile(liveScript, []byte("#!/bin/sh\necho stderr-started >&2\nwhile IFS= read -r line; do :; done\n"), 0o755); err != nil {
		t.Fatalf("write live script: %v", err)
	}
	ctrl := island.NewIslandController(platform.NewHost(), nil, nil)
	ctrl.SetRestartPolicy(2, 30*time.Millisecond)
	defer ctrl.Close()

	if backend := ctrl.StartWithBinary(context.Background(), liveScript); backend != island.IslandBackendNativeMacHelper {
		t.Fatalf("expected IslandBackendNativeMacHelper, got %v", backend)
	}
	pid1 := ctrl.HelperPID()
	if pid1 == 0 {
		t.Fatal("expected non-zero helper PID")
	}
	_ = syscall.Kill(pid1, syscall.SIGKILL)

	deadline := time.Now().Add(10 * time.Second)
	var pid2 int
	for time.Now().Before(deadline) {
		pid2 = ctrl.HelperPID()
		if pid2 != 0 && pid2 != pid1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid2 == 0 || pid2 == pid1 {
		t.Fatalf("expected helper to respawn with new PID after SIGKILL (pid1=%d, pid2=%d)", pid1, pid2)
	}

	// 3. Repeated crashes beyond maxRestarts must fall back to IslandBackendMyGoFlyout.
	crashScript := filepath.Join(dir, "helper-crash.sh")
	if err := os.WriteFile(crashScript, []byte("#!/bin/sh\necho boom >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write crash script: %v", err)
	}
	ctrl2 := island.NewIslandController(platform.NewHost(), nil, nil)
	ctrl2.SetRestartPolicy(2, 20*time.Millisecond)
	defer ctrl2.Close()

	_ = ctrl2.StartWithBinary(context.Background(), crashScript)
	deadline2 := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline2) {
		if ctrl2.Backend() == island.IslandBackendMyGoFlyout {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected fallback to IslandBackendMyGoFlyout after repeated helper crashes, got %v", ctrl2.Backend())
}

package workspace

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRepoWatchServiceFocusSharesCacheAndCoalescesInvalidations(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	var inspectCalls atomic.Int32
	svc := NewRepoWatchService(RepoWatchOptions[int]{
		SyncMode: true,
		Inspect: func(_ context.Context, dir string) int {
			return int(inspectCalls.Add(1))
		},
	})
	defer svc.Close()

	// 1. First Focus loads dirA once.
	snap, ok := svc.Focus(dirA)
	if !ok || snap != 1 {
		t.Fatalf("first Focus(dirA) = (%d, %v), want (1, true)", snap, ok)
	}
	// 2. Repeated Focus on the same dir (e.g. switching sessions in same repo) hits cache with zero extra inspect.
	snap2, ok2 := svc.Focus(dirA)
	if !ok2 || snap2 != 1 || inspectCalls.Load() != 1 {
		t.Fatalf("second Focus(dirA) = (%d, %v) calls=%d, want cached (1, true) calls=1", snap2, ok2, inspectCalls.Load())
	}
	// 3. Focusing dirB loads dirB while keeping dirA cached.
	snapB, okB := svc.Focus(dirB)
	if !okB || snapB != 2 || inspectCalls.Load() != 2 {
		t.Fatalf("Focus(dirB) = (%d, %v) calls=%d, want (2, true) calls=2", snapB, okB, inspectCalls.Load())
	}
	// 4. Returning to dirA reuses cached snapshot without re-scanning.
	snapBack, okBack := svc.Focus(dirA)
	if !okBack || snapBack != 1 || inspectCalls.Load() != 2 {
		t.Fatalf("Focus back to dirA = (%d, %v) calls=%d, want cached (1, true) calls=2", snapBack, okBack, inspectCalls.Load())
	}
	// 5. Explicit Invalidate refreshes dirA once.
	svc.Invalidate(dirA)
	snapAfter, okAfter := svc.Snapshot(dirA)
	if !okAfter || snapAfter != 3 || inspectCalls.Load() != 3 {
		t.Fatalf("after Invalidate(dirA) = (%d, %v) calls=%d, want (3, true) calls=3", snapAfter, okAfter, inspectCalls.Load())
	}
	// 6. Focus("") clears focus without error.
	svc.Focus("")
	if svc.FocusedDir() != "" {
		t.Fatalf("expected empty FocusedDir, got %q", svc.FocusedDir())
	}
}

func TestRepoWatchServiceSingleFlightCoalescingAsync(t *testing.T) {
	dir := t.TempDir()
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var calls atomic.Int32
	var updatesMu sync.Mutex
	var updates []int

	svc := NewRepoWatchService(RepoWatchOptions[int]{
		DisableWatch: true,
		Inspect: func(_ context.Context, _ string) int {
			n := int(calls.Add(1))
			started <- struct{}{}
			if n == 1 {
				<-release
			}
			return n
		},
		OnUpdate: func(_ string, snap int) {
			updatesMu.Lock()
			updates = append(updates, snap)
			updatesMu.Unlock()
		},
	})
	defer svc.Close()

	svc.Focus(dir)
	<-started

	// Burst of 5 invalidations while refresh #1 is in flight must coalesce into a single trailing refresh (#2).
	for range 5 {
		svc.Invalidate(dir)
	}
	close(release)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := svc.Snapshot(dir); ok && snap == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected 2 coalesced inspect calls, got %d", got)
	}
	snap, ok := svc.Snapshot(dir)
	if !ok || snap != 2 {
		t.Fatalf("final snapshot = (%d, %v), want (2, true)", snap, ok)
	}
}

func TestRepoWatchServiceFsnotifyDetectsFileChangeOnFocusedWorkspace(t *testing.T) {
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	updated := make(chan int, 8)
	svc := NewRepoWatchService(RepoWatchOptions[int]{
		Debounce: 40 * time.Millisecond,
		Inspect: func(_ context.Context, _ string) int {
			return int(calls.Add(1))
		},
		OnUpdate: func(_ string, snap int) {
			updated <- snap
		},
	})
	defer svc.Close()

	svc.Focus(dir)
	select {
	case n := <-updated:
		if n != 1 {
			t.Fatalf("initial update = %d, want 1", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial Focus refresh")
	}

	// Writing a file in the focused workspace must trigger a debounced refresh automatically.
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-updated:
		if n < 2 {
			t.Fatalf("fsnotify update = %d, want >= 2", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for fsnotify debounced refresh")
	}
}

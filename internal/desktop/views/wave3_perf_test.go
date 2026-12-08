package views

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV013ChannelTimelineSnapshotMemoizesSort(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	ex := getChannelExtra(wb)
	channelExtraMu.Lock()
	ex.timelineSortCount = 0
	ex.timelineCacheValid = false
	channelExtraMu.Unlock()

	for range 4 {
		_ = wb.snapshotChannelTimeline(sh)
	}
	channelExtraMu.Lock()
	sorts := ex.timelineSortCount
	channelExtraMu.Unlock()
	if sorts != 1 {
		t.Fatalf("expected 4 snapshotChannelTimeline calls at same collab.Seq to sort once, got %d", sorts)
	}
}

func TestVV020CountFileLinesCapsSizeAndSkipsBinary(t *testing.T) {
	dir := t.TempDir()

	// 1. Regular text file
	txtPath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(txtPath, []byte("line1\nline2\nline3"), 0o600); err != nil {
		t.Fatalf("write sample.txt: %v", err)
	}
	if got := countFileLines(txtPath); got != 3 {
		t.Fatalf("expected 3 lines, got %d", got)
	}

	// 2. Binary file containing NUL byte
	binPath := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binPath, []byte("hello\x00world\nfoo\n"), 0o600); err != nil {
		t.Fatalf("write blob.bin: %v", err)
	}
	if got := countFileLines(binPath); got != 0 {
		t.Fatalf("expected 0 lines for binary file, got %d", got)
	}

	// 3. Oversized (>1 MiB) untracked file is skipped without reading into memory
	bigPath := filepath.Join(dir, "huge.log")
	if err := os.WriteFile(bigPath, bytes.Repeat([]byte("a\n"), (maxUntrackedLineCountBytes/2)+100), 0o600); err != nil {
		t.Fatalf("write huge.log: %v", err)
	}
	if got := countFileLines(bigPath); got != 0 {
		t.Fatalf("expected 0 lines for >1 MiB file, got %d", got)
	}
}

func TestVV021DashboardDigestAndRetroCacheOnBoardSeq(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	st := getDashboardState(wb)
	board := sh.Bridge.Board()
	sessions := sh.Bridge.Sessions()

	_ = resolveMorningDigest(sh, st, board, sessions)
	_ = resolveRetroReport(sh, st, board, protocol.RetroWindowDays7)
	callsAfterFirst := len(stub.CallOps())

	// Advancing Farm slice (bumps Bridge.Epoch, NOT board.Seq) must NOT trigger new RPCs.
	stub.mu.Lock()
	stub.bundle.Farm.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach embedded: %v", err)
	}
	_ = resolveMorningDigest(sh, st, sh.Bridge.Board(), sh.Bridge.Sessions())
	_ = resolveRetroReport(sh, st, sh.Bridge.Board(), protocol.RetroWindowDays7)
	if got := len(stub.CallOps()); got != callsAfterFirst {
		t.Fatalf("expected non-Board slice change not to trigger digest/retro RPCs (%d -> %d)", callsAfterFirst, got)
	}
}

func TestVV023AndVV029RunRPCAsyncAndWorkbenchCloseIsolation(t *testing.T) {
	wb1, sh1, stub1 := newSeededWorkbench(t)
	wb2, _, _ := newSeededWorkbench(t)

	// Per-Workbench view states are completely disjoint (no global map[*Workbench]).
	if projectsStateFor(wb1) == projectsStateFor(wb2) {
		t.Fatalf("expected distinct projectsViewState per Workbench")
	}
	if getChannelExtra(wb1) == getChannelExtra(wb2) {
		t.Fatalf("expected distinct channelComposerExtra per Workbench")
	}

	called := false
	wb1.RunRPCAsync(sh1, "test-op", 2*time.Second, protocol.EndpointChannelMarkRead.Op(), nil, func(_ bridge.CallReply, err error) {
		if err != nil {
			t.Errorf("unexpected RunRPCAsync error: %v", err)
		}
		called = true
	})
	if !called || len(stub1.CallOps()) == 0 {
		t.Fatalf("expected RunRPCAsync to invoke Bridge.Call and callback")
	}

	// Close shuts down cleanly without panicking.
	wb1.Close()
	wb2.Close()
}

func TestVV012StreamPollerPausesOffProjectsRoute(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	st := projectsStateFor(wb)
	st.mu.Lock()
	st.StreamPollInterval = 15 * time.Millisecond
	st.mu.Unlock()

	// Navigate away to /settings before starting poller.
	sh.Navigate(string(shell.RouteSettings))
	revBefore := sh.Rev.Get()
	callsBefore := len(stub.CallOps())

	st.ensureStreamPoller(sh, "sess-bg-1")
	time.Sleep(60 * time.Millisecond)
	wb.Close()

	if sh.Rev.Get() != revBefore {
		t.Fatalf("expected background poller off /projects not to bump Shell.Rev (%d -> %d)", revBefore, sh.Rev.Get())
	}
	if len(stub.CallOps()) != callsBefore {
		t.Fatalf("expected poller paused on /settings to issue 0 RPCs, got %d", len(stub.CallOps())-callsBefore)
	}
}

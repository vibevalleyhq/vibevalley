package feed

import (
	"context"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestStateFeedAtomicZeroCopyAndCoalescing(t *testing.T) {
	f := NewStateFeed()
	defer f.Close()

	ch, unsub, ok := f.SubscribeKind(protocol.SliceKindBoard)
	if !ok {
		t.Fatalf("SubscribeKind board failed")
	}
	defer unsub()

	// Publish bursts -> coalesces to single wake notification while latest pointer holds newest seq.
	f.PublishBoard(protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{{Id: "i1"}}})
	f.PublishBoard(protocol.BoardSlice{Seq: 2, Issues: []protocol.Issue{{Id: "i1"}, {Id: "i2"}}})

	<-ch
	snap := f.Board().Load()
	if snap.Seq != 2 || len(snap.Data.Issues) != 2 {
		t.Fatalf("unexpected board snapshot: seq=%d len=%d", snap.Seq, len(snap.Data.Issues))
	}
	raw, ok := f.SnapshotRaw(protocol.SliceKindBoard)
	if !ok || raw.Seq != 2 || raw.JSON == "" {
		t.Fatalf("unexpected raw snapshot: %+v", raw)
	}

	// Dirty mask coalescing.
	f.MarkDirty(protocol.SliceMaskBoard)
	f.MarkDirty(protocol.SliceMaskCollab)
	mask := f.TakeDirty()
	if !mask.Contains(protocol.SliceKindBoard) || !mask.Contains(protocol.SliceKindCollab) || mask.Contains(protocol.SliceKindFarm) {
		t.Fatalf("unexpected dirty mask: %d", mask)
	}
	if !f.TakeDirty().IsEmpty() {
		t.Fatalf("dirty mask must be cleared after TakeDirty")
	}

	// Concurrent reader/writer race test.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				_ = f.Board().Load()
				_ = f.Bundle()
			}
		})
	}
	for i := range 50 {
		f.PublishBoard(protocol.BoardSlice{Seq: int64(10 + i)})
	}
	wg.Wait()
}

func TestStateFeedDomainStampsAtomicAndDirtyOps(t *testing.T) {
	f := NewStateFeed()
	defer f.Close()

	allKinds := []protocol.DomainStampKind{
		protocol.StampSettings,
		protocol.StampProviders,
		protocol.StampAgents,
		protocol.StampRuntimes,
		protocol.StampNotes,
		protocol.StampProjects,
		protocol.StampRepos,
		protocol.StampSkills,
		protocol.StampMemory,
		protocol.StampConnectors,
		protocol.StampChannels,
		protocol.StampIssues,
		protocol.StampMedia,
	}

	var wg sync.WaitGroup
	const workers = 4
	const iters = 25
	for range workers {
		wg.Go(func() {
			for range iters {
				f.BumpDomain(allKinds...)
			}
		})
	}
	wg.Wait()

	want := int64(workers * iters)
	got := f.Stamps()
	expected := protocol.DomainStamps{
		Settings:   want,
		Providers:  want,
		Agents:     want,
		Runtimes:   want,
		Notes:      want,
		Projects:   want,
		Repos:      want,
		Skills:     want,
		Memory:     want,
		Connectors: want,
		Channels:   want,
		Issues:     want,
		Media:      want,
	}
	if got != expected {
		t.Fatalf("Stamps() = %+v, want %+v", got, expected)
	}
	mask := f.TakeDirty()
	if !mask.Contains(protocol.SliceKindOps) {
		t.Fatalf("expected BumpDomain to mark SliceMaskOps dirty, got mask=%d", mask)
	}
}

func TestStateFeedFlushSyncClearsDirtyBitsAndPreservesConcurrentWrites(t *testing.T) {
	f := NewStateFeed()
	defer f.Close()

	// Without a bound flusher, FlushSync must not clear dirty bits.
	f.MarkDirty(protocol.SliceMaskBoard | protocol.SliceMaskOps)
	f.FlushSync(context.Background(), protocol.SliceMaskBoard)
	if got := f.TakeDirty(); got != (protocol.SliceMaskBoard | protocol.SliceMaskOps) {
		t.Fatalf("FlushSync without flusher cleared dirty bits: got=%d", got)
	}

	// With a bound flusher, FlushSync clears only the flushed bits so TakeDirty will not double-project.
	var flushed []protocol.SliceMask
	f.BindFlusher(func(_ context.Context, mask protocol.SliceMask) {
		flushed = append(flushed, mask)
	})
	f.MarkDirty(protocol.SliceMaskBoard | protocol.SliceMaskOps)
	f.FlushSync(context.Background(), protocol.SliceMaskBoard)
	if len(flushed) != 1 || flushed[0] != protocol.SliceMaskBoard {
		t.Fatalf("unexpected flushed masks: %v", flushed)
	}
	if rem := f.TakeDirty(); rem != protocol.SliceMaskOps {
		t.Fatalf("expected only SliceMaskOps to remain dirty after FlushSync(Board), got=%d", rem)
	}

	// Concurrent MarkDirty during FlushSync must be preserved for the next flush.
	f.BindFlusher(func(_ context.Context, mask protocol.SliceMask) {
		f.MarkDirty(protocol.SliceMaskBoard)
	})
	f.MarkDirty(protocol.SliceMaskBoard)
	f.FlushSync(context.Background(), protocol.SliceMaskBoard)
	if rem := f.TakeDirty(); rem != protocol.SliceMaskBoard {
		t.Fatalf("expected concurrent dirty bit during FlushSync to be preserved, got=%d", rem)
	}
}

func TestStateFeedFlushPendingSyncAtomicityAndConcurrentDirty(t *testing.T) {
	f := NewStateFeed()
	defer f.Close()

	// Without a bound flusher, FlushPendingSync must leave dirty bits intact.
	f.MarkDirty(protocol.SliceMaskBoard | protocol.SliceMaskOps)
	f.FlushPendingSync(context.Background())
	if got := f.TakeDirty(); got != (protocol.SliceMaskBoard | protocol.SliceMaskOps) {
		t.Fatalf("FlushPendingSync without flusher cleared dirty bits: got=%d", got)
	}

	// Clean feed is a no-op and never invokes the flusher.
	var flushed []protocol.SliceMask
	var mu sync.Mutex
	f.BindFlusher(func(_ context.Context, mask protocol.SliceMask) {
		mu.Lock()
		flushed = append(flushed, mask)
		mu.Unlock()
	})
	f.FlushPendingSync(context.Background())
	if len(flushed) != 0 {
		t.Fatalf("expected 0 flushes on clean feed, got %v", flushed)
	}

	// Dirty bits are drained once and cleared atomically.
	f.MarkDirty(protocol.SliceMaskBoard | protocol.SliceMaskCollab)
	f.FlushPendingSync(context.Background())
	if len(flushed) != 1 || flushed[0] != (protocol.SliceMaskBoard|protocol.SliceMaskCollab) {
		t.Fatalf("unexpected flushed masks: %v", flushed)
	}
	if rem := f.TakeDirty(); !rem.IsEmpty() {
		t.Fatalf("expected clean dirty mask after FlushPendingSync, got=%d", rem)
	}

	// Concurrent MarkDirty during projection must NOT be lost.
	f.BindFlusher(func(_ context.Context, _ protocol.SliceMask) {
		f.MarkDirty(protocol.SliceMaskSessions)
	})
	f.MarkDirty(protocol.SliceMaskBoard)
	f.FlushPendingSync(context.Background())
	if rem := f.TakeDirty(); rem != protocol.SliceMaskSessions {
		t.Fatalf("expected concurrent SliceMaskSessions preserved, got=%d", rem)
	}

	// Race stress: concurrent MarkDirty + FlushPendingSync.
	f.BindFlusher(func(_ context.Context, _ protocol.SliceMask) {})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				f.MarkDirty(protocol.SliceMaskBoard)
				f.FlushPendingSync(context.Background())
			}
		})
	}
	wg.Wait()
}

package feed

import (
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

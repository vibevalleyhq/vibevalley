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
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				_ = f.Board().Load()
				_ = f.Bundle()
			}
		}()
	}
	for i := range 50 {
		f.PublishBoard(protocol.BoardSlice{Seq: int64(10 + i)})
	}
	wg.Wait()
}

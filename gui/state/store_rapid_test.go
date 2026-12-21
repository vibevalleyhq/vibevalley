package state

import (
	"testing"

	"pgregory.net/rapid"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type sliceKindEntry struct {
	kind protocol.SliceKind
	mask protocol.SliceMask
	read func(*Store) int64
}

var allSixSlices = []sliceKindEntry{
	{protocol.SliceKindBoard, protocol.SliceMaskBoard, func(s *Store) int64 { return s.Board.Peek().Seq }},
	{protocol.SliceKindSessions, protocol.SliceMaskSessions, func(s *Store) int64 { return s.Sessions.Peek().Seq }},
	{protocol.SliceKindCollab, protocol.SliceMaskCollab, func(s *Store) int64 { return s.Collab.Peek().Seq }},
	{protocol.SliceKindInbox, protocol.SliceMaskInbox, func(s *Store) int64 { return s.Inbox.Peek().Seq }},
	{protocol.SliceKindOps, protocol.SliceMaskOps, func(s *Store) int64 { return s.Ops.Peek().Seq }},
	{protocol.SliceKindFarm, protocol.SliceMaskFarm, func(s *Store) int64 { return s.Farm.Peek().Seq }},
}

func TestStateFeedSliceMonotonicityAndIsolationRapid(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		st := NewStore(false, nil)
		defer st.Bridge.Close()

		steps := rapid.IntRange(1, 25).Draw(rt, "steps")
		for range steps {
			var mask protocol.SliceMask
			for _, entry := range allSixSlices {
				if rapid.Bool().Draw(rt, string(entry.kind)) {
					mask |= entry.mask
				}
			}

			before := make([]int64, len(allSixSlices))
			for i, entry := range allSixSlices {
				before[i] = entry.read(st)
			}
			revBefore := st.Rev.Peek()

			st.AdvanceSlice(mask)

			for i, entry := range allSixSlices {
				after := entry.read(st)
				if mask.Contains(entry.kind) {
					if after <= before[i] {
						rt.Fatalf("slice %s did not advance monotonically: before=%d after=%d mask=%v", entry.kind, before[i], after, mask)
					}
				} else if after != before[i] {
					rt.Fatalf("unmasked slice %s was polluted: before=%d after=%d mask=%v", entry.kind, before[i], after, mask)
				}
			}
			if st.Rev.Peek() != revBefore {
				rt.Fatalf("AdvanceSlice(%v) polluted global Store.Rev: %d -> %d", mask, revBefore, st.Rev.Peek())
			}
		}
	})
}

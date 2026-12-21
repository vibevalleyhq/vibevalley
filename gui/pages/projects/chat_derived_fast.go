package projects

import "vibevalley.dev/vibevalley/internal/protocol"

func isIncrementalTailEvent(ev protocol.SessionEvent) bool {
	return ev.Type == protocol.SessionEventTypeAssistantMessage ||
		ev.Type == protocol.SessionEventTypeAssistantThinking
}

// updateSessionDerivedSnapshotTail performs an O(delta) update of sessionDerivedSnapshot
// when only the trailing assistant thinking/text event was revised in-place or appended.
// Tool trees, denied sets, turn/step durations, telemetry, todos, and edited-file lists
// are completely invariant across trailing prose/thinking deltas and are reused directly.
// Any structural change falls back to full computeSessionDerivedSnapshot.
func updateSessionDerivedSnapshotTail(prev *sessionDerivedSnapshot, events []protocol.SessionEvent, sig string) *sessionDerivedSnapshot {
	if prev == nil || len(events) == 0 || len(prev.mergedEvents) == 0 {
		return computeSessionDerivedSnapshot(events, sig)
	}
	if sig == "" {
		sig = sessionEventsSignature(events)
	}
	if prev.sig == sig {
		return prev
	}

	tail := events[len(events)-1]
	if !isIncrementalTailEvent(tail) {
		return computeSessionDerivedSnapshot(events, sig)
	}
	if events[0].Seq != prev.firstRawSeq {
		return computeSessionDerivedSnapshot(events, sig)
	}

	// Case A: in-place revision update of the trailing streaming assistant block.
	if len(events) == prev.rawLen &&
		tail.Seq == prev.lastRawSeq &&
		tail.Type == prev.lastRawType &&
		(len(events) == 1 || (events[len(events)-2].Seq == prev.prevTailSeq && events[len(events)-2].Revision == prev.prevTailRev)) &&
		prev.mergedEvents[len(prev.mergedEvents)-1].Seq == tail.Seq {

		merged := make([]protocol.SessionEvent, len(prev.mergedEvents))
		copy(merged, prev.mergedEvents)
		merged[len(merged)-1] = tail

		feedEntries := updateTailFeedEntry(prev.feedEntries, tail, true)
		return &sessionDerivedSnapshot{
			sig:           sig,
			rawLen:        len(events),
			firstRawSeq:   prev.firstRawSeq,
			prevTailSeq:   prev.prevTailSeq,
			prevTailRev:   prev.prevTailRev,
			lastRawSeq:    tail.Seq,
			lastRawRev:    tail.Revision,
			lastRawType:   tail.Type,
			mergedEvents:  merged,
			feedEntries:   feedEntries,
			toolChildren:  prev.toolChildren,
			deniedSeqs:    prev.deniedSeqs,
			turnDurations: prev.turnDurations,
			stepDurations: prev.stepDurations,
			telemetry:     prev.telemetry,
			lastTurnMs:    prev.lastTurnMs,
			todos:         prev.todos,
			editedFiles:   prev.editedFiles,
			eventWorking:  prev.eventWorking,
		}
	}

	// Case B: single new trailing assistant thinking/text event appended.
	if len(events) == prev.rawLen+1 &&
		tail.Seq > prev.lastRawSeq &&
		events[len(events)-2].Seq == prev.lastRawSeq &&
		events[len(events)-2].Revision == prev.lastRawRev {

		merged := make([]protocol.SessionEvent, len(prev.mergedEvents)+1)
		copy(merged, prev.mergedEvents)
		merged[len(merged)-1] = tail

		feedEntries := updateTailFeedEntry(prev.feedEntries, tail, false)
		return &sessionDerivedSnapshot{
			sig:           sig,
			rawLen:        len(events),
			firstRawSeq:   prev.firstRawSeq,
			prevTailSeq:   events[len(events)-2].Seq,
			prevTailRev:   events[len(events)-2].Revision,
			lastRawSeq:    tail.Seq,
			lastRawRev:    tail.Revision,
			lastRawType:   tail.Type,
			mergedEvents:  merged,
			feedEntries:   feedEntries,
			toolChildren:  prev.toolChildren,
			deniedSeqs:    prev.deniedSeqs,
			turnDurations: prev.turnDurations,
			stepDurations: prev.stepDurations,
			telemetry:     prev.telemetry,
			lastTurnMs:    prev.lastTurnMs,
			todos:         prev.todos,
			editedFiles:   prev.editedFiles,
			eventWorking:  prev.eventWorking,
		}
	}

	return computeSessionDerivedSnapshot(events, sig)
}

func updateTailFeedEntry(prev []ChatFeedEntry, tail protocol.SessionEvent, replace bool) []ChatFeedEntry {
	renderable := isRenderableChatFeedStep(tail)
	if replace && len(prev) > 0 && prev[len(prev)-1].Step != nil && prev[len(prev)-1].Step.Seq == tail.Seq {
		if !renderable {
			out := make([]ChatFeedEntry, len(prev)-1)
			copy(out, prev[:len(prev)-1])
			return out
		}
		out := make([]ChatFeedEntry, len(prev))
		copy(out, prev)
		cp := tail
		out[len(out)-1] = ChatFeedEntry{Step: &cp}
		return out
	}
	if !renderable {
		return prev
	}
	out := make([]ChatFeedEntry, len(prev)+1)
	copy(out, prev)
	cp := tail
	out[len(out)-1] = ChatFeedEntry{Step: &cp}
	return out
}

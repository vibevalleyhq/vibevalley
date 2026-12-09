package projects

import "vibevalley.dev/vibevalley/internal/protocol"

// sessionDerivedSnapshot caches pure event-derived projections per session ID,
// keyed by the raw events signature. Background RPC fetchers pre-compute it off
// the UI thread so switching sessions or refreshing snapshots stays O(1) on the
// UI thread.
type sessionDerivedSnapshot struct {
	sig           string
	rawLen        int
	firstRawSeq   int64
	prevTailSeq   int64
	prevTailRev   int64
	lastRawSeq    int64
	lastRawRev    int64
	lastRawType   protocol.SessionEventType
	mergedEvents  []protocol.SessionEvent
	feedEntries   []ChatFeedEntry
	toolChildren  map[int64][]protocol.SessionEvent
	deniedSeqs    map[int64]bool
	turnDurations map[int64]int64
	stepDurations map[int64]int64
	telemetry     ChatTelemetrySummary
	lastTurnMs    int64
	todos         *ChatTodoChecklist
	editedFiles   []HudEditedFileItem
	eventWorking  bool
}

func computeSessionDerivedSnapshot(events []protocol.SessionEvent, sig string) *sessionDerivedSnapshot {
	if sig == "" {
		sig = sessionEventsSignature(events)
	}
	merged := MergeSessionToolResults(events)
	feedEntries := BuildChatFeedEntries(merged)
	toolChildren := BuildToolCallChildren(merged)
	deniedSeqs := ComputeDeniedToolSeqs(merged)
	turnDurations := ComputeTurnDurations(merged)
	stepDurations := ComputeStepDurations(merged)
	var lastTurnMs int64
	for _, d := range turnDurations {
		lastTurnMs = d
	}
	telemetry := ComputeChatTelemetry(merged, 200_000)
	eventWorking := false
	for _, ev := range merged {
		if ev.Type == protocol.SessionEventTypeRunStart {
			eventWorking = true
		} else if ev.Type == protocol.SessionEventTypeRunEnd || ev.Type == protocol.SessionEventTypeRunError {
			eventWorking = false
		}
	}
	todos := ExtractChatTodos(merged)
	editedFiles := ExtractHudEditedFiles(merged)
	snap := &sessionDerivedSnapshot{
		sig:           sig,
		rawLen:        len(events),
		mergedEvents:  merged,
		feedEntries:   feedEntries,
		toolChildren:  toolChildren,
		deniedSeqs:    deniedSeqs,
		turnDurations: turnDurations,
		stepDurations: stepDurations,
		telemetry:     telemetry,
		lastTurnMs:    lastTurnMs,
		todos:         todos,
		editedFiles:   editedFiles,
		eventWorking:  eventWorking,
	}
	if len(events) > 0 {
		snap.firstRawSeq = events[0].Seq
		last := events[len(events)-1]
		snap.lastRawSeq = last.Seq
		snap.lastRawRev = last.Revision
		snap.lastRawType = last.Type
		if len(events) > 1 {
			prev := events[len(events)-2]
			snap.prevTailSeq = prev.Seq
			snap.prevTailRev = prev.Revision
		}
	}
	return snap
}

func (pg *Page) storeSessionDerivedLocked(sessionID string, derived *sessionDerivedSnapshot) {
	if pg == nil || sessionID == "" || derived == nil {
		return
	}
	if pg.SessionDerived == nil {
		pg.SessionDerived = make(map[string]*sessionDerivedSnapshot)
	}
	pg.SessionDerived[sessionID] = derived
}

func (pg *Page) sessionDerivedForEvents(sessionID string, events []protocol.SessionEvent) *sessionDerivedSnapshot {
	sig := sessionEventsSignature(events)
	if pg != nil && sessionID != "" {
		pg.mu.Lock()
		if cached := pg.SessionDerived[sessionID]; cached != nil && cached.sig == sig {
			pg.mu.Unlock()
			return cached
		}
		pg.mu.Unlock()
	}
	derived := computeSessionDerivedSnapshot(events, sig)
	if pg != nil && sessionID != "" {
		pg.mu.Lock()
		// Only store if raw events have not moved on while we computed outside the lock.
		if sessionEventsSignature(pg.SessionEvents[sessionID]) == sig {
			pg.storeSessionDerivedLocked(sessionID, derived)
		}
		pg.mu.Unlock()
	}
	return derived
}

func (pg *Page) sessionDerivedByID(sessionID string) *sessionDerivedSnapshot {
	if pg == nil || sessionID == "" {
		return computeSessionDerivedSnapshot(nil, "0")
	}
	pg.mu.Lock()
	raw := pg.SessionEvents[sessionID]
	sig := sessionEventsSignature(raw)
	if cached := pg.SessionDerived[sessionID]; cached != nil && cached.sig == sig {
		pg.mu.Unlock()
		return cached
	}
	events := append([]protocol.SessionEvent(nil), raw...)
	pg.mu.Unlock()

	derived := computeSessionDerivedSnapshot(events, sig)
	pg.mu.Lock()
	if sessionEventsSignature(pg.SessionEvents[sessionID]) == sig {
		pg.storeSessionDerivedLocked(sessionID, derived)
	}
	pg.mu.Unlock()
	return derived
}

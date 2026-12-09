package views

import "vibevalley.dev/vibevalley/internal/protocol"

// sessionDerivedSnapshot caches pure event-derived projections per session ID,
// keyed by the raw events signature. Background RPC fetchers pre-compute it off
// the UI thread so switching sessions or refreshing snapshots stays O(1) on the
// UI thread.
type sessionDerivedSnapshot struct {
	sig           string
	mergedEvents  []protocol.SessionEvent
	feedEntries   []ChatFeedEntry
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
	return &sessionDerivedSnapshot{
		sig:           sig,
		mergedEvents:  merged,
		feedEntries:   feedEntries,
		deniedSeqs:    deniedSeqs,
		turnDurations: turnDurations,
		stepDurations: stepDurations,
		telemetry:     telemetry,
		lastTurnMs:    lastTurnMs,
		todos:         todos,
		editedFiles:   editedFiles,
		eventWorking:  eventWorking,
	}
}

func (st *projectsViewState) storeSessionDerivedLocked(sessionID string, derived *sessionDerivedSnapshot) {
	if st == nil || sessionID == "" || derived == nil {
		return
	}
	if st.SessionDerived == nil {
		st.SessionDerived = make(map[string]*sessionDerivedSnapshot)
	}
	st.SessionDerived[sessionID] = derived
}

func (st *projectsViewState) sessionDerivedForEvents(sessionID string, events []protocol.SessionEvent) *sessionDerivedSnapshot {
	sig := sessionEventsSignature(events)
	if st != nil && sessionID != "" {
		st.mu.Lock()
		if cached := st.SessionDerived[sessionID]; cached != nil && cached.sig == sig {
			st.mu.Unlock()
			return cached
		}
		st.mu.Unlock()
	}
	derived := computeSessionDerivedSnapshot(events, sig)
	if st != nil && sessionID != "" {
		st.mu.Lock()
		// Only store if raw events have not moved on while we computed outside the lock.
		if sessionEventsSignature(st.SessionEvents[sessionID]) == sig {
			st.storeSessionDerivedLocked(sessionID, derived)
		}
		st.mu.Unlock()
	}
	return derived
}

func (st *projectsViewState) sessionDerivedByID(sessionID string) *sessionDerivedSnapshot {
	if st == nil || sessionID == "" {
		return computeSessionDerivedSnapshot(nil, "0")
	}
	st.mu.Lock()
	raw := st.SessionEvents[sessionID]
	sig := sessionEventsSignature(raw)
	if cached := st.SessionDerived[sessionID]; cached != nil && cached.sig == sig {
		st.mu.Unlock()
		return cached
	}
	events := append([]protocol.SessionEvent(nil), raw...)
	st.mu.Unlock()

	derived := computeSessionDerivedSnapshot(events, sig)
	st.mu.Lock()
	if sessionEventsSignature(st.SessionEvents[sessionID]) == sig {
		st.storeSessionDerivedLocked(sessionID, derived)
	}
	st.mu.Unlock()
	return derived
}
